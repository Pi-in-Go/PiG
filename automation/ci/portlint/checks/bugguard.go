// SPDX-License-Identifier: MIT

package checks

import (
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var sqlBoundLimitRe = regexp.MustCompile(`(?i)\bLIMIT\s+\?`)

// SQLBoundLimit flags SQL string literals containing a bare LIMIT ? bound parameter.
var SQLBoundLimit = newCheck("sqlboundlimit",
	"SQL string literal with bare LIMIT ? bound parameter: use LIMIT +? to prevent SQLite query-planner skew",
	Med, "BF-0094243",
	func(p *Pass) {
		p.Inspect.Preorder([]ast.Node{(*ast.BasicLit)(nil)}, func(n ast.Node) {
			lit := n.(*ast.BasicLit)
			if lit.Kind != token.STRING || p.IsTest(lit.Pos()) {
				return
			}
			if s, ok := StringLit(lit); ok && sqlBoundLimitRe.MatchString(s) {
				p.Reportf(lit.Pos(), "SQL LIMIT ? uses a bare bound parameter; use LIMIT +? to avoid query-planner skew")
			}
		})
	})

// JSCaseFold flags strings.ToUpper and strings.ToLower in files ported from TypeScript.
var JSCaseFold = newCheck("jscasefold",
	"strings.ToUpper or strings.ToLower in a file ported from TypeScript: Go Unicode case folding differs from JS toUpperCase/toLowerCase",
	Med, "BF-1fcf017",
	func(p *Pass) {
		if strings.HasSuffix(p.Pkg.Path(), "/internal/jsstring") {
			return
		}
		p.Inspect.Preorder([]ast.Node{(*ast.CallExpr)(nil)}, func(n ast.Node) {
			call := n.(*ast.CallExpr)
			if p.IsTest(call.Pos()) || !p.isPortFile(call.Pos()) {
				return
			}
			if p.IsFunc(call, "strings", "ToUpper") {
				p.Reportf(call.Pos(), "strings.ToUpper uses Go Unicode case folding in a ported file; use jsstring.ToUpper")
			} else if p.IsFunc(call, "strings", "ToLower") {
				p.Reportf(call.Pos(), "strings.ToLower uses Go Unicode case folding in a ported file; use jsstring.ToLower")
			}
		})
	})

var defaultHTTPFuncs = map[string]bool{
	"Get":      true,
	"Post":     true,
	"PostForm": true,
	"Head":     true,
}

// HTTPDefaultClient flags http.DefaultClient and package-level http.Get/Post/PostForm/Head calls.
var HTTPDefaultClient = newCheck("httpdefaultclient",
	"http.DefaultClient or package-level http.Get/Post/PostForm/Head in production code: lacks timeout and context cancellation",
	High, "bug-ledger: http.DefaultClient / http.Get without timeout or context",
	func(p *Pass) {
		p.Inspect.Preorder([]ast.Node{(*ast.CallExpr)(nil), (*ast.SelectorExpr)(nil)}, func(n ast.Node) {
			if p.IsTest(n.Pos()) {
				return
			}
			switch n := n.(type) {
			case *ast.CallExpr:
				fn := p.Callee(n)
				if fn == nil || fn.Pkg() == nil || fn.Pkg().Path() != "net/http" || !defaultHTTPFuncs[fn.Name()] {
					return
				}
				sig, _ := fn.Type().(*types.Signature)
				if sig != nil && sig.Recv() == nil {
					p.Reportf(n.Pos(), "http.%s uses http.DefaultClient without timeout or context; use an explicit *http.Client with a Timeout", fn.Name())
				}
			case *ast.SelectorExpr:
				v, ok := p.TypesInfo.Uses[n.Sel].(*types.Var)
				if ok && v.Pkg() != nil && v.Pkg().Path() == "net/http" && v.Name() == "DefaultClient" {
					p.Reportf(n.Pos(), "http.DefaultClient has no timeout; construct an explicit *http.Client with a Timeout")
				}
			}
		})
	})

// UnboundedReadAll flags io.ReadAll(x.Body) on HTTP responses or io.ReadCloser fields without a size bound.
var UnboundedReadAll = newCheck("unboundedreadall",
	"io.ReadAll on an HTTP response or io.ReadCloser Body without io.LimitReader or http.MaxBytesReader",
	High, "bug-ledger: unbounded io.ReadAll on HTTP response bodies",
	func(p *Pass) {
		p.Inspect.WithStack([]ast.Node{(*ast.CallExpr)(nil)}, func(n ast.Node, push bool, stack []ast.Node) bool {
			if !push || p.IsTest(n.Pos()) {
				return true
			}
			call := n.(*ast.CallExpr)
			if len(call.Args) != 1 || (!p.IsFunc(call, "io", "ReadAll") && !p.IsFunc(call, "io/ioutil", "ReadAll")) {
				return true
			}
			sel, ok := wrappedReader(call.Args[0]).(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Body" {
				return true
			}
			xType := p.TypesInfo.TypeOf(sel.X)
			bodyType := p.TypesInfo.TypeOf(sel)
			isHTTPResp := xType != nil && NamedIs(xType, "net/http", "Response")
			isReadCloser := bodyType != nil && NamedIs(bodyType, "io", "ReadCloser")
			if !isHTTPResp && !isReadCloser {
				return true
			}
			if bodyBoundedInFunc(p, stack, sel, call.Pos()) {
				return true
			}
			p.Reportf(call.Pos(), "unbounded io.ReadAll on .Body; wrap with io.LimitReader or http.MaxBytesReader")
			return true
		})
	})

// wrappedReader is the reader inside a struct literal with that one field: such a wrapper has no field for a size limit.
// Any other expression is returned without its parentheses.
func wrappedReader(arg ast.Expr) ast.Expr {
	arg = ast.Unparen(arg)
	lit, ok := arg.(*ast.CompositeLit)
	if !ok || len(lit.Elts) != 1 {
		return arg
	}
	if field, ok := lit.Elts[0].(*ast.KeyValueExpr); ok {
		return ast.Unparen(field.Value)
	}
	return ast.Unparen(lit.Elts[0])
}

// bodyBoundedInFunc reports whether an enclosing function body reassigns x.Body using
// http.MaxBytesReader or io.LimitReader before readPos.
func bodyBoundedInFunc(p *Pass, stack []ast.Node, sel *ast.SelectorExpr, readPos token.Pos) bool {
	id, ok := ast.Unparen(sel.X).(*ast.Ident)
	if !ok {
		return false
	}
	obj := p.TypesInfo.Uses[id]
	if obj == nil {
		return false
	}
	var body *ast.BlockStmt
	for _, s := range slices.Backward(stack) {
		switch fn := s.(type) {
		case *ast.FuncDecl:
			body = fn.Body
		case *ast.FuncLit:
			body = fn.Body
		}
		if body != nil {
			break
		}
	}
	if body == nil {
		return false
	}
	bounded := false
	ast.Inspect(body, func(n ast.Node) bool {
		if bounded || n == nil || n.Pos() >= readPos {
			return false
		}
		assign, ok := n.(*ast.AssignStmt)
		if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != len(assign.Rhs) {
			return true
		}
		for i, lhs := range assign.Lhs {
			ls, ok := ast.Unparen(lhs).(*ast.SelectorExpr)
			if !ok || ls.Sel.Name != "Body" {
				continue
			}
			lid, ok := ast.Unparen(ls.X).(*ast.Ident)
			if !ok || p.TypesInfo.Uses[lid] != obj {
				continue
			}
			rhs, ok := ast.Unparen(assign.Rhs[i]).(*ast.CallExpr)
			if ok && (p.IsFunc(rhs, "net/http", "MaxBytesReader") || p.IsFunc(rhs, "io", "LimitReader")) {
				bounded = true
				return false
			}
		}
		return true
	})
	return bounded
}

// RuneCountWidth flags utf8.RuneCountInString and utf8.RuneCount in TUI files where terminal cell width is needed.
var RuneCountWidth = newCheck("runecountwidth",
	"utf8.RuneCountInString or utf8.RuneCount in TUI code: rune count is not terminal display width for wide CJK/emoji or combining marks",
	Med, "bug-ledger: utf8.RuneCountInString used as terminal display width",
	func(p *Pass) {
		p.Inspect.Preorder([]ast.Node{(*ast.CallExpr)(nil)}, func(n ast.Node) {
			call := n.(*ast.CallExpr)
			if p.IsTest(call.Pos()) || !isTUIFile(p, call.Pos()) {
				return
			}
			if p.IsFunc(call, "unicode/utf8", "RuneCountInString") {
				p.Reportf(call.Pos(), "utf8.RuneCountInString counts runes, not terminal display width; use display width or add //portlint:allow runecountwidth <reason>")
			} else if p.IsFunc(call, "unicode/utf8", "RuneCount") {
				p.Reportf(call.Pos(), "utf8.RuneCount counts runes, not terminal display width; use display width or add //portlint:allow runecountwidth <reason>")
			}
		})
	})

func isTUIFile(p *Pass, pos token.Pos) bool {
	pkgPath := p.Pkg.Path()
	if strings.HasSuffix(pkgPath, "/tui") || strings.Contains(pkgPath, "/tui/") || pkgPath == "runecountwidth" {
		return true
	}
	if strings.Contains(filepath.ToSlash(p.Fset.Position(pos).Filename), "testdata/src/runecountwidth") {
		return true
	}
	f := p.fileOf(pos)
	if f == nil {
		return false
	}
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			if strings.HasPrefix(c.Text, "// Ports packages/tui/") || strings.HasPrefix(c.Text, "//Ports packages/tui/") {
				return true
			}
		}
	}
	return false
}
