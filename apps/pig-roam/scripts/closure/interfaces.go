// SPDX-License-Identifier: MIT
package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tdewolff/parse/v2/js"
)

// Record the actual plugin ID and contract members, not just a package or
// file. A renamed RPC must invalidate its own evidence even if the Go
// contract and every other member still exist.
func goBindings(f *ast.File, ids map[string]bool) {
	for _, decl := range f.Decls {
		g, ok := decl.(*ast.GenDecl)
		if !ok || g.Tok != token.VAR {
			continue
		}
		for _, spec := range g.Specs {
			v := spec.(*ast.ValueSpec)
			for i, e := range v.Values {
				if list, ok := e.(*ast.CompositeLit); ok {
					if a, ok := list.Type.(*ast.ArrayType); ok && selector(a.Elt) == "CoreP4PluginSpec" {
						for _, row := range list.Elts {
							obj, ok := row.(*ast.CompositeLit)
							if !ok {
								continue
							}
							fields := map[string]string{}
							for _, item := range obj.Elts {
								if kv, ok := item.(*ast.KeyValueExpr); ok {
									key := selector(kv.Key)
									fields[key] = literal(kv.Value)
									if key == "WebTS" || key == "ServerTS" {
										if ref, ok := kv.Value.(*ast.Ident); ok {
											fields[key] = ref.Name
										}
									}
								}
							}
							if id := fields["ID"]; id != "" && fields["PackageName"] == "@pig-roam/"+id && (fields["WebTS"] != "" || fields["ServerTS"] != "") {
								ids["plugin:"+id] = true
							}
						}
					}
				}
				call, ok := e.(*ast.CallExpr)
				if !ok || len(call.Args) < 2 {
					continue
				}
				plugin, ok := call.Args[0].(*ast.CallExpr)
				if !ok || selector(plugin.Fun) != "PluginID" || len(plugin.Args) != 1 {
					continue
				}
				var kind string
				switch selector(call.Fun) {
				case "mustLocalContract", "mustDefineLocalContract":
					kind = "local"
				case "mustRemoteContract", "mustDefineRemoteContract":
					kind = "remote"
				default:
					continue
				}
				id := literal(plugin.Args[0])
				if id == "" {
					continue
				}
				ids[kind+":"+id] = true
				contract := strings.TrimSuffix(v.Names[i].Name, "Contract")
				ast.Inspect(call.Args[1], func(n ast.Node) bool {
					c, ok := n.(*ast.CallExpr)
					if !ok || len(c.Args) < 2 {
						return true
					}
					if selector(c.Fun) == "Meth" || selector(c.Fun) == "Mem" {
						if m, ok := c.Args[1].(*ast.CallExpr); ok && selector(m.Fun) == "NewMethod" {
							ids["rpc:"+contract+"."+literal(c.Args[0])] = true
						}
					}
					return true
				})
			}
		}
	}
}

// Evidence names a production declaration, not an arbitrary text match. No
// tests, comments, imports or ambient TypeScript declarations count.
func declarations(root, path string) (map[string]bool, error) {
	if !filepath.IsLocal(path) || !strings.HasPrefix(path, "internal/") || filepath.ToSlash(filepath.Clean(path)) != path || strings.HasSuffix(path, "_test.go") || strings.Contains(path, ".test.") {
		return nil, fmt.Errorf("invalid evidence path %s", path)
	}
	file := filepath.Join(root, path)
	ids := map[string]bool{}
	switch filepath.Ext(path) {
	case ".go":
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		goBindings(f, ids)
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Body != nil {
				id := fn.Name.Name
				if fn.Recv != nil {
					recv := fn.Recv.List[0].Type
					if star, ok := recv.(*ast.StarExpr); ok {
						recv = star.X
					}
					id = selector(recv) + "." + id
				}
				ids[id] = true
			}
		}
	case ".ts":
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		tree, err := parseJS(path, string(b))
		if err != nil {
			return nil, err
		}
		js.Walk(walk(func(n js.INode) {
			if x, ok := n.(*js.FuncDecl); ok && x.Name != nil {
				ids[name(x.Name)] = true
			}
		}), tree)
	default:
		return nil, fmt.Errorf("unsupported evidence file %s", path)
	}
	return ids, nil
}
func hasApprovedDivergence(doc, reason string) bool {
	if reason == "" {
		return false
	}
	prefix := "- **!" + reason + "** — "
	for line := range strings.Lines(doc) {
		if strings.HasPrefix(line, prefix) && strings.Contains(line, "(see section ") {
			return true
		}
	}
	return false
}

