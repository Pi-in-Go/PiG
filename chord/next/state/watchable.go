package state

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"

	"github.com/Pi-in-Go/PiG/chord"
	chordctx "github.com/Pi-in-Go/PiG/chord/context"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/internal/watchentered"
)

// Ports packages/chord/src/state/watchable.ts (Subscriber, WatchStart, handedOut, Dependent, Source, constant,
// Constant). Chord's JSON watchables: sources (documents and derives, with their watches and dependent derives) and
// constants.

// StartKind tags a WatchStart and a NativeStart: the value a new watch starts at, or the failure its source is in.
type StartKind string

const (
	// StartValue is a start at the source's value.
	StartValue StartKind = "value"
	// StartFailed is a start while the source is failed, with the failure and its last good value, if it had one.
	StartFailed StartKind = "failed"
	// StartNone is no value because nothing follows it yet, or it has not run yet (ERNDL-1242).
	StartNone StartKind = "none"
)

// NoneStart is no value to start at (a WatchStart), shared (ERNDL-1242).
var NoneStart = WatchStart{Kind: StartNone}

// Subscriber is a synchronous subscriber of a source (a hold over a link, a reference's member): fed the source's call inside
// the batch that made it, before the batch ends, so everything one commit changed can leave in one message. The watch's
// own sink shape (Watch.Advance, Watch.EndWith). A Subscriber must be comparable (a pointer): a source tells them apart.
type Subscriber interface {
	// Advance is the source's call of this batch, in its batch's ctx: a value (the ops from the previous one, and whether
	// its document was retired in it, or for a derive one of its sources' documents), or a failure it may recover from;
	// the next value after a failure is [["r", value]].
	Advance(call chord.WatchCall[delta.JsonValue], ctx context.Context)
	// End is the source ended for good with end; nothing follows, and the subscriber is dropped.
	End(end chord.WatchEnd)
	// EndAfterDelivery is the source ended for good after its last call (a followed runtime ended): a subscriber
	// delivering later (a watch) ends ended once it delivered what it was given, others end now.
	EndAfterDelivery()
}

// RecheckSubscriber is an optional interface a Subscriber implements to be told to check the source again though this
// batch gave no call (ERNDL-1797): its subscribers were told a failure with no last good value, and in this batch it
// gained one (a value and a failure in one batch, a derive read mid-batch, a reference's move to a member failed after
// a value) or, for a reference's member, its move made it ended. No second failure call is sent; only a subscriber
// waiting to open a watch (OpenWhenValued) takes it.
type RecheckSubscriber interface {
	Recheck()
}

// WatchStart is what a new watch of a source starts at (design §11): its value (Kind StartValue, Value), or, while it is
// failed, the failure (Kind StartFailed, Error) and its last good value Last, when HasLast; with no last value a watch
// cannot start, there is nothing to start at. Pi's `last: undefined` is HasLast false, which a JSON null Last is not.
type WatchStart struct {
	Kind    StartKind
	Value   delta.JsonValue
	Error   error
	HasLast bool
	Last    delta.JsonValue
}

// HandedOut forwards to data.HandedOut (kept here for callers that still import it from state).
func HandedOut(err error) error { return data.HandedOut(err) }

// Dependent is what reads a source and is marked by its changes: a derive, or a reference's member forwarding to derives
// (Source.dependents). A Dependent must be comparable (a pointer).
type Dependent interface {
	// Invalidate is the source changed in the current batch: flags only, no compute.
	Invalidate()
	// SourceRetired is a source's document was retired in the current batch (rule 21); visited keeps a diamond walked
	// once.
	SourceRetired(visited map[Dependent]struct{})
}

// DependentSet is Pi's `Set<Dependent>`: the derives and registry tables reading a source, in the order they started to;
// each removes itself when it stops. It is safe for concurrent use; Snapshot is never mutated.
type DependentSet struct{ set orderedSet[Dependent] }

