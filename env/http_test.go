package env

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const terminalTestTimeout = 20 * time.Second

func remoteCode(err error) string {
	if remote, ok := errors.AsType[*RemoteError](err); ok {
		return remote.Code
	}
	return fmt.Sprint(err)
}

// eventually polls what only the system can tell, with no event to wait for.
func eventually(t *testing.T, what string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(terminalTestTimeout)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// newScriptedTransportConnection creates a Connection backed by an in-process Transport that parses incoming frames
// and passes each request to handler.
func newScriptedTransportConnection(
	t testing.TB,
	handler func(op string, id uint32, body Json, payload []byte, send func(kind byte, id uint32, value Json, payload []byte)),
) *Connection {
	t.Helper()
	conn := NewConnection(ConnectionOptions{
		Transport: func(_ context.Context, token string, events TransportEvents) (Transport, error) {
			events.Data([]byte("PI-ENV " + token + "\n"))
			var buf []byte
			var mu sync.Mutex
			send := func(kind byte, id uint32, value Json, payload []byte) {
				frame, err := encodeFrame(kind, id, value, payload)
				if err != nil {
					return
				}
				events.Data(frame)
			}
			return &scriptedTransport{
				write: func(data []byte) {
					mu.Lock()
					buf = append(buf, data...)
					for len(buf) >= 4 {
						length := int(binary.BigEndian.Uint32(buf[0:4]))
						if len(buf) < 4+length {
							break
						}
						frame := append([]byte(nil), buf[4:4+length]...)
						buf = buf[4+length:]
						mu.Unlock()
						kind := frame[0]
						id := binary.BigEndian.Uint32(frame[1:5])
						jsonLen := int(binary.BigEndian.Uint32(frame[5:9]))
						var body Json
						_ = json.Unmarshal(frame[9:9+jsonLen], &body)
						payload := frame[9+jsonLen:]
						if kind == frameRequest {
							op, _ := body["op"].(string)
							handler(op, id, body, payload, send)
						} else if kind == frameCancel {
							handler("__cancel", id, body, nil, send)
						}
						mu.Lock()
					}
					mu.Unlock()
				},
				close: func() {
					events.End(nil)
				},
			}, nil
		},
	})
	t.Cleanup(conn.Close)
	return conn
}

type scriptedTransport struct {
	write func([]byte)
	close func()
}

func (s *scriptedTransport) Write(data []byte) { s.write(data) }
func (s *scriptedTransport) Close()            { s.close() }

// mockHttpDaemon simulates a pi-env daemon supporting `process` which spawns an in-process `pi-env http` handler.
type mockHttpHandler func(
	op string,
	id uint32,
	body Json,
	payload []byte,
	send func(kind byte, id uint32, value Json, payload []byte),
)

func newMockHttpConnection(t testing.TB, onHttp func(procIndex int, kill func()) mockHttpHandler) (*Connection, *atomic.Int32) {
	t.Helper()
	var spawned atomic.Int32
	var procs sync.Map
	var kills sync.Map
	conn := newScriptedTransportConnection(t, func(op string, id uint32, body Json, payload []byte, outerSend func(kind byte, id uint32, value Json, payload []byte)) {
		switch op {
		case "hello":
			outerSend(frameResult, id, Json{
				"protocol": 1, "version": "test", "os": "linux", "arch": "x86_64",
				"home": "/", "tmpdir": "/tmp", "separator": "/", "cwd": "/work", "pid": 1,
				"exe":      "/usr/local/bin/pi-env",
				"features": []string{"process"},
			}, nil)
		case "process":
			argv, _ := body["argv"].([]any)
			var token string
			for i := 0; i+1 < len(argv); i++ {
				if argv[i] == "--token" {
					token, _ = argv[i+1].(string)
				}
			}
			idx := int(spawned.Add(1))
			var procMu sync.Mutex
			var procBuf []byte
			var ended atomic.Bool
			kill := func() {
				if ended.CompareAndSwap(false, true) {
					outerSend(frameResult, id, Json{"exitCode": 137}, nil)
				}
			}
			innerHandler := onHttp(idx, kill)
			innerSend := func(kind byte, innerID uint32, value Json, innerPayload []byte) {
				if ended.Load() {
					return
				}
				frame, err := encodeFrame(kind, innerID, value, innerPayload)
				if err != nil {
					return
				}
				outerSend(frameEvent, id, Json{"kind": "output", "stream": "stdout"}, frame)
			}
			procMu.Lock()
			procs.Store(id, func(stdin []byte) {
				procMu.Lock()
				procBuf = append(procBuf, stdin...)
				for len(procBuf) >= 4 {
					length := int(binary.BigEndian.Uint32(procBuf[0:4]))
					if len(procBuf) < 4+length {
						break
					}
					frame := append([]byte(nil), procBuf[4:4+length]...)
					procBuf = procBuf[4+length:]
					procMu.Unlock()
					kind := frame[0]
					innerID := binary.BigEndian.Uint32(frame[1:5])
					jsonLen := int(binary.BigEndian.Uint32(frame[5:9]))
					var innerBody Json
					_ = json.Unmarshal(frame[9:9+jsonLen], &innerBody)
					innerPayload := frame[9+jsonLen:]
					if kind == frameRequest {
						innerOp, _ := innerBody["op"].(string)
						if innerOp == "hello" {
							innerSend(frameResult, innerID, Json{
								"protocol": 1, "version": "test", "os": "linux", "arch": "x86_64",
								"home": "/", "tmpdir": "/tmp", "separator": "/", "cwd": "/work", "pid": 2,
							}, nil)
						} else {
							innerHandler(innerOp, innerID, innerBody, innerPayload, innerSend)
						}
					} else if kind == frameCancel {
						innerHandler("__cancel", innerID, innerBody, nil, innerSend)
					}
					procMu.Lock()
				}
				procMu.Unlock()
			})
			kills.Store(id, kill)
			procMu.Unlock()

			outerSend(frameEvent, id, Json{"kind": "started", "pid": 1000 + idx}, nil)
			outerSend(frameEvent, id, Json{"kind": "output", "stream": "stdout"}, []byte("PI-ENV "+token+"\n"))
		case "processWrite":
			targetFloat, _ := body["target"].(float64)
			target := uint32(targetFloat)
			if fn, ok := procs.Load(target); ok {
				fn.(func([]byte))(payload)
			}
			outerSend(frameResult, id, Json{}, nil)
		case "__cancel":
			if fn, ok := kills.Load(id); ok {
				fn.(func())()
				procs.Delete(id)
				kills.Delete(id)
			}
		}
	})
	return conn, &spawned
}

func TestOpenHttpRefusesDaemonWithoutExeOrProcessFeature(t *testing.T) {
	t.Parallel()
	t.Run("missing exe", func(t *testing.T) {
		t.Parallel()
		conn := newScriptedTransportConnection(t, func(op string, id uint32, _ Json, _ []byte, send func(byte, uint32, Json, []byte)) {
			if op == "hello" {
				send(frameResult, id, Json{
					"protocol": 1, "version": "test", "os": "linux", "arch": "x86_64",
					"home": "/", "tmpdir": "/tmp", "separator": "/", "cwd": "/", "pid": 1,
					"features": []string{"process"},
				}, nil)
			}
		})
		_, err := OpenHttp(context.Background(), conn)
		if remoteCode(err) != "not_supported" {
			t.Fatalf("err = %v, want not_supported", err)
		}
	})
	t.Run("missing process feature", func(t *testing.T) {
		t.Parallel()
		conn := newScriptedTransportConnection(t, func(op string, id uint32, _ Json, _ []byte, send func(byte, uint32, Json, []byte)) {
			if op == "hello" {
				send(frameResult, id, Json{
					"protocol": 1, "version": "test", "os": "linux", "arch": "x86_64",
					"home": "/", "tmpdir": "/tmp", "separator": "/", "cwd": "/", "pid": 1,
					"exe": "/usr/local/bin/pi-env",
				}, nil)
			}
		})
		_, err := OpenHttp(context.Background(), conn)
		if remoteCode(err) != "not_supported" {
			t.Fatalf("err = %v, want not_supported", err)
		}
	})
}

func TestOpenHttpFetchStreamingRedirectsAndCredits(t *testing.T) {
	t.Parallel()
	var credits atomic.Int64
	var lastMethod atomic.Value
	var lastHeaders atomic.Value
	var lastBody atomic.Value

	conn, _ := newMockHttpConnection(t, func(_ int, _ func()) mockHttpHandler {
		return func(op string, id uint32, body Json, payload []byte, send func(byte, uint32, Json, []byte)) {
			switch op {
			case "httpCredit":
				bytesVal, _ := body["bytes"].(float64)
				credits.Add(int64(bytesVal))
				send(frameResult, id, Json{}, nil)
			case "http":
				rawURL, _ := body["url"].(string)
				method, _ := body["method"].(string)
				lastMethod.Store(method)
				lastHeaders.Store(body["headers"])
				lastBody.Store(string(payload))

				switch rawURL {
				case "http://example.local/echo":
					send(frameEvent, id, Json{
						"kind":    "head",
						"status":  200,
						"headers": [][]string{{"set-cookie", "a=1"}, {"set-cookie", "b=2"}, {"content-type", "text/plain"}},
					}, nil)
					send(frameEvent, id, Json{"kind": "body"}, []byte("hello "))
					send(frameEvent, id, Json{"kind": "body"}, []byte(string(payload)))
					send(frameResult, id, Json{}, nil)

				case "http://example.local/moved":
					send(frameEvent, id, Json{
						"kind":    "head",
						"status":  302,
						"headers": [][]string{{"location", "/target"}},
					}, nil)
					send(frameResult, id, Json{}, nil)

				case "http://example.local/target":
					send(frameEvent, id, Json{"kind": "head", "status": 200, "headers": [][]string{}}, nil)
					send(frameEvent, id, Json{"kind": "body"}, []byte(method+" /target"))
					send(frameResult, id, Json{}, nil)

				case "http://example.local/cross":
					send(frameEvent, id, Json{
						"kind":    "head",
						"status":  307,
						"headers": [][]string{{"location", "http://other.local/dest"}},
					}, nil)
					send(frameResult, id, Json{}, nil)

				case "http://other.local/dest":
					send(frameEvent, id, Json{"kind": "head", "status": 200, "headers": [][]string{}}, nil)
					send(frameResult, id, Json{}, nil)

				case "http://example.local/big":
					send(frameEvent, id, Json{"kind": "head", "status": 200, "headers": [][]string{}}, nil)
					chunk := bytes.Repeat([]byte("x"), httpGrantStep)
					send(frameEvent, id, Json{"kind": "body"}, chunk)
					send(frameEvent, id, Json{"kind": "body"}, chunk)
					send(frameResult, id, Json{}, nil)

				case "http://example.local/badstatus":
					send(frameEvent, id, Json{"kind": "head", "status": 999, "headers": [][]string{}}, nil)
					send(frameResult, id, Json{}, nil)

				case "http://example.local/nocontent":
					send(frameEvent, id, Json{"kind": "head", "status": 204, "headers": [][]string{}}, nil)
					send(frameResult, id, Json{}, nil)
				}
			}
		}
	})

	client, err := OpenHttp(context.Background(), conn)
	if err != nil {
		t.Fatalf("OpenHttp: %v", err)
	}
	t.Cleanup(client.Close)

	// Echo with multi-value Set-Cookie and request body.
	resp, err := client.Fetch(context.Background(), "http://example.local/echo", &HttpFetchOptions{
		Method:  "POST",
		Headers: http.Header{"Content-Type": {"application/json"}, "Content-Length": {"999"}},
		Body:    strings.NewReader("world"),
	})
	if err != nil {
		t.Fatalf("Fetch echo: %v", err)
	}
	data, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil || string(data) != "hello world" {
		t.Fatalf("echo body = %q, %v", data, err)
	}
	if resp.Status != 200 || resp.URL != "http://example.local/echo" || resp.Redirected {
		t.Fatalf("echo meta = %+v", resp)
	}
	if cookies := resp.Headers.Values("Set-Cookie"); len(cookies) != 2 || cookies[0] != "a=1" || cookies[1] != "b=2" {
		t.Fatalf("Set-Cookie = %v, want [a=1 b=2]", cookies)
	}

	// Redirect follow: 302 POST -> GET, drops body and content-type.
	followed, err := client.Fetch(context.Background(), "http://example.local/moved", &HttpFetchOptions{
		Method:  "POST",
		Headers: http.Header{"Content-Type": {"text/plain"}},
		Body:    strings.NewReader("x"),
	})
	if err != nil {
		t.Fatalf("Fetch redirect follow: %v", err)
	}
	fBody, _ := io.ReadAll(followed.Body)
	_ = followed.Body.Close()
	if string(fBody) != "GET /target" || !followed.Redirected || followed.URL != "http://example.local/target" {
		t.Fatalf("followed = %q redirected=%v url=%q", fBody, followed.Redirected, followed.URL)
	}
	if lastBody.Load().(string) != "" {
		t.Fatalf("redirected body = %q, want empty", lastBody.Load())
	}

	// Redirect manual: returns 302 as-is.
	manual, err := client.Fetch(context.Background(), "http://example.local/moved", &HttpFetchOptions{Redirect: HttpRedirectManual})
	if err != nil {
		t.Fatalf("Fetch redirect manual: %v", err)
	}
	_ = manual.Body.Close()
	if manual.Status != 302 || manual.Headers.Get("Location") != "/target" {
		t.Fatalf("manual = status %d loc %q", manual.Status, manual.Headers.Get("Location"))
	}

	// Redirect error: fails.
	if _, err := client.Fetch(context.Background(), "http://example.local/moved", &HttpFetchOptions{Redirect: HttpRedirectError}); err == nil {
		t.Fatal("expected error on redirect: error")
	}

	// Cross-origin redirect drops Authorization and Cookie.
	cross, err := client.Fetch(context.Background(), "http://example.local/cross", &HttpFetchOptions{
		Headers: http.Header{"Authorization": {"Bearer secret"}, "Cookie": {"sid=1"}, "X-Keep": {"yes"}},
	})
	if err != nil {
		t.Fatalf("Fetch cross: %v", err)
	}
	_ = cross.Body.Close()
	rawHdrs, _ := lastHeaders.Load().([]any)
	for _, item := range rawHdrs {
		pair, _ := item.([]any)
		if len(pair) >= 1 && (pair[0] == "authorization" || pair[0] == "cookie") {
			t.Fatalf("cross-origin redirect leaked header %v", pair)
		}
	}

	// 204 has empty body.
	nc, err := client.Fetch(context.Background(), "http://example.local/nocontent", nil)
	if err != nil {
		t.Fatalf("Fetch 204: %v", err)
	}
	ncBytes, _ := io.ReadAll(nc.Body)
	_ = nc.Body.Close()
	if nc.Status != 204 || len(ncBytes) != 0 {
		t.Fatalf("204 = status %d len %d", nc.Status, len(ncBytes))
	}

	// Invalid status -> EPROTO.
	if _, err := client.Fetch(context.Background(), "http://example.local/badstatus", nil); remoteCode(err) != "EPROTO" {
		t.Fatalf("badstatus err = %v, want EPROTO", err)
	}

	// Reading body past httpGrantStep grants httpCredit.
	bigResp, err := client.Fetch(context.Background(), "http://example.local/big", nil)
	if err != nil {
		t.Fatalf("Fetch big: %v", err)
	}
	bigBytes, err := io.ReadAll(bigResp.Body)
	_ = bigResp.Body.Close()
	if err != nil || len(bigBytes) != 2*httpGrantStep {
		t.Fatalf("big read = %d, %v", len(bigBytes), err)
	}
	eventually(t, "httpCredit granted", func() bool {
		return credits.Load() >= int64(2*httpGrantStep)
	})
}

func TestOpenHttpAbortDuringRequestAndBody(t *testing.T) {
	t.Parallel()
	var cancelled atomic.Int32
	conn, _ := newMockHttpConnection(t, func(_ int, _ func()) mockHttpHandler {
		return func(op string, id uint32, body Json, _ []byte, send func(byte, uint32, Json, []byte)) {
			switch op {
			case "http":
				rawURL, _ := body["url"].(string)
				if rawURL == "http://example.local/streaming" {
					send(frameEvent, id, Json{"kind": "head", "status": 200, "headers": [][]string{}}, nil)
					send(frameEvent, id, Json{"kind": "body"}, []byte("partial"))
				}
			case "__cancel":
				cancelled.Add(1)
				send(frameError, id, Json{"code": "aborted", "message": "aborted"}, nil)
			}
		}
	})
	client, err := OpenHttp(context.Background(), conn)
	if err != nil {
		t.Fatalf("OpenHttp: %v", err)
	}
	t.Cleanup(client.Close)

	// Abort before head.
	ctx1, cancel1 := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel1)
	_, err = client.Fetch(ctx1, "http://example.local/silent", nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("abort before head err = %v, want context.Canceled", err)
	}

	// Abort during body streaming.
	ctx2, cancel2 := context.WithCancel(context.Background())
	resp, err := client.Fetch(ctx2, "http://example.local/streaming", nil)
	if err != nil {
		t.Fatalf("Fetch streaming: %v", err)
	}
	buf := make([]byte, 32)
	n, err := resp.Body.Read(buf)
	if err != nil || string(buf[:n]) != "partial" {
		t.Fatalf("first read = %q, %v", buf[:n], err)
	}
	cancel2()
	_, err = resp.Body.Read(buf)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("read after cancel err = %v, want context.Canceled", err)
	}
	_ = resp.Body.Close()

	// Abort while reading request body.
	pr, pw := io.Pipe()
	defer func() { _ = pw.Close(); _ = pr.Close() }()
	ctx3, cancel3 := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel3)
	_, err = client.Fetch(ctx3, "http://example.local/echo", &HttpFetchOptions{Method: "POST", Body: pr})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("abort reading request body err = %v, want context.Canceled", err)
	}
}

