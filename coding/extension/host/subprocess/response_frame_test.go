package subprocess

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"reflect"
	"sync"
	"testing"
	"time"
)

// The read loop must preserve every envelope field and the full decoder's
// errors, including after its input buffer has been returned for reuse.
func TestParseResponseFrameAgreesWithTheFullDecode(t *testing.T) {
	frames := []string{
		`{"type":"response","id":"r7","response":{}}`,
		`{"type":"response","id":"r7","response":{"result":null}}`,
		`{"type":"response","id":"r12345","response":{"result":{"a":[1,2,{"b":"c}}"}],"d":"\u00e9"}}}`,
		`{"type":"response","id":"r7","response":{"result":"a very long result string that is longer than the sixty-four bytes of a frame"}}`,
		`{"type":"response","id":"r7","response":{"result":1,"error":null}}`,
		`{"type":"response","id":"r7","response":{"result":1},"x":1}`,
		`{"type":"response","id":"r7","response":{"result":1}, "x":{"y":1}}`,
		`{"type":"response","id":"r7","response":{"error":{"message":"m"}}}`,
		`{"type":"response","id":"","response":{}}`,
		`{"type":"response","id":"r\u0037","response":{}}`,
		`{"type":"response","id":"r7","response":{"result":"\ud800"}}`,
		`{"type":"response","id":"r\ud800","response":{"result":1}}`,
		`{"type":"response","id":"r7","response":{"result":1,"error":{"message":"\ud800"}}}`,
		`{"type":"response","id":"r7","response":{"result":null},"notify":{"method":"extra"}}`,
		`{"type":"response","id":"r7","response":{"result":1,"result":2}}`,
		`{"type":"response","id":"r7","id":"r8","response":{}}`,
		`{"type":"response","id":"r7","response":{"result":1},"response":{"error":{"message":"m"}}}`,
		`{"type":"response","id":"r7","response":{},"type":"call_result"}`,
		` {"response" : { "result" : [ 1, 2 ] }, "id" : "r\u0037", "type":"response" } `,
		`{"type":"response","id":"r7","response":{"result":1}} null`,
		`{"type":"response","id":"r7","response":{"result":1}`,
		`{"type":"response","id":"r7","response":{"result":1}}}`,
		`{"type":"response","id":"r7","response":{"result":}}`,
		`{"type":"response","id":"r7","response":{"result":1,}}`,
		`{"type":"call_result","id":"r7","response":{}}`,
	}
	conn := NewConn("decode", nil)
	conn.newRequestID() // Exercise replies inside and outside the current chunk.
	var decoder inboundDecoder
	check := func(data []byte) {
		t.Helper()
		var want Envelope
		wantErr := decodeEnvelope(data, &want)
		buf := bytes.Clone(data)
		got, err := decoder.decode(conn, buf)
		clear(buf)
		if wantErr != nil {
			if err == nil || got != nil || err.Error() != wantErr.Error() {
				t.Fatalf("%q: got %+v, %v; want error %v", data, got, err, wantErr)
			}
			return
		}
		if err != nil || got == nil {
			t.Fatalf("%q: got %+v, %v; want %+v", data, got, err, want)
		}
		decoded := *got
		decoded.pooled = nil
		if !reflect.DeepEqual(decoded, want) {
			t.Fatalf("%q: got %+v (%+v); want %+v (%+v)", data, decoded, decoded.Response, want, want.Response)
		}
		releaseResponse(got)
	}
	for _, frame := range frames {
		data := []byte(frame)
		check(data)
		for i, original := range data {
			for _, b := range []byte{'"', '\\', '}', '{', ',', ' ', ':', 0xff, 'x', '0'} {
				data[i] = b
				check(data)
			}
			data[i] = original
		}
	}
}

// Every request ID of a connection is its own "r" and number, whichever goroutine took it, across the chunks that spell them.
func TestRequestIDsAreUniqueAcrossChunks(t *testing.T) {
	c := NewConn("ids", nil)
	const workers, each = 8, 500
	ids := make([][]string, workers)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			for range each {
				ids[w] = append(ids[w], c.newRequestID())
			}
		})
	}
	wg.Wait()
	seen := map[string]bool{}
	for _, list := range ids {
		for _, id := range list {
			if seen[id] {
				t.Fatalf("request ID %s taken twice", id)
			}
			seen[id] = true
			var n uint64
			if _, err := fmt.Sscanf(id, "r%d", &n); err != nil || n < 1 || n > workers*each || fmt.Sprintf("r%d", n) != id {
				t.Fatalf("request ID %q is not r and a number from 1 to %d", id, workers*each)
			}
		}
	}
	if len(seen) != workers*each {
		t.Fatalf("%d distinct IDs, want %d", len(seen), workers*each)
	}
}

// echoResponder answers each request frame, after a random delay, with a response whose result is the request's own id, so a request that receives another's response is caught.
func echoResponder(conn net.Conn, seed uint64) {
	rng := rand.New(rand.NewPCG(seed, 1))
	var write sync.Mutex
	var length [4]byte
	idKey := []byte(`"id":"`)
	for {
		if _, err := io.ReadFull(conn, length[:]); err != nil {
			return
		}
		frame := make([]byte, binary.BigEndian.Uint32(length[:]))
		if _, err := io.ReadFull(conn, frame); err != nil {
			return
		}
		start := bytes.Index(frame, idKey)
		if start < 0 {
			continue
		}
		start += len(idKey)
		id := frame[start : start+bytes.IndexByte(frame[start:], '"')]
		delay := time.Duration(rng.IntN(3)) * 100 * time.Microsecond
		go func() {
			time.Sleep(delay)
			reply := append([]byte{0, 0, 0, 0}, `{"type":"response","id":"`...)
			reply = append(reply, id...)
			reply = append(reply, `","response":{"result":"`...)
			reply = append(reply, id...)
			reply = append(reply, `"}}`...)
			binary.BigEndian.PutUint32(reply[:4], uint32(len(reply)-4))
			write.Lock()
			_, _ = conn.Write(reply)
			write.Unlock()
		}()
	}
}

// A request that ends before its response, or whose channel saw a second answer, never hands its channel's content to another request: every response a request receives is the response to its own id.
func TestResponseChannelsNeverCrossRequests(t *testing.T) {
	hostSide, extSide := net.Pipe()
	conn := NewConn("echo", hostSide)
	conn.Start(t.Context())
	go echoResponder(extSide, 1)
	t.Cleanup(func() {
		_ = conn.Close("test done")
		_ = extSide.Close()
	})
	const workers, each = 8, 300
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			rng := rand.New(rand.NewPCG(uint64(w), 2))
			for range each {
				ctx := context.Background()
				cancel := func() {}
				if rng.IntN(3) == 0 {
					ctx, cancel = context.WithTimeout(ctx, time.Duration(rng.IntN(300))*time.Microsecond)
				}
				env := &Envelope{Type: MsgRequest, Request: &RequestPayload{Method: "event", Event: "message_update", Args: []byte(`{}`)}}
				resp, err := conn.Request(ctx, env)
				cancel()
				if err != nil {
					continue
				}
				want := fmt.Sprintf("%q", env.ID)
				if resp.ID != env.ID || resp.Response == nil || string(resp.Response.Result) != want {
					t.Errorf("request %s received %+v (%+v)", env.ID, resp, resp.Response)
					return
				}
				releaseResponse(resp)
			}
		})
	}
	wg.Wait()
}
