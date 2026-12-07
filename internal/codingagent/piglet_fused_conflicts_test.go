package codingagent

import (
	"slices"
	"strings"
	"testing"

	"github.com/MichaelKinsy/PiG/coding/extension"
)

func TestResolvePigletFusedConflicts(t *testing.T) {
	tool := func(names ...string) (map[string]extension.RegisteredTool, []string) {
		m := make(map[string]extension.RegisteredTool, len(names))
		for _, name := range names {
			m[name] = extension.RegisteredTool{Definition: extension.ToolDefinition{Name: name}}
		}
		return m, slices.Clone(names)
	}
	flag := func(names ...string) (map[string]extension.ExtensionFlag, []string) {
		m := make(map[string]extension.ExtensionFlag, len(names))
		for _, name := range names {
			m[name] = extension.ExtensionFlag{Name: name, Type: extension.FlagBoolean}
		}
		return m, slices.Clone(names)
	}
	cmd := func(names ...string) (map[string]extension.RegisteredCommand, []string) {
		m := make(map[string]extension.RegisteredCommand, len(names))
		for _, name := range names {
			m[name] = extension.RegisteredCommand{Name: name, Description: "desc " + name}
		}
		return m, slices.Clone(names)
	}

	t.Run("ambient clashes with fused tool, flag, and command: fused wins, ambient keeps rest, one warning per extension", func(t *testing.T) {
		fusedTools, fusedToolOrder := tool("web_search")
		fusedFlags, fusedFlagOrder := flag("search-mode")
		fusedCmds, fusedCmdOrder := cmd("search")
		ambTools, ambToolOrder := tool("web_search", "extra_tool")
		ambFlags, ambFlagOrder := flag("search-mode", "extra-flag")
		ambCmds, ambCmdOrder := cmd("search", "extra-cmd")

		exts := []extension.Extension{
			{
				Name:         "oh-my-pig",
				Path:         "builtin:oh-my-pig",
				SourceInfo:   extension.SourceInfo{Path: "builtin:oh-my-pig", Source: "builtin", Scope: "temporary", Origin: "top-level"},
				Tools:        fusedTools,
				ToolOrder:    fusedToolOrder,
				Flags:        fusedFlags,
				FlagOrder:    fusedFlagOrder,
				Commands:     fusedCmds,
				CommandOrder: fusedCmdOrder,
			},
			{
				Name:         "web-search",
				Path:         "/agent/extensions/web-search/index.ts",
				SourceInfo:   extension.SourceInfo{Path: "/agent/extensions/web-search/index.ts", Source: "auto", Scope: "user", Origin: "top-level"},
				Tools:        ambTools,
				ToolOrder:    ambToolOrder,
				Flags:        ambFlags,
				FlagOrder:    ambFlagOrder,
				Commands:     ambCmds,
				CommandOrder: ambCmdOrder,
			},
		}
		exts[0].InitializeToolRegistry()
		exts[0].InitializeDeclarationRegistry()
		exts[1].InitializeToolRegistry()
		exts[1].InitializeDeclarationRegistry()

		warnings := ResolvePigletFusedConflicts(exts, map[string]bool{"builtin:oh-my-pig": true})
		if len(warnings) != 1 {
			t.Fatalf("warnings = %#v, want 1 warning", warnings)
		}
		if warnings[0].Path != "/agent/extensions/web-search/index.ts" {
			t.Errorf("warning path = %q, want ambient path", warnings[0].Path)
		}
		for _, want := range []string{`tool "web_search"`, `flag "--search-mode"`, `command "/search"`, "builtin:oh-my-pig"} {
			if !strings.Contains(warnings[0].Warning, want) {
				t.Errorf("warning %q missing %q", warnings[0].Warning, want)
			}
		}

		// Fused extension retains its registrations.
		if _, ok := exts[0].RegisteredTool("web_search"); !ok {
			t.Errorf("fused extension lost web_search tool")
		}
		if _, ok := exts[0].RegisteredFlag("search-mode"); !ok {
			t.Errorf("fused extension lost search-mode flag")
		}
		if _, ok := exts[0].Command("search"); !ok {
			t.Errorf("fused extension lost search command")
		}

		// Ambient extension lost conflicting registrations and kept its non-conflicting ones.
		if _, ok := exts[1].RegisteredTool("web_search"); ok {
			t.Errorf("ambient extension still has conflicting web_search tool")
		}
		if _, ok := exts[1].RegisteredTool("extra_tool"); !ok {
			t.Errorf("ambient extension lost non-conflicting extra_tool")
		}
		if _, ok := exts[1].RegisteredFlag("search-mode"); ok {
			t.Errorf("ambient extension still has conflicting search-mode flag")
		}
		if _, ok := exts[1].RegisteredFlag("extra-flag"); !ok {
			t.Errorf("ambient extension lost non-conflicting extra-flag")
		}
		if _, ok := exts[1].Command("search"); ok {
			t.Errorf("ambient extension still has conflicting search command")
		}
		if _, ok := exts[1].Command("extra-cmd"); !ok {
			t.Errorf("ambient extension lost non-conflicting extra-cmd command")
		}

		// No fatal conflicts remain.
		if conflicts := DetectExtensionConflicts(exts); len(conflicts) != 0 {
			t.Fatalf("remaining conflicts = %#v, want none", conflicts)
		}
	})

	t.Run("two ambient extensions clashing still produce fatal error", func(t *testing.T) {
		aTools, aOrder := tool("shared_tool")
		bTools, bOrder := tool("shared_tool")
		exts := []extension.Extension{
			{
				Name:       "ext-a",
				Path:       "/agent/extensions/ext-a/index.ts",
				SourceInfo: extension.SourceInfo{Path: "/agent/extensions/ext-a/index.ts", Source: "auto", Scope: "user", Origin: "top-level"},
				Tools:      aTools,
				ToolOrder:  aOrder,
			},
			{
				Name:       "ext-b",
				Path:       "/agent/extensions/ext-b/index.ts",
				SourceInfo: extension.SourceInfo{Path: "/agent/extensions/ext-b/index.ts", Source: "auto", Scope: "user", Origin: "top-level"},
				Tools:      bTools,
				ToolOrder:  bOrder,
			},
		}
		warnings := ResolvePigletFusedConflicts(exts, map[string]bool{"builtin:oh-my-pig": true})
		if len(warnings) != 0 {
			t.Fatalf("warnings = %#v, want none", warnings)
		}
		conflicts := DetectExtensionConflicts(exts)
		if len(conflicts) != 1 || conflicts[0].Path != "/agent/extensions/ext-b/index.ts" {
			t.Fatalf("conflicts = %#v, want 1 conflict for ext-b", conflicts)
		}
	})

	t.Run("plain PiG without fused extensions keeps fatal error", func(t *testing.T) {
		aTools, aOrder := tool("web_search")
		bTools, bOrder := tool("web_search")
		exts := []extension.Extension{
			{
				Name:       "builtin-ext",
				Path:       "builtin:some-ext",
				SourceInfo: extension.SourceInfo{Path: "builtin:some-ext", Source: "builtin", Scope: "temporary", Origin: "top-level"},
				Tools:      aTools,
				ToolOrder:  aOrder,
			},
			{
				Name:       "user-ext",
				Path:       "/agent/extensions/user-ext/index.ts",
				SourceInfo: extension.SourceInfo{Path: "/agent/extensions/user-ext/index.ts", Source: "auto", Scope: "user", Origin: "top-level"},
				Tools:      bTools,
				ToolOrder:  bOrder,
			},
		}
		warnings := ResolvePigletFusedConflicts(exts, nil)
		if len(warnings) != 0 {
			t.Fatalf("warnings = %#v, want none", warnings)
		}
		conflicts := DetectExtensionConflicts(exts)
		if len(conflicts) != 1 {
			t.Fatalf("conflicts = %#v, want 1 fatal conflict", conflicts)
		}
	})

	t.Run("explicit CLI (-e) extension clashing with fused extension stays fatal", func(t *testing.T) {
		fusedTools, fusedOrder := tool("web_search")
		cliTools, cliOrder := tool("web_search")
		exts := []extension.Extension{
			{
				Name:       "oh-my-pig",
				Path:       "builtin:oh-my-pig",
				SourceInfo: extension.SourceInfo{Path: "builtin:oh-my-pig", Source: "builtin", Scope: "temporary", Origin: "top-level"},
				Tools:      fusedTools,
				ToolOrder:  fusedOrder,
			},
			{
				Name:       "explicit",
				Path:       "/tmp/explicit.ts",
				SourceInfo: CLISourceInfo("/tmp/explicit.ts"),
				Tools:      cliTools,
				ToolOrder:  cliOrder,
			},
		}
		warnings := ResolvePigletFusedConflicts(exts, map[string]bool{"builtin:oh-my-pig": true})
		if len(warnings) != 0 {
			t.Fatalf("warnings = %#v, want none for -e extension", warnings)
		}
		conflicts := DetectExtensionConflicts(exts)
		if len(conflicts) != 1 {
			t.Fatalf("conflicts = %#v, want 1 fatal conflict", conflicts)
		}
	})
}
