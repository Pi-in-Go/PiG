//go:build !pig_strip_node_extensions

package subprocess

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	"github.com/Pi-in-Go/PiG/coding/extension/internal/eventsegment"
	"github.com/Pi-in-Go/PiG/internal/sessionentry"
)

// Live getters can move between successive callbacks without a change to
// hostStateEpoch. The cell must read them once per dispatch, not once per
// member, and must not fan a private correction out to the other handlers.
func TestCellSegmentStatePublication(t *testing.T) {
	root := t.TempDir()
	h := NewHostWithConfigRoot(root, t.TempDir())
	bridge := NewUIBridge(func() {})
	var level, flag atomic.Value
	var snapshots atomic.Int32
	level.Store("low")
	flag.Store("one")
	bridge.SetActions(&HostCallbacks{
		GetThinkingLevel: func() string { snapshots.Add(1); return level.Load().(string) },
		GetFlag: func(_, name string) any {
			if name == "a" {
				return flag.Load()
			}
			return "two"
		},
	})
	h.SetUIBridge(bridge)
	var mu sync.Mutex
	var updates []cellStateUpdate
	h.SetOutboundObserver(func(_ string, data []byte) {
		var env Envelope
		if err := json.Unmarshal(data, &env); err != nil {
			t.Error(err)
			return
		}
		if env.Notify == nil || env.Notify.Method != "state_update" {
			return
		}
		var update cellStateUpdate
		if err := json.Unmarshal(env.Notify.Args, &update); err != nil {
			t.Error(err)
			return
		}
		mu.Lock()
		updates = append(updates, update)
		mu.Unlock()
	})
	const source = `export default pi => {
  const name = %q;
  pi.registerFlag(name, {type:'string'});
  pi.on('input', (e,ctx) => {
    const text = e.text + ':' + pi.getFlag(name) + '/' + ctx.thinkingLevel + '/' + ctx.scopedModels.length;
    if (name === 'a' && e.text === 'edit') ctx.scopedModels.push({private: true});
    return {action:'transform', text};
  });
};`
	loaded := loadSegmentMembers(t, h, root, fmt.Sprintf(source, "a"), fmt.Sprintf(source, "b"))
	runner := inproc.NewRunner(loaded, root)
	emit := func(text, want string, recipients int, shared bool) {
		t.Helper()
		mu.Lock()
		before := len(updates)
		mu.Unlock()
		snapshots.Store(0)
		got, err := runner.EmitInput(t.Context(), text, nil, "interactive", "")
		result, ok := got.(extension.InputEventResultTransform)
		if err != nil || !ok || result.Text != text+want {
			t.Fatalf("input %q: %#v, %v; want %q", text, got, err, text+want)
		}
		if n := snapshots.Load(); n != 1 {
			t.Fatalf("%d shared snapshots for one segment", n)
		}
		mu.Lock()
		defer mu.Unlock()
		sent := updates[before:]
		if recipients == 0 {
			if len(sent) != 0 {
				t.Fatalf("unchanged getters caused %d updates", len(sent))
			}
			return
		}
		if len(sent) != 1 || len(sent[0].Members) != recipients || (sent[0].State != nil) != shared || sent[0].Revision == 0 || (before > 0 && sent[0].Revision <= updates[before-1].Revision) {
			t.Fatalf("unexpected state publication: %+v", sent)
		}
	}
	emit("first", ":one/low/0:two/low/0", 2, true)
	h.BroadcastStateUpdate()
	emit("same", ":one/low/0:two/low/0", 0, false)
	flag.Store("changed")
	emit("private", ":changed/low/0:two/low/0", 1, false)
	emit("settled", ":changed/low/0:two/low/0", 0, false)
	level.Store("high")
	emit("edit", ":changed/high/0:two/high/0", 2, true)
	// A runtime-local write invalidates only that stream's comparison baseline.
	h.runtimeStateMutated("member-0")
	emit("correct", ":changed/high/0:two/high/0", 1, true)
	emit("corrected", ":changed/high/0:two/high/0", 0, false)
}

