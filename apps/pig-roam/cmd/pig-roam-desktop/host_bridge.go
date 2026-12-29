//go:build !ios && !android

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"image/color"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/hostbridge"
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
	Insets                 hostBridgeInsets   `json:"insets"`
	TitlebarArea           hostBridgeRect     `json:"titlebarArea"`
	TitlebarAreaInsetRight *float64           `json:"titlebarAreaInsetRight,omitempty"`
	Regions                []hostBridgeRegion `json:"regions"`
	LinkBase               string             `json:"linkBase,omitempty"`
}

func fromHostBridgeValues(v hostbridge.Values) hostBridgeValues {
	regions := make([]hostBridgeRegion, len(v.Regions))
	for i, r := range v.Regions {
		regions[i] = hostBridgeRegion{
			ID:     r.ID,
			X:      r.X,
			Y:      r.Y,
			Width:  r.Width,
			Height: r.Height,
		}
	}
	var insetRight *float64
	if v.TitlebarAreaInsetRight != nil {
		val := *v.TitlebarAreaInsetRight
		insetRight = &val
	}
	linkBase := ""
	if v.LinkBase != nil {
		linkBase = *v.LinkBase
	}
	return hostBridgeValues{
		Insets: hostBridgeInsets{
			Top:    v.Insets.Top,
			Right:  v.Insets.Right,
			Bottom: v.Insets.Bottom,
			Left:   v.Insets.Left,
		},
		TitlebarArea: hostBridgeRect{
			X:      v.TitlebarArea.X,
			Y:      v.TitlebarArea.Y,
			Width:  v.TitlebarArea.Width,
			Height: v.TitlebarArea.Height,
		},
		TitlebarAreaInsetRight: insetRight,
		Regions:                regions,
		LinkBase:               linkBase,
	}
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
	mu                  sync.Mutex
	sequence            int64
	latestHello         int64
	covered             bool
	signedOut           bool
	foreign             bool
	appearance          string
	routeKey            string
	routeTitle          string
	lastPointerAsk      int64
	lastPointerDrag     bool
	capabilities        []string
	values              hostBridgeValues
	nonFullscreenValues hostBridgeValues
}

func cloneBridgeValues(vals hostBridgeValues) hostBridgeValues {
	out := vals
	if vals.TitlebarAreaInsetRight != nil {
		v := *vals.TitlebarAreaInsetRight
		out.TitlebarAreaInsetRight = &v
	}
	if vals.Regions != nil {
		out.Regions = append([]hostBridgeRegion(nil), vals.Regions...)
	}
	return out
}

func defaultHostBridgeValuesForPlatform(goos string, titlebarHeight, viewportWidth float64) hostBridgeValues {
	return fromHostBridgeValues(hostbridge.DefaultTitlebarValues(goos, titlebarHeight, viewportWidth))
}

func newDefaultHostBridgeValues(titlebarHeight float64) hostBridgeValues {
	return defaultHostBridgeValuesForPlatform(runtime.GOOS, titlebarHeight, 1360)
}

func newHostBridgeSession(titlebarHeight float64, capabilities []string) *hostBridgeSession {
	caps := append([]string(nil), capabilities...)
	defaults := newDefaultHostBridgeValues(titlebarHeight)
	return &hostBridgeSession{
		covered:             true,
		appearance:          "system",
		capabilities:        caps,
		values:              cloneBridgeValues(defaults),
		nonFullscreenValues: cloneBridgeValues(defaults),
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
	case "pointer":
		if !s.foreign && s.latestHello > 0 && msg.Sequence >= s.latestHello {
			s.lastPointerAsk = msg.Ask
			s.lastPointerDrag = msg.Control == nil
		}
	case "route":
		s.routeKey = msg.Key
		s.routeTitle = msg.Title
	case "bye":
		s.covered = true
	}
	return nil, becameReady, reading
}

func (s *hostBridgeSession) canDragFromLastPointer() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastPointerAsk > 0 && s.lastPointerDrag
}

func (s *hostBridgeSession) hasLastPointer() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastPointerAsk > 0
}

func (s *hostBridgeSession) updateValues(vals hostBridgeValues) hostBridgeValuesMsg {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sequence++
	cloned := cloneBridgeValues(vals)
	s.values = cloneBridgeValues(cloned)
	s.nonFullscreenValues = cloneBridgeValues(cloned)
	return hostBridgeValuesMsg{
		Kind:     "values",
		Version:  hostBridgeVersion,
		Sequence: s.sequence,
		Values:   cloned,
	}
}

