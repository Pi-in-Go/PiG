package roamharness

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transcript"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

type fakeOpenSide struct {
	opened []struct {
		thing base.ThingId
		opts  OpenOptions
	}
}

func (f *fakeOpenSide) Open(thing base.ThingId, opts OpenOptions) {
	f.opened = append(f.opened, struct {
		thing base.ThingId
		opts  OpenOptions
	}{thing: thing, opts: opts})
}

// Ports apps/p4/plugins/harness/test/open-shown.test.ts.
func TestOpenForAsker(t *testing.T) {
	const anna = base.PersonId("p-anna")
	const bob = base.PersonId("p-bob")
	const plan = base.ThingId("t-plan")

	baseCall := func() transcript.ArrivedCall {
		return transcript.ArrivedCall{
			Name:    OpenToolName,
			Session: "s1",
			Args:    map[string]any{"thing": string(plan)},
			Details: OpenDetails{
				Thing:     plan,
				Workspace: "w1",
				To:        OpenRecipient{Person: anna, Name: "Anna"},
			},
		}
	}

	side := &fakeOpenSide{}
	OpenForAsker(baseCall(), anna, side)
	if len(side.opened) != 1 || side.opened[0].thing != plan || side.opened[0].opts.Focus {
		t.Fatalf("OpenForAsker(anna) = %+v", side.opened)
	}

	side2 := &fakeOpenSide{}
	OpenForAsker(baseCall(), bob, side2)
	OpenForAsker(baseCall(), "", side2)
	OpenForAsker(baseCall(), anna, nil)
	if len(side2.opened) != 0 {
		t.Fatalf("expected nothing opened for non-asker/agent/nil side, got %+v", side2.opened)
	}

	// Without details, falls back to args + turn author.
	side3 := &fakeOpenSide{}
	turn := &transcript.InputAuthor{Kind: transcript.AuthorPerson, Person: string(anna), Name: "Anna"}
	noDet := baseCall()
	noDet.Details = nil
	noDet.Turn = turn
	OpenForAsker(noDet, bob, side3)
	noDetNoTurn := baseCall()
	noDetNoTurn.Details = nil
	OpenForAsker(noDetNoTurn, anna, side3)
	OpenForAsker(noDet, anna, side3)
	if len(side3.opened) != 1 || side3.opened[0].thing != plan {
		t.Fatalf("fallback OpenForAsker = %+v", side3.opened)
	}
}

// Ports apps/p4/plugins/harness/test/remove-card.test.ts and rename-card.test.ts.
func TestRemoveAndRenameCards(t *testing.T) {
	rc := RemoveCard()
	verbKey := func(args transcript.CardArgs) string {
		lbl := rc.Describe(transcript.CardCall{Name: RemoveToolName, Args: args, Status: transcript.CallStatusDone, Session: "s1"})
		return lbl.Verb.Key
	}
	got := []string{
		verbKey(transcript.CardArgs{Kind: transcript.CardArgsObject, Value: map[string]any{"thing": "t1"}}),
		verbKey(transcript.CardArgs{Kind: transcript.CardArgsObject, Value: map[string]any{"workspace": "w1"}}),
		verbKey(transcript.CardArgs{Kind: transcript.CardArgsCut, Text: `{"thing":"t1","workspace":"w1"}`}),
		verbKey(transcript.CardArgs{Kind: transcript.CardArgsCut, Text: `{"workspace":"w1"}`}),
		verbKey(transcript.CardArgs{Kind: transcript.CardArgsCut, Text: `{"thing":"t-a-very-long-id...`}),
	}
	want := []string{"cardRemovedThing", "cardRemovedPlace", "cardRemovedThing", "cardRemovedPlace", "cardRemovedThing"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("RemoveCard[%d] = %q, want %q (all=%v)", i, got[i], want[i], got)
		}
	}

	rnc := RenameCard()
	objFor := func(args transcript.CardArgs) string {
		return rnc.Describe(transcript.CardCall{Name: RenameToolName, Args: args, Status: transcript.CallStatusDone, Session: "s1"}).Object
	}
	if o := objFor(transcript.CardArgs{Kind: transcript.CardArgsObject, Value: map[string]any{"name": "Release plan"}}); o != "“Release plan”" {
		t.Fatalf("RenameCard object = %q", o)
	}
	if o := objFor(transcript.CardArgs{Kind: transcript.CardArgsCut, Text: `{"name":"Release plan","thing":"t1"}`}); o != "“Release plan”" {
		t.Fatalf("RenameCard cut = %q", o)
	}
	if o := objFor(transcript.CardArgs{Kind: transcript.CardArgsCut, Text: `{"name":"Release pl...`}); o != "" {
		t.Fatalf("RenameCard truncated = %q, want empty", o)
	}
}