func TestConnectionFetchReopensAfterDeathAndNeverResends(t *testing.T) {
	t.Parallel()
	var silentCount atomic.Int32
	var killFirst atomic.Value

	conn, spawned := newMockHttpConnection(t, func(procIndex int, kill func()) mockHttpHandler {
		if procIndex == 1 {
			killFirst.Store(kill)
		}
		return func(op string, id uint32, body Json, _ []byte, send func(byte, uint32, Json, []byte)) {
			if op != "http" {
				return
			}
			rawURL, _ := body["url"].(string)
			if rawURL == "http://example.local/silent" {
				silentCount.Add(1)
				return
			}
			send(frameEvent, id, Json{"kind": "head", "status": 200, "headers": [][]string{}}, nil)
			send(frameEvent, id, Json{"kind": "body"}, []byte("ok"))
			send(frameResult, id, Json{}, nil)
		}
	})

	fetcher := NewConnectionFetch(conn)
	t.Cleanup(fetcher.Close)

	if spawned.Load() != 0 {
		t.Fatalf("spawned before first fetch = %d, want 0", spawned.Load())
	}

	resp, err := fetcher.Fetch(context.Background(), "http://example.local/ok", nil)
	if err != nil {
		t.Fatalf("first fetch: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(b) != "ok" || spawned.Load() != 1 {
		t.Fatalf("first fetch = %q spawned=%d", b, spawned.Load())
	}

	// Start a silent request, then kill the first http process.
	done := make(chan error, 1)
	go func() {
		_, err := fetcher.Fetch(context.Background(), "http://example.local/silent", nil)
		done <- err
	}()
	eventually(t, "silent request reached process", func() bool { return silentCount.Load() == 1 })
	killFirst.Load().(func())()
	if err := <-done; !IsConnectionLost(err) {
		t.Fatalf("killed fetch err = %v, want connection lost", err)
	}

	// Next request opens a second http process; the failed silent request was never resent.
	resp2, err := fetcher.Fetch(context.Background(), "http://example.local/ok", nil)
	if err != nil {
		t.Fatalf("second fetch after death: %v", err)
	}
	b2, _ := io.ReadAll(resp2.Body)
	_ = resp2.Body.Close()
	if string(b2) != "ok" || spawned.Load() != 2 || silentCount.Load() != 1 {
		t.Fatalf("after reopen: body=%q spawned=%d silent=%d", b2, spawned.Load(), silentCount.Load())
	}

	fetcher.Close()
	if _, err := fetcher.Fetch(context.Background(), "http://example.local/ok", nil); remoteCode(err) != "unknown" {
		t.Fatalf("fetch after Close err = %v, want unknown", err)
	}
}
