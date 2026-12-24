// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// sayer listens on a loopback port and answers every connection with name and what it was told, once the caller has said
// all of it.
func sayer(t *testing.T, name string) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				said, _ := io.ReadAll(conn)
				fmt.Fprintf(conn, "%s:%s", name, said)
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func dialPort(port int) (*net.TCPConn, error) {
	conn, err := net.DialTimeout("tcp", forwardAddress("127.0.0.1", port), time.Second)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	return conn.(*net.TCPConn), nil
}

func ask(t *testing.T, port int, words string) string {
	t.Helper()
	conn, err := dialPort(port)
	if err != nil {
		return "closed"
	}
	defer conn.Close()
	fmt.Fprint(conn, words)
	_ = conn.CloseWrite()
	answer, _ := io.ReadAll(conn)
	return string(answer)
}

func forward(t *testing.T, srv *Server, method, path string, body map[string]any) (int, string, PortForwardView) {
	t.Helper()
	raw, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newSameOriginLoopbackRequest(method, "/api/ports/forwards"+path, strings.NewReader(string(raw))))
	var out struct {
		Forward PortForwardView `json:"forward"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, rec.Body.String(), out.Forward
}

func TestAForwardCarriesItsPortToTheTarget(t *testing.T) {
	srv, _, _ := newSSHAndPortsTestServer(t)
	t.Cleanup(func() { srv.tunnels.closeAll() })
	one, two, local, moved := sayer(t, "one"), sayer(t, "two"), freePort(t), freePort(t)

	code, body, made := forward(t, srv, http.MethodPost, "", map[string]any{"localPort": local, "targetPort": one, "probe": true})
	if code != http.StatusCreated || !made.Healthy {
		t.Fatalf("%d %s", code, body)
	}
	long := strings.Repeat("words ", 200_000)
	if got := ask(t, local, long); got != "one:"+long {
		t.Fatalf("%d bytes came back, want %d", len(got), len(long)+4)
	}

	// Another target at the same address: a call that is under way goes on.
	busy, err := dialPort(local)
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	fmt.Fprint(busy, "first")
	for held := 0; held < 2; time.Sleep(5 * time.Millisecond) {
		tunnel := srv.tunnels.open[made.ID]
		tunnel.mu.Lock()
		held = len(tunnel.conns)
		tunnel.mu.Unlock()
	}
	if code, body, _ := forward(t, srv, http.MethodPost, "", map[string]any{"id": made.ID, "localPort": local, "targetPort": two}); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if got := ask(t, local, "x"); got != "two:x" {
		t.Fatalf("after the change: %q", got)
	}
	_ = busy.CloseWrite()
	if got, _ := io.ReadAll(busy); string(got) != "one:first" {
		t.Fatalf("the call under way: %q", got)
	}

	// A taken port changes nothing; a free one takes over from the old.
	if code, body, _ := forward(t, srv, http.MethodPost, "", map[string]any{"id": made.ID, "localPort": one, "targetPort": two}); code != http.StatusConflict {
		t.Fatalf("a taken port: %d %s", code, body)
	}
	if got := ask(t, local, "x"); got != "two:x" {
		t.Fatalf("after a taken port: %q", got)
	}
	if code, body, _ := forward(t, srv, http.MethodPost, "", map[string]any{"id": made.ID, "localPort": moved, "targetPort": one}); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if was, now := ask(t, local, "x"), ask(t, moved, "x"); was != "closed" || now != "one:x" {
		t.Fatalf("the old port says %q, the new one %q", was, now)
	}

	if code, body, _ := forward(t, srv, http.MethodDelete, "/"+made.ID, nil); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if got := ask(t, moved, "x"); got != "closed" {
		t.Fatalf("a deleted forward says %q", got)
	}
}

func TestAForwardThatCannotBeSavedChangesNothing(t *testing.T) {
	srv, _, _ := newSSHAndPortsTestServer(t)
	t.Cleanup(func() { srv.tunnels.closeAll() })
	one, two, local, other := sayer(t, "one"), sayer(t, "two"), freePort(t), freePort(t)
	_, _, made := forward(t, srv, http.MethodPost, "", map[string]any{"localPort": local, "targetPort": one})
	for _, next := range []PortForwardRecord{
		{ID: made.ID, LocalHost: "127.0.0.1", LocalPort: local, TargetPort: two},
		{ID: made.ID, LocalHost: "127.0.0.1", LocalPort: other, TargetPort: two},
		{ID: made.ID, LocalHost: "127.0.0.1", LocalPort: local, TargetPort: local},
	} {
		_, undo, err := srv.tunnels.set(next)
		if err != nil {
			t.Fatal(err)
		}
		undo()
		if was, now := ask(t, local, "x"), ask(t, other, "x"); was != "one:x" || now != "closed" {
			t.Fatalf("after %+v: the port says %q, the other %q", next, was, now)
		}
	}
}

func TestForwardsNeverLeadIntoEachOther(t *testing.T) {
	srv, _, _ := newSSHAndPortsTestServer(t)
	t.Cleanup(func() { srv.tunnels.closeAll() })
	a, b, c := freePort(t), freePort(t), sayer(t, "c")
	srv.tunnels.own = forwardAddress("127.0.0.1", 18824)
	if code, body, _ := forward(t, srv, http.MethodPost, "", map[string]any{"localPort": a, "targetPort": 18824}); code != http.StatusBadRequest {
		t.Fatalf("into PiG Roam: %d %s", code, body)
	}
	if code, body, _ := forward(t, srv, http.MethodPost, "", map[string]any{"localPort": a, "targetPort": b}); code != http.StatusCreated {
		t.Fatalf("%d %s", code, body)
	}
	for _, ports := range [][2]int{{b, a}, {b, c}, {freePort(t), a}} {
		if code, body, _ := forward(t, srv, http.MethodPost, "", map[string]any{"localPort": ports[0], "targetPort": ports[1]}); code != http.StatusBadRequest {
			t.Fatalf("%v: %d %s", ports, code, body)
		}
	}
}

// Saved forwards open with the server and close with it. One whose port is taken says so and does not stop the others.
func TestSavedForwardsOpenWithTheServer(t *testing.T) {
	srv, _, _ := newSSHAndPortsTestServer(t)
	target, taken, local := sayer(t, "one"), sayer(t, "other"), freePort(t)
	dir, err := srv.skinDataDir()
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(portForwardsFile{Version: 1, Forwards: []PortForwardRecord{
		{ID: "taken", LocalHost: "127.0.0.1", LocalPort: taken, TargetPort: target},
		{ID: "good", LocalHost: "127.0.0.1", LocalPort: local, TargetPort: target},
	}})
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "port-forwards.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	for end := time.Now().Add(10 * time.Second); ask(t, local, "x") != "one:x"; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the saved forward did not open")
		}
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newSameOriginLoopbackRequest(http.MethodGet, "/api/ports/forwards?probe=1", nil))
	var list struct {
		Forwards []PortForwardView `json:"forwards"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Forwards) != 2 {
		t.Fatalf("%v %s", err, rec.Body)
	}
	if bad, good := list.Forwards[0], list.Forwards[1]; bad.Healthy || bad.ProbeError == "" || !good.Healthy {
		t.Fatalf("%s", rec.Body)
	}

	open, err := dialPort(local)
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-served; err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(open); err != nil && os.IsTimeout(err) {
		t.Fatal("a connection outlived the server")
	}
	if got := ask(t, local, "x"); got != "closed" {
		t.Fatalf("after the server: %q", got)
	}
}
