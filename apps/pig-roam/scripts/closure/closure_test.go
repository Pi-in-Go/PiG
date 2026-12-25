// SPDX-License-Identifier: MIT
package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/server"
	"github.com/tdewolff/parse/v2/js"
)

func TestUIRouteClosure(t *testing.T) {
	root := filepath.Join("..", "..")
	if err := routes(root, false); err != nil {
		t.Fatal(err)
	}
}

func TestLiveRegistry(t *testing.T) {
	dir := t.TempDir()
	s, err := server.New(server.Config{CWD: dir, IsolatedRoot: dir})
	if err != nil {
		t.Fatal(err)
	}
	found, err := readServer(filepath.Join("..", "..", "internal", "server"))
	if err != nil {
		t.Fatal(err)
	}
	audience := map[server.RouteAudience]string{server.AudienceOwner: "AudienceOwner", server.AudienceSignedIn: "AudienceSignedIn", server.AudienceShared: "AudienceShared", server.AudienceChat: "AudienceChat", server.AudiencePublic: "AudiencePublic"}
	for _, route := range s.RegisteredRoutes() {
		entry := found[route.Pattern]
		if entry == nil || entry.audience != audience[route.Audience] {
			t.Errorf("%s: expected live audience %s, extracted %+v", route.Pattern, route.Audience, entry)
		}
		delete(found, route.Pattern)
	}
	for p := range found {
		t.Errorf("unregistered route %s", p)
	}
}

func TestPluginInterfaceClosure(t *testing.T) {
	if err := checkInterfaces(filepath.Join("..", ".."), os.Getenv("PI_UPSTREAM")); err != nil {
		t.Fatal(err)
	}
}

