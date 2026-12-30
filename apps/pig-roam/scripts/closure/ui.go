// SPDX-License-Identifier: MIT
package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/evanw/esbuild/pkg/api"
	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/js"
)

// Erase TypeScript types (including nested generic arguments) before parsing
// JS. No evaluation, module loading, or dependency installation is involved.
func parseJS(file, src string) (*js.AST, error) {
	loader := api.LoaderTS
	switch filepath.Ext(file) {
	case ".tsx":
		loader = api.LoaderTSX
	case ".js", ".mjs":
		loader = api.LoaderJS
	}
	out := api.Transform(src, api.TransformOptions{Loader: loader, Sourcefile: file, TreeShaking: api.TreeShakingFalse})
	if len(out.Errors) > 0 {
		return nil, fmt.Errorf("%s: %s", file, out.Errors[0].Text)
	}
	tree, err := js.Parse(parse.NewInputBytes(out.Code), js.Options{})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return tree, nil
}

type walk func(js.INode)

func (w walk) Enter(n js.INode) js.IVisitor { w(n); return w }
func (w walk) Exit(js.INode)                {}
func name(e js.IExpr) string {
	switch v := e.(type) {
	case *js.Var:
		return string(v.Name())
	case *js.DotExpr:
		return v.Y.String()
	case *js.IndexExpr:
		return text(v.Y)
	case *js.GroupExpr:
		return name(v.X)
	}
	return ""
}
func text(e js.IExpr) string {
	if l, ok := e.(*js.LiteralExpr); ok && l.TokenType == js.StringToken {
		return string(l.Data[1 : len(l.Data)-1])
	}
	return ""
}
func arg(c *js.CallExpr, i int) js.IExpr {
	if i < 0 || i >= len(c.Args.List) {
		return nil
	}
	return c.Args.List[i].Value
}
func key(p js.Property) string {
	if p.Name == nil {
		return ""
	}
	if p.Name.Computed != nil {
		return text(p.Name.Computed)
	}
	return strings.Trim(string(p.Name.Literal.Data), `"'`)
}
func field(e js.IExpr, k string) js.IExpr {
	if o, ok := e.(*js.ObjectExpr); ok {
		for _, p := range o.List {
			if key(p) == k {
				return p.Value
			}
		}
	}
	return nil
}
func binding(v *js.Var) *js.Var {
	for v.Link != nil {
		v = v.Link
	}
	return v
}

type request struct{ file, method, path string }
type unit struct {
	file      string
	defs      map[*js.Var]js.IExpr
	calls     []*js.CallExpr
	locales   []string
	helpers   map[string]js.IExpr
	arguments map[*js.Var][]js.IExpr
}

func (u *unit) resolve(e js.IExpr) js.IExpr {
	for range 20 {
		switch x := e.(type) {
		case *js.GroupExpr:
			e = x.X
		case *js.Var:
			if v := u.defs[binding(x)]; v != nil {
				e = v
			} else {
				return e
			}
		default:
			return e
		}
	}
	return nil
}
func (u *unit) methods(e js.IExpr) []string { return u.methodWithDefault(e, []string{"GET"}, 0) }
func (u *unit) methodWithDefault(e js.IExpr, fallback []string, depth int) []string {
	if depth > 24 {
		return nil
	}
	if e == nil {
		return fallback
	}
	switch x := u.resolve(e).(type) {
	case *js.ObjectExpr:
		for _, p := range x.List {
			if p.Spread {
				fallback = u.methodWithDefault(p.Value, fallback, depth+1)
			} else if key(p) == "method" {
				fallback = u.values(p.Value)
			} else if p.Name != nil && p.Name.Computed != nil && key(p) == "" {
				fallback = nil
			}
		}
		return fallback
	case *js.CallExpr:
		if name(x.X) == "jsonRequest" {
			return u.values(arg(x, 0))
		}
	case *js.CondExpr:
		a, b := u.methodWithDefault(x.X, fallback, depth+1), u.methodWithDefault(x.Y, fallback, depth+1)
		if len(a) == 0 || len(b) == 0 {
			return nil
		}
		return append(slices.Clone(a), b...)
	case *js.Var:
		if name(x) == "undefined" {
			return fallback
		}
	}
	return nil
}
func (u *unit) values(e js.IExpr) []string {
	return u.expand(e, 0)
}
func (u *unit) expand(e js.IExpr, depth int) []string {
	if depth > 24 {
		return nil
	}
	sub := func(x js.IExpr) []string { return u.expand(x, depth+1) }
	switch x := u.resolve(e).(type) {
	case *js.LiteralExpr:
		if x.TokenType == js.StringToken {
			return []string{text(x)}
		}
	case *js.Var:
		if u.file == "roamgui/chrome_shell/roam_visual.mjs" && name(x) == "base" {
			return []string{""}
		}
		if args := u.arguments[binding(x)]; len(args) > 0 {
			var out []string
			for _, a := range args {
				out = append(out, sub(a)...)
			}
			return out
		}
	case *js.CondExpr:
		return append(sub(x.X), sub(x.Y)...)
	case *js.BinaryExpr:
		if x.Op == js.AddToken {
			return join(sub(x.X), sub(x.Y))
		}
	case *js.TemplateExpr:
		paths := []string{""}
		for _, p := range x.List {
			paths = join(join(paths, []string{string(p.Value[1 : len(p.Value)-2])}), sub(p.Expr))
		}
		return join(paths, []string{string(x.Tail[1 : len(x.Tail)-1])})
	case *js.CallExpr:
		if e := u.helpers[name(x.X)]; e != nil {
			return sub(e)
		}
		if name(x.X) == "encodeURIComponent" && name(arg(x, 0)) == "locale" && len(u.locales) > 0 {
			return u.locales
		}
	}
	return []string{"{id}"}
}
func join(left, right []string) []string {
	var paths []string
	for _, p := range left {
		if strings.ContainsAny(p, "?#") {
			paths = append(paths, p)
			continue
		}
		for _, s := range right {
			paths = append(paths, p+s)
		}
	}
	return paths
}

