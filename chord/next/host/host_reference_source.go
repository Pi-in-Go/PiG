package host

import (
	"context"
	"slices"
	"sync"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/state"
	"github.com/Pi-in-Go/PiG/internal/watchentered"
)

// Ports packages/chord/src/host/reference-source.ts
//
// A reference's member as consumers follow it (decision "References are the only indirection", §7): a consumer's
// watches and derives over `ref.member` (or a key of a keyed member) attach here, and this passes them straight through
// to the object instance's own document or derive (its watches and subscribers subscribe there: no extra hop on
// commits, the commit's value and ops by reference). When the reference's target moves to a new instance (or a new
// object of its identity), it moves them and sends one frame, a diff from the last value; while it points at nothing it
// keeps the last value (a pointer, no copy), with one `failed` call when its target failed (none while it loads).

// sourceKind is where a reference's source stands: never had a value (`unbound`: reads fail with what its reference has
// instead), following an instance's member, holding its last value while pointing at nothing (`failure` while its target
// is failed or denied: new watches start with it; `told`: its watches got a failure since that value, so the next is
// whole), failed (a member its target's live variant lacks, or its compute threw when it was held: reads fail, `last` is
// the last good value) or ended with its reference, keeping what a read gave then (`kept`: nil when it had no value).
type sourceKind uint8

const (
	sourceUnbound sourceKind = iota
	sourceBound
	sourceHeld
	sourceFailed
	sourceEnded
)

type keptKind uint8

const (
	keptValue keptKind = iota
	keptFailed
)

// keptState is what a read of a member gives, kept once its reference ended (its last state): its value, or the member's
// own failure (a member not granted, a derive that threw), which reads fail with.
type keptState struct {
	kind  keptKind
	value delta.JsonValue
	err   error
}

type sourceState struct {
	kind sourceKind
	// source is the bound member.
	source state.DeriveSource
	// value is the held value.
	value delta.JsonValue
	// failure is the failure a held value is held with; nil while its target loads (Pi's `NO_FAILURE`).
	failure error
	told    bool
	// err is the failure of a failed source, or the end of an ended one.
	err error
	// last is a failed source's last good value, when hasLast.
	last    delta.JsonValue
	hasLast bool
	// kept is an ended source's last state (nil when it had no value).
	kept *keptState
}

// sourceOwner is a reference owning its sources: what a read of one that never had a value fails with.
type sourceOwner interface {
	none() error
}

// memberFollows is the reference of a followed member's source (ERNDL-1242), told when the member is followed through it.
type memberFollows interface {
	label() string
	memberFollowed(member string, followed bool)
}

type followedMemberInfo struct {
	member    string
	reference memberFollows
}

var sourceEndedWatch = chord.WatchEnd{Kind: chord.WatchEnded}

type sourceShownKind uint8

const (
	shownNothing sourceShownKind = iota
	shownTold
	shownToldNoLast
	shownValue
)

// sourceFramed is what a source's watches had at a re-bind, until the re-bind's frame.
type sourceFramed struct {
	kind  sourceShownKind
	value delta.JsonValue
}

// sourceWatch adapts a Watch to the subscriber shape Pi's Watch has itself: a subscriber is told apart by identity, so
// one adapter lives as long as its watch.
type sourceWatch struct{ watch *chord.Watch[delta.JsonValue] }

var _ state.Subscriber = (*sourceWatch)(nil)

func (w *sourceWatch) Advance(call chord.WatchCall[delta.JsonValue], ctx context.Context) {
	w.watch.Advance(ctx, call)
}

func (w *sourceWatch) End(end chord.WatchEnd) { w.watch.EndWith(end) }

func (w *sourceWatch) EndAfterDelivery() { w.watch.EndAfterDelivery() }

// referenceSource is one member (or key) of one reference. Bound, it is a dependent of the instance's member (its own
// dependents are marked with it); its watches and subscribers subscribe to that member itself, so the member's frames
// reach them as they are, and a derive member stays lazy while nothing follows it; holding or moving moves them.
type referenceSource struct {
	state.Source
	state sourceState
	// scheduler is the delivery scheduler of the batch its watches run on.
	scheduler *chord.DeliveryScheduler
	// passed is its watches and subscribers, each subscribed to the bound member while bound; held, they get nothing.
	passed []state.Subscriber
	// framed is what its watches had at a re-bind, until the re-bind's frame.
	framed *sourceFramed
	// owner is its reference.
	owner sourceOwner
	// unseen_, while its reference has not seen the member (it joined a shared remote object and no value arrived since),
	// tells whether it has now; the member's failure then shows no last value.
	unseen_ func() bool
	// followed is set when this source backs a followed state member (ERNDL-1242).
	followed *followedMemberInfo
}

