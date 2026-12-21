package mcp

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	pigmcp "github.com/Pi-in-Go/PiG/mcp"
)

func mcpJSONFile(servers map[string]any) string {
	b, _ := json.Marshal(map[string]any{"mcpServers": servers})
	return string(b)
}

func reasonsByServer(problems []FileProblem) map[string]string {
	out := make(map[string]string, len(problems))
	for _, p := range problems {
		out[p.Server] = p.Reason
	}
	return out
}

func TestParseMachineFile(t *testing.T) {
	t.Run("gives its stdio servers with their fields, in the file's order", func(t *testing.T) {
		raw := `{
			"mcpServers": {
				"files": {"command": "npx", "args": ["-y", "@acme/files", "."], "env": {"MODE": "fast"}, "cwd": "sub"},
				"docs": {"command": "docs-mcp", "description": " The docs ", "timeout": 2.5, "protocol": "2026-07-28"},
				"off": {"command": "off-mcp", "enabled": false}
			}
		}`
		cfg := ParseMachineFile(raw)
		if len(cfg.Problems) != 0 {
			t.Fatalf("unexpected problems: %+v", cfg.Problems)
		}
		var names []string
		for _, s := range cfg.Servers {
			names = append(names, s.Name)
		}
		if !reflect.DeepEqual(names, []string{"files", "docs", "off"}) {
			t.Fatalf("names = %v", names)
		}
		sub := "sub"
		want0 := FileServer{
			Name:        "files",
			Command:     "npx",
			Args:        []string{"-y", "@acme/files", "."},
			Env:         map[string]string{"MODE": "fast"},
			Cwd:         &sub,
			Description: "",
			TimeoutMs:   nil,
			Protocol:    "auto",
			Enabled:     true,
		}
		if !reflect.DeepEqual(cfg.Servers[0], want0) {
			t.Fatalf("server[0] = %+v, want %+v", cfg.Servers[0], want0)
		}
		if cfg.Servers[1].Description != "The docs" {
			t.Fatalf("description = %q", cfg.Servers[1].Description)
		}
		if cfg.Servers[1].TimeoutMs == nil || *cfg.Servers[1].TimeoutMs != 2500 {
			t.Fatalf("timeoutMs = %v", cfg.Servers[1].TimeoutMs)
		}
		if cfg.Servers[1].Protocol != pigmcp.StatelessProtocolVersion {
			t.Fatalf("protocol = %q", cfg.Servers[1].Protocol)
		}
		if cfg.Servers[2].Enabled {
			t.Fatal("expected off server to have Enabled=false")
		}
	})

	t.Run("gives nothing for an empty file, and one problem for non-config text", func(t *testing.T) {
		for _, empty := range []string{"  \n", "\uFEFF{}"} {
			cfg := ParseMachineFile(empty)
			if len(cfg.Servers) != 0 || len(cfg.Problems) != 0 {
				t.Fatalf("ParseMachineFile(%q) = %+v", empty, cfg)
			}
		}
		for _, bad := range []string{"{ nope", "[]", `{"mcpServers": []}`} {
			cfg := ParseMachineFile(bad)
			if len(cfg.Servers) != 0 || len(cfg.Problems) != 1 || cfg.Problems[0].HasServer {
				t.Fatalf("ParseMachineFile(%q) = %+v", bad, cfg)
			}
		}
	})

	t.Run("refuses HTTP servers, credentials and placement, keeping the other entries", func(t *testing.T) {
		cfg := ParseMachineFile(mcpJSONFile(map[string]any{
			"web":     map[string]any{"url": "https://example.com/mcp"},
			"authed":  map[string]any{"command": "a", "auth": map[string]any{"provider": "x"}},
			"oauthed": map[string]any{"command": "a", "oauth": map[string]any{}},
			"headed":  map[string]any{"command": "a", "headers": map[string]any{"Authorization": "x"}},
			"placed":  map[string]any{"command": "a", "runOn": "host"},
			"shared":  map[string]any{"command": "a", "shared": true},
			"kept":    map[string]any{"command": "kept"},
		}))
		if len(cfg.Servers) != 1 || cfg.Servers[0].Name != "kept" {
			t.Fatalf("servers = %+v", cfg.Servers)
		}
		why := reasonsByServer(cfg.Problems)
		if !strings.Contains(why["web"], "HTTP servers aren't loaded from mcp.json yet") {
			t.Fatalf("web reason = %q", why["web"])
		}
		for _, k := range []string{"authed", "oauthed", "headed"} {
			if !strings.Contains(why[k], "credentials") {
				t.Fatalf("%s reason = %q", k, why[k])
			}
		}
		if !strings.Contains(why["placed"], `"runOn" is refused`) {
			t.Fatalf("placed reason = %q", why["placed"])
		}
		if !strings.Contains(why["shared"], `"shared" is refused`) {
			t.Fatalf("shared reason = %q", why["shared"])
		}
	})

	t.Run("refuses entries pi-mcp refuses", func(t *testing.T) {
		cfg := ParseMachineFile(mcpJSONFile(map[string]any{
			"bad name": map[string]any{"command": "a"},
			"odd":      map[string]any{"command": "a", "args": "x"},
		}))
		if len(cfg.Servers) != 0 || len(cfg.Problems) != 2 {
			t.Fatalf("got %+v", cfg)
		}
	})

	t.Run("expands no variable: own env var is inherited, any other refused", func(t *testing.T) {
		cfg := ParseMachineFile(mcpJSONFile(map[string]any{
			"own":     map[string]any{"command": "a", "env": map[string]any{"TOKEN": "${TOKEN}", "MODE": "x"}},
			"other":   map[string]any{"command": "a", "env": map[string]any{"TOKEN": "${SECRET}"}},
			"inside":  map[string]any{"command": "a", "env": map[string]any{"URL": "https://${HOST}/x"}},
			"arg":     map[string]any{"command": "a", "args": []string{"--key=${KEY}"}},
			"program": map[string]any{"command": "${HOME}/bin/a"},
			"folder":  map[string]any{"command": "a", "cwd": "${HOME}"},
		}))
		if len(cfg.Servers) != 1 || cfg.Servers[0].Name != "own" || !reflect.DeepEqual(cfg.Servers[0].Env, map[string]string{"MODE": "x"}) {
			t.Fatalf("servers = %+v", cfg.Servers)
		}
		why := reasonsByServer(cfg.Problems)
		for _, name := range []string{"other", "inside", "arg", "program", "folder"} {
			if !strings.Contains(why[name], "expands no variables") {
				t.Fatalf("%s reason = %q", name, why[name])
			}
		}
	})

	t.Run("refuses a server whose tools would be named like an earlier one's", func(t *testing.T) {
		cfg := ParseMachineFile(`{"mcpServers":{"a-b":{"command":"a"},"a_b":{"command":"b"}}}`)
		if len(cfg.Servers) != 1 || cfg.Servers[0].Name != "a-b" {
			t.Fatalf("servers = %+v", cfg.Servers)
		}
		why := reasonsByServer(cfg.Problems)
		if !strings.Contains(why["a_b"], `named like those of "a-b"`) {
			t.Fatalf("a_b reason = %q", why["a_b"])
		}
	})
}

