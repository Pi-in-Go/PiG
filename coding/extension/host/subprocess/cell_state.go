package subprocess

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"unsafe"

	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

// The ordinary and cell writers omit exactly the same catalog fields. A nil
// prompt omits the field; a pointer to an empty prompt explicitly clears it.
func stateDelta(state *StatePayload, cache *connStatePushCache) (pushedState, bool) {
	partial := pushedState{StatePayload: *state, SystemPrompt: &state.SystemPrompt}
	if cache != nil {
		if bytes.Equal(state.Commands, cache.commands) {
			partial.Commands = nil
		}
		if bytes.Equal(state.SystemPromptOptions, cache.promptOptions) {
			partial.SystemPromptOptions = nil
		}
		if equalWireValue(state.Theme, cache.theme) {
			partial.Theme = nil
		}
		if equalWireValue(state.Keybindings, cache.keybindings) {
			partial.Keybindings = nil
		}
		if equalWireValue(state.TerminalCapabilities, cache.terminalCapabilities) {
			partial.TerminalCapabilities = nil
		}
		if cache.systemPrompt == state.SystemPrompt && cache.hasSystemPrompt {
			partial.SystemPrompt = nil
		}
	}
	heavy := partial.Commands != nil || partial.SystemPromptOptions != nil || partial.Theme != nil || partial.Keybindings != nil || partial.TerminalCapabilities != nil || partial.SystemPrompt != nil
	return partial, heavy
}

func leanState(state *StatePayload) pushedState {
	lean := pushedState{StatePayload: *state}
	lean.Commands, lean.SystemPromptOptions = nil, nil
	lean.Theme, lean.Keybindings, lean.TerminalCapabilities = nil, nil, nil
	return lean
}

func leanStateBody(state *StatePayload) ([]byte, error) {
	lean := leanState(state)
	return json.Marshal(stateUpdateBody{State: &lean})
}

// Keep the inputs to the last successful lean encoding, not references
// into getters' scratch buffers. Rich model scopes, servers, UI abilities
// and active session log pages can contain mutable or transient graphs;
// compare their actual wire bytes instead.
func rememberLeanState(state *StatePayload) *StatePayload {
	if len(state.ScopedModels) != 0 || len(state.McpServers) != 0 || state.UIAbilities != nil || len(state.Flags) != 0 {
		return nil
	}
	if state.Session != nil && (len(state.Session.EntriesAppended) != 0 || len(state.Session.MessageEntries) != 0) {
		return nil
	}
	lean := leanState(state).StatePayload
	if state.Session != nil {
		session := *state.Session
		session.Info = slices.Clone(session.Info)
		lean.Session = &session
	}
	lean.Settings = slices.Clone(state.Settings)
	if model, ok := state.Model.(json.RawMessage); ok {
		lean.Model = slices.Clone(model)
	}
	if state.FooterData != nil {
		footer := *state.FooterData
		footer.ExtensionStatuses = maps.Clone(footer.ExtensionStatuses)
		lean.FooterData = &footer
	}
	return &lean
}

// equalLeanState reports whether a and b have identical lean StatePayload fields
// (everything leanState retains), without reflection or heap allocations.
// A false result only means the caller must fall back to comparing wire bytes.
func equalLeanState(a, b *StatePayload) bool {
	if a == nil || b == nil {
		return false
	}
	if len(a.ScopedModels) != 0 || len(b.ScopedModels) != 0 ||
		len(a.McpServers) != 0 || len(b.McpServers) != 0 ||
		a.UIAbilities != nil || b.UIAbilities != nil ||
		len(a.Flags) != 0 || len(b.Flags) != 0 ||
		a.IsIdle != b.IsIdle || a.ProjectTrusted != b.ProjectTrusted ||
		a.HasPendingMessages != b.HasPendingMessages || a.HasUI != b.HasUI ||
		a.Frontend != b.Frontend || a.ToolsExpanded != b.ToolsExpanded ||
		!sameStr(a.ThinkingLevel, b.ThinkingLevel) || !sameStr(a.SystemPrompt, b.SystemPrompt) || !sameStr(a.EditorText, b.EditorText) ||
		len(a.AllThemes) != len(b.AllThemes) || unsafe.SliceData(a.AllThemes) != unsafe.SliceData(b.AllThemes) || //nolint:gosec // G103: pointer identity only
		!bytes.Equal(a.Settings, b.Settings) || !equalWireValue(a.Model, b.Model) {
		return false
	}
	if (a.Session == nil) != (b.Session == nil) {
		return false
	}
	if a.Session != nil {
		as, bs := a.Session, b.Session
		if len(as.EntriesAppended) != 0 || len(bs.EntriesAppended) != 0 ||
			len(as.MessageEntries) != 0 || len(bs.MessageEntries) != 0 ||
			as.EntryCount != bs.EntryCount ||
			as.EntriesRemaining != bs.EntriesRemaining ||
			!sameStr(as.SessionID, bs.SessionID) ||
			!sameStr(as.SessionName, bs.SessionName) ||
			!sameStr(as.SessionFile, bs.SessionFile) ||
			!sameStr(as.LeafID, bs.LeafID) ||
			!bytes.Equal(as.Info, bs.Info) {
			return false
		}
	}
	if (a.FooterData == nil) != (b.FooterData == nil) {
		return false
	}
	if a.FooterData != nil {
		af, bf := a.FooterData, b.FooterData
		if af.AvailableProviderCount != bf.AvailableProviderCount ||
			!sameStr(af.GitBranch, bf.GitBranch) ||
			len(af.ExtensionStatuses) != len(bf.ExtensionStatuses) {
			return false
		}
		for k, v := range af.ExtensionStatuses {
			if ov, ok := bf.ExtensionStatuses[k]; !ok || !sameStr(v, ov) {
				return false
			}
		}
	}
	return true
}

