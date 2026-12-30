// Command backpressure enforces mechanical SRE/QA AST backpressure invariants
// over Go source trees using only the Go standard library (go/parser + go/ast).
//
// Rules:
//  1. no-raw-cmd-exec:
//     Forbids raw exec.Command("cmd"|"cmd.exe", ...) / exec.CommandContext(..., "cmd"|"cmd.exe", ...)
//     unless SysProcAttr.CmdLine is configured on the command in the enclosing function
//     or an explicit `//backpressure:allow <justification>` directive is present.
//  2. no-direct-auth-json-write:
//     Forbids direct os.WriteFile(..., "auth.json", ...) outside approved
//     ai.NewAuthStorage or migration files (or `//backpressure:allow <justification>`).
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Finding is a single backpressure lint violation.
type Finding struct {
	Pos     token.Position
	Rule    string
	Message string
}

func (f Finding) String() string {
	return fmt.Sprintf("%s:%d:%d: [%s] %s", f.Pos.Filename, f.Pos.Line, f.Pos.Column, f.Rule, f.Message)
}

func main() {
	patterns := os.Args[1:]
	if len(patterns) == 0 {
		patterns = []string{"./internal/..."}
	}
	findings, err := CheckPatterns(patterns)
	if err != nil {
		fmt.Fprintf(os.Stderr, "backpressure: %v\n", err)
		os.Exit(2)
	}
	for _, f := range findings {
		fmt.Fprintln(os.Stderr, f.String())
	}
	if len(findings) > 0 {
		os.Exit(1)
	}
}

// CheckPatterns expands Go-style path patterns (supporting `/...` recursion)
// and returns all backpressure violations across non-test `.go` files.
func CheckPatterns(patterns []string) ([]Finding, error) {
	files, err := collectGoFiles(patterns)
	if err != nil {
		return nil, err
	}
	var all []Finding
	for _, file := range files {
		ff, err := CheckFile(file)
		if err != nil {
			return nil, err
		}
		all = append(all, ff...)
	}
	return all, nil
}

func collectGoFiles(patterns []string) ([]string, error) {
	seen := make(map[string]struct{})
	var files []string
	addFile := func(p string) {
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return
		}
		clean := filepath.Clean(p)
		if _, ok := seen[clean]; ok {
			return
		}
		seen[clean] = struct{}{}
		files = append(files, clean)
	}

	for _, pat := range patterns {
		recursive := false
		root := pat
		if pat == "..." || pat == "./..." {
			recursive = true
			root = "."
		} else if strings.HasSuffix(pat, "/...") {
			recursive = true
			root = strings.TrimSuffix(pat, "/...")
			if root == "" {
				root = "."
			}
		}

		info, err := os.Stat(root)
		if err != nil {
			return nil, fmt.Errorf("stat %q: %w", root, err)
		}
		if !info.IsDir() {
			addFile(root)
			continue
		}

		if !recursive {
			entries, err := os.ReadDir(root)
			if err != nil {
				return nil, fmt.Errorf("readdir %q: %w", root, err)
			}
			for _, e := range entries {
				if !e.IsDir() {
					addFile(filepath.Join(root, e.Name()))
				}
			}
			continue
		}

		err = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				name := d.Name()
				if p != root && (name == ".git" || name == "node_modules" || name == "dist" || name == "testdata" || name == "vendor") {
					return filepath.SkipDir
				}
				return nil
			}
			addFile(p)
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("walk %q: %w", root, err)
		}
	}
	return files, nil
}

// CheckFile parses and inspects a single Go source file.
func CheckFile(filename string) ([]Finding, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, nil, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", filename, err)
	}
	return checkAST(fset, file, filename), nil
}