// Add adds dependent unless it is a member.
func (s *DependentSet) Add(dependent Dependent) { s.set.Add(dependent) }

// Delete removes dependent and reports whether it was a member.
func (s *DependentSet) Delete(dependent Dependent) bool { return s.set.Delete(dependent) }

// Len is the number of dependents.
func (s *DependentSet) Len() int { return s.set.Len() }

// Clear removes every dependent.
func (s *DependentSet) Clear() { s.set.Clear() }

// Snapshot returns the dependents in the order they were added; the caller must not modify the slice, which a later Add
// or Delete does not change.
func (s *DependentSet) Snapshot() []Dependent { return s.set.Snapshot() }

// DeriveInput is what a derive reads: a JSON source or constant, or a native source (a writable, a registry value,
// ref.state).
type DeriveInput interface {
	// DeriveValue is the value the derive computes from: its source's `.value`, which a failing JSON source throws and a
	// native source keeps at its last good value.
	DeriveValue() (any, error)
	// DependentSet is the set the derive adds itself to; nil for a constant, which never changes.
	DependentSet() *DependentSet
}

// DeriveSource is a JSON watchable as Chord follows it (a state member, a JSON derive source): a Source, or a Constant.
type DeriveSource interface {
	DeriveInput
	// Value is the current value; the error is what Pi's getter throws (a failed derive's failure).
	Value() (delta.JsonValue, error)
}

// SourceImpl is what a Source needs of the type that embeds it, the Go form of Pi's abstract and virtual members. Value
// and Deliver are the embedder's own; Start and OpenWatch are promoted from Source unless the embedder defines them (an
// override calls the base through the embedded Source).
type SourceImpl interface {
	// Value is the current value; the error is what the getter throws.
	Value() (delta.JsonValue, error)
	// Deliver delivers this batch's frame to its watches; called once per batch that listed it with Changed.
	Deliver(ctx context.Context) error
	// Ended reports whether this source ended for good (promoted from Source as false unless overridden).
	Ended() bool
	// Start is what a new watch starts at; a source that can fail and recover tells its failure (WatchStart).
	Start() WatchStart
	// OpenWatch is Watch without the Promise.
	OpenWatch(ctx context.Context) (*chord.Watch[delta.JsonValue], error)
}

// SourceHandle is a Source as other layers hold it, whatever embeds it: Pi's `Source` as a type. An embedder satisfies it
// through the members Source provides and the ones it defines (Value, Deliver).
type SourceHandle interface {
	DeriveSource
	Watched() bool
	Followers() int
	Follow()
	Unfollow()
	Watch(ctx context.Context) (chord.WatchHandle[delta.JsonValue], error)
	OpenWatch(ctx context.Context) (*chord.Watch[delta.JsonValue], error)
	Ended() bool
	Start() WatchStart
	NotifyFirstFailure(notify func(), ctx context.Context)
	Subscribe(subscriber Subscriber)
	Unsubscribe(subscriber Subscriber)
	Deliver(ctx context.Context) error
}

// followHooks is an optional hook interface implemented by Source embedders that react to follower transitions (0->1 and 1->0).
type followHooks interface {
	Followed()
	Unfollowed()
}

// Source is a changing value on a host (a singleton document, a derive, a replica): its watches and subscribers get one
// frame per batch that changed it, and the derives reading it are marked dirty when it changes. It is embedded by value
// and initialized with Init: `s := &Foo{}; s.Source.Init(batch, s)`.
type Source struct {
	impl SourceImpl
	// batch is the host's batch.
	batch *Batch
	// dependents is the derives reading this source (and references' members forwarding to some).
	dependents  DependentSet
	watches     orderedSet[*chord.Watch[delta.JsonValue]]
	subscribers orderedSet[Subscriber]
	// followers is how many follow this source (ERNDL-1242): watches, subscribers, and downstream followers.
	followers atomic.Int64
}

