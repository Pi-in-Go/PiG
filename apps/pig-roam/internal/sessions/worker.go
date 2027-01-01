package sessions

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// Constants matching upstream apps/p4/plugins/sessions/holding.ts:150-156.
const (
	HoldingFirstSetTimeout = 4 * time.Second
	HoldingHandOverTimeout = 5 * time.Second
)

// SettingsFollower converts OwnAgent settings + choices into WorkerSessionSettings
// and handles OwnAgent denial by marking Ended=true and calling onEnd (WorkerRuntime.End).
//
// Upstream: apps/p4/plugins/sessions/settings.ts:32-129.
type SettingsFollower struct {
	mu            sync.Mutex
	followed      *WorkerSessionSettings
	fromSettings  *FollowedSettings
	fromChoices   []ConversationSetting
	conversations map[ConversationKey]WorkerConversationSetting
	onPublish     func(*WorkerSessionSettings)
	onEnd         func()
}

// NewSettingsFollower creates a SettingsFollower.
func NewSettingsFollower(onPublish func(*WorkerSessionSettings), onEnd func()) *SettingsFollower {
	return &SettingsFollower{
		conversations: make(map[ConversationKey]WorkerConversationSetting),
		onPublish:     onPublish,
		onEnd:         onEnd,
	}
}

// UpdateLive applies live OwnAgent settings and choices rows, publishing a new
// *WorkerSessionSettings only when settings or choices changed.
// Preserves the conversations map instance when only defaults changed.
func (sf *SettingsFollower) UpdateLive(settings *FollowedSettings, choices []ConversationSetting) *WorkerSessionSettings {
	sf.mu.Lock()
	settingsChanged := !sameFollowedSettings(sf.fromSettings, settings)
	choicesChanged := !sameConversationSettings(sf.fromChoices, choices)
	if settingsChanged || choicesChanged {
		if choicesChanged {
			nextConvs := make(map[ConversationKey]WorkerConversationSetting, len(choices))
			for _, c := range choices {
				nextConvs[c.Conversation] = toHarnessConversationSetting(c)
			}
			sf.conversations = nextConvs
			sf.fromChoices = slices.Clone(choices)
		}
		sf.fromSettings = settings
		if settings == nil {
			sf.followed = nil
		} else {
			sf.followed = &WorkerSessionSettings{
				Ended:         false,
				Model:         settings.Model,
				Location:      settings.Location,
				Conversations: sf.conversations,
			}
		}
	}
	pub := sf.followed
	cb := sf.onPublish
	sf.mu.Unlock()
	if cb != nil {
		cb(pub)
	}
	return pub
}

// HandleDenied marks the session as ended (keeping the last followed choices)
// and invokes onEnd (WorkerRuntime.End) immediately.
func (sf *SettingsFollower) HandleDenied() *WorkerSessionSettings {
	sf.mu.Lock()
	var ended WorkerSessionSettings
	if sf.followed != nil {
		ended = *sf.followed
	} else {
		ended = WorkerSessionSettings{
			Conversations: make(map[ConversationKey]WorkerConversationSetting),
		}
	}
	ended.Ended = true
	pub := &ended
	cb := sf.onPublish
	endFn := sf.onEnd
	sf.mu.Unlock()
	if cb != nil {
		cb(pub)
	}
	if endFn != nil {
		endFn()
	}
	return pub
}

func toHarnessConversationSetting(c ConversationSetting) WorkerConversationSetting {
	out := WorkerConversationSetting{
		HasModel:      c.HasModel,
		Model:         c.Model,
		HasLocation:   c.HasLocation,
		Location:      c.Location,
		HasCompaction: c.HasCompaction,
	}
	if c.HasCompaction && c.Compaction != nil {
		raw, err := json.Marshal(c.Compaction)
		if err == nil {
			var cs CompactionSettings
			if json.Unmarshal(raw, &cs) == nil {
				out.Compaction = &cs
			}
		}
	}
	return out
}

func sameFollowedSettings(a, b *FollowedSettings) bool {
	if a == nil || b == nil {
		return a == b
	}
	return sameModelChoice(a.Model, b.Model) && sameLocation(a.Location, b.Location)
}

func sameModelChoice(a, b *ModelChoice) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Provider == b.Provider && a.Model == b.Model && a.Thinking == b.Thinking
}

