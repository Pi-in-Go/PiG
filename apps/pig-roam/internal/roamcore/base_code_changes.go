// This file ports upstream apps/p4/src/base-code-changes.ts: comparing base
// files by their emitted code rather than raw bytes so edits to comments,
// whitespace, or erased TypeScript types do not trigger "restart needed",
// while module syntax changes (e.g. `import` -> `import type`), code edits,
// missing files, and files still being hashed count as changed.
package roamcore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
)

// CodeHasher hashes the normalized code of data at path.
type CodeHasher func(ctx context.Context, path string, data []byte) (string, error)

// BaseCodeChangesOptions configures BaseCodeChanges.
type BaseCodeChangesOptions struct {
	// CodeOf overrides how code is hashed (defaults to CodeOf).
	CodeOf CodeHasher
}

type hashedCode struct {
	bytesHash string
	codeHash  string
}

type codeEntry struct {
	hasCode bool
	code    string
}

type pendingSet struct {
	paths map[string]struct{}
}

// BaseCodeChanges tracks the code hashes of recorded base inputs and filters
// Chord's changed base file list down to files whose code actually changed
// (upstream apps/p4/src/base-code-changes.ts:25).
type BaseCodeChanges struct {
	mu        sync.Mutex
	recorded  map[string]map[string]codeEntry // realPath -> bytesHash -> codeEntry
	seen      map[string]hashedCode           // realPath -> last compared bytes/code hash
	pending   map[*pendingSet]struct{}
	resolving int
	records   int
	codeOf    CodeHasher
}

// NewBaseCodeChanges creates a BaseCodeChanges comparator.
func NewBaseCodeChanges(opts ...BaseCodeChangesOptions) *BaseCodeChanges {
	hasher := CodeOf
	if len(opts) > 0 && opts[0].CodeOf != nil {
		hasher = opts[0].CodeOf
	}
	return &BaseCodeChanges{
		recorded: make(map[string]map[string]codeEntry),
		seen:     make(map[string]hashedCode),
		pending:  make(map[*pendingSet]struct{}),
		codeOf:   hasher,
	}
}

// Records returns how many base records have finished hashing.
func (b *BaseCodeChanges) Records() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.records
}

// Record hashes the code of each file in inputs (map[path]bytesHash) while the
// file still matches its recorded bytes hash, then calls onRecorded. While
// resolving or hashing, affected files count as changed in Changed() without
// blocking.
func (b *BaseCodeChanges) Record(ctx context.Context, inputs map[string]string, onRecorded func()) error {
	b.mu.Lock()
	b.resolving++
	b.mu.Unlock()

	resolved := make(map[string]string, len(inputs))
	func() {
		defer func() {
			b.mu.Lock()
			b.resolving--
			b.mu.Unlock()
		}()
		for file, hash := range inputs {
			if hasNodeModulesSegment(file) {
				continue
			}
			realPath, err := filepath.EvalSymlinks(file)
			if err != nil {
				continue
			}
			resolved[realPath] = hash
		}
	}()

	pset := &pendingSet{paths: make(map[string]struct{}, len(resolved))}
	for p := range resolved {
		pset.paths[p] = struct{}{}
	}

	b.mu.Lock()
	b.pending[pset] = struct{}{}
	b.mu.Unlock()

	defer func() {
		b.mu.Lock()
		delete(b.pending, pset)
		b.records++
		b.mu.Unlock()
		if onRecorded != nil {
			onRecorded()
		}
	}()

	for realPath, hash := range resolved {
		b.mu.Lock()
		codes, ok := b.recorded[realPath]
		if !ok {
			codes = make(map[string]codeEntry)
			b.recorded[realPath] = codes
		}
		_, already := codes[hash]
		b.mu.Unlock()
		if already {
			continue
		}

		data, err := os.ReadFile(realPath)
		var entry codeEntry
		if err == nil && BytesHash(data) == hash {
			code, err := b.code(ctx, realPath, data)
			if err == nil {
				entry = codeEntry{hasCode: true, code: code}
			}
		}

		b.mu.Lock()
		codes = b.recorded[realPath]
		if codes == nil {
			codes = make(map[string]codeEntry)
			b.recorded[realPath] = codes
		}
		codes[hash] = entry
		b.mu.Unlock()
	}
	return nil
}

