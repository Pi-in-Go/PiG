package i18n

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"sync"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// exprNode is a compact JSON AST node representing a parameterized message
// expression ported losslessly from upstream TypeScript catalogs.
//
// Supported ops ("t"):
//   - "lit":   string/number/bool/null literal (`v`)
//   - "var":   parameter or local binding (`n`)
//   - "cat":   string concatenation of `a` nodes
//   - "cond":  ternary `c ? y : n`
//   - "bin":   binary operator `o` on `l`, `r`
//   - "un":    unary operator `o` on `x`
//   - "prop":  property access `p` on `x`
//   - "idx":   index access `i` on `x`
//   - "call":  builtin/helper call `n` with args `a`
//   - "map":   list map over `x` binding item `n` with body `b`
//   - "flt":   list filter over `x` binding item `n` with body `b`
//   - "obj":   object/switch lookup map `m` indexed by `k` (optional `d` default)
//   - "arr":   array literal `a`
//   - "let":   local binding `n` = `v` in body `b`
//   - "re":    regex test `p` (pattern string) against `x`
type exprNode struct {
	T string              `json:"t"`
	V any                 `json:"v,omitempty"`
	N string              `json:"n,omitempty"`
	O string              `json:"o,omitempty"`
	P string              `json:"p,omitempty"`
	L *exprNode           `json:"l,omitempty"`
	R *exprNode           `json:"r,omitempty"`
	X *exprNode           `json:"x,omitempty"`
	C *exprNode           `json:"c,omitempty"`
	Y *exprNode           `json:"y,omitempty"`
	K *exprNode           `json:"k,omitempty"`
	I *exprNode           `json:"i,omitempty"`
	B *exprNode           `json:"b,omitempty"`
	D *exprNode           `json:"d,omitempty"`
	A []*exprNode         `json:"a,omitempty"`
	M map[string]exprNode `json:"m,omitempty"`
	F *exprNode           `json:"f,omitempty"` // alternate branch (false) for cond
	W *exprNode           `json:"w,omitempty"` // value expression for let
}

type funcMessage struct {
	Params []string  `json:"p"`
	Rest   string    `json:"r,omitempty"`
	Expr   *exprNode `json:"e"`
}

func (fm *funcMessage) compile(locale, ns, key string) surfaces.MessageFunc {
	return func(lang *surfaces.Language, args ...any) (string, error) {
		if len(args) < len(fm.Params) {
			return "", fmt.Errorf("%s.%s: expected %d args, got %d", ns, key, len(fm.Params), len(args))
		}
		env := make(map[string]any, len(fm.Params)+1)
		for i, name := range fm.Params {
			env[name] = args[i]
		}
		if fm.Rest != "" {
			if len(args) == len(fm.Params)+1 {
				if sl := toSlice(args[len(fm.Params)]); sl != nil {
					env[fm.Rest] = sl
				} else {
					env[fm.Rest] = args[len(fm.Params):]
				}
			} else if len(args) > len(fm.Params) {
				env[fm.Rest] = args[len(fm.Params):]
			} else {
				env[fm.Rest] = []any{}
			}
		}
		val, err := evalExpr(lang, locale, fm.Expr, env)
		if err != nil {
			return "", fmt.Errorf("%s.%s: %w", ns, key, err)
		}
		return toStr(val), nil
	}
}

var (
	compiledRegexMu    sync.RWMutex
	compiledRegexCache = map[string]*regexp.Regexp{}
)

func getCompiledRegex(pattern string) (*regexp.Regexp, error) {
	compiledRegexMu.RLock()
	re, ok := compiledRegexCache[pattern]
	compiledRegexMu.RUnlock()
	if ok {
		return re, nil
	}
	compiled, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	compiledRegexMu.Lock()
	compiledRegexCache[pattern] = compiled
	compiledRegexMu.Unlock()
	return compiled, nil
}

func matchRegex(pattern, text string) bool {
	re, err := getCompiledRegex(pattern)
	if err != nil {
		return false
	}
	return re.MatchString(text)
}

