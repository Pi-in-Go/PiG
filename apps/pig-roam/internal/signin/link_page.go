package signin

import (
	"context"
	"encoding/json"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	chordhttp "github.com/Pi-in-Go/PiG/chord/nextnode/http"
	"net/http"
	"strings"
)

// The colours, type and radii are the page's own (/tokens.css); the measures are upstream's tokens of the same use.
const linkStylesheetCSS = `body {
	min-block-size: 100dvh;
	block-size: auto;
	overflow: auto;
	display: grid;
	place-items: center;
}
html { overflow: auto; }
main {
	box-sizing: border-box;
	inline-size: min(100%, 48rem);
	padding: 1.5rem;
	overflow-wrap: anywhere;
	user-select: text;
	-webkit-user-select: text;
}
form, #app, #still { display: flex; flex-direction: column; gap: .5rem; }
[hidden] { display: none !important; }
h1 { margin: 0 0 .5rem; font: var(--semantic-typography-heading-app-4); }
form p, #still p { margin: 0; }
label { margin-block-start: .5rem; font: var(--semantic-typography-ui-label); }
.hint { font: var(--semantic-typography-ui-secondary); color: var(--semantic-color-text-secondary); }
#address { font-weight: 600; }
input, button, #open {
	box-sizing: border-box;
	min-block-size: var(--semantic-dimension-size-x-large);
	border-radius: var(--semantic-dimension-radius-small);
	font: var(--semantic-typography-ui-primary);
	padding-inline: .5rem;
}
input {
	inline-size: 100%;
	background: var(--semantic-color-background-secondary);
	border: 1px solid var(--semantic-color-border-secondary);
	color: var(--semantic-color-text-primary);
}
button, #open {
	margin-block-start: .5rem;
	border: 0;
	background: var(--accent);
	color: var(--on-accent);
	cursor: pointer;
}
#open { display: flex; align-items: center; justify-content: center; text-decoration: none; }
#open:hover, button:hover:not(:disabled) { background: color-mix(in srgb, var(--accent) 90%, #000); }
button:disabled { cursor: not-allowed; opacity: .4; }
`

func scriptText(text string) string {
	quoted, _ := json.Marshal(text)
	return string(quoted)
}

// LinkPage renders the owner link's page with the response's nonce: with a link it signs in, without one it says how to.
// Upstream: apps/p4/plugins/sign-in/link-page.ts:21-29 and apps/p4/src/web/signed-out.tsx.
func LinkPage(path, nonce string) string {
	script := append(preludeScript(path),
		`const form = document.getElementById('owner');
const input = document.getElementById('ownerLink');
const app = document.getElementById('app');
const offer = () => { status.hidden = true; form.hidden = typeof window.pigRoamSignIn === 'function'; app.hidden = !form.hidden; };
app.querySelector('button').addEventListener('click', async (event) => {
  const button = event.currentTarget;
  button.disabled = true;
  try { done({ token: await window.pigRoamSignIn(), open: '/' }); }
  catch { say(`+scriptText(EnglishMessages[MsgLinkFailed])+`); button.disabled = false; }
});
const say = (text) => { status.textContent = text; status.hidden = false; };
const done = (answer) => {
  if (answer?.token) localStorage.setItem(storage, answer.token);
  if (answer?.open) { location.replace(answer.open); return; }
  say(answer === undefined ? `+scriptText(EnglishMessages[MsgLinkFailed])+` : `+scriptText(EnglishMessages[MsgLinkUsed])+`);
  still(answer);
};
// A link opened over this page changes only the address's fragment: nothing would load by itself.
window.addEventListener('hashchange', () => location.reload());
if (token) post({ token }).then(done);
else if (window.top !== window) say('Open PiG Roam directly to sign in.');
else if (kept) post({ token: '' }).then((answer) => { if (answer?.signedIn) { status.hidden = true; still(answer); } else offer(); });
else offer();
form.addEventListener('submit', async (event) => {
  event.preventDefault();
  let link;
  try { link = new URL(input.value.trim()); } catch {}
  input.value = '';
  const ownerPaths = ['/_pig-roam/sign-in/owner/', '/_pi-roam/sign-in/owner/', '/_p4/sign-in/owner/'];
  if (!link || !['http:', 'https:'].includes(link.protocol) ||
      (link.pathname !== location.pathname && !ownerPaths.includes(link.pathname)) ||
      link.username || link.password || link.search || !/^#[A-Za-z0-9_-]{43}$/.test(link.hash)) {
    say('Paste the complete owner link for ' + location.origin);
    return;
  }
  // The CLI may print a loopback address. Never visit it or forward
  // credentials to it; redeem at the origin the user already selected.
  form.hidden = true;
  const answer = await post({ token: link.hash.slice(1) });
  done(answer);
  if (!answer?.open) form.hidden = false;
});`,
	)
	body := `<div id="app" hidden>
  <h1>` + EnglishMessages[MsgSignedOut] + `</h1>
  <button type="button">Sign in</button>
</div>
<form id="owner" hidden autocomplete="off">
  <h1>` + EnglishMessages[MsgSignedOut] + `</h1>
  <p>` + EnglishMessages[MsgSignInHere] + `</p>
  <p>` + strings.Replace(EnglishMessages[MsgOwnerLinkHint], "pig-roam owner-link", "<code>pig-roam owner-link</code>", 1) + `</p>
  <label for="ownerLink">Owner link</label>
  <input id="ownerLink" type="password" required autocomplete="off" spellcheck="false" autocapitalize="none">
  <button type="submit">Sign in</button>
</form>`
	return renderLinkPage(nonce, body, script)
}