// Identify pass-through adapters by their parameter bindings, not by the
// spelling of a local variable such as `path`. Propagate the position of
// RequestInit too, so requestJson(shell, path, opts) is not mistaken for GET.
type adapter struct {
	path, opts int
	fixed      js.IExpr
}
type parameter struct {
	fn    *js.Var
	index int
}

func (u *unit) requests(tree *js.AST) ([]request, error) {
	params := map[*js.Var]parameter{}
	wrappers := map[*js.Var]adapter{}
	bind := func(fn *js.Var, ps js.Params) {
		if fn == nil {
			return
		}
		for i, b := range ps.List {
			if v, ok := b.Binding.(*js.Var); ok {
				params[binding(v)] = parameter{binding(fn), i}
			}
		}
	}
	js.Walk(walk(func(node js.INode) {
		switch x := node.(type) {
		case *js.FuncDecl:
			bind(x.Name, x.Params)
			if x.Name != nil && strings.HasSuffix(name(x.Name), "Url") {
				for _, stmt := range x.Body.List {
					if ret, ok := stmt.(*js.ReturnStmt); ok {
						u.helpers[name(x.Name)] = ret.Value
					}
				}
			}
		case *js.VarDecl:
			for _, d := range x.List {
				if v, ok := d.Binding.(*js.Var); ok {
					u.defs[binding(v)] = d.Default
					if f, ok := d.Default.(*js.ArrowFunc); ok {
						bind(v, f.Params)
					}
					if name(v) == "SUPPORTED_LOCALES" {
						if a, ok := d.Default.(*js.ArrayExpr); ok {
							for _, item := range a.List {
								if s := text(item.Value); s != "en" {
									u.locales = append(u.locales, s)
								}
							}
						}
					}
				}
			}
		case *js.CallExpr:
			u.calls = append(u.calls, x)
		}
	}), tree)
	u.arguments = map[*js.Var][]js.IExpr{}
	byFunc := map[*js.Var][]*js.Var{}
	for v, p := range params {
		byFunc[p.fn] = append(byFunc[p.fn], v)
	}
	for _, c := range u.calls {
		if callee, ok := c.X.(*js.Var); ok {
			for _, v := range byFunc[binding(callee)] {
				u.arguments[v] = append(u.arguments[v], arg(c, params[v].index))
			}
		}
	}
	lookup := func(c *js.CallExpr) (adapter, bool) {
		for _, target := range []js.IExpr{c.X, u.resolve(c.X)} {
			if call, ok := target.(*js.CallExpr); ok {
				if dot, ok := call.X.(*js.DotExpr); ok && name(dot) == "bind" && len(call.Args.List) == 1 {
					target = dot.X
				}
			}
			switch name(target) {
			case "fetch", "apiFetch", "fetchResponse", "fetchFn":
				return adapter{0, 1, nil}, true
			}
		}
		if v, ok := c.X.(*js.Var); ok {
			a, found := wrappers[binding(v)]
			return a, found
		}
		return adapter{}, false
	}
	param := func(e js.IExpr) parameter {
		if v, ok := e.(*js.Var); ok {
			return params[binding(v)]
		}
		return parameter{}
	}
	for changed := true; changed; {
		changed = false
		for _, c := range u.calls {
			a, ok := lookup(c)
			if !ok {
				continue
			}
			p := param(arg(c, a.path))
			if p.fn == nil {
				continue
			}
			if _, exists := wrappers[p.fn]; exists {
				continue
			}
			next := adapter{p.index, -1, a.fixed}
			opts := arg(c, a.opts)
			if o := param(opts); o.fn == p.fn {
				next.opts = o.index
			} else if opts != nil {
				next.fixed = opts
				if obj, ok := opts.(*js.ObjectExpr); ok && field(obj, "method") == nil {
					for _, item := range obj.List {
						if o := param(item.Value); item.Spread && o.fn == p.fn {
							next.opts = o.index
							next.fixed = nil
						}
					}
				}
			}
			wrappers[p.fn] = next
			changed = true
		}
	}
	var calls []request
	var failures []error
	for _, c := range u.calls {
		a, ok := lookup(c)
		if !ok {
			continue
		}
		e := arg(c, a.path)
		if p := param(e); p.fn != nil {
			if len(u.arguments[binding(e.(*js.Var))]) == 0 && name(p.fn) != "apiFetch" && name(p.fn) != "fetchResponse" {
				failures = append(failures, fmt.Errorf("%s: no callers for request adapter %s", u.file, name(p.fn)))
			}
			continue
		}
		opts := arg(c, a.opts)
		if a.fixed != nil {
			opts = a.fixed
		}
		verbs := u.methods(opts)
		if len(verbs) == 0 {
			failures = append(failures, fmt.Errorf("%s: unresolved HTTP method: %s", u.file, c))
			continue
		}
		seen := map[request]bool{}
		paths := u.values(e)
		if len(paths) == 0 {
			failures = append(failures, fmt.Errorf("%s: unresolved request %s", u.file, c))
		}
		for _, raw := range paths {
			p, _, _ := strings.Cut(raw, "?")
			p, _, _ = strings.Cut(p, "#")
			// The visual driver also polls Chrome's own discovery socket.
			if u.file == "roamgui/chrome_shell/roam_visual.mjs" && p == "http://127.0.0.1:{id}/json/list" {
				continue
			}
			if !strings.HasPrefix(p, "/") || strings.Contains(p, "{id}") && slices.ContainsFunc(strings.Split(p, "/"), func(segment string) bool { return segment != "{id}" && strings.Contains(segment, "{id}") }) {
				failures = append(failures, fmt.Errorf("%s: unresolved request path %q: %s", u.file, p, c))
				continue
			}
			for _, v := range verbs {
				r := request{u.file, strings.ToUpper(v), p}
				if !seen[r] {
					calls = append(calls, r)
					seen[r] = true
				}
			}
		}
	}
	return calls, errors.Join(failures...)
}
func uiRequests(root string) ([]request, error) {
	var calls []request
	var problems []error
	helpers := map[string]js.IExpr{}
	scan := func(file, src string) {
		if !strings.Contains(src, "fetch") && !strings.Contains(src, "Fetch") && !strings.Contains(src, "DownloadUrl") {
			return
		}
		tree, err := parseJS(file, src)
		if err != nil {
			problems = append(problems, err)
			return
		}
		u := unit{file: file, defs: map[*js.Var]js.IExpr{}, helpers: maps.Clone(helpers)}
		rows, err := u.requests(tree)
		calls = append(calls, rows...)
		if err != nil {
			problems = append(problems, err)
		}
	}
	// The files client imports this URL builder rather than passing a literal.
	src, err := os.ReadFile(filepath.Join(root, "roamgui", "files_prompt", "types.ts"))
	if err != nil {
		return nil, err
	}
	files, err := parseJS("files_prompt/types.ts", string(src))
	if err != nil {
		return nil, err
	}
	js.Walk(walk(func(n js.INode) {
		if f, ok := n.(*js.FuncDecl); ok && f.Name != nil && name(f.Name) == "workspaceDownloadUrl" {
			for _, s := range f.Body.List {
				if ret, ok := s.(*js.ReturnStmt); ok {
					helpers[name(f.Name)] = ret.Value
				}
			}
		}
	}), files)
	err = filepath.WalkDir(filepath.Join(root, "roamgui"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || strings.Contains(d.Name(), ".test.") || !slices.Contains([]string{".ts", ".tsx", ".js", ".mjs"}, filepath.Ext(path)) {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		scan(filepath.ToSlash(rel), string(b))
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, file := range []string{"web_entry.go", "plugins_roam.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, file), nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if v, ok := n.(*ast.ValueSpec); ok {
				for i, e := range v.Values {
					if src := literal(e); src != "" {
						scan(file+":"+v.Names[i].Name, src)
					}
				}
			}
			return true
		})
	}
	return calls, errors.Join(problems...)
}
