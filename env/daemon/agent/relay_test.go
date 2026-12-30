package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestRelayHostOwnerHTTP404AndForwardProxy(t *testing.T) {
	// Local target HTTP server behind the forward.
	localSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Seen-Host", r.Header.Get("X-Forwarded-Host"))
		_, _ = io.WriteString(w, "hello-from-local:"+r.URL.Path)
	}))
	defer localSrv.Close()
	_, portStr, _ := strings.Cut(strings.TrimPrefix(localSrv.URL, "http://"), ":")
	localPort, _ := strconv.Atoi(portStr)

	st := NewState(filepath.Join(t.TempDir(), "state"))
	origin := "https://abc.rdtun.example"
	fwds, err := OpenForwards(st.Path("forwards.json"), &origin)
	if err != nil {
		t.Fatalf("OpenForwards: %v", err)
	}
	res, ferr := fwds.Handle("forwardSet", map[string]any{"port": localPort, "public": true})
	if ferr != nil {
		t.Fatalf("forwardSet: %v", ferr)
	}
	fwdID := res["forward"].(map[string]any)["id"].(string)

	// Fake Radius relay server speaking pi-server.host.v5.
	upgrader := websocket.Upgrader{Subprotocols: []string{hostSubprotocol}}
	done := make(chan error, 1)
	relaySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			done <- err
			return
		}
		defer func() { _ = conn.Close() }()

		// 1. Owner HTTP request with no forward -> 404 "This machine runs pi-env without Pi."
		id1 := "0123abcd-4567-4890-abcd-ef0123456789"
		_ = conn.WriteJSON(map[string]any{
			"version":       2,
			"type":          "connection_open",
			"connection_id": id1,
			"kind":          "http",
			"principal":     map[string]any{"kind": "user", "id": "usr-1", "organization_id": "org-1"},
		})
		_, msg, err := conn.ReadMessage()
		if err != nil {
			done <- err
			return
		}
		var resp1 map[string]any
		_ = json.Unmarshal(msg, &resp1)
		if resp1["status"] != float64(404) {
			done <- err
			return
		}
		// Drain body + end frames.
		_, _, _ = conn.ReadMessage()
		_, _, _ = conn.ReadMessage()

		// 2. Anonymous HTTP request to the public forward -> 200 "hello-from-local:/ping"
		id2 := "1123abcd-4567-4890-abcd-ef0123456789"
		_ = conn.WriteJSON(map[string]any{
			"version":       2,
			"type":          "connection_open",
			"connection_id": id2,
			"kind":          "http",
			"forward":       fwdID,
			"public_origin": "https://pub--abc--" + fwdID + ".rdtun.example",
			"principal":     nil,
			"request": map[string]any{
				"method":  "GET",
				"path":    "/ping",
				"headers": [][2]string{},
			},
		})
		_, msg, err = conn.ReadMessage()
		if err != nil {
			done <- err
			return
		}
		var resp2 map[string]any
		_ = json.Unmarshal(msg, &resp2)
		if resp2["status"] != float64(200) {
			done <- err
			return
		}
		_, dataFrame, err := conn.ReadMessage()
		if err != nil {
			done <- err
			return
		}
		if string(dataFrame[DataHeaderBytes:]) != "hello-from-local:/ping" {
			done <- err
			return
		}
		_, _, _ = conn.ReadMessage() // FrameEnd
		done <- nil
	}))
	defer relaySrv.Close()

	creds := Credentials{AccessToken: "tok", RefreshToken: "ref", ExpiresAt: NowMS() + 3600_000}
	_ = st.WriteCredentials(&creds)
	cfg := &AgentConfig{
		Gateway:        relaySrv.URL,
		ServerID:       "srv-1",
		OrganizationID: "org-1",
		PrincipalID:    "usr-1",
		PublicOrigin:   &origin,
	}
	ra := &RelayAgent{
		State:    st,
		Config:   cfg,
		Tokens:   NewTokens(st, relaySrv.URL, creds, relaySrv.Client(), nil),
		Forwards: fwds,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	relayDone := make(chan struct{})
	go func() {
		defer close(relayDone)
		_ = ra.RunRelay(ctx)
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("relay test failed: %v", err)
		}
		cancel()
		<-relayDone
	case <-ctx.Done():
		t.Fatal("timed out waiting for relay test")
	}
}