// A getter can refill the same backing array without a host-state signal.
func TestCellSegmentMutableSettingsBuffer(t *testing.T) {
	root := t.TempDir()
	h := NewHostWithConfigRoot(root, t.TempDir())
	bridge := NewUIBridge(func() {})
	settings := json.RawMessage(`{"version":1}`)
	bridge.SetActions(&HostCallbacks{GetSettingsJSON: func() json.RawMessage { return settings }})
	h.SetUIBridge(bridge)
	const source = `export default pi => pi.on('input', e => ({action:'transform', text:e.text+pi.getSettings().version}));`
	runner := inproc.NewRunner(loadSegmentMembers(t, h, root, source, source), root)
	for _, version := range []byte{'1', '2', '3'} {
		settings[len(settings)-2] = version
		got, err := runner.EmitInput(t.Context(), "x", nil, "interactive", "")
		result, ok := got.(extension.InputEventResultTransform)
		if err != nil || !ok || result.Text != "x"+string([]byte{version, version}) {
			t.Fatalf("settings version %c: got %#v, %v", version, got, err)
		}
	}
}

// A change to the session alone must differ from the committed baseline,
// even when the next publication refills the same snapshot storage.
func TestCellSegmentSessionRename(t *testing.T) {
	root := t.TempDir()
	h := NewHostWithConfigRoot(root, t.TempDir())
	bridge := NewUIBridge(func() {})
	var name atomic.Value
	name.Store("first")
	bridge.SetActions(&HostCallbacks{
		GetSessionID:   func() string { return "same" },
		GetSessionName: func() string { return name.Load().(string) },
	})
	h.SetUIBridge(bridge)
	const source = `export default pi => pi.on('input', (e,ctx) => ({
  action:'transform', text:e.text+':'+(ctx.sessionManager.getSessionName() ?? '')
}));`
	runner := inproc.NewRunner(loadSegmentMembers(t, h, root, source, source), root)
	for _, next := range []string{"first", "second", ""} {
		name.Store(next)
		got, err := runner.EmitInput(t.Context(), "x", nil, "rpc", "")
		result, ok := got.(extension.InputEventResultTransform)
		if err != nil || !ok || result.Text != "x:"+next+":"+next {
			t.Fatalf("session name %q: got %#v, %v", next, got, err)
		}
	}
}

// A later private flag may change even after earlier values matched. Losing
// that publication must leave the previous replica intact for the retry.
func TestCellSegmentFlagRetry(t *testing.T) {
	bridge := NewUIBridge(func() {})
	h := &Host{uiBridge: bridge}
	conn := &Conn{cell: &cellStream{id: 1}}
	shared := &connStatePushCache{}
	held := map[string]json.RawMessage{"a": json.RawMessage(`"first"`), "b": json.RawMessage(`true`)}
	owner := &managedExt{segmentReplica: cellReplica{conn: conn, shared: shared, flags: held}}
	state := &StatePayload{}
	check := func(names []string, want string) {
		t.Helper()
		var reads []string
		actions := &HostCallbacks{GetFlag: func(_, name string) any {
			reads = append(reads, name)
			switch name {
			case "a":
				return "first"
			case "bad":
				return json.RawMessage(`{`)
			}
			return nil
		}}
		s := cellState{shared: shared, pending: []cellRecipient{{
			owner: owner, conn: conn, registration: &registeredState{flagNames: names},
		}}}
		var update cellStateUpdate
		if !s.prepare(h, actions, state, shared, &update) || len(update.Members) != 1 || update.Members[0].Flags == nil {
			t.Fatalf("missing private correction: %+v", update)
		}
		got, err := json.Marshal(update.Members[0].Flags)
		if err != nil || string(got) != want || !slices.Equal(reads, names) {
			t.Fatalf("read %v, sent %s (%v); want %v, %s", reads, got, err, names, want)
		}
	}
	check([]string{"a", "b"}, `{"a":"first","b":null}`)
	check([]string{"a", "b"}, `{"a":"first","b":null}`)
	check([]string{"a", "c"}, `{"a":"first","c":null}`)
	check([]string{"a", "bad"}, `{"a":"first"}`)
	check(nil, `null`)
}

