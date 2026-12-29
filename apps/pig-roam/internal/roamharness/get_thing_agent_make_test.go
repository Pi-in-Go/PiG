package roamharness

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

type stubCallCtx struct {
	principal base.P4Principal
	get       func(ctx context.Context, contract string, params map[string]any) (any, error)
}

func (s *stubCallCtx) Principal() base.P4Principal { return s.principal }
func (s *stubCallCtx) Get(ctx context.Context, contract string, params map[string]any) (any, error) {
	return s.get(ctx, contract, params)
}

type stubThingHandle struct {
	granted map[string]bool
	state   map[string]any
}

func (h *stubThingHandle) Granted() map[string]bool { return h.granted }
func (h *stubThingHandle) Call(_ context.Context, _ string, _ any) (any, error) {
	return nil, nil
}
func (h *stubThingHandle) StateValue(name string) any { return h.state[name] }

type stubThingPlace struct {
	ws base.WorkspaceId
}

func (p *stubThingPlace) Workspace() base.WorkspaceId { return p.ws }

type stubWorkspaceRef struct {
	state         *fakeNativeWatchable[*host.RefState]
	info          WorkspaceInfo
	hasMakes      bool
	makes         []base.KindName
	granted       map[string]bool
	makeThing     func(ctx context.Context, kind base.KindName, name string, input any) (base.ThingId, error)
	makeWorkspace func(ctx context.Context, kind base.KindName, name string, input any) (base.WorkspaceId, error)
	removeThing   func(ctx context.Context, thing base.ThingId) error
	removeWS      func(ctx context.Context, ws base.WorkspaceId) error
	setName       func(ctx context.Context, name string) error
	renameThing   func(ctx context.Context, thing base.ThingId, name string) error
}

func (w *stubWorkspaceRef) State() chord.NativeWatchable[*host.RefState] {
	if w.state == nil {
		return newFakeWatchable(&host.RefState{Kind: host.RefStateLive})
	}
	return w.state
}
func (w *stubWorkspaceRef) Info() WorkspaceInfo    { return w.info }
func (w *stubWorkspaceRef) HasMakes() bool         { return w.hasMakes }
func (w *stubWorkspaceRef) Makes() []base.KindName { return w.makes }
func (w *stubWorkspaceRef) Granted() map[string]bool {
	return w.granted
}
func (w *stubWorkspaceRef) MakeThing(ctx context.Context, kind base.KindName, name string, input any) (base.ThingId, error) {
	return w.makeThing(ctx, kind, name, input)
}
func (w *stubWorkspaceRef) MakeWorkspace(ctx context.Context, kind base.KindName, name string, input any) (base.WorkspaceId, error) {
	return w.makeWorkspace(ctx, kind, name, input)
}
func (w *stubWorkspaceRef) RemoveThing(ctx context.Context, thing base.ThingId) error {
	return w.removeThing(ctx, thing)
}
func (w *stubWorkspaceRef) RemoveWorkspace(ctx context.Context, ws base.WorkspaceId) error {
	return w.removeWS(ctx, ws)
}
func (w *stubWorkspaceRef) SetName(ctx context.Context, name string) error {
	return w.setName(ctx, name)
}
func (w *stubWorkspaceRef) RenameThing(ctx context.Context, thing base.ThingId, name string) error {
	return w.renameThing(ctx, thing, name)
}

type stubThingsList struct {
	rows []ThingListRow
}

func (l *stubThingsList) ReadRows(_ context.Context) ([]ThingListRow, error) { return l.rows, nil }

type stubKindsView struct {
	kinds      map[base.KindName]KindViewInfo
	wsKinds    map[base.KindName]WorkspaceKindViewInfo
	interfaces map[base.KindName]bool
}

func (k *stubKindsView) Kinds() map[base.KindName]KindViewInfo { return k.kinds }
func (k *stubKindsView) WorkspaceKinds() map[base.KindName]WorkspaceKindViewInfo {
	return k.wsKinds
}
func (k *stubKindsView) Interfaces() map[base.KindName]bool { return k.interfaces }

