package prompt

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
)

// Ported from apps/p4/plugins/prompt/frontmatter.ts.

// Frontmatter holds a Markdown file's parsed top-level frontmatter fields and its body (frontmatter.ts:10).
type Frontmatter struct {
	Fields map[string]string
	Body   string
}

var (
	reFrontmatterKey     = regexp.MustCompile(`^([A-Za-z0-9_-]+):(?:[ \t]+(.*))?$`)
	reFrontmatterBlock   = regexp.MustCompile(`^[|>][+-]?\d*$`)
	reFrontmatterComment = regexp.MustCompile(`\s+#.*$`)
)

// FrontmatterOf splits a Markdown file's full text into its frontmatter fields and body (frontmatter.ts:13-18).
// Without a `---` ... `\n---` header, Fields is empty and Body is the normalized text untrimmed.
func FrontmatterOf(text string) Frontmatter {
	normalized := strings.TrimPrefix(text, "\uFEFF")
	normalized = strings.ReplaceAll(normalized, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")

	end := -1
	if strings.HasPrefix(normalized, "---") && len(normalized) >= 3 {
		if rel := strings.Index(normalized[3:], "\n---"); rel >= 0 {
			end = 3 + rel
		}
	}
	if end == -1 {
		return Frontmatter{Fields: map[string]string{}, Body: normalized}
	}
	yamlPart := ""
	if end > 4 {
		yamlPart = normalized[4:end]
	}
	return Frontmatter{
		Fields: fieldsOf(yamlPart),
		Body:   strings.TrimSpace(normalized[end+4:]),
	}
}

// NonEmpty returns value and true unless value is empty or whitespace-only (frontmatter.ts:24-26).
func NonEmpty(value string, ok bool) (string, bool) {
	if !ok || strings.TrimSpace(value) == "" {
		return "", false
	}
	return value, true
}

func fieldsOf(yaml string) map[string]string {
	fields := make(map[string]string)
	lines := strings.Split(yaml, "\n")
	for at := 0; at < len(lines); at++ {
		m := reFrontmatterKey.FindStringSubmatch(lines[at])
		if m == nil {
			continue
		}
		var under []string
		for at+1 < len(lines) && isBlankOrIndented(lines[at+1]) {
			at++
			under = append(under, lines[at])
		}
		fields[m[1]] = fieldValue(strings.TrimSpace(m[2]), under)
	}
	return fields
}

func isBlankOrIndented(line string) bool {
	if line == "" {
		return true
	}
	for _, r := range line {
		return unicode.IsSpace(r)
	}
	return false
}

func fieldValue(first string, under []string) string {
	if reFrontmatterBlock.MatchString(first) {
		return blockValue(strings.HasPrefix(first, "|"), under)
	}
	parts := make([]string, 0, 1+len(under))
	if first != "" {
		parts = append(parts, first)
	}
	for _, line := range under {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	whole := strings.Join(parts, " ")
	if strings.HasPrefix(whole, `"`) {
		return doubleQuotedValue(whole)
	}
	if strings.HasPrefix(whole, "'") {
		end := closingSingleQuote(whole)
		return strings.ReplaceAll(whole[1:end], "''", "'")
	}
	return reFrontmatterComment.ReplaceAllString(whole, "")
}

func blockValue(literal bool, under []string) string {
	minIndent := -1
	for _, line := range under {
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := leadingSpaceLen(line)
		if minIndent == -1 || indent < minIndent {
			minIndent = indent
		}
	}
	if minIndent == -1 {
		return ""
	}
	stripped := make([]string, len(under))
	for i, line := range under {
		if len(line) <= minIndent {
			stripped[i] = ""
		} else {
			stripped[i] = line[minIndent:]
		}
	}
	if literal {
		return strings.TrimSpace(strings.Join(stripped, "\n"))
	}
	folded := make([]string, len(stripped))
	for i, line := range stripped {
		if line == "" {
			folded[i] = "\n"
		} else {
			folded[i] = line
		}
	}
	return strings.TrimSpace(strings.Join(folded, " "))
}

func leadingSpaceLen(s string) int {
	for i, r := range s {
		if !unicode.IsSpace(r) {
			return i
		}
	}
	return len(s)
}

func doubleQuotedValue(whole string) string {
	at := 1
	for at < len(whole) && whole[at] != '"' {
		if whole[at] == '\\' {
			at += 2
		} else {
			at++
		}
	}
	if at > len(whole) {
		at = len(whole)
	}
	inner := whole[1:at]
	var decoded string
	if err := json.Unmarshal([]byte(`"`+inner+`"`), &decoded); err == nil {
		return decoded
	}
	return inner
}

func closingSingleQuote(whole string) int {
	at := 1
	for at < len(whole) {
		if whole[at] == '\'' {
			if at+1 >= len(whole) || whole[at+1] != '\'' {
				return at
			}
			at += 2
		} else {
			at++
		}
	}
	return at
}
