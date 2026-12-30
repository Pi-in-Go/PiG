package roamapi_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/state"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

func TestAgentNames(t *testing.T) {
	table := [][2]string{
		{"pi.notes.notes", "pi__notes__notes"},
		{"pi.environments.this-device", "pi__environments__this_device"},
		{"acme.polls.poll", "acme__polls__poll"},
		{"acme.team-tools.polls.cast-vote", "acme__team_tools__polls__cast_vote"},
		{"a1.b2-3c.x9", "a1__b2_3c__x9"},
	}
	for _, row := range table {
		if got := roamapi.AgentKind(row[0]); got != row[1] {
			t.Fatalf("AgentKind(%q) = %q, want %q", row[0], got, row[1])
		}
		if got, ok := roamapi.KindOfAgent(row[1]); !ok || string(got) != row[0] {
			t.Fatalf("KindOfAgent(%q) = (%q, %v), want (%q, true)", row[1], got, ok, row[0])
		}
	}

	if got := roamapi.AgentTool("pi.notes.notes", "add"); got != "pi__notes__notes__add" {
		t.Fatalf("AgentTool = %q", got)
	}
	if got := roamapi.AgentTool("acme.polls.poll", "cast-vote"); got != "acme__polls__poll__cast_vote" {
		t.Fatalf("AgentTool = %q", got)
	}
	if name, verb, ok := roamapi.ToolOfAgent("acme__polls__poll__cast_vote"); !ok || name != "acme.polls.poll" || verb != "cast-vote" {
		t.Fatalf("ToolOfAgent = (%q, %q, %v)", name, verb, ok)
	}
	if name, verb, ok := roamapi.ToolOfAgent("pi__providers__model_provider__models"); !ok || name != "pi.providers.model-provider" || verb != "models" {
		t.Fatalf("ToolOfAgent = (%q, %q, %v)", name, verb, ok)
	}

	// Deterministic mulberry32 generator mirroring apps/p4/test/agent-names.test.ts.
	var seed uint32 = 1547
	next := func() float64 {
		seed += 0x6d2b79f5
		x := (seed ^ (seed >> 15)) * (1 | seed)
		x = (x + (x^(x>>7))*(61|x)) ^ x
		return float64(x^(x>>14)) / 4294967296.0
	}
	const letters = "abcdefghijklmnopqrstuvwxyz"
	const chars = letters + "0123456789"
	pick := func(from string) byte { return from[int(next()*float64(len(from)))] }
	word := func(first string) string {
		n := int(next() * 3)
		var b strings.Builder
		b.WriteByte(pick(first))
		for i := 0; i < n; i++ {
			b.WriteByte(pick(chars))
		}
		return b.String()
	}
	part := func() string {
		n := int(next() * 3)
		parts := []string{word(letters)}
		for i := 0; i < n; i++ {
			parts = append(parts, word(chars))
		}
		return strings.Join(parts, "-")
	}
	generated := func() string {
		n := 2 + int(next()*3)
		parts := make([]string, n)
		for i := 0; i < n; i++ {
			parts[i] = part()
		}
		return strings.Join(parts, ".")
	}

	seen := make(map[string]string, 5000)
	for i := 0; i < 5000; i++ {
		name := generated()
		form := roamapi.AgentKind(name)
		if back, ok := roamapi.KindOfAgent(form); !ok || string(back) != name {
			t.Fatalf("roundtrip failed for %q -> %q -> (%q, %v)", name, form, back, ok)
		}
		tool := roamapi.AgentTool(name, "cast-vote")
		if tName, tVerb, ok := roamapi.ToolOfAgent(tool); !ok || tName != name || tVerb != "cast-vote" {
			t.Fatalf("ToolOfAgent(%q) = (%q, %q, %v)", tool, tName, tVerb, ok)
		}
		if prev, exists := seen[form]; exists && prev != name {
			t.Fatalf("collision: %q and %q both map to %q", prev, name, form)
		}
		seen[form] = name
	}

	for _, bad := range []string{
		"", "pi", "pi__notes__", "__pi__notes", "pi___notes", "pi__notes_",
		"_pi__notes", "Pi__notes", "pi__Notes", "2d__polls__note", "pi__1notes",
		"pi.notes.notes", "pi__notes-x",
	} {
		if _, ok := roamapi.KindOfAgent(bad); ok {
			t.Fatalf("KindOfAgent(%q) should fail", bad)
		}
	}
	for _, badTool := range []string{
		"add", "pi__notes__", "pi__notes__notes__", "pi__notes__notes__Add",
		"pi__notes__notes__a-b", "pi__notes__notes___add",
	} {
		if _, _, ok := roamapi.ToolOfAgent(badTool); ok {
			t.Fatalf("ToolOfAgent(%q) should fail", badTool)
		}
	}
}