func TestRelayBackoffOccupiedAndFailed(t *testing.T) {
	waits := func(ended ...relayEnded) []int64 {
		b := newRelayBackoff()
		out := make([]int64, len(ended))
		for i, e := range ended {
			out[i] = int64(b.after(e, 0.0) / time.Second)
		}
		return out
	}

	failed := relayEnded{kind: relayEndedFailed}
	if got := waits(failed, failed, failed, failed, failed, failed, failed); !slices.Equal(got, []int64{1, 2, 4, 8, 16, 30, 30}) {
		t.Fatalf("failed waits = %v", got)
	}

	occupied := relayEnded{kind: relayEndedRefused, status: http.StatusConflict}
	seq := make([]relayEnded, 11)
	for i := range seq {
		seq[i] = occupied
	}
	if got := waits(seq...); !slices.Equal(got, []int64{1, 2, 4, 8, 16, 32, 64, 128, 256, 300, 300}) {
		t.Fatalf("occupied waits = %v", got)
	}

	// The other agent left, and something else fails: back to that failure's limit.
	seq = append(seq, failed)
	got := waits(seq...)
	if got[len(got)-1] != 30 {
		t.Fatalf("after occupied then failed = %d, want 30", got[len(got)-1])
	}
}

func TestRelayBackoffRetryAfter(t *testing.T) {
	waits := func(ended ...relayEnded) []int64 {
		b := newRelayBackoff()
		out := make([]int64, len(ended))
		for i, e := range ended {
			out[i] = int64(b.after(e, 0.0) / time.Second)
		}
		return out
	}

	r429 := relayEnded{kind: relayEndedRefused, status: 429, retryAfter: 60 * time.Second}
	if got := waits(r429, r429, r429); !slices.Equal(got, []int64{60, 60, 60}) {
		t.Fatalf("429 waits = %v", got)
	}
	r503 := relayEnded{kind: relayEndedRefused, status: 503, retryAfter: 2 * time.Second}
	if got := waits(r503, r503, r503); !slices.Equal(got, []int64{2, 2, 4}) {
		t.Fatalf("503 waits = %v", got)
	}
	huge := relayEnded{kind: relayEndedRefused, status: 503, retryAfter: 24 * time.Hour}
	if got := waits(huge); !slices.Equal(got, []int64{3600}) {
		t.Fatalf("huge Retry-After waits = %v", got)
	}
	r409 := relayEnded{kind: relayEndedRefused, status: 409, retryAfter: 60 * time.Second}
	seq := make([]relayEnded, 10)
	for i := range seq {
		seq[i] = r409
	}
	if got := waits(seq...); !slices.Equal(got, []int64{60, 60, 60, 60, 60, 60, 64, 128, 256, 300}) {
		t.Fatalf("409 + Retry-After waits = %v", got)
	}
	if got := waits(relayEnded{kind: relayEndedRefused, status: 409, retryAfter: 600 * time.Second}); !slices.Equal(got, []int64{600}) {
		t.Fatalf("409 + 600s Retry-After = %v", got)
	}
}

