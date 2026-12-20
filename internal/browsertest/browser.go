// Package browsertest is a real browser for the tests of the web surface (Pi's test/node/web/browser.ts): headless Chromium
// driven over the DevTools protocol on one page. The binary is `CHROMIUM_BIN`, else `chromium-docker` on the PATH (a wrapper
// running the Playwright image's Chromium); a test that needs one is skipped without either (Binary).
package browsertest

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Pi-in-Go/PiG/internal/tlsdistrust"
)

// Binary is the Chromium binary, or "" when there is none: `CHROMIUM_BIN`, else `chromium-docker` on the PATH, whichever answers
// `--version`.
func Binary(ctx context.Context) string {
	for _, candidate := range []string{os.Getenv("CHROMIUM_BIN"), "chromium-docker"} {
		if candidate == "" {
			continue
		}
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		//nolint:gosec // G204: the binary is the test runner's own choice (CHROMIUM_BIN), as Pi's driver runs it
		err := exec.CommandContext(ctx, candidate, "--version").Run()
		cancel()
		if err == nil {
			return candidate
		}
	}
	return ""
}

// pollEvery is how often a condition of the page is looked at.
const pollEvery = 50 * time.Millisecond

// Poll calls check until it is true (timeout at most); an error from it counts as "not yet".
func Poll(ctx context.Context, timeout time.Duration, what string, check func(context.Context) (bool, error)) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tick := time.NewTicker(pollEvery)
	defer tick.Stop()
	for {
		if ok, err := check(ctx); err == nil && ok {
			return nil
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			return fmt.Errorf("timed out waiting for %s", what)
		}
	}
}

// answer is a DevTools call's reply.
type answer struct {
	result json.RawMessage
	err    error
}

// Browser is one headless Chromium with one page.
type Browser struct {
	t                testing.TB
	command          *exec.Cmd
	exited           chan struct{}
	profile          string
	socket           *websocket.Conn
	shared           *Shared
	browserContextID string
	targetID         string

	mu        sync.Mutex
	writeMu   sync.Mutex
	id        int
	pending   map[int]chan answer
	loaded    map[string]bool
	listeners map[string]func(params json.RawMessage)
	console   []string
	closed    bool
	done      chan struct{}
	// stderr is the end of what Chromium wrote to its standard error, logged when the test failed.
	stderr *tail
	// base is the context of the driver's own calls: the test's, kept alive past its end for the cleanup that closes Chromium.
	base context.Context
}

// tail keeps the last 8 KiB written to it.
type tail struct {
	mu   sync.Mutex
	data []byte
}

func (w *tail) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.data = append(w.data, p...)
	if len(w.data) > 8192 {
		w.data = w.data[len(w.data)-8192:]
	}
	return len(p), nil
}

func (w *tail) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return string(w.data)
}

