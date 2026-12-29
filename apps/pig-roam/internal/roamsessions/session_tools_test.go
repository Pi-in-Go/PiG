package roamsessions

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/Pi-in-Go/PiG/durable"
)

type recordedWrite struct {
	Method string
	Args   any
}

type stubSessionRig struct {
	mu       sync.Mutex
	info     WorkspaceInfo
	wsTicks  map[string]bool
	agTicks  map[string]bool
	main     ConversationKey
	model    *ModelChoice
	location *Location
	rows     []ConversationChoiceRow
	machines []MachineRow
	written  []recordedWrite
	makeErr  error
}

func newStubSessionRig(main ConversationKey, wsTicks, agTicks []string) *stubSessionRig {
	r := &stubSessionRig{
		info: WorkspaceInfo{
			Workspace: "s-1",
			Present:   true,
			Name:      "Agent",
			Private:   false,
		},
		wsTicks: map[string]bool{},
		agTicks: map[string]bool{},
		main:    main,
		machines: []MachineRow{
			{Machine: "m-local", Name: "This device"},
			{Machine: "m-remote", Name: "slayer"},
		},
	}
	for _, t := range wsTicks {
		r.wsTicks[t] = true
	}
	for _, t := range agTicks {
		r.agTicks[t] = true
	}
	return r
}

func (r *stubSessionRig) record(method string, args any) {
	r.mu.Lock()
	r.written = append(r.written, recordedWrite{Method: method, Args: args})
	r.mu.Unlock()
}

func (r *stubSessionRig) Info() WorkspaceInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.info
}

func (r *stubSessionRig) HasTick(tick string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.wsTicks[tick]
}

func (r *stubSessionRig) SetName(_ context.Context, name string) error {
	r.record("setName", name)
	r.mu.Lock()
	r.info.Name = name
	r.mu.Unlock()
	return nil
}

func (r *stubSessionRig) SetOpensWith(_ context.Context, ow *OpensWithInfo) error {
	r.record("setOpensWith", ow)
	r.mu.Lock()
	r.info.OpensWith = ow
	r.mu.Unlock()
	return nil
}

func (r *stubSessionRig) SetPrivate(_ context.Context, priv bool) error {
	r.record("setPrivate", priv)
	r.mu.Lock()
	r.info.Private = priv
	r.mu.Unlock()
	return nil
}

func (r *stubSessionRig) MakeSession(_ context.Context, args MakeSessionArgs) (SessionID, error) {
	r.record("makeSession", args)
	if r.makeErr != nil {
		return "", r.makeErr
	}
	return SessionID("s-made"), nil
}

type stubAgentHandle struct{ r *stubSessionRig }

func (a stubAgentHandle) HasTick(tick string) bool {
	a.r.mu.Lock()
	defer a.r.mu.Unlock()
	return a.r.agTicks[tick]
}

func (a stubAgentHandle) Main() (ConversationKey, bool) {
	a.r.mu.Lock()
	defer a.r.mu.Unlock()
	return a.r.main, a.r.main != ""
}

func (a stubAgentHandle) Model() *ModelChoice {
	a.r.mu.Lock()
	defer a.r.mu.Unlock()
	return a.r.model
}

func (a stubAgentHandle) Location() *Location {
	a.r.mu.Lock()
	defer a.r.mu.Unlock()
	return a.r.location
}

func (a stubAgentHandle) SettingsRows(_ context.Context) ([]ConversationChoiceRow, error) {
	a.r.mu.Lock()
	defer a.r.mu.Unlock()
	out := make([]ConversationChoiceRow, len(a.r.rows))
	copy(out, a.r.rows)
	return out, nil
}

type modelWrite struct {
	Conversation *ConversationKey
	Model        *ModelChoice
}

type locationWrite struct {
	Conversation *ConversationKey
	Location     *Location
}

func (a stubAgentHandle) SetModel(_ context.Context, conversation *ConversationKey, model *ModelChoice) error {
	var c *ConversationKey
	if conversation != nil {
		v := *conversation
		c = &v
	}
	var m *ModelChoice
	if model != nil {
		v := *model
		m = &v
	}
	a.r.record("setModel", modelWrite{Conversation: c, Model: m})
	a.r.mu.Lock()
	if c == nil {
		a.r.model = m
	} else {
		found := false
		for i := range a.r.rows {
			if a.r.rows[i].Conversation == *c {
				a.r.rows[i].Model = m
				found = true
				break
			}
		}
		if !found {
			a.r.rows = append(a.r.rows, ConversationChoiceRow{Conversation: *c, Model: m})
		}
	}
	a.r.mu.Unlock()
	return nil
}

