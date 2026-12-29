package roamcore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/link"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

type fakeRunnerSource struct {
	mu      sync.Mutex
	runner  WorkerRunner
	wraps   []WorkerRunnerWrap
	wrapVer uint64
	subs    map[uint64]func()
	nextID  uint64
}

func newFakeRunnerSource() *fakeRunnerSource {
	return &fakeRunnerSource{subs: make(map[uint64]func())}
}

func (s *fakeRunnerSource) Current() (WorkerRunner, uint64, []WorkerRunnerWrap) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runner, s.wrapVer, slices.Clone(s.wraps)
}

func (s *fakeRunnerSource) Subscribe(notify func()) func() {
	s.mu.Lock()
	s.nextID++
	id := s.nextID
	s.subs[id] = notify
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		delete(s.subs, id)
		s.mu.Unlock()
	}
}

func (s *fakeRunnerSource) set(runner WorkerRunner, wraps ...WorkerRunnerWrap) {
	s.mu.Lock()
	s.runner = runner
	if wraps != nil {
		s.wraps = wraps
		s.wrapVer++
	}
	cbs := make([]func(), 0, len(s.subs))
	for _, cb := range s.subs {
		cbs = append(cbs, cb)
	}
	s.mu.Unlock()
	for _, cb := range cbs {
		cb()
	}
}

type stubWorkerRunner struct {
	id      string
	startFn func(ctx context.Context, session base.SessionId) (StartedWorker, error)
	pids    []int
}

func (r *stubWorkerRunner) Start(ctx context.Context, session base.SessionId) (StartedWorker, error) {
	if r.startFn != nil {
		return r.startFn(ctx, session)
	}
	a, _ := link.MemoryLinkPair()
	return StartedWorker{Link: a, Refused: func() {}}, nil
}
func (r *stubWorkerRunner) Stop(base.SessionId) error { return nil }
func (r *stubWorkerRunner) Retry(base.SessionId)      {}
func (r *stubWorkerRunner) PIDs() []int               { return r.pids }
func (r *stubWorkerRunner) Reload(context.Context) (RolloutStepResult, error) {
	return RolloutStepResult{}, nil
}

func TestServerRegistriesAndIsolation(t *testing.T) {
	t.Run("LinkOpened_isolates_hooks_and_disposers", func(t *testing.T) {
		var seen []string
		var reported []string
		table := registries.RegistryTable[LinkOpenedHook]{
			{Plugin: "a", Version: 1, Value: func(*LinkRequest, func()) func() {
				return func() { seen = append(seen, "a ended") }
			}},
			{Plugin: "b", Version: 1, Value: func(*LinkRequest, func()) func() {
				panic(errors.New("b's hook"))
			}},
			{Plugin: "c", Version: 1, Value: func(*LinkRequest, func()) func() {
				seen = append(seen, "c opened")
				return func() { panic(errors.New("c's disposer")) }
			}},
			{Plugin: "d", Version: 1, Value: func(*LinkRequest, func()) func() {
				return func() { seen = append(seen, "d ended") }
			}},
		}
		opened := ComposeLinkOpened(table, func(label string, err any) {
			reported = append(reported, label+": "+LinesOf(err)[0])
		})
		end := opened(&LinkRequest{Method: "GET", Path: "/chord"}, func() {})
		if !slices.Equal(seen, []string{"c opened"}) {
			t.Fatalf("seen after open = %v", seen)
		}
		end()
		if !slices.Equal(seen, []string{"c opened", "a ended", "d ended"}) {
			t.Fatalf("seen after close = %v", seen)
		}
		if !slices.Equal(reported, []string{"pig-roam: b's link hook: b's hook", "pig-roam: c's link hook: c's disposer"}) {
			t.Fatalf("reported = %v", reported)
		}
	})

	t.Run("ServerCommands_keeps_first_and_reports_conflict", func(t *testing.T) {
		var conflicts []registries.RegistryConflict
		table := registries.RegistryTable[ServerCommand]{
			{Plugin: "a", Version: 1, Value: ServerCommand{Name: "hello", Run: func(context.Context, any) (any, error) { return "a", nil }}},
			{Plugin: "b", Version: 1, Value: ServerCommand{Name: "hello", Run: func(context.Context, any) (any, error) { return "b", nil }}},
		}
		cmds := ComposeServerCommands(table, func(c registries.RegistryConflict) { conflicts = append(conflicts, c) })
		val, err := cmds["hello"].Run(context.Background(), nil)
		if err != nil || val != "a" {
			t.Fatalf("command hello = (%v, %v)", val, err)
		}
		if len(conflicts) != 1 || !slices.Equal(conflicts[0].Plugins, []string{"a", "b"}) {
			t.Fatalf("unexpected conflicts: %+v", conflicts)
		}
	})

	t.Run("WorkerRunners_keeps_first_and_reports_second", func(t *testing.T) {
		r1 := &stubWorkerRunner{id: "r1"}
		r2 := &stubWorkerRunner{id: "r2"}
		var conflicts []registries.RegistryConflict
		got := ComposeWorkerRunners(registries.RegistryTable[WorkerRunner]{
			{Plugin: "runner", Version: 1, Value: r1},
			{Plugin: "extra", Version: 1, Value: r2},
		}, func(c registries.RegistryConflict) { conflicts = append(conflicts, c) })
		if got != r1 {
			t.Fatalf("expected first runner r1")
		}
		if len(conflicts) != 1 || !strings.Contains(conflicts[0].Message, "WorkerRunnerWraps") ||
			!slices.Equal(conflicts[0].Plugins, []string{"runner", "extra"}) {
			t.Fatalf("unexpected runner conflict: %+v", conflicts)
		}
	})
}

