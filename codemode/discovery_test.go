package codemode

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

// pi: packages/codemode/src/ranking.ts
// Ports packages/codemode/test/discovery.test.ts and packages/codemode/test/ranking.test.ts (schema references).

func TestDiscover(t *testing.T) {
	content := json.RawMessage(`{"title":"McpContent","type":"object","properties":{"type":{"enum":["text","image"]},"text":{"type":"string"}},"required":["type"]}`)
	resultSchema := func(structured string) json.RawMessage {
		return json.RawMessage(`{"type":"object","properties":{"content":{"type":"array","items":` + string(content) + `},"structuredContent":` + structured + `},"required":["content"]}`)
	}
	catalog := DiscoveryCatalog{
		Namespaces: []DiscoveryNamespace{
			{Name: "mcp__github", Description: "GitHub", Instructions: "Repositories are owner/name."},
			{Name: "billing", Description: "Invoices", Aliases: []string{"money"}},
		},
		Tools: []DiscoveryTool{
			{
				Name:         "mcp__github__get_release",
				Namespace:    "mcp__github",
				Description:  "Get the latest release of a repository. Drafts are left out.",
				InputSchema:  json.RawMessage(`{"type":"object","properties":{"repo":{"type":"string","description":"Repository, e.g. octo/cat."}},"required":["repo"]}`),
				OutputSchema: resultSchema(`{"type":"object","properties":{"tag":{"type":"string"},"author":{"type":"object","properties":{"login":{"type":"string"}}}}}`),
			},
			{
				Name:         "mcp__github__list_issues",
				Namespace:    "mcp__github",
				Description:  "List issues of a repository.",
				InputSchema:  json.RawMessage(`{"type":"object","properties":{"repo":{"type":"string"},"state":{"enum":["open","closed"]}}}`),
				OutputSchema: resultSchema(`{}`),
			},
			{
				Name:         "list_invoices",
				Namespace:    "billing",
				Description:  "List invoices of an account.\nPages hold 10; pass next_cursor for the next page.",
				InputSchema:  json.RawMessage(`{"type":"object","properties":{"account":{"type":"string","description":"Account slug"}},"required":["account"]}`),
				OutputSchema: json.RawMessage(`{"type":"object","properties":{"amount":{"type":"integer","description":"Cents"}}}`),
			},
			{
				Name:        "read",
				Description: "Read a file.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`),
			},
		},
	}

	api := func(t *testing.T, cat DiscoveryCatalog, argsJSON string) string {
		t.Helper()
		raw, err := Discover(cat, DiscoveryGlobalAPI, json.RawMessage(argsJSON))
		if err != nil {
			t.Fatalf("Discover(api, %s) error: %v", argsJSON, err)
		}
		var out string
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("unmarshal api result %s: %v", raw, err)
		}
		return out
	}

	t.Run("shows a small namespace whole, under its header, in any spelling", func(t *testing.T) {
		text := api(t, catalog, `["GitHub"]`)
		if want := api(t, catalog, `["mcp__github"]`); text != want {
			t.Errorf("api(GitHub) != api(mcp__github):\ngot:\n%s\nwant:\n%s", text, want)
		}
		if !strings.Contains(text, "// mcp__github\n// Repositories are owner/name.") {
			t.Errorf("missing header in:\n%s", text)
		}
		if !strings.Contains(text, "// Get the latest release of a repository. Drafts are left out.") {
			t.Errorf("missing full description in:\n%s", text)
		}
		wantSig := "tools.mcp__github__get_release(args: { repo: string /* Repository, e.g. octo/cat */ }): Promise<{ content: McpContent[]; structuredContent?: { tag?: string; author?: { login?: string } } }>;"
		if !strings.Contains(text, wantSig) {
			t.Errorf("missing signature %q in:\n%s", wantSig, text)
		}
		// A titled type is declared once per answer.
		if count := strings.Count(text, "type McpContent = "); count != 1 {
			t.Errorf("type McpContent count = %d, want 1 in:\n%s", count, text)
		}
		if got := api(t, catalog, `["money"]`); !strings.Contains(got, "tools.list_invoices(") {
			t.Errorf("api(money) = %s, want tools.list_invoices(", got)
		}
	})

	t.Run("shows a large namespace as an index of its tool names", func(t *testing.T) {
		tools := make([]DiscoveryTool, 300)
		for i := range tools {
			tools[i] = DiscoveryTool{
				Name:        fmt.Sprintf("big__tool_%d", i),
				Namespace:   "big",
				Description: fmt.Sprintf("Tool number %d does a thing with a long description of what exactly it does.", i),
				InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}}}`),
			}
		}
		many := DiscoveryCatalog{Namespaces: []DiscoveryNamespace{{Name: "big"}}, Tools: tools}
		text := api(t, many, `["big"]`)
		wantRe := regexp.MustCompile(`^// big\n// 300 tools, called as tools\.big__<name>\(args\)\. Signatures, several names at once: api\("tool_0", "tool_1"\); search: api\(\{ query: "what you want to do", namespace: "big" \}\)\.\ntool_0, tool_1, `)
		if !wantRe.MatchString(text) {
			t.Errorf("large namespace index mismatch:\n%.240s", text)
		}
		if got, want := api(t, many, `[{"tool":"tool_7"}]`), "// api() takes tool and namespace names, { query, namespace?, limit? } and { namespace }"; got != want {
			t.Errorf("api({tool}) = %q, want %q", got, want)
		}
		if got := api(t, many, `["tool_7"]`); !strings.Contains(got, "tools.big__tool_7(") {
			t.Errorf("api(tool_7) = %s", got)
		}
	})

	t.Run("shows tools by name with their whole description and field notes", func(t *testing.T) {
		text := api(t, catalog, `["billing.list_invoices"]`)
		if want := api(t, catalog, `["list_invoices"]`); text != want {
			t.Errorf("api(billing.list_invoices) != api(list_invoices)")
		}
		if !strings.Contains(text, "// List invoices of an account.\n// Pages hold 10; pass next_cursor for the next page.") {
			t.Errorf("missing multi-line description in:\n%s", text)
		}
		if !strings.Contains(text, "Promise<{ amount?: number /* Cents */ }>") {
			t.Errorf("missing output field note in:\n%s", text)
		}
	})

	t.Run("never shows a titled type with less detail than a use asks for", func(t *testing.T) {
		note := "The item's name, " + strings.Repeat("long ", 40) + "end."
		item := fmt.Sprintf(`{"title":"Item","type":"object","properties":{"name":{"type":"string","description":%q}}}`, note)
		shop := DiscoveryCatalog{
			Tools: []DiscoveryTool{{
				Name:        "shop_create",
				Description: "Create an item.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"item":` + item + `}}`),
			}},
		}
		text := api(t, shop, `[{"query":"create item"},"shop_create"]`)
		if want := note[:len(note)-1] + " */"; !strings.Contains(text, want) {
			t.Errorf("titled type truncated note in:\n%s", text)
		}
	})

	t.Run("finds a tool by its name within its namespace, and every tool a spelling fits", func(t *testing.T) {
		mk := func(name string) DiscoveryTool {
			return DiscoveryTool{Name: name, Namespace: "notes", Description: name + "."}
		}
		notes := DiscoveryCatalog{
			Namespaces: []DiscoveryNamespace{{Name: "notes"}},
			Tools:      []DiscoveryTool{mk("notes__list"), mk("notes__read")},
		}
		want := "// notes\n// notes__list.\ntools.notes__list(args: unknown): Promise<unknown>;"
		for _, name := range []string{"notes.list", "Notes/list", "notes__list", "list"} {
			if got := api(t, notes, fmt.Sprintf(`[%q]`, name)); got != want {
				t.Errorf("api(%q) = %q, want %q", name, got, want)
			}
		}
		// The tool a spelling names by its full name wins: `tools.notes.list()` calls `notes__list`, not `list`.
		withBare := DiscoveryCatalog{Namespaces: notes.Namespaces, Tools: append(append([]DiscoveryTool(nil), notes.Tools...), mk("list"))}
		withList := api(t, withBare, `["notes.list"]`)
		if !strings.Contains(withList, "tools.notes__list(") || strings.Contains(withList, "tools.list(") {
			t.Errorf("api(notes.list) = %s, want only tools.notes__list", withList)
		}
		// A bare name that fits tools of several namespaces shows them all.
		books := DiscoveryTool{Name: "books__list", Namespace: "books", Description: "books__list."}
		shelves := DiscoveryCatalog{
			Namespaces: append(append([]DiscoveryNamespace(nil), notes.Namespaces...), DiscoveryNamespace{Name: "books"}),
			Tools:      append(append([]DiscoveryTool(nil), notes.Tools...), books),
		}
		both := api(t, shelves, `["list"]`)
		if !strings.Contains(both, "tools.notes__list(") || !strings.Contains(both, "tools.books__list(") {
			t.Errorf("api(list) = %s, want both tools", both)
		}
		// `_` is no separator: `notes.list` does not name `notes_list`.
		single := DiscoveryCatalog{Namespaces: notes.Namespaces, Tools: []DiscoveryTool{mk("notes_list")}}
		if got := api(t, single, `["notes.list"]`); !strings.Contains(got, `// no namespace or tool named "notes.list"`) {
			t.Errorf("api(notes.list) on notes_list = %s", got)
		}
	})

	t.Run("searches, showing the first hits as signatures and the rest one line each", func(t *testing.T) {
		text := api(t, catalog, `[{"query":"repository issues release invoices file"}]`)
		if !strings.Contains(text, `// best matches for "repository issues release invoices file"`) {
			t.Errorf("missing search header in:\n%s", text)
		}
		if !strings.Contains(text, `// full signatures: api("<name>")`) {
			t.Errorf("missing full signatures footer in:\n%s", text)
		}
		if !regexp.MustCompile(`\n\w+\([a-z?, ]*\) — `).MatchString(text) {
			t.Errorf("missing brief line in:\n%s", text)
		}
		if got := api(t, catalog, `["latest release"]`); !strings.Contains(got, `// no namespace or tool named "latest release"; searching instead`) {
			t.Errorf("fallback search = %s", got)
		}
		if got, want := api(t, catalog, `[{"namespace":"billing"}]`), api(t, catalog, `["billing"]`); got != want {
			t.Errorf("api({namespace:billing}) != api(billing)")
		}
		if got, want := api(t, catalog, `[{"query":"invoices","namespace":"billing"}]`), api(t, catalog, `["billing"]`); got != want {
			t.Errorf("search in small namespace should show whole namespace")
		}
		if got, want := api(t, catalog, `[{"query":"x","namespace":"nope"}]`), `// no namespace named "nope"`; got != want {
			t.Errorf("api(nope) = %q, want %q", got, want)
		}
	})

	t.Run("shows a search hit's short description whole", func(t *testing.T) {
		got := api(t, catalog, `[{"query":"invoices account","limit":1}]`)
		if !strings.Contains(got, "// List invoices of an account.\n// Pages hold 10; pass next_cursor for the next page.") {
			t.Errorf("hit description = %s", got)
		}
	})

	t.Run("outlines outputs in search hits", func(t *testing.T) {
		text := api(t, catalog, `[{"query":"latest release","limit":1}]`)
		if !strings.Contains(text, "structuredContent?: { tag?: string; author?: {…} }") {
			t.Errorf("outlined output missing in:\n%s", text)
		}
	})

	t.Run("leaves the namespace's own text out when searching within it", func(t *testing.T) {
		raw, err := Discover(catalog, DiscoveryGlobalSearchTools, json.RawMessage(`["drafts",{"namespace":"github"}]`))
		if err != nil {
			t.Fatal(err)
		}
		var found []struct{ Name string }
		if err := json.Unmarshal(raw, &found); err != nil {
			t.Fatal(err)
		}
		if len(found) != 1 || found[0].Name != "mcp__github__get_release" {
			t.Errorf("searchTools(drafts, github) = %+v", found)
		}
		emptyRaw, err := Discover(catalog, DiscoveryGlobalSearchTools, json.RawMessage(`["owner name",{"namespace":"github"}]`))
		if err != nil {
			t.Fatal(err)
		}
		if string(emptyRaw) != "[]" {
			t.Errorf("searchTools(owner name, github) = %s, want []", emptyRaw)
		}
	})

	t.Run("keeps answering searchTools(), describeTool() and describeNamespace()", func(t *testing.T) {
		raw, err := Discover(catalog, DiscoveryGlobalDescribeTool, json.RawMessage(`["read"]`))
		if err != nil {
			t.Fatal(err)
		}
		var described string
		if err := json.Unmarshal(raw, &described); err != nil || !strings.Contains(described, "codemode tool declaration:") {
			t.Errorf("describeTool(read) = %s, %v", raw, err)
		}
		none, err := Discover(catalog, DiscoveryGlobalDescribeTool, json.RawMessage(`["nope"]`))
		if err != nil || none != nil {
			t.Errorf("describeTool(nope) = %s, %v, want nil", none, err)
		}
		nsRaw, err := Discover(catalog, DiscoveryGlobalDescribeNamespace, json.RawMessage(`["money"]`))
		if err != nil {
			t.Fatal(err)
		}
		var ns map[string]any
		if err := json.Unmarshal(nsRaw, &ns); err != nil {
			t.Fatal(err)
		}
		wantNS := map[string]any{"name": "billing", "description": "Invoices", "tools": []any{"list_invoices"}}
		if !reflect.DeepEqual(ns, wantNS) {
			t.Errorf("describeNamespace(money) = %#v, want %#v", ns, wantNS)
		}
		if _, err := Discover(catalog, DiscoveryGlobalSearchTools, json.RawMessage(`[1]`)); err == nil || err.Error() != "searchTools() expects a query string" {
			t.Errorf("searchTools(1) err = %v", err)
		}
	})
}