func (a stubAgentHandle) MoveLocation(_ context.Context, conversation *ConversationKey, loc *Location) error {
	var c *ConversationKey
	if conversation != nil {
		v := *conversation
		c = &v
	}
	var l *Location
	if loc != nil {
		v := *loc
		l = &v
	}
	a.r.record("moveLocation", locationWrite{Conversation: c, Location: l})
	a.r.mu.Lock()
	if c == nil {
		a.r.location = l
	} else {
		found := false
		for i := range a.r.rows {
			if a.r.rows[i].Conversation == *c {
				a.r.rows[i].Location = l
				found = true
				break
			}
		}
		if !found {
			a.r.rows = append(a.r.rows, ConversationChoiceRow{Conversation: *c, Location: l})
		}
	}
	a.r.mu.Unlock()
	return nil
}

func (r *stubSessionRig) Machines(_ context.Context, _ WorkspaceID) ([]MachineRow, error) {
	return r.machines, nil
}

func (r *stubSessionRig) toolSet() *SessionToolSet {
	return &SessionToolSet{
		Here:     r,
		Agent:    stubAgentHandle{r: r},
		Machines: r,
		Settings: MainConversationFunc(func(_ context.Context) (ConversationKey, bool, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			return r.main, r.main != "", nil
		}),
	}
}

type stubToolCall struct {
	convID   durable.ConversationId
	topLevel bool
	running  RunningAgentState
}

func (c stubToolCall) ConversationID() durable.ConversationId     { return c.convID }
func (c stubToolCall) IsTopLevel(_ context.Context) (bool, error) { return c.topLevel, nil }
func (c stubToolCall) RunningAgent(_ context.Context) (RunningAgentState, error) {
	return c.running, nil
}