var (
	_ state.SourceHandle = (*referenceSource)(nil)
	_ state.Dependent    = (*referenceSource)(nil)
)

func newReferenceSource(batch *state.Batch, scheduler *chord.DeliveryScheduler, owner sourceOwner, followed *followedMemberInfo) *referenceSource {
	s := &referenceSource{scheduler: scheduler, owner: owner, followed: followed}
	s.Init(batch, s)
	return s
}

func (s *referenceSource) asleep() bool {
	return s.followed != nil && s.Followers() == 0
}

func (s *referenceSource) notFollowed() *data.ChordError {
	return data.NewChordError(data.ChordErrorInit{
		Code:    data.CodeNotReady,
		Message: s.followed.member + ": a followed member has a value only while something follows it",
	}, nil)
}

func (s *referenceSource) followedMember() *followedMemberInfo {
	return s.followed
}

// Followed is called on 0->1 follower transition.
func (s *referenceSource) Followed() {
	if s.state.kind == sourceEnded {
		return
	}
	if handle, ok := s.boundHandle(); ok {
		handle.Follow()
	}
	if s.followed == nil {
		return
	}
	s.followed.reference.memberFollowed(s.followed.member, true)
	s.availabilityChanged()
}

// Unfollowed is called on 1->0 follower transition.
func (s *referenceSource) Unfollowed() {
	if s.state.kind == sourceEnded {
		return
	}
	if handle, ok := s.boundHandle(); ok {
		handle.Unfollow()
	}
	if s.followed == nil {
		return
	}
	if s.state.kind == sourceHeld {
		s.state = sourceState{kind: sourceUnbound}
	} else if s.state.kind == sourceFailed && s.state.hasLast {
		s.state.last, s.state.hasLast = nil, false
	}
	s.followed.reference.memberFollowed(s.followed.member, false)
	s.availabilityChanged()
}

func (s *referenceSource) availabilityChanged() {
	if s.DependentSet().Len() > 0 {
		_ = s.Batch().Within(func() error {
			s.Invalidate()
			return nil
		}, context.Background()) //portlint:allow ctxbackground host-owned background read lifecycle
	}
}

// unseen: its reference has not seen the member until seen says so: until then a failure of the member it follows shows
// no last value (as a fresh failed snapshot), in reads, watches, holds and vanishings alike.
func (s *referenceSource) unseen(seen func() bool) { s.unseen_ = seen }

// Ended reports whether its reference ended, or the reference's member it forwards to directly did (a re-exposure of
// an ended reference, chains too): nothing reaches a watch of it from there, so a watch waiting to open rejects.
func (s *referenceSource) Ended() bool { return s.endErr() != nil }

// endErr is the end's error of its reference, or of the reference it forwards to directly (Ended): what a watch with
// nothing to open at rejects with, never the member's failure a read keeps.
func (s *referenceSource) endErr() error {
	if s.state.kind == sourceEnded {
		return s.state.err
	}
	if s.state.kind == sourceBound {
		if inner, ok := s.state.source.(*referenceSource); ok {
			return inner.endErr()
		}
	}
	return nil
}

// unbound is whether it never had a value (a watch waits for its reference's values first).
func (s *referenceSource) unbound() bool { return s.state.kind == sourceUnbound }

// Value is the bound member's value, the held one, the kept state once ended, or the failure.
func (s *referenceSource) Value() (delta.JsonValue, error) {
	if s.state.kind == sourceEnded {
		if s.state.kept == nil {
			return nil, s.state.err
		}
		return readKept(s.state.kept)
	}
	if s.asleep() {
		return nil, s.notFollowed()
	}
	switch s.state.kind {
	case sourceBound:
		return s.state.source.Value()
	case sourceHeld:
		// A derive over a failed reference's member computes on its last value too (owner, G2: A).
		return s.state.value, nil
	case sourceUnbound:
		return nil, s.owner.none()
	}
	return nil, s.state.err
}