func TestCodemodeSection(t *testing.T) {
	mk := func(name, description, namespace string) DiscoveryTool {
		return DiscoveryTool{
			Name:         name,
			Description:  description,
			Namespace:    namespace,
			InputSchema:  json.RawMessage(`{"type":"object","properties":{}}`),
			OutputSchema: json.RawMessage(`{"type":"string"}`),
		}
	}
	catalog := DiscoveryCatalog{
		Tools: []DiscoveryTool{
			mk("read_notes", "Read notes.", ""),
			mk("mcp__github__a", "GitHub a.", "mcp__github"),
			mk("mcp__github__b", "GitHub b.", "mcp__github"),
			mk("mcp__github__c", "GitHub c.", "mcp__github"),
			mk("mcp__docs__search", "Search docs.", "mcp__docs"),
			mk("mcp__docs__long", strings.Repeat("Long ", 200), "mcp__docs"),
		},
		Namespaces: []DiscoveryNamespace{
			{Name: "mcp__github", Description: "GitHub server", Instructions: "Long usage guide."},
			{Name: "mcp__docs"},
		},
	}

	t.Run("lists tool names and namespaces, without instructions, with a zero budget", func(t *testing.T) {
		got, ok := CodemodeSection(catalog, 0, nil)
		want := `Tools scripts can call: read_notes
Namespaces of tools scripts can call; a namespace is not a tool, api("<namespace>") shows its tools:
- mcp__docs
- mcp__github: GitHub server`
		if !ok || got != want {
			t.Errorf("CodemodeSection(0) = (%q, %v), want (%q, true)", got, ok, want)
		}
	})

	t.Run("fills the budget round-robin, cheapest first", func(t *testing.T) {
		section, ok := CodemodeSection(catalog, 170, nil)
		if !ok {
			t.Fatal("expected section")
		}
		if !strings.Contains(section, "### `read_notes`") {
			t.Errorf("missing read_notes in:\n%s", section)
		}
		if strings.Contains(section, "Tools scripts can call:") {
			t.Errorf("unexpected unlisted line in:\n%s", section)
		}
		if !strings.Contains(section, "- mcp__docs\n\n### `mcp__docs__search`") {
			t.Errorf("missing mcp__docs__search in:\n%s", section)
		}
		if strings.Contains(section, "### `mcp__docs__long`") {
			t.Errorf("unexpected mcp__docs__long in:\n%s", section)
		}
		if !strings.Contains(section, "- mcp__github: GitHub server\n\n### `mcp__github") {
			t.Errorf("missing mcp__github tool in:\n%s", section)
		}
		again, _ := CodemodeSection(catalog, 170, nil)
		if again != section {
			t.Errorf("CodemodeSection not deterministic")
		}
	})

	t.Run("shortens namespace descriptions to fit, keeping every name", func(t *testing.T) {
		namespaces := make([]DiscoveryNamespace, 100)
		for i := range namespaces {
			namespaces[i] = DiscoveryNamespace{Name: fmt.Sprintf("ns%d", i), Description: strings.Repeat("x", 400)}
		}
		section, ok := CodemodeSection(DiscoveryCatalog{Namespaces: namespaces}, 0, nil)
		if !ok {
			t.Fatal("expected section")
		}
		lines := strings.Split(section, "\n")[1:]
		if len(lines) != 100 {
			t.Fatalf("len(lines) = %d, want 100", len(lines))
		}
		if got := utf8.RuneCountInString(strings.Join(lines, "\n")); got > 4096 {
			t.Errorf("lines length = %d, want <= 4096", got)
		}
		if !regexp.MustCompile(`^- ns99: x+…$`).MatchString(lines[99]) {
			t.Errorf("lines[99] = %q", lines[99])
		}
	})

	t.Run("shows inline tools whatever the budget, and nothing for an empty catalog", func(t *testing.T) {
		section, ok := CodemodeSection(catalog, 0, map[string]bool{"mcp__docs__long": true})
		if !ok {
			t.Fatal("expected section")
		}
		if !strings.Contains(section, "- mcp__docs\n\n### `mcp__docs__long`") {
			t.Errorf("missing inline tool in:\n%s", section)
		}
		if strings.Contains(section, "### `mcp__docs__search`") {
			t.Errorf("unexpected non-inline tool in:\n%s", section)
		}
		if _, ok := CodemodeSection(DiscoveryCatalog{}, 1000, nil); ok {
			t.Error("expected empty catalog to return false")
		}
	})
}

