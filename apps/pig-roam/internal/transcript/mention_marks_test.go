package transcript

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"
)

type mmFakeTimer struct {
	mu       *sync.Mutex
	deadline time.Duration
	fn       func()
	stopped  bool
	fired    bool
}

func (t *mmFakeTimer) Stop() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stopped || t.fired {
		return false
	}
	t.stopped = true
	return true
}

type mmFakeClock struct {
	mu     sync.Mutex
	now    time.Duration
	timers []*mmFakeTimer
}

func (c *mmFakeClock) After(d time.Duration, fn func()) MentionTimer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &mmFakeTimer{mu: &c.mu, deadline: c.now + d, fn: fn}
	c.timers = append(c.timers, t)
	return t
}

func (c *mmFakeClock) Tick(d time.Duration) {
	c.mu.Lock()
	c.now += d
	var ready []*mmFakeTimer
	var remaining []*mmFakeTimer
	for _, t := range c.timers {
		if t.stopped || t.fired {
			continue
		}
		if t.deadline <= c.now {
			t.fired = true
			ready = append(ready, t)
		} else {
			remaining = append(remaining, t)
		}
	}
	c.timers = remaining
	c.mu.Unlock()
	for _, t := range ready {
		t.fn()
	}
}

type mmAsk struct {
	asked  []any
	respCh chan mmAskReply
	doneCh chan struct{}
}

type mmAskReply struct {
	answers []MentionAvailability
	err     error
}

func (a *mmAsk) answer(answers ...MentionAvailability) {
	a.respCh <- mmAskReply{answers: answers}
	<-a.doneCh
}

func (a *mmAsk) fail() {
	a.respCh <- mmAskReply{err: context.Canceled}
	<-a.doneCh
}

type mmHarness struct {
	mu   sync.Mutex
	asks []*mmAsk
	open chan struct{}
}

func newMMHarness() *mmHarness {
	return &mmHarness{open: make(chan struct{}, 32)}
}

