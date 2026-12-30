//go:build !ios && !android

package main

import (
	"encoding/json"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo"
)

func TestHostBridgeReadPageMessageConformance(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want readingKind
	}{
		{
			name: "hello",
			raw:  `{"kind":"hello","version":1,"appearance":"system"}`,
			want: readingTake,
		},
		{
			name: "ready",
			raw:  `{"kind":"ready","version":1,"sequence":1}`,
			want: readingTake,
		},
		{
			name: "appearance",
			raw:  `{"kind":"appearance","version":1,"preference":"dark"}`,
			want: readingTake,
		},
		{
			name: "bye",
			raw:  `{"kind":"bye","version":1}`,
			want: readingTake,
		},
		{
			name: "pointer rect",
			raw:  `{"kind":"pointer","version":1,"sequence":2,"ask":1,"control":{"x":10,"y":12,"width":40,"height":24}}`,
			want: readingTake,
		},
		{
			name: "pointer null",
			raw:  `{"kind":"pointer","version":1,"sequence":2,"ask":2,"control":null}`,
			want: readingTake,
		},
		{
			name: "route push",
			raw:  `{"kind":"route","version":1,"key":"/s/1?tab=a","title":"PiG Roam","entry":"push"}`,
			want: readingTake,
		},
		{
			name: "signedOut",
			raw:  `{"kind":"signedOut","version":1,"sequence":1}`,
			want: readingTake,
		},
		{
			name: "foreign hello version",
			raw:  `{"kind":"hello","version":2,"appearance":"light"}`,
			want: readingForeign,
		},
		{
			name: "unknown version ignored",
			raw:  `{"kind":"ready","version":2,"sequence":1}`,
			want: readingIgnore,
		},
		{
			name: "unknown kind ignored",
			raw:  `{"kind":"future","version":1}`,
			want: readingIgnore,
		},
		{
			name: "extra field reported",
			raw:  `{"kind":"bye","version":1,"extra":true}`,
			want: readingReport,
		},
		{
			name: "negative length reported",
			raw:  `{"kind":"pointer","version":1,"sequence":1,"ask":1,"control":{"x":-1,"y":0,"width":10,"height":10}}`,
			want: readingReport,
		},
		{
			name: "bad route key reported",
			raw:  `{"kind":"route","version":1,"key":"//evil.example/a","title":"X","entry":"push"}`,
			want: readingReport,
		},
		{
			name: "dotdot route key reported",
			raw:  `{"kind":"route","version":1,"key":"/w/%2e%2e/secret","title":"X","entry":"replace"}`,
			want: readingReport,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var parsed any
			if err := json.Unmarshal([]byte(tc.raw), &parsed); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			got := readHostBridgePageMessage(parsed)
			if got.Kind != tc.want {
				t.Fatalf("readHostBridgePageMessage(%s) = %q (why=%q), want %q", tc.raw, got.Kind, got.Why, tc.want)
			}
		})
	}
}

func TestHostBridgeRouteKeyRules(t *testing.T) {
	valid := []string{"/", "/p4", "/s/1?tab=a", "/w/root/t/item?view=things.what"}
	for _, k := range valid {
		if !isHostBridgeRouteKey(k) {
			t.Errorf("expected valid route key %q", k)
		}
	}
	invalid := []string{
		"",
		"p4",
		"//evil.com/path",
		"/a#frag",
		"/a\\b",
		"/a/../b",
		"/a/%2e%2e/b",
		"/a/./b",
		"/\x00",
		"/" + strings.Repeat("a", hostBridgeKeyMax),
	}
	for _, k := range invalid {
		if isHostBridgeRouteKey(k) {
			t.Errorf("expected invalid route key %q", k)
		}
	}
}