// kept is what a read gives now, to keep: the bound member's, its held value, its failure, its kept state once ended;
// nil while it has no value (never had one, or a followed member nothing follows).
func (s *referenceSource) kept() *keptState {
	switch s.state.kind {
	case sourceEnded:
		return s.state.kept
	case sourceUnbound:
		return nil
	}
	if s.asleep() {
		return nil
	}
	switch s.state.kind {
	case sourceBound:
		return keptOf(s.state.source)
	case sourceHeld:
		return &keptState{kind: keptValue, value: s.state.value}
	default:
		return &keptState{kind: keptFailed, err: s.state.err}
	}
}

// Start is what a new watch starts at: the bound member's start, the held value (after its failure), or the failure;
// StartNone while a followed member nothing follows, or before its reference's first value.
func (s *referenceSource) Start() state.WatchStart {
	current := s.state
	if s.asleep() && current.kind != sourceEnded {
		return state.NoneStart
	}
	switch current.kind {
	case sourceBound:
		return s.startOf(current.source)
	case sourceHeld:
		if current.failure == nil {
			return state.WatchStart{Kind: state.StartValue, Value: current.value}
		}
		return state.WatchStart{Kind: state.StartFailed, Error: current.failure, HasLast: true, Last: current.value}
	case sourceFailed:
		return state.WatchStart{Kind: state.StartFailed, Error: current.err, HasLast: current.hasLast, Last: current.last}
	case sourceUnbound:
		err := s.owner.none()
		if state.NotReady(err) {
			return state.NoneStart
		}
		return state.WatchStart{Kind: state.StartFailed, Error: err}
	case sourceEnded:
		// Its last state, which never moves (a watch through a re-exposure opens at it); none: its end's error.
		if current.kept != nil {
			if current.kept.kind == keptValue {
				return state.WatchStart{Kind: state.StartValue, Value: current.kept.value}
			}
			return state.WatchStart{Kind: state.StartFailed, Error: current.kept.err}
		}
		return state.WatchStart{Kind: state.StartFailed, Error: current.err}
	}
	return state.WatchStart{Kind: state.StartFailed, Error: current.err}
}

// OpenWatch is a watch subscribed to the bound member itself (as `Source.openWatch` starts one: on a failed member at
// its last good value, the failure first).
func (s *referenceSource) OpenWatch(ctx context.Context) (*chord.Watch[delta.JsonValue], error) {
	if err := s.Batch().AssertOutside("watch"); err != nil {
		return nil, err
	}
	s.Follow()
	var (
		watch *chord.Watch[delta.JsonValue]
		start state.WatchStart
	)
	func() {
		defer s.Unfollow()
		start = s.Start()
		if start.Kind == state.StartNone {
			return
		}
		if start.Kind == state.StartFailed && !start.HasLast {
			return
		}
		value := start.Value
		if start.Kind == state.StartFailed {
			value = start.Last
		}
		subscriber := &sourceWatch{}
		var unsubOnce sync.Once
		unsub := func() { unsubOnce.Do(func() { s.Unsubscribe(subscriber) }) }
		// The watch ends from goroutines of its own too (an aborted context's listener): its detach is a section of the host.
		// If Stop() is called from inside that same host section while Abort() is waiting for it, run unsub inline once.
		watchentered.WithInlineDetach(func() bool {
			if !s.Batch().InSection() {
				return false
			}
			unsub()
			return true
		}, func() {
			watch = chord.NewWatch(value, func() { s.Batch().Section(unsub) }, s.Batch().ReportListener)
		})
		subscriber.watch = watch
		if s.scheduler != nil {
			watch.On(s.scheduler)
		}
		s.Subscribe(subscriber)
	}()
	if start.Kind == state.StartNone {
		return nil, s.Unreadable()
	}
	if start.Kind == state.StartFailed && !start.HasLast {
		if end := s.endErr(); end != nil {
			return nil, end
		}
		return nil, start.Error
	}
	if ctx.Done() != nil {
		watch.ObserveAbort(ctx)
	}
	if start.Kind == state.StartFailed {
		watch.Fail(ctx, data.KeptError(start.Error))
	}
	return watch, nil
}

