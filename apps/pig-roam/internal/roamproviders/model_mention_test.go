package roamproviders

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// Ports apps/p4/plugins/providers/test/model-mention-web.test.ts.
func TestModelMentionWeb(t *testing.T) {
	rows := []ProviderRows{
		testRows("p1", "Anthropic", "Anthropic",
			testModel("claude-opus-4-5", "Claude Opus 4.5"),
			testModel("claude-haiku-4-5", "Claude Haiku 4.5"),
		),
		testRows("p2", "Gateway", "Gateway",
			testModel("claude-opus-4-5", "Claude Opus 4.5"),
		),
	}

	t.Run("matches by name, id, or provider and excludes in-order-only letters", func(t *testing.T) {
		opus := MatchingModels(rows, "opus")
		if len(opus) != 2 {
			t.Fatalf("len(opus) = %d, want 2", len(opus))
		}
		if opus[0].Key == opus[1].Key {
			t.Fatalf("duplicate keys for same model id across providers: %q", opus[0].Key)
		}
		if opus[0].Hint != "Anthropic" || opus[1].Hint != "Gateway" {
			t.Fatalf("unexpected hints: %+v", opus)
		}
		haiku := MatchingModels(rows, "claude-haiku")
		if len(haiku) != 1 || haiku[0].Label != "Claude Haiku 4.5" {
			t.Fatalf("id match failed: %+v", haiku)
		}
		byProv := MatchingModels(rows, "anthropic haiku")
		if len(byProv) != 1 || byProv[0].Label != "Claude Haiku 4.5" {
			t.Fatalf("provider+model match failed: %+v", byProv)
		}
		if got := MatchingModels(rows, "cos"); len(got) != 0 {
			t.Fatalf("in-order letters should be excluded, got %+v", got)
		}
	})

	t.Run("lists newest first among equal matches", func(t *testing.T) {
		versions := []string{"4.5", "4.5 (latest)", "4.6", "4.7", "4.8", "5", "5.5"}
		ms := make([]ModelInfo, len(versions))
		for i, v := range versions {
			ms[i] = testModel("opus-"+v, "Claude Opus "+v)
		}
		many := []ProviderRows{testRows("p1", "Anthropic", "Anthropic", ms...)}
		matched := MatchingModels(many, "opus")
		slices.SortFunc(matched, mentions.CompareItemsByRank)
		got := []string{matched[0].Label, matched[1].Label, matched[2].Label}
		want := []string{"Claude Opus 5.5", "Claude Opus 5", "Claude Opus 4.8"}
		if !slices.Equal(got, want) {
			t.Fatalf("newest first = %v, want %v", got, want)
		}
	})

	t.Run("bare query lists nearest provider first up to 20, typed reports best 20", func(t *testing.T) {
		for _, q := range []string{"", "  "} {
			every := MatchingModels(rows, q)
			slices.SortFunc(every, mentions.CompareItemsByRank)
			if len(every) != 3 ||
				every[0].Label != "Claude Opus 4.5" || every[0].Hint != "Gateway" ||
				every[1].Label != "Claude Haiku 4.5" || every[2].Label != "Claude Opus 4.5" {
				t.Fatalf("bare query %q = %+v", q, every)
			}
		}

		thirty := make([]ModelInfo, 30)
		for i := range 30 {
			thirty[i] = testModel(fmt.Sprintf("m%d", i), fmt.Sprintf("Model %02d", i))
		}
		many := []ProviderRows{testRows("p1", "Anthropic", "Anthropic", thirty...)}
		bare20 := MatchingModels(many, "")
		if len(bare20) != 20 || bare20[0].Label != "Model 00" || bare20[19].Label != "Model 19" {
			t.Fatalf("bare 20 = len %d", len(bare20))
		}
		typed20 := MatchingModels(many, "model")
		if len(typed20) != 20 {
			t.Fatalf("typed 20 = len %d", len(typed20))
		}
	})

	t.Run("two logins of one provider keep distinct hints and match by both names", func(t *testing.T) {
		two := []ProviderRows{
			testRows("p1", "Radius models", "Radius", rows[0].Models...),
			testRows("p3", "Personal Radius", "Radius", rows[0].Models...),
		}
		if got := MatchingModels(two, "personal opus"); len(got) != 1 || got[0].Hint != "Personal Radius" {
			t.Fatalf("personal opus = %+v", got)
		}
		if got := MatchingModels(two, "radius opus"); len(got) != 2 {
			t.Fatalf("radius opus = %+v", got)
		}
	})

	t.Run("OpenProvider targets thing Settings face", func(t *testing.T) {
		nav := OpenProvider(
			ModelSubject{Provider: "p1", Model: "claude-opus-4-5"},
			"Claude Opus 4.5",
			mentions.MentionWhere{Workspace: "webshop", Session: "s1"},
		)
		if nav.Kind != "target" || nav.Target == nil || nav.Target.Kind != "thing" ||
			nav.Target.Workspace != "webshop" || nav.Target.Thing != "p1" || nav.Face.Kind != "settings" {
			t.Fatalf("OpenProvider = %+v", nav)
		}
	})

	t.Run("MatchingLevels preserves Durable order", func(t *testing.T) {
		all := MatchingLevels("")
		slices.SortFunc(all, mentions.CompareItemsByRank)
		if len(all) != len(harness.THINKING_LEVELS) {
			t.Fatalf("len(all) = %d", len(all))
		}
		for i, lvl := range harness.THINKING_LEVELS {
			if all[i].Key != string(lvl) {
				t.Fatalf("all[%d].Key = %q, want %q", i, all[i].Key, lvl)
			}
		}
		high := MatchingLevels("high")
		if len(high) != 2 || high[0].Key != "high" || high[1].Key != "xhigh" {
			t.Fatalf("high = %+v", high)
		}
	})

	t.Run("SourceFuncs gate on purpose and base place", func(t *testing.T) {
		src := ModelSourceFn(func(_ context.Context, _ base.WorkspaceId, agents AgentsScope) ([]ProviderRows, bool, error) {
			if agents == AgentsOwn {
				return rows, true, nil
			}
			return nil, false, nil
		})
		openRes, err := src(context.Background(), "opus", mentions.MentionWhere{Workspace: "s1", Session: "s1"}, mentions.MentionScope{Workspace: "s1"}, true, mentions.PurposeOpen)
		if err != nil || !openRes.Done || len(openRes.Items) != 0 {
			t.Fatalf("PurposeOpen should return empty done=true: %+v, %v", openRes, err)
		}
		ownRes, err := src(context.Background(), "opus", mentions.MentionWhere{Workspace: "s1", Session: "s1"}, mentions.MentionScope{Workspace: "s1"}, true, mentions.PurposeInsert)
		if err != nil || !ownRes.Done || len(ownRes.Items) != 2 {
			t.Fatalf("PurposeInsert own = %+v, %v", ownRes, err)
		}
		newRes, err := src(context.Background(), "opus", mentions.MentionWhere{Workspace: "s1", Session: "s1"}, mentions.MentionScope{Workspace: "other"}, false, mentions.PurposeInsert)
		if err != nil || newRes.Done {
			t.Fatalf("loading new should return done=false: %+v, %v", newRes, err)
		}
		tsrc := ThinkingSourceFn()
		if res, _ := tsrc(context.Background(), "", mentions.MentionWhere{}, mentions.MentionScope{}, false, mentions.PurposeInsert); len(res.Items) != 0 {
			t.Fatalf("non-base place should list no thinking levels")
		}
		if res, _ := tsrc(context.Background(), "", mentions.MentionWhere{}, mentions.MentionScope{}, true, mentions.PurposeInsert); len(res.Items) != len(harness.THINKING_LEVELS) {
			t.Fatalf("base insert should list all thinking levels")
		}
	})
}