func TestCheckValueAndDescribed(t *testing.T) {
	note := contracts.Obj(
		contracts.Prop("text", contracts.Str(contracts.Max(5))),
		contracts.Prop("tags", contracts.Opt(contracts.Arr(contracts.Obj(
			contracts.Prop("name", contracts.Str()),
			contracts.Prop("weight", contracts.Int()),
		)))),
	)

	if msg, ok := roamapi.CheckValue(note, map[string]any{"text": "milk"}); !ok || msg != "" {
		t.Fatalf("expected valid, got (%q, %v)", msg, ok)
	}
	if msg, ok := roamapi.CheckValue(note, map[string]any{
		"text": "milk",
		"tags": []any{map[string]any{"name": "food", "weight": 1}},
	}); !ok || msg != "" {
		t.Fatalf("expected valid with tags, got (%q, %v)", msg, ok)
	}

	if msg, ok := roamapi.CheckValue(note, map[string]any{
		"text": "milk",
		"tags": []any{map[string]any{"name": "food", "weight": "heavy"}},
	}); ok || !strings.HasPrefix(msg, "/tags/0/weight: ") {
		t.Fatalf("expected /tags/0/weight error, got (%q, %v)", msg, ok)
	}
	if msg, ok := roamapi.CheckValue(note, map[string]any{"text": "too long"}); ok || !strings.HasPrefix(msg, "/text: ") {
		t.Fatalf("expected /text error, got (%q, %v)", msg, ok)
	}
	if msg, ok := roamapi.CheckValue(note, 42); ok || !strings.HasPrefix(msg, "/: ") {
		t.Fatalf("expected root /: error, got (%q, %v)", msg, ok)
	}

	desc := roamapi.Described(note, "a short note")
	origObj := note.Node.(*delta.JsonObject)
	descObj := desc.Node.(*delta.JsonObject)
	if origObj.Value("description") != nil {
		t.Fatalf("Described mutated original schema")
	}
	if descObj.Value("description") != "a short note" {
		t.Fatalf("Described description = %v", descObj.Value("description"))
	}
}

func TestIDs(t *testing.T) {
	if roamapi.NoTime != 0 || roamapi.PiWorkspace != "" {
		t.Fatalf("unexpected zero constants")
	}
	if roamapi.EpochPlus(roamapi.EpochOf(100), -25) != 75 {
		t.Fatalf("EpochPlus failed")
	}
	if roamapi.EpochNow() <= 0 {
		t.Fatalf("EpochNow should be positive")
	}
	if !roamapi.IsValidFolderPath("/tmp/work") || roamapi.IsValidFolderPath("relative") || roamapi.IsValidFolderPath("") {
		t.Fatalf("IsValidFolderPath mismatch")
	}
	if !roamapi.IsValidViewID("pi.coding.app") || !roamapi.IsValidViewID(strings.Repeat("a", 256)) {
		t.Fatalf("IsValidViewID should accept valid ids")
	}
	for _, bad := range []string{"", "Coding", "a~b", "a:b", "a_b.c", "a.b--c", "a.-b", "a.b-", "a..b", "2d.polls.x", "acme.9.x", "acme.polls.2x", strings.Repeat("a", 257)} {
		if roamapi.IsValidViewID(bad) {
			t.Fatalf("IsValidViewID(%q) should fail", bad)
		}
	}
}

