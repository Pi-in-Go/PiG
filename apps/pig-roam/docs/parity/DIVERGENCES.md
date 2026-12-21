# PiG Roam Intentional Divergences from Upstream `apps/p4`

This document records intentional architectural and security divergences between PiG Roam (`Pi-in-Go/PiG/apps/pig-roam`) and upstream `earendil-works/pi` (`apps/p4`, baseline `v1.10.0` at `23b38e60d3506a7fefc2b31db65e680f4d7a8350`, tracked through `8c9aa787aa4c4f57491f692a10b56f9bd355732b`). Items marked `n/a` in `docs/parity/PORT_MAP.md` trace back to these decisions.

1. **Consolidated Single-Binary Distribution (`cmd/pig-roam` + `cmd/pig-roam-desktop`)**
   - Upstream `apps/p4` ships a Node.js server/CLI (`minimum-node.ts` >= 26.3.1), separate macOS runtime payload staging (`Runtime.swift`), and release scripts.
   - PiG Roam compiles the CLI, HTTP server, Durable session engine, and Chord host into native Go binaries (`pig-roam-cli` and `pig-roam`), eliminating Node runtime version checks (`apps/p4/src/minimum-node.ts`) and external bundle payload staging.

2. **Cross-Platform `mygo` Desktop Shell vs Platform-Native Swift/WinUI (`cmd/pig-roam-desktop`)**
   - Upstream maintains separate Swift/AppKit (`apps/p4-mac`) and C#/WinUI 3 (`apps/p4-windows`) native wrappers.
   - PiG Roam uses official upstream `github.com/egoist/mygo` (`v1.0.0-beta.13`) directly in `cmd/pig-roam-desktop` for macOS, Linux, and Windows while implementing the `ERNDL-1474` `host-bridge` v1 protocol (`piHost` + `pi-host` events, `--safe-area-inset-*`, `--titlebar-area-*`, `appearance`, `route`, `ready`, `bye`, `signedOut`).

3. **Dynamic Skin System (`#13` / `#14` / `#27`, `skins/`)**
   - Upstream provides a single stock React+Elanor web UI.
   - PiG Roam preserves the stock web UI entry (`internal/runtime/web_entry.go`) and adds a dynamic, CSP-safe skin plugin architecture (`skins/dsh`, `skins/hermes`, `skins/opencode`) plus an offline fallback classic workbench (`internal/server/static/`) that runs without Chord.

4. **Strict `#30` Content Security Policy (`internal/server/`, `internal/signin/`, `internal/runtime/`)**
   - PiG Roam enforces strict CSP across all served surfaces (`style-src 'self'`, per-request nonces for Chord/sign-in inline scripts, zero `wasm-unsafe-eval`, zero `eval`/`new Function`, and zero `style="..."` HTML attributes across `internal/` including `internal/server/static/`).

5. **Host-Provided Chord, Durable, and Coding Packages (`Pi-in-Go/PiG`)**
   - Upstream implements or bundles low-level runtime infrastructure inside `apps/p4` (`route-recovery.ts`, `testing.ts` plugin test harness).
   - PiG Roam lives directly inside the `Pi-in-Go/PiG` monorepo (`apps/pig-roam`), delegating Chord runtime/routing recovery (`chord/nextnode/app`), Durable SQLite session storage (`durable`), and AI model/tool primitives (`ai`, `coding`) to `github.com/Pi-in-Go/PiG` and testing Go plugins directly via standard `go test` suites (`internal/runtime`, `internal/server`, `internal/things`).

6. **Local / Self-Hosted Scope vs Cloud Radius Relay (`apps/p4/plugins/radius/*`, `about-radius.tsx`)**
   - Upstream `apps/p4/plugins/radius` (and `home/about-radius.tsx`, `backup/radius*.ts`) integrates with Earendil's hosted Radius cloud account and relay tunneling service.
   - Radius cloud account enrollment and relay tunneling are out of scope for PiG Roam's self-hosted local-first runtime (`n/a`).

7. **Non-product inputs (96 rows)**
   - `apps/p4/bench/` (44) benchmarks the upstream runtime; `apps/p4/docs/` (48) includes documentation and its example views; `apps/p4/scripts/` (3) runs upstream tooling. None ships as a PiG Roam product feature.
   - `plugins/coding/fixtures/rail.ts` is fixture data, not the coding rail itself. Product views keep their own statuses.

8. **TypeScript and browser framework infrastructure (7 rows)**
   - `src/api/v1/web/css.d.ts` declares bundler types; `src/api/v1/testing/{browser,open-page}.ts` drives the upstream browser test harness. PiG Roam tests its own browser surface.
   - `src/things/use-{move,opens-with,view-order}.ts` and `plugins/transcript/transcript-context.ts` bind React hooks and context. This exclusion covers the React lifecycle only, not the views or their behavior.