func sameLocation(a, b *Location) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Machine == b.Machine && a.Folder == b.Folder
}

func sameConversationSettings(a, b []ConversationSetting) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Conversation != b[i].Conversation ||
			a[i].HasModel != b[i].HasModel ||
			!sameModelChoice(a[i].Model, b[i].Model) ||
			a[i].HasLocation != b[i].HasLocation ||
			!sameLocation(a[i].Location, b[i].Location) ||
			a[i].HasCompaction != b[i].HasCompaction {
			return false
		}
		if a[i].HasCompaction {
			ja, _ := json.Marshal(a[i].Compaction)
			jb, _ := json.Marshal(b[i].Compaction)
			if string(ja) != string(jb) {
				return false
			}
		}
	}
	return true
}

// HoldingWant describes one binding of a thing requested by worker harness parts.
type HoldingWant struct {
	Key      string
	Contract *contracts.Contract
	Slots    []string
}

// HoldingWantsFunc selects bindings + slots for a GivenThing.
type HoldingWantsFunc func(thing GivenThing) []HoldingWant

// HoldingRefOpener opens a live ThingRef for a thing at contract.
type HoldingRefOpener func(ctx context.Context, workspace WorkspaceID, thing GivenThing, contract *contracts.Contract) (ThingRef, error)

type holdingEntry struct {
	given   GivenThing
	key     string
	slots   []string
	held    HeldThing
	granted map[string]bool // nil when not live
	settled bool
	ended   bool
	stop    func()
}

// HoldingsManager manages live references to every thing in AgentThings matched to
// ThingHarnessParts & InterfaceHarnessParts, with 4s first-set settle timeout and
// 5s reload handover.
//
// Upstream: apps/p4/plugins/sessions/holding.ts:177-358.
type HoldingsManager struct {
	mu          sync.Mutex
	workspace   WorkspaceID
	opener      HoldingRefOpener
	onPublish   func(*Holding)
	firstSetDur time.Duration
	handOverDur time.Duration
	entries     map[string]*holdingEntry
	order       []string
	changed     map[string]bool
	lost        map[string]bool
	last        *Holding
	bounded     bool
	boundTimer  *time.Timer
	closed      bool
}

// NewHoldingsManager creates a HoldingsManager with upstream's 4s first-set and 5s handover timeouts.
func NewHoldingsManager(
	workspace WorkspaceID,
	opener HoldingRefOpener,
	onPublish func(*Holding),
) *HoldingsManager {
	return NewHoldingsManagerWithTimeouts(workspace, opener, onPublish, HoldingFirstSetTimeout, HoldingHandOverTimeout)
}

// NewHoldingsManagerWithTimeouts creates a HoldingsManager with custom timeouts (useful in tests).
func NewHoldingsManagerWithTimeouts(
	workspace WorkspaceID,
	opener HoldingRefOpener,
	onPublish func(*Holding),
	firstSetTimeout, handOverTimeout time.Duration,
) *HoldingsManager {
	hm := &HoldingsManager{
		workspace:   workspace,
		opener:      opener,
		onPublish:   onPublish,
		firstSetDur: firstSetTimeout,
		handOverDur: handOverTimeout,
		entries:     make(map[string]*holdingEntry),
		changed:     make(map[string]bool),
		lost:        make(map[string]bool),
	}
	if firstSetTimeout > 0 {
		hm.boundTimer = time.AfterFunc(firstSetTimeout, func() {
			hm.mu.Lock()
			if hm.closed {
				hm.mu.Unlock()
				return
			}
			hm.bounded = true
			pub := hm.publishLocked()
			cb := hm.onPublish
			hm.mu.Unlock()
			if pub != nil && cb != nil {
				cb(pub)
			}
		})
	}
	return hm
}

