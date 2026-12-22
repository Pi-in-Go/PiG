package subprocess

import (
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"testing/synctest"
)

// D20: a packed member must behave as if it had its own socket, so one that stops draining cannot withhold a sibling's reply. Its own frames all arrive afterwards, in order and before the end of its input.
func TestStalledCellMemberDelaysOnlyItself(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, h, group := new(cellSocket), new(Host), new(cellGroup)
		stalled := reserveCellStream(t, m, h, "stalled", group)
		sibling := reserveCellStream(t, m, h, "sibling", group)
		wire, peer := net.Pipe()
		defer func() { _ = peer.Close() }()
		m.start(wire, t.Context().Done())
		frames := 5 * cap(stalled.inbox)
		go func() {
			for i := range frames {
				_, _ = peer.Write(cellTestFrame(stalled.id, fmt.Sprintf(`{"type":"response","id":"%d","response":{}}`, i)))
			}
			_, _ = peer.Write(cellTestFrame(cellEOF|stalled.id, ""))
			_, _ = peer.Write(cellTestFrame(sibling.id, `{"type":"response","id":"next","response":{}}`))
		}()
		synctest.Wait()
		if len(sibling.inbox) != 1 {
			t.Fatal("a stalled member withholds its sibling's reply")
		}
		for i := range frames {
			env, err := stalled.receive(t.Context())
			if err != nil || env.ID != fmt.Sprint(i) {
				t.Fatalf("frame %d: %+v, %v", i, env, err)
			}
			releaseResponse(env)
		}
		if _, err := stalled.receive(t.Context()); !errors.Is(err, io.EOF) {
			t.Fatalf("after the last frame: %v, want EOF", err)
		}
		if stalled.backlog != nil || stalled.backlogBytes != 0 {
			t.Fatalf("drained backlog keeps %d frames, %d bytes", len(stalled.backlog), stalled.backlogBytes)
		}
	})
}