func TestHostBridgeSessionHandshakeAndPreloadSecurity(t *testing.T) {
	sess := newHostBridgeSession(42, []string{"pointer", "route"})
	if sess.isReady() {
		t.Fatal("new session must start covered")
	}

	reply, becameReady, r := sess.handleRaw(map[string]any{
		"kind":       "hello",
		"version":    float64(1),
		"appearance": "dark",
	})
	if r.Kind != readingTake || becameReady {
		t.Fatalf("hello reading=%+v becameReady=%v", r, becameReady)
	}
	hello, ok := reply.(hostBridgeHelloMsg)
	if !ok || hello.Kind != "hello" || hello.Sequence != 1 || len(hello.Capabilities) != 2 {
		t.Fatalf("unexpected hello reply: %#v", reply)
	}

	// Stale sequence 0 ready must not uncover.
	_, becameReady, _ = sess.handleRaw(map[string]any{
		"kind":     "ready",
		"version":  float64(1),
		"sequence": float64(0),
	})
	if becameReady || sess.isReady() {
		t.Fatal("stale ready must not uncover session")
	}

	// Matching sequence 1 ready uncovers.
	_, becameReady, _ = sess.handleRaw(map[string]any{
		"kind":     "ready",
		"version":  float64(1),
		"sequence": float64(1),
	})
	if !becameReady || !sess.isReady() {
		t.Fatal("expected session to become ready on sequence 1")
	}

	// Bye re-covers.
	_, _, _ = sess.handleRaw(map[string]any{
		"kind":    "bye",
		"version": float64(1),
	})
	if sess.isReady() {
		t.Fatal("expected bye to re-cover session")
	}

	script := hostBridgePreloadScript("http://127.0.0.1:41234")
	if !strings.Contains(script, `"http://127.0.0.1:41234"`) {
		t.Fatalf("preload script missing exact allowed origin guard: %s", script)
	}
	if !strings.Contains(script, "webkit.messageHandlers.piHost") {
		t.Fatalf("preload script missing piHost handler shim")
	}
	if !strings.Contains(script, "mygo:title-bar") || !strings.Contains(script, "--titlebar-area-height") || !strings.Contains(script, "piHost.TitleBar") {
		t.Fatalf("preload script missing title-bar sync hooks")
	}
	if !strings.Contains(script, "--titlebar-area-x") || !strings.Contains(script, "--titlebar-area-y") || !strings.Contains(script, "--titlebar-area-width") {
		t.Fatalf("preload script missing ERNDL-1209 titlebar CSS variable setters")
	}
	if !strings.Contains(script, "titlebarAreaInsetRight") || !strings.Contains(script, "--app-region") || !strings.Contains(script, "piHost.DoubleClickZoom") {
		t.Fatalf("preload script missing inset-right/drag/zoom hooks: %s", script)
	}

	// Pointer responses track whether the pointer is on a draggable area (control == nil) or control.
	_, _, _ = sess.handleRaw(map[string]any{
		"kind":     "pointer",
		"version":  float64(1),
		"sequence": float64(1),
		"ask":      float64(5),
		"control":  nil,
	})
	if !sess.canDragFromLastPointer() {
		t.Fatal("expected control:nil pointer reply to mark drag-eligible")
	}
	_, _, _ = sess.handleRaw(map[string]any{
		"kind":     "pointer",
		"version":  float64(1),
		"sequence": float64(1),
		"ask":      float64(6),
		"control":  map[string]any{"x": float64(120), "y": float64(8), "width": float64(48), "height": float64(28)},
	})
	if sess.canDragFromLastPointer() {
		t.Fatal("expected non-nil control pointer reply to forbid window drag")
	}

	// Entering fullscreen zeroes active insets without clobbering saved non-fullscreen insets/regions.
	tbMsg := sess.updateTitleBarValues(false, titleBarPayload{
		Height:        44,
		Left:          0,
		Right:         138,
		ControlsRight: 138,
		ViewportWidth: 1200,
	})
	if tbMsg.Values.Insets.Right != 0 || *tbMsg.Values.TitlebarAreaInsetRight != 138 || len(tbMsg.Values.Regions) != 1 {
		t.Fatalf("unexpected non-fullscreen titlebar values: %+v", tbMsg.Values)
	}
	fsMsg := sess.resizeAndSnapshot(true, 1440)
	if fsMsg.Values.Insets.Left != 0 || fsMsg.Values.Insets.Right != 0 || len(fsMsg.Values.Regions) != 0 {
		t.Fatalf("expected fullscreen values to zero insets & regions, got %+v", fsMsg.Values)
	}
	// A zeroed mygo:title-bar event while fullscreen must NOT clobber nonFullscreenValues.
	fsTB := sess.updateTitleBarValues(true, titleBarPayload{ViewportWidth: 1440})
	if fsTB.Values.Insets.Right != 0 || len(fsTB.Values.Regions) != 0 {
		t.Fatalf("expected fullscreen titlebar event to stay zeroed, got %+v", fsTB.Values)
	}
	restoredMsg := sess.resizeAndSnapshot(false, 1000)
	if *restoredMsg.Values.TitlebarAreaInsetRight != 138 || restoredMsg.Values.TitlebarArea.Width != 862 {
		t.Fatalf("expected restored non-fullscreen insets & resized width 862, got %+v", restoredMsg.Values)
	}
	if len(restoredMsg.Values.Regions) != 1 || restoredMsg.Values.Regions[0].X != 862 {
		t.Fatalf("expected restored right window-control region at X=862, got %+v", restoredMsg.Values.Regions)
	}
}