func (h *mmHarness) check(ctx context.Context, mentions []MentionCheckTarget) ([]MentionAvailability, error) {
	asked := make([]any, len(mentions))
	for i, m := range mentions {
		asked[i] = m.Subject
	}
	ask := &mmAsk{
		asked:  asked,
		respCh: make(chan mmAskReply, 1),
		doneCh: make(chan struct{}),
	}
	h.mu.Lock()
	h.asks = append(h.asks, ask)
	h.mu.Unlock()
	h.open <- struct{}{}
	defer close(ask.doneCh)

	select {
	case rep := <-ask.respCh:
		// Wait briefly for finishAsk? Caller waits on doneCh AFTER finishAsk if we wrap check,
		// so finishAsk hasn't run yet when defer close(ask.doneCh) fires!
		// Wait: let's synchronize via a waiter or tiny poll in helper.
		return rep.answers, rep.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (h *mmHarness) waitAsks(t *testing.T, n int) []*mmAsk {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		h.mu.Lock()
		got := len(h.asks)
		h.mu.Unlock()
		if got >= n {
			break
		}
		select {
		case <-h.open:
		case <-deadline:
			t.Fatalf("timed out waiting for %d asks, got %d", n, got)
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.asks)
}

func mmChip(id string, readable ...bool) ComposerMessageSegment {
	r := true
	if len(readable) > 0 {
		r = readable[0]
	}
	return ChipSegment(ComposerChip{
		Kind:    ChipMention,
		ID:      id,
		Label:   id,
		Type:    PartyMentionName,
		Subject: map[string]any{"id": id, "readable": r},
	})
}

func mmChipWithID(subjectID, chipID string, readable bool) ComposerMessageSegment {
	return ChipSegment(ComposerChip{
		Kind:    ChipMention,
		ID:      chipID,
		Label:   chipID,
		Type:    PartyMentionName,
		Subject: map[string]any{"id": subjectID, "readable": readable},
	})
}

func mmSortedUnavailable(s MentionMarksSnapshot) []string {
	out := make([]string, 0, len(s.Unavailable))
	for id := range s.Unavailable {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func mmWaitCondition(t *testing.T, fn func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("condition timed out: %s", msg)
}

func TestMentionMarksCheckPauseAndUnchangedChips(t *testing.T) {
	clock := &mmFakeClock{}
	h := newMMHarness()
	marks := NewMentionMarksWithTimer(func() MentionCheckFunc { return h.check }, clock.After)
	defer marks.Close()

	marks.Track(ComposerMessage{TextSegment("ask "), mmChip("a")})
	clock.Tick(CheckPause - time.Millisecond)
	marks.Track(ComposerMessage{TextSegment("ask "), mmChip("a"), TextSegment(" "), mmChip("b")})
	clock.Tick(CheckPause - time.Millisecond)

	h.mu.Lock()
	if len(h.asks) != 0 {
		t.Fatalf("expected 0 asks before pause, got %d", len(h.asks))
	}
	h.mu.Unlock()

	clock.Tick(time.Millisecond)
	asks := h.waitAsks(t, 1)
	if len(asks) != 1 {
		t.Fatalf("expected 1 ask after pause, got %d", len(asks))
	}

	val := ComposerMessage{TextSegment("ask "), mmChip("a"), TextSegment(" and more"), mmChip("b"), TextSegment(" text")}
	marks.Track(val)
	marks.Track(append(slices.Clone(val), TextSegment(" typed")))
	clock.Tick(CheckPause * 3)

	h.mu.Lock()
	if len(h.asks) != 1 {
		t.Fatalf("typing between unchanged chips asked again: %d asks", len(h.asks))
	}
	h.mu.Unlock()
}

func TestMentionMarksUnavailableOnly(t *testing.T) {
	clock := &mmFakeClock{}
	h := newMMHarness()
	marks := NewMentionMarksWithTimer(func() MentionCheckFunc { return h.check }, clock.After)
	defer marks.Close()

	subDone := make(chan struct{}, 4)
	unsub := marks.Subscribe(func() { subDone <- struct{}{} })
	defer unsub()

	marks.Track(ComposerMessage{mmChip("a"), mmChip("b"), mmChip("c")})
	clock.Tick(CheckPause)
	asks := h.waitAsks(t, 1)
	asks[0].answer(MentionReadable, MentionUnavailable, MentionReadable)

	mmWaitCondition(t, func() bool {
		return slices.Equal(mmSortedUnavailable(marks.Read()), []string{"b"})
	}, "expected [b] marked unavailable")

	select {
	case <-subDone:
	case <-time.After(time.Second):
		t.Fatal("expected subscriber notification")
	}
}

func TestMentionMarksDropsOlderAndKeepsOnFail(t *testing.T) {
	clock := &mmFakeClock{}
	h := newMMHarness()
	marks := NewMentionMarksWithTimer(func() MentionCheckFunc { return h.check }, clock.After)
	defer marks.Close()

	marks.Track(ComposerMessage{mmChip("a")})
	clock.Tick(CheckPause)
	h.waitAsks(t, 1)

	marks.Track(ComposerMessage{mmChip("a"), mmChip("b")})
	clock.Tick(CheckPause)
	asks := h.waitAsks(t, 2)

	asks[1].answer(MentionReadable, MentionUnavailable)
	mmWaitCondition(t, func() bool {
		return slices.Equal(mmSortedUnavailable(marks.Read()), []string{"b"})
	}, "expected [b] after second ask")

	// Older ask finishes late (or was cancelled): must not overwrite marks.
	asks[0].answer(MentionUnavailable)
	time.Sleep(10 * time.Millisecond)
	if got := mmSortedUnavailable(marks.Read()); !slices.Equal(got, []string{"b"}) {
		t.Fatalf("older answer leaked: %v", got)
	}

	marks.Recheck()
	asks = h.waitAsks(t, 3)
	asks[2].fail()
	time.Sleep(10 * time.Millisecond)
	if got := mmSortedUnavailable(marks.Read()); !slices.Equal(got, []string{"b"}) {
		t.Fatalf("failed ask did not preserve marks: %v", got)
	}
}

func TestMentionMarksAtMostMentionsMax(t *testing.T) {
	clock := &mmFakeClock{}
	h := newMMHarness()
	marks := NewMentionMarksWithTimer(func() MentionCheckFunc { return h.check }, clock.After)
	defer marks.Close()

	msg := make(ComposerMessage, MentionsMax+1)
	for i := range msg {
		msg[i] = mmChip("m" + string(rune('a'+i%26)) + "_" + time.Duration(i).String())
	}
	marks.Track(msg)
	clock.Tick(CheckPause)
	asks := h.waitAsks(t, 1)
	if len(asks[0].asked) != MentionsMax {
		t.Fatalf("asked %d mentions, want %d", len(asks[0].asked), MentionsMax)
	}
}

func TestMentionMarksWithoutCheckAndRecheckLater(t *testing.T) {
	clock := &mmFakeClock{}
	h := newMMHarness()
	var current MentionCheckFunc
	var curMu sync.Mutex
	marks := NewMentionMarksWithTimer(func() MentionCheckFunc {
		curMu.Lock()
		defer curMu.Unlock()
		return current
	}, clock.After)
	defer marks.Close()

	marks.Track(ComposerMessage{mmChip("a")})
	clock.Tick(CheckPause)
	h.mu.Lock()
	if len(h.asks) != 0 || len(marks.Read().Unavailable) != 0 {
		h.mu.Unlock()
		t.Fatalf("expected no asks and no marks without check")
	}
	h.mu.Unlock()

	curMu.Lock()
	current = h.check
	curMu.Unlock()
	marks.Recheck()
	asks := h.waitAsks(t, 1)
	asks[0].answer(MentionUnavailable)
	mmWaitCondition(t, func() bool {
		return slices.Equal(mmSortedUnavailable(marks.Read()), []string{"a"})
	}, "expected [a] after recheck")
}

func TestMentionMarksOnlyUnknownSubjectsOncePerSubject(t *testing.T) {
	clock := &mmFakeClock{}
	h := newMMHarness()
	marks := NewMentionMarksWithTimer(func() MentionCheckFunc { return h.check }, clock.After)
	defer marks.Close()

	marks.Track(ComposerMessage{mmChip("a"), mmChip("b", false)})
	clock.Tick(CheckPause)
	asks := h.waitAsks(t, 1)
	asks[0].answer(MentionReadable, MentionUnavailable)
	mmWaitCondition(t, func() bool {
		return slices.Equal(mmSortedUnavailable(marks.Read()), []string{"b"})
	}, "expected [b]")

	marks.Track(ComposerMessage{mmChip("a"), mmChip("b", false), mmChip("c"), mmChipWithID("c", "c2", true)})
	clock.Tick(CheckPause)
	asks = h.waitAsks(t, 2)
	if len(asks[1].asked) != 1 {
		t.Fatalf("expected 1 new subject asked, got %d", len(asks[1].asked))
	}
	subj, _ := asks[1].asked[0].(map[string]any)
	if subj["id"] != "c" {
		t.Fatalf("expected subject c, got %v", subj)
	}
	asks[1].answer(MentionUnavailable)
	mmWaitCondition(t, func() bool {
		return slices.Equal(mmSortedUnavailable(marks.Read()), []string{"b", "c", "c2"})
	}, "expected [b c c2]")

	marks.Track(ComposerMessage{mmChip("b", false), mmChip("a")})
	clock.Tick(CheckPause)
	time.Sleep(10 * time.Millisecond)
	h.mu.Lock()
	askCount := len(h.asks)
	h.mu.Unlock()
	if askCount != 2 {
		t.Fatalf("chips with answers should ask nothing, got %d asks", askCount)
	}
	if got := mmSortedUnavailable(marks.Read()); !slices.Equal(got, []string{"b"}) {
		t.Fatalf("expected [b], got %v", got)
	}
}

func TestMentionMarksRecheckCutShortIsOwed(t *testing.T) {
	clock := &mmFakeClock{}
	h := newMMHarness()
	marks := NewMentionMarksWithTimer(func() MentionCheckFunc { return h.check }, clock.After)
	defer marks.Close()

	marks.Track(ComposerMessage{mmChip("a"), mmChip("b")})
	clock.Tick(CheckPause)
	asks := h.waitAsks(t, 1)
	asks[0].answer(MentionReadable, MentionReadable)
	mmWaitCondition(t, func() bool {
		marks.mu.Lock()
		defer marks.mu.Unlock()
		return !marks.everyChip && len(marks.known) == 2
	}, "initial answers settled")

	marks.Recheck()
	asks = h.waitAsks(t, 2)
	if len(asks[0].asked) != 2 || len(asks[1].asked) != 2 {
		t.Fatalf("expected [2, 2] asked lengths, got [%d, %d]", len(asks[0].asked), len(asks[1].asked))
	}

	// Cut short before recheck settles.
	marks.Track(ComposerMessage{mmChip("a"), mmChip("b"), mmChip("c")})
	clock.Tick(CheckPause)
	asks = h.waitAsks(t, 3)
	if len(asks[2].asked) != 3 {
		t.Fatalf("cut-short recheck is owed: expected 3 asked, got %d", len(asks[2].asked))
	}
	asks[2].answer(MentionUnavailable, MentionReadable, MentionReadable)
	mmWaitCondition(t, func() bool {
		return slices.Equal(mmSortedUnavailable(marks.Read()), []string{"a"})
	}, "expected [a]")

	marks.Track(ComposerMessage{mmChip("a"), mmChip("b"), mmChip("c"), mmChip("d")})
	clock.Tick(CheckPause)
	asks = h.waitAsks(t, 4)
	if len(asks[3].asked) != 1 {
		t.Fatalf("recheck paid, expected 1 new chip asked, got %d", len(asks[3].asked))
	}
}

func TestMentionMarksDropsAnswersOfSubjectsLeavingDraft(t *testing.T) {
	clock := &mmFakeClock{}
	h := newMMHarness()
	marks := NewMentionMarksWithTimer(func() MentionCheckFunc { return h.check }, clock.After)
	defer marks.Close()

	marks.Track(ComposerMessage{mmChip("plan"), mmChip("other")})
	clock.Tick(CheckPause)
	asks := h.waitAsks(t, 1)
	asks[0].answer(MentionReadable, MentionReadable)
	mmWaitCondition(t, func() bool {
		marks.mu.Lock()
		defer marks.mu.Unlock()
		return len(marks.known) == 2
	}, "known settled")

	marks.Track(ComposerMessage{mmChip("plan")})
	clock.Tick(CheckPause)
	h.mu.Lock()
	if len(h.asks) != 1 {
		h.mu.Unlock()
		t.Fatalf("remaining chips have answers, expected 1 ask, got %d", len(h.asks))
	}
	h.mu.Unlock()

	marks.Track(ComposerMessage{mmChip("plan"), mmChipWithID("other", "other-again", true)})
	clock.Tick(CheckPause)
	asks = h.waitAsks(t, 2)
	if len(asks[1].asked) != 1 {
		t.Fatalf("deleted chip's subject asked again: expected 1, got %d", len(asks[1].asked))
	}
	asks[1].answer(MentionReadable)
	mmWaitCondition(t, func() bool {
		marks.mu.Lock()
		defer marks.mu.Unlock()
		return len(marks.known) == 2
	}, "second ask settled")

	marks.Track(ComposerMessage{})
	clock.Tick(CheckPause)
	marks.Track(ComposerMessage{mmChipWithID("plan", "next-draft", true)})
	clock.Tick(CheckPause)
	h.waitAsks(t, 3)
}

func TestMentionMarksDropsInFlightAskWhenChipsChange(t *testing.T) {
	clock := &mmFakeClock{}
	h := newMMHarness()
	marks := NewMentionMarksWithTimer(func() MentionCheckFunc { return h.check }, clock.After)
	defer marks.Close()

	marks.Track(ComposerMessage{mmChip("plan")})
	clock.Tick(CheckPause)
	asks := h.waitAsks(t, 1)

	marks.Track(ComposerMessage{})
	clock.Tick(100 * time.Millisecond)
	marks.Track(ComposerMessage{mmChipWithID("plan", "back", true)})

	asks[0].answer(MentionReadable)
	clock.Tick(CheckPause)
	h.waitAsks(t, 2)
}

func TestMentionMarksClosedAsksNothingMore(t *testing.T) {
	clock := &mmFakeClock{}
	h := newMMHarness()
	marks := NewMentionMarksWithTimer(func() MentionCheckFunc { return h.check }, clock.After)

	marks.Track(ComposerMessage{mmChip("a")})
	marks.Close()
	clock.Tick(CheckPause)
	time.Sleep(10 * time.Millisecond)
	h.mu.Lock()
	if len(h.asks) != 0 {
		h.mu.Unlock()
		t.Fatalf("expected 0 asks after close, got %d", len(h.asks))
	}
	h.mu.Unlock()
}
