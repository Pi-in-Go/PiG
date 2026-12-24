package host

import (
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/link"
)

// sendObservedLink reports each message sent on it before it goes out.
type sendObservedLink struct {
	link.Link
	onSend func(message []byte)
}

func (l *sendObservedLink) Send(message []byte) {
	l.onSend(message)
	l.Link.Send(message)
}

// A test that saw a `bound` or `state` sends its next message after the peer's ack of it, as in Pi, whose peer records and acks in one turn.
// Otherwise the host reads the test's call before the ack, and rejects the call as made with the previous binding ("hold 1: rebound").
func TestRawPeerAcksBeforeAMessageShows(t *testing.T) {
	a, b := link.MemoryLinkPair()
	var peer *RawPeer
	acks := 0
	observed := &sendObservedLink{Link: b, onSend: func(bytes []byte) {
		message, err := testCodec().Decode(bytes)
		must(t, err)
		if message.Kind() != "ack" {
			return
		}
		acks++
		if kinds := peer.Kinds(); len(kinds) != acks-1 {
			t.Errorf("ack %d sent with %v already visible, want only the messages acked before", acks, kinds)
		}
	}}
	peer = newRawPeer(t, observed, rawPeerOptions{NoHello: true})
	for range 2 {
		encoded, err := testCodec().Encode(&link.StateMessage{})
		must(t, err)
		a.Send(encoded)
	}
	a.Flushed()
	if kinds := peer.Kinds(); acks != 2 || len(kinds) != 2 {
		t.Fatalf("acks = %d, visible = %v, want 2 and both states", acks, kinds)
	}
}
