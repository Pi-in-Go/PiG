// SPDX-License-Identifier: MIT
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type route struct {
	audience, handler, guard string
	// Methods are keyed by the actual dispatch path, not the ServeMux prefix.
	paths map[string]map[string]bool
}
type registry map[string]*route
type handlers map[string]*ast.BlockStmt

func selector(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return x.Sel.Name
	}
	return ""
}
func literal(e ast.Expr) string {
	if x, ok := e.(*ast.BasicLit); ok {
		s, _ := strconv.Unquote(x.Value)
		return s
	}
	return ""
}
func pattern(e ast.Expr, vars map[string]string) string {
	switch x := e.(type) {
	case *ast.BinaryExpr:
		a, b := pattern(x.X, vars), pattern(x.Y, vars)
		if x.Op == token.ADD && a != "" && b != "" {
			return a + b
		}
	case *ast.Ident:
		return vars[x.Name]
	default:
		return literal(e)
	}
	return ""
}

// Follow registration helpers from the live root. A detached registration or
// an arbitrary string in a comment must never be evidence for an endpoint.
func readServer(dir string) (registry, error) {
	h := handlers{}
	fs := token.NewFileSet()
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".go") || strings.HasSuffix(file.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fs, filepath.Join(dir, file.Name()), nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv != nil {
				if star, ok := fn.Recv.List[0].Type.(*ast.StarExpr); ok && selector(star.X) == "Server" {
					h[fn.Name.Name] = fn.Body
				}
			}
		}
	}
	if h["handleP4SignIn"] != nil {
		providers, err := parser.ParseFile(fs, filepath.Join(dir, "..", "signin", "providers.go"), nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, decl := range providers.Decls {
			if f, ok := decl.(*ast.FuncDecl); ok && f.Name.Name == "ServeHTTP" && f.Recv != nil {
				if receiver, ok := f.Recv.List[0].Type.(*ast.StarExpr); ok && selector(receiver.X) == "ProviderRegistry" {
					h["ProviderRegistry.ServeHTTP"] = f.Body
				}
			}
		}
	}
	routes := registry{}
	vars := map[string]string{}
	seen := map[string]bool{}
	var visit func(ast.Node) bool
	visit = func(n ast.Node) bool {
		if err != nil {
			return false
		}
		switch x := n.(type) {
		case *ast.RangeStmt:
			list, ok := x.X.(*ast.CompositeLit)
			if !ok {
				return true
			}
			key := selector(x.Value)
			for _, v := range list.Elts {
				vars[key] = literal(v)
				ast.Inspect(x.Body, visit)
			}
			delete(vars, key)
			return false
		case *ast.CallExpr:
			name := selector(x.Fun)
			if name != "registerRoute" {
				if name == "Handle" || name == "HandleFunc" {
					err = fmt.Errorf("%s: unclassified registration outside registerRoute", fs.Position(x.Pos()))
					return false
				}
				if h[name] != nil && !seen[name] {
					seen[name] = true
					ast.Inspect(h[name], visit)
				}
				return true
			}
			if len(x.Args) != 3 {
				err = fmt.Errorf("%s: unsupported route registration", fs.Position(x.Pos()))
				return false
			}
			p := pattern(x.Args[0], vars)
			aud := selector(x.Args[1])
			handler := x.Args[2]
			guard := ""
			for {
				c, ok := handler.(*ast.CallExpr)
				if !ok || len(c.Args) != 1 {
					break
				}
				guard += selector(c.Fun) + " "
				handler = c.Args[0]
			}
			fn := selector(handler)
			if !strings.HasPrefix(p, "/") || routes[p] != nil || h[fn] == nil || !slices.Contains([]string{"AudienceOwner", "AudienceSignedIn", "AudienceShared", "AudienceChat", "AudiencePublic"}, aud) {
				err = fmt.Errorf("%s: unresolved or duplicate route %q %s %s", fs.Position(x.Pos()), p, aud, fn)
				return false
			}
			r := &route{aud, fn, guard, map[string]map[string]bool{}}
			routes[p] = r
			h.dispatch(r, p, h[fn])
			if len(r.paths) == 0 {
				err = fmt.Errorf("%s: no method guard resolved in %s", p, fn)
			}
		}
		return true
	}
	if h["registerRoutes"] == nil {
		return nil, fmt.Errorf("missing registerRoutes")
	}
	ast.Inspect(h["registerRoutes"], visit)
	return routes, err
}

func (r *route) add(path, verb string) {
	if r.paths[path] == nil {
		r.paths[path] = map[string]bool{}
	}
	r.paths[path][verb] = true
}
func (r *route) record(path string, e ast.Expr) {
	if v := literal(e); v != "" {
		r.add(path, v)
		return
	}
	if name := selector(e); strings.HasPrefix(name, "Method") {
		r.add(path, strings.ToUpper(strings.TrimPrefix(name, "Method")))
	}
}
func (r *route) guardCall(call *ast.CallExpr) {
	guard := selector(call.Fun)
	if strings.HasPrefix(guard, "require") && !strings.Contains(r.guard, guard+" ") {
		r.guard += guard + " "
	}
}

func (r *route) methods(path string, n ast.Node) {
	ast.Inspect(n, func(node ast.Node) bool {
		switch x := node.(type) {
		case *ast.SwitchStmt:
			if selector(x.Tag) == "Method" {
				for _, s := range x.Body.List {
					for _, v := range s.(*ast.CaseClause).List {
						r.record(path, v)
					}
				}
			}
		case *ast.BinaryExpr:
			if x.Op == token.EQL || x.Op == token.NEQ {
				if selector(x.X) == "Method" {
					r.record(path, x.Y)
				} else if selector(x.Y) == "Method" {
					r.record(path, x.X)
				}
			}
		case *ast.CallExpr:
			r.guardCall(x)
		}
		return true
	})
}

