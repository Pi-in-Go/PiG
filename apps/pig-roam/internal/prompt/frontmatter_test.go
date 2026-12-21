package prompt

import (
	"maps"
	"strings"
	"testing"
)

// Mirrors apps/p4/plugins/prompt/test/frontmatter.test.ts.
func TestFrontmatterOf(t *testing.T) {
	t.Run("gives fields and trimmed body after them", func(t *testing.T) {
		file := FrontmatterOf("---\nname: commit\ndescription: Writes a commit message.\n---\n\n# Commit\nDo it.\n")
		wantFields := map[string]string{
			"name":        "commit",
			"description": "Writes a commit message.",
		}
		if !maps.Equal(file.Fields, wantFields) {
			t.Fatalf("fields = %v, want %v", file.Fields, wantFields)
		}
		if file.Body != "# Commit\nDo it." {
			t.Fatalf("body = %q, want %q", file.Body, "# Commit\nDo it.")
		}
	})

	t.Run("reads quoted values and their escapes", func(t *testing.T) {
		fm := FrontmatterOf("---\nname: 'it''s'\ndescription: \"Says \\\"hi\\\": twice\"\n---\n")
		want := map[string]string{
			"name":        "it's",
			"description": `Says "hi": twice`,
		}
		if !maps.Equal(fm.Fields, want) {
			t.Fatalf("fields = %v, want %v", fm.Fields, want)
		}
	})

	t.Run("reads literal and folded block values", func(t *testing.T) {
		lit := FrontmatterOf("---\ndescription: |\n  First line.\n  Second line.\n---\n")
		if lit.Fields["description"] != "First line.\nSecond line." {
			t.Fatalf("literal = %q", lit.Fields["description"])
		}
		folded := FrontmatterOf("---\ndescription: >-\n  First line,\n  same sentence.\n---\n")
		if folded.Fields["description"] != "First line, same sentence." {
			t.Fatalf("folded = %q", folded.Fields["description"])
		}
	})

	t.Run("joins plain value spread over indented lines", func(t *testing.T) {
		fm := FrontmatterOf("---\ndescription: Reviews code\n  for bugs.\nname: review\n---\n")
		want := map[string]string{
			"description": "Reviews code for bugs.",
			"name":        "review",
		}
		if !maps.Equal(fm.Fields, want) {
			t.Fatalf("fields = %v, want %v", fm.Fields, want)
		}
	})

	t.Run("drops comment after plain value", func(t *testing.T) {
		fm := FrontmatterOf("---\nname: review # the short one\n---\n")
		if fm.Fields["name"] != "review" {
			t.Fatalf("name = %q, want %q", fm.Fields["name"], "review")
		}
	})

	t.Run("without frontmatter has no fields and keeps body untrimmed", func(t *testing.T) {
		fm := FrontmatterOf("# Just text\n")
		if len(fm.Fields) != 0 || fm.Body != "# Just text\n" {
			t.Fatalf("got (%v, %q), want (empty, %q)", fm.Fields, fm.Body, "# Just text\n")
		}
	})

	t.Run("keeps nested key out of top-level fields", func(t *testing.T) {
		fm := FrontmatterOf("---\nlicense: MIT\nmetadata:\n  name: nested\ndescription: x\n---\nBody")
		want := map[string]string{
			"license":     "MIT",
			"metadata":    "name: nested",
			"description": "x",
		}
		if !maps.Equal(fm.Fields, want) {
			t.Fatalf("fields = %v, want %v", fm.Fields, want)
		}
	})

	t.Run("handles Windows CRLF and UTF-8 BOM", func(t *testing.T) {
		fm := FrontmatterOf("\uFEFF---\r\nname: win\r\n---\r\nBody\r\n")
		if fm.Fields["name"] != "win" || fm.Body != "Body" {
			t.Fatalf("got (%q, %q), want (win, Body)", fm.Fields["name"], fm.Body)
		}
	})

	t.Run("handles empty frontmatter safely", func(t *testing.T) {
		fm := FrontmatterOf("---\n---\nBody\n")
		if len(fm.Fields) != 0 || fm.Body != "Body" {
			t.Fatalf("got (%v, %q)", fm.Fields, fm.Body)
		}
	})
}

