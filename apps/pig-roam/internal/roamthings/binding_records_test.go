package roamthings

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

func TestBindingSelectAndPageBinding(t *testing.T) {
	v1 := things.InterfaceIdentity{Name: "acme.model", Version: 1, Fingerprint: "fp1"}
	v1Other := things.InterfaceIdentity{Name: "acme.model", Version: 1, Fingerprint: "fp1-fork"}
	v2 := things.InterfaceIdentity{Name: "acme.model", Version: 2, Fingerprint: "fp2"}

	// Uninstalled kind.
	sel := SelectBinding(v1, "vendor.llm", nil, nil)
	if sel.Bound || sel.Error.Code != CodeUninstalled {
		t.Fatalf("expected UNINSTALLED, got %+v", sel)
	}

	// Owner contradicts caller's copy of v1.
	reg := &BindingRegistration{
		Plugin: "vendor",
		Served: []Bindable{
			{Version: 1, Fingerprint: "k1", Implements: &v1},
			{Version: 2, Fingerprint: "k2", Implements: &v1},
		},
	}
	owner := &OwnerRegistration{Plugin: "acme", Versions: []things.InterfaceIdentity{v1Other}}
	sel = SelectBinding(v1, "vendor.llm", reg, owner)
	if sel.Bound || sel.Error.Code != CodeInterfaceMismatch || !strings.Contains(sel.Error.Message, "differs from its owner's") {
		t.Fatalf("expected owner INTERFACE_MISMATCH, got %+v", sel)
	}

	// Picks newest matching version (v2 of kind).
	ownerValid := &OwnerRegistration{Plugin: "acme", Versions: []things.InterfaceIdentity{v1, v2}}
	sel = SelectBinding(v1, "vendor.llm", reg, ownerValid)
	if !sel.Bound || sel.Binding.Version != 2 {
		t.Fatalf("expected bound version 2, got %+v", sel)
	}

	// Another copy of same version -> INTERFACE_MISMATCH.
	sel = SelectBinding(v1Other, "vendor.llm", reg, nil)
	if sel.Bound || sel.Error.Code != CodeInterfaceMismatch {
		t.Fatalf("expected kind INTERFACE_MISMATCH, got %+v", sel)
	}

	// Missing version -> INTERFACE_VERSION telling which party to update.
	sel = SelectBinding(v2, "vendor.llm", reg, ownerValid)
	if sel.Bound || sel.Error.Code != CodeInterfaceVersion || !strings.Contains(sel.Error.Message, "update the vendor plugin") {
		t.Fatalf("expected INTERFACE_VERSION update vendor, got %+v", sel)
	}

	// Page binding: missing page facet -> NOT_ON_THIS_HOST.
	adv := Advertised{
		Kinds: map[string]AdvertisedKindView{
			"vendor.llm": {Kind: "vendor.llm", Plugin: "vendor", Served: reg.Served},
		},
		Interfaces: map[string]AdvertisedInterfaceOwner{
			"acme.model": {Plugin: "acme", Versions: ownerValid.Versions},
		},
	}
	sel = SelectPageBinding(v1, "vendor.llm", nil, adv)
	if sel.Bound || sel.Error.Code != CodeNotOnThisHost || !strings.Contains(sel.Error.Message, "page facet isn't loaded") {
		t.Fatalf("expected NOT_ON_THIS_HOST facet, got %+v", sel)
	}
	// Page has another build -> NOT_ON_THIS_HOST.
	sel = SelectPageBinding(v1, "vendor.llm", []PageKindVersion{{Version: 2, Fingerprint: "other-build"}}, adv)
	if sel.Bound || sel.Error.Code != CodeNotOnThisHost || !strings.Contains(sel.Error.Message, "another build") {
		t.Fatalf("expected NOT_ON_THIS_HOST build, got %+v", sel)
	}
	// Page shares v1 -> binds v1.
	sel = SelectPageBinding(v1, "vendor.llm", []PageKindVersion{{Version: 1, Fingerprint: "k1"}}, adv)
	if !sel.Bound || sel.Binding.Version != 1 {
		t.Fatalf("expected page bound version 1, got %+v", sel)
	}
}