// Sync holds what `given` names at the bindings `wants` selects, releases removed
// references, and publishes updated slot lists.
func (hm *HoldingsManager) Sync(ctx context.Context, given []GivenThing, wants HoldingWantsFunc) {
	hm.mu.Lock()
	if hm.closed {
		hm.mu.Unlock()
		return
	}
	before := hm.entries
	nextEntries := make(map[string]*holdingEntry)
	nextOrder := make([]string, 0, len(given))
	var toWatch []*holdingEntry

	for _, thing := range given {
		for _, want := range wants(thing) {
			id := string(thing.Thing) + "@" + want.Key
			nextOrder = append(nextOrder, id)
			entry, exists := before[id]
			if !exists || entry.ended {
				ref, err := hm.opener(ctx, hm.workspace, thing, want.Contract)
				if err != nil {
					continue
				}
				e := &holdingEntry{
					given: thing,
					key:   want.Key,
					slots: slices.Clone(want.Slots),
					held: HeldThing{
						Thing:      thing.Thing,
						Workspace:  hm.workspace,
						Depth:      thing.Depth,
						Kind:       base.KindName(thing.Kind),
						Implements: base.KindName(thing.Implements),
						Ref:        ref,
						Granted:    map[string]bool{},
					},
				}
				nextEntries[id] = e
				toWatch = append(toWatch, e)
				for _, slot := range want.Slots {
					hm.changed[slot] = true
				}
				continue
			}
			moved := entry.held.Depth != thing.Depth
			reslotted := !slices.Equal(entry.slots, want.Slots)
			if moved || reslotted {
				for _, slot := range entry.slots {
					hm.changed[slot] = true
				}
				for _, slot := range want.Slots {
					hm.changed[slot] = true
				}
				if entry.granted != nil {
					for _, slot := range entry.slots {
						if !slices.Contains(want.Slots, slot) {
							hm.lost[slot] = true
						}
					}
				}
				entry.slots = slices.Clone(want.Slots)
				if moved {
					entry.held.Depth = thing.Depth
				}
			}
			nextEntries[id] = entry
		}
	}

	hm.entries = nextEntries
	hm.order = nextOrder

	var toRelease []*holdingEntry
	for id, entry := range before {
		if nextEntries[id] == entry {
			continue
		}
		if entry.granted != nil {
			for _, slot := range entry.slots {
				hm.lost[slot] = true
				hm.changed[slot] = true
			}
		}
		toRelease = append(toRelease, entry)
	}

	pub := hm.publishLocked()
	cb := hm.onPublish
	hm.mu.Unlock()

	for _, e := range toRelease {
		if e.stop != nil {
			e.stop()
		}
		e.held.Ref.Release()
	}
	if pub != nil && cb != nil {
		cb(pub)
	}

	for _, e := range toWatch {
		id := string(e.given.Thing) + "@" + e.key
		ref := e.held.Ref
		st := ref.State()
		if st != nil {
			hm.seen(id, ref, st.Value())
			wh, err := st.Watch(ctx, func(s RefState) {
				hm.seen(id, ref, s)
			})
			if err == nil && wh != nil {
				hm.mu.Lock()
				e.stop = wh.Stop
				hm.mu.Unlock()
			}
		}
	}
}

func (hm *HoldingsManager) seen(id string, ref ThingRef, st RefState) {
	hm.mu.Lock()
	if hm.closed {
		hm.mu.Unlock()
		return
	}
	entry := hm.entries[id]
	if entry == nil || entry.held.Ref != ref || (st.Kind == RefStateLoading && !entry.settled) {
		hm.mu.Unlock()
		return
	}
	var granted map[string]bool
	if st.Kind == RefStateLive {
		granted = make(map[string]bool)
		for k, v := range ref.Granted() {
			if v {
				granted[k] = true
			}
		}
	}
	entry.settled = true
	entry.ended = st.Kind == RefStateEnded
	if !sameBoolMap(granted, entry.granted) {
		if entry.granted != nil && granted == nil {
			for _, slot := range entry.slots {
				hm.lost[slot] = true
			}
		}
		entry.granted = granted
		if granted != nil {
			entry.held.Granted = granted
		}
		for _, slot := range entry.slots {
			hm.changed[slot] = true
		}
	}
	pub := hm.publishLocked()
	cb := hm.onPublish
	hm.mu.Unlock()
	if pub != nil && cb != nil {
		cb(pub)
	}
}

