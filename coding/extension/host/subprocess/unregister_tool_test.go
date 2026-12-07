package subprocess_test

import (
	"context"
	"net"
	"slices"
	"strings"
	"testing"

	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/coding/extension/host/inproc"
	"github.com/MichaelKinsy/PiG/coding/extension/host/subprocess"
	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
)

type unregisterTestFusedResolver struct {
	serves map[string]func(net.Conn) error
}

func (r unregisterTestFusedResolver) FusedServe(cfg subprocess.ExtConfig) (func(net.Conn) error, bool) {
	fn, ok := r.serves[cfg.Name]
	return fn, ok
}

func TestContextUnregisterToolRemovesOwnedAndRefusesUnowned(t *testing.T) {
	var unregOwnedErr, unregOtherErr, unregMissingErr error
	var afterAllTools, afterActiveTools []string

	alphaServe := func(conn net.Conn) error {
		defer func() { _ = conn.Close() }()
		return sdk.ServeFactory(conn, func() *sdk.Extension {
			ext := sdk.New("alpha")
			ext.Tool("alpha_temp", "temporary tool", sdk.Schema{"type": "object", "properties": map[string]any{}}, func(_ sdk.Context, _ map[string]any) (any, error) {
				return "temp", nil
			})
			ext.Tool("alpha_keep", "kept tool", sdk.Schema{"type": "object", "properties": map[string]any{}}, func(_ sdk.Context, _ map[string]any) (any, error) {
				return "keep", nil
			})
			ext.Command("drop-tools", "test unregistering tools", func(ctx sdk.Context, _ string) error {
				unregOtherErr = ctx.UnregisterTool("beta_tool")
				unregMissingErr = ctx.UnregisterTool("does_not_exist")
				unregOwnedErr = ctx.UnregisterTool("alpha_temp")
				allTools, err := ctx.GetAllTools()
				if err != nil {
					return err
				}
				for _, tool := range allTools {
					afterAllTools = append(afterAllTools, tool.Name)
				}
				afterActiveTools, err = ctx.GetActiveTools()
				return err
			})
			return ext
		})
	}
	betaServe := func(conn net.Conn) error {
		defer func() { _ = conn.Close() }()
		return sdk.ServeFactory(conn, func() *sdk.Extension {
			ext := sdk.New("beta")
			ext.Tool("beta_tool", "beta owned tool", sdk.Schema{"type": "object", "properties": map[string]any{}}, func(_ sdk.Context, _ map[string]any) (any, error) {
				return "beta", nil
			})
			return ext
		})
	}

	subprocess.SetFusedResolver(unregisterTestFusedResolver{serves: map[string]func(net.Conn) error{
		"alpha": alphaServe,
		"beta":  betaServe,
	}})
	t.Cleanup(func() { subprocess.SetFusedResolver(nil) })

	host := subprocess.NewHost(t.TempDir())
	t.Cleanup(func() { host.Shutdown("test") })
	bridge := subprocess.NewUIBridge(nil)
	host.SetUIBridge(bridge)
	exts, errs := host.LoadAll(t.Context(), []subprocess.ExtConfig{
		{Name: "alpha", Path: "builtin:alpha", Enabled: true},
		{Name: "beta", Path: "builtin:beta", Enabled: true},
	})
	if len(errs) != 0 {
		t.Fatalf("host.LoadAll errors: %v", errs)
	}
	runner := inproc.NewRunner(exts, t.TempDir(), host.Runtime())
	t.Cleanup(func() { runner.Invalidate("") })

	// Track active tools and refresh them on refreshTools, mirroring Session.RefreshToolRegistry.
	activeTools := []string{"alpha_temp", "alpha_keep", "beta_tool"}
	refreshCount := 0
	currentToolNames := func() []string {
		var names []string
		for _, tool := range runner.Tools() {
			names = append(names, tool.Definition.Name)
		}
		return names
	}
	bridge.SetActions(&subprocess.HostCallbacks{
		RefreshTools: func() error {
			refreshCount++
			registered := currentToolNames()
			activeTools = slices.DeleteFunc(slices.Clone(activeTools), func(name string) bool {
				return !slices.Contains(registered, name)
			})
			return nil
		},
		GetAllTools: func() []subprocess.ToolInfo {
			var infos []subprocess.ToolInfo
			for _, tool := range runner.Tools() {
				infos = append(infos, subprocess.ToolInfo{Name: tool.Definition.Name, Description: tool.Definition.Description})
			}
			return infos
		},
		GetActiveTools: func() []string {
			return slices.Clone(activeTools)
		},
	})

	// Sanity: all three tools start registered.
	if got := currentToolNames(); !slices.Equal(got, []string{"alpha_temp", "alpha_keep", "beta_tool"}) {
		t.Fatalf("initial tools = %v", got)
	}

	// Trigger the command via the runner.
	var dropCmd *extension.ResolvedCommand
	for _, cmd := range runner.Commands() {
		if cmd.Name == "drop-tools" {
			c := cmd
			dropCmd = &c
			break
		}
	}
	if dropCmd == nil {
		t.Fatalf("drop-tools command not found")
	}
	if err := dropCmd.Handler(context.Background(), ""); err != nil {
		t.Fatalf("drop-tools command failed: %v", err)
	}

	if unregOwnedErr != nil {
		t.Fatalf("UnregisterTool(alpha_temp) failed: %v", unregOwnedErr)
	}
	if unregOtherErr == nil || !strings.Contains(unregOtherErr.Error(), "not owned") {
		t.Errorf("UnregisterTool(beta_tool) err = %v, want not-owned error", unregOtherErr)
	}
	if unregMissingErr == nil || !strings.Contains(unregMissingErr.Error(), "not owned") {
		t.Errorf("UnregisterTool(does_not_exist) err = %v, want not-owned error", unregMissingErr)
	}
	if refreshCount != 1 {
		t.Errorf("refreshCount = %d, want 1", refreshCount)
	}
	if !slices.Equal(afterAllTools, []string{"alpha_keep", "beta_tool"}) {
		t.Errorf("afterAllTools = %v, want [alpha_keep beta_tool]", afterAllTools)
	}
	if !slices.Equal(afterActiveTools, []string{"alpha_keep", "beta_tool"}) {
		t.Errorf("afterActiveTools = %v, want [alpha_keep beta_tool]", afterActiveTools)
	}
}