// Init makes the source of batch, with impl its embedder.
func (s *Source) Init(batch *Batch, impl SourceImpl) {
	s.batch = batch
	s.impl = impl
}

// Batch is the host's batch.
func (s *Source) Batch() *Batch { return s.batch }

// DependentSet is the derives reading this source (and references' members forwarding to some); each removes itself when it
// stops.
func (s *Source) DependentSet() *DependentSet { return &s.dependents }

// DeriveValue is the value a derive reads: the embedder's Value.
func (s *Source) DeriveValue() (any, error) { return s.impl.Value() }

// Followers is how many follow this source: a source nobody follows may let go of its value (ERNDL-1242).
func (s *Source) Followers() int { return int(s.followers.Load()) }

// Follow records one more follower; the first calls Followed() on the embedder if implemented.
func (s *Source) Follow() {
	if s.followers.Add(1) == 1 {
		if hooks, ok := s.impl.(followHooks); ok {
			hooks.Followed()
		}
	}
}

// Unfollow records one fewer follower; the last calls Unfollowed() on the embedder if implemented.
func (s *Source) Unfollow() {
	if s.followers.Add(-1) == 0 {
		if hooks, ok := s.impl.(followHooks); ok {
			hooks.Unfollowed()
		}
	}
}

// Watched reports whether a watch or a subscriber follows this source.
func (s *Source) Watched() bool { return s.watches.Len() > 0 || s.subscribers.Len() > 0 }

// Ended reports whether this source ended for good (its owner or reference ended): nothing reaches a watch or a
// subscriber of it any more, so a watch waiting for its first value rejects (OpenWhenValued). A source that can end
// overrides Ended() on its embedder.
func (s *Source) Ended() bool { return false }

// Watch is Pi's `watch(context)`: a source with nothing to start a watch at (no value yet, or failed before its first
// value) is followed until it has (OpenWhenValued), then watched; rejects only when it ends or ctx aborts first.
func (s *Source) Watch(ctx context.Context) (chord.WatchHandle[delta.JsonValue], error) {
	// Checked before the wait too: a reentrant watch never subscribes (OpenWatch checks for its direct callers).
	if err := s.batch.AssertOutside("watch"); err != nil {
		return nil, err
	}
	if handle, ok := s.impl.(SourceHandle); ok && !Startable(handle) {
		watch, err := OpenWhenValued(handle, s.batch, func() (*chord.Watch[delta.JsonValue], error) {
			return s.impl.OpenWatch(ctx)
		}, ctx)
		if err != nil {
			return nil, err
		}
		return watch, nil
	}
	watch, err := s.impl.OpenWatch(ctx)
	if err != nil {
		return nil, err
	}
	return watch, nil
}

// Unreadable returns the error a read throws while Start() is StartNone (the not_ready saying why).
func (s *Source) Unreadable() error {
	_, err := s.impl.Value()
	return err
}

// OpenWatch is Watch without the Promise, for references, which must register the watch before anything else runs. On a
// failed source it opens at the last good value and its first call is the failure; with no value to start at it returns
// the failure.
func (s *Source) OpenWatch(ctx context.Context) (*chord.Watch[delta.JsonValue], error) {
	if err := s.batch.AssertOutside("watch"); err != nil {
		return nil, err
	}
	start := s.impl.Start()
	if start.Kind == StartNone {
		return nil, s.Unreadable()
	}
	if start.Kind == StartFailed && !start.HasLast {
		return nil, start.Error
	}
	value := start.Value
	if start.Kind == StartFailed {
		value = start.Last
	}
	var watch *chord.Watch[delta.JsonValue]
	var unsubOnce sync.Once
	unsub := func() {
		unsubOnce.Do(func() {
			if s.watches.Delete(watch) {
				s.Unfollow()
			}
		})
	}
	watchentered.WithInlineDetach(func() bool {
		if !s.batch.InSection() {
			return false
		}
		unsub()
		return true
	}, func() {
		watch = chord.NewWatch(value, func() {
			s.batch.Section(unsub)
		}, s.batch.ReportListener)
	})
	if scheduler := s.batch.deliveries(); scheduler != nil {
		watch.On(scheduler)
	}
	s.watches.Add(watch)
	s.Follow()
	if ctx.Done() != nil {
		watch.ObserveAbort(ctx)
	}
	if start.Kind == StartFailed {
		watch.Fail(ctx, start.Error)
	}
	return watch, nil
}

