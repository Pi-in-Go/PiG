// SPDX-License-Identifier: MIT

package runtime

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Home and the providers' dialog each bundle provider_mark.ts, and its names are the logo file's symbols.
func TestProviderMarksNameTheLogosServed(t *testing.T) {
	read := func(path string) string {
		raw, err := os.ReadFile("p4gui/" + path)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	source := read("auth_providers/provider_mark.ts")
	if source != read("onboarding/provider_mark.ts") {
		t.Error("the two copies of provider_mark.ts differ")
	}
	names := regexp.MustCompile(`"([a-z0-9 -]+)"\.split`).FindStringSubmatch(source)
	if names == nil {
		t.Fatal("no names in provider_mark.ts")
	}
	var symbols []string
	for _, m := range regexp.MustCompile(`<symbol id="([^"]+)"`).FindAllStringSubmatch(read("auth_providers/provider-logos.svg"), -1) {
		symbols = append(symbols, m[1])
	}
	if !slices.Equal(strings.Fields(names[1]), symbols) {
		t.Errorf("names %v\nsymbols %v", names[1], symbols)
	}
	for _, spec := range P4GUIPlugins() {
		if spec.ID == "gui-auth-providers" && len(spec.Assets["provider-logos.svg"]) == 0 {
			t.Error("the logos are not served")
		}
	}
}

// The transcript composer and provider dialogs each bundle the runtime thinking levels they offer.
func TestThinkingLevelsCopiesAreEqual(t *testing.T) {
	var first []byte
	for _, dir := range []string{"auth_providers", "transcript"} {
		raw, err := os.ReadFile("p4gui/" + dir + "/thinking-levels.ts")
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = raw
		} else if string(raw) != string(first) {
			t.Errorf("thinking-levels.ts in %s differs from the one in auth_providers", dir)
		}
	}
}

// The chat, Files and the docs viewer each bundle the Markdown they draw with.
func TestMarkdownCopiesAreEqual(t *testing.T) {
	for name, dirs := range map[string][]string{
		"code_colors.ts":     {"transcript", "docs_canvas", "files_prompt"},
		"markdown_blocks.ts": {"transcript", "docs_canvas", "files_prompt"},
		"markdown_html.ts":   {"transcript", "docs_canvas", "files_prompt"},
		"markdown_math.ts":   {"transcript", "docs_canvas", "files_prompt"},
		"markdown_nodes.ts":  {"docs_canvas", "files_prompt"},
		"text-width.ts":      {"transcript", "docs_canvas", "files_prompt"},
	} {
		var first []byte
		for _, dir := range dirs {
			raw, err := os.ReadFile("p4gui/" + dir + "/" + name)
			if err != nil {
				t.Fatal(err)
			}
			if first == nil {
				first = raw
			} else if string(raw) != string(first) {
				t.Errorf("%s in %s differs from the one in %s", name, dir, dirs[0])
			}
		}
	}
}