// inUse is whether anything follows it: a watch, a subscriber or a derive (moving or ending it then needs a batch).
func (s *referenceSource) inUse() bool { return s.Watched() || s.DependentSet().Len() > 0 }

// Watched is whether a watch or a subscriber follows it (through the bound member).
func (s *referenceSource) Watched() bool { return len(s.passed) > 0 }

// Subscribe feeds subscriber the bound member's frames (it subscribes there) and the moves' frames.
func (s *referenceSource) Subscribe(subscriber state.Subscriber) {
	if slices.Contains(s.passed, subscriber) {
		return
	}
	s.passed = append(s.passed, subscriber)
	if handle, ok := s.boundHandle(); ok {
		handle.Subscribe(subscriber)
	}
	s.Follow()
}

// Unsubscribe is as Source.Unsubscribe.
func (s *referenceSource) Unsubscribe(subscriber state.Subscriber) {
	at := slices.Index(s.passed, subscriber)
	if at < 0 {
		return
	}
	s.passed = slices.Delete(s.passed, at, at+1)
	if handle, ok := s.boundHandle(); ok {
		handle.Unsubscribe(subscriber)
	}
	s.Unfollow()
}

// Invalidate is the bound member changed: its dependents are marked (its frames reach the subscribers directly).
func (s *referenceSource) Invalidate() {
	for _, dependent := range s.DependentSet().Snapshot() {
		dependent.Invalidate()
	}
}

// SourceRetired is the bound member's document was retired: its dependents carry the flag on.
func (s *referenceSource) SourceRetired(visited map[state.Dependent]struct{}) {
	for _, dependent := range s.DependentSet().Snapshot() {
		dependent.SourceRetired(visited)
	}
}

// bind follows source, an instance's member, inside a batch: watches get one frame from the last value (a full one after
// a failure); derives downstream are marked and recompute, a failed one included (self-healing).
func (s *referenceSource) bind(source state.DeriveSource) {
	if s.state.kind == sourceEnded || (s.state.kind == sourceBound && s.state.source == source) {
		return
	}
	s.leave()
	if s.Watched() {
		kind, value := s.shown()
		s.framed = &sourceFramed{kind: kind, value: value}
	}
	s.state = sourceState{kind: sourceBound, source: source}
	s.hook(source)
	// Marks the derives downstream: a failed one recomputes too (self-healing).
	s.Changed()
}

// hold: its target loads (a restart, a retry, a new object not live yet): it keeps its last value, and tells nothing.
func (s *referenceSource) hold() {
	switch s.state.kind {
	case sourceHeld:
		// Its watches had the failure: the next value stays whole (`told`).
		s.state.failure = nil
	case sourceBound:
		s.keep(nil)
	}
}

// fail: its target failed (err: its cause's, a refused version's, a removed type's), inside a batch: it keeps its last
// value, its watches and subscribers get one failure call (once per failure) and stay open.
func (s *referenceSource) fail(err *data.ChordError, ctx context.Context) {
	kept := data.KeptChordError(err)
	switch s.state.kind {
	case sourceHeld:
		if s.state.failure != nil {
			return
		}
		s.state = sourceState{kind: sourceHeld, value: s.state.value, failure: kept, told: true}
	case sourceBound:
		if !s.keep(kept) {
			return
		}
	default:
		return
	}
	s.call(chord.WatchCall[delta.JsonValue]{Kind: chord.WatchCallFailed, Error: kept}, ctx)
}

// vanish: its target's live variant lacks the member, inside a batch: reads fail with err; watches and subscribers get
// one failure call and stay open (a later instance may bring the member back, as `[["r", value]]`).
func (s *referenceSource) vanish(err *data.ChordError, ctx context.Context) {
	if s.state.kind == sourceEnded {
		return
	}
	var last delta.JsonValue
	hasLast := false
	if s.state.kind != sourceUnbound {
		last, hasLast = s.lastGood()
	}
	s.failWith(err, last, hasLast, ctx)
}

// failWith fails with err, keeping last as its last good value: one failure call, and its dependents marked.
func (s *referenceSource) failWith(err *data.ChordError, last delta.JsonValue, hasLast bool, ctx context.Context) {
	s.leave()
	kept := data.KeptChordError(err)
	s.state = sourceState{kind: sourceFailed, err: kept, last: last, hasLast: hasLast}
	s.call(chord.WatchCall[delta.JsonValue]{Kind: chord.WatchCallFailed, Error: kept}, ctx)
	s.Changed()
}