func stateCache(state *StatePayload, lean []byte, gen uint64) *connStatePushCache {
	return &connStatePushCache{gen: gen, lastPayload: lean, lastLean: rememberLeanState(state), commands: state.Commands, promptOptions: state.SystemPromptOptions, theme: state.Theme, keybindings: state.Keybindings, terminalCapabilities: state.TerminalCapabilities, systemPrompt: state.SystemPrompt, hasSystemPrompt: true}
}

// pig additive (D20): one publication sequence per admission, not per process.
// A callback snapshot may cover only part of the group. Only the named streams
// receive this state, and every member retains its own flags and log cursors.
type cellState struct {
	mu       sync.Mutex
	revision uint64
	shared   *connStatePushCache
	last     *StatePayload
	// Scratch for one publication. Neither the getters' buffers nor members survive release.
	pending  []cellRecipient
	snapshot cellSnapshot
	partial  pushedState
}

type cellReplica struct {
	conn   *Conn
	gen    uint64
	shared *connStatePushCache
	flags  map[string]json.RawMessage
}

func (r *cellReplica) holds(c *Conn, gen uint64) bool {
	return r.conn == c && r.gen == gen
}

// An ordinary push after a segment compares against the same shared body,
// with the flags and log cursor checked separately. Do not replay the log or
// re-render a surface just because dispatch switched between the two paths.
func (r *cellReplica) matches(state *StatePayload, lean []byte, cursor int, subscribed bool) bool {
	if !equalFlags(state.Flags, r.flags) {
		return false
	}
	if session := state.Session; session != nil && subscribed && (session.EntryCount != cursor || len(session.EntriesAppended) != 0 || session.EntriesRemaining) {
		return false
	}
	if state.Flags == nil && (state.Session == nil || state.Session.EntryCount == 0) {
		return bytes.Equal(r.shared.lastPayload, lean)
	}
	common := *state
	common.Flags = nil
	if state.Session != nil {
		session := *state.Session
		session.EntryCount = 0
		common.Session = &session
	}
	body, err := leanStateBody(&common)
	return err == nil && bytes.Equal(r.shared.lastPayload, body)
}

type cellRecipient struct {
	owner        *managedExt
	conn         *Conn
	registration *registeredState
	gen          uint64
	position     int // first tail step using this connection, -1 for the lead
	subscribed   bool
	changed      bool
	flags        map[string]json.RawMessage
	pairsNext    int
	page         int
}

type cellStateUpdate struct {
	Revision uint64                `json:"state_revision"`
	State    *pushedState          `json:"state,omitempty"`
	Members  []cellStateMember     `json:"members"`
	Pages    []SessionStatePayload `json:"pages"`
}

type cellStateMember struct {
	Stream uint32                      `json:"stream"`
	Flags  *map[string]json.RawMessage `json:"flags,omitempty"`
	Page   int                         `json:"page,omitempty"` // one-based: zero leaves the log alone
}

func (s *cellState) release() {
	for i := range s.pending {
		s.pending[i].owner.entryCursorMu.Unlock()
	}
	clear(s.pending)
	s.pending = s.pending[:0]
	s.snapshot = cellSnapshot{}
	s.partial = pushedState{}
	s.mu.Unlock()
}

