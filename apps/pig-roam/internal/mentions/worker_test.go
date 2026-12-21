package mentions

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/durable"
)

func TestMentionWorkerScope(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	addr := base.SessionAddress("session")
	h, err := host.CreateHost(host.HostOptions{Address: &addr, Principal: base.WorkerPrincipal("session"), PrincipalKey: base.PrincipalKeyFunc})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close(ctx)
	bindings := WorkerBindings{Workspaces: &stubWorkspaceLookup{role: true}, At: func(_ context.Context, k harness.ConversationKey) (*ExpandAt, error) {
		return &ExpandAt{Conversation: k}, nil
	}}
	rewrite := host.DefineFacet(func(_ host.FacetHost, s host.FacetSelf) error {
		return s.Contribute(base.EraseRegistry(SlashRewrites), SlashRewrite(func(_ context.Context, said Said, at ExpandAt) (*Said, error) {
			said.Text = string(at.Conversation) + ": " + said.Text
			return &said, nil
		}))
	})
	report, err := h.Load([]host.HostFacet{{Name: "p4.worker", Facet: base.WorkerCoreFacet(&base.WorkerRuntime{Session: "session", Host: h})}, {Name: "p4.harness", Facet: harness.HarnessWorkerFacet()}, {Name: PluginName, Facet: WorkerFacet(bindings)}, {Name: "p4.templates", Facet: rewrite}}, ctx)
	if err != nil || len(report.Failed) != 0 {
		t.Fatalf("load: %v %+v", err, report.Failed)
	}
	ref, err := h.Get(ctx, ExpansionContract, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer ref.Release()
	expand := func(subject delta.JsonValue) (ExpandedInput, error) {
		args := delta.JsonObjectOf("text", "/go @shop @Ada", "conversation", "1", "deadline", int64(base.EpochNow())+4000, "mentions", []any{
			delta.JsonObjectOf("type", string(WorkspaceMention.Name), "subject", subject, "label", "shop", "at", 4, "end", 9), delta.JsonObjectOf("type", string(PartyMention.Name), "subject", delta.JsonObjectOf("kind", "person", "person", "p1"), "label", "Ada", "at", 10, "end", 14)})
		v, err := ref.Call("expand", args, ctx)
		if err != nil {
			return ExpandedInput{}, err
		}
		return durable.FromJsonValue[ExpandedInput](v)
	}
	got, err := expand(delta.JsonObjectOf("workspace", "shop"))
	if err != nil || got.Text != "1: /go @shop @Ada" || len(got.Mentions) != 2 || got.Mentions[0].Mention.Outcome != OutcomeExpanded || got.Mentions[1].Mention.Outcome != OutcomeExpanded {
		t.Fatalf("send: %+v %v", got, err)
	}
	if _, err := expand(delta.JsonObjectOf("workspace", 42)); err == nil {
		t.Fatal("malformed workspace accepted")
	}
	plugins, err := h.Registry(ctx, base.EraseRegistry(harness.HarnessPluginsRegistry), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ext := plugins.Value().(harness.PluginsMap)[PluginID("mentions")].Value.Extension
	text, err := ext.Sections[0].Render(ctx, durable.PromptInput{})
	if err != nil || text == nil || !strings.Contains(*text, "available=\"false\"") {
		t.Fatalf("missing model view of unavailable mentions: %v", err)
	}
	composer, err := h.Get(ctx, MentionsContract, delta.JsonObjectOf("session", "session", "conversation", "1"), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer composer.Release()
	_, err = composer.Call("check", delta.JsonObjectOf("mentions", []any{}), ctx)
	if err == nil || !strings.Contains(err.Error(), "composer") {
		t.Fatalf("worker got composer access: %v", err)
	}
}

func TestMentionWorkerConflictResolution(t *testing.T) {
	var reports []registries.RegistryConflict
	report := registries.ComposeContext{Report: func(r registries.RegistryConflict) { reports = append(reports, r) }}
	rew := func(text string) SlashRewrite {
		return func(context.Context, Said, ExpandAt) (*Said, error) { return &Said{Text: text}, nil }
	}
	rewrite, err := composeRewrites(registries.RegistryTable[SlashRewrite]{{Plugin: "a", Value: rew("first")}, {Plugin: "b", Value: rew("second")}}, report)
	if err != nil {
		t.Fatal(err)
	}
	said, err := rewrite(t.Context(), Said{}, ExpandAt{})
	if err != nil || said.Text != "first" {
		t.Fatalf("winner: %v %v", said, err)
	}
	entry := []MentionExpanderEntry{{Type: PartyMention, Worker: PartyExpander{}, Plugin: "forged"}}
	reg, err := composeExpanders(registries.RegistryTable[[]MentionExpanderEntry]{{Plugin: "a", Value: entry}, {Plugin: "b", Value: entry}}, report)
	winner, ok := reg.Get(PartyMention.Name)
	if err != nil || !ok || winner.Plugin != "a" || len(reports) != 2 || reports[1].Plugins[1] != "b" {
		t.Fatalf("conflict: %+v %+v %v", winner, reports, err)
	}
}