func (hm *HoldingsManager) publishLocked() *Holding {
	if hm.last == nil && !hm.bounded {
		for _, id := range hm.order {
			if e := hm.entries[id]; e != nil && !e.settled {
				return nil
			}
		}
	}
	loading := make(map[string]bool)
	for _, id := range hm.order {
		if e := hm.entries[id]; e != nil && !e.settled {
			for _, slot := range e.slots {
				loading[slot] = true
			}
		}
	}
	due := make(map[string]bool)
	for slot := range hm.changed {
		if hm.last == nil || hm.lost[slot] || !loading[slot] {
			due[slot] = true
		}
	}
	if hm.last != nil && len(due) == 0 {
		return nil
	}

	lists := make(map[string][]HeldThing)
	for _, id := range hm.order {
		e := hm.entries[id]
		if e == nil || e.granted == nil {
			continue
		}
		for _, slot := range e.slots {
			if !due[slot] {
				continue
			}
			lists[slot] = append(lists[slot], e.held)
		}
	}

	thingsMap := make(map[string][]HeldThing)
	if hm.last != nil {
		for slot, prev := range hm.last.Things {
			if !due[slot] && len(prev) > 0 {
				thingsMap[slot] = prev
			}
		}
	}
	for slot, list := range lists {
		if len(list) > 0 {
			thingsMap[slot] = list
		}
	}
	for slot := range due {
		delete(hm.changed, slot)
		delete(hm.lost, slot)
	}
	next := &Holding{
		Workspace: hm.workspace,
		Things:    thingsMap,
	}
	hm.last = next
	return next
}

// Release immediately releases all held references.
func (hm *HoldingsManager) Release() {
	hm.mu.Lock()
	hm.closed = true
	if hm.boundTimer != nil {
		hm.boundTimer.Stop()
	}
	entries := hm.entries
	hm.entries = make(map[string]*holdingEntry)
	hm.order = nil
	hm.mu.Unlock()
	for _, e := range entries {
		if e.stop != nil {
			e.stop()
		}
		e.held.Ref.Release()
	}
}

// HandOver stops publishing and releases all held references after handOverDur (5s).
func (hm *HoldingsManager) HandOver() {
	hm.mu.Lock()
	hm.closed = true
	if hm.boundTimer != nil {
		hm.boundTimer.Stop()
	}
	entries := hm.entries
	hm.entries = make(map[string]*holdingEntry)
	hm.order = nil
	dur := hm.handOverDur
	hm.mu.Unlock()
	time.AfterFunc(dur, func() {
		for _, e := range entries {
			if e.stop != nil {
				e.stop()
			}
			e.held.Ref.Release()
		}
	})
}