// InviteLinkPage renders the invite link redemption HTML page with CSP nonce.
// Upstream: apps/p4/plugins/sign-in/link-page.ts:37-65.
func InviteLinkPage(path, nonce string) string {
	refusalsJSON, _ := json.Marshal(map[string]string{
		"invalid":   EnglishMessages[MsgRefusedInvalid],
		"expired":   EnglishMessages[MsgRefusedExpired],
		"gone":      EnglishMessages[MsgRefusedGone],
		"inviter":   EnglishMessages[MsgRefusedInviter],
		"guestsOut": EnglishMessages[MsgRefusedGuestsOut],
		"groupGone": EnglishMessages[MsgRefusedGroupGone],
	})
	body := strings.Join([]string{
		"<form id=join hidden>",
		"<label for=name>" + EnglishMessages[MsgYourName] + "</label>",
		"<input id=name name=name required maxlength=200 autocomplete=name>",
		"<p class=hint>" + EnglishMessages[MsgYourNameHint] + "</p>",
		"<button type=submit>" + EnglishMessages[MsgJoin] + "</button>",
		"</form>",
	}, "\n")
	script := append(preludeScript(path),
		"const form = document.getElementById('join');",
		"const name = document.getElementById('name');",
		"const done = (answer) => { if (answer?.token) localStorage.setItem(storage, answer.token);",
		"  if (answer?.open) { location.replace(answer.open); return; }",
		"  if (answer?.ask) { status.hidden = true; form.hidden = false; name.value = answer.ask.note; name.focus();",
		"    form.querySelector('button').disabled = false; return; }",
		"  const refusals = "+string(refusalsJSON)+";",
		"  form.hidden = true; status.hidden = false;",
		"  status.textContent = refusals[answer?.refused] ?? "+scriptText(EnglishMessages[MsgLinkFailed])+"; still(answer); };",
		"form.addEventListener('submit', (event) => { event.preventDefault();",
		"  const typed = name.value.trim(); if (typed === '') return;",
		"  form.querySelector('button').disabled = true; post({ token, name: typed }).then(done); });",
		"post({ token }).then(done);",
	)
	return renderLinkPage(nonce, body, script)
}

func preludeScript(path string) []string {
	return []string{
		"const token = location.hash.slice(1); history.replaceState(null, '', location.pathname);",
		"const status = document.getElementById('status');",
		"const headers = { 'content-type': 'application/json' };",
		"const storage = " + scriptText(base.SignInStorage) + ";",
		"const kept = localStorage.getItem(storage);",
		"if (kept) headers.authorization = 'Bearer ' + kept;",
		"const still = (answer) => { if (typeof answer?.signedIn !== 'string' || answer.signedIn === '') return;",
		"  document.getElementById('who').textContent = answer.signedIn;",
		"  document.getElementById('address').textContent = location.host;",
		"  document.getElementById('still').hidden = false; };",
		"const post = (body) => fetch(" + scriptText(path) + ", { method: 'POST', headers, redirect: 'error', body: JSON.stringify(body) })",
		"  .then((r) => r.ok || r.status === 403 ? r.json().catch(() => undefined) : undefined, () => undefined);",
	}
}

// slotted is a message with element, which the page's script fills with text, in its slot.
func slotted(key, element string) string {
	return strings.Replace(EnglishMessages[key], "{0}", element, 1)
}