// publishSegmentState takes one live snapshot, even when hostStateEpoch has
// not advanced: the epoch does not cover the session log, UI and all getters.
// Cursor locks also order this write with ordinary pushes and watchSessionLog
// replies. Never wait on a second member: a busy tail keeps its ordinary turn.
func (me *managedExt) publishSegmentState(ctx context.Context, lead *Conn, tail segmentDispatch) (int, error) {
	h := me.host
	if h.uiBridge == nil {
		return len(tail), nil
	}
	if lead.withholdState() {
		return 0, nil
	}
	s := &lead.cell.group.state
	s.mu.Lock()
	defer s.release()
	signal, err := h.syncSegmentSignal(lead, nil)
	if err != nil {
		return 0, err
	}
	me.entryCursorMu.Lock()
	s.pending = append(s.pending, cellRecipient{owner: me, conn: lead, position: -1})
	n := len(tail)
steps:
	for i, step := range tail {
		conn := step.Route.Connection.(*Conn)
		if conn == s.pending[len(s.pending)-1].conn {
			continue
		}
		owner := step.Route.Owner.(*managedExt)
		if !owner.entryCursorMu.TryLock() {
			// A member can own non-adjacent handlers in the same snapshot.
			for _, held := range s.pending {
				if held.conn == conn {
					continue steps
				}
			}
			n = i
			break
		}
		if !conn.takesCalls() || owner.connection() != conn || conn.withholdState() {
			owner.entryCursorMu.Unlock()
			n = i
			break
		}
		if _, err := h.syncSegmentSignal(conn, &signal); err != nil {
			owner.entryCursorMu.Unlock()
			n = i
			break
		}
		s.pending = append(s.pending, cellRecipient{owner: owner, conn: conn, position: i})
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	epoch := h.hostStateEpoch.Load()
	h.mu.Lock()
	for i := range s.pending {
		r := &s.pending[i]
		r.gen = r.owner.runtimeStateGen.Load()
		r.registration = r.owner.registration()
		_, r.subscribed = h.sessionLogSubs[r.owner.config.Name]
	}
	h.mu.Unlock()
	state, actions := h.uiBridge.snapshot(nil, 0, false, s.last, &s.snapshot)
	shared := s.shared
	var heavy bool
	s.partial, heavy = stateDelta(state, shared)
	// Equal inputs imply identical JSON. The converse need not hold: on
	// a miss, compare wire bytes before deciding to publish.
	if heavy || s.last == nil || !equalLeanState(&s.partial.StatePayload, s.last) {
		lean, err := leanStateBody(state)
		if err != nil {
			return 0, err
		}
		if shared == nil || heavy || !bytes.Equal(shared.lastPayload, lean) {
			shared = stateCache(state, lean, 0)
		}
	}
	update := cellStateUpdate{Revision: s.revision + 1}
	if !s.prepare(h, actions, state, shared, &update) {
		return s.pushIndividually(ctx, h, n)
	}
	if len(update.Members) != 0 {
		if shared != s.shared && update.State == nil {
			update.State = &s.partial
		}
		args, err := json.Marshal(update)
		if err != nil {
			return s.pushIndividually(ctx, h, n)
		}
		frame, err := lead.encodeEnvelope(&Envelope{Type: MsgNotify, Notify: &NotifyPayload{Method: "state_update", Args: args}})
		if err != nil {
			if _, ok := errors.AsType[*FrameTooLargeError](err); ok {
				return s.pushIndividually(ctx, h, n)
			}
			return 0, err
		}
		defer frame.release()
		// The broadcast bypasses individual writers. In particular it must
		// not pass a queued ready or run_signal on any participating stream.
		for i := range s.pending {
			c := s.pending[i].conn
			if c.queued.Load() != 0 && !c.flushForSegment(ctx) {
				return s.pushIndividually(ctx, h, n)
			}
		}
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if err := lead.cell.write(cellBroadcast|lead.cell.group.id, frame.payload(), true); err != nil {
			return 0, &TransportError{Extension: lead.name, Operation: "write", Err: err}
		}
		if shared != s.shared {
			s.last = rememberLeanState(state)
		}
		s.shared, s.revision = shared, update.Revision
	}
	for i := range s.pending {
		r := &s.pending[i]
		owner := r.owner
		if r.changed {
			delete(owner.lastStatePush, r.conn)
			owner.segmentReplica = cellReplica{conn: r.conn, gen: r.gen, shared: shared, flags: r.flags}
			if r.page != 0 && r.subscribed && !owner.sessionTransferActive {
				owner.entryCursor = update.Pages[r.page-1].EntryCount
			}
		}
		// The pair log can reset its cursor without returning any pairs.
		if len(update.Members) != 0 && owner.entryPairCursor != r.pairsNext {
			owner.entryPairCursor = r.pairsNext
		}
		owner.statePushedAt(epoch)
	}
	return n, nil
}

// prepare folds identical session tails together. Page data is transient: it
// never participates in the comparison with the next segment's shared state.
func (s *cellState) prepare(h *Host, actions *HostCallbacks, state *StatePayload, shared *connStatePushCache, update *cellStateUpdate) bool {
	type cursor struct {
		entries, pairs int
		subscribed     bool
	}
	type result struct{ page, next int }
	var first cursor
	var common result
	var others map[cursor]result
	var checked, readable bool
	var pageBytes int
	for i := range s.pending {
		r := &s.pending[i]
		owner := r.owner
		r.pairsNext = owner.entryPairCursor
		if session := state.Session; session != nil {
			if session.SessionID != owner.entrySessionID {
				owner.entrySessionID = session.SessionID
				owner.entryCursor, owner.entryPairCursor = 0, 0
				owner.sessionTransferActive = false
			}
			if !r.subscribed && !owner.sessionTransferActive && r.registration.wantsSessionLog {
				if !checked {
					readable, checked = readableSessionFile(session.SessionFile), true
				}
				if !readable {
					h.mu.Lock()
					setLazy(&h.sessionLogSubs, owner.config.Name, struct{}{})
					h.mu.Unlock()
					r.subscribed = true
				}
			}
			key := cursor{owner.entryCursor, owner.entryPairCursor, r.subscribed && !owner.sessionTransferActive}
			delivery, ok := common, i != 0 && key == first
			if !ok && others != nil {
				delivery, ok = others[key]
			}
			if !ok {
				delivery = result{next: key.pairs}
				tail := *session
				if key.subscribed && actions.GetEntriesPage != nil {
					tail.EntriesAppended, tail.EntryCount, tail.EntriesRemaining, _ = actions.GetEntriesPage(key.entries, sessionLogPageBytes)
					if tail.EntriesRemaining {
						return false
					}
					// Distinct cursors can each produce a full bounded page.
					// Stop collecting before their union outgrows a frame.
					for _, entry := range tail.EntriesAppended {
						pageBytes += len(entry)
						if pageBytes > MaxFrameSize {
							return false
						}
					}
				}
				if actions.GetMessageEntries != nil && owner.hostsNodeRuntime() {
					tail.MessageEntries, delivery.next = actions.GetMessageEntries(key.pairs)
				}
				if len(tail.EntriesAppended) != 0 || len(tail.MessageEntries) != 0 || (key.subscribed && tail.EntryCount != key.entries) {
					update.Pages = append(update.Pages, tail)
					delivery.page = len(update.Pages)
				}
				if i == 0 {
					first, common = key, delivery
				} else {
					setLazy(&others, key, delivery)
				}
			}
			r.page, r.pairsNext = delivery.page, delivery.next
		}
		held := &owner.segmentReplica
		valid := held.holds(r.conn, r.gen)
		var flags *map[string]json.RawMessage
		if names := r.registration.flagNames; len(names) != 0 || len(held.flags) != 0 {
			var changed bool
			r.flags, changed = h.uiBridge.snapshotFlags(actions, names, held.flags)
			if changed || (!valid && r.flags != nil) {
				flags = &r.flags
			}
		}
		if valid && held.shared == shared && flags == nil && r.page == 0 {
			continue
		}
		// A late joiner, an ordinary write or a runtime-side mutation can
		// invalidate this recipient's catalog baseline independently.
		if update.State == nil && (!valid || held.shared != s.shared) {
			update.State = &pushedState{StatePayload: *state, SystemPrompt: &state.SystemPrompt}
		}
		if update.Members == nil && shared != s.shared {
			update.Members = make([]cellStateMember, 0, len(s.pending))
		}
		r.changed = true
		update.Members = append(update.Members, cellStateMember{Stream: r.conn.cell.id, Page: r.page, Flags: flags})
	}
	return true
}

func equalFlags(a, b map[string]json.RawMessage) bool {
	return len(a) == 0 && len(b) == 0 || maps.EqualFunc(a, b, func(a, b json.RawMessage) bool { return bytes.Equal(a, b) })
}

// A long log still pages one bounded frame at a time. A private encoding or
// frame-size failure must break the segment at its owner, not fail the lead.
func (s *cellState) pushIndividually(ctx context.Context, h *Host, n int) (int, error) {
	for i := range s.pending {
		r := &s.pending[i]
		if err := h.pushState(ctx, r.owner, r.conn, true); err != nil {
			if i == 0 {
				return 0, err
			}
			return r.position, nil
		}
	}
	return n, nil
}
