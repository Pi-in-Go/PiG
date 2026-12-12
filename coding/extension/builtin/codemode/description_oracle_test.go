// SPDX-License-Identifier: MIT
package codemode_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/builtin/codemode"
	"github.com/Pi-in-Go/PiG/internal/pigstrip"
	"github.com/Pi-in-Go/PiG/internal/pioracle"
)

// createCodemodeToolDefinition().description and createCodemodeSection against Pi's tool.js:
// the fixed tool description (with and without models) and the codemode prompt section for
// 600 seeded tool sets (identifier-hostile names, descriptions with padding and non-ASCII,
// guidelines with blank entries, nested schemas, output schemas including MCP structuredContent
// shapes, namespaces with aliases, direct/codemode/deferred exposures, active sets, on/only modes,
// and inline budgets from 0 to 3000 tokens).
var docsPath = regexp.MustCompile(`When a script does not work as described: \S*codemode\.md\.`)

func firstDifference(got, want string) string {
	gl, wl := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range max(len(gl), len(wl)) {
		var g, w string
		if i < len(gl) {
			g = gl[i]
		}
		if i < len(wl) {
			w = wl[i]
		}
		if g != w {
			return fmt.Sprintf("line %d:\n  got  %q\n  want %q", i+1, g, w)
		}
	}
	return "identical"
}

func TestCodemodeDescriptionMatchesPi(t *testing.T) {
	probes := descriptionProbes()
	type outcome struct {
		Text string `json:"text"`
		Err  string `json:"err"`
	}
	var want []outcome
	pioracle.Run(t, `
const m = await load("pi-coding-agent/extensions/codemode/tool.js");
emit(input.map((p) => {
	try {
		if (p.kind === "description") {
			return { text: m.createCodemodeToolDefinition({ models: p.models }).description, err: "" };
		}
		const section = m.createCodemodeSection(p.tools, [], new Set(p.active ?? []), p.mode, p.budget);
		return { text: section ?? "", err: "" };
	} catch (e) { return { text: "", err: String(e && e.message) }; }
}));
`, probes, &want, "HOME=/home/oracle")
	bad := 0
	for i, p := range probes {
		got, errText := goDescription(p)
		// The docs path names the agent directory, which the Pi process and this test place differently.
		got = docsPath.ReplaceAllString(got, "When a script does not work as described: <docs>.")
		wantText := docsPath.ReplaceAllString(want[i].Text, "When a script does not work as described: <docs>.")
		if p.Kind == "description" && pigstrip.Has(pigstrip.ListFeatures, pigstrip.Docs) {
			// pig additive (D92): a build that strips docs writes no page, so the description points to none.
			wantText = strings.ReplaceAll(wantText, ", described in the same file. When a script does not work as described: <docs>.", ".")
			wantText = strings.ReplaceAll(wantText, "\nWhen a script does not work as described: <docs>.", "")
		}
		if got != wantText || errText != want[i].Err {
			if bad++; bad <= 3 {
				t.Errorf("probe %d (kind=%s, %d tools, models=%v, mode=%s, budget=%d): err=%q want %q\n%s",
					i, p.Kind, len(p.Tools), p.Models, p.Mode, p.Budget, errText, want[i].Err, firstDifference(got, wantText))
			}
		}
	}
	if bad > 3 {
		t.Errorf("%d of %d descriptions differ from Pi", bad, len(probes))
	}
}

type oracleNamespace struct {
	Name         string   `json:"name"`
	Description  string   `json:"description,omitempty"`
	Instructions string   `json:"instructions,omitempty"`
	Aliases      []string `json:"aliases,omitempty"`
}

type oracleToolInfo struct {
	Name             string           `json:"name"`
	Description      string           `json:"description"`
	Parameters       any              `json:"parameters"`
	OutputSchema     any              `json:"outputSchema,omitempty"`
	PromptGuidelines []string         `json:"promptGuidelines,omitempty"`
	Exposure         string           `json:"exposure,omitempty"`
	Namespace        *oracleNamespace `json:"namespace,omitempty"`
}