9. **Server-only terminal emulation (3 rows)**
   - `plugins/terminals/{ghostty,ghostty-module,ghostty-wasm}.ts` are JavaScript bindings, a browser loader and a Node plugin-file loader. Strict CSP precludes browser WASM, and neither JS loader is part of the Go runtime. The VT behavior is required: both binaries embed libghostty-vt 1.0.1, run it with wazero on the server and fall back to a lightweight Go emulator if initialization fails.
   - Classic requests JSON cell frames over the owner-only terminal socket. Existing byte-stream skins remain supported. The browser draws and selects text, forwards keyboard, mouse and touch input, and asks the server to hold frames during selection. No UI view or PiG-blocked subagent row is excluded by this decision.
   - Classic adapts the nine browser helpers to a dialog. Its session folder is the active session's own working directory or, for a new conversation, the workspace. The connected server is the only PTY machine; new and restarted shells remain subject to workspace containment. Hide keeps sockets open; Kill checks the foreground process group first. The `#~side/pi.terminals.pane/<id>` route can only select a terminal attached to this session in this page. Reload closes the sockets; a link never launches a shell or reuses a ticket.

10. **Isolated `~/.pig-roam` Storage Root & `pig-roam eat` Migration (`D681`, `internal/base/`, `internal/cli/eat.go`, `internal/runtime/`)**
    - Upstream `apps/p4` writes instance directories, uploads, global `AGENTS.md`, `mcp.json`, prompts, and skills directly under `~/.pi/p4`.
    - Matching PiG's `D681` storage-isolation rule, PiG Roam unifies its writable storage root across both desktop and CLI binaries under `$PIG_ROAM_HOME` (legacy fallback `$PIGGY_HOME`) or `~/.pig-roam` (`~/.pig-roam/<name>`, `~/.pig-roam/uploads`, `~/.pig-roam/mcp.json`, `~/.pig-roam/prompts`, `~/.pig-roam/skills`, and global context `~/.pig-roam/AGENTS.md`) and never writes to `~/.pi/p4`. Read-only coexistence fallback remains supported for machine `~/.pi/p4/mcp.json`.
    - `pig-roam eat` (alias `pig-roam migrate`) imports portable configuration, `mcp.json`, context docs, prompts, skills, and uploads from upstream `~/.pi/p4` (`p4` / `pi-roam`), legacy `~/.pig-roam` predecessor `~/.piggy` (`piggy`), or legacy `~/.pig/piggy` (`legacy`) into an isolated `~/.pig-roam/imports/<name>` (or `--to`) snapshot without touching the source or executing plugins/extensions. Credentials (`--include-auth`, `0600`) and stopped-instance SQLite databases (`--include-data`) remain opt-in.

11. **PiG Roam Branding Invariant, `PiG/apps/pig-roam` Monorepo & Unified `@pig-roam/*` (`scripts/check-branding.py`)**
    - PiG Roam lives directly inside the `Pi-in-Go/PiG` monorepo as `apps/pig-roam` (`module github.com/Pi-in-Go/PiG/apps/pig-roam`), with mobile/desktop identifiers `PiGRoam.app`, `pig-roam.apk`, and `dev.piingo.pigroam`.
    - Every user-facing string across UI plugins (`internal/runtime/p4gui/`), `web_entry.go`, desktop/CLI output and flags (`pig-roam on ...`, `pig-roam: ...`), domain error/status catalogs, and all six localized i18n catalogs (`internal/i18n/{de,ja,zh,ko,es,fr}/`) must brand the application and host strictly as **PiG Roam** (`pig-roam`) and user storage as `~/.pig-roam/...` — with zero leaks of `Piggy`, `piggy`, `Pi Roam`, `pi-roam`, `p4`, `~/.pi/p4`, `~/.piggy`, `<PisRoot>`, `Pis`, or unbranded `Pi`.
    - Internal plugin/package/DOM contracts are unified under `@pig-roam/*` (`@pig-roam/workspaces`, `@pig-roam/app/v1/web`, `@pig-roam/gui-*`, `@pig-roam/skin-*`), stylesheet attribute `data-pig-roam-plugin-css`, desktop CustomEvents (`pig-roam:navigate`, `pig-roam:workspace-changed`, `pig-roam:deeplink`, `pig-roam:toggle-inspector`, `pig-roam:toggle-theme`), and primary env vars (`PIG_ROAM_HOME`, `PIG_ROAM_ISOLATED_ROOT`, `PIG_ROAM_SUPERVISOR_LISTEN_{FD,FILE}`).
    - Explicitly scoped backwards-compatibility exceptions are limited to: (a) migration copy and subcommands naming the source being imported (`pig-roam eat p4`, `pig-roam eat pi-roam`, `pig-roam eat piggy`, `~/.pi/p4` and legacy `~/.pig/piggy` descriptions in `internal/cli/eat.go` / `internal/cli/cli.go`, and `"Pi / PiG auth.json"` / `"existing Pi or PiG"` in `loginimport` / `auth_providers`), (b) legacy `PIGGY_*` env-var fallbacks in Go helpers, (c) real on-disk compatibility filenames/binaries (`.pi/mcp.json`, `pi-env`, `pi.json`) and `--pi` CLI flag alias, and (d) internal wire/route/CSS/plugin IDs (`piHost`, `pi-host`, `/api/p4/...`, `/_p4/...`, `/_pi-roam/...`, `pi.*`, `p4.*`, `p4__`, `slot: "inspector"`).
    - Enforced permanently via `make branding-check` (`python3 scripts/check-branding.py`) and `.github/workflows/pig-roam-ci.yml`.