func TestRelayBackoffStableResetAndSpread(t *testing.T) {
	b := newRelayBackoff()
	failed := relayEnded{kind: relayEndedFailed}
	got := []int64{
		int64(b.after(failed, 0) / time.Second),
		int64(b.after(failed, 0) / time.Second),
		int64(b.after(relayEnded{kind: relayEndedClosed, lasted: 59 * time.Second}, 0) / time.Second),
		int64(b.after(relayEnded{kind: relayEndedClosed, lasted: 60 * time.Second}, 0) / time.Second),
		int64(b.after(failed, 0) / time.Second),
	}
	if !slices.Equal(got, []int64{1, 2, 4, 1, 2}) {
		t.Fatalf("stable reset waits = %v, want [1 2 4 1 2]", got)
	}

	wait := func(r float64) time.Duration {
		bb := newRelayBackoff()
		return bb.after(relayEnded{kind: relayEndedRefused, status: 429, retryAfter: 60 * time.Second}, r)
	}
	if wait(0.0) != 60*time.Second || wait(1.0) != 75*time.Second || !(wait(0.5) > wait(0.4)) {
		t.Fatalf("spread waits unexpected: 0=%v 0.4=%v 0.5=%v 1=%v", wait(0), wait(0.4), wait(0.5), wait(1))
	}
}

func TestParseRetryAfter(t *testing.T) {
	if d, ok := parseRetryAfter(" 120 "); !ok || d != 120*time.Second {
		t.Fatalf("parseRetryAfter(120) = (%v, %v)", d, ok)
	}
	if d, ok := parseRetryAfter("18446744073709551616"); !ok || d <= retryAfterMax {
		t.Fatalf("parseRetryAfter(overflow) = (%v, %v)", d, ok)
	}
	for _, bad := range []string{"Wed, 21 Oct 2015 07:28:00 GMT", "-1", ""} {
		if d, ok := parseRetryAfter(bad); ok {
			t.Fatalf("parseRetryAfter(%q) = (%v, true), want false", bad, d)
		}
	}
}

func TestRelayHost409OccupiedStatusSaysAddMachine(t *testing.T) {
	relaySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, "server host already connected")
	}))
	defer relaySrv.Close()

	st := NewState(filepath.Join(t.TempDir(), "state"))
	creds := Credentials{AccessToken: "tok", RefreshToken: "ref", ExpiresAt: NowMS() + 3600_000}
	_ = st.WriteCredentials(&creds)

	gotOccupied := make(chan string, 1)
	ra := &RelayAgent{
		State:  st,
		Config: &AgentConfig{Gateway: relaySrv.URL, ServerID: "srv-copy"},
		Tokens: NewTokens(st, relaySrv.URL, creds, relaySrv.Client(), nil),
		StatusWriter: func(status map[string]any) {
			if errText, _ := status["error"].(string); strings.Contains(errText, "Add machine") {
				select {
				case gotOccupied <- errText:
				default:
				}
			}
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = ra.RunRelay(ctx)
	}()

	select {
	case msg := <-gotOccupied:
		if !strings.Contains(msg, "409: server host already connected") {
			t.Fatalf("occupied status error = %q, want 409 body included", msg)
		}
		cancel()
		<-done
	case <-ctx.Done():
		t.Fatal("timed out waiting for occupied status with Add machine guidance")
	}
}

// Upstream 4595411f: cancelling or ending a freshly connected socket shuts it down so the peer sees EOF immediately.
func TestNewConnectionCloseImmediatelyShutsDownPeer(t *testing.T) {
	var wg sync.WaitGroup
	errCh := make(chan error, 4)
	for range 4 {
		wg.Go(func() {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				errCh <- err
				return
			}
			defer func() { _ = ln.Close() }()
			addr := ln.Addr().String()
			for range 50 {
				conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
				if err != nil {
					errCh <- err
					return
				}
				if err := conn.Close(); err != nil {
					errCh <- err
					return
				}
				accepted, err := ln.Accept()
				if err != nil {
					errCh <- err
					return
				}
				_ = accepted.SetReadDeadline(time.Now().Add(5 * time.Second))
				var buf [1]byte
				n, readErr := accepted.Read(buf[:])
				_ = accepted.Close()
				if n != 0 || (readErr != nil && !errors.Is(readErr, io.EOF)) {
					errCh <- readErr
					return
				}
			}
		})
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatalf("concurrent dial+close failed: %v", err)
		}
	}
}
