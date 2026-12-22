package signin

import (
	"encoding/json"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	chordhttp "github.com/Pi-in-Go/PiG/chord/nextnode/http"
	"strings"
)

const linkStylesheetCSS = `/* The page's UI font as the page sets it (src/web/page.css): Inter, served by the base, over the brand's serif. */
:root { --semantic-font-family-ui: "Inter Variable", var(--primitive-font-family-sans-serif); }
body {
	margin: 0;
	min-block-size: 100dvh;
	display: grid;
	place-items: center;
	background: var(--semantic-color-background-canvas);
	color: var(--semantic-color-text-primary);
	font: var(--semantic-typography-ui-primary);
}
main {
	box-sizing: border-box;
	inline-size: min(100%, var(--semantic-dimension-size-max-width-modal));
	padding: var(--semantic-dimension-space-gap-large);
}
form { display: flex; flex-direction: column; gap: var(--semantic-dimension-space-gap-small); }
[hidden] { display: none !important; }
label { font: var(--semantic-typography-ui-label); }
.hint { margin: 0; font: var(--semantic-typography-ui-secondary); color: var(--semantic-color-text-secondary); }
input, button {
	box-sizing: border-box;
	min-block-size: var(--semantic-dimension-size-x-large);
	border-radius: var(--semantic-dimension-radius-small);
	font: var(--semantic-typography-ui-primary);
	padding-inline: var(--semantic-dimension-space-control-padding-inline-small);
}
input {
	inline-size: 100%;
	background: var(--semantic-color-background-fill-secondary);
	border: var(--semantic-dimension-border-width-default) solid var(--semantic-color-border-edge);
	color: var(--semantic-color-text-primary);
}
button {
	margin-block-start: var(--semantic-dimension-space-gap-small);
	border: 0;
	box-shadow: inset 0 0 0 var(--semantic-dimension-border-width-default) var(--semantic-color-border-edge);
	background: var(--semantic-color-background-fill-primary);
	color: var(--semantic-color-text-on-primary-fill);
	cursor: pointer;
}
button:hover:not(:disabled) { background: var(--semantic-color-background-fill-primary-hover); }
button:disabled { cursor: not-allowed; opacity: var(--semantic-number-opacity-disabled); }
`