// updateTitleBarValues applies title-bar payload metrics. While fullScreen is
// true, it preserves the non-fullscreen baseline for restore on fullscreen exit
// and keeps active emitted values zeroed.
func (s *hostBridgeSession) updateTitleBarValues(fullScreen bool, tb titleBarPayload) hostBridgeValuesMsg {
	incoming := hostBridgeValuesFromTitleBar(tb)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sequence++
	active := incoming
	if fullScreen {
		active = hostBridgeValuesFromTitleBar(titleBarPayload{ViewportWidth: tb.ViewportWidth})
	} else {
		s.nonFullscreenValues = cloneBridgeValues(incoming)
	}
	s.values = cloneBridgeValues(active)
	return hostBridgeValuesMsg{
		Kind:     "values",
		Version:  hostBridgeVersion,
		Sequence: s.sequence,
		Values:   cloneBridgeValues(active),
	}
}

// resizeAndSnapshot recomputes active titlebar width & right-side control
// bounds atomically under s.mu while keeping nonFullscreenValues intact across
// fullscreen transitions.
func (s *hostBridgeSession) resizeAndSnapshot(fullScreen bool, cw float64) hostBridgeValuesMsg {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sequence++
	if fullScreen {
		fsVals := hostBridgeValuesFromTitleBar(titleBarPayload{ViewportWidth: cw})
		s.values = cloneBridgeValues(fsVals)
		return hostBridgeValuesMsg{
			Kind:     "values",
			Version:  hostBridgeVersion,
			Sequence: s.sequence,
			Values:   cloneBridgeValues(fsVals),
		}
	}
	vals := cloneBridgeValues(s.nonFullscreenValues)
	if cw > 0 {
		var right float64
		if vals.TitlebarAreaInsetRight != nil {
			right = *vals.TitlebarAreaInsetRight
		}
		vals.TitlebarArea.Width = clampBridgeLength(cw - vals.TitlebarArea.X - right)
		for i := range vals.Regions {
			if vals.Regions[i].ID == "window-controls-right" && right > 0 {
				vals.Regions[i].X = clampBridgeLength(cw - right)
			}
		}
	}
	s.values = cloneBridgeValues(vals)
	s.nonFullscreenValues = cloneBridgeValues(vals)
	return hostBridgeValuesMsg{
		Kind:     "values",
		Version:  hostBridgeVersion,
		Sequence: s.sequence,
		Values:   cloneBridgeValues(vals),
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
	return cloneBridgeValues(s.values)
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
	if v < 0 {
		return 0
	}
	if v > hostBridgeMaxLength {
		return hostBridgeMaxLength
	}
	return v
}

func hostBridgeValuesFromTitleBar(tb titleBarPayload) hostBridgeValues {
	return fromHostBridgeValues(hostbridge.ValuesFromTitlebarMetrics(hostbridge.TitlebarMetrics{
		Height:        tb.Height,
		Left:          tb.Left,
		Right:         tb.Right,
		Bottom:        tb.Bottom,
		ControlsLeft:  tb.ControlsLeft,
		ControlsRight: tb.ControlsRight,
		ViewportWidth: tb.ViewportWidth,
	}))
}

// setThemeSource leaves a source that is already set alone: macOS reports a change for each time it is set, at once and
// from within the call, and the app sets the source when it hears of one.
func setThemeSource(theme interface {
	Source() mygo.ThemeSource
	SetSource(mygo.ThemeSource)
}, src mygo.ThemeSource) {
	if theme.Source() != src {
		theme.SetSource(src)
	}
}

// postAsApp posts JSON to the app's own server under the app's sign-in.
func postAsApp(url string, token *string, body []byte) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != nil {
		req.Header.Set("Authorization", "Bearer "+*token)
	}
	return (&http.Client{Timeout: 5 * time.Second}).Do(req)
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
	link := fmt.Sprintf(`<a class="reload" href="%s">Reload PiG Roam</a>`, safeURL)
	if kind == setupCover {
		link = ""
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
  %s
</main>
</body>
</html>`, safeKind, safeTitle, safeTitle, safeDetail, link)
}

// hostBridgePreloadScript installs the ERNDL-1474 / ERNDL-1209 host-bridge v1 transport shim
// on the allowed origin only, forwarding window.webkit.messageHandlers.piHost.postMessage into
// mygo.call("piHost.Message", ...), propagating `--titlebar-area-*` / `--safe-area-inset-*`,
// handling `--app-region: drag` double-click zoom fallbacks, and dispatching host events as
// CustomEvent("pi-host").
// signInScript signs a window of the app in before its page asks for anything: once for each window, so that a person who
// signs out there, or signs in with another link, is not signed in over.
func signInScript(allowedOrigin, token string) string {
	originJSON, _ := json.Marshal(allowedOrigin)
	tokenJSON, _ := json.Marshal(token)
	return fmt.Sprintf(`(() => {
  if (window.location.origin !== %s || window.top !== window || sessionStorage.getItem("pig-roam.app")) return;
  sessionStorage.setItem("pig-roam.app", "1");
  localStorage.setItem("p4.sign-in", %s);
})();
`, originJSON, tokenJSON)
}

func hostBridgePreloadScript(allowedOrigin string) string {
	return hostBridgePreloadScriptForPlatform(allowedOrigin, runtime.GOOS)
}

func hostBridgePreloadScriptForPlatform(allowedOrigin, goos string) string {
	originJSON, _ := json.Marshal(allowedOrigin)
	interactiveJSON, _ := json.Marshal(hostbridge.InteractiveSelector)
	defaultRightInset := 0.0
	if strings.EqualFold(goos, "windows") {
		defaultRightInset = hostbridge.DefaultWindowsCaptionWidth
	}
	defaultHeight := hostbridge.DefaultDesktopTitlebarHeight
	return fmt.Sprintf(`(() => {
  if (window.location.origin !== %s) return;
  if (!window.mygo || typeof window.mygo.call !== "function") return;
  const INTERACTIVE = %s;
  const DEFAULT_RIGHT_INSET = %g;
  const DEFAULT_HEIGHT = %g;
  const readAppRegion = (el) => {
    if (!(el instanceof Element)) return "";
    for (let node = el; node; node = node.parentElement) {
      const wk = getComputedStyle(node).getPropertyValue("-webkit-app-region").trim();
      if (wk === "drag" || wk === "no-drag") return wk;
      const inlineCustom = node.style ? node.style.getPropertyValue("--app-region").trim() : "";
      if (inlineCustom === "drag" || inlineCustom === "no-drag") return inlineCustom;
    }
    const custom = getComputedStyle(el).getPropertyValue("--app-region").trim();
    if (custom === "drag" || custom === "no-drag") return custom;
    return "";
  };
  const isDragRegionTarget = (el) => {
    if (!(el instanceof Element)) return false;
    if (el.closest(INTERACTIVE)) return false;
    return readAppRegion(el) === "drag";
  };
  let pendingHostValues = null;
  let flushHostValuesBound = false;
  const flushPendingHostValues = () => {
    if (!pendingHostValues || !document.documentElement) return;
    const vals = pendingHostValues;
    pendingHostValues = null;
    applyHostValuesCSS(vals);
  };
  const applyHostValuesCSS = (vals) => {
    if (!vals) return;
    const root = document.documentElement;
    if (!root) {
      pendingHostValues = vals;
      if (!flushHostValuesBound) {
        flushHostValuesBound = true;
        document.addEventListener("readystatechange", flushPendingHostValues);
        document.addEventListener("DOMContentLoaded", flushPendingHostValues, { once: true });
      }
      return;
    }
    pendingHostValues = null;
    const ta = vals.titlebarArea || {};
    const ins = vals.insets || {};
    const x = Number(ta.x) || 0;
    const hasInsetRight = typeof vals.titlebarAreaInsetRight === "number" && Number.isFinite(vals.titlebarAreaInsetRight);
    const widthCSS = hasInsetRight
      ? ("calc(100vw - " + x + "px - " + vals.titlebarAreaInsetRight + "px)")
      : ((Number(ta.width) || 0) + "px");
    root.style.setProperty("--titlebar-area-x", x + "px");
    root.style.setProperty("--titlebar-area-y", (Number(ta.y) || 0) + "px");
    root.style.setProperty("--titlebar-area-width", widthCSS);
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
  window.pigRoamSignIn = () => window.mygo.call("piHost.SignIn");
  if (!window.__pigRoamHostBridgeBound) {
    window.__pigRoamHostBridgeBound = true;
    let mygoHandledDblClick = false;
    window.addEventListener("mousedown", (e) => {
      mygoHandledDblClick = e.button === 0 && e.detail === 2 && e.defaultPrevented;
    }, true);
    window.addEventListener("dblclick", (e) => {
      if (e.button !== 0 || e.defaultPrevented || mygoHandledDblClick) {
        mygoHandledDblClick = false;
        return;
      }
      mygoHandledDblClick = false;
      if (!isDragRegionTarget(e.target)) return;
      e.preventDefault();
      void window.mygo.call("piHost.DoubleClickZoom").catch(() => {});
    }, true);
    window.mygo.on("pi-host", (msg) => {
      if (msg && (msg.kind === "values" || msg.kind === "hello") && msg.values) {
        applyHostValuesCSS(msg.values);
      }
      window.dispatchEvent(new CustomEvent("pi-host", { detail: msg }));
    });
    let receivedTitleBar = false;
    const seedFromMyGoTitleBarVars = () => {
      if (receivedTitleBar) return;
      const root = document.documentElement;
      const cs = root && typeof getComputedStyle === "function" ? getComputedStyle(root) : null;
      const rawRight = cs ? parseFloat(cs.getPropertyValue("--mygo-titlebar-inset-right")) : NaN;
      const rawLeft = cs ? parseFloat(cs.getPropertyValue("--mygo-titlebar-inset-left")) : NaN;
      const rawHeight = cs ? parseFloat(cs.getPropertyValue("--mygo-titlebar-height")) : NaN;
      const right = Number.isFinite(rawRight) && rawRight > 0 ? rawRight : DEFAULT_RIGHT_INSET;
      const left = Number.isFinite(rawLeft) && rawLeft >= 0 ? rawLeft : 0;
      const height = Number.isFinite(rawHeight) && rawHeight > 0 ? rawHeight : DEFAULT_HEIGHT;
      if (right <= 0 && left <= 0 && height <= 0) return;
      applyHostValuesCSS({
        insets: { top: height, left: 0, right: 0, bottom: 0 },
        titlebarArea: { x: left, y: 0, width: Math.max(0, (Number(window.innerWidth) || 0) - left - right), height },
        titlebarAreaInsetRight: right,
      });
    };
    window.mygo.on("mygo:title-bar", (tb) => {
      receivedTitleBar = true;
      const left = Number(tb && tb.left) || 0;
      const right = Math.max(Number(tb && tb.right) || 0, Number(tb && tb.controlsRight) || 0);
      const height = Number(tb && tb.height) || 0;
      const vw = Number(window.innerWidth) || 0;
      const vh = Number(window.innerHeight) || 0;
      applyHostValuesCSS({
        insets: { top: height, left: 0, right: 0, bottom: 0 },
        titlebarArea: { x: left, y: 0, width: Math.max(0, vw - left - right), height },
        titlebarAreaInsetRight: right,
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
    if (document.documentElement) {
      seedFromMyGoTitleBarVars();
    } else {
      document.addEventListener("DOMContentLoaded", seedFromMyGoTitleBarVars, { once: true });
    }
  }
})();`, string(originJSON), string(interactiveJSON), defaultRightInset, defaultHeight)
}

var piHostBridgeEvent = mygo.NewEvent[any](hostBridgeChannel)

type piHostService struct {
	onSignIn      func(ctx context.Context) (string, error)
	onMessage     func(win *mygo.Window, raw any)
	onTitleBar    func(win *mygo.Window, tb titleBarPayload)
	onDoubleClick func(win *mygo.Window)
}

func (p *piHostService) Message(ctx context.Context, raw any) {
	if p.onMessage == nil {
		return
	}
	win := mygo.CallerWindow(ctx)
	p.onMessage(win, raw)
}

// SignIn answers the signed-out page's button: whoever sits at the app is its owner, as at each start of it.
func (p *piHostService) SignIn(ctx context.Context) (string, error) {
	if p.onSignIn == nil {
		return "", errors.New("this window can't sign in")
	}
	return p.onSignIn(ctx)
}

func (p *piHostService) TitleBar(ctx context.Context, tb titleBarPayload) {
	if p.onTitleBar == nil {
		return
	}
	win := mygo.CallerWindow(ctx)
	p.onTitleBar(win, tb)
}

func (p *piHostService) DoubleClickZoom(ctx context.Context) {
	if p.onDoubleClick == nil {
		return
	}
	win := mygo.CallerWindow(ctx)
	p.onDoubleClick(win)
}