func TestKindFormsAndRecorder(t *testing.T) {
	f0 := KindFormOf(KindFormRow{Kind: "k.a", Version: 0, Fingerprint: ""})
	if f0.Summary != nil {
		t.Fatalf("version 0 should yield nil summary")
	}
	f1 := KindFormOf(KindFormRow{Kind: "k.a", Version: 2, Fingerprint: "fp"})
	if f1.Summary == nil || f1.Summary.Version != 2 {
		t.Fatalf("unexpected KindFormOf: %+v", f1)
	}

	c := OpenCaches()
	var written [][]KindFormRow
	var reported int
	rec := NewFormRecorder(
		func(kind string) (*KindForm, bool) { f, ok := c.Forms[kind]; return f, ok },
		func(kind string) *things.SummaryForm {
			if kind == "k.a" {
				return &things.SummaryForm{Version: 1, Fingerprint: "sfp"}
			}
			return nil
		},
		func(_ context.Context, rows []KindFormRow) error {
			written = append(written, rows)
			for _, r := range rows {
				c.PutForm(KindFormOf(r))
			}
			return nil
		},
		func(string, error) { reported++ },
	)

	reg := map[string]KindTickDeclaration{
		"k.a": {
			Version:  1,
			Override: true,
			Ticks: []TableTick{
				{Name: "read", For: things.TickForAll, AtLeast: AdminReach, Gives: []string{"internal"}},
			},
		},
	}
	if err := rec.Record(context.Background(), reg, []string{"k.a"}); err != nil {
		t.Fatalf("Record error: %v", err)
	}
	if len(written) != 1 || len(written[0]) != 1 || len(written[0][0].Ticks.Ticks[0].Gives) != 0 {
		t.Fatalf("unexpected written rows: %+v", written)
	}
	// Recording again with same state is a no-op.
	if err := rec.Record(context.Background(), reg, []string{"k.a"}); err != nil || len(written) != 1 {
		t.Fatalf("expected no second write, len=%d err=%v", len(written), err)
	}

	// Released error is not reported; other errors are.
	recReleased := NewFormRecorder(
		func(string) (*KindForm, bool) { return nil, false },
		func(string) *things.SummaryForm { return nil },
		func(context.Context, []KindFormRow) error { return newChordError(CodeReleased, "released") },
		func(string, error) { reported++ },
	)
	_ = recReleased.Record(context.Background(), reg, []string{"k.a"})
	if reported != 0 {
		t.Fatalf("released error should not be reported")
	}
}

type stubFactsEnv struct {
	levels   map[string]string
	declared map[string]*RowSummaryDeclaration
	inUse    map[string]*SummaryInUse
}

func (s *stubFactsEnv) LevelOf(kind string) string                  { return s.levels[kind] }
func (s *stubFactsEnv) Declared(kind string) *RowSummaryDeclaration { return s.declared[kind] }
func (s *stubFactsEnv) InUse(kind string) *SummaryInUse             { return s.inUse[kind] }