// A prefix can contain mutually exclusive branches. Narrow to the branch
// before inspecting the method guard (e.g. DELETE /:id vs POST /:id/resize).
func (h handlers) dispatch(r *route, p string, body *ast.BlockStmt) {
	base := strings.TrimSuffix(p, "/")
	sub := p != base
	if r.handler == "handleChordProxy" {
		r.add(p, "*")
		return
	}
	if r.handler == "handleP4SignIn" {
		if b := h["ProviderRegistry.ServeHTTP"]; b != nil {
			r.methods(p, b)
		}
		return
	}
	path := p
	if sub && strings.HasPrefix(p, "/api/") {
		path += "{id}"
	}
	branch := func(path string, n ast.Node) {
		r.methods(path, n)
		ast.Inspect(n, func(node ast.Node) bool {
			if c, ok := node.(*ast.CallExpr); ok {
				fn := selector(c.Fun)
				if strings.HasPrefix(fn, "handle") && h[fn] != nil {
					r.methods(path, h[fn])
				}
			}
			return true
		})
	}
	for _, stmt := range body.List {
		if sw, ok := stmt.(*ast.SwitchStmt); ok {
			switch r.handler {
			case "handleDurableConversationSubroute", "handleThingsWorkspaces", "handleProviderOAuthAttempt":
				for _, node := range sw.Body.List {
					c := node.(*ast.CaseClause)
					for _, e := range c.List {
						switch r.handler {
						case "handleThingsWorkspaces":
							if suffix := literal(e); strings.HasPrefix(suffix, "/") == sub {
								branch(base+suffix, c)
							}
						case "handleDurableConversationSubroute":
							branch(path+"/"+literal(e), c)
						case "handleProviderOAuthAttempt":
							branch(path+actionSuffix(c), c)
						}
					}
				}
				continue
			}
		}
		if cond, ok := stmt.(*ast.IfStmt); ok {
			ast.Inspect(cond.Cond, func(n ast.Node) bool {
				if c, ok := n.(*ast.CallExpr); ok {
					r.guardCall(c)
				}
				return true
			})
			switch r.handler {
			case "handleMeSignIns", "handleThingsGroups", "handleMCPServers", "handleSchedules", "handleThingsInvites", "handleConfig":
				// The collection and item handlers share a Go function. The first
				// path-specific branch returns; later guards apply to its complement.
				if test := pathTest(cond.Cond); test != "" {
					if test == p {
						branch(path, cond.Body)
						return
					}
					continue
				}
			}
			if sub && (r.handler == "handleTerminalSubroute" || r.handler == "handleThingsGroups" || r.handler == "handleSchedules" || r.handler == "handleDurableConversationSubroute") {
				branch(path+actionSuffix(cond.Cond), cond.Body)
				continue
			}
			if sub && r.handler == "handleMCPServers" {
				path += actionSuffix(cond.Cond)
			}
		}
		branch(path, stmt)
	}
}
func pathTest(e ast.Expr) string {
	if b, ok := e.(*ast.BinaryExpr); ok && b.Op == token.EQL && selector(b.X) == "Path" {
		return literal(b.Y)
	}
	if c, ok := e.(*ast.CallExpr); ok && selector(c.Fun) == "HasPrefix" && selector(c.Args[0]) == "Path" {
		return literal(c.Args[1])
	}
	return ""
}
func actionSuffix(n ast.Node) string {
	suffix := ""
	ast.Inspect(n, func(node ast.Node) bool {
		if cmp, ok := node.(*ast.BinaryExpr); ok {
			if idx, ok := cmp.X.(*ast.IndexExpr); ok && selector(idx.X) == "parts" && literal(cmp.Y) != "" {
				suffix = "/" + literal(cmp.Y)
			}
		}
		return true
	})
	return suffix
}

func (routes registry) check(req request) error {
	// Do not let the public shell's / fallback satisfy an unknown API call.
	r := routes[req.path]
	if r == nil {
		// A pattern for one item's part wins over the prefix it lies under, as in the server's mux.
		for path, candidate := range routes {
			if strings.Contains(path, "{id}") && matchItem(path, req.path) {
				r = candidate
			}
		}
	}
	if r == nil {
		longest := 1
		for prefix, candidate := range routes {
			if len(prefix) > longest && strings.HasSuffix(prefix, "/") && strings.HasPrefix(req.path, prefix) {
				longest = len(prefix)
				r = candidate
			}
		}
	}
	if r != nil {
		methods := r.paths[req.path]
		if !strings.HasPrefix(req.path, "/api/") && methods == nil {
			for k, m := range r.paths {
				if k != "/" && strings.HasSuffix(k, "/") && strings.HasPrefix(req.path, k) {
					methods = m
				}
			}
		}
		if methods == nil {
			for path, m := range r.paths {
				if strings.Contains(path, "{id}") && matchItem(path, req.path) {
					methods = m
					break
				}
			}
		}
		if methods[req.method] || methods["*"] {
			return nil
		}
		if len(methods) > 0 {
			return fmt.Errorf("%s: %s %s: %s accepts %v", req.file, req.method, req.path, r.handler, slices.Sorted(maps.Keys(methods)))
		}
	}
	return fmt.Errorf("%s: missing route for %s %s", req.file, req.method, req.path)
}
func matchItem(pattern, path string) bool {
	a, b, ok := strings.Cut(pattern, "{id}")
	if !ok || !strings.HasPrefix(path, a) || !strings.HasSuffix(path, b) || len(path) <= len(a)+len(b) {
		return false
	}
	return !strings.Contains(path[len(a):len(path)-len(b)], "/")
}