func TestDesktopRecoveryStateAndCoverHTML(t *testing.T) {
	var rec desktopRecoveryState
	if !rec.onCrash() {
		t.Fatal("first crash should trigger single auto-reload")
	}
	if rec.isShowingCover() {
		t.Fatal("first crash should not show cover immediately")
	}
	if rec.onCrash() {
		t.Fatal("second crash before ready must fall back to recovery cover")
	}
	if !rec.isShowingCover() {
		t.Fatal("second crash must mark showingCover=true")
	}
	rec.onReady()
	if rec.isShowingCover() {
		t.Fatal("onReady must clear showingCover")
	}
	if !rec.onCrash() {
		t.Fatal("crash after healthy ready must permit single auto-reload again")
	}

	rec.onLoadFailed()
	if !rec.isShowingCover() {
		t.Fatal("onLoadFailed must mark showingCover=true")
	}
	rec.startMainLoad()
	if rec.isShowingCover() {
		t.Fatal("startMainLoad must clear showingCover")
	}

	html := buildDesktopCoverHTML("load-failed", "Load <Error>", "Bad <script>alert(1)</script>", "http://127.0.0.1:41234")
	if strings.Contains(html, "<script>alert(1)") {
		t.Fatal("cover HTML must escape detail")
	}
	if !strings.Contains(html, `data-desktop-cover="load-failed"`) || !strings.Contains(html, `href="http://127.0.0.1:41234"`) {
		t.Fatalf("cover HTML missing expected markers: %s", html)
	}
}