func TestPluginBuilder(t *testing.T) {
	polls := roamapi.MustPlugin("acme.polls")
	if polls.Name != "acme.polls" {
		t.Fatalf("Name = %q", polls.Name)
	}
	if polls.MustID("x") != "acme.polls.x" {
		t.Fatalf("ID(x) mismatch")
	}
	if polls.Route("export") != "/x/acme.polls/export" {
		t.Fatalf("Route = %q", polls.Route("export"))
	}

	label := contracts.MessageData{Namespace: "acme.polls", Key: "vote", Params: []any{}}
	face, err := polls.Interface("ballot", things.InterfaceDeclaration{Version: 1})
	if err != nil || face.Name != "acme.polls.ballot" {
		t.Fatalf("Interface = (%+v, %v)", face, err)
	}
	thingKind, err := polls.Thing("poll", things.ThingDeclaration{
		Version: 1,
		Ticks:   map[string]things.TickDeclaration{"vote": {Label: &label}},
	})
	if err != nil || thingKind.Name != "acme.polls.poll" {
		t.Fatalf("Thing = (%+v, %v)", thingKind, err)
	}
	wsKind, err := polls.Workspace("room", things.WorkspaceKindInfo{Leaf: false, Makers: things.MakersPeople, Input: contracts.Obj()})
	if err != nil || wsKind.Name != "acme.polls.room" {
		t.Fatalf("Workspace = (%+v, %v)", wsKind, err)
	}
	loc, err := polls.Local("store", contracts.LocalDeclaration{Version: 1, Params: contracts.Params{}, Members: []contracts.LocalEntry{}})
	if err != nil || loc.Name != "acme.polls.store" {
		t.Fatalf("Local = (%v, %v)", loc, err)
	}
	rem, err := polls.Remote("tally", contracts.RemoteDeclaration{
		Version:     1,
		Params:      contracts.Params{},
		HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) { return roamapi.ServerAddress(), nil },
	})
	if err != nil || rem.Name != "acme.polls.tally" {
		t.Fatalf("Remote = (%v, %v)", rem, err)
	}
	tbl, err := polls.Table("votes", store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{store.Col("poll", store.Str())},
		Key:     []string{"poll"},
	})
	if err != nil || tbl.Name != "acme.polls.votes" {
		t.Fatalf("Table = (%v, %v)", tbl, err)
	}
	job, err := polls.Job("close", host.JobOptions{Version: 1, Args: contracts.Obj(), Result: contracts.Str()})
	if err != nil || job.Name != "acme.polls.close" {
		t.Fatalf("Job = (%v, %v)", job, err)
	}
	doc, err := polls.Document("settings", documents.DocumentOptions{Version: 1, Schema: contracts.Obj(contracts.Prop("open", contracts.Bool()))})
	if err != nil || doc.Name != "acme.polls.settings" {
		t.Fatalf("Document = (%v, %v)", doc, err)
	}
	reg, err := polls.Registry("parts", registries.DefineRegistryOptions{Version: 1})
	if err != nil || reg.Name != "acme.polls.parts" {
		t.Fatalf("Registry = (%v, %v)", reg, err)
	}
	cols, err := polls.Columns("refs", store.ColumnSetOptions{
		Columns: []store.ColumnProp{store.Col("poll", store.Str())},
		Key:     []string{"poll"},
	})
	if err != nil || cols.Name != "acme.polls.refs" {
		t.Fatalf("Columns = (%v, %v)", cols, err)
	}
	hk, err := polls.HostKind("booth")
	if err != nil || hk.Kind != "acme.polls.booth" {
		t.Fatalf("HostKind = (%v, %v)", hk, err)
	}
	msgs1, err := polls.Messages("", surfaces.LocaleCatalog{Locale: "en", Catalog: surfaces.Catalog{"vote": "Vote"}})
	if err != nil || msgs1.Namespace != "acme.polls" {
		t.Fatalf("Messages = (%v, %v)", msgs1, err)
	}
	msgs2, err := polls.Messages("page", surfaces.LocaleCatalog{Locale: "en", Catalog: surfaces.Catalog{"title": "Results"}})
	if err != nil || msgs2.Namespace != "acme.polls.page" {
		t.Fatalf("Messages(page) = (%v, %v)", msgs2, err)
	}
	mk, err := polls.Mark("voted", false, false, nil)
	if err != nil || mk.Name != "acme.polls.voted" {
		t.Fatalf("Mark = (%v, %v)", mk, err)
	}
	pref, err := polls.Preference("show-results", roamapi.Preference{Version: 1, Schema: contracts.Bool(), Default: true})
	if err != nil || pref.Name != "acme.polls.show-results" {
		t.Fatalf("Preference = (%v, %v)", pref, err)
	}
	pref2, err := polls.Preference("show-summary", pref)
	if err != nil || pref2.Name != "acme.polls.show-summary" {
		t.Fatalf("Preference reuse = (%v, %v)", pref2, err)
	}
	sel, err := polls.Selection("open", things.SelectionSpec{Depth: "here"})
	if err != nil || sel.Name != "acme.polls.open" {
		t.Fatalf("Selection = (%v, %v)", sel, err)
	}
	vw, err := polls.View("results")
	if err != nil || vw != "acme.polls.results" {
		t.Fatalf("View = (%v, %v)", vw, err)
	}
	ap, err := polls.App("app")
	if err != nil || ap != "acme.polls.app" {
		t.Fatalf("App = (%v, %v)", ap, err)
	}
	kn, err := polls.KindName("room")
	if err != nil || kn != "acme.polls.room" {
		t.Fatalf("KindName = (%v, %v)", kn, err)
	}
	rl, err := polls.Role("moderator", label)
	if err != nil || rl.Name != "acme.polls.moderator" {
		t.Fatalf("Role = (%v, %v)", rl, err)
	}
	ent, err := polls.Entry("ballot-cast")
	if err != nil || ent.Kind != "acme.polls.ballot-cast" {
		t.Fatalf("Entry = (%v, %v)", ent, err)
	}

	// Refused plugin names
	for _, bad := range []string{
		"", "Polls", "@acme/polls", "acme/polls", "polls~x", "a:b",
		".polls", "polls.", "a..b", "_polls", "-polls", "acme.-polls",
		"polls-", "acme.polls_x", "acme.my--polls", "a b", "2d.polls", "acme.2d",
		"pi", "mcp.tools",
	} {
		if _, err := roamapi.NewPlugin(bad); err == nil {
			t.Fatalf("NewPlugin(%q) should fail", bad)
		}
	}
	// Refused short names
	for _, badShort := range []string{"a_b", "a--b", "a-", "-a", "2x", "9", "", "a.b", "a/b", "@a", "A", "a b", "a~b"} {
		if _, err := polls.ID(badShort); err == nil {
			t.Fatalf("polls.ID(%q) should fail", badShort)
		}
	}
	// 256-char bound checks
	long := roamapi.MustPlugin("acme." + strings.Repeat("a", 209))
	if _, err := long.View("v" + strings.Repeat("x", 46)); err == nil {
		t.Fatalf("expected error for view > 256 chars")
	}
	if v, err := long.View("v" + strings.Repeat("x", 40)); err != nil || len(v) != 256 {
		t.Fatalf("expected 256-char view id, got len=%d err=%v", len(v), err)
	}
	if _, err := long.Preference("p"+strings.Repeat("x", 46), pref); err == nil {
		t.Fatalf("expected error for preference > 256 chars")
	}
	if _, err := long.Mark("m"+strings.Repeat("x", 46), false, false, nil); err == nil {
		t.Fatalf("expected error for mark > 256 chars")
	}

	// ThingValue rejects another plugin's kind
	other := roamapi.MustPlugin("acme.other")
	if _, err := other.ThingValue(thingKind, "x", roamapi.ThingValueOptions{Version: 1, Schema: contracts.Obj()}); err == nil {
		t.Fatalf("expected ThingValue on foreign kind to fail")
	}
}

