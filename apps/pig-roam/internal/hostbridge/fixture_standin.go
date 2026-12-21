package hostbridge

import (
	"encoding/json"
	"net/url"
)

// StandInNextRoute is the route targeted by the signed-in stand-in page's link.
// Upstream: apps/p4/plugins/host-bridge/spec/fixture/stand-in.ts (`NEXT`).
const StandInNextRoute = "/stand-in/next"

// StandInPropertyEntry maps a JSON display key in `[data-stand-in-values]` to its CSS custom property.
// Upstream: apps/p4/plugins/host-bridge/spec/fixture/stand-in.ts (`PROPERTIES`).
type StandInPropertyEntry struct {
	Key      string
	Property string
}

// StandInProperties lists the exact mapping used by stand-in.ts when serializing values into
// `[data-stand-in-values]`.
var StandInProperties = []StandInPropertyEntry{
	{Key: "insetTop", Property: "--safe-area-inset-top"},
	{Key: "insetRight", Property: "--safe-area-inset-right"},
	{Key: "insetBottom", Property: "--safe-area-inset-bottom"},
	{Key: "insetLeft", Property: "--safe-area-inset-left"},
	{Key: "titlebarX", Property: "--titlebar-area-x"},
	{Key: "titlebarY", Property: "--titlebar-area-y"},
	{Key: "titlebarWidth", Property: "--titlebar-area-width"},
	{Key: "titlebarHeight", Property: "--titlebar-area-height"},
}

// LinkClickEvent models the mouse click properties inspected by stand-in.ts before intercepting
// client-side navigation.
type LinkClickEvent struct {
	DefaultPrevented bool
	Button           int
	MetaKey          bool
	CtrlKey          bool
	ShiftKey         bool
	AltKey           bool
}

// StandInPage models the signed-in stand-in fixture page (`spec/fixture/stand-in.ts`):
// it mirrors `:root` safe-area CSS custom properties into formatted JSON text and maintains the
// `[data-stand-in-link]` href and client-side click handling.
// Upstream: apps/p4/plugins/host-bridge/spec/fixture/stand-in.ts.
type StandInPage struct {
	Style    *CSSStyleMap
	LinkHref string
	History  HistoryDriver
}

// NewStandInPage initializes a StandInPage with default href `/stand-in/next`.
func NewStandInPage(history HistoryDriver) *StandInPage {
	return &StandInPage{
		Style:    NewCSSStyleMap(),
		LinkHref: StandInNextRoute,
		History:  history,
	}
}

// ApplyValues applies host values to the page's `:root` custom properties.
func (p *StandInPage) ApplyValues(values Values) {
	ApplySafeAreas(p.Style, values)
}

// SetLinkBase updates the stand-in link href according to the checked link base.
// Upstream: apps/p4/plugins/host-bridge/spec/fixture/stand-in.ts (`(base) => link.setAttribute(...)`).
func (p *StandInPage) SetLinkBase(base *string) {
	if base == nil || *base == "" {
		p.LinkHref = StandInNextRoute
		return
	}
	p.LinkHref = *base + StandInNextRoute
}

// ShownValuesJSON returns the JSON text rendered inside `[data-stand-in-values]`.
// Upstream: apps/p4/plugins/host-bridge/spec/fixture/stand-in.ts (`show`).
func (p *StandInPage) ShownValuesJSON() string {
	m := make(map[string]string, len(StandInProperties))
	for _, entry := range StandInProperties {
		m[entry.Key] = p.Style.GetPropertyValue(entry.Property)
	}
	raw, _ := json.MarshalIndent(m, "", " ")
	return string(raw)
}

// HandleLinkClick handles a click on `[data-stand-in-link]`. Plain primary clicks without
// modifiers push StandInNextRoute via History and return true (prevented); modified or secondary
// clicks return false so the browser follows LinkHref.
// Upstream: apps/p4/plugins/host-bridge/spec/fixture/stand-in.ts.
func (p *StandInPage) HandleLinkClick(ev LinkClickEvent) bool {
	if ev.DefaultPrevented || ev.Button != 0 || ev.MetaKey || ev.CtrlKey || ev.ShiftKey || ev.AltKey {
		return false
	}
	Navigate(p.History, StandInNextRoute)
	return true
}

