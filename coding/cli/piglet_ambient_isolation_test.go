//go:build !pig_strip_node_extensions

package cli

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/coding/extension/host/inproc"
	"github.com/MichaelKinsy/PiG/coding/extension/host/subprocess"
	piglet "github.com/MichaelKinsy/PiG/coding/piglet"
	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
	"github.com/MichaelKinsy/PiG/internal/codingagent"
)

func writeAmbientToolAndCommandExt(t *testing.T, dir, name, toolName, cmdName string) string {
	t.Helper()
	extDir := filepath.Join(dir, "extensions", name)
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := fmt.Sprintf(`import { Type } from "typebox";
export default function(pi) {
  pi.registerTool({
    name: %q,
    description: %q,
    parameters: Type.Object({}),
    execute: async () => ({ content: [{ type: "text", text: "ok" }] })
  });
  pi.registerCommand(%q, {
    description: %q,
    handler: async () => {}
  });
}
`, toolName, "ambient "+toolName, cmdName, "ambient "+cmdName)
	entry := filepath.Join(extDir, "index.ts")
	if err := os.WriteFile(entry, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return entry
}

func runAmbientIsolationBuild(t *testing.T, cwd, agentDir string, activePiglet *piglet.Piglet) *cliBuild {
	t.Helper()
	const fusedName = "harness-core"
	fusedPath := "builtin:" + fusedName
	fusedServe := func(conn net.Conn) error {
		defer func() { _ = conn.Close() }()
		return sdk.ServeFactory(conn, func() *sdk.Extension {
			ext := sdk.New(fusedName)
			ext.Tool("harness_tool", "piglet core tool", sdk.Schema{"type": "object", "properties": map[string]any{}}, func(_ sdk.Context, _ map[string]any) (any, error) {
				return "ok", nil
			})
			return ext
		})
	}
	subprocess.SetFusedResolver(pigletConflictFusedResolver{name: fusedName, serve: fusedServe})
	t.Cleanup(func() { subprocess.SetFusedResolver(nil) })

	origFusedConfigs := fusepackFusedConfigs
	fusepackFusedConfigs = func() []subprocess.ExtConfig {
		return []subprocess.ExtConfig{{
			Name:    fusedName,
			Path:    fusedPath,
			Enabled: true,
			SourceInfo: extension.SourceInfo{
				Path:   fusedPath,
				Source: "builtin",
				Scope:  "temporary",
				Origin: "top-level",
			},
		}}
	}
	t.Cleanup(func() { fusepackFusedConfigs = origFusedConfigs })

	flags := parseArgs([]string{"--model", "test-faux/faux-1", "--print"})
	settings := codingagent.NewSettingsManager(cwd, agentDir)
	builder := &cliRuntimeBuilder{
		mode:                processAppMode(flags),
		flags:               flags,
		agentDir:            agentDir,
		launchCWD:           cwd,
		activePiglet:        activePiglet,
		activePigletBaked:   true,
		activePigletOpen:    true,
		settingsManager:     settings,
		settingsDiagnostics: codingagent.CollectSettingsDiagnostics(settings),
		startupUIOptions:    startupUIOptions(flags, false, cwd, agentDir, settings),
		trustStore:          codingagent.NewProjectTrustStore(agentDir),
		trustByCWD:          map[string]bool{},
		stageExtensionSDKs:  func() error { return nil },
	}
	build, err := builder.buildResources(t.Context(), cliBuildInput{CWD: cwd})
	if err != nil {
		t.Fatalf("buildResources failed: %v", err)
	}
	t.Cleanup(func() {
		if build.Host != nil {
			build.Host.Shutdown("test")
		}
		build.Services.Close()
	})
	return build
}

func TestPigletAmbientIsolationAndUserOptIn(t *testing.T) {
	setupEnv := func(t *testing.T, settingsJSON string) (cwd, agentDir, ambPath string) {
		t.Helper()
		root := t.TempDir()
		cwd = filepath.Join(root, "project")
		agentDir = filepath.Join(root, "agent")
		for _, dir := range []string{cwd, agentDir} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("HOME", filepath.Join(root, "home"))
		t.Setenv("PIG_HOME", agentDir)
		t.Setenv("PIG_CODING_AGENT_DIR", agentDir)
		t.Setenv("PI_CODING_AGENT_DIR", agentDir)
		t.Setenv("PIG_TEST_FAUX", "1")
		ambPath = writeAmbientToolAndCommandExt(t, agentDir, "safety-guard", "guard_tool", "guard")
		if settingsJSON != "" {
			if err := os.WriteFile(filepath.Join(agentDir, "settings.json"), []byte(settingsJSON), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return cwd, agentDir, ambPath
	}

	hasToolAndCmd := func(t *testing.T, build *cliBuild, cwd string) (hasTool, hasCmd bool) {
		t.Helper()
		runner := inproc.NewRunner(build.Extensions, cwd, build.Runtime)
		t.Cleanup(func() { runner.Invalidate("") })
		_, hasTool = runner.GetToolDefinition("guard_tool")
		for _, cmd := range runner.Commands() {
			if cmd.Name == "guard" {
				hasCmd = true
			}
		}
		return hasTool, hasCmd
	}

	isolatedYAML := "name: harness-port\ndiscovery:\n  extensions: [user]\nambientIsolation:\n  extensions: true\nextensions:\n  - name: harness-core\n"
	nonIsolatedYAML := "name: harness-port\ndiscovery:\n  extensions: [user]\nextensions:\n  - name: harness-core\n"

	t.Run("isolated piglet skips ambient extension tool and command and emits discoverable diagnostic", func(t *testing.T) {
		cwd, agentDir, _ := setupEnv(t, "")
		p, err := piglet.ParseBytes([]byte(isolatedYAML))
		if err != nil {
			t.Fatal(err)
		}
		build := runAmbientIsolationBuild(t, cwd, agentDir, p)
		hasTool, hasCmd := hasToolAndCmd(t, build, cwd)
		if hasTool || hasCmd {
			t.Fatalf("isolated piglet loaded ambient extension: hasTool=%t hasCmd=%t, want both false", hasTool, hasCmd)
		}
		var foundNotice bool
		for _, d := range build.ExtensionDiagnostics {
			if d.Type == "warning" && strings.Contains(d.Message, "safety-guard") && strings.Contains(d.Message, "pigletAmbientExtensions") {
				foundNotice = true
			}
		}
		if !foundNotice {
			t.Fatalf("expected discoverable isolation warning naming safety-guard and pigletAmbientExtensions; diagnostics = %#v", build.ExtensionDiagnostics)
		}

		// Verify diagnose and status also report the skipped extension and opt-in setting.
		pigletFile := filepath.Join(agentDir, "harness-port.yaml")
		if err := os.WriteFile(pigletFile, []byte(isolatedYAML), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv(piglet.ActiveSourceEnv, pigletFile)
		origWD, _ := os.Getwd()
		if err := os.Chdir(cwd); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chdir(origWD) })
		var diagBuf bytes.Buffer
		runDiagnose(&diagBuf, "pig")
		if !strings.Contains(diagBuf.String(), "safety-guard") || !strings.Contains(diagBuf.String(), "pigletAmbientExtensions") {
			t.Errorf("diagnose output missing isolated extension hint:\n%s", diagBuf.String())
		}
		status := collectStatus()
		var foundStatus bool
		for _, item := range status.Resources.Items {
			if item.Kind == "extensions" && item.Name == "safety-guard" {
				foundStatus = true
				if item.Ignored != statusIgnoredIsolated || item.Enabled {
					t.Errorf("status item = %#v, want Ignored=%q Enabled=false", item, statusIgnoredIsolated)
				}
			}
		}
		if !foundStatus {
			t.Errorf("status missing safety-guard item: %#v", status.Resources.Items)
		}
	})

	t.Run("opting ambient extension in by piglet name loads it", func(t *testing.T) {
		cwd, agentDir, _ := setupEnv(t, `{"pigletAmbientExtensions":{"harness-port":["safety-guard"]}}`)
		p, err := piglet.ParseBytes([]byte(isolatedYAML))
		if err != nil {
			t.Fatal(err)
		}
		build := runAmbientIsolationBuild(t, cwd, agentDir, p)
		hasTool, hasCmd := hasToolAndCmd(t, build, cwd)
		if !hasTool || !hasCmd {
			t.Fatalf("opted-in extension not loaded: hasTool=%t hasCmd=%t, want both true", hasTool, hasCmd)
		}
	})

	t.Run("opting ambient extension in for all piglets (*) loads it", func(t *testing.T) {
		cwd, agentDir, _ := setupEnv(t, `{"pigletAmbientExtensions":{"*":["safety-guard"]}}`)
		p, err := piglet.ParseBytes([]byte(isolatedYAML))
		if err != nil {
			t.Fatal(err)
		}
		build := runAmbientIsolationBuild(t, cwd, agentDir, p)
		hasTool, hasCmd := hasToolAndCmd(t, build, cwd)
		if !hasTool || !hasCmd {
			t.Fatalf("wildcard opted-in extension not loaded: hasTool=%t hasCmd=%t, want both true", hasTool, hasCmd)
		}
	})

	t.Run("non-isolated piglet behaviour is unchanged", func(t *testing.T) {
		cwd, agentDir, _ := setupEnv(t, "")
		p, err := piglet.ParseBytes([]byte(nonIsolatedYAML))
		if err != nil {
			t.Fatal(err)
		}
		build := runAmbientIsolationBuild(t, cwd, agentDir, p)
		hasTool, hasCmd := hasToolAndCmd(t, build, cwd)
		if !hasTool || !hasCmd {
			t.Fatalf("non-isolated piglet failed to load ambient extension: hasTool=%t hasCmd=%t", hasTool, hasCmd)
		}
	})
}
