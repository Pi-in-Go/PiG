package mcpext_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/coding/mcpext"
	"github.com/MichaelKinsy/PiG/mcp"
)

// TestCreateDefaultTransportHonorsInheritEnv verifies that
// CreateDefaultTransport forwards McpServerConfig.InheritEnv to
// mcp.StdioTransportOptions.InheritEnv (pig additive D669), and that
// LoadMcpConfig reads `inheritEnv` from mcp.json with default nil (inherit).
func TestCreateDefaultTransportHonorsInheritEnv(t *testing.T) {
	off, on := false, true
	for name, want := range map[string]*bool{"unset": nil, "true": &on, "false": &off} {
		t.Run(name, func(t *testing.T) {
			entry := mcpext.McpServerEntry{
				Name:   "env-test",
				Source: "test",
				Config: extension.McpServerConfig{
					Command:    "/usr/bin/env",
					Env:        extension.NewOrderedStrings("ALLOWED_ONLY", "1"),
					InheritEnv: want,
				},
			}
			transport, err := mcpext.CreateDefaultTransport(entry, t.TempDir(), nil)
			if err != nil {
				t.Fatalf("CreateDefaultTransport: %v", err)
			}
			stdio, ok := transport.(*mcp.StdioTransport)
			if !ok {
				t.Fatalf("transport type = %T, want *mcp.StdioTransport", transport)
			}
			got := stdio.Options().InheritEnv
			if (got == nil) != (want == nil) || (got != nil && *got != *want) {
				t.Fatalf("InheritEnv = %v, want %v", got, want)
			}
		})
	}

	t.Run("LoadMcpConfig reads inheritEnv from mcp.json", func(t *testing.T) {
		dir := t.TempDir()
		raw := `{"mcpServers":{
			"isolated":{"command":"/usr/bin/env","env":{"ONLY":"1"},"inheritEnv":false},
			"inherited":{"command":"/usr/bin/env"},
			"bad":{"command":"/usr/bin/env","inheritEnv":"no"}
		}}`
		if err := os.WriteFile(filepath.Join(dir, "mcp.json"), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		loaded := mcpext.LoadMcpConfig(mcpext.LoadOptions{AgentDir: dir, Cwd: dir, ConfigDirName: ".pig"})
		if len(loaded.Errors) != 1 {
			t.Fatalf("errors = %q, want 1", loaded.Errors)
		}
		if len(loaded.Servers) != 2 {
			t.Fatalf("servers = %+v, want 2", loaded.Servers)
		}
		if got := loaded.Servers[0].Config.InheritEnv; got == nil || *got {
			t.Fatalf("isolated InheritEnv = %v, want false", got)
		}
		if got := loaded.Servers[1].Config.InheritEnv; got != nil {
			t.Fatalf("inherited InheritEnv = %v, want nil", got)
		}
	})
}