// Changed returns the subset of named (real paths) that are currently being
// hashed or whose code on disk differs from any recorded base input. Never
// waits for an in-flight Record.
func (b *BaseCodeChanges) Changed(ctx context.Context, named []string) ([]string, error) {
	out := make([]string, 0, len(named))
	for _, p := range named {
		if b.hashing(p) {
			out = append(out, p)
			continue
		}
		changed, err := b.codeChanged(ctx, p)
		if err != nil {
			return nil, err
		}
		if changed {
			out = append(out, p)
		}
	}
	return out, nil
}

func (b *BaseCodeChanges) hashing(realPath string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.resolving > 0 {
		return true
	}
	for pset := range b.pending {
		if _, ok := pset.paths[realPath]; ok {
			return true
		}
	}
	return false
}

func (b *BaseCodeChanges) codeChanged(ctx context.Context, realPath string) (bool, error) {
	b.mu.Lock()
	codes, ok := b.recorded[realPath]
	if !ok {
		b.mu.Unlock()
		return true, nil
	}
	snapshot := make([]codeEntry, 0, len(codes))
	for _, e := range codes {
		snapshot = append(snapshot, e)
	}
	b.mu.Unlock()

	data, err := os.ReadFile(realPath)
	if err != nil {
		return true, nil
	}
	code, err := b.code(ctx, realPath, data)
	if err != nil {
		return false, err
	}
	for _, rec := range snapshot {
		if !rec.hasCode || rec.code != code {
			return true, nil
		}
	}
	return false, nil
}

func (b *BaseCodeChanges) code(ctx context.Context, realPath string, data []byte) (string, error) {
	bh := BytesHash(data)
	b.mu.Lock()
	if s, ok := b.seen[realPath]; ok && s.bytesHash == bh {
		b.mu.Unlock()
		return s.codeHash, nil
	}
	b.mu.Unlock()

	codeHash, err := b.codeOf(ctx, realPath, data)
	if err != nil {
		return "", err
	}
	b.mu.Lock()
	b.seen[realPath] = hashedCode{bytesHash: bh, codeHash: codeHash}
	b.mu.Unlock()
	return codeHash, nil
}

// CodeLoaders maps file extensions whose code is compared to their loader name
// (upstream apps/p4/src/base-code-changes.ts:132-143).
var CodeLoaders = map[string]string{
	".ts":   "ts",
	".mts":  "ts",
	".cts":  "ts",
	".tsx":  "tsx",
	".js":   "js",
	".mjs":  "js",
	".cjs":  "js",
	".jsx":  "jsx",
	".css":  "css",
	".json": "json",
}

// BytesHash computes the lowercase hex SHA-256 hash of data.
func BytesHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// CodeOf hashes the normalized code of data at path (upstream codeOf):
// whitespace minified, comments dropped, erased TypeScript types stripped,
// module syntax kept verbatim (an `import` turned into `import type` changes
// the hash). Files with unknown extensions or unparseable syntax fall back to
// "bytes:<sha256>".
func CodeOf(_ context.Context, path string, data []byte) (string, error) {
	loader, ok := CodeLoaders[strings.ToLower(filepath.Ext(path))]
	if !ok {
		return "bytes:" + BytesHash(data), nil
	}
	switch loader {
	case "json":
		var buf bytes.Buffer
		if err := json.Compact(&buf, data); err != nil {
			return "bytes:" + BytesHash(data), nil
		}
		return "code:" + BytesHash(buf.Bytes()), nil
	case "css":
		norm, ok := normalizeCSS(data)
		if !ok {
			return "bytes:" + BytesHash(data), nil
		}
		return "code:" + BytesHash(norm), nil
	default:
		isTS := loader == "ts" || loader == "tsx"
		norm, ok := normalizeJSTS(string(data), isTS)
		if !ok {
			return "bytes:" + BytesHash(data), nil
		}
		return "code:" + BytesHash([]byte(norm)), nil
	}
}

func hasNodeModulesSegment(p string) bool {
	cleaned := filepath.ToSlash(filepath.Clean(p))
	for _, seg := range strings.Split(cleaned, "/") {
		if seg == "node_modules" {
			return true
		}
	}
	return false
}