func evalExpr(lang *surfaces.Language, locale string, n *exprNode, env map[string]any) (any, error) {
	if n == nil {
		return nil, nil
	}
	switch n.T {
	case "lit":
		return n.V, nil
	case "var":
		return env[n.N], nil
	case "cat":
		var b strings.Builder
		for _, child := range n.A {
			v, err := evalExpr(lang, locale, child, env)
			if err != nil {
				return nil, err
			}
			if !isNilArg(v) {
				b.WriteString(toStr(v))
			}
		}
		return b.String(), nil
	case "arr":
		out := make([]any, 0, len(n.A))
		for _, child := range n.A {
			v, err := evalExpr(lang, locale, child, env)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case "let":
		val, err := evalExpr(lang, locale, n.W, env)
		if err != nil {
			return nil, err
		}
		prev, existed := env[n.N]
		env[n.N] = val
		res, err := evalExpr(lang, locale, n.B, env)
		if existed {
			env[n.N] = prev
		} else {
			delete(env, n.N)
		}
		return res, err
	case "cond":
		cv, err := evalExpr(lang, locale, n.C, env)
		if err != nil {
			return nil, err
		}
		if toBool(cv) {
			return evalExpr(lang, locale, n.Y, env)
		}
		return evalExpr(lang, locale, n.F, env)
	case "un":
		xv, err := evalExpr(lang, locale, n.X, env)
		if err != nil {
			return nil, err
		}
		switch n.O {
		case "!":
			return !toBool(xv), nil
		case "-":
			return -toFloat(xv), nil
		case "+":
			return toFloat(xv), nil
		default:
			return nil, fmt.Errorf("unsupported unary op %q", n.O)
		}
	case "bin":
		if n.O == "&&" {
			lv, err := evalExpr(lang, locale, n.L, env)
			if err != nil {
				return nil, err
			}
			if !toBool(lv) {
				return lv, nil
			}
			return evalExpr(lang, locale, n.R, env)
		}
		if n.O == "||" {
			lv, err := evalExpr(lang, locale, n.L, env)
			if err != nil {
				return nil, err
			}
			if toBool(lv) {
				return lv, nil
			}
			return evalExpr(lang, locale, n.R, env)
		}
		if n.O == "??" {
			lv, err := evalExpr(lang, locale, n.L, env)
			if err != nil {
				return nil, err
			}
			if !isNilArg(lv) {
				return lv, nil
			}
			return evalExpr(lang, locale, n.R, env)
		}
		lv, err := evalExpr(lang, locale, n.L, env)
		if err != nil {
			return nil, err
		}
		rv, err := evalExpr(lang, locale, n.R, env)
		if err != nil {
			return nil, err
		}
		return evalBinary(n.O, lv, rv)
	case "prop":
		xv, err := evalExpr(lang, locale, n.X, env)
		if err != nil {
			return nil, err
		}
		return getProp(xv, n.P), nil
	case "idx":
		xv, err := evalExpr(lang, locale, n.X, env)
		if err != nil {
			return nil, err
		}
		iv, err := evalExpr(lang, locale, n.I, env)
		if err != nil {
			return nil, err
		}
		return indexValue(xv, iv), nil
	case "obj":
		kv, err := evalExpr(lang, locale, n.K, env)
		if err != nil {
			return nil, err
		}
		key := toStr(kv)
		if entry, ok := n.M[key]; ok {
			return evalExpr(lang, locale, &entry, env)
		}
		if n.D != nil {
			return evalExpr(lang, locale, n.D, env)
		}
		return "", nil
	case "map":
		xv, err := evalExpr(lang, locale, n.X, env)
		if err != nil {
			return nil, err
		}
		items := toSlice(xv)
		out := make([]any, 0, len(items))
		prev, existed := env[n.N]
		for _, item := range items {
			env[n.N] = item
			v, err := evalExpr(lang, locale, n.B, env)
			if err != nil {
				if existed {
					env[n.N] = prev
				} else {
					delete(env, n.N)
				}
				return nil, err
			}
			out = append(out, v)
		}
		if existed {
			env[n.N] = prev
		} else {
			delete(env, n.N)
		}
		return out, nil
	case "flt":
		xv, err := evalExpr(lang, locale, n.X, env)
		if err != nil {
			return nil, err
		}
		items := toSlice(xv)
		out := make([]any, 0, len(items))
		prev, existed := env[n.N]
		for _, item := range items {
			env[n.N] = item
			v, err := evalExpr(lang, locale, n.B, env)
			if err != nil {
				if existed {
					env[n.N] = prev
				} else {
					delete(env, n.N)
				}
				return nil, err
			}
			if toBool(v) {
				out = append(out, item)
			}
		}
		if existed {
			env[n.N] = prev
		} else {
			delete(env, n.N)
		}
		return out, nil
	case "re":
		xv, err := evalExpr(lang, locale, n.X, env)
		if err != nil {
			return nil, err
		}
		return matchRegex(n.P, toStr(xv)), nil
	case "call":
		return evalCall(lang, locale, n.N, n.A, env)
	default:
		return nil, fmt.Errorf("unsupported expr node %q", n.T)
	}
}

func evalBinary(op string, l, r any) (any, error) {
	switch op {
	case "===", "==":
		if isNilArg(l) && isNilArg(r) {
			return true, nil
		}
		if isNilArg(l) || isNilArg(r) {
			return false, nil
		}
		if ls, ok := l.(string); ok {
			if rs, ok := r.(string); ok {
				return ls == rs, nil
			}
		}
		if lb, ok := l.(bool); ok {
			if rb, ok := r.(bool); ok {
				return lb == rb, nil
			}
		}
		return toFloat(l) == toFloat(r), nil
	case "!==", "!=":
		eq, err := evalBinary("===", l, r)
		if err != nil {
			return nil, err
		}
		return !eq.(bool), nil
	case "<":
		return toFloat(l) < toFloat(r), nil
	case "<=":
		return toFloat(l) <= toFloat(r), nil
	case ">":
		return toFloat(l) > toFloat(r), nil
	case ">=":
		return toFloat(l) >= toFloat(r), nil
	case "+":
		_, ls := l.(string)
		_, rs := r.(string)
		if ls || rs {
			return toStr(l) + toStr(r), nil
		}
		return toFloat(l) + toFloat(r), nil
	case "-":
		return toFloat(l) - toFloat(r), nil
	case "*":
		return toFloat(l) * toFloat(r), nil
	case "/":
		rv := toFloat(r)
		if rv == 0 {
			return math.NaN(), nil
		}
		return toFloat(l) / rv, nil
	case "%":
		rv := toFloat(r)
		if rv == 0 {
			return math.NaN(), nil
		}
		return math.Mod(toFloat(l), rv), nil
	default:
		return nil, fmt.Errorf("unsupported binary op %q", op)
	}
}

func indexValue(x, idx any) any {
	if x == nil {
		return nil
	}
	if s, ok := x.(string); ok {
		i := int(toFloat(idx))
		runes := []rune(s)
		if i < 0 {
			i += len(runes)
		}
		if i < 0 || i >= len(runes) {
			return ""
		}
		return string(runes[i])
	}
	if items := toSlice(x); items != nil {
		i := int(toFloat(idx))
		if i < 0 || i >= len(items) {
			return nil
		}
		return items[i]
	}
	return getProp(x, toStr(idx))
}

func evalCall(lang *surfaces.Language, locale, name string, argNodes []*exprNode, env map[string]any) (any, error) {
	args := make([]any, len(argNodes))
	for i, an := range argNodes {
		v, err := evalExpr(lang, locale, an, env)
		if err != nil {
			return nil, err
		}
		args[i] = v
	}
	switch name {
	case "formatNumber":
		if len(args) == 0 {
			return "", nil
		}
		opt := ""
		if len(args) >= 2 {
			opt = toStr(args[1])
		}
		return formatNumber(lang, locale, toFloat(args[0]), opt), nil
	case "formatTime":
		if len(args) == 0 {
			return "", nil
		}
		opt := "WHEN"
		if len(args) >= 2 {
			opt = toStr(args[1])
		}
		return formatTime(locale, toFloat(args[0]), opt), nil
	case "formatList":
		if len(args) == 0 {
			return "", nil
		}
		return formatList(locale, toStrSlice(args[0])), nil
	case "formatUnitList":
		if len(args) == 0 {
			return "", nil
		}
		return formatUnitList(locale, toStrSlice(args[0])), nil
	case "afterHan":
		if len(args) == 0 {
			return "", nil
		}
		return afterHan(toStr(args[0])), nil
	case "beforeHan":
		if len(args) == 0 {
			return "", nil
		}
		return beforeHan(toStr(args[0])), nil
	case "spaced":
		if len(args) == 0 {
			return "", nil
		}
		return spaced(toStr(args[0])), nil
	case "formatBytes":
		if len(args) == 0 {
			return "", nil
		}
		return formatBytes(lang, locale, toFloat(args[0])), nil
	case "duration":
		if len(args) == 0 {
			return "", nil
		}
		return formatDuration(lang, locale, toFloat(args[0])), nil
	case "lifetime":
		if len(args) == 0 {
			return "", nil
		}
		return formatLifetime(lang, locale, toFloat(args[0])), nil
	case "shortTokens":
		if len(args) == 0 {
			return "", nil
		}
		return shortTokens(lang, locale, toFloat(args[0])), nil
	case "shortDollars":
		if len(args) == 0 {
			return "", nil
		}
		return shortDollars(lang, locale, toFloat(args[0])), nil
	case "exactDollars":
		if len(args) == 0 {
			return "", nil
		}
		return exactDollars(lang, locale, toFloat(args[0])), nil
	case "sentence":
		if len(args) == 0 {
			return finishSentence(locale, ""), nil
		}
		return finishSentence(locale, toStr(args[0])), nil
	case "join":
		if len(args) < 1 {
			return "", nil
		}
		sep := ","
		if len(args) >= 2 {
			sep = toStr(args[1])
		}
		return strings.Join(toStrSlice(args[0]), sep), nil
	case "replace":
		if len(args) < 3 {
			return "", nil
		}
		return strings.Replace(toStr(args[0]), toStr(args[1]), toStr(args[2]), 1), nil
	case "replaceAll":
		if len(args) < 3 {
			return "", nil
		}
		return strings.ReplaceAll(toStr(args[0]), toStr(args[1]), toStr(args[2])), nil
	case "replaceRe":
		if len(args) < 3 {
			return "", nil
		}
		re, err := getCompiledRegex(toStr(args[1]))
		if err != nil {
			return toStr(args[0]), nil
		}
		return re.ReplaceAllString(toStr(args[0]), toStr(args[2])), nil
	case "lower":
		if len(args) < 1 {
			return "", nil
		}
		return strings.ToLower(toStr(args[0])), nil
	case "upper":
		if len(args) < 1 {
			return "", nil
		}
		return strings.ToUpper(toStr(args[0])), nil
	case "String":
		if len(args) < 1 {
			return "", nil
		}
		return toStr(args[0]), nil
	case "padStart":
		if len(args) == 0 {
			return "", nil
		}
		if len(args) < 2 {
			return toStr(args[0]), nil
		}
		s := toStr(args[0])
		width := int(toFloat(args[1]))
		fill := " "
		if len(args) >= 3 && toStr(args[2]) != "" {
			fill = toStr(args[2])
		}
		for len([]rune(s)) < width {
			s = fill + s
		}
		return s, nil
	case "slice":
		if len(args) < 1 {
			return "", nil
		}
		s := toStr(args[0])
		runes := []rune(s)
		start := 0
		if len(args) >= 2 {
			start = int(toFloat(args[1]))
			if start < 0 {
				start += len(runes)
			}
			if start < 0 {
				start = 0
			}
			if start > len(runes) {
				start = len(runes)
			}
		}
		end := len(runes)
		if len(args) >= 3 {
			end = int(toFloat(args[2]))
			if end < 0 {
				end += len(runes)
			}
			if end < start {
				end = start
			}
			if end > len(runes) {
				end = len(runes)
			}
		}
		return string(runes[start:end]), nil
	case "trim":
		if len(args) < 1 {
			return "", nil
		}
		return strings.TrimSpace(toStr(args[0])), nil
	case "startsWith":
		if len(args) < 2 {
			return false, nil
		}
		return strings.HasPrefix(toStr(args[0]), toStr(args[1])), nil
	case "endsWith":
		if len(args) < 2 {
			return false, nil
		}
		return strings.HasSuffix(toStr(args[0]), toStr(args[1])), nil
	case "includes":
		if len(args) < 2 {
			return false, nil
		}
		return strings.Contains(toStr(args[0]), toStr(args[1])), nil
	case "toFixed":
		if len(args) < 1 {
			return "", nil
		}
		digits := 0
		if len(args) >= 2 {
			digits = int(toFloat(args[1]))
		}
		return fmt.Sprintf("%.*f", digits, toFloat(args[0])), nil
	case "Math.round":
		if len(args) < 1 {
			return float64(0), nil
		}
		return math.Round(toFloat(args[0])), nil
	case "Math.floor":
		if len(args) < 1 {
			return float64(0), nil
		}
		return math.Floor(toFloat(args[0])), nil
	case "Math.ceil":
		if len(args) < 1 {
			return float64(0), nil
		}
		return math.Ceil(toFloat(args[0])), nil
	case "Math.abs":
		if len(args) < 1 {
			return float64(0), nil
		}
		return math.Abs(toFloat(args[0])), nil
	case "Math.max":
		if len(args) == 0 {
			return float64(0), nil
		}
		if len(args) < 2 {
			return toFloat(args[0]), nil
		}
		return math.Max(toFloat(args[0]), toFloat(args[1])), nil
	case "Math.min":
		if len(args) == 0 {
			return float64(0), nil
		}
		if len(args) < 2 {
			return toFloat(args[0]), nil
		}
		return math.Min(toFloat(args[0]), toFloat(args[1])), nil
	default:
		return nil, fmt.Errorf("unsupported call %q", name)
	}
}