// The ordinary writer can move one cursor between segments. The next
// broadcast must deliver only missing entries, even across a session switch.
func TestCellSegmentStateSessionTails(t *testing.T) {
	root := t.TempDir()
	h := NewHostWithConfigRoot(root, t.TempDir())
	bridge := NewUIBridge(func() {})
	var stage atomic.Int32
	logs := [][]json.RawMessage{
		nil,
		{json.RawMessage(`{"id":"x","type":"custom"}`)},
		{json.RawMessage(`{"id":"x","type":"custom"}`), json.RawMessage(`{"id":"y","type":"custom"}`)},
		{json.RawMessage(`{"id":"z","type":"custom"}`)},
	}
	bridge.SetActions(&HostCallbacks{
		GetSessionID: func() string {
			if stage.Load() == 3 {
				return "new"
			}
			return "old"
		},
		GetEntriesPage: func(cursor, _ int) ([]json.RawMessage, int, bool, string) {
			entries := logs[stage.Load()]
			return entries[min(cursor, len(entries)):], len(entries), false, ""
		},
		GetMessageEntries: func(cursor int) ([]sessionentry.MessageSeq, int) {
			if stage.Load() == 2 && cursor == 0 {
				return []sessionentry.MessageSeq{{ID: "y", Seq: 42}}, 1
			}
			return nil, cursor
		},
	})
	h.SetUIBridge(bridge)
	const source = `export default pi => pi.on('input', (e,ctx) => {
  const entries = ctx.sessionManager.getEntries();
  const text = e.text + ':' + ctx.sessionManager.getSessionId() + '/' + entries.map(x=>x.id).join('');
  if (e.text === 'replace') entries[0].id = 'private';
  return {action:'transform',text};
});`
	loaded := loadSegmentMembers(t, h, root, source, source)
	runner := inproc.NewRunner(loaded, root)
	emit := func(text, want string) {
		t.Helper()
		got, err := runner.EmitInput(t.Context(), text, nil, "interactive", "")
		result, ok := got.(extension.InputEventResultTransform)
		if err != nil || !ok || result.Text != text+want+want {
			t.Fatalf("input %q: %#v, %v; want %q", text, got, err, text+want+want)
		}
	}
	stage.Store(1)
	emit("first", ":old/x")
	stage.Store(2)
	h.mu.Lock()
	first, second := h.exts["member-0"], h.exts["member-1"]
	h.mu.Unlock()
	if err := h.pushStateTo(t.Context(), first, first.connection()); err != nil {
		t.Fatal(err)
	}
	emit("mixed", ":old/xy")
	emit("again", ":old/xy")
	for _, me := range []*managedExt{first, second} {
		me.entryCursorMu.Lock()
		cursor, pairs := me.entryCursor, me.entryPairCursor
		me.entryCursorMu.Unlock()
		if cursor != 2 || pairs != 1 {
			t.Fatalf("%s: log cursor %d, message cursor %d", me.config.Name, cursor, pairs)
		}
	}
	stage.Store(3)
	emit("replace", ":new/z")
}

// A bad private page fails the member that requested it, never an earlier
// handler whose snapshot was valid. A later dispatch can still deliver it.
func TestCellSegmentStatePrivatePageFailure(t *testing.T) {
	root := t.TempDir()
	h := NewHostWithConfigRoot(root, t.TempDir())
	bridge := NewUIBridge(func() {})
	file := filepath.Join(root, "session.jsonl")
	write(t, file, "")
	var invalid atomic.Bool
	bridge.SetActions(&HostCallbacks{
		GetSessionFile: func() string { return file },
		GetEntriesPage: func(cursor, _ int) ([]json.RawMessage, int, bool, string) {
			if cursor != 0 {
				return nil, cursor, false, ""
			}
			if invalid.Load() {
				return []json.RawMessage{json.RawMessage(`{`)}, 1, false, ""
			}
			return []json.RawMessage{json.RawMessage(`{"id":"ok","type":"custom"}`)}, 1, false, ""
		},
	})
	h.SetUIBridge(bridge)
	loadSegmentMembers(t, h, root, segmentTransformSource, segmentTransformSource, segmentTransformSource)
	h.mu.Lock()
	lead, middle, last := h.exts["member-0"], h.exts["member-1"], h.exts["member-2"]
	setLazy(&h.sessionLogSubs, last.config.Name, struct{}{})
	h.mu.Unlock()
	tail := segmentDispatch{
		{Route: &eventsegment.Route{Owner: middle, Connection: middle.connection()}},
		{Route: &eventsegment.Route{Owner: last, Connection: last.connection()}},
	}
	invalid.Store(true)
	if n, err := lead.publishSegmentState(t.Context(), lead.connection(), tail); n != 1 || err != nil {
		t.Fatalf("private page failed at tail length %d: %v", n, err)
	}
	if _, err := last.publishSegmentState(t.Context(), last.connection(), nil); err == nil {
		t.Fatal("lead accepted malformed log page")
	}
	invalid.Store(false)
	if n, err := lead.publishSegmentState(t.Context(), lead.connection(), tail); n != 2 || err != nil {
		t.Fatalf("corrected page reached %d tails: %v", n, err)
	}
	last.entryCursorMu.Lock()
	defer last.entryCursorMu.Unlock()
	if last.entryCursor != 1 {
		t.Fatalf("corrected log cursor = %d", last.entryCursor)
	}
}
