// SPDX-License-Identifier: MIT
package harness

import (
	"io"
	"strings"
	"testing"
	"time"
)

// A reader that stops at a long line leaves the harness blocked on a full pipe, and its run never ends.
func TestOutputReadersContinueAfterAnOverlongLine(t *testing.T) {
	const after = `{"type":"text_delta","delta":"after"}`
	for name, tc := range map[string]struct {
		read  func(io.Reader, func(StreamEvent))
		limit int
	}{
		"stdout": {scanNDJSON, maxEventLine},
		"stderr": {scanStderr, maxStderrLine},
	} {
		t.Run(name, func(t *testing.T) {
			r, w := io.Pipe()
			written := make(chan error, 1)
			go func() {
				_, err := io.WriteString(w, strings.Repeat("x", tc.limit+1<<20)+"\n"+after+"\n"+after)
				_ = w.Close()
				written <- err
			}()
			var events []StreamEvent
			tc.read(r, func(ev StreamEvent) { events = append(events, ev) })
			select {
			case err := <-written:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the writer is still blocked")
			}
			if len(events) != 3 || !strings.Contains(events[0].Text, "skipped") || !strings.Contains(events[1].Text, "after") || !strings.Contains(events[2].Text, "after") {
				t.Fatalf("got %d events, want a skip note and the two lines after it", len(events))
			}
		})
	}
}
