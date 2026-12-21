// Package transcript ports apps/p4/plugins/transcript/mention-marks.ts:
// tracks which mention chips in a composer draft the agent cannot read ("unavailable").
//
// 300 ms after the set of mention chips changes, or immediately on Recheck, MentionMarks checks up to
// MentionsMax mention chips, caching answers by subject while the subject remains in the draft.
package transcript

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"sync"
	"time"
)

// CheckPause is how long the set of mention chips stays unchanged before it is checked (300 ms).
const CheckPause = 300 * time.Millisecond

// MentionMarksSnapshot is what the composer's chips show: the IDs of mention chips the agent cannot read.
type MentionMarksSnapshot struct {
	Unavailable map[string]struct{}
}

// Has reports whether chip id is marked unavailable.
func (m MentionMarksSnapshot) Has(id string) bool {
	_, ok := m.Unavailable[id]
	return ok
}

// MentionCheckTarget is one mention's type and subject passed to a MentionCheckFunc.
type MentionCheckTarget struct {
	Type    string
	Subject any
}

// MentionCheckFunc checks whether the session's agent may read each mention target in order.
type MentionCheckFunc func(ctx context.Context, mentions []MentionCheckTarget) ([]MentionAvailability, error)

// MentionTimer represents a cancellable scheduled check timer.
type MentionTimer interface {
	Stop() bool
}

// MentionTimerFunc schedules fn to run after d and returns a MentionTimer to cancel it.
type MentionTimerFunc func(d time.Duration, fn func()) MentionTimer

type stdMentionTimer struct {
	t *time.Timer
}

func (s stdMentionTimer) Stop() bool {
	return s.t.Stop()
}

func defaultMentionTimer(d time.Duration, fn func()) MentionTimer {
	return stdMentionTimer{t: time.AfterFunc(d, fn)}
}

// MentionMarks tracks unavailable mention chip IDs for one composer.
type MentionMarks struct {
	mu      sync.Mutex
	checkOf func() MentionCheckFunc
	after   MentionTimerFunc

	marked    MentionMarksSnapshot
	chips     []ComposerChip
	known     map[string]MentionAvailability
	everyChip bool
	timer     MentionTimer
	timerSeq  uint64
	askCancel context.CancelFunc
	askSeq    uint64
	closed    bool

	nextSubID   uint64
	subscribers map[uint64]func()
}

// NewMentionMarks creates a MentionMarks using standard wall-clock timers.
func NewMentionMarks(checkOf func() MentionCheckFunc) *MentionMarks {
	return NewMentionMarksWithTimer(checkOf, nil)
}

// NewMentionMarksWithTimer creates a MentionMarks with a custom timer factory (nil uses time.AfterFunc).
func NewMentionMarksWithTimer(checkOf func() MentionCheckFunc, after MentionTimerFunc) *MentionMarks {
	if after == nil {
		after = defaultMentionTimer
	}
	return &MentionMarks{
		checkOf:     checkOf,
		after:       after,
		marked:      MentionMarksSnapshot{Unavailable: map[string]struct{}{}},
		known:       make(map[string]MentionAvailability),
		subscribers: make(map[uint64]func()),
	}
}

// Read returns the current unavailable chip IDs snapshot.
func (m *MentionMarks) Read() MentionMarksSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return MentionMarksSnapshot{Unavailable: maps.Clone(m.marked.Unavailable)}
}

// Subscribe registers changed to be called whenever Read()'s set changes, returning an unsubscribe func.
func (m *MentionMarks) Subscribe(changed func()) func() {
	m.mu.Lock()
	m.nextSubID++
	id := m.nextSubID
	m.subscribers[id] = changed
	m.mu.Unlock()
	return func() {
		m.mu.Lock()
		delete(m.subscribers, id)
		m.mu.Unlock()
	}
}

// Track updates the tracked mention chips from value; if the ordered chip IDs changed, schedules a check after CheckPause.
func (m *MentionMarks) Track(value ComposerMessage) {
	now := make([]ComposerChip, 0)
	for _, seg := range value {
		if seg.IsChip && seg.Chip.Kind == ChipMention {
			now = append(now, seg.Chip)
		}
	}
	m.mu.Lock()
	same := len(now) == len(m.chips)
	if same {
		for i := range now {
			if now[i].ID != m.chips[i].ID {
				same = false
				break
			}
		}
	}
	m.chips = now
	if same || m.closed {
		m.mu.Unlock()
		return
	}
	// Cancel any in-flight ask immediately when the set of chips changes.
	if m.askCancel != nil {
		m.askCancel()
		m.askCancel = nil
	}
	m.askSeq++
	m.keepLocked()
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
	m.timerSeq++
	tSeq := m.timerSeq
	m.timer = m.after(CheckPause, func() {
		m.onTimer(tSeq)
	})
	m.mu.Unlock()
}