func renderLinkPage(nonce, body string, script []string) string {
	// ERNDL-1474 signed-out page host-bridge handshake: speaks hello/signedOut/ready/bye
	// when hosted in an app channel or cross-origin parent advertising signIn capability.
	signedOutBridge := []string{
		"(() => {",
		"  const ch = window.webkit?.messageHandlers?.piHost ?? window.chrome?.webview;",
		"  let par = null;",
		"  if (!ch && window.parent !== window) { try { void window.parent.location.href; } catch { par = window.parent; } }",
		"  if (!ch && !par) return;",
		"  let origin, port, hidden = false, seq = 0, rendered = false, settled = false, owed = false;",
		"  const send = (m) => { if (ch) ch.postMessage(m); else if (par && (origin || m.kind === 'hello')) par.postMessage({ channel: 'pi-host', message: m }, origin || '*'); };",
		"  const maybeReady = () => { if (!owed || !settled || !rendered) return; owed = false; send({ kind: 'ready', version: 1, sequence: seq }); };",
		"  const after2 = (fn) => requestAnimationFrame(() => setTimeout(() => requestAnimationFrame(() => setTimeout(fn, 0)), 0));",
		"  const onMsg = (v, org, ports) => {",
		"    if (hidden || !v || typeof v !== 'object' || v.version !== 1) return;",
		"    if (v.kind === 'hello' && Number.isSafeInteger(v.sequence) && v.sequence >= 0 && Array.isArray(v.capabilities) && v.capabilities.length <= 16) {",
		"      if (org) origin = org;",
		"      if (ports && ports.length === 1) { port?.close?.(); port = ports[0]; }",
		"      if (v.sequence > seq) seq = v.sequence;",
		"      if (v.capabilities.includes('signIn')) send({ kind: 'signedOut', version: 1, sequence: v.sequence });",
		"      owed = true; settled = false; after2(() => { settled = true; maybeReady(); });",
		"    } else if (v.kind === 'values' && Number.isSafeInteger(v.sequence) && v.sequence > seq) { seq = v.sequence; }",
		"  };",
		"  if (ch) window.addEventListener('pi-host', (e) => onMsg(e.detail));",
		"  else window.addEventListener('message', (e) => { if (e.source === par && (!origin || e.origin === origin) && e.data?.channel === 'pi-host') onMsg(e.data.message, e.origin, e.ports); });",
		"  window.addEventListener('pagehide', () => { hidden = true; owed = false; const bye = { kind: 'bye', version: 1 }; if (ch) ch.postMessage(bye); else port?.postMessage({ channel: 'pi-host', message: bye }); });",
		"  send({ kind: 'hello', version: 1, appearance: document.documentElement.dataset.colorScheme ?? 'system' });",
		"  after2(() => { rendered = true; maybeReady(); });",
		"})();",
	}
	lines := []string{
		"<!doctype html>",
		`<html lang="en">`,
		`<meta charset="utf-8">`,
		`<meta name="viewport" content="width=device-width, initial-scale=1">`,
		"<title>PiG Roam</title>",
		`<link rel="icon" type="image/png" href="/logo.png">`,
		`<script nonce="` + nonce + `">(() => { let choice; try { choice = localStorage.getItem("pig-roam.theme"); } catch {}`,
		`  const root = document.documentElement; if (choice === "light" || choice === "dark") root.dataset.colorScheme = choice;`,
		`  const device = matchMedia("(prefers-color-scheme: dark)"), show = () => { root.dataset.theme = root.dataset.colorScheme ?? (device.matches ? "dark" : "light"); };`,
		`  show(); device.addEventListener("change", show); })();</script>`,
		`<link rel="stylesheet" href="/fonts/niphra.css">`,
		`<link rel="stylesheet" href="/tokens.css">`,
		`<link rel="stylesheet" href="link.css">`,
		"<main>",
		`<p id="status" role="status">` + EnglishMessages[MsgSigningIn] + `</p>`,
		`<div id="still" hidden>`,
		"<p>" + slotted(MsgStillSignedIn, `<strong id="who"></strong>`) + "</p>",
		"<p>" + slotted(MsgNextTime, `<a id="address" href="/"></a>`) + "</p>",
		`<a id="open" href="/">` + EnglishMessages[MsgContinue] + "</a>",
		"</div>",
		body,
		"</main>",
		`<script nonce="` + nonce + `">`,
	}
	lines = append(lines, signedOutBridge...)
	lines = append(lines, script...)
	lines = append(lines, "</script>")
	return strings.Join(lines, "\n")
}

// LinkStylesheetResponse returns the link.css Chord HttpResponse.
func LinkStylesheetResponse() chordhttp.HttpResponse {
	data := []byte(linkStylesheetCSS)
	size := int64(len(data))
	return chordhttp.HttpResponse{
		Kind:   chordhttp.KindBytes,
		Mime:   "text/css; charset=utf-8",
		Size:   &size,
		Inline: true,
		Headers: []chordhttp.ResponseHeader{
			chordhttp.HeaderOf("Cache-Control", "public, max-age=86400"),
		},
		Read: func(offset int64, length int, _ host.Ctx) ([]byte, error) {
			if offset >= int64(len(data)) {
				return nil, nil
			}
			end := offset + int64(length)
			if end > int64(len(data)) {
				end = int64(len(data))
			}
			return data[offset:end], nil
		},
	}
}

// LinkAnswer returns the JSON response for a redeemed owner/invite link.
func LinkAnswer(open, token string) chordhttp.HttpResponse {
	val := map[string]any{"open": open}
	if token != "" {
		val["token"] = token
	}
	return chordhttp.HttpResponse{
		Kind:  chordhttp.KindJSON,
		Value: val,
	}
}

// SignedInName names the person whom a link's request is signed in as, now; empty for nobody, or a removed person.
type SignedInName func(ctx context.Context, req chordhttp.HttpRequest) string

// linkRefused is a refused link's answer: its reason (an invite's) and, while the browser is still signed in, as whom.
// Upstream: apps/p4/plugins/sign-in/link-page.ts linkRefused.
func linkRefused(signedIn, reason string) chordhttp.HttpResponse {
	value := map[string]any{}
	if reason != "" {
		value["refused"] = reason
	}
	if signedIn != "" {
		value["signedIn"] = signedIn
	}
	return chordhttp.HttpResponse{Kind: chordhttp.KindJSON, Status: http.StatusForbidden, Value: value}
}