func TestWithTicksAndClosure(t *testing.T) {
	ctx := context.Background()
	testNames := roamapi.MustPlugin("test")
	notesContract, err := testNames.Remote("notes", contracts.RemoteDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
			return roamapi.ServerAddress(), nil
		},
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("list", contracts.Arr(contracts.Str())),
		},
		Methods: []contracts.RemoteMethodEntry{
			contracts.Meth("add", contracts.NewMethod(contracts.Str(), contracts.Nul())),
			contracts.Meth("remove", contracts.NewMethod(contracts.Str(), contracts.Nul())),
		},
		Ticks: []contracts.TickEntry{
			contracts.Tick("read", contracts.TickDeclaration{Gives: []string{"list"}}),
			contracts.Tick("write", contracts.TickDeclaration{Gives: []string{"add", "remove"}}),
			contracts.Tick("moderate", contracts.TickDeclaration{Gives: []string{"write"}}),
			contracts.Tick("export", contracts.TickDeclaration{}),
		},
	})
	if err != nil {
		t.Fatalf("declare notes: %v", err)
	}

	// Build 55-tick chain contract matching with-ticks.test.ts
	chainTicks := []contracts.TickEntry{
		contracts.Tick("role0", contracts.TickDeclaration{Gives: []string{"effect"}}),
	}
	for i := 1; i <= 54; i++ {
		chainTicks = append(chainTicks, contracts.Tick(
			"role"+string(rune('0'+i/10))+string(rune('0'+i%10)),
			contracts.TickDeclaration{},
		))
	}
	// Replace with clean decimal names
	chainTicks = []contracts.TickEntry{contracts.Tick("role0", contracts.TickDeclaration{Gives: []string{"effect"}})}
	for i := 1; i <= 54; i++ {
		prev := "role" + itoa(i-1)
		curr := "role" + itoa(i)
		chainTicks = append(chainTicks, contracts.Tick(curr, contracts.TickDeclaration{Gives: []string{prev}}))
	}
	chainContract, err := testNames.Remote("chain", contracts.RemoteDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
			return roamapi.ServerAddress(), nil
		},
		Methods: []contracts.RemoteMethodEntry{
			contracts.Meth("effect", contracts.NewMethod(contracts.Nul(), contracts.Nul())),
		},
		Ticks: chainTicks,
	})
	if err != nil {
		t.Fatalf("declare chain: %v", err)
	}
	given54 := roamapi.TickMembersGiven(chainContract, "role54")
	if !given54["effect"] {
		t.Fatalf("expected 55-tick closure to reach effect")
	}
	givenMod := roamapi.GuaranteedMembersForTicks(notesContract, "moderate")
	if !givenMod["add"] || !givenMod["remove"] || givenMod["list"] {
		t.Fatalf("unexpected moderate members: %+v", givenMod)
	}

	if ref, ok := roamapi.WithTicks(nil, "read"); ok || ref != nil {
		t.Fatalf("nil reference should fail WithTicks")
	}

	cases := [][]string{{"read", "write"}, {"read", "export"}, {"moderate"}, {}}
	for _, granted := range cases {
		srvAddr := roamapi.ServerAddress()
		h, err := host.CreateHost(host.HostOptions{
			Address:   &srvAddr,
			Principal: roamapi.PersonPrincipal("ann", "Ann", ""),
			OnError:   func(host.HostError) {},
		})
		if err != nil {
			t.Fatalf("createHost: %v", err)
		}
		grantedSlice := make([]any, len(granted))
		for i, g := range granted {
			grantedSlice[i] = g
		}
		facet := roamapi.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
			return fh.Serve(notesContract, host.AdmittedFactory(func(_ *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, _ host.Self) (contracts.MembersImplementation, error) {
				return contracts.MembersImplementation{
					StateBuild: map[string]contracts.StateBuilder{
						"list": func() chord.Watchable[delta.JsonValue] {
							return host.Expose(state.NewConstant([]any{"a"}))
						},
					},
					Methods: map[string]contracts.MethodFunction{
						"add":    func(delta.JsonValue, context.Context) (delta.JsonValue, error) { return nil, nil },
						"remove": func(delta.JsonValue, context.Context) (delta.JsonValue, error) { return nil, nil },
					},
				}, nil
			}), host.ServeOptions{
				Admit: func(_ *delta.JsonObject, _ data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
					return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf("granted", grantedSlice)))), nil
				},
			})
		})
		soonCtx, cancelSoon := context.WithTimeout(ctx, 5*time.Second)
		report, err := h.Load([]host.HostFacet{{Name: "notes", Facet: facet}}, soonCtx)
		if err != nil {
			cancelSoon()
			_ = h.Close(ctx)
			t.Fatalf("load: %v", err)
		}
		if len(report.Failed) > 0 {
			cancelSoon()
			_ = h.Close(ctx)
			t.Fatalf("load failed: %+v", report.Failed)
		}
		ref, err := h.Get(soonCtx, notesContract, delta.JsonObjectOf(), host.GetOptions{})
		cancelSoon()
		if err != nil {
			_ = h.Close(ctx)
			t.Fatalf("get: %v", err)
		}

		has := func(tick string) bool {
			for _, g := range granted {
				if g == tick {
					return true
				}
			}
			return false
		}
		writes := has("write") || has("moderate")
		if _, ok := roamapi.WithTicks(ref, "write"); ok != writes {
			t.Fatalf("granted=%v WithTicks(write)=%v, want %v", granted, ok, writes)
		}
		if _, ok := roamapi.WithTicks(ref, "read", "write"); ok != (has("read") && writes) {
			t.Fatalf("granted=%v WithTicks(read, write)=%v", granted, ok)
		}
		if _, ok := roamapi.WithTicks(ref, "moderate"); ok != has("moderate") {
			t.Fatalf("granted=%v WithTicks(moderate)=%v", granted, ok)
		}
		if _, ok := roamapi.WithTicks(ref, "export"); ok != has("export") {
			t.Fatalf("granted=%v WithTicks(export)=%v", granted, ok)
		}
		ref.Release()
		_ = h.Close(ctx)
	}
}

