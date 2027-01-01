//go:build !pig_strip_node_extensions

package cli

// pi: packages/coding-agent/src/cli.ts

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/internal/codingagent"
	"github.com/Pi-in-Go/PiG/internal/testbudget"
)

// Ports packages/coding-agent/test/stdout-cleanliness.test.ts (v1.12.0+8af3093b):
// "lists cached models without discovering the account default"
func TestStdoutCleanlinessListsCachedModelsWithoutNetworkDiscovery(t *testing.T) {
	if args, ok := os.LookupEnv(stdoutCleanlinessChildEnv); ok {
		Main(strings.Split(args, "\x1f"), nil)
		return
	}
	root := t.TempDir()
	agentDir, project := filepath.Join(root, "agent"), filepath.Join(root, "project")
	extDir := filepath.Join(agentDir, "extensions")
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	gatewayExt := `export default function (pi) {
		const models = [{ id: "cached-model", name: "Cached", reasoning: false, input: ["text"],
			cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 }, contextWindow: 1000, maxTokens: 100 }];
		pi.registerProvider("gateway", {
			api: "openai-completions", baseUrl: "https://gateway.example/v1", apiKey: "test-key", models,
			getDefaultModelId: () => "cached-model",
			async refreshModels({ allowNetwork }) {
				if (allowNetwork) console.error("unexpected model discovery");
				return models;
			},
		});
	}`
	extPath := filepath.Join(extDir, "gateway.mjs")
	if err := os.WriteFile(extPath, []byte(gatewayExt), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		args       []string
		wantStdout string
	}{
		{"--help does not trigger model discovery", []string{"-e", extPath, "--help"}, "Usage:"},
		{"--list-models lists cached models without network discovery", []string{"-e", extPath, "--list-models"}, "cached-model"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), testbudget.Wait(t))
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStdoutCleanlinessListsCachedModelsWithoutNetworkDiscovery$")
			cmd.Dir = project
			cmd.Env = append(os.Environ(),
				stdoutCleanlinessChildEnv+"="+strings.Join(tc.args, "\x1f"),
				"PIG_HOME="+filepath.Join(root, "home"),
				codingagent.ENV_AGENT_DIR+"="+agentDir,
				"PIG_OFFLINE=", "PI_OFFLINE=",
				"PI_SKIP_VERSION_CHECK=1", "PIG_SKIP_VERSION_CHECK=1",
			)
			var stdout, stderr strings.Builder
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("command failed: %v\nstdout=%s\nstderr=%s", err, stdout.String(), stderr.String())
			}
			if !strings.Contains(stdout.String(), tc.wantStdout) {
				t.Fatalf("stdout missing %q:\n%s", tc.wantStdout, stdout.String())
			}
			if strings.Contains(stderr.String(), "unexpected model discovery") {
				t.Fatalf("unexpected network model discovery on stderr:\n%s", stderr.String())
			}
		})
	}
}