func notGivenError() error {
	return data.Forbidden("things: nothing given here", delta.JsonObjectOf("message", thingsMessage(string(things.MsgNotGiven))))
}

// Ports apps/p4/plugins/harness/test/get-thing.test.ts.
func TestGetThing(t *testing.T) {
	ctx := context.Background()
	boardKind := KindRef{Name: "test.board", ContractName: "test.board"}
	loginKind := KindRef{Name: "test.login", ContractName: "test.login"}

	// 1 get in session or from above; 3 gets for sibling via ThingPlace.
	var gets []string
	siblingHandle := &stubThingHandle{granted: map[string]bool{"read": true, "write": true}}
	aboveHandle := &stubThingHandle{granted: map[string]bool{"read": true, "write": true}}

	s1Call := &stubCallCtx{
		principal: base.P4Principal{Kind: "worker", Session: "s1"},
		get: func(_ context.Context, contract string, params map[string]any) (any, error) {
			ws, _ := params["workspace"].(string)
			if ws == "" {
				ws = "-"
			}
			gets = append(gets, contract+"@"+ws)
			if contract == "test.board" && ws == "s1" {
				return aboveHandle, nil
			}
			return nil, notGivenError()
		},
	}
	got, err := GetThing(ctx, boardKind, "b-above", s1Call)
	if err != nil || got != aboveHandle {
		t.Fatalf("GetThing(above) = (%v, %v)", got, err)
	}
	if len(gets) != 1 || gets[0] != "test.board@s1" {
		t.Fatalf("gets = %v, want [test.board@s1]", gets)
	}

	// Sibling opened via ThingPlace (3 gets).
	gets = nil
	s2Call := &stubCallCtx{
		principal: base.P4Principal{Kind: "worker", Session: "s2"},
		get: func(_ context.Context, contract string, params map[string]any) (any, error) {
			ws, _ := params["workspace"].(string)
			if ws == "" {
				ws = "-"
			}
			gets = append(gets, contract+"@"+ws)
			if contract == ContractThingPlace {
				return &stubThingPlace{ws: "s1"}, nil
			}
			if contract == "test.board" && ws == "s1" {
				return siblingHandle, nil
			}
			return nil, notGivenError()
		},
	}
	gotSib, err := GetThing(ctx, boardKind, "b-here", s2Call)
	if err != nil || gotSib != siblingHandle {
		t.Fatalf("GetThing(sibling) = (%v, %v)", gotSib, err)
	}
	wantSibGets := []string{"test.board@s2", ContractThingPlace + "@-", "test.board@s1"}
	if strings.Join(gets, ",") != strings.Join(wantSibGets, ",") {
		t.Fatalf("sibling gets = %v, want %v", gets, wantSibGets)
	}

	// Uniform refusal across gone, other kind, no role, hidden, None row; leaks no workspace.
	refusalCall := &stubCallCtx{
		principal: base.P4Principal{Kind: "worker", Session: "s1"},
		get: func(_ context.Context, _ string, _ map[string]any) (any, error) {
			return nil, notGivenError()
		},
	}
	_, errBoard := GetThing(ctx, boardKind, "b-gone", refusalCall)
	_, errLogin := GetThing(ctx, loginKind, "b-gone", refusalCall)
	if errBoard == nil || errLogin == nil {
		t.Fatal("expected notReachable errors")
	}
	normalized := strings.ReplaceAll(errLogin.Error(), "test__login", "test__board")
	if normalized != errBoard.Error() {
		t.Fatalf("refusals should be identical except kind: %q vs %q", errBoard.Error(), errLogin.Error())
	}
	if !strings.Contains(errBoard.Error(), "b-gone is no test__board you can reach: it is gone, of another kind, or you have no role") {
		t.Fatalf("unexpected refusal: %q", errBoard.Error())
	}

	// Non-notGiven failures (catchingUp, unavailable, not_ready, aborted) throw at each step without further get.
	failures := []error{
		data.Forbidden("things: the kind's grants are being read again", delta.JsonObjectOf("message", thingsMessage(string(things.MsgCatchingUp)))),
		data.NewChordError(data.ChordErrorInit{Code: data.CodeUnavailable, Reason: data.ReasonStorageFailed, Message: "broken"}, nil),
		data.NewChordError(data.ChordErrorInit{Code: data.CodeNotReady, Message: "deadline"}, nil),
		data.NewChordError(data.ChordErrorInit{Code: data.CodeAborted, Message: "cancelled"}, nil),
	}
	for _, failure := range failures {
		for step := 1; step <= 3; step++ {
			stepGets := 0
			c := &stubCallCtx{
				principal: base.P4Principal{Kind: "worker", Session: "s1"},
				get: func(_ context.Context, _ string, _ map[string]any) (any, error) {
					stepGets++
					if stepGets == step {
						return nil, failure
					}
					if stepGets == 1 {
						return nil, notGivenError()
					}
					return &stubThingPlace{ws: "w"}, nil
				},
			}
			_, err := GetThing(ctx, boardKind, "b1", c)
			if !errors.Is(err, failure) {
				t.Fatalf("step %d failure %v: got %v", step, failure, err)
			}
			if stepGets != step {
				t.Fatalf("step %d made %d gets, want %d", step, stepGets, step)
			}
		}
	}

	// GetThingWith verifies tick and formats read-but-not-tick / not-tick refusals.
	if _, err := GetThingWith(ctx, boardKind, "b-above", "write", s1Call); err != nil {
		t.Fatalf("GetThingWith(write) = %v", err)
	}
	if _, err := GetThingWith(ctx, boardKind, "b-above", "draw", s1Call); err == nil ||
		!strings.Contains(err.Error(), "you may read b-above but not draw it (ask a person for a role there)") {
		t.Fatalf("GetThingWith(draw) = %v", err)
	}

	// Non-worker principal is refused.
	personCall := &stubCallCtx{principal: base.P4Principal{Kind: "person", Person: "p1"}}
	if _, err := GetThing(ctx, boardKind, "b1", personCall); err == nil || !strings.Contains(err.Error(), "a session worker's call scope only") {
		t.Fatalf("non-worker GetThing = %v", err)
	}
}