func normalizeCSS(data []byte) ([]byte, bool) {
	s := string(data)
	var out strings.Builder
	out.Grow(len(s))
	i := 0
	lastSpace := false
	for i < len(s) {
		ch := s[i]
		if ch == '/' && i+1 < len(s) && s[i+1] == '*' {
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return nil, false
			}
			i = i + 2 + end + 2
			continue
		}
		if ch == '"' || ch == '\'' {
			quote := ch
			out.WriteByte(ch)
			i++
			closed := false
			for i < len(s) {
				c := s[i]
				out.WriteByte(c)
				i++
				if c == '\\' && i < len(s) {
					out.WriteByte(s[i])
					i++
					continue
				}
				if c == quote {
					closed = true
					break
				}
			}
			if !closed {
				return nil, false
			}
			lastSpace = false
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\f' {
			if out.Len() > 0 && !lastSpace {
				out.WriteByte(' ')
				lastSpace = true
			}
			i++
			continue
		}
		out.WriteByte(ch)
		lastSpace = false
		i++
	}
	return []byte(strings.TrimSpace(out.String())), true
}

type jsTokKind int

const (
	tokIdent jsTokKind = iota
	tokNumber
	tokString
	tokPunct
)

type jsTok struct {
	kind jsTokKind
	val  string
}

// normalizeJSTS tokenizes JS/TS, drops comments, strips erased TS type syntax
// (while preserving `verbatimModuleSyntax` so `import type` is dropped and
// value `import` is kept), validates basic balanced delimiters, and emits a
// whitespace-minified canonical token stream.
func normalizeJSTS(src string, isTS bool) (string, bool) {
	toks, ok := lexJSTS(src)
	if !ok {
		return "", false
	}
	if !checkBasicJSSyntax(toks) {
		return "", false
	}
	if isTS {
		toks = stripTSTypes(toks)
	}
	var out strings.Builder
	var prev jsTok
	hasPrev := false
	for _, t := range toks {
		if hasPrev && needsSpaceBetween(prev, t) {
			out.WriteByte(' ')
		}
		out.WriteString(t.val)
		prev = t
		hasPrev = true
	}
	return out.String(), true
}

func lexJSTS(src string) ([]jsTok, bool) {
	var toks []jsTok
	i := 0
	n := len(src)
	for i < n {
		c := src[i]
		// Whitespace.
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' || c == '\v' {
			i++
			continue
		}
		// Line comment.
		if c == '/' && i+1 < n && src[i+1] == '/' {
			i += 2
			for i < n && src[i] != '\n' {
				i++
			}
			continue
		}
		// Block comment.
		if c == '/' && i+1 < n && src[i+1] == '*' {
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				return nil, false
			}
			i = i + 2 + end + 2
			continue
		}
		// Quoted string or template literal.
		if c == '"' || c == '\'' || c == '`' {
			quote := c
			start := i
			i++
			closed := false
			for i < n {
				ch := src[i]
				if ch == '\\' && i+1 < n {
					i += 2
					continue
				}
				if ch == quote {
					i++
					closed = true
					break
				}
				if quote != '`' && ch == '\n' {
					return nil, false
				}
				i++
			}
			if !closed {
				return nil, false
			}
			toks = append(toks, jsTok{kind: tokString, val: src[start:i]})
			continue
		}
		// Number literal.
		if c >= '0' && c <= '9' {
			start := i
			i++
			for i < n && (isIdentPart(src[i]) || src[i] == '.') {
				i++
			}
			toks = append(toks, jsTok{kind: tokNumber, val: src[start:i]})
			continue
		}
		// Identifier / keyword.
		if isIdentStart(c) {
			start := i
			i++
			for i < n && isIdentPart(src[i]) {
				i++
			}
			toks = append(toks, jsTok{kind: tokIdent, val: src[start:i]})
			continue
		}
		// Multi-char operators.
		if i+2 < n {
			tri := src[i : i+3]
			if tri == "===" || tri == "!==" || tri == "..." || tri == ">>>" || tri == "??=" || tri == "&&=" || tri == "||=" {
				toks = append(toks, jsTok{kind: tokPunct, val: tri})
				i += 3
				continue
			}
		}
		if i+1 < n {
			di := src[i : i+2]
			switch di {
			case "=>", "==", "!=", "<=", ">=", "&&", "||", "??", "?.", "++", "--", "+=", "-=", "*=", "/=", "%=", "**", "<<", ">>":
				toks = append(toks, jsTok{kind: tokPunct, val: di})
				i += 2
				continue
			}
		}
		toks = append(toks, jsTok{kind: tokPunct, val: src[i : i+1]})
		i++
	}
	return toks, true
}