func sameBoolMap(a, b map[string]bool) bool {
	if (a == nil) != (b == nil) {
		return false
	}
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// Reporter computes and sends fenced whole/changes OwnAgent.report payloads from
// observed conversation run states, views, deadlines, and locations.
//
// Upstream: apps/p4/plugins/sessions/reporter.ts:119-511.
type Reporter struct {
	mu      sync.Mutex
	send    func(ctx context.Context, report *delta.JsonObject) (*delta.JsonObject, error)
	nowFn   func() EpochMs
	seq     int64
	whole   bool
	gone    bool
	applied *reporterSnapshot
}

type reporterSnapshot struct {
	run           RunState
	busy          int
	conversations map[ConversationKey]ConversationInfo
	lastMessageAt EpochMs
	answeredAt    EpochMs
	wakeAt        delta.JsonValue // nil or an int64 copied from the observation
	active        bool
}

// ReporterObservation is the current state snapshot collected from Durable + harness.
type ReporterObservation struct {
	Conversations []ConversationInfo
	TopLevel      map[ConversationKey]bool
	WakeAt        *EpochMs
	Active        bool // Durable has runnable work, independently of foreground conversations.
}

// NewReporter creates a Reporter that dispatches reports via sendFn.
func NewReporter(sendFn func(ctx context.Context, report *delta.JsonObject) (*delta.JsonObject, error)) *Reporter {
	return &Reporter{
		send:  sendFn,
		nowFn: base.EpochNow,
		whole: true,
	}
}

// RunOfLiveState maps Durable's pi.live LiveState into RunState, maintaining startedAt
// across consecutive busy observations (upstream apps/p4/plugins/sessions/reporter.ts:417-438).
func RunOfLiveState(ls durableharness.LiveState, prevStartedAt EpochMs, nowFn func() EpochMs) (RunState, EpochMs) {
	if nowFn == nil {
		nowFn = base.EpochNow
	}
	if ls.Run != nil {
		startedAt := prevStartedAt
		if startedAt == NoTime {
			startedAt = nowFn()
		}
		var running []string
		for _, tool := range ls.Tools {
			if tool.Status == durableharness.ToolSlotRunning {
				running = append(running, tool.Name)
			}
		}
		compacting := false
		for _, c := range ls.Compactions {
			if c.Blocking {
				compacting = true
				break
			}
		}
		var step Step
		switch {
		case compacting:
			step = Step{Kind: "compacting"}
		case len(running) > 0:
			step = Step{Kind: "tools", Names: running}
		case ls.Generation != nil:
			step = Step{Kind: "thinking"}
		default:
			step = Step{Kind: "working"}
		}
		return RunState{
			Kind: "busy",
			Work: &Work{
				StartedAt: startedAt,
				Rounds:    ls.Run.Turns,
				Step:      step,
			},
		}, startedAt
	}
	if ls.RunFailure == nil {
		return RunState{Kind: "idle"}, NoTime
	}
	reason := string(ls.RunFailure.Reason)
	if reason == "aborted" {
		return RunState{Kind: "stopped", Reason: reason}, NoTime
	}
	detail := ""
	if ls.RunFailure.Detail != nil {
		detail = *ls.RunFailure.Detail
	}
	return RunState{
		Kind:   "failed",
		Reason: reason,
		Detail: detail,
	}, NoTime
}

// Report computes the next whole or changes report for obs, sends it, and processes
// the server's ReportAnswer (applied / sendWhole / behind / stale / gone).
// Returns the server answer kind ("" if nothing changed or already gone).
func (r *Reporter) Report(ctx context.Context, obs ReporterObservation) (string, error) {
	for {
		r.mu.Lock()
		if r.gone {
			r.mu.Unlock()
			return "", nil
		}
		snap := snapshotOf(obs)
		rep := r.buildReportLocked(snap)
		if rep == nil {
			r.mu.Unlock()
			return "", nil
		}
		sendFn := r.send
		r.mu.Unlock()

		ans, err := sendFn(ctx, rep)
		if err != nil {
			r.mu.Lock()
			r.whole = true
			r.mu.Unlock()
			return "", err
		}
		ansKind := jsonStr(ans, "kind")
		r.mu.Lock()
		switch ansKind {
		case "applied":
			r.applied = snap
			r.whole = false
			r.mu.Unlock()
			return "applied", nil
		case "sendWhole":
			r.whole = true
			r.mu.Unlock()
			continue
		case "behind":
			r.seq = jsonInt64(ans, "seq")
			r.whole = true
			r.mu.Unlock()
			continue
		case "stale":
			r.mu.Unlock()
			return "stale", nil
		case "gone":
			r.gone = true
			r.mu.Unlock()
			return "gone", nil
		default:
			r.mu.Unlock()
			return ansKind, nil
		}
	}
}

// Gone reports whether the server answered "gone" and the reporter stopped.
func (r *Reporter) Gone() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.gone
}

func snapshotOf(obs ReporterObservation) *reporterSnapshot {
	convs := make(map[ConversationKey]ConversationInfo, len(obs.Conversations))
	busy := 0
	var lastMsg, answeredAt EpochMs
	mainRun := RunState{Kind: "idle"}
	for _, c := range obs.Conversations {
		convs[c.Conversation] = c
		if c.Run.Kind == "busy" {
			busy++
		}
		if c.Conversation == MainConversation {
			mainRun = c.Run
		}
		if obs.TopLevel == nil || obs.TopLevel[c.Conversation] || c.Conversation == MainConversation {
			if c.LastActivityAt > lastMsg {
				lastMsg = c.LastActivityAt
			}
		}
	}
	var wakeAt delta.JsonValue
	if obs.WakeAt != nil {
		wakeAt = int64(*obs.WakeAt)
	}
	return &reporterSnapshot{
		run:           mainRun,
		busy:          busy,
		conversations: convs,
		lastMessageAt: lastMsg,
		answeredAt:    answeredAt,
		wakeAt:        wakeAt,
		active:        obs.Active,
	}
}