// Start is what a new watch starts at; a source that can fail and recover tells its failure (WatchStart). The default
// is the embedder's Value; a Value that fails is a start with no last value, which no watch can start at.
func (s *Source) Start() WatchStart {
	value, err := s.impl.Value()
	if err != nil {
		return WatchStart{Kind: StartFailed, Error: err}
	}
	return WatchStart{Kind: StartValue, Value: value}
}

// NotifyFirstFailure lets a store ask to re-read a failure before a watch can start. Never called inside Subscribe or
// inside a batch.
func (s *Source) NotifyFirstFailure(notify func(), ctx context.Context) {
	s.batch.QueueMicrotask(func() {
		if ctx.Err() != nil || s.impl.Ended() {
			return
		}
		start := s.impl.Start()
		if start.Kind != StartFailed || start.HasLast {
			return
		}
		defer func() {
			if r := recover(); r != nil {
				if err, ok := r.(error); ok {
					s.batch.ReportListener(err)
				} else {
					s.batch.ReportListener(errors.New(data.ThrownMessage(r)))
				}
			}
		}()
		notify()
	})
}

// Subscribe feeds subscriber every frame from now on, inside each batch; the caller took the current value first.
func (s *Source) Subscribe(subscriber Subscriber) {
	if s.subscribers.Has(subscriber) {
		return
	}
	s.subscribers.Add(subscriber)
	s.Follow()
}

// Unsubscribe stops feeding subscriber.
func (s *Source) Unsubscribe(subscriber Subscriber) {
	if s.subscribers.Delete(subscriber) {
		s.Unfollow()
	}
}

// Deliver is the embedder's, which Source needs to list in the batch; see SourceImpl.
func (s *Source) Deliver(ctx context.Context) error { return s.impl.Deliver(ctx) }

// Changed records a change in the current batch: listed for a frame when watched (the embedder's `Watched` when it
// overrides it, as Pi's `changed` reads the virtual `watched`), and every dependent marked dirty. Pi's protected
// `changed`.
func (s *Source) Changed() {
	watched := s.Watched()
	if overriding, ok := s.impl.(interface{ Watched() bool }); ok {
		watched = overriding.Watched()
	}
	if watched {
		s.batch.Changed(s.impl)
	}
	for _, dependent := range s.dependents.Snapshot() {
		dependent.Invalidate()
	}
}

// RetiredInBatch records a retirement of this source's document in the current batch: every derive reading it, directly
// or through other derives, carries the flag on in its frame (rule 21). Called after Changed.
func (s *Source) RetiredInBatch() {
	dependents := s.dependents.Snapshot()
	if len(dependents) == 0 {
		return
	}
	// Allocated only for a retirement, which is rare.
	visited := map[Dependent]struct{}{}
	for _, dependent := range dependents {
		dependent.SourceRetired(visited)
	}
}

// TellRecheck tells its subscribers to check it again though this batch gives them no call (RecheckSubscriber): called
// only when a failure they were told with no last good value gained one, so a repeated failure walks no subscriber.
func (s *Source) TellRecheck() {
	for _, subscriber := range s.subscribers.Snapshot() {
		if r, ok := subscriber.(RecheckSubscriber); ok {
			r.Recheck()
		}
	}
}