func TestDispatchIsolation(t *testing.T) {
	r, err := readServer(filepath.Join("..", "..", "internal", "server"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		method, path string
		valid        bool
	}{
		{"GET", "/api/not-a-route", false}, {"POST", "/api/health", false},
		{"GET", "/api/i18n/ja", true}, {"GET", "/api/i18n/unavailable", false},
		{"POST", "/api/terminals/123/resize", true}, {"DELETE", "/api/terminals/123/resize", false},
		{"POST", "/api/terminals/123", false}, {"POST", "/api/terminals/123/other", false},
		{"POST", "/api/terminals/a/b/resize", false}, {"GET", "/api/providers/oauth/attempts/abc/answer", false},
		{"POST", "/api/providers/oauth/attempts/abc/answer", true},
		{"GET", "/api/mcp/servers/one/toggle", false}, {"POST", "/api/mcp/servers/one/toggle", true},
		{"POST", "/api/things/workspaces/linkable", false}, {"GET", "/api/things/workspaces/linkable", true},
		{"POST", "/api/durable/conversations/a/export", false}, {"GET", "/api/durable/conversations/a/export", true},
		{"GET", "/api/durable/conversations/a/entries", true}, {"DELETE", "/api/durable/conversations/a/entries", false},
	} {
		if err := r.check(request{"sample.ts", c.method, c.path}); (err == nil) != c.valid {
			t.Errorf("%s %s expected valid=%t, got %v", c.method, c.path, c.valid, err)
		}
	}
}

func scanUI(src string) ([]request, error) {
	tree, err := parseJS("sample.ts", src)
	if err != nil {
		return nil, err
	}
	u := unit{file: "sample.ts", defs: map[*js.Var]js.IExpr{}, helpers: map[string]js.IExpr{}}
	return u.requests(tree)
}
func TestAdapterPathsAndMethods(t *testing.T) {
	got, err := scanUI(`
 // fetch("/removed")
 const sample = 'shell.apiFetch("/not-an-endpoint")';
 const send = (host: Host, path: string, init?: RequestInit) => host.apiFetch<Array<Record<string, unknown>>>(path, init);
 function save(path: string) { return send(shell, path, {method: "POST"}); }
 save("/api/terminals/" + encodeURIComponent(id) + "/resize?cols=80");
 const read = shell.fetchResponse.bind(shell);
 read(flag ? "/api/health" : "/api/runtime");
 const opts = { method: "delete" };
 fetch("/api/terminals/42", { ...opts });
 shell.fetchResponse?.("/api/workspace/file/download?path=a", {method:"HEAD"});`)
	if err != nil {
		t.Fatal(err)
	}
	want := []request{{"sample.ts", "POST", "/api/terminals/{id}/resize"}, {"sample.ts", "GET", "/api/health"}, {"sample.ts", "GET", "/api/runtime"}, {"sample.ts", "DELETE", "/api/terminals/42"}, {"sample.ts", "HEAD", "/api/workspace/file/download"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v; want %+v", got, want)
	}
	for _, src := range []string{`fetch(computeEndpoint())`, `shell.apiFetch("/api/health", loadOptions())`, `fetch("/api/health", {method: "GET", ...unknown})`} {
		if _, err := scanUI(src); err == nil {
			t.Errorf("silently accepted %s", src)
		}
	}
}

func TestExtractAndRequireNamedEvidence(t *testing.T) {
	root := t.TempDir()
	write := func(path, src string) {
		t.Helper()
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("apps/p4/plugins/sample/plugin.json", `{"name":"pi.sample"}`)
	write("apps/p4/plugins/sample/web.ts", `
 const samplePlugin = plugin("pi.sample");
 export const Page=samplePlugin.view<Row>("page");
 export const Menu=samplePlugin.registry("menu");
 export const Open={id:samplePlugin.id("open"),title:"Open"};
 export const Saved=samplePlugin.entry("saved");
 export const Task=samplePlugin.remote("task", {start:method({})});
 export const List=defineTool({name:"list"});
 export const Routes={"GET /items": list};`)
	write("apps/p4/plugins/sample/test/test.ts", `samplePlugin.view("only-in-tests")`)
	s, err := extract(root)
	if err != nil {
		t.Fatal(err)
	}
	expected := `sample/api remote:task
sample/command open
sample/event entry:saved
sample/http web:GET:/items
sample/plugin sample
sample/rpc Task.start
sample/slot registry:menu
sample/tool List:list
sample/view view:page
`
	if s.lines() != expected {
		t.Fatalf("extracted:\n%s", s.lines())
	}
	write("docs/parity/plugin-interfaces.txt", "# earendil-works/pi "+upstreamRevision+"\n"+expected)
	write("internal/page.ts", `export function showPage() { return document.createElement("section"); }`)
	var ledger strings.Builder
	ledger.WriteString("\n- **native** — Native shell only.\n```plugin-closure\n")
	for line := range strings.Lines(expected) {
		group, id, _ := strings.Cut(line, " ")
		if group != "sample/view" {
			ledger.WriteString(group + " !native " + id)
		}
	}
	prefix := ledger.String()
	const row = "sample/view internal/page.ts#showPage view:page\n"
	for _, tc := range []struct{ row, problem string }{{row, ""}, {"", "unaccounted"}, {row + row, "duplicate"}, {"sample/view !none view:page\n", "undocumented"}} {
		write("docs/parity/DIVERGENCES.md", prefix+tc.row+"```\n")
		err := checkInterfaces(root, root)
		if tc.problem == "" && err != nil || tc.problem != "" && (err == nil || !strings.Contains(err.Error(), tc.problem)) {
			t.Errorf("expected %q, got %v", tc.problem, err)
		}
	}
	write("docs/parity/DIVERGENCES.md", prefix+row+"```\n")
	write("internal/page.ts", `// function showPage() {}
 export function showPageDetails() { return 42; }`)
	if err := checkInterfaces(root, root); err == nil || !strings.Contains(err.Error(), "missing implementation") {
		t.Fatalf("deleted implementation: %v", err)
	}
}