// LinkPage renders the owner link redemption HTML page with CSP nonce.
// Upstream: apps/p4/plugins/sign-in/link-page.ts:21-29.
func LinkPage(path, nonce string) string {
	storageJSON, _ := json.Marshal(base.SignInStorage)
	linkUsedJSON, _ := json.Marshal(EnglishMessages[MsgLinkUsed])
	script := append(preludeScript(path),
		"const done = (answer) => { if (answer?.token) localStorage.setItem("+string(storageJSON)+", answer.token);",
		"  if (answer?.open) location.replace(answer.open);",
		"  else status.textContent = "+string(linkUsedJSON)+"; };",
		`const form = document.getElementById('owner');
const input = document.getElementById('ownerLink');
function offerLink() {
  status.textContent = 'Verify this server before signing in: ' + location.origin;
  form.hidden = false;
}
if (token) post({ token }).then(done);
else if (window.top === window) offerLink();
else status.textContent = 'Open PiG Roam directly to sign in.';
form.addEventListener('submit', async (event) => {
  event.preventDefault();
  let link;
  try { link = new URL(input.value.trim()); } catch {}
  input.value = '';
  if (!link || !['http:', 'https:'].includes(link.protocol) || link.pathname !== location.pathname ||
      link.username || link.password || link.search || !/^#[A-Za-z0-9_-]{43}$/.test(link.hash)) {
    status.textContent = 'Paste the complete owner link for ' + location.origin;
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
	body := `<p id="status" role="status">` + EnglishMessages[MsgSigningIn] + `</p>
<form id="owner" hidden autocomplete="off">
  <label for="ownerLink">One-time owner link from <code>pig-roam owner-link</code></label>
  <input id="ownerLink" type="password" required autocomplete="off" spellcheck="false" autocapitalize="none">
  <button type="submit">Sign in</button>
</form>`
	return renderLinkPage(nonce, body, script)
}

// InviteLinkPage renders the invite link redemption HTML page with CSP nonce.
// Upstream: apps/p4/plugins/sign-in/link-page.ts:37-65.
func InviteLinkPage(path, nonce string) string {
	storageJSON, _ := json.Marshal(base.SignInStorage)
	refusalsJSON, _ := json.Marshal(map[string]string{
		"invalid":   EnglishMessages[MsgRefusedInvalid],
		"expired":   EnglishMessages[MsgRefusedExpired],
		"gone":      EnglishMessages[MsgRefusedGone],
		"inviter":   EnglishMessages[MsgRefusedInviter],
		"guestsOut": EnglishMessages[MsgRefusedGuestsOut],
		"groupGone": EnglishMessages[MsgRefusedGroupGone],
	})
	linkFailedJSON, _ := json.Marshal(EnglishMessages[MsgLinkFailed])
	body := strings.Join([]string{
		"<p id=status>" + EnglishMessages[MsgSigningIn] + "</p>",
		"<form id=join hidden>",
		"<label for=name>" + EnglishMessages[MsgYourName] + "</label>",
		"<input id=name name=name required maxlength=200 autocomplete=name>",
		"<p class=hint>" + EnglishMessages[MsgYourNameHint] + "</p>",
		"<button type=submit>" + EnglishMessages[MsgJoin] + "</button>",
		"</form>",
	}, "\n")
	script := append(preludeScript(path),
		"const kept = localStorage.getItem("+string(storageJSON)+");",
		"if (kept) headers.authorization = 'Bearer ' + kept;",
		"const form = document.getElementById('join');",
		"const name = document.getElementById('name');",
		"const done = (answer) => { if (answer?.token) localStorage.setItem("+string(storageJSON)+", answer.token);",
		"  if (answer?.open) { location.replace(answer.open); return; }",
		"  if (answer?.ask) { status.hidden = true; form.hidden = false; name.value = answer.ask.note; name.focus();",
		"    form.querySelector('button').disabled = false; return; }",
		"  const refusals = "+string(refusalsJSON)+";",
		"  form.hidden = true; status.hidden = false;",
		"  status.textContent = refusals[answer?.refused] ?? "+string(linkFailedJSON)+"; };",
		"form.addEventListener('submit', (event) => { event.preventDefault();",
		"  const typed = name.value.trim(); if (typed === '') return;",
		"  form.querySelector('button').disabled = true; post({ token, name: typed }).then(done); });",
		"post({ token }).then(done);",
	)
	return renderLinkPage(nonce, body, script)
}

func preludeScript(path string) []string {
	pathJSON, _ := json.Marshal(path)
	return []string{
		"const token = location.hash.slice(1); history.replaceState(null, '', location.pathname);",
		"const status = document.getElementById('status');",
		"const headers = { 'content-type': 'application/json' };",
		"const post = (body) => fetch(" + string(pathJSON) + ", { method: 'POST', headers, redirect: 'error', body: JSON.stringify(body) })",
		"  .then((r) => r.ok || r.status === 403 ? r.json().catch(() => undefined) : undefined, () => undefined);",
	}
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
		"  send({ kind: 'hello', version: 1, appearance: 'system' });",
		"  after2(() => { rendered = true; maybeReady(); });",
		"})();",
	}
	lines := []string{
		"<!doctype html>",
		`<html lang="en">`,
		`<meta charset="utf-8">`,
		`<meta name="viewport" content="width=device-width, initial-scale=1">`,
		"<title>PiG Roam</title>",
		`<link rel="stylesheet" href="/fonts/inter/index.css">`,
		`<link rel="stylesheet" href="/tokens.css">`,
		`<link rel="stylesheet" href="link.css">`,
		"<main>" + body + "</main>",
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
