//go:build !pig_strip_node_extensions

package cli

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/coding/extension/host/inproc"
	"github.com/MichaelKinsy/PiG/coding/extension/host/subprocess"
	piglet "github.com/MichaelKinsy/PiG/coding/piglet"
	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
	"github.com/MichaelKinsy/PiG/internal/codingagent"
)

type pigletConflictFusedResolver struct {
	name  string
	serve func(net.Conn) error
}

func (r pigletConflictFusedResolver) FusedServe(cfg subprocess.ExtConfig) (func(net.Conn) error, bool) {
	if cfg.Name != r.name {
		return nil, false
	}
	return r.serve, true
}

func writeAmbientToolExt(t *testing.T, dir, name string, tools map[string]string, flags ...string) string {
	t.Helper()
	extDir := filepath.Join(dir, "extensions", name)
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatal(err)
	}
	var body strings.Builder
	body.WriteString("import { Type } from \"typebox\";\nexport default function(pi) {\n")
	for toolName, desc := range tools {
		fmt.Fprintf(&body, "  pi.registerTool({ name: %q, description: %q, parameters: Type.Object({}), execute: async () => ({ content: [{ type: \"text\", text: %q }] }) });\n", toolName, desc, desc)
	}
	for _, flagName := range flags {
		fmt.Fprintf(&body, "  pi.registerFlag(%q, { type: \"boolean\", description: %q });\n", flagName, "ambient "+flagName)
	}
	body.WriteString("}\n")
	entry := filepath.Join(extDir, "index.ts")
	if err := os.WriteFile(entry, []byte(body.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return entry
}

func TestPigletFusedConflictWithAmbientExtensionSucceedsWithWarning(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "project")
	agentDir := filepath.Join(root, "agent")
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

	ambientEntry := writeAmbientToolExt(t, agentDir, "web-search", map[string]string{
		"web_search": "ambient web search",
		"extra_tool": "ambient extra tool",
	}, "search-flag")
	// Also register a clashing slash command and a non-clashing slash command on the ambient extension.
	ambientSrc, err := os.ReadFile(ambientEntry)
	if err != nil {
		t.Fatal(err)
	}
	ambientWithCmd := strings.Replace(string(ambientSrc), "\n}\n", "\n  pi.registerCommand(\"search\", { description: \"ambient search cmd\", handler: async () => {} });\n  pi.registerCommand(\"ambient-only\", { description: \"ambient only cmd\", handler: async () => {} });\n}\n", 1)
	if err := os.WriteFile(ambientEntry, []byte(ambientWithCmd), 0o644); err != nil {
		t.Fatal(err)
	}

	// Simulate a fused piglet extension registering "web_search", "--search-flag", and "/search".
	const fusedName = "oh-my-pig"
	fusedPath := "builtin:" + fusedName
	fusedServe := func(conn net.Conn) error {
		defer func() { _ = conn.Close() }()
		return sdk.ServeFactory(conn, func() *sdk.Extension {
			ext := sdk.New(fusedName)
			ext.Tool("web_search", "piglet fused web search", sdk.Schema{"type": "object", "properties": map[string]any{}}, func(_ sdk.Context, _ map[string]any) (any, error) {
				return "from-piglet", nil
			})
			ext.Flag("search-flag", sdk.FlagOptions{Type: sdk.FlagBoolean, Description: "piglet search flag"})
			ext.Command("search", "piglet search cmd", func(_ sdk.Context, _ string) error { return nil })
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

	activePiglet, err := piglet.ParseBytes([]byte("name: oh-my-pig\ndiscovery:\n  extensions: [user]\nextensions:\n  - name: oh-my-pig\n"))
	if err != nil {
		t.Fatal(err)
	}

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

	// Startup must not have any error diagnostics.
	for _, d := range build.ExtensionDiagnostics {
		if d.Type == "error" {
			t.Fatalf("unexpected error diagnostic: %#v", d)
		}
	}

	// Exactly one warning diagnostic naming the ambient extension and the clashing names.
	var warnings []codingagent.AgentSessionRuntimeDiagnostic
	for _, d := range build.ExtensionDiagnostics {
		if d.Type == "warning" && strings.Contains(d.Message, ambientEntry) {
			warnings = append(warnings, d)
		}
	}
	if len(warnings) != 1 {
		t.Fatalf("got %d warnings for %s, want 1; all diagnostics = %#v", len(warnings), ambientEntry, build.ExtensionDiagnostics)
	}
	for _, want := range []string{"web_search", "--search-flag", `command "/search"`, fusedPath} {
		if !strings.Contains(warnings[0].Message, want) {
			t.Errorf("warning %q missing %q", warnings[0].Message, want)
		}
	}

	// The piglet's tool is the one registered, and the ambient extension's non-conflicting tool still loaded.
	runner := inproc.NewRunner(build.Extensions, cwd, build.Runtime)
	t.Cleanup(func() { runner.Invalidate("") })
	webSearch, ok := runner.GetToolDefinition("web_search")
	if !ok {
		t.Fatalf("web_search tool not registered")
	}
	if webSearch.Description != "piglet fused web search" {
		t.Errorf("web_search description = %q, want %q", webSearch.Description, "piglet fused web search")
	}
	extraTool, ok := runner.GetToolDefinition("extra_tool")
	if !ok || extraTool.Description != "ambient extra tool" {
		t.Errorf("extra_tool = (%+v, %t), want ambient extra tool to remain loaded", extraTool, ok)
	}
	// Only one copy of --search-flag is registered (the piglet's).
	var flagDescs []string
	for _, ext := range build.Extensions {
		for _, f := range ext.RegisteredFlags() {
			if f.Name == "search-flag" {
				flagDescs = append(flagDescs, f.Description)
			}
		}
	}
	if !slices.Equal(flagDescs, []string{"piglet search flag"}) {
		t.Errorf("search-flag registrations = %q, want only piglet's", flagDescs)
	}
	// The piglet's /search command wins and the ambient extension's non-clashing /ambient-only stays.
	var searchCmds, ambientOnlyCmds []string
	for _, cmd := range runner.Commands() {
		switch cmd.Name {
		case "search":
			searchCmds = append(searchCmds, cmd.Description)
		case "ambient-only":
			ambientOnlyCmds = append(ambientOnlyCmds, cmd.Description)
		}
	}
	if !slices.Equal(searchCmds, []string{"piglet search cmd"}) {
		t.Errorf("/search commands = %q, want only piglet's", searchCmds)
	}
	if !slices.Equal(ambientOnlyCmds, []string{"ambient only cmd"}) {
		t.Errorf("/ambient-only commands = %q, want ambient's", ambientOnlyCmds)
	}
}

func TestTwoAmbientExtensionsClashingStillProduceFatalError(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "project")
	agentDir := filepath.Join(root, "agent")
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

	writeAmbientToolExt(t, agentDir, "ext-a", map[string]string{"shared_tool": "from ext-a"})
	extB := writeAmbientToolExt(t, agentDir, "ext-b", map[string]string{"shared_tool": "from ext-b"})

	res := loadProductionExtensionSetIn(t, cwd, agentDir, nil)
	var conflictErrors []codingagent.AgentSessionRuntimeDiagnostic
	for _, d := range res.Diagnostics {
		if d.Type == "error" && strings.Contains(d.Message, `Tool "shared_tool" conflicts with`) {
			conflictErrors = append(conflictErrors, d)
		}
	}
	if len(conflictErrors) != 1 || !strings.Contains(conflictErrors[0].Message, extB) {
		t.Fatalf("conflict errors = %#v, want 1 fatal error for %s (all diagnostics = %#v)", conflictErrors, extB, res.Diagnostics)
	}
}
