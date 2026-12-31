package runtime

import (
	_ "embed"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"

	nodesurfaces "github.com/Pi-in-Go/PiG/chord/nextnode/surfaces"
)

type webBaseFiles struct {
	Dir       string
	EntryPath string
	APIPath   string
	CSSPath   string
}

func ensureWebBaseFiles(dataDir string) (webBaseFiles, error) {
	dir := filepath.Join(dataDir, "web-base")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return webBaseFiles{}, fmt.Errorf("create web-base dir: %w", err)
	}
	files := webBaseFiles{
		Dir:       dir,
		EntryPath: filepath.Join(dir, "entry.ts"),
		APIPath:   filepath.Join(dir, "pig-roam-web-api.ts"),
		CSSPath:   filepath.Join(dir, "tokens.css"),
	}
	toWrite := []struct {
		path string
		body string
	}{
		{files.CSSPath, roamWebTokensCSS},
		{files.APIPath, roamWebAPITS},
		{files.EntryPath, roamWebEntryTS},
	}
	for _, f := range toWrite {
		if err := writeFileIfChanged(f.path, []byte(f.body), 0o644); err != nil {
			return webBaseFiles{}, fmt.Errorf("write %s: %w", filepath.Base(f.path), err)
		}
	}
	return files, nil
}

func writeFileIfChanged(path string, data []byte, perm os.FileMode) error {
	if existing, err := os.ReadFile(path); err == nil && string(existing) == string(data) {
		return nil
	}
	return os.WriteFile(path, data, perm)
}

func renderRoamWebPage(nonce string, assets nodesurfaces.PageAssets) string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="en"><head>`)
	b.WriteString(`<meta charset="utf-8">`)
	b.WriteString(`<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">`)
	b.WriteString(`<meta name="color-scheme" content="light dark">
<meta name="theme-color" media="(prefers-color-scheme: light)" content="#ffffff">
<meta name="theme-color" media="(prefers-color-scheme: dark)" content="#101c1a">
<script nonce="` + html.EscapeString(nonce) + `">(() => {
  let choice;
  try { choice = localStorage.getItem("pig-roam.theme"); } catch {}
  const root = document.documentElement;
  if (choice !== "light" && choice !== "dark") {
    root.dataset.theme = matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
    return;
  }
  root.dataset.theme = root.dataset.colorScheme = choice;
  const color = document.createElement("meta");
  color.name = "theme-color";
  color.content = choice === "dark" ? "#101c1a" : "#ffffff";
  color.setAttribute("data-chosen-theme-color", "");
  document.head.prepend(color);
})();</script>`)
	b.WriteString(`<title>PiG Roam</title>`)
	b.WriteString(`<link rel="icon" type="image/png" href="/logo.png">`)
	// Beside the bundle: the bundler would take the font files in it for modules.
	b.WriteString(`<link rel="preload" href="/fonts/NiphraSans-latin.woff2" as="font" type="font/woff2" crossorigin>`)
	b.WriteString(`<link rel="stylesheet" href="/fonts/niphra.css">`)
	b.WriteString(`<!-- PiG Brand Tokens: #101c1a / #25c99b -->`)
	b.WriteString(nodesurfaces.PageScripts(assets, nonce))
	b.WriteString(`</head><body><div id="pig-roam-root"></div></body></html>`)
	return b.String()
}

const defaultRoamCoreWebTS = `import { defineFacet } from "@pig-roam/app/v1/web";

export default defineFacet(({ registerView }) => {
	registerView({
		id: "pig-roam-core-status",
		slot: "chrome",
		title: "Runtime Status",
		order: 90,
		render(el, { state }) {
			const active = state.runtime?.chordActive ? "Chord Live" : "Standby";
			const plugins = Array.isArray(state.runtime?.plugins) ? state.runtime.plugins.length : 0;
			const dirty = Array.isArray(state.runtime?.dirtyPlugins) ? state.runtime.dirtyPlugins.length : 0;
			const status = document.createElement("span");
			status.className = "pg-pill pg-pill-accent";
			status.textContent = active;
			const count = document.createElement("span");
			count.className = "pg-pill";
			count.textContent = plugins + " plugins" + (dirty > 0 ? " · " + dirty + " dirty" : "");
			el.replaceChildren(status, count);
		},
	});
});
`

//go:embed roam_theme.css
var roamThemeCSS string

// ThemeCSS is the page's colours, type and radii, for the pages that are shown before a sign-in, without the page's bundle.
func ThemeCSS() string { return roamThemeCSS }

var roamWebTokensCSS = roamThemeCSS + `
@layer roam-legacy {
.pg-shell {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}
.pg-layout-host > .pg-slot-view,
.pg-layout-host .pig-roam-app-frame {
  height: 100% !important;
  min-height: 0;
}
.pg-chrome-host > .pg-slot-view[data-view-id="pig-roam-core-status"] {
  display: none;
}
.pg-chrome {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 8px 14px;
  background: var(--pg-surface);
  border-bottom: 1px solid var(--pg-border);
  min-height: 48px;
  flex-shrink: 0;
}

body.is-desktop-windows,
:root[data-host-shell="windows"] {
  --pi-window-controls-right: 140px;
}

body.is-desktop-windows .pg-chrome,
body.is-desktop-windows .roam-header,
body.is-desktop-windows .topbar,
body.is-desktop-windows .right-tabs,
body.is-desktop-windows .dock-tabs,
:root[data-host-shell="windows"] .pg-chrome,
:root[data-host-shell="windows"] .roam-header,
:root[data-host-shell="windows"] .topbar,
:root[data-host-shell="windows"] .right-tabs,
:root[data-host-shell="windows"] .dock-tabs {
  padding-right: max(
    14px,
    var(--safe-right, 0px),
    calc(100vw - var(--titlebar-area-x, env(titlebar-area-x, 0px)) - var(--titlebar-area-width, env(titlebar-area-width, 100vw))),
    var(--pi-window-controls-right, 140px)
  );
}

.pg-brand {
  display: flex;
  align-items: center;
  gap: 10px;
  font-weight: 700;
  letter-spacing: -0.01em;
}

.pg-brand img {
  width: 24px;
  height: 24px;
  border-radius: 6px;
}

@keyframes pg-logo-spin {
  from { transform: rotate(0deg); }
  to { transform: rotate(360deg); }
}

.pig-roam-brand-mark img.is-spinning,
.pg-brand img.is-spinning {
  animation: pg-logo-spin 520ms cubic-bezier(0.22, 1, 0.36, 1) 1;
}

@media (prefers-reduced-motion: reduce) {
  .pig-roam-brand-mark img.is-spinning,
  .pg-brand img.is-spinning {
    animation: none;
  }
}

.pg-nav {
  display: flex;
  align-items: center;
  gap: 6px;
}

.pg-chrome-slot {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.pg-body {
  display: grid;
  grid-template-columns: 260px minmax(0, 1fr) 320px;
  flex: 1;
  min-height: 0;
  overflow: hidden;
}

.pg-sidebar,
.pg-inspector {
  background: var(--pg-surface);
  display: flex;
  flex-direction: column;
  min-height: 0;
  overflow: auto;
  padding: 12px;
  gap: 12px;
}

.pg-sidebar { border-right: 1px solid var(--pg-border); }
.pg-inspector { border-left: 1px solid var(--pg-border); }

.pg-main {
  display: flex;
  flex-direction: column;
  min-height: 0;
  overflow: hidden;
  background: var(--pg-bg);
}

.pg-slot-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-height: 0;
}

.pg-main-scroll {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.pg-composer-wrap {
  border-top: 1px solid var(--pg-border);
  background: var(--pg-surface);
  padding: 12px 16px;
  flex-shrink: 0;
}

.pg-btn {
  appearance: none;
  border: 1px solid var(--pg-border);
  background: var(--pg-surface-2);
  color: var(--pg-text);
  border-radius: 8px;
  padding: 6px 11px;
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: border-color 120ms ease, background 120ms ease;
}
.pg-btn:hover { border-color: var(--pg-accent); }
.pg-btn-primary {
  background: var(--pg-accent);
  color: var(--pg-accent-fg);
  border-color: transparent;
  font-weight: 600;
}
.pg-btn-active {
  border-color: var(--pg-accent);
  color: var(--pg-accent);
}

.pg-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  background: var(--pg-surface-2);
  border: 1px solid var(--pg-border);
  color: var(--pg-text-muted);
}
.pg-pill-accent {
  color: var(--pg-accent);
  border-color: var(--pg-accent);
}

.pg-card {
  background: var(--pg-surface);
  border: 1px solid var(--pg-border);
  border-radius: var(--pg-radius);
  padding: 12px;
}

.pg-msg {
  padding: 10px 12px;
  border-radius: var(--pg-radius);
  border: 1px solid var(--pg-border);
  background: var(--pg-surface);
  white-space: pre-wrap;
  word-break: break-word;
}
.pg-msg-user {
  background: var(--pg-surface-2);
  border-color: var(--pg-accent);
}

.pg-input,
.pg-textarea,
.pg-select {
  width: 100%;
  background: var(--pg-bg);
  color: var(--pg-text);
  border: 1px solid var(--pg-border);
  border-radius: 8px;
  padding: 8px 10px;
  font: inherit;
}
.pg-textarea {
  resize: vertical;
  min-height: 68px;
}

.pg-pre {
  margin: 0;
  font-family: var(--pg-font-mono);
  font-size: 12px;
  white-space: pre-wrap;
  word-break: break-word;
  background: var(--pg-bg);
  border: 1px solid var(--pg-border);
  border-radius: 8px;
  padding: 10px;
  overflow: auto;
}

.pg-list-item {
  width: 100%;
  text-align: left;
  border: 1px solid transparent;
  background: transparent;
  color: var(--pg-text);
  padding: 7px 9px;
  border-radius: 8px;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.pg-list-item:hover,
.pg-list-item.active {
  background: var(--pg-surface-2);
  border-color: var(--pg-border);
}
.pg-muted { color: var(--pg-text-muted); font-size: 12px; }
@keyframes pg-pulse {
  0%, 100% { opacity: 1; transform: scale(1); }
  50% { opacity: 0.45; transform: scale(0.85); }
}
.pg-prose {
  font-size: 16px;
  line-height: 24px;
  overflow-wrap: anywhere;
}
.pg-prose p {
  margin: 0 0 16px;
  text-wrap: wrap;
}
.pg-prose p:last-child {
  margin-bottom: 0;
}
.pg-prose pre {
  margin: 24px 0;
  padding: 8px 14px;
  border-radius: 8px;
  background: var(--bg-elev);
  border: 0;
  font-family: var(--pg-font-mono);
  font-size: 14px;
  line-height: 20px;
  overflow-x: auto;
}
.pg-prose code {
  font-family: var(--pg-font-mono);
  font-size: 15px;
  line-height: 22.5px;
  background: var(--bg-elev);
  border: 0;
  border-radius: 5px;
  padding: 1px 5px;
}
.pg-prose pre code {
  background: transparent;
  border: 0;
  padding: 0;
  font-size: 14px;
  line-height: 20px;
}
.pg-prose h1, .pg-prose h2, .pg-prose h3, .pg-prose h4 {
  margin: 12px 0 8px;
  line-height: 1.3;
  color: var(--text);
  text-wrap: wrap;
}
.pg-prose h1:first-child, .pg-prose h2:first-child, .pg-prose h3:first-child, .pg-prose h4:first-child {
  margin-top: 0;
}
.pg-prose h2 { font-size: 21px; font-weight: 700; }
.pg-prose h3 { font-size: 18px; font-weight: 700; line-height: 24px; margin: 12px 0 12px; }
.pg-prose h4 { font-size: 17px; font-weight: 600; }
.pg-prose ul, .pg-prose ol {
  margin: 16px 0 24px;
  padding-left: 24px;
  font-size: 16px;
  line-height: 24px;
}
.pg-prose li { margin: 7px 0; }
.pg-prose blockquote {
  margin: 8px 0;
  padding: 4px 12px;
  border-left: 3px solid var(--accent);
  color: var(--text-muted);
  background: var(--bg-elev);
  border-radius: 0 6px 6px 0;
}
.pg-prose a {
  color: var(--accent);
  text-decoration: underline;
}
.pg-code {
  position: relative;
}
.pg-code-copy {
  position: absolute;
  top: 6px;
  right: 8px;
  background: var(--bg);
  color: var(--text-muted);
  border: 1px solid var(--border);
  border-radius: 5px;
  padding: 2px 7px;
  font-size: 10.5px;
  font-weight: 600;
  cursor: pointer;
  line-height: 1.3;
  opacity: 0;
  transition: opacity 120ms ease;
}
.pg-code:hover .pg-code-copy,
.pg-code:focus-within .pg-code-copy {
  opacity: 1;
}
.pg-code-copy:hover {
  color: var(--text);
  border-color: var(--accent);
}
.pg-view-error {
  padding: 10px 12px;
  border-radius: 8px;
  border: 1px solid var(--err);
  background: rgba(244, 148, 140, 0.12);
  color: var(--err);
  font-size: 12.5px;
}
.pg-view-error details {
  margin-top: 6px;
}
.pg-view-error pre {
  margin: 6px 0 0;
  font-family: var(--mono);
  font-size: 11px;
  white-space: pre-wrap;
}
.pig-roam-home-tile {
  transition: border-color 140ms ease, background 140ms ease, transform 140ms ease;
}
.pig-roam-home-tile:hover {
  border-color: var(--accent) !important;
  background: var(--bg-hover) !important;
  transform: translateY(-1px);
}
.pig-roam-recent-row {
  transition: border-color 120ms ease, background 120ms ease;
}
.pig-roam-recent-row:hover {
  border-color: var(--border) !important;
  background: var(--bg-hover) !important;
}
.pg-prose table {
  width: 100%;
  border-collapse: collapse;
  margin: 24px 0 12px;
  font-size: 16px;
  line-height: 24px;
}
.pg-prose th, .pg-prose td {
  border: 0;
  border-bottom: 1px solid var(--border);
  padding: 8px 10px;
  vertical-align: top;
}
.pg-prose th {
  background: transparent;
  font-weight: 600;
  color: var(--text);
}
.pg-prose td[data-align="left"], .pg-prose th[data-align="left"] { text-align: left; }
.pg-prose td[data-align="center"], .pg-prose th[data-align="center"] { text-align: center; }
.pg-prose td[data-align="right"], .pg-prose th[data-align="right"] { text-align: right; }
.pg-prose th:not([data-align]), .pg-prose td:not([data-align]) { text-align: left; }
.pg-prose hr {
  border: 0;
  border-top: 1px solid var(--border);
  margin: 14px 0;
}
.pg-prose del {
  opacity: 0.72;
}
.pg-thought-details {
  align-self: flex-start;
  max-width: 100%;
  font-size: 14px;
  line-height: 20px;
  color: var(--text-muted);
}
.pg-thought-details > summary {
  list-style: none;
  cursor: pointer;
  color: var(--text-muted);
  font-size: 14px;
  line-height: 20px;
  font-weight: 500;
  user-select: none;
}
.pg-thought-details > summary::-webkit-details-marker { display: none; }
.pg-activity-ticker {
  align-self: flex-start;
  width: 100%;
  border: 0;
  background: transparent;
  padding: 0;
}
.pg-activity-ticker > summary {
  list-style: none;
  cursor: pointer;
  font-size: 14px;
  line-height: 20px;
  font-weight: 500;
  color: var(--text-muted);
  display: flex;
  align-items: center;
  gap: 6px;
  width: 100%;
  padding: 2px 0;
  user-select: none;
}
.pg-activity-ticker > summary::-webkit-details-marker { display: none; }
.pg-ticker-icon {
  display: inline-flex;
  flex: none;
  width: 16px;
  height: 16px;
  align-items: center;
  justify-content: center;
  color: var(--text-muted);
}
.pg-ticker-words {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.pg-ticker-failures {
  color: var(--err);
  flex: none;
}
.pg-ticker-chevron {
  display: inline-flex;
  flex: none;
  width: 16px;
  height: 16px;
  align-items: center;
  justify-content: center;
  color: var(--text-muted);
  transition: transform 120ms ease;
}
.pg-activity-ticker[open] > summary .pg-ticker-chevron {
  transform: rotate(180deg);
}
.pg-activity-ticker-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin-top: 6px;
}
.pg-call-card {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding-left: 12px;
  min-width: 0;
}
.pg-call-head {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0;
  font-size: 14px;
  line-height: 20px;
}
.pg-call-words {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-family: var(--pg-font-mono);
  color: var(--text);
}
.pg-call-status {
  flex: none;
  color: var(--text-muted);
  font-size: 13px;
}
.pg-call-card[data-status="error"] .pg-call-status,
.pg-call-card[data-status="interrupted"] .pg-call-status {
  color: var(--err);
}
.pg-call-detail {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}
.pg-call-caption {
  margin: 0;
  color: var(--text-muted);
  font-size: 12px;
  line-height: 16px;
}
.pg-call-snippet {
  margin: 0;
  padding: 8px 10px;
  border-radius: 8px;
  background: var(--bg-elev);
  color: var(--text);
  font-family: var(--pg-font-mono);
  font-size: 12.5px;
  line-height: 1.45;
  max-height: 220px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-word;
}
.pg-call-diff {
  border-radius: 8px;
  background: var(--bg-elev);
  padding: 6px 0;
  font-family: var(--pg-font-mono);
  font-size: 12px;
  line-height: 1.45;
  max-height: 240px;
  overflow: auto;
}
.pg-diff-line {
  display: flex;
  align-items: flex-start;
  padding: 0 10px;
  color: var(--text-muted);
}
.pg-diff-line.add {
  background: var(--diff-add-bg);
  color: var(--diff-add-fg);
}
.pg-diff-line.del {
  background: var(--diff-del-bg);
  color: var(--diff-del-fg);
}
.pg-diff-line.hunk {
  color: var(--diff-hunk-fg);
  font-weight: 600;
}
/* ERNDL-1670..1678 coding cards, CodeBlock, step notes, nested steps, ImageViewer */
.pg-tools-code-section {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}
.pg-tools-code-section[data-tools-code-error] .pg-tools-code-box {
  border-left: 3px solid var(--err);
}
.pg-tools-code-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.pg-tools-code-label {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-muted);
}
.pg-tools-code-box {
  display: flex;
  flex-direction: column;
  border-radius: 8px;
  background: var(--bg-elev);
  border: 1px solid var(--border);
  overflow: hidden;
}
.pg-tools-code-prompt {
  display: block;
  padding: 6px 10px 4px;
  border-bottom: 1px solid var(--border);
  font-family: var(--pg-font-mono);
  font-size: 12px;
  color: var(--text);
  white-space: pre-wrap;
  word-break: break-word;
}
.pg-tools-code-prompt-sign {
  color: var(--accent);
  user-select: none;
}
.pg-tools-code-lines {
  display: block;
  margin: 0;
  padding: 8px 10px;
  font-family: var(--pg-font-mono);
  font-size: 12px;
  line-height: 1.45;
  color: var(--text);
  white-space: pre-wrap;
  word-break: break-word;
  overflow: auto;
}
.pg-tools-code-lines[data-tools-code-state="cut"] {
  max-height: 215px;
}
.pg-tools-code-toggle {
  align-self: flex-start;
  border: 0;
  background: transparent;
  color: var(--accent);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  padding: 2px 0;
}
.pg-tools-command-error {
  margin: 2px 0 0;
  font-size: 12px;
  color: var(--err);
}
.pg-tools-command-spilled,
.pg-step-note {
  margin: 2px 0 0;
  font-size: 12px;
  color: var(--text-muted);
}
.pg-step-failure {
  color: var(--err);
  font-weight: 600;
}
.pg-step-time,
.pg-step-ended {
  color: var(--text-muted);
  font-size: 12px;
}
.pg-nested-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin: 4px 0;
  padding-left: 10px;
  border-left: 2px solid var(--border);
}
.pg-nested-step {
  border-radius: 6px;
  background: var(--bg-panel);
  padding: 4px 8px;
}
.pg-nested-summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  cursor: pointer;
  font-size: 12.5px;
  color: var(--text);
}
.pg-picture-viewer-backdrop {
  position: fixed;
  inset: 0;
  z-index: 1200;
  background: rgba(0, 0, 0, 0.84);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 20px;
}
.pg-picture-viewer-popup {
  position: relative;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  max-width: min(94vw, 1080px);
  max-height: 92dvh;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: 14px;
}
.pg-picture-viewer-img {
  max-width: 100%;
  max-height: 76dvh;
  object-fit: contain;
  border-radius: 8px;
  background: var(--bg);
}
.pg-picture-viewer-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  width: 100%;
  font-size: 12.5px;
  color: var(--text-muted);
}
.pg-picture-viewer-nav {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.pg-transcript-image-btn {
  border: 0;
  padding: 0;
  margin: 0;
  width: 100%;
  height: 100%;
  background: transparent;
  cursor: zoom-in;
  display: block;
}
.pg-composer-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 6px;
}
.pg-composer-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  max-width: 100%;
  padding: 3px 8px;
  border-radius: 8px;
  background: var(--bg-hover);
  border: 1px solid var(--border);
  color: var(--text);
  font-size: 12px;
  line-height: 16px;
}
.pg-composer-chip-label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 240px;
}
.pg-composer-chip-x {
  border: 0;
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
  padding: 0 2px;
  font-size: 13px;
  line-height: 1;
}
.pg-composer-notice {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 7px 10px;
  border-radius: 8px;
  background: rgba(244, 148, 140, 0.14);
  border: 1px solid var(--err);
  color: var(--err);
  font-size: 12.5px;
  line-height: 18px;
}
.pg-user-quote {
  margin: 0 0 6px;
  padding: 4px 10px;
  border-left: 2px solid var(--accent);
  color: var(--text-muted);
  font-size: 13.5px;
  line-height: 1.45;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.pg-skeleton-row {
  height: 14px;
  border-radius: 6px;
  background: var(--bg-elev);
  animation: pg-pulse 1.2s ease-in-out infinite;
}
.pg-rail-row-actions {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  opacity: 0;
  flex-shrink: 0;
  transition: opacity 100ms ease;
}
.pg-rail-row-wrap:hover .pg-rail-row-actions,
.pg-rail-row-wrap:focus-within .pg-rail-row-actions,
.pg-rail-row-wrap[data-pinned="true"] .pg-rail-row-actions {
  opacity: 1;
}
.pg-rail-icon-btn {
  border: 0;
  background: transparent;
  color: var(--text-dim);
  border-radius: 5px;
  padding: 2px 4px;
  font-size: 11px;
  cursor: pointer;
  line-height: 1;
}
.pg-rail-icon-btn:hover {
  background: var(--bg-hover);
  color: var(--text);
}
.pg-rail-icon-btn.pinned {
  color: var(--accent);
}
.pg-rail-icon-btn.danger:hover {
  color: var(--err);
}
.pg-answer-icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 26px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
  padding: 0;
}
.pg-answer-icon-btn:hover {
  background: var(--bg-hover);
  color: var(--text);
}
.pg-marker-row {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 12px;
  color: var(--text-dim);
  margin: 4px 0;
}
.pg-marker-row[data-rules="true"]::before,
.pg-marker-row[data-rules="true"]::after {
  content: "";
  flex: 1;
  height: 1px;
  background: var(--border);
}
.pg-streaming-cursor::after {
  content: "▍";
  display: inline-block;
  margin-left: 2px;
  color: var(--accent);
  animation: pg-pulse 0.9s ease-in-out infinite;
}
.pg-approval-dock {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px 16px;
  border-top: 1px solid var(--border);
  background: var(--bg-elev);
}
.pg-approval-card {
  max-width: 780px;
  width: 100%;
  margin: 0 auto;
  padding: 10px 12px;
  border-radius: 10px;
  border: 1px solid var(--accent);
  background: var(--bg);
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.pg-approval-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.pg-approval-btn {
  border-radius: 7px;
  padding: 4px 10px;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  border: 1px solid var(--border);
  background: var(--bg-elev);
  color: var(--text);
}
.pg-approval-btn-primary {
  background: var(--accent);
  color: var(--on-accent);
  border-color: var(--accent);
}
.pg-approval-btn-danger {
  color: var(--err);
  border-color: var(--err);
}

@media (max-width: 980px) {
  .pg-body { grid-template-columns: 1fr; }
  .pg-sidebar, .pg-inspector { display: none; }
}
@media (width < 48rem) {
  .pg-shell .pig-roam-chrome-bar {
    min-height: 64px !important;
    height: 64px !important;
    padding-left: 12px !important;
    padding-right: 12px !important;
    gap: 6px !important;
  }
  .pg-shell .pig-roam-chrome-bar [data-connection="connected"],
  .pg-shell .pig-roam-chrome-bar [data-pig-roam-apply-pill],
  .pg-shell .pig-roam-chrome-bar [data-pig-roam-inspector-btn],
  .pg-shell .pig-roam-chrome-bar .pig-roam-chrome-toolbar-slot,
  .pg-shell .pig-roam-chrome-bar .pig-roam-mobile-toggle,
  .pg-shell .pig-roam-chrome-bar .pig-roam-breadcrumb > *:not(.pig-roam-session-badge) {
    display: none !important;
  }
  .pg-shell .pig-roam-chrome-bar .pig-roam-breadcrumb {
    display: flex !important;
    flex: 1 !important;
    min-width: 0 !important;
  }
  .pg-shell .pig-roam-chrome-bar .pig-roam-session-badge {
    max-width: 100% !important;
    font-size: 15px !important;
    min-height: 44px !important;
  }
  .pg-shell .pig-roam-chrome-bar nav[aria-label="App switcher"] {
    display: none !important;
  }
  .pg-shell .pig-roam-chrome-bar [data-pig-roam-brand] {
    flex-shrink: 0 !important;
  }
  .pg-shell .pig-roam-chrome-bar [data-pig-roam-brand] span {
    font-size: 14px !important;
  }
  .pg-prose th, .pg-prose td {
    padding: 8px 6px !important;
  }
  .pg-prose th {
    padding-block: 20px !important;
  }
  .pig-roam-session-header {
    padding: 8px 16px 4px !important;
    border-bottom: 0 !important;
  }
  .pig-roam-session-header .pg-mobile-rail-btn {
    display: inline-flex !important;
    width: 32px !important;
    height: 32px !important;
  }
  .pig-roam-session-header [data-pig-roam-pill],
  .pig-roam-session-header [data-pig-roam-inspector-toggle],
  .pig-roam-session-header .pig-roam-transcript-header-ext {
    display: none !important;
  }
  .pg-transcript-timeline {
    padding: 4px 28px 0 !important;
    gap: 16px !important;
  }
  .pg-answer-icon-btn {
    width: 44px !important;
    height: 44px !important;
  }
  .pg-composer-outer {
    padding: 8px 28px 16px !important;
  }
  .pg-composer-box {
    min-height: 82px !important;
    align-items: flex-end !important;
    padding: 12px 14px !important;
  }
  .pg-composer-toolbar {
    flex-wrap: nowrap !important;
    overflow-x: auto !important;
  }
  .pg-composer-toolbar select {
    max-width: 145px !important;
    font-size: 11.5px !important;
    padding: 2px 6px !important;
  }
  .pg-composer-toolbar span {
    display: none !important;
  }
}
.pg-state-box,
.pg-transcript-denied {
  display: flex;
  flex-direction: column;
  gap: 12px;
  inline-size: 100%;
  max-inline-size: 744px;
  margin: 0 auto;
  padding: 24px;
  box-sizing: border-box;
}
.pg-transcript-denied {
  color: var(--text-muted);
  font-size: 14px;
}
.pg-failed-notice {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 8px 12px;
  border-radius: 8px;
  border: 1px solid var(--err);
  background: rgba(244, 148, 140, 0.12);
  color: var(--err);
  font-size: 13px;
}
.pg-failed-notice-detail {
  color: var(--text-muted);
  overflow-wrap: anywhere;
}
.pg-mobile-rail-btn {
  display: none;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
  border: 0;
  border-radius: 8px;
  background: transparent;
  color: var(--text);
  cursor: pointer;
  font-size: 18px;
  flex-shrink: 0;
}
.pg-mobile-rail-btn:hover {
  background: var(--bg-hover);
}
/* Shared Things UI Primitives (upstream apps/p4/plugins/things/) */
.pg-sheet-backdrop {
  position: fixed;
  inset: 0;
  z-index: 60;
  background: rgba(0, 0, 0, 0.55);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
}
.pg-sheet-backdrop[data-narrow="true"] {
  align-items: flex-end;
  padding: 0;
}
.pg-sheet-frame {
  display: flex;
  flex-direction: column;
  gap: 12px;
  background: var(--bg-elev);
  color: var(--text);
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: 16px;
  box-shadow: 0 16px 40px rgba(0, 0, 0, 0.45);
  outline: none;
}
.pg-sheet-frame[data-sheet-frame="modal"] {
  inline-size: min(40rem, 100%);
  max-block-size: 85dvh;
}
.pg-sheet-frame[data-sheet-frame="drawer"] {
  --drawer-top: max(
    var(--safe-area-inset-top, 0px),
    calc(var(--titlebar-area-y, 0px) + var(--titlebar-area-height, 0px))
  );
  inline-size: 100%;
  block-size: calc(100dvh - var(--drawer-top));
  border: none;
  border-radius: 0;
}
.pg-sheet-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-shrink: 0;
}
.pg-sheet-title {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
  color: var(--text);
}
.pg-sheet-close {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border: 0;
  border-radius: 8px;
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
}
.pg-sheet-close:hover {
  background: var(--bg-hover);
  color: var(--text);
}
.pg-sheet-body {
  flex: 1;
  min-block-size: 0;
  overflow: auto;
  margin-inline: -16px;
  padding-inline: 16px;
}
.pg-things-empty {
  margin: auto;
  max-width: 400px;
  width: 100%;
  padding: 28px 16px;
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  gap: 10px;
  color: var(--text-muted);
}
.pg-things-empty-icon {
  color: var(--text-dim);
  display: inline-flex;
  align-items: center;
  justify-content: center;
}
.pg-things-empty-title {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
  color: var(--text);
}
.pg-things-empty-desc {
  margin: 0;
  font-size: 13.5px;
  color: var(--text-muted);
}
.pg-things-rename {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.pg-things-rename-row {
  display: flex;
  align-items: flex-end;
  gap: 8px;
  flex-wrap: wrap;
}
.pg-things-rename-field {
  display: flex;
  flex-direction: column;
  gap: 4px;
  flex: 1;
  min-width: 140px;
}
.pg-things-rename-label {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-muted);
}
.pg-things-rename-input {
  width: 100%;
  box-sizing: border-box;
  padding: 6px 9px;
  border-radius: 7px;
  border: 1px solid var(--border);
  background: var(--bg);
  color: var(--text);
  font-size: 13px;
  outline: none;
}
.pg-things-rename-input:focus {
  border-color: var(--accent);
}
.pg-things-rename-btn {
  padding: 6px 12px;
  border-radius: 7px;
  border: 1px solid var(--border);
  background: var(--bg);
  color: var(--text);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
  flex-shrink: 0;
}
.pg-things-rename-btn:disabled {
  opacity: 0.5;
  cursor: default;
}
.pg-things-error {
  margin: 0;
  color: var(--err);
  font: var(--semantic-typography-ui-secondary, 400 13px/1.4 var(--pg-font-ui, system-ui, sans-serif));
}
.pg-sender-line {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-muted);
  margin-bottom: 2px;
}
.pg-queued-row {
  opacity: 0.68;
}
.pg-queued-footer {
  font-size: 11.5px;
  color: var(--text-dim);
  margin-top: 2px;
}
.pg-rail-level-row {
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 2px 4px;
}
.pg-rail-fold-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--text-dim);
  cursor: pointer;
  padding: 0;
  flex-shrink: 0;
}
.pg-rail-fold-btn:hover {
  background: var(--bg-hover);
  color: var(--text);
}
.pg-rail-plus-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  border: 0;
  border-radius: 5px;
  background: transparent;
  color: var(--text-dim);
  cursor: pointer;
  padding: 0;
  flex-shrink: 0;
}
.pg-rail-plus-btn:hover {
  background: var(--bg-hover);
  color: var(--accent);
}
/* PaneLayout phone chips, pointer drag ghost & drop preview (apps/p4/plugins/layout/pane-chips.module.css:4-38, pane-drag.ts) */
.pg-pane-chips-form {
  flex: 1 1 auto;
  min-block-size: 0;
  min-inline-size: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.pg-pane-chips-bar {
  display: flex;
  flex: none;
  align-items: center;
  gap: 6px;
  overflow-x: auto;
  padding: 4px 8px;
  border-block-end: 1px solid var(--border);
  scrollbar-width: none;
}
.pg-pane-chips-bar::-webkit-scrollbar {
  display: none;
}
.pg-pane-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 9px;
  border-radius: 999px;
  border: 1px solid var(--border);
  background: transparent;
  color: var(--text-muted);
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
  flex-shrink: 0;
}
.pg-pane-chip[data-active] {
  border-color: var(--accent);
  background: var(--accent-soft);
  color: var(--accent);
  font-weight: 600;
}
.pg-pane-chip-btn {
  border: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  cursor: pointer;
  padding: 1px 0;
}
.pg-pane-chip-close {
  border: 0;
  background: transparent;
  color: inherit;
  cursor: pointer;
  padding: 0 2px;
  font-size: 12px;
  line-height: 1;
  opacity: 0.75;
}
.pg-pane-chips-body {
  container-type: inline-size;
  flex: 1 1 auto;
  min-block-size: 0;
  overflow: auto;
  display: flex;
  flex-direction: column;
  touch-action: pan-y pinch-zoom;
  background: var(--bg);
}
.pg-pane-chips-body * {
  touch-action: pan-y pinch-zoom;
}
.pg-pane-ghost {
  position: fixed;
  z-index: 80;
  pointer-events: none;
  padding: 4px 10px;
  border-radius: 999px;
  border: 1px solid var(--accent);
  background: var(--bg-elev);
  color: var(--accent);
  font-size: 12px;
  font-weight: 600;
  box-shadow: 0 6px 20px rgba(0, 0, 0, 0.35);
  transform: translate(10px, 10px);
}
.pg-pane-drop-overlay {
  position: absolute;
  pointer-events: none;
  z-index: 20;
  background: var(--accent-soft);
  border: 2px solid var(--accent);
  border-radius: 6px;
}
.pg-pane-tab-insert {
  width: 2px;
  height: 22px;
  background: var(--accent);
  border-radius: 1px;
  flex-shrink: 0;
}
/* Coding project screen & New project form (apps/p4/plugins/coding/project-screen.tsx, new-project.tsx) */
.pg-project-screen {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 18px 22px;
  max-width: 720px;
}
.pg-project-header {
  display: flex;
  align-items: center;
  gap: 10px;
}
.pg-project-title {
  margin: 0;
  font-size: 20px;
  font-weight: 600;
  color: var(--text);
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.pg-project-folder {
  margin: 0;
  font-size: 13px;
  color: var(--text-muted);
  font-family: var(--mono);
}
.pg-project-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.pg-form-stack {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.pg-form-field {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.pg-form-label {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-muted);
}
.pg-form-input {
  width: 100%;
  box-sizing: border-box;
  padding: 7px 10px;
  border-radius: 7px;
  border: 1px solid var(--border);
  background: var(--bg);
  color: var(--text);
  font-size: 13px;
  outline: none;
}
.pg-form-input:focus {
  border-color: var(--accent);
}
.pg-form-desc {
  font-size: 11.5px;
  color: var(--text-dim);
}
.pg-btn-primary {
  padding: 7px 14px;
  border-radius: 7px;
  border: 0;
  background: var(--accent);
  color: var(--on-accent);
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
}
.pg-btn-primary:disabled {
  opacity: 0.45;
  cursor: default;
}
.pg-btn-secondary {
  padding: 6px 12px;
  border-radius: 7px;
  border: 1px solid var(--border);
  background: var(--bg);
  color: var(--text);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
}
.pg-btn-danger {
  padding: 6px 12px;
  border-radius: 7px;
  border: 1px solid var(--err);
  background: transparent;
  color: var(--err);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
}
.pg-sign-out-error {
  margin: 4px 0 0;
  color: var(--err);
  font-size: 11.5px;
}
.pg-move-dialog {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.pg-move-level {
  display: flex;
  flex-direction: column;
  gap: 6px;
  align-self: stretch;
}
.pg-move-level-bar {
  display: flex;
  align-items: center;
  gap: 6px;
}
.pg-move-rows {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.pg-move-row {
  display: flex;
  align-items: center;
  gap: 6px;
}
.pg-move-destination {
  flex: 1 1 auto;
  justify-content: flex-start;
  text-align: left;
}
.pg-move-confirm {
  align-self: flex-start;
}
.pg-move-report {
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 13px;
  color: var(--text);
}
.pg-move-option {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  color: var(--text);
  cursor: pointer;
}
.pg-move-dialog[data-narrow] li,
.pg-move-dialog[data-narrow] button {
  min-block-size: 48px;
}
.pg-moved-notice {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 12px;
  border-radius: 10px;
  border: 1px solid var(--border);
  background: var(--bg-elev);
  color: var(--text);
  font-size: 13px;
}
[data-things-drop="allowed"] {
  outline: 1px dashed var(--accent);
}
[data-things-drop="refused"] {
  opacity: 0.5;
}
[data-things-drop-over] {
  outline: 2px solid var(--accent);
  background: var(--accent-soft);
}
.pg-transcript-images {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 6px;
  margin-top: 6px;
}
.pg-transcript-images[data-lone="true"] {
  grid-template-columns: minmax(0, 1fr);
}
.pg-transcript-image-cell {
  position: relative;
  overflow: hidden;
  border-radius: 8px;
  background: var(--bg-elev);
  aspect-ratio: 1 / 1;
}
.pg-transcript-images[data-lone="true"] .pg-transcript-image-cell {
  aspect-ratio: auto;
}
.pg-transcript-image-cell img {
  width: 100%;
  height: 100%;
  max-height: 480px;
  object-fit: cover;
  display: block;
}
.pg-transcript-image-overlay {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  background: rgba(0, 0, 0, 0.55);
  color: #fff;
  font-size: 16px;
  font-weight: 600;
}
.pg-transcript-gap {
  text-align: center;
  padding: 8px 0;
  font-size: 12px;
  color: var(--text-muted);
}
.pg-admin-body {
  flex: 1;
  min-height: 0;
  display: flex;
  gap: 12px;
  overflow: hidden;
}
.pg-admin-tree {
  width: 228px;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 10px;
  border: 1px solid var(--border);
  border-radius: 10px;
  background: var(--bg-elev);
  overflow-y: auto;
}
.pg-admin-tree-title {
  font-size: 11px;
  font-weight: 700;
  text-transform: uppercase;
  letter-spacing: 0.04em;
  color: var(--text-dim);
}
.pg-admin-tree-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.pg-admin-tree-children {
  list-style: none;
  margin: 2px 0 0 14px;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.pg-admin-tree-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  padding: 5px 8px;
  border-radius: 7px;
  font-size: 12.5px;
  color: var(--text);
  cursor: grab;
  user-select: none;
}
.pg-admin-tree-row:hover {
  background: var(--bg-hover);
}
.pg-admin-tree-err {
  margin: 0;
  font-size: 12px;
  color: var(--err);
}
/* Things SettingsView, AddThing, PartyPicker, PersonView, GroupView */
/* Upstream: apps/p4/plugins/things/{page-parts.module.css,people-pages.module.css} */
.pg-things-part {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.pg-things-section {
  border-bottom: 1px solid var(--border);
  padding: 8px 0;
}
.pg-things-section-toggle {
  cursor: pointer;
  font-size: 14px;
  font-weight: 600;
  color: var(--text);
  list-style: none;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 4px 2px;
}
.pg-things-section-fields {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 8px 2px 4px;
}
.pg-things-fields {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.pg-things-seg {
  display: inline-flex;
  gap: 4px;
  padding: 3px;
  border-radius: 8px;
  background: var(--bg-elev);
  border: 1px solid var(--border);
  width: fit-content;
}
.pg-things-seg-btn {
  border: 0;
  background: transparent;
  color: var(--text-muted);
  border-radius: 6px;
  padding: 4px 12px;
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
}
.pg-things-seg-btn[aria-pressed="true"] {
  background: var(--accent-soft);
  color: var(--accent);
}
.pg-things-rows {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.pg-things-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.pg-things-row-btn {
  width: 100%;
  text-align: left;
  padding: 6px 10px;
  border-radius: 7px;
  border: 1px solid var(--border);
  background: var(--bg-elev);
  color: var(--text);
  font-size: 13px;
  cursor: pointer;
}
.pg-things-row-btn:hover:not(:disabled) {
  background: var(--bg-hover);
  border-color: var(--accent);
}
.pg-things-row-btn:disabled {
  opacity: 0.55;
  cursor: default;
}
.pg-things-faded {
  margin: 0;
  font-size: 13px;
  color: var(--text-muted);
}
.pg-things-fixed {
  margin: 0;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  color: var(--text-muted);
}
.pg-things-btn-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.pg-things-btn-danger {
  padding: 6px 12px;
  border-radius: 7px;
  border: 1px solid var(--err);
  background: transparent;
  color: var(--err);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
}
.pg-things-btn-danger:hover:not(:disabled) {
  background: rgba(244, 148, 140, 0.14);
}
.pg-things-btn-danger:disabled {
  opacity: 0.55;
  cursor: default;
}
.pg-things-group-head {
  margin: 4px 0 2px;
  font-size: 12.5px;
  font-weight: 700;
  color: var(--text-muted);
}
.pg-things-plugin-head {
  margin: 2px 0;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-dim);
}
.pg-things-check-row {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  color: var(--text);
  cursor: pointer;
}
.pg-model-picker {
  position: relative;
  display: inline-flex;
  align-items: center;
  min-width: 0;
}
.pg-model-picker-trigger {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  background: var(--bg-elev);
  color: var(--text);
  border: 1px solid var(--border);
  border-radius: 7px;
  padding: 3px 9px;
  font-size: 12px;
  cursor: pointer;
  max-width: 300px;
  outline: none;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.pg-model-picker-trigger:hover:not(:disabled) {
  border-color: var(--border-strong, var(--accent));
}
.pg-model-picker-trigger[data-unavailable="true"] {
  border-color: var(--warn);
  color: var(--warn);
}
.pg-model-picker-popover {
  position: absolute;
  left: 0;
  bottom: calc(100% + 6px);
  z-index: 80;
  width: min(360px, 90vw);
  max-height: 320px;
  display: flex;
  flex-direction: column;
  background: var(--bg-elev);
  border: 1px solid var(--border-strong, var(--border));
  border-radius: 10px;
  box-shadow: 0 12px 30px rgba(0, 0, 0, 0.36);
  overflow: hidden;
}
.pg-model-picker-search {
  width: 100%;
  box-sizing: border-box;
  border: 0;
  border-bottom: 1px solid var(--border);
  background: var(--bg);
  color: var(--text);
  padding: 8px 10px;
  font-size: 12.5px;
  outline: none;
}
.pg-model-picker-list {
  overflow-y: auto;
  padding: 4px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.pg-model-picker-group {
  padding: 5px 8px 2px;
  font-size: 10.5px;
  font-weight: 700;
  text-transform: uppercase;
  letter-spacing: 0.04em;
  color: var(--text-dim);
}
.pg-model-picker-option {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  color: var(--text);
  padding: 6px 8px;
  font-size: 12px;
  text-align: left;
  cursor: pointer;
}
.pg-model-picker-option[data-highlighted="true"],
.pg-model-picker-option:hover {
  background: var(--accent-soft);
  color: var(--accent);
}
.pg-model-picker-empty {
  padding: 12px 10px;
  font-size: 12px;
  color: var(--text-muted);
  text-align: center;
}
.pg-session-mark {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 14px;
  height: 14px;
  flex-shrink: 0;
  position: relative;
}
.pg-session-mark-dot {
  width: 7px;
  height: 7px;
  border-radius: 999px;
}
.pg-session-mark[data-session-mark="active"] .pg-session-mark-dot,
.pg-session-mark[data-session-mark="unread"] .pg-session-mark-dot {
  background: var(--accent);
}
.pg-session-mark[data-session-mark="error"] .pg-session-mark-dot,
.pg-session-mark[data-session-mark="failed"] .pg-session-mark-dot {
  background: var(--err);
}
.pg-session-mark[data-session-mark="idle"] .pg-session-mark-dot {
  background: var(--text-dim);
  opacity: 0.45;
}
.pg-session-mark-working {
  display: inline-flex;
  align-items: center;
  gap: 1.5px;
}
.pg-session-mark-pulse {
  width: 3px;
  height: 3px;
  border-radius: 999px;
  background: var(--accent);
  animation: pg-pulse 1.2s ease-in-out infinite;
}
.pg-session-mark-pulse:nth-child(2) {
  animation-delay: 0.2s;
}
.pg-session-mark-pulse:nth-child(3) {
  animation-delay: 0.4s;
}
@media (prefers-reduced-motion: reduce) {
  .pg-session-mark-pulse {
    animation: none;
    opacity: 0.7;
  }
}
.pg-things-person-page,
.pg-things-group-page {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.pg-things-page-title {
  margin: 0;
  font-size: 20px;
  font-weight: 700;
  color: var(--text);
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.pg-things-page-desc {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  font-size: 13px;
  color: var(--text-muted);
}
.pg-things-members-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.pg-things-link-btn {
  border: 0;
  background: transparent;
  color: var(--accent);
  font: inherit;
  font-weight: 600;
  cursor: pointer;
  padding: 2px 0;
  text-align: left;
}
.pg-things-link-btn:hover {
  text-decoration: underline;
}
.pg-things-touch {
  min-height: 48px;
  display: inline-flex;
  align-items: center;
}
.pg-things-gear-btn {
  border: 0;
  background: transparent;
  color: var(--text-muted);
  border-radius: 6px;
  padding: 2px 6px;
  font-size: 12px;
  cursor: pointer;
  flex-shrink: 0;
}
.pg-things-gear-btn:hover {
  background: var(--bg-hover);
  color: var(--text);
}
.pg-things-cell[data-look="inherited"] {
  color: var(--text-muted);
}
.pg-things-cell[data-look="withheld"] {
  color: var(--err);
}
.pg-things-cell[data-look="locked"] {
  color: var(--text-muted);
}
.pg-things-nested {
  padding-inline-start: 16px;
}
.pg-things-make-popover {
  position: fixed;
  z-index: 950;
  min-width: 240px;
  max-width: min(360px, 92vw);
  max-height: 70vh;
  overflow-y: auto;
  padding: 12px;
  border-radius: 10px;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.35);
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.pg-things-make-title {
  margin: 0;
  font-size: 13px;
  font-weight: 700;
  color: var(--text);
}
.pg-things-fold-summary {
  cursor: pointer;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-muted);
  list-style: none;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 2px;
}
.pg-things-fold-chev {
  display: inline-block;
  transition: transform 0.15s ease;
}
details[open] > .pg-things-fold-summary .pg-things-fold-chev {
  transform: rotate(90deg);
}
.pg-things-row[data-narrow] {
  flex-wrap: wrap;
  min-height: 48px;
}
.pg-file-link-wrap {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  max-width: 100%;
  flex-wrap: wrap;
}
.pg-file-link {
  border: 0;
  background: transparent;
  color: var(--accent);
  font-family: var(--mono);
  font-size: 12px;
  font-weight: 600;
  padding: 0;
  cursor: pointer;
  text-align: left;
  word-break: break-all;
}
.pg-file-link:hover {
  text-decoration: underline;
}
.pg-file-download {
  border: 1px solid var(--border);
  background: var(--bg-elev);
  color: var(--text-muted);
  border-radius: 6px;
  padding: 2px 7px;
  font-size: 11px;
  font-weight: 600;
  cursor: pointer;
}
.pg-file-download:hover {
  border-color: var(--accent);
  color: var(--text);
}
.pg-file-preview {
  display: flex;
  flex-direction: column;
  gap: 6px;
  border: 1px solid var(--border);
  border-radius: 8px;
  background: var(--bg-panel);
  padding: 8px 10px;
  margin-top: 6px;
}
.pg-file-preview-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}
.pg-file-preview-meta {
  font-family: var(--mono);
  font-size: 11px;
  color: var(--text-muted);
}
.pg-file-preview-img {
  max-width: 100%;
  max-height: 260px;
  object-fit: contain;
  border-radius: 6px;
  background: var(--bg);
}
.pg-file-preview-media {
  width: 100%;
  max-height: 240px;
  border-radius: 6px;
}
.pg-file-preview-text {
  margin: 0;
  padding: 8px;
  border-radius: 6px;
  background: var(--bg);
  border: 1px solid var(--border);
  font-family: var(--mono);
  font-size: 11.5px;
  line-height: 1.45;
  overflow: auto;
  max-height: 260px;
  white-space: pre-wrap;
  word-break: break-word;
}
.pg-file-preview-err {
  font-size: 12px;
  color: var(--err);
}
.pg-too-old {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 100vh;
  padding: 24px;
  background: var(--bg);
  color: var(--text);
}
.pg-too-old-card {
  max-width: 460px;
  padding: 24px;
  border-radius: 12px;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.pg-too-old-title {
  margin: 0;
  font-size: 18px;
  font-weight: 700;
  color: var(--text);
}
.pg-too-old-desc {
  margin: 0;
  font-size: 13.5px;
  color: var(--text-muted);
}
.pg-me-pref-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 8px 0;
}
.pg-me-pref-select {
  background: var(--bg);
  color: var(--text);
  border: 1px solid var(--border);
  border-radius: 7px;
  padding: 5px 8px;
  font-size: 12.5px;
}
.pg-detected-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 10px;
  border-radius: 9px;
  background: var(--bg-panel);
  border: 1px solid var(--border);
}
.pg-detected-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 5px 8px;
  border-radius: 7px;
  background: var(--bg-elev);
  border: 1px solid var(--border);
}
.pg-detected-env {
  font-family: var(--mono);
  font-size: 11px;
  color: var(--text-muted);
}
.pg-detected-badge {
  font-size: 10.5px;
  font-weight: 700;
  padding: 1px 7px;
  border-radius: 999px;
  border: 1px solid var(--border);
}
.pg-detected-badge-on {
  color: var(--ok);
  border-color: var(--ok);
  background: var(--accent-soft);
}
.pg-detected-badge-off {
  color: var(--text-muted);
  background: var(--bg);
}
.pg-ops-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px;
  border-radius: 9px;
  background: var(--bg-panel);
  border: 1px solid var(--border);
}
.pg-ops-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.pg-ops-title {
  font-weight: 700;
  font-size: 12.5px;
  color: var(--text);
}
.pg-ops-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.pg-ops-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
  padding: 6px 8px;
  border-radius: 7px;
  background: var(--bg-elev);
  border: 1px solid var(--border);
}
.pg-ops-row-main {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  flex: 1;
}
.pg-ops-row-actions {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-wrap: wrap;
}
.pg-ops-form {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 8px;
  border-radius: 8px;
  background: var(--bg-elev);
  border: 1px solid var(--border);
}
.pg-ops-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 6px;
}
.pg-ops-input {
  width: 100%;
  box-sizing: border-box;
  padding: 6px 8px;
  border-radius: 7px;
  font-size: 11.5px;
  background: var(--bg);
  color: var(--text);
  border: 1px solid var(--border);
  outline: none;
}
.pg-ops-btn {
  padding: 4px 9px;
  border-radius: 7px;
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
  border: 1px solid var(--border);
  background: var(--bg);
  color: var(--text);
}
.pg-ops-btn-primary {
  padding: 5px 10px;
  border-radius: 7px;
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
  border: 1px solid var(--accent);
  background: var(--accent);
  color: var(--on-accent);
}
.pg-ops-btn-danger {
  padding: 4px 9px;
  border-radius: 7px;
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
  border: 1px solid var(--err);
  background: var(--bg);
  color: var(--err);
}
.pg-ops-badge {
  font-size: 10.5px;
  font-weight: 700;
  padding: 1px 7px;
  border-radius: 999px;
  border: 1px solid var(--border);
  background: var(--bg);
  color: var(--text-muted);
}
.pg-ops-badge-ok {
  color: var(--ok);
  border-color: var(--ok);
}
.pg-ops-badge-warn {
  color: var(--warn);
  border-color: var(--warn);
}
.pg-ops-badge-err {
  color: var(--err);
  border-color: var(--err);
}
.pg-ops-meta {
  font-family: var(--mono);
  font-size: 11px;
  color: var(--text-muted);
  word-break: break-word;
}
.pg-ops-err {
  font-size: 11.5px;
  color: var(--err);
}
.pg-ports-card {
  display: flex;
  flex-direction: column;
  gap: 5px;
}
.pg-ports-line {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  padding: 5px 8px;
  border-radius: 7px;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  font-size: 12px;
}
.pg-ports-name {
  font-weight: 600;
  color: var(--text);
}
.pg-ports-none {
  font-size: 11.5px;
  color: var(--text-muted);
}
.pg-signin-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px;
  border-radius: 9px;
  background: var(--bg-panel);
  border: 1px solid var(--border);
}
.pg-signin-methods {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.pg-signin-method-btn {
  padding: 4px 10px;
  border-radius: 7px;
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
  border: 1px solid var(--border);
  background: var(--bg-elev);
  color: var(--text-muted);
}
.pg-signin-method-active {
  border-color: var(--accent);
  background: var(--accent-soft);
  color: var(--accent);
}
.pg-signin-steps {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.pg-signin-step {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 6px 8px;
  border-radius: 7px;
  background: var(--bg-elev);
  border: 1px solid var(--border);
  font-size: 11.5px;
}
.pg-signin-step-num {
  width: 18px;
  height: 18px;
  border-radius: 999px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  font-size: 10.5px;
  font-weight: 700;
  background: var(--bg);
  border: 1px solid var(--border);
  color: var(--text-muted);
}
.pg-signin-input-row {
  display: flex;
  align-items: center;
  gap: 6px;
}
.pg-signin-status {
  font-size: 11.5px;
  color: var(--text-muted);
}
.pg-file-preview-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 8px 10px;
  border-radius: 7px;
  background: var(--bg);
  border: 1px solid var(--border);
}
.pg-file-preview-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.pg-defaults-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.pg-defaults-note {
  margin: 0;
  font-size: 12px;
  color: var(--text-muted);
}
.pg-defaults-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 7px 9px;
  border-radius: 7px;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  flex-wrap: wrap;
}
.pg-defaults-row-label {
  font-size: 12px;
  font-weight: 600;
  color: var(--text);
}
.pg-defaults-row-ctrl {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  min-width: 0;
}
.pg-defaults-hint {
  font-size: 11px;
  color: var(--warn);
}
.pg-notes-part {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 10px;
  font-size: 12.5px;
  color: var(--text);
  height: 100%;
  box-sizing: border-box;
}
.pg-notes-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.pg-notes-title {
  font-weight: 700;
  font-size: 13px;
  color: var(--text);
}
.pg-notes-nb-bar {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.pg-notes-add {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.pg-notes-textarea {
  width: 100%;
  min-height: 68px;
  box-sizing: border-box;
  resize: vertical;
  padding: 8px 10px;
  border-radius: 8px;
  border: 1px solid var(--border);
  background: var(--bg-elev);
  color: var(--text);
  font-family: inherit;
  font-size: 12px;
  line-height: 1.45;
}
.pg-notes-rows {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.pg-notes-row {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 10px;
  border-radius: 8px;
  background: var(--bg-panel);
  border: 1px solid var(--border);
}
.pg-notes-row-editing {
  flex-direction: column;
  align-items: stretch;
}
.pg-notes-body {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
  flex: 1;
}
.pg-notes-text {
  white-space: pre-wrap;
  word-break: break-word;
  font-size: 12.5px;
  color: var(--text);
}
.pg-notes-written {
  font-size: 11px;
  color: var(--text-muted);
}
.pg-notes-controls {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
}
.pg-notes-faded {
  font-size: 12px;
  color: var(--text-muted);
}
.pg-notes-order-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 8px;
  border-radius: 7px;
  background: var(--bg-elev);
  border: 1px solid var(--border);
}
.pg-backup-fold {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 6px 8px;
  border-radius: 7px;
  background: var(--bg-elev);
  border: 1px solid var(--border);
}
.pg-backup-fold-summary {
  cursor: pointer;
  font-size: 12px;
  font-weight: 600;
  color: var(--text);
}
.pg-coding-settings {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.pg-coding-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px;
  border-radius: 9px;
  background: var(--bg-panel);
  border: 1px solid var(--border);
}
.pg-coding-section-title {
  margin: 0;
  font-size: 12.5px;
  font-weight: 700;
  color: var(--text);
}
.pg-coding-applies-row {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 8px;
  border-radius: 7px;
  background: var(--bg-elev);
  border: 1px solid var(--border);
}
.pg-coding-btn-row {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.pg-model-picker-read {
  font-size: 12px;
  color: var(--text);
}
.pg-account-menu {
  position: relative;
  display: inline-flex;
  align-items: center;
}
.pg-account-popover {
  position: absolute;
  top: calc(100% + 6px);
  right: 0;
  min-width: 210px;
  z-index: 60;
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 8px;
  border-radius: 9px;
  background: var(--bg-elev);
  border: 1px solid var(--border);
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.28);
}
.pg-account-head {
  font-size: 11.5px;
  color: var(--text-muted);
  padding: 2px 4px;
}
.pg-admin-pane-split-row {
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: row;
  overflow: hidden;
}
}
`

const roamWebAPITS = `// @pig-roam/app/v1/web — Browser Plugin API for PiG Roam Chord AppWeb.
export type SlotName =
  | "frame"
  | "floor"
  | "chrome"
  | "layout"
  | "home"
  | "sidebar"
  | "main"
  | "inspector"
  | "transcript"
  | "composer";

export interface HarnessInfo {
  id: string;
  name: string;
  binaryPath: string;
  available?: boolean;
  version?: string;
  thinkingLevels?: string[];
}

export interface SessionInfo {
  id: string;
  harness: string;
  cwd: string;
  path?: string;
  filePath?: string;
  title?: string;
  project?: string;
  updatedAt?: string;
  messageCount?: number;
}

export interface ModelInfo {
  id: string;
  provider?: string;
  providerName?: string;
  name?: string;
  model?: string;
  context?: string;
  contextWindow?: number;
  maxOut?: string;
  thinking?: boolean;
  images?: boolean;
}
export interface DurableConversation {
  id: string;
  parentId?: string;
  forkEntryId?: string;
  cwd?: string;
  /** The folder of its project, when it works in another one. */
  project?: string;
  entryCount: number;
  createdAt: number;
  updatedAt: number;
  title?: string;
  active?: boolean;
  archived?: boolean;
  pinned?: boolean;
  /** The model its turns run on; missing for one that never named any. */
  model?: string;
}

export interface TerminalInfo {
  id: string;
  cwd: string;
  shell?: string;
  cols: number;
  rows: number;
  createdAt: string;
}
export interface OpenTerminalResult {
  id: string;
  wsUrl: string;
  terminal: TerminalInfo;
}
export interface TokenUsage {
  input?: number;
  output?: number;
  cacheRead?: number;
  cacheWrite?: number;
  uncachedInput?: number;
  totalPromptTokens?: number;
  cost?: { input: number; output: number; cacheRead: number; cacheWrite: number; total: number };
}

export interface TodoItem {
  id?: string;
  content: string;
  status: "pending" | "in_progress" | "completed" | "cancelled";
  priority?: string;
}

export interface TelemetryStats {
  decodeMs?: number;
  tps?: number;
  cacheHitRate?: number;
}

export interface MCPServerInfo {
  id: string;
  name: string;
  scope: "global" | "project" | string;
  transport: string;
  command?: string;
  url?: string;
  enabled: boolean;
  connected: boolean;
  source?: string;
  status?: string;
  problem?: string;
  tools?: string[];
}

export interface SkillCatalogItem {
  id: string;
  name: string;
  description?: string;
  scope: "global" | "project" | string;
  path: string;
}

export interface PromptAgentsFile {
  name: string;
  path: string;
  source: string;
  bytes: number;
}

export interface PromptSkillEntry {
  name: string;
  description: string;
  path: string;
  source: string;
  disableModelInvocation?: boolean;
}

export interface PromptTemplateEntry {
  name: string;
  description?: string;
  argumentHint?: string;
  path: string;
  source: string;
}

export interface PromptSourcesData {
  cwd: string;
  agentsFiles: PromptAgentsFile[];
  skills: PromptSkillEntry[];
  templates: PromptTemplateEntry[];
  counts?: Record<string, number>;
}

export interface PersonalPreferences {
  version: number;
  theme: "system" | "light" | "dark";
  density: "comfortable" | "compact";
  locale?: "en" | "de" | "system";
  detail?: 1 | 2 | 3 | 4;
  notifications: {
    desktop: boolean;
    sound: boolean;
    onComplete: boolean;
    onApproval: boolean;
    onError: boolean;
  };
  updatedAt?: string;
}

export interface BackgroundJobInfo {
  id: string;
  label: string;
  kind: string;
  harness?: string;
  cwd?: string;
  status: "running" | "done" | "failed" | "cancelled" | string;
  backgrounded?: boolean;
  startedAt: string;
  endedAt?: string;
}

export interface SystemResourcesInfo {
  goos: string;
  goarch: string;
  numCPU: number;
  goroutines: number;
  memAllocBytes: number;
  memSysBytes: number;
  uptimeMs: number;
  activeRuns: number;
  activeTerminals: number;
  diskFreeBytes?: number;
  diskTotalBytes?: number;
}

export interface RetryInfo {
  attempt: number;
  nextAt?: string;
  message?: string;
}

export interface DiffStats {
  additions: number;
  deletions: number;
  files?: number;
}

export interface ToolDiagnostic {
  file?: string;
  line?: number;
  message: string;
  severity?: string;
}

export interface ToolCallItem {
  id?: string;
  name: string;
  input?: string;
  inputParts?: any[];
  output?: string;
  outputParts?: any[];
  details?: { diff?: string };
  status?: string;
  metadata?: Record<string, any>;
  diffStats?: DiffStats;
  diagnostics?: ToolDiagnostic[];
  childSessionId?: string;
  startedAt?: string;
  endedAt?: string;
}
export interface InteractiveOption {
  id: string;
  label: string;
  description?: string;
}

export interface PendingRequest {
  id: string;
  runId: string;
  kind: "approval" | "clarify" | "question" | "form" | "elicitation";
  title?: string;
  prompt?: string;
  toolName?: string;
  toolArgs?: string;
  options?: InteractiveOption[];
  schema?: Record<string, any>;
  allowCustom?: boolean;
  createdAt?: string;
}

export interface ContextUsage {
  used: number;
  window: number;
}

/** One stretch of an answer, in the order it happened. A tool names its place in the message's toolCalls. */
export type ChatPart =
  | { kind: "text" | "thinking"; text: string }
  | { kind: "tool"; tool: number }
  /** An attempt that failed and was tried again. */
  | { kind: "failed"; text: string };

export interface ChatMessage {
  id: string;
  entryId?: string;
  kind?: "user" | "assistant" | "shell" | "notice" | "compaction" | "error" | "retry";
  stopped?: boolean;
  /** Why the answer failed. */
  error?: string;
  /** The answer's stretches in order; content, thinking and toolCalls hold the same without it. */
  parts?: ChatPart[];
  role: "user" | "assistant" | "system";
  content: string;
  /** The session whose agent wrote a user message; none: a person. */
  sender?: { session?: string; person?: string; name: string };
  harness?: string;
  timestamp: string;
  streaming?: boolean;
  thinking?: string;
  /** What the turn's last request measured. */
  tokens?: TokenUsage;
  /** The turn's requests together. */
  spent?: TokenUsage;
  cost?: number;
  durationMs?: number;
  decodeMs?: number;
  tps?: number;
  retry?: RetryInfo;
  toolCalls?: ToolCallItem[];
}

/** A message that waits for the agent's run to end. */
export interface QueuedMessage {
  id: string;
  text: string;
  /** Its text with the quote and files it brings along, as it will be saved. */
  prompt: string;
  quote?: { messageId?: string; text: string };
  attachments?: Array<{ id?: string; name?: string; path?: string; mime?: string; size?: number }>;
}

export interface ShellState {
  theme: "dark" | "light";
  activeRoute: string;
  activeInspectorTab?: string;
  activeHarness: string;
  models: ModelInfo[];
  activeModel: string;
  thinkingLevels?: string[];
  thinkingLevel?: string;
  contextUsage?: ContextUsage;
  sessionTokens?: TokenUsage;
  telemetry?: TelemetryStats;
  todos?: TodoItem[];
  compactionState?: "queued" | "running" | "idle";
  mcpServers?: MCPServerInfo[];
  skills?: SkillCatalogItem[];
  backgroundJobs?: BackgroundJobInfo[];
  systemResources?: SystemResourcesInfo;
  cwd: string;
  harnesses: HarnessInfo[];
  sessions: SessionInfo[];
  durableConversations: DurableConversation[];
  activeDurableId: string | null;
  activeSessionId: string | null;
  activeSessionPath: string | null;
  activeSessionTitle: string | null;
  messages: ChatMessage[];
  /** What waits in the shown chat, in the order it will be sent. */
  queued?: QueuedMessage[];
  /** How many messages waited when their run was stopped. They are not sent; takeQueued() gives them back. */
  returned?: number;
  streaming: boolean;
  loadingSession?: boolean;
  sessionStartedAt?: string;
  parentSessionId?: string;
  activeRunId: string | null;
  pendingRequests: PendingRequest[];
  runtime: any | null;
  workspaceFiles: string[];
  selectedFile: string | null;
  selectedFileContent: string | null;
  gitDiff: string;
  inspectorTab: "files" | "diff" | "plugins";
  applying: boolean;
  lastApplyMessage: string;
  lastApplySteps: string[];
  hotReloadCount: number;
  loadedPlugins: string[];
  activeSkin: string | null;
  missingHarness: string | null;
  promptSources?: PromptSourcesData;
  preferences?: PersonalPreferences;
  canSend?: boolean;
  /** False for somebody who reads what is shared with them. The server decides; this only spares the page the asking. */
  isOwner?: boolean;
}
export interface ViewContext {
  shell: PiGRoamShell;
  state: ShellState;
  slot: SlotName;
  pluginName: string;
  provider?: string;
  /** What of the view its tab shows, as the path of a file. */
  piece?: readonly string[];
}

export interface ViewSpec {
  id: string;
  slot: SlotName;
  title: string;
  order?: number;
  render(el: HTMLElement, ctx: ViewContext): void | (() => void);
}
export interface ToolCardSpec {
  id: string;
  match: (toolName: string) => boolean;
  order?: number;
  render: (
    el: HTMLElement,
    tool: { id: string; name: string; args: string; result: string; status: "running" | "ok" | "err" }
  ) => void | (() => void);
}
export interface PaletteActionSpec {
  id: string;
  label: string;
  category: string;
  shortcut?: string;
  keywords?: string;
  /** One of the frame's icons, by name. */
  glyph?: string;
  /** Offered only while this answers true. */
  when?: () => boolean;
  run: () => void;
}

export interface ShortcutHelpSpec {
  group: string;
  keys: string;
  description: string;
}

export interface ChromeToolbarItemSpec {
  id: string;
  order?: number;
  render: (el: HTMLElement, shell: PiGRoamShell) => void | (() => void);
}

export interface CodingInspectorTabSpec {
  id: string;
  label: string;
  order?: number;
  render: (el: HTMLElement, ctx: { shell: PiGRoamShell; cwd: string }) => void | (() => void);
}

export interface SessionSidebarExtSpec {
  id: string;
  order?: number;
  decorateRow?: (rowEl: HTMLElement, session: { id: string; kind: "session" | "durable" }, onChange: () => void) => void;
  sortPriority?: (sessionId: string) => number;
  isPinned?: (sessionId: string) => boolean;
  decorateSearch?: (searchWrap: HTMLElement, searchInput: HTMLInputElement, onChange: () => void) => {
    updateCount?: (shown: number, total: number, query: string) => void;
    dispose?: () => void;
  } | void;
  onSidebarKeydown?: (ev: KeyboardEvent, searchInput: HTMLInputElement, onChange: () => void) => boolean | void;
}

export interface ComposerSuggestionItem {
  kind: string;
  label: string;
  detail: string;
  instant?: boolean;
  run?: () => void;
  insertText?: string;
  replaceStart?: number;
  replaceEnd?: number;
}

export interface ComposerExtSpec {
  id: string;
  order?: number;
  getSuggestions?: (
    val: string,
    cursor: number,
    ctx: { shell: PiGRoamShell; refresh: () => void }
  ) => { header: string; items: ComposerSuggestionItem[] } | null;
  onBeforeSubmit?: (text: string, ctx: { shell: PiGRoamShell }) => boolean | void;
  onSubmitted?: (text: string) => void;
  onKeyDown?: (ev: KeyboardEvent, textarea: HTMLTextAreaElement, resize: () => void) => boolean | void;
}

export interface TranscriptHeaderExtSpec {
  id: string;
  order?: number;
  mountHeader?: (
    rightContainer: HTMLElement,
    bannerContainer: HTMLElement,
    ctx: { shell: PiGRoamShell; onFilterChange: (query: string) => void }
  ) => {
    setActive?: (hasActive: boolean) => void;
    updateMatchCount?: (count: number, query: string) => void;
    dispose?: () => void;
  } | void;
  mountSettings?: (
    settingsContainer: HTMLElement,
    ctx: { shell: PiGRoamShell; getDurableId: () => string; showMessage: (msg: string) => void }
  ) => void | (() => void);
}
export interface SkinRouteSpec {
  id: string;
  label: string;
  render(el: HTMLElement, ctx: ViewContext): void | (() => void);
}

export interface SkinSpec {
  id: string;
  label: string;
  description?: string;
  harnessId?: string;
  tokens?: {
    dark?: Record<string, string>;
    light?: Record<string, string>;
  };
  css?: string;
  slots?: Partial<Record<SlotName, (el: HTMLElement, ctx: ViewContext) => void | (() => void)>>;
  routes?: SkinRouteSpec[];
}

export interface SkinInfo {
  id: string;
  label: string;
  description?: string;
  harnessId?: string;
  pluginName: string;
  slots: SlotName[];
  routes: Array<{ id: string; label: string }>;
}

export interface BrandMarkOptions {
  compact?: boolean;
  onClick?: () => void;
}


export interface FacetHost {
  shell: PiGRoamShell;
  registerView: (spec: ViewSpec) => () => void;
  registerTheme: (tokens: Record<string, string>) => () => void;
  registerToolCard: (spec: ToolCardSpec) => () => void;
  registerPaletteAction: (action: PaletteActionSpec) => () => void;
  registerShortcutHelp: (group: string, keys: string, description: string) => () => void;
  registerChromeToolbarItem: (spec: ChromeToolbarItemSpec) => () => void;
  registerCodingInspectorTab: (spec: CodingInspectorTabSpec) => () => void;
  registerSessionSidebarExt: (spec: SessionSidebarExtSpec) => () => void;
  registerComposerExt: (spec: ComposerExtSpec) => () => void;
  registerTranscriptHeaderExt: (spec: TranscriptHeaderExtSpec) => () => void;
  registerSkin: (spec: SkinSpec) => () => void;
  onDispose: (fn: () => void) => void;
}

export interface PiGRoamShell {
  hotReloadCount: number;
  registerView(spec: ViewSpec): () => void;
  registerTheme(tokens: Record<string, string>): () => void;
  registerToolCard(spec: ToolCardSpec): () => void;
  getToolCard(toolName: string): ToolCardSpec | null;
  registerEntryRenderer(spec: { kind: string; render: (el: HTMLElement, entry: any) => void }): () => void;
  getEntryRenderer(kind: string): ((el: HTMLElement, entry: any) => void) | null;
  registerPaletteAction(action: PaletteActionSpec): () => void;
  getPaletteActions(): Array<PaletteActionSpec & { pluginName: string }>;
  registerShortcutHelp(group: string, keys: string, description: string): () => void;
  getShortcutHelps(): Array<ShortcutHelpSpec & { pluginName: string }>;
  registerChromeToolbarItem(spec: ChromeToolbarItemSpec): () => void;
  getChromeToolbarItems(): Array<ChromeToolbarItemSpec & { pluginName: string }>;
  registerCodingInspectorTab(spec: CodingInspectorTabSpec): () => void;
  getCodingInspectorTabs(): Array<CodingInspectorTabSpec & { pluginName: string }>;
  registerSessionSidebarExt(spec: SessionSidebarExtSpec): () => void;
  getSessionSidebarExts(): Array<SessionSidebarExtSpec & { pluginName: string }>;
  registerComposerExt(spec: ComposerExtSpec): () => void;
  getComposerExts(): Array<ComposerExtSpec & { pluginName: string }>;
  registerTranscriptHeaderExt(spec: TranscriptHeaderExtSpec): () => void;
  getTranscriptHeaderExts(): Array<TranscriptHeaderExtSpec & { pluginName: string }>;
  registerSkin(spec: SkinSpec): () => void;
  listSkins(): SkinInfo[];
  getActiveSkin(): SkinInfo | null;
  setActiveSkin(skinId: string | null): void;
  renderBrandMark(container?: HTMLElement, opts?: BrandMarkOptions): HTMLElement;
  getViews(slot?: SlotName): Array<ViewSpec & { pluginName: string }>;
  /** Draws what plugins add to a slot of Home or Coding in container; answers what takes it out again. */
  renderPluginViews(container: HTMLElement, slot: SlotName): () => void;
  getState(): ShellState;
  setState(patch: Partial<ShellState> | ((prev: ShellState) => Partial<ShellState>)): void;
  subscribe(fn: (state: ShellState) => void): () => void;
  apiFetch<T = any>(path: string, opts?: RequestInit): Promise<T>;
  fetchResponse(path: string, opts?: RequestInit): Promise<Response>;
  t(key: string, ...args: any[]): string;
  getLocale(): string;
  setLocale(locale: string): Promise<PersonalPreferences>;
  applyPlugins(): Promise<any>;
  refreshData(): Promise<void>;
  refreshDurableConversations(): Promise<DurableConversation[]>;
  selectDurableConversation(conv: DurableConversation | string): Promise<void>;
  createDurableConversation(opts?: { title?: string; model?: string; cwd?: string; scratch?: boolean; project?: string }): Promise<DurableConversation | null>;
  /** Gives a blank session a saved conversation, so the agent remembers its first message. Null: a session is already open. */
  ensureConversation(): Promise<void> | null;
  forkDurableConversation(conversationId: string, entryId: string): Promise<DurableConversation | null>;
  renameSession(id: string, title: string): Promise<DurableConversation | null>;
  archiveSession(id: string, archived?: boolean): Promise<DurableConversation | null>;
  pinSession(id: string, pinned?: boolean): Promise<DurableConversation | null>;
  deleteSession(id: string): Promise<void>;
  compactSession(id: string, summary?: string): Promise<any>;
  revertTurn(id: string, entryId: string): Promise<DurableConversation | null>;
  forkSession(sessionId: string, entryId?: string): Promise<DurableConversation | null>;
  exportSession(sessionId: string, format?: "markdown" | "json"): Promise<string>;
  uploadAttachment(file: File, opts?: { onProgress?: (pct: number) => void; signal?: AbortSignal }): Promise<{ id: string; name: string; path: string; mime: string; size: number; createdAt: string }>;
  runShellCommand(cmd: string, opts?: { cwd?: string }): Promise<{ command: string; cwd: string; output: string; exitCode: number }>;
  createFile(relPath: string, content?: string, opts?: { overwrite?: boolean }): Promise<{ ok: boolean; path: string }>;
  renameFile(fromPath: string, toPath: string, opts?: { overwrite?: boolean }): Promise<{ ok: boolean; path: string }>;
  deleteFile(relPath: string): Promise<void>;
  listWorktrees(cwd?: string): Promise<Array<{ path: string; head?: string; branch?: string; bare?: boolean }>>;
  createWorktree(opts: { path: string; branch?: string; base?: string; cwd?: string }): Promise<{ path: string; worktrees: Array<{ path: string; head?: string; branch?: string; bare?: boolean }> }>;
  removeWorktree(path: string, opts?: { force?: boolean; cwd?: string }): Promise<void>;
  listProjects(): Promise<Array<{ path: string; name: string; lastUsed?: string; unopened?: boolean }>>;
  selectProject(path: string): Promise<string>;
  removeProject(path: string): Promise<void>;
  connectProvider(secretKey: string, apiKey: string): Promise<void>;
  reloadServer(): Promise<any>;
  inviteLink(url: string, note?: string): HTMLElement[];
  createRemoteInvite(opts?: { workspace?: string; role?: "member" | "guest"; uses?: "one" | "several"; note?: string; expiresMs?: number; group?: string }): Promise<{ invite: any; url: string }>;
  cancelRemoteInvite(id: string): Promise<void>;
  listRemoteInvites(workspace?: string): Promise<any[]>;
  getMcpServers(cwd?: string): Promise<MCPServerInfo[]>;
  listConnectors(cwd?: string): Promise<MCPServerInfo[]>;
  toggleMcpServer(id: string, enabled: boolean, opts?: { scope?: string; cwd?: string }): Promise<MCPServerInfo[]>;
  getSkills(cwd?: string): Promise<SkillCatalogItem[]>;
  getPromptSources(cwd?: string): Promise<PromptSourcesData>;
  getPreferences(): Promise<PersonalPreferences>;
  updatePreferences(patch: Partial<{ version: number; theme: "system" | "light" | "dark"; density: "comfortable" | "compact"; locale: "en" | "de" | "system"; detail: 1 | 2 | 3 | 4; notifications: Partial<PersonalPreferences["notifications"]> }>): Promise<PersonalPreferences>;
  listBackgroundJobs(): Promise<BackgroundJobInfo[]>;
  backgroundRun(runId?: string): Promise<BackgroundJobInfo>;
  getLogs(opts?: { limit?: number; level?: string }): Promise<Array<{ id: number; timestamp: string; level: string; source: string; message: string }>>;
  getNotificationPrefs(): Promise<{ desktop: boolean; sound: boolean; onComplete: boolean; onApproval: boolean; onError: boolean; locale?: string }>;
  setNotificationPrefs(prefs: Partial<{ desktop: boolean; sound: boolean; onComplete: boolean; onApproval: boolean; onError: boolean; locale: string }>): Promise<any>;
  editMessageRewind(sessionId: string, entryId: string, text: string): Promise<DurableConversation | null>;
  submitFeedback(messageId: string, rating: "up" | "down" | "like" | "dislike", comment?: string, conversationId?: string): Promise<any>;
  listSchedules(): Promise<any[]>;
  saveSchedule(task: { id?: string; name: string; cron?: string; prompt: string; cwd?: string; harness?: string; model?: string; enabled?: boolean }): Promise<any>;
  deleteSchedule(id: string): Promise<void>;
  runScheduleNow(id: string): Promise<{ runId: string; schedule: any }>;
  getSystemResources(): Promise<SystemResourcesInfo>;
  getConfigFile(): Promise<{ path: string; exists: boolean; content: string; parsed?: Record<string, any> }>;
  openConfigFile(): Promise<{ path: string; exists: boolean; content: string }>;
  saveConfigFile(content: string | Record<string, any>): Promise<{ path: string; exists: boolean; content: string }>;
  sendPrompt(prompt: string, opts?: { harness?: string; cwd?: string; sessionPath?: string; model?: string; thinkingLevel?: string; durableConversationId?: string; interactive?: boolean; attachments?: Array<{ id?: string; name?: string; path?: string; mime?: string }>; contextSnippets?: Array<{ path: string; startLine?: number; endLine?: number; text: string }>; quote?: { messageId?: string; text: string }; rejectOnFailure?: boolean }): Promise<void>;
  steerRun(runId: string, text: string, mode?: "steer" | "queue" | "interrupt", opts?: { model?: string; thinkingLevel?: string; attachments?: QueuedMessage["attachments"]; quote?: { messageId?: string; text: string } }): Promise<void>;
  takeQueued(id?: string): Promise<QueuedMessage[]>;
  stopRun(runId?: string): Promise<void>;
  getPendingRequests(): PendingRequest[];
  respondApproval(id: string, choice: "once" | "session" | "always" | "deny" | "reject", reason?: string): Promise<void>;
  respondClarify(id: string, answer: unknown): Promise<void>;
  respondForm(id: string, values: Record<string, unknown>): Promise<void>;
  cancelRequest(id: string): Promise<void>;
  gitStage(paths: string | string[]): Promise<any>;
  gitUnstage(paths: string | string[]): Promise<any>;
  gitDiscard(paths: string | string[]): Promise<any>;
  gitCommit(message: string, opts?: { stageAll?: boolean }): Promise<any>;
  openTerminal(opts?: { cwd?: string; cols?: number; rows?: number }): Promise<OpenTerminalResult>;
  closeTerminal(id: string): Promise<void>;
  resizeTerminal(id: string, cols: number, rows: number): Promise<void>;
  listTerminals(): Promise<{ supported: boolean; reason?: string; terminals: TerminalInfo[]; max: number; home?: string }>;
  pluginAssetUrl(pluginName: string, assetPath: string): string;
  selectSession(session: SessionInfo): Promise<void>;
  selectFile(relPath: string): Promise<void>;
  toggleTheme(): void;
  setRoute(route: ShellState["activeRoute"]): void;
  setHarness(harnessId: string): void;
  setModel(modelId: string): void;
  setThinkingLevel(level: string): Promise<void>;
}

export function getShell(): PiGRoamShell {
  const shell = (globalThis as any).__pigRoamShell as PiGRoamShell | undefined;
  if (!shell) {
    throw new Error("PiG Roam shell is not initialized");
  }
  return shell;
}

export function defineFacet(fn: (host: FacetHost) => void | (() => void)) {
  return { __pigRoamFacet: true, setup: fn };
}

export function registerView(spec: ViewSpec): () => void {
  return getShell().registerView(spec);
}

export function registerTheme(tokens: Record<string, string>): () => void {
  return getShell().registerTheme(tokens);
}

export function registerToolCard(spec: ToolCardSpec): () => void {
  return getShell().registerToolCard(spec);
}

export function getToolCard(toolName: string): ToolCardSpec | null {
  return getShell().getToolCard(toolName);
}

export function registerPaletteAction(action: PaletteActionSpec): () => void {
  return getShell().registerPaletteAction(action);
}

export function registerShortcutHelp(group: string, keys: string, description: string): () => void {
  return getShell().registerShortcutHelp(group, keys, description);
}

export function registerChromeToolbarItem(spec: ChromeToolbarItemSpec): () => void {
  return getShell().registerChromeToolbarItem(spec);
}

export function registerCodingInspectorTab(spec: CodingInspectorTabSpec): () => void {
  return getShell().registerCodingInspectorTab(spec);
}

export function registerSessionSidebarExt(spec: SessionSidebarExtSpec): () => void {
  return getShell().registerSessionSidebarExt(spec);
}

export function registerComposerExt(spec: ComposerExtSpec): () => void {
  return getShell().registerComposerExt(spec);
}

export function registerTranscriptHeaderExt(spec: TranscriptHeaderExtSpec): () => void {
  return getShell().registerTranscriptHeaderExt(spec);
}
export function registerSkin(spec: SkinSpec): () => void {
  return getShell().registerSkin(spec);
}

export function listSkins(): SkinInfo[] {
  return getShell().listSkins();
}

export function getActiveSkin(): SkinInfo | null {
  return getShell().getActiveSkin();
}

export function setActiveSkin(skinId: string | null): void {
  return getShell().setActiveSkin(skinId);
}

export function renderBrandMark(container?: HTMLElement, opts?: BrandMarkOptions): HTMLElement {
  return getShell().renderBrandMark(container, opts);
}


export function getState(): ShellState {
  return getShell().getState();
}

export function setState(patch: Partial<ShellState> | ((prev: ShellState) => Partial<ShellState>)): void {
  return getShell().setState(patch);
}

export function subscribe(fn: (state: ShellState) => void): () => void {
  return getShell().subscribe(fn);
}

export function apiFetch<T = any>(path: string, opts?: RequestInit): Promise<T> {
  return getShell().apiFetch<T>(path, opts);
}

export function applyPlugins(): Promise<any> {
  return getShell().applyPlugins();
}

export const PANE_OPENS = "data-pane-opens";

// Shared Things UI Primitives (upstream apps/p4/plugins/things/: sheet-frame.tsx, not-available.tsx, rename-field.tsx, action-error.tsx)
export interface ActionErrorHandle {
  readonly el: HTMLElement;
  set(text?: string | null): void;
  clear(): void;
}

export function createActionError(initialText?: string): ActionErrorHandle {
  const p = document.createElement("p");
  p.className = "pg-things-error";
  p.dataset.thingsError = "";
  const set = (text?: string | null) => {
    const clean = text === undefined || text === null ? "" : String(text).trim();
    if (!clean) {
      p.textContent = "";
      p.hidden = true;
    } else {
      p.textContent = "That didn't work: " + clean;
      p.hidden = false;
    }
  };
  set(initialText);
  return { el: p, set, clear: () => set(null) };
}

function strokeIcon(size: number, d: string): SVGSVGElement {
  const ns = "http://www.w3.org/2000/svg";
  const icon = document.createElementNS(ns, "svg");
  icon.setAttribute("width", String(size));
  icon.setAttribute("height", String(size));
  icon.setAttribute("viewBox", "0 0 24 24");
  icon.setAttribute("aria-hidden", "true");
  icon.setAttribute("fill", "none");
  icon.setAttribute("stroke", "currentColor");
  icon.setAttribute("stroke-width", "2");
  icon.setAttribute("stroke-linecap", "round");
  icon.setAttribute("stroke-linejoin", "round");
  const path = document.createElementNS(ns, "path");
  path.setAttribute("d", d);
  icon.append(path);
  return icon;
}

export function createNotAvailable(): HTMLElement {
  const root = document.createElement("div");
  root.className = "pg-things-empty";
  root.dataset.thingsNotAvailable = "";
  const ill = document.createElement("div");
  ill.className = "pg-things-empty-icon";
  ill.setAttribute("aria-hidden", "true");
  ill.append(strokeIcon(28, "M7 11V7a5 5 0 0 1 10 0v4M5 11h14a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-7a2 2 0 0 1 2-2Z"));
  const title = document.createElement("h2");
  title.className = "pg-things-empty-title";
  title.textContent = "Not available";
  root.append(ill, title);
  return root;
}

export function createNoView(): HTMLElement {
  const root = document.createElement("div");
  root.className = "pg-things-empty";
  root.dataset.thingsNoView = "";
  const desc = document.createElement("p");
  desc.className = "pg-things-empty-desc";
  desc.textContent = "Nothing here shows this yet.";
  root.append(desc);
  return root;
}

export interface RenameFieldOptions {
  name: string;
  onRename: (nextName: string) => Promise<unknown>;
  onCancel?: () => void;
  compact?: boolean;
}

export interface RenameFieldHandle {
  readonly el: HTMLElement;
  readonly input: HTMLInputElement;
  setName(name: string): void;
}

export function createRenameField(opts: RenameFieldOptions): RenameFieldHandle {
  let committedName = String(opts.name ?? "");
  let draft: string | undefined = undefined;
  let pending = false;

  const root = document.createElement("div");
  root.className = "pg-things-rename";

  const row = document.createElement("div");
  row.className = "pg-things-rename-row";

  const field = document.createElement("div");
  field.className = "pg-things-rename-field";

  const inputId = "pg-rename-" + Math.random().toString(36).slice(2, 8);
  if (!opts.compact) {
    const label = document.createElement("label");
    label.className = "pg-things-rename-label";
    label.htmlFor = inputId;
    label.textContent = "Name";
    field.append(label);
  }

  const input = document.createElement("input");
  input.id = inputId;
  input.type = "text";
  input.className = "pg-things-rename-input";
  input.dataset.thingsRenameInput = "";
  input.setAttribute("aria-label", "Name");
  input.value = committedName;
  field.append(input);

  const btn = document.createElement("button");
  btn.type = "button";
  btn.className = "pg-things-rename-btn";
  btn.dataset.thingsRename = "";
  btn.textContent = "Rename";

  const errView = createActionError();

  const syncDisabled = () => {
    const next = draft === undefined ? undefined : draft.trim();
    btn.disabled = next === undefined || next === "" || next === committedName || pending;
  };

  const runRename = async () => {
    const saved = draft;
    const next = saved === undefined ? undefined : saved.trim();
    if (next === undefined || next === "" || next === committedName || pending) return;
    pending = true;
    errView.clear();
    syncDisabled();
    try {
      await opts.onRename(next);
      committedName = next;
      if (draft === saved) {
        draft = undefined;
        input.value = committedName;
      }
    } catch (err: any) {
      errView.set(err?.message ? String(err.message) : String(err));
    } finally {
      pending = false;
      syncDisabled();
    }
  };

  input.oninput = () => {
    draft = input.value;
    syncDisabled();
  };
  input.onkeydown = (ev: KeyboardEvent) => {
    if (ev.key === "Enter") {
      ev.preventDefault();
      void runRename();
    } else if (ev.key === "Escape" && opts.onCancel) {
      ev.preventDefault();
      opts.onCancel();
    }
  };
  btn.onclick = () => {
    void runRename();
  };

  row.append(field, btn);
  root.append(row, errView.el);
  syncDisabled();

  return {
    el: root,
    input,
    setName(name: string) {
      committedName = String(name ?? "");
      if (draft === undefined) {
        input.value = committedName;
      }
      syncDisabled();
    },
  };
}

export interface SheetFrameOptions {
  title: string;
  onClose: () => void;
  children: HTMLElement | DocumentFragment;
  triggerEl?: HTMLElement | null;
}

export interface SheetFrameHandle {
  readonly backdrop: HTMLElement;
  readonly frame: HTMLElement;
  readonly body: HTMLElement;
  close(): void;
}

export function openSheetFrame(opts: SheetFrameOptions): SheetFrameHandle {
  const returnFocusTo = opts.triggerEl || (document.activeElement instanceof HTMLElement ? document.activeElement : null);
  const mq = typeof window.matchMedia === "function" ? window.matchMedia("(max-width: 47.99rem)") : null;

  const backdrop = document.createElement("div");
  backdrop.className = "pg-sheet-backdrop";

  const frame = document.createElement("div");
  frame.className = "pg-sheet-frame";
  frame.setAttribute("role", "dialog");
  frame.setAttribute("aria-modal", "true");
  frame.tabIndex = -1;

  const titleId = "pg-sheet-title-" + Math.random().toString(36).slice(2, 8);
  frame.setAttribute("aria-labelledby", titleId);

  const head = document.createElement("div");
  head.className = "pg-sheet-head";

  const titleEl = document.createElement("h2");
  titleEl.id = titleId;
  titleEl.className = "pg-sheet-title";
  titleEl.textContent = opts.title;

  const closeBtn = document.createElement("button");
  closeBtn.type = "button";
  closeBtn.className = "pg-sheet-close";
  closeBtn.dataset.sheetClose = "";
  closeBtn.setAttribute("aria-label", "Close");
  closeBtn.append(strokeIcon(16, "M18 6 6 18M6 6l12 12"));

  const body = document.createElement("div");
  body.className = "pg-sheet-body";
  body.append(opts.children);

  head.append(titleEl, closeBtn);
  frame.append(head, body);
  backdrop.append(frame);

  const syncMode = () => {
    const narrow = mq ? mq.matches : window.innerWidth < 768;
    backdrop.dataset.narrow = narrow ? "true" : "false";
    frame.dataset.sheetFrame = narrow ? "drawer" : "modal";
  };
  syncMode();

  let closed = false;
  const cleanup = () => {
    if (closed) return;
    closed = true;
    window.removeEventListener("keydown", onKeyDown, true);
    if (mq && typeof mq.removeEventListener === "function") {
      mq.removeEventListener("change", syncMode);
    }
    backdrop.remove();
    if (returnFocusTo && returnFocusTo.isConnected) {
      try { returnFocusTo.focus(); } catch {}
    }
  };
  const requestClose = () => {
    if (closed) return;
    cleanup();
    opts.onClose();
  };
  const onKeyDown = (ev: KeyboardEvent) => {
    if (ev.key === "Escape") {
      ev.preventDefault();
      ev.stopPropagation();
      requestClose();
    }
  };

  closeBtn.onclick = () => requestClose();
  backdrop.onclick = (ev: MouseEvent) => {
    if (ev.target === backdrop) requestClose();
  };
  window.addEventListener("keydown", onKeyDown, true);
  if (mq && typeof mq.addEventListener === "function") {
    mq.addEventListener("change", syncMode);
  }
  document.body.append(backdrop);
  const firstFocus = frame.querySelector<HTMLElement>("input, select, textarea, button:not([data-sheet-close])") || frame;
  try { firstFocus.focus(); } catch {}

  return { backdrop, frame, body, close: cleanup };
}

export function escapeHtml(s: string): string {
  return String(s ?? "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

// Pane tree model (upstream apps/p4/plugins/layout/tree.ts:8-330).
export type PaneEdge = "left" | "right" | "top" | "bottom";
export interface PaneSplit {
  readonly kind: "split";
  readonly direction: "row" | "column";
  readonly children: readonly PaneNode[];
  readonly sizes: readonly number[];
}
export interface PaneGroup {
  readonly kind: "group";
  readonly id: string;
  readonly tabs: readonly string[];
  readonly active: string | null;
}
export type PaneNode = PaneSplit | PaneGroup;
export const PANE_MIN_SHARE = 0.1;

export function paneTree(panes: readonly string[]): PaneGroup {
  return { kind: "group", id: "g1", tabs: [...panes], active: panes[0] ?? null };
}
export function panesOf(tree: PaneNode): string[] {
  return tree.kind === "group" ? [...tree.tabs] : tree.children.flatMap(panesOf);
}
export function groupsOf(tree: PaneNode): PaneGroup[] {
  return tree.kind === "group" ? [tree] : tree.children.flatMap(groupsOf);
}
export function groupOf(tree: PaneNode, pane: string): PaneGroup | undefined {
  return groupsOf(tree).find((g) => g.tabs.includes(pane));
}
function mapPaneGroups(tree: PaneNode, fn: (g: PaneGroup) => PaneGroup): PaneNode {
  if (tree.kind === "group") return fn(tree);
  return { ...tree, children: tree.children.map((c) => mapPaneGroups(c, fn)) };
}
function nextPaneGroupId(tree: PaneNode): string {
  const used = new Set(groupsOf(tree).map((g) => g.id));
  let n = 1;
  while (used.has("g" + n)) n++;
  return "g" + n;
}
function tidyPaneTree(node: PaneNode): PaneNode | undefined {
  if (node.kind === "group") return node.tabs.length === 0 ? undefined : node;
  const children: PaneNode[] = [];
  const sizes: number[] = [];
  for (let i = 0; i < node.children.length; i++) {
    const kept = tidyPaneTree(node.children[i]);
    if (!kept) continue;
    const share = node.sizes[i] ?? 1 / node.children.length;
    if (kept.kind === "split" && kept.direction === node.direction) {
      for (let j = 0; j < kept.children.length; j++) {
        children.push(kept.children[j]);
        sizes.push(share * (kept.sizes[j] ?? 1 / kept.children.length));
      }
    } else {
      children.push(kept);
      sizes.push(share);
    }
  }
  if (children.length === 0) return undefined;
  if (children.length === 1) return children[0];
  const total = sizes.reduce((a, b) => a + b, 0) || 1;
  return { kind: "split", direction: node.direction, children, sizes: sizes.map((s) => s / total) };
}
function removePaneTab(tree: PaneNode, pane: string): PaneNode {
  return mapPaneGroups(tree, (g) => {
    const idx = g.tabs.indexOf(pane);
    if (idx === -1) return g;
    const tabs = g.tabs.filter((t) => t !== pane);
    const active = g.active === pane ? (tabs[idx] ?? tabs[idx - 1] ?? null) : g.active;
    return { ...g, tabs, active };
  });
}
function insertPaneTab(tree: PaneNode, groupId: string, pane: string, index: number): PaneNode {
  return mapPaneGroups(tree, (g) => {
    if (g.id !== groupId) return g;
    const tabs = [...g.tabs];
    const at = Math.max(0, Math.min(index, tabs.length));
    tabs.splice(at, 0, pane);
    return { ...g, tabs, active: pane };
  });
}
function splitPaneGroup(tree: PaneNode, groupId: string, pane: string, edge: PaneEdge): PaneNode {
  const newGroup: PaneGroup = { kind: "group", id: nextPaneGroupId(tree), tabs: [pane], active: pane };
  const direction: "row" | "column" = edge === "left" || edge === "right" ? "row" : "column";
  const first = edge === "left" || edge === "top";
  const replace = (n: PaneNode): PaneNode => {
    if (n.kind === "group") {
      if (n.id !== groupId) return n;
      return { kind: "split", direction, children: first ? [newGroup, n] : [n, newGroup], sizes: [0.5, 0.5] };
    }
    return { ...n, children: n.children.map(replace) };
  };
  return tidyPaneTree(replace(tree)) ?? newGroup;
}
export function activatePane(tree: PaneNode, pane: string): PaneNode {
  return mapPaneGroups(tree, (g) => (g.tabs.includes(pane) ? { ...g, active: pane } : g));
}
export function openPane(tree: PaneNode, pane: string, anchor: string): PaneNode {
  if (groupOf(tree, pane) !== undefined) return activatePane(tree, pane);
  const beside = groupsOf(tree).find((g) => !g.tabs.includes(anchor));
  if (beside !== undefined) return insertPaneTab(tree, beside.id, pane, beside.tabs.length);
  const target = groupOf(tree, anchor) ?? groupsOf(tree)[0];
  if (target === undefined) return paneTree([pane]);
  return splitPaneGroup(tree, target.id, pane, "right");
}
export function closePane(tree: PaneNode, pane: string): PaneNode {
  return tidyPaneTree(removePaneTab(tree, pane)) ?? { kind: "group", id: "g1", tabs: [], active: null };
}
export function movePane(tree: PaneNode, pane: string, groupId: string, index: number): PaneNode {
  const source = groupOf(tree, pane);
  if (!source || groupsOf(tree).every((g) => g.id !== groupId)) return tree;
  if (source.id === groupId) {
    const tabs = source.tabs.filter((t) => t !== pane);
    const at = Math.max(0, Math.min(index > source.tabs.indexOf(pane) ? index - 1 : index, tabs.length));
    tabs.splice(at, 0, pane);
    return mapPaneGroups(tree, (g) => (g.id === groupId ? { ...g, tabs, active: pane } : g));
  }
  const without = tidyPaneTree(removePaneTab(tree, pane));
  return without === undefined ? paneTree([pane]) : insertPaneTab(without, groupId, pane, index);
}
export function splitPane(tree: PaneNode, pane: string, groupId: string, edge: PaneEdge): PaneNode {
  const source = groupOf(tree, pane);
  if (!source || (source.id === groupId && source.tabs.length === 1)) return tree;
  if (groupsOf(tree).every((g) => g.id !== groupId)) return tree;
  const without = tidyPaneTree(removePaneTab(tree, pane));
  return without === undefined ? paneTree([pane]) : splitPaneGroup(without, groupId, pane, edge);
}
export function resizeSplit(tree: PaneNode, path: readonly number[], index: number, delta: number): PaneNode {
  const atPath = (n: PaneNode, p: readonly number[]): PaneNode => {
    if (p.length === 0) {
      if (n.kind !== "split" || index < 0 || index + 1 >= n.sizes.length) return n;
      const before = n.sizes[index];
      const after = n.sizes[index + 1];
      const least = Math.min(PANE_MIN_SHARE, before, after);
      let nextBefore = before;
      let nextAfter = after;
      if (delta > 0) {
        const room = after - least;
        if (room <= 0) return n;
        const move = Math.min(delta, room);
        nextBefore = before + move;
        nextAfter = move >= room ? least : after - move;
      } else if (delta < 0) {
        const room = before - least;
        if (room <= 0) return n;
        const move = Math.min(-delta, room);
        nextAfter = after + move;
        nextBefore = move >= room ? least : before - move;
      } else {
        return n;
      }
      const sizes = [...n.sizes];
      sizes[index] = nextBefore;
      sizes[index + 1] = nextAfter;
      return { ...n, sizes };
    }
    if (n.kind !== "split") return n;
    const idx = p[0];
    if (idx < 0 || idx >= n.children.length) return n;
    const nextChild = atPath(n.children[idx], p.slice(1));
    if (nextChild === n.children[idx]) return n;
    const children = [...n.children];
    children[idx] = nextChild;
    return { ...n, children };
  };
  return atPath(tree, path);
}
export function keepPanes(tree: PaneNode, keep: (pane: string) => boolean): PaneNode | null {
  const pruned = mapPaneGroups(tree, (g) => {
    const tabs = g.tabs.filter(keep);
    if (tabs.length === g.tabs.length) return g;
    const active = g.active !== null && tabs.includes(g.active) ? g.active : (tabs[0] ?? null);
    return { ...g, tabs, active };
  });
  return tidyPaneTree(pruned) ?? null;
}
export function samePaneTree(a: PaneNode, b: PaneNode): boolean {
  if (a === b) return true;
  if (a.kind === "group" || b.kind === "group") {
    return a.kind === "group" && b.kind === "group" && a.id === b.id && a.active === b.active &&
      a.tabs.length === b.tabs.length && a.tabs.every((t, i) => t === b.tabs[i]);
  }
  return a.direction === b.direction && a.children.length === b.children.length &&
    a.sizes.every((s, i) => s === b.sizes[i]) &&
    a.children.every((c, i) => samePaneTree(c, b.children[i]));
}

// Per-person LRU GridStore (upstream apps/p4/plugins/layout/grid-store.ts:24-132).
export class GridStore {
  private storage: Storage | undefined;
  private now: () => number;
  private pageOnly = new Map<string, { lastUse: number; grid: any }>();
  constructor(storage?: Storage, now: () => number = () => Date.now()) {
    this.storage = storage;
    this.now = now;
  }
  private recordName(person: string, key: string): string {
    return "p4.grid." + person + "." + key;
  }
  private stored(name: string): { lastUse: number; grid: any } | undefined {
    try {
      const text = this.storage?.getItem(name);
      if (!text) return undefined;
      const rec = JSON.parse(text);
      if (typeof rec !== "object" || rec === null) return undefined;
      return typeof rec.lastUse === "number" && rec.grid !== undefined ? { lastUse: rec.lastUse, grid: rec.grid } : undefined;
    } catch {
      return undefined;
    }
  }
  peek(person: string, key: string): any {
    const name = this.recordName(person, key);
    return (this.pageOnly.get(name) ?? this.stored(name))?.grid;
  }
  read(person: string, key: string): any {
    const grid = this.peek(person, key);
    if (grid !== undefined) this.write(person, key, grid);
    return grid;
  }
  write(person: string, key: string, grid: any): void {
    const name = this.recordName(person, key);
    const text = JSON.stringify({ lastUse: this.now(), grid });
    if (this.storage && this.fits(person, name, text)) {
      this.pageOnly.delete(name);
    } else {
      this.pageOnly.set(name, { lastUse: this.now(), grid });
    }
  }
  drop(person: string, key: string): void {
    const name = this.recordName(person, key);
    this.pageOnly.delete(name);
    try { this.storage?.removeItem(name); } catch {}
  }
  private tryWrite(name: string, text: string): "written" | "full" | "refused" {
    try {
      this.storage!.setItem(name, text);
      return "written";
    } catch (err: any) {
      return err && err.name === "QuotaExceededError" ? "full" : "refused";
    }
  }
  private fits(person: string, name: string, text: string): boolean {
    const first = this.tryWrite(name, text);
    if (first !== "full") return first === "written";
    const prefix = "p4.grid." + person + ".";
    const victims: Array<{ name: string; lastUse: number }> = [];
    for (let i = 0; i < this.storage!.length; i++) {
      const k = this.storage!.key(i);
      if (!k || k === name || !k.startsWith(prefix)) continue;
      victims.push({ name: k, lastUse: this.stored(k)?.lastUse ?? 0 });
    }
    victims.sort((a, b) => a.lastUse - b.lastUse);
    const evicted: Array<[string, string]> = [];
    for (const v of victims) {
      const old = this.storage!.getItem(v.name);
      if (old === null) continue;
      this.storage!.removeItem(v.name);
      evicted.push([v.name, old]);
      if (this.tryWrite(name, text) === "written") return true;
    }
    for (const [k, old] of evicted) this.tryWrite(k, old);
    return false;
  }
}

// ── Locate, ViewOrder, AppOrder, ShownTargets, HostedRoute & PageView (upstream apps/p4/plugins/things/) ──

export interface LocatePathRow {
  readonly id: string;
  readonly kind: string;
  readonly name: string;
  readonly present: boolean;
}

export type LocateTarget =
  | { readonly kind: "workspace"; readonly workspace: string }
  | { readonly kind: "thing"; readonly workspace: string; readonly thing: string }
  | { readonly kind: "person"; readonly workspace: string; readonly person: string }
  | { readonly kind: "group"; readonly workspace: string; readonly group: string };

export type RouteFace =
  | { readonly kind: "none" }
  | { readonly kind: "settings" }
  | { readonly kind: "app"; readonly app: string }
  | { readonly kind: "view"; readonly view: string };

export type LocateAnswer =
  | { readonly kind: "denied" }
  | {
      readonly kind: "ready";
      readonly path: readonly LocatePathRow[];
      readonly end?: string;
      readonly workspace?: string;
      readonly here?: boolean;
      readonly hidden?: boolean;
    };

// Upstream: apps/p4/plugins/things/lists-page.ts:209 (useLocate).
export async function locateTarget(target: Partial<LocateTarget> & { workspace?: string; under?: string }): Promise<LocateAnswer> {
  const params = new URLSearchParams();
  if (target.workspace) params.set("workspace", target.workspace);
  if (target.kind === "thing" && target.thing) params.set("thing", target.thing);
  if (target.kind === "person" && target.person) params.set("person", target.person);
  if (target.kind === "group" && target.group) params.set("group", target.group);
  if (target.under) params.set("under", target.under);
  const qs = params.toString();
  try {
    const res = await apiFetch<LocateAnswer>("/api/things/locate" + (qs ? "?" + qs : ""));
    return res && res.kind === "ready" ? res : { kind: "denied" };
  } catch {
    return { kind: "denied" };
  }
}

// Upstream: apps/p4/plugins/things/path-rows.ts:21-54 (isPathOf).
export function isPathOf(rows: readonly LocatePathRow[], ids: readonly string[]): boolean {
  if (rows.length !== ids.length) return false;
  for (let i = 0; i < rows.length; i++) {
    if (rows[i]!.id !== ids[i]) return false;
  }
  return true;
}

// Upstream: apps/p4/plugins/things/shown-targets.ts:12-39 (showedAt, wasShownAt).
const _shownTargets = new Map<string, Set<string>>();
function _shownTargetKey(target: LocateTarget): string {
  switch (target.kind) {
    case "workspace": return "w/" + target.workspace;
    case "thing": return "t/" + target.workspace + "/" + target.thing;
    case "person": return "p/" + target.workspace + "/" + target.person;
    case "group": return "g/" + target.workspace + "/" + target.group;
  }
}
export function showedAt(target: LocateTarget, path: readonly string[]): void {
  const k = _shownTargetKey(target);
  let set = _shownTargets.get(k);
  if (!set) { set = new Set<string>(); _shownTargets.set(k, set); }
  set.add(path.join("/"));
}
export function wasShownAt(target: LocateTarget, path: readonly string[]): boolean {
  return _shownTargets.get(_shownTargetKey(target))?.has(path.join("/")) === true;
}

// Upstream: apps/p4/plugins/things/apps.ts:78, app-order.ts:23-78 (pickApp, pickHomeApp, keepsApp).
export interface RegisteredAppView {
  readonly id: string;
  readonly plugin: string;
  readonly title: string;
  readonly root?: string;
}
export interface RegisteredAppsTable {
  readonly byId: Map<string, RegisteredAppView>;
  readonly byRoot: Map<string, RegisteredAppView>;
  readonly firstGlobal?: RegisteredAppView;
}
export type AppPick =
  | { readonly kind: "loading" }
  | { readonly kind: "app"; readonly app: RegisteredAppView; readonly root: string | null }
  | { readonly kind: "none" };

export function composeApps(entries: readonly RegisteredAppView[]): RegisteredAppsTable {
  const sorted = [...entries].sort((a, b) => a.plugin.localeCompare(b.plugin));
  const byId = new Map<string, RegisteredAppView>();
  const byRoot = new Map<string, RegisteredAppView>();
  let firstGlobal: RegisteredAppView | undefined;
  for (const e of sorted) {
    if (!byId.has(e.id)) byId.set(e.id, e);
    if (e.root) {
      if (!byRoot.has(e.root)) byRoot.set(e.root, e);
    } else if (!firstGlobal) {
      firstGlobal = e;
    }
  }
  return { byId, byRoot, firstGlobal };
}
export function keepsApp(app: RegisteredAppView, path: readonly Pick<LocatePathRow, "kind">[]): boolean {
  return app.root === undefined || path.some((r) => r.kind === app.root);
}
function _rootOfApp(app: RegisteredAppView, path: readonly LocatePathRow[]): string | null {
  if (app.root === undefined) return null;
  for (let i = path.length - 1; i >= 0; i--) {
    if (path[i]!.kind === app.root) return path[i]!.id;
  }
  return null;
}
export function pickApp(face: Exclude<RouteFace, { kind: "settings" }>, path: readonly LocatePathRow[], apps?: RegisteredAppsTable): AppPick {
  if (!apps) return { kind: "loading" };
  if (face.kind === "view") return { kind: "none" };
  const asked = face.kind === "app" ? apps.byId.get(face.app) : undefined;
  if (asked) return { kind: "app", app: asked, root: _rootOfApp(asked, path) };
  for (let i = path.length - 1; i >= 0; i--) {
    const anchored = apps.byRoot.get(path[i]!.kind);
    if (anchored) return { kind: "app", app: anchored, root: path[i]!.id };
  }
  return { kind: "none" };
}
export function pickHomeApp(asked: string | undefined, installDefault: string | null | undefined, apps?: RegisteredAppsTable): AppPick {
  if (!apps) return { kind: "loading" };
  if (asked && apps.byId.has(asked)) return { kind: "app", app: apps.byId.get(asked)!, root: null };
  if (installDefault === undefined) return { kind: "loading" };
  const app = (installDefault ? apps.byId.get(installDefault) : undefined) ?? apps.firstGlobal;
  return app ? { kind: "app", app, root: null } : { kind: "none" };
}

// Upstream: apps/p4/plugins/things/view-order.ts:49-101 (orderWorkspace, workspaceChoices, orderThing, thingChoices, orderParty).
export type ViewWhere = "page" | "tab";
export interface ViewOrderEntry {
  readonly id: string;
  readonly title: string;
  readonly nests: boolean;
  readonly area: "main" | "page";
}
export type OrderedView<E> =
  | { readonly kind: "view"; readonly entry: E }
  | { readonly kind: "settings" }
  | { readonly kind: "none" };

export function workspaceChoices(
  facts: { kindOwn: readonly ViewOrderEntry[]; forKind: readonly ViewOrderEntry[]; forEvery: readonly ViewOrderEntry[] },
  where: ViewWhere
): readonly ViewOrderEntry[] {
  const seen = new Set<string>();
  const out: ViewOrderEntry[] = [];
  for (const list of [facts.kindOwn, facts.forKind, facts.forEvery]) {
    for (const e of list) {
      if (where === "tab" && !e.nests) continue;
      if (seen.has(e.id)) continue;
      seen.add(e.id);
      out.push(e);
    }
  }
  return out;
}
export function orderWorkspace(
  facts: {
    asked?: string;
    opensWith?: string;
    kindOwn: readonly ViewOrderEntry[];
    forKind: readonly ViewOrderEntry[];
    forEvery: readonly ViewOrderEntry[];
  },
  where: ViewWhere
): OrderedView<ViewOrderEntry> {
  const choices = workspaceChoices(facts, where);
  const byId = new Map(choices.map((e) => [e.id, e]));
  if (facts.asked && byId.has(facts.asked)) return { kind: "view", entry: byId.get(facts.asked)! };
  if (facts.opensWith && byId.has(facts.opensWith)) return { kind: "view", entry: byId.get(facts.opensWith)! };
  return choices.length > 0 ? { kind: "view", entry: choices[0]! } : { kind: "settings" };
}
export function thingChoices(facts: { kindOwn: readonly ViewOrderEntry[]; ifaceOwn: readonly ViewOrderEntry[] }): readonly ViewOrderEntry[] {
  const seen = new Set<string>();
  const out: ViewOrderEntry[] = [];
  for (const list of [facts.kindOwn, facts.ifaceOwn]) {
    for (const e of list) {
      if (seen.has(e.id)) continue;
      seen.add(e.id);
      out.push(e);
    }
  }
  return out;
}
export function orderThing(facts: { asked?: string; opensWith?: string; kindOwn: readonly ViewOrderEntry[]; ifaceOwn: readonly ViewOrderEntry[] }): OrderedView<ViewOrderEntry> {
  const choices = thingChoices(facts);
  const byId = new Map(choices.map((e) => [e.id, e]));
  if (facts.asked && byId.has(facts.asked)) return { kind: "view", entry: byId.get(facts.asked)! };
  if (facts.opensWith && byId.has(facts.opensWith)) return { kind: "view", entry: byId.get(facts.opensWith)! };
  return choices.length > 0 ? { kind: "view", entry: choices[0]! } : { kind: "settings" };
}
export function orderParty<E extends { readonly id: string }>(facts: { asked?: string; views: readonly E[] }): OrderedView<E> {
  if (facts.asked) {
    const found = facts.views.find((e) => e.id === facts.asked);
    if (found) return { kind: "view", entry: found };
  }
  return facts.views.length > 0 ? { kind: "view", entry: facts.views[0]! } : { kind: "none" };
}

// Upstream: apps/p4/plugins/things/hosted-route.ts:45-65 (parsePiece, sameSegments).
export interface RouteShape<R> {
  parse(piece: readonly string[]): { readonly value: R; readonly inner: readonly string[] } | undefined;
  format(value: R): readonly string[];
}
export function sameSegments(a: readonly string[], b: readonly string[]): boolean {
  return a === b || (a.length === b.length && a.every((s, i) => s === b[i]));
}
export function parsePiece<R>(shape: RouteShape<R> | undefined, piece: readonly string[]): { readonly value: R; readonly inner: readonly string[]; readonly malformed?: readonly string[] } {
  if (!shape) return { value: undefined as R, inner: [], malformed: piece.length === 0 ? undefined : [] };
  const read = shape.parse(piece);
  if (read) return { ...read, malformed: undefined };
  const start = shape.parse([])!;
  return { ...start, malformed: [...shape.format(start.value), ...start.inner] };
}

// Upstream: apps/p4/plugins/coding/app-route.ts:14 (codingRoute).
export const codingRouteShape: RouteShape<"main" | "settings" | "plugins"> = {
  parse(piece) {
    if (piece.length === 0) return { value: "main", inner: [] };
    if (piece[0] === "~settings") {
      if (piece.length > 1) return undefined;
      return { value: "settings", inner: [] };
    }
    if (piece[0] === "~plugins") {
      if (piece.length > 1) return undefined;
      return { value: "plugins", inner: [] };
    }
    return { value: "main", inner: piece };
  },
  format(value) {
    if (value === "settings") return ["~settings"];
    if (value === "plugins") return ["~plugins"];
    return [];
  },
};

// Upstream: apps/p4/plugins/things/page-view.ts:96-230 (canonicalizeTargetAddress).
export function targetPathOf(pathIds: readonly string[], target: LocateTarget, face: RouteFace, piece: readonly string[] = []): string {
  const base = "/w/" + pathIds.map(encodeURIComponent).join("/");
  let suffix = "";
  if (target.kind === "thing") suffix = "/t/" + encodeURIComponent(target.thing);
  else if (target.kind === "person") suffix = "/p/" + encodeURIComponent(target.person);
  else if (target.kind === "group") suffix = "/g/" + encodeURIComponent(target.group);
  let tail = "";
  let qs = "";
  if (face.kind === "settings") {
    tail = "/settings";
  } else {
    if (piece.length > 0) tail = "/-/" + piece.map(encodeURIComponent).join("/");
    if (face.kind === "app") qs = "?app=" + encodeURIComponent(face.app);
    else if (face.kind === "view") qs = "?view=" + encodeURIComponent(face.view);
  }
  return base + suffix + tail + qs;
}

// ─────────────────────────────────────────────────────────────────────────────
// Things View Registries, HostedView, PageView, ViewHostProvider, useViewOrder,
// useOpenThing, names/partyLabel, FoldedRows, ManageDialog(part="what")
// Upstream: apps/p4/plugins/things/{views.ts,hosted-view-scope.ts,hosted-view.tsx,
//   use-view-order.ts,view-host.ts,page-view.tsx,names.ts,party-label.ts,
//   folded-rows.tsx,manage-dialog.tsx}
// ─────────────────────────────────────────────────────────────────────────────

export interface ViewRoute<R = unknown> {
  readonly value: R;
  readonly inner: readonly string[];
  readonly go: (next: R, inner?: readonly string[]) => void;
  readonly replace: (next: R, inner?: readonly string[]) => void;
}
export type OnPiece = (piece: readonly string[], how: "push" | "replace") => void;

export function createHostedRoute<R>(
  shape: RouteShape<R> | undefined,
  piece: readonly string[],
  onPiece: OnPiece
): ViewRoute<R> {
  const parsed = parsePiece(shape, piece);
  if (parsed.malformed !== undefined) {
    onPiece(parsed.malformed, "replace");
  }
  const format = (next: R, inner: readonly string[] = []): readonly string[] =>
    shape ? [...shape.format(next), ...inner] : [];
  return {
    value: parsed.value,
    inner: parsed.inner,
    go: (next, inner) => onPiece(format(next, inner), "push"),
    replace: (next, inner) => onPiece(format(next, inner), "replace"),
  };
}

export interface HostedViewRenderProps {
  readonly workspace: string;
  readonly thing?: string;
  readonly person?: string;
  readonly group?: string;
  readonly route: ViewRoute<unknown>;
}
export interface HostedEntry {
  readonly id: string;
  readonly view: string;
  readonly title: string;
  readonly area: "main" | "page";
  readonly nests: boolean;
  readonly plugin: string;
  readonly route?: RouteShape<unknown>;
  readonly render: (container: HTMLElement, props: HostedViewRenderProps) => void | (() => void);
}
export interface WorkspaceViewEntry extends HostedEntry {
  readonly kinds?: readonly string[];
}

export function hostedEntry(spec: {
  view: string;
  title: string;
  area?: "main" | "page";
  nests?: boolean;
  plugin?: string;
  route?: RouteShape<unknown>;
  render: (container: HTMLElement, props: HostedViewRenderProps) => void | (() => void);
}): HostedEntry {
  return {
    id: spec.view,
    view: spec.view,
    title: spec.title,
    area: spec.area ?? "main",
    nests: spec.nests ?? true,
    plugin: spec.plugin ?? "p4.things",
    route: spec.route,
    render: spec.render,
  };
}

const _workspaceViewList: WorkspaceViewEntry[] = [];
const _thingViewMap = new Map<string, HostedEntry[]>();
const _ifaceViewMap = new Map<string, HostedEntry[]>();
const _personViewMap = new Map<string, HostedEntry>();
const _groupViewMap = new Map<string, HostedEntry>();
const _kindTitleMap = new Map<string, string>();
const _workspaceKindTitleMap = new Map<string, string>();
const _pluginTitleMap = new Map<string, string>();
const _ifaceHeadingMap = new Map<string, string>();

export interface ThingSettingsPartContext {
  readonly workspace: string;
  readonly thing: string;
  readonly readOnly?: boolean;
  readonly onChanged?: () => void;
}
export type ThingSettingsPartRenderer = (
  container: HTMLElement,
  ctx: ThingSettingsPartContext
) => void | (() => void);
const _thingSettingsPartMap = new Map<string, ThingSettingsPartRenderer>();

export interface ThingMakeStepContext {
  readonly workspace: string;
  readonly overrides?: string;
  readonly setInput: (input: any, ready: boolean) => void;
}
export type ThingMakeStepRenderer = (
  container: HTMLElement,
  ctx: ThingMakeStepContext
) => void | (() => void);
const _thingMakeStepMap = new Map<string, ThingMakeStepRenderer>();

export function registerPluginTitle(plugin: string, title: string): void {
  if (plugin && title) _pluginTitleMap.set(plugin, title);
}
export function registerThingKindTitle(kind: string, title: string): void {
  if (kind && title) _kindTitleMap.set(kind, title);
}
export function registerWorkspaceKindTitle(kind: string, title: string): void {
  if (kind && title) _workspaceKindTitleMap.set(kind, title);
}
export function registerInterfaceHeading(iface: string, title: string): void {
  if (iface && title) _ifaceHeadingMap.set(iface, title);
}
export function registerThingSettingsPart(kind: string, render: ThingSettingsPartRenderer): void {
  if (kind && render) _thingSettingsPartMap.set(kind, render);
}
export function registerThingMakeStep(kind: string, render: ThingMakeStepRenderer): void {
  if (kind && render) _thingMakeStepMap.set(kind, render);
}
export function getThingSettingsPart(kind: string): ThingSettingsPartRenderer | undefined {
  return _thingSettingsPartMap.get(kind);
}
export function getThingMakeStep(kind: string): ThingMakeStepRenderer | undefined {
  return _thingMakeStepMap.get(kind);
}
export function getRegisteredPluginTitle(plugin: string): string | undefined {
  return _pluginTitleMap.get(plugin);
}
export function getRegisteredInterfaceHeading(iface: string): string | undefined {
  return _ifaceHeadingMap.get(iface);
}

export function registerWorkspaceView(spec: {
  view: string;
  title: string;
  area?: "main" | "page";
  nests?: boolean;
  plugin?: string;
  kinds?: readonly string[];
  route?: RouteShape<unknown>;
  render: (container: HTMLElement, props: HostedViewRenderProps) => void | (() => void);
}): void {
  if (_workspaceViewList.some((e) => e.view === spec.view)) return;
  _workspaceViewList.push({ ...hostedEntry(spec), kinds: spec.kinds });
}
export function registerThingKindView(kind: string, spec: Parameters<typeof hostedEntry>[0], title?: string): void {
  if (title) _kindTitleMap.set(kind, title);
  const list = _thingViewMap.get(kind) ?? [];
  if (!list.some((e) => e.view === spec.view)) list.push(hostedEntry(spec));
  _thingViewMap.set(kind, list);
}
export function registerInterfaceView(iface: string, spec: Parameters<typeof hostedEntry>[0]): void {
  const list = _ifaceViewMap.get(iface) ?? [];
  if (!list.some((e) => e.view === spec.view)) list.push(hostedEntry(spec));
  _ifaceViewMap.set(iface, list);
}
export function registerPersonView(spec: Parameters<typeof hostedEntry>[0]): void {
  if (!_personViewMap.has(spec.view)) _personViewMap.set(spec.view, hostedEntry(spec));
}
export function registerGroupView(spec: Parameters<typeof hostedEntry>[0]): void {
  if (!_groupViewMap.has(spec.view)) _groupViewMap.set(spec.view, hostedEntry(spec));
}
export function getRegisteredWorkspaceViews(): {
  byId: Map<string, WorkspaceViewEntry>;
  byKind: Map<string, WorkspaceViewEntry[]>;
  every: WorkspaceViewEntry[];
} {
  const byId = new Map<string, WorkspaceViewEntry>();
  const byKind = new Map<string, WorkspaceViewEntry[]>();
  const every: WorkspaceViewEntry[] = [];
  for (const e of _workspaceViewList) {
    if (!byId.has(e.view)) byId.set(e.view, e);
    if (!e.kinds) {
      every.push(e);
    } else {
      for (const k of e.kinds) {
        const arr = byKind.get(k) ?? [];
        arr.push(e);
        byKind.set(k, arr);
      }
    }
  }
  return { byId, byKind, every };
}

// Upstream: apps/p4/plugins/things/names.ts:22-41 & party-label.ts:11-25.
export function nameOfKind(kind: string): string {
  return _kindTitleMap.get(kind) || _workspaceKindTitleMap.get(kind) || (kind ? kind : "A thing");
}
export function nameOfThing(kind: string, name: string | undefined | null): string {
  const clean = (name || "").trim();
  return clean || nameOfKind(kind);
}
export function partyLabelOf(party: { kind?: string } | undefined | null, label: string | undefined | null): string {
  const clean = (label || "").trim();
  if (clean) return clean;
  if (party?.kind === "everyone") return "Everyone here";
  if (party?.kind === "agents") return "Agents";
  return "an agent";
}

// Upstream: apps/p4/plugins/things/hosted-view-scope.ts:12-19.
let _inHostedViewDepth = 0;
export function isInHostedView(): boolean {
  return _inHostedViewDepth > 0;
}
export function runInHostedView<T>(fn: () => T): T {
  _inHostedViewDepth++;
  try {
    return fn();
  } finally {
    _inHostedViewDepth--;
  }
}

// Upstream: apps/p4/plugins/things/use-view-order.ts:74-240 (resolveViewOrder, resolveViewChoices, openThingFromRow).
export type ResolvedViewPick =
  | { readonly kind: "denied" }
  | { readonly kind: "settings" }
  | { readonly kind: "none" }
  | { readonly kind: "view"; readonly of: LocateTarget["kind"]; readonly entry: HostedEntry };

export type ViewChoiceItem =
  | { readonly kind: "view"; readonly view: string; readonly title: string }
  | { readonly kind: "settings" };

export async function resolveViewOrder(
  target: LocateTarget,
  options: { readonly where: ViewWhere; readonly asked?: string }
): Promise<ResolvedViewPick> {
  const wsReg = getRegisteredWorkspaceViews();
  if (target.kind === "workspace") {
    try {
      const snap = await apiFetch<any>("/api/things/workspaces?workspace=" + encodeURIComponent(target.workspace || ""));
      const info = snap?.info;
      if (!info || info.present === false) return { kind: "denied" };
      const kindOwn: WorkspaceViewEntry[] = [];
      const forKind = wsReg.byKind.get(info.kind || "") ?? [];
      const ordered = orderWorkspace(
        {
          asked: options.asked,
          opensWith: info.view || undefined,
          kindOwn,
          forKind,
          forEvery: wsReg.every,
        },
        options.where
      );
      if (ordered.kind === "view") return { kind: "view", of: "workspace", entry: ordered.entry as HostedEntry };
      return { kind: "settings" };
    } catch {
      return { kind: "denied" };
    }
  }
  const loc = await locateTarget(target);
  if (loc.kind !== "ready") return { kind: "denied" };
  if (target.kind === "thing") {
    const row: any = loc.row;
    if (!row) return { kind: "denied" };
    if (row.letIn === false) {
      try {
        const wm = await apiFetch<any>("/api/things/who-may?workspace=" + encodeURIComponent(target.workspace) + "&thing=" + encodeURIComponent(target.thing));
        return wm?.canManage ? { kind: "settings" } : { kind: "denied" };
      } catch {
        return { kind: "denied" };
      }
    }
    const kindOwn = _thingViewMap.get(row.kind || "") ?? [];
    const ifaceOwn = row.implements ? (_ifaceViewMap.get(row.implements) ?? []) : [];
    const ordered = orderThing({ asked: options.asked, opensWith: row.view || undefined, kindOwn, ifaceOwn });
    if (ordered.kind === "view") return { kind: "view", of: "thing", entry: ordered.entry as HostedEntry };
    return { kind: "settings" };
  }
  if (target.kind === "person") {
    const ordered = orderParty({ asked: options.asked, views: Array.from(_personViewMap.values()) });
    return ordered.kind === "view" ? { kind: "view", of: "person", entry: ordered.entry } : { kind: "none" };
  }
  const ordered = orderParty({ asked: options.asked, views: Array.from(_groupViewMap.values()) });
  return ordered.kind === "view" ? { kind: "view", of: "group", entry: ordered.entry } : { kind: "none" };
}

export async function resolveViewChoices(target: LocateTarget, where: ViewWhere): Promise<readonly ViewChoiceItem[] | undefined> {
  const wsReg = getRegisteredWorkspaceViews();
  if (target.kind === "workspace") {
    try {
      const snap = await apiFetch<any>("/api/things/workspaces?workspace=" + encodeURIComponent(target.workspace || ""));
      const info = snap?.info;
      if (!info || info.present === false) return undefined;
      const choices = workspaceChoices({ kindOwn: [], forKind: wsReg.byKind.get(info.kind || "") ?? [], forEvery: wsReg.every }, where);
      return [...choices.map((e) => ({ kind: "view" as const, view: e.id, title: e.title })), { kind: "settings" as const }];
    } catch {
      return undefined;
    }
  }
  const loc = await locateTarget(target);
  if (loc.kind !== "ready") return undefined;
  if (target.kind === "thing") {
    const row: any = loc.row;
    if (!row) return undefined;
    if (row.letIn === false) {
      try {
        const wm = await apiFetch<any>("/api/things/who-may?workspace=" + encodeURIComponent(target.workspace) + "&thing=" + encodeURIComponent(target.thing));
        return wm?.canManage ? [{ kind: "settings" as const }] : undefined;
      } catch {
        return undefined;
      }
    }
    const choices = thingChoices({
      kindOwn: _thingViewMap.get(row.kind || "") ?? [],
      ifaceOwn: row.implements ? (_ifaceViewMap.get(row.implements) ?? []) : [],
    });
    return [...choices.map((e) => ({ kind: "view" as const, view: e.id, title: e.title })), { kind: "settings" as const }];
  }
  if (target.kind === "person") {
    return Array.from(_personViewMap.values()).map((e) => ({ kind: "view" as const, view: e.view, title: e.title }));
  }
  return Array.from(_groupViewMap.values()).map((e) => ({ kind: "view" as const, view: e.view, title: e.title }));
}

// Upstream: apps/p4/plugins/things/hosted-view.tsx:19-71 (HostedViewPart, HostedShown, Picked).
export function mountHostedView(
  container: HTMLElement,
  props: {
    readonly target: LocateTarget;
    readonly view: string;
    readonly piece: readonly string[];
    readonly onPiece: OnPiece;
  }
): () => void {
  let disposed = false;
  let innerCleanup: (() => void) | undefined;
  container.replaceChildren();
  container.dataset.thingsHostedView = props.view;
  void (async () => {
    const pick = await resolveViewOrder(props.target, { where: "tab", asked: props.view });
    if (disposed) return;
    container.replaceChildren();
    if (pick.kind === "view" && pick.entry.view === props.view) {
      const route = createHostedRoute(pick.entry.route, props.piece, props.onPiece);
      const renderProps: HostedViewRenderProps = {
        workspace: props.target.workspace,
        thing: props.target.kind === "thing" ? props.target.thing : undefined,
        person: props.target.kind === "person" ? props.target.person : undefined,
        group: props.target.kind === "group" ? props.target.group : undefined,
        route,
      };
      runInHostedView(() => {
        const c = pick.entry.render(container, renderProps);
        if (typeof c === "function") innerCleanup = c;
      });
    } else if (pick.kind === "none") {
      container.append(createNoView());
    } else {
      container.append(createNotAvailable());
    }
  })();
  return () => {
    disposed = true;
    try { innerCleanup?.(); } catch {}
  };
}

// Upstream: apps/p4/plugins/things/view-host.ts:45-240 (ViewHostProvider, PageHost, openTarget, openWorkspace, cancel, refuse).
export interface ViewHost {
  openTarget(target: LocateTarget, face?: RouteFace): void;
}
const _viewHostStack: ViewHost[] = [];

export class PageViewHost implements ViewHost {
  private _shownPath: readonly LocatePathRow[] = [];
  private _shownApp: RegisteredAppView | undefined;
  private _screen = "";
  private _pending: AbortController | null = null;
  private _refusedScreen: string | undefined;
  private _listeners = new Set<() => void>();
  private _navigate: (url: string) => void;

  constructor(navigateFn?: (url: string) => void) {
    this._navigate = navigateFn ?? ((url: string) => {
      try { window.history.pushState({}, "", url); } catch {}
      window.dispatchEvent(new PopStateEvent("popstate"));
    });
  }

  bindShown(path: readonly LocatePathRow[], app: RegisteredAppView | undefined, screen: string): void {
    if (screen !== this._screen) this._cancel();
    this._shownPath = path;
    this._shownApp = app;
    this._screen = screen;
    if (this._refusedScreen !== undefined && this._refusedScreen !== screen) {
      this._setRefused(undefined);
    }
  }

  isRefused(): boolean {
    return this._refusedScreen !== undefined && this._refusedScreen === this._screen;
  }

  subscribe(fn: () => void): () => void {
    this._listeners.add(fn);
    return () => { this._listeners.delete(fn); };
  }

  openTarget = (target: LocateTarget, face?: RouteFace): void => {
    this._open(target, { kind: "face", face: face ?? { kind: "none" } });
  };

  openWorkspace = (workspace: string): void => {
    this._open({ kind: "workspace", workspace }, { kind: "leave" });
  };

  private _open(target: LocateTarget, opening: { kind: "face"; face: RouteFace } | { kind: "leave" }): void {
    this._cancel();
    const at = this._shownPath.findIndex((r) => r.id === target.workspace);
    if (at !== -1) {
      const sub = this._shownPath.slice(0, at + 1);
      this._navigate(targetPathOf(sub.map((r) => r.id), target, this._faceOf(target, sub, opening)));
      return;
    }
    const stop = new AbortController();
    this._pending = stop;
    const screenAtStart = this._screen;
    const onPop = () => { if (this._pending === stop) this._cancel(); };
    window.addEventListener("popstate", onPop, { once: true, signal: stop.signal });
    void locateTarget(target).then((loc) => {
      if (stop.signal.aborted) return;
      this._pending = null;
      stop.abort();
      if (loc.kind !== "ready" || !loc.path || loc.path.length === 0) {
        this._setRefused(screenAtStart);
      } else {
        this._navigate(targetPathOf(loc.path.map((r) => r.id), target, this._faceOf(target, loc.path, opening)));
      }
    }).catch(() => {
      if (stop.signal.aborted) return;
      this._pending = null;
      stop.abort();
    });
  }

  private _faceOf(target: LocateTarget, path: readonly LocatePathRow[], opening: { kind: "face"; face: RouteFace } | { kind: "leave" }): RouteFace {
    if (opening.kind === "leave") return { kind: "none" };
    const f = opening.face;
    if (f.kind === "settings") {
      return target.kind === "workspace" || target.kind === "thing" ? { kind: "settings" } : { kind: "none" };
    }
    if (f.kind === "app") return f;
    return this._shownApp && keepsApp(this._shownApp, path) ? { kind: "app", app: this._shownApp.id } : f;
  }

  private _setRefused(screen: string | undefined): void {
    this._refusedScreen = screen;
    for (const fn of this._listeners) fn();
  }

  private _cancel(): void {
    this._pending?.abort();
    this._pending = null;
  }
}

export const pageViewHost = new PageViewHost();
export function getViewHost(): ViewHost {
  return _viewHostStack.length > 0 ? _viewHostStack[_viewHostStack.length - 1]! : pageViewHost;
}
export function withViewHost<T>(host: ViewHost, fn: () => T): T {
  _viewHostStack.push(host);
  try {
    return fn();
  } finally {
    _viewHostStack.pop();
  }
}

// Upstream: apps/p4/plugins/things/use-view-order.ts:226-239 (useOpenThing).
export function openThingViaViewHost(
  workspace: string,
  thing: string,
  row: { readonly kind: string; readonly implements?: string; readonly view?: string | null }
): void {
  const kindOwn = _thingViewMap.get(row.kind || "") ?? [];
  const ifaceOwn = row.implements ? (_ifaceViewMap.get(row.implements) ?? []) : [];
  const ordered = orderThing({ opensWith: row.view || undefined, kindOwn, ifaceOwn });
  getViewHost().openTarget(
    { kind: "thing", workspace, thing },
    ordered.kind === "view" ? { kind: "view", view: ordered.entry.id } : { kind: "settings" }
  );
}

// Upstream: apps/p4/plugins/things/page-view.tsx:32-139 (PageViewPart with app keep-alive & denied-in-app retention).
export interface PageViewAppState {
  readonly kind: "app";
  readonly app: RegisteredAppView;
  readonly target?: LocateTarget;
  readonly path: readonly LocatePathRow[];
  readonly piece: readonly string[];
  readonly render: (container: HTMLElement, route: ViewRoute<unknown>) => void | (() => void);
}
export type PageViewState =
  | { readonly kind: "loading" }
  | { readonly kind: "denied"; readonly refused?: boolean; readonly routeTarget?: LocateTarget; readonly routePath?: readonly string[]; readonly routeApp?: string; readonly routePiece?: readonly string[] }
  | { readonly kind: "me" | "unknown" | "nothing" }
  | PageViewAppState
  | { readonly kind: "target"; readonly target: LocateTarget; readonly path: readonly LocatePathRow[]; readonly face: RouteFace; readonly pick: ResolvedViewPick; readonly piece: readonly string[] };

export class PageViewController {
  private _kept: PageViewAppState | undefined;
  private _keptKey = "";
  private _cleanup: (() => void) | undefined;
  private _apps: RegisteredAppsTable = composeApps([]);
  private _container: HTMLElement;
  private _onStep: (url: string, how: "push" | "replace") => void;

  constructor(container: HTMLElement, onStep?: (url: string, how: "push" | "replace") => void) {
    this._container = container;
    this._onStep = onStep ?? ((url, how) => {
      try {
        if (how === "push") window.history.pushState({}, "", url);
        else window.history.replaceState({}, "", url);
      } catch {}
      if (how === "push") window.dispatchEvent(new PopStateEvent("popstate"));
    });
  }

  setApps(apps: RegisteredAppsTable): void {
    this._apps = apps;
  }

  render(page: PageViewState): void {
    const sameTarget = (a?: LocateTarget, b?: LocateTarget): boolean => {
      if (!a || !b || a.kind !== b.kind || a.workspace !== b.workspace) return false;
      if (a.kind === "thing" && b.kind === "thing") return a.thing === b.thing;
      if (a.kind === "person" && b.kind === "person") return a.person === b.person;
      if (a.kind === "group" && b.kind === "group") return a.group === b.group;
      return true;
    };
    const inApp =
      page.kind === "denied" &&
      !page.refused &&
      this._kept !== undefined &&
      page.routeApp === this._kept.app.id &&
      sameTarget(this._kept.target, page.routeTarget) &&
      sameSegments(this._kept.path.map((r) => r.id), page.routePath ?? []) &&
      sameSegments(this._kept.piece, page.routePiece ?? []);

    if (page.kind === "app") this._kept = page;
    else if (page.kind !== "loading" && !inApp) this._kept = undefined;

    const still = this._kept !== undefined && this._apps.byId.get(this._kept.app.id) === this._kept.app;

    if (page.kind === "loading") {
      if (still && this._kept) {
        this._mountApp(this._kept);
      } else {
        this._clear();
      }
      return;
    }
    if (page.kind === "me" || page.kind === "unknown" || page.kind === "nothing") {
      this._clear();
      return;
    }
    if (page.kind === "denied") {
      if (inApp && still && this._kept) {
        this._mountApp(this._kept);
      } else {
        this._clear();
        this._container.append(createNotAvailable());
      }
      return;
    }
    if (page.kind === "app") {
      this._mountApp(page);
      return;
    }
    // target
    this._clear();
    if (page.pick.kind === "view") {
      const ids = page.path.map((r) => r.id);
      const viewId = page.face.kind === "view" ? page.face.view : page.pick.entry.view;
      const route = createHostedRoute(page.pick.entry.route, page.piece, (nextPiece, how) => {
        this._onStep(targetPathOf(ids, page.target, { kind: "view", view: viewId }, nextPiece), how);
      });
      const c = page.pick.entry.render(this._container, {
        workspace: page.target.workspace,
        thing: page.target.kind === "thing" ? page.target.thing : undefined,
        person: page.target.kind === "person" ? page.target.person : undefined,
        group: page.target.kind === "group" ? page.target.group : undefined,
        route,
      });
      if (typeof c === "function") this._cleanup = c;
    } else if (page.pick.kind === "settings" && (page.target.kind === "workspace" || page.target.kind === "thing")) {
      openSettingsSheet({ target: page.target });
    } else if (page.pick.kind === "none") {
      this._container.append(createNoView());
    } else {
      this._container.append(createNotAvailable());
    }
  }

  dispose(): void {
    this._clear();
    this._kept = undefined;
  }

  private _mountApp(appPage: PageViewAppState): void {
    const key = appPage.app.id + "::" + appPage.path.map((r) => r.id).join("/") + "::" + appPage.piece.join("/");
    if (this._keptKey === key && this._container.childElementCount > 0) return;
    this._clear();
    this._keptKey = key;
    const ids = appPage.path.map((r) => r.id);
    const route = createHostedRoute(undefined, appPage.piece, (nextPiece, how) => {
      const url = appPage.target
        ? targetPathOf(ids, appPage.target, { kind: "app", app: appPage.app.id }, nextPiece)
        : "/?app=" + encodeURIComponent(appPage.app.id);
      this._onStep(url, how);
    });
    const c = appPage.render(this._container, route);
    if (typeof c === "function") this._cleanup = c;
  }

  private _clear(): void {
    this._keptKey = "";
    try { this._cleanup?.(); } catch {}
    this._cleanup = undefined;
    this._container.replaceChildren();
  }
}

// Upstream: apps/p4/plugins/things/folded-rows.tsx:20-76 (FoldedRows with comparator sort, Hidden fold, More button, loading/failed/empty states).
export type FoldedRowsHold<R> =
  | { readonly kind: "loading" }
  | { readonly kind: "denied" }
  | { readonly kind: "failed"; readonly error: string }
  | { readonly kind: "ready"; readonly rows: readonly R[] };

export function createFoldedRows<R>(opts: {
  readonly hold: FoldedRowsHold<R>;
  readonly order?: (a: R, b: R) => number;
  readonly hidden: (row: R) => boolean;
  readonly render: (row: R) => HTMLElement;
  readonly empty?: string;
  readonly marker: string;
  readonly more?: { readonly moreAfter: boolean; more: () => Promise<void> };
}): HTMLElement | null {
  if (opts.hold.kind === "failed") {
    const err = createActionError();
    err.set(opts.hold.error || "Something went wrong.");
    return err.el;
  }
  if (opts.hold.kind !== "ready") return null;
  const sorted = opts.order ? [...opts.hold.rows].sort(opts.order) : [...opts.hold.rows];
  if (sorted.length === 0) {
    if (!opts.empty) return null;
    const p = document.createElement("p");
    p.className = "pg-things-faded";
    p.textContent = opts.empty;
    return p;
  }
  const wrap = document.createElement("div");
  wrap.className = "pg-things-fields";
  wrap.dataset.thingsRows = opts.marker;

  const shownUl = document.createElement("ul");
  shownUl.className = "pg-things-rows";
  const folded: R[] = [];
  for (const row of sorted) {
    if (opts.hidden(row)) folded.push(row);
    else shownUl.append(opts.render(row));
  }
  wrap.append(shownUl);

  if (folded.length > 0) {
    const det = document.createElement("details");
    det.dataset.thingsHiddenFold = opts.marker;
    const sum = document.createElement("summary");
    sum.className = "pg-things-fold-summary";
    const chev = document.createElement("span");
    chev.className = "pg-things-fold-chev";
    chev.textContent = "▸";
    sum.append(chev, "Hidden");
    const hidUl = document.createElement("ul");
    hidUl.className = "pg-things-rows";
    for (const row of folded) hidUl.append(opts.render(row));
    det.append(sum, hidUl);
    wrap.append(det);
  }

  const moreErr = createActionError();
  if (opts.more?.moreAfter) {
    const moreBtn = document.createElement("button");
    moreBtn.type = "button";
    moreBtn.className = "pg-btn-secondary";
    moreBtn.dataset.thingsMore = opts.marker;
    moreBtn.textContent = "More";
    moreBtn.onclick = async () => {
      moreBtn.disabled = true;
      moreErr.clear();
      try {
        await opts.more!.more();
      } catch (e: any) {
        moreErr.set(e?.message || "Could not load more.");
        moreBtn.disabled = false;
      }
    };
    wrap.append(moreBtn);
  }
  wrap.append(moreErr.el);
  return wrap;
}

// Upstream: apps/p4/plugins/things/manage-dialog.tsx:11-31 (ManageDialog part="what" & part="share").
export function openManageDialog(opts: {
  readonly workspace: string;
  readonly part: "what" | "share";
  readonly thing?: string;
  readonly triggerEl?: HTMLElement | null;
  readonly onChanged?: () => void;
}): void {
  if (opts.part === "share") {
    openWhoMaySheet(opts.workspace, opts.thing || opts.workspace, "Who may", opts.triggerEl);
    return;
  }
  const narrow = typeof window.matchMedia === "function" ? window.matchMedia("(max-width: 47.99rem)").matches : window.innerWidth < 768;
  const wrap = document.createElement("div");
  wrap.className = "pg-things-part";
  wrap.dataset.thingsManage = "what";
  const body = document.createElement("div");
  body.className = "pg-things-fields";
  const errHandle = createActionError();
  wrap.append(errHandle.el, body);
  let disposed = false;

  let hereRowsAcc: any[] = [];
  let aboveRowsAcc: any[] = [];
  let hereNextOffset = 0;
  let aboveNextOffset = 0;
  let hereMoreAfter = false;
  let aboveMoreAfter = false;
  const PAGE_LIMIT = 25;

  const fetchPage = async (hOff: number, aOff: number, append: boolean) => {
    const params = new URLSearchParams();
    if (opts.workspace) params.set("workspace", opts.workspace);
    params.set("limit", String(PAGE_LIMIT));
    if (hOff > 0) params.set("hereOffset", String(hOff));
    if (aOff > 0) params.set("aboveOffset", String(aOff));
    const snap = await apiFetch<any>("/api/things/managed?" + params.toString());
    if (disposed) return null;
    const hRows = Array.isArray(snap.here) ? snap.here : [];
    const aRows = Array.isArray(snap.above) ? snap.above : [];
    hereRowsAcc = append ? [...hereRowsAcc, ...hRows] : hRows;
    aboveRowsAcc = append ? [...aboveRowsAcc, ...aRows] : aRows;
    hereNextOffset = Number(snap.hereNextOffset ?? hereRowsAcc.length);
    aboveNextOffset = Number(snap.aboveNextOffset ?? aboveRowsAcc.length);
    hereMoreAfter = Boolean(snap.hereMoreAfter);
    aboveMoreAfter = Boolean(snap.aboveMoreAfter);
    return snap;
  };

  const load = async () => {
    errHandle.clear();
    try {
      const snap = await fetchPage(0, 0, false);
      if (disposed || !snap) return;
      const renderContent = () => {
        body.replaceChildren();
        const head = document.createElement("div");
        head.className = "pg-things-btn-row";
        if (snap.canHide) {
          const lbl = document.createElement("label");
          lbl.className = "pg-things-check-row";
          const cb = document.createElement("input");
          cb.type = "checkbox";
          cb.dataset.thingsShowsThings = "";
          cb.checked = Boolean(snap.showsThings);
          cb.onchange = async () => {
            cb.disabled = true;
            errHandle.clear();
            try {
              await apiFetch("/api/things/managed", {
                method: "PATCH",
                body: JSON.stringify({ workspace: snap.workspace, showsThings: cb.checked }),
              });
              opts.onChanged?.();
              await load();
            } catch (e: any) {
              cb.checked = !cb.checked;
              errHandle.set(e?.message || "Failed to update.");
              cb.disabled = false;
            }
          };
          lbl.append(cb, "Show things from above");
          head.append(lbl);
        }
        if (snap.canAdd) {
          const addBtn = document.createElement("button");
          addBtn.type = "button";
          addBtn.className = "pg-btn-secondary";
          addBtn.dataset.thingsAdd = "";
          addBtn.textContent = "Add";
          addBtn.onclick = () => openAddThingSheet({
            workspace: snap.workspace,
            workspaceName: snap.name,
            triggerEl: addBtn,
            onAdded: () => { opts.onChanged?.(); void load(); },
          });
          head.append(addBtn);
        }
        body.append(head);

        const renderThingRow = (row: any): HTMLElement => {
          const li = document.createElement("li");
          li.className = "pg-things-row";
          if (narrow) li.dataset.narrow = "";
          li.dataset.thingsRow = row.id;
          if (row.letIn === false) li.dataset.thingsBare = "";
          if (row.hidden) li.dataset.thingsHidden = "";

          const label = nameOfThing(row.kind, row.name);
          const canOpen = row.letIn !== false;
          const canShare = row.letIn === false && snap.canManage;
          if (canOpen || canShare) {
            const btn = document.createElement("button");
            btn.type = "button";
            btn.className = "pg-things-link-btn";
            btn.dataset.thingsOpen = row.id;
            btn.setAttribute(PANE_OPENS, canShare ? ("share:" + row.id) : ("thing:" + row.id));
            btn.textContent = label;
            btn.onclick = () => {
              if (canShare) {
                openManageDialog({ workspace: snap.workspace, part: "share", thing: row.id, triggerEl: btn });
              } else {
                openThingViaViewHost(snap.workspace, row.id, { kind: row.kind, view: row.view });
              }
            };
            li.append(btn);
          } else {
            const span = document.createElement("span");
            span.className = "pg-things-faded";
            span.textContent = label;
            li.append(span);
          }
          if (row.fixed) {
            const lock = document.createElement("span");
            lock.dataset.thingsFixed = row.id;
            lock.setAttribute("aria-label", "Fixed");
            lock.textContent = "🔒";
            li.append(lock);
          }
          if (row.letIn === false) {
            const tag = document.createElement("span");
            tag.className = "pg-things-faded";
            tag.textContent = "Not let in";
            li.append(tag);
          }
          if (row.from) {
            const from = document.createElement("span");
            from.className = "pg-things-faded";
            from.dataset.thingsFrom = "above";
            from.textContent = "from " + row.from;
            li.append(from);
          }
          if (!row.here && snap.canHide) {
            const hideCb = document.createElement("input");
            hideCb.type = "checkbox";
            hideCb.dataset.thingsHide = row.id;
            hideCb.setAttribute("aria-label", "Shown here");
            hideCb.checked = !row.hidden;
            hideCb.onchange = async () => {
              hideCb.disabled = true;
              try {
                await apiFetch("/api/things/managed", {
                  method: "PATCH",
                  body: JSON.stringify({ workspace: snap.workspace, thingId: row.id, shown: hideCb.checked }),
                });
                opts.onChanged?.();
                await load();
              } catch (e: any) {
                hideCb.checked = !hideCb.checked;
                errHandle.set(e?.message || "Failed to update.");
                hideCb.disabled = false;
              }
            };
            li.append(hideCb);
          }
          return li;
        };

        const hereRows = createFoldedRows({
          hold: { kind: "ready", rows: hereRowsAcc },
          order: (a: any, b: any) => String(a.name || a.id).localeCompare(String(b.name || b.id)),
          hidden: (r: any) => Boolean(r.hidden),
          render: renderThingRow,
          empty: "Nothing here yet.",
          marker: "here",
          more: {
            moreAfter: hereMoreAfter,
            more: async () => {
              const s = await fetchPage(hereNextOffset, aboveNextOffset, true);
              if (!disposed && s) renderContent();
            },
          },
        });
        if (hereRows) body.append(hereRows);

        const aboveRows = createFoldedRows({
          hold: { kind: "ready", rows: aboveRowsAcc },
          order: (a: any, b: any) => String(a.name || a.id).localeCompare(String(b.name || b.id)),
          hidden: (r: any) => Boolean(r.hidden),
          render: renderThingRow,
          marker: "above",
          more: {
            moreAfter: aboveMoreAfter,
            more: async () => {
              const s = await fetchPage(hereNextOffset, aboveNextOffset, true);
              if (!disposed && s) renderContent();
            },
          },
        });
        if (aboveRows) body.append(aboveRows);
      };
      renderContent();
    } catch (e: any) {
      if (disposed) return;
      body.replaceChildren();
      if (e?.status === 403 || e?.status === 404) {
        body.append(createNotAvailable());
      } else {
        const failed = createFoldedRows({
          hold: { kind: "failed", error: e?.message || "Failed to load things." },
          hidden: () => false,
          render: () => document.createElement("li"),
          marker: "here",
        });
        if (failed) body.append(failed);
      }
    }
  };
  openSheetFrame({ title: "What is here", children: wrap, triggerEl: opts.triggerEl, onClose: () => { disposed = true; } });
  void load();
}

// Upstream: apps/p4/plugins/things/who-may.ts:95-98 (toggled).
export function toggledCellValue(local: "none" | "given" | "withheld", others: boolean, on: boolean): "none" | "given" | "withheld" {
  if (on) return local === "withheld" && others ? "none" : "given";
  return others ? "withheld" : "none";
}

// Upstream: apps/p4/plugins/chrome/me-page.tsx:32-144 (MePage).
export function renderMePage(container: HTMLElement): () => void {
  container.replaceChildren();
  const root = document.createElement("div");
  root.className = "pg-me-page";
  root.dataset.me = "";
  let disposed = false;
  let nextCursor = "";
  let loading = true;
  let pageData: any = null;
  let personData: any = null;
  const errHandle = createActionError();

  const render = () => {
    if (disposed) return;
    root.replaceChildren();
    const me = pageData?.me;
    const head = document.createElement("header");
    head.className = "pg-me-head";
    const h1 = document.createElement("h1");
    h1.className = "pg-me-title";
    h1.textContent = me?.name || "Your page";
    if (me?.owner) {
      const chip = document.createElement("span");
      chip.className = "pg-chip";
      chip.dataset.meOwner = "";
      chip.textContent = "Owner";
      h1.append(" ", chip);
    }
    const hint = document.createElement("p");
    hint.className = "pg-me-hint";
    hint.textContent = "Only you see this page.";
    head.append(h1, hint);
    root.append(head);

    // PersonDetails (upstream apps/p4/plugins/things/person-details.tsx:17-68).
    if (me?.person && personData) {
      const detailsSec = document.createElement("section");
      detailsSec.className = "pg-me-section";
      detailsSec.dataset.personDetails = me.person;
      if (personData.canRename) {
        const renameField = createRenameField({
          label: "Name",
          value: personData.person?.name || me.name || "",
          onRename: async (nextName: string) => {
            const res = await apiFetch<any>("/api/things/persons/" + encodeURIComponent(me.person), {
              method: "PATCH",
              body: JSON.stringify({ name: nextName }),
            });
            if (res?.person) {
              personData.person = res.person;
              if (pageData?.me) pageData.me.name = res.person.name;
              render();
            }
          },
        });
        detailsSec.append(renameField.el);
      }
      const gHead = document.createElement("h2");
      gHead.className = "pg-me-sec-title";
      gHead.textContent = "Groups";
      detailsSec.append(gHead);
      const groups: any[] = Array.isArray(personData.groups) ? personData.groups : [];
      if (groups.length === 0) {
        const empty = document.createElement("p");
        empty.className = "pg-me-hint";
        empty.textContent = "Not in any group.";
        detailsSec.append(empty);
      } else {
        const tbl = document.createElement("table");
        tbl.className = "pg-me-table";
        for (const g of groups) {
          const tr = document.createElement("tr");
          const td1 = document.createElement("td");
          td1.textContent = g.name || g.group;
          const td2 = document.createElement("td");
          td2.textContent = g.source?.kind || "manual";
          tr.append(td1, td2);
          tbl.append(tr);
        }
        detailsSec.append(tbl);
      }
      root.append(detailsSec);
    }

    // Personal preferences (language/locale) (upstream apps/p4/plugins/chrome/me-page.tsx, translations-de).
    const prefSec = document.createElement("section");
    prefSec.className = "pg-me-section";
    prefSec.dataset.preferences = "";
    const prefHead = document.createElement("h2");
    prefHead.className = "pg-me-sec-title";
    prefHead.textContent = t("preferences");
    const langRow = document.createElement("div");
    langRow.className = "pg-me-pref-row";
    const langLbl = document.createElement("label");
    langLbl.textContent = t("language");
    langLbl.setAttribute("for", "pg-me-locale-select");
    const langSel = document.createElement("select");
    langSel.id = "pg-me-locale-select";
    langSel.className = "pg-me-pref-select";
    langSel.dataset.meLocale = "";
    const curLocale = (() => {
      try {
        const p = getShell().getState()?.preferences?.locale;
        return p === "de" || p === "en" || p === "system" ? p : "en";
      } catch {
        return "en";
      }
    })();
    for (const optDef of [
      { value: "en", label: "English" },
      { value: "de", label: "Deutsch" },
      { value: "system", label: t("browserLanguage") },
    ]) {
      const opt = document.createElement("option");
      opt.value = optDef.value;
      opt.textContent = optDef.label;
      if (optDef.value === curLocale) opt.selected = true;
      langSel.append(opt);
    }
    langSel.onchange = async () => {
      langSel.disabled = true;
      errHandle.clear();
      try {
        await getShell().setLocale(langSel.value as "en" | "de" | "system");
        render();
      } catch (e: any) {
        errHandle.set(e?.message || t("saveFailed"));
      } finally {
        langSel.disabled = false;
      }
    };
    langRow.append(langLbl, langSel);
    prefSec.append(prefHead, langRow);
    root.append(prefSec);

    // Your sign-ins (upstream apps/p4/plugins/chrome/me-page.tsx:56-144).
    const sec = document.createElement("section");
    sec.className = "pg-me-section";
    sec.dataset.signIns = "";
    const sh = document.createElement("h2");
    sh.className = "pg-me-sec-title";
    sh.textContent = "Your sign-ins";
    const sd = document.createElement("p");
    sd.className = "pg-me-hint";
    sd.textContent = "Every browser and device signed in as you. End one you no longer use.";
    sec.append(sh, sd, errHandle.el);

    const rows: any[] = Array.isArray(pageData?.rows) ? pageData.rows : [];
    const own = String(pageData?.ownSignIn || "");
    if (!loading) {
      const tbl = document.createElement("table");
      tbl.className = "pg-me-table";
      tbl.dataset.signInList = "";
      const tbody = document.createElement("tbody");
      const fmtWhen = (ms: number) => {
        if (!ms) return "";
        try { return new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" }).format(new Date(ms)); }
        catch { return new Date(ms).toISOString(); }
      };
      for (const row of rows) {
        const tr = document.createElement("tr");
        tr.dataset.signIn = row.id;
        const tdInfo = document.createElement("td");
        const nameEl = document.createElement("div");
        nameEl.className = "pg-me-signin-name";
        nameEl.textContent = row.label ? row.label : "A browser";
        if (own && row.id === own) {
          const badge = document.createElement("span");
          badge.className = "pg-chip";
          badge.dataset.thisBrowser = "";
          badge.textContent = "This browser";
          nameEl.append(" ", badge);
        }
        const metaEl = document.createElement("div");
        metaEl.className = "pg-me-signin-meta";
        const parts: string[] = [];
        if (row.via || row.provider) {
          const viaKey = row.provider ? ("signInVia." + row.provider) : "";
          const localizedVia = viaKey ? t(viaKey) : "";
          parts.push(localizedVia && localizedVia !== viaKey ? localizedVia : (row.via || row.provider));
        }
        if (row.created) parts.push("since " + fmtWhen(row.created));
        if (row.lastUsed) parts.push("last used " + fmtWhen(row.lastUsed));
        metaEl.textContent = parts.join(" · ");
        tdInfo.append(nameEl, metaEl);

        const tdAct = document.createElement("td");
        tdAct.className = "pg-me-signin-act";
        const btn = document.createElement("button");
        btn.type = "button";
        btn.className = "pg-btn-secondary";
        if (own && row.id === own) {
          btn.dataset.signInOut = "";
          btn.textContent = "Sign out";
          btn.onclick = async () => {
            btn.disabled = true;
            errHandle.clear();
            try {
              const tok = (() => { try { return (localStorage.getItem("p4.sign-in") || "").trim(); } catch { return ""; } })();
              if (tok) {
                const resp = await fetch("/_pig-roam/sign-out", { method: "POST", headers: { Authorization: "Bearer " + tok } });
                if (!resp.ok && resp.status !== 401) {
                  errHandle.set(resp.status === 403
                    ? "This sign-in can't be ended here: another sign-in provider made it."
                    : "Signing out didn't work. Check the connection and try again.");
                  btn.disabled = false;
                  return;
                }
              }
              try { localStorage.removeItem("p4.sign-in"); } catch {}
              window.location.replace("/_pig-roam/sign-in/owner/");
            } catch (e: any) {
              errHandle.set(e?.message || "Signing out didn't work. Check the connection and try again.");
              btn.disabled = false;
            }
          };
        } else {
          btn.dataset.signInEnd = row.id;
          btn.textContent = "End";
          btn.onclick = async () => {
            btn.disabled = true;
            errHandle.clear();
            try {
              await apiFetch("/api/me/sign-ins/" + encodeURIComponent(row.id), { method: "DELETE" });
              pageData.rows = rows.filter((r: any) => r.id !== row.id);
              render();
            } catch (e: any) {
              errHandle.set(e?.message || "Could not end sign-in.");
              btn.disabled = false;
            }
          };
        }
        tdAct.append(btn);
        tr.append(tdInfo, tdAct);
        tbody.append(tr);
      }
      tbl.append(tbody);
      sec.append(tbl);
      if (pageData?.moreAfter && nextCursor) {
        const moreBtn = document.createElement("button");
        moreBtn.type = "button";
        moreBtn.className = "pg-btn-secondary";
        moreBtn.dataset.signInsMore = "";
        moreBtn.textContent = "More";
        moreBtn.onclick = () => void load(true);
        sec.append(moreBtn);
      }
    }
    root.append(sec);
  };

  const load = async (append = false) => {
    errHandle.clear();
    try {
      const q = append && nextCursor ? "?after=" + encodeURIComponent(nextCursor) : "";
      const res = await apiFetch<any>("/api/me/sign-ins" + q);
      if (disposed) return;
      if (append && pageData) {
        pageData.rows = [...(pageData.rows || []), ...(res.rows || [])];
        pageData.moreAfter = Boolean(res.moreAfter);
      } else {
        pageData = res;
      }
      nextCursor = String(res.next || "");
      loading = false;
      if (!append && res?.me?.person) {
        apiFetch<any>("/api/things/persons/" + encodeURIComponent(res.me.person))
          .then((pd) => { if (!disposed) { personData = pd; render(); } })
          .catch(() => {});
      }
      render();
    } catch (e: any) {
      loading = false;
      errHandle.set(e?.message || "Failed to load sign-ins.");
      render();
    }
  };

  container.append(root);
  render();
  void load(false);
  return () => { disposed = true; };
}

// ─────────────────────────────────────────────────────────────────────────────
// Shared Things helpers: QUERY_MAX, matchesWords, compareNames, joinedById,
// peopleTexts, PartyPicker, PersonView, GroupView, AddThing, SettingsView, SettingsButton
// Upstream: apps/p4/plugins/things/{party-picker.tsx,person-view.tsx,group-view.tsx,
//           add-thing.tsx,settings-view.tsx,settings-button.tsx,people-lines.ts}
// ─────────────────────────────────────────────────────────────────────────────

export const QUERY_MAX = 200;

// Upstream: apps/p4/plugins/things/fold.ts (matchesWords, compareNames).
export function matchesWords(text: string, query: string): boolean {
  const words = String(query || "").trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (words.length === 0) return true;
  const tokens = String(text || "").toLowerCase().split(/[^a-z0-9]+/i).filter(Boolean);
  return words.every((w) => tokens.some((t) => t.startsWith(w)));
}

export function compareNames(a: { name?: string; id?: string }, b: { name?: string; id?: string }): number {
  const na = String(a.name || "").toLowerCase();
  const nb = String(b.name || "").toLowerCase();
  if (na !== nb) return na < nb ? -1 : 1;
  const ia = String(a.id || "");
  const ib = String(b.id || "");
  return ia < ib ? -1 : (ia > ib ? 1 : 0);
}

// Upstream: apps/p4/plugins/things/people-lines.ts:26-106 (joinedById, peopleTexts).
export interface PeopleSource {
  readonly kind: string;
  readonly person?: string;
  readonly session?: string;
  readonly thing?: string;
  readonly name?: string;
  readonly plugin?: string;
}

export interface JoinedRow<R> {
  readonly row: R;
  readonly sources: PeopleSource[];
}

export function joinedById<R extends { readonly id: string; readonly name: string; readonly source: PeopleSource }>(
  rows: readonly R[]
): JoinedRow<R>[] {
  const map = new Map<string, JoinedRow<R>>();
  for (const r of rows) {
    const existing = map.get(r.id);
    if (existing) existing.sources.push(r.source);
    else map.set(r.id, { row: r, sources: [r.source] });
  }
  return Array.from(map.values()).sort((a, b) => compareNames(a.row, b.row));
}

export function formatPeopleSources(sources: readonly PeopleSource[]): string {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const s of sources) {
    let text = "Added by hand";
    if (s.kind === "manual" || s.kind === "person" || s.kind === "agent") text = "Added by hand";
    else if (s.kind === "share") text = "Through a share";
    else if (s.kind === "provider") text = "From " + (s.name || "provider");
    else if (s.kind === "plugin") text = "From " + (s.plugin || "plugin");
    else if (s.kind === "thing") text = "From " + (s.thing || "thing");
    if (!seen.has(text)) {
      seen.add(text);
      out.push(text);
    }
  }
  return out.join(", ");
}

export function formatGroupManager(managedBy: any, wsName?: string): string {
  if (!managedBy || typeof managedBy !== "object") return "Managed by the owners";
  switch (managedBy.kind) {
    case "workspace":
      return wsName ? ("Managed by " + wsName) : "Managed by a workspace elsewhere";
    case "people":
      return "Managed by the owners";
    case "share":
      return "A share's guests";
    case "provider":
      return "From " + (managedBy.name || "provider");
    case "plugin":
      return "From " + (managedBy.plugin || "plugin");
    default:
      return "Managed by the owners";
  }
}

// Upstream: apps/p4/plugins/things/party-picker.tsx:21-130 (PartyPicker).
export interface PartyPickerRow {
  readonly id: string;
  readonly partyKey: string;
  readonly party: { readonly kind: string; readonly person?: string; readonly group?: string; readonly session?: string };
  readonly name: string;
  readonly unnamed?: boolean;
}

export interface PartyPickerHandle {
  readonly el: HTMLElement;
  setDisabled(disabled: boolean): void;
  dispose(): void;
}

export function createPartyPicker(opts: {
  workspace: string;
  purpose: "people" | "agents" | "inviteGroup";
  parties?: "persons";
  label?: string;
  disabled?: boolean;
  onPick: (row: PartyPickerRow) => void | Promise<void>;
}): PartyPickerHandle {
  const root = document.createElement("div");
  root.className = "pg-things-fields";
  root.dataset.thingsPicker = opts.purpose;

  const lbl = document.createElement("label");
  lbl.className = "pg-things-rename-label";
  lbl.textContent = opts.label || "Search";
  const input = document.createElement("input");
  input.type = "search";
  input.className = "pg-form-input";
  input.dataset.thingsPickerQuery = "";
  input.maxLength = QUERY_MAX;
  input.placeholder = "Search...";
  lbl.append(input);

  const errHandle = createActionError();
  const listHost = document.createElement("div");
  root.append(lbl, errHandle.el, listHost);

  let disabled = Boolean(opts.disabled);
  let disposed = false;
  let allRows: PartyPickerRow[] = [];
  let agentRows: PartyPickerRow[] = [];
  let agentNext: any = null;
  let agentMore = false;
  let debounceTimer: number | undefined;
  let abortCtrl: AbortController | null = null;

  const normalizeRow = (r: any): PartyPickerRow => ({
    id: String(r?.partyKey || r?.id || ""),
    partyKey: String(r?.partyKey || r?.id || ""),
    party: r?.party || { kind: "everyone" },
    name: r?.unnamed ? "an agent" : String(r?.name || r?.partyKey || ""),
    unnamed: Boolean(r?.unnamed),
  });

  const renderRows = (rows: readonly PartyPickerRow[], showMore: boolean) => {
    listHost.replaceChildren();
    const ul = document.createElement("ul");
    ul.className = "pg-things-rows";
    ul.dataset.thingsRows = "picker-" + opts.purpose;
    for (const row of rows) {
      const li = document.createElement("li");
      li.className = "pg-things-row";
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "pg-things-row-btn";
      btn.dataset.thingsPick = row.id;
      btn.disabled = disabled;
      btn.textContent = row.name || row.partyKey;
      btn.onclick = () => {
        if (disabled) return;
        void opts.onPick(row);
      };
      li.append(btn);
      ul.append(li);
    }
    listHost.append(ul);
    if (showMore) {
      const moreBtn = document.createElement("button");
      moreBtn.type = "button";
      moreBtn.className = "pg-btn-secondary";
      moreBtn.dataset.thingsMore = "";
      moreBtn.textContent = "More";
      moreBtn.onclick = () => void fetchAgents(input.value, true);
      listHost.append(moreBtn);
    }
  };

  const renderWhole = () => {
    const q = input.value;
    const filtered = allRows
      .filter((r) => (!opts.parties || r.party.kind === "person") && matchesWords(r.name, q))
      .sort(compareNames);
    renderRows(filtered, false);
  };

  const fetchWhole = async () => {
    errHandle.clear();
    try {
      const qs = new URLSearchParams();
      if (opts.workspace) qs.set("workspace", opts.workspace);
      qs.set("purpose", opts.purpose);
      const res = await apiFetch<any>("/api/things/picker?" + qs.toString());
      if (disposed) return;
      allRows = (Array.isArray(res?.rows) ? res.rows : []).map(normalizeRow);
      renderWhole();
    } catch (e: any) {
      if (!disposed) errHandle.set(e?.message || "Failed to load list.");
    }
  };

  const fetchAgents = async (q: string, append: boolean) => {
    if (abortCtrl) abortCtrl.abort();
    abortCtrl = new AbortController();
    errHandle.clear();
    try {
      const qs = new URLSearchParams();
      if (opts.workspace) qs.set("workspace", opts.workspace);
      qs.set("purpose", "agents");
      if (q.trim()) qs.set("query", q.trim().slice(0, QUERY_MAX));
      if (append && agentNext) qs.set("after", JSON.stringify(agentNext));
      const res = await apiFetch<any>("/api/things/picker?" + qs.toString(), { signal: abortCtrl.signal });
      if (disposed) return;
      const incoming = (Array.isArray(res?.rows) ? res.rows : []).map(normalizeRow);
      if (append) {
        const seen = new Set(agentRows.map((r) => r.partyKey));
        for (const r of incoming) {
          if (!seen.has(r.partyKey)) {
            seen.add(r.partyKey);
            agentRows.push(r);
          }
        }
      } else {
        agentRows = incoming;
      }
      agentNext = res?.next || null;
      agentMore = Boolean(res?.moreAfter && agentNext);
      renderRows(agentRows, agentMore);
    } catch (e: any) {
      if (!disposed && e?.name !== "AbortError") errHandle.set(e?.message || "Failed to load agents.");
    }
  };

  input.addEventListener("input", () => {
    if (opts.purpose === "agents") {
      if (debounceTimer !== undefined) window.clearTimeout(debounceTimer);
      debounceTimer = window.setTimeout(() => { void fetchAgents(input.value, false); }, 300);
    } else {
      renderWhole();
    }
  });

  if (opts.purpose === "agents") void fetchAgents("", false);
  else void fetchWhole();

  return {
    el: root,
    setDisabled(next: boolean) {
      disabled = Boolean(next);
      root.querySelectorAll<HTMLButtonElement>("[data-things-pick]").forEach((b) => { b.disabled = disabled; });
    },
    dispose() {
      disposed = true;
      if (debounceTimer !== undefined) window.clearTimeout(debounceTimer);
      if (abortCtrl) abortCtrl.abort();
    },
  };
}

// Upstream: apps/p4/plugins/things/person-view.tsx:24-85 (PersonView).
export function openPersonViewSheet(workspace: string, person: string, triggerEl?: HTMLElement | null): void {
  const wrap = document.createElement("div");
  wrap.className = "pg-things-person-page";
  wrap.dataset.thingsPerson = person;
  const errHandle = createActionError();
  wrap.append(errHandle.el);
  let disposed = false;
  let sheet: SheetFrameHandle | null = null;
  let thingSettingsCleanup: (() => void) | null = null;

  const load = async () => {
    errHandle.clear();
    try {
      const qs = new URLSearchParams({ person });
      if (workspace) qs.set("workspace", workspace);
      const [loc, meRes] = await Promise.all([
        apiFetch<any>("/api/things/locate?" + qs.toString()),
        apiFetch<any>("/api/me/sign-ins").catch(() => null),
      ]);
      if (disposed) return;
      wrap.replaceChildren();
      if (!loc || loc.kind !== "ready" || loc.placement !== "people" || !loc.partyRow) {
        wrap.append(createNotAvailable());
        return;
      }
      const row = loc.partyRow;
      const through: string | null = loc.through || null;
      const me = meRes?.me;
      const own = me?.person === person;

      const head = document.createElement("header");
      const h1 = document.createElement("h1");
      h1.className = "pg-things-page-title";
      h1.append(document.createTextNode(row.name || person));
      const addMark = (marker: string, text: string) => {
        const chip = document.createElement("span");
        chip.className = "pg-chip";
        chip.dataset.thingsPersonMark = marker;
        chip.textContent = text;
        h1.append(chip);
      };
      if (own) addMark("you", "You");
      if (row.owner) addMark("owner", "Owner");
      if (row.hidden) addMark("hidden", "Hidden here");
      head.append(h1);

      if (row.from || through) {
        const desc = document.createElement("div");
        desc.className = "pg-things-page-desc";
        if (through) {
          const throughSpan = document.createElement("span");
          throughSpan.dataset.thingsPersonThrough = through;
          throughSpan.textContent = "through " + through;
          desc.append(throughSpan);
          const gQs = new URLSearchParams({ group: through });
          if (workspace) gQs.set("workspace", workspace);
          apiFetch<any>("/api/things/locate?" + gQs.toString())
            .then((gl) => { if (!disposed && gl?.kind === "ready" && gl?.partyRow?.name) throughSpan.textContent = "through " + gl.partyRow.name; })
            .catch(() => {});
        }
        if (row.from) {
          const fromEl = document.createElement("span");
          fromEl.dataset.thingsFrom = "above";
          fromEl.textContent = "from " + row.from;
          desc.append(fromEl);
        }
        head.append(desc);
      }
      wrap.append(head);

      // PersonDetails (shown for self or owner; upstream person-details.tsx:17-68).
      if (own || me?.owner) {
        try {
          const pd = await apiFetch<any>("/api/things/persons/" + encodeURIComponent(person));
          if (!disposed && pd) {
            const det = document.createElement("section");
            det.className = "pg-me-section";
            det.dataset.personDetails = person;
            if (pd.canRename) {
              const rf = createRenameField({
                label: "Name",
                value: pd.person?.name || row.name || "",
                onRename: async (nextName: string) => {
                  await apiFetch("/api/things/persons/" + encodeURIComponent(person), {
                    method: "PATCH",
                    body: JSON.stringify({ name: nextName }),
                  });
                  await load();
                },
              });
              det.append(rf.el);
            }
            const gh = document.createElement("h2");
            gh.className = "pg-me-sec-title";
            gh.textContent = "Groups";
            det.append(gh);
            const rawGroups: any[] = Array.isArray(pd.groups) ? pd.groups : [];
            const joined = joinedById(rawGroups.map((g: any) => ({
              id: String(g.group || ""),
              name: String(g.name || g.group || ""),
              source: g.source || { kind: "manual" },
              managedBy: g.managedBy,
            })));
            if (joined.length === 0) {
              const emp = document.createElement("p");
              emp.className = "pg-things-faded";
              emp.textContent = "Not in any group.";
              det.append(emp);
            } else {
              const tbl = document.createElement("table");
              tbl.className = "pg-me-table";
              for (const j of joined) {
                const tr = document.createElement("tr");
                const td1 = document.createElement("td");
                td1.textContent = j.row.name;
                const td2 = document.createElement("td");
                td2.textContent = formatPeopleSources(j.sources);
                tr.append(td1, td2);
                tbl.append(tr);
              }
              det.append(tbl);
            }
            wrap.append(det);
          }
        } catch {}
      }

      if (own) {
        const acctRow = document.createElement("div");
        const acctLink = document.createElement("a");
        acctLink.className = "pg-btn-secondary";
        acctLink.dataset.thingsPersonAccount = "";
        acctLink.href = "/me";
        acctLink.textContent = "Sign-ins and account";
        acctLink.onclick = (ev: MouseEvent) => {
          if (ev.metaKey || ev.ctrlKey || ev.shiftKey || ev.altKey || ev.button !== 0) return;
          ev.preventDefault();
          sheet?.close();
          getShell().setRoute("me");
        };
        acctRow.append(acctLink);
        wrap.append(acctRow);
      }
    } catch (e: any) {
      if (!disposed) errHandle.set(e?.message || "Failed to load person.");
    }
  };

  sheet = openSheetFrame({ title: "Person", children: wrap, triggerEl, onClose: () => { disposed = true; } });
  void load();
}

// Upstream: apps/p4/plugins/things/group-view.tsx:42-253 (GroupView).
export function openGroupViewSheet(workspace: string, group: string, triggerEl?: HTMLElement | null): void {
  const wrap = document.createElement("div");
  wrap.className = "pg-things-group-page";
  wrap.dataset.thingsGroup = group;
  const errHandle = createActionError();
  wrap.append(errHandle.el);
  let disposed = false;
  const narrow = typeof window.matchMedia === "function" ? window.matchMedia("(max-width: 47.99rem)").matches : window.innerWidth < 768;

  const load = async () => {
    errHandle.clear();
    try {
      const qs = new URLSearchParams({ group });
      if (workspace) qs.set("workspace", workspace);
      const loc = await apiFetch<any>("/api/things/locate?" + qs.toString());
      if (disposed) return;
      wrap.replaceChildren();
      if (!loc || loc.kind !== "ready" || ((loc.placement !== "people" || !loc.partyRow) && (loc.placement !== "group" || !loc.groupRow))) {
        wrap.append(createNotAvailable());
        return;
      }
      const row = loc.placement === "group"
        ? { name: loc.groupRow.name || group, group: loc.groupRow.group || group, hidden: false, from: "" }
        : loc.partyRow;
      let groupInfo: any = null;
      let groupDenied = false;
      try {
        const gRes = await apiFetch<any>("/api/things/groups/" + encodeURIComponent(group));
        groupInfo = gRes?.group || null;
      } catch (e: any) {
        if (e?.status === 403 || e?.status === 404) groupDenied = true;
        else throw e;
      }
      if (disposed) return;

      const head = document.createElement("header");
      const h1 = document.createElement("h1");
      h1.className = "pg-things-page-title";
      h1.append(document.createTextNode(row.name || groupInfo?.name || group));
      if (row.hidden) {
        const chip = document.createElement("span");
        chip.className = "pg-chip";
        chip.dataset.thingsGroupMark = "hidden";
        chip.textContent = "Hidden here";
        h1.append(chip);
      }
      head.append(h1);

      const desc = document.createElement("div");
      desc.className = "pg-things-page-desc";
      if (row.from) {
        const fromEl = document.createElement("span");
        fromEl.dataset.thingsFrom = "above";
        fromEl.textContent = "from " + row.from;
        desc.append(fromEl);
      }
      const managedBy = groupInfo?.managedBy || loc.groupRow?.managedBy;
      if (managedBy) {
        const mgrEl = document.createElement("span");
        mgrEl.dataset.thingsGroupManager = "";
        const pathMatch = managedBy.kind === "workspace" && Array.isArray(loc.path)
          ? loc.path.find((p: any) => p?.workspace === managedBy.workspace)?.name
          : undefined;
        mgrEl.textContent = formatGroupManager(managedBy, pathMatch);
        desc.append(mgrEl);
        if (managedBy.kind === "workspace" && managedBy.workspace && !pathMatch) {
          apiFetch<any>("/api/things/workspaces?workspace=" + encodeURIComponent(managedBy.workspace))
            .then((ws) => { if (!disposed && ws?.info?.name) mgrEl.textContent = formatGroupManager(managedBy, ws.info.name); })
            .catch(() => {});
        }
      }
      if (desc.childNodes.length > 0) head.append(desc);
      wrap.append(head);

      if (groupDenied) {
        const p = document.createElement("p");
        p.className = "pg-things-faded";
        p.dataset.thingsMembersHidden = "";
        p.textContent = "You can't see who is in this group.";
        wrap.append(p);
        return;
      }
      if (!groupInfo) return;

      const canChange = groupInfo.access === "change";
      const pickerAt = groupInfo.managedBy?.kind === "workspace" && groupInfo.managedBy?.workspace
        ? String(groupInfo.managedBy.workspace)
        : workspace;

      const sec = document.createElement("section");
      sec.className = "pg-things-part";
      sec.dataset.thingsMembers = "";
      const mh = document.createElement("div");
      mh.className = "pg-things-members-head";
      const h2 = document.createElement("h2");
      h2.className = "pg-me-sec-title";
      h2.textContent = "Members";
      mh.append(h2);

      const memErr = createActionError();
      if (canChange) {
        const addBtn = document.createElement("button");
        addBtn.type = "button";
        addBtn.className = "pg-btn-secondary";
        addBtn.dataset.thingsAddMember = "";
        addBtn.textContent = "Add member";
        addBtn.onclick = () => {
          const aWrap = document.createElement("div");
          aWrap.className = "pg-things-fields";
          aWrap.dataset.thingsAddMemberSheet = "";
          const aErr = createActionError();
          let aSheet: SheetFrameHandle | null = null;
          const picker = createPartyPicker({
            workspace: pickerAt,
            purpose: "people",
            parties: "persons",
            label: "Search",
            onPick: async (picked) => {
              if (picked.party.kind !== "person" || !picked.party.person) return;
              picker.setDisabled(true);
              aErr.clear();
              try {
                await apiFetch("/api/things/groups/" + encodeURIComponent(group) + "/members", {
                  method: "POST",
                  body: JSON.stringify({ person: picked.party.person }),
                });
                aSheet?.close();
                await load();
              } catch (e: any) {
                aErr.set(e?.message || "Could not add member.");
                picker.setDisabled(false);
              }
            },
          });
          aWrap.append(picker.el, aErr.el);
          aSheet = openSheetFrame({ title: "Add member", children: aWrap, triggerEl: addBtn, onClose: () => picker.dispose() });
        };
        mh.append(addBtn);
      }
      sec.append(mh, memErr.el);

      const rawMembers: any[] = Array.isArray(groupInfo.members) ? groupInfo.members : [];
      const joined = joinedById(rawMembers.map((m: any) => ({
        id: String(m.person || ""),
        name: String(m.name || m.person || ""),
        source: m.source || { kind: "manual" },
        removable: Boolean(m.removable),
      })));

      if (joined.length === 0) {
        const emp = document.createElement("p");
        emp.className = "pg-things-faded";
        emp.textContent = "Nobody in this group yet.";
        sec.append(emp);
      } else {
        const tbl = document.createElement("table");
        tbl.className = "pg-me-table";
        const tbody = document.createElement("tbody");
        for (const j of joined) {
          const pid = j.row.id;
          const tr = document.createElement("tr");
          tr.dataset.thingsMember = pid;
          const td1 = document.createElement("td");
          const openBtn = document.createElement("button");
          openBtn.type = "button";
          openBtn.className = narrow ? "pg-things-link-btn pg-things-touch" : "pg-things-link-btn";
          openBtn.dataset.thingsMemberOpen = pid;
          openBtn.textContent = j.row.name;
          openBtn.onclick = () => openPersonViewSheet(workspace, pid, openBtn);
          const srcEl = document.createElement("div");
          srcEl.className = "pg-me-hint";
          srcEl.textContent = formatPeopleSources(j.sources);
          td1.append(openBtn, srcEl);

          const removable = canChange && rawMembers.some((m: any) => m.person === pid && m.removable);
          let rmBtn: HTMLButtonElement | null = null;
          if (removable) {
            rmBtn = document.createElement("button");
            rmBtn.type = "button";
            rmBtn.className = narrow ? "pg-btn-secondary pg-things-touch" : "pg-btn-secondary";
            rmBtn.dataset.thingsMemberRemove = pid;
            rmBtn.textContent = "Remove";
            rmBtn.onclick = async () => {
              rmBtn!.disabled = true;
              memErr.clear();
              try {
                await apiFetch("/api/things/groups/" + encodeURIComponent(group) + "/members?person=" + encodeURIComponent(pid), {
                  method: "DELETE",
                });
                await load();
              } catch (e: any) {
                memErr.set(e?.message || "Could not remove member.");
                rmBtn!.disabled = false;
              }
            };
          }
          if (narrow && rmBtn) {
            td1.append(rmBtn);
            tr.append(td1);
          } else {
            tr.append(td1);
            if (rmBtn) {
              const td2 = document.createElement("td");
              td2.append(rmBtn);
              tr.append(td2);
            }
          }
          tbody.append(tr);
        }
        tbl.append(tbody);
        sec.append(tbl);
      }
      wrap.append(sec);
    } catch (e: any) {
      if (!disposed) errHandle.set(e?.message || "Failed to load group.");
    }
  };

  openSheetFrame({ title: "Group", children: wrap, triggerEl, onClose: () => { disposed = true; } });
  void load();
}

// Upstream: apps/p4/plugins/things/add-thing.tsx:60-491 (AddThing).
export function openAddThingSheet(opts: {
  workspace?: string;
  of?: string;
  part?: "make" | "link";
  overrides?: string;
  triggerEl?: HTMLElement | null;
  onAdded?: (id: string, what: "thing" | "workspace") => void;
  onClose?: () => void;
}): void {
  const wrap = document.createElement("div");
  wrap.className = "pg-things-fields";
  wrap.dataset.thingsAddThing = opts.workspace || "";
  const errHandle = createActionError();
  const body = document.createElement("div");
  body.className = "pg-things-fields";
  wrap.append(errHandle.el, body);

  let disposed = false;
  let wsData: any = null;
  let linkableRows: any[] | null = null;
  let linkableErr = "";
  let part: "make" | "link" = opts.part === "link" ? "link" : "make";
  let query = "";
  let step: { kind: "choose" } | { kind: "make"; offer: any } | { kind: "link"; row: any } = { kind: "choose" };
  let sheet: SheetFrameHandle | null = null;
  let madeResult: { id: string; what: "thing" | "workspace" } | null = null;
  let activeMakeCleanup: (() => void) | null = null;

  const kindTitle = (kind: string): string => {
    const reg = _kindTitleMap.get(kind) || _workspaceKindTitleMap.get(kind) || _ifaceHeadingMap.get(kind);
    if (reg) return reg;
    if (kind === "p4.things.plain") return "Workspace";
    if (kind === "p4.things.pi") return "PiG Roam";
    if (kind === "p4.coding.coding") return "Coding";
    if (kind === "p4.coding.project") return "Project";
    const dot = kind.lastIndexOf(".");
    const raw = dot >= 0 ? kind.slice(dot + 1) : kind;
    return raw ? raw.charAt(0).toUpperCase() + raw.slice(1) : kind;
  };

  const pluginTitle = (plugin: string): string => {
    const reg = _pluginTitleMap.get(plugin);
    if (reg) return reg;
    if (plugin === "p4.things") return "Workspaces";
    if (plugin === "p4.coding") return "Coding";
    return plugin;
  };

  const buildDefaultsUI = (kindName: string, title: string, unticked: Set<string>, onToggle: () => void): HTMLElement | null => {
    const thingKind = wsData?.kinds?.[kindName];
    const wsKind = wsData?.workspaceKinds?.[kindName];
    const dt = thingKind?.defaultTicks || wsKind?.defaultTicks || {};
    const entries: Array<{ party: "everyone" | "agents"; label: string; ticks: string[] }> = [];
    if (Array.isArray(dt.everyone) && dt.everyone.length > 0) {
      entries.push({ party: "everyone", label: "Everyone here", ticks: dt.everyone });
    }
    if (Array.isArray(dt.agents) && dt.agents.length > 0) {
      entries.push({ party: "agents", label: "Agents", ticks: dt.agents });
    }
    if (entries.length === 0) return null;
    const box = document.createElement("div");
    box.className = "pg-things-fields";
    box.dataset.thingsDefaults = kindName;
    const lead = document.createElement("p");
    lead.className = "pg-things-faded";
    lead.textContent = title + " starts with:";
    box.append(lead);
    for (const e of entries) {
      const lbl = document.createElement("label");
      lbl.className = "pg-things-check-row";
      const cb = document.createElement("input");
      cb.type = "checkbox";
      cb.checked = !unticked.has(e.party);
      cb.dataset.thingsDefault = e.party;
      cb.onchange = () => {
        if (cb.checked) unticked.delete(e.party);
        else unticked.add(e.party);
        onToggle();
      };
      const tickText = e.ticks.join(" and ");
      lbl.append(cb, document.createTextNode(e.label + " may " + tickText));
      box.append(lbl);
    }
    return box;
  };

  const withoutFrom = (unticked: Set<string>): Record<string, string> | undefined => {
    if (unticked.size === 0) return undefined;
    const out: Record<string, string> = {};
    for (const p of unticked) out[p] = "all";
    return out;
  };

  const render = () => {
    if (disposed) return;
    body.replaceChildren();
    if (!wsData) return;
    const wsId = String(wsData.info?.workspace || opts.workspace || "");
    const hasLink = Boolean(wsData.link);
    const makes: string[] = Array.isArray(wsData.makes) ? wsData.makes : [];
    const kindsMap = wsData.kinds || {};
    const wsKindsMap = wsData.workspaceKinds || {};

    if (step.kind === "choose") {
      if (hasLink) {
        const seg = document.createElement("div");
        seg.className = "pg-things-seg";
        for (const mode of ["make", "link"] as const) {
          const b = document.createElement("button");
          b.type = "button";
          b.className = "pg-things-seg-btn";
          b.dataset.thingsAddPart = mode;
          b.setAttribute("aria-pressed", part === mode ? "true" : "false");
          b.textContent = mode === "make" ? "Make" : "Link";
          b.onclick = () => {
            part = mode;
            if (mode === "link" && linkableRows === null) void loadLinkable(wsId);
            render();
          };
          seg.append(b);
        }
        body.append(seg);
      }

      const searchLbl = document.createElement("label");
      searchLbl.className = "pg-things-rename-label";
      searchLbl.textContent = "Search";
      const searchIn = document.createElement("input");
      searchIn.type = "search";
      searchIn.className = "pg-form-input";
      searchIn.dataset.thingsAddQuery = "";
      searchIn.maxLength = QUERY_MAX;
      searchIn.value = query;
      searchIn.placeholder = "Search...";
      searchIn.oninput = () => {
        query = searchIn.value;
        renderChoices(choicesHost, wsId, makes, kindsMap, wsKindsMap, hasLink);
      };
      searchLbl.append(searchIn);
      body.append(searchLbl);

      const choicesHost = document.createElement("div");
      choicesHost.className = "pg-things-fields";
      body.append(choicesHost);
      renderChoices(choicesHost, wsId, makes, kindsMap, wsKindsMap, hasLink);
      return;
    }

    if (step.kind === "make") {
      if (activeMakeCleanup) {
        try { activeMakeCleanup(); } catch {}
        activeMakeCleanup = null;
      }
      const offer = step.offer;
      const sWrap = document.createElement("div");
      sWrap.className = "pg-things-fields";
      sWrap.dataset.thingsMakeStep = offer.kind;
      const nameLbl = document.createElement("label");
      nameLbl.className = "pg-things-rename-label";
      nameLbl.textContent = "Name";
      const nameIn = document.createElement("input");
      nameIn.type = "text";
      nameIn.className = "pg-form-input";
      nameIn.dataset.thingsMakeName = "";
      nameIn.value = offer.title;
      nameLbl.append(nameIn);
      sWrap.append(nameLbl);

      let customInput: any = undefined;
      let customReady = true;
      const goBtn = document.createElement("button");
      const syncGo = () => { goBtn.disabled = nameIn.value.trim() === "" || !customReady; };
      const makeStepRenderer = _thingMakeStepMap.get(offer.kind);
      if (makeStepRenderer) {
        const makeHost = document.createElement("div");
        makeHost.className = "pg-things-fields";
        customReady = false;
        const cleanup = makeStepRenderer(makeHost, {
          workspace: wsId,
          overrides: opts.overrides,
          setInput: (inputVal: any, ready: boolean) => {
            customInput = inputVal;
            customReady = Boolean(ready);
            syncGo();
          },
        });
        if (typeof cleanup === "function") activeMakeCleanup = cleanup;
        sWrap.append(makeHost);
      }

      const unticked = new Set<string>();
      const defUI = buildDefaultsUI(offer.kind, offer.title, unticked, () => {});
      if (defUI) sWrap.append(defUI);

      const stepErr = createActionError();
      sWrap.append(stepErr.el);

      const btnRow = document.createElement("div");
      btnRow.className = "pg-things-btn-row";
      goBtn.type = "button";
      goBtn.className = "pg-btn-primary";
      goBtn.dataset.thingsMakeGo = "";
      goBtn.textContent = "Make";
      nameIn.oninput = syncGo;
      syncGo();
      goBtn.onclick = async () => {
        const trimmed = nameIn.value.trim();
        if (!trimmed || !customReady) return;
        goBtn.disabled = true;
        stepErr.clear();
        try {
          if (offer.of === "workspace") {
            const res = await apiFetch<any>("/api/things/workspaces", {
              method: "POST",
              body: JSON.stringify({ parent: wsId, kind: offer.kind, name: trimmed, without: withoutFrom(unticked) }),
            });
            madeResult = { id: String(res?.workspace || ""), what: "workspace" };
          } else {
            const res = await apiFetch<any>("/api/things/workspaces/make-thing", {
              method: "POST",
              body: JSON.stringify({
                workspace: wsId,
                kind: offer.kind,
                name: trimmed,
                input: customInput,
                without: withoutFrom(unticked),
              }),
            });
            madeResult = { id: String(res?.thing || ""), what: "thing" };
          }
          sheet?.close();
        } catch (e: any) {
          stepErr.set(e?.message || "Could not create.");
          goBtn.disabled = false;
        }
      };
      const backBtn = document.createElement("button");
      backBtn.type = "button";
      backBtn.className = "pg-btn-secondary";
      backBtn.textContent = "Cancel";
      backBtn.onclick = () => { step = { kind: "choose" }; render(); };
      btnRow.append(goBtn, backBtn);
      sWrap.append(btnRow);
      body.append(sWrap);
      return;
    }

    if (step.kind === "link") {
      const row = step.row;
      const sWrap = document.createElement("div");
      sWrap.className = "pg-things-fields";
      sWrap.dataset.thingsLinkStep = row.thing;
      const h4 = document.createElement("h4");
      h4.className = "pg-me-sec-title";
      h4.textContent = row.name || kindTitle(row.kind);
      sWrap.append(h4);

      const unticked = new Set<string>();
      const defUI = buildDefaultsUI(row.kind, row.name || kindTitle(row.kind), unticked, () => {});
      if (defUI) sWrap.append(defUI);

      const stepErr = createActionError();
      sWrap.append(stepErr.el);

      const btnRow = document.createElement("div");
      btnRow.className = "pg-things-btn-row";
      const goBtn = document.createElement("button");
      goBtn.type = "button";
      goBtn.className = "pg-btn-primary";
      goBtn.dataset.thingsLinkGo = "";
      goBtn.textContent = "Link";
      goBtn.onclick = async () => {
        goBtn.disabled = true;
        stepErr.clear();
        try {
          await apiFetch("/api/things/workspaces/link-thing", {
            method: "POST",
            body: JSON.stringify({ workspace: wsId, thing: row.thing, without: withoutFrom(unticked) }),
          });
          madeResult = { id: String(row.thing), what: "thing" };
          sheet?.close();
        } catch (e: any) {
          stepErr.set(e?.message || "Could not link.");
          goBtn.disabled = false;
        }
      };
      const backBtn = document.createElement("button");
      backBtn.type = "button";
      backBtn.className = "pg-btn-secondary";
      backBtn.textContent = "Cancel";
      backBtn.onclick = () => { step = { kind: "choose" }; render(); };
      btnRow.append(goBtn, backBtn);
      sWrap.append(btnRow);
      body.append(sWrap);
    }
  };

  const renderChoices = (
    host: HTMLElement,
    wsId: string,
    makes: string[],
    kindsMap: Record<string, any>,
    wsKindsMap: Record<string, any>,
    hasLink: boolean
  ) => {
    host.replaceChildren();
    if (part === "link" && hasLink) {
      if (linkableErr) {
        const e = createActionError(linkableErr);
        host.append(e.el);
        return;
      }
      if (linkableRows === null) return;
      const shown = linkableRows
        .filter((r) => matchesWords(r.name || "", query))
        .sort((a, b) => compareNames({ name: a.name, id: a.thing }, { name: b.name, id: b.thing }));
      if (shown.length === 0) {
        const p = document.createElement("p");
        p.className = "pg-things-faded";
        p.textContent = "Nothing to add here.";
        host.append(p);
        return;
      }
      const box = document.createElement("div");
      box.className = "pg-things-fields";
      box.dataset.thingsLinkChoices = "";
      const ul = document.createElement("ul");
      ul.className = "pg-things-rows";
      for (const r of shown) {
        const li = document.createElement("li");
        li.className = "pg-things-row";
        const btn = document.createElement("button");
        btn.type = "button";
        btn.className = "pg-things-row-btn";
        btn.dataset.thingsLink = r.thing;
        btn.textContent = r.name || kindTitle(r.kind);
        btn.onclick = () => { step = { kind: "link", row: r }; render(); };
        li.append(btn);
        ul.append(li);
      }
      box.append(ul);
      host.append(box);
      return;
    }

    // Make choices grouped by interface then plugin (upstream add-thing.tsx:166-258).
    const offers: Array<{ kind: string; of: "thing" | "workspace"; plugin: string; iface: string; title: string }> = [];
    for (const k of makes) {
      if (opts.of && k !== opts.of && kindsMap[k]?.implements !== opts.of) continue;
      if (wsKindsMap[k]) {
        offers.push({ kind: k, of: "workspace", plugin: wsKindsMap[k].plugin || "", iface: "", title: kindTitle(k) });
      } else if (kindsMap[k]) {
        offers.push({ kind: k, of: "thing", plugin: kindsMap[k].plugin || "", iface: kindsMap[k].implements || "", title: kindTitle(k) });
      }
    }
    const matched = offers.filter((o) => matchesWords(o.title, query) || matchesWords(o.kind, query));
    if (matched.length === 0) {
      const p = document.createElement("p");
      p.className = "pg-things-faded";
      p.textContent = "Nothing to add here.";
      host.append(p);
      return;
    }
    const box = document.createElement("div");
    box.className = "pg-things-fields";
    box.dataset.thingsMakeChoices = "";

    const byIface = new Map<string, typeof matched>();
    const plain: typeof matched = [];
    for (const o of matched) {
      if (o.iface) {
        const arr = byIface.get(o.iface) || [];
        arr.push(o);
        byIface.set(o.iface, arr);
      } else {
        plain.push(o);
      }
    }

    const renderPluginGroups = (container: HTMLElement, list: typeof matched) => {
      const byPlugin = new Map<string, typeof matched>();
      for (const o of list) {
        const arr = byPlugin.get(o.plugin) || [];
        arr.push(o);
        byPlugin.set(o.plugin, arr);
      }
      for (const [pl, items] of byPlugin.entries()) {
        const sec = document.createElement("div");
        sec.className = "pg-things-fields";
        sec.dataset.thingsPlugin = pl;
        if (items.length > 1 && pl) {
          const h5 = document.createElement("h5");
          h5.className = "pg-things-plugin-head";
          h5.textContent = pluginTitle(pl);
          sec.append(h5);
        }
        const ul = document.createElement("ul");
        ul.className = "pg-things-rows";
        for (const o of items.sort((a, b) => compareNames({ name: a.title, id: a.kind }, { name: b.title, id: b.kind }))) {
          const li = document.createElement("li");
          li.className = "pg-things-row";
          const btn = document.createElement("button");
          btn.type = "button";
          btn.className = "pg-things-row-btn";
          btn.dataset.thingsMake = o.kind;
          btn.textContent = o.title;
          btn.onclick = () => { step = { kind: "make", offer: o }; render(); };
          li.append(btn);
          ul.append(li);
        }
        sec.append(ul);
        container.append(sec);
      }
    };

    for (const [iface, items] of byIface.entries()) {
      const sec = document.createElement("div");
      sec.className = "pg-things-fields";
      sec.dataset.thingsInterface = iface;
      const h4 = document.createElement("h4");
      h4.className = "pg-things-group-head";
      h4.textContent = kindTitle(iface);
      sec.append(h4);
      renderPluginGroups(sec, items);
      box.append(sec);
    }
    if (plain.length > 0) renderPluginGroups(box, plain);
    host.append(box);
  };

  const loadLinkable = async (wsId: string) => {
    linkableErr = "";
    try {
      const qs = new URLSearchParams({ workspace: wsId });
      if (opts.of) qs.set("of", opts.of);
      const res = await apiFetch<any>("/api/things/workspaces/linkable?" + qs.toString());
      if (disposed) return;
      linkableRows = Array.isArray(res?.rows) ? res.rows : [];
      render();
    } catch (e: any) {
      if (!disposed) {
        linkableErr = e?.message || "Failed to load linkable things.";
        render();
      }
    }
  };

  sheet = openSheetFrame({
    title: "Add to Workspace",
    children: wrap,
    triggerEl: opts.triggerEl,
    onClose: () => {
      disposed = true;
      if (activeMakeCleanup) {
        try { activeMakeCleanup(); } catch {}
        activeMakeCleanup = null;
      }
      if (madeResult) opts.onAdded?.(madeResult.id, madeResult.what);
      else opts.onClose?.();
    },
  });

  const loadWs = async () => {
    errHandle.clear();
    try {
      const qs = opts.workspace ? "?workspace=" + encodeURIComponent(opts.workspace) : "";
      const res = await apiFetch<any>("/api/things/workspaces" + qs);
      if (disposed) return;
      wsData = res;
      wrap.dataset.thingsAddThing = String(res?.info?.workspace || "");
      wrap.dataset.thingsHeld = "";
      const titleEl = wrap.closest("[data-sheet-frame]")?.querySelector(".pg-sheet-title");
      if (titleEl && res?.info?.name) titleEl.textContent = "Add to " + res.info.name;
      if (part === "link" && res?.link) void loadLinkable(String(res?.info?.workspace || ""));
      render();
    } catch (e: any) {
      if (!disposed) errHandle.set(e?.message || "Failed to load workspace.");
    }
  };
  void loadWs();
}

// Upstream: apps/p4/plugins/things/settings-view.tsx:53-479 (Settings, WorkspaceSettings, ThingSettings,
//           FixedLine, GeneralView, ArchiveButton, Unlink, Confirm).
export type SettingsTarget =
  | { readonly kind: "workspace"; readonly workspace: string }
  | { readonly kind: "thing"; readonly workspace: string; readonly thing: string };

export function openSettingsSheet(opts: {
  target: SettingsTarget;
  triggerEl?: HTMLElement | null;
  onChanged?: () => void;
}): void {
  const narrow = typeof window.matchMedia === "function" ? window.matchMedia("(max-width: 47.99rem)").matches : window.innerWidth < 768;
  const root = document.createElement("div");
  root.className = "pg-things-part";
  root.dataset.thingsSettings = opts.target.kind;
  root.setAttribute(PANE_OPENS, opts.target.kind === "thing" ? ("thing:" + opts.target.thing) : ("workspace:" + (opts.target.workspace || "root")));
  if (narrow) root.dataset.narrow = "";
  const errHandle = createActionError();
  root.append(errHandle.el);
  let disposed = false;
  let sheet: SheetFrameHandle | null = null;
  let thingSettingsCleanup: (() => void) | null = null;

  const makeSection = (title: string, marker: string, first: boolean, mount: (body: HTMLElement) => void): HTMLElement => {
    const det = document.createElement("details");
    det.className = "pg-things-section";
    det.dataset.thingsSection = marker;
    det.open = !narrow || first;
    const sum = document.createElement("summary");
    sum.className = "pg-things-section-toggle";
    sum.dataset.thingsSectionToggle = marker;
    sum.textContent = title;
    const fields = document.createElement("div");
    fields.className = "pg-things-section-fields";
    fields.dataset.thingsSectionFields = marker;
    det.append(sum, fields);
    const sync = () => {
      if (det.open) {
        if (fields.childElementCount === 0) mount(fields);
      } else {
        fields.replaceChildren();
      }
    };
    sync();
    det.addEventListener("toggle", sync);
    return det;
  };

  const openUnlinkConfirm = (
    workspace: string,
    thing: string,
    name: string,
    initialExpect: "remove" | "delete",
    trigger: HTMLElement
  ) => {
    let expect: "remove" | "delete" = initialExpect;
    const cWrap = document.createElement("div");
    cWrap.className = "pg-things-fields";
    let cSheet: SheetFrameHandle | null = null;
    const renderConfirm = () => {
      cWrap.replaceChildren();
      cWrap.dataset.thingsConfirm = expect;
      const titleEl = cWrap.closest("[data-sheet-frame]")?.querySelector(".pg-sheet-title");
      if (titleEl) titleEl.textContent = expect === "delete" ? "Delete" : "Remove from here";
      const p = document.createElement("p");
      p.className = "pg-things-faded";
      p.textContent = expect === "delete"
        ? ("Delete " + name + "? This was its last place: it goes for everyone.")
        : ("Remove " + name + " from here? It stays where else it is linked.");
      const cErr = createActionError();
      const row = document.createElement("div");
      row.className = "pg-things-btn-row";
      const yesBtn = document.createElement("button");
      yesBtn.type = "button";
      yesBtn.className = "pg-things-btn-danger";
      yesBtn.dataset.thingsConfirmYes = "";
      yesBtn.textContent = expect === "delete" ? "Delete" : "Remove from here";
      yesBtn.onclick = async () => {
        yesBtn.disabled = true;
        cErr.clear();
        try {
          await apiFetch("/api/things/workspaces/unlink-thing", {
            method: "POST",
            body: JSON.stringify({ workspace, thing, expect }),
          });
          cSheet?.close();
          sheet?.close();
          opts.onChanged?.();
          openSettingsSheet({ target: { kind: "workspace", workspace }, onChanged: opts.onChanged });
        } catch (e: any) {
          if (expect === "remove" && e?.messageKey === "lastLink") {
            expect = "delete";
            renderConfirm();
            return;
          }
          cErr.set(e?.message || "Could not update.");
          yesBtn.disabled = false;
        }
      };
      const cancelBtn = document.createElement("button");
      cancelBtn.type = "button";
      cancelBtn.className = "pg-btn-secondary";
      cancelBtn.textContent = "Cancel";
      cancelBtn.onclick = () => cSheet?.close();
      row.append(yesBtn, cancelBtn);
      cWrap.append(p, cErr.el, row);
    };
    cSheet = openSheetFrame({
      title: expect === "delete" ? "Delete" : "Remove from here",
      children: cWrap,
      triggerEl: trigger,
      onClose: () => {},
    });
    renderConfirm();
  };

  const load = async () => {
    errHandle.clear();
    try {
      if (opts.target.kind === "workspace") {
        const wsId = opts.target.workspace;
        const qs = wsId ? "?workspace=" + encodeURIComponent(wsId) : "";
        const res = await apiFetch<any>("/api/things/workspaces" + qs);
        if (disposed) return;
        root.replaceChildren();
        const info = res?.info;
        if (!info || info.present !== true) {
          root.append(createNotAvailable());
          return;
        }
        const parent = info.parent ? String(info.parent) : "";
        const canRename = Boolean(parent && res.parentRename);
        const canArchive = Boolean(parent && res.parentLink);

        root.append(
          makeSection("General", "general", true, (body) => {
            const gBox = document.createElement("div");
            gBox.className = "pg-things-fields";
            gBox.dataset.thingsGeneral = "held";
            const gErr = createActionError();
            if (canRename) {
              const rf = createRenameField({
                label: "Name",
                value: info.name || "",
                onRename: async (nextName: string) => {
                  await apiFetch("/api/things/workspaces", {
                    method: "PATCH",
                    body: JSON.stringify({ parent, workspace: info.workspace, name: nextName }),
                  });
                  opts.onChanged?.();
                  await load();
                },
              });
              gBox.append(rf.el);

              const owLbl = document.createElement("label");
              owLbl.className = "pg-things-rename-label";
              owLbl.textContent = "Opens with";
              const sel = document.createElement("select");
              sel.className = "pg-form-input";
              sel.dataset.thingsOpensWith = "";
              const viewOptions: Array<{ value: string; label: string }> = [
                { value: "", label: "Its default view" },
                { value: "coding", label: "Coding" },
                { value: "admin", label: "Super Admin" },
              ];
              const populateOptions = (extra: Array<{ value: string; label: string }>) => {
                sel.replaceChildren();
                const seen = new Set<string>();
                for (const vo of [...viewOptions, ...extra]) {
                  if (seen.has(vo.value)) continue;
                  seen.add(vo.value);
                  const opt = document.createElement("option");
                  opt.value = vo.value;
                  opt.textContent = vo.label;
                  opt.dataset.thingsView = vo.value;
                  if ((info.view || "") === vo.value) opt.selected = true;
                  sel.append(opt);
                }
              };
              populateOptions([]);
              void resolveViewChoices({ kind: "workspace", workspace: info.workspace }, "page").then((choices) => {
                if (disposed || !choices) return;
                const extra = choices
                  .filter((c): c is { readonly kind: "view"; readonly view: string; readonly title: string } => c.kind === "view")
                  .map((c) => ({ value: c.view, label: c.title }));
                populateOptions(extra);
              });
              sel.onchange = async () => {
                gErr.clear();
                try {
                  await apiFetch("/api/things/workspaces", {
                    method: "PATCH",
                    body: JSON.stringify({ parent, workspace: info.workspace, view: sel.value }),
                  });
                  opts.onChanged?.();
                } catch (e: any) {
                  gErr.set(e?.message || "Could not update default view.");
                }
              };
              owLbl.append(sel);
              gBox.append(owLbl);
            } else {
              const h4 = document.createElement("h4");
              h4.className = "pg-me-sec-title";
              h4.dataset.thingsName = "";
              h4.textContent = info.name || info.workspace;
              gBox.append(h4);
            }
            gBox.append(gErr.el);
            body.append(gBox);

            if (canArchive) {
              const aErr = createActionError();
              const aBtn = document.createElement("button");
              aBtn.type = "button";
              aBtn.className = "pg-btn-secondary";
              aBtn.dataset.thingsArchive = "archive";
              aBtn.textContent = "Archive";
              aBtn.onclick = async () => {
                aBtn.disabled = true;
                aErr.clear();
                try {
                  await apiFetch("/api/things/workspaces/archive", {
                    method: "POST",
                    body: JSON.stringify({ parent, workspace: info.workspace, archived: true }),
                  });
                  opts.onChanged?.();
                  sheet?.close();
                } catch (e: any) {
                  aErr.set(e?.message || "Could not archive workspace.");
                  aBtn.disabled = false;
                }
              };
              body.append(aBtn, aErr.el);
            }
          }),
          makeSection("What is here", "what", false, (body) => {
            const addBtn = document.createElement("button");
            addBtn.type = "button";
            addBtn.className = "pg-btn-secondary";
            addBtn.dataset.thingsAdd = "";
            addBtn.setAttribute(PANE_OPENS, "add:" + info.workspace);
            addBtn.textContent = "Add";
            addBtn.onclick = () => openAddThingSheet({
              workspace: info.workspace,
              triggerEl: addBtn,
              onAdded: () => { opts.onChanged?.(); void load(); },
            });
            body.append(addBtn);
          }),
          makeSection("Who is here", "who", false, (body) => {
            const btn = document.createElement("button");
            btn.type = "button";
            btn.className = "pg-btn-secondary";
            btn.setAttribute(PANE_OPENS, "people:" + info.workspace);
            btn.textContent = "Open Who is here";
            btn.onclick = () => openWhoIsHereSheet(info.workspace, btn);
            body.append(btn);
          }),
          makeSection("Who may", "who-may", false, (body) => {
            const btn = document.createElement("button");
            btn.type = "button";
            btn.className = "pg-btn-secondary";
            btn.setAttribute(PANE_OPENS, "share:" + info.workspace);
            btn.textContent = "Open Who may";
            btn.onclick = () => openWhoMaySheet(info.workspace, info.workspace, "Who may", btn);
            body.append(btn);
          })
        );
        return;
      }

      // ThingSettings (upstream apps/p4/plugins/things/settings-view.tsx:100-175).
      const { workspace, thing } = opts.target;
      const qs = new URLSearchParams({ thing });
      if (workspace) qs.set("workspace", workspace);
      const [loc, wsRes] = await Promise.all([
        apiFetch<any>("/api/things/locate?" + qs.toString()),
        apiFetch<any>("/api/things/workspaces" + (workspace ? "?workspace=" + encodeURIComponent(workspace) : "")),
      ]);
      if (disposed) return;
      root.replaceChildren();
      if (!loc || loc.kind !== "ready" || !loc.thingRow) {
        root.append(createNotAvailable());
        return;
      }
      const row = loc.thingRow;
      const wsId = String(wsRes?.info?.workspace || workspace || "");
      const whoMaySec = makeSection("Who may", "who-may", !row.letIn, (body) => {
        const btn = document.createElement("button");
        btn.type = "button";
        btn.className = "pg-btn-secondary";
        btn.setAttribute(PANE_OPENS, "share:" + thing);
        btn.textContent = "Open Who may";
        btn.onclick = () => openWhoMaySheet(wsId, thing, "Who may", btn);
        body.append(btn);
      });
      if (!row.letIn) {
        root.append(whoMaySec);
        return;
      }

      const generalSec = makeSection("General", "general", true, (body) => {
        if (row.here) {
          const gBox = document.createElement("div");
          gBox.className = "pg-things-fields";
          gBox.dataset.thingsGeneral = "held";
          const gErr = createActionError();
          if (wsRes?.rename) {
            const rf = createRenameField({
              label: "Name",
              value: row.name || "",
              onRename: async (nextName: string) => {
                await apiFetch("/api/things/workspaces/thing", {
                  method: "PATCH",
                  body: JSON.stringify({ workspace: wsId, thing, name: nextName }),
                });
                opts.onChanged?.();
                await load();
              },
            });
            gBox.append(rf.el);

            const owLbl = document.createElement("label");
            owLbl.className = "pg-things-rename-label";
            owLbl.textContent = "Opens with";
            const sel = document.createElement("select");
            sel.className = "pg-form-input";
            sel.dataset.thingsOpensWith = "";
            for (const vo of [{ value: "", label: "Its default view" }]) {
              const opt = document.createElement("option");
              opt.value = vo.value;
              opt.textContent = vo.label;
              opt.dataset.thingsView = vo.value;
              sel.append(opt);
            }
            sel.onchange = async () => {
              gErr.clear();
              try {
                await apiFetch("/api/things/workspaces/thing", {
                  method: "PATCH",
                  body: JSON.stringify({ workspace: wsId, thing, view: sel.value }),
                });
                opts.onChanged?.();
              } catch (e: any) { gErr.set(e?.message || "Could not update default view."); }
            };
            owLbl.append(sel);
            gBox.append(owLbl);
          } else {
            const h4 = document.createElement("h4");
            h4.className = "pg-me-sec-title";
            h4.dataset.thingsName = "";
            h4.textContent = row.name || thing;
            gBox.append(h4);
          }
          gBox.append(gErr.el);
          body.append(gBox);

          if (row.fixed) {
            const fp = document.createElement("p");
            fp.className = "pg-things-fixed";
            fp.dataset.thingsFixedLine = String(wsRes?.info?.kind || "");
            fp.textContent = "Part of this workspace: it can't be removed, moved or linked elsewhere.";
            body.append(fp);
          } else if (wsRes?.link) {
            const expect: "remove" | "delete" = row.onlyHere ? "delete" : "remove";
            const uBtn = document.createElement("button");
            uBtn.type = "button";
            uBtn.className = "pg-things-btn-danger";
            uBtn.dataset.thingsUnlink = expect;
            uBtn.textContent = expect === "delete" ? "Delete" : "Remove from here";
            uBtn.onclick = () => openUnlinkConfirm(wsId, thing, row.name || thing, expect, uBtn);
            body.append(uBtn);
          }
        } else {
          const h4 = document.createElement("h4");
          h4.className = "pg-me-sec-title";
          h4.textContent = row.name || thing;
          const fromEl = document.createElement("span");
          fromEl.dataset.thingsFrom = "above";
          fromEl.textContent = row.from ? ("from " + row.from) : "from above";
          body.append(h4, fromEl);
          if (wsRes?.hide) {
            const hErr = createActionError();
            const lbl = document.createElement("label");
            lbl.className = "pg-things-check-row";
            const cb = document.createElement("input");
            cb.type = "checkbox";
            cb.checked = !row.hidden;
            cb.dataset.thingsHide = thing;
            cb.onchange = async () => {
              hErr.clear();
              try {
                await apiFetch("/api/things/workspaces/thing", {
                  method: "PATCH",
                  body: JSON.stringify({ workspace: wsId, thing, shown: cb.checked }),
                });
                opts.onChanged?.();
              } catch (e: any) {
                cb.checked = !cb.checked;
                hErr.set(e?.message || "Could not update visibility.");
              }
            };
            lbl.append(cb, document.createTextNode("Shown here"));
            body.append(lbl, hErr.el);
          }
        }
      });
      const partRenderer = _thingSettingsPartMap.get(String(row.kind || ""));
      if (partRenderer) {
        if (thingSettingsCleanup) {
          try { thingSettingsCleanup(); } catch {}
          thingSettingsCleanup = null;
        }
        const kindSec = makeSection(nameOfKind(String(row.kind || "")), "kind-settings", true, (body) => {
          const cleanup = partRenderer(body, {
            workspace: wsId,
            thing,
            readOnly: !row.here,
            onChanged: opts.onChanged,
          });
          if (typeof cleanup === "function") thingSettingsCleanup = cleanup;
        });
        root.append(kindSec, generalSec, whoMaySec);
      } else {
        root.append(generalSec, whoMaySec);
      }
    } catch (e: any) {
      if (!disposed) errHandle.set(e?.message || "Failed to load settings.");
    }
  };

  sheet = openSheetFrame({
    title: "Settings",
    children: root,
    triggerEl: opts.triggerEl,
    onClose: () => {
      disposed = true;
      if (thingSettingsCleanup) {
        try { thingSettingsCleanup(); } catch {}
        thingSettingsCleanup = null;
      }
    },
  });
  void load();
}

// ─── Session Defaults UI (apps/p4/plugins/sessions/defaults-form.tsx) ───────

export interface SessionDefaultsValue {
  model: { provider: string; model: string; thinking: string } | null;
  location: { machine: string; folder: string } | null;
  shared: boolean;
  opensWith?: string | null;
}

const DEFAULTS_THINKING_LEVELS = ["off", "minimal", "low", "medium", "high", "xhigh", "max"] as const;

export function isFullFolderPath(raw: string): boolean {
  const s = (raw || "").trim();
  if (!s || s.indexOf("\0") >= 0) return false;
  if (s.startsWith("/")) return !s.startsWith("//");
  return /^[A-Za-z]:[\\/]/.test(s);
}

function buildDefaultsFormUI(opts: {
  workspace: string;
  initial: SessionDefaultsValue;
  machines: Array<{ thing: string; name: string }>;
  models: ModelInfo[];
  readOnly: boolean;
  onFieldChange?: (patch: Partial<SessionDefaultsValue>) => Promise<void>;
  onDraftChange?: (next: SessionDefaultsValue, valid: boolean) => void;
}): { el: HTMLElement } {
  const wrap = document.createElement("div");
  wrap.className = "pg-defaults-card";
  wrap.dataset.sessionsDefaults = "";

  const note = document.createElement("p");
  note.className = "pg-defaults-note";
  note.textContent = "What new sessions here start with.";

  let cur: SessionDefaultsValue = {
    model: opts.initial.model ? { ...opts.initial.model } : null,
    location: opts.initial.location ? { ...opts.initial.location } : null,
    shared: Boolean(opts.initial.shared),
    opensWith: opts.initial.opensWith ?? null,
  };
  const errBox = createActionError();
  let pending = false;

  const isValidLocation = (): boolean => !cur.location || (Boolean(cur.location.machine) && isFullFolderPath(cur.location.folder));

  const applyPatch = async (patch: Partial<SessionDefaultsValue>) => {
    cur = { ...cur, ...patch };
    if (opts.onDraftChange) {
      opts.onDraftChange(cur, isValidLocation());
      return;
    }
    if (!opts.onFieldChange) return;
    pending = true;
    errBox.clear();
    syncDisabled();
    try {
      await opts.onFieldChange(patch);
    } catch (e: any) {
      errBox.set(e?.message || "Could not update session defaults.");
    } finally {
      pending = false;
      syncDisabled();
    }
  };

  // Row 1: Model + conditional Thinking level + "No model" clear button
  const modelRow = document.createElement("div");
  modelRow.className = "pg-defaults-row";
  const modelLbl = document.createElement("span");
  modelLbl.className = "pg-defaults-row-label";
  modelLbl.textContent = "Model";
  const modelCtrl = document.createElement("div");
  modelCtrl.className = "pg-defaults-row-ctrl";

  const activeModelId = () => (cur.model ? cur.model.model : "");
  const modelPicker = createSearchableModelPicker({
    readOnly: opts.readOnly,
    noProvidersLabel: "No models here: a model provider in this workspace or above gives them",
    onSelect: (modelId, provider) => {
      if (!modelId) {
        void applyPatch({ model: null });
        syncThinkingRow();
        return;
      }
      const matched = opts.models.find((m) => m.id === modelId || m.model === modelId);
      const prov = provider || matched?.provider || (modelId.includes("/") ? modelId.split("/")[0] : "") || "default";
      const thinking = cur.model?.thinking || "medium";
      void applyPatch({ model: { provider: prov, model: modelId, thinking } });
      syncThinkingRow();
    },
  });
  modelPicker.sync(opts.models, activeModelId(), { readOnly: opts.readOnly });

  const clearModelBtn = document.createElement("button");
  clearModelBtn.type = "button";
  clearModelBtn.className = "pg-btn-secondary";
  clearModelBtn.dataset.sessionsNoModel = "";
  clearModelBtn.textContent = "No model";
  clearModelBtn.onclick = () => {
    modelPicker.sync(opts.models, "", { readOnly: opts.readOnly });
    void applyPatch({ model: null });
    syncThinkingRow();
  };

  const thinkSel = document.createElement("select");
  thinkSel.className = "pg-form-input";
  thinkSel.dataset.sessionsDefaultsThinking = "";
  thinkSel.setAttribute("aria-label", "Thinking");
  for (const lvl of DEFAULTS_THINKING_LEVELS) {
    const o = document.createElement("option");
    o.value = lvl;
    o.textContent = lvl;
    thinkSel.append(o);
  }
  const syncThinkingRow = () => {
    const m = cur.model;
    const show = Boolean(m && shouldShowThinkingLevel(opts.models, m.model));
    thinkSel.hidden = !show;
    clearModelBtn.hidden = opts.readOnly || !m;
    if (m) thinkSel.value = m.thinking || "medium";
  };
  thinkSel.onchange = () => {
    if (!cur.model) return;
    void applyPatch({ model: { ...cur.model, thinking: thinkSel.value } });
  };
  syncThinkingRow();
  modelCtrl.append(modelPicker.el, thinkSel, clearModelBtn);
  modelRow.append(modelLbl, modelCtrl);

  // Row 2: Folder / Location picker (own folder on this device vs machine + full path)
  const locRow = document.createElement("div");
  locRow.className = "pg-defaults-row";
  const locLbl = document.createElement("span");
  locLbl.className = "pg-defaults-row-label";
  locLbl.textContent = "Folder";
  const locCtrl = document.createElement("div");
  locCtrl.className = "pg-defaults-row-ctrl";

  const machineSel = document.createElement("select");
  machineSel.className = "pg-form-input";
  machineSel.dataset.sessionsDefaultsMachine = "";
  machineSel.setAttribute("aria-label", "Where it works");
  const ownOpt = document.createElement("option");
  ownOpt.value = "";
  ownOpt.textContent = "A folder of its own on this device";
  machineSel.append(ownOpt);
  for (const m of opts.machines) {
    const o = document.createElement("option");
    o.value = m.thing;
    o.textContent = m.name || m.thing;
    machineSel.append(o);
  }
  if (cur.location?.machine && !opts.machines.some((m) => m.thing === cur.location!.machine)) {
    const o = document.createElement("option");
    o.value = cur.location.machine;
    o.textContent = cur.location.machine;
    machineSel.append(o);
  }
  machineSel.value = cur.location?.machine || "";

  const folderIn = document.createElement("input");
  folderIn.type = "text";
  folderIn.className = "pg-form-input";
  folderIn.dataset.sessionsDefaultsFolder = "";
  folderIn.placeholder = "/path/to/folder";
  folderIn.setAttribute("aria-label", "Folder path");
  folderIn.value = cur.location?.folder || "";

  const folderHint = document.createElement("span");
  folderHint.className = "pg-defaults-hint";
  folderHint.textContent = "The folder must be a full path.";

  const saveLocBtn = document.createElement("button");
  saveLocBtn.type = "button";
  saveLocBtn.className = "pg-btn-secondary";
  saveLocBtn.dataset.sessionsDefaultsSaveFolder = "";
  saveLocBtn.textContent = "Apply";

  const syncFolderUI = () => {
    const hasMachine = machineSel.value !== "";
    folderIn.hidden = !hasMachine;
    saveLocBtn.hidden = !hasMachine || opts.readOnly || Boolean(opts.onDraftChange);
    const valid = !hasMachine || isFullFolderPath(folderIn.value);
    folderHint.hidden = !hasMachine || valid;
    saveLocBtn.disabled = !valid || opts.readOnly || pending;
  };
  machineSel.onchange = () => {
    const m = machineSel.value;
    if (!m) {
      folderIn.value = "";
      syncFolderUI();
      void applyPatch({ location: null });
      return;
    }
    syncFolderUI();
    if (opts.onDraftChange && isFullFolderPath(folderIn.value)) {
      void applyPatch({ location: { machine: m, folder: folderIn.value.trim() } });
    } else if (opts.onDraftChange) {
      cur = { ...cur, location: { machine: m, folder: folderIn.value.trim() } };
      opts.onDraftChange(cur, false);
    }
  };
  folderIn.oninput = () => {
    syncFolderUI();
    if (opts.onDraftChange && machineSel.value) {
      cur = { ...cur, location: { machine: machineSel.value, folder: folderIn.value.trim() } };
      opts.onDraftChange(cur, isFullFolderPath(folderIn.value));
    }
  };
  saveLocBtn.onclick = () => {
    if (!machineSel.value || !isFullFolderPath(folderIn.value)) return;
    void applyPatch({ location: { machine: machineSel.value, folder: folderIn.value.trim() } });
  };
  syncFolderUI();

  if (opts.readOnly) {
    const roLoc = document.createElement("span");
    roLoc.className = "pg-model-picker-read";
    if (!cur.location) {
      roLoc.textContent = "A folder of its own on this device";
    } else {
      const mName = opts.machines.find((m) => m.thing === cur.location!.machine)?.name || cur.location.machine;
      roLoc.textContent = mName + " · " + cur.location.folder;
    }
    locCtrl.append(roLoc);
  } else {
    locCtrl.append(machineSel, folderIn, saveLocBtn, folderHint);
  }
  locRow.append(locLbl, locCtrl);

  // Row 3: Shared with people here
  const sharedRow = document.createElement("div");
  sharedRow.className = "pg-defaults-row";
  const sharedLbl = document.createElement("label");
  sharedLbl.className = "pg-defaults-row-label";
  sharedLbl.textContent = "Shared with people here";
  const sharedCb = document.createElement("input");
  sharedCb.type = "checkbox";
  sharedCb.checked = cur.shared;
  sharedCb.dataset.sessionsShared = "";
  sharedCb.disabled = opts.readOnly;
  sharedCb.onchange = () => {
    void applyPatch({ shared: sharedCb.checked });
  };
  sharedRow.append(sharedLbl, sharedCb);

  const syncDisabled = () => {
    clearModelBtn.disabled = opts.readOnly || pending;
    thinkSel.disabled = opts.readOnly || pending;
    machineSel.disabled = opts.readOnly || pending;
    folderIn.disabled = opts.readOnly || pending;
    sharedCb.disabled = opts.readOnly || pending;
    syncFolderUI();
  };
  syncDisabled();

  wrap.append(note, modelRow, locRow, sharedRow, errBox.el);
  return { el: wrap };
}

export function renderDefaultsSettings(
  container: HTMLElement,
  ctx: { workspace: string; thing: string; readOnly?: boolean; onChanged?: () => void }
): () => void {
  let disposed = false;
  container.replaceChildren();
  const loading = document.createElement("div");
  loading.className = "pg-notes-faded";
  loading.textContent = "Loading session defaults…";
  container.append(loading);

  void apiFetch<any>("/api/sessions/defaults?workspace=" + encodeURIComponent(ctx.workspace || ""))
    .then((snap) => {
      if (disposed) return;
      container.replaceChildren();
      const ro = Boolean(ctx.readOnly || !snap?.canEdit);
      const ui = buildDefaultsFormUI({
        workspace: snap?.workspace || ctx.workspace,
        initial: snap?.defaults || { model: null, location: null, shared: true },
        machines: Array.isArray(snap?.machines) ? snap.machines : [],
        models: Array.isArray(snap?.models) ? snap.models : [],
        readOnly: ro,
        onFieldChange: async (patch) => {
          await apiFetch("/api/sessions/defaults", {
            method: "PATCH",
            body: JSON.stringify({
              workspace: snap?.workspace || ctx.workspace,
              thing: ctx.thing || snap?.thing,
              ...patch,
            }),
          });
          ctx.onChanged?.();
        },
      });
      container.append(ui.el);
    })
    .catch((e: any) => {
      if (disposed) return;
      container.replaceChildren();
      container.append(createActionError(e?.message || "Could not load session defaults.").el);
    });

  return () => {
    disposed = true;
  };
}

export function renderDefaultsMake(
  container: HTMLElement,
  ctx: { workspace: string; overrides?: string; setInput: (input: any, ready: boolean) => void }
): () => void {
  let disposed = false;
  container.replaceChildren();
  const wrap = document.createElement("div");
  wrap.dataset.sessionsDefaultsSource = ctx.overrides ? "override" : "nearest";
  const loading = document.createElement("div");
  loading.className = "pg-notes-faded";
  loading.textContent = "Loading defaults…";
  wrap.append(loading);
  container.append(wrap);

  void apiFetch<any>("/api/sessions/defaults?workspace=" + encodeURIComponent(ctx.workspace || ""))
    .then((snap) => {
      if (disposed) return;
      wrap.replaceChildren();
      const initial: SessionDefaultsValue = snap?.defaults || { model: null, location: null, shared: true };
      ctx.setInput({ defaults: initial }, true);
      const ui = buildDefaultsFormUI({
        workspace: snap?.workspace || ctx.workspace,
        initial,
        machines: Array.isArray(snap?.machines) ? snap.machines : [],
        models: Array.isArray(snap?.models) ? snap.models : [],
        readOnly: false,
        onDraftChange: (next, valid) => {
          ctx.setInput({ defaults: next }, valid);
        },
      });
      wrap.append(ui.el);
    })
    .catch(() => {
      if (disposed) return;
      wrap.replaceChildren();
      const fallback: SessionDefaultsValue = { model: null, location: null, shared: true };
      ctx.setInput({ defaults: fallback }, true);
      const ui = buildDefaultsFormUI({
        workspace: ctx.workspace,
        initial: fallback,
        machines: [],
        models: [],
        readOnly: false,
        onDraftChange: (next, valid) => ctx.setInput({ defaults: next }, valid),
      });
      wrap.append(ui.el);
    });

  return () => {
    disposed = true;
  };
}

// ─── Coding Level SettingsScreen (apps/p4/plugins/coding/settings-screen.tsx)

export function openCodingSettingsScreen(
  workspace: string,
  triggerEl?: HTMLElement | null,
  onChanged?: () => void
): { close: () => void } {
  const wrap = document.createElement("div");
  wrap.className = "pg-coding-settings";
  wrap.dataset.codingSettings = workspace || "";
  wrap.dataset.codingHeld = "";
  let disposed = false;
  let sheet: SheetFrameHandle | null = null;
  const cleanups: Array<() => void> = [];

  const clearCleanups = () => {
    for (const fn of cleanups.splice(0)) {
      try { fn(); } catch {}
    }
  };

  const load = async () => {
    clearCleanups();
    wrap.replaceChildren();
    const loadingEl = document.createElement("div");
    loadingEl.className = "pg-notes-faded";
    loadingEl.textContent = "Loading settings…";
    wrap.append(loadingEl);
    try {
      const qs = workspace ? "?workspace=" + encodeURIComponent(workspace) : "";
      const [wsRes, managedRes, defaultsRes, provRes] = await Promise.all([
        apiFetch<any>("/api/things/workspaces" + qs),
        apiFetch<any>("/api/things/managed" + qs),
        apiFetch<any>("/api/sessions/defaults" + qs).catch(() => null),
        apiFetch<any>("/api/providers").catch(() => null),
      ]);
      if (disposed) return;
      wrap.replaceChildren();
      const info = wsRes?.info;
      if (!info || info.present !== true) {
        wrap.dataset.codingEmpty = "not-available";
        wrap.append(createNotAvailable());
        return;
      }
      delete wrap.dataset.codingEmpty;
      const wsId = String(info.workspace);

      const headerBar = document.createElement("div");
      headerBar.className = "pg-coding-btn-row";
      const allBtn = document.createElement("button");
      allBtn.type = "button";
      allBtn.className = "pg-btn-secondary";
      allBtn.textContent = "All settings";
      allBtn.onclick = () => openSettingsSheet({ target: { kind: "workspace", workspace: wsId }, triggerEl: allBtn, onChanged });
      headerBar.append(allBtn);
      wrap.append(headerBar);

      // 1. Applies here (nearest-stacking kinds, e.g. Session defaults)
      const appliesSec = document.createElement("section");
      appliesSec.className = "pg-coding-section";
      appliesSec.dataset.codingApplies = "";
      const appliesH = document.createElement("h3");
      appliesH.className = "pg-coding-section-title";
      appliesH.textContent = "Applies here";
      appliesSec.append(appliesH);

      const appliesErr = createActionError();
      appliesSec.append(appliesErr.el);

      if (defaultsRes && defaultsRes.workspace) {
        const card = document.createElement("div");
        card.className = "pg-coding-applies-row";
        const head = document.createElement("div");
        head.className = "pg-coding-btn-row";
        const title = document.createElement("strong");
        title.textContent = defaultsRes.name || "Session defaults";
        head.append(title);
        if (!defaultsRes.here) {
          const fromEl = document.createElement("span");
          fromEl.className = "pg-notes-faded";
          fromEl.textContent = defaultsRes.first ? "Built-in defaults" : "from above";
          head.append(fromEl);
        }
        if (!defaultsRes.here && defaultsRes.mayMake) {
          const ovBtn = document.createElement("button");
          ovBtn.type = "button";
          ovBtn.className = "pg-btn-secondary";
          ovBtn.dataset.codingOverride = "p4.sessions.defaults";
          ovBtn.textContent = "Override here";
          ovBtn.onclick = () => openAddThingSheet({
            workspace: wsId,
            of: "p4.sessions.defaults",
            overrides: defaultsRes.thing || undefined,
            triggerEl: ovBtn,
            onAdded: () => { onChanged?.(); void load(); },
          });
          head.append(ovBtn);
        } else if (defaultsRes.here && defaultsRes.thing && wsRes?.link) {
          const inhBtn = document.createElement("button");
          inhBtn.type = "button";
          inhBtn.className = "pg-btn-secondary";
          inhBtn.dataset.codingUseInherited = defaultsRes.thing;
          inhBtn.textContent = "Use inherited";
          inhBtn.onclick = async () => {
            inhBtn.disabled = true;
            appliesErr.clear();
            try {
              await apiFetch("/api/things/workspaces/unlink-thing", {
                method: "POST",
                body: JSON.stringify({ workspace: wsId, thing: defaultsRes.thing, expect: "delete" }),
              });
              onChanged?.();
              await load();
            } catch (e: any) {
              appliesErr.set(e?.message || "Could not switch to inherited defaults.");
              inhBtn.disabled = false;
            }
          };
          head.append(inhBtn);
        }
        card.append(head);

        const body = document.createElement("div");
        if (defaultsRes.thing) {
          const cleanup = renderDefaultsSettings(body, {
            workspace: wsId,
            thing: defaultsRes.thing,
            readOnly: !defaultsRes.here,
            onChanged: () => { onChanged?.(); },
          });
          cleanups.push(cleanup);
        } else {
          const ui = buildDefaultsFormUI({
            workspace: wsId,
            initial: defaultsRes.defaults || { model: null, location: null, shared: true },
            machines: Array.isArray(defaultsRes.machines) ? defaultsRes.machines : [],
            models: Array.isArray(defaultsRes.models) ? defaultsRes.models : [],
            readOnly: true,
          });
          body.append(ui.el);
        }
        card.append(body);
        appliesSec.append(card);
      } else {
        const empty = document.createElement("div");
        empty.className = "pg-notes-faded";
        empty.textContent = "No settings apply here yet.";
        appliesSec.append(empty);
      }
      wrap.append(appliesSec);

      // 2. Here (non-nearest things linked directly here)
      const hereSec = document.createElement("section");
      hereSec.className = "pg-coding-section";
      hereSec.dataset.codingHere = "";
      const hereHead = document.createElement("div");
      hereHead.className = "pg-coding-btn-row";
      const hereH = document.createElement("h3");
      hereH.className = "pg-coding-section-title";
      hereH.textContent = "Here";
      hereHead.append(hereH);
      if (managedRes?.canAdd) {
        const addBtn = document.createElement("button");
        addBtn.type = "button";
        addBtn.className = "pg-btn-secondary";
        addBtn.dataset.codingAdd = "here";
        addBtn.textContent = "Add";
        addBtn.onclick = () => openAddThingSheet({
          workspace: wsId,
          triggerEl: addBtn,
          onAdded: () => { onChanged?.(); void load(); },
        });
        hereHead.append(addBtn);
      }
      hereSec.append(hereHead);
      const hereRows: any[] = Array.isArray(managedRes?.here) ? managedRes.here : [];
      if (hereRows.length === 0) {
        const empty = document.createElement("div");
        empty.className = "pg-notes-faded";
        empty.textContent = "Nothing else here.";
        hereSec.append(empty);
      } else {
        const ul = document.createElement("ul");
        ul.className = "pg-things-rows";
        for (const row of hereRows) {
          const li = document.createElement("li");
          li.className = "pg-things-row";
          const btn = document.createElement("button");
          btn.type = "button";
          btn.className = "pg-things-row-btn";
          btn.textContent = row.name || nameOfKind(row.kind);
          btn.onclick = () => openSettingsSheet({
            target: { kind: "thing", workspace: wsId, thing: row.thing },
            triggerEl: btn,
            onChanged: () => { onChanged?.(); void load(); },
          });
          li.append(btn);
          ul.append(li);
        }
        hereSec.append(ul);
      }
      wrap.append(hereSec);

      // 3. Model providers
      const provSec = document.createElement("section");
      provSec.className = "pg-coding-section";
      provSec.dataset.codingProvider = "";
      const provHead = document.createElement("div");
      provHead.className = "pg-coding-btn-row";
      const provH = document.createElement("h3");
      provH.className = "pg-coding-section-title";
      provH.textContent = "Model providers";
      provHead.append(provH);
      if (managedRes?.canAdd) {
        const addProvBtn = document.createElement("button");
        addProvBtn.type = "button";
        addProvBtn.className = "pg-btn-secondary";
        addProvBtn.dataset.codingAdd = "provider";
        addProvBtn.textContent = "Add a model provider";
        addProvBtn.onclick = () => openAddThingSheet({
          workspace: wsId,
          of: "p4.environments.model-provider",
          triggerEl: addProvBtn,
          onAdded: () => { onChanged?.(); void load(); },
        });
        provHead.append(addProvBtn);
      }
      provSec.append(provHead);
      const providers: any[] = Array.isArray(provRes?.providers) ? provRes.providers : [];
      const configuredProvs = providers.filter((p) => p?.configured);
      if (configuredProvs.length === 0) {
        const empty = document.createElement("div");
        empty.className = "pg-notes-faded";
        empty.textContent = "No model provider reaches here.";
        provSec.append(empty);
      } else {
        const ul = document.createElement("ul");
        ul.className = "pg-things-rows";
        for (const p of configuredProvs) {
          const li = document.createElement("li");
          li.className = "pg-things-row";
          li.textContent = String(p.name || p.id || "Provider");
          ul.append(li);
        }
        provSec.append(ul);
      }
      wrap.append(provSec);

      // 4. From above (ContextList with Hide/Show toggles)
      const ctxSec = document.createElement("section");
      ctxSec.className = "pg-coding-section";
      ctxSec.dataset.codingContext = "";
      const ctxH = document.createElement("h3");
      ctxH.className = "pg-coding-section-title";
      ctxH.textContent = "From above";
      ctxSec.append(ctxH);
      const ctxErr = createActionError();
      ctxSec.append(ctxErr.el);
      const aboveRows: any[] = Array.isArray(managedRes?.above) ? managedRes.above : [];
      if (aboveRows.length === 0) {
        const empty = document.createElement("div");
        empty.className = "pg-notes-faded";
        empty.textContent = "Nothing comes down from above.";
        ctxSec.append(empty);
      } else {
        const ul = document.createElement("ul");
        ul.className = "pg-things-rows";
        for (const row of aboveRows) {
          const li = document.createElement("li");
          li.className = "pg-things-row";
          const left = document.createElement("div");
          left.className = "pg-things-row-main";
          const nm = document.createElement("span");
          nm.textContent = row.name || nameOfKind(row.kind);
          const meta = document.createElement("span");
          meta.className = "pg-notes-faded";
          meta.textContent = row.from ? ("from " + row.from) : "from above";
          left.append(nm, meta);
          if (!row.letIn) {
            const bare = document.createElement("span");
            bare.className = "pg-notes-faded";
            bare.dataset.codingBare = "";
            bare.textContent = "You can't open it";
            left.append(bare);
          }
          const cb = document.createElement("input");
          cb.type = "checkbox";
          cb.checked = !row.hidden;
          cb.dataset.codingHide = row.thing;
          cb.disabled = !managedRes?.canHide;
          cb.setAttribute("aria-label", "Shown here");
          cb.onchange = async () => {
            ctxErr.clear();
            try {
              await apiFetch("/api/things/workspaces/thing", {
                method: "PATCH",
                body: JSON.stringify({ workspace: wsId, thing: row.thing, shown: cb.checked }),
              });
              onChanged?.();
            } catch (e: any) {
              cb.checked = !cb.checked;
              ctxErr.set(e?.message || "Could not update visibility.");
            }
          };
          li.append(left, cb);
          ul.append(li);
        }
        ctxSec.append(ul);
      }
      wrap.append(ctxSec);

      // 5. People (WhoIsHere)
      const pplSec = document.createElement("section");
      pplSec.className = "pg-coding-section";
      const pplHead = document.createElement("div");
      pplHead.className = "pg-coding-btn-row";
      const pplH = document.createElement("h3");
      pplH.className = "pg-coding-section-title";
      pplH.textContent = "People";
      const whoBtn = document.createElement("button");
      whoBtn.type = "button";
      whoBtn.className = "pg-btn-secondary";
      whoBtn.textContent = "Who is here";
      whoBtn.onclick = () => openWhoIsHereSheet(wsId, whoBtn);
      pplHead.append(pplH, whoBtn);
      pplSec.append(pplHead);
      wrap.append(pplSec);
    } catch (e: any) {
      if (disposed) return;
      wrap.replaceChildren();
      if (e?.status === 403 || e?.status === 404) {
        wrap.dataset.codingEmpty = "not-available";
        wrap.append(createNotAvailable());
      } else {
        wrap.append(createActionError(e?.message || "Failed to load level settings.").el);
      }
    }
  };

  sheet = openSheetFrame({
    title: "Settings",
    children: wrap,
    triggerEl,
    onClose: () => {
      disposed = true;
      clearCleanups();
    },
  });
  void load();
  return { close: () => sheet?.close() };
}

// Upstream: apps/p4/plugins/things/settings-button.tsx:12-26 (SettingsButton).
export function createSettingsButton(workspace: string, name?: string, onChanged?: () => void): HTMLButtonElement {
  const btn = document.createElement("button");
  btn.type = "button";
  btn.className = "pg-things-gear-btn";
  btn.dataset.thingsSettingsButton = workspace;
  btn.setAttribute(PANE_OPENS, "settings:" + (workspace || "root"));
  btn.setAttribute("aria-label", name ? ("Settings of " + name) : "Settings");
  btn.title = name ? ("Settings of " + name) : "Settings";
  btn.textContent = "⚙";
  btn.onclick = (ev: MouseEvent) => {
    ev.stopPropagation();
    openSettingsSheet({ target: { kind: "workspace", workspace }, triggerEl: btn, onChanged });
  };
  return btn;
}

// Upstream: apps/p4/plugins/things/share-and-ticks.tsx:62-450 (ShareAndTicks / WhoMay + AddParty).
export function openWhoMaySheet(workspace: string, thing: string, title: string, triggerEl?: HTMLElement | null): void {
  const wrap = document.createElement("div");
  wrap.className = "pg-things-fields";
  wrap.dataset.thingsManage = "share";
  wrap.setAttribute(PANE_OPENS, "share:" + (thing || workspace || "root"));
  const errHandle = createActionError();
  const body = document.createElement("div");
  body.className = "pg-things-fields";
  wrap.append(errHandle.el, body);
  let disposed = false;
  const pendingRows: Array<{ party: any; partyKey: string; name: string }> = [];
  let activePopover: HTMLElement | null = null;
  const positions = new CSSStyleSheet();
  const closePopover = () => {
    if (!activePopover) return;
    activePopover.remove();
    activePopover = null;
    document.adoptedStyleSheets = document.adoptedStyleSheets.filter((sheet) => sheet !== positions);
  };

  const load = async () => {
    errHandle.clear();
    try {
      const qs = new URLSearchParams();
      if (workspace) qs.set("workspace", workspace);
      if (thing) qs.set("thing", thing);
      const snap = await apiFetch<any>("/api/things/who-may?" + qs.toString());
      if (disposed) return;
      body.replaceChildren();
      const cols: any[] = Array.isArray(snap?.columns) ? snap.columns : [];
      const lines: any[] = Array.isArray(snap?.lines) ? snap.lines : [];
      const liveKeys = new Set(lines.map((l: any) => String(l.partyKey || "")));
      for (let i = pendingRows.length - 1; i >= 0; i--) {
        if (liveKeys.has(pendingRows[i].partyKey)) pendingRows.splice(i, 1);
      }
      const allLines = [
        ...lines,
        ...pendingRows.map((pr) => ({
          party: pr.party,
          partyKey: pr.partyKey,
          name: pr.name,
          cells: cols.map((c: any) => ({ tick: c.tick, local: "none", effective: false })),
        })),
      ];

      if (snap.canManage) {
        const addPartyBtn = document.createElement("button");
        addPartyBtn.type = "button";
        addPartyBtn.className = "pg-btn-secondary";
        addPartyBtn.dataset.thingsAddParty = "";
        addPartyBtn.setAttribute(PANE_OPENS, "share:add-party");
        addPartyBtn.textContent = "Add a person or group";
        addPartyBtn.onclick = () => {
          const pWrap = document.createElement("div");
          pWrap.className = "pg-things-fields";
          pWrap.dataset.thingsAddPartySheet = "";
          let pSheet: SheetFrameHandle | null = null;
          const picker = createPartyPicker({
            workspace: snap.workspace || workspace,
            purpose: "people",
            label: "Search",
            onPick: (picked) => {
              if (!liveKeys.has(picked.partyKey) && !pendingRows.some((r) => r.partyKey === picked.partyKey)) {
                pendingRows.push({ party: picked.party, partyKey: picked.partyKey, name: picked.name });
              }
              pSheet?.close();
              void load();
            },
          });
          pWrap.append(picker.el);
          pSheet = openSheetFrame({ title: "Add a person or group", children: pWrap, triggerEl: addPartyBtn, onClose: () => picker.dispose() });
        };
        body.append(addPartyBtn);
      }

      const narrow = typeof window.matchMedia === "function" ? window.matchMedia("(max-width: 47.99rem)").matches : window.innerWidth < 768;
      const regularCols = cols.filter((c: any) => c.kind !== "make");
      const makeCols = cols.filter((c: any) => c.kind === "make");

      const makeCellBtn = (line: any, cell: any, label: string): HTMLButtonElement => {
        const btn = document.createElement("button");
        btn.type = "button";
        btn.className = "pg-btn-secondary pg-things-cell";
        btn.setAttribute("aria-label", label);
        btn.dataset.look = cell.local === "withheld" ? "withheld" : cell.local === "given" ? "given" : (cell.effective ? "inherited" : "empty");
        btn.textContent = cell.local === "withheld" ? "✕" : (cell.effective ? "✓" : "·");
        btn.disabled = !snap.canManage;
        btn.onclick = async () => {
          btn.disabled = true;
          errHandle.clear();
          const nextVal = cell.local === "none" ? "given" : (cell.local === "given" ? "withheld" : "none");
          try {
            await apiFetch("/api/things/who-may", {
              method: "PUT",
              body: JSON.stringify({ workspace: snap.workspace, thing: snap.thing, party: line.party, tick: cell.tick, value: nextVal }),
            });
            closePopover();
            await load();
          } catch (e: any) {
            errHandle.set(e?.message || "Could not update permission.");
            btn.disabled = false;
          }
        };
        return btn;
      };

      const buildMakeGrants = (line: any): HTMLElement => {
        const grants = document.createElement("div");
        grants.className = "pg-things-fields";
        const cellByTick = new Map<string, any>();
        for (const c of (line.cells || [])) cellByTick.set(c.tick, c);
        const interfaces: Record<string, any> = snap.interfaces || {};
        const kinds: Record<string, any> = snap.kinds || {};
        const titleOf = (of: string) => of === "" ? "Anything" : nameOfKind(of);
        const faces = makeCols.filter((c: any) => c.of && interfaces[c.of] !== undefined);
        const under = (face: string) => makeCols.filter((c: any) => c.of && kinds[c.of]?.implements === face);
        const placed = new Set<string>();
        for (const f of faces) {
          placed.add(f.tick);
          for (const u of under(f.of)) placed.add(u.tick);
        }
        const rest = makeCols.filter((c: any) => c.of !== "" && !placed.has(c.tick));
        const addGrantRow = (col: any, nested: boolean) => {
          const row = document.createElement("div");
          row.className = "pg-things-row";
          row.dataset.thingsMakeGrant = col.tick;
          const lbl = document.createElement("span");
          lbl.className = nested ? "pg-things-nested" : "";
          lbl.textContent = titleOf(col.of || "");
          const cell = cellByTick.get(col.tick) || { tick: col.tick, local: "none", effective: false };
          row.append(lbl, makeCellBtn(line, cell, titleOf(col.of || "")));
          grants.append(row);
        };
        for (const col of makeCols.filter((c: any) => !c.of)) addGrantRow(col, false);
        for (const f of faces) {
          addGrantRow(f, false);
          for (const u of under(f.of)) addGrantRow(u, true);
        }
        for (const col of rest) addGrantRow(col, false);
        return grants;
      };

      const tbl = document.createElement("table");
      tbl.className = "pg-me-table";
      const thead = document.createElement("thead");
      const hr = document.createElement("tr");
      const h0 = document.createElement("th");
      h0.textContent = "Party";
      hr.append(h0);
      for (const c of regularCols) {
        const th = document.createElement("th");
        th.textContent = c.tick;
        hr.append(th);
      }
      if (makeCols.length > 0) {
        const thM = document.createElement("th");
        thM.textContent = "Make";
        hr.append(thM);
      }
      thead.append(hr);
      const tbody = document.createElement("tbody");
      for (const line of allLines) {
        const tr = document.createElement("tr");
        const tdP = document.createElement("td");
        const partyLabel = partyLabelOf(line.party, line.name || "");
        tdP.textContent = partyLabel;
        tr.append(tdP);
        const cellByTick = new Map<string, any>();
        for (const c of (line.cells || [])) cellByTick.set(c.tick, c);
        for (const col of regularCols) {
          const td = document.createElement("td");
          const cell = cellByTick.get(col.tick) || { tick: col.tick, local: "none", effective: false };
          td.append(makeCellBtn(line, cell, col.tick));
          tr.append(td);
        }
        if (makeCols.length > 0) {
          const tdM = document.createElement("td");
          const anyCol = makeCols.find((c: any) => !c.of);
          const allOn = Boolean(anyCol && cellByTick.get(anyCol.tick)?.effective);
          const someOn = makeCols.some((c: any) => Boolean(cellByTick.get(c.tick)?.effective));
          const summary = allOn ? "All" : someOn ? "Some" : "None";
          const mBtn = document.createElement("button");
          mBtn.type = "button";
          mBtn.className = "pg-btn-secondary";
          mBtn.dataset.thingsMake = line.partyKey;
          mBtn.textContent = summary + " ▸";
          mBtn.onclick = () => {
            closePopover();
            const grantsEl = buildMakeGrants(line);
            if (narrow) {
              const sWrap = document.createElement("div");
              sWrap.dataset.thingsMakeGrants = line.partyKey;
              sWrap.append(grantsEl);
              openSheetFrame({ title: "Make for " + partyLabel, children: sWrap, triggerEl: mBtn, onClose: () => {} });
            } else {
              const pop = document.createElement("div");
              pop.className = "pg-things-make-popover";
              pop.dataset.thingsMakeGrants = line.partyKey;
              const pTitle = document.createElement("h4");
              pTitle.className = "pg-things-make-title";
              pTitle.textContent = "Make for " + partyLabel;
              const closeBtn = document.createElement("button");
              closeBtn.type = "button";
              closeBtn.className = "pg-btn-secondary";
              closeBtn.textContent = "Done";
              closeBtn.onclick = closePopover;
              pop.append(pTitle, grantsEl, closeBtn);
              const rect = mBtn.getBoundingClientRect();
              document.body.append(pop);
              activePopover = pop;
              const left = Math.max(8, Math.min(window.innerWidth - pop.offsetWidth - 8, rect.left));
              const top = Math.max(8, Math.min(window.innerHeight - pop.offsetHeight - 8, rect.bottom + 4));
              positions.replaceSync(".pg-things-make-popover { left:" + left + "px; top:" + top + "px; }");
              document.adoptedStyleSheets = [...document.adoptedStyleSheets, positions];
            }
          };
          tdM.append(mBtn);
          tr.append(tdM);
        }
        tbody.append(tr);
      }
      tbl.append(thead, tbody);
      body.append(tbl);
    } catch (e: any) {
      if (e?.status === 403 || e?.status === 404) {
        body.replaceChildren();
        body.append(createNotAvailable());
      } else {
        errHandle.set(e?.message || "Failed to load permissions.");
      }
    }
  };
  openSheetFrame({
    title: title || "Who may",
    children: wrap,
    triggerEl,
    onClose: () => {
      disposed = true;
      closePopover();
    },
  });
  void load();
}

// Upstream: apps/p4/plugins/things/invite-dialog.tsx:28-190 (Invite dialog + GroupField PartyPicker).
/** A new invite's link as another device can open it, with what copies it, and where to say this computer's address. */
export function inviteLink(url: string, note = ""): HTMLElement[] {
  const INVITE_BASE_KEY = "pig-roam.invite.publicUrl";
  const isLoopbackUrl = (raw: string): boolean => {
    try {
      const h = new URL(raw).hostname.toLowerCase();
      return h === "localhost" || h === "127.0.0.1" || h === "::1" || h === "[::1]" || h.endsWith(".localhost");
    } catch {
      return false;
    }
  };
  const parseValidPublicBase = (raw: string): string | null => {
    const trimmed = raw.trim();
    if (!trimmed) return "";
    try {
      const parsed = new URL(trimmed);
      if (parsed.protocol !== "http:" && parsed.protocol !== "https:") return null;
      if (!parsed.hostname || parsed.username || parsed.password || parsed.search || parsed.hash) return null;
      const cleanPath = parsed.pathname.replace(/\/+$/, "");
      return parsed.origin + cleanPath;
    } catch {
      return null;
    }
  };
  const computeInviteUrl = (overrideBase: string): { url: string; invalidBase: boolean } => {
    const validBase = parseValidPublicBase(overrideBase);
    if (validBase === null) {
      return { url: new URL(url, window.location.origin).href, invalidBase: true };
    }
    if (validBase) {
      const resolved = new URL(url, window.location.origin);
      return { url: validBase + resolved.pathname + resolved.hash, invalidBase: false };
    }
    return { url: new URL(url, window.location.origin).href, invalidBase: false };
  };
  let savedBase = "";
  try { savedBase = localStorage.getItem(INVITE_BASE_KEY) || ""; } catch {}
  let fullUrl = computeInviteUrl(savedBase).url;
  const lbl = document.createElement("p");
  lbl.dataset.thingsInviteFor = "";
  lbl.textContent = note ? ("Invite link for " + note) : "Invite link";
  const urlInput = document.createElement("input");
  urlInput.type = "text";
  urlInput.readOnly = true;
  urlInput.className = "pg-form-input";
  urlInput.dataset.thingsInviteUrl = "";
  urlInput.value = fullUrl;
  const copyBtn = document.createElement("button");
  copyBtn.type = "button";
  copyBtn.className = "pg-btn-secondary";
  copyBtn.dataset.thingsInviteCopy = "";
  copyBtn.textContent = "Copy";
  copyBtn.onclick = () => { void navigator.clipboard?.writeText(urlInput.value).catch(() => {}); };
  const loopbackWarn = document.createElement("p");
  loopbackWarn.className = "pg-muted";
  loopbackWarn.dataset.thingsInviteLoopback = "";
  const baseInput = document.createElement("input");
  baseInput.type = "url";
  baseInput.className = "pg-form-input";
  baseInput.dataset.thingsInviteBase = "";
  baseInput.placeholder = "https://your-host.tailnet.ts.net or http://192.168.x.x:port";
  baseInput.value = savedBase;
  const syncInviteDisplay = () => {
    const computed = computeInviteUrl(baseInput.value);
    fullUrl = computed.url;
    urlInput.value = fullUrl;
    const local = isLoopbackUrl(fullUrl);
    if (computed.invalidBase) {
      loopbackWarn.textContent = "Enter a valid http:// or https:// base URL without credentials, query, or #fragment.";
      loopbackWarn.hidden = false;
      baseInput.hidden = false;
      return;
    }
    if (local) {
      loopbackWarn.textContent = "This link points to localhost and won't work from another device. Enter a reachable URL below (and ensure PiG Roam is reachable there, e.g. via --allow-remote, Tailscale, or a reverse proxy) or set PIG_ROAM_PUBLIC_URL:";
      loopbackWarn.hidden = false;
      baseInput.hidden = false;
      return;
    }
    loopbackWarn.hidden = true;
    baseInput.hidden = !baseInput.value.trim();
  };
  baseInput.oninput = () => {
    try {
      const validBase = parseValidPublicBase(baseInput.value);
      if (validBase) localStorage.setItem(INVITE_BASE_KEY, validBase);
      else if (!baseInput.value.trim()) localStorage.removeItem(INVITE_BASE_KEY);
    } catch {}
    syncInviteDisplay();
  };
  syncInviteDisplay();
  return [lbl, urlInput, copyBtn, loopbackWarn, baseInput];
}

export function openInviteSheet(workspace: string, workspaceName: string, triggerEl?: HTMLElement | null): void {
  const wrap = document.createElement("div");
  wrap.className = "pg-things-fields";
  wrap.dataset.thingsInvite = workspace || "";
  const errHandle = createActionError();
  let role: "member" | "guest" = "member";
  let uses: "one" | "several" = "one";
  let days = 7;
  let guestsOut = false;
  let pending = false;
  let chosenGroup: { group: string; label: string } | null = null;

  const noteInput = document.createElement("input");
  noteInput.type = "text";
  noteInput.className = "pg-form-input";
  noteInput.dataset.thingsInviteNote = "";
  noteInput.placeholder = "Optional note (e.g. for Leo)";

  const roleSel = document.createElement("select");
  roleSel.className = "pg-form-input";
  roleSel.append(new Option("Member", "member"), new Option("Guest", "guest"));
  roleSel.onchange = () => { role = roleSel.value === "guest" ? "guest" : "member"; guestsOut = false; syncBtn(); };
  const roleNote = document.createElement("p");
  roleNote.className = "pg-muted";
  roleNote.dataset.thingsInviteMay = "";

  const usesSel = document.createElement("select");
  usesSel.className = "pg-form-input";
  usesSel.append(new Option("One use", "one"), new Option("Several uses", "several"));
  usesSel.onchange = () => { uses = usesSel.value === "several" ? "several" : "one"; };

  const daysSel = document.createElement("select");
  daysSel.className = "pg-form-input";
  daysSel.append(new Option("1 day", "1"), new Option("7 days", "7", true, true), new Option("30 days", "30"));
  daysSel.onchange = () => { days = Number(daysSel.value) || 7; };

  // Optional GroupField using PartyPicker(purpose="inviteGroup") (upstream invite-dialog.tsx:159-190).
  const groupBox = document.createElement("div");
  groupBox.className = "pg-things-fields";
  groupBox.dataset.thingsInviteGroup = "";
  const chosenRow = document.createElement("div");
  chosenRow.className = "pg-things-btn-row";
  const renderChosenGroup = () => {
    chosenRow.replaceChildren();
    if (!chosenGroup) return;
    const span = document.createElement("span");
    span.dataset.thingsInviteGroupChosen = chosenGroup.group;
    span.textContent = chosenGroup.label;
    const clearBtn = document.createElement("button");
    clearBtn.type = "button";
    clearBtn.className = "pg-btn-secondary";
    clearBtn.textContent = "No group";
    clearBtn.onclick = () => { chosenGroup = null; renderChosenGroup(); };
    chosenRow.append(span, clearBtn);
  };
  const groupPicker = createPartyPicker({
    workspace,
    purpose: "inviteGroup",
    label: "Also into a group",
    onPick: (picked) => {
      if (picked.party.kind === "group" && picked.party.group) {
        chosenGroup = { group: picked.party.group, label: picked.name };
        renderChosenGroup();
      }
    },
  });
  groupBox.append(groupPicker.el, chosenRow);

  const guestsNotice = document.createElement("div");
  guestsNotice.dataset.thingsInviteGuestsOut = "";
  guestsNotice.hidden = true;
  guestsNotice.textContent = "Guests were taken out of this workspace. Put Guests back to make a guest link.";

  const goBtn = document.createElement("button");
  goBtn.type = "button";
  goBtn.className = "pg-btn-primary";
  goBtn.dataset.thingsInviteGo = "";
  const syncBtn = () => {
    guestsNotice.hidden = !(guestsOut && role === "guest");
    roleNote.textContent = role === "guest"
      ? "A guest reads the chats here."
      : "A member reads the chats here and sends to their agents, which work on this computer as you.";
    goBtn.textContent = guestsOut && role === "guest" ? "Put Guests back and make the link" : "Make link";
    goBtn.disabled = pending;
  };
  syncBtn();

  const outBox = document.createElement("div");
  outBox.hidden = true;

  goBtn.onclick = async () => {
    pending = true;
    errHandle.clear();
    syncBtn();
    try {
      if (guestsOut && role === "guest") {
        await apiFetch("/api/things/people", { method: "POST", body: JSON.stringify({ workspace, action: "putGuestsBack" }) });
        guestsOut = false;
      }
      const res = await apiFetch<any>("/api/things/invites", {
        method: "POST",
        body: JSON.stringify({
          workspace,
          role,
          uses,
          note: noteInput.value.trim(),
          expires: days * 24 * 60 * 60 * 1000,
          group: chosenGroup ? chosenGroup.group : "",
        }),
      });
      outBox.replaceChildren(...inviteLink(res.url, res.note));
      outBox.hidden = false;
    } catch (e: any) {
      if (role === "guest" && String(e?.message || "").toLowerCase().includes("guests")) {
        guestsOut = true;
      } else {
        errHandle.set(e?.message || "Could not create invite link.");
      }
    } finally {
      pending = false;
      syncBtn();
    }
  };

  wrap.append(noteInput, roleSel, roleNote, usesSel, daysSel, groupBox, guestsNotice, errHandle.el, goBtn, outBox);
  openSheetFrame({ title: "Invite to " + (workspaceName || "PiG Roam"), children: wrap, triggerEl, onClose: () => groupPicker.dispose() });
}

// Upstream: apps/p4/plugins/things/who-is-here.tsx:57-330 (WhoIsHere + AddPerson + PersonView/GroupView links).
export function openWhoIsHereSheet(workspace: string, triggerEl?: HTMLElement | null): void {
  const wrap = document.createElement("div");
  wrap.className = "pg-things-fields";
  wrap.dataset.thingsWhoIsHere = workspace || "";
  const errHandle = createActionError();
  const body = document.createElement("div");
  body.className = "pg-things-fields";
  wrap.append(errHandle.el, body);
  let disposed = false;

  const load = async () => {
    errHandle.clear();
    try {
      const qs = workspace ? "?workspace=" + encodeURIComponent(workspace) : "";
      const snap = await apiFetch<any>("/api/things/people" + qs);
      if (disposed) return;
      body.replaceChildren();

      const bar = document.createElement("div");
      bar.className = "pg-me-bar";
      const showsLbl = document.createElement("label");
      const showsCb = document.createElement("input");
      showsCb.type = "checkbox";
      showsCb.dataset.thingsShowsPeople = "";
      showsCb.checked = Boolean(snap.showsPeople);
      showsCb.disabled = !snap.canHide;
      showsCb.onchange = async () => {
        try {
          await apiFetch("/api/things/people", { method: "PATCH", body: JSON.stringify({ workspace: snap.workspace, showsPeople: showsCb.checked }) });
          await load();
        } catch (e: any) { errHandle.set(e?.message || "Failed to update."); }
      };
      showsLbl.append(showsCb, " Show people from above");
      bar.append(showsLbl);

      if (snap.canManage) {
        const addBtn = document.createElement("button");
        addBtn.type = "button";
        addBtn.className = "pg-btn-secondary";
        addBtn.dataset.thingsAddPerson = "";
        addBtn.textContent = "Add someone";
        addBtn.onclick = () => {
          const aWrap = document.createElement("div");
          aWrap.className = "pg-things-fields";
          aWrap.dataset.thingsAddPersonSheet = "";
          const aErr = createActionError();
          let aSheet: SheetFrameHandle | null = null;
          const picker = createPartyPicker({
            workspace: snap.workspace,
            purpose: "people",
            label: "Search",
            onPick: async (picked) => {
              picker.setDisabled(true);
              aErr.clear();
              try {
                await apiFetch("/api/things/people", {
                  method: "POST",
                  body: JSON.stringify({ workspace: snap.workspace, action: "putIn", party: picked.party }),
                });
                aSheet?.close();
                await load();
              } catch (e: any) {
                aErr.set(e?.message || "Could not add.");
                picker.setDisabled(false);
              }
            },
          });
          aWrap.append(picker.el, aErr.el);
          aSheet = openSheetFrame({ title: "Add someone", children: aWrap, triggerEl: addBtn, onClose: () => picker.dispose() });
        };

        const invBtn = document.createElement("button");
        invBtn.type = "button";
        invBtn.className = "pg-btn-secondary";
        invBtn.setAttribute(PANE_OPENS, "invite:" + snap.workspace);
        invBtn.textContent = "Invite";
        invBtn.onclick = () => openInviteSheet(snap.workspace, snap.name, invBtn);

        const grpBtn = document.createElement("button");
        grpBtn.type = "button";
        grpBtn.className = "pg-btn-secondary";
        grpBtn.textContent = "Make group";
        grpBtn.onclick = () => {
          const gWrap = document.createElement("div");
          gWrap.className = "pg-things-fields";
          gWrap.dataset.thingsMakeGroupSheet = "";
          const gIn = document.createElement("input");
          gIn.type = "text";
          gIn.className = "pg-form-input";
          gIn.dataset.thingsGroupName = "";
          gIn.placeholder = "Group name";
          const gGo = document.createElement("button");
          gGo.type = "button";
          gGo.className = "pg-btn-primary";
          gGo.textContent = "Make group";
          gGo.disabled = true;
          gIn.oninput = () => { gGo.disabled = gIn.value.trim() === ""; };
          const gErr = createActionError();
          gWrap.append(gIn, gGo, gErr.el);
          const gSheet = openSheetFrame({ title: "Make group", children: gWrap, triggerEl: grpBtn, onClose: () => {} });
          gGo.onclick = async () => {
            const name = gIn.value.trim();
            if (!name) return;
            gGo.disabled = true;
            try {
              await apiFetch("/api/things/groups", { method: "POST", body: JSON.stringify({ workspace: snap.workspace, name }) });
              gSheet.close();
              await load();
            } catch (e: any) { gErr.set(e?.message || "Could not make group."); gGo.disabled = false; }
          };
        };

        const wmBtn = document.createElement("button");
        wmBtn.type = "button";
        wmBtn.className = "pg-btn-secondary";
        wmBtn.setAttribute(PANE_OPENS, "share:" + snap.workspace);
        wmBtn.textContent = "Who may";
        wmBtn.onclick = () => openWhoMaySheet(snap.workspace, snap.workspace, "Who may", wmBtn);

        bar.append(addBtn, invBtn, grpBtn, wmBtn);
      }
      body.append(bar);

      const people: any[] = Array.isArray(snap.people) ? snap.people : [];
      let peopleLimit = 25;
      const renderPartyRow = (p: any): HTMLElement => {
        const li = document.createElement("li");
        li.className = "pg-things-row";
        const left = document.createElement("div");
        if (p.party?.kind === "person" && p.party?.person) {
          const pBtn = document.createElement("button");
          pBtn.type = "button";
          pBtn.className = "pg-things-link-btn";
          pBtn.dataset.thingsOpenPerson = p.party.person;
          pBtn.setAttribute(PANE_OPENS, "person:" + p.party.person);
          pBtn.textContent = p.name || p.partyKey;
          pBtn.onclick = () => openPersonViewSheet(snap.workspace, p.party.person, pBtn);
          left.append(pBtn);
        } else if (p.party?.kind === "group" && p.party?.group) {
          const gBtn = document.createElement("button");
          gBtn.type = "button";
          gBtn.className = "pg-things-link-btn";
          gBtn.dataset.thingsOpenGroup = p.party.group;
          gBtn.setAttribute(PANE_OPENS, "group:" + p.party.group);
          gBtn.textContent = p.name || p.partyKey;
          gBtn.onclick = () => openGroupViewSheet(snap.workspace, p.party.group, gBtn);
          left.append(gBtn);
        } else {
          left.textContent = p.name || p.partyKey;
        }
        if (p.owner) {
          const chip = document.createElement("span");
          chip.className = "pg-chip";
          chip.textContent = "Owner";
          left.append(" ", chip);
        }
        if (p.guests) {
          const desc = document.createElement("div");
          desc.className = "pg-me-hint";
          desc.textContent = "Everyone who joined by a guest link";
          left.append(desc);
        }
        if (p.from) {
          const fromEl = document.createElement("span");
          fromEl.className = "pg-things-faded";
          fromEl.dataset.thingsFrom = "above";
          fromEl.textContent = "from " + p.from;
          left.append(" ", fromEl);
        }
        li.append(left);
        if (snap.canManage && !p.owner) {
          const rm = document.createElement("button");
          rm.type = "button";
          rm.className = "pg-btn-secondary";
          rm.dataset.thingsTakeOut = p.partyKey;
          rm.textContent = "Take out";
          const doTakeOut = async () => {
            await apiFetch("/api/things/people", { method: "POST", body: JSON.stringify({ workspace: snap.workspace, action: "takeOut", party: p.party }) });
            await load();
          };
          rm.onclick = async () => {
            if (p.guests && p.party?.kind === "group" && p.party?.group) {
              // Upstream: apps/p4/plugins/things/who-is-here.tsx:309-342 (TakeOutGuests confirm SheetFrame).
              const gWrap = document.createElement("div");
              gWrap.className = "pg-things-fields";
              gWrap.dataset.thingsTakeOutGuests = "";
              const countP = document.createElement("p");
              countP.className = "pg-things-faded";
              const gErr = createActionError();
              const row = document.createElement("div");
              row.className = "pg-things-btn-row";
              const goBtn = document.createElement("button");
              goBtn.type = "button";
              goBtn.className = "pg-things-btn-danger";
              goBtn.dataset.thingsTakeOutGuestsGo = "";
              goBtn.textContent = "Take out";
              goBtn.disabled = true;
              const cancelBtn = document.createElement("button");
              cancelBtn.type = "button";
              cancelBtn.className = "pg-btn-secondary";
              cancelBtn.dataset.thingsTakeOutGuestsCancel = "";
              cancelBtn.textContent = "Cancel";
              row.append(goBtn, cancelBtn);
              gWrap.append(countP, gErr.el, row);
              let gSheet: SheetFrameHandle | null = null;
              cancelBtn.onclick = () => gSheet?.close();
              goBtn.onclick = async () => {
                goBtn.disabled = true;
                gErr.clear();
                try {
                  await doTakeOut();
                  gSheet?.close();
                } catch (e: any) {
                  gErr.set(e?.message || "Could not remove Guests.");
                  goBtn.disabled = false;
                }
              };
              gSheet = openSheetFrame({ title: "Take out Guests", children: gWrap, triggerEl: rm, onClose: () => {} });
              try {
                const gInfo = await apiFetch<any>("/api/things/groups/" + encodeURIComponent(p.party.group));
                const members: any[] = Array.isArray(gInfo?.group?.members) ? gInfo.group.members : (Array.isArray(gInfo?.members) ? gInfo.members : []);
                const distinct = new Set(members.map((m: any) => String(m.person || m.id || ""))).size;
                countP.dataset.thingsTakeOutGuestsCount = String(distinct);
                countP.textContent = distinct === 1
                  ? "1 guest is in this group. Taking out Guests removes their access here and guest links stop working."
                  : (distinct + " guests are in this group. Taking out Guests removes their access here and guest links stop working.");
                goBtn.disabled = false;
              } catch (e: any) {
                if (e?.status === 403 || e?.status === 404) {
                  gErr.set("You can't see who is in this group.");
                } else {
                  gErr.set(e?.message || "Could not load Guests.");
                }
              }
              return;
            }
            try {
              await doTakeOut();
            } catch (e: any) { errHandle.set(e?.message || "Could not remove."); }
          };
          li.append(rm);
        }
        return li;
      };
      const rowsHost = document.createElement("div");
      const renderPeopleFold = () => {
        rowsHost.replaceChildren();
        const sorted = [...people].sort((a: any, b: any) => {
          const an = String(a.name || "").trim();
          const bn = String(b.name || "").trim();
          if (Boolean(an) !== Boolean(bn)) return an ? -1 : 1;
          return (an || String(a.partyKey || "")).localeCompare(bn || String(b.partyKey || ""));
        });
        const shown = sorted.slice(0, peopleLimit);
        const fold = createFoldedRows({
          hold: { kind: "ready", rows: shown },
          hidden: (p: any) => Boolean(p.hidden),
          render: renderPartyRow,
          empty: "Nobody here yet.",
          marker: "people",
          more: {
            moreAfter: sorted.length > peopleLimit,
            more: async () => { peopleLimit += 25; renderPeopleFold(); },
          },
        });
        if (fold) rowsHost.append(fold);
      };
      renderPeopleFold();
      body.append(rowsHost);
    } catch (e: any) {
      errHandle.set(e?.message || "Failed to load people.");
    }
  };
  openSheetFrame({ title: "Who is here", children: wrap, triggerEl, onClose: () => { disposed = true; } });
  void load();
}
// ─────────────────────────────────────────────────────────────────────────────
// Workspace MoveReport, MoveDialog, MovedNotice, MoveOptions, Drag-and-Drop
// Upstream: apps/p4/plugins/things/{move-read.ts,move-options.ts,move-dialog.tsx,
//           moved-notice.tsx,move-drop.ts,move-drag.ts}
// ─────────────────────────────────────────────────────────────────────────────

export interface MoveWorkspaceKindView {
  readonly leaf: boolean;
  readonly madeIn?: readonly string[];
}

export interface MoveReportLostThing {
  readonly thing?: string;
  readonly id?: string;
  readonly kind: string;
  readonly name: string;
}

export interface MoveReportLostParty {
  readonly partyKey?: string;
  readonly name: string;
  readonly unnamed?: boolean;
}

export interface MoveReportChoice {
  readonly thing: string;
  readonly what: string | { readonly key: string; readonly text?: string };
  readonly count: number;
}

export interface MoveReportData {
  readonly things: readonly MoveReportLostThing[];
  readonly unseenThings: number;
  readonly parties: readonly MoveReportLostParty[];
  readonly unseenParties: number;
  readonly groupUses: { readonly members: number; readonly ticks: number; readonly invites: number };
  readonly choices?: readonly MoveReportChoice[];
  readonly references?: readonly MoveReportChoice[];
  readonly archivedLeftOut: boolean;
}

export interface MoveOffer {
  readonly key: string;
  readonly label: string;
  readonly byDefault: boolean;
  run(signal?: AbortSignal): Promise<unknown>;
}

export interface MoveOfferArgs {
  readonly workspace: string;
  readonly kind: string;
  readonly to: string;
}

export interface MoveOption {
  readonly plugin?: string;
  readonly kinds: readonly string[];
  offer(args: MoveOfferArgs, signal?: AbortSignal): Promise<MoveOffer | undefined>;
}

const _moveOptions: MoveOption[] = [];

// Upstream: apps/p4/plugins/things/move-options.ts:43-61 (moveOption, offersOf).
export function registerMoveOption(option: MoveOption): () => void {
  _moveOptions.push(option);
  return () => {
    const idx = _moveOptions.indexOf(option);
    if (idx !== -1) _moveOptions.splice(idx, 1);
  };
}

export function getMoveOptions(): readonly MoveOption[] {
  return [..._moveOptions].sort((a, b) => (a.plugin || "").localeCompare(b.plugin || ""));
}

export async function offersOf(
  options: readonly MoveOption[],
  args: MoveOfferArgs,
  signal?: AbortSignal
): Promise<MoveOffer[]> {
  const offers: MoveOffer[] = [];
  for (const option of options) {
    if (signal?.aborted) break;
    if (!option.kinds.includes(args.kind)) continue;
    const offer = await option.offer(args, signal);
    if (offer !== undefined) offers.push(offer);
  }
  return offers;
}

// Upstream: apps/p4/plugins/things/move-read.ts:63-101 (mayGo, takesNothing, readMove, moveFrom).
export function mayGo(
  kinds: Readonly<Record<string, MoveWorkspaceKindView>>,
  moved: { readonly kind: string; readonly parent: string },
  destination: { readonly workspace: string; readonly kind: string; readonly link: boolean }
): boolean {
  const holds = kinds[destination.kind];
  const madeIn = kinds[moved.kind]?.madeIn;
  return (
    destination.link &&
    destination.workspace !== moved.parent &&
    holds !== undefined &&
    !holds.leaf &&
    (madeIn === undefined || madeIn.length === 0 || madeIn.includes(destination.kind))
  );
}

export function takesNothing(report: MoveReportData): boolean {
  const choices = report.choices ?? report.references ?? [];
  const uses = report.groupUses
    ? report.groupUses.members + report.groupUses.ticks + report.groupUses.invites
    : 0;
  return (
    (report.things?.length ?? 0) === 0 &&
    (report.unseenThings ?? 0) === 0 &&
    (report.parties?.length ?? 0) === 0 &&
    (report.unseenParties ?? 0) === 0 &&
    uses === 0 &&
    choices.length === 0
  );
}

export interface MoveTarget {
  readonly parent: string;
  readonly workspace: string;
  readonly kind: string;
  readonly to: string;
}

export interface ReadMoveResult {
  readonly kind: "ready";
  readonly report: MoveReportData;
  readonly offers: readonly MoveOffer[];
}

export async function readMove(
  target: MoveTarget,
  options: readonly MoveOption[] = getMoveOptions(),
  signal?: AbortSignal
): Promise<ReadMoveResult> {
  const res = await apiFetch("/api/things/workspaces/move-report", {
    method: "POST",
    body: JSON.stringify({ parent: target.parent, workspace: target.workspace, to: target.to }),
    signal,
  });
  const report: MoveReportData = res?.report ?? {
    things: [],
    unseenThings: 0,
    parties: [],
    unseenParties: 0,
    groupUses: { members: 0, ticks: 0, invites: 0 },
    choices: [],
    archivedLeftOut: false,
  };
  const offers = await offersOf(options, { workspace: target.workspace, kind: target.kind, to: target.to }, signal);
  return { kind: "ready", report, offers };
}

export async function moveFrom(
  args: { readonly parent: string; readonly workspace: string; readonly to: string },
  signal?: AbortSignal
): Promise<void> {
  await apiFetch("/api/things/workspaces/move", {
    method: "POST",
    body: JSON.stringify({ parent: args.parent, workspace: args.workspace, to: args.to }),
    signal,
  });
}

// Upstream: apps/p4/plugins/things/moved-notice.tsx:16-60 (MovedNotice).
export function createMovedNotice(opts: {
  name: string;
  toName: string;
  onUndo: () => void | Promise<void>;
  onDone: () => void;
  durationMs?: number;
}): { el: HTMLElement; dismiss: () => void } {
  const card = document.createElement("div");
  card.className = "pg-moved-notice";
  card.dataset.thingsMoved = "";
  card.setAttribute("role", "status");
  card.setAttribute("aria-live", "polite");

  const msg = document.createElement("span");
  msg.textContent = opts.name + " moved to " + opts.toName;

  const undoBtn = document.createElement("button");
  undoBtn.type = "button";
  undoBtn.className = "pg-btn-secondary";
  undoBtn.dataset.thingsMovedUndo = "";
  undoBtn.textContent = "Undo";

  let finished = false;
  const startPath = typeof location !== "undefined" ? location.pathname + location.search : "";
  let timer: number | undefined;

  const dismiss = () => {
    if (finished) return;
    finished = true;
    if (timer !== undefined) clearTimeout(timer);
    window.removeEventListener("popstate", onRoute);
    window.removeEventListener("pig-roam:route-changed", onRoute);
    card.remove();
    opts.onDone();
  };

  const onRoute = () => {
    const nowPath = typeof location !== "undefined" ? location.pathname + location.search : "";
    if (nowPath !== startPath) dismiss();
  };

  undoBtn.onclick = () => {
    void Promise.resolve(opts.onUndo());
    dismiss();
  };

  card.append(msg, undoBtn);
  timer = window.setTimeout(dismiss, opts.durationMs ?? 8000);
  window.addEventListener("popstate", onRoute);
  window.addEventListener("pig-roam:route-changed", onRoute);
  return { el: card, dismiss };
}

// Upstream: apps/p4/plugins/things/move-dialog.tsx:44-330 (MoveDialog).
export function openMoveDialog(opts: {
  parent: string;
  workspace: string;
  kind: string;
  name?: string;
  to?: string;
  onMoved?: (destination: string) => void;
  onClose?: () => void;
  triggerEl?: HTMLElement | null;
}): { close: () => void } {
  let disposed = false;
  let currentTo: string | undefined = opts.to;
  let currentLevel: string = opts.to ?? opts.parent;
  let moved = false;
  let pending = false;
  let wsName = opts.name || "";
  let currentRead: { kind: "none" } | { kind: "loading" } | { kind: "failed"; error: string } | ReadMoveResult = { kind: "none" };
  let chosen = new Set<MoveOffer>();
  let readAbort: AbortController | null = null;

  const wrap = document.createElement("div");
  wrap.className = "pg-move-dialog";
  wrap.dataset.thingsMove = opts.workspace;
  const isNarrow = () => typeof window !== "undefined" && typeof window.matchMedia === "function" && window.matchMedia("(max-width: 47.99rem)").matches;
  const syncNarrow = () => {
    if (isNarrow()) wrap.dataset.narrow = "";
    else delete wrap.dataset.narrow;
  };
  syncNarrow();

  const destSection = document.createElement("div");
  destSection.className = "pg-move-level";
  const destLabel = document.createElement("span");
  destLabel.className = "pg-form-label";
  destLabel.textContent = "Where it goes";
  const levelHost = document.createElement("div");
  levelHost.className = "pg-move-level";
  destSection.append(destLabel, levelHost);

  const reportHost = document.createElement("div");
  const confirmBtn = document.createElement("button");
  confirmBtn.type = "button";
  confirmBtn.className = "pg-btn-primary pg-move-confirm";
  confirmBtn.dataset.thingsMoveConfirm = "";
  confirmBtn.textContent = "Move";
  confirmBtn.disabled = true;

  const actionErr = createActionError();
  wrap.append(destSection, reportHost, confirmBtn, actionErr.el);

  const syncConfirm = () => {
    confirmBtn.disabled = currentTo === undefined || currentRead.kind !== "ready" || moved || pending;
  };

  const renderReport = () => {
    reportHost.replaceChildren();
    syncConfirm();
    if (currentTo === undefined) return;
    if (currentRead.kind === "failed") {
      const errEl = createActionError();
      errEl.set(currentRead.error);
      reportHost.append(errEl.el);
      return;
    }
    if (currentRead.kind !== "ready") return;
    const { report, offers } = currentRead;
    const stack = document.createElement("div");
    stack.className = "pg-move-report";
    stack.dataset.thingsMoveReport = "";

    const names = new Map<string, string>();
    for (const t of report.things || []) {
      const tid = t.id || t.thing || "";
      if (tid) names.set(tid, t.name);
    }
    const uses = report.groupUses
      ? report.groupUses.members + report.groupUses.ticks + report.groupUses.invites
      : 0;
    const people = (report.parties || []).map((row) => (row.unnamed ? "an agent" : row.name));

    if (takesNothing(report)) {
      const p = document.createElement("div");
      p.textContent = "What comes here from above and who is here stay as they are.";
      stack.append(p);
    }
    if ((report.things?.length ?? 0) > 0) {
      const p = document.createElement("div");
      p.dataset.thingsMoveLost = "";
      p.textContent = "Stops coming here: " + report.things.map((t) => t.name).join(", ");
      stack.append(p);
    }
    if ((report.unseenThings ?? 0) > 0) {
      const p = document.createElement("div");
      p.textContent = report.unseenThings === 1
        ? "1 more thing you can't see"
        : report.unseenThings + " more things you can't see";
      stack.append(p);
    }
    if (people.length > 0) {
      const p = document.createElement("div");
      p.dataset.thingsMovePeople = "";
      p.textContent = "No longer here: " + people.join(", ");
      stack.append(p);
    }
    if ((report.unseenParties ?? 0) > 0) {
      const p = document.createElement("div");
      p.textContent = report.unseenParties === 1
        ? "1 more person"
        : report.unseenParties + " more people";
      stack.append(p);
    }
    if (uses > 0) {
      const p = document.createElement("div");
      p.dataset.thingsMoveUses = "";
      p.textContent = uses === 1
        ? "1 use of a group that can't be used there is removed"
        : uses + " uses of groups that can't be used there are removed";
      stack.append(p);
    }
    const choices = report.choices ?? report.references ?? [];
    for (const ch of choices) {
      const p = document.createElement("div");
      p.dataset.thingsMoveChoice = ch.thing;
      const whatText = typeof ch.what === "string" ? ch.what : (ch.what?.text || ch.what?.key || "Choices");
      const thingName = names.get(ch.thing) || "a thing you can't see";
      p.textContent = whatText + ": " + ch.count + " here use " + thingName;
      stack.append(p);
    }
    if (report.archivedLeftOut) {
      const p = document.createElement("div");
      p.textContent = "Archived sessions below aren't counted.";
      stack.append(p);
    }
    for (const offer of offers) {
      const lbl = document.createElement("label");
      lbl.className = "pg-move-option";
      const cb = document.createElement("input");
      cb.type = "checkbox";
      cb.checked = chosen.has(offer);
      cb.dataset.thingsMoveOption = offer.key;
      cb.onchange = () => {
        if (cb.checked) chosen.add(offer);
        else chosen.delete(offer);
      };
      const span = document.createElement("span");
      span.textContent = offer.label;
      lbl.append(cb, span);
      stack.append(lbl);
    }
    reportHost.append(stack);
  };

  const loadReport = async (dest: string | undefined) => {
    if (readAbort) {
      readAbort.abort();
      readAbort = null;
    }
    if (dest === undefined) {
      currentRead = { kind: "none" };
      chosen = new Set();
      renderReport();
      return;
    }
    const abort = new AbortController();
    readAbort = abort;
    currentRead = { kind: "loading" };
    chosen = new Set();
    renderReport();
    try {
      const ready = await readMove(
        { parent: opts.parent, workspace: opts.workspace, kind: opts.kind, to: dest },
        getMoveOptions(),
        abort.signal
      );
      if (disposed || abort.signal.aborted) return;
      currentRead = ready;
      chosen = new Set(ready.offers.filter((o) => o.byDefault));
      renderReport();
    } catch (e: any) {
      if (disposed || abort.signal.aborted) return;
      currentRead = { kind: "failed", error: e?.message || "Could not check move." };
      renderReport();
    }
  };

  const loadLevel = async (at: string) => {
    levelHost.replaceChildren();
    try {
      const data = await apiFetch("/api/things/workspaces?workspace=" + encodeURIComponent(at));
      if (disposed || !data?.info) return;
      const info = data.info;
      const kinds: Record<string, MoveWorkspaceKindView> = data.workspaceKinds || {};
      const children: Array<{ workspace: string; kind: string; name: string; link: boolean }> = Array.isArray(data.children) ? data.children : [];
      const sorted = [...children].sort((a, b) => (a.name || "").localeCompare(b.name || ""));

      const bar = document.createElement("div");
      bar.className = "pg-move-level-bar";
      if (info.parent) {
        const upBtn = document.createElement("button");
        upBtn.type = "button";
        upBtn.className = "pg-btn-secondary";
        upBtn.dataset.thingsMoveUp = "";
        upBtn.setAttribute("aria-label", "Up");
        upBtn.textContent = "↑";
        upBtn.onclick = () => {
          currentLevel = info.parent;
          void loadLevel(currentLevel);
        };
        bar.append(upBtn);
      }
      const hereBtn = document.createElement("button");
      hereBtn.type = "button";
      hereBtn.dataset.thingsMoveHere = info.workspace;
      hereBtn.className = currentTo === info.workspace ? "pg-btn-primary" : "pg-btn-secondary";
      hereBtn.textContent = "Move here";
      const canHere = info.workspace !== opts.workspace && mayGo(
        kinds,
        { kind: opts.kind, parent: opts.parent },
        { workspace: info.workspace, kind: info.kind, link: Boolean(data.link) }
      );
      hereBtn.disabled = !canHere;
      hereBtn.onclick = () => {
        currentTo = info.workspace;
        void loadLevel(currentLevel);
        void loadReport(currentTo);
      };
      bar.append(hereBtn);
      levelHost.append(bar);

      const ul = document.createElement("ul");
      ul.className = "pg-move-rows";
      for (const row of sorted) {
        const li = document.createElement("li");
        li.className = "pg-move-row";
        const isSelf = row.workspace === opts.workspace;
        const allowed = !isSelf && mayGo(
          kinds,
          { kind: opts.kind, parent: opts.parent },
          { workspace: row.workspace, kind: row.kind, link: Boolean(row.link) }
        );
        const destBtn = document.createElement("button");
        destBtn.type = "button";
        destBtn.className = (currentTo === row.workspace ? "pg-btn-primary" : "pg-btn-secondary") + " pg-move-destination";
        destBtn.dataset.thingsMoveDestination = row.workspace;
        destBtn.disabled = !allowed;
        destBtn.textContent = row.name || row.workspace;
        destBtn.onclick = () => {
          currentTo = row.workspace;
          void loadLevel(currentLevel);
          void loadReport(currentTo);
        };
        li.append(destBtn);

        const isContainer = kinds[row.kind]?.leaf === false;
        if (isContainer && !isSelf) {
          const intoBtn = document.createElement("button");
          intoBtn.type = "button";
          intoBtn.className = "pg-btn-secondary";
          intoBtn.dataset.thingsMoveInto = row.workspace;
          intoBtn.setAttribute("aria-label", "Into " + (row.name || row.workspace));
          intoBtn.textContent = "›";
          intoBtn.onclick = () => {
            currentLevel = row.workspace;
            void loadLevel(currentLevel);
          };
          li.append(intoBtn);
        }
        ul.append(li);
      }
      levelHost.append(ul);
    } catch (e: any) {
      actionErr.set(e?.message || "Failed to load workspace level.");
    }
  };

  const sheet = openSheetFrame({
    title: "Move " + (wsName || opts.workspace),
    children: wrap,
    triggerEl: opts.triggerEl,
    onClose: () => {
      disposed = true;
      if (readAbort) readAbort.abort();
      opts.onClose?.();
    },
  });

  confirmBtn.onclick = async () => {
    if (currentTo === undefined || currentRead.kind !== "ready" || moved || pending) return;
    const dest = currentTo;
    const offersToRun = currentRead.offers.filter((o) => chosen.has(o));
    pending = true;
    actionErr.clear();
    syncConfirm();
    try {
      await moveFrom({ parent: opts.parent, workspace: opts.workspace, to: dest });
      moved = true;
      for (const offer of offersToRun) {
        await offer.run();
      }
      opts.onMoved?.(dest);
      sheet.close();
    } catch (e: any) {
      actionErr.set(e?.message || "Move failed.");
    } finally {
      pending = false;
      syncConfirm();
    }
  };

  void loadLevel(currentLevel);
  if (currentTo !== undefined) void loadReport(currentTo);
  return sheet;
}

// Upstream: apps/p4/plugins/things/move-drop.ts:29-71 (useMoveDrop).
export async function handleMoveDrop(
  args: MoveTarget & { readonly name: string; readonly toName: string },
  opts: {
    noticeHost?: HTMLElement | null;
    onMoved?: (destination: string) => void;
    onError?: (msg: string) => void;
  } = {}
): Promise<"moved" | "dialog" | "error"> {
  try {
    const read = await readMove(args, getMoveOptions());
    if (!takesNothing(read.report) || read.offers.some((o) => o.byDefault)) {
      openMoveDialog({
        parent: args.parent,
        workspace: args.workspace,
        kind: args.kind,
        name: args.name,
        to: args.to,
        onMoved: opts.onMoved,
      });
      return "dialog";
    }
    await moveFrom(args);
    opts.onMoved?.(args.to);
    if (opts.noticeHost) {
      const notice = createMovedNotice({
        name: args.name,
        toName: args.toName,
        onUndo: async () => {
          try {
            await moveFrom({ parent: args.to, workspace: args.workspace, to: args.parent });
            opts.onMoved?.(args.parent);
          } catch (e: any) {
            opts.onError?.(e?.message || "Undo failed.");
          }
        },
        onDone: () => {},
      });
      opts.noticeHost.prepend(notice.el);
    }
    return "moved";
  } catch (e: any) {
    opts.onError?.(e?.message || "Move failed.");
    return "error";
  }
}

// Upstream: apps/p4/plugins/things/move-drag.ts:62-154 (useWorkspaceDrag).
export interface DraggedWorkspace {
  readonly workspace: string;
  readonly kind: string;
  readonly parent: string;
  readonly name: string;
}

export interface WorkspaceDropTarget {
  readonly workspace: string;
  readonly kind: string;
  readonly name: string;
  readonly link: boolean;
  readonly path: readonly string[];
  readonly onHover?: () => void;
}

export function createWorkspaceDrag(
  getKinds: () => Readonly<Record<string, MoveWorkspaceKindView>>,
  onDrop: (item: DraggedWorkspace, target: WorkspaceDropTarget) => void
) {
  const DRAG_START = 5;
  const HOVER_MS = 600;
  const targets = new Map<string, { target: WorkspaceDropTarget; el: HTMLElement }>();
  let activeItem: DraggedWorkspace | undefined;
  let overId: string | undefined;

  const allowed = (item: DraggedWorkspace, target: WorkspaceDropTarget): boolean =>
    mayGo(getKinds(), item, target) && !target.path.includes(item.workspace);

  const syncAttrs = () => {
    for (const [id, entry] of targets) {
      entry.el.dataset.thingsDropTarget = id;
      if (!activeItem) {
        delete entry.el.dataset.thingsDrop;
        delete entry.el.dataset.thingsDropOver;
      } else {
        entry.el.dataset.thingsDrop = allowed(activeItem, entry.target) ? "allowed" : "refused";
        if (overId === id) entry.el.dataset.thingsDropOver = "";
        else delete entry.el.dataset.thingsDropOver;
      }
    }
  };

  const swallowClick = (ev: MouseEvent) => {
    ev.stopPropagation();
    ev.preventDefault();
  };

  const start = (item: DraggedWorkspace, ev: PointerEvent) => {
    if (ev.button !== 0 || ev.pointerType === "touch") return;
    const { pointerId, clientX, clientY } = ev;
    let moving = false;
    let at: WorkspaceDropTarget | undefined;
    let hoverTimer: number | undefined;

    const targetAt = (x: number, y: number): WorkspaceDropTarget | undefined => {
      const hit = document.elementFromPoint(x, y)?.closest<HTMLElement>("[data-things-drop-target]");
      const id = hit?.getAttribute("data-things-drop-target") ?? "";
      const entry = targets.get(id);
      return entry && allowed(item, entry.target) ? entry.target : undefined;
    };

    const onMove = (next: PointerEvent) => {
      if (next.pointerId !== pointerId) return;
      if (!moving && Math.hypot(next.clientX - clientX, next.clientY - clientY) < DRAG_START) return;
      if (!moving) {
        moving = true;
        activeItem = item;
        syncAttrs();
      }
      const t = targetAt(next.clientX, next.clientY);
      if (t?.workspace === at?.workspace) return;
      at = t;
      overId = t?.workspace;
      syncAttrs();
      if (hoverTimer !== undefined) { clearTimeout(hoverTimer); hoverTimer = undefined; }
      if (t?.onHover) hoverTimer = window.setTimeout(t.onHover, HOVER_MS);
    };

    const stop = (drop: boolean) => {
      window.removeEventListener("pointermove", onMove, true);
      window.removeEventListener("pointerup", onUp, true);
      window.removeEventListener("pointercancel", onCancel, true);
      window.removeEventListener("keydown", onKey, true);
      if (hoverTimer !== undefined) { clearTimeout(hoverTimer); hoverTimer = undefined; }
      activeItem = undefined;
      overId = undefined;
      syncAttrs();
      if (!moving) return;
      window.addEventListener("click", swallowClick, { capture: true, once: true });
      window.setTimeout(() => window.removeEventListener("click", swallowClick, true), 0);
      if (drop && at) onDrop(item, at);
    };

    const onUp = (next: PointerEvent) => {
      if (next.pointerId !== pointerId) return;
      if (moving) at = targetAt(next.clientX, next.clientY);
      stop(true);
    };
    const onCancel = (next: PointerEvent) => {
      if (next.pointerId === pointerId) stop(false);
    };
    const onKey = (next: KeyboardEvent) => {
      if (next.key === "Escape") stop(false);
    };

    window.addEventListener("pointermove", onMove, true);
    window.addEventListener("pointerup", onUp, true);
    window.addEventListener("pointercancel", onCancel, true);
    window.addEventListener("keydown", onKey, true);
  };

  return {
    bindSource(el: HTMLElement, item: DraggedWorkspace): () => void {
      const handler = (ev: PointerEvent) => start(item, ev);
      el.addEventListener("pointerdown", handler);
      return () => el.removeEventListener("pointerdown", handler);
    },
    registerTarget(el: HTMLElement, target: WorkspaceDropTarget): () => void {
      el.dataset.thingsDropTarget = target.workspace;
      targets.set(target.workspace, { target, el });
      syncAttrs();
      return () => {
        if (targets.get(target.workspace)?.el === el) targets.delete(target.workspace);
      };
    },
  };
}

// ─────────────────────────────────────────────────────────────────────────────
// ConversationTranscript primitives: RowCache, VirtualLayout, KeptHeights,
// RowEstimator, ShownTracker, markRead, Senders, TranscriptMessages, ImageGrid
// Upstream: apps/p4/plugins/transcript/{row-cache.ts,list/layout.ts,
//           list/heights.ts,list/estimate.ts,shown.ts,mark-read.ts,senders.ts,
//           messages.ts,rows/images.tsx,conversation-model.ts}
// ─────────────────────────────────────────────────────────────────────────────

// Upstream: apps/p4/plugins/transcript/row-cache.ts:7-29 (RowCache).
export class RowCache<R> {
  private _rows = new Map<string, { readonly inputs: readonly unknown[]; readonly row: R }>();
  private _seen = new Map<string, { readonly inputs: readonly unknown[]; readonly row: R }>();

  row(key: string, inputs: readonly unknown[], build: () => R): R {
    const kept = this._rows.get(key) ?? this._seen.get(key);
    const row =
      kept !== undefined &&
      kept.inputs.length === inputs.length &&
      kept.inputs.every((input, i) => input === inputs[i])
        ? kept.row
        : build();
    this._seen.set(key, row === kept?.row ? kept : { inputs, row });
    return row;
  }

  sweep(): void {
    this._rows = this._seen;
    this._seen = new Map();
  }
}

// Upstream: apps/p4/plugins/transcript/list/layout.ts:6-87 (Layout).
export class VirtualLayout {
  readonly keys: readonly string[];
  private readonly _heights: Float64Array;
  private readonly _offsets: Float64Array;
  private readonly _index = new Map<string, number>();
  private _stale: number;

  constructor(keys: readonly string[], heightOf: (key: string, index: number) => number) {
    this.keys = keys;
    this._heights = new Float64Array(keys.length);
    this._offsets = new Float64Array(keys.length + 1);
    for (let i = 0; i < keys.length; i++) {
      this._heights[i] = heightOf(keys[i]!, i);
      this._offsets[i + 1] = this._offsets[i]! + this._heights[i]!;
      this._index.set(keys[i]!, i);
    }
    this._stale = keys.length + 1;
  }

  get length(): number { return this.keys.length; }
  get total(): number { this._refresh(); return this._offsets[this.keys.length]!; }
  indexOf(key: string): number | undefined { return this._index.get(key); }
  offset(index: number): number { this._refresh(); return this._offsets[index]!; }
  height(index: number): number { return this._heights[index]!; }

  setHeight(index: number, height: number): boolean {
    if (this._heights[index] === height) return false;
    this._heights[index] = height;
    this._stale = Math.min(this._stale, index + 1);
    return true;
  }

  rowAt(y: number): number {
    this._refresh();
    let low = 0;
    let high = this.keys.length - 1;
    while (low < high) {
      const middle = (low + high + 1) >> 1;
      if (this._offsets[middle]! <= y) low = middle;
      else high = middle - 1;
    }
    return Math.max(low, 0);
  }

  range(top: number, bottom: number): readonly [number, number] {
    if (this.keys.length === 0) return [0, 0];
    return [this.rowAt(top), Math.min(this.rowAt(bottom) + 1, this.keys.length)];
  }

  private _refresh(): void {
    if (this._stale > this.keys.length) return;
    for (let i = this._stale; i <= this.keys.length; i++) {
      this._offsets[i] = this._offsets[i - 1]! + this._heights[i - 1]!;
    }
    this._stale = this.keys.length + 1;
  }
}

// Upstream: apps/p4/plugins/transcript/list/heights.ts:6-29 (KeptHeights).
export const KEPT_CONVERSATIONS = 8;
export class KeptHeights {
  private readonly _conversations = new Map<string, Map<string, number>>();

  of(id: string): Map<string, number> {
    let heights = this._conversations.get(id);
    if (heights === undefined) heights = new Map();
    else this._conversations.delete(id);
    this._conversations.set(id, heights);
    if (this._conversations.size > KEPT_CONVERSATIONS) {
      const oldest = this._conversations.keys().next().value;
      if (oldest !== undefined) this._conversations.delete(oldest);
    }
    return heights;
  }

  has(id: string): boolean { return this._conversations.has(id); }
}

// Upstream: apps/p4/plugins/transcript/list/estimate.ts:39-73 (RowEstimator).
export interface EstimableRow {
  readonly kind: string;
  readonly chars: number;
  readonly images: readonly { readonly width: number | null; readonly height: number | null }[];
}

const _EST_BASE: Readonly<Record<string, number>> = {
  edge: 40, gap: 40, user: 48, answer: 56, streaming: 56, activity: 40,
  call: 44, thought: 32, entry: 48, marker: 32, failed: 56, queued: 48,
  compacting: 32, "run-failed": 56,
};

export class RowEstimator {
  private _width = 600;
  private readonly _learned = new Map<string, { measured: number; estimated: number }>();

  resize(width: number): void { if (width > 0) this._width = width; }

  estimate(row: EstimableRow): number {
    const learned = this._learned.get(row.kind);
    const scale = learned === undefined || learned.estimated === 0 ? 1 : learned.measured / learned.estimated;
    return Math.round(this._raw(row) * scale);
  }

  learn(row: EstimableRow, height: number): void {
    const learned = this._learned.get(row.kind) ?? { measured: 0, estimated: 0 };
    learned.measured += height;
    learned.estimated += this._raw(row);
    this._learned.set(row.kind, learned);
  }

  private _raw(row: EstimableRow): number {
    const perLine = Math.max(Math.floor(this._width / 7.5), 20);
    const lines = row.chars === 0 ? 0 : Math.ceil(row.chars / perLine);
    const images = row.images.reduce((sum, { width, height }) => {
      if (width === null || height === null || width === 0) return sum + 240;
      return sum + Math.min((height * Math.min(width, this._width)) / width, 480);
    }, 0);
    return (_EST_BASE[row.kind] ?? 40) + lines * 24 + images;
  }
}

// Upstream: apps/p4/plugins/transcript/shown.ts:7-63 (ShownTracker) + mark-read.ts:9-20 (markRead).
export class ShownTracker {
  private readonly _report: (answeredAt: number) => void;
  private readonly _rows = new Map<Element, number>();
  private readonly _onScreen = new Set<Element>();
  private _observer: IntersectionObserver | undefined;
  private _reported = 0;
  private readonly _check = (): void => {
    if (typeof document !== "undefined" && document.visibilityState !== "visible") return;
    let newest = this._reported;
    for (const el of this._onScreen) newest = Math.max(newest, this._rows.get(el) ?? 0);
    if (newest === this._reported) return;
    this._reported = newest;
    this._report(newest);
  };

  constructor(report: (answeredAt: number) => void) {
    this._report = report;
    if (typeof document !== "undefined") {
      document.addEventListener("visibilitychange", this._check);
    }
  }

  root(rootEl: Element | null): void {
    this._observer?.disconnect();
    this._observer = undefined;
    this._onScreen.clear();
    if (rootEl === null || typeof IntersectionObserver === "undefined") return;
    this._observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.isIntersecting) this._onScreen.add(entry.target);
          else this._onScreen.delete(entry.target);
        }
        this._check();
      },
      { root: rootEl }
    );
    for (const el of this._rows.keys()) this._observer.observe(el);
  }

  watch(el: Element, answeredAt: number): () => void {
    this._rows.set(el, answeredAt);
    this._observer?.observe(el);
    return () => {
      this._rows.delete(el);
      this._onScreen.delete(el);
      this._observer?.unobserve(el);
    };
  }

  close(): void {
    this._observer?.disconnect();
    if (typeof document !== "undefined") {
      document.removeEventListener("visibilitychange", this._check);
    }
  }
}

export async function markConversationRead(sessionId: string, answeredAt: number): Promise<void> {
  if (!sessionId || answeredAt <= 0) return;
  try {
    await apiFetch("/api/coding/read-at", {
      method: "POST",
      body: JSON.stringify({ conversationId: sessionId, answeredAt }),
    });
  } catch {}
}

// Upstream: apps/p4/plugins/transcript/senders.ts:13-88 (Senders, senderOf, sameAuthor).
export type InputAuthor =
  | { readonly kind: "person"; readonly id: string; readonly name?: string }
  | { readonly kind: "agent"; readonly session: string; readonly name?: string }
  | { readonly kind: "subagent"; readonly conversation: string; readonly name: string; readonly outcome: "answered" | "failed" };

export type ResolvedSender =
  | { readonly kind: "reader" }
  | { readonly kind: "person"; readonly name?: string }
  | { readonly kind: "agent"; readonly title?: string }
  | { readonly kind: "subagent"; readonly name: string; readonly intent: "answered" | "failed" };

export interface SendersTable {
  readonly reader: string | undefined;
  readonly nameOf: (person: string) => string | undefined;
}

export const SOMEONE_SENDER: ResolvedSender = { kind: "person", name: undefined };

export function senderOf(author: InputAuthor | undefined, senders: SendersTable): ResolvedSender {
  switch (author?.kind) {
    case undefined:
      return { kind: "agent", title: undefined };
    case "person":
      return senders.reader === undefined || author.id === senders.reader
        ? { kind: "reader" }
        : { kind: "person", name: senders.nameOf(author.id) ?? author.name };
    case "agent":
      return { kind: "agent", title: author.name };
    case "subagent":
      return { kind: "subagent", name: author.name, intent: author.outcome };
    default:
      return SOMEONE_SENDER;
  }
}

export function sameAuthor(one: InputAuthor | undefined, other: InputAuthor | undefined): boolean {
  switch (one?.kind) {
    case undefined:
      return other === undefined;
    case "person":
      return other?.kind === "person" && other.id === one.id;
    case "agent":
      return other?.kind === "agent" && other.session === one.session;
    case "subagent":
      return other?.kind === "subagent" && other.conversation === one.conversation;
  }
}

// Upstream: apps/p4/plugins/transcript/conversation-model.ts:44-201 (ConversationModel, ConversationModels).
export type TranscriptItem =
  | { readonly kind: "earlier" }
  | { readonly kind: "gap"; readonly minEntryId?: number; readonly maxEntryId?: number }
  | { readonly kind: "entry"; readonly entry: { readonly id: number | string; [k: string]: any } };

export type ConversationModelState = "waiting" | "missing" | "ready";
export type EarlierState = "more" | "loading" | "start";

export class ConversationTranscriptModel {
  private _items: readonly TranscriptItem[] = [];
  private _byId = new Map<string, TranscriptItem>();
  private _earlier: EarlierState = "start";
  private _state: ConversationModelState = "waiting";
  private readonly _listeners = new Set<() => void>();

  items(): readonly TranscriptItem[] { return this._items; }
  state(): ConversationModelState { return this._state; }
  earlier(): EarlierState { return this._earlier; }

  subscribe(listener: () => void): () => void {
    this._listeners.add(listener);
    return () => { this._listeners.delete(listener); };
  }

  merge(entries: readonly any[] | null, opts?: { hasEarlier?: boolean; gap?: { minEntryId?: number; maxEntryId?: number } }): void {
    if (entries === null) {
      if (this._state !== "missing") {
        this._state = "missing";
        this._notify();
      }
      return;
    }
    let changed = this._state !== "ready";
    for (const e of entries) {
      const key = String(e.id ?? e.entryId ?? "");
      if (!key) continue;
      if (!this._byId.has(key)) {
        this._byId.set(key, { kind: "entry", entry: e });
        changed = true;
      }
    }
    const nextEarlier: EarlierState = opts?.hasEarlier ? (this._earlier === "loading" ? "loading" : "more") : "start";
    if (nextEarlier !== this._earlier) changed = true;
    if (!changed) return;
    this._state = "ready";
    this._earlier = nextEarlier;
    const nextItems: TranscriptItem[] = [];
    if (opts?.hasEarlier) nextItems.push({ kind: "earlier" });
    if (opts?.gap) nextItems.push({ kind: "gap", ...opts.gap });
    for (const item of this._byId.values()) nextItems.push(item);
    this._items = nextItems;
    this._notify();
  }

  setEarlier(state: EarlierState): void {
    if (this._earlier === state) return;
    this._earlier = state;
    this._notify();
  }

  private _notify(): void {
    for (const fn of this._listeners) fn();
  }
}

// Upstream: apps/p4/plugins/transcript/rows/images.tsx:21-84 (ImageGrid) + picture-viewer.tsx (ERNDL-1671).
export interface TranscriptImageRef {
  readonly url?: string;
  readonly ref?: string;
  readonly mimeType: string;
  readonly filename?: string;
  readonly width?: number | null;
  readonly height?: number | null;
}

export function openPictureViewer(
  images: readonly TranscriptImageRef[],
  startIndex = 0,
  triggerEl?: HTMLElement | null
): () => void {
  const list = images.filter((im) => Boolean(im.url));
  if (list.length === 0) return () => {};
  let index = Math.max(0, Math.min(list.length - 1, startIndex));

  const backdrop = document.createElement("div");
  backdrop.className = "pg-picture-viewer-backdrop";
  const popup = document.createElement("div");
  popup.className = "pg-picture-viewer-popup";
  popup.setAttribute("role", "dialog");
  popup.setAttribute("aria-modal", "true");
  popup.dataset.transcriptViewer = "";

  const bar = document.createElement("div");
  bar.className = "pg-picture-viewer-bar";
  const countEl = document.createElement("span");
  const nav = document.createElement("div");
  nav.className = "pg-picture-viewer-nav";

  const prevBtn = document.createElement("button");
  prevBtn.type = "button";
  prevBtn.className = "pg-btn-secondary";
  prevBtn.setAttribute("aria-label", "Previous picture");
  prevBtn.textContent = "←";

  const nextBtn = document.createElement("button");
  nextBtn.type = "button";
  nextBtn.className = "pg-btn-secondary";
  nextBtn.setAttribute("aria-label", "Next picture");
  nextBtn.textContent = "→";

  const saveBtn = document.createElement("button");
  saveBtn.type = "button";
  saveBtn.className = "pg-btn-secondary";
  saveBtn.dataset.transcriptViewerSave = "";
  saveBtn.setAttribute("aria-label", "Download picture");
  saveBtn.textContent = "Download";

  const closeBtn = document.createElement("button");
  closeBtn.type = "button";
  closeBtn.className = "pg-btn-secondary";
  closeBtn.setAttribute("aria-label", "Close");
  closeBtn.textContent = "Close";

  nav.append(prevBtn, nextBtn, saveBtn, closeBtn);
  bar.append(countEl, nav);

  const img = document.createElement("img");
  img.className = "pg-picture-viewer-img";
  popup.append(bar, img);
  backdrop.append(popup);

  const sync = () => {
    const cur = list[index]!;
    img.src = cur.url || "";
    img.alt = "Image " + (index + 1) + " of " + list.length;
    popup.setAttribute("aria-label", img.alt);
    countEl.textContent = (index + 1) + " / " + list.length;
    prevBtn.disabled = index <= 0;
    nextBtn.disabled = index >= list.length - 1;
  };

  prevBtn.onclick = () => { if (index > 0) { index--; sync(); } };
  nextBtn.onclick = () => { if (index < list.length - 1) { index++; sync(); } };
  saveBtn.onclick = () => {
    const cur = list[index]!;
    if (!cur.url) return;
    const link = document.createElement("a");
    link.href = cur.url;
    let name = cur.filename || "";
    if (!name && cur.mimeType === "image/svg+xml") name = "image.svg";
    else if (cur.mimeType === "image/svg+xml" && !name.toLowerCase().endsWith(".svg")) name += ".svg";
    link.download = name;
    link.click();
  };

  let closed = false;
  const close = () => {
    if (closed) return;
    closed = true;
    window.removeEventListener("keydown", onKey);
    window.removeEventListener("popstate", close);
    backdrop.remove();
    try { triggerEl?.focus(); } catch {}
  };
  const onKey = (ev: KeyboardEvent) => {
    if (ev.key === "Escape") { ev.preventDefault(); close(); }
    else if (ev.key === "ArrowLeft" && index > 0) { index--; sync(); }
    else if (ev.key === "ArrowRight" && index < list.length - 1) { index++; sync(); }
  };
  closeBtn.onclick = close;
  backdrop.onclick = (ev: MouseEvent) => { if (ev.target === backdrop) close(); };
  window.addEventListener("keydown", onKey);
  window.addEventListener("popstate", close);
  sync();
  document.body.append(backdrop);
  closeBtn.focus();
  return close;
}

export function createTranscriptImageGrid(
  images: readonly TranscriptImageRef[],
  fetchBytes?: (ref: string, signal: AbortSignal) => Promise<Uint8Array>
): { el: HTMLElement | null; dispose: () => void } {
  if (!images || images.length === 0) return { el: null, dispose: () => {} };
  const CELLS = 4;
  const shown = images.slice(0, CELLS);
  const more = images.length - shown.length;
  const lone = images.length === 1;
  const grid = document.createElement("div");
  grid.className = "pg-transcript-images";
  grid.dataset.transcriptImages = "";
  if (lone) grid.dataset.lone = "true";

  const aborts: AbortController[] = [];
  const objectUrls: string[] = [];
  const resolved: TranscriptImageRef[] = images.map((im) => ({ ...im }));
  let closeViewer: (() => void) | null = null;

  shown.forEach((image, idx) => {
    const cell = document.createElement("div");
    cell.className = "pg-transcript-image-cell";
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "pg-transcript-image-btn";
    btn.setAttribute("aria-label", "Image " + (idx + 1) + " of " + images.length);
    const img = document.createElement("img");
    img.alt = "Image " + (idx + 1) + " of " + images.length;
    img.loading = "lazy";
    if (lone && image.width) img.width = image.width;
    if (lone && image.height) img.height = image.height;
    if (image.url) {
      img.src = image.url;
      img.dataset.transcriptImage = "loaded";
    } else if (image.ref && fetchBytes) {
      img.dataset.transcriptImage = "loading";
      const abort = new AbortController();
      aborts.push(abort);
      fetchBytes(image.ref, abort.signal).then((bytes) => {
        if (abort.signal.aborted) return;
        const url = URL.createObjectURL(new Blob([bytes as Uint8Array<ArrayBuffer>], { type: image.mimeType }));
        objectUrls.push(url);
        resolved[idx] = { ...resolved[idx]!, url };
        img.src = url;
        img.dataset.transcriptImage = "loaded";
      }).catch(() => {});
    }
    btn.onclick = () => {
      closeViewer?.();
      closeViewer = openPictureViewer(resolved, idx, btn);
    };
    btn.append(img);
    cell.append(btn);
    if (idx === shown.length - 1 && more > 0) {
      const ov = document.createElement("div");
      ov.className = "pg-transcript-image-overlay";
      ov.textContent = "+" + more;
      cell.append(ov);
    }
    grid.append(cell);
  });

  return {
    el: grid,
    dispose: () => {
      closeViewer?.();
      for (const a of aborts) a.abort();
      for (const u of objectUrls) URL.revokeObjectURL(u);
    },
  };
}

// Upstream: apps/p4/plugins/transcript/messages.ts:16-110 (Transcript English message catalog).
export const TRANSCRIPT_MESSAGES = {
  sessionView: "Conversation",
  denied: "You can't read this conversation.",
  missing: "This conversation isn't here.",
  loading: "Loading…",
  loadingConversation: "Loading the conversation",
  earlier: "Earlier messages",
  loadingEarlier: "Loading earlier messages…",
  start: "Start of conversation",
  gap: "Load more",
  jump: "Jump to latest",
  copyAnswer: "Copy answer",
  copied: "Copied",
  thought: "Thought",
  compacted: "Context compacted",
  handoff: "Context handed off",
  reset: "New context",
  compacting: "Compacting context…",
  stopped: "Stopped",
  answerFailed: "The answer failed",
  runFailed: "The run ended without an answer",
  used: (count: number) => (count === 1 ? "Used a tool" : "Used " + count + " tools"),
  failures: (count: number) => (count === 1 ? "1 failed" : count + " failed"),
  joined: (parts: readonly string[]) => parts.join(", "),
  running: (tool: string) => "Running " + tool,
  statusRunning: "Running",
  statusParked: "Waiting",
  statusError: "Failed",
  statusInterrupted: "Interrupted",
  statusCancelled: "Cancelled",
  arguments: "Arguments",
  ranScript: "Ran a script",
  runningScript: "Running a script",
  ranScripts: (count: number) => (count === 1 ? "Ran a script" : "Ran " + count + " scripts"),
  scriptCalls: (count: number, failed: number) =>
    (count === 1 ? "1 call" : count + " calls") + (failed === 0 ? "" : ", " + failed + " failed"),
  script: "Script",
  output: "Output",
  message: "Message",
  placeholder: "Message PiG…",
  send: "Send",
  stop: "Stop",
  close: "Close",
  draftNotSaved: "This draft can't be saved on this device: the browser's storage is full or turned off.",
  suggestions: "Suggestions",
  peopleAndAgents: "People and agents",
  nobodyFound: "Nobody found",
  person: "person",
  agent: "agent",
  mentionedPerson: (name: string) => name + " · person",
  mentionedAgent: (name: string) => name + " · agent",
  pasted: "Pasted",
  pastedText: "pasted text",
  lines: (count: number) => count + " lines",
  quoted: "Quoted response:",
  quotedShort: "Quote:",
  quotedResponse: "quoted response",
  chipSelected: (name: string, description: string, key: string) =>
    name + ", " + description + ", selected. Press " + key + " to remove it",
  chipRemoved: (name: string) => "Removed " + name,
  quote: "Quote",
  model: "Model",
  defaultModel: "Default model",
  chooseModel: "Choose a model",
  searchModels: "Search models",
  noModels: "No models found.",
  thinkingLevel: "Thinking level",
  thinkingPlaceholder: "Thinking",
  pickedModel: (name: string, provider: string) => "Model: " + name + " (" + provider + ")",
  pickedLevel: (level: string) => "Thinking level: " + level,
  modelRefused: (name: string, reason: string) => name + " wasn't chosen: " + reason,
  levelRefused: (level: string, reason: string) => "Thinking level " + level + " wasn't set: " + reason,
  you: "You",
  messageRole: "message",
  someone: "Someone",
  anAgent: "Agent",
  subagentFailed: (name: string) => name + " · failed",
  showMore: "Show more",
  showLess: "Show less",
  imageOf: (index: number, count: number) => "Image " + index + " of " + count,
  morePictures: (count: number) => "+" + count,
  queuedSteer: "Queued (steer)",
  queuedFollowUp: "Queued (follow-up)",
} as const;

// ─────────────────────────────────────────────────────────────────────────────
// ERNDL-1677: Auth / Provider Error Rewriting & Searchable ModelPicker
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts, providers/{search,model-list,model-picker}.ts
// ─────────────────────────────────────────────────────────────────────────────

export interface AuthErrorNotice {
  readonly category: "invalid_api_key" | "unauthorized" | "rate_limited" | "network_timeout" | "expired_token" | "refused" | "unknown";
  readonly message: string;
  readonly action: string;
  readonly detail: string;
  readonly retry: "same" | "choose" | "reauth";
  readonly status?: number;
}

export function scrubPublicAuthError(rawErr: string): string {
  let s = String(rawErr || "").trim();
  if (!s) return "";
  const nl = s.search(/[\r\n]/);
  if (nl >= 0) s = s.slice(0, nl).trim();
  if (/^Port\s+\d+\s+is in use\b/i.test(s)) return "OAuth callback port in use";
  const oauthM = /\b(?:device flow failed|oauth[^:]*failed|authorization failed)\s*:\s*([a-z_]+)/i.exec(s);
  if (oauthM) return "OAuth error: " + oauthM[1]!.toLowerCase();
  const statusM = /(?:^|\bstatus[= ]|\bHTTP\s+|\(HTTP\s+|\(status\s+|\()([1-5]\d\d)\b/i.exec(s);
  if (statusM) return "HTTP " + statusM[1];
  const rawBodyIdx = s.search(/[{[<]/);
  if (rawBodyIdx >= 0) {
    const prefix = s.slice(0, rawBodyIdx).trim().replace(/[:\s-]+$/, "");
    if (!prefix) return "";
    s = prefix;
  }
  return s.length > 120 ? (s.slice(0, 120).trim() + "…") : s;
}

export function rewriteProviderAuthError(provider: string, rawErr: string): AuthErrorNotice {
  const prov = String(provider || "").trim() || "the provider";
  const raw = String(rawErr || "").trim();
  const lower = raw.toLowerCase();
  const statusM = /(?:^|\bstatus[= ]|\bHTTP\s+|\(HTTP\s+|\(status\s+|\()([1-5]\d\d)\b/i.exec(raw);
  const status = statusM ? Number(statusM[1]) : undefined;
  const detail = scrubPublicAuthError(raw);

  if (lower.includes("state mismatch") || lower.includes("oauth state")) {
    return {
      category: "expired_token",
      message: "That sign-in code or address for " + prov + " is from an earlier attempt.",
      action: "Try signing in again and paste the new code or redirect address.",
      detail,
      retry: "same",
      status,
    };
  }
  if (lower.includes("clock drift") || lower.includes("slow_down")) {
    return {
      category: "expired_token",
      message: "The code ran out before " + prov + " confirmed your sign-in (clock drift).",
      action: "Check this device's system clock, then try signing in again.",
      detail,
      retry: "same",
      status,
    };
  }
  if (
    lower.includes("expired_token") ||
    lower.includes("token expired") ||
    lower.includes("token has expired") ||
    lower.includes("session expired") ||
    lower.includes("authorization expired") ||
    lower.includes("code expired") ||
    lower.includes("refresh token") ||
    lower.includes("re-authenticate")
  ) {
    return {
      category: "expired_token",
      message: "Your " + prov + " sign-in or token expired.",
      action: "Sign in again to refresh credentials.",
      detail,
      retry: "reauth",
      status,
    };
  }
  if (
    lower.includes("invalid_api_key") ||
    lower.includes("invalid api key") ||
    lower.includes("incorrect api key") ||
    lower.includes("invalid x-api-key") ||
    lower.includes("api key not valid") ||
    lower.includes("api_key_invalid") ||
    lower.includes("did not issue an api key")
  ) {
    return {
      category: "invalid_api_key",
      message: prov + " rejected the API key.",
      action: "Check the key in Secrets & Providers or sign in again.",
      detail,
      retry: "choose",
      status,
    };
  }
  if (
    status === 429 ||
    lower.includes("rate_limit") ||
    lower.includes("rate limit") ||
    lower.includes("too many requests") ||
    lower.includes("insufficient_quota") ||
    lower.includes("quota exceeded")
  ) {
    return {
      category: "rate_limited",
      message: prov + " rate limit reached (HTTP 429).",
      action: "Wait a moment or switch to another model or provider, then try again.",
      detail,
      retry: "same",
      status: 429,
    };
  }
  if (
    status === 401 ||
    status === 403 ||
    lower.includes("unauthorized") ||
    lower.includes("forbidden") ||
    lower.includes("authentication_error") ||
    lower.includes("permission_error") ||
    lower.includes("access_denied") ||
    lower.includes("was denied") ||
    lower.includes("refused to sign")
  ) {
    const code = status === 401 || status === 403 ? status : 401;
    return {
      category: "unauthorized",
      message: prov + " refused authorization (HTTP " + code + ").",
      action: "Verify your credentials or account permissions and sign in again.",
      detail,
      retry: "reauth",
      status: code,
    };
  }
  if (
    status === 408 ||
    status === 502 ||
    status === 503 ||
    status === 504 ||
    lower.includes("timed out") ||
    lower.includes("timeout") ||
    lower.includes("deadline exceeded") ||
    lower.includes("fetch failed") ||
    lower.includes("econnrefused") ||
    lower.includes("enotfound") ||
    lower.includes("connection refused") ||
    lower.includes("network") ||
    lower.includes("unreachable") ||
    lower.includes("dial tcp")
  ) {
    return {
      category: "network_timeout",
      message: "Could not reach " + prov + " (network or timeout).",
      action: "Check your network connection and try again.",
      detail,
      retry: "choose",
      status,
    };
  }
  if (/^Port\s+\d+\s+is in use\b/i.test(raw)) {
    return {
      category: "refused",
      message: "Another sign-in to " + prov + " is already waiting for a browser callback.",
      action: "Finish or cancel the other sign-in, then try again.",
      detail,
      retry: "same",
      status,
    };
  }
  return {
    category: "unknown",
    message: status ? (prov + " returned HTTP " + status + ".") : ("Signing in to " + prov + " failed."),
    action: "Try signing in again or check Secrets & Providers.",
    detail,
    retry: "choose",
    status,
  };
}

const RECENT_PROVIDERS_KEY = "p4.providers.recent-providers";

export function foldModelSearchWords(text: string): string[] {
  const s = String(text || "");
  try {
    return s.normalize("NFKD").replace(/\p{M}/gu, "").toLowerCase().match(/[\p{L}\p{N}]+/gu) || [];
  } catch {
    return s.toLowerCase().match(/[a-z0-9]+/g) || [];
  }
}

export function recentProviderTimestamps(): Record<string, number> {
  const out: Record<string, number> = {};
  try {
    const raw = localStorage.getItem(RECENT_PROVIDERS_KEY);
    if (!raw) return out;
    const parsed = JSON.parse(raw);
    if (parsed && typeof parsed === "object") {
      for (const [k, v] of Object.entries(parsed)) {
        if (typeof v === "number" && Number.isFinite(v)) out[k] = v;
      }
    }
  } catch {}
  return out;
}

export function recordRecentProvider(provider: string): void {
  const p = String(provider || "").trim();
  if (!p) return;
  try {
    const cur = recentProviderTimestamps();
    cur[p] = Date.now();
    localStorage.setItem(RECENT_PROVIDERS_KEY, JSON.stringify(cur));
  } catch {}
}

export interface RankedModelGroup {
  readonly provider: string;
  readonly models: ModelInfo[];
}

function groupModels(models: readonly ModelInfo[], currentModelId?: string, recentMap?: Record<string, number>): RankedModelGroup[] {
  const byProvider = new Map<string, ModelInfo[]>();
  let currentProvider = "";
  for (const m of models || []) {
    if (!m || !m.id) continue;
    const prov = String(m.provider || (m.id.includes("/") ? m.id.split("/")[0] : "") || "Other").trim() || "Other";
    if (currentModelId && m.id === currentModelId) currentProvider = prov;
    const arr = byProvider.get(prov);
    if (arr) arr.push(m);
    else byProvider.set(prov, [m]);
  }
  const mru = recentMap || recentProviderTimestamps();
  const providerScore = (prov: string): number => {
    if (currentProvider && prov === currentProvider) return Number.POSITIVE_INFINITY;
    return typeof mru[prov] === "number" ? mru[prov] : Number.NEGATIVE_INFINITY;
  };
  const orderedProviders = Array.from(byProvider.keys()).sort((a, b) => {
    const sa = providerScore(a);
    const sb = providerScore(b);
    if (sa !== sb) return sb > sa ? 1 : -1;
    return 0;
  });
  return orderedProviders.map((provider) => ({
    provider,
    models: (byProvider.get(provider) || []).slice().sort((a, b) => {
      const an = a.name || a.model || a.id;
      const bn = b.name || b.model || b.id;
      return an.localeCompare(bn) || a.id.localeCompare(b.id);
    }),
  }));

}

// apps/p4/plugins/providers/model-list.ts: prepare the offered rows once per
// picker list, not on each keystroke. Fleet IDs include the account prefix;
// it must not provide the first half of a fuzzy match on the model ID.
type SearchGroup = {
  accountText: string;
  providerText: string;
  models: { info: ModelInfo; nameText: string; idText: string }[];
};

function prepareModelSearch(groups: RankedModelGroup[]): SearchGroup[] {
  return groups.map(({ provider, models }) => ({
    accountText: folded(provider),
    providerText: folded(models[0].providerName || provider),
    models: models.map((info) => {
      const id = info.id.startsWith(provider + "/") ? info.id.slice(provider.length + 1) : info.id;
      const idText = folded(id);
      const name = info.name || info.model;
      return { info, idText, nameText: name && name !== id ? folded(name) : idText };
    }),
  }));
}

function folded(text: string): string {
  return foldModelSearchWords(text).join(" ");
}

/**
 * The picker's ranked results, or undefined for the grouped list. Each term must match in one field: a match
 * starting in a provider and finishing in a model could find "opus" in "OpenRouter" and "Claude Sonnet".
 * Spaces and slashes separate terms, not dots: the two digits in "5.5" cannot both match the 5 in "4.5".
 */
function rankedModels(groups: readonly SearchGroup[], query: string): ModelInfo[] | undefined {
  const words = query
    .split(/[\s/]+/)
    .map(folded)
    .filter(Boolean);
  if (words.length === 0) return undefined;
  const phrase = words.join(" ");
  const terms = words.map(searchTerm);
  const found: { model: ModelInfo; rank: number; score: number }[] = [];
  for (const group of groups) {
    const provider = terms.map(({ word }) => {
      const account = scoreOf(word, group.accountText);
      return group.accountText === group.providerText
        ? account
        : Math.min(account, scoreOf(word, group.providerText));
    });
    // A named provider competes with a proxy whose displayed model name starts with that provider.
    const named = words.includes(group.accountText) || words.includes(group.providerText);
    for (const model of group.models) {
      let score = 0;
      for (let i = 0; i < terms.length; i++) {
        const { word, swapped } = terms[i]!;
        let best = Math.min(provider[i]!, scoreOf(word, model.nameText), scoreOf(word, model.idText));
        if (best === Infinity && swapped !== undefined)
          best = 5 + Math.min(scoreOf(swapped, model.nameText), scoreOf(swapped, model.idText));
        score += best;
        if (score === Infinity) break;
      }
      if (score === Infinity) continue;
      const rank = model.nameText.startsWith(phrase) || named ? 0 : 1;
      found.push({ model: model.info, rank, score });
    }
  }
  // The stable sort keeps provider order, then model name, for ties.
  found.sort((a, b) => a.rank - b.rank || a.score - b.score);
  return found.map(({ model }) => model);
}

type SearchWord = { readonly text: string; readonly stem?: string };

/** The version may come first in the model id: "codex52" for "gpt-5.2-codex", or the reverse. */
function searchTerm(text: string): { word: SearchWord; swapped?: SearchWord } {
  const forward = /^([a-z]+)([0-9]+)$/.exec(text);
  const parts = forward ?? /^([0-9]+)([a-z]+)$/.exec(text);
  if (!parts) return { word: { text } };
  const swapped = parts[2]! + parts[1]!;
  return forward
    ? { word: { text, stem: parts[1]! }, swapped: { text: swapped } }
    : { word: { text }, swapped: { text: swapped, stem: parts[2]! } };
}

/**
 * Adapted from packages/tui/src/fuzzy.ts (lower is better). Start at a literal match when possible: a namespace
 * early in an id can draw letters away from the actual model name. Prefer a word start to an embedded match.
 */
function scoreOf({ text: word, stem }: SearchWord, text: string): number {
  if (word.length > text.length) return Infinity;
  const literal = text.indexOf(word);
  if (literal === -1) {
    // For "opus46", try the whole "opus" as well as a greedy match starting at "op" in "Anthropic".
    const greedy = scoreFrom(word, text, 0);
    if (stem === undefined || greedy === Infinity) return greedy;
    const start = text.indexOf(stem);
    return start > 0 ? Math.min(greedy, scoreFrom(word, text, start)) : greedy;
  }
  let from = literal;
  if (literal > 0 && text[literal - 1] !== " ") {
    const boundary = text.indexOf(" " + word, literal);
    if (boundary !== -1) from = boundary + 1;
  }
  // A literal like "3b" should outrank the same characters scattered over "5.3:batch".
  return scoreFrom(word, text, from, text === word ? -100 : -20);
}

function scoreFrom(word: string, text: string, from: number, score = 0): number {
  let previous = -1;
  let consecutive = 0;
  for (const char of word) {
    const at = text.indexOf(char, from);
    if (at === -1) return Infinity;
    if (at === previous + 1) {
      consecutive++;
      score -= consecutive * 5;
    } else {
      consecutive = 0;
      if (previous >= 0) score += (at - previous - 1) * 2;
    }
    if (at === 0 || text[at - 1] === " ") score -= 10;
    score += at * 0.1;
    from = at + char.length;
    previous = from - 1;
  }
  return score;
}

// Settings retains its word-prefix search.
export function filterAndRankModels(
  models: readonly ModelInfo[],
  query: string,
  currentModelId?: string,
  recentMap?: Record<string, number>
): { grouped: RankedModelGroup[]; ranked: ModelInfo[] } {
  const grouped = groupModels(models, currentModelId, recentMap);
  const typed = foldModelSearchWords(query);
  if (typed.length === 0) {
    return { grouped, ranked: grouped.flatMap((g) => g.models) };
  }
  const startsOne = (w: string, words: readonly string[]) => words.some((each) => each.startsWith(w));
  const lastTyped = typed.length - 1;
  const ranks: [ModelInfo[], ModelInfo[], ModelInfo[], ModelInfo[]] = [[], [], [], []];
  for (const g of grouped) {
    const pWords = foldModelSearchWords(g.provider);
    for (const m of g.models) {
      const nameWords = foldModelSearchWords(m.model || m.id);
      const idWords = foldModelSearchWords(m.id);
      const ok = typed.every((w) => startsOne(w, pWords) || startsOne(w, nameWords) || startsOne(w, idWords));
      if (!ok) continue;
      const nameStarts = typed.every((w, at) => (at === lastTyped ? Boolean(nameWords[at]?.startsWith(w)) : nameWords[at] === w));
      const rank = nameStarts
        ? 0
        : typed.every((w) => startsOne(w, nameWords))
          ? 1
          : typed.some((w) => startsOne(w, pWords))
            ? 2
            : 3;
      ranks[rank].push(m);
    }
  }
  return { grouped, ranked: ranks.flat() };
}

export interface SearchableModelPickerSyncOptions {
  readonly readOnly?: boolean;
  readonly loading?: boolean;
  readonly offline?: boolean;
  readonly loadingTimeoutMs?: number;
}

export interface SearchableModelPickerHandle {
  el: HTMLElement;
  open(): void;
  sync(models: readonly ModelInfo[] | undefined, activeModel: string, opts?: SearchableModelPickerSyncOptions): void;
  close(): void;
  dispose(): void;
}

export function isReasoningModel(models: readonly ModelInfo[] | undefined, modelId: string): boolean {
  if (!modelId || !Array.isArray(models)) return false;
  const matched = models.find((m) => m.id === modelId || m.model === modelId);
  if (!matched) return true; // unoffered / unknown model keeps thinking selector visible
  return matched.thinking !== false;
}

export function shouldShowThinkingLevel(models: readonly ModelInfo[] | undefined, modelId: string): boolean {
  if (!modelId) return false;
  return isReasoningModel(models, modelId);
}

export function createSearchableModelPicker(opts: {
  onSelect: (modelId: string, provider: string) => void;
  onReturnFocus?: () => void;
  readOnly?: boolean;
  noProvidersLabel?: string;
  fuzzy?: boolean;
}): SearchableModelPickerHandle {
  const root = document.createElement("div");
  root.className = "pg-model-picker";
  root.dataset.modelPicker = "";

  const trigger = document.createElement("button");
  trigger.type = "button";
  trigger.className = "pg-model-picker-trigger";
  trigger.title = "Select model";
  trigger.setAttribute("aria-label", "Select model");
  trigger.setAttribute("aria-haspopup", "listbox");
  trigger.setAttribute("aria-expanded", "false");
  trigger.dataset.modelPickerTrigger = "";

  const live = document.createElement("span");
  live.className = "pg-sr-only";
  live.setAttribute("aria-live", "polite");

  const DEFAULT_LOADING_TIMEOUT_MS = 8000;
  let curModels: readonly ModelInfo[] | undefined = [];
  let prepared: { grouped: RankedModelGroup[]; search: SearchGroup[] } | undefined;
  let curActive = "";
  let curReadOnly = Boolean(opts.readOnly);
  let curOffline = false;
  let curTimedOut = false;
  let loadingTimer: ReturnType<typeof setTimeout> | null = null;
  let popover: HTMLElement | null = null;
  let searchInput: HTMLInputElement | null = null;
  let listEl: HTMLElement | null = null;
  let flatItems: Array<{ id: string; provider: string; el: HTMLButtonElement }> = [];
  let highlightIdx = 0;

  const clearLoadingTimer = () => {
    if (loadingTimer !== null) {
      clearTimeout(loadingTimer);
      loadingTimer = null;
    }
  };

  const updateTrigger = () => {
    if (curModels === undefined) {
      trigger.textContent = "Loading models…";
      trigger.disabled = true;
      trigger.dataset.modelPickerState = "loading";
      delete trigger.dataset.unavailable;
      return;
    }
    const matched = curActive ? curModels.find((m) => m.id === curActive || m.model === curActive) : undefined;
    if (curModels.length === 0 && !curActive) {
      trigger.textContent = curOffline
        ? "Offline"
        : curTimedOut
          ? (opts.noProvidersLabel || "No models (sign in)")
          : (opts.noProvidersLabel || "No models here");
      trigger.disabled = curReadOnly;
      trigger.dataset.modelPickerState = curOffline ? "offline" : "none";
      delete trigger.dataset.unavailable;
      return;
    }
    if (curReadOnly) {
      trigger.disabled = true;
      trigger.dataset.modelPickerState = "read";
      if (!curActive) {
        trigger.textContent = "No model";
        delete trigger.dataset.unavailable;
      } else if (matched) {
        trigger.textContent = matched.model || matched.id;
        delete trigger.dataset.unavailable;
      } else {
        trigger.textContent = "⚠ " + curActive + " (Not available here)";
        trigger.dataset.unavailable = "true";
      }
      return;
    }
    trigger.disabled = false;
    trigger.dataset.modelPickerState = "pick";
    if (!curActive) {
      trigger.textContent = "Default ▾";
      delete trigger.dataset.unavailable;
    } else if (matched) {
      trigger.textContent = (matched.model || matched.id) + " ▾";
      delete trigger.dataset.unavailable;
    } else if (curModels.length > 0) {
      trigger.textContent = "⚠ " + curActive + " (Not available here) ▾";
      trigger.dataset.unavailable = "true";
    } else {
      trigger.textContent = curActive + " ▾";
      delete trigger.dataset.unavailable;
    }
  };

  const close = (returnFocus = false) => {
    if (!popover) return;
    popover.remove();
    popover = null;
    prepared = undefined;
    searchInput = null;
    listEl = null;
    flatItems = [];
    trigger.setAttribute("aria-expanded", "false");
    document.removeEventListener("mousedown", onDocMouseDown, true);
    if (returnFocus) {
      if (opts.onReturnFocus) opts.onReturnFocus();
      else trigger.focus();
    }
  };

  const onDocMouseDown = (ev: MouseEvent) => {
    if (!root.contains(ev.target as Node)) close(false);
  };

  const updateHighlight = () => {
    flatItems.forEach((item, idx) => {
      if (idx === highlightIdx) item.el.dataset.highlighted = "true";
      else delete item.el.dataset.highlighted;
    });
    const cur = flatItems[highlightIdx];
    if (cur) {
      try { cur.el.scrollIntoView({ block: "nearest" }); } catch {}
    }
  };

  const renderOptions = (query: string) => {
    if (!listEl) return;
    listEl.replaceChildren();
    flatItems = [];
    let grouped: RankedModelGroup[];
    let ranked: ModelInfo[] | undefined;
    if (opts.fuzzy) {
      if (!prepared) {
        const groups = groupModels(curModels || [], curActive);
        prepared = { grouped: groups, search: prepareModelSearch(groups) };
      }
      grouped = prepared.grouped;
      ranked = rankedModels(prepared.search, query);
    } else {
      const result = filterAndRankModels(curModels || [], query, curActive);
      grouped = result.grouped;
      if (query.trim()) ranked = result.ranked;
    }

    const addOption = (id: string, label: string, provider: string, badge?: string) => {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "pg-model-picker-option";
      btn.setAttribute("role", "option");
      btn.dataset.modelOption = id;
      const isSelected = id === curActive;
      btn.setAttribute("aria-selected", isSelected ? "true" : "false");
      const left = document.createElement("span");
      left.textContent = (isSelected ? "✓ " : "") + label;
      const right = document.createElement("span");
      right.textContent = badge || "";
      btn.append(left, right);
      const myIdx = flatItems.length;
      btn.onmouseenter = () => {
        highlightIdx = myIdx;
        updateHighlight();
      };
      btn.onclick = () => {
        if (provider) recordRecentProvider(provider);
        curActive = id;
        updateTrigger();
        live.textContent = id ? TRANSCRIPT_MESSAGES.pickedModel(label, provider || "default") : "Model: Default";
        opts.onSelect(id, provider);
        close(true);
      };
      flatItems.push({ id, provider, el: btn });
      listEl!.append(btn);
    };

    if (!ranked) {
      addOption("", "Default", "");
      for (const grp of grouped) {
        const head = document.createElement("div");
        head.className = "pg-model-picker-group";
        head.textContent = grp.provider;
        listEl.append(head);
        for (const m of grp.models) {
          addOption(m.id, m.name || m.model || m.id, grp.provider, m.context || "");
        }
      }
    } else if (ranked.length === 0) {
      const empty = document.createElement("div");
      empty.className = "pg-model-picker-empty";
      empty.dataset.modelPickerEmpty = "";
      empty.textContent = "No model matches.";
      listEl.append(empty);
    } else {
      for (const m of ranked) {
        const prov = String(m.provider || (m.id.includes("/") ? m.id.split("/")[0] : "") || "");
        addOption(m.id, m.name || m.model || m.id, prov, prov || m.context || "");
      }
    }
    highlightIdx = 0;
    updateHighlight();
  };

  const open = () => {
    if (curReadOnly || curModels === undefined) return;
    if (popover) {
      close(true);
      return;
    }
    popover = document.createElement("div");
    popover.className = "pg-model-picker-popover";
    popover.dataset.modelPickerPopover = "";

    searchInput = document.createElement("input");
    searchInput.type = "search";
    searchInput.className = "pg-model-picker-search";
    searchInput.placeholder = "Search models…";
    searchInput.setAttribute("aria-label", "Search models");
    searchInput.dataset.modelPickerSearch = "";

    listEl = document.createElement("div");
    listEl.className = "pg-model-picker-list";
    listEl.setAttribute("role", "listbox");

    searchInput.oninput = () => renderOptions(searchInput?.value || "");
    searchInput.onkeydown = (ev: KeyboardEvent) => {
      if (ev.key === "Escape") {
        ev.preventDefault();
        close(true);
      } else if (ev.key === "ArrowDown" && flatItems.length > 0) {
        ev.preventDefault();
        highlightIdx = (highlightIdx + 1) % flatItems.length;
        updateHighlight();
      } else if (ev.key === "ArrowUp" && flatItems.length > 0) {
        ev.preventDefault();
        highlightIdx = (highlightIdx - 1 + flatItems.length) % flatItems.length;
        updateHighlight();
      } else if (ev.key === "Enter" && flatItems.length > 0) {
        ev.preventDefault();
        flatItems[highlightIdx]?.el.click();
      }
    };

    popover.append(searchInput, listEl);
    root.append(popover);
    trigger.setAttribute("aria-expanded", "true");
    document.addEventListener("mousedown", onDocMouseDown, true);
    renderOptions("");
    searchInput.focus();
  };

  trigger.onclick = open;
  root.append(trigger, live);
  updateTrigger();

  return {
    el: root,
    open: () => popover ? searchInput?.focus() : open(),
    sync(models: readonly ModelInfo[] | undefined, activeModel: string, syncOpts?: SearchableModelPickerSyncOptions) {
      clearLoadingTimer();
      const isLoading = Boolean(syncOpts?.loading);
      const next = isLoading ? undefined : models;
      if (curModels !== next || curActive !== activeModel) prepared = undefined;
      curModels = next;
      curOffline = Boolean(syncOpts?.offline);
      curTimedOut = false;
      if (syncOpts && typeof syncOpts.readOnly === "boolean") {
        curReadOnly = syncOpts.readOnly;
      }
      curActive = String(activeModel || "");
      if (isLoading) {
        const timeoutMs = typeof syncOpts?.loadingTimeoutMs === "number" && syncOpts.loadingTimeoutMs > 0
          ? syncOpts.loadingTimeoutMs
          : DEFAULT_LOADING_TIMEOUT_MS;
        loadingTimer = setTimeout(() => {
          loadingTimer = null;
          if (curModels !== undefined) return;
          curModels = [];
          curTimedOut = true;
          updateTrigger();
        }, timeoutMs);
      }
      updateTrigger();
      if (curReadOnly || !curModels) close(false);
      else if (popover && searchInput) renderOptions(searchInput.value);
    },
    close: () => close(false),
    dispose: () => {
      clearLoadingTimer();
      close(false);
      root.remove();
    },
  };
}

// ─────────────────────────────────────────────────────────────────────────────
// Composer @ Mentions backed by /api/workspace/prompt-sources + workspaceFiles
// Upstream: apps/p4/plugins/{mentions,prompt,files}/
// ─────────────────────────────────────────────────────────────────────────────

export function buildComposerMentionSuggestions(
  query: string,
  opts: {
    workspaceFiles?: readonly string[];
    promptSources?: PromptSourcesData;
    skills?: readonly SkillCatalogItem[];
    start?: number;
    end?: number;
  }
): ComposerSuggestionItem[] {
  const q = String(query || "").trim().toLowerCase();
  const start = typeof opts.start === "number" ? opts.start : 0;
  const end = typeof opts.end === "number" ? opts.end : 0;
  const items: ComposerSuggestionItem[] = [];
  const seen = new Set<string>();
  const push = (item: ComposerSuggestionItem, matchKeys: string[]) => {
    const dedupe = item.kind + ":" + item.label;
    if (seen.has(dedupe)) return;
    if (q && !matchKeys.some((k) => k.toLowerCase().includes(q))) return;
    seen.add(dedupe);
    items.push(item);
  };

  if ("pi".startsWith(q) || !q) {
    push({
      kind: "mention",
      label: "@pi",
      detail: "agent",
      insertText: "@pi ",
      replaceStart: start,
      replaceEnd: end,
    }, ["pi", "agent"]);
  }

  const ps = opts.promptSources;
  if (ps && Array.isArray(ps.skills)) {
    for (const s of ps.skills) {
      if (!s || !s.name) continue;
      push({
        kind: "skill",
        label: "@" + s.name,
        detail: "skill · " + (s.description || s.path),
        insertText: "@" + s.path + " ",
        replaceStart: start,
        replaceEnd: end,
      }, [s.name, s.path, s.description || ""]);
    }
  } else if (Array.isArray(opts.skills)) {
    for (const s of opts.skills) {
      if (!s || !s.name) continue;
      push({
        kind: "skill",
        label: "@" + s.name,
        detail: "skill · " + (s.description || s.path),
        insertText: "@" + s.path + " ",
        replaceStart: start,
        replaceEnd: end,
      }, [s.name, s.path, s.description || ""]);
    }
  }

  if (ps && Array.isArray(ps.templates)) {
    for (const tpl of ps.templates) {
      if (!tpl || !tpl.name) continue;
      push({
        kind: "template",
        label: "@" + tpl.name,
        detail: "prompt · " + (tpl.description || tpl.path),
        insertText: "/" + tpl.name + " ",
        replaceStart: start,
        replaceEnd: end,
      }, [tpl.name, tpl.path, tpl.description || ""]);
    }
  }

  if (ps && Array.isArray(ps.agentsFiles)) {
    for (const af of ps.agentsFiles) {
      if (!af || !af.path) continue;
      push({
        kind: "agents-file",
        label: "@" + af.path,
        detail: "instructions",
        insertText: "@" + af.path + " ",
        replaceStart: start,
        replaceEnd: end,
      }, [af.name, af.path]);
    }
  }

  if (Array.isArray(opts.workspaceFiles)) {
    for (const f of opts.workspaceFiles) {
      if (!f) continue;
      push({
        kind: "file",
        label: "@" + f,
        detail: "file",
        insertText: "@" + f + " ",
        replaceStart: start,
        replaceEnd: end,
      }, [f]);
      if (items.length >= 15) break;
    }
  }

  return items.slice(0, 15);
}

export type SessionMarkState = "active" | "idle" | "error";

export interface SessionMarkInput {
  working?: boolean;
  unread?: boolean;
  failed?: boolean;
  active?: boolean;
  streaming?: boolean;
  status?: string;
  error?: string;
}

export interface SessionMarkStatus {
  state: SessionMarkState;
  working: boolean;
  reason?: string;
}

export function markOfSession(info?: SessionMarkInput | null): SessionMarkStatus {
  if (!info) return { state: "idle", working: false };
  const rawStatus = typeof info.status === "string" ? info.status.trim().toLowerCase() : "";
  const errMsg = typeof info.error === "string" ? info.error.trim() : "";
  if (info.failed || rawStatus === "failed" || rawStatus === "error" || errMsg !== "") {
    return { state: "error", working: false, reason: errMsg || "Last run failed" };
  }
  if (info.working || info.streaming || rawStatus === "working" || rawStatus === "running") {
    return { state: "active", working: true, reason: "Running" };
  }
  if (info.unread || info.active || rawStatus === "unread" || rawStatus === "active") {
    return { state: "active", working: false, reason: info.unread ? "Unread reply" : "Active" };
  }
  return { state: "idle", working: false };
}

export function createSessionMark(info?: SessionMarkInput | null): {
  el: HTMLElement;
  update: (next?: SessionMarkInput | null) => void;
} {
  const el = document.createElement("span");
  el.className = "pg-session-mark";
  el.setAttribute("role", "img");

  const update = (next?: SessionMarkInput | null) => {
    const m = markOfSession(next);
    el.dataset.sessionMark = m.state;
    el.dataset.working = m.working ? "true" : "false";
    const label = m.state === "error"
      ? ("Error: " + (m.reason || "Last run failed"))
      : m.state === "active"
        ? (m.working ? "Running session" : (m.reason || "Active session"))
        : "Idle session";
    el.setAttribute("aria-label", label);
    el.title = label;
    el.replaceChildren();
    if (m.working) {
      const working = document.createElement("span");
      working.className = "pg-session-mark-working";
      for (let i = 0; i < 3; i++) {
        const pulse = document.createElement("span");
        pulse.className = "pg-session-mark-pulse";
        working.append(pulse);
      }
      el.append(working);
    } else {
      const dot = document.createElement("span");
      dot.className = "pg-session-mark-dot";
      el.append(dot);
    }
  };

  update(info);
  return { el, update };
}

// ─────────────────────────────────────────────────────────────────────────────
// ERNDL-1732 answerCache + Navigation API TooOld + Translations (en/de) + Files Preview/Download
// ─────────────────────────────────────────────────────────────────────────────

// Upstream: apps/p4/src/api/v1/web/answer-cache.ts:14-25.
export function answerCache<S extends object, I extends readonly unknown[], T>(
  build: (source: S, ...inputs: I) => T
): (source: S, ...inputs: I) => T {
  const kept = new WeakMap<S, { readonly inputs: I; readonly answer: T }>();
  return (source, ...inputs) => {
    const last = kept.get(source);
    if (
      last &&
      last.inputs.length === inputs.length &&
      last.inputs.every((input, at) => Object.is(input, inputs[at]))
    ) {
      return last.answer;
    }
    const answer = build(source, ...inputs);
    kept.set(source, { inputs, answer });
    return answer;
  };
}

// Upstream: apps/p4/src/api/v1/web/held.ts:109 (heldOutcomes).
export const settledOutcomeOf = answerCache((ref: object) => ({ kind: "held" as const, ref }));

// Upstream: apps/p4/src/web/page.tsx:108 & apps/p4/src/web/too-old.tsx:9.
export function isNavigationAPISupported(win?: any): boolean {
  const target = win === undefined ? (typeof window !== "undefined" ? window : undefined) : win;
  return Boolean(target && typeof target === "object" && "navigation" in target);
}

export function renderTooOldNotice(container: HTMLElement): HTMLElement {
  container.replaceChildren();
  const root = document.createElement("div");
  root.className = "pg-too-old";
  root.dataset.tooOld = "";
  const card = document.createElement("div");
  card.className = "pg-too-old-card";
  const h1 = document.createElement("h1");
  h1.className = "pg-too-old-title";
  h1.textContent = t("tooOld");
  const desc = document.createElement("p");
  desc.className = "pg-too-old-desc";
  desc.textContent = t("updateBrowser");
  card.append(h1, desc);
  root.append(card);
  container.append(root);
  return root;
}

// Upstream: Translations registry (pi.translations: de, ja, zh-Hans, zh-Hant, ko, es, fr; CSP-safe pure lookup).
export const SUPPORTED_UI_LOCALES = [
  { locale: "en", name: "English", nativeName: "English", script: "Latn" },
  { locale: "de", name: "German", nativeName: "Deutsch", script: "Latn" },
  { locale: "ja", name: "Japanese", nativeName: "日本語", script: "Jpan" },
  { locale: "zh-Hans", name: "Simplified Chinese", nativeName: "简体中文", script: "Hans" },
  { locale: "zh-Hant", name: "Traditional Chinese", nativeName: "繁體中文", script: "Hant" },
  { locale: "ko", name: "Korean", nativeName: "한국어", script: "Kore" },
  { locale: "es", name: "Spanish", nativeName: "Español", script: "Latn" },
  { locale: "fr", name: "French", nativeName: "Français", script: "Latn" },
] as const;

export function resolveUILocale(raw?: string | null): string {
  const tag = String(raw || "").trim().replace(/_/g, "-").toLowerCase();
  if (!tag) return "en";
  const parts = tag.split("-");
  const lang = parts[0];
  if (lang === "zh") {
    for (const p of parts.slice(1)) {
      if (p === "hant" || p === "tw" || p === "hk" || p === "mo") return "zh-Hant";
      if (p === "hans" || p === "cn" || p === "sg") return "zh-Hans";
    }
    return "zh-Hans";
  }
  if (lang === "de" || lang === "ja" || lang === "ko" || lang === "es" || lang === "fr" || lang === "en") {
    return lang;
  }
  return "en";
}

export type TranslationMessage = string | ((...args: any[]) => string);

export interface TranslationCatalog {
  readonly namespace: string;
  readonly locale: string;
  readonly messages: Record<string, TranslationMessage>;
}

const builtinTranslationCatalogs: readonly TranslationCatalog[] = [
  {
    namespace: "pi.core",
    locale: "en",
    messages: {
      home: "Home",
      apps: "Apps",
      coding: "Coding",
      sessions: "Sessions",
      plugins: "Plugins",
      admin: "Admin",
      settings: "Settings",
      more: "More",
      me: "Your page",
      signOut: "Sign out",
      owner: "Owner",
      thisBrowser: "This browser",
      aBrowser: "A browser",
      end: "End",
      via: "Signed in via",
      sinceLabel: "Since",
      lastUsedLabel: "Last used",
      connected: "Connected",
      connecting: "Connecting…",
      offline: "Offline",
      theme: "Theme",
      system: "System",
      light: "Light",
      dark: "Dark",
      language: "Language",
      browserLanguage: "Browser language",
      preferences: "Personal preferences",
      saveFailed: "Could not save preferences.",
      meHint: "Only you see this page.",
      signIns: "Your sign-ins",
      signInsHint: "Every browser and device signed in as you. End one you no longer use.",
      pluginsChanged: (count: number) => (count === 1 ? "1 plugin changed" : String(count) + " plugins changed"),
      applyFailed: "Apply failed",
      restartNeeded: "Restart needed",
      restartShort: "Restart",
      allRunning: "All plugins are running",
      applyChanges: "Apply Changes",
      applying: "Applying…",
      problems: "Discovery problems",
      notAvailable: "Not available",
      files: "Files",
      download: "Download",
      downloadFile: (name: string) => "Download " + name,
      loading: "Loading…",
      empty: "This folder is empty.",
      tooLarge: "This file can't be shown here.",
      imageFailed: "This picture can't be shown.",
      loadFailed: "This file can't be loaded.",
      mediaFailed: "This file can't be played here.",
      viewerText: "Text",
      viewerPicture: "Picture",
      viewerSound: "Sound",
      viewerVideo: "Video",
      open: "Open file",
      providers: "Providers",
      detectedEnvTitle: "Detected Environment Keys",
      configured: "configured",
      notConfigured: "not set",
      signedOut: "Signed out",
      tooOld: "This browser is too old for PiG Roam",
      updateBrowser: "Open PiG Roam in a current Chrome, Safari or Firefox, or update this browser.",
      send: "Send",
      stop: "Stop",
      copy: "Copy",
      showMore: "Show more",
      showLess: "Show less",
      waiting: "Waiting",
      running: "Running…",
      noOutput: "No output.",
      splitRight: "Split →",
      splitDown: "Split ↓",
      closeTab: "Close tab",
      closePane: "Close Pane",
      resetLayout: "Reset Layout",
      addTab: "+ Add Tab",
      signedInAs: "Signed in as",
      viewFace: "View",
      settingsFace: "Settings",
      openInCoding: "Open in Coding",
    },
  },
  {
    namespace: "pi.core",
    locale: "de",
    messages: {
      home: "Startseite",
      apps: "Apps",
      coding: "Coding",
      sessions: "Sitzungen",
      plugins: "Plugins",
      admin: "Verwaltung",
      settings: "Einstellungen",
      more: "Mehr",
      me: "Deine Seite",
      signOut: "Abmelden",
      owner: "Eigentümer",
      thisBrowser: "Dieser Browser",
      aBrowser: "Ein Browser",
      end: "Beenden",
      via: "Angemeldet mit",
      sinceLabel: "Seit",
      lastUsedLabel: "Zuletzt verwendet",
      connected: "Verbunden",
      connecting: "Verbindung wird hergestellt…",
      offline: "Offline",
      theme: "Farbschema",
      system: "System",
      light: "Hell",
      dark: "Dunkel",
      language: "Sprache",
      browserLanguage: "Browsersprache",
      preferences: "Persönliche Einstellungen",
      saveFailed: "Einstellungen konnten nicht gespeichert werden.",
      meHint: "Nur du siehst diese Seite.",
      signIns: "Deine Anmeldungen",
      signInsHint: "Alle Browser und Geräte, auf denen du angemeldet bist. Beende Anmeldungen, die du nicht mehr verwendest.",
      pluginsChanged: (count: number) => (count === 1 ? "1 Plugin geändert" : String(count) + " Plugins geändert"),
      applyFailed: "Anwenden fehlgeschlagen",
      restartNeeded: "Neustart erforderlich",
      restartShort: "Neustart",
      allRunning: "Alle Plugins laufen",
      applyChanges: "Änderungen anwenden",
      applying: "Wird angewendet…",
      problems: "Nicht geladene Plugins",
      notAvailable: "Nicht verfügbar",
      files: "Dateien",
      download: "Herunterladen",
      downloadFile: (name: string) => name + " herunterladen",
      loading: "Wird geladen…",
      empty: "Dieser Ordner ist leer.",
      tooLarge: "Diese Datei kann hier nicht angezeigt werden.",
      imageFailed: "Dieses Bild kann nicht angezeigt werden.",
      loadFailed: "Diese Datei kann nicht geladen werden.",
      mediaFailed: "Diese Datei kann hier nicht abgespielt werden.",
      viewerText: "Text",
      viewerPicture: "Bild",
      viewerSound: "Ton",
      viewerVideo: "Video",
      open: "Datei öffnen",
      providers: "Anbieter",
      detectedEnvTitle: "Erkannte Umgebungsschlüssel",
      configured: "konfiguriert",
      notConfigured: "nicht gesetzt",
      signedOut: "Abgemeldet",
      tooOld: "Dieser Browser ist zu alt für PiG Roam",
      updateBrowser: "Öffne PiG Roam in einem aktuellen Chrome, Safari oder Firefox oder aktualisiere diesen Browser.",
      send: "Senden",
      stop: "Stopp",
      copy: "Kopieren",
      showMore: "Mehr anzeigen",
      showLess: "Weniger anzeigen",
      waiting: "Wartet",
      running: "Läuft…",
      noOutput: "Keine Ausgabe.",
      splitRight: "Teilen →",
      splitDown: "Teilen ↓",
      closeTab: "Tab schließen",
      closePane: "Bereich schließen",
      resetLayout: "Layout zurücksetzen",
      addTab: "+ Tab hinzufügen",
      signedInAs: "Angemeldet als",
      viewFace: "Ansicht",
      settingsFace: "Einstellungen",
      openInCoding: "In Coding öffnen",
    },
  },
];

const registeredTranslations: TranslationCatalog[] = [...builtinTranslationCatalogs];

export const Translations = {
  catalogs: registeredTranslations,
  register(catalog: TranslationCatalog): () => void {
    registeredTranslations.push(catalog);
    return () => {
      const idx = registeredTranslations.indexOf(catalog);
      if (idx >= 0) registeredTranslations.splice(idx, 1);
    };
  },
};

export function registerTranslations(catalog: TranslationCatalog): () => void {
  return Translations.register(catalog);
}

export function resolveLocale(preferred?: string): "en" | "de" {
  const clean = String(preferred || "").trim().toLowerCase();
  if (clean === "de" || clean.startsWith("de-")) return "de";
  if (clean === "en" || clean.startsWith("en-")) return "en";
  if (clean === "system" || clean === "") {
    try {
      const navLang = typeof navigator !== "undefined" ? String(navigator.language || "").toLowerCase() : "";
      if (navLang === "de" || navLang.startsWith("de-")) return "de";
    } catch {}
  }
  return "en";
}

export function getLocale(): "en" | "de" {
  try {
    const sh = (globalThis as any).__pigRoamShell;
    const pref = sh && typeof sh.getState === "function" ? sh.getState()?.preferences?.locale : undefined;
    if (pref) return resolveLocale(pref);
  } catch {}
  try {
    const docLang = typeof document !== "undefined" ? document.documentElement?.lang : "";
    if (docLang) return resolveLocale(docLang);
  } catch {}
  return "en";
}

export function translateCatalogMessage(locale: string, key: string, ...args: any[]): string {
  const targetLocale = resolveLocale(locale);
  const lookup = (loc: string): TranslationMessage | undefined => {
    for (let i = registeredTranslations.length - 1; i >= 0; i--) {
      const cat = registeredTranslations[i]!;
      if (cat.locale === loc && Object.prototype.hasOwnProperty.call(cat.messages, key)) {
        return cat.messages[key];
      }
    }
    return undefined;
  };
  const entry = lookup(targetLocale) ?? lookup("en");
  if (typeof entry === "function") {
    try {
      return String(entry(...args));
    } catch {
      const fallback = lookup("en");
      if (typeof fallback === "function") return String(fallback(...args));
      return typeof fallback === "string" ? fallback : key;
    }
  }
  return typeof entry === "string" ? entry : key;
}

export function t(key: string, ...args: any[]): string {
  const text = translateCatalogMessage(getLocale(), key, ...args);
  const inPageLanguage = (globalThis as any).roamWord;
  return typeof inPageLanguage === "function" ? inPageLanguage(text) : text;
}

// Upstream: apps/p4/plugins/files/{file-type.ts,file-link.tsx,file-preview.tsx}.
const PREVIEW_MEDIA_MIMES: Record<string, { kind: "image" | "audio" | "video"; mime: string }> = {
  png: { kind: "image", mime: "image/png" },
  jpg: { kind: "image", mime: "image/jpeg" },
  jpeg: { kind: "image", mime: "image/jpeg" },
  gif: { kind: "image", mime: "image/gif" },
  webp: { kind: "image", mime: "image/webp" },
  avif: { kind: "image", mime: "image/avif" },
  bmp: { kind: "image", mime: "image/bmp" },
  ico: { kind: "image", mime: "image/x-icon" },
  mp3: { kind: "audio", mime: "audio/mpeg" },
  m4a: { kind: "audio", mime: "audio/mp4" },
  aac: { kind: "audio", mime: "audio/aac" },
  wav: { kind: "audio", mime: "audio/wav" },
  flac: { kind: "audio", mime: "audio/flac" },
  ogg: { kind: "audio", mime: "audio/ogg" },
  oga: { kind: "audio", mime: "audio/ogg" },
  opus: { kind: "audio", mime: "audio/ogg" },
  mp4: { kind: "video", mime: "video/mp4" },
  m4v: { kind: "video", mime: "video/mp4" },
  mov: { kind: "video", mime: "video/quicktime" },
  webm: { kind: "video", mime: "video/webm" },
  ogv: { kind: "video", mime: "video/ogg" },
};

export function classifyPreviewFile(filePath: string): { kind: "image" | "audio" | "video" | "pdf" | "page" | "text"; mime: string; ext: string } {
  const clean = String(filePath || "").trim();
  const base = clean.slice(clean.lastIndexOf("/") + 1);
  const dot = base.lastIndexOf(".");
  const ext = dot > 0 ? base.slice(dot + 1).toLowerCase() : "";
  if (ext === "pdf") return { kind: "pdf", mime: "application/pdf", ext };
  if (ext === "html" || ext === "htm") return { kind: "page", mime: "text/html", ext };
  const media = ext ? PREVIEW_MEDIA_MIMES[ext] : undefined;
  if (media) return { kind: media.kind, mime: media.mime, ext };
  return { kind: "text", mime: "text/plain", ext };
}

export function workspaceFileDownloadUrl(filePath: string, cwd?: string): string {
  const params = new URLSearchParams({ path: String(filePath || "") });
  if (cwd) params.set("cwd", cwd);
  return "/api/workspace/file/download?" + params.toString();
}

export async function downloadWorkspaceFile(filePath: string, cwd?: string): Promise<void> {
  const url = workspaceFileDownloadUrl(filePath, cwd);
  const sh = (globalThis as any).__pigRoamShell;
  if (sh && typeof sh.fetchResponse === "function") {
    const res: Response = await sh.fetchResponse(url);
    if (!res.ok) throw new Error("Download failed (HTTP " + res.status + ")");
    const blob = await res.blob();
    const objUrl = URL.createObjectURL(blob);
    try {
      const a = document.createElement("a");
      a.href = objUrl;
      const clean = String(filePath || "");
      a.download = clean.slice(clean.lastIndexOf("/") + 1) || "download";
      document.body.appendChild(a);
      a.click();
      a.remove();
    } finally {
      setTimeout(() => URL.revokeObjectURL(objUrl), 2000);
    }
    return;
  }
  window.location.assign(url);
}

export function createFileLink(opts: {
  readonly path: string;
  readonly cwd?: string;
  readonly label?: string;
  readonly showDownload?: boolean;
  readonly onOpen?: (path: string) => void;
}): HTMLElement {
  const wrap = document.createElement("span");
  wrap.className = "pg-file-link-wrap";

  const filePath = String(opts.path || "").trim();
  const base = filePath.slice(filePath.lastIndexOf("/") + 1) || filePath;

  const linkBtn = document.createElement("button");
  linkBtn.type = "button";
  linkBtn.className = "pg-file-link";
  linkBtn.dataset.filesLink = filePath;
  linkBtn.title = t("open");
  linkBtn.textContent = opts.label || filePath;
  linkBtn.onclick = () => {
    if (opts.onOpen) {
      opts.onOpen(filePath);
      return;
    }
    const sh = (globalThis as any).__pigRoamShell;
    if (sh && typeof sh.selectFile === "function") {
      void sh.selectFile(filePath);
    }
    if (typeof window !== "undefined") {
      window.dispatchEvent(new CustomEvent("pig-roam:open-inspector", {
        detail: { viewId: "pig-roam.coding.inspector", tab: "files" },
      }));
    }
  };
  wrap.append(linkBtn);

  if (opts.showDownload) {
    const dlBtn = document.createElement("button");
    dlBtn.type = "button";
    dlBtn.className = "pg-file-download";
    dlBtn.dataset.filesDownload = filePath;
    dlBtn.setAttribute("aria-label", t("downloadFile", base));
    dlBtn.textContent = t("download");
    dlBtn.onclick = () => {
      dlBtn.disabled = true;
      void downloadWorkspaceFile(filePath, opts.cwd).catch(() => {}).finally(() => {
        dlBtn.disabled = false;
      });
    };
    wrap.append(dlBtn);
  }

  return wrap;
}

export function createFilePreview(opts: {
  readonly path: string;
  readonly cwd?: string;
  readonly place?: "inline" | "pane";
  readonly size?: number;
  readonly onOpen?: (path: string) => void;
}): { readonly el: HTMLElement; readonly dispose: () => void } {
  const filePath = String(opts.path || "").trim();
  const place = opts.place || "inline";
  const base = filePath.slice(filePath.lastIndexOf("/") + 1) || filePath;
  const info = classifyPreviewFile(filePath);
  let disposed = false;

  const card = document.createElement("div");
  card.className = "pg-file-preview";
  card.dataset.filesFile = filePath;
  card.dataset.filesPlace = place;

  const head = document.createElement("div");
  head.className = "pg-file-preview-head";
  const link = createFileLink({ path: filePath, cwd: opts.cwd, showDownload: true, onOpen: opts.onOpen });
  const meta = document.createElement("span");
  meta.className = "pg-file-preview-meta";
  meta.textContent = info.kind.toUpperCase() + (typeof opts.size === "number" ? (" · " + opts.size + " B") : "");
  head.append(link, meta);

  const body = document.createElement("div");
  body.className = "pg-file-preview-body";
  const loadingEl = document.createElement("span");
  loadingEl.className = "pg-file-preview-meta";
  loadingEl.textContent = t("loading");
  body.append(loadingEl);
  card.append(head, body);

  const sh = (globalThis as any).__pigRoamShell;

  const showError = (msg: string) => {
    if (disposed) return;
    body.replaceChildren();
    const err = document.createElement("div");
    err.className = "pg-file-preview-err";
    err.textContent = msg;
    body.append(err);
  };

  if (info.kind === "image") {
    const dlUrl = workspaceFileDownloadUrl(filePath, opts.cwd);
    const loadImage = async () => {
      try {
        const res: Response = sh && typeof sh.fetchResponse === "function"
          ? await sh.fetchResponse(dlUrl)
          : await fetch(dlUrl);
        if (!res.ok) {
          showError(t("imageFailed"));
          return;
        }
        const blob = await res.blob();
        if (disposed) return;
        const dataUrl = await new Promise<string>((resolve, reject) => {
          const reader = new FileReader();
          reader.onload = () => resolve(String(reader.result || ""));
          reader.onerror = () => reject(new Error("read failed"));
          reader.readAsDataURL(blob);
        });
        if (disposed) return;
        body.replaceChildren();
        const img = document.createElement("img");
        img.className = "pg-file-preview-img";
        img.alt = base;
        img.dataset.filesImage = "";
        img.onerror = () => showError(t("imageFailed"));
        img.src = dataUrl;
        body.append(img);
      } catch {
        showError(t("imageFailed"));
      }
    };
    void loadImage();
  } else if (info.kind === "audio" || info.kind === "video") {
    body.replaceChildren();
    const dlUrl = workspaceFileDownloadUrl(filePath, opts.cwd);
    const metaLine = document.createElement("div");
    metaLine.className = "pg-file-preview-meta";
    metaLine.dataset.filesMediaMeta = info.kind;
    metaLine.textContent = base + " · " + info.mime;
    const mediaEl = document.createElement(info.kind === "audio" ? "audio" : "video");
    mediaEl.className = "pg-file-preview-media";
    mediaEl.controls = true;
    mediaEl.preload = "metadata";
    if (info.kind === "audio") mediaEl.dataset.filesAudio = "";
    else {
      mediaEl.dataset.filesVideo = "";
      (mediaEl as HTMLVideoElement).playsInline = true;
    }
    mediaEl.setAttribute("aria-label", base);
    mediaEl.src = dlUrl;
    mediaEl.onerror = () => {
      const note = document.createElement("div");
      note.className = "pg-file-preview-meta";
      note.textContent = t("mediaFailed");
      body.append(note);
    };
    body.append(metaLine, mediaEl);
  } else if (info.kind === "pdf") {
    const dlUrl = workspaceFileDownloadUrl(filePath, opts.cwd);
    const loadPdfMeta = async () => {
      let sizeBytes = typeof opts.size === "number" ? opts.size : -1;
      try {
        const res: Response = sh && typeof sh.fetchResponse === "function"
          ? await sh.fetchResponse(dlUrl, { method: "HEAD" })
          : await fetch(dlUrl, { method: "HEAD" });
        if (disposed) return;
        const cl = res.headers?.get?.("content-length");
        if (cl && Number.isFinite(Number(cl))) sizeBytes = Number(cl);
      } catch {
        // Keep fallback metadata even if HEAD probe is unavailable in offline unit tests.
      }
      if (disposed) return;
      body.replaceChildren();
      const metaCard = document.createElement("div");
      metaCard.className = "pg-file-preview-card";
      metaCard.dataset.filesPdf = "";
      metaCard.dataset.sandboxed = "true";

      const titleLine = document.createElement("div");
      titleLine.className = "pg-file-preview-meta";
      titleLine.textContent = base + " · " + info.mime + (sizeBytes >= 0 ? (" · " + sizeBytes + " B") : "");

      const capLine = document.createElement("div");
      capLine.className = "pg-file-preview-meta";
      const pdfSupported = typeof navigator !== "undefined" && (navigator as any).pdfViewerEnabled === true;
      capLine.textContent = (pdfSupported ? "Browser PDF viewer available" : "Inline PDF frame blocked by strict CSP") + " · Sandboxed download";

      const actions = document.createElement("div");
      actions.className = "pg-file-preview-actions";
      const dlBtn = document.createElement("button");
      dlBtn.type = "button";
      dlBtn.className = "pg-file-download";
      dlBtn.dataset.filesDownload = filePath;
      dlBtn.textContent = t("download") + " PDF";
      dlBtn.onclick = () => {
        dlBtn.disabled = true;
        void downloadWorkspaceFile(filePath, opts.cwd).catch(() => {}).finally(() => {
          dlBtn.disabled = false;
        });
      };
      actions.append(dlBtn);
      metaCard.append(titleLine, capLine, actions);
      body.append(metaCard);
    };
    void loadPdfMeta();
  } else if (info.kind === "page") {
    const q = "?path=" + encodeURIComponent(filePath) + (opts.cwd ? "&cwd=" + encodeURIComponent(opts.cwd) : "");
    const loadPageMeta = async () => {
      try {
        const fp = sh && typeof sh.apiFetch === "function"
          ? await sh.apiFetch<any>("/api/workspace/file" + q)
          : await fetch("/api/workspace/file" + q).then((r) => r.json());
        if (disposed) return;
        body.replaceChildren();
        const metaCard = document.createElement("div");
        metaCard.className = "pg-file-preview-card";
        metaCard.dataset.filesPage = "";
        metaCard.dataset.sandboxed = "true";

        const raw = fp?.binary ? "" : String(fp?.content || "");
        const titleMatch = raw.match(/<title[^>]*>([\s\S]*?)<\/title>/i);
        const pageTitle = titleMatch ? titleMatch[1].replace(/\s+/g, " ").trim() : "";

        const headLine = document.createElement("div");
        headLine.className = "pg-file-preview-meta";
        headLine.textContent = (pageTitle ? (pageTitle + " · ") : "") + base + " · text/html · " + raw.length + " chars";

        const sandboxLine = document.createElement("div");
        sandboxLine.className = "pg-file-preview-meta";
        sandboxLine.textContent = "Sandboxed HTML metadata preview (scripts & active embeds disabled by strict CSP)";

        metaCard.append(headLine, sandboxLine);
        if (fp?.binary) {
          const note = document.createElement("div");
          note.className = "pg-file-preview-meta";
          note.textContent = t("tooLarge");
          metaCard.append(note);
        } else if (raw) {
          const snippet = place === "inline" && raw.length > 1200 ? raw.slice(0, 1200) + "\n…" : raw;
          const pre = document.createElement("pre");
          pre.className = "pg-file-preview-text";
          pre.textContent = snippet;
          metaCard.append(pre);
        }
        body.append(metaCard);
      } catch {
        showError(t("loadFailed"));
      }
    };
    void loadPageMeta();
  } else {
    const q = "?path=" + encodeURIComponent(filePath) + (opts.cwd ? "&cwd=" + encodeURIComponent(opts.cwd) : "");
    const loadText = async () => {
      try {
        const fp = sh && typeof sh.apiFetch === "function"
          ? await sh.apiFetch<any>("/api/workspace/file" + q)
          : await fetch("/api/workspace/file" + q).then((r) => r.json());
        if (disposed) return;
        body.replaceChildren();
        if (fp?.binary) {
          const note = document.createElement("div");
          note.className = "pg-file-preview-meta";
          note.textContent = t("tooLarge");
          body.append(note);
          return;
        }
        const raw = String(fp?.content || "");
        const snippet = place === "inline" && raw.length > 2000 ? raw.slice(0, 2000) + "\n…" : raw;
        const pre = document.createElement("pre");
        pre.className = "pg-file-preview-text";
        pre.textContent = snippet;
        body.append(pre);
      } catch {
        showError(t("loadFailed"));
      }
    };
    void loadText();
  }

  return {
    el: card,
    dispose: () => {
      disposed = true;
    },
  };
}
`

const roamWebEntryTS = `import "./tokens.css";
import * as roamWebAPI from "./pig-roam-web-api.ts";
import type {
  ChatMessage,
  DurableConversation,
  FacetHost,
  ModelInfo,
  PiGRoamShell,
  PaletteActionSpec,
  ShortcutHelpSpec,
  ChromeToolbarItemSpec,
  CodingInspectorTabSpec,
  SessionSidebarExtSpec,
  ComposerExtSpec,
  TranscriptHeaderExtSpec,
  SessionInfo,
  ShellState,
  SlotName,
  ToolCardSpec,
  BrandMarkOptions,
  SkinInfo,
  SkinRouteSpec,
  SkinSpec,
  ViewSpec,
} from "./pig-roam-web-api.ts";

interface RegisteredView extends ViewSpec {
  pluginName: string;
}

interface RegisteredToolCard extends ToolCardSpec {
  pluginName: string;
}
interface RegisteredPaletteAction extends PaletteActionSpec {
  pluginName: string;
}
interface RegisteredShortcutHelp extends ShortcutHelpSpec {
  pluginName: string;
}
interface RegisteredChromeToolbarItem extends ChromeToolbarItemSpec {
  pluginName: string;
}
interface RegisteredCodingInspectorTab extends CodingInspectorTabSpec {
  pluginName: string;
}
interface RegisteredSessionSidebarExt extends SessionSidebarExtSpec {
  pluginName: string;
}
interface RegisteredComposerExt extends ComposerExtSpec {
  pluginName: string;
}
interface RegisteredTranscriptHeaderExt extends TranscriptHeaderExtSpec {
  pluginName: string;
}
interface RegisteredSkin extends SkinSpec {
  pluginName: string;
}
/** Where the plugin library may draw plugins' parts, and what a part can do there. */
interface PluginPlace {
  kind: "composer";
  slot: "controls" | "footer" | "below";
  workspace: string;
  session?: string;
  conversation?: string;
  insert: (text: string) => void;
  focus: () => void;
  tabs?: unknown;
}

interface PluginRecord {
  name: string;
  digest: string;
  disposers: Array<() => void>;
}

interface WebScriptEntry {
  name: string;
  digest: string;
  url: string;
  css?: string;
}

interface WebScriptSet {
  base: string;
  combined: string;
  plugins: WebScriptEntry[];
}

function createPiGRoamShell(): PiGRoamShell & {
  loadPluginFacet: (pluginName: string, digest: string, factory: any) => void;
  syncWebScripts: (set?: WebScriptSet | null) => Promise<void>;
  checkWebScripts: () => Promise<void>;
  lendPluginPlace: (el: HTMLElement, place: PluginPlace) => () => void;
  mount: (root: HTMLElement) => void;
} {
  const SKIN_KEY = "pig-roam.skin";
  let desiredSkinId: string | null = (() => {
    try { return localStorage.getItem(SKIN_KEY) || null; } catch { return null; }
  })();
  const deviceTheme = window.matchMedia("(prefers-color-scheme: dark)");
  const initialChoice = document.documentElement.dataset.colorScheme;
  let themeChoice = initialChoice === "dark" || initialChoice === "light" ? initialChoice : "system";
  function resolvedTheme(): ShellState["theme"] {
    if (themeChoice === "light" || themeChoice === "dark") return themeChoice;
    return deviceTheme.matches ? "dark" : "light";
  }
  let state: ShellState = {
    theme: resolvedTheme(),
    activeRoute: "home",
    activeHarness: "pig",
    models: [],
    activeModel: "",
    cwd: "",
    harnesses: [],
    sessions: [],
    durableConversations: [],
    activeDurableId: null,
    activeSessionId: null,
    activeSessionPath: null,
    activeSessionTitle: null,
    messages: [],
    streaming: false,
    activeRunId: null,
    pendingRequests: [],
    runtime: null,
    workspaceFiles: [],
    selectedFile: null,
    selectedFileContent: null,
    gitDiff: "",
    inspectorTab: "files",
    applying: false,
    lastApplyMessage: "",
    lastApplySteps: [],
    hotReloadCount: 0,
    loadedPlugins: [],
    activeSkin: null,
    missingHarness: null,
    canSend: true,
  };
  let harnessesLoaded = false;
  const listeners = new Set<(s: ShellState) => void>();
  const views = new Map<string, RegisteredView>();
  const toolCards = new Map<string, RegisteredToolCard>();
  const entryRenderers = new Map<string, { kind: string; pluginName: string; render: (el: HTMLElement, entry: any) => void }>();
  const paletteActions = new Map<string, RegisteredPaletteAction>();
  const shortcutHelps = new Map<string, RegisteredShortcutHelp>();
  let shortcutHelpSeq = 0;
  const chromeToolbarItems = new Map<string, RegisteredChromeToolbarItem>();
  const codingInspectorTabs = new Map<string, RegisteredCodingInspectorTab>();
  const sessionSidebarExts = new Map<string, RegisteredSessionSidebarExt>();
  const composerExts = new Map<string, RegisteredComposerExt>();
  const transcriptHeaderExts = new Map<string, RegisteredTranscriptHeaderExt>();
  const plugins = new Map<string, PluginRecord>();
  const skins = new Map<string, RegisteredSkin>();
  let disposeSkinStyles: (() => void) | undefined;
  let skinRouteCleanup: (() => void) | null = null;
  const renderCleanups = new Map<string, () => void>();
  // The slot each mounted slot view's cleanup belongs to, so a slot that goes away takes its views with it.
  const cleanupSlots = new Map<string, SlotName>();
  let currentPluginName = "core";
  let currentPluginDisposers: Array<() => void> | null = null;
  let rootEl: HTMLElement | null = null;
  let renderScheduled = false;
  const slotVersions = new Map<SlotName, number>();
  let viewRevision = 0;
  let abortController: AbortController | null = null;
  let runs = 0;
  // The newest run's messages, from the one sent. They are current while the page shows another chat.
  let live: { id: string | null; first: string; answer: string; done: boolean; saved: boolean; joinable: boolean; messages: ChatMessage[] } | null = null;
  // The newest account of what waits in the shown chat.
  let queueRev = 0;
  // Runs stopped before the server named them.
  const stoppedEarly = new Set<number>();
  let sessionOpens = 0;
  const knownStyles = new Map<string, HTMLLinkElement[]>();
  const scriptLoads = new Map<string, Promise<void>>();
  // The newest script set, by plugin name and digest. Only it decides what loads.
  let wantedScripts: Map<string, string> | null = null;
  let localeRead = false;
  let scriptSync: Promise<void> = Promise.resolve();
  let scriptSyncs = 0;
  let scriptAnswers = 0;
  let scriptAnswerTaken = 0;

  function applyThemeAttr() {
    const root = document.documentElement;
    root.dataset.theme = state.theme;
    const chosen = document.head.querySelector<HTMLMetaElement>("meta[data-chosen-theme-color]");
    if (themeChoice === "system") {
      delete root.dataset.colorScheme;
      chosen?.remove();
      return;
    }
    root.dataset.colorScheme = state.theme;
    const meta = chosen ?? document.createElement("meta");
    meta.name = "theme-color";
    meta.content = state.theme === "dark" ? "#101c1a" : "#ffffff";
    if (!chosen) {
      meta.setAttribute("data-chosen-theme-color", "");
      document.head.prepend(meta);
    }
  }
  applyThemeAttr();
  deviceTheme.addEventListener("change", () => {
    if (themeChoice !== "system") return;
    state = { ...state, theme: resolvedTheme() };
    applyThemeAttr();
    if (state.activeSkin) applyActiveSkinVisuals();
    emit(mountedShellMode === "fallback");
  });

  // One sheet per contributor lets a facet go away in any order without restoring stale tokens.
  function adoptStyles(sheet: CSSStyleSheet): () => void {
    document.adoptedStyleSheets = [...document.adoptedStyleSheets, sheet];
    return () => {
      document.adoptedStyleSheets = document.adoptedStyleSheets.filter((s) => s !== sheet);
    };
  }

  function addRule(sheet: CSSStyleSheet, selector: string): CSSStyleDeclaration {
    const index = sheet.insertRule(selector + " {}", sheet.cssRules.length);
    return (sheet.cssRules[index] as CSSStyleRule).style;
  }

  function themeStyles(tokens?: Record<string, string>, css?: string): () => void {
    const sheet = new CSSStyleSheet();
    if (css) sheet.replaceSync(css);
    if (tokens) {
      const rule = addRule(sheet, ":root");
      for (const [key, value] of Object.entries(tokens)) {
        rule.setProperty(key.startsWith("--") ? key : "--" + key, value);
      }
    }
    return adoptStyles(sheet);
  }

  // The native bridge publishes pixel measurements as root declarations. Move just those
  // measurements into a persistent rule before paint, leaving unrelated declarations alone.
  function followHostGeometry() {
    const root = document.documentElement;
    const properties = [
      "--safe-area-inset-top", "--safe-area-inset-right", "--safe-area-inset-bottom", "--safe-area-inset-left",
      "--titlebar-area-x", "--titlebar-area-y", "--titlebar-area-width", "--titlebar-area-height",
    ];
    const sheet = new CSSStyleSheet();
    const rule = addRule(sheet, ":root");
    adoptStyles(sheet);
    const syncWindowsDesktopClass = () => {
      const ua = typeof navigator !== "undefined" ? String(navigator.userAgent || "") : "";
      const hasWebView = typeof window !== "undefined" && Boolean((window as any).chrome?.webview);
      const hostShell = root.getAttribute("data-host-shell") || "";
      const isWindowsDesktop =
        hostShell === "windows" ||
        (/Windows/i.test(ua) && (hasWebView || hostShell.length > 0));
      if (document.body) {
        document.body.classList.toggle("is-desktop-windows", isWindowsDesktop);
      }
    };
    const sync = () => {
      syncWindowsDesktopClass();
      const inline = root.style;
      let moved = false;
      for (const name of properties) {
        const value = inline.getPropertyValue(name).trim();
        if (!value) continue;
        // A width that follows the viewport is calc(100vw - x - inset).
        if (!/^(-?\d*\.?\d+px|calc\(100vw - \d*\.?\d+px - \d*\.?\d+px\))$/.test(value)) continue;
        rule.setProperty(name, value);
        if (name === "--titlebar-area-width") {
          if (parseFloat(value) === 0) rule.setProperty("--roam-titlebar-width", "100%");
          else rule.removeProperty("--roam-titlebar-width");
        }
        inline.removeProperty(name);
        moved = true;
      }
      if (moved && !root.getAttribute("style")?.trim()) root.removeAttribute("style");
    };
    const observer = new MutationObserver((records) => {
      if (records.some((r) => r.attributeName === "data-host-shell")) {
        for (const name of properties) rule.removeProperty(name);
        rule.removeProperty("--roam-titlebar-width");
      }
      sync();
    });
    observer.observe(root, { attributes: true, attributeFilter: ["style", "data-host-shell"] });
    sync();
  }

  function applyActiveSkinVisuals() {
    disposeSkinStyles?.();
    disposeSkinStyles = undefined;
    const skin = state.activeSkin ? skins.get(state.activeSkin) : undefined;
    if (!skin) {
      document.documentElement.removeAttribute("data-skin");
      return;
    }
    document.documentElement.setAttribute("data-skin", skin.id);
    const tokenMap = state.theme === "light"
      ? (skin.tokens?.light || skin.tokens?.dark)
      : (skin.tokens?.dark || skin.tokens?.light);
    if (tokenMap || skin.css) disposeSkinStyles = themeStyles(tokenMap, skin.css);
  }

  function resolveSkinHarness(skin: RegisteredSkin | undefined, harnesses: Array<{ id: string }>, loaded = harnessesLoaded): { activeHarness?: string; missingHarness: string | null } {
    if (!skin || !skin.harnessId) {
      return { missingHarness: null };
    }
    const wanted = skin.harnessId.trim();
    if (!wanted) return { missingHarness: null };
    if (harnesses.some((h) => h.id === wanted)) {
      return { activeHarness: wanted, missingHarness: null };
    }
    if (!loaded) {
      return { missingHarness: null };
    }
    return { missingHarness: wanted };
  }

  function bumpAllSlotVersions() {
    const allSlots: SlotName[] = ["frame", "floor", "chrome", "layout", "home", "sidebar", "main", "inspector", "transcript", "composer"];
    for (const sl of allSlots) bumpSlotVersion(sl);
  }

  function skinInfoOf(skin: RegisteredSkin): SkinInfo {
    return {
      id: skin.id,
      label: skin.label,
      description: skin.description,
      harnessId: skin.harnessId,
      pluginName: skin.pluginName,
      slots: skin.slots ? (Object.keys(skin.slots) as SlotName[]) : [],
      routes: Array.isArray(skin.routes) ? skin.routes.map((r) => ({ id: r.id, label: r.label })) : [],
    };
  }

  function listSkins(): SkinInfo[] {
    return Array.from(skins.values())
      .map(skinInfoOf)
      .sort((a, b) => a.label.localeCompare(b.label) || a.id.localeCompare(b.id));
  }

  function getActiveSkin(): SkinInfo | null {
    if (!state.activeSkin) return null;
    const skin = skins.get(state.activeSkin);
    return skin ? skinInfoOf(skin) : null;
  }

  function setActiveSkin(skinId: string | null) {
    const nextId = skinId && String(skinId).trim() ? String(skinId).trim() : null;
    desiredSkinId = nextId;
    try {
      if (nextId) localStorage.setItem(SKIN_KEY, nextId);
      else localStorage.removeItem(SKIN_KEY);
    } catch {}
    const nextSkin = nextId ? skins.get(nextId) : undefined;
    const resolvedId = nextSkin ? nextSkin.id : null;
    const hRes = resolveSkinHarness(nextSkin, state.harnesses);
    const patch: Partial<ShellState> = {
      activeSkin: resolvedId,
      missingHarness: hRes.missingHarness,
    };
    if (hRes.activeHarness) {
      patch.activeHarness = hRes.activeHarness;
      Object.assign(patch, computeThinkingState(state.harnesses, state.models, hRes.activeHarness, state.activeModel, state.thinkingLevel));
    }
    // If current route belonged to a previous skin and is not built-in or in the new skin, fall back to coding.
    const builtinRoutes = ["home", "coding", "admin", "sessions", "plugins"];
    if (!builtinRoutes.includes(state.activeRoute)) {
      const stillValid = Boolean(nextSkin?.routes?.some((r) => r.id === state.activeRoute));
      if (!stillValid) {
        patch.activeRoute = "coding";
      }
    }
    state = { ...state, ...patch };
    applyThemeAttr();
    applyActiveSkinVisuals();
    bumpAllSlotVersions();
    notifyRegistryChange("skins");
    emit(true);
  }

  function registerSkin(spec: SkinSpec): () => void {
    const pluginName = currentPluginName;
    const id = String(spec?.id || "").trim();
    if (!id) throw new Error("registerSkin requires a non-empty id");
    const rec: RegisteredSkin = { ...spec, id, pluginName };
    skins.set(id, rec);
    const shouldActivate = desiredSkinId === id || state.activeSkin === id;
    if (shouldActivate) {
      const hRes = resolveSkinHarness(rec, state.harnesses);
      const patch: Partial<ShellState> = {
        activeSkin: id,
        missingHarness: hRes.missingHarness,
      };
      if (hRes.activeHarness) {
        patch.activeHarness = hRes.activeHarness;
        const ts = computeThinkingState(state.harnesses, state.models, hRes.activeHarness, state.activeModel, state.thinkingLevel);
        patch.thinkingLevels = ts.thinkingLevels;
        patch.thinkingLevel = ts.thinkingLevel;
      }
      state = { ...state, ...patch };
      applyActiveSkinVisuals();
      bumpAllSlotVersions();
      emit(true);
    }
    notifyRegistryChange("skins");
    const dispose = () => {
      if (skins.get(id) !== rec) return;
      skins.delete(id);
      if (state.activeSkin === id) {
        const builtinRoutes = ["home", "coding", "admin", "sessions", "plugins"];
        const nextRoute = builtinRoutes.includes(state.activeRoute) ? state.activeRoute : "coding";
        state = {
          ...state,
          activeSkin: null,
          missingHarness: null,
          activeRoute: nextRoute,
        };
        applyActiveSkinVisuals();
        bumpAllSlotVersions();
        emit(true);
      }
      notifyRegistryChange("skins");
    };
    if (currentPluginDisposers) currentPluginDisposers.push(dispose);
    return dispose;
  }

  function triggerLogoSpin(logo: HTMLElement) {
    clearTimeout(Number(logo.dataset.spinTimer || "0"));
    logo.classList.remove("is-spinning");
    logo.style.transform = "";
    void logo.offsetWidth;
    const finish = () => {
      clearTimeout(Number(logo.dataset.spinTimer || "0"));
      delete logo.dataset.spinTimer;
      logo.classList.remove("is-spinning");
      logo.style.transform = "";
    };
    logo.addEventListener("animationend", finish, { once: true });
    logo.dataset.spinTimer = String(setTimeout(finish, 650));
    logo.classList.add("is-spinning");
  }

  function renderBrandMark(container?: HTMLElement, opts?: BrandMarkOptions): HTMLElement {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "pig-roam-brand-mark";
    btn.setAttribute("data-pig-roam-brand", "1");
    btn.title = "PiG · PiG Roam";
    btn.classList.toggle("pg-brand-compact", Boolean(opts?.compact));
    const logo = document.createElement("img");
    logo.src = "/logo.png";
    logo.alt = "PiG";
    logo.width = opts?.compact ? 18 : 22;
    logo.height = opts?.compact ? 18 : 22;
    btn.onclick = () => {
      triggerLogoSpin(logo);
      if (opts && typeof opts.onClick === "function") {
        opts.onClick();
      } else {
        setRoute("home");
      }
    };
    const label = document.createElement("span");
    label.textContent = "PiG Roam";
    btn.append(logo, label);
    if (container) {
      container.appendChild(btn);
    }
    return btn;
  }


  function emit(structural = false) {
    for (const fn of Array.from(listeners)) {
      try { fn(state); } catch (err) { console.error("[pig-roam] listener error:", err); }
    }
    if (structural) {
      scheduleRender();
    }
  }

  function showsLive(messages: readonly ChatMessage[]): boolean {
    return live !== null && messages.some((m) => m.id === live!.answer);
  }

  // A message as the server saves it: what it quotes, points at and brings along stands before its text.
  function sentText(text: string, opts?: { attachments?: Array<{ name?: string; path?: string }>; contextSnippets?: Array<{ path: string; startLine?: number; endLine?: number; text: string }>; quote?: { text: string } }): string {
    let before = "";
    const quoted = (opts?.quote?.text ?? "").trim();
    if (quoted) before += quoted.split("\n").map((line) => "> " + line + "\n").join("") + "\n";
    for (const part of opts?.contextSnippets ?? []) {
      if (!part.text?.trim()) continue;
      const from = part.startLine ?? 0;
      const to = part.endLine ?? 0;
      const place = (part.path || "").trim() + (from > 0 ? ":" + from + (to >= from ? "-" + to : "") : "");
      const fence = String.fromCharCode(96).repeat(3);
      before += "Context (" + place + "):\n" + fence + "\n" + part.text + "\n" + fence + "\n\n";
    }
    const files = (opts?.attachments ?? []).filter((file) => file.name && file.path);
    if (files.length) before += files.map((file) => "[Attachment: " + file.name + " (" + file.path + ")]\n").join("") + "\n";
    return before + text;
  }

  // An answer says "retry" only until its next attempt says something.
  const triedAgain = (m: ChatMessage): ChatMessage => (m.kind === "retry" ? { ...m, kind: undefined, retry: undefined } : m);

  // An answer cut short: nothing in it is still being written or run.
  function stoppedAnswer(m: ChatMessage): ChatMessage {
    return {
      ...triedAgain(m),
      stopped: true,
      streaming: false,
      toolCalls: m.toolCalls?.map((call) => call.status === "running" || call.status === "pending"
        ? { ...call, status: "error" as const, output: call.output || "No result was received." }
        : call),
    };
  }

  // Changes the messages of a run, updating live shell state only while it is the active run shown on screen.
  function changeRun(mine: NonNullable<typeof live>, change: (prev: ShellState) => Partial<ShellState>) {
    if (live === mine && showsLive(state.messages)) return setState(change);
    mine.messages = change({ ...state, messages: mine.messages }).messages ?? mine.messages;
  }

  function markStopped(mine: typeof live) {
    if (!mine || mine.done) return;
    changeRun(mine, (prev) => ({ messages: prev.messages.map((m) => (m.id === mine.answer ? stoppedAnswer(m) : m)) }));
  }

  // A chat's saved messages with those of its run, which are saved only when it ends.
  function withLiveRun(id: string, saved: ChatMessage[]): ChatMessage[] {
    if (!live || live.id !== id) return saved;
    const run = showsLive(state.messages)
      ? state.messages.slice(state.messages.findIndex((m) => m.id === live!.first))
      : live.messages;
    const [sent, ...rest] = run;
    const at = saved.map((m) => m.role).lastIndexOf("user");
    if (at < 0 || !sent || !saved[at].content.includes(sent.content)) return live.done ? saved : [...saved, ...run];
    const answer = saved.slice(at + 1).find((m) => m.role === "assistant");
    if (!answer) return [...saved, ...rest];
    const mine = rest.find((m) => m.id === live!.answer);
    return live.done || (mine?.content && mine.content === answer.content) ? saved : [...saved, ...run];
  }

  function setState(patch: Partial<ShellState> | ((prev: ShellState) => Partial<ShellState>)) {
    const delta = typeof patch === "function" ? patch(state) : patch;
    if (!delta) return;
    const prev = state;
    if (delta.activeSessionId !== undefined && delta.activeSessionId !== prev.activeSessionId) {
      queueRev = 0;
      state = { ...state, queued: [], returned: 0 };
    }
    if (live && delta.messages && showsLive(prev.messages) && !showsLive(delta.messages)) {
      live.messages = prev.messages.slice(prev.messages.findIndex((m) => m.id === live!.first));
    }
    const choice: string | undefined = delta.preferences?.theme ?? delta.theme;
    if (choice === "light" || choice === "dark" || choice === "system") {
      themeChoice = choice;
      try { localStorage.setItem("pig-roam.theme", choice); } catch {}
      state = { ...state, ...delta, theme: resolvedTheme() };
      applyThemeAttr();
    } else {
      state = { ...state, ...delta };
    }
    if (state.theme !== prev.theme && state.activeSkin) {
      applyActiveSkinVisuals();
    }
    if (state.activeDurableId !== prev.activeDurableId) {
      if (state.activeDurableId !== loadedDurableId) loadedDurableId = null;
      watchChat();
    }
    const routeChanged = state.activeRoute !== prev.activeRoute;
    const harnessNoticeChanged = state.missingHarness !== prev.missingHarness ||
      (state.missingHarness !== null && state.activeHarness !== prev.activeHarness);
    const fallbackActive = mountedShellMode === "fallback";
    emit(routeChanged || harnessNoticeChanged || fallbackActive);
  }

  function bumpSlotVersion(slot: SlotName) {
    slotVersions.set(slot, (slotVersions.get(slot) ?? 0) + 1);
  }

  function runRenderCleanup(key: string) {
    const cleanup = renderCleanups.get(key);
    cleanupSlots.delete(key);
    if (!cleanup) return;
    renderCleanups.delete(key);
    try { cleanup(); } catch (err) { console.error("[pig-roam] view cleanup failed", key, err); }
  }

  function unmountSlot(slot: SlotName) {
    for (const [key, mountedIn] of Array.from(cleanupSlots)) {
      if (mountedIn === slot) runRenderCleanup(key);
    }
  }

  function registerView(spec: ViewSpec): () => void {
    const pluginName = currentPluginName;
    const key = pluginName + "::" + spec.id;
    const view = { ...spec, pluginName };
    views.set(key, view);
    viewRevision++;
    bumpSlotVersion(spec.slot);
    const dispose = () => {
      if (views.get(key) !== view) return;
      views.delete(key);
      viewRevision++;
      bumpSlotVersion(spec.slot);
      runRenderCleanup(key);
      scheduleRender();
    };
    if (currentPluginDisposers) currentPluginDisposers.push(dispose);
    scheduleRender();
    return dispose;
  }

  // Adds a registration of the current plugin. Its disposer leaves a later registration under the same key alone.
  function addRegistration<T>(registry: Map<string, T>, key: string, entry: T, kind?: string): () => void {
    registry.set(key, entry);
    const dispose = () => {
      if (registry.get(key) !== entry) return;
      registry.delete(key);
      if (kind) notifyRegistryChange(kind);
    };
    if (currentPluginDisposers) currentPluginDisposers.push(dispose);
    if (kind) notifyRegistryChange(kind);
    return dispose;
  }

  function registerToolCard(spec: ToolCardSpec): () => void {
    const pluginName = currentPluginName;
    return addRegistration(toolCards, pluginName + "::" + spec.id, { ...spec, pluginName });
  }

  function getToolCard(toolName: string): ToolCardSpec | null {
    const list: RegisteredToolCard[] = [];
    for (const c of toolCards.values()) list.push(c);
    list.sort((a, b) => (a.order ?? 50) - (b.order ?? 50) || a.id.localeCompare(b.id));
    for (const c of list) {
      try {
        if (c.match(toolName)) return c;
      } catch (_) {}
    }
    return null;
  }

  function registerEntryRenderer(spec: { kind: string; render: (el: HTMLElement, entry: any) => void }): () => void {
    const pluginName = currentPluginName;
    return addRegistration(entryRenderers, pluginName + "::" + spec.kind, { kind: spec.kind, pluginName, render: spec.render });
  }

  function getEntryRenderer(kind: string): ((el: HTMLElement, entry: any) => void) | null {
    const matches = Array.from(entryRenderers.values())
      .filter((r) => r.kind === kind)
      .sort((a, b) => a.pluginName.localeCompare(b.pluginName));
    return matches.length > 0 ? matches[0].render : null;
  }

  function registerPaletteAction(action: PaletteActionSpec): () => void {
    const pluginName = currentPluginName;
    return addRegistration(paletteActions, pluginName + "::" + action.id, { ...action, pluginName });
  }

  function getPaletteActions(): RegisteredPaletteAction[] {
    return Array.from(paletteActions.values()).filter((action) => action.when?.() ?? true);
  }

  function registerShortcutHelp(group: string, keys: string, description: string): () => void {
    const pluginName = currentPluginName;
    const key = pluginName + "::" + group + "::" + keys + "::" + String(++shortcutHelpSeq);
    return addRegistration(shortcutHelps, key, { group, keys, description, pluginName });
  }

  function getShortcutHelps(): RegisteredShortcutHelp[] {
    return Array.from(shortcutHelps.values());
  }

  function notifyRegistryChange(kind: string) {
    window.dispatchEvent(new CustomEvent("pig-roam:registry-changed", { detail: { kind } }));
  }

  function registerChromeToolbarItem(spec: ChromeToolbarItemSpec): () => void {
    const pluginName = currentPluginName;
    return addRegistration(chromeToolbarItems, pluginName + "::" + spec.id, { ...spec, pluginName }, "chromeToolbar");
  }

  function getChromeToolbarItems(): RegisteredChromeToolbarItem[] {
    return Array.from(chromeToolbarItems.values()).sort((a, b) => (a.order ?? 50) - (b.order ?? 50) || a.id.localeCompare(b.id));
  }

  function registerCodingInspectorTab(spec: CodingInspectorTabSpec): () => void {
    const pluginName = currentPluginName;
    return addRegistration(codingInspectorTabs, pluginName + "::" + spec.id, { ...spec, pluginName }, "codingInspectorTabs");
  }

  function getCodingInspectorTabs(): RegisteredCodingInspectorTab[] {
    return Array.from(codingInspectorTabs.values()).sort((a, b) => (a.order ?? 50) - (b.order ?? 50) || a.id.localeCompare(b.id));
  }

  function registerSessionSidebarExt(spec: SessionSidebarExtSpec): () => void {
    const pluginName = currentPluginName;
    return addRegistration(sessionSidebarExts, pluginName + "::" + spec.id, { ...spec, pluginName }, "sessionSidebar");
  }

  function getSessionSidebarExts(): RegisteredSessionSidebarExt[] {
    return Array.from(sessionSidebarExts.values()).sort((a, b) => (a.order ?? 50) - (b.order ?? 50) || a.id.localeCompare(b.id));
  }

  function registerComposerExt(spec: ComposerExtSpec): () => void {
    const pluginName = currentPluginName;
    return addRegistration(composerExts, pluginName + "::" + spec.id, { ...spec, pluginName }, "composer");
  }

  function getComposerExts(): RegisteredComposerExt[] {
    return Array.from(composerExts.values()).sort((a, b) => (a.order ?? 50) - (b.order ?? 50) || a.id.localeCompare(b.id));
  }

  function registerTranscriptHeaderExt(spec: TranscriptHeaderExtSpec): () => void {
    const pluginName = currentPluginName;
    return addRegistration(transcriptHeaderExts, pluginName + "::" + spec.id, { ...spec, pluginName }, "transcriptHeader");
  }

  function getTranscriptHeaderExts(): RegisteredTranscriptHeaderExt[] {
    return Array.from(transcriptHeaderExts.values()).sort((a, b) => (a.order ?? 50) - (b.order ?? 50) || a.id.localeCompare(b.id));
  }

  function registerTheme(tokens: Record<string, string>): () => void {
    const dispose = themeStyles(tokens);
    if (currentPluginDisposers) currentPluginDisposers.push(dispose);
    return dispose;
  }

  function getViews(slot?: SlotName): RegisteredView[] {
    if (slot && state.activeSkin) {
      const skin = skins.get(state.activeSkin);
      const skinRender = skin?.slots?.[slot];
      if (skin && typeof skinRender === "function") {
        return [{
          id: "skin::" + skin.id + "::" + slot,
          slot,
          title: skin.label,
          order: 0,
          pluginName: skin.pluginName,
          render: skinRender,
        }];
      }
    }
    const out: RegisteredView[] = [];
    for (const v of views.values()) {
      if (!slot || v.slot === slot) out.push(v);
    }
    out.sort((a, b) => (a.order ?? 50) - (b.order ?? 50) || a.id.localeCompare(b.id));
    return out;
  }
  function withHeaders(base?: HeadersInit, extra?: Record<string, string>): Headers {
    const h = new Headers(base || undefined);
    if (extra) {
      for (const [k, v] of Object.entries(extra)) {
        if (!h.has(k)) h.set(k, v);
      }
    }
    return h;
  }

  async function authFetch(path: string, opts?: RequestInit, extraHeaders?: Record<string, string>): Promise<Response> {
    const res = await fetch(path, {
      ...opts,
      headers: withHeaders(opts?.headers, extraHeaders),
    });
    if (res.status === 401) signInFirst();
    return res;
  }

  async function fetchResponse(path: string, opts?: RequestInit): Promise<Response> {
    return authFetch(path, opts);
  }

  async function apiFetch<T = any>(path: string, opts?: RequestInit): Promise<T> {
    const extra: Record<string, string> = { "Accept": "application/json" };
    if (opts?.body && !(opts.body instanceof FormData)) {
      extra["Content-Type"] = "application/json";
    }
    const res = await authFetch(path, opts, extra);
    const text = await res.text();
    let data: any = null;
    try { data = text ? JSON.parse(text) : null; } catch (_) { data = text; }
    if (!res.ok) {
      const err: any = new Error((data && data.error) || ("HTTP " + res.status));
      err.status = res.status;
      if (data && typeof data.messageKey === "string") err.messageKey = data.messageKey;
      if (data && typeof data.messageNamespace === "string") err.messageNamespace = data.messageNamespace;
      throw err;
    }
    return data as T;
  }

  function disposePlugin(pluginName: string) {
    const rec = plugins.get(pluginName);
    if (!rec) return;
    // Gone first, so a cleanup that registers something adds nothing.
    plugins.delete(pluginName);
    for (const d of rec.disposers.splice(0)) {
      try { d(); } catch (err) { console.error("[pig-roam] dispose error for", pluginName, err); }
    }
  }

  function loadPluginFacet(pluginName: string, digest: string, factory: any) {
    // A script asked for by an older set can still arrive after a newer set replaced or removed its plugin.
    if (wantedScripts && wantedScripts.get(pluginName) !== digest) return;
    const existed = plugins.has(pluginName);
    const prevDigest = plugins.get(pluginName)?.digest;
    if (existed && prevDigest === digest) return;
    const prevRoute = state.activeRoute;
    if (existed) disposePlugin(pluginName);

    const disposers: Array<() => void> = [];
    const rec: PluginRecord = { name: pluginName, digest, disposers };
    plugins.set(pluginName, rec);

    // A facet may register after an await: it still owns what it adds, and once disposed it adds nothing.
    const owned = <A extends unknown[]>(register: (...args: A) => () => void) => (...args: A): (() => void) => {
      if (plugins.get(pluginName) !== rec) return () => {};
      const outerName = currentPluginName;
      const outerDisposers = currentPluginDisposers;
      currentPluginName = pluginName;
      currentPluginDisposers = disposers;
      try {
        return register(...args);
      } finally {
        currentPluginName = outerName;
        currentPluginDisposers = outerDisposers;
      }
    };
    const registrars = {
      registerView: owned(registerView),
      registerTheme: owned(registerTheme),
      registerToolCard: owned(registerToolCard),
      registerPaletteAction: owned(registerPaletteAction),
      registerShortcutHelp: owned(registerShortcutHelp),
      registerChromeToolbarItem: owned(registerChromeToolbarItem),
      registerCodingInspectorTab: owned(registerCodingInspectorTab),
      registerSessionSidebarExt: owned(registerSessionSidebarExt),
      registerComposerExt: owned(registerComposerExt),
      registerTranscriptHeaderExt: owned(registerTranscriptHeaderExt),
      registerSkin: owned(registerSkin),
    };

    const mod: { exports: any } = { exports: {} };
    let forLibrary = false;
    const reqShim = (specifier: string) => {
      if (
        specifier === "@pig-roam/app/v1" ||
        specifier === "@pig-roam/app/v1/web"
      ) {
        return { ...roamWebAPI, ...registrars };
      }
      // A plugin written for upstream's page: the plugin library answers its imports and runs it.
      forLibrary = true;
      throw new Error("Unsupported browser module: " + specifier);
    };

    const prevName = currentPluginName;
    const prevDisposers = currentPluginDisposers;
    currentPluginName = pluginName;
    currentPluginDisposers = disposers;
    try {
      if (typeof factory === "function") {
        factory(reqShim, mod, mod.exports);
      }
      const exported = mod.exports?.default ?? mod.exports;
      const host: FacetHost = {
        shell,
        ...registrars,
        onDispose(fn: () => void) {
          if (plugins.get(pluginName) === rec) disposers.push(fn);
          else fn();
        },
      };
      let ret: unknown;
      if (exported && typeof exported.setup === "function") {
        ret = exported.setup(host);
      } else if (typeof exported === "function") {
        ret = exported(host);
      }
      if (typeof ret === "function") disposers.push(ret);
    } catch (err) {
      if (forLibrary) {
        for (const d of disposers.splice(0)) d();
        libraryPlugins.set(pluginName, { plugin: pluginName, digest, run: factory });
        disposers.push(() => { libraryPlugins.delete(pluginName); void syncPluginLibrary(); });
        void syncPluginLibrary();
      } else {
        console.error("[pig-roam] failed to load web plugin", pluginName, err);
      }
    } finally {
      currentPluginName = prevName;
      currentPluginDisposers = prevDisposers;
    }

    const nextCount = existed ? shell.hotReloadCount + 1 : shell.hotReloadCount;
    shell.hotReloadCount = nextCount;
    // Reloading the active skin's plugin keeps the skin page that was open.
    const skinRoutes = state.activeSkin ? skins.get(state.activeSkin)?.routes : undefined;
    setState({
      hotReloadCount: nextCount,
      loadedPlugins: Array.from(plugins.keys()).sort(),
      ...(existed && skinRoutes?.some((r) => r.id === prevRoute) ? { activeRoute: prevRoute } : {}),
    });
  }

  // Plugins written for upstream's page, by name, and the library that runs them: loaded with the first one, never without.
  const libraryPlugins = new Map<string, { plugin: string; digest: string; run: any }>();
  const lentPlaces = new Set<{ el: HTMLElement; place: PluginPlace; end?: () => void }>();
  let library: Promise<any> | null = null;
  let runningLibrary: any = null;
  let librarySync: Promise<void> = Promise.resolve();
  let libraryStyle: HTMLLinkElement | null = null;
  let libraryHolder: HTMLElement | null = null;
  let clearLibraryActions: (() => void) | null = null;

  function removePluginLibraryDOM() {
    clearLibraryActions?.();
    clearLibraryActions = null;
    for (const lent of lentPlaces) lent.end = undefined;
    libraryStyle?.remove();
    libraryStyle = null;
    libraryHolder?.remove();
    libraryHolder = null;
    document.getElementById("pig-roam-plugins")?.remove();
  }

  function startPluginLibrary(): Promise<any> {
    if (!libraryStyle || !libraryStyle.isConnected) {
      const style = document.createElement("link");
      style.rel = "stylesheet";
      style.href = "/_p4/plugin-library/style.css";
      document.head.prepend(style);
      libraryStyle = style;
    }
    return loadScriptTag("/_p4/plugin-library/library.js").then(async () => {
      let holder = libraryHolder && libraryHolder.isConnected ? libraryHolder : document.getElementById("pig-roam-plugins");
      if (!holder) {
        holder = document.createElement("div");
        holder.id = "pig-roam-plugins";
        document.body.append(holder);
      }
      libraryHolder = holder;
      let actions: Array<() => void> = [];
      clearLibraryActions = () => {
        for (const end of actions.splice(0)) end();
      };
      const token = () => readSignInToken();
      const closedSocket = () => ({
        readyState: 3,
        addEventListener() {},
        removeEventListener() {},
        send() {},
        close() {},
      });
      runningLibrary = await (globalThis as any).pigRoamPluginLibrary.start(holder, {
        connect: () => state.isOwner === false
          ? closedSocket()
          : new WebSocket(location.origin.replace(/^http/, "ws") + "/chord", ["p4", "p4.token." + token()]),
        signedIn: async () => {
          if (state.isOwner === false) return false;
          const probe = await fetch("/_pig-roam/signed-in").catch(() => undefined);
          return Boolean(probe && probe.status !== 401 && probe.headers?.get("X-Pig-Roam-Access") !== "shared") && state.isOwner !== false;
        },
        failed: (plugin: string, message: string) => {
          console.error("[pig-roam] plugin " + plugin + " failed in the page:", message);
        },
        commands: (ready: Array<{ id: string; title: string; keys: string[]; run: () => void }>) => {
          for (const end of actions.splice(0)) end();
          actions = ready.map((c) => registerPaletteAction({ id: c.id, label: c.title, category: "Plugins", shortcut: c.keys[0], run: c.run }));
        },
      });
      for (const lent of lentPlaces) lent.end = runningLibrary.place(lent.el, lent.place);
      return runningLibrary;
    });
  }

  // One after another, each with the plugins on at its turn: a replaced plugin leaves and joins in one step.
  function syncPluginLibrary(): Promise<void> {
    librarySync = librarySync.then(async () => {
      if (!library && libraryPlugins.size === 0) {
        removePluginLibraryDOM();
        return;
      }
      library ??= startPluginLibrary();
      try {
        const running = await library;
        if (libraryPlugins.size === 0) {
          try {
            await running?.stop?.();
          } finally {
            runningLibrary = null;
            library = null;
            removePluginLibraryDOM();
          }
          return;
        }
        await running.sync(Array.from(libraryPlugins.values()));
      } catch (err) {
        console.error("[pig-roam] the plugin library did not start:", err);
        if (!runningLibrary) {
          library = null;
          if (libraryPlugins.size === 0) removePluginLibraryDOM();
        }
      }
    });
    return librarySync;
  }

  /** Lends an element of the page to those plugins until the returned end. */
  function lendPluginPlace(el: HTMLElement, place: PluginPlace): () => void {
    const lent: { el: HTMLElement; place: PluginPlace; end?: () => void } = { el, place };
    lentPlaces.add(lent);
    if (runningLibrary) lent.end = runningLibrary.place(el, place);
    return () => {
      if (!lentPlaces.delete(lent)) return;
      lent.end?.();
    };
  }

  // Overlapping syncs that want the same script share its one request.
  function loadScriptTag(url: string): Promise<void> {
    const loading = scriptLoads.get(url);
    if (loading) return loading;
    const load = new Promise<void>((resolve, reject) => {
      const s = document.createElement("script");
      s.src = url;
      s.async = true;
      s.onload = () => { s.remove(); resolve(); };
      s.onerror = () => { s.remove(); reject(new Error("failed to load " + url)); };
      document.head.appendChild(s);
    }).finally(() => { scriptLoads.delete(url); });
    scriptLoads.set(url, load);
    return load;
  }

  function syncPluginCSS(entry: WebScriptEntry) {
    if (!entry.css) {
      removePluginCSS(entry.name);
      return;
    }
    const links = knownStyles.get(entry.name) ?? [];
    const existing = links.at(-1);
    if (existing && existing.getAttribute("href") === entry.css) return;
    const link = document.createElement("link");
    link.rel = "stylesheet";
    link.href = entry.css;
    link.setAttribute("data-pig-roam-plugin-css", entry.name);
    // The sheets it replaces stay until it has loaded, so the plugin is never unstyled in between.
    link.addEventListener("load", () => {
      for (const old of links.splice(0, links.indexOf(link))) old.remove();
    });
    if (existing) existing.after(link);
    else document.head.appendChild(link);
    links.push(link);
    knownStyles.set(entry.name, links);
  }

  function removePluginCSS(name: string) {
    for (const link of knownStyles.get(name)?.splice(0) ?? []) link.remove();
    knownStyles.delete(name);
  }

  // Whether a runtime answer numbered (by ++scriptAnswers) when it was asked for is newer than the last one taken.
  function takeScriptAnswer(asked: number): boolean {
    if (asked <= scriptAnswerTaken) return false;
    scriptAnswerTaken = asked;
    return true;
  }

  function syncWebScripts(set?: WebScriptSet | null): Promise<void> {
    if (!set || !Array.isArray(set.plugins)) return Promise.resolve();
    scriptSync = runScriptSync(set, ++scriptSyncs);
    return scriptSync;
  }

  async function runScriptSync(set: WebScriptSet, sync: number): Promise<void> {
    const activeNames = new Set(set.plugins.map((p) => p.name));
    wantedScripts = new Map(set.plugins.map((p) => [p.name, p.digest]));
    let removedAny = false;
    for (const name of Array.from(knownStyles.keys())) {
      if (!activeNames.has(name)) removePluginCSS(name);
    }
    for (const name of Array.from(plugins.keys())) {
      if (!activeNames.has(name)) {
        disposePlugin(name);
        removedAny = true;
      }
    }
    if (removedAny) {
      shell.hotReloadCount += 1;
      setState({
        hotReloadCount: shell.hotReloadCount,
        loadedPlugins: Array.from(plugins.keys()).sort(),
      });
    }
    for (const entry of set.plugins) {
      // Superseded: whoever waits for this sync waits for the newest one.
      if (sync !== scriptSyncs) return scriptSync;
      syncPluginCSS(entry);
      const loaded = plugins.get(entry.name);
      if (!loaded || loaded.digest !== entry.digest) {
        try {
          await loadScriptTag(entry.url);
        } catch (err) {
          console.error("[pig-roam] hot reload script error:", entry.name, err);
        }
      }
    }
  }

  async function refreshDurableConversations(): Promise<DurableConversation[]> {
    try {
      const res = await apiFetch<any>("/api/durable/conversations");
      const list: DurableConversation[] = Array.isArray(res?.conversations) ? res.conversations : [];
      setState({ durableConversations: list });
      return list;
    } catch (err) {
      console.error("[pig-roam] refreshDurableConversations failed:", err);
      return state.durableConversations;
    }
  }

  function computeThinkingState(
    harnesses: HarnessInfo[],
    models: ModelInfo[],
    activeHarnessId: string,
    activeModelId: string,
    preferredLevel?: string
  ): { thinkingLevels?: string[]; thinkingLevel?: string } {
    const h = harnesses.find((item) => item.id === activeHarnessId);
    const rawLevels = Array.isArray(h?.thinkingLevels) ? h!.thinkingLevels.filter(Boolean) : [];
    if (rawLevels.length === 0) {
      return { thinkingLevels: undefined, thinkingLevel: undefined };
    }
    const m = models.find((item) => item.id === activeModelId);
    if (m && m.thinking === false) {
      return { thinkingLevels: undefined, thinkingLevel: undefined };
    }
    const wanted = (preferredLevel || state.thinkingLevel || "").trim().toLowerCase();
    const matched = rawLevels.find((l) => l.toLowerCase() === wanted);
    return {
      thinkingLevels: rawLevels,
      thinkingLevel: matched || rawLevels[0],
    };
  }

  // A chat runs on its own model. defaultModel is what a new one starts with; pickedModel is what the person chose for
  // the one that is not made yet. modelPicks counts picks and their saving, so that an older answer undoes neither.
  let defaultModel = "";
  let pickedModel = "";
  let modelPicks = 0;
  let lastThinking: string | undefined;
  function modelOf(conv?: { model?: string } | null) {
    const activeModel = conv?.model || pickedModel || defaultModel;
    // A model without thinking levels has none to show; the next chat gets the last one back.
    lastThinking = state.thinkingLevel || lastThinking;
    return { activeModel, ...computeThinkingState(state.harnesses, state.models, state.activeHarness, activeModel, lastThinking) };
  }

  let refreshes = 0;
  let refreshing: Promise<void> = Promise.resolve();
  function refreshData(): Promise<void> {
    refreshing = runRefresh(++refreshes);
    return refreshing;
  }

  // These two gate what the person may do and sees, so they do not wait for the slower lists.
  async function refreshPersonal(refresh: number) {
    // A slow refresh must not undo a preference changed since it started, nor apply another chat's permissions.
    const writesAtRefresh = preferenceWrites;
    const requestedConversation = state.activeDurableId;
    const [prefsRes, permsRes] = await Promise.all([
      writesAtRefresh.then(readPreferences).catch(() => null),
      apiFetch<any>("/api/session/permissions" + (requestedConversation ? "?conversationId=" + encodeURIComponent(requestedConversation) : "")).catch(() => null),
    ]);
    if (refresh !== refreshes) return;
    const patch: Partial<ShellState> = {};
    if (writesAtRefresh === preferenceWrites && prefsRes && typeof prefsRes.version === "number") {
      patch.preferences = prefsRes;
      if (prefsRes.density === "compact" || prefsRes.density === "comfortable") {
        document.documentElement.setAttribute("data-density", prefsRes.density);
      }
      // Once: a change made elsewhere shows at the next load, not in the middle of work here.
      if (!localeRead) followLocale(prefsRes.locale);
      localeRead = true;
    }
    if (state.activeDurableId === requestedConversation && permsRes && typeof permsRes.canSend === "boolean") {
      patch.canSend = permsRes.canSend;
      if (typeof permsRes.isOwner === "boolean") patch.isOwner = permsRes.isOwner;
    }
    if (Object.keys(patch).length > 0) setState(patch);
  }

  async function runRefresh(refresh: number): Promise<void> {
    try {
      const personal = refreshPersonal(refresh);
      watchChat();
      if (state.isOwner === false) {
        await Promise.all([personal, refreshDurableConversations().catch(() => [])]);
        return;
      }
      const scriptAnswer = ++scriptAnswers;
      const picks = modelPicks;
      const fetchBounded = <T,>(path: string, timeoutMs = 8000): Promise<T | null> => {
        if (typeof AbortController === "undefined") {
          return apiFetch<T>(path).catch(() => null);
        }
        const ctrl = new AbortController();
        const timer = setTimeout(() => ctrl.abort(), timeoutMs);
        return apiFetch<T>(path, { signal: ctrl.signal })
          .catch(() => null)
          .finally(() => clearTimeout(timer));
      };
      const [rt, fl, sess, mdl, dur, prov] = await Promise.all([
        fetchBounded<any>("/api/runtime"),
        fetchBounded<any>("/api/fleet"),
        fetchBounded<any>("/api/sessions"),
        fetchBounded<any>("/api/models"),
        fetchBounded<any>("/api/durable/conversations"),
        fetchBounded<any>("/api/providers"),
      ]);
      // Superseded: whoever waits for this refresh waits for the newest one.
      if (refresh !== refreshes) return refreshing;
      const harnesses = Array.isArray(fl?.harnesses) ? fl.harnesses : state.harnesses;
      if (Array.isArray(fl?.harnesses)) {
        harnessesLoaded = true;
      }
      let activeHarness = state.activeHarness;
      let missingHarness: string | null = state.missingHarness;
      const activeSkinObj = state.activeSkin ? skins.get(state.activeSkin) : undefined;
      if (activeSkinObj && activeSkinObj.harnessId) {
        const hRes = resolveSkinHarness(activeSkinObj, harnesses, harnessesLoaded);
        missingHarness = hRes.missingHarness;
        if (hRes.activeHarness) {
          activeHarness = hRes.activeHarness;
        }
      }
      if (harnesses.length > 0 && !harnesses.some((h: any) => h.id === activeHarness)) {
        const pig = harnesses.find((h: any) => h.id === "pig");
        activeHarness = pig ? pig.id : harnesses[0].id;
      }
      const models: ModelInfo[] = Array.isArray(mdl?.models) ? mdl.models : state.models;
      if (typeof mdl?.defaultModel === "string") defaultModel = mdl.defaultModel;
      const open = Array.isArray(dur?.conversations) ? dur.conversations.find((c: any) => c.id === state.activeDurableId) : undefined;
      const activeModel = picks === modelPicks ? open?.model || pickedModel || defaultModel : state.activeModel;
      const preferredThinking =
        state.thinkingLevel ||
        lastThinking ||
        (typeof prov?.defaultThinking === "string" ? prov.defaultThinking : "");
      const thinkingState = computeThinkingState(harnesses, models, activeHarness, activeModel, preferredThinking);
      const cwd = state.cwd || rt?.cwd || "";
      const flatSessions: SessionInfo[] = Array.isArray(sess?.sessions)
        ? sess.sessions
        : Array.isArray(sess?.groups)
          ? sess.groups.flatMap((g: any) => Array.isArray(g?.sessions) ? g.sessions : [])
          : state.sessions;
      const durableConversations: DurableConversation[] = Array.isArray(dur?.conversations)
        ? dur.conversations
        : state.durableConversations;
      setState({
        runtime: rt ?? state.runtime,
        harnesses,
        activeHarness,
        missingHarness,
        models,
        activeModel,
        thinkingLevels: thinkingState.thinkingLevels,
        thinkingLevel: thinkingState.thinkingLevel,
        cwd,
        sessions: flatSessions,
        durableConversations,
      });
      if (rt?.webScripts) {
        if (takeScriptAnswer(scriptAnswer)) await syncWebScripts(rt.webScripts);
        const postSkin = (state.activeSkin ? skins.get(state.activeSkin) : undefined) || (desiredSkinId ? skins.get(desiredSkinId) : undefined);
        if (postSkin && postSkin.harnessId && harnessesLoaded) {
          const hRes = resolveSkinHarness(postSkin, state.harnesses, true);
          const patch: Partial<ShellState> = { missingHarness: hRes.missingHarness };
          if (hRes.activeHarness) {
            patch.activeHarness = hRes.activeHarness;
            const ts = computeThinkingState(state.harnesses, state.models, hRes.activeHarness, state.activeModel, state.thinkingLevel);
            patch.thinkingLevels = ts.thinkingLevels;
            patch.thinkingLevel = ts.thinkingLevel;
          }
          setState(patch);
        }
      }
      const [filesRes, promptRes, diffRes, mcpRes, skillsRes, runsRes, sysRes] = await Promise.all([
        apiFetch<any>("/api/workspace/files" + (cwd ? "?cwd=" + encodeURIComponent(cwd) : "")).catch(() => null),
        apiFetch<any>("/api/workspace/prompt-sources" + (cwd ? "?cwd=" + encodeURIComponent(cwd) : "")).catch(() => null),
        apiFetch<any>("/api/workspace/diff" + (cwd ? "?cwd=" + encodeURIComponent(cwd) : "")).catch(() => null),
        apiFetch<any>("/api/mcp/servers" + (cwd ? "?cwd=" + encodeURIComponent(cwd) : "")).catch(() => null),
        apiFetch<any>("/api/skills" + (cwd ? "?cwd=" + encodeURIComponent(cwd) : "")).catch(() => null),
        apiFetch<any>("/api/runs").catch(() => null),
        apiFetch<any>("/api/system/resources").catch(() => null),
        personal,
      ]);
      if (refresh !== refreshes) return refreshing;
      setState({
        // The person may have moved to another folder since: these answers are about the one asked for.
        ...(state.cwd === cwd ? {
          workspaceFiles: Array.isArray(filesRes?.files) ? filesRes.files : state.workspaceFiles,
          cwd: filesRes?.cwd || state.cwd,
          ...(promptRes && Array.isArray(promptRes.agentsFiles) ? { promptSources: promptRes } : {}),
          gitDiff: typeof diffRes?.diff === "string" ? diffRes.diff : state.gitDiff,
          ...(Array.isArray(mcpRes?.servers) ? { mcpServers: mcpRes.servers } : {}),
          ...(Array.isArray(skillsRes?.skills) ? { skills: skillsRes.skills } : {}),
        } : {}),
        ...(Array.isArray(runsRes?.backgroundJobs) ? { backgroundJobs: runsRes.backgroundJobs } : {}),
        ...(sysRes && typeof sysRes.numCPU === "number" ? { systemResources: sysRes } : {}),
      });
    } catch (err) {
      console.error("[pig-roam] refreshData failed:", err);
    }
  }

  // Looks for plugins applied elsewhere (the "pig-roam apply" command), one question at a time and only in a shown tab.
  let checkingScripts = false;
  async function checkWebScripts() {
    if (checkingScripts || document.hidden || state.isOwner === false) return;
    checkingScripts = true;
    const scriptAnswer = ++scriptAnswers;
    try {
      const rt = await apiFetch<any>("/api/runtime", { signal: AbortSignal.timeout(30_000) });
      if (rt?.webScripts && takeScriptAnswer(scriptAnswer)) void syncWebScripts(rt.webScripts);
    } catch {
      // The next check asks again.
    } finally {
      checkingScripts = false;
    }
  }

  async function applyPlugins() {
    setState({ applying: true, lastApplyMessage: "Applying plugins (server → session → web)..." });
    try {
      const res = await apiFetch<any>("/api/plugins/apply", { method: "POST" });
      // Numbered as it arrives: the apply answers with the set it just published.
      if (res?.webScripts && takeScriptAnswer(++scriptAnswers)) {
        await syncWebScripts(res.webScripts);
      }
      const scriptAnswer = ++scriptAnswers;
      const rt = await apiFetch<any>("/api/runtime").catch(() => null);
      if (rt?.webScripts && takeScriptAnswer(scriptAnswer)) {
        await syncWebScripts(rt.webScripts);
      }
      const steps: string[] = Array.isArray(res?.steps) ? res.steps.map(String) : [];
      const stepSummary = steps.length > 0 ? (" (" + steps.join(" → ") + ")") : "";
      setState({
        applying: false,
        runtime: rt ?? state.runtime,
        lastApplySteps: steps,
        lastApplyMessage: res?.ok ? ("Applied #" + res.applyCount + stepSummary) : (res?.error || "Apply failed"),
      });
      return res;
    } catch (err: any) {
      setState({ applying: false, lastApplyMessage: err?.message || "Apply failed" });
      throw err;
    }
  }

  async function sendPrompt(prompt: string, opts?: { harness?: string; cwd?: string; sessionPath?: string; model?: string; thinkingLevel?: string; durableConversationId?: string; interactive?: boolean; attachments?: Array<{ id?: string; name?: string; path?: string; mime?: string }>; contextSnippets?: Array<{ path: string; startLine?: number; endLine?: number; text: string }>; quote?: { messageId?: string; text: string }; rejectOnFailure?: boolean }) {
    const text = (prompt || "").trim();
    if (!text || state.streaming || state.canSend === false) {
      if (opts?.rejectOnFailure) throw new Error("Cannot send this prompt right now.");
      return;
    }
    const saving = opts?.durableConversationId === undefined && !opts?.sessionPath ? ensureConversation() : null;
    if (saving) {
      await saving;
      if (state.streaming) {
        if (opts?.rejectOnFailure) throw new Error("Cannot send this prompt right now.");
        return;
      }
    }
    const harness = opts?.harness || state.activeHarness || "pig";
    const model = opts?.model !== undefined ? opts.model : state.activeModel;
    const durableConversationId = opts?.durableConversationId !== undefined
      ? opts.durableConversationId
      : (state.activeDurableId || "");
    const userMsg: ChatMessage = {
      id: "u-" + Date.now(),
      role: "user",
      content: sentText(text, opts),
      harness,
      timestamp: new Date().toISOString(),
    };
    const asstId = "a-" + (Date.now() + 1);
    const asstMsg: ChatMessage = {
      id: asstId,
      role: "assistant",
      content: "",
      harness,
      timestamp: new Date().toISOString(),
      streaming: true,
    };
    setState({
      streaming: true,
      activeRoute: "coding",
      messages: [...state.messages, userMsg, asstMsg],
    });

    const sessionPath = opts?.sessionPath || state.activeSessionPath || "";
    const mine = { id: state.activeSessionId, first: userMsg.id, answer: asstId, done: false, saved: Boolean(durableConversationId), joinable: Boolean(durableConversationId || sessionPath), messages: [userMsg, asstMsg] };
    await followRun(mine, (signal) => authFetch("/api/chat/stream", {
      method: "POST",
      signal,
      body: JSON.stringify({
        harness,
        prompt: text,
        cwd: opts?.cwd || state.cwd,
        sessionPath,
        model: model || "",
        thinkingLevel: opts?.thinkingLevel !== undefined ? opts.thinkingLevel : (state.thinkingLevel || ""),
        durableConversationId: durableConversationId || "",
        interactive: Boolean(opts?.interactive),
        attachments: Array.isArray(opts?.attachments) ? opts!.attachments : undefined,
        contextSnippets: Array.isArray(opts?.contextSnippets) ? opts!.contextSnippets : undefined,
        quote: opts?.quote || undefined,
      }),
    }, { "Content-Type": "application/json" }), opts);
  }

  const askRun = (runId: string) => (signal: AbortSignal) =>
    authFetch("/api/chat/stream?runId=" + encodeURIComponent(runId), { signal });

  // Shows a run as it is streamed, and the one after it when a message waited for it.
  async function followRun(mine: NonNullable<typeof live>, ask: (signal: AbortSignal) => Promise<Response>, opts: { rejectOnFailure?: boolean; joined?: boolean; before?: ChatMessage } = {}, cuts = 0): Promise<void> {
    const run = ++runs;
    const asstId = mine.answer;
    const harness = mine.messages[mine.messages.length - 1].harness;
    live = mine;
    let runId = "";
    // The run said how it ended. A stream that breaks before that was cut, and the run goes on.
    let over = false;
    let cut = false;
    let missed = false;
    let failure: unknown;
    let next: { runId: string; entryId?: string; message: string; harness?: string } | null = null;
    const update = (change: (prev: ShellState) => Partial<ShellState>) => changeRun(mine, change);
    // The next text after a request's end is a stretch of its own.
    let ended = false;
    const written = (m: ChatMessage, kind: "text" | "thinking", text: string): ChatPart[] => {
      const parts = m.parts ?? [];
      const last = parts[parts.length - 1];
      if (ended || last?.kind !== kind) return [...parts, { kind, text }];
      return [...parts.slice(0, -1), { kind, text: last.text + text }];
    };
    const controller = new AbortController();
    abortController = controller;
    try {
      const res = await ask(controller.signal);
      runId = res.headers.get("X-Pig-Roam-Run-ID") || "";
      if (stoppedEarly.has(run)) {
        // The server's run outlives its request, so ending the request is not enough.
        controller.abort();
        if (runId) await postStop(runId);
        return;
      }
      if (runId) followed.add(runId);
      if (runId && run === runs) setState({ activeRunId: runId });
      if (!res.ok || !res.body) {
        // Nothing was sent, and the run asked for is over: its answer is saved.
        missed = res.status === 404 && opts.joined === true && mine.saved;
        // Only the page has what a run in a session file said before the connection broke.
        const before = opts.before;
        if (before && !mine.saved) {
          update((prev) => ({ messages: prev.messages.map((m) => (m.id === asstId ? before : m)) }));
          throw new Error("The connection to this run was lost.");
        }
        throw new Error("Stream HTTP " + res.status);
      }
      const reader = res.body.getReader();
      const decoder = new TextDecoder();
      let buf = "";
      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        buf += decoder.decode(value, { stream: true });
        const parts = buf.split("\n\n");
        buf = parts.pop() || "";
        for (const frame of parts) {
          const dataLine = frame.split("\n").find((l) => l.startsWith("data:"));
          if (!dataLine) continue;
          try {
            const ev = JSON.parse(dataLine.slice(5).trim());
            if (ev.type === "interactive_request" && ev.request && ev.request.id) {
              const reqItem: PendingRequest = ev.request;
              setState((prev) => ({
                pendingRequests: [...prev.pendingRequests.filter((p) => p.id !== reqItem.id), reqItem],
              }));
              window.dispatchEvent(new CustomEvent("pig-roam:interactive-request", { detail: reqItem }));
              continue;
            }
            if (ev.type === "interactive_resolved" && ev.requestId) {
              const rid = String(ev.requestId);
              setState((prev) => ({
                pendingRequests: prev.pendingRequests.filter((p) => p.id !== rid),
              }));
              window.dispatchEvent(new CustomEvent("pig-roam:interactive-resolved", { detail: { id: rid } }));
              continue;
            }
            if (ev.type === "thinking_delta" && ev.text) {
              update((prev) => ({
                messages: prev.messages.map((m) =>
                  m.id === asstId ? { ...triedAgain(m), thinking: (m.thinking || "") + String(ev.text), parts: written(m, "thinking", String(ev.text)) } : m
                ),
              }));
              ended = false;
              continue;
            }
            if (ev.type === "tool_start") {
              const tc: ToolCallItem = {
                id: ev.toolId || undefined,
                name: String(ev.toolName || "tool"),
                input: ev.args ? String(ev.args) : "",
                inputParts: Array.isArray(ev.inputParts) ? ev.inputParts : undefined,
                status: "running",
                metadata: ev.metadata || undefined,
                childSessionId: ev.childSessionId || undefined,
                startedAt: typeof ev.startedAt === "string" && ev.startedAt ? ev.startedAt : undefined,
              };
              update((prev) => ({
                ...(Array.isArray(ev.todos) ? { todos: ev.todos } : {}),
                messages: prev.messages.map((m) =>
                  m.id === asstId
                    ? { ...triedAgain(m), toolCalls: [...(m.toolCalls || []), tc], parts: [...(m.parts || []), { kind: "tool", tool: m.toolCalls?.length ?? 0 }] }
                    : m
                ),
              }));
              continue;
            }
            if (ev.type === "tool_end") {
              update((prev) => ({
                ...(Array.isArray(ev.todos) ? { todos: ev.todos } : {}),
                messages: prev.messages.map((m) => {
                  if (m.id !== asstId) return m;
                  const list = [...(m.toolCalls || [])];
                  const idx = ev.toolId ? list.findIndex((t) => t.id === ev.toolId) : list.length - 1;
                  const updated: ToolCallItem = {
                    ...(idx >= 0 ? list[idx] : { name: String(ev.toolName || "tool") }),
                    id: ev.toolId || (idx >= 0 ? list[idx].id : undefined),
                    output: ev.result ? String(ev.result) : "",
                    outputParts: Array.isArray(ev.outputParts) ? ev.outputParts : undefined,
                    details: ev.details || undefined,
                    status: ev.isError ? "error" : "done",
                    metadata: ev.metadata || (idx >= 0 ? list[idx].metadata : undefined),
                    diffStats: ev.diffStats || undefined,
                    diagnostics: Array.isArray(ev.diagnostics) ? ev.diagnostics : undefined,
                    childSessionId: ev.childSessionId || (idx >= 0 ? list[idx].childSessionId : undefined),
                    endedAt: typeof ev.endedAt === "string" && ev.endedAt ? ev.endedAt : undefined,
                  };
                  if (idx >= 0) list[idx] = updated;
                  else list.push(updated);
                  return { ...m, toolCalls: list, parts: idx >= 0 ? m.parts : [...(m.parts || []), { kind: "tool", tool: list.length - 1 }] };
                }),
              }));
              continue;
            }
            if (ev.type === "todos_update" && Array.isArray(ev.todos)) {
              update(() => ({ todos: ev.todos }));
              continue;
            }
            if (ev.type === "context_usage" && ev.contextUsage && typeof ev.contextUsage.window === "number" && ev.contextUsage.window > 0) {
              update(() => ({ contextUsage: { used: Number(ev.contextUsage.used || 0), window: Number(ev.contextUsage.window) } }));
              continue;
            }
            if (ev.type === "message_end") {
              ended = true;
              update((prev) => {
                let nextSessionTokens = prev.sessionTokens;
                if (ev.tokens && typeof ev.tokens === "object") {
                  const cur = prev.sessionTokens || {};
                  const nextIn = (cur.input || 0) + (Number(ev.tokens.input) || 0);
                  const nextOut = (cur.output || 0) + (Number(ev.tokens.output) || 0);
                  const nextCR = (cur.cacheRead || 0) + (Number(ev.tokens.cacheRead) || 0);
                  const nextCW = (cur.cacheWrite || 0) + (Number(ev.tokens.cacheWrite) || 0);
                  nextSessionTokens = {
                    input: nextIn,
                    output: nextOut,
                    cacheRead: nextCR,
                    cacheWrite: nextCW,
                    uncachedInput: nextIn,
                    totalPromptTokens: nextIn + nextCR + nextCW,
                  };
                }
                const dm = typeof ev.decodeMs === "number" ? ev.decodeMs : undefined;
                const tpsVal = typeof ev.tps === "number" ? ev.tps : undefined;
                let cacheHitRate: number | undefined = prev.telemetry?.cacheHitRate;
                if (ev.tokens && typeof ev.tokens === "object") {
                  const uncached = typeof ev.tokens.uncachedInput === "number" ? ev.tokens.uncachedInput : Number(ev.tokens.input || 0);
                  const cr = Number(ev.tokens.cacheRead || 0);
                  const denom = uncached + cr;
                  if (denom > 0) {
                    cacheHitRate = cr / denom;
                  }
                }
                const nextTelemetry =
                  dm !== undefined || tpsVal !== undefined || cacheHitRate !== undefined
                    ? {
                        ...(prev.telemetry || {}),
                        ...(dm !== undefined ? { decodeMs: dm } : {}),
                        ...(tpsVal !== undefined ? { tps: tpsVal } : {}),
                        ...(cacheHitRate !== undefined ? { cacheHitRate } : {}),
                      }
                    : prev.telemetry;
                return {
                  contextUsage:
                    ev.contextUsage && typeof ev.contextUsage.window === "number" && ev.contextUsage.window > 0
                      ? { used: Number(ev.contextUsage.used || 0), window: Number(ev.contextUsage.window) }
                      : prev.contextUsage,
                  sessionTokens: nextSessionTokens,
                  telemetry: nextTelemetry,
                  messages: prev.messages.map((m) =>
                    m.id === asstId
                      ? {
                          ...m,
                          kind: ev.entryKind || m.kind || "assistant",
                          tokens: ev.tokens || m.tokens,
                          spent: ev.tokens
                            ? {
                                input: (m.spent?.input || 0) + (Number(ev.tokens.input) || 0),
                                output: (m.spent?.output || 0) + (Number(ev.tokens.output) || 0),
                                cacheRead: (m.spent?.cacheRead || 0) + (Number(ev.tokens.cacheRead) || 0),
                                cacheWrite: (m.spent?.cacheWrite || 0) + (Number(ev.tokens.cacheWrite) || 0),
                                ...(ev.tokens.cost || m.spent?.cost ? { cost: {
                                      input: (m.spent?.cost?.input || 0) + (Number(ev.tokens.cost?.input) || 0),
                                      output: (m.spent?.cost?.output || 0) + (Number(ev.tokens.cost?.output) || 0),
                                      cacheRead: (m.spent?.cost?.cacheRead || 0) + (Number(ev.tokens.cost?.cacheRead) || 0),
                                      cacheWrite: (m.spent?.cost?.cacheWrite || 0) + (Number(ev.tokens.cost?.cacheWrite) || 0),
                                      total: (m.cost || 0) + (Number(ev.cost) || 0),
                                    } } : {}),
                              }
                            : m.spent,
                          cost: typeof ev.cost === "number" ? (m.cost || 0) + ev.cost : m.cost,
                          durationMs: typeof ev.durationMs === "number" ? ev.durationMs : m.durationMs,
                          decodeMs: dm !== undefined ? dm : m.decodeMs,
                          tps: tpsVal !== undefined ? tpsVal : m.tps,
                        }
                      : m
                  ),
                };
              });
              continue;
            }
            if (ev.type === "retry" && ev.retry) {
              update((prev) => ({
                messages: prev.messages.map((m) =>
                  m.id === asstId
                    ? { ...m, kind: "retry", retry: ev.retry, parts: [...(m.parts || []), { kind: "failed", text: String(ev.retry.message || "") }] }
                    : m
                ),
              }));
              continue;
            }
            if (ev.type === "compaction_queued") {
              update(() => ({ compactionState: "queued" }));
              continue;
            }
            if (ev.type === "compaction_start") {
              update(() => ({ compactionState: "running" }));
              continue;
            }
            if (ev.type === "compaction" || ev.type === "notice") {
              const noticeMsg: ChatMessage = {
                id: ev.type + "-" + Date.now(),
                kind: ev.type,
                role: "system",
                content: String(ev.text || ""),
                harness,
                timestamp: new Date().toISOString(),
              };
              update((prev) => ({
                ...(ev.type === "compaction" ? { compactionState: "idle" as const } : {}),
                messages: [...prev.messages, noticeMsg],
              }));
              continue;
            }
            if (ev.type === "queue") {
              showQueue(mine.id, ev);
              continue;
            }
            if (ev.type === "next" && ev.runId) {
              next = ev;
              continue;
            }
            if (ev.type === "done") {
              over = true;
              if (ev.error === "cancelled") markStopped(mine);
              continue;
            }
            const deltaText = ev.text ?? ev.delta ?? ev.content ?? ev.error ?? "";
            if (deltaText) {
              update((prev) => ({
                messages: prev.messages.map((m) =>
                  m.id === asstId
                    ? {
                        ...triedAgain(m),
                        ...(ev.type === "error"
                          ? { kind: "error" as const, error: String(deltaText) }
                          : { parts: written(m, "text", String(deltaText)) }),
                        content: m.content + String(deltaText),
                      }
                    : m
                ),
              }));
              ended = false;
            }
          } catch (_) {}
        }
      }
    } catch (err: any) {
      if (err?.name === "AbortError") next = null;
      else if (runId && !over && canRejoin(mine, run, cuts)) cut = true;
      else if (!missed) {
        // The transcript owns its draft, and takes the message back only when no run has it: a run the server started
        // keeps its message in the chat, however it ends. Legacy fire-and-forget skins only consume the error row, so do
        // not reject their promises.
        if (opts?.rejectOnFailure && !runId) {
          update((prev) => ({
            messages: prev.messages.filter((m) => m.id !== mine.first && m.id !== asstId),
          }));
          failure = err;
        } else {
          update((prev) => ({
            messages: prev.messages.map((m) =>
              m.id === asstId
                ? { ...m, kind: "error", error: m.error || String(err?.message || err), content: m.content || ("Error: " + (err?.message || err)) }
                : m
            ),
          }));
        }
      }
    } finally {
      if (abortController === controller) abortController = null;
      stoppedEarly.delete(run);
      if (!cut) {
        update((prev) => ({ messages: prev.messages.map((m) => (m.id === asstId ? { ...m, streaming: false } : m)) }));
        mine.done = true;
        if (run === runs && !next) setState({ streaming: false, activeRunId: null, pendingRequests: [] });
      }
    }
    if (cut) {
      // The stream begins at the run's start again.
      const before = opts.before ?? [...state.messages, ...mine.messages].find((m) => m.id === asstId);
      update((prev) => ({
        messages: prev.messages.map((m) => (m.id === asstId
          ? { id: m.id, role: m.role, content: "", harness: m.harness, timestamp: m.timestamp, streaming: true }
          : m)),
      }));
      return followRun(mine, askRun(runId), { joined: true, before }, cuts + 1);
    }
    if (missed && mine.id && state.activeDurableId === mine.id) return selectDurableConversation(mine.id);
    if (next && run === runs) followNext(mine, next);
    if (failure !== undefined) throw failure;
  }

  const canRejoin = (mine: NonNullable<typeof live>, run: number, cuts: number) => mine.joinable && run === runs && cuts < 5;

  // The message that waited is sent: it and its answer take their place in the chat.
  function followNext(ended: NonNullable<typeof live>, next: { runId: string; entryId?: string; message: string; harness?: string }) {
    const about = { harness: next.harness || state.activeHarness, timestamp: new Date().toISOString() };
    const sent: ChatMessage = { ...about, id: "u-" + next.runId, entryId: next.entryId, role: "user", content: next.message };
    const answer: ChatMessage = { ...about, id: "a-" + next.runId, role: "assistant", content: "", streaming: true };
    const mine = { id: ended.id, first: sent.id, answer: answer.id, done: false, saved: ended.saved, joinable: true, messages: [sent, answer] };
    const shown = state.activeSessionId === mine.id && !state.loadingSession;
    setState({ activeRunId: next.runId, pendingRequests: [], ...(shown ? { messages: [...state.messages, sent, answer] } : {}) });
    void followRun(mine, askRun(next.runId), { joined: true });
  }

  // Joins a run that this page did not start, or no longer follows, in the chat it opens.
  function joinRun(id: string, saved: ChatMessage[], about: { runId: string; entryId?: string }) {
    const at = saved.findIndex((m) => m.role === "user" && m.entryId === about.entryId);
    const sent = at < 0 ? saved.length - 1 : at;
    const answer: ChatMessage = {
      id: "a-" + about.runId, role: "assistant", content: "", streaming: true,
      harness: saved[sent]?.harness || state.activeHarness, timestamp: new Date().toISOString(),
    };
    // An answer saved since it was asked for is the run's own.
    const rest = saved.slice(sent + 1);
    if (rest[0]?.role === "assistant") rest.shift();
    const messages = [...saved.slice(0, sent + 1), answer, ...rest];
    const mine = { id, first: saved[sent]?.id ?? answer.id, answer: answer.id, done: false, saved: true, joinable: true, messages: messages.slice(Math.max(sent, 0)) };
    const left = abortController;
    live = mine;
    // Down and up again, so that whoever follows the flag knows whose run it is now.
    setState({ streaming: false, activeRunId: null });
    setState({ streaming: true, activeRunId: about.runId, pendingRequests: [], messages });
    void followRun(mine, askRun(about.runId), { joined: true });
    left?.abort();
  }

  // What waited behind a run that this page stopped, by chat. It is this page's, so another one that shows the chat
  // does not get it. The server keeps the rest of what comes back, for the first page that asks: kept of them.
  const stoppedHere = new Map<string, QueuedMessage[]>();
  let kept = 0;
  function showQueue(chat: string | null, from: { queued?: QueuedMessage[]; returned?: number; rev?: number } | undefined) {
    if (!from || chat !== state.activeSessionId || (from.rev || 0) < queueRev) return;
    queueRev = from.rev || 0;
    kept = from.returned ?? 0;
    const returned = kept + (stoppedHere.get(chat ?? "")?.length ?? 0);
    if (!from.queued?.length && !returned && !state.queued?.length && !state.returned) return;
    setState({ queued: from.queued ?? [], returned });
  }

  // A saved chat's queue is named by its id, a session file's by its path.
  const chatName = () => (state.activeDurableId ? { conversationId: state.activeDurableId } : { sessionPath: state.activeSessionPath || "" });

  /** Takes a waiting message off the queue, or without an id those a stopped run left. Empty when it was already gone. */
  async function takeQueued(id?: string): Promise<QueuedMessage[]> {
    const chat = state.activeSessionId;
    const own = id ? undefined : stoppedHere.get(chat ?? "");
    if (own) {
      stoppedHere.delete(chat ?? "");
      setState({ returned: kept });
      return own;
    }
    const res = await apiFetch<any>("/api/chat/queue", {
      method: "POST",
      body: JSON.stringify({ ...chatName(), take: id || "returned" }),
    });
    showQueue(chat, res);
    return Array.isArray(res?.taken) ? res.taken : [];
  }

  /** An agent that takes no message while it works gets it when its run ends; until then it is in state.queued. */
  async function steerRun(runId: string, text: string, mode: "steer" | "queue" | "interrupt" = "steer", opts?: { model?: string; thinkingLevel?: string; attachments?: QueuedMessage["attachments"]; quote?: { messageId?: string; text: string } }) {
    const id = runId || state.activeRunId || "";
    if (!id) throw new Error("No active run to steer");
    const chat = state.activeSessionId;
    const res = await apiFetch<any>("/api/chat/steer", {
      method: "POST",
      body: JSON.stringify({ runId: id, text, mode, model: state.activeModel || "", thinkingLevel: state.thinkingLevel || "", ...opts }),
    });
    showQueue(chat, res?.queue);
  }

  // How many runs were stopped, or null when the server did not say. What waited behind the run comes back to the chat.
  async function postStop(runId: string, chat?: string | null): Promise<number | null> {
    try {
      const take = chat !== undefined;
      const res = await apiFetch<any>("/api/chat/stop", { method: "POST", body: JSON.stringify({ runId, ...(take ? { take } : {}) }) });
      if (take && res?.taken?.length) stoppedHere.set(chat ?? "", [...(stoppedHere.get(chat ?? "") ?? []), ...res.taken]);
      return typeof res?.stopped === "number" ? res.stopped : null;
    } catch (_) {
      return null;
    }
  }

  async function stopRun(runId?: string) {
    const id = runId || state.activeRunId || "";
    const stopped = runs;
    if (!id) {
      // The server takes an empty id as every run. The run just sent is stopped once it has one.
      if (!abortController) return;
      stoppedEarly.add(stopped);
      markStopped(live);
      abortController = null;
      setState({ streaming: false, pendingRequests: [] });
      return;
    }
    if (id !== state.activeRunId) return void (await postStop(id));
    const chat = state.activeSessionId;
    const saved = state.activeDurableId;
    markStopped(live);
    if (abortController) {
      abortController.abort();
      abortController = null;
    }
    const ended = await postStop(id, chat);
    if (stopped === runs) setState({ streaming: false, activeRunId: null, pendingRequests: [] });
    if (stopped !== runs || chat !== state.activeSessionId) return;
    // It had ended on its own: the chat shows what it said, and what followed it.
    if (ended === 0 && saved) return selectDurableConversation(saved);
    if (state.queued?.length || stoppedHere.has(chat ?? "")) {
      const name = Object.entries(chatName())[0];
      showQueue(chat, await apiFetch<any>("/api/chat/queue?" + name[0] + "=" + encodeURIComponent(name[1])).catch(() => undefined));
    }
  }

  function getPendingRequests(): PendingRequest[] {
    return state.pendingRequests;
  }

  async function respondInteractive(id: string, payload: Record<string, any>) {
    const cleanId = String(id || "").trim();
    if (!cleanId) throw new Error("Interactive request id is required");
    const req = state.pendingRequests.find((p) => p.id === cleanId);
    const runId = req?.runId || state.activeRunId || "";
    await apiFetch("/api/chat/respond", {
      method: "POST",
      body: JSON.stringify({ runId, id: cleanId, ...payload }),
    });
    setState((prev) => ({
      pendingRequests: prev.pendingRequests.filter((p) => p.id !== cleanId),
    }));
  }

  async function respondApproval(id: string, choice: "once" | "session" | "always" | "deny" | "reject", reason?: string) {
    await respondInteractive(id, { choice, reason: reason || "" });
  }

  async function respondClarify(id: string, answer: unknown) {
    await respondInteractive(id, { answer });
  }

  async function respondForm(id: string, values: Record<string, unknown>) {
    await respondInteractive(id, { values });
  }

  async function cancelRequest(id: string) {
    await respondInteractive(id, { choice: "cancel", cancel: true });
  }

  async function renameSession(id: string, title: string): Promise<DurableConversation | null> {
    const cleanId = String(id || "").trim();
    const cleanTitle = String(title || "").trim();
    if (!cleanId) throw new Error("Session id is required");
    if (!cleanTitle) throw new Error("Session title is required");
    const res = await apiFetch<any>("/api/durable/conversations/" + encodeURIComponent(cleanId), {
      method: "PATCH",
      body: JSON.stringify({ title: cleanTitle }),
    });
    await refreshDurableConversations();
    if (state.activeDurableId === cleanId) {
      setState({ activeSessionTitle: cleanTitle });
    }
    return res?.conversation || null;
  }

  async function archiveSession(id: string, archived = true): Promise<DurableConversation | null> {
    const cleanId = String(id || "").trim();
    if (!cleanId) throw new Error("Session id is required");
    const res = await apiFetch<any>("/api/durable/conversations/" + encodeURIComponent(cleanId) + "/archive", {
      method: "POST",
      body: JSON.stringify({ archived }),
    });
    await refreshDurableConversations();
    return res?.conversation || null;
  }

  async function pinSession(id: string, pinned = true): Promise<DurableConversation | null> {
    const cleanId = String(id || "").trim();
    if (!cleanId) throw new Error("Session id is required");
    const res = await apiFetch<any>("/api/durable/conversations/" + encodeURIComponent(cleanId) + "/pin", {
      method: "POST",
      body: JSON.stringify({ pinned }),
    });
    await refreshDurableConversations();
    return res?.conversation || null;
  }

  async function openTerminal(opts?: { cwd?: string; cols?: number; rows?: number }): Promise<OpenTerminalResult> {
    const res = await apiFetch<any>("/api/terminals", {
      method: "POST",
      body: JSON.stringify({
        cwd: opts?.cwd || "",
        cols: opts?.cols || 80,
        rows: opts?.rows || 24,
      }),
    });
    const wsPath = String(res?.wsUrl || "");
    const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
    const wsUrl = wsPath.startsWith("ws") ? wsPath : (proto + "//" + window.location.host + wsPath);
    return {
      id: String(res?.id || ""),
      wsUrl,
      terminal: res?.terminal,
    };
  }

  async function closeTerminal(id: string): Promise<void> {
    const cleanId = String(id || "").trim();
    if (!cleanId) throw new Error("Terminal id is required");
    await apiFetch("/api/terminals/" + encodeURIComponent(cleanId), { method: "DELETE" });
  }

  async function resizeTerminal(id: string, cols: number, rows: number): Promise<void> {
    const cleanId = String(id || "").trim();
    if (!cleanId) throw new Error("Terminal id is required");
    await apiFetch("/api/terminals/" + encodeURIComponent(cleanId) + "/resize", {
      method: "POST",
      body: JSON.stringify({ cols, rows }),
    });
  }

  async function listTerminals(): Promise<{ supported: boolean; reason?: string; terminals: TerminalInfo[]; max: number; home?: string }> {
    try {
      const res = await apiFetch<any>("/api/terminals");
      return {
        supported: Boolean(res?.supported),
        reason: typeof res?.reason === "string" ? res.reason : undefined,
        terminals: Array.isArray(res?.terminals) ? res.terminals : [],
        max: typeof res?.max === "number" ? res.max : 8,
        home: typeof res?.home === "string" ? res.home : undefined,
      };
    } catch (err: any) {
      return {
        supported: false,
        reason: String(err?.message || err || "terminal unavailable"),
        terminals: [],
        max: 0,
      };
    }
  }
  async function deleteSession(id: string): Promise<void> {
    const cleanId = String(id || "").trim();
    if (!cleanId) throw new Error("Session id is required");
    await apiFetch("/api/durable/conversations/" + encodeURIComponent(cleanId), { method: "DELETE" });
    if (state.activeDurableId === cleanId) {
      setState({ activeDurableId: null, activeSessionId: null, activeSessionTitle: null, messages: [], ...modelOf() });
    }
    await refreshDurableConversations();
  }

  async function compactSession(id: string, summary?: string): Promise<any> {
    if (!id) return null;
    const res = await apiFetch<any>("/api/durable/conversations/" + encodeURIComponent(id) + "/compact", {
      method: "POST",
      body: JSON.stringify({ summary: summary || "" }),
    });
    if (state.activeDurableId === id) {
      await selectDurableConversation(id);
    }
    return res?.entry || null;
  }

  async function revertTurn(id: string, entryId: string): Promise<DurableConversation | null> {
    return forkDurableConversation(id, entryId);
  }

  async function refreshGitDiff() {
    try {
      const cwd = state.cwd || "";
      const diffRes = await apiFetch<any>("/api/workspace/diff" + (cwd ? "?cwd=" + encodeURIComponent(cwd) : ""));
      if (typeof diffRes?.diff === "string" && (state.cwd || "") === cwd) {
        setState({ gitDiff: diffRes.diff });
      }
    } catch (_) {}
  }

  async function gitStage(paths: string | string[]) {
    const list = Array.isArray(paths) ? paths : [paths];
    const cwd = state.cwd;
    let last: any = null;
    for (const p of list) {
      last = await apiFetch("/api/workspace/git/stage", {
        method: "POST",
        body: JSON.stringify({ path: p, cwd }),
      });
    }
    await refreshGitDiff();
    return last;
  }

  async function gitUnstage(paths: string | string[]) {
    const list = Array.isArray(paths) ? paths : [paths];
    const cwd = state.cwd;
    let last: any = null;
    for (const p of list) {
      last = await apiFetch("/api/workspace/git/unstage", {
        method: "POST",
        body: JSON.stringify({ path: p, cwd }),
      });
    }
    await refreshGitDiff();
    return last;
  }

  async function gitDiscard(paths: string | string[]) {
    const list = Array.isArray(paths) ? paths : [paths];
    const cwd = state.cwd;
    let last: any = null;
    for (const p of list) {
      last = await apiFetch("/api/workspace/git/discard", {
        method: "POST",
        body: JSON.stringify({ path: p, cwd }),
      });
    }
    await refreshGitDiff();
    return last;
  }

  async function gitCommit(message: string, opts?: { stageAll?: boolean }) {
    const res = await apiFetch("/api/workspace/git/commit", {
      method: "POST",
      body: JSON.stringify({ message, stageAll: Boolean(opts?.stageAll), cwd: state.cwd }),
    });
    await refreshGitDiff();
    return res;
  }

  function pluginAssetUrl(pluginName: string, assetPath: string): string {
    const cleanName = String(pluginName || "").trim().replace(/^\/+|\/+$/g, "");
    const cleanRel = String(assetPath || "").trim().replace(/^\/+/, "");
    return "/plugins/" + cleanName + "/assets/" + cleanRel;
  }

  // Whether the session opened as number open is still the one to show. One left for a blank session stops loading.
  function isStillOpening(open: number, id: string): boolean {
    if (open !== sessionOpens) return false;
    if (state.activeSessionId === id) return true;
    setState({ loadingSession: false });
    return false;
  }

  // The runs this page showed, so that one that ends is not news to it.
  const followed = new Set<string>();
  let watched: { id: string; stop: AbortController; known: string; ready: boolean } | null = null;
  // Durable conversation most recently loaded cleanly, so tab-hide/show keeps knowing it was shown.
  let loadedDurableId: string | null = null;
  const nameRuns = (line: any) => (line?.runId || "") + " " + (line?.lastRunId || "");

  // Whoever may read a chat sees what others do in it: the server tells of every run there, and one that this page does
  // not show is loaded. A page out of sight asks again when it is looked at.
  function watchChat() {
    const id = document.hidden ? "" : state.activeDurableId || "";
    if ((watched?.id ?? "") === id) return;
    watched?.stop.abort();
    watched = null;
    if (!id) {
      if (state.isOwner === false && !state.activeDurableId && state.canSend) setState({ canSend: false });
      return;
    }
    const mine = (watched = { id, stop: new AbortController(), known: "", ready: loadedDurableId === id });
    void (async () => {
      let line: any;
      let queueShown = false;
      const show = () => {
        if (watched !== mine || !line || state.loadingSession || (live && !live.done && live.id === id)) return;
        if (!queueShown) {
          queueShown = true; // before it is: this runs with every change of the page
          showQueue(id, { ...line, rev: line.rev || queueRev });
        }
        if (nameRuns(line) === mine.known) return;
        mine.known = nameRuns(line);
        if (line.runId ? !followed.has(line.runId) : Boolean(line.lastRunId && !followed.has(line.lastRunId))) {
          void selectDurableConversation(id, true);
        }
      };
      const onStop = () => listeners.delete(show);
      mine.stop.signal.addEventListener("abort", onStop, { once: true });
      listeners.add(show);
      try {
        for (let wait = 1000; watched === mine && !mine.stop.signal.aborted; wait = Math.min(wait * 2, 30000)) {
          try {
            const res = await authFetch("/api/durable/conversations/" + encodeURIComponent(id) + "/live", { signal: mine.stop.signal });
            if (res.status === 401 || res.status === 403 || res.status === 404) {
              // No longer shared: the chat says so itself.
              if (watched === mine && (mine.ready || mine.known)) void selectDurableConversation(id);
              break;
            }
            if (res.ok && res.body) {
              const reader = res.body.getReader();
              const decoder = new TextDecoder();
              let buf = "";
              for (let part = await reader.read(); !part.done; part = await reader.read()) {
                buf += decoder.decode(part.value, { stream: true });
                const frames = buf.split("\n\n");
                buf = frames.pop() || "";
                for (const frame of frames) {
                  const data = frame.split("\n").find((l) => l.startsWith("data:"));
                  if (!data) continue;
                  line = JSON.parse(data.slice(5));
                  queueShown = false;
                  wait = 1000;
                  show();
                }
              }
            }
          } catch {}
          if (watched !== mine || mine.stop.signal.aborted) break;
          await new Promise<void>((done) => {
            const onAbort = () => {
              clearTimeout(timer);
              done();
            };
            const timer = setTimeout(() => {
              mine.stop.signal.removeEventListener("abort", onAbort);
              done();
            }, wait);
            mine.stop.signal.addEventListener("abort", onAbort, { once: true });
          });
        }
      } finally {
        mine.stop.signal.removeEventListener("abort", onStop);
        listeners.delete(show);
      }
    })();
  }

  // quiet loads the open chat again without taking what it shows away meanwhile.
  async function selectDurableConversation(convOrId: DurableConversation | string, quiet = false) {
    const id = typeof convOrId === "string" ? convOrId : convOrId.id;
    if (!id) return;
    const listed = () => state.durableConversations.find((c) => c.id === id);
    let existing = typeof convOrId === "string" ? listed() : convOrId;
    const about = () => ({
      activeSessionTitle: existing ? (existing.title || "").trim() || ("Durable " + id.slice(0, 8)) : null,
      ...(existing?.cwd ? { cwd: existing.cwd } : {}),
      ...(existing ? modelOf(listed() ?? existing) : {}),
      sessionStartedAt: existing?.createdAt ? new Date(existing.createdAt).toISOString() : undefined,
      parentSessionId: existing?.parentId ? String(existing.parentId) : undefined,
    });
    // A page opened at a chat's address has no list yet: the chat's name and folder come with its messages.
    const listing = existing ? null : refreshDurableConversations();
    const picks = modelPicks;
    const open = ++sessionOpens;
    if (!quiet) {
      pickedModel = "";
      setState({
        activeDurableId: id,
        activeSessionId: id,
        activeSessionPath: null,
        ...about(),
        loadingSession: true,
        activeRoute: "coding",
      });
      window.dispatchEvent(new CustomEvent("pig-roam:session-loading", { detail: { id } }));
    }
    let entries: any[] = [];
    let line: any;
    let loadStatus: "ready" | "denied" | "missing" = "ready";
    try {
      const res = await apiFetch<any>("/api/durable/conversations/" + encodeURIComponent(id) + "/entries");
      if (Array.isArray(res?.entries)) {
        entries = res.entries;
        line = res.live;
        if (typeof res.canSend === "boolean" && state.activeDurableId === id) setState({ canSend: res.canSend });
      }
    } catch (err: any) {
      const status = typeof err?.status === "number" ? err.status : 0;
      if (status === 401 || status === 403) loadStatus = "denied";
      else if (status === 404) loadStatus = "missing";
      else if (quiet) {
        if (watched?.id === id) watched.known = ""; // what is shown stays, until the next change
        return;
      }
      console.error("[pig-roam] failed to load durable entries:", err);
    }
    if (listing) {
      existing = (await listing).find((c) => c.id === id) ?? listed();
      existing ??= { id } as DurableConversation;
    }
    if (!isStillOpening(open, id)) return;
    const normalized: ChatMessage[] = entries.map((e: any, idx: number) => ({
      id: String(e.id || ("dur-" + idx)),
      entryId: e.id ? String(e.id) : undefined,
      kind: e.kind === "compaction" ? "compaction" : undefined,
      stopped: e.stopped === true,
      parts: Array.isArray(e.parts) ? e.parts : undefined,
      role: (e.role === "user" || e.role === "system" ? e.role : "assistant"),
      content: String(e.text ?? e.content ?? ""),
      sender: e.sender || undefined,
      thinking: e.thinking ? String(e.thinking) : undefined,
      toolCalls: Array.isArray(e.tools) ? e.tools : undefined,
      tokens: e.usage,
      spent: e.spent ?? e.usage,
      cost: (e.spent ?? e.usage)?.cost?.total,
      error: e.error ? String(e.error) : undefined,
      harness: String(e.harness || state.activeHarness || "pig"),
      timestamp: e.timestamp ? String(e.timestamp) : "",
    }));
    if (loadStatus === "ready") {
      loadedDurableId = id;
      if (watched?.id === id) {
        watched.ready = true;
        watched.known = nameRuns(line);
      }
    } else {
      if (loadedDurableId === id) loadedDurableId = null;
      if (watched?.id === id) {
        watched.ready = false;
        watched.known = "";
      }
    }
    const details = listing ? about() : {};
    const title = details.activeSessionTitle || state.activeSessionTitle || "";
    setState({
      activeDurableId: id,
      ...details,
      ...(listing && picks !== modelPicks ? { activeModel: state.activeModel } : {}),
      loadingSession: false,
      messages: withLiveRun(id, normalized),
      sessionTokens: undefined,
      contextUsage: undefined,
      telemetry: undefined,
      todos: undefined,
      compactionState: undefined,
      activeRoute: "coding",
    });
    showQueue(id, line);
    if (line?.runId && (!live || live.done || (live.id !== id && live.saved))) joinRun(id, normalized, line);
    window.dispatchEvent(new CustomEvent("pig-roam:session-loaded", {
      detail: {
        session: { id, harness: state.activeHarness || "pig", title, durable: true },
        durableConversationId: id,
        loadState: loadStatus,
        messages: entries.map((e: any) => ({ ...e, entryId: e.id })),
      },
    }));
  }

  // scratch asks for an empty folder of the chat's own, where it works without a project.
  async function createDurableConversation(opts?: { title?: string; model?: string; cwd?: string; scratch?: boolean; project?: string }): Promise<DurableConversation | null> {
    const res = await apiFetch<any>("/api/durable/conversations", {
      method: "POST",
      body: JSON.stringify({
        title: opts?.title || "",
        // Without one the server takes what Session defaults say now, which this page may not have read.
        model: opts?.model || pickedModel,
        ...(opts?.scratch ? { scratch: true } : { cwd: opts?.cwd || state.cwd || "" }),
        ...(opts?.project ? { project: opts.project } : {}),
      }),
    });
    const conv: DurableConversation | null = res?.conversation || (res?.id ? res : null);
    await refreshDurableConversations();
    if (conv && conv.id) {
      await selectDurableConversation(conv);
    }
    return conv;
  }

  let ensuring: Promise<void> | null = null;
  function ensureConversation(): Promise<void> | null {
    if (state.activeDurableId || state.activeSessionId || state.activeSessionPath) return null;
    ensuring ??= createDurableConversation()
      .then(() => {}, (err) => { console.error("[pig-roam] could not save this session:", err); })
      .finally(() => { ensuring = null; });
    return ensuring;
  }

  async function forkDurableConversation(conversationId: string, entryId: string): Promise<DurableConversation | null> {
    if (!conversationId || !entryId) return null;
    const res = await apiFetch<any>(
      "/api/durable/conversations/" + encodeURIComponent(conversationId) + "/fork",
      {
        method: "POST",
        body: JSON.stringify({ entryId }),
      }
    );
    const conv: DurableConversation | null = res?.conversation || (res?.id ? res : null);
    await refreshDurableConversations();
    if (conv && conv.id) {
      await selectDurableConversation(conv);
    }
    return conv;
  }

  async function forkSession(sessionId: string, entryId?: string): Promise<DurableConversation | null> {
    const cleanId = String(sessionId || "").trim();
    if (!cleanId) throw new Error("Session id is required");
    let targetEntry = String(entryId || "").trim();
    if (!targetEntry) {
      const res = await apiFetch<any>("/api/durable/conversations/" + encodeURIComponent(cleanId) + "/entries");
      const entries = Array.isArray(res?.entries) ? res.entries : [];
      if (entries.length === 0) throw new Error("Conversation has no entries to fork from");
      targetEntry = String(entries[entries.length - 1].id || "");
    }
    if (!targetEntry) throw new Error("Entry id is required to fork");
    return forkDurableConversation(cleanId, targetEntry);
  }

  async function exportSession(sessionId: string, format: "markdown" | "json" = "markdown"): Promise<string> {
    const cleanId = String(sessionId || "").trim();
    if (!cleanId) throw new Error("Session id is required");
    const fmt = format === "json" ? "json" : "md";
    const resp = await authFetch("/api/durable/conversations/" + encodeURIComponent(cleanId) + "/export?format=" + fmt);
    if (!resp.ok) {
      const data = await resp.json().catch(() => ({}));
      throw new Error(data?.error || ("HTTP " + resp.status));
    }
    return resp.text();
  }

  async function uploadAttachment(file: File, opts?: { onProgress?: (pct: number) => void; signal?: AbortSignal }) {
    if (!file) throw new Error("File is required");
    const fd = new FormData();
    fd.append("file", file, file.name);
    if (typeof opts?.onProgress === "function") opts.onProgress(0);
    const resp = await authFetch("/api/attachments", { method: "POST", body: fd, signal: opts?.signal });
    const data = await resp.json().catch(() => ({}));
    if (!resp.ok) throw new Error(data?.error || ("HTTP " + resp.status));
    if (typeof opts?.onProgress === "function") opts.onProgress(100);
    return data;
  }

  async function runShellCommand(cmd: string, opts?: { cwd?: string }) {
    const clean = String(cmd || "").trim();
    if (!clean) throw new Error("Command is required");
    const res = await apiFetch<any>("/api/chat/shell", {
      method: "POST",
      body: JSON.stringify({
        command: clean,
        cwd: opts?.cwd || state.cwd || "",
        durableConversationId: state.activeDurableId || "",
      }),
    });
    const shellMsg: ChatMessage = {
      id: "sh-" + Date.now(),
      kind: "shell",
      role: "user",
      content: "$ " + clean + (res?.output ? ("\n" + String(res.output)) : ""),
      harness: state.activeHarness || "pig",
      timestamp: new Date().toISOString(),
    };
    setState((prev) => ({ messages: [...prev.messages, shellMsg] }));
    return res;
  }

  async function refreshWorkspaceFiles(targetCwd?: string) {
    const c = targetCwd || state.cwd || "";
    const filesRes = await apiFetch<any>("/api/workspace/files" + (c ? "?cwd=" + encodeURIComponent(c) : "")).catch(() => null);
    if (filesRes && Array.isArray(filesRes.files) && (targetCwd !== undefined || (state.cwd || "") === c)) {
      setState({ workspaceFiles: filesRes.files });
    }
  }

  async function createFile(relPath: string, content = "", opts?: { overwrite?: boolean }) {
    const res = await apiFetch<any>("/api/workspace/file/create", {
      method: "POST",
      body: JSON.stringify({ path: relPath, content, overwrite: Boolean(opts?.overwrite) }),
    });
    await refreshWorkspaceFiles();
    return res;
  }

  async function renameFile(fromPath: string, toPath: string, opts?: { overwrite?: boolean }) {
    const res = await apiFetch<any>("/api/workspace/file/rename", {
      method: "POST",
      body: JSON.stringify({ from: fromPath, to: toPath, overwrite: Boolean(opts?.overwrite) }),
    });
    await refreshWorkspaceFiles();
    return res;
  }

  async function deleteFile(relPath: string): Promise<void> {
    await apiFetch<any>("/api/workspace/file/delete", {
      method: "POST",
      body: JSON.stringify({ path: relPath }),
    });
    await refreshWorkspaceFiles();
  }

  async function listWorktrees(cwd?: string) {
    const c = cwd || state.cwd || "";
    const res = await apiFetch<any>("/api/workspace/worktrees" + (c ? "?cwd=" + encodeURIComponent(c) : ""));
    return Array.isArray(res?.worktrees) ? res.worktrees : [];
  }

  async function createWorktree(opts: { path: string; branch?: string; base?: string; cwd?: string }) {
    return apiFetch<any>("/api/workspace/worktrees", {
      method: "POST",
      body: JSON.stringify({ ...opts, cwd: opts?.cwd || state.cwd || "" }),
    });
  }

  async function removeWorktree(path: string, opts?: { force?: boolean; cwd?: string }): Promise<void> {
    await apiFetch<any>("/api/workspace/worktrees", {
      method: "DELETE",
      body: JSON.stringify({ path, force: Boolean(opts?.force), cwd: opts?.cwd || state.cwd || "" }),
    });
  }

  async function listProjects() {
    const res = await apiFetch<any>("/api/workspace/recent");
    return Array.isArray(res?.recent) ? res.recent : [];
  }

  // The folder whose file list selectProject has just read, while it announces that folder.
  let filesReadFor = "";
  async function selectProject(path: string): Promise<string> {
    const res = await apiFetch<any>("/api/workspace/select", {
      method: "POST",
      body: JSON.stringify({ path }),
    });
    const nextCwd = String(res?.cwd || path);
    setState({ cwd: nextCwd });
    const qs = "?cwd=" + encodeURIComponent(nextCwd);
    const [filesRes, promptRes] = await Promise.all([
      apiFetch<any>("/api/workspace/files" + qs).catch(() => null),
      apiFetch<any>("/api/workspace/prompt-sources" + qs).catch(() => null),
    ]);
    // Another folder was chosen meanwhile: announcing this one would bring it back.
    if (state.cwd !== nextCwd) return nextCwd;
    if (filesRes || promptRes) {
      setState({
        ...(Array.isArray(filesRes?.files) ? { workspaceFiles: filesRes.files } : {}),
        ...(promptRes && Array.isArray(promptRes.agentsFiles) ? { promptSources: promptRes } : {}),
      });
    }
    filesReadFor = Array.isArray(filesRes?.files) ? nextCwd : "";
    window.dispatchEvent(new CustomEvent("pig-roam:workspace-changed", { detail: { cwd: nextCwd } }));
    filesReadFor = "";
    return nextCwd;
  }

  async function removeProject(path: string): Promise<void> {
    await apiFetch<any>("/api/workspace/recent?path=" + encodeURIComponent(path), { method: "DELETE" });
  }


  async function connectProvider(secretKey: string, apiKey: string): Promise<void> {
    await apiFetch<any>("/api/secrets", {
      method: "POST",
      body: JSON.stringify({ key: secretKey, value: apiKey }),
    });
    await refreshData();
  }

  async function reloadServer() {
    const res = await applyPlugins();
    await refreshData();
    return res;
  }

  async function createRemoteInvite(opts?: { workspace?: string; role?: "member" | "guest"; uses?: "one" | "several"; note?: string; expiresMs?: number; group?: string }) {
    return apiFetch<{ invite: any; url: string }>("/api/things/invites", {
      method: "POST",
      body: JSON.stringify({
        workspace: opts?.workspace || "",
        role: opts?.role || "member",
        uses: opts?.uses || "one",
        note: opts?.note || "",
        ...(typeof opts?.expiresMs === "number" ? { expires: opts.expiresMs } : {}),
        ...(opts?.group ? { group: opts.group } : {}),
      }),
    });
  }

  async function cancelRemoteInvite(id: string): Promise<void> {
    const clean = String(id || "").trim();
    if (!clean) throw new Error("Invite id is required");
    await apiFetch("/api/things/invites/" + encodeURIComponent(clean), { method: "DELETE" });
  }

  async function listRemoteInvites(workspace?: string) {
    const qs = workspace ? "?workspace=" + encodeURIComponent(workspace) : "";
    const res = await apiFetch<any>("/api/things/invites" + qs);
    return Array.isArray(res?.invites) ? res.invites : [];
  }

  async function getMcpServers(cwd?: string): Promise<MCPServerInfo[]> {
    const c = cwd || state.cwd || "";
    const res = await apiFetch<any>("/api/mcp/servers" + (c ? "?cwd=" + encodeURIComponent(c) : ""));
    const servers = Array.isArray(res?.servers) ? res.servers : [];
    setState({ mcpServers: servers });
    return servers;
  }

  async function listConnectors(cwd?: string): Promise<MCPServerInfo[]> {
    return getMcpServers(cwd);
  }

  async function toggleMcpServer(id: string, enabled: boolean, opts?: { scope?: string; cwd?: string }): Promise<MCPServerInfo[]> {
    const clean = String(id || "").trim();
    if (!clean) throw new Error("MCP server id is required");
    const res = await apiFetch<any>("/api/mcp/servers/" + encodeURIComponent(clean) + "/toggle", {
      method: "POST",
      body: JSON.stringify({
        enabled: Boolean(enabled),
        scope: opts?.scope || "",
        cwd: opts?.cwd || state.cwd || "",
      }),
    });
    const servers = Array.isArray(res?.servers) ? res.servers : [];
    setState({ mcpServers: servers });
    return servers;
  }

  async function getSkills(cwd?: string): Promise<SkillCatalogItem[]> {
    const c = cwd || state.cwd || "";
    const res = await apiFetch<any>("/api/skills" + (c ? "?cwd=" + encodeURIComponent(c) : ""));
    const skills = Array.isArray(res?.skills) ? res.skills : [];
    setState({ skills });
    return skills;
  }

  async function listBackgroundJobs(): Promise<BackgroundJobInfo[]> {
    const res = await apiFetch<any>("/api/runs");
    const jobs = Array.isArray(res?.backgroundJobs) ? res.backgroundJobs : [];
    setState({ backgroundJobs: jobs });
    return jobs;
  }

  async function backgroundRun(runId?: string): Promise<BackgroundJobInfo> {
    const id = runId || state.activeRunId || "";
    if (!id) throw new Error("No active run to background");
    const res = await apiFetch<any>("/api/chat/background", {
      method: "POST",
      body: JSON.stringify({ runId: id }),
    });
    if (abortController) {
      abortController.abort();
      abortController = null;
    }
    setState({ streaming: false, activeRunId: null });
    await listBackgroundJobs().catch(() => null);
    return res?.run;
  }

  async function getLogs(opts?: { limit?: number; level?: string }) {
    const params = new URLSearchParams();
    if (typeof opts?.limit === "number" && opts.limit > 0) params.set("limit", String(opts.limit));
    if (opts?.level) params.set("level", opts.level);
    const qs = params.toString();
    const res = await apiFetch<any>("/api/logs" + (qs ? "?" + qs : ""));
    return Array.isArray(res?.logs) ? res.logs : [];
  }

  async function getPromptSources(cwd?: string) {
    const c = cwd || state.cwd || "";
    const res = await apiFetch<any>("/api/workspace/prompt-sources" + (c ? "?cwd=" + encodeURIComponent(c) : ""));
    setState({ promptSources: res });
    return res;
  }

  // Serialize partial writes in click order. The tail also identifies stale reads
  // and acknowledgements, even when a second write completes before a read.
  let preferenceWrites = Promise.resolve();

  function readPreferences() {
    return apiFetch<PersonalPreferences>("/api/preferences");
  }

  async function getPreferences() {
    const writes = preferenceWrites;
    await writes;
    const res = await readPreferences();
    if (writes === preferenceWrites) setState({ preferences: res });
    return res;
  }

  async function updatePreferences(patch: any) {
    const body = JSON.stringify(patch || {});
    const write = preferenceWrites.then(() => apiFetch<PersonalPreferences>("/api/preferences", {
      method: "PUT",
      body,
    }));
    // Keep the queue usable on failure, but propagate the error to this caller.
    const settled = write.then(() => {}, () => {});
    preferenceWrites = settled;
    const res = await write;
    if (settled !== preferenceWrites) return res;
    const nextPatch: Partial<ShellState> = { preferences: res };
    if (res?.density === "compact" || res?.density === "comfortable") {
      document.documentElement.setAttribute("data-density", res.density);
    }
    setState(nextPatch);
    if (patch?.locale) followLocale(res?.locale, "preferences");
    return res;
  }

  async function setLocale(locale: string) {
    return updatePreferences({ locale });
  }

  async function getNotificationPrefs() {
    return apiFetch<any>("/api/prefs");
  }

  async function setNotificationPrefs(prefs: Partial<{ desktop: boolean; sound: boolean; onComplete: boolean; onApproval: boolean; onError: boolean; locale: string }>) {
    return apiFetch<any>("/api/prefs", {
      method: "PUT",
      body: JSON.stringify(prefs || {}),
    });
  }

  async function editMessageRewind(sessionId: string, entryId: string, text: string): Promise<DurableConversation | null> {
    const cleanId = String(sessionId || "").trim();
    const cleanEntry = String(entryId || "").trim();
    if (!cleanId) throw new Error("Session id is required");
    if (!cleanEntry) throw new Error("Entry id is required");
    const res = await apiFetch<any>("/api/durable/conversations/" + encodeURIComponent(cleanId) + "/rewind", {
      method: "POST",
      body: JSON.stringify({ entryId: cleanEntry, text }),
    });
    const conv: DurableConversation | null = res?.conversation || null;
    await refreshDurableConversations();
    if (conv && conv.id) {
      await selectDurableConversation(conv);
    }
    return conv;
  }

  async function submitFeedback(messageId: string, rating: "up" | "down" | "like" | "dislike", comment?: string, conversationId?: string) {
    return apiFetch<any>("/api/feedback", {
      method: "POST",
      body: JSON.stringify({
        messageId,
        rating,
        comment: comment || "",
        conversationId: conversationId || state.activeDurableId || "",
      }),
    });
  }

  async function listSchedules() {
    const res = await apiFetch<any>("/api/schedules");
    return Array.isArray(res?.schedules) ? res.schedules : [];
  }

  async function saveSchedule(task: { id?: string; name: string; cron?: string; prompt: string; cwd?: string; harness?: string; model?: string; enabled?: boolean }) {
    return apiFetch<any>("/api/schedules", {
      method: "POST",
      body: JSON.stringify({ ...task, cwd: task?.cwd ?? state.cwd ?? "" }),
    });
  }

  async function deleteSchedule(id: string): Promise<void> {
    const clean = String(id || "").trim();
    if (!clean) throw new Error("Schedule id is required");
    await apiFetch<any>("/api/schedules/" + encodeURIComponent(clean), { method: "DELETE" });
  }

  async function runScheduleNow(id: string) {
    const clean = String(id || "").trim();
    if (!clean) throw new Error("Schedule id is required");
    return apiFetch<{ runId: string; schedule: any }>("/api/schedules/" + encodeURIComponent(clean) + "/run", {
      method: "POST",
      body: JSON.stringify({}),
    });
  }

  async function getSystemResources(): Promise<SystemResourcesInfo> {
    const res = await apiFetch<SystemResourcesInfo>("/api/system/resources");
    setState({ systemResources: res });
    return res;
  }

  async function getConfigFile() {
    return apiFetch<any>("/api/config");
  }

  async function openConfigFile() {
    return apiFetch<any>("/api/config/open", {
      method: "POST",
      body: JSON.stringify({}),
    });
  }

  async function saveConfigFile(content: string | Record<string, any>) {
    const body = typeof content === "string" ? { content } : { parsed: content };
    return apiFetch<any>("/api/config", {
      method: "PUT",
      body: JSON.stringify(body),
    });
  }

  async function selectSession(session: SessionInfo) {
    const sessPath = session.path || session.filePath || "";
    const sessTitle = session.title || session.id;
    const open = ++sessionOpens;
    pickedModel = "";
    setState({
      activeDurableId: null,
      activeSessionId: session.id,
      activeSessionPath: sessPath || null,
      activeSessionTitle: sessTitle,
      loadingSession: true,
      sessionStartedAt: session.updatedAt || undefined,
      parentSessionId: undefined,
      activeHarness: session.harness || state.activeHarness,
      ...modelOf(),
      cwd: session.cwd || state.cwd,
      activeRoute: "coding",
    });
    window.dispatchEvent(new CustomEvent("pig-roam:session-loading", { detail: { id: session.id } }));
    let loadedMsgs: any[] = [];
    let line: any;
    let loadStatus: "ready" | "denied" | "missing" = "ready";
    if (sessPath) {
      try {
        const res = await apiFetch<any>("/api/sessions/messages?path=" + encodeURIComponent(sessPath));
        if (Array.isArray(res?.messages)) {
          loadedMsgs = res.messages;
          line = res.live;
        }
      } catch (err: any) {
        const status = typeof err?.status === "number" ? err.status : 0;
        if (status === 401 || status === 403) loadStatus = "denied";
        else if (status === 404) loadStatus = "missing";
        console.error("[pig-roam] failed to load session messages:", err);
      }
    }
    if (!isStillOpening(open, session.id)) return;
    const normalized: ChatMessage[] = loadedMsgs.map((m: any, idx: number) => ({
      id: String(m.id || ("m-" + idx)),
      kind: m.kind || undefined,
      role: (m.role === "user" || m.role === "system" ? m.role : "assistant"),
      content: String(m.text ?? m.content ?? ""),
      harness: session.harness || state.activeHarness,
      timestamp: String(m.timestamp || ""),
      thinking: m.thinking ? String(m.thinking) : "",
      tokens: m.tokens || undefined,
      cost: typeof m.cost === "number" ? m.cost : undefined,
      toolCalls: Array.isArray(m.tools)
        ? m.tools.map((t: any) => ({
            id: t.id ? String(t.id) : undefined,
            name: String(t.name || "tool"),
            input: t.args ? String(t.args) : "",
            output: t.result ? String(t.result) : "",
            status: t.status ? String(t.status) : "done",
            metadata: t.metadata || undefined,
            details: t.details || undefined,
            childSessionId: t.childSessionId || undefined,
          }))
        : [],
      // An agent writes before it calls its tools, and its file keeps the two in one message.
      parts: Array.isArray(m.tools) && m.tools.length && (m.text ?? m.content)
        ? [
            ...(m.thinking ? [{ kind: "thinking" as const, text: String(m.thinking) }] : []),
            { kind: "text" as const, text: String(m.text ?? m.content) },
            ...m.tools.map((_: any, tool: number) => ({ kind: "tool" as const, tool })),
          ]
        : undefined,
    }));
    setState({
      loadingSession: false,
      messages: withLiveRun(session.id, normalized),
      sessionTokens: undefined,
      contextUsage: undefined,
      telemetry: undefined,
      todos: undefined,
      compactionState: undefined,
      activeRoute: "coding",
    });
    showQueue(session.id, line);
    window.dispatchEvent(new CustomEvent("pig-roam:session-loaded", {
      detail: { session: { ...session, path: sessPath }, loadState: loadStatus, messages: loadedMsgs },
    }));
  }

  async function selectFile(relPath: string) {
    const cwd = state.cwd;
    setState({ selectedFile: relPath, inspectorTab: "files" });
    let content: string;
    // A full path is of a file above the workspace's folder: it is asked about from its own folder.
    const at = /^(?:[A-Za-z]:)?\//.test(relPath) ? relPath.lastIndexOf("/") : -1;
    const from = at < 0 ? cwd : relPath.slice(0, at + 1);
    try {
      const qs = "?path=" + encodeURIComponent(relPath.slice(at + 1)) + (from ? "&cwd=" + encodeURIComponent(from) : "");
      const res = await apiFetch<any>("/api/workspace/file" + qs);
      content = typeof res?.content === "string" ? res.content : "";
    } catch (err: any) {
      content = "Error: " + (err?.message || err);
    }
    if (state.selectedFile === relPath && state.cwd === cwd) setState({ selectedFileContent: content });
  }

  function toggleTheme() {
    const next = state.theme === "dark" ? "light" : "dark";
    setState({ theme: next });
    void updatePreferences({ theme: next }).catch(() => {});
  }

  function setRoute(route: ShellState["activeRoute"]) {
    if (route !== "page" && typeof window !== "undefined") {
      try {
        if (window.location.pathname.startsWith("/w/")) {
          window.history.replaceState({}, "", "/");
        } else if (window.location.search) {
          const sp = new URLSearchParams(window.location.search);
          if (sp.has("view") || sp.has("app")) {
            sp.delete("view");
            sp.delete("app");
            sp.delete("workspace");
            sp.delete("thing");
            sp.delete("person");
            sp.delete("group");
            sp.delete("screen");
            const qs = sp.toString();
            window.history.replaceState({}, "", window.location.pathname + (qs ? "?" + qs : ""));
          }
        }
      } catch {}
    }
    setState({ activeRoute: route });
  }

  function setHarness(harnessId: string) {
    const thinkingState = computeThinkingState(state.harnesses, state.models, harnessId, state.activeModel, state.thinkingLevel);
    setState({
      activeHarness: harnessId,
      thinkingLevels: thinkingState.thinkingLevels,
      thinkingLevel: thinkingState.thinkingLevel,
    });
  }

  function setModel(modelId: string) {
    const val = String(modelId || "");
    const id = state.activeDurableId;
    modelPicks++;
    if (!id) pickedModel = val;
    const conv = state.durableConversations.find((c) => c.id === id);
    setState({
      ...modelOf({ model: val }),
      ...(conv ? { durableConversations: state.durableConversations.map((c) => (c === conv ? { ...c, model: val } : c)) } : {}),
    });
    // One at a time, so that the last pick is the one kept.
    if (id && val && conv?.model !== val) savingModel = savingModel.then(() => saveModel(id, val));
  }

  let savingModel = Promise.resolve();
  async function saveModel(id: string, model: string): Promise<void> {
    try {
      await apiFetch("/api/durable/conversations/" + encodeURIComponent(id), { method: "PATCH", body: JSON.stringify({ model }) });
    } catch (err) {
      // The next message names the model again, and the chat keeps it then.
      console.error("[pig-roam] could not save the chat's model:", err);
    }
    modelPicks++;
  }

  async function setThinkingLevel(level: string): Promise<void> {
    const clean = String(level || "").trim().toLowerCase();
    const allowed = Array.isArray(state.thinkingLevels) ? state.thinkingLevels : [];
    if (allowed.length === 0) {
      throw new Error("Active harness or model does not support thinking levels");
    }
    const matched = allowed.find((l) => l.toLowerCase() === clean);
    if (!matched) {
      throw new Error("Unsupported thinking level: " + level + " (allowed: " + allowed.join(", ") + ")");
    }
    setState({ thinkingLevel: matched });
    try {
      await apiFetch("/api/providers", {
        method: "PUT",
        body: JSON.stringify({ defaultThinking: matched }),
      });
    } catch (_) {
      // Best-effort persistence when runtime is attached; active shell state still holds the chosen level.
    }
  }
  // Their views of these slots are the older page, which Home and Coding stand in for.
  const pageBefore = new Set(["core", "chrome", "layout", "home", "sessions", "transcript"].map((name) => "@pig-roam/" + name));

  function renderPluginViews(container: HTMLElement, slot: SlotName): () => void {
    if (state.activeSkin) return () => {};
    renderSlotViews(container, slot, getViews(slot).filter((view) => !pageBefore.has(view.pluginName)));
    return () => {
      unmountSlot(slot);
      container.replaceChildren();
    };
  }

  function renderSlotViews(container: HTMLElement, slot: SlotName, slotViews = getViews(slot)): number {
    unmountSlot(slot);
    container.replaceChildren();
    for (const v of slotViews) {
      const key = v.pluginName + "::" + v.id;
      runRenderCleanup(key);
      const hostEl = document.createElement("div");
      hostEl.className = "pg-slot-view";
      hostEl.dataset.viewId = v.id;
      hostEl.dataset.plugin = v.pluginName;
      container.appendChild(hostEl);
      try {
        const cleanup = v.render(hostEl, { shell, state, slot, pluginName: v.pluginName });
        if (typeof cleanup === "function") {
          renderCleanups.set(key, cleanup);
          cleanupSlots.set(key, slot);
        }
      } catch (err) {
        const errBox = document.createElement("div");
        errBox.className = "pg-view-error";
        errBox.setAttribute("role", "alert");
        const title = document.createElement("strong");
        title.textContent = "Plugin render error (" + v.id + ")";
        const det = document.createElement("details");
        const sum = document.createElement("summary");
        sum.textContent = "Details";
        const pre = document.createElement("pre");
        pre.textContent = err instanceof Error ? (err.stack || err.message) : String(err);
        det.append(sum, pre);
        errBox.append(title, det);
        hostEl.replaceChildren();
        hostEl.append(errBox);
      }
    }
    return slotViews.length;
  }

  type AdminPaneLeaf = { type: "leaf"; id: string; tabs: string[]; activeTab: string };
  type AdminPaneSplit = { type: "split"; id: string; direction: "row" | "column"; ratio: number; a: AdminPaneNode; b: AdminPaneNode };
  type AdminPaneNode = AdminPaneLeaf | AdminPaneSplit;

  const ADMIN_LAYOUT_KEY = "pig-roam.admin.layout";
  const ADMIN_TABS: Array<{ id: string; label: string; viewId: string; codingTab?: string; hostedView?: string }> = [
    { id: "plugins", label: "Plugins", viewId: "pig-roam.admin.inspector", codingTab: "plugins" },
    { id: "providers", label: "Providers & Models", viewId: "pig-roam.providers.inspector" },
    { id: "secrets", label: "Secrets", viewId: "pig-roam.secrets.inspector" },
    { id: "backup", label: "Backup", viewId: "pig-roam.backup.inspector" },
    { id: "signin", label: "Sign-In", viewId: "pig-roam.signin.inspector" },
    { id: "control", label: "Control", viewId: "pig-roam.control.inspector" },
    { id: "admin", label: "Runtime Admin", viewId: "pig-roam.admin.inspector" },
    { id: "environments", label: "Environments", viewId: "pig-roam.environments.inspector" },
    { id: "tools", label: "Tools", viewId: "pig-roam.tools.inspector" },
    { id: "things", label: "Things", viewId: "pig-roam.things.inspector" },
    { id: "what", label: "What is here", viewId: "things.what", hostedView: "things.what" },
    { id: "notes", label: "Notes", viewId: "pig-roam.notes.scratchpad" },
  ];
  const ADMIN_TAB_IDS = ADMIN_TABS.map((t) => t.id);

  let paneIdCounter = 1;
  function nextPaneId(): string {
    return "pane-" + (paneIdCounter++) + "-" + Math.random().toString(36).slice(2, 6);
  }

  function defaultAdminLayout(initialTab = "plugins"): AdminPaneLeaf {
    const active = ADMIN_TAB_IDS.includes(initialTab) ? initialTab : ADMIN_TAB_IDS[0];
    return { type: "leaf", id: "pane-root", tabs: [...ADMIN_TAB_IDS], activeTab: active };
  }

  function sanitizeAdminNode(node: any): AdminPaneNode | null {
    if (!node || typeof node !== "object") return null;
    if (node.type === "leaf") {
      const rawTabs = Array.isArray(node.tabs) ? node.tabs.filter((t: any) => typeof t === "string" && ADMIN_TAB_IDS.includes(t)) : [];
      const tabs = rawTabs.length > 0 ? Array.from(new Set<string>(rawTabs)) : [ADMIN_TAB_IDS[0]];
      const activeTab = typeof node.activeTab === "string" && tabs.includes(node.activeTab) ? node.activeTab : tabs[0];
      return { type: "leaf", id: typeof node.id === "string" && node.id ? node.id : nextPaneId(), tabs, activeTab };
    }
    if (node.type === "split") {
      const a = sanitizeAdminNode(node.a);
      const b = sanitizeAdminNode(node.b);
      if (!a && !b) return null;
      if (!a) return b;
      if (!b) return a;
      const dir = node.direction === "column" ? "column" : "row";
      const ratio = typeof node.ratio === "number" && Number.isFinite(node.ratio) ? Math.min(0.8, Math.max(0.2, node.ratio)) : 0.5;
      return { type: "split", id: typeof node.id === "string" && node.id ? node.id : nextPaneId(), direction: dir, ratio, a, b };
    }
    return null;
  }

  const gridStore = new roamWebAPI.GridStore(typeof localStorage !== "undefined" ? localStorage : undefined);
  const GRID_PERSON = "owner";
  const GRID_ADMIN_KEY = "admin.layout";

  function loadAdminLayout(): AdminPaneNode {
    try {
      // Upstream apps/p4/plugins/layout/grid-store.ts:36-46 per-person LRU record, with legacy fallback.
      const stored = gridStore.read(GRID_PERSON, GRID_ADMIN_KEY);
      const parsed = sanitizeAdminNode(stored);
      if (parsed) return parsed;
      const raw = localStorage.getItem(ADMIN_LAYOUT_KEY);
      if (raw) {
        const legacy = sanitizeAdminNode(JSON.parse(raw));
        if (legacy) {
          gridStore.write(GRID_PERSON, GRID_ADMIN_KEY, legacy);
          return legacy;
        }
      }
    } catch (_) {}
    return defaultAdminLayout();
  }

  function saveAdminLayout(node: AdminPaneNode) {
    try {
      gridStore.write(GRID_PERSON, GRID_ADMIN_KEY, node);
      localStorage.setItem(ADMIN_LAYOUT_KEY, JSON.stringify(node));
    } catch (_) {}
  }

  function updatePaneNode(node: AdminPaneNode, targetId: string, fn: (leaf: AdminPaneLeaf) => AdminPaneNode | null): AdminPaneNode | null {
    if (node.type === "leaf") {
      return node.id === targetId ? fn(node) : node;
    }
    const nextA = updatePaneNode(node.a, targetId, fn);
    const nextB = updatePaneNode(node.b, targetId, fn);
    if (!nextA && !nextB) return null;
    if (!nextA) return nextB;
    if (!nextB) return nextA;
    if (nextA === node.a && nextB === node.b) return node;
    return { ...node, a: nextA, b: nextB };
  }

  function updateSplitRatio(node: AdminPaneNode, splitId: string, ratio: number): AdminPaneNode {
    if (node.type === "leaf") return node;
    if (node.id === splitId) return { ...node, ratio: Math.min(0.8, Math.max(0.2, ratio)) };
    const nextA = updateSplitRatio(node.a, splitId, ratio);
    const nextB = updateSplitRatio(node.b, splitId, ratio);
    if (nextA === node.a && nextB === node.b) return node;
    return { ...node, a: nextA, b: nextB };
  }

  function focusTabInLayout(node: AdminPaneNode, tabId: string): { node: AdminPaneNode; found: boolean } {
    if (node.type === "leaf") {
      if (node.tabs.includes(tabId)) {
        return { node: { ...node, activeTab: tabId }, found: true };
      }
      return { node, found: false };
    }
    const resA = focusTabInLayout(node.a, tabId);
    if (resA.found) return { node: { ...node, a: resA.node }, found: true };
    const resB = focusTabInLayout(node.b, tabId);
    if (resB.found) return { node: { ...node, b: resB.node }, found: true };
    return { node, found: false };
  }

  function addTabToFirstLeaf(node: AdminPaneNode, tabId: string): AdminPaneNode {
    if (node.type === "leaf") {
      const tabs = node.tabs.includes(tabId) ? node.tabs : [...node.tabs, tabId];
      return { ...node, tabs, activeTab: tabId };
    }
    return { ...node, a: addTabToFirstLeaf(node.a, tabId) };
  }
  function moveTabBetweenPanes(layout: AdminPaneNode, fromPaneId: string, toPaneId: string, tabId: string): AdminPaneNode | null {
    if (!fromPaneId || !toPaneId || fromPaneId === toPaneId || !ADMIN_TAB_IDS.includes(tabId)) return null;
    const withoutSource = updatePaneNode(layout, fromPaneId, (leaf) => {
      if (!leaf.tabs.includes(tabId)) return leaf;
      const remaining = leaf.tabs.filter((t) => t !== tabId);
      if (remaining.length === 0) return null;
      const nextActive = leaf.activeTab === tabId ? remaining[0] : leaf.activeTab;
      return { ...leaf, tabs: remaining, activeTab: nextActive };
    });
    if (!withoutSource) return null;
    const withTarget = updatePaneNode(withoutSource, toPaneId, (leaf) => {
      const tabs = leaf.tabs.includes(tabId) ? leaf.tabs : [...leaf.tabs, tabId];
      return { ...leaf, tabs, activeTab: tabId };
    });
    return withTarget;
  }


  function adminLayoutSig(node: AdminPaneNode): string {
    if (node.type === "leaf") {
      return "L:" + node.id + ":" + node.activeTab + ":" + node.tabs.join(",");
    }
    return "S:" + node.id + ":" + node.direction + ":" + node.ratio.toFixed(3) + "(" + adminLayoutSig(node.a) + "|" + adminLayoutSig(node.b) + ")";
  }

  function countLeaves(node: AdminPaneNode): number {
    if (node.type === "leaf") return 1;
    return countLeaves(node.a) + countLeaves(node.b);
  }

  function disposeAdminPaneCleanups() {
    for (const key of Array.from(renderCleanups.keys())) {
      if (key.startsWith("adminPane::")) runRenderCleanup(key);
    }
  }

  let activeInspectorId = "";
  let pendingInspector = "";
  let mountedInspectorId = "";
  let activeAdminTab = "plugins";
  let adminLayout: AdminPaneNode = loadAdminLayout();
  let adminLayoutVersion = 0;

  function setAdminLayout(next: AdminPaneNode, persist = true) {
    adminLayout = next;
    adminLayoutVersion++;
    if (persist) saveAdminLayout(next);
    scheduleRender();
  }

  function openAdminTab(tabId: string) {
    const normalized = tabId === "~plugins" ? "plugins" : tabId;
    const target = ADMIN_TAB_IDS.includes(normalized) ? normalized : ADMIN_TAB_IDS[0];
    activeAdminTab = target;
    const res = focusTabInLayout(adminLayout, target);
    const next = res.found ? res.node : addTabToFirstLeaf(adminLayout, target);
    adminLayout = next;
    adminLayoutVersion++;
    saveAdminLayout(next);
  }

  function applyNavigationTarget(detail: { route?: string; tab?: string; session?: string; viewId?: string }) {
    if (!detail) return;
    const validRoutes = ["home", "coding", "admin", "sessions", "plugins", "settings", "me"];
    const activeSkinObj = state.activeSkin ? skins.get(state.activeSkin) : undefined;
    if (activeSkinObj && Array.isArray(activeSkinObj.routes)) {
      for (const r of activeSkinObj.routes) {
        if (r && r.id) validRoutes.push(r.id);
      }
    }
    if (detail.viewId) {
      activeInspectorId = String(detail.viewId);
      pendingInspector = activeInspectorId;
    }
    if (detail.tab) {
      const rawTab = String(detail.tab);
      const tabStr = rawTab === "~plugins" ? "plugins" : rawTab;
      if (ADMIN_TAB_IDS.includes(tabStr)) {
        openAdminTab(tabStr);
      } else {
        (globalThis as any).__pigRoamCodingTab = tabStr;
        window.dispatchEvent(new CustomEvent("pig-roam:coding-tab", { detail: { tab: tabStr } }));
      }
    }
    if (detail.route && validRoutes.includes(detail.route)) {
      const targetRoute = detail.route === "settings" ? "admin" : detail.route;
      if (state.activeRoute !== targetRoute) {
        setRoute(targetRoute);
      } else {
        scheduleRender();
      }
    } else if (detail.viewId || detail.tab) {
      scheduleRender();
    }
    if (detail.session) {
      const sessKey = String(detail.session);
      const known = () => state.sessions.find((s) => s.id === sessKey || s.path === sessKey || s.filePath === sessKey);
      const match = known();
      const byPath = () => selectSession({ id: sessKey, harness: state.activeHarness || "pig", cwd: state.cwd, path: sessKey });
      if (match) {
        void selectSession(match);
      } else if (/[\\/]/.test(sessKey)) {
        void byPath();
      } else {
        // An address names a session by its id, which the list gives the file of; on a reload the list is still to come.
        const open = sessionOpens;
        void Promise.resolve().then(() => refreshing).then(() => {
          if (open !== sessionOpens) return;
          const found = known();
          void (found ? selectSession(found) : byPath());
        });
      }
    }
  }

  // followed: the page's own address, which may name a view beside its chat.
  function handleDeepLink(rawUrl: string, followed = false) {
    if (!rawUrl) return;
    try {
      const normalized = rawUrl.replace(/^pig(-roam)?:\/\//, "https://pig.local/");
      const url = new URL(normalized, window.location.origin);
      const params = url.searchParams;
      const segments = url.pathname.replace(/^\/+/, "").split("/").filter(Boolean);
      const seg0 = segments[0] || "";
      const seg1 = segments[1] || "";
      let route = params.get("route") || "";
      let tab = params.get("tab") || "";
      let session = params.get("session") || "";
      const viewId = params.get("viewId") || params.get("inspector") || "";
      const app = params.get("app");
      if (!route && (app === "home" || app === "coding" || app === "admin")) route = app;
      if (seg0 === "~plugins" || seg1 === "~plugins") {
        route = "admin";
        tab = "plugins";
      }
      if (!route && ["home", "coding", "admin", "sessions", "plugins", "settings", "me"].includes(seg0)) {
        route = seg0 === "settings" ? "admin" : seg0;
      }
      if ((seg0 === "admin" || seg0 === "settings") && seg1 && !tab) {
        tab = decodeURIComponent(seg1) === "~plugins" ? "plugins" : decodeURIComponent(seg1);
      } else if (seg0 === "session" && seg1) {
        route = route || "coding";
        session = session || decodeURIComponent(seg1);
      } else if (seg0 === "durable" && seg1) {
        route = route || "coding";
        const id = decodeURIComponent(seg1);
        // The open one is only brought back: loading it again would drop an answer still being written.
        if (state.activeDurableId === id) window.dispatchEvent(new CustomEvent("pig-roam:chat", { detail: { address: followed } }));
        else void selectDurableConversation(id);
      }
      if (!route && (session || viewId || tab)) {
        route = tab && ADMIN_TAB_IDS.includes(tab === "~plugins" ? "plugins" : tab) ? "admin" : "coding";
      }
      if (route || tab || session || viewId) {
        applyNavigationTarget({
          route: route || undefined,
          tab: tab || undefined,
          session: session || undefined,
          viewId: viewId || undefined,
        });
      }
    } catch (err) {
      console.error("[pig-roam] invalid deeplink:", rawUrl, err);
    }
  }

  window.addEventListener("pig-roam:open-inspector", (ev: Event) => {
    const detail = (ev as CustomEvent).detail || {};
    if (detail.viewId) {
      activeInspectorId = String(detail.viewId);
    }
    if (detail.tab) {
      (globalThis as any).__pigRoamCodingTab = String(detail.tab);
      window.dispatchEvent(new CustomEvent("pig-roam:coding-tab", { detail: { tab: String(detail.tab) } }));
    }
    scheduleRender();
  });
  window.addEventListener("pig-roam:open-admin", (ev: Event) => {
    const detail = (ev as CustomEvent).detail || {};
    if (detail.tab) {
      openAdminTab(String(detail.tab));
    }
    if (state.activeRoute !== "admin") {
      setState({ activeRoute: "admin" });
    } else {
      scheduleRender();
    }
  });
  window.addEventListener("pig-roam:navigate", (ev: Event) => {
    const detail = (ev as CustomEvent).detail || {};
    applyNavigationTarget(detail);
  });
  window.addEventListener("pig-roam:deeplink", (ev: Event) => {
    const detail = (ev as CustomEvent).detail;
    if (typeof detail === "string") {
      handleDeepLink(detail);
    } else if (detail && typeof detail.url === "string") {
      handleDeepLink(detail.url);
    } else if (detail && typeof detail === "object") {
      applyNavigationTarget(detail);
    }
  });
  window.addEventListener("hashchange", () => {
    // A browser reports a fragment change as popstate first; what that followed is not followed again.
    const followed = window.location.hash === followedHash;
    followedHash = "";
    const h = window.location.hash.replace(/^#\/?/, "");
    if (h && !followed) handleDeepLink("https://pig.local/" + h, true);
  });

  window.addEventListener("pig-roam:workspace-changed", (ev: Event) => {
    const detail = (ev as CustomEvent).detail || {};
    const nextCwd = typeof detail.cwd === "string" ? detail.cwd.trim() : "";
    if (!nextCwd) return;
    setState({
      cwd: nextCwd,
      selectedFile: null,
      selectedFileContent: null,
    });
    const filesRead = filesReadFor === nextCwd;
    void Promise.all([
      filesRead ? null : apiFetch<any>("/api/workspace/files?cwd=" + encodeURIComponent(nextCwd)).catch(() => null),
      apiFetch<any>("/api/workspace/diff?cwd=" + encodeURIComponent(nextCwd)).catch(() => null),
    ]).then(([filesRes, diffRes]) => {
      if (state.cwd !== nextCwd) return;
      setState({
        cwd: typeof filesRes?.cwd === "string" && filesRes.cwd ? filesRes.cwd : nextCwd,
        ...(filesRead ? {} : { workspaceFiles: Array.isArray(filesRes?.files) ? filesRes.files : [] }),
        gitDiff: typeof diffRes?.diff === "string" ? diffRes.diff : "",
      });
    });
  });

  window.addEventListener("keydown", (ev: KeyboardEvent) => {
    const mod = ev.metaKey || ev.ctrlKey;
    if (mod && !ev.shiftKey && !ev.altKey && (ev.key === "1" || ev.key === "2" || ev.key === "3")) {
      ev.preventDefault();
      setRoute(ev.key === "1" ? "home" : ev.key === "2" ? "coding" : "admin");
    }
  });

  function renderTabbedInspector(container: HTMLElement) {
    const insViews = getViews("inspector");
    if (mountedInspectorId) {
      runRenderCleanup("inspector:" + mountedInspectorId);
      mountedInspectorId = "";
    }
    if (insViews.length === 0) {
      container.replaceChildren();
      return 0;
    }
    if (!activeInspectorId || !insViews.some((v) => v.id === activeInspectorId)) {
      const primary = insViews.find((v) => v.id === "pig-roam.coding.inspector") || insViews[0];
      activeInspectorId = primary.id;
    }
    container.replaceChildren();
    const bar = document.createElement("div");
    bar.classList.add("pg-inspector-bar");
    const lbl = document.createElement("span");
    lbl.textContent = "Panel";
    const sel = document.createElement("select");
    sel.title = "Select inspector panel";
    for (const v of insViews) {
      const opt = document.createElement("option");
      opt.value = v.id;
      opt.textContent = v.title || v.id;
      if (v.id === activeInspectorId) opt.selected = true;
      sel.appendChild(opt);
    }
    sel.onchange = () => {
      activeInspectorId = sel.value;
      scheduleRender();
    };
    bar.append(lbl, sel);
    container.appendChild(bar);

    const bodyEl = document.createElement("div");
    bodyEl.classList.add("pg-scroll-column");
    const chosen = insViews.find((v) => v.id === activeInspectorId) || insViews[0];
    const hostEl = document.createElement("div");
    hostEl.className = "pg-slot-view";
    hostEl.classList.add("pg-fill-column");
    hostEl.dataset.viewId = chosen.id;
    hostEl.dataset.plugin = chosen.pluginName;
    bodyEl.appendChild(hostEl);
    try {
      mountedInspectorId = chosen.id;
      const cleanup = chosen.render(hostEl, { shell, state, slot: "inspector", pluginName: chosen.pluginName });
      if (typeof cleanup === "function") renderCleanups.set("inspector:" + chosen.id, cleanup);
    } catch (err) {
      hostEl.textContent = "Plugin render error (" + chosen.id + "): " + String(err);
    }
    container.appendChild(bodyEl);
    return insViews.length;
  }

  function renderAdminPaneNode(node: AdminPaneNode, insViews: RegisteredView[], totalLeaves: number, splitRules: CSSStyleSheet): HTMLElement {
    if (node.type === "split") {
      const splitEl = document.createElement("div");
      splitEl.dataset.paneSplitId = node.id;
      const isRow = node.direction === "row";
      splitEl.className = "pg-admin-split";
      splitEl.dataset.direction = node.direction;
      const rule = addRule(splitRules, '[data-pane-split-id="' + CSS.escape(node.id) + '"]');
      rule.setProperty("--split-ratio", String(node.ratio));

      const paneA = document.createElement("div");
      paneA.appendChild(renderAdminPaneNode(node.a, insViews, totalLeaves, splitRules));

      const handle = document.createElement("div");
      handle.setAttribute("role", "separator");
      handle.setAttribute("aria-orientation", isRow ? "vertical" : "horizontal");
      handle.setAttribute("aria-valuemin", "10");
      handle.setAttribute("aria-valuemax", "90");
      handle.setAttribute("aria-valuenow", String(Math.round(node.ratio * 100)));
      handle.tabIndex = 0;
      handle.title = "Drag or use Arrow keys to resize panes";
      handle.classList.add("pg-admin-grip");
      handle.addEventListener("keydown", (ev: KeyboardEvent) => {
        let delta = 0;
        if (isRow && ev.key === "ArrowLeft") delta = -0.05;
        else if (isRow && ev.key === "ArrowRight") delta = 0.05;
        else if (!isRow && ev.key === "ArrowUp") delta = -0.05;
        else if (!isRow && ev.key === "ArrowDown") delta = 0.05;
        if (delta === 0) return;
        ev.preventDefault();
        const nextRatio = Math.min(0.9, Math.max(0.1, node.ratio + delta));
        adminLayout = updateSplitRatio(adminLayout, node.id, nextRatio);
        saveAdminLayout(adminLayout);
        scheduleRender();
      });

      const paneB = document.createElement("div");
      paneB.appendChild(renderAdminPaneNode(node.b, insViews, totalLeaves, splitRules));

      handle.addEventListener("pointerdown", (ev: PointerEvent) => {
        ev.preventDefault();
        handle.setPointerCapture(ev.pointerId);
        const rect = splitEl.getBoundingClientRect();
        let latestRatio = node.ratio;
        const onMove = (moveEv: PointerEvent) => {
          const span = isRow ? rect.width : rect.height;
          if (span <= 0) return;
          const pos = isRow ? (moveEv.clientX - rect.left) : (moveEv.clientY - rect.top);
          latestRatio = Math.min(0.9, Math.max(0.1, pos / span));
          rule.setProperty("--split-ratio", String(latestRatio));
          handle.setAttribute("aria-valuenow", String(Math.round(latestRatio * 100)));
        };
        const onUp = (upEv: PointerEvent) => {
          handle.removeEventListener("pointermove", onMove);
          handle.removeEventListener("pointerup", onUp);
          handle.removeEventListener("pointercancel", onUp);
          try { handle.releasePointerCapture(upEv.pointerId); } catch (_) {}
          adminLayout = updateSplitRatio(adminLayout, node.id, latestRatio);
          saveAdminLayout(adminLayout);
        };
        handle.addEventListener("pointermove", onMove);
        handle.addEventListener("pointerup", onUp);
        handle.addEventListener("pointercancel", onUp);
      });

      splitEl.append(paneA, handle, paneB);
      return splitEl;
    }

    const leafEl = document.createElement("div");
    leafEl.dataset.paneId = node.id;
    leafEl.classList.add("pg-admin-leaf");

    const bar = document.createElement("div");
    bar.classList.add("pg-admin-bar");

    const tabStrip = document.createElement("div");
    tabStrip.classList.add("pg-admin-tabs");

    for (const tabId of node.tabs) {
      const tabDef = ADMIN_TABS.find((t) => t.id === tabId);
      if (!tabDef) continue;
      const on = node.activeTab === tabId;
      const tabChip = document.createElement("div");
      tabChip.draggable = true;
      tabChip.title = "Drag to move tab to another pane";
      tabChip.className = "pg-admin-tab";
      tabChip.classList.toggle("is-active", on);
      tabChip.addEventListener("auxclick", (ev: MouseEvent) => {
        if (ev.button !== 1 || node.tabs.length <= 1) return;
        ev.preventDefault();
        const updated = updatePaneNode(adminLayout, node.id, (leaf) => {
          const remaining = leaf.tabs.filter((t) => t !== tabId);
          if (remaining.length === 0) return null;
          const nextActive = leaf.activeTab === tabId ? remaining[0] : leaf.activeTab;
          return { ...leaf, tabs: remaining, activeTab: nextActive };
        });
        if (updated) setAdminLayout(updated);
      });
      tabChip.addEventListener("dragstart", (ev: DragEvent) => {
        if (ev.dataTransfer) {
          ev.dataTransfer.effectAllowed = "move";
          ev.dataTransfer.setData("text/plain", JSON.stringify({ fromPaneId: node.id, tabId }));
        }
        tabChip.classList.add("is-dragging");
      });
      tabChip.addEventListener("dragend", () => {
        tabChip.classList.remove("is-dragging");
      });
      const labelBtn = document.createElement("span");
      labelBtn.setAttribute(roamWebAPI.PANE_OPENS, tabId);
      labelBtn.textContent = tabDef.label;
      labelBtn.onclick = () => {
        activeAdminTab = tabId;
        if (tabDef.codingTab) {
          (globalThis as any).__pigRoamCodingTab = tabDef.codingTab;
        }
        const updated = updatePaneNode(adminLayout, node.id, (leaf) => ({ ...leaf, activeTab: tabId }));
        if (updated) setAdminLayout(updated);
      };
      tabChip.appendChild(labelBtn);

      if (node.tabs.length > 1) {
        const closeTab = document.createElement("button");
        closeTab.type = "button";
        closeTab.textContent = "×";
        closeTab.title = roamWebAPI.t("closeTab");
        closeTab.onclick = (e) => {
          e.stopPropagation();
          const updated = updatePaneNode(adminLayout, node.id, (leaf) => {
            const remaining = leaf.tabs.filter((t) => t !== tabId);
            if (remaining.length === 0) return null;
            const nextActive = leaf.activeTab === tabId ? remaining[0] : leaf.activeTab;
            return { ...leaf, tabs: remaining, activeTab: nextActive };
          });
          if (updated) setAdminLayout(updated);
        };
        tabChip.appendChild(closeTab);
      }
      tabStrip.appendChild(tabChip);
    }

    const missingTabs = ADMIN_TABS.filter((t) => !node.tabs.includes(t.id));
    if (missingTabs.length > 0) {
      const addSel = document.createElement("select");
      addSel.title = "Add tab to pane";
      addSel.classList.add("pg-small-action", "pg-admin-add-tab");
      const placeholder = document.createElement("option");
      placeholder.value = "";
      placeholder.textContent = roamWebAPI.t("addTab");
      addSel.appendChild(placeholder);
      for (const mt of missingTabs) {
        const opt = document.createElement("option");
        opt.value = mt.id;
        opt.textContent = mt.label;
        addSel.appendChild(opt);
      }
      addSel.onchange = () => {
        const chosenId = addSel.value;
        if (!chosenId) return;
        activeAdminTab = chosenId;
        const updated = updatePaneNode(adminLayout, node.id, (leaf) => ({
          ...leaf,
          tabs: leaf.tabs.includes(chosenId) ? leaf.tabs : [...leaf.tabs, chosenId],
          activeTab: chosenId,
        }));
        if (updated) setAdminLayout(updated);
      };
      tabStrip.appendChild(addSel);
    }

    const controls = document.createElement("div");
    controls.classList.add("pg-admin-controls");

    const makeCtrlBtn = (label: string, title: string, onClick: () => void) => {
      const b = document.createElement("button");
      b.type = "button";
      b.textContent = label;
      b.title = title;
      b.classList.add("pg-small-action");
      b.onclick = onClick;
      return b;
    };

    const splitLeaf = (direction: "row" | "column") => {
      const altTab = ADMIN_TAB_IDS.find((id) => id !== node.activeTab) || node.activeTab;
      const updated = updatePaneNode(adminLayout, node.id, (leaf): AdminPaneNode => ({
        type: "split",
        id: nextPaneId(),
        direction,
        ratio: 0.5,
        a: leaf,
        b: { type: "leaf", id: nextPaneId(), tabs: [altTab], activeTab: altTab },
      }));
      if (updated) setAdminLayout(updated);
    };

    controls.appendChild(makeCtrlBtn(roamWebAPI.t("splitRight"), "Split pane horizontally", () => splitLeaf("row")));
    controls.appendChild(makeCtrlBtn(roamWebAPI.t("splitDown"), "Split pane vertically", () => splitLeaf("column")));
    if (totalLeaves > 1) {
      controls.appendChild(makeCtrlBtn(roamWebAPI.t("closePane"), "Close this pane", () => {
        const updated = updatePaneNode(adminLayout, node.id, () => null);
        setAdminLayout(updated || defaultAdminLayout(activeAdminTab));
      }));
    }
    controls.appendChild(makeCtrlBtn(roamWebAPI.t("resetLayout"), "Reset admin pane layout", () => {
      setAdminLayout(defaultAdminLayout(activeAdminTab));
    }));
    const faceSettingsBtn = makeCtrlBtn(roamWebAPI.t("settingsFace"), "Open workspace settings", () => {
      roamWebAPI.openSettingsSheet({ target: { kind: "workspace", workspace: "" }, triggerEl: faceSettingsBtn });
    });
    faceSettingsBtn.dataset.adminTabFace = "settings";
    controls.appendChild(faceSettingsBtn);
    const openCodingBtn = makeCtrlBtn(roamWebAPI.t("openInCoding"), "Open in Coding", () => {
      setRoute("coding");
    });
    openCodingBtn.dataset.adminOpenApp = "coding";
    controls.appendChild(openCodingBtn);

    let dragHoverDepth = 0;
    const clearDropHighlight = () => {
      dragHoverDepth = 0;
      leafEl.classList.remove("is-drop-target");
    };
    bar.addEventListener("dragenter", (ev: DragEvent) => {
      ev.preventDefault();
      dragHoverDepth++;
      leafEl.classList.add("is-drop-target");
    });
    bar.addEventListener("dragover", (ev: DragEvent) => {
      ev.preventDefault();
      if (ev.dataTransfer) ev.dataTransfer.dropEffect = "move";
      leafEl.classList.add("is-drop-target");
    });
    bar.addEventListener("dragleave", () => {
      dragHoverDepth = Math.max(0, dragHoverDepth - 1);
      if (dragHoverDepth === 0) clearDropHighlight();
    });
    bar.addEventListener("drop", (ev: DragEvent) => {
      ev.preventDefault();
      clearDropHighlight();
      const raw = ev.dataTransfer?.getData("text/plain") || "";
      if (!raw) return;
      try {
        const payload = JSON.parse(raw);
        const fromPaneId = typeof payload?.fromPaneId === "string" ? payload.fromPaneId : "";
        const draggedTabId = typeof payload?.tabId === "string" ? payload.tabId : "";
        if (!fromPaneId || !draggedTabId || fromPaneId === node.id) return;
        const moved = moveTabBetweenPanes(adminLayout, fromPaneId, node.id, draggedTabId);
        if (moved) {
          activeAdminTab = draggedTabId;
          const movedDef = ADMIN_TABS.find((t) => t.id === draggedTabId);
          if (movedDef?.codingTab) {
            (globalThis as any).__pigRoamCodingTab = movedDef.codingTab;
          }
          setAdminLayout(moved);
        }
      } catch (_) {}
    });

    bar.append(tabStrip, controls);
    leafEl.appendChild(bar);

    const body = document.createElement("div");
    body.classList.add("pg-scroll-column");

    const activeTabDef = ADMIN_TABS.find((t) => t.id === node.activeTab) || ADMIN_TABS[0];
    if (activeTabDef.codingTab) {
      (globalThis as any).__pigRoamCodingTab = activeTabDef.codingTab;
    }
    const chosen = insViews.find((v) => v.id === activeTabDef.viewId) || insViews[0];
    if (activeTabDef.hostedView) {
      const cleanupKey = "adminPane::" + node.id + "::hosted::" + activeTabDef.hostedView;
      runRenderCleanup(cleanupKey);
      const hostEl = document.createElement("div");
      hostEl.className = "pg-slot-view";
      hostEl.classList.add("pg-fill-column", "pg-admin-hosted");
      hostEl.dataset.viewId = activeTabDef.hostedView;
      hostEl.dataset.paneId = node.id;
      body.appendChild(hostEl);
      let hostedDisposed = false;
      let innerDispose: (() => void) | undefined;
      void roamWebAPI.apiFetch<any>("/api/things/workspaces").then((rootSnap) => {
        if (hostedDisposed) return;
        const wsId = String(rootSnap?.info?.workspace || "");
        if (!wsId) {
          hostEl.append(roamWebAPI.createNotAvailable());
          return;
        }
        innerDispose = roamWebAPI.mountHostedView(hostEl, {
          target: { kind: "workspace", workspace: wsId },
          view: activeTabDef.hostedView!,
          piece: [],
          onPiece: () => {},
        });
      }).catch(() => {
        if (!hostedDisposed) hostEl.append(roamWebAPI.createNotAvailable());
      });
      renderCleanups.set(cleanupKey, () => {
        hostedDisposed = true;
        try { innerDispose?.(); } catch (_) {}
      });
    } else if (chosen) {
      const cleanupKey = "adminPane::" + node.id + "::" + chosen.id;
      runRenderCleanup(cleanupKey);
      const hostEl = document.createElement("div");
      hostEl.className = "pg-slot-view";
      hostEl.classList.add("pg-fill-column");
      hostEl.dataset.viewId = chosen.id;
      hostEl.dataset.plugin = chosen.pluginName;
      hostEl.dataset.paneId = node.id;
      body.appendChild(hostEl);
      try {
        const tabHost: roamWebAPI.ViewHost = {
          openTarget(target, face) {
            if (face?.kind === "settings" && (target.kind === "workspace" || target.kind === "thing")) {
              roamWebAPI.openSettingsSheet({ target });
            } else if (target.kind === "person") {
              roamWebAPI.openPersonViewSheet(target.workspace, target.person);
            } else if (target.kind === "group") {
              roamWebAPI.openGroupViewSheet(target.workspace, target.group);
            } else {
              roamWebAPI.pageViewHost.openTarget(target, face);
            }
          },
        };
        const cleanup = roamWebAPI.runInHostedView(() =>
          roamWebAPI.withViewHost(tabHost, () =>
            chosen.render(hostEl, { shell, state, slot: "inspector", pluginName: chosen.pluginName })
          )
        );
        if (typeof cleanup === "function") renderCleanups.set(cleanupKey, cleanup);
      } catch (err) {
        hostEl.textContent = "Plugin render error (" + chosen.id + "): " + String(err);
      }
    }

    leafEl.appendChild(body);
    return leafEl;
  }

  function collectAdminTabsInOrder(node: AdminPaneNode): string[] {
    if (node.type === "leaf") return [...node.tabs];
    return [...collectAdminTabsInOrder(node.a), ...collectAdminTabsInOrder(node.b)];
  }

  // Phone PaneChips + sideways swipe (upstream apps/p4/plugins/layout/pane-chips.tsx:17-134).
  function renderAdminPhoneChips(paneHost: HTMLElement, insViews: RegisteredView[]) {
    const openIds = Array.from(new Set(collectAdminTabsInOrder(adminLayout)));
    const shownId = openIds.includes(activeAdminTab) ? activeAdminTab : (openIds[0] || ADMIN_TAB_IDS[0]);
    activeAdminTab = shownId;
    const shownIndex = openIds.indexOf(shownId);

    const form = document.createElement("div");
    form.className = "pg-pane-chips-form";
    form.dataset.paneLayout = "";

    const chipsBar = document.createElement("div");
    chipsBar.className = "pg-pane-chips-bar";
    chipsBar.dataset.paneChips = "";
    chipsBar.setAttribute("role", "tablist");
    chipsBar.setAttribute("aria-label", "Tabs");

    const goToTab = (id: string) => {
      if (id === shownId) return;
      activeAdminTab = id;
      const res = focusTabInLayout(adminLayout, id);
      if (res.found) setAdminLayout(res.node);
      else scheduleRender();
    };

    for (const id of openIds) {
      const def = ADMIN_TABS.find((t) => t.id === id);
      if (!def) continue;
      const chip = document.createElement("div");
      chip.className = "pg-pane-chip";
      chip.dataset.paneChip = id;
      if (id === shownId) chip.dataset.active = "";
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "pg-pane-chip-btn";
      btn.setAttribute(roamWebAPI.PANE_OPENS, id);
      btn.setAttribute("role", "tab");
      btn.setAttribute("aria-selected", id === shownId ? "true" : "false");
      btn.textContent = def.label;
      btn.onclick = () => goToTab(id);
      chip.append(btn);
      if (openIds.length > 1) {
        const closeBtn = document.createElement("button");
        closeBtn.type = "button";
        closeBtn.className = "pg-pane-chip-close";
        closeBtn.dataset.paneClose = id;
        closeBtn.setAttribute("aria-label", "Close " + def.label);
        closeBtn.textContent = "×";
        closeBtn.onclick = () => {
          const removeFrom = (n: AdminPaneNode): AdminPaneNode | null => {
            if (n.type === "leaf") {
              if (!n.tabs.includes(id)) return n;
              const remaining = n.tabs.filter((t) => t !== id);
              if (remaining.length === 0) return null;
              return { ...n, tabs: remaining, activeTab: n.activeTab === id ? remaining[0] : n.activeTab };
            }
            const a = removeFrom(n.a);
            const b = removeFrom(n.b);
            if (!a && !b) return null;
            if (!a) return b;
            if (!b) return a;
            return { ...n, a, b };
          };
          const next = removeFrom(adminLayout);
          if (next) setAdminLayout(next);
        };
        chip.append(closeBtn);
      }
      chipsBar.append(chip);
    }

    const body = document.createElement("div");
    body.className = "pg-pane-chips-body";
    body.dataset.pane = shownId;
    body.dataset.paneBody = "";

    // Sideways touch/pen swipe (60px threshold, |dx| > 1.5*|dy|, innermost layout only; pane-chips.tsx:90-134).
    let swipeStart: { id: number; x: number; y: number } | undefined;
    body.addEventListener("pointerdown", (ev: PointerEvent) => {
      if (ev.pointerType === "mouse") return;
      const targetEl = ev.target instanceof Element ? ev.target : null;
      if (targetEl?.closest("[data-pane-layout]") !== form) return;
      for (let at: Element | null = targetEl; at !== null && at !== body; at = at.parentElement) {
        const ta = getComputedStyle(at).touchAction;
        if (ta === "none" || ta === "pan-x") return;
      }
      swipeStart = { id: ev.pointerId, x: ev.clientX, y: ev.clientY };
    });
    body.addEventListener("pointerup", (ev: PointerEvent) => {
      const from = swipeStart;
      swipeStart = undefined;
      if (!from || from.id !== ev.pointerId) return;
      const dx = ev.clientX - from.x;
      const dy = ev.clientY - from.y;
      if (Math.abs(dx) >= 60 && Math.abs(dx) > 1.5 * Math.abs(dy)) {
        const neighbour = openIds[shownIndex + (dx < 0 ? 1 : -1)];
        if (neighbour !== undefined) goToTab(neighbour);
      }
    });
    body.addEventListener("pointercancel", () => {
      swipeStart = undefined;
    });

    const activeTabDef = ADMIN_TABS.find((t) => t.id === shownId) || ADMIN_TABS[0];
    if (activeTabDef.codingTab) {
      (globalThis as any).__pigRoamCodingTab = activeTabDef.codingTab;
    }
    const chosen = insViews.find((v) => v.id === activeTabDef.viewId) || insViews[0];
    if (chosen) {
      const cleanupKey = "adminPane::phone::" + chosen.id;
      const hostEl = document.createElement("div");
      hostEl.className = "pg-slot-view";
      hostEl.dataset.viewId = chosen.id;
      hostEl.dataset.plugin = chosen.pluginName;
      body.appendChild(hostEl);
      try {
        const cleanup = chosen.render(hostEl, { shell, state, slot: "inspector", pluginName: chosen.pluginName });
        if (typeof cleanup === "function") renderCleanups.set(cleanupKey, cleanup);
      } catch (err) {
        hostEl.textContent = "Plugin render error (" + chosen.id + "): " + String(err);
      }
    } else {
      body.appendChild(roamWebAPI.createNoView());
    }

    form.append(chipsBar, body);
    paneHost.appendChild(form);
    requestAnimationFrame(() => {
      chipsBar.querySelector("[data-active]")?.scrollIntoView({ block: "nearest", inline: "nearest" });
    });
  }

  // Upstream apps/p4/plugins/admin/admin-app.tsx:143-166 & things/settings-view.tsx:76-95,216:
  // On a phone (<48rem), PaneChips renders only when a tab is explicitly opened (route.value?.kind === "tab"),
  // otherwise the root settings/admin view shows collapsible sections without chips.
  let phoneAdminTabOpen = false;

  function renderAdminPhoneSettings(paneHost: HTMLElement, insViews: RegisteredView[]) {
    const list = document.createElement("div");
    list.dataset.thingsSettings = "narrow";
    list.classList.add("pg-scroll-column", "pg-admin-sections");
    for (let i = 0; i < ADMIN_TABS.length; i++) {
      const tabDef = ADMIN_TABS[i];
      const det = document.createElement("details");
      det.dataset.thingsSection = tabDef.id;
      if (i === 0) det.open = true;
      const sum = document.createElement("summary");
      sum.dataset.thingsSectionToggle = tabDef.id;
      sum.textContent = tabDef.label;
      const openTabBtn = document.createElement("button");
      openTabBtn.type = "button";
      openTabBtn.setAttribute(roamWebAPI.PANE_OPENS, tabDef.id);
      openTabBtn.textContent = "Open tab";
      openTabBtn.classList.add("pg-small-action");
      openTabBtn.onclick = (ev: MouseEvent) => {
        ev.preventDefault();
        ev.stopPropagation();
        activeAdminTab = tabDef.id;
        phoneAdminTabOpen = true;
        scheduleRender();
      };
      sum.append(openTabBtn);
      det.append(sum);
      const body = document.createElement("div");
      body.dataset.thingsSectionFields = tabDef.id;
      const mountBody = () => {
        if (body.childElementCount > 0) return;
        if (tabDef.codingTab) (globalThis as any).__pigRoamCodingTab = tabDef.codingTab;
        const chosen = insViews.find((v) => v.id === tabDef.viewId);
        if (chosen) {
          const hostEl = document.createElement("div");
          hostEl.className = "pg-slot-view";
          hostEl.dataset.viewId = chosen.id;
          body.appendChild(hostEl);
          try {
            const cleanup = chosen.render(hostEl, { shell, state, slot: "inspector", pluginName: chosen.pluginName });
            if (typeof cleanup === "function") renderCleanups.set("adminPane::narrow::" + tabDef.id, cleanup);
          } catch (err) {
            hostEl.textContent = "Plugin render error (" + chosen.id + "): " + String(err);
          }
        }
      };
      if (det.open) mountBody();
      det.addEventListener("toggle", () => {
        if (det.open) mountBody();
      });
      det.append(body);
      list.append(det);
    }
    paneHost.appendChild(list);
  }

  function renderAdminRoute(container: HTMLElement) {
    disposeAdminPaneCleanups();
    container.replaceChildren();
    const wrap = document.createElement("div");
    wrap.classList.add("pg-admin-route", "pg-fill-column");

    const head = document.createElement("div");
    head.classList.add("pg-admin-head");
    const h1 = document.createElement("h1");
    h1.textContent = "Admin & Settings";
    head.append(h1);

    const paneHost = document.createElement("div");
    paneHost.classList.add("pg-clip-column");
    const insViews = getViews("inspector");
    const narrow = typeof window.matchMedia === "function" ? window.matchMedia("(max-width: 47.99rem)").matches : window.innerWidth < 768;
    if (narrow) {
      if (phoneAdminTabOpen) {
        const backBtn = document.createElement("button");
        backBtn.type = "button";
        backBtn.dataset.adminToTree = "";
        backBtn.textContent = "← Sections";
        backBtn.classList.add("pg-small-action");
        backBtn.onclick = () => {
          phoneAdminTabOpen = false;
          scheduleRender();
        };
        head.append(backBtn);
        renderAdminPhoneChips(paneHost, insViews);
      } else {
        renderAdminPhoneSettings(paneHost, insViews);
      }
    } else {
      const adminBody = document.createElement("div");
      adminBody.className = "pg-admin-body";
      // Upstream apps/p4/plugins/admin/admin-tree.tsx:81-118 (AdminTree with useMoveDrop + useWorkspaceDrag).
      const treeNav = document.createElement("nav");
      treeNav.className = "pg-admin-tree";
      treeNav.setAttribute("aria-label", "Workspaces");
      treeNav.dataset.adminTree = "";
      const treeTitle = document.createElement("div");
      treeTitle.className = "pg-admin-tree-title";
      treeTitle.textContent = "Workspaces";
      const moveNoticeHost = document.createElement("div");
      moveNoticeHost.dataset.adminMoveNoticeHost = "";
      const moveErrEl = document.createElement("p");
      moveErrEl.className = "pg-admin-tree-err";
      moveErrEl.dataset.adminMoveError = "";
      moveErrEl.setAttribute("role", "alert");
      moveErrEl.hidden = true;
      const treeListHost = document.createElement("div");
      treeNav.append(treeTitle, moveNoticeHost, moveErrEl, treeListHost);

      let treeDisposed = false;
      let treeKinds: Record<string, roamWebAPI.MoveWorkspaceKindView> = {};
      const treeNodeCleanups: Array<() => void> = [];
      const clearTreeNodes = () => {
        for (const fn of treeNodeCleanups.splice(0)) {
          try { fn(); } catch (_) {}
        }
      };
      const setMoveErr = (msg: string) => {
        moveErrEl.textContent = msg;
        moveErrEl.hidden = !msg;
      };
      const drag = roamWebAPI.createWorkspaceDrag(
        () => treeKinds,
        (item, target) => {
          setMoveErr("");
          void roamWebAPI.handleMoveDrop(
            { ...item, to: target.workspace, toName: target.name },
            {
              noticeHost: moveNoticeHost,
              onMoved: () => { void loadAdminTree(); },
              onError: (msg) => setMoveErr(msg),
            }
          );
        }
      );

      const loadAdminTree = async () => {
        try {
          const root = await roamWebAPI.apiFetch("/api/things/workspaces");
          if (treeDisposed) return;
          if (!root?.info?.workspace) {
            treeListHost.replaceChildren();
            treeListHost.append(roamWebAPI.createNotAvailable());
            return;
          }
          treeKinds = root.workspaceKinds || {};
          clearTreeNodes();
          treeListHost.replaceChildren();
          const ul = document.createElement("ul");
          ul.className = "pg-admin-tree-list";

          const mountNode = async (
            node: { workspace: string; kind: string; name: string; link: boolean },
            parentId: string | undefined,
            pathIds: readonly string[],
            depth: number
          ): Promise<HTMLLIElement> => {
            const li = document.createElement("li");
            const row = document.createElement("div");
            row.className = "pg-admin-tree-row";
            row.dataset.adminWorkspace = node.workspace;
            const labelSpan = document.createElement("span");
            labelSpan.textContent = node.name || node.workspace;
            const gearBtn = roamWebAPI.createSettingsButton(node.workspace, node.name || node.workspace, () => { void loadAdminTree(); });
            row.append(labelSpan, gearBtn);
            treeNodeCleanups.push(
              drag.registerTarget(row, {
                workspace: node.workspace,
                kind: node.kind,
                name: node.name || node.workspace,
                link: Boolean(node.link),
                path: pathIds,
              })
            );
            if (parentId) {
              treeNodeCleanups.push(
                drag.bindSource(row, {
                  workspace: node.workspace,
                  kind: node.kind,
                  parent: parentId,
                  name: node.name || node.workspace,
                })
              );
            }
            li.append(row);

            if (depth < 2 && treeKinds[node.kind]?.leaf === false) {
              try {
                const lvl = depth === 0 ? root : await roamWebAPI.apiFetch("/api/things/workspaces?workspace=" + encodeURIComponent(node.workspace));
                const kids: Array<{ workspace: string; kind: string; name: string; link: boolean }> = Array.isArray(lvl?.children) ? lvl.children : [];
                if (!treeDisposed && kids.length > 0) {
                  const childUl = document.createElement("ul");
                  childUl.className = "pg-admin-tree-children";
                  for (const kid of kids) {
                    childUl.append(await mountNode(kid, node.workspace, [...pathIds, kid.workspace], depth + 1));
                  }
                  li.append(childUl);
                }
              } catch (_) {}
            }
            return li;
          };

          const rootId = String(root.info.workspace);
          const rootLi = await mountNode(
            { workspace: rootId, kind: String(root.info.kind || ""), name: String(root.info.name || "PiG Roam"), link: Boolean(root.link) },
            undefined,
            [rootId],
            0
          );
          if (!treeDisposed) {
            ul.append(rootLi);
            treeListHost.append(ul);
          }
        } catch (err: any) {
          if (!treeDisposed && (err?.status === 403 || err?.status === 404)) {
            treeListHost.replaceChildren();
            treeListHost.append(roamWebAPI.createNotAvailable());
          } else {
            console.error("[pig-roam] loadAdminTree failed:", err);
          }
        }
      };

      renderCleanups.set("adminPane::tree", () => {
        treeDisposed = true;
        clearTreeNodes();
      });
      void loadAdminTree();

      const totalLeaves = countLeaves(adminLayout);
      const splitRules = new CSSStyleSheet();
      const paneArea = renderAdminPaneNode(adminLayout, insViews, totalLeaves, splitRules);
      if (splitRules.cssRules.length) renderCleanups.set("adminPane::splits", adoptStyles(splitRules));
      adminBody.append(treeNav, paneArea);
      paneHost.appendChild(adminBody);
    }

    wrap.append(head, paneHost);
    container.appendChild(wrap);
  }

  const registeredApps = roamWebAPI.composeApps([
    { id: "coding", plugin: "p4.coding", title: "Coding", root: "p4.coding.coding" },
    { id: "home", plugin: "p4.home", title: "Home" },
    { id: "admin", plugin: "p4.chrome", title: "Admin" },
  ]);

  interface ParsedPageAddress {
    readonly target: roamWebAPI.LocateTarget;
    readonly face: roamWebAPI.RouteFace;
    readonly piece: readonly string[];
    readonly pathHint: readonly string[];
    readonly screen: string;
  }

  function parsePageAddress(): ParsedPageAddress | null {
    const pathname = window.location.pathname || "/";
    const params = new URLSearchParams(window.location.search || "");
    const askedApp = params.get("app") || "";
    const askedView = params.get("view") || "";
    const screen = pathname + (window.location.search || "");

    if (pathname.startsWith("/w/")) {
      const rawSegs = pathname.slice(3).split("/").filter(Boolean).map((s) => {
        try { return decodeURIComponent(s); } catch { return s; }
      });
      if (rawSegs.length === 0) return null;
      const wsIds: string[] = [];
      let i = 0;
      while (i < rawSegs.length && rawSegs[i] !== "t" && rawSegs[i] !== "p" && rawSegs[i] !== "g" && rawSegs[i] !== "settings" && rawSegs[i] !== "-") {
        wsIds.push(rawSegs[i]!);
        i++;
      }
      if (wsIds.length === 0) return null;
      const workspace = wsIds[wsIds.length - 1]!;
      let target: roamWebAPI.LocateTarget = { kind: "workspace", workspace };
      if (i + 1 < rawSegs.length && (rawSegs[i] === "t" || rawSegs[i] === "p" || rawSegs[i] === "g")) {
        const marker = rawSegs[i]!;
        const id = rawSegs[i + 1]!;
        i += 2;
        if (marker === "t") target = { kind: "thing", workspace, thing: id };
        else if (marker === "p") target = { kind: "person", workspace, person: id };
        else target = { kind: "group", workspace, group: id };
      }
      let face: roamWebAPI.RouteFace = { kind: "none" };
      let piece: string[] = [];
      if (rawSegs[i] === "settings") {
        face = { kind: "settings" };
      } else if (rawSegs[i] === "-") {
        piece = rawSegs.slice(i + 1);
      }
      if (face.kind !== "settings") {
        if (askedView) face = { kind: "view", view: askedView };
        else if (askedApp) face = { kind: "app", app: askedApp };
      }
      return { target, face, piece, pathHint: wsIds, screen };
    }

    if (askedView || askedApp) {
      const ws = params.get("workspace") || "";
      const th = params.get("thing") || "";
      const pe = params.get("person") || "";
      const gr = params.get("group") || "";
      if (!ws && !th && !pe && !gr && !askedView) return null;
      const target: roamWebAPI.LocateTarget = th
        ? { kind: "thing", workspace: ws, thing: th }
        : pe
          ? { kind: "person", workspace: ws, person: pe }
          : gr
            ? { kind: "group", workspace: ws, group: gr }
            : { kind: "workspace", workspace: ws };
      const face: roamWebAPI.RouteFace = askedView
        ? { kind: "view", view: askedView }
        : { kind: "app", app: askedApp };
      return { target, face, piece: [], pathHint: ws ? [ws] : [], screen };
    }
    return null;
  }

  let activePageCtrl: roamWebAPI.PageViewController | null = null;
  function mountPageAddress(hostEl: HTMLElement, addr: ParsedPageAddress | null): () => void {
    if (!addr) {
      hostEl.append(roamWebAPI.createNotAvailable());
      return () => {};
    }
    let disposed = false;
    const ctrl = new roamWebAPI.PageViewController(hostEl, (nextURL, how) => {
      try {
        if (how === "push") window.history.pushState({}, "", nextURL);
        else window.history.replaceState({}, "", nextURL);
      } catch {}
      if (how === "push") scheduleRender();
    });
    ctrl.setApps(registeredApps);
    activePageCtrl = ctrl;
    ctrl.render({ kind: "loading" });

    void (async () => {
      let target = addr.target;
      if (!target.workspace) {
        try {
          const rootSnap = await apiFetch<any>("/api/things/workspaces");
          const piWs = String(rootSnap?.info?.workspace || "");
          if (piWs) {
            target = target.kind === "workspace"
              ? { kind: "workspace", workspace: piWs }
              : { ...target, workspace: piWs } as roamWebAPI.LocateTarget;
          }
        } catch {}
      }
      if (disposed) return;
      const loc = await roamWebAPI.locateTarget(target);
      if (disposed) return;
      if (loc.kind !== "ready" || !loc.path || loc.path.length === 0) {
        ctrl.render({
          kind: "denied",
          routeTarget: target,
          routePath: addr.pathHint,
          routeApp: addr.face.kind === "app" ? addr.face.app : undefined,
          routePiece: addr.piece,
        });
        return;
      }
      const appPick = addr.face.kind === "settings"
        ? { kind: "none" as const }
        : roamWebAPI.pickApp(addr.face as Exclude<roamWebAPI.RouteFace, { kind: "settings" }>, loc.path, registeredApps);
      if (addr.piece[0] === "~plugins") {
        openAdminTab("plugins");
        renderAdminRoute(hostEl);
        return () => {};
      }
      if (appPick.kind === "app" && addr.face.kind === "app") {
        roamWebAPI.pageViewHost.bindShown(loc.path, appPick.app, addr.screen);
        ctrl.render({
          kind: "app",
          app: appPick.app,
          target,
          path: loc.path,
          piece: addr.piece,
          render: (c, route) => {
            if (appPick.app.id === "admin") {
              renderAdminRoute(c);
              return;
            }
            const parsedCoding = roamWebAPI.codingRouteShape.parse(addr.piece);
            if (parsedCoding?.value === "plugins") {
              openAdminTab("plugins");
              renderAdminRoute(c);
              return;
            }
            const card = document.createElement("div");
            card.className = "pg-things-part";
            card.dataset.thingsAppView = appPick.app.id;
            const h = document.createElement("h2");
            h.className = "pg-me-sec-title";
            h.textContent = appPick.app.title + " · " + (loc.path[loc.path.length - 1]?.name || target.workspace);
            const btn = document.createElement("button");
            btn.type = "button";
            btn.className = "pg-btn-secondary";
            btn.textContent = "Open in " + appPick.app.title;
            btn.onclick = () => {
              if (appPick.app.id === "home") setRoute("home");
              else setRoute("coding");
              void route;
            };
            card.append(h, btn);
            c.append(card);
          },
        });
        return;
      }

      const pick = addr.face.kind === "settings"
        ? ({ kind: "settings" as const })
        : await roamWebAPI.resolveViewOrder(target, {
            where: "page",
            asked: addr.face.kind === "view" ? addr.face.view : undefined,
          });
      if (disposed) return;
      roamWebAPI.pageViewHost.bindShown(loc.path, undefined, addr.screen);
      ctrl.render({
        kind: "target",
        target,
        path: loc.path,
        face: addr.face,
        pick,
        piece: addr.piece,
      });
    })();

    return () => {
      disposed = true;
      if (activePageCtrl === ctrl) activePageCtrl = null;
      ctrl.dispose();
    };
  }

  let followedHash = "";
  function navigateToLocation() {
    followedHash = "";
    if (parsePageAddress()) {
      if (state.activeRoute !== "page") setState({ activeRoute: "page" });
      else scheduleRender();
      return;
    }
    if (state.activeRoute === "page") setState({ activeRoute: "home" });
    const { href, hash, search } = window.location;
    const params = new URLSearchParams(search);
    const explicit = ["route", "tab", "session", "viewId", "inspector", "app"].some((key) => params.has(key));
    const followHash = hash.length > 1 && !explicit;
    if (followHash) followedHash = hash;
    handleDeepLink(followHash ? "/" + hash.replace(/^#\/?/, "") : href, true);
  }
  window.addEventListener("popstate", navigateToLocation);

  function renderMainSlots(mainEl: HTMLElement, draftValue: string) {
    disposeAdminPaneCleanups();
    if (skinRouteCleanup) {
      const fn = skinRouteCleanup;
      skinRouteCleanup = null;
      try { fn(); } catch (_) {}
    }
    unmountSlot("home");
    unmountSlot("transcript");
    unmountSlot("composer");
    mainEl.replaceChildren();
    const activeSkinObj = state.activeSkin ? skins.get(state.activeSkin) : undefined;
    const skinRoute = activeSkinObj?.routes?.find((r) => r.id === state.activeRoute);
    if (activeSkinObj && skinRoute) {
      const routeScroll = document.createElement("div");
      routeScroll.className = "pg-skin-route";
      routeScroll.dataset.skinRoute = skinRoute.id;
      routeScroll.classList.add("pg-scroll-column");
      try {
        const cleanup = skinRoute.render(routeScroll, { shell, state, slot: "main", pluginName: activeSkinObj.pluginName });
        if (typeof cleanup === "function") skinRouteCleanup = cleanup;
      } catch (err) {
        routeScroll.textContent = "Skin route render error (" + skinRoute.id + "): " + String(err);
      }
      mainEl.appendChild(routeScroll);
      return;
    }
    if (state.activeRoute === "home" && getViews("home").length > 0) {
      const homeScroll = document.createElement("div");
      homeScroll.classList.add("pg-scroll-column");
      renderSlotViews(homeScroll, "home");
      const homeView = homeScroll.firstElementChild as HTMLElement | null;
      if (homeView) {
        homeView.classList.add("pg-home-column");
      }
      mainEl.appendChild(homeScroll);
      return;
    }
    if (state.activeRoute === "admin" || state.activeRoute === "plugins") {
      const adminScroll = document.createElement("div");
      adminScroll.classList.add("pg-clip-column");
      renderAdminRoute(adminScroll);
      mainEl.appendChild(adminScroll);
      return;
    }
    if (state.activeRoute === "me") {
      const meScroll = document.createElement("div");
      meScroll.classList.add("pg-scroll-column", "pg-route-inset");
      const cleanup = roamWebAPI.renderMePage(meScroll);
      if (typeof cleanup === "function") skinRouteCleanup = cleanup;
      mainEl.appendChild(meScroll);
      return;
    }
    const pageAddr = parsePageAddress();
    if (state.activeRoute === "page" || pageAddr) {
      const pageHostEl = document.createElement("div");
      pageHostEl.dataset.thingsPageView = "";
      pageHostEl.classList.add("pg-scroll-column", "pg-route-inset");
      mainEl.appendChild(pageHostEl);
      const cleanup = mountPageAddress(pageHostEl, pageAddr);
      if (typeof cleanup === "function") skinRouteCleanup = cleanup;
      return;
    }
    const mainScroll = document.createElement("div");
    mainScroll.classList.add("pg-clip-column");
    if (renderSlotViews(mainScroll, "transcript") > 0) {
      const trView = mainScroll.firstElementChild as HTMLElement | null;
      if (trView) {
        trView.classList.add("pg-clip-column");
      }
    } else {
      renderSlotViews(mainScroll, "home");
    }
    mainEl.appendChild(mainScroll);
    const composerWrap = document.createElement("div");
    composerWrap.classList.add("pg-composer-column");
    renderSlotViews(composerWrap, "composer");
    const ta = composerWrap.querySelector<HTMLTextAreaElement>("textarea");
    if (ta && draftValue && !ta.value) ta.value = draftValue;
    mainEl.appendChild(composerWrap);
  }

  function viewsKeyFor(slot: SlotName): string {
    const ver = slotVersions.get(slot) ?? 0;
    return ver + "::" + getViews(slot).map((v) => v.pluginName + "::" + v.id + ":" + (v.order ?? 50)).join("|");
  }

  let mountedShellMode: "none" | "frame" | "layout" | "fallback" = "none";
  let mountedFrameRevision = -1;
  let mountedOuterEl: HTMLElement | null = null;
  let mountedChromeHost: HTMLElement | null = null;
  let mountedLayoutHost: HTMLElement | null = null;
  let mountedLayoutKey = "";
  let mountedChromeKey = "";
  let mountedSidebarKey = "";
  let mountedMainKey = "";
  let mountedInspectorKey = "";

  function resetMountedShellRefs() {
    if (skinRouteCleanup) {
      const dispose = skinRouteCleanup;
      skinRouteCleanup = null;
      try { dispose(); } catch (err) { console.error("[pig-roam] route cleanup failed", err); }
    }
    for (const key of Array.from(renderCleanups.keys())) runRenderCleanup(key);
    mountedInspectorId = "";
    mountedFrameRevision = -1;
    mountedShellMode = "none";
    mountedOuterEl = null;
    mountedChromeHost = null;
    mountedLayoutHost = null;
    mountedLayoutKey = "";
    mountedChromeKey = "";
    mountedSidebarKey = "";
    mountedMainKey = "";
    mountedInspectorKey = "";
  }

  function ensureBrandMarkAndHarnessNotice(chromeHost: HTMLElement, outer: HTMLElement) {
    // Guarantee PiG branding stays visible when a skin replaces chrome without placing renderBrandMark().
    // The fallback holds a mark too, so it does not count as the skin's own.
    const hasBrand = Array.from(outer.querySelectorAll('[data-pig-roam-brand="1"]'))
      .some((mark) => !mark.closest('[data-pig-roam-brand-fallback="1"]'));
    const existingFallback = chromeHost.querySelector<HTMLElement>('[data-pig-roam-brand-fallback="1"]');
    if (!hasBrand && state.activeSkin) {
      if (!existingFallback) {
        const strip = document.createElement("div");
        strip.setAttribute("data-pig-roam-brand-fallback", "1");
        renderBrandMark(strip, { compact: true });
        const clearBtn = document.createElement("button");
        clearBtn.type = "button";
        clearBtn.textContent = "Default UI";
        clearBtn.title = "Clear active skin and restore default PiG Roam UI";
        clearBtn.className = "pg-small-action";
        clearBtn.onclick = () => setActiveSkin(null);
        strip.appendChild(clearBtn);
        chromeHost.prepend(strip);
      }
    } else if (existingFallback) {
      existingFallback.remove();
    }

    // Show missing harness banner when the active skin requests a harness that is not installed.
    const existingBanner = outer.querySelector<HTMLElement>('[data-pig-roam-missing-harness="1"]');
    if (state.missingHarness) {
      const msg = "Skin requests harness \"" + state.missingHarness + "\" (not installed). Using \"" + (state.activeHarness || "pig") + "\".";
      if (existingBanner) {
        existingBanner.textContent = msg;
      } else {
        const banner = document.createElement("div");
        banner.setAttribute("data-pig-roam-missing-harness", "1");
        banner.textContent = msg;
        chromeHost.appendChild(banner);
      }
    } else if (existingBanner) {
      existingBanner.remove();
    }
  }

  function renderDefaultShell(root: HTMLElement) {
    // Home, Coding and their settings share one subscribed frame. A skin or a hosted page still owns
    // its layout; registry changes alone invalidate the frame's mounted child views.
    const frame = !state.activeSkin && (state.activeRoute === "home" || state.activeRoute === "coding" || state.activeRoute === "settings")
      ? getViews("frame").find((view) => view.id === "roam-frame")
      : undefined;
    if (frame) {
      if (mountedShellMode !== "frame" || mountedOuterEl !== root || mountedFrameRevision !== viewRevision) {
        resetMountedShellRefs();
        root.replaceChildren();
        mountedShellMode = "frame";
        mountedOuterEl = root;
        mountedFrameRevision = viewRevision;
        try {
          const cleanup = frame.render(root, { shell, state, slot: "frame", pluginName: frame.pluginName });
          if (typeof cleanup === "function") renderCleanups.set(frame.pluginName + "::" + frame.id, cleanup);
        } catch (err) {
          console.error("[pig-roam] frame render failed", err);
          const notice = document.createElement("p");
          notice.className = "pg-view-error";
          notice.setAttribute("role", "alert");
          notice.textContent = "PiG Roam could not open this view.";
          root.replaceChildren(notice);
        }
      }
      if (pendingInspector && getViews().some((view) => view.id === pendingInspector)) {
        const viewId = pendingInspector;
        pendingInspector = "";
        window.dispatchEvent(new CustomEvent("pig-roam:panel", { detail: { viewId } }));
      }
      return;
    }
    pendingInspector = "";
    const layoutViews = getViews("layout");
    if (layoutViews.length > 0) {
      const layoutViewsKey = viewsKeyFor("layout");
      const chromeViewsKey = viewsKeyFor("chrome");
      const sidebarViewsKey = viewsKeyFor("sidebar");
      const inspectorViewsKey = viewsKeyFor("inspector");
      const mainViewsKey =
        state.activeRoute +
        "|" + viewsKeyFor("home") +
        "|" + viewsKeyFor("transcript") +
        "|" + viewsKeyFor("composer") +
        (state.activeRoute === "admin" || state.activeRoute === "plugins"
          ? "|" + activeAdminTab + "|" + adminLayoutSig(adminLayout) + "|" + inspectorViewsKey + "|" + adminLayoutVersion
          : state.activeRoute === "page"
            ? "|" + window.location.pathname + window.location.search
            : "");
      const nextInspectorKey = inspectorViewsKey + "|" + activeInspectorId;

      const needsOuterMount =
        mountedShellMode !== "layout" ||
        !mountedOuterEl ||
        !mountedOuterEl.isConnected ||
        !mountedLayoutHost ||
        mountedLayoutKey !== layoutViewsKey;

      if (needsOuterMount) {
        const existingInput = root.querySelector<HTMLTextAreaElement>("textarea");
        const draftValue = existingInput ? existingInput.value : "";

        resetMountedShellRefs();
        root.replaceChildren();
        const outer = document.createElement("div");
        outer.className = "pg-shell";
        const chromeHost = document.createElement("div");
        chromeHost.className = "pg-chrome-host";
        if (renderSlotViews(chromeHost, "chrome") > 0) {
          outer.appendChild(chromeHost);
        }
        const layoutHost = document.createElement("div");
        layoutHost.className = "pg-layout-host";
        layoutHost.classList.add("pg-clip-column");
        renderSlotViews(layoutHost, "layout");
        const sb = layoutHost.querySelector<HTMLElement>('[data-slot="sidebar"]');
        if (sb) renderSlotViews(sb, "sidebar");
        const mn = layoutHost.querySelector<HTMLElement>('[data-slot="main"]');
        if (mn) renderMainSlots(mn, draftValue);
        const ins = layoutHost.querySelector<HTMLElement>('[data-slot="inspector"]');
        if (ins) renderTabbedInspector(ins);
        outer.appendChild(layoutHost);
        ensureBrandMarkAndHarnessNotice(chromeHost, outer);
        if (chromeHost.childElementCount > 0 && !chromeHost.isConnected) {
          outer.insertBefore(chromeHost, layoutHost);
        }
        root.appendChild(outer);

        mountedShellMode = "layout";
        mountedOuterEl = outer;
        mountedChromeHost = chromeHost;
        mountedLayoutHost = layoutHost;
        mountedLayoutKey = layoutViewsKey;
        mountedChromeKey = chromeViewsKey;
        mountedSidebarKey = sidebarViewsKey;
        mountedMainKey = mainViewsKey;
        mountedInspectorKey = nextInspectorKey;
        return;
      }

      if (mountedChromeHost && mountedOuterEl && mountedChromeKey !== chromeViewsKey) {
        const count = renderSlotViews(mountedChromeHost, "chrome");
        ensureBrandMarkAndHarnessNotice(mountedChromeHost, mountedOuterEl);
        if ((count > 0 || mountedChromeHost.childElementCount > 0) && !mountedChromeHost.isConnected) {
          mountedOuterEl.insertBefore(mountedChromeHost, mountedLayoutHost);
        } else if (count === 0 && mountedChromeHost.childElementCount === 0 && mountedChromeHost.isConnected) {
          mountedChromeHost.remove();
        }
        mountedChromeKey = chromeViewsKey;
      } else if (mountedChromeHost && mountedOuterEl) {
        ensureBrandMarkAndHarnessNotice(mountedChromeHost, mountedOuterEl);
      }

      if (mountedLayoutHost && mountedSidebarKey !== sidebarViewsKey) {
        const sb = mountedLayoutHost.querySelector<HTMLElement>('[data-slot="sidebar"]');
        if (sb) renderSlotViews(sb, "sidebar");
        mountedSidebarKey = sidebarViewsKey;
      }

      if (mountedLayoutHost && mountedMainKey !== mainViewsKey) {
        const mn = mountedLayoutHost.querySelector<HTMLElement>('[data-slot="main"]');
        if (mn) {
          const existingInput = mn.querySelector<HTMLTextAreaElement>("textarea");
          const draftValue = existingInput ? existingInput.value : "";
          renderMainSlots(mn, draftValue);
        }
        mountedMainKey = mainViewsKey;
      }

      if (mountedLayoutHost && mountedInspectorKey !== nextInspectorKey) {
        const ins = mountedLayoutHost.querySelector<HTMLElement>('[data-slot="inspector"]');
        if (ins) renderTabbedInspector(ins);
        mountedInspectorKey = nextInspectorKey;
      }
      return;
    }

    resetMountedShellRefs();
    mountedShellMode = "fallback";
    // Preserve composer draft across re-renders
    const existingInput = root.querySelector<HTMLTextAreaElement>("textarea");
    const draftValue = existingInput ? existingInput.value : "";

    root.replaceChildren();
    const shellEl = document.createElement("div");
    shellEl.className = "pg-shell";
    // Chrome header
    const chrome = document.createElement("header");
    chrome.className = "pg-chrome";
    renderBrandMark(chrome);
    const nav = document.createElement("nav");
    nav.className = "pg-nav";
    for (const label of ["Home", "Coding", "Sessions", "Plugins"]) {
      const route = label.toLowerCase();
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "pg-btn";
      btn.classList.toggle("pg-btn-active", state.activeRoute === route);
      btn.dataset.route = route;
      btn.textContent = label;
      btn.onclick = () => setRoute(route);
      nav.append(btn);
    }
    const chromeSlot = document.createElement("div");
    chromeSlot.className = "pg-chrome-slot";
    chromeSlot.dataset.slot = "chrome";
    renderSlotViews(chromeSlot, "chrome");
    const actions = document.createElement("div");
    actions.className = "pg-nav";
    const themeBtn = document.createElement("button");
    themeBtn.type = "button";
    themeBtn.className = "pg-btn";
    themeBtn.dataset.action = "theme";
    themeBtn.textContent = state.theme === "dark" ? "Light" : "Dark";
    themeBtn.onclick = toggleTheme;
    const applyBtn = document.createElement("button");
    applyBtn.type = "button";
    applyBtn.className = "pg-btn pg-btn-primary";
    applyBtn.dataset.action = "apply";
    applyBtn.textContent = state.applying ? "Applying..." : "Apply Plugins";
    applyBtn.disabled = state.applying;
    applyBtn.onclick = () => { void applyPlugins(); };
    actions.append(themeBtn, applyBtn);
    chrome.append(nav, chromeSlot, actions);
    shellEl.appendChild(chrome);

    // Body 3-pane layout
    const body = document.createElement("div");
    body.className = "pg-body";

    // Sidebar
    const sidebar = document.createElement("aside");
    sidebar.className = "pg-sidebar";
    if (renderSlotViews(sidebar, "sidebar") === 0) {
      const hTitle = document.createElement("strong");
      hTitle.textContent = "Harnesses";
      sidebar.appendChild(hTitle);
      const sel = document.createElement("select");
      sel.className = "pg-select";
      const list = state.harnesses.length > 0 ? state.harnesses : [{ id: "pig", name: "pig", binaryPath: "", available: true }];
      for (const h of list) {
        const opt = document.createElement("option");
        opt.value = h.id;
        opt.textContent = h.name || h.id;
        if (h.id === state.activeHarness) opt.selected = true;
        sel.appendChild(opt);
      }
      sel.onchange = () => setHarness(sel.value);
      sidebar.appendChild(sel);

      const sTitle = document.createElement("strong");
      sTitle.textContent = "Sessions (" + state.sessions.length + ")";
      sidebar.appendChild(sTitle);
      for (const s of state.sessions.slice(0, 25)) {
        const item = document.createElement("button");
        item.className = "pg-list-item" + (s.id === state.activeSessionId ? " active" : "");
        const name = document.createElement("span");
        name.textContent = s.title || s.id;
        const harness = document.createElement("span");
        harness.className = "pg-muted";
        harness.textContent = s.harness;
        item.append(name, harness);
        item.onclick = () => selectSession(s);
        sidebar.appendChild(item);
      }
    }
    body.appendChild(sidebar);

    // Main pane
    const main = document.createElement("main");
    main.className = "pg-main";
    const mainScroll = document.createElement("div");
    mainScroll.className = "pg-main-scroll";

    if (state.activeRoute === "home" && renderSlotViews(mainScroll, "home") > 0) {
      main.appendChild(mainScroll);
    } else if (renderSlotViews(mainScroll, "main") > 0 && state.activeRoute !== "coding") {
      main.appendChild(mainScroll);
    } else {
      const transcriptHost = document.createElement("div");
      transcriptHost.className = "pg-slot-section";
      if (renderSlotViews(transcriptHost, "transcript") === 0) {
        if (state.messages.length === 0) {
          const empty = document.createElement("div");
          empty.className = "pg-card";
          const title = document.createElement("strong");
          title.textContent = "PiG Roam Chord AppWeb";
          const detail = document.createElement("div");
          detail.className = "pg-muted";
          detail.textContent = "Live plugin hot-reload active · Harness: " + state.activeHarness + " · Reloads: " + state.hotReloadCount;
          empty.append(title, detail);
          transcriptHost.appendChild(empty);
        } else {
          for (const m of state.messages) {
            const box = document.createElement("div");
            box.className = "pg-msg" + (m.role === "user" ? " pg-msg-user" : "");
            const role = document.createElement("div");
            role.className = "pg-muted";
            role.textContent = m.role + (m.harness ? " · " + m.harness : "");
            const message = document.createElement("div");
            message.textContent = m.content || (m.streaming ? "..." : "");
            box.append(role, message);
            transcriptHost.appendChild(box);
          }
        }
      }
      mainScroll.appendChild(transcriptHost);
      main.appendChild(mainScroll);

      const composerWrap = document.createElement("div");
      composerWrap.className = "pg-composer-wrap";
      if (renderSlotViews(composerWrap, "composer") === 0) {
        const ta = document.createElement("textarea");
        ta.className = "pg-textarea";
        ta.placeholder = "Ask " + state.activeHarness + "... (Cmd/Ctrl+Enter to send)";
        ta.setAttribute("data-pig-roam-composer", "1");
        ta.value = draftValue;
        const row = document.createElement("div");
        row.className = "pg-composer-actions";
        const sendBtn = document.createElement("button");
        sendBtn.className = "pg-btn pg-btn-primary";
        sendBtn.textContent = state.streaming ? "Stop" : "Send";
        sendBtn.onclick = () => {
          if (state.streaming) { void stopRun(); return; }
          const val = ta.value;
          ta.value = "";
          void sendPrompt(val);
        };
        ta.onkeydown = (e) => {
          if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
            e.preventDefault();
            sendBtn.click();
          }
        };
        row.appendChild(sendBtn);
        composerWrap.appendChild(ta);
        composerWrap.appendChild(row);
      }
      main.appendChild(composerWrap);
    }
    body.appendChild(main);

    // Inspector
    const inspector = document.createElement("aside");
    inspector.className = "pg-inspector";
    if (renderSlotViews(inspector, "inspector") === 0) {
      const title = document.createElement("strong");
      title.textContent = "Workspace & Plugins";
      inspector.appendChild(title);
      if (state.lastApplyMessage) {
        const note = document.createElement("div");
        note.className = "pg-card pg-muted";
        note.textContent = state.lastApplyMessage;
        inspector.appendChild(note);
      }
      if (state.selectedFileContent !== null) {
        const pre = document.createElement("pre");
        pre.className = "pg-pre";
        pre.textContent = state.selectedFileContent;
        inspector.appendChild(pre);
      }
      for (const f of state.workspaceFiles.slice(0, 40)) {
        const item = document.createElement("button");
        item.className = "pg-list-item" + (f === state.selectedFile ? " active" : "");
        item.textContent = f;
        item.onclick = () => { void selectFile(f); };
        inspector.appendChild(item);
      }
    }
    body.appendChild(inspector);

    shellEl.appendChild(body);
    root.appendChild(shellEl);
  }

  function scheduleRender() {
    if (renderScheduled || !rootEl) return;
    renderScheduled = true;
    queueMicrotask(() => {
      renderScheduled = false;
      if (rootEl) renderDefaultShell(rootEl);
    });
  }

  const shell: PiGRoamShell & {
    loadPluginFacet: (pluginName: string, digest: string, factory: any) => void;
    syncWebScripts: (set?: WebScriptSet | null) => Promise<void>;
    checkWebScripts: () => Promise<void>;
    watchChat: () => void;
    lendPluginPlace: (el: HTMLElement, place: PluginPlace) => () => void;
    mount: (root: HTMLElement) => void;
  } = {
    hotReloadCount: 0,
    registerView,
    registerTheme,
    registerToolCard,
    getToolCard,
    registerEntryRenderer,
    getEntryRenderer,
    registerPaletteAction,
    getPaletteActions,
    registerShortcutHelp,
    getShortcutHelps,
    registerChromeToolbarItem,
    getChromeToolbarItems,
    registerCodingInspectorTab,
    getCodingInspectorTabs,
    registerSessionSidebarExt,
    getSessionSidebarExts,
    registerComposerExt,
    getComposerExts,
    registerTranscriptHeaderExt,
    getTranscriptHeaderExts,
    registerSkin,
    listSkins,
    getActiveSkin,
    setActiveSkin,
    renderBrandMark,
    getViews,
    renderPluginViews,
    getState: () => state,
    setState,
    subscribe(fn) {
      listeners.add(fn);
      return () => { listeners.delete(fn); };
    },
    apiFetch,
    fetchResponse,
    t: roamWebAPI.t,
    getLocale: roamWebAPI.getLocale,
    setLocale,
    applyPlugins,
    refreshData,
    refreshDurableConversations,
    selectDurableConversation,
    createDurableConversation,
    ensureConversation,
    forkDurableConversation,
    renameSession,
    archiveSession,
    pinSession,
    deleteSession,
    compactSession,
    revertTurn,
    forkSession,
    exportSession,
    uploadAttachment,
    runShellCommand,
    createFile,
    renameFile,
    deleteFile,
    listWorktrees,
    createWorktree,
    removeWorktree,
    listProjects,
    selectProject,
    removeProject,
    connectProvider,
    reloadServer,
    createRemoteInvite,
    inviteLink: roamWebAPI.inviteLink,
    cancelRemoteInvite,
    listRemoteInvites,
    getMcpServers,
    listConnectors,
    toggleMcpServer,
    getSkills,
    getPromptSources,
    getPreferences,
    updatePreferences,
    listBackgroundJobs,
    backgroundRun,
    getLogs,
    getNotificationPrefs,
    setNotificationPrefs,
    editMessageRewind,
    submitFeedback,
    listSchedules,
    saveSchedule,
    deleteSchedule,
    runScheduleNow,
    getSystemResources,
    getConfigFile,
    openConfigFile,
    saveConfigFile,
    sendPrompt,
    steerRun,
    takeQueued,
    stopRun,
    getPendingRequests,
    respondApproval,
    respondClarify,
    respondForm,
    cancelRequest,
    gitStage,
    gitUnstage,
    gitDiscard,
    gitCommit,
    openTerminal,
    closeTerminal,
    resizeTerminal,
    listTerminals,
    pluginAssetUrl,
    selectSession,
    selectFile,
    toggleTheme,
    setRoute,
    setHarness,
    setModel,
    setThinkingLevel,
    loadPluginFacet,
    syncWebScripts,
    checkWebScripts,
    watchChat,
    lendPluginPlace,
    mount(root: HTMLElement) {
      if (!rootEl) followHostGeometry();
      else if (rootEl !== root) {
        resetMountedShellRefs();
        rootEl.replaceChildren();
      }
      rootEl = root;
      navigateToLocation();
      scheduleRender();
    },
  };

  return shell;
}

// The page's words in the person's language, by their English. The bundler is given the plugins with each of their words
// that the catalogs know passed to roamWord; one they have no translation for stays English. The language is read before
// the plugins load and kept for the whole page: changing it loads the page anew.
const LANGUAGE_KEY = "pig-roam.locale";
const LANGUAGE_SECTION_KEY = "pig-roam.locale.me";
let pageLocale = "en";
let pageWords = new Map<string, string>();
const wordsFilled = (text: string, values: unknown[]) =>
  values.length ? text.replace(/\{(\d)\}/g, (_, at) => String(values[Number(at)])) : text;
(globalThis as any).roamWord = (words: string, ...values: unknown[]): string =>
  wordsFilled(pageWords.get(words) ?? words, values);
// Words the catalogs translate in more than one way, with the entry their plugin means.
(globalThis as any).roamWordOf = (entry: string, words: string, ...values: unknown[]): string =>
  wordsFilled(pageWords.get(entry) ?? words, values);

function chosenLocale(preference: unknown): string {
  return roamWebAPI.resolveUILocale(!preference || preference === "system" ? navigator.language : String(preference));
}

async function loadPageWords(): Promise<void> {
  let chosen: string | null = null;
  try { chosen = localStorage.getItem(LANGUAGE_KEY); } catch {}
  if (!chosen || chosen === "en") return;
  const res = await fetch("/api/i18n/page?locale=" + encodeURIComponent(chosen)).catch(() => undefined);
  const answer = res?.ok ? await res.json().catch(() => undefined) : undefined;
  if (!answer?.words) return;
  pageLocale = chosen;
  pageWords = new Map(Object.entries(answer.words as Record<string, string>));
  document.documentElement.lang = chosen;
}

// Keeps the language for the next load, and loads the page again when it is not the one shown. Where nothing is kept, the
// page would load forever, so it stays as it is.
function followLocale(preference: unknown, section?: string) {
  const chosen = chosenLocale(preference);
  if (chosen === pageLocale) return;
  try {
    const failed = localStorage.getItem(LANGUAGE_KEY) === chosen;
    localStorage.setItem(LANGUAGE_KEY, chosen);
    if (localStorage.getItem(LANGUAGE_KEY) !== chosen || (failed && !section)) return;
    if (section) sessionStorage.setItem(LANGUAGE_SECTION_KEY, section);
  } catch {
    return;
  }
  window.dispatchEvent(new CustomEvent("pig-roam:reload"));
  window.location.reload();
}

const shell = createPiGRoamShell();
(globalThis as any).__pigRoamShell = shell;
(globalThis as any).__roamWebAPI = roamWebAPI;

// Register built-in Things views into the Things view registries (upstream apps/p4/plugins/things/views.ts, page-registries.ts).
roamWebAPI.registerWorkspaceView({
  view: "things.what",
  title: "What is here",
  area: "main",
  nests: true,
  plugin: "p4.things",
  render: (container, props) => {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "pg-btn-secondary";
    btn.dataset.thingsHostedWhat = props.workspace;
    btn.textContent = "What is here";
    btn.onclick = () => roamWebAPI.openManageDialog({ workspace: props.workspace, part: "what", triggerEl: btn });
    container.append(btn);
  },
});
roamWebAPI.registerPersonView({
  view: "things.person",
  title: "Person",
  area: "main",
  nests: true,
  plugin: "p4.things",
  render: (container, props) => {
    const wrap = document.createElement("div");
    wrap.dataset.thingsHostedPerson = props.person || "";
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "pg-btn-secondary";
    btn.textContent = "Open person";
    btn.onclick = () => { if (props.person) roamWebAPI.openPersonViewSheet(props.workspace, props.person, btn); };
    wrap.append(btn);
    container.append(wrap);
  },
});
roamWebAPI.registerGroupView({
  view: "things.group",
  title: "Group",
  area: "main",
  nests: true,
  plugin: "p4.things",
  render: (container, props) => {
    const wrap = document.createElement("div");
    wrap.dataset.thingsHostedGroup = props.group || "";
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "pg-btn-secondary";
    btn.textContent = "Open group";
    btn.onclick = () => { if (props.group) roamWebAPI.openGroupViewSheet(props.workspace, props.group, btn); };
    wrap.append(btn);
    container.append(wrap);
  },
});
// Take over Chord's chordFacet registration hook; queued plugin facets are drained inside boot()
// after remote authentication is verified so plugins do not fire unauthenticated /api/* calls
// before redirecting to sign-in.
const pendingFacets: Array<[string, string, any]> = [];
let facetsDrained = false;
(globalThis as any).chordFacet = (pluginName: string, digest: string, factory: any) => {
  if (facetsDrained) {
    shell.loadPluginFacet(pluginName, digest, factory);
  } else {
    pendingFacets.push([pluginName, digest, factory]);
  }
};

function drainQueuedFacets() {
  facetsDrained = true;
  const chordPage = (globalThis as any).chordPage;
  if (chordPage && Array.isArray(chordPage.queued)) {
    const queued = chordPage.queued.splice(0);
    for (const item of queued) {
      if (Array.isArray(item) && item.length >= 3) {
        shell.loadPluginFacet(item[0], item[1], item[2]);
      }
    }
  }
  for (const item of pendingFacets.splice(0)) {
    shell.loadPluginFacet(item[0], item[1], item[2]);
  }
}

const SIGN_IN_STORAGE_KEY = "p4.sign-in";
const SIGN_IN_RETURN_KEY = "p4.sign-in.return";

function isSameOriginURL(input: string): boolean {
  try {
    const resolved = new URL(input, window.location.href);
    return resolved.origin === window.location.origin;
  } catch {
    return false;
  }
}

function readSignInToken(): string {
  try {
    return (localStorage.getItem(SIGN_IN_STORAGE_KEY) || "").trim();
  } catch {
    return "";
  }
}

function isSignInPath(path: string): boolean {
  return ["/_pig-roam/", "/_pi-roam/", "/_p4/"].some(prefix => path.startsWith(prefix + "sign-in/"));
}

let signInRedirectPending = false;
/** Someone is signing out here: where they were is no address for who signs in next. */
let signingOut = false;
function signInFirst() {
  try { localStorage.removeItem(SIGN_IN_STORAGE_KEY); } catch {}
  if (signInRedirectPending) return;
  if (isSignInPath(window.location.pathname)) return;
  signInRedirectPending = true;
  try {
    const back = window.location.pathname + window.location.search + window.location.hash;
    if (!signingOut && back.startsWith("/") && !back.startsWith("//")) {
      sessionStorage.setItem(SIGN_IN_RETURN_KEY, back);
    }
  } catch {}
  window.location.replace("/_pig-roam/sign-in/owner/");
}

/**
 * Sends the sign-in with every request to PiG Roam itself, a plugin's or a skin's plain fetch too, and to no other
 * origin.
 */
function signRequests() {
  const send = globalThis.fetch;
  const fetchResponse = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const url = input instanceof Request ? input.url : String(input);
    const token = readSignInToken();
    if (!token || !isSameOriginURL(url)) return send(input, init);
    if (["/_pig-roam/sign-out", "/_pi-roam/sign-out", "/_p4/sign-out"].includes(new URL(url, window.location.href).pathname)) {
      signingOut = true;
      try {
        const answer = await signed(token, input, init);
        signingOut = answer.ok || answer.status === 401;
        return answer;
      } catch (err) {
        signingOut = false;
        throw err;
      }
    }
    return signed(token, input, init);
  };
  const signed = (token: string, input: RequestInfo | URL, init?: RequestInit) => {
    const headers = new Headers(init?.headers ?? (input instanceof Request ? input.headers : undefined));
    if (!headers.has("Authorization")) headers.set("Authorization", "Bearer " + token);
    return send(input, { ...init, headers });
  };
  globalThis.fetch = fetchResponse as typeof fetch;
}

async function boot() {
  if (!roamWebAPI.isNavigationAPISupported()) {
    const root = document.getElementById("pig-roam-root") || document.body;
    roamWebAPI.renderTooOldNotice(root);
    return;
  }
  // If returning from /_pig-roam/sign-in/owner/ after redeeming a link, restore the original same-origin path.
  try {
    const ret = sessionStorage.getItem("p4.sign-in.return");
    if (ret && ret.startsWith("/") && !ret.startsWith("//") && !isSignInPath(ret)) {
      sessionStorage.removeItem("p4.sign-in.return");
      if (ret !== window.location.pathname + window.location.search + window.location.hash) {
        window.history.replaceState(null, "", ret);
      }
    }
  } catch {}

  // Asked before anything mounts, so a browser that is not signed in goes to the sign-in page without a failed request.
  // Any other trouble is the page's to show.
  signRequests();
  const probe = await fetch("/_pig-roam/signed-in").catch(() => undefined);
  if (probe?.status === 401) {
    signInFirst();
    return;
  }

  if (probe?.headers?.get("X-Pig-Roam-Access") === "shared") shell.setState({ isOwner: false, canSend: false });
  await loadPageWords();
  drainQueuedFacets();
  const root = document.getElementById("pig-roam-root") || document.body;
  shell.mount(root);
  void shell.refreshData().then(() => {
    // The language was changed on the person's own page, which opens again in it.
    try {
      const section = sessionStorage.getItem(LANGUAGE_SECTION_KEY);
      sessionStorage.removeItem(LANGUAGE_SECTION_KEY);
      if (section) window.dispatchEvent(new CustomEvent("pig-roam:me", { detail: { section } }));
    } catch {}
  });
  // Poll runtime status lightly so CLI "pig-roam apply" hot-reloads open browser tabs.
  setInterval(() => { void shell.checkWebScripts(); }, 3000);
  document.addEventListener("visibilitychange", () => { void shell.checkWebScripts(); shell.watchChat(); });
}
if (document.readyState === "loading") {
  document.addEventListener("DOMContentLoaded", boot, { once: true });
} else {
  boot();
}
`
