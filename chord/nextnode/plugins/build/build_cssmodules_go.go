package build

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

// GoMappingEvaluator evaluates esbuild's local-css CommonJS mapping module in pure Go
// without starting Node.js, matching Pi's `{ ...module.exports.default }` + `JSON.stringify`
// semantics (key order, `__proto__` setter exclusion, and well-formed UTF-16 JSON serialization).
type GoMappingEvaluator struct{}

var _ model.MappingEvaluator = GoMappingEvaluator{}

// Evaluate implements model.MappingEvaluator.
func (GoMappingEvaluator) Evaluate(ctx context.Context, js string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", context.Cause(ctx)
	}
	return EvaluateCSSMapping(js)
}

type cssKV struct {
	key []uint16
	val []uint16
}

// EvaluateCSSMapping parses esbuild's local-css CommonJS mapping module and returns the
// JSON.stringify({ ...module.exports.default }) text.
func EvaluateCSSMapping(js string) (string, error) {
	// esbuild's ScopeBuild emits `var <name>_default={...};` before `module.exports=...`.
	idx := strings.Index(js, "_default={")
	if idx < 0 {
		return "", errors.New("css mapping: missing _default object literal")
	}
	p := &cssMapParser{src: js, pos: idx + len("_default=")}
	entries, err := p.parseObject()
	if err != nil {
		return "", fmt.Errorf("css mapping: %w", err)
	}
	return formatCSSMappingJSON(entries), nil
}

type cssMapParser struct {
	src string
	pos int
}

func (p *cssMapParser) skipWS() {
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *cssMapParser) parseObject() ([]cssKV, error) {
	p.skipWS()
	if p.pos >= len(p.src) || p.src[p.pos] != '{' {
		return nil, errors.New("expected '{'")
	}
	p.pos++
	var entries []cssKV
	indexByKey := map[string]int{}
	for {
		p.skipWS()
		if p.pos >= len(p.src) {
			return nil, errors.New("unterminated object literal")
		}
		if p.src[p.pos] == '}' {
			p.pos++
			return entries, nil
		}
		key, err := p.parseKey()
		if err != nil {
			return nil, err
		}
		p.skipWS()
		if p.pos >= len(p.src) || p.src[p.pos] != ':' {
			return nil, fmt.Errorf("expected ':' after key at %d", p.pos)
		}
		p.pos++
		p.skipWS()
		val, err := p.parseString()
		if err != nil {
			return nil, err
		}
		// In a JS object literal, `{ __proto__: <string> }` invokes the prototype setter
		// with a primitive (no-op) and creates no own property, so `{ ...obj }` omits it.
		if !isProtoKey(key) {
			k := utf16MapKey(key)
			if existing, ok := indexByKey[k]; ok {
				entries[existing].val = val
			} else {
				indexByKey[k] = len(entries)
				entries = append(entries, cssKV{key: key, val: val})
			}
		}
		p.skipWS()
		if p.pos < len(p.src) && p.src[p.pos] == ',' {
			p.pos++
			continue
		}
		if p.pos < len(p.src) && p.src[p.pos] == '}' {
			p.pos++
			return entries, nil
		}
		return nil, fmt.Errorf("expected ',' or '}' at %d", p.pos)
	}
}

func isProtoKey(u []uint16) bool {
	const proto = "__proto__"
	if len(u) != len(proto) {
		return false
	}
	for i := range proto {
		if u[i] != uint16(proto[i]) {
			return false
		}
	}
	return true
}

func utf16MapKey(u []uint16) string {
	var b strings.Builder
	b.Grow(len(u) * 2)
	for _, c := range u {
		b.WriteByte(byte(c >> 8))
		b.WriteByte(byte(c))
	}
	return b.String()
}