func checkBasicJSSyntax(toks []jsTok) bool {
	var stack []byte
	for i, t := range toks {
		if t.kind != tokPunct {
			continue
		}
		switch t.val {
		case "(", "{", "[":
			stack = append(stack, t.val[0])
		case ")", "}", "]":
			if len(stack) == 0 {
				return false
			}
			top := stack[len(stack)-1]
			if (t.val == ")" && top != '(') || (t.val == "}" && top != '{') || (t.val == "]" && top != '[') {
				return false
			}
			stack = stack[:len(stack)-1]
		case "=":
			// Catch incomplete assignments like `export const part = ;`.
			if i+1 >= len(toks) || (toks[i+1].kind == tokPunct && (toks[i+1].val == ";" || toks[i+1].val == ")" || toks[i+1].val == "}")) {
				return false
			}
		}
	}
	return len(stack) == 0
}

// stripTSTypes removes common erased TypeScript constructs (type-only imports,
// `type` aliases, `interface` declarations, parameter/variable/return type
// annotations, and `as Type` assertions) while keeping runtime code intact.
func stripTSTypes(toks []jsTok) []jsTok {
	out := make([]jsTok, 0, len(toks))
	n := len(toks)
	i := 0
	for i < n {
		t := toks[i]
		// `import type ... ;` -> completely erased under verbatimModuleSyntax.
		if t.kind == tokIdent && t.val == "import" && i+1 < n && toks[i+1].kind == tokIdent && toks[i+1].val == "type" {
			i += 2
			for i < n && !(toks[i].kind == tokPunct && toks[i].val == ";") {
				if toks[i].kind == tokString {
					i++
					if i < n && toks[i].kind == tokPunct && toks[i].val == ";" {
						i++
					}
					break
				}
				i++
			}
			continue
		}
		// `export type Foo = ...;` or `export interface Foo { ... }`
		if t.kind == tokIdent && t.val == "export" && i+1 < n && toks[i+1].kind == tokIdent &&
			(toks[i+1].val == "type" || toks[i+1].val == "interface") {
			if toks[i+1].val == "interface" {
				i = skipInterfaceDecl(toks, i+1)
				continue
			}
			if i+2 < n && toks[i+2].kind == tokIdent {
				i = skipTypeAlias(toks, i+1)
				continue
			}
		}
		// Standalone `interface Foo { ... }`
		if t.kind == tokIdent && t.val == "interface" && (len(out) == 0 || isStmtBoundary(out[len(out)-1])) {
			i = skipInterfaceDecl(toks, i)
			continue
		}
		// Standalone `type Foo = ...;`
		if t.kind == tokIdent && t.val == "type" && (len(out) == 0 || isStmtBoundary(out[len(out)-1])) &&
			i+2 < n && toks[i+1].kind == tokIdent && (toks[i+2].val == "=" || toks[i+2].val == "<") {
			i = skipTypeAlias(toks, i)
			continue
		}
		// `as Type` type assertion (not `import { a as b }` or `export { a as b }`).
		if t.kind == tokIdent && t.val == "as" && !inImportExportClause(out) {
			i = skipTypeExpr(toks, i+1)
			continue
		}
		// Parameter / variable / return type annotation `: Type`.
		if t.kind == tokPunct && t.val == ":" && isTypeAnnotationPosition(out) {
			i = skipTypeExpr(toks, i+1)
			continue
		}
		out = append(out, t)
		i++
	}
	return out
}

func isStmtBoundary(prev jsTok) bool {
	if prev.kind != tokPunct {
		return false
	}
	return prev.val == ";" || prev.val == "}" || prev.val == "{"
}

func inImportExportClause(out []jsTok) bool {
	for i := len(out) - 1; i >= 0; i-- {
		if out[i].kind == tokPunct && (out[i].val == ";" || out[i].val == "}") {
			return false
		}
		if out[i].kind == tokIdent && (out[i].val == "import" || out[i].val == "export") {
			return true
		}
	}
	return false
}