// Ports apps/p4/plugins/harness/test/agent-make.test.ts.
func TestAgentMakeAndInEffectAt(t *testing.T) {
	ctx := context.Background()
	kindsView := &stubKindsView{
		kinds: map[base.KindName]KindViewInfo{
			"test.board":    {Name: "test.board", Makers: things.MakersAnyone, Make: &MakeRule{For: "anyone", AtLeastAgents: "editor"}},
			"test.defaults": {Name: "test.defaults", Makers: things.MakersAnyone, Make: &MakeRule{For: "anyone", AtLeastAgents: "admin"}, Override: true},
			"test.login":    {Name: "test.login", Makers: things.MakersPeople, Make: &MakeRule{For: "people"}},
			"test.tools":    {Name: "test.tools", Makers: things.MakersPlugin, Make: nil},
		},
		wsKinds: map[base.KindName]WorkspaceKindViewInfo{
			"test.area":    {Name: "test.area", Makers: things.MakersAnyone, Make: &MakeRule{For: "anyone", AtLeastAgents: "editor"}},
			"test.session": {Name: "test.session", Makers: things.MakersPeople, Leaf: true},
		},
	}

	hereWS := &stubWorkspaceRef{
		info:     WorkspaceInfo{Present: true, Workspace: "s1", Kind: "test.area", Name: "S1"},
		hasMakes: true,
		makes:    []base.KindName{"test.board"},
		makeThing: func(_ context.Context, kind base.KindName, name string, _ any) (base.ThingId, error) {
			return base.ThingId("t-" + string(kind) + "-" + name), nil
		},
	}
	projectWS := &stubWorkspaceRef{
		info:     WorkspaceInfo{Present: true, Workspace: "project", Kind: "test.area", Name: "Project"},
		hasMakes: true,
		makes:    []base.KindName{"test.board", "test.area"},
		makeThing: func(_ context.Context, kind base.KindName, name string, _ any) (base.ThingId, error) {
			return base.ThingId("t-proj-" + name), nil
		},
		makeWorkspace: func(_ context.Context, kind base.KindName, name string, _ any) (base.WorkspaceId, error) {
			return base.WorkspaceId("ws-" + name), nil
		},
	}
	viewedWS := &stubWorkspaceRef{
		info:     WorkspaceInfo{Present: true, Workspace: "viewed", Kind: "test.area", Name: "Viewed"},
		hasMakes: true,
		makes:    nil,
	}
	inertWS := &stubWorkspaceRef{
		info:     WorkspaceInfo{Present: false, Workspace: "inert", Kind: "test.area", Name: "Inert"},
		hasMakes: false,
	}
	goneKindWS := &stubWorkspaceRef{
		info:     WorkspaceInfo{Present: true, Workspace: "gone", Kind: "test.uninstalled", Name: "Gone"},
		hasMakes: true,
		makes:    nil,
	}

	call := &stubCallCtx{
		principal: base.P4Principal{Kind: "worker", Session: "s1"},
		get: func(_ context.Context, contract string, params map[string]any) (any, error) {
			if contract == ContractKinds {
				return kindsView, nil
			}
			if contract == WorkspaceKindName {
				switch base.WorkspaceId(fmt.Sprint(params["workspace"])) {
				case "project":
					return projectWS, nil
				case "viewed":
					return viewedWS, nil
				case "inert":
					return inertWS, nil
				case "gone":
					return goneKindWS, nil
				default:
					return nil, notGivenError()
				}
			}
			return nil, notGivenError()
		},
	}

	// Make in session and at project.
	mine, err := MakeAsAgents(ctx, hereWS, "", "test.board", MakeFields{Name: "Mine", Input: map[string]any{}}, call)
	if err != nil || mine != "t-test.board-Mine" {
		t.Fatalf("MakeAsAgents(mine) = (%q, %v)", mine, err)
	}
	there, err := MakeAsAgents(ctx, hereWS, "project", "test.board", MakeFields{Name: "There", Input: map[string]any{}}, call)
	if err != nil || there != "t-proj-There" {
		t.Fatalf("MakeAsAgents(there) = (%q, %v)", there, err)
	}
	if !strings.Contains(MakerNote, "Admin of what you make") {
		t.Fatalf("unexpected MakerNote: %q", MakerNote)
	}

	// Make workspace below project.
	areaID, err := MakeWorkspaceAsAgents(ctx, hereWS, "project", "test.area", MakeFields{Name: "Area"}, call)
	if err != nil || areaID != "ws-Area" {
		t.Fatalf("MakeWorkspaceAsAgents = (%q, %v)", areaID, err)
	}

	// Uniform refusal for nowhere, unseen, inert.
	for _, ws := range []base.WorkspaceId{"nowhere", "unseen", "inert"} {
		_, err := MakeAsAgents(ctx, hereWS, ws, "test.board", MakeFields{Name: "x"}, call)
		want := fmt.Sprintf("%s is no place you have a role in (%s lists them)", ws, AgentTool(WorkspaceKindName, "workspaces"))
		if err == nil || err.Error() != want {
			t.Fatalf("MakeAsAgents(%s) err = %v, want %q", ws, err, want)
		}
	}

	// Kind-specific make refusals.
	_, errDef := MakeAsAgents(ctx, hereWS, "", "test.defaults", MakeFields{Name: "d"}, call)
	wantDef := fmt.Sprintf(
		"you may not make test__defaults in s1: making it needs Admin there (agents); if one lives there already, change that one (find it with %s; api(%q) lists its tools)",
		AgentTool(WorkspaceKindName, "things"), "test__defaults",
	)
	if errDef == nil || errDef.Error() != wantDef {
		t.Fatalf("defaults refusal = %v, want %q", errDef, wantDef)
	}

	_, errLogin := MakeAsAgents(ctx, hereWS, "", "test.login", MakeFields{Name: "l"}, call)
	if errLogin == nil || errLogin.Error() != "you may not make test__login in s1: people only: ask a person" {
		t.Fatalf("login refusal = %v", errLogin)
	}

	_, errTools := MakeAsAgents(ctx, hereWS, "", "test.tools", MakeFields{Name: "t"}, call)
	if errTools == nil || errTools.Error() != "you may not make test__tools in s1: only its plugin makes it" {
		t.Fatalf("tools refusal = %v", errTools)
	}

	_, errViewed := MakeWorkspaceAsAgents(ctx, hereWS, "viewed", "test.area", MakeFields{Name: "a"}, call)
	if errViewed == nil || errViewed.Error() != "you may not make test__area in viewed: making it needs Editor there (agents)" {
		t.Fatalf("viewed workspace refusal = %v", errViewed)
	}

	_, errGoneKind := MakeWorkspaceAsAgents(ctx, hereWS, "gone", "test.area", MakeFields{Name: "a"}, call)
	if errGoneKind == nil || errGoneKind.Error() != "you may not make test__area in gone: gone's kind test__uninstalled is not installed: it holds no workspaces" {
		t.Fatalf("uninstalled workspace kind refusal = %v", errGoneKind)
	}

	// InEffectAt: skips hidden, picks last non-hidden, nil when quiet, NoPlace before reading list.
	defRef := KindRef{Name: "test.defaults", ContractName: "test.defaults"}
	inEffectCall := &stubCallCtx{
		principal: base.P4Principal{Kind: "worker", Session: "s1"},
		get: func(_ context.Context, contract string, params map[string]any) (any, error) {
			if contract == WorkspaceKindName {
				ws := base.WorkspaceId(fmt.Sprint(params["workspace"]))
				if ws == "quiet" {
					return &stubWorkspaceRef{info: WorkspaceInfo{Present: true, Workspace: "quiet"}, hasMakes: true}, nil
				}
				return nil, notGivenError()
			}
			if contract == ContractThingsList {
				ws := fmt.Sprint(params["workspace"])
				if ws == "quiet" {
					return &stubThingsList{rows: []ThingListRow{{Thing: "d1", Hidden: true}}}, nil
				}
				return &stubThingsList{rows: []ThingListRow{
					{Thing: "d-pi", Name: "Pi's", Hidden: false},
					{Thing: "d-p", Name: "P's", Hidden: true},
				}}, nil
			}
			if contract == "test.defaults" {
				return &stubThingHandle{state: map[string]any{"name": params["thing"]}}, nil
			}
			return nil, notGivenError()
		},
	}
	gotEff, err := InEffectAt(ctx, hereWS, "", defRef, inEffectCall)
	if err != nil || gotEff == nil || gotEff.StateValue("name") != "d-pi" {
		t.Fatalf("InEffectAt(s1) = (%v, %v)", gotEff, err)
	}
	gotQuiet, err := InEffectAt(ctx, hereWS, "quiet", defRef, inEffectCall)
	if err != nil || gotQuiet != nil {
		t.Fatalf("InEffectAt(quiet) = (%v, %v), want (nil, nil)", gotQuiet, err)
	}
	if _, err := InEffectAt(ctx, hereWS, "nowhere", defRef, inEffectCall); err == nil || !strings.Contains(err.Error(), "nowhere is no place you have a role in") {
		t.Fatalf("InEffectAt(nowhere) = %v", err)
	}
}
