// SPDX-License-Identifier: MIT

package sdk_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/sdk"
)

func testGreeterContract(t testing.TB) *contracts.Contract {
	t.Helper()
	c, err := contracts.Remote("roam.test.greeter", contracts.RemoteDeclaration{
		Version: 1,
		Params:  contracts.Params{contracts.Prop("plugin", contracts.Str())},
		HostAddress: func(params *delta.JsonObject) (contracts.Address, error) {
			name, _ := params.Value("plugin").(string)
			return sdk.GoPluginAddress(name), nil
		},
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("greeting", contracts.Str()),
		},
		Methods: []contracts.RemoteMethodEntry{
			contracts.Meth("greet", contracts.NewMethod(
				contracts.Obj(contracts.Prop("who", contracts.Str())),
				contracts.Obj(contracts.Prop("message", contracts.Str())),
			)),
		},
	})
	if err != nil {
		t.Fatalf("declare test greeter contract: %v", err)
	}
	return c
}

// TestHelperGoPluginProcess acts as a compiled Go Roam plugin child process
// when invoked with GO_SDK_TEST_HELPER=1.
func TestHelperGoPluginProcess(t *testing.T) {
	if os.Getenv("GO_SDK_TEST_HELPER") != "1" {
		return
	}
	if os.Getenv("GO_SDK_TEST_CRASH") == "1" {
		time.Sleep(25 * time.Millisecond)
		os.Exit(2)
	}

	greeter := testGreeterContract(t)
	facet := sdk.DefineFacet(func(h sdk.FacetHost, _ sdk.FacetSelf) error {
		return h.Serve(greeter, func(_ *delta.JsonObject, _ data.Principal, _ sdk.Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"greeting": sdk.Constant("hello from pure-go plugin"),
				},
				Methods: map[string]contracts.MethodFunction{
					"greet": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						who := "world"
						if obj, ok := args.(*delta.JsonObject); ok {
							if s, ok := obj.Value("who").(string); ok && s != "" {
								who = s
							}
						}
						res := delta.NewJsonObject(1)
						res.Set("message", fmt.Sprintf("hi, %s!", who))
						return res, nil
					},
				},
			}, nil
		}, sdk.ServeOptions{})
	})

	webFS := fstest.MapFS{
		"index.html": {Data: []byte("<html><body>Pure Go Plugin</body></html>")},
		"app.js":     {Data: []byte("console.log('pure-go');")},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := sdk.RunStdio(ctx, sdk.Plugin{
		Manifest: sdk.Manifest{
			Name:        "test-greeter",
			Version:     "1.0.0",
			Description: "Test helper Go plugin",
			WebFS:       webFS,
		},
		Facet: facet,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "RunStdio failed: %v\n", err)
		os.Exit(1)
	}
	os.Exit(0)
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestDialProcessAndProtocolV6RPC(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var stderrBuf syncBuffer
	remote, err := sdk.DialProcess(ctx, os.Args[0], []string{"-test.run=^TestHelperGoPluginProcess$"}, sdk.DialOptions{
		Env:       append(os.Environ(), "GO_SDK_TEST_HELPER=1"),
		Stderr:    &stderrBuf,
		Principal: sdk.GoPluginPrincipal("test-greeter"),
	})
	if err != nil {
		t.Fatalf("DialProcess: %v", err)
	}
	t.Cleanup(func() {
		_ = remote.Close()
	})

	serverKind, err := contracts.NewHostKind("roam-test-server")
	if err != nil {
		t.Fatalf("NewHostKind: %v", err)
	}
	serverAddr := serverKind.Address(nil)

	parent, err := host.CreateHost(host.HostOptions{
		Address:   &serverAddr,
		Principal: sdk.HostPrincipal(),
		OnError: func(e host.HostError) {
			t.Logf("parent host error: %s %v", e.Kind, e.Error)
		},
	})
	if err != nil {
		t.Fatalf("CreateHost: %v", err)
	}
	t.Cleanup(func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer closeCancel()
		_ = parent.Close(closeCtx)
	})

	_, err = parent.Route(sdk.GoPluginHostKind(), host.RouteOptions{
		Authorize: func(data.Principal, contracts.Address) (bool, error) { return true, nil },
		Resolve: func(addr contracts.Address, _ context.Context) (host.ResolvedLink, error) {
			name, _ := addr.Params.Value("name").(string)
			if name != "test-greeter" {
				return host.ResolvedLink{}, fmt.Errorf("unknown go plugin %q", name)
			}
			return remote.ResolvedLink(sdk.GoPluginPrincipal(name)), nil
		},
	}, ctx)
	if err != nil {
		t.Fatalf("Route: %v", err)
	}
	if _, err := parent.Load(nil, ctx); err != nil {
		t.Fatalf("Load: %v", err)
	}

	// 1. Typed remote contract Get + state read + method Call over protocol v6.
	greeter := testGreeterContract(t)
	params := delta.NewJsonObject(1)
	params.Set("plugin", "test-greeter")
	ref, err := parent.Get(ctx, greeter, params, host.GetOptions{})
	if err != nil {
		t.Fatalf("Get greeter: %v (stderr=%q)", err, stderrBuf.String())
	}
	defer ref.Release()

	greetingVal, err := ref.Member("greeting").Value()
	if err != nil {
		t.Fatalf("read greeting state: %v", err)
	}
	if greetingVal != "hello from pure-go plugin" {
		t.Fatalf("greeting = %v, want %q", greetingVal, "hello from pure-go plugin")
	}

	callArgs := delta.NewJsonObject(1)
	callArgs.Set("who", "PiG Roam")
	res, err := ref.Call("greet", callArgs, ctx)
	if err != nil {
		t.Fatalf("Call greet: %v", err)
	}
	resObj, ok := res.(*delta.JsonObject)
	if !ok {
		t.Fatalf("greet result = %T, want *delta.JsonObject", res)
	}
	if got := resObj.Value("message"); got != "hi, PiG Roam!" {
		t.Fatalf("greet message = %v, want %q", got, "hi, PiG Roam!")
	}

	// 2. Embedded WebFS asset serving over protocol v6 via RemoteAssetsHandler.
	assetHandler := sdk.RemoteAssetsHandler(parent, "test-greeter")

	rec := httptest.NewRecorder()
	assetHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / = %d, want 200 (body=%q)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Pure Go Plugin") {
		t.Fatalf("GET / body = %q, want Pure Go Plugin", rec.Body.String())
	}

	recJS := httptest.NewRecorder()
	assetHandler.ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "/app.js", nil))
	if recJS.Code != http.StatusOK || !strings.Contains(recJS.Body.String(), "pure-go") {
		t.Fatalf("GET /app.js = %d %q", recJS.Code, recJS.Body.String())
	}

	// 3. Graceful shutdown on Close().
	if err := remote.Close(); err != nil {
		t.Fatalf("remote.Close(): %v (stderr=%q)", err, stderrBuf.String())
	}
	select {
	case <-remote.Exited():
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for child process exit")
	}
	if exitErr := remote.ExitErr(); exitErr != nil {
		t.Fatalf("expected clean exit on Close, got ExitErr=%v (stderr=%q)", exitErr, stderrBuf.String())
	}
}