// Recheck asks immediately about every mention chip currently in the draft.
func (m *MentionMarks) Recheck() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.everyChip = true
	notify := m.askLocked()
	m.mu.Unlock()
	for _, fn := range notify {
		fn()
	}
}

// Close cancels pending timers and in-flight checks and stops further asking.
func (m *MentionMarks) Close() {
	m.mu.Lock()
	m.closed = true
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
	m.timerSeq++
	if m.askCancel != nil {
		m.askCancel()
		m.askCancel = nil
	}
	m.askSeq++
	m.mu.Unlock()
}

func (m *MentionMarks) onTimer(seq uint64) {
	m.mu.Lock()
	if m.closed || seq != m.timerSeq {
		m.mu.Unlock()
		return
	}
	m.timer = nil
	notify := m.askLocked()
	m.mu.Unlock()
	for _, fn := range notify {
		fn()
	}
}

func (m *MentionMarks) askLocked() []func() {
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
	m.timerSeq++
	if m.askCancel != nil {
		m.askCancel()
		m.askCancel = nil
	}
	m.askSeq++

	var check MentionCheckFunc
	if m.checkOf != nil {
		check = m.checkOf()
	}
	asked := m.chips
	if len(asked) > MentionsMax {
		asked = asked[:MentionsMax]
	}
	if check == nil || len(asked) == 0 {
		return m.setLocked(MentionMarksSnapshot{Unavailable: map[string]struct{}{}})
	}

	all := m.everyChip
	var keys []string
	var targets []MentionCheckTarget
	seenKeys := make(map[string]struct{}, len(asked))
	for _, chip := range asked {
		key := mmSubjectKey(chip)
		if !all {
			if _, ok := m.known[key]; ok {
				continue
			}
		}
		if _, dup := seenKeys[key]; dup {
			continue
		}
		seenKeys[key] = struct{}{}
		keys = append(keys, key)
		targets = append(targets, MentionCheckTarget{Type: chip.Type, Subject: chip.Subject})
	}
	if len(keys) == 0 {
		return m.showLocked(asked)
	}

	ctx, cancel := context.WithCancel(context.Background())
	m.askCancel = cancel
	seq := m.askSeq
	askedCopy := append([]ComposerChip(nil), asked...)

	go func() {
		answers, err := check(ctx, targets)
		m.finishAsk(ctx, seq, all, keys, askedCopy, answers, err)
	}()
	return nil
}

func (m *MentionMarks) finishAsk(
	ctx context.Context,
	seq uint64,
	all bool,
	keys []string,
	asked []ComposerChip,
	answers []MentionAvailability,
	err error,
) {
	if err != nil || ctx.Err() != nil {
		return
	}
	m.mu.Lock()
	if m.closed || seq != m.askSeq || ctx.Err() != nil {
		m.mu.Unlock()
		return
	}
	var next map[string]MentionAvailability
	if all {
		next = make(map[string]MentionAvailability, len(keys))
	} else {
		next = maps.Clone(m.known)
	}
	for i, key := range keys {
		if i < len(answers) {
			next[key] = answers[i]
		}
	}
	m.known = next
	m.keepLocked()
	if all {
		m.everyChip = false
	}
	notify := m.showLocked(asked)
	m.mu.Unlock()
	for _, fn := range notify {
		fn()
	}
}

func (m *MentionMarks) keepLocked() {
	limit := min(len(m.chips), MentionsMax)
	kept := make(map[string]struct{}, limit)
	for _, chip := range m.chips[:limit] {
		kept[mmSubjectKey(chip)] = struct{}{}
	}
	for key := range m.known {
		if _, ok := kept[key]; !ok {
			delete(m.known, key)
		}
	}
}

func (m *MentionMarks) showLocked(asked []ComposerChip) []func() {
	unavailable := make(map[string]struct{})
	for _, chip := range asked {
		if m.known[mmSubjectKey(chip)] == MentionUnavailable {
			unavailable[chip.ID] = struct{}{}
		}
	}
	return m.setLocked(MentionMarksSnapshot{Unavailable: unavailable})
}

func (m *MentionMarks) setLocked(next MentionMarksSnapshot) []func() {
	if mmSameSet(next.Unavailable, m.marked.Unavailable) {
		return nil
	}
	m.marked = next
	out := make([]func(), 0, len(m.subscribers))
	for _, fn := range m.subscribers {
		out = append(out, fn)
	}
	return out
}

func mmSubjectKey(chip ComposerChip) string {
	raw, err := json.Marshal(chip.Subject)
	if err != nil {
		return fmt.Sprintf("%s %v", chip.Type, chip.Subject)
	}
	return chip.Type + " " + string(raw)
}

func mmSameSet(a, b map[string]struct{}) bool {
	if len(a) != len(b) {
		return false
	}
	for id := range a {
		if _, ok := b[id]; !ok {
			return false
		}
	}
	return true
}
