package subagents

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/sessions"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transcript"
)

func TestPluginAndNames(t *testing.T) {
	if PluginName != "pi.subagents" {
		t.Fatalf("PluginName = %q, want pi.subagents", PluginName)
	}
	if got := PluginID("tools"); got != "pi.subagents.tools" {
		t.Fatalf("PluginID(tools) = %q", got)
	}
	if SubagentTool != "subagent" || MainName != "main" || ReplyTool != "reply" {
		t.Fatalf("unexpected names: tool=%q main=%q reply=%q", SubagentTool, MainName, ReplyTool)
	}
}

func TestMessagesCatalog(t *testing.T) {
	keys := CatalogKeys()
	if len(keys) != 35 {
		t.Fatalf("len(CatalogKeys()) = %d, want 35", len(keys))
	}
	for _, key := range keys {
		if _, ok := LookupMessage(key); !ok {
			t.Fatalf("LookupMessage(%q) returned false", key)
		}
		msg := Message(key)
		if msg.Namespace != PluginName || msg.Key != key {
			t.Fatalf("Message(%q) = %+v", key, msg)
		}
	}

	checks := []struct {
		key  string
		args []any
		want string
	}{
		{"plugin", nil, "Subagents"},
		{"kindTitle", nil, "Subagents"},
		{"tickUse", nil, "Start and message subagents"},
		{"moreSubagents", []any{1}, "1 more subagent"},
		{"moreSubagents", []any{3}, "3 more subagents"},
		{"usingTools", []any{"read, edit"}, "read, edit…"},
		{"failedWhy", []any{"timeout"}, "failed: timeout"},
		{"more", []any{"reviewer"}, "More for reviewer"},
		{"calls", []any{1}, "1 subagent call"},
		{"calls", []any{4}, "4 subagent calls"},
		{"openAgent", []any{"docs"}, "Open docs's transcript"},
		{"stoppedAgent", nil, "Stopped"},
		{"archivedAgent", nil, "Archived"},
	}
	for _, tc := range checks {
		got, err := FormatMessage(tc.key, tc.args...)
		if err != nil {
			t.Fatalf("FormatMessage(%q): %v", tc.key, err)
		}
		if got != tc.want {
			t.Fatalf("FormatMessage(%q, %v) = %q, want %q", tc.key, tc.args, got, tc.want)
		}
	}

	if _, err := FormatMessage("unknownKey"); err == nil {
		t.Fatal("expected error for unknown message key")
	}
	if _, err := FormatMessage("moreSubagents"); err == nil {
		t.Fatal("expected error for missing arg")
	}
	if _, err := FormatMessage("moreSubagents", "not-a-count"); err == nil {
		t.Fatal("expected error for non-count arg")
	}
	if _, err := FormatMessage("more", 42); err == nil {
		t.Fatal("expected error for non-string arg")
	}
}