func TestControlProvidersAndTokens(t *testing.T) {
	// Control envelope
	msg := roamapi.ToWorker{Kind: roamapi.ToWorkerShutdown}
	env := roamapi.WorkerMessage(msg)
	if inner, ok := roamapi.WorkerControl(env); !ok || inner.(roamapi.ToWorker).Kind != roamapi.ToWorkerShutdown {
		t.Fatalf("WorkerControl failed: %+v %v", inner, ok)
	}
	if _, ok := roamapi.WorkerControl("not-an-envelope"); ok {
		t.Fatalf("plain string should not match WorkerControl")
	}

	// All 43 built-in providers
	if len(roamapi.BuiltInProviderIDs) != 43 {
		t.Fatalf("expected 43 built-in providers, got %d", len(roamapi.BuiltInProviderIDs))
	}
	for _, id := range roamapi.BuiltInProviderIDs {
		p, ok := roamapi.LoadProvider(id)
		if !ok || p == nil {
			t.Fatalf("LoadProvider(%q) failed", id)
		}
	}
	if _, ok := roamapi.LoadProvider("no-such-provider"); ok {
		t.Fatalf("unknown provider should return false")
	}

	// Tokens
	tok, err := roamapi.NewToken()
	if err != nil || len(tok) < 32 {
		t.Fatalf("NewToken failed: %q %v", tok, err)
	}
	h := roamapi.HashToken(tok)
	if !roamapi.MatchesHash(tok, h) || roamapi.MatchesHash("wrong", h) {
		t.Fatalf("MatchesHash mismatch")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [12]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}