func (p *cssMapParser) parseKey() ([]uint16, error) {
	p.skipWS()
	if p.pos >= len(p.src) {
		return nil, errors.New("unexpected EOF in key")
	}
	switch p.src[p.pos] {
	case '"', '\'', '`':
		return p.parseString()
	}
	if p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
		start := p.pos
		for p.pos < len(p.src) && p.src[p.pos] != ':' && p.src[p.pos] != ' ' && p.src[p.pos] != '\t' {
			p.pos++
		}
		raw := p.src[start:p.pos]
		// Normalize numeric property name as JS Number(raw).toString().
		if n, err := strconv.ParseUint(raw, 0, 64); err == nil {
			return utf16.Encode([]rune(strconv.FormatUint(n, 10))), nil
		}
		if f, err := strconv.ParseFloat(raw, 64); err == nil {
			return utf16.Encode([]rune(strconv.FormatFloat(f, 'g', -1, 64))), nil
		}
		return nil, fmt.Errorf("invalid numeric key %q", raw)
	}
	start := p.pos
	var out []uint16
	for p.pos < len(p.src) && p.src[p.pos] != ':' && p.src[p.pos] != ' ' && p.src[p.pos] != '\t' {
		if p.src[p.pos] == '\\' && p.pos+1 < len(p.src) && p.src[p.pos+1] == 'u' {
			p.pos += 2
			u, err := p.parseUnicodeEscape()
			if err != nil {
				return nil, err
			}
			out = append(out, u...)
			continue
		}
		if p.src[p.pos] < utf8.RuneSelf {
			out = append(out, uint16(p.src[p.pos]))
			p.pos++
			continue
		}
		r, size := utf8.DecodeRuneInString(p.src[p.pos:])
		p.pos += size
		if r <= 0xFFFF {
			out = append(out, uint16(r))
		} else {
			r1, r2 := utf16.EncodeRune(r)
			out = append(out, uint16(r1), uint16(r2))
		}
	}
	if p.pos == start {
		return nil, fmt.Errorf("empty key at %d", p.pos)
	}
	return out, nil
}

func (p *cssMapParser) parseUnicodeEscape() ([]uint16, error) {
	if p.pos < len(p.src) && p.src[p.pos] == '{' {
		p.pos++
		end := strings.IndexByte(p.src[p.pos:], '}')
		if end < 0 {
			return nil, errors.New("unterminated \\u{...} escape")
		}
		v, err := strconv.ParseUint(p.src[p.pos:p.pos+end], 16, 32)
		if err != nil {
			return nil, err
		}
		p.pos += end + 1
		if v <= 0xFFFF {
			return []uint16{uint16(v)}, nil
		}
		r1, r2 := utf16.EncodeRune(rune(v))
		return []uint16{uint16(r1), uint16(r2)}, nil
	}
	if p.pos+4 > len(p.src) {
		return nil, errors.New("short \\u escape")
	}
	v, err := strconv.ParseUint(p.src[p.pos:p.pos+4], 16, 16)
	if err != nil {
		return nil, err
	}
	p.pos += 4
	return []uint16{uint16(v)}, nil
}