type stubSessionModelsAccess struct {
	worker  bool
	listed  func() []ProviderID
	defName string
	notOff  bool
	stalls  bool
}

func (s *stubSessionModelsAccess) HasWorkerTick() bool     { return s.worker }
func (s *stubSessionModelsAccess) Providers() []ProviderID { return s.listed() }
func (s *stubSessionModelsAccess) DefinitionName(ctx context.Context, _ ProviderID, _ ModelID) (string, error) {
	if s.stalls {
		<-ctx.Done()
		return "", ctx.Err()
	}
	if s.notOff {
		return "", data.NewPluginError(NotOfferedCode, "not offered", nil)
	}
	return s.defName, nil
}

type stubExpansionScope struct {
	access       SessionModelsAccess
	providerName string
	whileNamed   func()
	waitStalls   bool
}

func (s *stubExpansionScope) WaitComplete(ctx context.Context, _ base.WorkspaceId) (SessionModelsAccess, error) {
	if s.waitStalls {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return s.access, nil
}

func (s *stubExpansionScope) ProviderName(_ context.Context, _ ProviderID) (string, error) {
	if s.whileNamed != nil {
		s.whileNamed()
	}
	return s.providerName, nil
}

type stubSessionObjects struct {
	ws base.WorkspaceId
}

func (s stubSessionObjects) SessionWorkspace() base.WorkspaceId { return s.ws }

// Ports apps/p4/plugins/providers/test/model-expansion.test.ts.
func TestModelExpansion(t *testing.T) {
	at := mentions.ExpandAt{Objects: stubSessionObjects{ws: "s1"}}
	budget := mentions.Budget{Bytes: 50 * 1024, Lines: 2000, Images: 1}
	subj := delta.JsonObjectOf("provider", "p1", "model", "faux-1")

	t.Run("readable and expands with ids and names", func(t *testing.T) {
		exp := &ModelExpander{
			Scope: &stubExpansionScope{
				access: &stubSessionModelsAccess{
					worker:  true,
					listed:  func() []ProviderID { return []ProviderID{"p1"} },
					defName: "faux-1",
				},
				providerName: "Faux",
			},
			CheckTimeout: 200 * time.Millisecond,
		}
		avail, err := exp.Available(context.Background(), subj, at)
		if err != nil || avail.Kind != mentions.AvailabilityReadable {
			t.Fatalf("Available = (%+v, %v)", avail, err)
		}
		got, err := exp.Expand(context.Background(), subj, at, budget)
		if err != nil || got.Kind != mentions.ExpandedOK || len(got.Attributes) != 4 {
			t.Fatalf("Expand = (%+v, %v)", got, err)
		}
		if got.Attributes[0].Value != "p1" || got.Attributes[1].Value != "faux-1" ||
			got.Attributes[2].Value != "faux-1" || got.Attributes[3].Value != "Faux" {
			t.Fatalf("Attributes = %+v", got.Attributes)
		}
	})

	t.Run("unavailable when Use revoked while reading providerName", func(t *testing.T) {
		revoked := false
		exp := &ModelExpander{
			Scope: &stubExpansionScope{
				access: &stubSessionModelsAccess{
					worker: true,
					listed: func() []ProviderID {
						if revoked {
							return nil
						}
						return []ProviderID{"p1"}
					},
					defName: "faux-1",
				},
				providerName: "Faux",
				whileNamed:   func() { revoked = true },
			},
		}
		got, err := exp.Expand(context.Background(), subj, at, budget)
		if err != nil || got.Kind != mentions.ExpandedUnavailable || got.Reason != NotOfferedReason {
			t.Fatalf("revoked Expand = (%+v, %v)", got, err)
		}
	})

	t.Run("cuts names to 200 runes", func(t *testing.T) {
		long := strings.Repeat("x", 1000)
		exp := &ModelExpander{
			Scope: &stubExpansionScope{
				access: &stubSessionModelsAccess{
					worker:  true,
					listed:  func() []ProviderID { return []ProviderID{"p1"} },
					defName: long,
				},
				providerName: long,
			},
		}
		got, err := exp.Expand(context.Background(), subj, at, budget)
		if err != nil || got.Kind != mentions.ExpandedOK {
			t.Fatalf("Expand = (%+v, %v)", got, err)
		}
		want := strings.Repeat("x", 200) + "…"
		if got.Attributes[2].Value != want || got.Attributes[3].Value != want {
			t.Fatalf("bounded names mismatch")
		}
	})

	t.Run("bounds check on stalled wait or definition", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			scope ExpansionScope
		}{
			{"stalled list", &stubExpansionScope{waitStalls: true}},
			{"stalled def", &stubExpansionScope{access: &stubSessionModelsAccess{worker: true, stalls: true}}},
		} {
			exp := &ModelExpander{Scope: tc.scope, CheckTimeout: 25 * time.Millisecond}
			avail, err := exp.Available(context.Background(), subj, at)
			if err != nil || avail.Kind != mentions.AvailabilityUnavailable {
				t.Fatalf("%s Available = (%+v, %v)", tc.name, avail, err)
			}
		}
	})

	t.Run("ThinkingExpander and registry", func(t *testing.T) {
		reg := mentions.NewMentionExpanderRegistry()
		RegisterModelMentionWorker(reg, &stubExpansionScope{})
		entry, ok := reg.Get(ThinkingMention.Name)
		if !ok {
			t.Fatalf("ThinkingMention not registered")
		}
		avail, err := entry.Worker.Available(context.Background(), delta.JsonObjectOf("level", "high"), at)
		if err != nil || avail.Kind != mentions.AvailabilityReadable {
			t.Fatalf("ThinkingExpander Available = (%+v, %v)", avail, err)
		}
		exp, err := entry.Worker.Expand(context.Background(), delta.JsonObjectOf("level", "high"), at, budget)
		if err != nil || exp.Kind != mentions.ExpandedOK || exp.Attributes[0].Value != "high" {
			t.Fatalf("ThinkingExpander Expand = (%+v, %v)", exp, err)
		}
	})
}