func TestToolSearchTextSchemaRefs(t *testing.T) {
	searchText := func(schema string) string {
		return ToolSearchText("Inspect records", json.RawMessage(schema))
	}
	if got, want := searchText(`{"type":"object","properties":{"options":{"$ref":"#/$defs/options"}},"$defs":{"options":{"type":"object","properties":{"mode":{"type":"string","description":"reconciliation"}}}}}`),
		"Inspect records options mode reconciliation"; got != want {
		t.Errorf("local ref = %q, want %q", got, want)
	}
	if got, want := searchText(`{"type":"object","properties":{"range":{"$ref":"#/$defs/date~1range"}},"$defs":{"date/range":{"description":"fiscal period"}}}`),
		"Inspect records range fiscal period"; got != want {
		t.Errorf("escaped pointer = %q, want %q", got, want)
	}
	if got, want := searchText(`{"type":"object","properties":{"root":{"$ref":"#/$defs/node"},"other":{"$ref":"#/$defs/node"},"self":{"$ref":"#"}},"$defs":{"node":{"description":"tree node","properties":{"children":{"type":"array","items":{"$ref":"#/$defs/node"}}}}}}`),
		"Inspect records root tree node children other self"; got != want {
		t.Errorf("recursive/shared = %q, want %q", got, want)
	}
	if got, want := searchText(`{"type":"object","properties":{"remote":{"$ref":"https://example.com/schema.json#/$defs/x"},"missing":{"$ref":"#/$defs/missing"},"malformed":{"$ref":"#/$defs/%E0%A4%A"}},"$defs":{"unused":{"description":"reconciliation"}}}`),
		"Inspect records remote missing malformed"; got != want {
		t.Errorf("unreferenced/remote/missing = %q, want %q", got, want)
	}
}

