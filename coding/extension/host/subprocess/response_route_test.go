package subprocess

import (
	"encoding/binary"
	"errors"
	"io"
	"testing"
)

// Reference accounting and the passive observer see replies before the waiter,
// regardless of how the extension spelled the envelope.
func TestHostConnectionRoutesTheResponsesInboundDoesNotNeed(t *testing.T) {
	cases := []struct {
		name       string
		diagnostic bool
		expected   bool
		frame      func(id, result string) string
	}{
		{"SDK frame", false, false, sdkFrame},
		{"SDK frame expected by cross-process accounting", false, true, sdkFrame},
		{"SDK frame with a diagnostic observer", true, false, sdkFrame},
		{"Python frame with both observers", true, true, pythonFrame},
		{"Reordered frame with escaped ID", true, true, func(_, result string) string {
			return ` {"response": {"result": ` + result + ` }, "id": "answ\u0065red", "type": "response"} `
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host := NewHostWithConfigRoot(t.TempDir(), t.TempDir())
			var observed int
			if tc.diagnostic {
				host.SetInboundObserver(func(name string, env *Envelope) {
					observed++
					if name != "peer" || env.Type != MsgResponse || env.ID != "answered" || env.Response == nil || string(env.Response.Result) != `"the answer"` {
						t.Errorf("observer received %q: %+v (%+v)", name, env, env.Response)
					}
				})
			}
			conn, extSide := newPipeConn()
			host.observeXref(conn)
			peer := startResponsePeer(t, conn, extSide)
			if tc.expected {
				host.xref.expect(conn, "answered")
			}
			type outcome struct {
				resp *Envelope
				err  error
			}
			done := make(chan outcome, 1)
			go func() {
				resp, err := conn.Request(t.Context(), eventRequest("answered"))
				done <- outcome{resp, err}
			}()
			<-peer.requests
			peer.writeFrame(tc.frame("answered", `"the answer"`))
			got := <-done
			if got.err != nil || got.resp == nil || got.resp.ID != "answered" || got.resp.Response == nil || string(got.resp.Response.Result) != `"the answer"` {
				t.Fatalf("the request received %+v, %v", got.resp, got.err)
			}
			releaseResponse(got.resp)
			if tc.diagnostic && observed != 1 {
				t.Fatalf("observer received %d frames, want one", observed)
			}
			if tc.expected && host.xref.expects(conn, "answered") {
				t.Fatal("cross-process accounting still expects a response it read")
			}
		})
	}
}

// A complete-looking response prefix must never reach the observer or a
// waiter when the length-prefixed frame is truncated or has trailing data.
func TestInvalidResponseFailsBeforeObservation(t *testing.T) {
	const reply = `{"type":"response","id":"answered","response":{"result":1}}`
	for _, tc := range []struct {
		name      string
		frame     string
		missing   int
		operation string
	}{
		{"truncated transport", reply, 1, "read"},
		{"unfinished JSON", reply[:len(reply)-1], 0, "decode frame"},
		{"trailing value", reply + " null", 0, "decode frame"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn, extSide := newPipeConn()
			host := NewHostWithConfigRoot(t.TempDir(), t.TempDir())
			host.SetInboundObserver(func(_ string, env *Envelope) {
				t.Errorf("observed an invalid frame: %+v", env)
			})
			host.observeXref(conn)
			peer := startResponsePeer(t, conn, extSide)
			head := binary.BigEndian.AppendUint32(nil, uint32(len(tc.frame)+tc.missing))
			peer.write(head[:2])
			peer.write(append(head[2:], tc.frame...))
			_ = extSide.Close()
			<-conn.Done()
			failure, ok := errors.AsType[*TransportError](conn.failureError())
			if !ok || failure.Operation != tc.operation {
				t.Fatalf("got %v, want transport failure during %s", conn.failureError(), tc.operation)
			}
			if tc.missing != 0 && !errors.Is(failure, io.ErrUnexpectedEOF) {
				t.Fatalf("truncated frame: %v", failure)
			}
		})
	}
}