func TestRowFactsAndMigration(t *testing.T) {
	c := OpenCaches()
	c.PutThing(ThingLine{Thing: "t1", Kind: "k.note", Name: "N"})
	c.PutForm(KindForm{Kind: "k.note", Summary: &things.SummaryForm{Version: 2, Fingerprint: "fp2"}})

	decl := &RowSummaryDeclaration{
		Version: 2,
		Validate: func(v any) string {
			m, ok := v.(map[string]any)
			if !ok || m["count"] == nil {
				return "missing count"
			}
			return ""
		},
		Migrate: func(old any, from int) (any, error) {
			if from == 99 {
				panic("boom")
			}
			return map[string]any{"count": old}, nil
		},
	}
	env := &stubFactsEnv{
		levels:   map[string]string{"k.note": "thing"},
		declared: map[string]*RowSummaryDeclaration{"k.note": decl},
		inUse:    map[string]*SummaryInUse{"k.note": {Declaration: decl, Form: things.SummaryForm{Version: 2, Fingerprint: "fp2"}}},
	}
	rf := NewRowFacts(c, env, env)

	// Rejects non-strict JSON (NaN, cycle).
	if Refusal(decl, math.NaN()) == "" {
		t.Fatalf("expected NaN refusal")
	}
	cyc := map[string]any{}
	cyc["self"] = cyc
	if Refusal(decl, cyc) == "" {
		t.Fatalf("expected cycle refusal")
	}

	// Rejects missing recorded form with CodeUnavailable.
	delete(c.Forms, "k.note")
	err := rf.Set(RowFactsArgs{Row: "t1", Kind: "k.note", HasSummary: true, Summary: map[string]any{"count": 3}}, decl)
	if !IsCode(err, CodeUnavailable) {
		t.Fatalf("expected unavailable when form unrecorded, got %v", err)
	}

	// Succeeds when form recorded.
	c.PutForm(KindForm{Kind: "k.note", Summary: &things.SummaryForm{Version: 2, Fingerprint: "fp2"}})
	ts := int64(1234)
	att := things.AttentionWorking
	if err := rf.Set(RowFactsArgs{Row: "t1", Kind: "k.note", TouchedAt: &ts, Attention: &att, HasSummary: true, Summary: map[string]any{"count": 3}}, decl); err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	if c.Things["t1"].TouchedAt != 1234 || c.Things["t1"].Attention != things.AttentionWorking || c.Things["t1"].SummaryVersion != 2 {
		t.Fatalf("unexpected updated thing: %+v", c.Things["t1"])
	}

	// Migration isolates panics and succeeds on valid values.
	m := MigrationOf(decl, 5, 1)
	if !m.Migrated {
		t.Fatalf("expected migrated, got %+v", m)
	}
	m = MigrationOf(decl, 5, 99)
	if m.Migrated {
		t.Fatalf("expected panic isolated to Migrated=false")
	}
}

func TestLineInfos(t *testing.T) {
	c := OpenCaches()
	c.PutWorkspace(WorkspaceLine{Workspace: "pi", Kind: "pi.ws", Name: "Pi", Parent: NoParent, ShowsThings: true, Attention: things.AttentionNone})
	li := NewLineInfos(c, SummaryReaderFunc(func(line *WorkspaceLine) any { return line.Summary }))

	var updates []*LineInfo
	var endErr error
	att := li.Attach("pi", LineObserver{
		OnValue: func(info *LineInfo) { updates = append(updates, info) },
		OnEnd:   func(err error) { endErr = err },
	})
	if att.Value == nil || att.Value.Name != "Pi" || att.Value.Parent != nil {
		t.Fatalf("initial LineInfo = %+v", att.Value)
	}

	// Unchanged visible fields emit no update.
	before := *c.Workspaces["pi"]
	after := before
	after.PathText = "pi/"
	li.Apply([]WorkspaceLineChange{{Before: &before, After: &after}})
	if len(updates) != 0 {
		t.Fatalf("expected 0 updates for unchanged fields, got %d", len(updates))
	}

	// Rename emits update.
	c.Workspaces["pi"].Name = "Home"
	afterRenamed := *c.Workspaces["pi"]
	li.Apply([]WorkspaceLineChange{{Before: &before, After: &afterRenamed}})
	if len(updates) != 1 || updates[0].Name != "Home" {
		t.Fatalf("expected rename update, got %+v", updates)
	}

	// Resummarized notifies matching kind.
	li.Resummarized([]string{"pi.ws"})
	if len(updates) != 2 {
		t.Fatalf("expected resummarized update, got %d", len(updates))
	}

	// Close ends watcher.
	boom := errors.New("world closed")
	li.Close(boom)
	if !errors.Is(endErr, boom) {
		t.Fatalf("expected close error %v, got %v", boom, endErr)
	}
	att.Detach()
}

type stubReqAsks struct {
	answers map[string][]string
	agents  map[string][]string
}

