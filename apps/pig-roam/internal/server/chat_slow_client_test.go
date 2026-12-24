// SPDX-License-Identifier: MIT

package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
)

// openUnread sends a message on a connection whose answer nobody reads past its status.
func openUnread(t *testing.T, base, body string) {
	t.Helper()
	host := strings.TrimPrefix(base, "http://")
	conn, err := net.Dial("tcp", host)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_, err = fmt.Fprintf(conn, "POST /api/chat/stream HTTP/1.1\r\nHost: %s\r\nOrigin: %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", host, base, len(body), body)
	if err != nil {
		t.Fatal(err)
	}
	status := make([]byte, len("HTTP/1.1 200"))
	if _, err := io.ReadFull(conn, status); err != nil || string(status) != "HTTP/1.1 200" {
		t.Fatalf("the message was answered %q (%v)", status, err)
	}
}

func TestUnreadStreamHoldsNeitherTheRunNorStop(t *testing.T) {
	c := startTurns(t)
	openUnread(t, c.ts.URL, `{"harness":"pig","prompt":"flood","durableConversationId":"`+c.id+`"}`)
	c.until("the agent writes all it has while nobody reads", func() bool {
		_, err := os.Stat(filepath.Join(c.logs, "flood.flooded"))
		return err == nil
	})
	c.call(http.MethodPost, "/api/chat/stop", map[string]any{}, http.StatusOK, nil)
	c.until("the stopped answer is saved", func() bool {
		entries := c.entries()
		return len(entries) == 2 && entries[1].Stopped
	})
}

func TestShutdownEndsAnUnreadStream(t *testing.T) {
	c := startTurns(t)
	openUnread(t, listenAndServe(t, c.srv), `{"harness":"pig","prompt":"flood","durableConversationId":"`+c.id+`"}`)
	c.until("the agent writes all it has", func() bool {
		_, err := os.Stat(filepath.Join(c.logs, "flood.flooded"))
		return err == nil
	})
	shutdownPromptly(t, c.srv)
	if entries := c.entries(); len(entries) != 2 || !entries[1].Stopped {
		t.Fatalf("the ended answer is saved as %+v", entries[1:])
	}
}

// A page far behind is cut off, one that keeps up gets every event once, and a late one gets the whole answer.
func TestRunLogStaysSmallAndLosesNoAnswer(t *testing.T) {
	l := newRunLog()
	var cut bool
	stuck, keeping := &logReader{cut: func() { cut = true }}, &logReader{cut: func() { t.Error("a page that keeps up was cut off") }}
	l.readers[stuck], l.readers[keeping] = struct{}{}, struct{}{}
	l.add(harness.StreamEvent{Type: "start"})
	if events, _ := l.next(stuck); len(events) != 1 {
		t.Fatalf("the first read gave %d events", len(events))
	}
	seen := 0
	read := func() {
		events, _ := l.next(keeping)
		seen += len(events)
	}
	const rounds = 6000
	var text strings.Builder
	noise := strings.Repeat("n", 8<<10)
	for i := range rounds {
		word := fmt.Sprintf("w%d ", i)
		text.WriteString(word)
		l.add(harness.StreamEvent{Type: "text_delta", Text: word})
		l.add(harness.StreamEvent{Type: "notice", Text: noise})
		if i%100 == 0 {
			read()
		}
		if l.size > maxRunLog {
			t.Fatalf("the log holds %d bytes", l.size)
		}
	}
	l.end()
	read()
	if !cut || seen != 1+2*rounds {
		t.Fatalf("cut %v, the page that kept up saw %d events", cut, seen)
	}
	late := &logReader{}
	l.readers[late] = struct{}{}
	events, _ := l.next(late)
	var got strings.Builder
	for _, ev := range events {
		var full harness.StreamEvent
		if err := json.Unmarshal(ev.payload, &full); err != nil {
			t.Fatal(err)
		}
		if ev.kind == "text_delta" {
			got.WriteString(full.Text)
		}
	}
	if got.String() != text.String() {
		t.Fatalf("a late page got %d of %d bytes of the answer", got.Len(), text.Len())
	}
	if more, wait := l.next(late); more != nil || wait != nil {
		t.Fatal("an ended log had more")
	}
}