// Publish queues one frame on every watch and feeds it to every subscriber.
func (s *Source) Publish(value delta.JsonValue, ops []delta.Op, retired bool, ctx context.Context) {
	s.Forward(chord.WatchCall[delta.JsonValue]{Kind: chord.WatchCallValue, Value: value, Ops: ops, Retired: retired}, ctx)
}

// Forward queues call on every watch and feeds it to every subscriber, as it is (a reference's member passes one on).
func (s *Source) Forward(call chord.WatchCall[delta.JsonValue], ctx context.Context) {
	for _, watch := range s.watches.Snapshot() {
		watch.Advance(ctx, call)
	}
	for _, subscriber := range s.subscribers.Snapshot() {
		subscriber.Advance(call, ctx)
	}
}

// FailWatches gives every watch and subscriber one failure call (design §11): the source cannot compute its value now
// and may recover; they stay open, and its next value is [["r", value]].
func (s *Source) FailWatches(err error, ctx context.Context) {
	// Told the source's kept failure (an inert copy): a watch's call may wait for a busy listener.
	s.Forward(chord.WatchCall[delta.JsonValue]{Kind: chord.WatchCallFailed, Error: data.KeptError(err)}, ctx)
}

// EndWatchesAfterDelivery ends every watch and subscriber for good once what they were given is delivered (a followed
// runtime ended after a last call, Durable's endAfterDelivery): ended; nothing follows.
func (s *Source) EndWatchesAfterDelivery() {
	for _, watch := range s.watches.Snapshot() {
		watch.EndAfterDelivery()
	}
	if s.subscribers.Len() == 0 {
		return
	}
	subscribers := s.subscribers.Snapshot()
	s.subscribers.Clear()
	for _, subscriber := range subscribers {
		s.Unfollow()
		subscriber.EndAfterDelivery()
	}
}

// EndWatches ends every watch and subscriber for good (its owner ended): ended; nothing follows.
func (s *Source) EndWatches() {
	// Ending detaches, which deletes the watch from the set: the snapshot is not affected.
	for _, watch := range s.watches.Snapshot() {
		watch.EndWith(chord.WatchEnd{Kind: chord.WatchEnded})
	}
	if s.subscribers.Len() == 0 {
		return
	}
	// A snapshot: a subscriber may unsubscribe as it ends.
	subscribers := s.subscribers.Snapshot()
	s.subscribers.Clear()
	for _, subscriber := range subscribers {
		s.Unfollow()
		subscriber.End(chord.WatchEnd{Kind: chord.WatchEnded})
	}
}

// Constant is the watchable behind constant(value): a JSON watchable that never changes (start data, §18); usable as a
// state member and as a derive source. Its watches never get a frame and end only by stop or cancellation. The class is
// Constant and the app-facing typed function is ConstantOf, which Go cannot both name Constant.
type Constant struct{ value delta.JsonValue }

// NewConstant returns a constant holding value as it was given.
func NewConstant(value delta.JsonValue) *Constant { return &Constant{value: value} }

// Value is the constant's value; it never fails.
func (c *Constant) Value() (delta.JsonValue, error) { return c.value, nil }

// DeriveValue is the value a derive reads.
func (c *Constant) DeriveValue() (any, error) { return c.value, nil }

// DependentSet is nil: a constant never changes, so no derive registers with it.
func (c *Constant) DependentSet() *DependentSet { return nil }

// Watch is Pi's `watch(context)`; see Source.Watch.
func (c *Constant) Watch(ctx context.Context) (chord.WatchHandle[delta.JsonValue], error) {
	watch, err := c.OpenWatch(ctx)
	if err != nil {
		return nil, err
	}
	return watch, nil
}

// OpenWatch is as Source.OpenWatch; nothing is delivered, so nothing is reported. It never fails.
func (c *Constant) OpenWatch(ctx context.Context) (*chord.Watch[delta.JsonValue], error) {
	watch := chord.NewWatch(c.value, func() {}, func(error) {})
	if ctx.Done() != nil {
		watch.ObserveAbort(ctx)
	}
	return watch, nil
}

