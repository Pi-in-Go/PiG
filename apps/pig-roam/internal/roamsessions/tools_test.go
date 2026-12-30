package roamsessions

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
)

type stubDefaultsThing struct {
	mu    sync.Mutex
	ticks map[string]bool
	val   SessionDefaults
}

func (d *stubDefaultsThing) HasTick(tick string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.ticks[tick]
}

func (d *stubDefaultsThing) Defaults() SessionDefaults {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.val
}

func (d *stubDefaultsThing) SetFields(_ context.Context, patch DefaultsFieldsPatch) (SessionDefaults, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.val = MergeDefaults(d.val, patch)
	return d.val, nil
}

type stubDefaultsBackend struct {
	mu      sync.Mutex
	roles   map[WorkspaceID]string // workspace -> "admin" | "editor"
	parents map[WorkspaceID]WorkspaceID
	byWS    map[WorkspaceID]SessionDefaultsID
	things  map[SessionDefaultsID]*stubDefaultsThing
	nextSeq int
	hereWS  WorkspaceID
}

func newStubDefaultsBackend(hereWS WorkspaceID) *stubDefaultsBackend {
	return &stubDefaultsBackend{
		roles:   map[WorkspaceID]string{hereWS: "editor"},
		parents: map[WorkspaceID]WorkspaceID{},
		byWS:    map[WorkspaceID]SessionDefaultsID{},
		things:  map[SessionDefaultsID]*stubDefaultsThing{},
		hereWS:  hereWS,
	}
}

func (b *stubDefaultsBackend) addPlace(ws, parent WorkspaceID, role string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if parent != "" {
		b.parents[ws] = parent
	}
	if role != "" {
		b.roles[ws] = role
	}
}

func (b *stubDefaultsBackend) seedDefaults(ws WorkspaceID, vals SessionDefaults, ticks []string) SessionDefaultsID {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextSeq++
	id := SessionDefaultsID(fmt.Sprintf("def-%d", b.nextSeq))
	tm := map[string]bool{}
	for _, tk := range ticks {
		tm[tk] = true
	}
	b.things[id] = &stubDefaultsThing{ticks: tm, val: vals}
	b.byWS[ws] = id
	return id
}

func (b *stubDefaultsBackend) InEffectAt(_ context.Context, workspace *WorkspaceID) (DefaultsThingHandle, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	cur := b.hereWS
	if workspace != nil && *workspace != "" {
		cur = *workspace
	}
	for cur != "" {
		if id, ok := b.byWS[cur]; ok {
			return b.things[id], nil
		}
		cur = b.parents[cur]
	}
	return nil, nil
}

func (b *stubDefaultsBackend) MakeDefaults(_ context.Context, workspace *WorkspaceID, _ string, initial SessionDefaults) (SessionDefaultsID, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	target := b.hereWS
	if workspace != nil && *workspace != "" {
		target = *workspace
	}
	if b.roles[target] != "admin" {
		return "", forbiddenErr(fmt.Sprintf("you may not make pi__sessions__defaults in %s: making it needs Admin there (agents)", target))
	}
	b.nextSeq++
	id := SessionDefaultsID(fmt.Sprintf("def-%d", b.nextSeq))
	b.things[id] = &stubDefaultsThing{
		ticks: map[string]bool{"read": true, "edit": true},
		val:   initial,
	}
	b.byWS[target] = id
	return id, nil
}

func (b *stubDefaultsBackend) OpenDefaultsWith(_ context.Context, id SessionDefaultsID, tick string) (DefaultsThingHandle, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	th, ok := b.things[id]
	if !ok {
		return nil, invalidArgs("defaults not found")
	}
	if !th.HasTick(tick) {
		if th.HasTick("read") {
			return nil, forbiddenErr(fmt.Sprintf("you may read %s but not %s it (ask a person for a role there)", id, tick))
		}
		return nil, forbiddenErr(fmt.Sprintf("you may not %s %s", tick, id))
	}
	return th, nil
}