// Ports packages/codemode/test/discovery.test.ts "offeredToolsLine" (Pi 3b308631d).
func TestOfferedToolsLine(t *testing.T) {
	mcpResult := json.RawMessage(`{"type":"object","properties":{"content":{"type":"array"},"structuredContent":{},"isError":{"type":"boolean"}},"required":["content"]}`)
	t.Run("names the script call and result of tools that do not resolve to text, sharing entries of the same shape", func(t *testing.T) {
		line, ok := OfferedToolsLine([]DiscoveryTool{
			{Name: "read", OutputSchema: json.RawMessage(`{"type":"string"}`)},
			{Name: "bash", OutputSchema: json.RawMessage(`{"type":"object","properties":{"output":{"type":"string"},"exitCode":{"type":"number"}},"required":["output","exitCode"]}`)},
			{Name: "mcp__billing__list_invoices", OutputSchema: mcpResult},
			{Name: "mcp__dev-radius__search", OutputSchema: mcpResult},
		})
		want := "In scripts, the tools you are offered resolve to text, except: `tools.bash()` to `{ output, exitCode }`; `tools.mcp__billing__list_invoices()`, `tools.mcp__dev_radius__search()` to `{ content, structuredContent?, isError? }`."
		if !ok || line != want {
			t.Errorf("OfferedToolsLine = (%q, %v), want (%q, true)", line, ok, want)
		}
	})
	t.Run("says nothing when every tool resolves to text", func(t *testing.T) {
		if line, ok := OfferedToolsLine([]DiscoveryTool{{Name: "edit", OutputSchema: json.RawMessage(`{"type":"string"}`)}}); ok || line != "" {
			t.Errorf("text-only = (%q, %v), want (\"\", false)", line, ok)
		}
		if line, ok := OfferedToolsLine(nil); ok || line != "" {
			t.Errorf("empty = (%q, %v), want (\"\", false)", line, ok)
		}
	})
}

func TestCodemodeDescriptionStatesPlainJSSandbox(t *testing.T) {
	const want = "The sandbox is plain JavaScript without Node or browser APIs (no `process`, `require`, `fs`, `fetch` or timers): reach files, commands and the network through tools."
	if !strings.Contains(CodemodeDescription, want) {
		t.Fatalf("CodemodeDescription missing plain JS sandbox guidance:\n%s", CodemodeDescription)
	}
}