func TestDesktopThemeAndTitleBarValuesHelpers(t *testing.T) {
	if got := themeSourceForAppearance("dark"); got != mygo.ThemeDark {
		t.Fatalf("themeSourceForAppearance(dark) = %v", got)
	}
	if got := themeSourceForAppearance("light"); got != mygo.ThemeLight {
		t.Fatalf("themeSourceForAppearance(light) = %v", got)
	}
	if got := themeSourceForAppearance("system"); got != mygo.ThemeSystem {
		t.Fatalf("themeSourceForAppearance(system) = %v", got)
	}
	if got := themeSourceForColor(color.NRGBA{R: 16, G: 28, B: 26, A: 255}, true); got != mygo.ThemeDark {
		t.Fatalf("dark ThemeColor -> %v, want ThemeDark", got)
	}
	if got := themeSourceForColor(color.NRGBA{R: 248, G: 248, B: 248, A: 255}, true); got != mygo.ThemeLight {
		t.Fatalf("light ThemeColor -> %v, want ThemeLight", got)
	}
	if got := themeSourceForColor(color.NRGBA{}, false); got != mygo.ThemeSystem {
		t.Fatalf("unset ThemeColor -> %v, want ThemeSystem", got)
	}

	vals := hostBridgeValuesFromTitleBar(titleBarPayload{
		Height:        42,
		Left:          78,
		Right:         12,
		Bottom:        38,
		ControlsLeft:  14,
		ControlsRight: 0,
		ViewportWidth: 1200,
	})
	if vals.Insets.Top != 42 || vals.Insets.Left != 0 || vals.Insets.Right != 0 {
		t.Fatalf("unexpected insets: %+v", vals.Insets)
	}
	if vals.TitlebarArea.X != 78 || vals.TitlebarArea.Width != 1110 || vals.TitlebarArea.Height != 42 {
		t.Fatalf("unexpected titlebarArea: %+v", vals.TitlebarArea)
	}
	if len(vals.Regions) != 2 || vals.Regions[0].ID != "window-controls" || vals.Regions[0].Width != 64 {
		t.Fatalf("unexpected regions: %+v", vals.Regions)
	}
	if vals.TitlebarAreaInsetRight == nil || *vals.TitlebarAreaInsetRight != 12 {
		t.Fatalf("expected TitlebarAreaInsetRight = 12, got %v", vals.TitlebarAreaInsetRight)
	}

	// macOS default: traffic-light inset on left, zero right inset.
	macDefault := defaultHostBridgeValuesForPlatform("darwin", 42, 1360)
	if macDefault.TitlebarArea.X != 78 || macDefault.TitlebarArea.Width != 1282 || macDefault.TitlebarArea.Height != 42 {
		t.Fatalf("macOS default TitlebarArea = %+v", macDefault.TitlebarArea)
	}
	if macDefault.TitlebarAreaInsetRight == nil || *macDefault.TitlebarAreaInsetRight != 0 {
		t.Fatalf("macOS default TitlebarAreaInsetRight = %v, want 0", macDefault.TitlebarAreaInsetRight)
	}
	if len(macDefault.Regions) != 1 || macDefault.Regions[0].ID != "window-controls" || macDefault.Regions[0].X != 14 {
		t.Fatalf("macOS default Regions = %+v", macDefault.Regions)
	}

	// Windows default: caption controls on right, X = 0.
	winDefault := defaultHostBridgeValuesForPlatform("windows", 42, 1280)
	if winDefault.TitlebarArea.X != 0 || winDefault.TitlebarArea.Width != 1142 || winDefault.TitlebarArea.Height != 42 {
		t.Fatalf("windows default TitlebarArea = %+v", winDefault.TitlebarArea)
	}
	if winDefault.TitlebarAreaInsetRight == nil || *winDefault.TitlebarAreaInsetRight != 138 {
		t.Fatalf("windows default TitlebarAreaInsetRight = %v, want 138", winDefault.TitlebarAreaInsetRight)
	}
	if len(winDefault.Regions) != 1 || winDefault.Regions[0].ID != "window-controls-right" || winDefault.Regions[0].X != 1142 {
		t.Fatalf("windows default Regions = %+v", winDefault.Regions)
	}

	// Windows live mygo:title-bar propagation.
	winLive := hostBridgeValuesFromTitleBar(titleBarPayload{
		Height:        42,
		Left:          0,
		Right:         138,
		Bottom:        42,
		ViewportWidth: 1000,
	})
	if winLive.TitlebarArea.X != 0 || winLive.TitlebarArea.Width != 862 || winLive.Insets.Right != 0 {
		t.Fatalf("windows live values = %+v", winLive)
	}
	if winLive.TitlebarAreaInsetRight == nil || *winLive.TitlebarAreaInsetRight != 138 {
		t.Fatalf("windows live TitlebarAreaInsetRight = %v, want 138", winLive.TitlebarAreaInsetRight)
	}

	// Fallback / browser defaults: full width, zero insets, no window-control regions.
	browserDefault := defaultHostBridgeValuesForPlatform("browser", 0, 1440)
	if browserDefault.TitlebarArea.X != 0 || browserDefault.TitlebarArea.Width != 1440 || browserDefault.TitlebarArea.Height != 0 {
		t.Fatalf("browser default TitlebarArea = %+v", browserDefault.TitlebarArea)
	}
	if browserDefault.TitlebarAreaInsetRight != nil || len(browserDefault.Regions) != 0 {
		t.Fatalf("browser default unexpected inset/regions: %+v", browserDefault)
	}
}

// macOS as it is: each time the source is set it reports a change, before the call returns.
type reportingTheme struct {
	source  mygo.ThemeSource
	sets    int
	changed func()
}

func (r *reportingTheme) Source() mygo.ThemeSource { return r.source }
func (r *reportingTheme) SetSource(s mygo.ThemeSource) {
	r.source = s
	if r.sets++; r.sets < 100 {
		r.changed()
	}
}

func TestAChangeOfThemeIsNotAnsweredWithItself(t *testing.T) {
	theme := &reportingTheme{source: mygo.ThemeLight}
	theme.changed = func() { setThemeSource(theme, mygo.ThemeSystem) }
	setThemeSource(theme, mygo.ThemeSystem)
	if theme.source != mygo.ThemeSystem || theme.sets != 1 {
		t.Fatalf("source %q set %d times, want system once", theme.source, theme.sets)
	}
}