type fakeToolExecAPI struct {
	durable.ToolExecutionApi
	convID  durable.ConversationId
	conv    *durable.ConversationRecord
	live    durableharness.LiveState
	entry   *durable.EntryRecord
	details []any
}

func (f *fakeToolExecAPI) ConversationId() durable.ConversationId { return f.convID }

func (f *fakeToolExecAPI) SnapshotErased(_ context.Context, _ durable.AnyDocToken, _ ...any) (durable.JsonObject, error) {
	raw, err := json.Marshal(f.live)
	if err != nil {
		return nil, err
	}
	v, err := delta.DecodeJson(raw)
	if err != nil {
		return nil, err
	}
	obj, _ := v.(*delta.JsonObject)
	return obj, nil
}

func (f *fakeToolExecAPI) Commit(_ context.Context, change func(tx durable.Tx) (any, error), _ ...durable.CommitOptions) (any, error) {
	return change(&fakeDurableTx{entry: f.entry, conv: f.conv})
}

func (f *fakeToolExecAPI) Details(_ context.Context, value durable.JsonValue) error {
	f.details = append(f.details, value)
	return nil
}

type fakeDurableTx struct {
	durable.Tx
	entry *durable.EntryRecord
	conv  *durable.ConversationRecord
}

func (tx *fakeDurableTx) Entry(_ durable.EntryId) (*durable.EntryRecord, error) {
	return tx.entry, nil
}

func (tx *fakeDurableTx) Conversation(_ durable.ConversationId) (*durable.ConversationRecord, error) {
	return tx.conv, nil
}

type stubLocateRef struct {
	ans LocateAnswer
}

func (l *stubLocateRef) Located() LocateAnswer { return l.ans }

type fnChordScope struct {
	call CallCtx
}

func (s fnChordScope) Run(ctx context.Context, fn func(context.Context, CallCtx) (any, error)) (any, error) {
	return fn(ctx, s.call)
}