// ConstantOf is Pi's `constant(value)`: a watchable that never changes, typed as its value. It holds value as it was
// given.
func ConstantOf[T any](value T) chord.Watchable[T] { return &constantOf[T]{value: value} }

type constantOf[T any] struct{ value T }

func (c *constantOf[T]) Value() T { return c.value }

func (c *constantOf[T]) Watch(ctx context.Context) (chord.WatchHandle[T], error) {
	watch := chord.NewWatch(c.value, func() {}, func(error) {})
	if ctx.Done() != nil {
		watch.ObserveAbort(ctx)
	}
	return watch, nil
}

// Valueless reports whether source has no value yet because nothing followed it, or it has not run yet (StartNone).
func Valueless(source SourceHandle) bool {
	return source.Start().Kind == StartNone
}

// Startable reports whether a watch can open at source now: it has a value, or a failure with a last good value.
func Startable(source SourceHandle) bool {
	return hasStartValue(source.Start())
}

func hasStartValue(start WatchStart) bool {
	return start.Kind == StartValue || (start.Kind == StartFailed && start.HasLast)
}

// NotReady reports whether err is a ChordError with code not_ready.
func NotReady(err error) bool {
	ce, ok := data.IsChordError(err)
	return ok && ce.Code == data.CodeNotReady
}

// FirstFailure is a watch store's optional notification while waiting for a JSON source's first value.
var FirstFailure = chordctx.NewKey[func()]("chord.firstFailure")

type waitingSubscriber struct {
	ended  atomic.Bool
	wakeCh chan struct{}
}

func (w *waitingSubscriber) wake() {
	select {
	case w.wakeCh <- struct{}{}:
	default:
	}
}
func (w *waitingSubscriber) Advance(chord.WatchCall[delta.JsonValue], context.Context) { w.wake() }
func (w *waitingSubscriber) Recheck()                                                  { w.wake() }
func (w *waitingSubscriber) End(chord.WatchEnd)                                        { w.ended.Store(true); w.wake() }
func (w *waitingSubscriber) EndAfterDelivery()                                         { w.ended.Store(true); w.wake() }

// OpenWhenValued calls open() once source (not Startable now) has something to start a watch at (ERNDL-1797: a value,
// or a failure after one), following it meanwhile so nothing pauses it before open() adds its own follower. A failure
// before the first value is waited through: the source recovers by itself. Rejects only when the source ends (open
// returns the end's error) or ctx aborts.
func OpenWhenValued[W any](source SourceHandle, batch *Batch, open func() (W, error), ctx context.Context) (W, error) {
	var zero W
	var alreadyEnded bool
	var result W
	var err error
	batch.Section(func() {
		if source.Ended() {
			alreadyEnded = true
			result, err = open()
		}
	})
	if alreadyEnded {
		return result, err
	}
	waiting := &waitingSubscriber{wakeCh: make(chan struct{}, 1)}
	batch.Section(func() {
		source.Subscribe(waiting)
	})
	defer func() {
		batch.Section(func() {
			source.Unsubscribe(waiting)
		})
	}()
	onFirstFailure, _ := chordctx.Value(ctx, FirstFailure)
	for {
		var ready bool
		batch.Section(func() {
			if waiting.ended.Load() || source.Ended() {
				ready = true
				return
			}
			start := source.Start()
			if hasStartValue(start) {
				ready = true
				return
			}
			if start.Kind == StartFailed && onFirstFailure != nil {
				source.NotifyFirstFailure(onFirstFailure, ctx)
				onFirstFailure = nil
			}
		})
		if ready {
			break
		}
		select {
		case <-waiting.wakeCh:
		case <-ctx.Done():
			return zero, context.Cause(ctx)
		}
	}
	batch.Section(func() {
		result, err = open()
	})
	return result, err
}
