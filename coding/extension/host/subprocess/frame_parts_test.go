package subprocess

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

func TestRequestFrameIsTheEnvelopesEncoding(t *testing.T) {
	timeout := 1.5
	args, err := json.Marshal(map[string]any{"text": "a<b>&c\u2028\u2029", "n": 1e21, "z": 0.1, "list": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	for name, payload := range map[string]RequestPayload{
		"event":         {Method: "event", Event: "turn_end", HandlerID: 3, Args: args},
		"members after": {Method: "tool_call", Tool: "t\"args\":0", ToolCallID: "c1", Args: args, SignalTimeoutMS: &timeout, OwnSignal: true, ExecuteID: "x", Stream: &EventStream{Seq: 2, Base: 1}},
		"empty args":    {Method: "event", Event: "e"},
		"raw spelling":  {Method: "event", Event: `"args":0`, Args: json.RawMessage(` { "k" : "\uD800\/\u0041", "k": 1.00e+02, "html":"<&>" } `)},
		"null":          {Method: "event", Event: "e", Args: json.RawMessage(`null`)},
		"surrogate":     {Method: "event", Event: "e\xed\xa0\x80", Args: args, ExecuteID: "\xed\xb0\x80"},
	} {
		t.Run(name, func(t *testing.T) {
			before := bytes.Clone(payload.Args)
			env := &Envelope{Type: MsgRequest, ID: "r1", Request: &payload}
			want, err := json.Marshal(env)
			if err != nil {
				t.Fatal(err)
			}
			frame, err := encodeFrame(env)
			if err != nil {
				t.Fatal(err)
			}
			defer frame.release()
			if got := frame.payload(); !bytes.Equal(got, want) {
				t.Fatalf("frame\n%s\nwant\n%s", got, want)
			}
			if size := binary.BigEndian.Uint32(frame.buf.Bytes()); int(size) != len(want) {
				t.Fatalf("size %d, want %d", size, len(want))
			}
			if !bytes.Equal(env.Request.Args, before) {
				t.Fatal("encoding changed the envelope's Args")
			}
		})
	}
	big := RequestPayload{Method: "event", Event: "e", Args: oversizedJSONString()}
	env := &Envelope{Type: MsgRequest, ID: "r1", Request: &big, encodedEvent: true}
	host, ext := newFusedConn()
	defer func() { _ = host.Close() }()
	defer func() { _ = ext.Close() }()
	ext.host.parts.Store(true)
	fused := NewConn("parts", host)
	const overhead = len(`{"type":"request","id":"r1","request":{"method":"event","event":"e","args":}}`)
	for _, conn := range []*Conn{NewConn("wire", nil), fused} {
		_, err = conn.encodeEnvelope(env)
		if tooLarge, ok := errors.AsType[*FrameTooLargeError](err); !ok || tooLarge.Max != MaxFrameSize || tooLarge.Size != len(big.Args)+overhead {
			t.Fatalf("%s oversized request: %v", conn.name, err)
		}
	}
	big.Args = big.Args[:MaxFrameSize-overhead]
	big.Args[len(big.Args)-1] = '"'
	frame, err := fused.encodeEnvelope(env)
	if err != nil {
		t.Fatalf("request exactly at the frame limit: %v", err)
	}
	frame.release()
}

func TestEncodedEventFrameDoesNotCopyLargeArgs(t *testing.T) {
	args := json.RawMessage(`{"type":"turn_end","context":{"messages":[{"role":"user","content":"` + strings.Repeat("x", 128<<10) + `"}]}}`)
	env := &Envelope{
		Type:         MsgRequest,
		ID:           "r1",
		Request:      &RequestPayload{Method: "event", Event: "turn_end", HandlerID: 1, Args: args},
		encodedEvent: true,
	}
	want, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	conn := NewConn("wire", nil)
	frame, err := conn.encodeEnvelope(env)
	if err != nil {
		t.Fatal(err)
	}
	if got := frame.payload(); !bytes.Equal(got, want) {
		frame.release()
		t.Fatalf("split payload differs from json.Marshal (got %d bytes, want %d)", len(got), len(want))
	}
	if frame.buf.Cap() > maxPooledEncodedFrame {
		capBytes := frame.buf.Cap()
		frame.release()
		t.Fatalf("the envelope buffer grew to %d bytes for a 128 KiB event", capBytes)
	}
	frame.release()

	// Steady-state encodeEnvelope must not allocate a copy of the 128 KiB Args.
	res := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			f, err := conn.encodeEnvelope(env)
			if err != nil {
				b.Fatal(err)
			}
			f.release()
		}
	})
	if allocBytes := res.AllocedBytesPerOp(); allocBytes > 1024 {
		t.Fatalf("encodeEnvelope allocated %d B/op for a 128 KiB encodedEvent (must stay <= 1024 B/op; split framing broken)", allocBytes)
	}
}

// A valid raw payload can exceed the nesting limit once the host wraps it in the event.
func TestEventDispatchRejectsExcessiveArgumentDepth(t *testing.T) {
	wire, peer := net.Pipe()
	conn := NewConn("depth", wire)
	conn.Start(t.Context())
	managed := withConn(&managedExt{config: ExtConfig{Name: "depth"}, host: NewHost(t.TempDir())}, conn)
	handler := managed.makeEventHandler("before_provider_request", 1)
	payload := json.RawMessage(strings.Repeat("[", 10000) + strings.Repeat("]", 10000))
	// If the request escapes validation, close on the first byte instead of awaiting a reply.
	go func() {
		var b [1]byte
		_, _ = peer.Read(b[:])
		_ = peer.Close()
	}()
	_, err := handler(map[string]any{"type": "before_provider_request", "payload": payload}, t.Context())
	_ = peer.Close()
	<-conn.done
	if err == nil || !strings.Contains(err.Error(), "exceeded max depth") {
		t.Fatalf("over-nested event: %v", err)
	}
}