// StandInHTML returns the static markup shell matching `spec/fixture/stand-in.html` (CSP-clean,
// zero inline style attributes).
func StandInHTML() string {
	return `<!doctype html>
<html lang="en">
	<head>
		<meta charset="utf-8" />
		<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover" />
		<meta name="color-scheme" content="light dark" />
		<title>Pi stand-in</title>
		<style>
			html {
				color-scheme: light dark;
				background: light-dark(#f8f8f8, #161616);
				color: light-dark(#1a1a1a, #f2f2f2);
				font: 14px system-ui, sans-serif;
			}
			body { margin: 0; }
			.bar {
				--app-region: drag;
				position: fixed;
				top: var(--titlebar-area-y, 0px);
				left: var(--titlebar-area-x, 0px);
				width: var(--titlebar-area-width, 100%);
				height: max(44px, var(--titlebar-area-height, 44px));
				display: flex;
				gap: 8px;
				align-items: center;
				box-sizing: border-box;
				border-bottom: 1px solid GrayText;
			}
			.main {
				padding: calc(var(--safe-area-inset-top, 44px) + 8px) calc(var(--safe-area-inset-right, 0px) + 8px)
					calc(var(--safe-area-inset-bottom, env(safe-area-inset-bottom, 0px)) + 8px)
					calc(var(--safe-area-inset-left, 0px) + 8px);
			}
		</style>
	</head>
	<body>
		<div id="root"></div>
		<script src="stand-in.js"></script>
	</body>
</html>`
}

// StandInSignedOutPage models the signed-out stand-in fixture page
// (`spec/fixture/stand-in-signed-out.ts`), supporting `?render=held` deferral and the minimal
// signed-out handshake (`signedOut` response when host advertises `signIn`).
// Upstream: apps/p4/plugins/host-bridge/spec/fixture/stand-in-signed-out.ts.
type StandInSignedOutPage struct {
	Held     bool
	Rendered bool
	BodyHTML string
}

const signedOutBodyMarkup = `<main class="signed-out"><h1>Signed out</h1><p>Open a sign-in link to use Pi here.</p></main>`

// NewStandInSignedOutPage constructs a StandInSignedOutPage from its query string (e.g.
// "?render=held"). When render is not held, DOMContentLoaded renders immediately on Load.
func NewStandInSignedOutPage(rawQuery string) *StandInSignedOutPage {
	q := rawQuery
	if len(q) > 0 && q[0] == '?' {
		q = q[1:]
	}
	params, _ := url.ParseQuery(q)
	held := params.Get("render") == "held"
	return &StandInSignedOutPage{Held: held}
}

// OnDOMContentLoaded renders the signed-out body unless `?render=held` deferred rendering.
func (p *StandInSignedOutPage) OnDOMContentLoaded() {
	if !p.Held {
		p.Render()
	}
}

// Render populates the signed-out view (equivalent to calling `window.__render()` when held).
func (p *StandInSignedOutPage) Render() {
	p.Rendered = true
	p.BodyHTML = signedOutBodyMarkup
}

// StandInSignedOutHTML returns the static markup shell matching `spec/fixture/stand-in-signed-out.html`
// (CSP-clean, zero inline style attributes).
func StandInSignedOutHTML() string {
	return `<!doctype html>
<html lang="en">
	<head>
		<meta charset="utf-8" />
		<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover" />
		<meta name="color-scheme" content="light dark" />
		<title>Pi stand-in, signed out</title>
		<style>
			html {
				color-scheme: light dark;
				background: light-dark(#f8f8f8, #161616);
				color: light-dark(#1a1a1a, #f2f2f2);
				font: 14px system-ui, sans-serif;
			}
			body { margin: 0; }
			.signed-out {
				min-height: 100vh;
				display: grid;
				place-content: center;
				text-align: center;
			}
		</style>
		<script src="stand-in-signed-out.js"></script>
	</head>
	<body>
		<div id="root"></div>
	</body>
</html>`
}
