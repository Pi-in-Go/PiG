package codemode_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/codemode"
)

// Ports .upstream/main d3a56cf94 packages/codemode/test/{sandbox,discovery,deterministic}.test.ts.

func TestSandboxPendingNamespaces(t *testing.T) {
	box, err := codemode.NewSandbox(codemode.SandboxOptions{
		Tools: []codemode.Tool{
			{Name: "mcp__radius__members_list", Execute: func(context.Context, json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`"members"`), nil
			}},
			{Name: "mcp__docs__list", Execute: func(context.Context, json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`"listed"`), nil
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = box.Close() })

	var called []string
	pending := codemode.ExecuteOptions{
		PendingNamespaces: []string{"mcp__docs", "mcp__docs__deep"},
		ExecutePending: func(_ context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
			called = append(called, name)
			return json.Marshal(map[string]any{"name": name, "args": args})
		},
	}
	result, err := box.Execute(t.Context(), `
		return [
			await tools.mcp__docs__search({ q: 1 }),
			await tools.mcp__docs.search({ q: 2 }),
			await tools.mcp.docs.search({ q: 3 }),
			await tools.MCP.Docs.Search({ q: 4 }),
			await tools.MCP__Docs__Search({ q: 5 }),
			// A tool already there wins over a pending call, also spelled otherwise.
			await tools.mcp.docs.List(),
			await tools.MCP.Radius.members_list(),
			// The longest pending namespace, and names below a pending tool's.
			await tools.mcp.docs.deep.x({ q: 6 }),
			await tools.mcp.docs.a.b({ q: 7 }),
			"mcp__docs__search" in tools,
		];
	`, pending)
	if err != nil {
		t.Fatal(err)
	}
	if !result.OK {
		t.Fatalf("unexpected script error: %+v", result.Error)
	}
	var got []any
	if err := json.Unmarshal(result.Value, &got); err != nil {
		t.Fatal(err)
	}
	want := []any{
		map[string]any{"name": "mcp__docs__search", "args": map[string]any{"q": float64(1)}},
		map[string]any{"name": "mcp__docs__search", "args": map[string]any{"q": float64(2)}},
		map[string]any{"name": "mcp__docs__search", "args": map[string]any{"q": float64(3)}},
		map[string]any{"name": "mcp__docs__Search", "args": map[string]any{"q": float64(4)}},
		map[string]any{"name": "mcp__docs__Search", "args": map[string]any{"q": float64(5)}},
		"listed",
		"members",
		map[string]any{"name": "mcp__docs__deep__x", "args": map[string]any{"q": float64(6)}},
		map[string]any{"name": "mcp__docs__a__b", "args": map[string]any{"q": float64(7)}},
		false,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("value =\n %#v\nwant\n %#v", got, want)
	}
	if len(called) != 7 {
		t.Fatalf("called len = %d, want 7 (%v)", len(called), called)
	}

	nsRes, err := box.Execute(t.Context(), "return await tools.mcp__docs__deep({});", pending)
	if err != nil || !nsRes.OK {
		t.Fatalf("nsRes = %+v, %v", nsRes, err)
	}
	var nsVal map[string]any
	if err := json.Unmarshal(nsRes.Value, &nsVal); err != nil || nsVal["name"] != "mcp__docs__deep" {
		t.Fatalf("nsVal = %+v, %v", nsVal, err)
	}

	mcpRes, err := box.Execute(t.Context(), "return await tools.mcp({});", pending)
	if err != nil || mcpRes.OK || !strings.Contains(mcpRes.Error.Message, "tools.mcp is a namespace, not a tool") {
		t.Fatalf("mcpRes = %+v, %v", mcpRes, err)
	}
	otherRes, err := box.Execute(t.Context(), "return tools.mcp__other__search;", pending)
	if err != nil || otherRes.OK || !strings.Contains(otherRes.Error.Message, "tools.mcp__other__search does not exist.") {
		t.Fatalf("otherRes = %+v, %v", otherRes, err)
	}
	withoutRes, err := box.Execute(t.Context(), "return tools.mcp__docs__search;", codemode.ExecuteOptions{})
	if err != nil || withoutRes.OK || !strings.Contains(withoutRes.Error.Message, "tools.mcp__docs__search does not exist.") {
		t.Fatalf("withoutRes = %+v, %v", withoutRes, err)
	}
}

func TestSandboxNamespaceMembersAnySpelling(t *testing.T) {
	box, err := codemode.NewSandbox(codemode.SandboxOptions{
		Tools: []codemode.Tool{
			{Name: "mcp__docs__search", Execute: func(context.Context, json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`"found"`), nil
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = box.Close() })

	result, err := box.Execute(t.Context(), "return [await tools.MCP.Docs.Search(), await tools.mcp.DOCS.search()];", codemode.ExecuteOptions{})
	if err != nil || !result.OK || string(result.Value) != `["found","found"]` {
		t.Fatalf("result = %+v, %v", result, err)
	}
}

func TestDiscoveryPendingNamespaces(t *testing.T) {
	const note = "connecting: its tools are not listed yet; a call to one by name waits for it"
	pending := codemode.DiscoveryCatalog{
		Tools: []codemode.DiscoveryTool{
			{Name: "mcp__docs__search", Description: "Search.", Namespace: "mcp__docs"},
		},
		Namespaces: []codemode.DiscoveryNamespace{
			{Name: "mcp__blender", Description: "Blender", Pending: true},
			// Pending with a tool already there: not marked.
			{Name: "mcp__docs", Pending: true},
		},
	}
	section, ok := codemode.CodemodeSection(pending, 0, nil)
	if !ok {
		t.Fatal("expected section")
	}
	if !strings.Contains(section, "- mcp__blender ("+note+"): Blender") {
		t.Fatalf("section missing pending blender:\n%s", section)
	}
	if !strings.Contains(section, "\n- mcp__docs") || strings.Contains(section, "- mcp__docs (") {
		t.Fatalf("section should list mcp__docs without pending note:\n%s", section)
	}

	raw, err := codemode.Discover(pending, codemode.DiscoveryGlobalAPI, json.RawMessage(`["mcp__blender"]`))
	if err != nil {
		t.Fatal(err)
	}
	var apiText string
	_ = json.Unmarshal(raw, &apiText)
	if apiText != "// mcp__blender ("+note+")" {
		t.Fatalf("api(mcp__blender) = %q", apiText)
	}

	searchRaw, err := codemode.Discover(pending, codemode.DiscoveryGlobalAPI, json.RawMessage(`[{"query":"search"}]`))
	if err != nil {
		t.Fatal(err)
	}
	var searchText string
	_ = json.Unmarshal(searchRaw, &searchText)
	if !strings.Contains(searchText, "// not searched, still connecting: mcp__blender; look again in a later script, or call a tool by name") {
		t.Fatalf("api(search) = %q", searchText)
	}

	catalog := codemode.DiscoveryCatalog{
		Namespaces: []codemode.DiscoveryNamespace{
			{Name: "mcp__docs", Aliases: []string{"docs"}},
			{Name: "mcp__github", Aliases: []string{"github"}},
		},
	}
	named := func(global codemode.DiscoveryGlobal, args string) []string {
		list := codemode.NamedNamespaces(catalog, global, json.RawMessage(args))
		out := make([]string, len(list))
		for i, ns := range list {
			out[i] = ns.Name
		}
		return out
	}
	cases := []struct {
		global codemode.DiscoveryGlobal
		args   string
		want   []string
	}{
		{codemode.DiscoveryGlobalAPI, `["docs", "mcp__docs__search", {"query": "q"}]`, []string{"mcp__docs"}},
		{codemode.DiscoveryGlobalAPI, `[{"query": "q", "namespace": "github"}]`, []string{"mcp__github"}},
		{codemode.DiscoveryGlobalAPI, `["Docs.Search"]`, []string{"mcp__docs"}},
		{codemode.DiscoveryGlobalAPI, `["search the docs"]`, []string{}},
		{codemode.DiscoveryGlobalSearchTools, `["q"]`, []string{}},
		{codemode.DiscoveryGlobalSearchTools, `["q", {"namespace": "docs"}]`, []string{"mcp__docs"}},
		{codemode.DiscoveryGlobalDescribeTool, `["mcp__docs__search"]`, []string{"mcp__docs"}},
		{codemode.DiscoveryGlobalDescribeNamespace, `["GitHub"]`, []string{"mcp__github"}},
	}
	for _, tc := range cases {
		if got := named(tc.global, tc.args); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("NamedNamespaces(%s, %s) = %v, want %v", tc.global, tc.args, got, tc.want)
		}
	}
}

func TestDeterministicPendingNamespaces(t *testing.T) {
	box, err := codemode.NewSandbox(codemode.SandboxOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = box.Close() })

	incoming := make(chan codemode.HostCall, 4)
	run, err := box.Start(t.Context(), `return await tools.mcp.docs.search({ q: 1 });`, codemode.RunOptions{
		StartedAt:         1000,
		Seed:              1,
		PendingNamespaces: []string{"mcp__docs"},
		OnCall: func(call codemode.HostCall) {
			incoming <- call
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	call := <-incoming
	if err := run.Deliver(1, 1001, call.ID, codemode.Outcome{OK: true, Value: call.Args}); err != nil {
		t.Fatal(err)
	}
	res := run.Result()
	if !res.OK || string(res.Value) != `{"q":1}` {
		t.Fatalf("result = %+v", res)
	}
	if call.ID != 1 || call.Target != "tool" || call.Name != "mcp__docs__search" || string(call.Args) != `{"q":1}` {
		t.Fatalf("call = %+v", call)
	}
}
