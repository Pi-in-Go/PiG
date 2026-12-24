// SPDX-License-Identifier: MIT

package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/fleet"
)

// The page said "connected" of every server that was not turned off. Now it says what pig found.
func TestMCPServersShowTheirRealState(t *testing.T) {
	c := startTurns(t)
	iso := filepath.Dir(filepath.Dir(c.dir))
	bin := filepath.Join(iso, "home", ".local", "bin", "pig")
	global := filepath.Join(c.srv.agentDir(), "mcp.json")
	cwd := c.srv.currentCWD()
	project := filepath.Join(cwd, ".pig", "mcp.json")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(global, `{"mcpServers":{"docs":{"command":"docs"},"mail":{"url":"https://mail.test/mcp?key=hunter22"},"bad":{"command":"bad","env":{"TOKEN":"s3cretvalue"}},"off":{"command":"off","enabled":false}}}`)
	write(project, `{"mcpServers":{"local":{"command":"local"}}}`)
	write(bin, `#!/bin/sh
[ "$*" = "mcp list --json" ] || exit 0
echo x >> '`+c.logs+`/checks'
[ -f '`+c.logs+`/broken' ] && { echo 'unknown command mcp' >&2; exit 2; }
echo "$PIG_CODING_AGENT_DIR|$PWD" > '`+c.logs+`/where'
cat <<'JSON'
{"servers":[
 {"name":"docs","scope":"global","source":"`+global+`","enabled":true,"state":"connected","tools":["search","read"]},
 {"name":"mail","scope":"global","source":"`+global+`","enabled":true,"state":"needs-auth","tools":[],"error":"401 from https://mail.test/mcp?key=hunter22"},
 {"name":"bad","scope":"global","source":"`+global+`","enabled":true,"state":"failed","tools":[],"error":"exited: s3cretvalue refused"},
 {"name":"off","scope":"global","source":"`+global+`","enabled":false,"state":"disabled","tools":[]}
],"errors":[]}
JSON
exit 1
`)
	fleet.ResetModelCache()

	type info struct {
		Name, Status, Problem string
		Connected             bool
		Tools                 []string
	}
	type answer struct {
		Servers []info
		Error   string
	}
	by := func(a answer) map[string]info {
		out := map[string]info{}
		for _, s := range a.Servers {
			out[s.Name] = s
		}
		return out
	}
	states := func(a answer) string {
		var out []string
		for _, s := range a.Servers {
			if s.Connected != (s.Status == "connected") {
				t.Fatalf("%+v", s)
			}
			out = append(out, s.Name+" "+s.Status)
		}
		return strings.Join(out, ", ")
	}
	list := func() (a answer) {
		t.Helper()
		c.call(http.MethodGet, "/api/mcp/servers", nil, http.StatusOK, &a)
		return a
	}
	check := func(force bool) (a answer) {
		t.Helper()
		code, out := doSameOriginJSON(t, c.ts, http.MethodPost, "/api/mcp/servers/check", map[string]any{"force": force})
		raw, err := json.Marshal(out)
		if err == nil {
			err = json.Unmarshal(raw, &a)
		}
		if code != http.StatusOK || err != nil {
			t.Fatalf("check = %d %v (%v)", code, out, err)
		}
		return a
	}
	const unknown = "bad unchecked, docs unchecked, mail unchecked, off disabled, local notLoaded"
	if got := states(list()); got != unknown {
		t.Fatalf("before a check: %s", got)
	}
	if _, err := os.Stat(filepath.Join(c.logs, "checks")); err == nil {
		t.Fatal("listing the servers started them")
	}

	const known = "bad failed, docs connected, mail signIn, off disabled, local notLoaded"
	got := check(false)
	if states(got) != known || got.Error != "" {
		t.Fatalf("checked: %s %s", states(got), got.Error)
	}
	servers := by(got)
	if strings.Join(servers["docs"].Tools, ",") != "search,read" || !strings.Contains(servers["bad"].Problem, "refused") {
		t.Fatalf("%+v", servers)
	}
	for _, s := range servers {
		if strings.Contains(s.Problem, "s3cretvalue") || strings.Contains(s.Problem, "hunter22") {
			t.Fatalf("a secret is shown: %s", s.Problem)
		}
	}
	if raw, _ := os.ReadFile(filepath.Join(c.logs, "where")); strings.TrimSpace(string(raw)) != c.srv.agentDir()+"|"+cwd {
		t.Fatalf("checked at %s", raw)
	}
	if !strings.Contains(servers["local"].Problem, "not trusted") {
		t.Fatalf("a project's server in a folder that is not trusted: %+v", servers["local"])
	}
	if got := states(list()); got != known {
		t.Fatalf("after a check: %s", got)
	}

	checks := func() int {
		raw, _ := os.ReadFile(filepath.Join(c.logs, "checks"))
		return strings.Count(string(raw), "x")
	}
	check(false)
	if n := checks(); n != 1 {
		t.Fatalf("%d checks for two looks", n)
	}
	check(true)
	if n := checks(); n != 2 {
		t.Fatalf("Refresh made %d checks", n)
	}
	// What was found is about the files as they were.
	write(project, `{"mcpServers":{"local":{"command":"other"}}}`)
	if got := states(list()); got != unknown {
		t.Fatalf("after an edit: %s", got)
	}

	write(filepath.Join(c.logs, "broken"), "")
	if got := check(true); states(got) != unknown || !strings.Contains(got.Error, "unknown command mcp") {
		t.Fatalf("a pig that cannot check: %s (%s)", states(got), got.Error)
	}
}