func (s stubReqAsks) AnswerTicks(ws, thing string, caller things.Caller) []string {
	return s.answers[ws+"/"+thing+"/"+things.CallerKeyOf(caller)]
}
func (s stubReqAsks) NewAgentsTicks(ws, thing string) []string {
	return s.agents[ws+"/"+thing]
}

func TestRequires(t *testing.T) {
	asks := stubReqAsks{
		answers: map[string][]string{"w1/t1/person:u1": {"read", "use"}},
		agents:  map[string][]string{"w1/t1": {"use"}},
	}
	reqs := []Requirement{
		AnswerRequirement("w1", "t1", things.PersonCaller("u1"), "use"),
		NewAgentsAnswerRequirement("w1", "t1", "use"),
	}
	if err := CheckRequirements(asks, reqs); err != nil {
		t.Fatalf("expected requirements satisfied, got %v", err)
	}
	err := CheckRequirements(asks, []Requirement{NewAgentsAnswerRequirement("w1", "t1", "admin")})
	if !IsCode(err, CodeForbidden) || !strings.Contains(err.Error(), "requirement lost") {
		t.Fatalf("expected requirementLost forbidden, got %v", err)
	}

	ran := 0
	checkErr := errors.New("model gone")
	err = RunChecks(context.Background(), []Requirement{
		CheckRequirement(func(context.Context) error { ran++; return nil }),
		CheckRequirement(func(context.Context) error { ran++; return checkErr }),
	}, nil)
	if !errors.Is(err, checkErr) || ran != 2 {
		t.Fatalf("RunChecks = %v, ran=%d", err, ran)
	}
}

func TestThingRecordsAndReferences(t *testing.T) {
	liveThings := map[string]int64{"t1": NotArchived, "t-arch": 100}
	making := map[string]string{"t-making": "k.a"}
	rw := NewRecordWrites(
		func(thing string) (bool, int64) { v, ok := liveThings[thing]; return ok, v },
		func(thing string) (string, bool) { k, ok := making[thing]; return k, ok && k != "" },
	)

	if err := rw.CheckThing("t1"); err != nil {
		t.Fatalf("live thing CheckThing failed: %v", err)
	}
	if err := rw.CheckThing("t-arch"); !IsCode(err, CodeInvalid) {
		t.Fatalf("archived thing should fail CheckThing: %v", err)
	}
	if err := rw.CheckThing("t-making"); err != nil {
		t.Fatalf("making thing CheckThing failed: %v", err)
	}

	row := ThingRecordRow{Owner: SecretsOwner, Token: "tok1", Thing: "t1"}
	if got := rw.Reserve(row); got != RecordReserved {
		t.Fatalf("Reserve = %s", got)
	}
	if got := rw.Reserve(row); got != RecordCollision {
		t.Fatalf("duplicate Reserve = %s, want collision", got)
	}
	if p := rw.Pending(SecretsOwner); p == nil || p.Token != "tok1" {
		t.Fatalf("Pending = %+v", p)
	}
	if rw.IsBound(row) {
		t.Fatalf("uncommitted record should not be bound")
	}
	if got := rw.Commit(row); got != RecordCommitted {
		t.Fatalf("Commit = %s", got)
	}
	if !rw.IsBound(row) || rw.Pending(SecretsOwner) != nil {
		t.Fatalf("expected committed & no pending")
	}
	if owners := rw.Owners("t1"); !slices.Equal(owners, []string{SecretsOwner}) {
		t.Fatalf("Owners = %v", owners)
	}
	rw.Remove(row)
	if rw.IsBound(row) {
		t.Fatalf("expected removed")
	}

	// MovePendingSecrets migration.
	legacy := []PendingSecretV1{{Token: "old1", Thing: "t1"}}
	rw.MovePendingSecrets(&legacy)
	if len(legacy) != 0 || rw.Pending(SecretsOwner) == nil || rw.Pending(SecretsOwner).Token != "old1" {
		t.Fatalf("MovePendingSecrets failed")
	}
	rw.CancelPending(ThingRecordRow{Owner: SecretsOwner, Token: "old1", Thing: "t1"})
	if rw.Pending(SecretsOwner) != nil {
		t.Fatalf("CancelPending did not clear old1")
	}

	// RefusedRecordWrite.
	if kind, err := RefusedRecordWrite(ErrRecordWriteChanged); err != nil || kind != RecordChanged {
		t.Fatalf("RefusedRecordWrite = %s, %v", kind, err)
	}

	// ThingReferences & SubtreeOf.
	c := OpenCaches()
	c.PutWorkspace(WorkspaceLine{Workspace: "pi", PathText: "pi/"})
	c.PutWorkspace(WorkspaceLine{Workspace: "w1", Parent: "pi", PathText: "pi/w1/"})
	c.PutWorkspace(WorkspaceLine{Workspace: "w2", Parent: "w1", PathText: "pi/w1/w2/"})
	c.PutPlace(PlaceLine{Workspace: "w2", Thing: "t9", Kind: "k.doc"})
	sub := SubtreeOf(c, "w1")
	if len(sub.Workspaces) != 2 || len(sub.Things) != 1 || !slices.Equal(sub.ThingsOfKind["k.doc"], []string{"t9"}) {
		t.Fatalf("SubtreeOf = %+v", sub)
	}
	var reg ThingReferencesRegistry
	reg.Register(ThingReferences{
		Name: "p.sessions",
		References: func(_ context.Context, lost []string, _ Subtree) ([]ChoiceCount, error) {
			return []ChoiceCount{{Thing: lost[0], Count: 2}}, nil
		},
	})
	counts, err := reg.Collect(context.Background(), []string{"t-lost"}, sub)
	if err != nil || len(counts) != 1 || counts[0].Count != 2 {
		t.Fatalf("Collect = %+v, %v", counts, err)
	}
}