func hasUnassessedCategory(doc, reason string) bool {
	if reason == "" {
		return false
	}
	prefix := "- **?" + reason + "** — "
	for line := range strings.Lines(doc) {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

func checkInterfaces(root, upstream string) error {
	rev, err := pinnedRevision(root)
	if err != nil {
		return err
	}
	dir := filepath.Join(root, "docs/parity")
	data, err := os.ReadFile(filepath.Join(dir, "plugin-interfaces.txt"))
	if err != nil {
		return err
	}
	raw, ok := strings.CutPrefix(string(data), "# earendil-works/pi "+rev+"\n")
	if !ok {
		return fmt.Errorf("stale plugin inventory revision: expected %s", rev)
	}
	if upstream != "" {
		if err := verifyUpstreamSource(upstream, rev); err != nil {
			return err
		}
		s, err := extract(upstream)
		if err != nil {
			return err
		}
		if s.lines() != raw {
			return errors.New("upstream plugin surface changed; review -extract output against plugin-interfaces.txt")
		}
	}
	docs, err := os.ReadFile(filepath.Join(dir, "DIVERGENCES.md"))
	if err != nil {
		return err
	}
	required := map[string]bool{}
	for line := range strings.Lines(raw) {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return fmt.Errorf("invalid inventory row: %s", line)
		}
		for _, id := range fields[1:] {
			k := fields[0] + "/" + id
			if required[k] {
				return fmt.Errorf("duplicate interface %s", k)
			}
			required[k] = true
		}
	}
	doc := string(docs)
	_, body, ok := strings.Cut(doc, "```plugin-closure\n")
	if !ok {
		return errors.New("missing plugin closure ledger")
	}
	body, _, ok = strings.Cut(body, "\n```")
	if !ok {
		return errors.New("unterminated plugin closure ledger")
	}
	symbols := map[string]map[string]bool{}
	mapped, approved, unassessed := 0, 0, 0
	for line := range strings.Lines(body) {
		row := strings.Fields(line)
		if len(row) < 3 {
			return fmt.Errorf("invalid closure row %q", line)
		}
		group, proof := row[0], row[1]
		if reason, ok := strings.CutPrefix(proof, "!"); ok {
			if !hasApprovedDivergence(doc, reason) {
				return fmt.Errorf("undocumented or unapproved divergence %s", proof)
			}
			approved += len(row) - 2
		} else if reason, ok := strings.CutPrefix(proof, "?"); ok {
			if !hasUnassessedCategory(doc, reason) {
				return fmt.Errorf("undocumented unassessed category %s", proof)
			}
			unassessed += len(row) - 2
		} else {
			file, id, ok := strings.Cut(proof, "#")
			if !ok || len(row) != 3 {
				return fmt.Errorf("expected a declaration for one interface: %s", line)
			}
			if strings.Contains(id, ":") && id != row[2] && id != "plugin:"+row[2] && id != "rpc:"+row[2] {
				return fmt.Errorf("wrong declaration for %s", line)
			}
			if symbols[file] == nil {
				symbols[file], err = declarations(root, file)
				if err != nil {
					return err
				}
			}
			if !symbols[file][id] {
				return fmt.Errorf("%s/%s: missing implementation %s", group, row[2], proof)
			}
			mapped++
		}
		for _, id := range row[2:] {
			k := group + "/" + id
			if !required[k] {
				return fmt.Errorf("stale or duplicate coverage %s", k)
			}
			delete(required, k)
		}
	}
	if len(required) > 0 {
		return fmt.Errorf("unaccounted interfaces: %s", strings.Join(slices.Sorted(maps.Keys(required)), ", "))
	}
	if mapped == 0 {
		return errors.New("no mapped plugin interfaces")
	}
	fmt.Printf("interface closure: %d mapped, %d approved divergences, %d unassessed at %.12s\n", mapped, approved, unassessed, rev)
	return nil
}