// Ports apps/p4/plugins/harness/test/open-tool.test.ts, remove-tool.test.ts, rename-tool.test.ts.
func TestOpenRemoveRenameTools(t *testing.T) {
	ctx := context.Background()
	const session = base.WorkspaceId("s1")
	const pi = base.WorkspaceId("pi")

	// OpenTool: writes details before answering, handles ThingPlace, refuses non-person turn & unreachable.
	firstID := durable.EntryId(7)
	personEntry := &durable.EntryRecord{
		Id:   firstID,
		Kind: harness.INPUT_ENTRY,
		Data: map[string]any{"author": map[string]any{"kind": "person", "person": "p-owner", "name": "Ann"}},
	}
	openCall := &stubCallCtx{
		principal: base.P4Principal{Kind: "worker", Session: base.SessionId(session)},
		get: func(_ context.Context, contract string, params map[string]any) (any, error) {
			if contract == ContractLocate {
				ws := base.WorkspaceId(params["workspace"].(string))
				th := base.ThingId(params["thing"].(string))
				if ws == session && th == "t-here" {
					return &stubLocateRef{ans: LocateAnswer{Kind: "ready", Placement: "here", Row: LocateRow{LetIn: true}}}, nil
				}
				if ws == "shared" && th == "t-shared" {
					return &stubLocateRef{ans: LocateAnswer{Kind: "ready", Placement: "here", Row: LocateRow{LetIn: true}}}, nil
				}
				return &stubLocateRef{ans: LocateAnswer{Kind: "denied"}}, nil
			}
			if contract == ContractThingPlace {
				if params["thing"] == "t-shared" {
					return &stubThingPlace{ws: "shared"}, nil
				}
				return nil, notGivenError()
			}
			return nil, notGivenError()
		},
	}

	openTool := OpenTool(session, fnChordScope{call: openCall})
	api := &fakeToolExecAPI{
		convID: 1,
		live:   durableharness.LiveState{Run: &durableharness.LiveRun{First: &firstID}},
		entry:  personEntry,
	}
	res, err := openTool.Execute(ctx, map[string]any{"thing": "t-here"}, api)
	if err != nil {
		t.Fatal(err)
	}
	wantDet := OpenDetails{Thing: "t-here", Workspace: session, To: OpenRecipient{Person: "p-owner", Name: "Ann"}}
	if res.StructuredOutput != (OpenResult{Opened: true, For: "Ann"}) || len(api.details) != 1 || api.details[0] != wantDet {
		t.Fatalf("OpenTool(here) = (%+v, details=%+v)", res, api.details)
	}

	// Thing at shared place opened via ThingPlace.
	resShared, err := openTool.Execute(ctx, map[string]any{"thing": "t-shared"}, api)
	if err != nil {
		t.Fatal(err)
	}
	if resShared.Details.(OpenDetails).Workspace != "shared" {
		t.Fatalf("OpenTool(shared) workspace = %q, want shared", resShared.Details.(OpenDetails).Workspace)
	}

	// Refuses unreachable and gone alike.
	_, errHidden := openTool.Execute(ctx, map[string]any{"thing": "t-hidden"}, api)
	_, errGone := openTool.Execute(ctx, map[string]any{"thing": "t_nothing"}, api)
	if errHidden == nil || errGone == nil || strings.ReplaceAll(errHidden.Error(), "t-hidden", "t_nothing") != errGone.Error() {
		t.Fatalf("OpenTool unreachable vs gone mismatch: %v vs %v", errHidden, errGone)
	}

	// Refuses non-person turn.
	agentAPI := &fakeToolExecAPI{
		convID: 1,
		live:   durableharness.LiveState{Run: &durableharness.LiveRun{First: &firstID}},
		entry: &durable.EntryRecord{
			Id:   firstID,
			Kind: harness.INPUT_ENTRY,
			Data: map[string]any{"author": map[string]any{"kind": "agent", "session": "s-other", "name": "Other"}},
		},
	}
	if _, err := openTool.Execute(ctx, map[string]any{"thing": "t-here"}, agentAPI); err == nil ||
		!strings.Contains(err.Error(), "nobody to show it to: this turn was not started by a person's message") {
		t.Fatalf("OpenTool non-person err = %v", err)
	}

	// RemoveTool and RenameTool tests.
	var removedThings, removedWorkspaces, renamedWorkspaces, renamedThings []string
	wsMap := map[base.WorkspaceId]*stubWorkspaceRef{
		session: {
			info:     WorkspaceInfo{Present: true, Workspace: session},
			hasMakes: true,
			granted:  map[string]bool{"move": true, "rename": true},
			removeThing: func(_ context.Context, th base.ThingId) error {
				removedThings = append(removedThings, string(th))
				return nil
			},
			setName: func(_ context.Context, name string) error {
				renamedWorkspaces = append(renamedWorkspaces, string(session)+":"+name)
				return nil
			},
			renameThing: func(_ context.Context, th base.ThingId, name string) error {
				renamedThings = append(renamedThings, string(th)+":"+name)
				return nil
			},
		},
		"team": {
			info:     WorkspaceInfo{Present: true, Workspace: "team"},
			hasMakes: true,
			granted:  map[string]bool{"move": true, "rename": true},
			removeWS: func(_ context.Context, ws base.WorkspaceId) error {
				removedWorkspaces = append(removedWorkspaces, string(ws))
				return nil
			},
			setName: func(_ context.Context, name string) error {
				renamedWorkspaces = append(renamedWorkspaces, "team:"+name)
				return nil
			},
		},
		"viewed": {
			info:     WorkspaceInfo{Present: true, Workspace: "viewed"},
			hasMakes: true,
			granted:  map[string]bool{"read": true},
		},
	}
	rrCall := &stubCallCtx{
		principal: base.P4Principal{Kind: "worker", Session: base.SessionId(session)},
		get: func(_ context.Context, contract string, params map[string]any) (any, error) {
			if contract == WorkspaceKindName {
				if ref, ok := wsMap[base.WorkspaceId(params["workspace"].(string))]; ok {
					return ref, nil
				}
				return nil, notGivenError()
			}
			if contract == ContractLocate {
				ws := base.WorkspaceId(params["workspace"].(string))
				th, _ := params["thing"].(string)
				if th == "" {
					switch ws {
					case session:
						return &stubLocateRef{ans: LocateAnswer{
							Kind: "ready", Placement: "workspace",
							Path: []LocatePathRow{{Workspace: pi}, {Workspace: session}},
							Row:  LocateRow{Name: "Agent", Present: true},
						}}, nil
					case "scratch":
						return &stubLocateRef{ans: LocateAnswer{
							Kind: "ready", Placement: "workspace",
							Path: []LocatePathRow{{Workspace: pi}, {Workspace: "team"}, {Workspace: "scratch"}},
							Row:  LocateRow{Name: "Scratch", Present: true},
						}}, nil
					default:
						return &stubLocateRef{ans: LocateAnswer{Kind: "denied"}}, nil
					}
				}
				if ws == session && th == "plan" {
					return &stubLocateRef{ans: LocateAnswer{
						Kind: "ready", Placement: "here",
						Row: LocateRow{Name: "Plan", LetIn: true},
					}}, nil
				}
				if ws == "viewed" && th == "there" {
					return &stubLocateRef{ans: LocateAnswer{
						Kind: "ready", Placement: "here",
						Row: LocateRow{Name: "There", LetIn: true},
					}}, nil
				}
				return &stubLocateRef{ans: LocateAnswer{Kind: "denied"}}, nil
			}
			return nil, notGivenError()
		},
	}

	rmTool := RemoveTool(session, fnChordScope{call: rrCall})
	rmAPI := &fakeToolExecAPI{}
	rmRes, err := rmTool.Execute(ctx, map[string]any{"thing": "plan"}, rmAPI)
	if err != nil || rmRes.StructuredOutput != (RemovedResult{Removed: true}) || len(rmAPI.details) != 1 {
		t.Fatalf("RemoveTool(thing) = (%+v, %v, %+v)", rmRes, err, rmAPI.details)
	}
	if rmAPI.details[0] != (RemovedDetails{Name: "Plan", Removed: "thing"}) || len(removedThings) != 1 || removedThings[0] != "plan" {
		t.Fatalf("RemoveTool(thing) details/calls mismatch: %+v / %v", rmAPI.details, removedThings)
	}
	if _, err := rmTool.Execute(ctx, map[string]any{"workspace": "scratch"}, rmAPI); err != nil || len(removedWorkspaces) != 1 || removedWorkspaces[0] != "scratch" {
		t.Fatalf("RemoveTool(workspace) = (%v, %v)", err, removedWorkspaces)
	}
	if _, err := rmTool.Execute(ctx, map[string]any{"workspace": string(session)}, rmAPI); err == nil || !strings.Contains(err.Error(), "own session or a place above it") {
		t.Fatalf("RemoveTool(own session) = %v", err)
	}
	if _, err := rmTool.Execute(ctx, map[string]any{"workspace": string(pi)}, rmAPI); err == nil || !strings.Contains(err.Error(), "own session or a place above it") {
		t.Fatalf("RemoveTool(pi) = %v", err)
	}
	if _, err := rmTool.Execute(ctx, map[string]any{"thing": "there", "workspace": "viewed"}, rmAPI); err == nil || !strings.Contains(err.Error(), "gives no Move") {
		t.Fatalf("RemoveTool(no Move) = %v", err)
	}
	if _, err := rmTool.Execute(ctx, map[string]any{}, rmAPI); err == nil || !strings.Contains(err.Error(), "give `thing`") {
		t.Fatalf("RemoveTool(empty) = %v", err)
	}

	rnTool := RenameTool(session, fnChordScope{call: rrCall})
	if res, err := rnTool.Execute(ctx, map[string]any{"name": "Deploy fix"}, api); err != nil || res.StructuredOutput != (RenameResult{Name: "Deploy fix"}) {
		t.Fatalf("RenameTool(session) = (%+v, %v)", res, err)
	}
	if _, err := rnTool.Execute(ctx, map[string]any{"workspace": "team", "name": "Release team"}, api); err != nil {
		t.Fatalf("RenameTool(team) = %v", err)
	}
	if _, err := rnTool.Execute(ctx, map[string]any{"thing": "plan", "name": "Release plan"}, api); err != nil {
		t.Fatalf("RenameTool(thing) = %v", err)
	}
	if _, err := rnTool.Execute(ctx, map[string]any{"workspace": "viewed", "name": "x"}, api); err == nil || !strings.Contains(err.Error(), "gives no Rename") {
		t.Fatalf("RenameTool(no Rename) = %v", err)
	}
	if _, err := rnTool.Execute(ctx, map[string]any{"thing": "above", "name": "x"}, api); err == nil || !strings.Contains(err.Error(), "is no thing living in s1") {
		t.Fatalf("RenameTool(not living here) = %v", err)
	}
}
