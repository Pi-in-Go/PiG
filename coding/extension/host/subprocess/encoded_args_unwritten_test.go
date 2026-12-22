package subprocess

import (
	"bytes"
	"strconv"
	"testing"

	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

// D31: Send snapshots a request before queueing it. The fused reader may retain raw JSON long after the host has released the frame and reused its encoder.
func TestFusedReaderOwnsQueuedRequestBytes(t *testing.T) {
	host, ext := newFusedConn()
	defer ext.Close()
	conn := NewConn("fused", host)
	observed := make(chan []byte, 1)
	conn.outbound = func(frame []byte) { observed <- bytes.Clone(frame) }
	args := json.RawMessage(` { "text" : "<unchanged>", "list": [1,2,3] } `)
	env := &Envelope{Type: MsgRequest, ID: "r1", Request: &RequestPayload{Method: "event", Event: "turn_end", Args: args}}
	want, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Send(env); err != nil {
		t.Fatal(err)
	}
	// Reuse the caller's storage before the writer even starts.
	clear(args)
	conn.Start(t.Context())
	var first []byte
	for i := range 100 {
		if i != 0 {
			env.Request.Args = json.RawMessage(`{"other":` + strconv.Itoa(i) + `}`)
			if err := conn.Send(env); err != nil {
				t.Fatal(err)
			}
		}
		payload, separate, err := ext.ReadFrameParts()
		if err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-observed:
			if !bytes.Equal(got, payload) || separate != nil {
				t.Fatalf("round %d: observer %s, reader %s and %s", i, got, payload, separate)
			}
		default:
			t.Fatalf("round %d: frame reached reader before observer", i)
		}
		if i == 0 {
			first = payload
		}
		if !bytes.Equal(first, want) {
			t.Fatalf("round %d: retained request %s, want %s", i, first, want)
		}
	}
}
