//go:build unix

package mcp_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MichaelKinsy/PiG/mcp"
)

// TestStdioTransportInheritEnvWithRealProcess starts /usr/bin/env as a stdio
// MCP server stand-in (pig additive D669) and verifies that:
//   - InheritEnv=false exposes only the configured Env entries (no PATH or
//     parent secrets such as OPENAI_API_KEY=probe);
//   - InheritEnv=nil and InheritEnv=true inherit the parent environment
//     including OPENAI_API_KEY=probe, with Env overlaid on top.
func TestStdioTransportInheritEnvWithRealProcess(t *testing.T) {
	envBin := "/usr/bin/env"
	if _, err := exec.LookPath(envBin); err != nil {
		var lookErr error
		envBin, lookErr = exec.LookPath("env")
		if lookErr != nil {
			t.Skip("env binary not found")
		}
	}

	// StdioTransport parses stdout as JSON-RPC and records stderr verbatim.
	// Redirect /usr/bin/env's stdout to stderr so we can read its output.
	script := filepath.Join(t.TempDir(), "run-env.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexec "+envBin+" >&2\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("OPENAI_API_KEY", "probe")

	runEnv := func(t *testing.T, inherit *bool, configured map[string]string) []string {
		t.Helper()
		transport := mcp.NewStdioTransport(mcp.StdioTransportOptions{
			Command:    script,
			Env:        configured,
			InheritEnv: inherit,
		})
		closed := make(chan struct{})
		transport.OnClose(func() { close(closed) })
		if err := transport.Start(); err != nil {
			t.Fatalf("start %s: %v", script, err)
		}
		select {
		case <-closed:
		case <-time.After(60 * time.Second):
			_ = transport.Close()
			t.Fatalf("%s did not exit", script)
		}
		raw := strings.TrimSpace(transport.Stderr())
		if raw == "" {
			return nil
		}
		return strings.Split(raw, "\n")
	}

	off, on := false, true

	t.Run("inheritEnv false withholds parent env and secrets", func(t *testing.T) {
		got := runEnv(t, &off, map[string]string{"ALLOWED_ONLY": "yes", "SECOND": "2"})
		if !slices.Contains(got, "ALLOWED_ONLY=yes") || !slices.Contains(got, "SECOND=2") {
			t.Fatalf("configured variables missing from /usr/bin/env output: %q", got)
		}
		for _, entry := range got {
			if strings.HasPrefix(entry, "OPENAI_API_KEY=") {
				t.Fatalf("parent secret leaked into child env: %q", entry)
			}
			if strings.HasPrefix(entry, "PATH=") {
				t.Fatalf("PATH should not be implied on Unix when inheritEnv is false: %q", entry)
			}
		}
	})

	t.Run("inheritEnv false passes exact env with no shell", func(t *testing.T) {
		command, args, _ := fixtureStdioOptions("environ")
		env := map[string]string{
			fixtureEnv:     "environ",
			"ALLOWED_ONLY": "yes",
			"SECOND":       "2",
		}
		want := []string{"ALLOWED_ONLY=yes", fixtureEnv + "=environ", "SECOND=2"}
		if dir := os.Getenv("GOCOVERDIR"); dir != "" {
			env["GOCOVERDIR"] = dir
			want = append(want, "GOCOVERDIR="+dir)
			slices.Sort(want)
		}
		transport := mcp.NewStdioTransport(mcp.StdioTransportOptions{
			Command:    command,
			Args:       args,
			Env:        env,
			InheritEnv: &off,
		})
		closed := make(chan struct{})
		transport.OnClose(func() { close(closed) })
		if err := transport.Start(); err != nil {
			t.Fatal(err)
		}
		select {
		case <-closed:
		case <-time.After(30 * time.Second):
			t.Fatal("the fixture did not exit")
		}
		var got []string
		if err := json.Unmarshal([]byte(transport.Stderr()), &got); err != nil {
			t.Fatalf("decode %q: %v", transport.Stderr(), err)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("exact child env = %q, want %q", got, want)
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