func TestDialProcessCrashDetection(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	remote, err := sdk.DialProcess(ctx, os.Args[0], []string{"-test.run=^TestHelperGoPluginProcess$"}, sdk.DialOptions{
		Env: append(os.Environ(), "GO_SDK_TEST_HELPER=1", "GO_SDK_TEST_CRASH=1"),
	})
	if err != nil {
		t.Fatalf("DialProcess: %v", err)
	}
	t.Cleanup(func() {
		_ = remote.Close()
	})

	linkClosed := make(chan struct{})
	remote.Link().OnClose(func() {
		select {
		case <-linkClosed:
		default:
			close(linkClosed)
		}
	})

	select {
	case <-remote.Exited():
	case <-time.After(5 * time.Second):
		t.Fatal("expected crashed child to close Exited()")
	}
	if remote.ExitErr() == nil {
		t.Fatal("expected non-nil ExitErr for crashed child")
	}

	select {
	case <-linkClosed:
	case <-time.After(2 * time.Second):
		t.Fatal("expected Link().OnClose to fire after child crash")
	}
}

func TestStaticAssetsHandler(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{
		"index.html":     {Data: []byte("<h1>Root</h1>")},
		"assets/app.js":  {Data: []byte("export const ok = true;")},
		"sub/index.html": {Data: []byte("<h1>Sub</h1>")},
		"nodir/file.txt": {Data: []byte("hello")},
	}
	h := sdk.StaticAssetsHandler(fsys)

	cases := []struct {
		name       string
		method     string
		path       string
		wantStatus int
		wantBody   string
	}{
		{"root", http.MethodGet, "/", http.StatusOK, "<h1>Root</h1>"},
		{"head root", http.MethodHead, "/", http.StatusOK, ""},
		{"asset", http.MethodGet, "/assets/app.js", http.StatusOK, "export const ok = true;"},
		{"subdir index", http.MethodGet, "/sub/", http.StatusOK, "<h1>Sub</h1>"},
		{"subdir no index", http.MethodGet, "/nodir/", http.StatusNotFound, ""},
		{"missing", http.MethodGet, "/does-not-exist.js", http.StatusNotFound, ""},
		{"traversal dotdot", http.MethodGet, "/../etc/passwd", http.StatusBadRequest, ""},
		{"traversal nested", http.MethodGet, "/assets/../../secret", http.StatusBadRequest, ""},
		{"traversal backslash", http.MethodGet, `/assets\app.js`, http.StatusBadRequest, ""},
		{"method not allowed", http.MethodPost, "/", http.StatusMethodNotAllowed, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, "http://example.local"+tc.path, nil)
			h.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("%s %s = %d, want %d (body=%q)", tc.method, tc.path, rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantBody != "" && !strings.Contains(rec.Body.String(), tc.wantBody) {
				t.Fatalf("body = %q, want substring %q", rec.Body.String(), tc.wantBody)
			}
		})
	}

	t.Run("nil fs", func(t *testing.T) {
		rec := httptest.NewRecorder()
		sdk.StaticAssetsHandler(nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("nil fs status = %d, want 404", rec.Code)
		}
	})
}
