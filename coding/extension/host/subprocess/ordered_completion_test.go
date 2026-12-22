package subprocess

import (
	"context"
	"errors"
	"io"
	"net"
	"slices"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/Pi-in-Go/PiG/coding/extension/host/invocation"
	"github.com/Pi-in-Go/PiG/coding/extension/internal/eventsegment"
)

// The cell has already sent the reply while the first write is still inside the host. Neither a member's completion nor the lead's can admit the caller, but the socket and unrelated requests must keep running.
func TestCellOrderedCompletion(t *testing.T) {
	for _, mode := range []string{"lead", "tail", "post-ack", "cancel", "disconnect"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { testCellOrderedCompletion(t, mode) })
		})
	}
}

func testCellOrderedCompletion(t *testing.T, mode string) {
	h := NewHostWithConfigRoot(t.TempDir(), t.TempDir())
	gate, blocked := make(chan struct{}), make(chan struct{})
	openGate := sync.OnceFunc(func() { close(gate) })
	unblock := sync.OnceFunc(func() { close(blocked) })
	h.SetPostAckGate(func(string) <-chan struct{} { return gate })
	var calls []string
	h.SetCallHandler(func(_ string, call *CallPayload) (*CallResultPayload, error) {
		calls = append(calls, call.Method)
		if call.Method == "ui.notify" {
			<-blocked
		}
		return &CallResultPayload{}, nil
	})
	m, group := new(cellSocket), new(cellGroup)
	lead := reserveCellStream(t, m, h, "lead", group)
	tail := reserveCellStream(t, m, h, "tail", group)
	wire, peer := net.Pipe()
	m.start(wire, t.Context().Done())
	go func() { _, _ = io.Copy(io.Discard, peer) }()
	for _, s := range []*cellStream{lead, tail} {
		c := s.owner
		c.postAckGate = &h.postAckGate
		c.Start(t.Context())
		me := withConn(&managedExt{config: ExtConfig{Name: c.name}, host: h}, c)
		me.shuttingDown.Store(true)
		h.goHandleIncoming(me, c)
	}
	defer func() {
		unblock()
		openGate()
		_ = peer.Close()
		<-lead.owner.Done()
		<-tail.owner.Done()
		h.Shutdown("done")
	}()
	send := func(s *cellStream, body string) {
		t.Helper()
		if _, err := peer.Write(cellTestFrame(s.id, body)); err != nil {
			t.Fatal(err)
		}
	}
	acked := make(chan struct{})
	ctx, cancel := context.WithCancel(invocation.WithAcknowledgment(t.Context(), func() { close(acked) }))
	defer cancel()
	reply := make(chan error, 1)
	go func() {
		request := &RequestPayload{Method: "event", Event: "input"}
		if mode != "lead" {
			request.Segment = &segmentDispatch{{Route: &eventsegment.Route{Stream: tail.id, Connection: tail.owner}}}
		}
		env, err := lead.owner.Request(ctx, &Envelope{Type: MsgRequest, ID: "r1", Request: request})
		if err == nil && (env == nil || env.Response == nil || string(env.Response.Result) != `{"taken":2}`) {
			err = errors.New("lost the original reply")
		}
		releaseResponse(env)
		reply <- err
	}()
	synctest.Wait()
	writer, parent := lead, "r1"
	if mode != "lead" {
		writer, parent = tail, "s1:r1:1"
		send(tail, `{"type":"request_state","request_state":{"request_id":"s1:r1:1","state":"started","reason":"segment"}}`)
	}
	send(writer, `{"type":"call","id":"c1","call":{"method":"ui.notify","parent_request_id":"`+parent+`"}}`)
	if mode == "post-ack" {
		send(writer, `{"type":"request_state","request_state":{"request_id":"`+parent+`","state":"blocked","reason":"external_io"}}`)
	}
	send(writer, `{"type":"call","id":"c2","call":{"method":"ui.setWidget","parent_request_id":"`+parent+`"}}`)
	send(writer, `{"type":"request_state","request_state":{"request_id":"`+parent+`","state":"completed","reason":"host_call"}}`)
	if writer != lead {
		send(lead, `{"type":"request_state","request_state":{"request_id":"r1","state":"completed"}}`)
	}
	send(lead, `{"type":"response","id":"r1","response":{"result":{"taken":2}}}`)
	synctest.Wait()
	select {
	case <-acked:
		t.Fatal("admitted before the synchronous prefix applied")
	case err := <-reply:
		t.Fatalf("reply overtook first write: %v", err)
	default:
	}
	if !slices.Equal(calls, []string{"ui.notify"}) {
		t.Fatalf("while first write is pending: %v", calls)
	}
	other := make(chan error, 1)
	go func() {
		env, err := writer.owner.Request(t.Context(), &Envelope{Type: MsgRequest, ID: "other", Request: &RequestPayload{Method: "event"}})
		releaseResponse(env)
		other <- err
	}()
	synctest.Wait()
	send(writer, `{"type":"response","id":"other","response":{}}`)
	if err := <-other; err != nil {
		t.Fatal(err)
	}
	switch mode {
	case "cancel":
		cancel()
		if err := <-reply; !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled reply: %v", err)
		}
	case "disconnect":
		if err := peer.Close(); err != nil {
			t.Fatal(err)
		}
		if err := <-reply; err == nil {
			t.Fatal("published a reply after transport failure with an effect outstanding")
		}
	default:
		unblock()
		<-acked
		if mode == "post-ack" {
			synctest.Wait()
			if len(calls) != 1 || len(reply) != 0 {
				t.Fatalf("handler completion bypassed the command's gate: calls %v, replies %d", calls, len(reply))
			}
			openGate()
		}
		if err := <-reply; err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(calls, []string{"ui.notify", "ui.setWidget"}) {
			t.Fatalf("at response: %v", calls)
		}
		return
	}
	unblock()
	synctest.Wait()
	if len(calls) != 1 {
		t.Fatalf("the cancelled pending write ran: %v", calls)
	}
}