func TestParseProjectFileAndLocationConfig(t *testing.T) {
	machine := ParseMachineFile(mcpJSONFile(map[string]any{
		"shared": map[string]any{"command": "shared-mcp"},
		"sleepy": map[string]any{"command": "s", "enabled": false},
	}))

	t.Run("adds stdio servers under machine rules", func(t *testing.T) {
		project := ParseProjectFile(mcpJSONFile(map[string]any{
			"lint": map[string]any{"command": "lint-mcp"},
			"web":  map[string]any{"url": "https://x.dev/mcp"},
		}), machine.Servers)
		if len(project.Servers) != 1 || project.Servers[0].Name != "lint" {
			t.Fatalf("servers = %+v", project.Servers)
		}
		if !strings.Contains(reasonsByServer(project.Problems)["web"], "HTTP") {
			t.Fatalf("problems = %+v", project.Problems)
		}
	})

	t.Run("turns machine servers on or off with enabled-only entries", func(t *testing.T) {
		project := ParseProjectFile(mcpJSONFile(map[string]any{
			"shared": map[string]any{"enabled": false},
			"sleepy": map[string]any{"enabled": true},
		}), machine.Servers)
		if len(project.Problems) != 0 {
			t.Fatalf("problems = %+v", project.Problems)
		}
		if !reflect.DeepEqual(project.Enabled, map[string]bool{"shared": false, "sleepy": true}) {
			t.Fatalf("enabled = %+v", project.Enabled)
		}
	})

	t.Run("refuses invalid overrides and redefinitions", func(t *testing.T) {
		wide := machine.Servers[0]
		wide.Name = "wide"
		project := ParseProjectFile(mcpJSONFile(map[string]any{
			"ghost":  map[string]any{"enabled": true},
			"wide":   map[string]any{"enabled": true, "env": map[string]any{}},
			"shared": map[string]any{"command": "mine"},
			"sleepy": map[string]any{"enabled": "yes"},
		}), append(append([]FileServer{}, machine.Servers...), wide))
		if len(project.Servers) != 0 || len(project.Enabled) != 0 {
			t.Fatalf("project = %+v", project)
		}
		why := reasonsByServer(project.Problems)
		if !strings.Contains(why["ghost"], `needs "command"`) ||
			!strings.Contains(why["wide"], `sets only "enabled"`) ||
			!strings.Contains(why["shared"], `defines "shared"`) ||
			!strings.Contains(why["sleepy"], "enabled must be a boolean") {
			t.Fatalf("why = %+v", why)
		}
	})

	t.Run("refuses a server whose tools would be named like a machine server's", func(t *testing.T) {
		m := ParseMachineFile(mcpJSONFile(map[string]any{"shared-": map[string]any{"command": "a"}}))
		project := ParseProjectFile(mcpJSONFile(map[string]any{"shared_": map[string]any{"command": "x"}}), m.Servers)
		if len(project.Servers) != 0 {
			t.Fatalf("servers = %+v", project.Servers)
		}
		if !strings.Contains(reasonsByServer(project.Problems)["shared_"], `named like those of "shared-"`) {
			t.Fatalf("problems = %+v", project.Problems)
		}
	})

	t.Run("locationConfig combines machine switches and project servers", func(t *testing.T) {
		m := ParseMachineFile(`{"mcpServers":{"on":{"command":"on"},"off":{"command":"off","enabled":false},"bad":{"url":"https://x.dev"}}}`)
		cfg := LocationConfigOf(&m, nil)
		if len(cfg.Servers) != 1 || cfg.Servers[0].Name != "on" || len(cfg.Problems) != 1 {
			t.Fatalf("cfg = %+v", cfg)
		}
		proj := ParseProjectFile(`{"mcpServers":{"on":{"enabled":false},"off":{"enabled":true},"own":{"command":"own"},"idle":{"command":"i","enabled":false}}}`, m.Servers)
		cfg = LocationConfigOf(&m, &proj)
		if len(cfg.Servers) != 2 || cfg.Servers[0].Name != "off" || !cfg.Servers[0].Enabled || cfg.Servers[1].Name != "own" {
			t.Fatalf("cfg = %+v", cfg)
		}
		projOnly := ParseProjectFile(`{"mcpServers":{"own":{"command":"own"}}}`, nil)
		cfg = LocationConfigOf(nil, &projOnly)
		if len(cfg.Servers) != 1 || cfg.Servers[0].Name != "own" {
			t.Fatalf("cfg = %+v", cfg)
		}
	})
}

