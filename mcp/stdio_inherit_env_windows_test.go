//go:build windows

package mcp_test

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MichaelKinsy/PiG/mcp"
)

// TestStdioTransportInheritEnvWithRealProcess starts cmd.exe /d /c "set >&2"
// as a stdio MCP server stand-in on Windows (pig additive D669) and verifies
// that:
//   - InheritEnv=false withholds parent secrets (OPENAI_API_KEY=probe) while
//     passing configured Env entries and libuv's required process-startup
//     variables (such as SYSTEMROOT);
//   - InheritEnv=nil and InheritEnv=true inherit the parent environment
//     including OPENAI_API_KEY=probe.
func TestStdioTransportInheritEnvWithRealProcess(t *testing.T) {
	comspec := os.Getenv("ComSpec")
	if comspec == "" {
		comspec = "cmd.exe"
	}

	t.Setenv("OPENAI_API_KEY", "probe")

	runEnv := func(t *testing.T, inherit *bool, configured map[string]string) []string {
		t.Helper()
		transport := mcp.NewStdioTransport(mcp.StdioTransportOptions{
			Command:    comspec,
			Args:       []string{"/d", "/c", "set >&2"},
			Env:        configured,
			InheritEnv: inherit,
		})
		closed := make(chan struct{})
		transport.OnClose(func() { close(closed) })
		if err := transport.Start(); err != nil {
			t.Fatalf("start %s: %v", comspec, err)
		}
		select {
		case <-closed:
		case <-time.After(60 * time.Second):
			_ = transport.Close()
			t.Fatalf("%s did not exit", comspec)
		}
		raw := strings.ReplaceAll(transport.Stderr(), "\r\n", "\n")
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return nil
		}
		return strings.Split(raw, "\n")
	}

	hasKey := func(lines []string, name string) bool {
		for _, line := range lines {
			k, _, ok := strings.Cut(line, "=")
			if ok && strings.EqualFold(k, name) {
				return true
			}
		}
		return false
	}

	off, on := false, true

	t.Run("inheritEnv false withholds parent secret and keeps configured env", func(t *testing.T) {
		got := runEnv(t, &off, map[string]string{"ALLOWED_ONLY": "yes"})
		if !slices.Contains(got, "ALLOWED_ONLY=yes") {
			t.Fatalf("configured variable ALLOWED_ONLY=yes missing from %q", got)
		}
		if hasKey(got, "OPENAI_API_KEY") {
			t.Fatalf("parent secret OPENAI_API_KEY leaked into child env: %q", got)
		}
		if !hasKey(got, "SYSTEMROOT") {
			t.Fatalf("Windows process-startup variable SYSTEMROOT missing from %q", got)
		}
	})

	t.Run("inheritEnv unset inherits parent env", func(t *testing.T) {
		got := runEnv(t, nil, map[string]string{"ALLOWED_ONLY": "yes"})
		if !slices.Contains(got, "OPENAI_API_KEY=probe") {
			t.Fatalf("parent variable OPENAI_API_KEY=probe missing from %q", got)
		}
		if !slices.Contains(got, "ALLOWED_ONLY=yes") {
			t.Fatalf("configured variable ALLOWED_ONLY=yes missing from %q", got)
		}
	})

	t.Run("inheritEnv true inherits parent env", func(t *testing.T) {
		got := runEnv(t, &on, map[string]string{"ALLOWED_ONLY": "yes"})
		if !slices.Contains(got, "OPENAI_API_KEY=probe") {
			t.Fatalf("parent variable OPENAI_API_KEY=probe missing from %q", got)
		}
		if !slices.Contains(got, "ALLOWED_ONLY=yes") {
			t.Fatalf("configured variable ALLOWED_ONLY=yes missing from %q", got)
		}
	})
}
