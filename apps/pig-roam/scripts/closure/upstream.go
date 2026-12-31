// SPDX-License-Identifier: MIT
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tdewolff/parse/v2/js"
)

func isHexSHA(s string) bool {
	if len(s) != 40 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// pinnedRevision reads the repository's single upstream commit pin from
// <repo>/.upstream/pin, resolved relative to the apps/pig-roam root.
func pinnedRevision(root string) (string, error) {
	pinPath := filepath.Join(root, "..", "..", ".upstream", "pin")
	data, err := os.ReadFile(pinPath)
	if err != nil {
		return "", fmt.Errorf("read upstream pin %s: %w", pinPath, err)
	}
	var commit string
	for line := range strings.Lines(string(data)) {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		k, v, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		if strings.TrimSpace(k) == "commit" {
			commit = strings.TrimSpace(v)
		}
	}
	if !isHexSHA(commit) {
		return "", fmt.Errorf("invalid or missing commit in %s: %q", pinPath, commit)
	}
	return commit, nil
}

// verifyUpstreamSource fails closed unless upstream proves it matches the
// expected pinned commit via .pig-upstream-source.json or git HEAD.
func verifyUpstreamSource(upstream, expected string) error {
	markerPath := filepath.Join(upstream, ".pig-upstream-source.json")
	if data, err := os.ReadFile(markerPath); err == nil {
		var meta struct {
			Commit string `json:"commit"`
		}
		if err := json.Unmarshal(data, &meta); err != nil {
			return fmt.Errorf("parse %s: %w", markerPath, err)
		}
		if !isHexSHA(meta.Commit) {
			return fmt.Errorf("invalid commit in %s: %q", markerPath, meta.Commit)
		}
		if meta.Commit != expected {
			return fmt.Errorf("stale upstream mirror %s: commit %s != pinned %s", upstream, meta.Commit, expected)
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read %s: %w", markerPath, err)
	}
	if _, err := os.Stat(filepath.Join(upstream, ".git")); err == nil {
		out, err := exec.Command("git", "-C", upstream, "rev-parse", "HEAD").Output()
		if err != nil {
			return fmt.Errorf("read git HEAD of %s: %w", upstream, err)
		}
		head := strings.TrimSpace(string(out))
		if head != expected {
			return fmt.Errorf("stale upstream checkout %s: HEAD %s != pinned %s", upstream, head, expected)
		}
		return nil
	}
	return fmt.Errorf("unverified upstream tree %s: missing .pig-upstream-source.json or .git (pin requires %s)", upstream, expected)
}

type surface map[string]map[string]bool

func (s surface) add(plugin, kind, id string) {
	group := plugin + "/" + kind
	if s[group] == nil {
		s[group] = map[string]bool{}
	}
	s[group][id] = true
}
func (s surface) lines() string {
	var out strings.Builder
	for _, group := range slices.Sorted(maps.Keys(s)) {
		fmt.Fprintf(&out, "%s %s\n", group, strings.Join(slices.Sorted(maps.Keys(s[group])), " "))
	}
	return out.String()
}

// Track the enclosing declaration so repeated names (read, make, etc.) in
// different tool factories and RPC objects do not collapse into one item.
type exports struct {
	surface           surface
	file, plugin      string
	names             []string
	constants         map[string]string
	providers, stores []string
	factories         map[string]bool
	err               error
}

func (v *exports) current() string {
	if len(v.names) == 0 {
		return strings.TrimSuffix(filepath.Base(v.file), filepath.Ext(v.file))
	}
	return v.names[len(v.names)-1]
}
func (v *exports) add(kind, id string) {
	if id == "" || strings.HasSuffix(id, ":") || strings.ContainsAny(id, " \t\r\n") {
		v.err = fmt.Errorf("%s: unresolved %s in %s: %q", v.file, kind, v.current(), id)
		return
	}
	v.surface.add(v.plugin, kind, id)
}
func valueID(e js.IExpr) string {
	if c, ok := e.(*js.CallExpr); ok {
		return text(arg(c, len(c.Args.List)-1))
	}
	return text(e)
}
func (v *exports) Enter(node js.INode) js.IVisitor {
	switch x := node.(type) {
	case *js.FuncDecl:
		if x.Name != nil {
			v.names = append(v.names, name(x.Name))
		}
	case *js.BindingElement:
		if b, ok := x.Binding.(*js.Var); ok {
			v.names = append(v.names, name(b))
		}
		// Command declarations use a plugin-scoped id and a localized title.
		if id := field(x.Default, "id"); id != nil && field(x.Default, "title") != nil {
			if c, ok := id.(*js.CallExpr); ok && name(c.X) == "id" {
				v.add("command", valueID(id))
			}
		}
		if v.current() == "SIGN_IN_COMMANDS" {
			if a, ok := x.Default.(*js.ArrayExpr); ok {
				for _, e := range a.List {
					v.add("command", text(field(e.Value, "name")))
				}
			}
		}
	case *js.Property:
		prop := key(*x)
		if call, ok := x.Value.(*js.CallExpr); ok && prop != "" {
			switch name(call.X) {
			case "event":
				v.add("event", v.current()+"."+prop)
			case "method":
				v.add("rpc", v.current()+"."+prop)
			}
		}
		if x.Name != nil && x.Name.Computed != nil {
			if t, ok := x.Name.Computed.(*js.TemplateExpr); ok && len(t.List) == 1 {
				part := t.List[0]
				if route := v.constants[name(part.Expr)]; route != "" && strings.HasSuffix(name(part.Expr), "_PATH") {
					verb := strings.TrimSpace(string(part.Value[1 : len(part.Value)-2]))
					if verb == "" {
						verb = "WS"
					}
					v.add("http", verb+":"+route+string(t.Tail[1:len(t.Tail)-1]))
				}
			}
		}
		if verb, path, ok := strings.Cut(prop, " "); ok && strings.HasPrefix(path, "/") && slices.Contains([]string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}, verb) {
			v.add("http", strings.TrimSuffix(filepath.Base(v.file), filepath.Ext(v.file))+":"+verb+":"+path)
		}
	case *js.CallExpr:
		op := name(x.X)
		first := arg(x, 0)
		if dot, ok := x.X.(*js.DotExpr); ok {
			owner := name(dot.X)
			factory, inline := dot.X.(*js.CallExpr)
			if strings.HasSuffix(owner, "Web") || strings.HasSuffix(owner, "Plugin") || v.factories[owner] || inline && name(factory.X) == "plugin" {
				if op == "thing" && name(first) == "providerType" && len(v.providers) > 0 {
					for _, id := range v.providers {
						v.add("api", "thing:"+id)
					}
					break
				}
				if tmpl, ok := first.(*js.TemplateExpr); ok && op == "local" && len(tmpl.List) == 1 && name(tmpl.List[0].Expr) == "short" && len(v.stores) > 0 {
					for _, id := range v.stores {
						v.add("api", "local:"+id+string(tmpl.Tail[1:len(tmpl.Tail)-1]))
					}
					break
				}
				switch op {
				case "view", "component", "app", "modalRoute":
					v.add("view", op+":"+text(first))
				case "registry", "pageSlot", "sidePart", "selection", "mark", "preference":
					v.add("slot", op+":"+text(first))
				case "entry", "request":
					v.add("event", op+":"+text(first))
				case "remote", "local", "interface", "thing", "workspace", "route":
					v.add("api", op+":"+text(first))
				}
				break
			}
			if (op == "method" || op == "addMethod") && text(first) != "" {
				v.add("rpc", v.current()+"."+text(first))
			}
			if op == "addEvent" && text(first) != "" {
				v.add("event", v.current()+"."+text(first))
			}
		}
		switch op {
		case "defineTool":
			e := field(first, "name")
			id := valueID(e)
			if id == "" {
				id = v.constants[name(e)]
			}
			if id == "" {
				v.add("tool", "")
			} else {
				v.add("tool", v.current()+":"+id)
			}
		case "defineSignal":
			v.add("event", valueID(field(first, "name")))
		case "contribute":
			if name(first) == "ServerCommands" {
				if id := text(field(arg(x, 1), "name")); id != "" {
					v.add("command", id)
				}
			}
		case "command":
			if name(first) == "host" {
				v.add("command", text(arg(x, 1)))
			}
		}
	}
	return v
}
func (v *exports) Exit(node js.INode) {
	switch x := node.(type) {
	case *js.FuncDecl:
		if x.Name == nil {
			return
		}
	case *js.BindingElement:
		if _, ok := x.Binding.(*js.Var); !ok {
			return
		}
	default:
		return
	}
	v.names = v.names[:len(v.names)-1]
}

func extract(root string) (surface, error) {
	base := filepath.Join(root, "apps", "roam", "plugins")
	plugins, err := os.ReadDir(base)
	if err != nil {
		return nil, err
	}
	s := surface{}
	for _, p := range plugins {
		if !p.IsDir() {
			continue
		}
		manifest, err := os.ReadFile(filepath.Join(base, p.Name(), "plugin.json"))
		if err != nil {
			return nil, err
		}
		var meta struct{ Name string }
		if err := json.Unmarshal(manifest, &meta); err != nil {
			return nil, err
		}
		if meta.Name != "pi."+p.Name() {
			return nil, fmt.Errorf("unexpected plugin identity %s in %s", meta.Name, p.Name())
		}
		v := exports{plugin: p.Name(), surface: s, constants: map[string]string{}, factories: map[string]bool{}}
		trees := map[string]*js.AST{}
		err = filepath.WalkDir(filepath.Join(base, p.Name()), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if slices.Contains([]string{"test", "tests", "node_modules", "vendor", "fixtures"}, d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if !slices.Contains([]string{".ts", ".tsx"}, filepath.Ext(path)) || strings.Contains(d.Name(), ".test.") || strings.HasSuffix(path, ".d.ts") {
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(base, path)
			tree, err := parseJS(rel, string(b))
			if err != nil {
				return err
			}
			trees[rel] = tree
			js.Walk(walk(func(n js.INode) {
				switch x := n.(type) {
				case *js.CallExpr:
					if name(x.X) == "switchesStore" {
						v.stores = append(v.stores, text(arg(x, 0)))
					}
				case *js.BindingElement:
					b, ok := x.Binding.(*js.Var)
					if !ok {
						return
					}
					if call, ok := x.Default.(*js.CallExpr); ok && name(call.X) == "plugin" {
						v.factories[name(b)] = true
					}
					if id := valueID(x.Default); id != "" {
						v.constants[name(b)] = id
					}
					if a, ok := x.Default.(*js.ArrayExpr); ok && name(b) == "BUILT_IN_PROVIDERS" {
						for _, e := range a.List {
							v.providers = append(v.providers, text(field(e.Value, "providerType")))
						}
					}
				}
			}), tree)
			return nil
		})
		if err != nil {
			return nil, err
		}
		s.add(p.Name(), "plugin", p.Name())
		for _, file := range slices.Sorted(maps.Keys(trees)) {
			v.file = file
			js.Walk(&v, trees[file])
			if v.err != nil {
				return nil, v.err
			}
		}
	}
	return s, nil
}
