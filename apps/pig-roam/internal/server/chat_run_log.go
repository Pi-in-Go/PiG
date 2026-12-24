// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
)

const (
	// maxRunLog is how much of a run is kept as it was streamed. Past it, the older part is kept in fewer, larger events.
	maxRunLog = 8 << 20
	// recentRunEvents stay as they were streamed, so a page that is only a little behind is never sent away.
	recentRunEvents = 512
	// lastWriteGrace is how long a stopping server waits for a page to take the rest of its stream.
	lastWriteGrace = time.Second
)

type runEvent struct {
	kind    string
	payload []byte
}

// runLog holds what one run streamed. The run adds to it and never waits for a page; every page reads it at its own
// pace, from the start.
type runLog struct {
	mu     sync.Mutex
	events []runEvent
	size   int
	limit  int
	ended  bool
	wake   chan struct{} // closed when there is more to read
	// The first merged events stand for the first dropped ones: a reader's place counts events as they were streamed.
	merged, dropped int
	readers         map[*logReader]struct{}
}

type logReader struct {
	at  int
	cut func() // ends its stream, also while a write waits for the page
}

func newRunLog() *runLog {
	return &runLog{limit: maxRunLog, wake: make(chan struct{}), readers: map[*logReader]struct{}{}}
}

func (l *runLog) add(ev harness.StreamEvent) { l.addPayload(ev.Type, ev) }

func (l *runLog) addPayload(kind string, ev any) {
	payload, err := json.Marshal(ev)
	if err != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ended {
		return
	}
	l.events = append(l.events, runEvent{kind, payload})
	l.size += len(payload)
	if l.size > l.limit {
		l.shrink()
	}
	close(l.wake)
	l.wake = make(chan struct{})
}

// followed reports whether a page reads the log.
func (l *runLog) followed() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.readers) > 0
}

func (l *runLog) end() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.ended {
		l.ended = true
		close(l.wake)
	}
}

// shrink merges the older events. A page that has not read them all yet is cut off: it opens the run again, from the
// start, once it reads.
func (l *runLog) shrink() {
	older := len(l.events) - recentRunEvents
	if older <= l.merged {
		older = len(l.events) - 1 // nobody has read the newest yet, and a page that read all before it keeps up
	}
	kept := mergeRunEvents(l.events[:older])
	seen := l.dropped + older - l.merged
	for reader := range l.readers {
		if reader.at < seen && reader.at > 0 {
			delete(l.readers, reader)
			reader.cut()
		}
	}
	l.events = append(kept, l.events[older:]...)
	l.merged, l.dropped = len(kept), seen
	l.size = 0
	for _, ev := range l.events {
		l.size += len(ev.payload)
	}
	// What is left is the answer itself, which the server holds anyway until it is saved.
	l.limit = max(maxRunLog, 2*l.size)
}

// mergeRunEvents joins the pieces of a text and leaves out what only a page that watched it happen shows.
func mergeRunEvents(events []runEvent) []runEvent {
	var out []runEvent
	var text []byte
	var open harness.StreamEvent
	flush := func() {
		if open.Type == "" {
			return
		}
		open.Text = string(text)
		if payload, err := json.Marshal(open); err == nil {
			out = append(out, runEvent{open.Type, payload})
		}
		open, text = harness.StreamEvent{}, nil
	}
	for _, ev := range events {
		switch ev.kind {
		case "stderr", "notice", "context_usage", "queue":
			continue
		case "text_delta", "thinking_delta", "tool_start", "tool_end":
		default:
			flush()
			out = append(out, ev)
			continue
		}
		var full harness.StreamEvent
		if json.Unmarshal(ev.payload, &full) != nil {
			continue
		}
		if ev.kind == "tool_start" || ev.kind == "tool_end" {
			flush()
			full.InputParts, full.OutputParts, full.Metadata = nil, nil, nil
			if payload, err := json.Marshal(full); err == nil {
				out = append(out, runEvent{ev.kind, payload})
			}
			continue
		}
		if open.Type != ev.kind {
			flush()
			open = full
		}
		text = append(text, full.Text...)
	}
	flush()
	return slices.Clip(out)
}

// next returns the events after the reader's place, or a channel to wait on when there are none yet.
func (l *runLog) next(reader *logReader) (events []runEvent, wait <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	from := 0
	if reader.at > 0 {
		from = l.merged + reader.at - l.dropped
	}
	if _, reading := l.readers[reader]; !reading {
		return nil, nil
	}
	if from < len(l.events) {
		events = l.events[from:len(l.events):len(l.events)]
		reader.at = l.dropped + len(l.events) - l.merged
		return events, nil
	}
	if l.ended {
		return nil, nil
	}
	return nil, l.wake
}

// join counts a page among those that read the log, until it leaves.
func (l *runLog) join() *logReader {
	reader := &logReader{cut: func() {}}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.readers[reader] = struct{}{}
	return reader
}

func (l *runLog) leave(reader *logReader) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.readers, reader)
}

// follow streams the log to a page that joined it until the run ends, the page leaves or it is too far behind. It
// reports whether the page was too far behind.
func (s *Server) follow(ctx context.Context, w http.ResponseWriter, l *runLog, reader *logReader) (behind bool) {
	defer l.leave(reader)
	conn := http.NewResponseController(w)
	ctx, leave := context.WithCancel(ctx)
	defer leave()
	var cut atomic.Bool
	defer func() { behind = cut.Load() }()
	l.mu.Lock()
	reader.cut = func() {
		cut.Store(true)
		leave()
		_ = conn.SetWriteDeadline(time.Now())
	}
	l.mu.Unlock()
	lastWrites := func() { _ = conn.SetWriteDeadline(time.Now().Add(lastWriteGrace)) }
	defer context.AfterFunc(s.life, lastWrites)()
	for {
		events, wait := l.next(reader)
		if len(events) == 0 && wait == nil {
			return false
		}
		if len(events) == 0 {
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return false
			}
		}
		if s.life.Err() != nil {
			lastWrites()
		}
		for _, ev := range events {
			if ctx.Err() != nil {
				return false
			}
			if err := writeRunEvent(w, ev); err != nil {
				return false
			}
		}
		if conn.Flush() != nil {
			return false
		}
	}
}

func writeRunEvent(w http.ResponseWriter, ev runEvent) error {
	for _, part := range [][]byte{[]byte("event: " + ev.kind + "\ndata: "), ev.payload, []byte("\n\n")} {
		if _, err := w.Write(part); err != nil {
			return err
		}
	}
	return nil
}
