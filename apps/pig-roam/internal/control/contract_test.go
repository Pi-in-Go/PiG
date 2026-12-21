package control

import (
	"reflect"
	"slices"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Ports apps/p4/plugins/control/test/contract.test.ts plus contract evolution,
// agent-contract, tool-names, and messages verification.

func failedPlugin(name string) base.FailedPlugin {
	return base.FailedPlugin{Plugin: base.PluginPath(name), Lines: []string{name + ": broken"}}
}

func marksWith(dirty, install []base.PluginPath) base.PluginMarks {
	if dirty == nil {
		dirty = []base.PluginPath{}
	}
	if install == nil {
		install = []base.PluginPath{}
	}
	return base.PluginMarks{
		Dirty:   dirty,
		Install: install,
		Set:     false,
		Base:    []string{},
	}
}

func TestFailingPlugins(t *testing.T) {
	running := []base.HostFailures{
		{Host: base.RunningHost{Kind: "server"}, Failed: []base.FailedPlugin{failedPlugin("d")}},
		{Host: base.RunningHost{Kind: "web"}, Failed: []base.FailedPlugin{failedPlugin("c")}},
		{Host: base.RunningHost{Kind: "session", Session: "s1"}, Failed: []base.FailedPlugin{failedPlugin("a"), failedPlugin("d")}},
		{Host: base.RunningHost{Kind: "session", Session: "s2"}, Failed: []base.FailedPlugin{}},
	}

	t.Run("every_running_host_current_failures_each_plugin_once", func(t *testing.T) {
		gotSet := FailingPlugins(running)
		got := make([]string, 0, len(gotSet))
		for k := range gotSet {
			got = append(got, string(k))
		}
		slices.Sort(got)
		want := []string{"a", "c", "d"}
		if !slices.Equal(got, want) {
			t.Fatalf("FailingPlugins = %v, want %v", got, want)
		}
	})

	t.Run("none_while_every_running_host_reports_none", func(t *testing.T) {
		got := FailingPlugins([]base.HostFailures{{Host: base.RunningHost{Kind: "server"}, Failed: []base.FailedPlugin{}}})
		if len(got) != 0 {
			t.Fatalf("FailingPlugins = %v, want empty", got)
		}
	})
}

func TestPluginState(t *testing.T) {
	failing := map[base.PluginPath]bool{"a": true}

	t.Run("needs_install_first_also_when_failing_and_dirty", func(t *testing.T) {
		got := ComputePluginState("a", marksWith([]base.PluginPath{"a"}, []base.PluginPath{"a"}), failing)
		want := PluginState{Kind: PluginStateNeedsInstall}
		if got != want {
			t.Fatalf("ComputePluginState = %+v, want %+v", got, want)
		}
	})

	t.Run("failed_changed_since_when_dirty", func(t *testing.T) {
		gotDirty := ComputePluginState("a", marksWith([]base.PluginPath{"a"}, nil), failing)
		if gotDirty != (PluginState{Kind: PluginStateFailed, ChangedSince: true}) {
			t.Fatalf("ComputePluginState(dirty) = %+v", gotDirty)
		}
		gotClean := ComputePluginState("a", marksWith(nil, nil), failing)
		if gotClean != (PluginState{Kind: PluginStateFailed, ChangedSince: false}) {
			t.Fatalf("ComputePluginState(clean) = %+v", gotClean)
		}
	})

	t.Run("changed_when_dirty_and_not_failing_else_loaded", func(t *testing.T) {
		gotChanged := ComputePluginState("b", marksWith([]base.PluginPath{"b"}, nil), failing)
		if gotChanged != (PluginState{Kind: PluginStateChanged}) {
			t.Fatalf("ComputePluginState(b dirty) = %+v", gotChanged)
		}
		gotLoaded := ComputePluginState("b", marksWith([]base.PluginPath{"a"}, nil), failing)
		if gotLoaded != (PluginState{Kind: PluginStateLoaded}) {
			t.Fatalf("ComputePluginState(b clean) = %+v", gotLoaded)
		}
	})
}

func TestContractsAndEvolution(t *testing.T) {
	if ControlPluginsV1.Name != "p4.control.plugins" || ControlPluginsV1.Version != 1 {
		t.Fatalf("ControlPluginsV1 = (%q, v%d)", ControlPluginsV1.Name, ControlPluginsV1.Version)
	}
	if ControlPlugins.Name != "p4.control.plugins" || ControlPlugins.Version != 2 {
		t.Fatalf("ControlPlugins = (%q, v%d)", ControlPlugins.Name, ControlPlugins.Version)
	}
	dataV2, err := contracts.ContractDataOf(ControlPlugins)
	if err != nil {
		t.Fatal(err)
	}
	curV2 := dataV2.Versions[len(dataV2.Versions)-1]
	if !curV2.Followed["plugins"] || !curV2.Followed["problems"] {
		t.Fatalf("expected plugins and problems to be whileFollowed, got %v", curV2.Followed)
	}
	if !curV2.Members.State.Has("supervised") || !curV2.Members.Methods.Has("restart") {
		t.Fatalf("expected v2 to have supervised state and restart method")
	}
	checked, err := contracts.CheckAccepts(ControlPlugins, ControlPluginsAccepts)
	if err != nil {
		t.Fatalf("CheckAccepts(ControlPlugins, ControlPluginsAccepts) failed: %v", err)
	}
	if len(checked.Versions) != 1 || checked.Versions[0].Version != 1 {
		t.Fatalf("unexpected checked accepts: %+v", checked)
	}
	if AgentPlugins.Name != "p4.control.agent-plugins" || AgentPlugins.Version != 1 {
		t.Fatalf("AgentPlugins = (%q, v%d)", AgentPlugins.Name, AgentPlugins.Version)
	}
	agentData, err := contracts.ContractDataOf(AgentPlugins)
	if err != nil {
		t.Fatal(err)
	}
	curAgent := agentData.Versions[len(agentData.Versions)-1]
	if !curAgent.Members.State.Has("started") || !curAgent.Members.Methods.Has("apply") || !curAgent.Members.Methods.Has("restart") {
		t.Fatalf("unexpected AgentPlugins members")
	}

	defer func() {
		if recover() == nil {
			t.Fatal("expected PluginID to panic on invalid short name")
		}
	}()
	PluginID("Invalid.Name")
}

func TestToolNamesAndMessages(t *testing.T) {
	if ControlPluginsName != "p4.control.plugins" {
		t.Fatalf("ControlPluginsName = %q", ControlPluginsName)
	}
	if ControlTools != "p4__control__plugins" {
		t.Fatalf("ControlTools = %q", ControlTools)
	}
	if ApplyTool != "p4__control__plugins__apply" {
		t.Fatalf("ApplyTool = %q", ApplyTool)
	}
	if RestartTool != "p4__control__plugins__restart" {
		t.Fatalf("RestartTool = %q", RestartTool)
	}
	if got := AgentKind("pi.environments.this-device"); got != "pi__environments__this_device" {
		t.Fatalf("AgentKind = %q", got)
	}
	if got := AgentTool("pi.control.plugins", "dry-run"); got != "pi__control__plugins__dry_run" {
		t.Fatalf("AgentTool = %q", got)
	}

	wantKeys := []string{
		MsgNoWork, MsgCardApplying, MsgCardApplied, MsgCardApplyFailed, MsgCardApplies,
		MsgCardRestarting, MsgCardRestarted, MsgCardRestartFailed, MsgCardRestarts,
	}
	if !reflect.DeepEqual(MessageKeys(), wantKeys) {
		t.Fatalf("MessageKeys = %v, want %v", MessageKeys(), wantKeys)
	}
	if text, ok := Render(MsgNoWork); !ok || text != "Applying and restarting need Work on This device for this session's agents." {
		t.Fatalf("Render(noWork) = (%q, %v)", text, ok)
	}
	if text, ok := Render(MsgCardApplies, 1); !ok || text != "Applied plugin changes" {
		t.Fatalf("Render(cardApplies, 1) = (%q, %v)", text, ok)
	}
	if text, ok := Render(MsgCardApplies, 3); !ok || text != "Applied plugin changes 3 times" {
		t.Fatalf("Render(cardApplies, 3) = (%q, %v)", text, ok)
	}
	if text, ok := Render(MsgCardRestarts, 1); !ok || text != "Restarted the server" {
		t.Fatalf("Render(cardRestarts, 1) = (%q, %v)", text, ok)
	}
	if text, ok := Render(MsgCardRestarts, 2); !ok || text != "Restarted the server 2 times" {
		t.Fatalf("Render(cardRestarts, 2) = (%q, %v)", text, ok)
	}
	if _, ok := Render("missing"); ok {
		t.Fatal("expected unknown key to return ok=false")
	}
	if _, ok := Render(MsgCardApplies); ok {
		t.Fatal("expected counted key without param to return ok=false")
	}
	msg := Message(MsgNoWork)
	if msg.Namespace != PluginName || msg.Key != MsgNoWork || len(msg.Params) != 0 {
		t.Fatalf("Message(MsgNoWork) = %+v", msg)
	}
}
