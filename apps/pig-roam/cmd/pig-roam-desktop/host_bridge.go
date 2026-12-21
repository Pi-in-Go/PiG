//go:build !ios && !android

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"image/color"
	"math"
	"net/url"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/egoist/mygo"
)

const (
	hostBridgeVersion     = 1
	hostBridgeChannel     = "pi-host"
	hostBridgeHandler     = "piHost"
	hostBridgeMaxLength   = 100_000
	hostBridgeMaxSequence = (1 << 53) - 1
	hostBridgeKeyMax      = 2_048
	hostBridgeTitleMax    = 256
)

type hostBridgePoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type hostBridgeRect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type hostBridgeInsets struct {
	Top    float64 `json:"top"`
	Right  float64 `json:"right"`
	Bottom float64 `json:"bottom"`
	Left   float64 `json:"left"`
}

type hostBridgeRegion struct {
	ID     string  `json:"id"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type hostBridgeValues struct {
	Insets       hostBridgeInsets   `json:"insets"`
	TitlebarArea hostBridgeRect     `json:"titlebarArea"`
	Regions      []hostBridgeRegion `json:"regions"`
	LinkBase     string             `json:"linkBase,omitempty"`
}

type hostBridgeHelloMsg struct {
	Kind         string           `json:"kind"`
	Version      int              `json:"version"`
	Sequence     int64            `json:"sequence"`
	Values       hostBridgeValues `json:"values"`
	Capabilities []string         `json:"capabilities"`
}

type hostBridgeValuesMsg struct {
	Kind     string           `json:"kind"`
	Version  int              `json:"version"`
	Sequence int64            `json:"sequence"`
	Values   hostBridgeValues `json:"values"`
}

type hostBridgeNavigateMsg struct {
	Kind    string `json:"kind"`
	Version int    `json:"version"`
	Key     string `json:"key"`
	Entry   string `json:"entry"`
}

type hostBridgePageMessage struct {
	Kind       string
	Version    int
	Appearance string
	Preference string
	Sequence   int64
	Ask        int64
	Control    *hostBridgeRect
	Key        string
	Title      string
	Entry      string
}

type readingKind string

const (
	readingTake    readingKind = "take"
	readingIgnore  readingKind = "ignore"
	readingReport  readingKind = "report"
	readingForeign readingKind = "foreign"
)

type pageMessageReading struct {
	Kind    readingKind
	Message hostBridgePageMessage
	Why     string
	Version int
}

var validPageKinds = map[string]bool{
	"hello":      true,
	"ready":      true,
	"appearance": true,
	"bye":        true,
	"pointer":    true,
	"route":      true,
	"signedOut":  true,
}

func isValidAppearance(v string) bool {
	return v == "system" || v == "light" || v == "dark"
}

func isValidRouteEntry(v string) bool {
	return v == "push" || v == "replace"
}

func isSafeBridgeInt(v any) (int64, bool) {
	switch n := v.(type) {
	case float64:
		if n < 0 || n > float64(hostBridgeMaxSequence) || n != float64(int64(n)) {
			return 0, false
		}
		return int64(n), true
	case int64:
		if n < 0 || n > hostBridgeMaxSequence {
			return 0, false
		}
		return n, true
	case int:
		if n < 0 || int64(n) > hostBridgeMaxSequence {
			return 0, false
		}
		return int64(n), true
	case json.Number:
		i, err := n.Int64()
		if err != nil || i < 0 || i > hostBridgeMaxSequence {
			return 0, false
		}
		return i, true
	default:
		return 0, false
	}
}

func isFiniteLength(v any) (float64, bool) {
	var f float64
	switch n := v.(type) {
	case float64:
		f = n
	case int:
		f = float64(n)
	case int64:
		f = float64(n)
	case json.Number:
		parsed, err := n.Float64()
		if err != nil {
			return 0, false
		}
		f = parsed
	default:
		return 0, false
	}
	if f < 0 || f > hostBridgeMaxLength {
		return 0, false
	}
	return f, true
}

func parseBridgeRect(v any) (*hostBridgeRect, bool) {
	m, ok := v.(map[string]any)
	if !ok || len(m) != 4 {
		return nil, false
	}
	x, okX := isFiniteLength(m["x"])
	y, okY := isFiniteLength(m["y"])
	w, okW := isFiniteLength(m["width"])
	h, okH := isFiniteLength(m["height"])
	if !okX || !okY || !okW || !okH {
		return nil, false
	}
	return &hostBridgeRect{X: x, Y: y, Width: w, Height: h}, true
}

// isHostBridgeRouteKey validates ERNDL-1474 route keys: plain absolute path with optional query,
// at most 2048 code points, no // prefix, no \, #, or ASCII control characters, and no . or .. segments.
func isHostBridgeRouteKey(key string) bool {
	if key == "" || utf8.RuneCountInString(key) > hostBridgeKeyMax {
		return false
	}
	if !strings.HasPrefix(key, "/") || strings.HasPrefix(key, "//") {
		return false
	}
	for i := 0; i < len(key); i++ {
		b := key[i]
		if b == '\\' || b == '#' || b < 0x20 || b == 0x7f {
			return false
		}
	}
	pathPart := key
	if idx := strings.IndexByte(key, '?'); idx >= 0 {
		pathPart = key[:idx]
	}
	for _, seg := range strings.Split(pathPart, "/") {
		decoded, err := url.PathUnescape(seg)
		if err != nil {
			return false
		}
		if decoded == "." || decoded == ".." || strings.ContainsRune(decoded, '\\') {
			return false
		}
	}
	return true
}

// readHostBridgePageMessage parses and validates a page->host message at the trust boundary.
func readHostBridgePageMessage(raw any) pageMessageReading {
	m, ok := raw.(map[string]any)
	if !ok || m == nil {
		return pageMessageReading{Kind: readingIgnore}
	}
	verVal, hasVer := m["version"]
	if !hasVer {
		return pageMessageReading{Kind: readingIgnore}
	}
	ver, okVer := isSafeBridgeInt(verVal)
	if !okVer {
		if kind, _ := m["kind"].(string); kind == "hello" {
			// Non-integer version is ignored unless integer.
		}
		return pageMessageReading{Kind: readingIgnore}
	}
	if ver != hostBridgeVersion {
		if kind, _ := m["kind"].(string); kind == "hello" {
			return pageMessageReading{Kind: readingForeign, Version: int(ver)}
		}
		return pageMessageReading{Kind: readingIgnore}
	}
	kind, okKind := m["kind"].(string)
	if !okKind || !validPageKinds[kind] {
		return pageMessageReading{Kind: readingIgnore}
	}

	msg := hostBridgePageMessage{Kind: kind, Version: hostBridgeVersion}
	switch kind {
	case "hello":
		if len(m) != 3 {
			return pageMessageReading{Kind: readingReport, Why: "hello requires exact fields (kind, version, appearance)"}
		}
		app, ok := m["appearance"].(string)
		if !ok || !isValidAppearance(app) {
			return pageMessageReading{Kind: readingReport, Why: "/appearance: invalid appearance"}
		}
		msg.Appearance = app
	case "ready", "signedOut":
		if len(m) != 3 {
			return pageMessageReading{Kind: readingReport, Why: fmt.Sprintf("%s requires exact fields (kind, version, sequence)", kind)}
		}
		seq, ok := isSafeBridgeInt(m["sequence"])
		if !ok {
			return pageMessageReading{Kind: readingReport, Why: "/sequence: invalid sequence"}
		}
		msg.Sequence = seq
	case "appearance":
		if len(m) != 3 {
			return pageMessageReading{Kind: readingReport, Why: "appearance requires exact fields (kind, version, preference)"}
		}
		pref, ok := m["preference"].(string)
		if !ok || !isValidAppearance(pref) {
			return pageMessageReading{Kind: readingReport, Why: "/preference: invalid preference"}
		}
		msg.Preference = pref
	case "bye":
		if len(m) != 2 {
			return pageMessageReading{Kind: readingReport, Why: "bye requires exact fields (kind, version)"}
		}
	case "pointer":
		if len(m) != 5 {
			return pageMessageReading{Kind: readingReport, Why: "pointer requires exact fields (kind, version, sequence, ask, control)"}
		}
		seq, okSeq := isSafeBridgeInt(m["sequence"])
		ask, okAsk := isSafeBridgeInt(m["ask"])
		if !okSeq || !okAsk {
			return pageMessageReading{Kind: readingReport, Why: "/sequence|/ask: invalid integer"}
		}
		ctrlRaw, exists := m["control"]
		if !exists {
			return pageMessageReading{Kind: readingReport, Why: "/control: missing"}
		}
		var ctrl *hostBridgeRect
		if ctrlRaw != nil {
			parsed, okRect := parseBridgeRect(ctrlRaw)
			if !okRect {
				return pageMessageReading{Kind: readingReport, Why: "/control: invalid rect"}
			}
			ctrl = parsed
		}
		msg.Sequence = seq
		msg.Ask = ask
		msg.Control = ctrl
	case "route":
		if len(m) != 5 {
			return pageMessageReading{Kind: readingReport, Why: "route requires exact fields (kind, version, key, title, entry)"}
		}
		key, okKey := m["key"].(string)
		title, okTitle := m["title"].(string)
		entry, okEntry := m["entry"].(string)
		if !okKey || !isHostBridgeRouteKey(key) {
			return pageMessageReading{Kind: readingReport, Why: "/key: invalid route key"}
		}
		if !okTitle || utf8.RuneCountInString(title) > hostBridgeTitleMax {
			return pageMessageReading{Kind: readingReport, Why: "/title: invalid route title"}
		}
		if !okEntry || !isValidRouteEntry(entry) {
			return pageMessageReading{Kind: readingReport, Why: "/entry: invalid route entry"}
		}
		msg.Key = key
		msg.Title = title
		msg.Entry = entry
	}
	return pageMessageReading{Kind: readingTake, Message: msg}
}

type hostBridgeSession struct {
	mu           sync.Mutex
	sequence     int64
	latestHello  int64
	covered      bool
	signedOut    bool
	foreign      bool
	appearance   string
	routeKey     string
	routeTitle   string
	capabilities []string
	values       hostBridgeValues
}

func newDefaultHostBridgeValues(titlebarHeight float64) hostBridgeValues {
	if titlebarHeight <= 0 {
		titlebarHeight = 42
	}
	return hostBridgeValues{
		Insets: hostBridgeInsets{Top: titlebarHeight},
		TitlebarArea: hostBridgeRect{
			X:      78,
			Y:      0,
			Width:  1200,
			Height: titlebarHeight,
		},
		Regions: []hostBridgeRegion{
			{ID: "window-controls", X: 14, Y: 14, Width: 56, Height: 14},
		},
	}
}

func newHostBridgeSession(titlebarHeight float64, capabilities []string) *hostBridgeSession {
	caps := append([]string(nil), capabilities...)
	return &hostBridgeSession{
		covered:      true,
		appearance:   "system",
		capabilities: caps,
		values:       newDefaultHostBridgeValues(titlebarHeight),
	}
}

func (s *hostBridgeSession) handleRaw(raw any) (reply any, becameReady bool, reading pageMessageReading) {
	reading = readHostBridgePageMessage(raw)
	s.mu.Lock()
	defer s.mu.Unlock()
	switch reading.Kind {
	case readingForeign:
		s.foreign = true
		s.covered = true
		return nil, false, reading
	case readingIgnore, readingReport:
		return nil, false, reading
	}
	msg := reading.Message
	switch msg.Kind {
	case "hello":
		s.foreign = false
		s.signedOut = false
		s.covered = true
		s.appearance = msg.Appearance
		s.sequence++
		s.latestHello = s.sequence
		return hostBridgeHelloMsg{
			Kind:         "hello",
			Version:      hostBridgeVersion,
			Sequence:     s.sequence,
			Values:       s.values,
			Capabilities: append([]string(nil), s.capabilities...),
		}, false, reading
	case "ready":
		if !s.foreign && s.latestHello > 0 && msg.Sequence >= s.latestHello {
			wasCovered := s.covered
			s.covered = false
			s.signedOut = false
			becameReady = wasCovered
		}
	case "signedOut":
		if !s.foreign && s.latestHello > 0 && msg.Sequence >= s.latestHello {
			s.signedOut = true
			s.covered = true
		}
	case "appearance":
		s.appearance = msg.Preference
	case "route":
		s.routeKey = msg.Key
		s.routeTitle = msg.Title
	case "bye":
		s.covered = true
	}
	return nil, becameReady, reading
}

func (s *hostBridgeSession) updateValues(vals hostBridgeValues) hostBridgeValuesMsg {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sequence++
	s.values = vals
	return hostBridgeValuesMsg{
		Kind:     "values",
		Version:  hostBridgeVersion,
		Sequence: s.sequence,
		Values:   vals,
	}
}

func (s *hostBridgeSession) isReady() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.covered && !s.foreign
}

func (s *hostBridgeSession) setCovered(covered bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.covered = covered
}

func (s *hostBridgeSession) currentAppearance() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.appearance == "" {
		return "system"
	}
	return s.appearance
}

func (s *hostBridgeSession) currentValues() hostBridgeValues {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.values
}

type titleBarPayload struct {
	Height         float64 `json:"height"`
	Left           float64 `json:"left"`
	Right          float64 `json:"right"`
	Bottom         float64 `json:"bottom"`
	ControlsLeft   float64 `json:"controlsLeft"`
	ControlsRight  float64 `json:"controlsRight"`
	ViewportWidth  float64 `json:"viewportWidth"`
	ViewportHeight float64 `json:"viewportHeight"`
}

func clampBridgeLength(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > hostBridgeMaxLength {
		return hostBridgeMaxLength
	}
	return v
}

func hostBridgeValuesFromTitleBar(tb titleBarPayload) hostBridgeValues {
	h := clampBridgeLength(tb.Height)
	left := clampBridgeLength(tb.Left)
	right := clampBridgeLength(tb.Right)
	bottom := clampBridgeLength(tb.Bottom)
	ctrlLeft := clampBridgeLength(tb.ControlsLeft)
	ctrlRight := clampBridgeLength(tb.ControlsRight)
	vw := clampBridgeLength(tb.ViewportWidth)

	areaWidth := clampBridgeLength(vw - left - right)
	if vw == 0 {
		areaWidth = 0
	}
	regionHeight := bottom
	if h > regionHeight {
		regionHeight = h
	}
	var regions []hostBridgeRegion
	if left > 0 {
		rw := left - ctrlLeft
		if rw < 0 {
			rw = left
		}
		regions = append(regions, hostBridgeRegion{
			ID:     "window-controls",
			X:      ctrlLeft,
			Y:      0,
			Width:  clampBridgeLength(rw),
			Height: regionHeight,
		})
	}
	if right > 0 {
		rw := right - ctrlRight
		if rw < 0 {
			rw = right
		}
		rx := clampBridgeLength(vw - right)
		regions = append(regions, hostBridgeRegion{
			ID:     "window-controls-right",
			X:      rx,
			Y:      0,
			Width:  clampBridgeLength(rw),
			Height: regionHeight,
		})
	}
	return hostBridgeValues{
		Insets: hostBridgeInsets{
			Top:   h,
			Left:  left,
			Right: right,
		},
		TitlebarArea: hostBridgeRect{
			X:      left,
			Y:      0,
			Width:  areaWidth,
			Height: h,
		},
		Regions: regions,
	}
}

func themeSourceForAppearance(appearance string) mygo.ThemeSource {
	switch strings.ToLower(strings.TrimSpace(appearance)) {
	case "dark":
		return mygo.ThemeDark
	case "light":
		return mygo.ThemeLight
	default:
		return mygo.ThemeSystem
	}
}

func isColorDark(c color.NRGBA) bool {
	if c.A == 0 {
		return false
	}
	luma := 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
	return luma < 128
}

func themeSourceForColor(c color.NRGBA, ok bool) mygo.ThemeSource {
	if !ok {
		return mygo.ThemeSystem
	}
	if isColorDark(c) {
		return mygo.ThemeDark
	}
	return mygo.ThemeLight
}

type desktopRecoveryState struct {
	mu                  sync.Mutex
	autoReloadAttempted bool
	showingCover        bool
}

func (r *desktopRecoveryState) startMainLoad() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.showingCover = false
}

func (r *desktopRecoveryState) onReady() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.autoReloadAttempted = false
	r.showingCover = false
}

// onCrash records a renderer termination and reports whether a single automatic
// reload should be attempted before falling back to the recovery cover.
func (r *desktopRecoveryState) onCrash() (autoReload bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.autoReloadAttempted {
		r.autoReloadAttempted = true
		r.showingCover = false
		return true
	}
	r.showingCover = true
	return false
}

func (r *desktopRecoveryState) onLoadFailed() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.showingCover = true
}

func (r *desktopRecoveryState) isShowingCover() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.showingCover
}

func buildDesktopCoverHTML(kind, title, detail, reloadURL string) string {
	safeKind := html.EscapeString(strings.TrimSpace(kind))
	safeTitle := html.EscapeString(strings.TrimSpace(title))
	if safeTitle == "" {
		safeTitle = "PiG Roam"
	}
	safeDetail := html.EscapeString(strings.TrimSpace(detail))
	safeURL := html.EscapeString(strings.TrimSpace(reloadURL))
	if safeURL == "" {
		safeURL = "/"
	}
	return fmt.Sprintf(`<!doctype html>
<html lang="en" data-desktop-cover="%s">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>%s</title>
<style>
:root{color-scheme:light dark;--bg:#f8f8f8;--card:#fff;--fg:#111827;--muted:#52525b;--border:#e4e4e7;--accent:#0f766e;--on-accent:#fff}
@media (prefers-color-scheme:dark){:root{--bg:#101c1a;--card:#152522;--fg:#f4f4f5;--muted:#a1a1aa;--border:#243834;--accent:#14b8a6;--on-accent:#06201d}}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;padding:24px;background:var(--bg);color:var(--fg);font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif}
main{max-width:440px;width:100%%;background:var(--card);border:1px solid var(--border);border-radius:14px;padding:24px;box-shadow:0 12px 32px rgba(0,0,0,.12)}
h1{margin:0 0 8px;font-size:18px;font-weight:650}
p{margin:0 0 18px;font-size:14px;line-height:1.5;color:var(--muted)}
a.reload{display:inline-flex;align-items:center;justify-content:center;padding:9px 16px;border-radius:9px;background:var(--accent);color:var(--on-accent);font-size:13.5px;font-weight:600;text-decoration:none}
a.reload:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
</style>
</head>
<body>
<main role="alert">
  <h1>%s</h1>
  <p>%s</p>
  <a class="reload" href="%s">Reload PiG Roam</a>
</main>
</body>
</html>`, safeKind, safeTitle, safeTitle, safeDetail, safeURL)
}

// hostBridgePreloadScript installs the ERNDL-1474 host-bridge v1 transport shim on the
// allowed origin only, forwarding window.webkit.messageHandlers.piHost.postMessage into
// mygo.call("piHost.Message", ...) and dispatching host events as CustomEvent("pi-host").
func hostBridgePreloadScript(allowedOrigin string) string {
	originJSON, _ := json.Marshal(allowedOrigin)
	return fmt.Sprintf(`(() => {
  if (window.location.origin !== %s) return;
  if (!window.mygo || typeof window.mygo.call !== "function") return;
  const applyHostValuesCSS = (vals) => {
    const root = document.documentElement;
    if (!root || !vals) return;
    const ta = vals.titlebarArea || {};
    const ins = vals.insets || {};
    root.style.setProperty("--titlebar-area-x", (Number(ta.x) || 0) + "px");
    root.style.setProperty("--titlebar-area-y", (Number(ta.y) || 0) + "px");
    root.style.setProperty("--titlebar-area-width", (Number(ta.width) || 0) + "px");
    root.style.setProperty("--titlebar-area-height", (Number(ta.height) || 0) + "px");
    root.style.setProperty("--safe-area-inset-top", (Number(ins.top) || 0) + "px");
    root.style.setProperty("--safe-area-inset-right", (Number(ins.right) || 0) + "px");
    root.style.setProperty("--safe-area-inset-bottom", (Number(ins.bottom) || 0) + "px");
    root.style.setProperty("--safe-area-inset-left", (Number(ins.left) || 0) + "px");
  };
  if (!window.webkit) window.webkit = {};
  if (!window.webkit.messageHandlers) window.webkit.messageHandlers = {};
  if (!window.webkit.messageHandlers.piHost) {
    window.webkit.messageHandlers.piHost = {
      postMessage(msg) {
        void window.mygo.call("piHost.Message", msg).catch(() => {});
      }
    };
  }
  if (!window.__pigRoamHostBridgeBound) {
    window.__pigRoamHostBridgeBound = true;
    window.mygo.on("pi-host", (msg) => {
      if (msg && (msg.kind === "values" || msg.kind === "hello") && msg.values) {
        applyHostValuesCSS(msg.values);
      }
      window.dispatchEvent(new CustomEvent("pi-host", { detail: msg }));
    });
    window.mygo.on("mygo:title-bar", (tb) => {
      const left = Number(tb && tb.left) || 0;
      const right = Number(tb && tb.right) || 0;
      const height = Number(tb && tb.height) || 0;
      const vw = Number(window.innerWidth) || 0;
      const vh = Number(window.innerHeight) || 0;
      applyHostValuesCSS({
        insets: { top: height, left, right, bottom: 0 },
        titlebarArea: { x: left, y: 0, width: Math.max(0, vw - left - right), height },
      });
      void window.mygo.call("piHost.TitleBar", {
        height,
        left,
        right,
        bottom: Number(tb && tb.bottom) || 0,
        controlsLeft: Number(tb && tb.controlsLeft) || 0,
        controlsRight: Number(tb && tb.controlsRight) || 0,
        viewportWidth: vw,
        viewportHeight: vh,
      }).catch(() => {});
    });
  }
})();`, string(originJSON))
}

var piHostBridgeEvent = mygo.NewEvent[any](hostBridgeChannel)

type piHostService struct {
	onMessage  func(win *mygo.Window, raw any)
	onTitleBar func(win *mygo.Window, tb titleBarPayload)
}

func (p *piHostService) Message(ctx context.Context, raw any) {
	if p.onMessage == nil {
		return
	}
	win := mygo.CallerWindow(ctx)
	p.onMessage(win, raw)
}

func (p *piHostService) TitleBar(ctx context.Context, tb titleBarPayload) {
	if p.onTitleBar == nil {
		return
	}
	win := mygo.CallerWindow(ctx)
	p.onTitleBar(win, tb)
}