func (r *Reporter) buildReportLocked(now *reporterSnapshot) *delta.JsonObject {
	if r.whole || r.applied == nil {
		r.seq++
		convArr := make([]any, 0, len(now.conversations))
		for _, c := range now.conversations {
			convArr = append(convArr, c.toJSON())
		}
		return delta.JsonObjectOf(
			"kind", "whole",
			"seq", r.seq,
			"run", now.run.toJSON(),
			"busy", now.busy,
			"conversations", convArr,
			"lastMessageAt", int64(now.lastMessageAt),
			"answeredAt", int64(now.answeredAt),
			"wakeAt", now.wakeAt,
			"active", now.active,
		)
	}

	applied := r.applied
	obj := delta.JsonObjectOf("kind", "changes")
	changed := false

	if !sameRunState(applied.run, now.run) {
		obj.Set("run", now.run.toJSON())
		changed = true
	}
	if applied.busy != now.busy {
		obj.Set("busy", now.busy)
		changed = true
	}
	var changedConvs []any
	for key, info := range now.conversations {
		prev, ok := applied.conversations[key]
		if !ok || !sameConversationInfo(prev, info) {
			changedConvs = append(changedConvs, info.toJSON())
		}
	}
	if len(changedConvs) > 0 {
		obj.Set("conversations", changedConvs)
		changed = true
	}
	var ended []any
	for key := range applied.conversations {
		if _, ok := now.conversations[key]; !ok {
			ended = append(ended, string(key))
		}
	}
	if len(ended) > 0 {
		obj.Set("ended", ended)
		changed = true
	}
	if applied.lastMessageAt != now.lastMessageAt {
		obj.Set("lastMessageAt", int64(now.lastMessageAt))
		changed = true
	}
	if applied.answeredAt != now.answeredAt {
		obj.Set("answeredAt", int64(now.answeredAt))
		changed = true
	}
	if applied.wakeAt != now.wakeAt {
		obj.Set("wakeAt", now.wakeAt)
		changed = true
	}
	if applied.active != now.active {
		obj.Set("active", now.active)
		changed = true
	}
	if !changed {
		return nil
	}
	r.seq++
	obj.Set("seq", r.seq)
	return obj
}

func sameRunState(a, b RunState) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case "busy":
		if a.Work == nil || b.Work == nil {
			return a.Work == b.Work
		}
		return a.Work.StartedAt == b.Work.StartedAt &&
			a.Work.Rounds == b.Work.Rounds &&
			a.Work.Step.Kind == b.Work.Step.Kind &&
			slices.Equal(a.Work.Step.Names, b.Work.Step.Names)
	case "failed":
		return a.Reason == b.Reason && a.Detail == b.Detail
	case "stopped":
		return a.Reason == b.Reason
	default:
		return true
	}
}

func sameConversationInfo(a, b ConversationInfo) bool {
	return a.Name == b.Name &&
		a.LastActivityAt == b.LastActivityAt &&
		sameLocation(a.Location, b.Location) &&
		sameModelChoice(a.Model, b.Model) &&
		sameRunState(a.Run, b.Run)
}

// ServeSubagentsRegistry serves the worker registry `p4.sessions.subagents` v1
// (first contribution by plugin name, fallback NoSubagents).
//
// Upstream: apps/p4/plugins/sessions/worker.ts:15.
func ServeSubagentsRegistry(h host.FacetHost) error {
	return h.Serve(
		base.EraseRegistry(SubagentsRegistry),
		registries.RegistryProvider[any, any]{
			Compose: func(table registries.RegistryTable[any], _ registries.ComposeContext) (any, error) {
				if len(table) == 0 {
					return NoSubagents, nil
				}
				if m, ok := table[0].Value.(SubagentsMap); ok && m != nil {
					return m, nil
				}
				return NoSubagents, nil
			},
		},
		host.ServeOptions{},
	)
}

// WorkerFacet builds the sessions plugin's worker Chord facet:
//   - Subagents registry (p4.sessions.subagents)
//   - SessionStart (p4.sessions.start)
//   - FollowedConversation (p4.sessions.followed-conversation)
//   - AgentConversation (p4.sessions.agent-conversation)
//
// Upstream: apps/p4/plugins/sessions/worker.ts:14-21.
func WorkerFacet() host.HostFacet {
	return host.HostFacet{
		Name: PluginName,
		Facet: host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
			if err := ServeSubagentsRegistry(fh); err != nil {
				return err
			}
			if err := ServeStart(fh); err != nil {
				return err
			}
			return ServeAgentConversation(fh)
		}),
	}
}

// Ensure durable package reference is retained for type compatibility.
var _ = durable.ROOT_CONVERSATION_ID