// Mirrors apps/p4/plugins/prompt/test/skill-file.test.ts.
func TestParseSkillFile(t *testing.T) {
	t.Run("parses name, description, disable-model-invocation, and body", func(t *testing.T) {
		f := ParseSkillFile("---\nname: commit\ndescription: Writes a commit message.\ndisable-model-invocation: true\n---\n\n# Commit\nDo it.\n")
		if !f.HasName || f.Name != "commit" || !f.HasDescription || f.Description != "Writes a commit message." || !f.DisableModelInvocation || f.Body != "# Commit\nDo it." {
			t.Fatalf("unexpected SkillFile: %+v", f)
		}
	})

	t.Run("leaves model free to invoke unless true", func(t *testing.T) {
		if ParseSkillFile("---\ndescription: x\ndisable-model-invocation: false\n---\n").DisableModelInvocation {
			t.Fatal("expected false for explicit false")
		}
		if ParseSkillFile("---\ndescription: x\n---\n").DisableModelInvocation {
			t.Fatal("expected false when omitted")
		}
		for _, truthy := range []string{"true", "True", "TRUE"} {
			if !ParseSkillFile("---\ndescription: x\ndisable-model-invocation: " + truthy + "\n---\n").DisableModelInvocation {
				t.Fatalf("expected true for %q", truthy)
			}
		}
	})

	t.Run("counts blank description as none", func(t *testing.T) {
		if ParseSkillFile("---\ndescription: '  '\n---\n").HasDescription {
			t.Fatal("expected blank quoted description to be absent")
		}
		if ParseSkillFile("---\ndescription:\n---\n").HasDescription {
			t.Fatal("expected empty description to be absent")
		}
	})

	t.Run("without frontmatter has no fields and is all body", func(t *testing.T) {
		f := ParseSkillFile("# Just text\n")
		if f.HasName || f.HasDescription || f.DisableModelInvocation || f.Body != "# Just text\n" {
			t.Fatalf("unexpected SkillFile: %+v", f)
		}
	})

	t.Run("ignores other keys including nested ones", func(t *testing.T) {
		f := ParseSkillFile("---\nlicense: MIT\nmetadata:\n  name: nested\ndescription: x\n---\nBody")
		if f.HasName || !f.HasDescription || f.Description != "x" {
			t.Fatalf("unexpected SkillFile: %+v", f)
		}
	})
}

// Mirrors apps/p4/plugins/prompt/test/template-file.test.ts.
func TestParseTemplateFile(t *testing.T) {
	t.Run("parses description, argument-hint, and body", func(t *testing.T) {
		f := ParseTemplateFile("---\ndescription: Review the staged changes\nargument-hint: \"[focus]\"\n---\nReview them. Focus on $1.\n")
		if f.Description != "Review the staged changes" || !f.HasArgumentHint || f.ArgumentHint != "[focus]" || f.Body != "Review them. Focus on $1." {
			t.Fatalf("unexpected TemplateFile: %+v", f)
		}
	})

	t.Run("falls back to first non-empty line without description", func(t *testing.T) {
		f := ParseTemplateFile("---\nargument-hint: <file>\n---\n\n\nExplain $1.\nThen stop.\n")
		if f.Description != "Explain $1." {
			t.Fatalf("description = %q, want %q", f.Description, "Explain $1.")
		}
	})

	t.Run("cuts first line longer than 60 characters with ellipsis", func(t *testing.T) {
		line61 := strings.Repeat("x", 61)
		if got := ParseTemplateFile(line61 + "\n").Description; got != strings.Repeat("x", 60)+"..." {
			t.Fatalf("got %q", got)
		}
		line60 := strings.Repeat("y", 60)
		if got := ParseTemplateFile(line60 + "\n").Description; got != line60 {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("empty description with neither field nor body line", func(t *testing.T) {
		if got := ParseTemplateFile("---\nargument-hint: x\n---\n").Description; got != "" {
			t.Fatalf("got %q, want empty", got)
		}
	})

	t.Run("no argument hint unless non-blank", func(t *testing.T) {
		if ParseTemplateFile("---\ndescription: x\n---\nBody").HasArgumentHint {
			t.Fatal("expected no argument hint")
		}
		if ParseTemplateFile("---\ndescription: x\nargument-hint: '  '\n---\nBody").HasArgumentHint {
			t.Fatal("expected blank argument hint to be absent")
		}
	})

	t.Run("blank description falls back to body line", func(t *testing.T) {
		if got := ParseTemplateFile("---\ndescription: ' '\n---\nThe line.").Description; got != "The line." {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("without frontmatter is all body", func(t *testing.T) {
		f := ParseTemplateFile("Say hi.\n")
		if f.Description != "Say hi." || f.HasArgumentHint || f.Body != "Say hi.\n" {
			t.Fatalf("unexpected TemplateFile: %+v", f)
		}
	})
}