// isTypeAnnotationPosition distinguishes TS `: Type` annotations (in function
// params, return types, or `const/let/var name: Type =`) from ternary `a ? b : c`
// and object literal `{ key: value }`.
func isTypeAnnotationPosition(out []jsTok) bool {
	if len(out) == 0 {
		return false
	}
	prev := out[len(out)-1]
	// Return type annotation: `function f(...): ReturnType {` or `(...): ReturnType =>`
	if prev.kind == tokPunct && prev.val == ")" {
		return true
	}
	// Optional parameter `name?: Type` or plain `name: Type`
	idx := len(out) - 1
	if prev.kind == tokPunct && prev.val == "?" {
		if idx == 0 {
			return false
		}
		idx--
		prev = out[idx]
	}
	if prev.kind != tokIdent {
		return false
	}
	if idx == 0 {
		return false
	}
	before := out[idx-1]
	// Variable declaration: `const x: T`, `let x: T`, `var x: T`
	if before.kind == tokIdent && (before.val == "const" || before.val == "let" || before.val == "var") {
		return true
	}
	// Parameter inside `(...)`: walk back to see enclosing `(` vs `{` / `?`.
	depth := 0
	for j := idx - 1; j >= 0; j-- {
		tj := out[j]
		if tj.kind != tokPunct {
			continue
		}
		switch tj.val {
		case ")", "]", "}":
			depth++
		case "(":
			if depth == 0 {
				return true
			}
			depth--
		case "{", "[", "?":
			if depth == 0 {
				return false
			}
			if tj.val != "?" {
				depth--
			}
		}
	}
	return false
}

func skipInterfaceDecl(toks []jsTok, i int) int {
	n := len(toks)
	for i < n && !(toks[i].kind == tokPunct && toks[i].val == "{") {
		i++
	}
	if i >= n {
		return n
	}
	depth := 0
	for i < n {
		if toks[i].kind == tokPunct {
			if toks[i].val == "{" {
				depth++
			} else if toks[i].val == "}" {
				depth--
				if depth == 0 {
					return i + 1
				}
			}
		}
		i++
	}
	return n
}

func skipTypeAlias(toks []jsTok, i int) int {
	n := len(toks)
	depth := 0
	for i < n {
		if toks[i].kind == tokPunct {
			switch toks[i].val {
			case "{", "(", "[":
				depth++
			case "}", ")", "]":
				if depth > 0 {
					depth--
				}
			case ";":
				if depth == 0 {
					return i + 1
				}
			}
		}
		i++
	}
	return n
}

func skipTypeExpr(toks []jsTok, i int) int {
	n := len(toks)
	angle, paren, brace, bracket := 0, 0, 0, 0
	for i < n {
		t := toks[i]
		if t.kind == tokPunct {
			switch t.val {
			case "<":
				angle++
			case ">":
				if angle > 0 {
					angle--
				} else if paren == 0 && brace == 0 && bracket == 0 {
					return i
				}
			case "(":
				paren++
			case ")":
				if paren > 0 {
					paren--
				} else {
					return i
				}
			case "{":
				if angle == 0 && paren == 0 && brace == 0 && bracket == 0 {
					// Function body `{` starts after return type.
					return i
				}
				brace++
			case "}":
				if brace > 0 {
					brace--
				} else {
					return i
				}
			case "[":
				bracket++
			case "]":
				if bracket > 0 {
					bracket--
				} else {
					return i
				}
			case ",", ";", "=", "=>":
				if angle == 0 && paren == 0 && brace == 0 && bracket == 0 {
					return i
				}
			}
		}
		i++
	}
	return n
}

func needsSpaceBetween(a, b jsTok) bool {
	aWord := a.kind == tokIdent || a.kind == tokNumber
	bWord := b.kind == tokIdent || b.kind == tokNumber
	if aWord && bWord {
		return true
	}
	if a.kind == tokPunct && b.kind == tokPunct {
		if (a.val == "+" && b.val == "+") || (a.val == "-" && b.val == "-") {
			return true
		}
	}
	return false
}

func isIdentStart(c byte) bool {
	return c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || unicode.IsLetter(rune(c))
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}