func checkAST(fset *token.FileSet, file *ast.File, filename string) []Finding {
	execAliases := map[string]bool{}
	osAliases := map[string]bool{}
	for _, imp := range file.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		alias := ""
		if imp.Name != nil {
			alias = imp.Name.Name
		}
		switch importPath {
		case "os/exec":
			if alias == "" {
				execAliases["exec"] = true
			} else if alias != "_" && alias != "." {
				execAliases[alias] = true
			}
		case "os":
			if alias == "" {
				osAliases["os"] = true
			} else if alias != "_" && alias != "." {
				osAliases[alias] = true
			}
		}
	}

	approvedAuthFile := isApprovedAuthFile(filename)
	var findings []Finding

	inspectBody := func(body *ast.BlockStmt) {
		if body == nil {
			return
		}
		authPathVars := collectAuthPathVars(body)
		usesAuthStorage := callsNewAuthStorage(body)
		cmdLineVars := collectCmdLineVars(body)

		// Track assignment targets of exec.Command calls so we know which variable holds the *exec.Cmd.
		callAssignTarget := make(map[*ast.CallExpr]string)
		ast.Inspect(body, func(n ast.Node) bool {
			switch stmt := n.(type) {
			case *ast.AssignStmt:
				for i, rhs := range stmt.Rhs {
					call, ok := rhs.(*ast.CallExpr)
					if !ok || i >= len(stmt.Lhs) {
						continue
					}
					if id, ok := stmt.Lhs[i].(*ast.Ident); ok {
						callAssignTarget[call] = id.Name
					}
				}
			case *ast.ValueSpec:
				for i, val := range stmt.Values {
					call, ok := val.(*ast.CallExpr)
					if !ok || i >= len(stmt.Names) {
						continue
					}
					callAssignTarget[call] = stmt.Names[i].Name
				}
			}
			return true
		})

		ast.Inspect(body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkgIdent, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}

			// Rule 1: no-raw-cmd-exec
			if execAliases[pkgIdent.Name] && (sel.Sel.Name == "Command" || sel.Sel.Name == "CommandContext") {
				argIdx := 0
				if sel.Sel.Name == "CommandContext" {
					argIdx = 1
				}
				if len(call.Args) > argIdx {
					if exe, ok := stringLiteral(call.Args[argIdx]); ok && isCmdExe(exe) {
						targetVar := callAssignTarget[call]
						hasCmdLine := targetVar != "" && cmdLineVars[targetVar]
						if !hasCmdLine && !hasAllowDirective(fset, file, call.Pos()) {
							findings = append(findings, Finding{
								Pos:     fset.Position(call.Pos()),
								Rule:    "no-raw-cmd-exec",
								Message: fmt.Sprintf("raw %s.%s(%q, ...) without SysProcAttr.CmdLine; set SysProcAttr.CmdLine or add //backpressure:allow <justification>", pkgIdent.Name, sel.Sel.Name, exe),
							})
						}
					}
				}
			}

			// Rule 2: no-direct-auth-json-write
			if osAliases[pkgIdent.Name] && sel.Sel.Name == "WriteFile" && len(call.Args) >= 1 {
				if !approvedAuthFile && !usesAuthStorage && exprTargetsAuthJSON(call.Args[0], authPathVars) {
					if !hasAllowDirective(fset, file, call.Pos()) {
						findings = append(findings, Finding{
							Pos:     fset.Position(call.Pos()),
							Rule:    "no-direct-auth-json-write",
							Message: "direct os.WriteFile to auth.json outside approved ai.NewAuthStorage or migration files; route through ai.NewAuthStorage or add //backpressure:allow <justification>",
						})
					}
				}
			}

			return true
		})
	}

	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			inspectBody(d.Body)
		}
	}
	return findings
}

func isCmdExe(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	return lower == "cmd" || lower == "cmd.exe"
}

func isApprovedAuthFile(filename string) bool {
	lower := strings.ToLower(filepath.ToSlash(filename))
	base := filepath.Base(lower)
	return strings.Contains(base, "auth_storage") ||
		strings.Contains(base, "authstorage") ||
		strings.Contains(base, "migrate") ||
		strings.Contains(base, "migration")
}

func callsNewAuthStorage(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "NewAuthStorage" {
			found = true
			return false
		}
		return true
	})
	return found
}