func TestUsedRunnerAndStartWorker(t *testing.T) {
	ctx := context.Background()

	t.Run("composes_once_and_keeps_last_when_withdrawn", func(t *testing.T) {
		src := newFakeRunnerSource()
		var composed atomic.Int32
		r1 := &stubWorkerRunner{id: "r1", pids: []int{101}}
		wrap := func(inner WorkerRunner) WorkerRunner {
			composed.Add(1)
			return inner
		}
		src.set(r1, wrap)
		used := NewUsedRunner(src)

		got1, err := used.Now(ctx)
		if err != nil || got1 != r1 {
			t.Fatalf("Now1 = (%v, %v)", got1, err)
		}
		got2, _ := used.Now(ctx)
		if got2 != r1 || composed.Load() != 1 {
			t.Fatalf("expected composed once, got %d", composed.Load())
		}

		// Withdraw runner: Now is nil, Last still returns r1.
		src.set(nil)
		if now, _ := used.Now(ctx); now != nil {
			t.Fatalf("expected nil Now after withdrawal")
		}
		if last, _ := used.Last(ctx); last != r1 {
			t.Fatalf("expected Last to keep withdrawn runner")
		}
	})

	t.Run("StartWorker_waits_respects_abort_and_retries_on_withdrawn_runner", func(t *testing.T) {
		src := newFakeRunnerSource()
		used := NewUsedRunner(src)

		// Pre-aborted context fails immediately.
		pre, cancelPre := context.WithCancelCause(ctx)
		cancelPre(errors.New("the hold ended before"))
		if _, err := StartWorker(pre, used, "s1"); err == nil || !strings.Contains(err.Error(), "the hold ended before") {
			t.Fatalf("expected pre-abort error, got %v", err)
		}

		// Mid-wait abort fails immediately.
		mid, cancelMid := context.WithCancelCause(ctx)
		errCh := make(chan error, 1)
		go func() {
			_, err := StartWorker(mid, used, "s1")
			errCh <- err
		}()
		time.Sleep(10 * time.Millisecond)
		cancelMid(errors.New("the hold ended"))
		if err := <-errCh; err == nil || !strings.Contains(err.Error(), "the hold ended") {
			t.Fatalf("expected mid-wait abort error, got %v", err)
		}

		// Runner withdrawn mid-start triggers retry on successor runner.
		var r2Calls atomic.Int32
		r2 := &stubWorkerRunner{
			id: "r2",
			startFn: func(context.Context, base.SessionId) (StartedWorker, error) {
				r2Calls.Add(1)
				a, _ := link.MemoryLinkPair()
				return StartedWorker{Link: a, Refused: func() {}}, nil
			},
		}
		r1 := &stubWorkerRunner{
			id: "r1",
			startFn: func(context.Context, base.SessionId) (StartedWorker, error) {
				src.set(r2)
				return StartedWorker{}, errors.New("old runner closed")
			},
		}
		src.set(r1)
		if _, err := StartWorker(ctx, used, "s1"); err != nil {
			t.Fatalf("expected retry on r2 to succeed, got %v", err)
		}
		if r2Calls.Load() != 1 {
			t.Fatalf("expected r2 started once, got %d", r2Calls.Load())
		}

		// Failure on still-current runner propagates error.
		r3 := &stubWorkerRunner{
			id: "r3",
			startFn: func(context.Context, base.SessionId) (StartedWorker, error) {
				return StartedWorker{}, errors.New("worker crashed")
			},
		}
		src.set(r3)
		if _, err := StartWorker(ctx, used, "s1"); err == nil || !strings.Contains(err.Error(), "worker crashed") {
			t.Fatalf("expected failure propagated, got %v", err)
		}
	})
}