func TestTheAppsOwnRequestsCarryItsSignIn(t *testing.T) {
	var got string
	ts := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.Header.Get("Authorization") + " " + string(body)
	}))
	defer ts.Close()
	token := "id.secret"
	for want, tok := range map[string]*string{"POST Bearer id.secret {}": &token, "POST  {}": nil} {
		res, err := postAsApp(ts.URL, tok, []byte("{}"))
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if got != want {
			t.Errorf("the server got %q, want %q", got, want)
		}
	}
}

func TestSignInScriptKeepsTheSignInToTheAppsOwnPage(t *testing.T) {
	script := signInScript("http://127.0.0.1:4242", `a"b</script>`)
	for _, want := range []string{
		`window.location.origin !== "http://127.0.0.1:4242"`, `window.top !== window`, `sessionStorage.getItem("pig-roam.app")`,
		`localStorage.setItem("p4.sign-in", "a\"b\u003c/script\u003e")`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("no %s in %s", want, script)
		}
	}
	if strings.Index(script, "sessionStorage.getItem") > strings.Index(script, "localStorage.setItem") {
		t.Error("the window is signed in before it is asked whether it was")
	}
}

func TestDynamicSignInScriptAndWorkspaceSelectionGuard(t *testing.T) {
	var appToken atomic.Pointer[string]
	if got := dynamicSignInScript("http://127.0.0.1:4242", &appToken); got != "" {
		t.Fatalf("empty token produced script: %q", got)
	}
	tok1 := "first.token"
	appToken.Store(&tok1)
	if got := dynamicSignInScript("http://127.0.0.1:4242", &appToken); !strings.Contains(got, "first.token") {
		t.Fatalf("missing initial token: %q", got)
	}
	tok2 := "second.token"
	appToken.Store(&tok2)
	got2 := dynamicSignInScript("http://127.0.0.1:4242", &appToken)
	if !strings.Contains(got2, "second.token") || strings.Contains(got2, "first.token") {
		t.Fatalf("dynamicSignInScript did not reflect refreshed token: %q", got2)
	}

	var calls int
	status := http.StatusOK
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(status)
		if status == http.StatusOK {
			_, _ = io.WriteString(w, `{"cwd":"/tmp/validated","recent":["/tmp/validated"]}`)
		}
	}))
	defer ts.Close()

	detail, ok := selectDesktopWorkspace(ts.URL, &appToken, "/tmp/chosen")
	if !ok || detail["cwd"] != "/tmp/validated" || calls != 1 {
		t.Fatalf("valid workspace select: ok=%v detail=%v calls=%d", ok, detail, calls)
	}

	// Revoked token (401) refuses workspace event and clears stored token.
	status = http.StatusUnauthorized
	if _, ok := selectDesktopWorkspace(ts.URL, &appToken, "/tmp/chosen"); ok {
		t.Fatal("expected 401 workspace select to be refused")
	}
	if appToken.Load() != nil {
		t.Fatal("expected 401 workspace select to clear revoked appToken")
	}
	if _, ok := selectDesktopWorkspace(ts.URL, &appToken, "/tmp/chosen"); ok || calls != 2 {
		t.Fatalf("missing token should not hit server: ok=%v calls=%d", ok, calls)
	}
}

func TestHostBridgeTitlebarPreloadSeedsWindowsDefaults(t *testing.T) {
	t.Parallel()
	winScript := hostBridgePreloadScriptForPlatform("http://127.0.0.1:41234", "windows")
	for _, want := range []string{
		"const DEFAULT_RIGHT_INSET = 138;",
		"const DEFAULT_HEIGHT = 42;",
		"seedFromMyGoTitleBarVars",
		"--mygo-titlebar-inset-right",
		"Math.max(Number(tb && tb.right) || 0, Number(tb && tb.controlsRight) || 0)",
		`document.addEventListener("DOMContentLoaded", seedFromMyGoTitleBarVars, { once: true });`,
	} {
		if !strings.Contains(winScript, want) {
			t.Fatalf("windows preload script missing %q", want)
		}
	}

	darwinScript := hostBridgePreloadScriptForPlatform("http://127.0.0.1:41234", "darwin")
	if !strings.Contains(darwinScript, "const DEFAULT_RIGHT_INSET = 0;") {
		t.Fatalf("darwin preload script should default right inset to 0")
	}

	linuxScript := hostBridgePreloadScriptForPlatform("http://127.0.0.1:41234", "linux")
	if !strings.Contains(linuxScript, "const DEFAULT_RIGHT_INSET = 0;") {
		t.Fatalf("linux preload script should default right inset to 0")
	}
}