// Ports apps/p4/plugins/sessions/test/tools.test.ts.
func TestDefaultsTools(t *testing.T) {
	ctx := context.Background()
	settingsView := ViewID("pi.things.settings")
	boolPtr := func(v bool) *bool { return &v }
	wsPtr := func(w WorkspaceID) *WorkspaceID { return &w }

	t.Run("refuses make for session's own agents; makes for Admin from defaults in effect and edits", func(t *testing.T) {
		backend := newStubDefaultsBackend("ws-session")
		backend.addPlace("ws-admin", "", "admin")
		ts := &DefaultsToolSet{Backend: backend}

		if _, err := ts.Make(ctx, MakeDefaultsArgs{DefaultsFieldsPatch: DefaultsFieldsPatch{Shared: boolPtr(false)}}); err == nil ||
			!strings.Contains(err.Error(), "making it needs Admin there") {
			t.Fatalf("expected Admin refusal in session workspace, got %v", err)
		}

		made, err := ts.Make(ctx, MakeDefaultsArgs{
			Workspace:           wsPtr("ws-admin"),
			DefaultsFieldsPatch: DefaultsFieldsPatch{Shared: boolPtr(false)},
		})
		if err != nil {
			t.Fatalf("Make: %v", err)
		}
		read, err := ts.Read(ctx, ReadDefaultsArgs{Defaults: made.Defaults})
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		wantRead := SessionDefaults{Model: nil, Location: nil, Shared: false, OpensWith: nil}
		if !reflect.DeepEqual(read, wantRead) {
			t.Fatalf("Read = %+v, want %+v", read, wantRead)
		}

		edited, err := ts.Edit(ctx, EditDefaultsArgs{
			Defaults:            made.Defaults,
			DefaultsFieldsPatch: DefaultsFieldsPatch{Shared: boolPtr(true)},
		})
		if err != nil {
			t.Fatalf("Edit: %v", err)
		}
		wantEdited := SessionDefaults{Model: nil, Location: nil, Shared: true, OpensWith: nil}
		if !reflect.DeepEqual(edited, wantEdited) {
			t.Fatalf("Edit = %+v, want %+v", edited, wantEdited)
		}
	})

	t.Run("keeps each inherited value left out when making an override below an ancestor", func(t *testing.T) {
		backend := newStubDefaultsBackend("ws-session")
		backend.addPlace("ws-p", "", "")
		backend.seedDefaults("ws-p", SessionDefaults{
			Model:     nil,
			Location:  nil,
			Shared:    false,
			OpensWith: &settingsView,
		}, []string{"read"})
		backend.addPlace("ws-q", "ws-p", "admin")
		ts := &DefaultsToolSet{Backend: backend}

		made, err := ts.Make(ctx, MakeDefaultsArgs{
			Workspace:           wsPtr("ws-q"),
			DefaultsFieldsPatch: DefaultsFieldsPatch{Shared: boolPtr(true)},
		})
		if err != nil {
			t.Fatalf("Make: %v", err)
		}
		read, err := ts.Read(ctx, ReadDefaultsArgs{Defaults: made.Defaults})
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		want := SessionDefaults{Model: nil, Location: nil, Shared: true, OpensWith: &settingsView}
		if !reflect.DeepEqual(read, want) {
			t.Fatalf("Read = %+v, want %+v", read, want)
		}
	})

	t.Run("two concurrent edits both hold because each changes only its fields", func(t *testing.T) {
		backend := newStubDefaultsBackend("ws-session")
		backend.addPlace("ws-two", "", "admin")
		ts := &DefaultsToolSet{Backend: backend}

		made, err := ts.Make(ctx, MakeDefaultsArgs{Workspace: wsPtr("ws-two")})
		if err != nil {
			t.Fatalf("Make: %v", err)
		}
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := ts.Edit(ctx, EditDefaultsArgs{
				Defaults:            made.Defaults,
				DefaultsFieldsPatch: DefaultsFieldsPatch{Shared: boolPtr(false)},
			}); err != nil {
				t.Errorf("edit shared: %v", err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := ts.Edit(ctx, EditDefaultsArgs{
				Defaults:            made.Defaults,
				DefaultsFieldsPatch: DefaultsFieldsPatch{HasOpensWith: true, OpensWith: &settingsView},
			}); err != nil {
				t.Errorf("edit opensWith: %v", err)
			}
		}()
		wg.Wait()

		read, err := ts.Read(ctx, ReadDefaultsArgs{Defaults: made.Defaults})
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		want := SessionDefaults{Model: nil, Location: nil, Shared: false, OpensWith: &settingsView}
		if !reflect.DeepEqual(read, want) {
			t.Fatalf("after concurrent edits = %+v, want %+v", read, want)
		}
	})

	t.Run("refuses edit below Admin naming what the agents may do", func(t *testing.T) {
		backend := newStubDefaultsBackend("ws-session")
		backend.addPlace("ws-editor", "", "editor")
		id := backend.seedDefaults("ws-editor", FirstDefaults, []string{"read"})
		ts := &DefaultsToolSet{Backend: backend}

		_, err := ts.Edit(ctx, EditDefaultsArgs{
			Defaults:            id,
			DefaultsFieldsPatch: DefaultsFieldsPatch{Shared: boolPtr(false)},
		})
		if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("you may read %s but not edit it", id)) {
			t.Fatalf("expected read-only refusal, got %v", err)
		}
	})

	t.Run("SessionPluginTools lists all 6 qualified tools", func(t *testing.T) {
		descs := SessionPluginTools()
		var names []string
		for _, d := range descs {
			names = append(names, d.FullName)
		}
		want := []string{
			"pi__sessions__defaults__make",
			"pi__sessions__defaults__read",
			"pi__sessions__defaults__edit",
			"pi__sessions__session__make",
			"pi__sessions__session__read",
			"pi__sessions__session__edit",
		}
		if !reflect.DeepEqual(names, want) {
			t.Fatalf("tools = %v, want %v", names, want)
		}
	})
}