func TestContractAndWebTokens(t *testing.T) {
	if SubagentToolsKind == nil {
		t.Fatal("SubagentToolsKind is nil")
	}
	if SubagentToolsKind.Name != "pi.subagents.tools" {
		t.Fatalf("SubagentToolsKind.Name = %q", SubagentToolsKind.Name)
	}
	if SubagentToolsKind.Info.Stacking != things.StackingNearest {
		t.Fatalf("Stacking = %q, want nearest", SubagentToolsKind.Info.Stacking)
	}
	if SubagentToolsKind.Info.One == nil || SubagentToolsKind.Info.One.Name != "Subagents" {
		t.Fatalf("One = %+v", SubagentToolsKind.Info.One)
	}
	if SubagentToolsKind.Info.For[TickUse] != things.TickForAgents {
		t.Fatalf("For[use] = %q, want agents", SubagentToolsKind.Info.For[TickUse])
	}
	if len(SubagentToolsKind.Info.DefaultTicks.Agents) != 1 || SubagentToolsKind.Info.DefaultTicks.Agents[0] != TickUse {
		t.Fatalf("DefaultTicks.Agents = %v", SubagentToolsKind.Info.DefaultTicks.Agents)
	}
	if SubagentsBarToken != "pi.subagents.bar" || SubagentTitleToken != "pi.subagents.title" {
		t.Fatalf("unexpected web tokens: %q %q", SubagentsBarToken, SubagentTitleToken)
	}
	b, err := json.Marshal(SubagentTitleProps{Session: "s1", Conversation: "2"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"conversation":"2"`) {
		t.Fatalf("unexpected json: %s", b)
	}
}

type mockThingServerHost struct {
	kinds []*things.ThingKind
	impls []map[string]any
}

func (m *mockThingServerHost) RegisterThingKind(_ context.Context, kind *things.ThingKind, implement func() map[string]any) error {
	m.kinds = append(m.kinds, kind)
	m.impls = append(m.impls, implement())
	return nil
}

func TestServerRegistration(t *testing.T) {
	host := &mockThingServerHost{}
	if err := ServeSubagents(context.Background(), host); err != nil {
		t.Fatalf("ServeSubagents: %v", err)
	}
	if len(host.kinds) != 1 || host.kinds[0] != SubagentToolsKind {
		t.Fatalf("registered kinds = %v", host.kinds)
	}
	if len(host.impls) != 1 || len(host.impls[0]) != 0 {
		t.Fatalf("impls = %v", host.impls)
	}

	world, err := things.OpenWorld(":memory:", things.StoreConfig{})
	if err != nil {
		t.Fatalf("things.OpenWorld: %v", err)
	}
	defer func() { _ = world.Close() }()
	if err := RegisterServer(world); err != nil {
		t.Fatalf("RegisterServer: %v", err)
	}
	kinds := world.KindsView()
	found := false
	for _, k := range kinds.Kinds {
		if k.Name == SubagentToolsKindName {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("world.KindsView() missing %q: %+v", SubagentToolsKindName, kinds.Kinds)
	}
}

// Ports apps/p4/plugins/subagents/test/card.test.ts
func TestCardWords(t *testing.T) {
	makeCall := func(args transcript.CardArgs) transcript.CardCall {
		return transcript.CardCall{
			Name:    SubagentTool,
			Args:    args,
			Status:  transcript.CallStatusDone,
			Session: "s1",
		}
	}
	whole := func(v map[string]any) transcript.CardArgs {
		return transcript.CardArgs{Kind: transcript.CardArgsObject, Value: v}
	}
	cut := func(text string) transcript.CardArgs {
		return transcript.CardArgs{Kind: transcript.CardArgsCut, Text: text}
	}

	longTask := `{"action":"spawn","name":"reader","task":"` + strings.Repeat("read every file ", 20) + `…`
	calls := []transcript.CardCall{
		makeCall(whole(map[string]any{"action": "stop", "name": "helper-3", "archive": true})),
		makeCall(whole(map[string]any{"action": "stop", "name": "helper-4"})),
		makeCall(cut(longTask)),
		makeCall(whole(map[string]any{"action": "send", "to": "reader", "message": "go"})),
		makeCall(whole(map[string]any{"action": "list"})),
		makeCall(cut(`{"name":"odd…`)),
	}

	type gotPair struct {
		key  string
		name string
	}
	var got []gotPair
	for _, c := range calls {
		w := WordsOf(c)
		got = append(got, gotPair{key: w.Verb.Key, name: w.Name})
	}

	want := []gotPair{
		{"archivedAgent", "helper-3"},
		{"stoppedAgent", "helper-4"},
		{"spawned", "reader"},
		{"messaged", "reader"},
		{"listed", ""},
		{"called", ""},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("call[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
	if !WordsOf(calls[2]).Spawn || WordsOf(calls[3]).Spawn {
		t.Fatal("Spawn flag mismatch")
	}
	if w := WordsOf(makeCall(whole(map[string]any{"action": "answer", "name": "rev"}))); w.Verb.Key != "asked" || w.Name != "rev" {
		t.Fatalf("answer words = %+v", w)
	}
	if w := WordsOf(makeCall(whole(map[string]any{"action": "configure", "name": "rev"}))); w.Verb.Key != "configured" || w.Name != "rev" {
		t.Fatalf("configure words = %+v", w)
	}
}

func TestComputeAgentsOrderAndLookup(t *testing.T) {
	settings := []SettingRow{
		{Conversation: "1"},
		{Conversation: "2", Name: "older-idle"},
		{Conversation: "3", Name: "busy-older"},
		{Conversation: "4", Name: "newer-idle"},
		{Conversation: "5", Name: "busy-newer"},
	}
	convs := []ConversationRow{
		{Conversation: "1", Run: sessions.RunState{Kind: "idle"}, LastActivityAt: 1000},
		{Conversation: "2", Run: sessions.RunState{Kind: "idle"}, LastActivityAt: 100},
		{Conversation: "3", Run: sessions.RunState{Kind: "busy"}, LastActivityAt: 50},
		{Conversation: "4", Run: sessions.RunState{Kind: "idle"}, LastActivityAt: 500},
		{Conversation: "5", Run: sessions.RunState{Kind: "busy"}, LastActivityAt: 200},
		{Conversation: "6", Run: sessions.RunState{Kind: "idle"}, LastActivityAt: 999}, // unnamed
	}

	got := ComputeAgents("1", settings, convs)
	if got.MainRow == nil || got.MainRow.Conversation != "1" {
		t.Fatalf("MainRow = %+v", got.MainRow)
	}
	if len(got.Named) != 4 {
		t.Fatalf("len(Named) = %d, want 4", len(got.Named))
	}
	wantOrder := []string{"busy-newer", "busy-older", "newer-idle", "older-idle"}
	if len(got.Subagents) != len(wantOrder) {
		t.Fatalf("len(Subagents) = %d, want %d", len(got.Subagents), len(wantOrder))
	}
	for i, name := range wantOrder {
		if got.Subagents[i].Name != name {
			t.Fatalf("Subagents[%d].Name = %q, want %q", i, got.Subagents[i].Name, name)
		}
	}
}
