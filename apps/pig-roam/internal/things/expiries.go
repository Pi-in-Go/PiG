package things

import (
	"sync"
	"time"
)

// Expiries is the World-wide indexed min-heap + single armed timer that ages rows out of open
// Selection views as their earliest `within` window ends (apps/p4/plugins/things/expiries.ts).

// WorldClock provides time and single-shot timers (system clock or manual test clock).
type WorldClock struct {
	Now      func() int64
	SetTimer func(callback func(), delayMs int64) (cancel func())
}

// SystemClock returns a WorldClock backed by the wall clock and time.AfterFunc.
func SystemClock() WorldClock {
	return WorldClock{
		Now: func() int64 { return time.Now().UnixMilli() },
		SetTimer: func(callback func(), delayMs int64) func() {
			if delayMs < 0 {
				delayMs = 0
			}
			t := time.AfterFunc(time.Duration(delayMs)*time.Millisecond, callback)
			return func() { t.Stop() }
		},
	}
}

// Expiry is one due entry handed back when its timer fires.
type Expiry[O comparable, V any] struct {
	Owner O
	Value V
}

type expiryEntry[O comparable, V any] struct {
	at    int64
	owner O
	key   string
	value V
	slot  int
}

// Expiries maintains an indexed min-heap of per-(owner, key) expiry timestamps with O(log n)
// set/move/drop and batched single-timer reconciliation.
type Expiries[O comparable, V any] struct {
	mu       sync.Mutex
	clock    WorldClock
	due      func([]Expiry[O, V])
	report   func(any)
	heap     []*expiryEntry[O, V]
	byOwner  map[O]map[string]*expiryEntry[O, V]
	cancel   func()
	armedAt  int64
	batching int
	closed   bool
}

// NewExpiries creates a new Expiries queue using clock.
func NewExpiries[O comparable, V any](clock WorldClock, due func([]Expiry[O, V]), report func(any)) *Expiries[O, V] {
	if clock.Now == nil || clock.SetTimer == nil {
		clock = SystemClock()
	}
	return &Expiries[O, V]{
		clock:   clock,
		due:     due,
		report:  report,
		byOwner: make(map[O]map[string]*expiryEntry[O, V]),
	}
}

// Size returns the number of queued entries.
func (e *Expiries[O, V]) Size() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.heap)
}

// Set sets owner's entry key to expire at `at` with value. Passing at == nil drops the entry.
func (e *Expiries[O, V]) Set(owner O, key string, value V, at *int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	entries := e.byOwner[owner]
	var known *expiryEntry[O, V]
	if entries != nil {
		known = entries[key]
	}
	if at == nil {
		if known == nil {
			return
		}
		e.dropLocked(known)
		e.reconcileLocked()
		return
	}
	targetAt := *at
	if known != nil {
		known.value = value
		if known.at == targetAt {
			return
		}
		earlier := targetAt < known.at
		known.at = targetAt
		if earlier {
			e.upLocked(known.slot)
		} else {
			e.downLocked(known.slot)
		}
		e.reconcileLocked()
		return
	}
	entry := &expiryEntry[O, V]{
		at:    targetAt,
		owner: owner,
		key:   key,
		value: value,
		slot:  len(e.heap),
	}
	if entries == nil {
		entries = make(map[string]*expiryEntry[O, V])
		e.byOwner[owner] = entries
	}
	entries[key] = entry
	e.heap = append(e.heap, entry)
	e.upLocked(entry.slot)
	e.reconcileLocked()
}

// DropOwner removes every entry belonging to owner.
func (e *Expiries[O, V]) DropOwner(owner O) {
	e.mu.Lock()
	defer e.mu.Unlock()
	entries := e.byOwner[owner]
	if len(entries) == 0 {
		return
	}
	list := make([]*expiryEntry[O, V], 0, len(entries))
	for _, entry := range entries {
		list = append(list, entry)
	}
	for _, entry := range list {
		e.dropLocked(entry)
	}
	e.reconcileLocked()
}

// Batch runs work while deferring timer reconciliation until the outermost batch completes.
func (e *Expiries[O, V]) Batch(work func()) {
	e.mu.Lock()
	e.batching++
	e.mu.Unlock()

	defer func() {
		e.mu.Lock()
		e.batching--
		e.reconcileLocked()
		e.mu.Unlock()
	}()
	work()
}

// Close disarms any active timer and clears all entries.
func (e *Expiries[O, V]) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
	if e.cancel != nil {
		e.cancel()
		e.cancel = nil
	}
	e.heap = nil
	clear(e.byOwner)
}

func (e *Expiries[O, V]) dropLocked(entry *expiryEntry[O, V]) {
	if entries := e.byOwner[entry.owner]; entries != nil {
		delete(entries, entry.key)
		if len(entries) == 0 {
			delete(e.byOwner, entry.owner)
		}
	}
	lastIdx := len(e.heap) - 1
	last := e.heap[lastIdx]
	e.heap[lastIdx] = nil
	e.heap = e.heap[:lastIdx]
	if last == entry {
		return
	}
	e.heap[entry.slot] = last
	last.slot = entry.slot
	e.upLocked(last.slot)
	e.downLocked(last.slot)
}

func (e *Expiries[O, V]) reconcileLocked() {
	if e.batching > 0 || e.closed {
		return
	}
	if len(e.heap) == 0 {
		if e.cancel != nil {
			e.cancel()
			e.cancel = nil
		}
		return
	}
	top := e.heap[0]
	if e.cancel != nil && e.armedAt <= top.at {
		return
	}
	if e.cancel != nil {
		e.cancel()
	}
	e.armedAt = top.at
	delay := top.at - e.clock.Now()
	if delay < 0 {
		delay = 0
	}
	e.cancel = e.clock.SetTimer(e.fire, delay)
}

func (e *Expiries[O, V]) fire() {
	var due []Expiry[O, V]
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.cancel = nil
	e.batching++
	now := e.clock.Now()
	for len(e.heap) > 0 && e.heap[0].at <= now {
		top := e.heap[0]
		e.dropLocked(top)
		due = append(due, Expiry[O, V]{Owner: top.owner, Value: top.value})
	}
	e.mu.Unlock()

	defer func() {
		if r := recover(); r != nil && e.report != nil {
			e.report(r)
		}
		e.mu.Lock()
		e.batching--
		e.reconcileLocked()
		e.mu.Unlock()
	}()

	if len(due) > 0 && e.due != nil {
		e.due(due)
	}
}

func (e *Expiries[O, V]) upLocked(slot int) {
	entry := e.heap[slot]
	for slot > 0 {
		parentSlot := (slot - 1) >> 1
		parent := e.heap[parentSlot]
		if parent.at <= entry.at {
			break
		}
		e.heap[slot] = parent
		parent.slot = slot
		slot = parentSlot
	}
	e.heap[slot] = entry
	entry.slot = slot
}

func (e *Expiries[O, V]) downLocked(slot int) {
	entry := e.heap[slot]
	n := len(e.heap)
	for {
		left := 2*slot + 1
		if left >= n {
			break
		}
		right := left + 1
		child := left
		if right < n && e.heap[right].at < e.heap[left].at {
			child = right
		}
		if e.heap[child].at >= entry.at {
			break
		}
		e.heap[slot] = e.heap[child]
		e.heap[slot].slot = slot
		slot = child
	}
	e.heap[slot] = entry
	entry.slot = slot
}
