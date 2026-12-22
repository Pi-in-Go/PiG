package prompt

import (
	"strings"
	"unicode/utf16"
)

// Ported from apps/p4/plugins/prompt/template-file.ts.

// TemplateLineMax is the maximum length of the first-line fallback description (template-file.ts:25).
const TemplateLineMax = 60

// TemplateFile holds the parsed description, optional argument hint, and body of a prompt template (template-file.ts:8-12).
type TemplateFile struct {
	Description     string
	ArgumentHint    string
	HasArgumentHint bool
	Body            string
}

// ParseTemplateFile parses a prompt template file's text as pi reads it (template-file.ts:15-22).
func ParseTemplateFile(text string) TemplateFile {
	fm := FrontmatterOf(text)
	descVal, descOk := fm.Fields["description"]
	desc, hasDesc := NonEmpty(descVal, descOk)
	if !hasDesc {
		desc = firstNonEmptyLine(fm.Body)
	}
	hintVal, hintOk := fm.Fields["argument-hint"]
	hint, hasHint := NonEmpty(hintVal, hintOk)
	return TemplateFile{
		Description:     desc,
		ArgumentHint:    hint,
		HasArgumentHint: hasHint,
		Body:            fm.Body,
	}
}

func firstNonEmptyLine(body string) string {
	for _, line := range strings.Split(body, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		// Cut at TemplateLineMax UTF-16 code units to match JS string.length / string.slice(0, 60).
		units := utf16.Encode([]rune(line))
		if len(units) > TemplateLineMax {
			return string(utf16.Decode(units[:TemplateLineMax])) + "..."
		}
		return line
	}
	return ""
}