// collectCmdLineVars finds variable names in body that have SysProcAttr.CmdLine assigned.
func collectCmdLineVars(body *ast.BlockStmt) map[string]bool {
	vars := make(map[string]bool)
	ast.Inspect(body, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for i, lhs := range assign.Lhs {
			if i >= len(assign.Rhs) {
				continue
			}
			// Case A: cmd.SysProcAttr.CmdLine = ...
			if sel, ok := lhs.(*ast.SelectorExpr); ok && sel.Sel.Name == "CmdLine" {
				if inner, ok := sel.X.(*ast.SelectorExpr); ok && inner.Sel.Name == "SysProcAttr" {
					if id, ok := inner.X.(*ast.Ident); ok {
						vars[id.Name] = true
					}
				}
			}
			// Case B: cmd.SysProcAttr = &syscall.SysProcAttr{..., CmdLine: ...}
			if sel, ok := lhs.(*ast.SelectorExpr); ok && sel.Sel.Name == "SysProcAttr" {
				if id, ok := sel.X.(*ast.Ident); ok && compositeHasKey(assign.Rhs[i], "CmdLine") {
					vars[id.Name] = true
				}
			}
		}
		return true
	})
	return vars
}

func compositeHasKey(expr ast.Expr, key string) bool {
	if u, ok := expr.(*ast.UnaryExpr); ok && u.Op == token.AND {
		expr = u.X
	}
	cl, ok := expr.(*ast.CompositeLit)
	if !ok {
		return false
	}
	for _, elt := range cl.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			if id, ok := kv.Key.(*ast.Ident); ok && id.Name == key {
				return true
			}
		}
	}
	return false
}

// collectAuthPathVars tracks local variables assigned a path referencing auth.json.
func collectAuthPathVars(body *ast.BlockStmt) map[string]bool {
	vars := make(map[string]bool)
	ast.Inspect(body, func(n ast.Node) bool {
		switch stmt := n.(type) {
		case *ast.AssignStmt:
			for i, rhs := range stmt.Rhs {
				if i < len(stmt.Lhs) {
					if id, ok := stmt.Lhs[i].(*ast.Ident); ok && exprTargetsAuthJSON(rhs, vars) {
						vars[id.Name] = true
					}
				}
			}
		case *ast.ValueSpec:
			for i, val := range stmt.Values {
				if i < len(stmt.Names) && exprTargetsAuthJSON(val, vars) {
					vars[stmt.Names[i].Name] = true
				}
			}
		}
		return true
	})
	return vars
}

func exprTargetsAuthJSON(expr ast.Expr, authVars map[string]bool) bool {
	if expr == nil {
		return false
	}
	if s, ok := stringLiteral(expr); ok {
		return isAuthJSONLiteral(s)
	}
	if id, ok := expr.(*ast.Ident); ok {
		return authVars[id.Name]
	}
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if found {
			return false
		}
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if s, err := strconv.Unquote(lit.Value); err == nil && isAuthJSONLiteral(s) {
				found = true
				return false
			}
		}
		if id, ok := n.(*ast.Ident); ok && authVars[id.Name] {
			found = true
			return false
		}
		return true
	})
	return found
}

func isAuthJSONLiteral(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	return lower == "auth.json" || strings.HasSuffix(lower, "/auth.json") || strings.HasSuffix(lower, `\auth.json`)
}

func stringLiteral(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	return s, true
}

// hasAllowDirective checks whether a `//backpressure:allow <justification>`
// comment appears on the same line or the immediately preceding line.
func hasAllowDirective(fset *token.FileSet, file *ast.File, pos token.Pos) bool {
	targetLine := fset.Position(pos).Line
	for _, cg := range file.Comments {
		for _, c := range cg.List {
			cLine := fset.Position(c.Pos()).Line
			if cLine != targetLine && cLine != targetLine-1 {
				continue
			}
			text := strings.TrimSpace(strings.TrimPrefix(c.Text, "//"))
			if strings.HasPrefix(text, "backpressure:allow") {
				justification := strings.TrimSpace(strings.TrimPrefix(text, "backpressure:allow"))
				if justification != "" {
					return true
				}
			}
		}
	}
	return false
}