type shortEventConn struct {
	net.Conn
	short bool
}

func (c *shortEventConn) Write(p []byte) (int, error) {
	if !c.short && len(p) > 1 {
		c.short = true
		return c.Conn.Write(p[:1])
	}
	return c.Conn.Write(p)
}

func TestShortEventWriteClosesTransport(t *testing.T) {
	for _, packed := range []bool{false, true} {
		wire, peer := net.Pipe()
		short := &shortEventConn{Conn: wire}
		conn := NewConn("short", short)
		if packed {
			conn.cell = &cellStream{id: 1, owner: conn, mux: &cellSocket{transport: &socketCellTransport{wire: short}}}
		}
		frame, err := conn.encodeEnvelope(&Envelope{Type: MsgRequest, Request: &RequestPayload{Method: "event", Args: json.RawMessage(`{"x":1}`)}, encodedEvent: true})
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() {
			_, _ = io.Copy(io.Discard, peer)
			close(done)
		}()
		err = conn.writeOne(outboundFrame{frame: frame})
		frame.release()
		// A queued frame must not be appended to the truncated one.
		next := conn.writeOne(outboundFrame{data: []byte(`{}`)})
		_ = wire.Close()
		<-done
		_ = peer.Close()
		if !errors.Is(err, io.ErrShortWrite) || next == nil {
			t.Errorf("packed=%v: short write: %v, next frame: %v", packed, err, next)
		}
	}
}

// A raw payload can be valid on its own but too deep once the event contains it.
func TestFusedEventChecksAssembledArgumentDepth(t *testing.T) {
	host, ext := newFusedConn()
	defer func() { _ = host.Close() }()
	defer func() { _ = ext.Close() }()
	ext.host.parts.Store(true)
	fused := NewConn("parts", host)
	for _, depth := range []int{9999, 10000} {
		args := json.RawMessage(`{"payload":` + strings.Repeat("[", depth) + strings.Repeat("]", depth) + `}`)
		env := &Envelope{Type: MsgRequest, Request: &RequestPayload{Method: "event", Args: args}, encodedEvent: true}
		frame, err := fused.encodeEnvelope(env)
		if frame != nil {
			frame.release()
		}
		if depth == 9999 {
			if err != nil {
				t.Fatal(err)
			}
		} else if _, want := NewConn("wire", nil).encodeEnvelope(env); want == nil || err == nil || err.Error() != want.Error() {
			t.Fatalf("fused: %v, wire: %v", err, want)
		}
	}
}

// Reject an oversized length before allocating or waiting for the payload, on both SDK and plain byte reads.
func TestFusedConnRejectsOversizedFrame(t *testing.T) {
	for _, mode := range []string{"bytes", "SDK"} {
		t.Run(mode, func(t *testing.T) {
			host, ext := newFusedConn()
			defer func() { _ = ext.Close() }()
			const size = MaxFrameSize + 1
			go func() {
				defer func() { _ = host.Close() }()
				_, _ = host.Write(binary.BigEndian.AppendUint32(nil, size))
			}()
			var err error
			if mode == "bytes" {
				_, err = ext.Read(make([]byte, 16))
			} else {
				_, _, err = ext.ReadFrameParts()
			}
			if tooLarge, ok := errors.AsType[*FrameTooLargeError](err); !ok || tooLarge.Max != MaxFrameSize || tooLarge.Size != size {
				t.Fatalf("read = %v, want a FrameTooLargeError for %d", err, size)
			}
		})
	}
}

func TestFusedConnBehavesAsAPipe(t *testing.T) {
	host, ext := newFusedConn()
	defer func() { _ = host.Close() }()
	conn := NewConn("fused", host)
	done := make(chan error, 1)
	payload := []byte(`{"a":[1]}`)
	go func() { done <- conn.writeFrame(payload, true) }()
	select {
	case err := <-done:
		t.Fatalf("write returned before a read: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	shell, args, err := ext.ReadFrameParts()
	if err != nil || !bytes.Equal(shell, payload) || args != nil {
		t.Fatalf("read %q %q %v", shell, args, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// A byte reader gets the socket's framing.
	go func() { done <- conn.writeFrame(payload, true) }()
	raw := make([]byte, 4+len(payload))
	if _, err := io.ReadFull(ext, raw[:2]); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(ext, raw[2:]); err != nil || !bytes.Equal(raw[4:], payload) || int(binary.BigEndian.Uint32(raw)) != len(payload) {
		t.Fatalf("byte read %q %v", raw, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := ext.SetReadDeadline(time.Now().Add(10 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ext.ReadFrameParts(); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("read past deadline: %v", err)
	}
	if err := ext.SetReadDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := host.SetWriteDeadline(time.Now().Add(10 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if err := conn.writeFrame(payload, true); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("write past deadline: %v", err)
	}
	if err := host.SetWriteDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}
	go func() { done <- conn.writeFrame(payload, true) }()
	if err := ext.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("blocked write after close: %v", err)
	}
	if _, _, err := ext.ReadFrameParts(); !errors.Is(err, io.EOF) {
		t.Fatalf("read after close: %v", err)
	}
}