func TestThingValueInterfaceAsServerAndHeldMake(t *testing.T) {
	writers := NewThingValueWriterRegistry()
	tv := DefineThingValue("acme.counter", "acme.doc", ThingValueOptions[int]{
		Version:     1,
		Fingerprint: "fp1",
		Empty:       0,
		Migrate:     func(old any, _ int) (int, error) { return old.(int) * 10, nil },
	})
	unserve := writers.Serve(tv.Owner)
	at := tv.At(writers, "t1")
	if at.Get() != 0 {
		t.Fatalf("initial value = %d", at.Get())
	}
	if err := at.Update(context.Background(), func(cur int) int { return cur + 5 }); err != nil {
		t.Fatalf("Update error: %v", err)
	}
	if at.Get() != 5 {
		t.Fatalf("updated value = %d", at.Get())
	}
	// Retire via DeletedWithValues.
	deletedCalled := false
	del := DeletedWithValues(func(context.Context, string) error { deletedCalled = true; return nil }, []*ThingValueOwner{tv.Owner})
	if err := del(context.Background(), "t1"); err != nil || !deletedCalled || at.Get() != 0 {
		t.Fatalf("DeletedWithValues failed: err=%v called=%v val=%d", err, deletedCalled, at.Get())
	}
	// Unserved owner returns CodeReleased.
	unserve()
	if err := at.Update(context.Background(), func(cur int) int { return cur + 1 }); !IsCode(err, CodeReleased) {
		t.Fatalf("expected released error, got %v", err)
	}
	// Version mismatch returns CodeContractMismatch.
	tv2 := DefineThingValue("acme.counter", "acme.doc", ThingValueOptions[int]{Version: 2, Fingerprint: "fp2", Empty: 0})
	writers.Serve(tv2.Owner)
	if err := at.Update(context.Background(), func(cur int) int { return cur + 1 }); !IsCode(err, CodeContractMismatch) {
		t.Fatalf("expected contract_mismatch, got %v", err)
	}

	// InterfaceReports & deduplication.
	v1 := things.InterfaceIdentity{Name: "acme.face", Version: 1, Fingerprint: "fp1"}
	v2 := things.InterfaceIdentity{Name: "acme.face", Version: 2, Fingerprint: "fp2"}
	v1Bad := things.InterfaceIdentity{Name: "acme.face", Version: 1, Fingerprint: "fork"}
	kOld := &RegisteredKindEntry{Name: "p.old", Interface: &v1}
	kBad := &RegisteredKindEntry{Name: "p.bad", Interface: &v1Bad}
	ownerEntry := &InterfaceEntry{Name: "acme.face", Versions: []things.InterfaceIdentity{v1, v2}}
	kindsMap := map[string]things.TableItem[*RegisteredKindEntry]{
		"p.old": {Plugin: "p", Value: kOld},
		"p.bad": {Plugin: "p", Value: kBad},
	}
	ownersMap := map[string]things.TableItem[*InterfaceEntry]{
		"acme.face": {Plugin: "acme", Value: ownerEntry},
	}
	var reportCount int
	tracker := NewInterfaceReportTracker(func(string, InterfaceReportDetails) { reportCount++ })
	tracker.Check(kindsMap, ownersMap)
	tracker.Check(kindsMap, ownersMap) // deduplicated
	if reportCount != 2 {
		t.Fatalf("expected 2 deduplicated reports, got %d", reportCount)
	}

	// ThingAs server holder.
	kGood := &RegisteredKindEntry{Name: "p.good", Interface: &v2, Served: []Bindable{{Version: 1, Fingerprint: "kf1", Implements: &v2}}}
	holder := ThingAs(ThingAsEnv[string]{
		AnswerOf: func(_ context.Context, _, thing, _ string) (*ThingAsAnswer, error) {
			if thing == "t-good" {
				return &ThingAsAnswer{Kind: "p.good", Ticks: []string{"read"}}, nil
			}
			return nil, nil
		},
		Kinds: func() map[string]things.TableItem[*RegisteredKindEntry] {
			return map[string]things.TableItem[*RegisteredKindEntry]{"p.good": {Plugin: "p", Value: kGood}}
		},
		Owners: func() map[string]things.TableItem[*InterfaceEntry] { return ownersMap },
		Open: func(_ context.Context, b Bindable, ws, thing string) (InterfaceRef[string], error) {
			return InterfaceRef[string]{Workspace: ws, Thing: thing, Kind: "p.good", Interface: v2, Target: "ok"}, nil
		},
	}, v2)
	ref, err := holder(context.Background(), &Principal{Kind: "person", Person: "u1"}, "w1", "t-good")
	if err != nil || ref.Target != "ok" {
		t.Fatalf("ThingAs = %+v, %v", ref, err)
	}
	if _, err := holder(context.Background(), &Principal{Kind: "person", Person: "u1"}, "w1", "t-none"); !IsCode(err, CodeForbidden) {
		t.Fatalf("expected forbidden for absent answer, got %v", err)
	}

	// ThingPlace.
	if PlacedReady("w1").WorkspaceOrNowhere() != "w1" || PlacedDenied().WorkspaceOrNowhere() != NowhereWorkspace {
		t.Fatalf("PlacedAnswer unexpected")
	}

	// HeldMake.
	if _, err := MakeThrough(context.Background(), WorkspaceMakeHandle{}, "k.doc", MakeFields[string]{Name: "A", Input: "x"}); !IsCode(err, CodeForbidden) {
		t.Fatalf("expected forbidden when MakeThing nil, got %v", err)
	}
	id, err := MakeThrough(context.Background(), WorkspaceMakeHandle{
		MakeThing: func(_ context.Context, kind, name string, input any) (string, error) {
			return kind + ":" + name + ":" + input.(string), nil
		},
	}, "k.doc", MakeFields[string]{Name: "A", Input: "x"})
	if err != nil || id != "k.doc:A:x" {
		t.Fatalf("MakeThrough = %q, %v", id, err)
	}

	// ThingIDFor deterministic derivation.
	id1 := ThingIDFor("pi-1", "k.doc", "singleton")
	id2 := ThingIDFor("pi-1", "k.doc", "singleton")
	id3 := ThingIDFor("pi-1", "k.doc", "other")
	if id1 != id2 || id1 == id3 || !strings.HasPrefix(id1, "thg_") {
		t.Fatalf("ThingIDFor unexpected: %q %q %q", id1, id2, id3)
	}
}