func TestSameServer(t *testing.T) {
	baseCfg := ParseMachineFile(mcpJSONFile(map[string]any{
		"s": map[string]any{"command": "a", "args": []string{"x"}, "env": map[string]string{"A": "1"}},
	})).Servers[0]
	cp := baseCfg
	cp.Args = []string{"x"}
	cp.Env = map[string]string{"A": "1"}
	if !SameServer(baseCfg, cp) {
		t.Fatal("expected equal copy to match")
	}

	sub := "sub"
	t1000 := 1000
	variants := []func(*FileServer){
		func(s *FileServer) { s.Command = "b" },
		func(s *FileServer) { s.Args = []string{"y"} },
		func(s *FileServer) { s.Args = []string{"x", "y"} },
		func(s *FileServer) { s.Env = map[string]string{"A": "2"} },
		func(s *FileServer) { s.Env = map[string]string{"A": "1", "B": "2"} },
		func(s *FileServer) { s.Env = map[string]string{"B": "1"} },
		func(s *FileServer) { s.Cwd = &sub },
		func(s *FileServer) { s.TimeoutMs = &t1000 },
		func(s *FileServer) { s.Protocol = pigmcp.StatelessProtocolVersion },
		func(s *FileServer) { s.Description = "new" },
	}
	for i, mutate := range variants {
		other := baseCfg
		other.Args = append([]string(nil), baseCfg.Args...)
		other.Env = map[string]string{"A": "1"}
		mutate(&other)
		if SameServer(baseCfg, other) {
			t.Fatalf("variant %d unexpectedly matched base", i)
		}
	}
}