// end: its reference ended, inside a batch: it keeps kept, what a read gave when its reference let go (taken before its
// target could drop the member it reads: reads return it, nil fails with err), its watches and pass-through subscribers
// end `ended`, and derives over it are marked (an admission over it learns of the end so, and fails closed).
func (s *referenceSource) end(err *data.ChordError, kept *keptState) {
	s.leave()
	// Ended first: whatever stops following it now changes nothing (its reference told its object it left).
	s.state = sourceState{kind: sourceEnded, err: data.KeptChordError(err), kept: kept}
	s.framed = nil
	// A copy: an ending watch unsubscribes itself. Each subscriber dropped is a follow let go of.
	passed := slices.Clone(s.passed)
	s.passed = nil
	for _, subscriber := range passed {
		s.Unfollow()
		subscriber.End(sourceEndedWatch)
	}
	for _, dependent := range s.DependentSet().Snapshot() {
		dependent.Invalidate()
	}
}

// Deliver delivers a move's frame: the diff from the watches' value to the new member's.
func (s *referenceSource) Deliver(ctx context.Context) error {
	framed := s.framed
	s.framed = nil
	if framed == nil {
		return nil
	}
	start := s.Start()
	if start.Kind == state.StartNone {
		return nil
	}
	if start.Kind == state.StartFailed {
		// Told a failure with nothing to start at, a move to a member failed with a last good value, or onto an ended
		// reference's member (a re-exposure), is what a watch waiting to open checks again (ERNDL-1797); no second
		// failure call.
		if framed.kind == shownToldNoLast {
			if start.HasLast || s.Ended() {
				s.TellRecheck()
			}
		} else if framed.kind != shownTold {
			s.call(chord.WatchCall[delta.JsonValue]{Kind: chord.WatchCallFailed, Error: data.KeptError(start.Error)}, ctx)
		}
		return nil
	}
	after := start.Value
	if framed.kind == shownValue && state.Identical(after, framed.value) {
		return nil
	}
	var ops []delta.Op
	if framed.kind == shownValue {
		ops = delta.DiffRevisions(framed.value, after)
	} else {
		ops = []delta.Op{{"r", after}}
	}
	if len(ops) > 0 {
		s.call(chord.WatchCall[delta.JsonValue]{Kind: chord.WatchCallValue, Value: after, Ops: ops}, ctx)
	}
	return nil
}

// keep stops following the bound member and keeps its value (failure: the failure it is held with); a member whose
// value throws becomes failed, one with none keeps nothing. It reports whether its watches are still to be told
// failure: not when it keeps no value, nor when they had a failure of this episode already (a re-exposed reference's
// member held through its own object's failure).
func (s *referenceSource) keep(failure error) bool {
	src := s.state.source
	start := state.NoneStart
	if !s.asleep() {
		start = s.startOf(src)
	}
	// Another reference's member held through its object's failure: its reads give its value (a failed member's
	// fail), while its watches, which are ours too, had that failure (its start).
	var held *keptState
	if start.Kind == state.StartFailed {
		if refSrc, ok := src.(*referenceSource); ok {
			held = refSrc.kept()
		}
	}
	s.leave()
	if held != nil && held.kind == keptValue {
		s.state = sourceState{kind: sourceHeld, value: held.value, failure: failure, told: true}
		return false
	}
	switch start.Kind {
	case state.StartValue:
		s.state = sourceState{kind: sourceHeld, value: start.Value, failure: failure, told: failure != nil}
		return true
	case state.StartFailed:
		s.state = sourceState{kind: sourceFailed, err: data.KeptError(start.Error), last: start.Last, hasLast: start.HasLast}
		return false
	default:
		s.state = sourceState{kind: sourceUnbound}
		return false
	}
}

