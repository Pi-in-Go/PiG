package coding

import (
	"context"
	"errors"
	"sync"
)

// Upstream apps/p4/plugins/coding/mark-read.ts: marking a session read: the
// frame writes the reader's ReadAt with the newest answer shown (`onShown`);
// a value below the stored one (`ErrMarkBelow`) is taken as done, any other
// failure is reported, and a report arriving before marks are held is queued
// and flushed once marks become available.

// ErrMarkBelow indicates the server refused a mark because a newer read mark
// was already stored (e.g. another device read further).
var ErrMarkBelow = errors.New("markBelow")

// MarksWriter writes a session's read mark up to answeredAt (epoch ms).
type MarksWriter interface {
	MarkRead(ctx context.Context, session string, answeredAt int64) error
}

// MarkReadTracker implements the buffering and error-handling logic of
// upstream `useMarkRead`.
type MarkReadTracker struct {
	mu      sync.Mutex
	session string
	marks   MarksWriter
	waiting *int64
	onError func(message string, err error)
}

// NewMarkReadTracker constructs a tracker for session. onError receives any
// non-ErrMarkBelow failure from MarkRead.
func NewMarkReadTracker(session string, onError func(message string, err error)) *MarkReadTracker {
	return &MarkReadTracker{
		session: session,
		onError: onError,
	}
}

// SetMarks supplies (or clears, if nil) the reader's held marks writer.
// If a timestamp was reported while marks were unavailable, it is flushed now.
func (t *MarkReadTracker) SetMarks(ctx context.Context, marks MarksWriter) {
	t.mu.Lock()
	t.marks = marks
	var pending *int64
	if marks != nil && t.waiting != nil {
		v := *t.waiting
		pending = &v
		t.waiting = nil
	}
	t.mu.Unlock()
	if pending != nil {
		t.Report(ctx, *pending)
	}
}

// Report records that an answer at answeredAt (epoch ms) was shown.
// If marks are not held yet, only the newest answeredAt is kept until SetMarks.
func (t *MarkReadTracker) Report(ctx context.Context, answeredAt int64) {
	t.mu.Lock()
	marks := t.marks
	if marks == nil {
		v := answeredAt
		t.waiting = &v
		t.mu.Unlock()
		return
	}
	session := t.session
	onError := t.onError
	t.mu.Unlock()

	if err := marks.MarkRead(ctx, session, answeredAt); err != nil && !errors.Is(err, ErrMarkBelow) {
		if onError != nil {
			onError("coding: marking a session read failed", err)
		}
	}
}