// Start starts Chromium (the test is skipped when there is none) and attaches to its page; it is closed when the test ends.
func Start(t testing.TB) *Browser {
	t.Helper()
	binary := Binary(t.Context())
	if binary == "" {
		// CI sets CHORD_REQUIRE_CHROMIUM: a missing browser fails the tests there rather than skipping them (Pi's web tests run).
		if os.Getenv("CHORD_REQUIRE_CHROMIUM") != "" {
			t.Fatal("no Chromium, and CHORD_REQUIRE_CHROMIUM is set: set CHROMIUM_BIN (or put chromium-docker on the PATH)")
		}
		t.Skip("no Chromium: set CHROMIUM_BIN (or put chromium-docker on the PATH)")
	}
	profile, err := os.MkdirTemp("", "chord-browser-")
	if err != nil {
		t.Fatal(err)
	}
	args := []string{
		"--headless=new", "--no-sandbox", "--no-zygote", "--disable-gpu", "--disable-dev-shm-usage",
		"--remote-debugging-address=127.0.0.1", "--remote-debugging-port=0", "--user-data-dir=" + profile, "about:blank",
	}
	command := exec.Command(binary, args...) //nolint:gosec // G204: the binary is the test runner's own choice (CHROMIUM_BIN)
	stderr := &tail{}
	command.Stderr = stderr
	if err := command.Start(); err != nil {
		_ = os.RemoveAll(profile)
		t.Fatal(err)
	}
	b := &Browser{
		stderr: stderr, t: t, base: context.WithoutCancel(t.Context()), command: command, exited: make(chan struct{}), profile: profile, pending: map[int]chan answer{},
		loaded: map[string]bool{}, listeners: map[string]func(json.RawMessage){}, done: make(chan struct{}),
	}
	go func() {
		_ = command.Wait()
		close(b.exited)
	}()
	t.Cleanup(b.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	portFile := filepath.Join(profile, "DevToolsActivePort")
	var port string
	err = Poll(ctx, 60*time.Second, "Chromium's port", func(context.Context) (bool, error) {
		text, err := os.ReadFile(portFile)
		if err != nil || !strings.Contains(string(text), "\n") {
			return false, err
		}
		port = strings.SplitN(string(text), "\n", 2)[0]
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	var targets []struct {
		Type                 string `json:"type"`
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.Unmarshal(body, &targets); err != nil || len(targets) == 0 {
		t.Fatalf("Chromium's targets: %s (%v)", body, err)
	}
	target := targets[0]
	for _, each := range targets {
		if each.Type == "page" {
			target = each
			break
		}
	}
	socket, _, err := webSocketDialer.DialContext(ctx, target.WebSocketDebuggerURL, nil) //nolint:bodyclose // gorilla/websocket hands back a handshake response whose body is already read and closed
	if err != nil {
		t.Fatal(err)
	}
	socket.SetReadLimit(64 << 20)
	b.socket = socket
	//portlint:allow golifetime read ends when the socket closes (Close closes it and waits on done)
	go b.read()
	for _, method := range []string{"Page.enable", "Runtime.enable"} {
		if _, err := b.Call(ctx, method, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Call(ctx, "Page.setLifecycleEventsEnabled", map[string]any{"enabled": true}); err != nil {
		t.Fatal(err)
	}
	return b
}

// read dispatches the socket's messages until it closes.
func (b *Browser) read() {
	defer close(b.done)
	for {
		_, raw, err := b.socket.ReadMessage()
		if err != nil {
			b.mu.Lock()
			for id, waiting := range b.pending {
				waiting <- answer{err: errors.New("the browser's socket closed")}
				delete(b.pending, id)
			}
			b.mu.Unlock()
			return
		}
		var message struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(raw, &message) != nil {
			continue
		}
		b.mu.Lock()
		if message.Method != "" {
			b.event(message.Method, message.Params)
			listener := b.listeners[message.Method]
			b.mu.Unlock()
			if listener != nil {
				listener(message.Params)
			}
			continue
		}
		waiting := b.pending[message.ID]
		delete(b.pending, message.ID)
		b.mu.Unlock()
		if waiting == nil {
			continue
		}
		if message.Error != nil {
			waiting <- answer{err: errors.New(message.Error.Message)}
		} else {
			waiting <- answer{result: message.Result}
		}
	}
}

// event records what the driver itself needs of an event (b.mu held): documents loaded and the console.
func (b *Browser) event(method string, params json.RawMessage) {
	switch method {
	case "Page.lifecycleEvent":
		var event struct{ Name, LoaderID string }
		var raw struct {
			Name     string `json:"name"`
			LoaderID string `json:"loaderId"`
		}
		_ = json.Unmarshal(params, &raw)
		event.Name, event.LoaderID = raw.Name, raw.LoaderID
		if event.Name == "DOMContentLoaded" {
			b.loaded[event.LoaderID] = true
		}
	case "Runtime.consoleAPICalled":
		var event struct {
			Args []struct {
				Value any `json:"value"`
			} `json:"args"`
		}
		_ = json.Unmarshal(params, &event)
		parts := make([]string, len(event.Args))
		for i, arg := range event.Args {
			parts[i] = fmt.Sprint(arg.Value)
		}
		b.console = append(b.console, strings.Join(parts, " "))
	case "Runtime.exceptionThrown":
		var event struct {
			ExceptionDetails struct {
				Exception struct {
					Description string `json:"description"`
				} `json:"exception"`
			} `json:"exceptionDetails"`
		}
		_ = json.Unmarshal(params, &event)
		description := event.ExceptionDetails.Exception.Description
		if description == "" {
			description = "unknown"
		}
		b.console = append(b.console, "exception: "+description)
	}
}

// Console is the page's console messages so far (an uncaught exception as `exception: <description>`).
func (b *Browser) Console() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.console...)
}

// On calls listener with the params of each DevTools event method (one listener per method; nil removes it). It runs on the
// driver's reading goroutine: it must not call the browser.
func (b *Browser) On(method string, listener func(params json.RawMessage)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if listener == nil {
		delete(b.listeners, method)
	} else {
		b.listeners[method] = listener
	}
}

// Call is one DevTools call.
func (b *Browser) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if params == nil {
		params = map[string]any{}
	}
	waiting := make(chan answer, 1)
	b.mu.Lock()
	b.id++
	id := b.id
	b.pending[id] = waiting
	b.mu.Unlock()
	//portlint:allow mapkeyorder a DevTools message is a JSON object whose keys the browser reads by name, in any order
	message, err := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	if err != nil {
		return nil, err
	}
	b.writeMu.Lock()
	err = b.socket.WriteMessage(websocket.TextMessage, message)
	b.writeMu.Unlock()
	if err != nil {
		return nil, err
	}
	select {
	case got := <-waiting:
		return got.result, got.err
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
}

// Evaluate is the value of expression in the page (awaited), as its JSON (empty for undefined); callers decode it into their own type.
func (b *Browser) Evaluate(ctx context.Context, expression string) (json.RawMessage, error) {
	raw, err := b.Call(ctx, "Runtime.evaluate", map[string]any{"expression": expression, "returnByValue": true, "awaitPromise": true})
	if err != nil {
		return nil, err
	}
	var got struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails json.RawMessage `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		return nil, err
	}
	if len(got.ExceptionDetails) > 0 {
		return nil, fmt.Errorf("evaluating %s: %s", expression, got.ExceptionDetails)
	}
	return got.Result.Value, nil
}

// String is expression's value as a string; the test fails when it is not one.
func (b *Browser) String(expression string) string {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(b.base, 30*time.Second)
	defer cancel()
	raw, err := b.Evaluate(ctx, expression)
	if err != nil {
		b.t.Fatal(err)
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		b.t.Fatalf("%s is not a string: %s (%v)", expression, raw, err)
	}
	return value
}

// Run evaluates expression for its effect; the test fails when it throws.
func (b *Browser) Run(expression string) {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(b.base, 30*time.Second)
	defer cancel()
	if _, err := b.Evaluate(ctx, expression); err != nil {
		b.t.Fatal(err)
	}
}

// Wait waits until expression is truthy in the page (30 s at most, or timeout); the test fails otherwise, with the page's console.
func (b *Browser) Wait(expression string, timeout ...time.Duration) {
	b.t.Helper()
	limit := 30 * time.Second
	if len(timeout) > 0 {
		limit = timeout[0]
	}
	err := Poll(b.base, limit, expression, func(ctx context.Context) (bool, error) {
		raw, err := b.Evaluate(ctx, "Boolean("+expression+")")
		if err != nil {
			return false, err
		}
		var ok bool
		return ok, json.Unmarshal(raw, &ok)
	})
	if err != nil {
		b.t.Fatalf("%v (console: %q)", err, b.Console())
	}
}

// Open navigates to url and waits for its document.
func (b *Browser) Open(url string) {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(b.base, 60*time.Second)
	defer cancel()
	raw, err := b.Call(ctx, "Page.navigate", map[string]any{"url": url})
	if err != nil {
		b.t.Fatal(err)
	}
	var result struct {
		LoaderID  string `json:"loaderId"`
		ErrorText string `json:"errorText"`
	}
	_ = json.Unmarshal(raw, &result)
	if result.ErrorText != "" {
		b.t.Fatalf("opening %s: %s", url, result.ErrorText)
	}
	if result.LoaderID == "" {
		return
	}
	err = Poll(ctx, 60*time.Second, "the document", func(context.Context) (bool, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.loaded[result.LoaderID], nil
	})
	if err != nil {
		b.t.Fatalf("%v (console: %q)", err, b.Console())
	}
}

// Type types text into the focused element.
func (b *Browser) Type(text string) {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(b.base, 30*time.Second)
	defer cancel()
	if _, err := b.Call(ctx, "Input.insertText", map[string]any{"text": text}); err != nil {
		b.t.Fatal(err)
	}
}

// Close closes Chromium and removes its profile; it is also what the test's cleanup runs.
func (b *Browser) Close() {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	b.mu.Unlock()
	if b.shared != nil {
		if b.socket != nil {
			_ = b.socket.Close()
			<-b.done
		}
		b.shared.disposeContext(b.targetID, b.browserContextID)
		if b.t.Failed() {
			b.t.Logf("Chromium's standard error: %s", b.stderr)
		}
		return
	}
	if b.socket == nil {
		// Start failed before the connection was made: nothing to ask, and no reader to wait for.
		_ = b.command.Process.Kill()
		<-b.exited
		_ = os.RemoveAll(b.profile)
		return
	}
	ctx, cancel := context.WithTimeout(b.base, 10*time.Second)
	_, _ = b.Call(ctx, "Browser.close", nil)
	cancel()
	_ = b.socket.Close()
	<-b.done
	select {
	case <-b.exited:
	case <-time.After(10 * time.Second):
		_ = b.command.Process.Kill()
		<-b.exited
	}
	if b.t.Failed() {
		b.t.Logf("Chromium's standard error: %s", b.stderr)
	}
	_ = os.RemoveAll(b.profile)
}

// Emulate sets the media feature (`prefers-color-scheme`) to value for the page.
func (b *Browser) Emulate(feature, value string) {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(b.base, 30*time.Second)
	defer cancel()
	features := []map[string]string{{"name": feature, "value": value}}
	if _, err := b.Call(ctx, "Emulation.setEmulatedMedia", map[string]any{"features": features}); err != nil {
		b.t.Fatal(err)
	}
}

// webSocketDialer is gorilla/websocket's DefaultDialer with the TLS peer's chain checked like every other (pig additive (D191)).
var webSocketDialer = websocket.Dialer{Proxy: http.ProxyFromEnvironment, HandshakeTimeout: 45 * time.Second, TLSClientConfig: tlsdistrust.Harden(&tls.Config{MinVersion: tls.VersionTLS12})}

// Shared holds one headless Chromium process shared across tests in a package
// (typically initialized lazily via NewPage and torn down in TestMain).
// Each test gets an isolated incognito BrowserContext and its own page target.
type Shared struct {
	once    sync.Once
	mu      sync.Mutex
	command *exec.Cmd
	exited  chan struct{}
	profile string
	port    string
	control *Browser
	stderr  *tail
	noBin   bool
	err     error
	closed  bool
}

func (s *Shared) ensureStarted(ctx context.Context) error {
	s.once.Do(func() {
		binary := Binary(ctx)
		if binary == "" {
			s.noBin = true
			return
		}
		profile, err := os.MkdirTemp("", "chord-browser-shared-")
		if err != nil {
			s.err = err
			return
		}
		args := []string{
			"--headless=new", "--no-sandbox", "--no-zygote", "--disable-gpu", "--disable-dev-shm-usage",
			"--remote-debugging-address=127.0.0.1", "--remote-debugging-port=0", "--user-data-dir=" + profile, "about:blank",
		}
		command := exec.Command(binary, args...) //nolint:gosec // G204: the binary is the test runner's own choice (CHROMIUM_BIN)
		stderr := &tail{}
		command.Stderr = stderr
		if err := command.Start(); err != nil {
			_ = os.RemoveAll(profile)
			s.err = err
			return
		}
		s.command = command
		s.exited = make(chan struct{})
		s.profile = profile
		s.stderr = stderr
		go func() {
			_ = command.Wait()
			close(s.exited)
		}()

		//portlint:allow ctxbackground shared Chromium process outlives the first caller's test context until Shared.Close
		startCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		portFile := filepath.Join(profile, "DevToolsActivePort")
		var port, wsPath string
		err = Poll(startCtx, 60*time.Second, "Chromium's port", func(context.Context) (bool, error) {
			text, err := os.ReadFile(portFile)
			if err != nil || !strings.Contains(string(text), "\n") {
				return false, err
			}
			parts := strings.SplitN(strings.TrimSpace(string(text)), "\n", 2)
			port = strings.TrimSpace(parts[0])
			if len(parts) > 1 {
				wsPath = strings.TrimSpace(parts[1])
			}
			return port != "", nil
		})
		if err != nil {
			s.err = err
			return
		}
		s.port = port
		browserWS := "ws://127.0.0.1:" + port + wsPath
		if wsPath == "" {
			req, err := http.NewRequestWithContext(startCtx, http.MethodGet, "http://127.0.0.1:"+port+"/json/version", nil)
			if err != nil {
				s.err = err
				return
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				s.err = err
				return
			}
			body, err := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if err != nil {
				s.err = err
				return
			}
			var ver struct {
				WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
			}
			if err := json.Unmarshal(body, &ver); err != nil || ver.WebSocketDebuggerURL == "" {
				s.err = fmt.Errorf("Chromium /json/version: %s (%w)", body, err)
				return
			}
			browserWS = ver.WebSocketDebuggerURL
		}
		sock, _, err := webSocketDialer.DialContext(startCtx, browserWS, nil) //nolint:bodyclose // gorilla/websocket hands back a handshake response whose body is already read and closed
		if err != nil {
			s.err = err
			return
		}
		sock.SetReadLimit(64 << 20)
		ctrl := &Browser{
			//portlint:allow ctxbackground shared control connection outlives individual test contexts until Shared.Close
			base: context.Background(), socket: sock, pending: map[int]chan answer{},
			loaded: map[string]bool{}, listeners: map[string]func(json.RawMessage){}, done: make(chan struct{}),
			stderr: stderr,
		}
		//portlint:allow golifetime read ends when the control socket closes in Shared.Close
		go ctrl.read()
		s.control = ctrl
	})
	return s.err
}

// NewPage creates an isolated incognito BrowserContext and page target on the
// shared Chromium instance. The context and target are disposed on t.Cleanup.
func (s *Shared) NewPage(t testing.TB) *Browser {
	t.Helper()
	if err := s.ensureStarted(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s.noBin {
		if os.Getenv("CHORD_REQUIRE_CHROMIUM") != "" {
			t.Fatal("no Chromium, and CHORD_REQUIRE_CHROMIUM is set: set CHROMIUM_BIN (or put chromium-docker on the PATH)")
		}
		t.Skip("no Chromium: set CHROMIUM_BIN (or put chromium-docker on the PATH)")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()

	rawCtx, err := s.control.Call(ctx, "Target.createBrowserContext", map[string]any{"disposeOnDetach": false})
	if err != nil {
		t.Fatal(err)
	}
	var ctxRes struct {
		BrowserContextID string `json:"browserContextId"`
	}
	if err := json.Unmarshal(rawCtx, &ctxRes); err != nil || ctxRes.BrowserContextID == "" {
		t.Fatalf("Target.createBrowserContext: %s (%v)", rawCtx, err)
	}

	rawTarget, err := s.control.Call(ctx, "Target.createTarget", map[string]any{
		"url":              "about:blank",
		"browserContextId": ctxRes.BrowserContextID,
	})
	if err != nil {
		s.disposeContext("", ctxRes.BrowserContextID)
		t.Fatal(err)
	}
	var targetRes struct {
		TargetID string `json:"targetId"`
	}
	if err := json.Unmarshal(rawTarget, &targetRes); err != nil || targetRes.TargetID == "" {
		s.disposeContext("", ctxRes.BrowserContextID)
		t.Fatalf("Target.createTarget: %s (%v)", rawTarget, err)
	}

	pageWS := "ws://127.0.0.1:" + s.port + "/devtools/page/" + targetRes.TargetID
	socket, _, err := webSocketDialer.DialContext(ctx, pageWS, nil) //nolint:bodyclose // gorilla/websocket hands back a handshake response whose body is already read and closed
	if err != nil {
		s.disposeContext(targetRes.TargetID, ctxRes.BrowserContextID)
		t.Fatal(err)
	}
	socket.SetReadLimit(64 << 20)

	b := &Browser{
		stderr:           s.stderr,
		t:                t,
		base:             context.WithoutCancel(t.Context()),
		socket:           socket,
		shared:           s,
		browserContextID: ctxRes.BrowserContextID,
		targetID:         targetRes.TargetID,
		pending:          map[int]chan answer{},
		loaded:           map[string]bool{},
		listeners:        map[string]func(json.RawMessage){},
		done:             make(chan struct{}),
	}
	t.Cleanup(b.Close)
	//portlint:allow golifetime read ends when the page socket closes in b.Close
	go b.read()
	for _, method := range []string{"Page.enable", "Runtime.enable"} {
		if _, err := b.Call(ctx, method, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Call(ctx, "Page.setLifecycleEventsEnabled", map[string]any{"enabled": true}); err != nil {
		t.Fatal(err)
	}
	return b
}

func (s *Shared) disposeContext(targetID, browserContextID string) {
	s.mu.Lock()
	closed := s.closed
	ctrl := s.control
	s.mu.Unlock()
	if closed || ctrl == nil {
		return
	}
	//portlint:allow ctxbackground cleanup runs in t.Cleanup after the test context may be canceled
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if targetID != "" {
		_, _ = ctrl.Call(ctx, "Target.closeTarget", map[string]any{"targetId": targetID})
	}
	if browserContextID != "" {
		_, _ = ctrl.Call(ctx, "Target.disposeBrowserContext", map[string]any{"browserContextId": browserContextID})
	}
}

// Close shuts down the shared Chromium process and removes its profile directory.
func (s *Shared) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	ctrl := s.control
	cmd := s.command
	exited := s.exited
	profile := s.profile
	s.mu.Unlock()
	if ctrl != nil {
		//portlint:allow ctxbackground TestMain teardown has no request context
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_, _ = ctrl.Call(ctx, "Browser.close", nil)
		cancel()
		_ = ctrl.socket.Close()
		<-ctrl.done
	}
	if cmd != nil && exited != nil {
		select {
		case <-exited:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			<-exited
		}
	}
	if profile != "" {
		_ = os.RemoveAll(profile)
	}
}