type descriptionProbe struct {
	Kind   string           `json:"kind"`
	Models bool             `json:"models,omitempty"`
	Tools  []oracleToolInfo `json:"tools,omitempty"`
	Active []string         `json:"active,omitempty"`
	Mode   string           `json:"mode,omitempty"`
	Budget int              `json:"budget"`
}

// descriptionProbes is the 2 fixed tool description probes (models=false/true) plus 600 seeded
// createCodemodeSection tool sets with namespaces, exposures, active sets, guidelines, modes, and inline budgets.
func descriptionProbes() []descriptionProbe {
	rng := rand.New(rand.NewPCG(12, 34))
	pick := func(items ...string) string { return items[rng.IntN(len(items))] }
	name := func() string {
		return pick("read", "read_notes", "mcp__github__issues", "mcp__github__list-pulls", "mcp__docs__search", "my tool", "class", "1abc", "a.b", "über", "日本語", "x-y", "a_b", "A_B", "mcp__s__t", "codemode", "delete", "𝒳tool", "return", "tool_search")
	}
	text := func() string {
		return pick("", "Reads a file.", "  padded description \n", "Multi\nline\n\ndescription", "Contains */ comment end", "日本語の説明", strings.Repeat("Long ", 80), "Emoji 😀 tool.", "\ttabbed", "Trailing space  ", "\ufeffBOM padded\u00a0", "\u0085NEL kept\u0085", "\ufeff")
	}
	var schema func(depth int) any
	schema = func(depth int) any {
		prim := []any{
			map[string]any{"type": "string"}, map[string]any{"type": "number"}, map[string]any{"type": "integer"}, map[string]any{"type": "boolean"},
			map[string]any{"type": "string", "enum": []any{"a", "b c"}}, map[string]any{"const": "x"}, map[string]any{"type": []any{"string", "null"}}, map[string]any{},
		}
		if depth == 0 || rng.IntN(3) == 0 {
			return prim[rng.IntN(len(prim))]
		}
		switch rng.IntN(4) {
		case 0:
			return map[string]any{"type": "array", "items": schema(depth - 1)}
		case 1:
			return map[string]any{"anyOf": []any{schema(depth - 1), schema(depth - 1)}}
		default:
			props := map[string]any{}
			var required []any
			for range 1 + rng.IntN(3) {
				key := pick("path", "limit", "my-key", "a b", "class", "x.y", "日本", "id")
				p := schema(depth - 1)
				if m, ok := p.(map[string]any); ok && rng.IntN(2) == 0 {
					m["description"] = pick("The path.", "multi\nline", "has */ end", "")
				}
				props[key] = p
				if rng.IntN(2) == 0 {
					required = append(required, key)
				}
			}
			s := map[string]any{"type": "object", "properties": props}
			if len(required) > 0 {
				s["required"] = required
			}
			return s
		}
	}
	probes := []descriptionProbe{
		{Kind: "description", Models: false},
		{Kind: "description", Models: true},
	}
	for range 600 {
		p := descriptionProbe{
			Kind: "section",
			Mode: pick("on", "only"),
		}
		seen := map[string]bool{}
		for range 1 + rng.IntN(8) {
			n := name()
			if seen[n] {
				continue
			}
			seen[n] = true
			tl := oracleToolInfo{
				Name:        n,
				Description: text(),
				Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
				Exposure:    pick("direct", "codemode", "codemode", "deferred"),
			}
			if rng.IntN(2) == 0 {
				tl.Parameters = schema(3)
			}
			if rng.IntN(3) == 0 {
				tl.OutputSchema = schema(2)
			}
			if rng.IntN(6) == 0 {
				// An MCP CallToolResult output schema: content array of objects, boolean isError, object _meta and an optional structuredContent.
				properties := map[string]any{"content": map[string]any{"type": "array", "items": map[string]any{"type": "object"}}, "isError": map[string]any{"type": "boolean"}, "_meta": map[string]any{"type": "object"}}
				switch rng.IntN(3) {
				case 0:
					properties["structuredContent"] = schema(2)
				case 1:
					properties["structuredContent"] = true
				}
				tl.OutputSchema = map[string]any{"type": "object", "properties": properties}
			}
			if rng.IntN(3) == 0 {
				ns := &oracleNamespace{Name: pick("mcp__github", "mcp__docs", "Alpha", "zeta", "my server", "Zeta", "alpha", "béta", "Beta", "mcp__Docs")}
				if rng.IntN(2) == 0 {
					ns.Description = pick("GitHub server", "  spaced ", "multi\nline", "\ufeff", "\u0085server\u00a0")
				}
				if rng.IntN(3) == 0 {
					ns.Instructions = "Be careful."
				}
				tl.Namespace = ns
			}
			if rng.IntN(4) == 0 {
				tl.PromptGuidelines = []string{pick("Use it.", "  ", "", " padded guideline ", "multi\nline", "\ufeff", "\u0085", "\u00a0guide\ufeff")}
				if rng.IntN(2) == 0 {
					tl.PromptGuidelines = append(tl.PromptGuidelines, "Second.")
				}
			}
			if rng.IntN(2) == 0 {
				p.Active = append(p.Active, n)
			}
			p.Tools = append(p.Tools, tl)
		}
		if rng.IntN(2) == 0 {
			// Fixed budgets, and random ones so that a section's cost sometimes equals the remaining budget exactly.
			b := []int{0, 1, 20, 60, 150, 400, 1000, 3000}[rng.IntN(8)]
			if rng.IntN(3) != 0 {
				b = rng.IntN(500)
			}
			p.Budget = b
		}
		probes = append(probes, p)
	}
	return probes
}

