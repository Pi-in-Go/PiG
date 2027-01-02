// SPDX-License-Identifier: MIT

package subprocess

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
)

// readPeerFrame reads one frame from a fake runtime peer.
func readPeerFrame(r io.Reader) (Envelope, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return Envelope{}, err
	}
	buf := make([]byte, binary.BigEndian.Uint32(hdr[:]))
	if _, err := io.ReadFull(r, buf); err != nil {
		return Envelope{}, err
	}
	var env Envelope
	if err := json.Unmarshal(buf, &env); err != nil {
		return Envelope{}, err
	}
	return env, nil
}

// A tool_call handler's setImmediate calls pi.sendUserMessage, which runs the extension's input handler, and the input
// handler's setImmediate runs on the next turn of the event loop the tool runs on. Pi runs the tool on that loop, so the
// input handler's callback runs before tool_result; here the tool runs in Go and the input handlers a host call starts are
// dispatched to the runtime while the awaited turn's calls apply, so one turn is not enough for the callbacks they queued
// (D19): the runtime is asked for another turn after the turn that ran an input handler (see awaitEventLoopTurn).
func TestEventLoopTurnWaitsForAnInputHandlersImmediate(t *testing.T) {
	h := NewHostWithConfigRoot(t.TempDir(), t.TempDir())
	hostSide, peerSide := net.Pipe()
	conn := NewConn("turn", hostSide)
	conn.Start(t.Context())
	t.Cleanup(func() {
		_ = conn.Close("test done")
		_ = peerSide.Close()
	})
	me := withConn(&managedExt{config: ExtConfig{Name: "turn"}, host: h, nodeRuntime: true}, conn)
	inputHandler := me.makeEventHandler("input", 1)
	h.SetCallHandler(func(_ string, call *CallPayload) (*CallResultPayload, error) {
		if call.Method == "sendUserMessage" {
			if _, err := inputHandler(extension.InputEvent{Type: "input", Text: "What is 20+22?", Source: extension.InputSourceExtension, StreamingBehavior: "followUp"}, context.Background()); err != nil {
				return nil, err
			}
		}
		return &CallResultPayload{}, nil
	})
	go h.handleIncoming(me, conn)

	awaited := make(chan error, 1)
	go func() { awaited <- conn.awaitEventLoopTurn(t.Context()) }()

	frames := make(chan Envelope, 16)
	go func() {
		defer close(frames)
		for {
			env, err := readPeerFrame(peerSide)
			if err != nil {
				return
			}
			frames <- env
		}
	}()

	var turns int
	var pending *Envelope
	for {
		select {
		case err := <-awaited:
			if err != nil {
				t.Fatalf("awaitEventLoopTurn: %v", err)
			}
			if turns != 2 {
				t.Fatalf("the loop took %d turn(s), want 2: the turn that ran the tool_call handler's callback and the turn that runs the input handler's immediate", turns)
			}
			return
		case env, ok := <-frames:
			if !ok {
				t.Fatal("the connection closed before the loop turn wait returned")
			}
			switch env.Type {
			case MsgRequest:
				if env.Request == nil {
					continue
				}
				switch env.Request.Method {
				case RequestEventLoopTurn:
					turns++
					if turns == 1 {
						// The tool_call handler's immediate: pi.sendUserMessage queues the message and runs the input handler on the host.
						pending = &env
						writeWireFrame(t, peerSide, Envelope{Type: MsgCall, ID: "call-1", Call: &CallPayload{Method: "sendUserMessage", Args: json.RawMessage(`{"content":"What is 20+22?","options":{"deliverAs":"followUp"}}`)}})
						continue
					}
					writeWireFrame(t, peerSide, Envelope{Type: MsgNotify, Notify: &NotifyPayload{Method: NotifyEventLoopTurned, Args: env.Request.Args}})
					writeWireFrame(t, peerSide, Envelope{Type: MsgResponse, ID: env.ID, Response: &ResponsePayload{}})
				case "event":
					writeWireFrame(t, peerSide, Envelope{Type: MsgResponse, ID: env.ID, Response: &ResponsePayload{Result: json.RawMessage("null")}})
				default:
					writeWireFrame(t, peerSide, Envelope{Type: MsgResponse, ID: env.ID, Response: &ResponsePayload{}})
				}
			case MsgCallResult:
				if env.ID == "call-1" && pending != nil {
					// The host applied the call (and so ran the input handler): the turn the runtime asked for is taken now, behind it.
					writeWireFrame(t, peerSide, Envelope{Type: MsgNotify, Notify: &NotifyPayload{Method: NotifyEventLoopTurned, Args: pending.Request.Args}})
					writeWireFrame(t, peerSide, Envelope{Type: MsgResponse, ID: pending.ID, Response: &ResponsePayload{}})
					pending = nil
				}
			}
		}
	}
}