func (p *cssMapParser) parseString() ([]uint16, error) {
	if p.pos >= len(p.src) {
		return nil, errors.New("unexpected EOF in string")
	}
	quote := p.src[p.pos]
	if quote != '"' && quote != '\'' && quote != '`' {
		return nil, fmt.Errorf("expected string literal at %d, got %q", p.pos, quote)
	}
	p.pos++
	var out []uint16
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		if ch == quote {
			p.pos++
			return out, nil
		}
		if ch == '\\' {
			p.pos++
			if p.pos >= len(p.src) {
				return nil, errors.New("unterminated escape")
			}
			esc := p.src[p.pos]
			p.pos++
			switch esc {
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case 'b':
				out = append(out, '\b')
			case 'f':
				out = append(out, '\f')
			case 'v':
				out = append(out, '\v')
			case '0':
				out = append(out, 0)
			case '\\', '"', '\'', '`', '$':
				out = append(out, uint16(esc))
			case 'x':
				if p.pos+2 > len(p.src) {
					return nil, errors.New("short \\x escape")
				}
				v, err := strconv.ParseUint(p.src[p.pos:p.pos+2], 16, 16)
				if err != nil {
					return nil, err
				}
				p.pos += 2
				out = append(out, uint16(v))
			case 'u':
				u, err := p.parseUnicodeEscape()
				if err != nil {
					return nil, err
				}
				out = append(out, u...)
			case '\n':
				// line continuation
			case '\r':
				if p.pos < len(p.src) && p.src[p.pos] == '\n' {
					p.pos++
				}
			default:
				out = append(out, uint16(esc))
			}
			continue
		}
		if quote == '`' && ch == '\r' {
			// Template literals normalize CRLF / CR to LF.
			p.pos++
			if p.pos < len(p.src) && p.src[p.pos] == '\n' {
				p.pos++
			}
			out = append(out, '\n')
			continue
		}
		if ch < utf8.RuneSelf {
			out = append(out, uint16(ch))
			p.pos++
			continue
		}
		r, size := utf8.DecodeRuneInString(p.src[p.pos:])
		p.pos += size
		if r <= 0xFFFF {
			out = append(out, uint16(r))
		} else {
			r1, r2 := utf16.EncodeRune(r)
			out = append(out, uint16(r1), uint16(r2))
		}
	}
	return nil, errors.New("unterminated string literal")
}

// arrayIndex returns (index, true) iff u is a canonical JS array index (0 .. 2^32-2).
func arrayIndex(u []uint16) (uint32, bool) {
	if len(u) == 0 || len(u) > 10 {
		return 0, false
	}
	if len(u) > 1 && u[0] == '0' {
		return 0, false
	}
	var n uint64
	for _, c := range u {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + uint64(c-'0')
	}
	if n >= 0xFFFFFFFF {
		return 0, false
	}
	return uint32(n), true
}

// formatCSSMappingJSON serializes entries in JS OwnPropertyKeys order using ES2019 well-formed JSON.stringify.
func formatCSSMappingJSON(entries []cssKV) string {
	type idxEntry struct {
		idx uint32
		kv  cssKV
	}
	var indices []idxEntry
	var others []cssKV
	for _, kv := range entries {
		if idx, ok := arrayIndex(kv.key); ok {
			indices = append(indices, idxEntry{idx: idx, kv: kv})
		} else {
			others = append(others, kv)
		}
	}
	slices.SortFunc(indices, func(a, b idxEntry) int {
		if a.idx < b.idx {
			return -1
		}
		if a.idx > b.idx {
			return 1
		}
		return 0
	})
	var b strings.Builder
	b.WriteByte('{')
	first := true
	writeEntry := func(kv cssKV) {
		if !first {
			b.WriteByte(',')
		}
		first = false
		writeJSJSONString(&b, kv.key)
		b.WriteByte(':')
		writeJSJSONString(&b, kv.val)
	}
	for _, e := range indices {
		writeEntry(e.kv)
	}
	for _, kv := range others {
		writeEntry(kv)
	}
	b.WriteByte('}')
	return b.String()
}

// writeJSJSONString writes u as ES2019 well-formed JSON.stringify(s).
func writeJSJSONString(b *strings.Builder, u []uint16) {
	b.WriteByte('"')
	for i := 0; i < len(u); i++ {
		c := u[i]
		switch c {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if c < 0x20 {
				fmt.Fprintf(b, `\u%04x`, c)
			} else if c >= 0xD800 && c <= 0xDBFF {
				if i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] <= 0xDFFF {
					r := utf16.DecodeRune(rune(c), rune(u[i+1]))
					b.WriteRune(r)
					i++
				} else {
					fmt.Fprintf(b, `\u%04x`, c)
				}
			} else if c >= 0xDC00 && c <= 0xDFFF {
				fmt.Fprintf(b, `\u%04x`, c)
			} else {
				b.WriteRune(rune(c))
			}
		}
	}
	b.WriteByte('"')
}