// startOf is what the member it follows starts at: its value, or its failure with its last good value, none while its
// reference has not seen the member (unseen; seen once, it stays seen), or StartNone.
func (s *referenceSource) startOf(source state.DeriveSource) state.WatchStart {
	handle, isSource := source.(state.SourceHandle)
	if !isSource {
		value, err := source.Value()
		if err != nil {
			return state.WatchStart{Kind: state.StartFailed, Error: err}
		}
		return state.WatchStart{Kind: state.StartValue, Value: value}
	}
	start := handle.Start()
	if start.Kind != state.StartFailed || s.unseen_ == nil {
		return start
	}
	if !s.unseen_() {
		return state.WatchStart{Kind: state.StartFailed, Error: start.Error}
	}
	s.unseen_ = nil
	return start
}

// call is a call of its own (a move's frame, a failure) to its watches and subscribers.
func (s *referenceSource) call(call chord.WatchCall[delta.JsonValue], ctx context.Context) {
	for _, subscriber := range slices.Clone(s.passed) {
		subscriber.Advance(call, ctx)
	}
}

// shown is what its watches have before a move: value, told, or nothing.
func (s *referenceSource) shown() (sourceShownKind, delta.JsonValue) {
	if s.state.kind == sourceHeld && s.state.told {
		return shownTold, nil
	}
	start := s.Start()
	switch start.Kind {
	case state.StartValue:
		return shownValue, start.Value
	case state.StartFailed:
		if !start.HasLast {
			return shownToldNoLast, nil
		}
		return shownTold, nil
	default:
		return shownNothing, nil
	}
}

// TellRecheck tells its watches and subscribers, which it holds itself, to check it again (ERNDL-1797).
func (s *referenceSource) TellRecheck() {
	for _, subscriber := range slices.Clone(s.passed) {
		if recheck, ok := subscriber.(state.RecheckSubscriber); ok {
			recheck.Recheck()
		}
	}
}

// lastGood is its last good value, which watches opened while it is failed start at; none when it never had one.
func (s *referenceSource) lastGood() (delta.JsonValue, bool) {
	start := s.Start()
	switch start.Kind {
	case state.StartValue:
		return start.Value, true
	case state.StartFailed:
		return start.Last, start.HasLast
	default:
		return nil, false
	}
}

// boundHandle is the bound member when it is a Source (Pi's `instanceof Source`: a constant is not).
func (s *referenceSource) boundHandle() (state.SourceHandle, bool) {
	if s.state.kind != sourceBound {
		return nil, false
	}
	handle, ok := s.state.source.(state.SourceHandle)
	return handle, ok
}

// hook starts reading source: its changes mark this source's dependents, its frames reach the subscribers.
func (s *referenceSource) hook(source state.DeriveSource) {
	handle, ok := source.(state.SourceHandle)
	if !ok {
		return
	}
	handle.DependentSet().Add(s)
	for _, subscriber := range s.passed {
		handle.Subscribe(subscriber)
	}
	if s.Followers() > 0 {
		handle.Follow()
	}
}

// leave stops following the bound source, when bound: no more marks or frames from it.
func (s *referenceSource) leave() {
	handle, ok := s.boundHandle()
	if !ok {
		return
	}
	handle.DependentSet().Delete(s)
	for _, subscriber := range s.passed {
		handle.Unsubscribe(subscriber)
	}
	if s.Followers() > 0 {
		handle.Unfollow()
	}
}

// readKept is a read of a kept state: its value, or its failure.
func readKept(kept *keptState) (delta.JsonValue, error) {
	if kept.kind == keptFailed {
		return nil, kept.err
	}
	return kept.value, nil
}

// keptOf is what a read of source (an instance's member, or another reference's) gives now, to keep: its value as it has
// it (a derive computes only when dirty), the member's own failure, or nil (a followed member nothing follows, one not
// run yet). A reference's source answers as its reads do: its last value while its target is failed or denied.
func keptOf(source state.DeriveSource) *keptState {
	if refSrc, ok := source.(*referenceSource); ok {
		return refSrc.kept()
	}
	handle, ok := source.(state.SourceHandle)
	if !ok {
		val, err := source.Value()
		if err != nil {
			return &keptState{kind: keptFailed, err: state.HandedOut(err)}
		}
		return &keptState{kind: keptValue, value: val}
	}
	start := handle.Start()
	if start.Kind == state.StartValue {
		return &keptState{kind: keptValue, value: start.Value}
	}
	if start.Kind == state.StartFailed {
		return &keptState{kind: keptFailed, err: state.HandedOut(start.Error)}
	}
	return nil
}