func TestServerPageHTMLSignedOutAndAssets(t *testing.T) {
	t.Run("signed_out_head_escapes_tags_and_preserves_order", func(t *testing.T) {
		scriptA := "\"use strict\";\nwindow.__text = \"</SCRIPT> <!--<script>\";\nwindow.__ran.push(\"a\");"
		scriptB := "window.__ran.push(\"b\");"
		head := ComposeSignedOutPageScripts(registries.RegistryTable[SignedOutPageScript]{
			{Plugin: "a-script", Version: 1, Value: SignedOutPageScript{Source: scriptA}},
			{Plugin: "b-script", Version: 1, Value: SignedOutPageScript{Source: scriptB}},
		})
		html := PageHTML("nonce-123", `<script type="module" src="/_chord/web/base.abc.js"></script>`, head)

		idxA := strings.Index(html, `window.__ran.push(\"a\")`)
		idxB := strings.Index(html, `window.__ran.push(\"b\")`)
		idxLink := strings.Index(html, "<link")
		if idxA <= 0 || idxB <= idxA || idxB >= idxLink {
			t.Fatalf("expected a before b before <link>: a=%d b=%d link=%d", idxA, idxB, idxLink)
		}
		if strings.Contains(html, "</SCRIPT>") || strings.Contains(html, "<!--<script>") {
			t.Fatalf("raw HTML tags from script source must be escaped in HTML")
		}
		if !strings.Contains(html, `localStorage.getItem("pi.sign-in") === null`) ||
			!strings.Contains(html, `setAttribute("data-p4-signed-out", "")`) ||
			!strings.Contains(html, `<script nonce="nonce-123">`) {
			t.Fatalf("missing expected head script markers in HTML")
		}
		for _, href := range PageStylesheets {
			if !strings.Contains(html, `<link rel="stylesheet" href="`+href+`">`) {
				t.Fatalf("missing stylesheet %s", href)
			}
		}
	})

	t.Run("LoadPageAssets_and_AssetRoutes_and_SignedInRoute", func(t *testing.T) {
		root := t.TempDir()
		pub := filepath.Join(root, "public")
		writeSyntheticPublicDir(t, pub)
		fonts := filepath.Join(root, "fonts")
		if err := os.MkdirAll(filepath.Join(fonts, "files"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(fonts, "licenses"), 0o755); err != nil {
			t.Fatal(err)
		}
		fontFiles := map[string]string{
			"niphra-sans.css":                   "@font-face{}",
			"niphra-serif.css":                  "@font-face{}",
			"niphra-mono.css":                   "@font-face{}",
			"files/niphra-sans-latin.woff2":     "WOFF2DATA",
			"files/DepartureMono-Regular.woff2": "EXCLUDED",
			"licenses/niphra-OFL.txt":           "OFL",
			"licenses/departure-OFL.txt":        "EXCLUDED",
		}
		for rel, body := range fontFiles {
			if err := os.WriteFile(filepath.Join(fonts, filepath.FromSlash(rel)), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		tokens := filepath.Join(root, "pi.css")
		if err := os.WriteFile(tokens, []byte(":root{--bg:#fff;}"), 0o644); err != nil {
			t.Fatal(err)
		}

		assets, err := LoadPageAssets(pub, fonts, tokens)
		if err != nil {
			t.Fatalf("LoadPageAssets: %v", err)
		}
		// 8 installable + 3 niphra css + 1 niphra woff2 + 1 niphra license + 1 tokens.css = 14
		if len(assets) != 14 {
			t.Fatalf("expected 14 assets (DepartureMono excluded), got %d", len(assets))
		}
		if _, excluded := assets["/fonts/elanor/files/DepartureMono-Regular.woff2"]; excluded {
			t.Fatalf("DepartureMono must be excluded")
		}
		if assets["/fonts/elanor/files/niphra-sans-latin.woff2"].Mime != "font/woff2" {
			t.Fatalf("unexpected woff2 mime")
		}
		if assets["/tokens.css"].Mime != "text/css; charset=utf-8" {
			t.Fatalf("unexpected tokens mime")
		}

		routes := AssetRoutes(assets)
		sw := routes["GET /sw.js"]
		if !sw.Public || sw.Inline || sw.CacheControl != "no-cache" {
			t.Fatalf("sw.js route mismatch: %+v", sw)
		}
		tokRoute := routes["GET /tokens.css"]
		if !tokRoute.Public || !tokRoute.Inline || string(tokRoute.Read(0, 5)) != ":root" {
			t.Fatalf("tokens route mismatch: %+v", tokRoute)
		}

		routeKey, pubFlag, handler := SignedInRouteSpec()
		val, err := handler()
		if routeKey != "GET /_p4/signed-in" || pubFlag || err != nil || val != nil {
			t.Fatalf("unexpected SignedInRouteSpec: %q %v %v %v", routeKey, pubFlag, val, err)
		}
	})
}

func TestServerAdmissionLinksCloseAllAndSocketAnswer(t *testing.T) {
	ctx := context.Background()

	// AdmitRoute.
	if res := AdmitRoute(ServerPrincipal, "s1", nil); !res.Allowed {
		t.Fatalf("server must always be admitted")
	}
	if res := AdmitRoute(WorkerPrincipal("s2"), "s1", nil); res.Allowed || res.Reason != "a worker reaches no other session's worker" {
		t.Fatalf("worker must be denied: %+v", res)
	}
	person := PersonPrincipal("p1", "Ada", "si1")
	if res := AdmitRoute(person, "s1", func(base.SessionId, base.CallerKey) bool { return true }); !res.Allowed {
		t.Fatalf("admitted person must be allowed")
	}
	if res := AdmitRoute(person, "s1", func(base.SessionId, base.CallerKey) bool { return false }); res.Allowed || res.Reason != "no access to this session" {
		t.Fatalf("denied person mismatch: %+v", res)
	}

	// HandleLinkOpened: person without SignIn refused immediately.
	links := base.NewSignInLinks()
	closedNoSignIn := false
	hookCalled := false
	HandleLinkOpened(PersonPrincipal("p1", "Ada", ""), links, func(*LinkRequest, func()) func() {
		hookCalled = true
		return nil
	}, &LinkRequest{}, func() { closedNoSignIn = true })
	if !closedNoSignIn || hookCalled {
		t.Fatalf("person without signIn must be closed before hooks")
	}

	// Person with SignIn recorded before hook and closed on revoke.
	closedByRevoke := false
	hookDisposed := false
	end := HandleLinkOpened(person, links, func(*LinkRequest, func()) func() {
		return func() { hookDisposed = true }
	}, &LinkRequest{}, func() { closedByRevoke = true })
	links.Close("si1")
	if !closedByRevoke {
		t.Fatalf("signIn revoke must close recorded link")
	}
	end()
	if !hookDisposed {
		t.Fatalf("combined disposer must call hook disposer")
	}

	// CloseAll runs LIFO and runs every closer even on failure.
	var order []string
	err := CloseAll(ctx, []func(context.Context) error{
		func(context.Context) error { order = append(order, "socket"); return nil },
		func(context.Context) error { order = append(order, "store"); return errors.New("store err") },
		func(context.Context) error { order = append(order, "host"); return nil },
	})
	if err == nil || !strings.Contains(err.Error(), "pig-roam: the server's close failed") || !strings.Contains(err.Error(), "store err") {
		t.Fatalf("unexpected CloseAll error: %v", err)
	}
	if !slices.Equal(order, []string{"host", "store", "socket"}) {
		t.Fatalf("expected LIFO [host store socket], got %v", order)
	}

	// AnswerSocket: starting vs running, unknown, invalid, answer.
	src := newFakeRunnerSource()
	src.set(&stubWorkerRunner{pids: []int{42}})
	ans := &SocketAnswering{
		Status: SocketStatusState{Kind: "starting"},
		PID:    99,
		Runner: NewUsedRunner(src),
		Commands: func(context.Context) (map[string]ServerCommand, error) {
			return map[string]ServerCommand{
				"stop": {Name: "stop", Run: func(context.Context, any) (any, error) { return "stopping", nil }},
			}, nil
		},
	}
	// Command while starting returns starting status.
	rStarting, err := AnswerSocket(ctx, map[string]any{"kind": "command", "name": "stop"}, ans)
	if err != nil || rStarting["kind"] != "starting" || rStarting["pid"] != 99 {
		t.Fatalf("expected starting answer, got (%+v, %v)", rStarting, err)
	}
	ans.SetRunning(8080, "0.4.0", 12345)
	rStatus, _ := AnswerSocket(ctx, map[string]any{"kind": "status"}, ans)
	if rStatus["kind"] != "running" || rStatus["port"] != 8080 || !slices.Equal(rStatus["workers"].([]int), []int{42}) {
		t.Fatalf("unexpected running status: %+v", rStatus)
	}
	rStop, _ := AnswerSocket(ctx, map[string]any{"kind": "command", "name": "stop"}, ans)
	if rStop["kind"] != "answer" || rStop["value"] != "stopping" {
		t.Fatalf("unexpected stop answer: %+v", rStop)
	}
	rUnknown, _ := AnswerSocket(ctx, map[string]any{"kind": "command", "name": "nope"}, ans)
	if rUnknown["kind"] != "unknown" || rUnknown["name"] != "nope" {
		t.Fatalf("unexpected unknown answer: %+v", rUnknown)
	}
	for _, bad := range []map[string]any{{"kind": "command"}, {"kind": "bogus"}, nil} {
		rInv, _ := AnswerSocket(ctx, bad, ans)
		if rInv["kind"] != "invalid" {
			t.Fatalf("expected invalid for %+v, got %+v", bad, rInv)
		}
	}

	// HomeFolder & ListenFailedError.
	dir := t.TempDir()
	home, err := HomeFolder(dir)
	if err != nil || home == "" {
		t.Fatalf("HomeFolder(dir) = (%q, %v)", home, err)
	}
	f := filepath.Join(dir, "notadir")
	if err := os.WriteFile(f, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := HomeFolder(f); err == nil || !strings.Contains(err.Error(), "is no folder") {
		t.Fatalf("expected non-folder error, got %v", err)
	}
	lErr := ListenFailedError("127.0.0.1", 4000, errors.New("listen tcp: bind: address already in use"))
	if !strings.Contains(lErr.Error(), "127.0.0.1:4000: the port is in use") {
		t.Fatalf("unexpected ListenFailedError: %v", lErr)
	}
}

func TestWorkerEndingAndController(t *testing.T) {
	t.Run("latches_runs_each_step_once_then_stops_once", func(t *testing.T) {
		var stops atomic.Int32
		var mu sync.Mutex
		var ran []string
		we := NewWorkerEnding("s1", func() { stops.Add(1) }, nil)
		release := make(chan struct{})
		step1Started := make(chan struct{})
		we.AtEnd(func(context.Context) error {
			mu.Lock()
			ran = append(ran, "first")
			mu.Unlock()
			close(step1Started)
			<-release
			return nil
		})
		we.AtEnd(func(context.Context) error {
			mu.Lock()
			ran = append(ran, "second")
			mu.Unlock()
			return nil
		})
		we.End()
		if !we.Ending() {
			t.Fatalf("must latch ending immediately")
		}
		we.End() // second end is a no-op
		<-step1Started
		if stops.Load() != 0 {
			t.Fatalf("stop must wait for every step")
		}
		close(release)
		<-we.Done()
		if stops.Load() != 1 {
			t.Fatalf("expected 1 stop, got %d", stops.Load())
		}
		mu.Lock()
		slices.Sort(ran)
		mu.Unlock()
		if !slices.Equal(ran, []string{"first", "second"}) {
			t.Fatalf("ran = %v", ran)
		}
	})

	t.Run("stops_once_when_step_panics_or_errors", func(t *testing.T) {
		for _, mode := range []string{"panic", "error"} {
			var stops atomic.Int32
			var reported []string
			we := NewWorkerEnding("s1", func() { stops.Add(1) }, func(label string, err any) {
				reported = append(reported, label+": "+LinesOf(err)[0])
			})
			we.AtEnd(func(context.Context) error {
				if mode == "panic" {
					panic("boom")
				}
				return errors.New("step failed")
			})
			we.End()
			<-we.Done()
			if stops.Load() != 1 || len(reported) != 1 || !strings.Contains(reported[0], "pig-roam worker s1: its end failed") {
				t.Fatalf("mode %s: stops=%d reported=%v", mode, stops.Load(), reported)
			}
		}
	})

	t.Run("take_back_removes_only_its_own_registration", func(t *testing.T) {
		var calls atomic.Int32
		var stops atomic.Int32
		we := NewWorkerEnding("s1", func() { stops.Add(1) }, nil)
		shared := func(context.Context) error {
			calls.Add(1)
			return nil
		}
		takeA := we.AtEnd(shared)
		we.AtEnd(shared)
		takeA()
		we.End()
		<-we.Done()
		if calls.Load() != 1 || stops.Load() != 1 {
			t.Fatalf("expected calls=1 stops=1, got %d / %d", calls.Load(), stops.Load())
		}
	})

	t.Run("late_and_taken_back_steps_never_run", func(t *testing.T) {
		var ran []string
		we := NewWorkerEnding("s1", func() {}, nil)
		take := we.AtEnd(func(context.Context) error { ran = append(ran, "taken"); return nil })
		take()
		we.End()
		we.AtEnd(func(context.Context) error { ran = append(ran, "late"); return nil })
		<-we.Done()
		if len(ran) != 0 {
			t.Fatalf("expected no steps run, got %v", ran)
		}
	})

	t.Run("WorkerBusy_and_WorkerController_lifecycle", func(t *testing.T) {
		busy := ComposeWorkerBusy(registries.RegistryTable[int]{
			{Plugin: "a", Version: 1, Value: 2},
			{Plugin: "b", Version: 1, Value: 3},
		})
		if busy != 5 {
			t.Fatalf("expected busy=5, got %d", busy)
		}

		var sent []FromWorkerMessage
		var closedOrder []string
		var exitCode int
		var rt *WorkerRuntime
		ctrl := NewWorkerController(WorkerLifecycleHooks{
			Send: func(msg FromWorkerMessage) error {
				sent = append(sent, msg)
				return nil
			},
			Lock: func(context.Context, string) error { return nil },
			Load: func(_ context.Context, msg ToWorkerMessage) (*WorkerRuntime, LoadReport, map[string]LoadedScript, error) {
				rt = NewWorkerRuntime(WorkerRuntimeValues{Session: msg.Session, Dir: msg.Dir, IdleMS: msg.IdleMS})
				return rt, LoadReport{}, map[string]LoadedScript{"p": {Digest: "1", Dir: "/p"}}, nil
			},
			Reload: func(context.Context, []PluginScriptInfo) (ReloadReport, map[string]LoadedScript, error) {
				return ReloadReport{Changed: []string{"p"}}, map[string]LoadedScript{"p": {Digest: "2", Dir: "/p"}}, nil
			},
			CloseHost:  func(context.Context) error { closedOrder = append(closedOrder, "host"); return nil },
			CloseStore: func(context.Context) error { closedOrder = append(closedOrder, "store"); return nil },
			Exit:       func(code int) { exitCode = code },
		})

		ctx := context.Background()
		if err := ctrl.HandleMessage(ctx, ToWorkerMessage{Kind: "start", Session: "s1", Dir: t.TempDir()}); err != nil {
			t.Fatal(err)
		}
		if err := ctrl.HandleMessage(ctx, ToWorkerMessage{Kind: "reload"}); err != nil {
			t.Fatal(err)
		}
		// Once ending, reload answers "ending" immediately.
		rt.End()
		<-rt.Done()
		if err := ctrl.HandleMessage(ctx, ToWorkerMessage{Kind: "reload"}); err != nil {
			t.Fatal(err)
		}
		ctrl.Leave(ctx)

		kinds := make([]string, len(sent))
		for i, m := range sent {
			kinds[i] = m.Kind
		}
		if !slices.Equal(kinds, []string{"locked", "ready", "reloaded", "ending", "closed"}) {
			t.Fatalf("unexpected worker message sequence: %v", kinds)
		}
		if !slices.Equal(closedOrder, []string{"host", "store"}) || exitCode != 0 {
			t.Fatalf("expected [host store] exit 0, got %v exit %d", closedOrder, exitCode)
		}
	})
}