// goDescription is PiG's output for a probe and the text of its error.
func goDescription(p descriptionProbe) (string, string) {
	if p.Kind == "description" {
		return codemode.Definition(codemode.Options{Models: p.Models}).Description, ""
	}
	var tools []extension.ToolInfo
	for _, tl := range p.Tools {
		params, _ := json.Marshal(tl.Parameters)
		ti := extension.ToolInfo{
			Name:             tl.Name,
			Description:      tl.Description,
			Parameters:       params,
			PromptGuidelines: tl.PromptGuidelines,
			Exposure:         extension.ToolExposure(tl.Exposure),
		}
		if tl.OutputSchema != nil {
			ti.OutputSchema, _ = json.Marshal(tl.OutputSchema)
		}
		if tl.Namespace != nil {
			ti.Namespace = &extension.ToolNamespace{
				Name:         tl.Namespace.Name,
				Description:  tl.Namespace.Description,
				Instructions: tl.Namespace.Instructions,
				Aliases:      tl.Namespace.Aliases,
			}
		}
		tools = append(tools, ti)
	}
	active := make(map[string]bool, len(p.Active))
	for _, name := range p.Active {
		active[name] = true
	}
	section, _ := codemode.CreateCodemodeSection(tools, nil, active, p.Mode, p.Budget)
	return section, ""
}

// TestCodemodeDescriptionProbesDump prints the corpus for the Pi side of the extensions-runtime/79 parity scenario.
func TestCodemodeDescriptionProbesDump(t *testing.T) {
	line, err := json.Marshal(descriptionProbes())
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("codemode-description-probes:%s\n", line)
}

// TestCodemodeDescriptionProbesParity prints PiG's description/section of each probe as one JSON line [text, error], the docs path replaced, for the extensions-runtime/79 parity scenario.
func TestCodemodeDescriptionProbesParity(t *testing.T) {
	for _, p := range descriptionProbes() {
		text, errText := goDescription(p)
		var out bytes.Buffer
		encoder := json.NewEncoder(&out)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode([]string{docsPath.ReplaceAllString(text, "When a script does not work as described: <docs>."), errText}); err != nil {
			t.Fatal(err)
		}
		fmt.Printf("codemode-description-observation:%s", out.String())
	}
}