// Ports apps/p4/plugins/sessions/test/session-tools.test.ts.
func TestSessionTools(t *testing.T) {
	ctx := context.Background()
	running := RunningAgentState{
		Provider:      "p1",
		ModelID:       "m1",
		HasModel:      true,
		ThinkingLevel: "medium",
	}

	t.Run("make creates a session and validates required fields", func(t *testing.T) {
		rig := newStubSessionRig(MainConversation, []string{"rename"}, []string{"read", "configure"})
		ts := rig.toolSet()
		shared := false
		res, err := ts.Make(ctx, MakeSessionArgs{Workspace: "ws-proj", Name: "Login work", Shared: &shared})
		if err != nil || res.Session != "s-made" {
			t.Fatalf("Make = (%+v, %v)", res, err)
		}
		if _, err := ts.Make(ctx, MakeSessionArgs{Workspace: "", Name: "x"}); err == nil {
			t.Error("expected error for missing workspace")
		}
	})

	t.Run("renames session and sets opensWith; read returns them", func(t *testing.T) {
		rig := newStubSessionRig(MainConversation, []string{"rename"}, []string{"read", "configure"})
		ts := rig.toolSet()
		call := stubToolCall{convID: 1, topLevel: true, running: running}

		name := "Deploy fix"
		view := ViewID("pi.things.settings")
		edited, err := ts.Edit(ctx, call, EditSessionArgs{
			Name:         &name,
			HasOpensWith: true,
			OpensWith:    &view,
		})
		if err != nil {
			t.Fatalf("Edit: %v", err)
		}
		if edited.Name != name || edited.OpensWith == nil || *edited.OpensWith != view {
			t.Fatalf("edited = %+v", edited)
		}
		read, err := ts.Read(ctx, call)
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		if read.Name != name || read.OpensWith == nil || *read.OpensWith != view || !read.Shared {
			t.Fatalf("read = %+v", read)
		}
	})

	t.Run("writes main conversation's own choice and session's when thinking alone is given", func(t *testing.T) {
		rig := newStubSessionRig(MainConversation, []string{"rename"}, []string{"read", "configure"})
		ts := rig.toolSet()
		call := stubToolCall{convID: 1, topLevel: true, running: running}
		high := ThinkingLevel("high")

		edited, err := ts.Edit(ctx, call, EditSessionArgs{Thinking: &high})
		if err != nil {
			t.Fatalf("Edit: %v", err)
		}
		choice := ModelChoice{Provider: "p1", Model: "m1", Thinking: "high"}
		if edited.Model == nil || *edited.Model != choice {
			t.Fatalf("edited.Model = %+v, want %+v", edited.Model, choice)
		}
		root := MainConversation
		want := []recordedWrite{
			{Method: "setModel", Args: modelWrite{Conversation: nil, Model: &choice}},
			{Method: "setModel", Args: modelWrite{Conversation: &root, Model: &choice}},
		}
		if !reflect.DeepEqual(rig.written, want) {
			t.Fatalf("written = %+v, want %+v", rig.written, want)
		}
	})

	t.Run("subagent writes own choice only and is refused session-level fields", func(t *testing.T) {
		rig := newStubSessionRig(MainConversation, []string{"rename"}, []string{"read", "configure"})
		ts := rig.toolSet()
		subCall := stubToolCall{convID: 3, topLevel: false, running: running}
		high := ThinkingLevel("high")

		if _, err := ts.Edit(ctx, subCall, EditSessionArgs{Thinking: &high}); err != nil {
			t.Fatalf("subagent Edit(thinking): %v", err)
		}
		third := ConversationKey("3")
		choice := ModelChoice{Provider: "p1", Model: "m1", Thinking: "high"}
		want := []recordedWrite{
			{Method: "setModel", Args: modelWrite{Conversation: &third, Model: &choice}},
		}
		if !reflect.DeepEqual(rig.written, want) {
			t.Fatalf("written = %+v, want %+v", rig.written, want)
		}

		name := "x"
		_, err := ts.Edit(ctx, subCall, EditSessionArgs{Name: &name})
		if err == nil || !strings.Contains(err.Error(), "a subagent changes only its own model and location") {
			t.Fatalf("subagent Edit(name) err = %v", err)
		}
		if len(rig.written) != 1 {
			t.Fatalf("nothing more should be written, got %d", len(rig.written))
		}
	})

	t.Run("writes both session default and moved main conversation; top-level non-main renames without moving session default", func(t *testing.T) {
		third := ConversationKey("3")
		rig := newStubSessionRig(third, []string{"rename"}, []string{"read", "configure"})
		ts := rig.toolSet()
		call := stubToolCall{convID: 3, topLevel: true, running: running}
		high := ThinkingLevel("high")
		name := "Moved"

		if _, err := ts.Edit(ctx, call, EditSessionArgs{Thinking: &high, Name: &name}); err != nil {
			t.Fatalf("Edit: %v", err)
		}
		choice := ModelChoice{Provider: "p1", Model: "m1", Thinking: "high"}
		want := []recordedWrite{
			{Method: "setModel", Args: modelWrite{Conversation: nil, Model: &choice}},
			{Method: "setModel", Args: modelWrite{Conversation: &third, Model: &choice}},
			{Method: "setName", Args: "Moved"},
		}
		if !reflect.DeepEqual(rig.written, want) {
			t.Fatalf("written = %+v, want %+v", rig.written, want)
		}

		// Top-level branch (conv 3) while main is still "1": renames session, model is own only.
		rig2 := newStubSessionRig(MainConversation, []string{"rename"}, []string{"read", "configure"})
		ts2 := rig2.toolSet()
		branchName := "Branch"
		if _, err := ts2.Edit(ctx, call, EditSessionArgs{Thinking: &high, Name: &branchName}); err != nil {
			t.Fatalf("Edit branch: %v", err)
		}
		want2 := []recordedWrite{
			{Method: "setModel", Args: modelWrite{Conversation: &third, Model: &choice}},
			{Method: "setName", Args: "Branch"},
		}
		if !reflect.DeepEqual(rig2.written, want2) {
			t.Fatalf("written2 = %+v, want %+v", rig2.written, want2)
		}
	})

	t.Run("moves location for main agent, reports machine name in note, and refuses unknown machine", func(t *testing.T) {
		rig := newStubSessionRig(MainConversation, []string{"rename"}, []string{"read", "configure"})
		rig.location = &Location{Machine: "m-local", Folder: "/srv/start"}
		ts := rig.toolSet()
		call := stubToolCall{convID: 1, topLevel: true, running: running}

		moved, err := ts.Edit(ctx, call, EditSessionArgs{
			HasLocation: true,
			Location:    &PlaceInput{Folder: "/srv/moved"},
		})
		if err != nil {
			t.Fatalf("Edit(location): %v", err)
		}
		wantNote := "You'll work in /srv/moved on This device from your next run (after this answer)."
		if moved.Note != wantNote {
			t.Fatalf("note = %q, want %q", moved.Note, wantNote)
		}
		wantLoc := Location{Machine: "m-local", Folder: "/srv/moved"}
		if moved.Location == nil || *moved.Location != wantLoc {
			t.Fatalf("location = %+v, want %+v", moved.Location, wantLoc)
		}

		// Unknown machine refused before writing.
		beforeLen := len(rig.written)
		_, err = ts.Edit(ctx, call, EditSessionArgs{
			HasLocation: true,
			Location:    &PlaceInput{Folder: "/srv/x", Machine: "nowhere"},
		})
		if err == nil || !strings.Contains(err.Error(), `no machine here is named or has the id "nowhere"`) {
			t.Fatalf("err = %v", err)
		}
		if len(rig.written) != beforeLen {
			t.Fatalf("unknown machine should write nothing")
		}
	})

	t.Run("refuses empty edit, thinking without model, and missing ticks before any write", func(t *testing.T) {
		rig := newStubSessionRig(MainConversation, []string{"rename"}, []string{"read", "configure"})
		ts := rig.toolSet()
		call := stubToolCall{convID: 1, topLevel: true, running: running}

		if _, err := ts.Edit(ctx, call, EditSessionArgs{}); err == nil ||
			!strings.Contains(err.Error(), "edit takes at least one of name, model, thinking, location, shared, opensWith") {
			t.Fatalf("empty edit err = %v", err)
		}

		noModelCall := stubToolCall{convID: 1, topLevel: true, running: RunningAgentState{HasModel: false, ThinkingLevel: "off"}}
		high := ThinkingLevel("high")
		if _, err := ts.Edit(ctx, noModelCall, EditSessionArgs{Thinking: &high}); err == nil ||
			!strings.Contains(err.Error(), "this conversation has no model yet: give `model`") {
			t.Fatalf("no model err = %v", err)
		}

		// Missing Share tick refuses before writing Name!
		name := "Untouched"
		shared := false
		if _, err := ts.Edit(ctx, call, EditSessionArgs{Name: &name, Shared: &shared}); err == nil ||
			!strings.Contains(err.Error(), "ask a person for Share (Admin)") {
			t.Fatalf("missing share err = %v", err)
		}
		// Missing Configure tick refuses before writing Name!
		delete(rig.agTicks, "configure")
		if _, err := ts.Edit(ctx, call, EditSessionArgs{Name: &name, Thinking: &high}); err == nil ||
			!strings.Contains(err.Error(), "ask a person for Configure") {
			t.Fatalf("missing configure err = %v", err)
		}
		if len(rig.written) != 0 {
			t.Fatalf("expected 0 writes on refused calls, got %+v", rig.written)
		}
	})

	t.Run("two concurrent edits each write the whole choice", func(t *testing.T) {
		rig := newStubSessionRig(MainConversation, []string{"rename"}, []string{"read", "configure"})
		ts := rig.toolSet()
		call := stubToolCall{convID: 1, topLevel: true, running: running}
		high := ThinkingLevel("high")
		other := ModelChoice{Provider: "p2", Model: "m2", Thinking: "low"}

		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := ts.Edit(ctx, call, EditSessionArgs{Thinking: &high}); err != nil {
				t.Errorf("concurrent edit 1: %v", err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := ts.Edit(ctx, call, EditSessionArgs{HasModel: true, Model: &other}); err != nil {
				t.Errorf("concurrent edit 2: %v", err)
			}
		}()
		wg.Wait()

		want1 := ModelChoice{Provider: "p1", Model: "m1", Thinking: "high"}
		c1, c2 := 0, 0
		for _, w := range rig.written {
			if w.Method != "setModel" {
				continue
			}
			mw := w.Args.(modelWrite)
			if mw.Model != nil && *mw.Model == want1 {
				c1++
			}
			if mw.Model != nil && *mw.Model == other {
				c2++
			}
		}
		if c1 != 2 || c2 != 2 {
			t.Fatalf("expected 2 writes per choice (session + main), got c1=%d c2=%d", c1, c2)
		}
	})
}
