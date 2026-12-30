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
    - Matching PiG's `D681` storage-isolation rule, PiG Roam unifies its writable storage root across both desktop and CLI binaries under `$PIG_ROAM_HOME` or `~/.pig-roam` (`~/.pig-roam/<name>`, `~/.pig-roam/uploads`, `~/.pig-roam/mcp.json`, `~/.pig-roam/prompts`, `~/.pig-roam/skills`, and global context `~/.pig-roam/AGENTS.md`) and never writes to `~/.pi/p4`. Read-only coexistence fallback remains supported for machine `~/.pi/p4/mcp.json`.
    - `pig-roam eat` (alias `pig-roam migrate`) imports portable configuration, `mcp.json`, context docs, prompts, skills, and uploads from upstream `~/.pi/p4` (`p4` / `pi-roam`) or a data folder given by path into an isolated `~/.pig-roam/imports/<name>` (or `--to`) snapshot without touching the source or executing plugins/extensions. Credentials (`--include-auth`, `0600`) and stopped-instance SQLite databases (`--include-data`) remain opt-in.

11. **PiG Roam Branding Invariant, `PiG/apps/pig-roam` Monorepo & Unified `@pig-roam/*` (`scripts/check-branding.py`)**
    - PiG Roam lives directly inside the `Pi-in-Go/PiG` monorepo as `apps/pig-roam` (`module github.com/Pi-in-Go/PiG/apps/pig-roam`), with mobile/desktop identifiers `PiG Roam.app`, `pig-roam.apk`, and `dev.piingo.pigroam`.
    - Every user-facing string across UI plugins (`internal/runtime/roamgui/`), `web_entry.go`, desktop/CLI output and flags (`pig-roam on ...`, `pig-roam: ...`), domain error/status catalogs, and all six localized i18n catalogs (`internal/i18n/{de,ja,zh,ko,es,fr}/`) must brand the application and host strictly as **PiG Roam** (`pig-roam`) and user storage as `~/.pig-roam/...` — with zero leaks of `Pi Roam`, `pi-roam`, `p4`, `~/.pi/p4`, `<PisRoot>`, `Pis`, or unbranded `Pi`.
    - Internal plugin/package/DOM contracts are unified under `@pig-roam/*` (`@pig-roam/workspaces`, `@pig-roam/app/v1/web`, `@pig-roam/gui-*`, `@pig-roam/skin-*`), stylesheet attribute `data-pig-roam-plugin-css`, desktop CustomEvents (`pig-roam:navigate`, `pig-roam:workspace-changed`, `pig-roam:deeplink`, `pig-roam:toggle-inspector`, `pig-roam:toggle-theme`), and primary env vars (`PIG_ROAM_HOME`, `PIG_ROAM_ISOLATED_ROOT`, `PIG_ROAM_SUPERVISOR_LISTEN_{FD,FILE}`).
    - Explicitly scoped backwards-compatibility exceptions are limited to: (a) migration copy and subcommands naming the source being imported (`pig-roam eat p4`, `pig-roam eat pi-roam`, and `~/.pi/p4` descriptions in `internal/cli/eat.go` / `internal/cli/cli.go`, and `"Pi / PiG auth.json"` / `"existing Pi or PiG"` in `loginimport` / `auth_providers`), (b) real on-disk compatibility filenames/binaries (`.pi/mcp.json`, `pi-env`, `pi.json`) and `--pi` CLI flag alias, and (c) internal wire/route/CSS/plugin IDs (`piHost`, `pi-host`, `/api/p4/...`, `/_p4/...`, `/_pi-roam/...`, `pi.*`, `p4.*`, `p4__`, `slot: "inspector"`).
    - The product mark is 28px in the top bar and at the foot of the sidebar, where upstream's is 20px: at 28px each square of the 14-square pig is whole. The owner approved this size on 2026-12-22.
    - Enforced permanently via `make branding-check` (`python3 scripts/check-branding.py`) and `.github/workflows/pig-roam-ci.yml`.

12. **React only inside the plugin library (`internal/pluginlib/`)**
    - The app's own page has no React. Plugins written for upstream's page need it, so the page loads `/_p4/plugin-library/library.js` while one of them is on, and never otherwise. The file holds upstream's `/v1` modules, built from the pinned source, and the packages they use; `/_p4/plugin-library/licenses.txt` has their licenses.
    - The `#30` policy is unchanged: no inline styles or scripts, no code made from text. React and CodeMirror assign `innerHTML` in their own code; no app code does.
    - `go test ./internal/pluginlib` checks that the library makes no code from text and answers both upstream package names.
    - The owner approved this on 2026-12-23, for plugin support only.

13. **It updates itself (`internal/update/`, `pig-roam update`)**
    - Upstream has neither a command that replaces the app nor a notice of a newer version. `pig-roam update` runs `install.sh`, which the program carries, against the copy it runs from. An "Update" button stands in the owner's top bar only while a newer version is out or waits for a restart.
    - Nothing is looked for in a build from source, in a trial with its own root, or with `PI_SKIP_VERSION_CHECK`, `PI_OFFLINE` or `PIG_OFFLINE` set. Nothing is installed unasked. On Windows it names the setup program instead.
    - The download is trusted as the installer's is: HTTPS and the release's `SHA256SUMS`. The signature of `update.json` is not read.
    - The owner approved the command and the notice on 2026-12-23.

14. **Configured public base URL and loopback warning for invites (`internal/server/people_whomay_signin.go`, `internal/runtime/web_entry.go`)**
    - Upstream relies on the optional hosted Radius relay plugin to supply a reachable public invite URL when the server binds to loopback. Because PiG Roam omits hosted Radius (section 6), invite links generated on a loopback desktop instance default to `127.0.0.1`.
    - PiG Roam adds an explicit public base URL (`Config.PublicURL` / `PIG_ROAM_PUBLIC_URL`, plus a validated override field in the Invite sheet when the resolved link is loopback) and warns when an invite link points to localhost.
    - Only `http://` and `https://` base URLs with a non-empty host and no userinfo, query, or fragment are accepted; spoofable `X-Forwarded-*` / `Forwarded` headers are never trusted; invite secrets remain strictly in the `#` fragment. Designed to align with upstream's `PublicAddresses` (`kind: "host"`) seam.
    - The owner approved it on 2026-12-24.

## Look and layout

The stock page looks and behaves as upstream's does. Compare the two running side by side, with the same window,
messages and model, at `8c9aa787aa4c4f57491f692a10b56f9bd355732b`. Section 11 (branding) covers the name, the mark,
the pixel logo and the green and teal colours. Skins (section 3) may look as they like.
The pixel logo is the pig chosen with `/sprite` in the terminal, and the stock pig until one is.
PiG's easter eggs (D87 in PiG) play here as in its terminal: `/pigsayhi` or `/arminsayshi` in a message box, which is then
not sent, and a click on the logo while Home is open. Upstream's page has none, and sends those words to the model.

Every other visible difference is a gap to close, not a decision. A gap becomes a divergence only as a numbered
section above, with the owner's approval. Remove its row when the two match.

| Screen | Upstream | PiG Roam today |
|---|---|---|
| Panes | "New…" in the "+" of a column; keyboard commands that move and split panes | neither; the "+" also offers "Side panel", which lies over the chat under 70rem |
| Window | opens at 1100x720 on a Mac | opens at 1360x860 |
| Start | "Work in <folder>" for a folder without a project; a choice of machine; folders found by word anywhere in the home folder | a chosen folder becomes a place, "Work on <folder>", and is listed in the sidebar; this device only; the browser completes names in the folder shown |
| Search | "New thing…" opens a searchable "New in Global" sheet; "Search messages for …" | "New thing…" opens the Things view with its own list, every provider in it; messages are not offered |
| Changes | comments on lines, sent to the agent together; the agent's own review tools; a conversation picked above the view | none of these; staging, discarding, committing, history and worktrees are in "Git & VCS" in the side panel, which upstream does not have; a changed file outside the chat's folder can't be opened from the view |
| Home, first run | 20 of Global's things on the floor, Backup muted as "Coming soon" and Public address as "Only on this device"; the hosted Radius card; a provider's mark flies to its square | 12 things, none muted; no Radius card; the page changes to Models without the flight |
| Home, providers | Disconnect | removed in its settings |
| Address | `/w/<place>` with `?app=`; a tab or a sheet is in it too | a chat is `#/durable/<id>`, with the view in use and an open sheet after it (`/~side/<view>`, `/~<sheet>`) |
| Tool run | an edit's line numbers open the file at that line, under a chip with the file's name | the same lines, numbers and colours; the numbers are no links and there is no chip |
| Message while the agent works | sent to the agent, which reads it between two steps | held on the server and sent as the next message when the run ends, shown as "Queued (follow-up)"; one-shot `pig` takes no message while it works |
| Settings | "This device" and every other thing has a row with its own menu | only providers have the menu; "Control & harness", "Notes", "Port forwards", "SSH hosts" and "Subagents" stand beside them |
| Signed out | the words alone | the same words, and a field for the owner link, for a phone that can't open the address the command prints |
| Me | profile, preferences with the start app, shortcuts, sign-ins | the same page without the start app, with density and notifications, and "Help and tour" at its foot; this browser's own row in the sign-ins has no Sign out, which is at the page's foot |
| Providers | "New here" opens one alphabetical list with "Compatible endpoint" | the same list, under the providers that already give models, and over an "Advanced" part with defaults, detected keys, the key vault and login import |
| One provider | a compatible endpoint is made in two steps; a changed model field shows its default; "Move…" | it is made in one form; neither of the others |
| Dialogs | rows with a line under each | the same, but the instructions box in Skills and AGENTS.md and the "Add plugin" button still have borders |
| Files | Markdown is drawn with its diagrams; the path goes up to the machine's root; hidden files show only after "Show hidden files" | diagrams in a Markdown file show as their source; the path goes up to the outermost folder PiG Roam has open; hidden files always show |
| Answers | diagrams drawn; formulas by KaTeX | the same Markdown and HTML at the same measures; diagrams as their source; formulas by the browser's MathML in the system's maths font, without equation numbers, and as their TeX when they use a rarer command such as `\over` or `\rule` |
| Code colours | Shiki, in the page; code of any length | the same colours from PiG's highlight.js on the server, which tells fewer names apart; code over 1 MiB, the longest file shown, or code that takes over 5 seconds has none |
| Language | the page changes at once, in every word | the page loads again in the language, with what is typed; words the catalogues do not have, plurals, dates and words the server sends stay English |

Not compared yet: sign-in and sharing.

## Behaviour gaps

Found by running both, or by running the port against its own promise. The rule above holds here too: these are to be
fixed, not decided.

- `pig-roam setup`, and a question the desktop app asks when Node.js or `pig` is missing, have no counterpart upstream.
  They wait for the owner's approval as a divergence.
- An invited person reads the projects they are present in and those projects' chats, and an open chat updates by itself.
  A guest does no more, as upstream's viewer. A member also sends, stops and answers what the agent asks, as upstream's
  participant. The sheets that make an invite say so under the role, which upstream's does not. Upstream's editor or admin also
  makes, configures and shares sessions; here only an owner can. A chat cannot be shared or made private by itself, and
  a chat in no project is only the owner's. What waits behind a run that somebody stops goes to the first page that
  asks, which can be another person's. `/chord` takes only the owner.
- The server parts of all plugins share one process, where upstream runs them in the server. When one ends the process,
  it is named and the others start again without it until the next apply. When no user plugin can be named, as after a
  kill or when memory runs out, all stay stopped until the next apply.
- The state of an MCP server is that of the last check, not of a live connection: the agent connects to MCP servers only
  while it works.
- Backups to a folder upload nothing. The switch is read only, as upstream's is; an exported file holds everything but
  secrets.

## Plugin interface coverage

The file ledger stays pinned to v1.10.0. The separate plugin inventory in
`plugin-interfaces.txt` tracks `earendil-works/pi` at `8c9aa787aa4c4f57491f692a10b56f9bd355732b`.
Run `make closure-check PI_UPSTREAM=/path/to/pi` to compare that checkout;
without a checkout the checks use the pinned inventory. For a deliberate
upgrade, review `go run ./scripts/closure -extract -upstream /path/to/pi`
against the inventory and update this ledger and the revision together.
Use `go run ./scripts/closure -routes -list` to see paths, methods, audiences,
registration wrappers, handler guards and requesting UI modules.

Each row names a plugin/category, then either a production declaration
(`file#symbol`) and a single upstream ID, or a documented exception and
its exact IDs. The extractor qualifies RPCs by contract and tools by factory.
A declaration identifies the local equivalent, **not** complete behavioral
parity or compatibility of the wire format. An exception records remaining
work unless specifically out of scope. Neither promotes a PORT_MAP row.
Only explicit implementation and test references count in generated proof;
`portmap-unproven-baseline.txt` lists the remaining unproven ledger paths.

- **plugin** — PiG Roam has no separately verified seed under this upstream plugin ID. Bundled features may instead live in the shared runtime or a combined GUI module.
- **view** — No declaration-level match for this independently mounted upstream view. A related DOM panel is not evidence for each component, renderer or prop contract.
- **slot** — No verified extension point with this identity. Local DOM mounts, shell state and preferences are not interchangeable with public page slots, side parts and registries.
- **command** — No independent command binding verified. A button, menu entry or server operation alone does not establish command-palette or CLI parity.
- **tool** — No verified agent-facing tool factory with this calling contract. Do not infer tool availability from a related GUI or an internal service.
- **event** — No verified matching subscription or durable entry declaration. Local UI notifications and stream updates are not evidence of cross-plugin delivery.
- **api** — No verified counterpart for the named contract, kind or endpoint. The native runtime and REST adapters do not expose the complete upstream plugin ABI.
- **rpc** — No verified declaration for this specific object member. Methods on another object or another contract version are not substitutes.
- **http** — The host does not claim this HTTP entry point. Sign-in and file operations use the host registry and workspace API; active widget frames are not embedded.
- **radius** — Hosted Radius accounts and relay infrastructure are outside the self-hosted distribution (see section 6).

Remaining flow limits: the embedded terminal uses a server-side VT, not
browser WASM or cross-device process reattachment. HTML previews omit scripts
and styling. SSH host tests check reachability, not authentication. The MCP
editor produces a configuration snippet; it does not install a server.
Run history is not a distributed subagent task queue. Stock `pig` takes no message while it works: one sent
meanwhile waits on the server and follows as the next message. In a chat opened from a session file the run ends when
the last page that shows it leaves. Each saved
conversation runs in one agent session under `<dataDir>/conversation-sessions/`,
rebuilt from the transcript after a fork, a rewind or a compaction. Private workspace creation does not imply atomic moves.

```plugin-closure
agent-to-agent/api !api local:network local:store remote:inbox remote:network-in-effect thing:messages
agent-to-agent/plugin !plugin agent-to-agent
agent-to-agent/rpc !rpc A2AStore.forget A2AStore.inboxOf A2AStore.owedTo A2AStore.owes A2AStore.placed A2AStore.replied A2AStore.sent A2AStore.setInbox A2AStore.started A2AStore.unreplied MessagesKind.answer MessagesKind.list MessagesKind.send MessagesKind.stop MessagesKind.switchTool SessionInbox.setInbox
agent-to-agent/slot !slot selection:network-sessions
agent-to-agent/tool !tool brokerTools:answer brokerTools:list brokerTools:send brokerTools:stop inboxTool:inbox
auth/api internal/roamauth/contract_server.go#local:credential-sign-ins local:credential-sign-ins
auth/api internal/roamauth/contract.go#remote:credential-sign-in remote:credential-sign-in
auth/api !api route:callback
auth/http !http GET:callback
auth/plugin !plugin auth
auth/rpc internal/roamauth/contract.go#rpc:CredentialSignIn.answer CredentialSignIn.answer
auth/rpc internal/roamauth/contract.go#rpc:CredentialSignIn.cancel CredentialSignIn.cancel
auth/rpc internal/roamauth/contract.go#rpc:CredentialSignIn.start CredentialSignIn.start
auth/rpc internal/roamauth/contract_server.go#rpc:CredentialSignIns.adopt CredentialSignIns.adopt
auth/rpc internal/roamauth/contract_server.go#rpc:CredentialSignIns.answer CredentialSignIns.answer
auth/rpc internal/roamauth/contract_server.go#rpc:CredentialSignIns.cancel CredentialSignIns.cancel
auth/rpc internal/roamauth/contract_server.go#rpc:CredentialSignIns.hold CredentialSignIns.hold
auth/rpc internal/roamauth/contract_server.go#rpc:CredentialSignIns.start CredentialSignIns.start
auth/slot !slot registry:credential-flows registry:oauth-returns
auth/view internal/runtime/roamgui/auth_providers/sign_in_form.ts#renderSignInForm component:sign-in-form
auth/view !view component:sign-in-press
backup/api internal/roambackup/own.go#local:onboarding local:onboarding
backup/api internal/roambackup/own.go#remote:list remote:list
backup/api internal/roambackup/own.go#remote:session remote:session
backup/api !api local:catch-up local:deletions local:device local:server local:store local:uploads thing:backup
backup/command !command backup-list backup-machines backup-restore
backup/plugin internal/runtime/plugins_roam_ops.go#plugin:backup backup
backup/rpc internal/roambackup/own.go#rpc:BackupsList.more BackupsList.more
backup/rpc internal/roambackup/own.go#rpc:Onboarding.backupsIn Onboarding.backupsIn
backup/rpc internal/roambackup/own.go#rpc:Onboarding.isNew Onboarding.isNew
backup/rpc internal/roambackup/own.go#rpc:Onboarding.restore Onboarding.restore
backup/rpc internal/roambackup/own.go#rpc:SessionBackup.abort SessionBackup.abort
backup/rpc internal/roambackup/own.go#rpc:SessionBackup.append SessionBackup.append
backup/rpc internal/roambackup/own.go#rpc:SessionBackup.begin SessionBackup.begin
backup/rpc internal/roambackup/own.go#rpc:SessionBackup.describe SessionBackup.describe
backup/rpc internal/roambackup/own.go#rpc:SessionBackup.finish SessionBackup.finish
backup/rpc internal/roambackup/own.go#rpc:SessionBackup.report SessionBackup.report
backup/rpc !rpc BackupKindV1.backupsIn BackupKindV1.isNew BackupKindV1.restore BackupKindV1.setEnabled BackupKindV1.setTarget BackupKindV4.cancelRestore BackupStore.forget BackupStore.has BackupStore.report BackupStore.setEnabled BackupStore.setTarget BackupStore.track CatchUp.failed CatchUp.forget CatchUp.pending CatchUp.reported CatchUp.settle Deletions.deleted Onboarding.cancelRestore ServerBackup.upload Uploads.abort Uploads.append Uploads.begin Uploads.describe Uploads.drain Uploads.finish
backup/slot !slot registry:restore-carry-overs registry:targets selection:live-sessions
backup/view !view component:restore-backup
canvas/api !api local:here local:motion local:store remote:text-view remote:viewer thing:board
canvas/command !command fit redo undo zoom-in zoom-out zoom-reset
canvas/event !event BoardMotion.motion entry:send
canvas/plugin !plugin canvas
canvas/rpc !rpc BoardKindV1.add BoardKindV1.clear BoardKindV1.erase BoardKindV1.point BoardKindV1.readSnapshot BoardKindV1.removeSnapshot BoardKindV1.reorder BoardKindV1.restyle BoardKindV1.retext BoardKindV1.send BoardKindV1.sketch BoardKindV1.takeSnapshot BoardKindV1.transform BoardKindV2.change BoardKindV2.listSnapshots BoardKindV2.readItems BoardKindV3.restore BoardMotion.send BoardViewer.leave BoardViewer.look BoardsHere.leave BoardsHere.look CanvasStore.add CanvasStore.change CanvasStore.clear CanvasStore.drop CanvasStore.erase CanvasStore.restore CanvasStore.textOf
canvas/slot !slot pageSlot:camera pageSlot:undo
canvas/tool !tool change:change draw:draw erase:erase make:make read:read view:view
canvas/view !view view:board
chrome/command internal/runtime/roamgui/chrome_shell/frame.ts#goHome home
chrome/command internal/runtime/roamgui/chrome_shell/language.ts#createLanguagePicker language
chrome/command internal/runtime/roamgui/chrome_shell/frame.ts#account me
chrome/command internal/runtime/roamgui/chrome_shell/plugins-page.ts#createPluginsPage plugins
chrome/command internal/runtime/roamgui/chrome_shell/frame.ts#openPalette switch-app
chrome/command internal/runtime/roamgui/chrome_shell/theme.ts#createThemePicker theme
chrome/command !command apply-plugins restart-server sign-out text-bigger text-reset text-smaller
chrome/plugin internal/runtime/plugins_roam.go#plugin:chrome chrome
chrome/slot internal/runtime/roamgui/chrome_shell/language.ts#createLanguagePicker preference:language
chrome/slot internal/runtime/roamgui/chrome_shell/theme.ts#createAppearanceHold preference:theme
chrome/slot !slot pageSlot:source-notice registry:host-keeps-sign-in registry:host-needs-separate-bar registry:host-phone-rail
chrome/view internal/runtime/roamgui/chrome_shell/plugins-page.ts#createPluginsPage app:plugins
chrome/view internal/runtime/roamgui/chrome_shell/person-initial.ts#createPersonInitial component:person-initial
chrome/view internal/runtime/roamgui/chrome_shell/frame.ts#account modalRoute:me
chrome/view !view component:app-tiles component:title-bar-item component:title-bar-title component:title-bar-view
coding/api !api local:starter-store workspace:project
coding/command !command archive-project close-side-panel delete-project hide-sidebar hide-things new-project new-session new-thing open-inbox open-row-menu pin-session rename-project restore-project settings show-all-things show-content show-sidebar unpin-session
coding/plugin internal/runtime/plugins_roam.go#plugin:coding coding
coding/rpc !rpc StarterStore.decide
coding/slot internal/runtime/roamgui/coding/session-settings.ts#renderSessionSettings sidePart:session-settings
coding/slot !slot mark:pinned pageSlot:area pageSlot:rail-fold pageSlot:rail-level pageSlot:rail-reached pageSlot:rail-started pageSlot:rail-width pageSlot:sidebar pageSlot:sidebar-collapsed registry:rail-actions registry:rail-rows registry:rail-sections selection:pinned-sessions
coding/tool !tool make:make
coding/view internal/runtime/roamgui/coding/coding-app.ts#mountCodingApp app:app
coding/view internal/runtime/roamgui/coding/rail-foot.ts#renderRailFoot component:rail-foot-view
coding/view internal/runtime/roamgui/coding/rail-row-view.ts#renderRailRow component:rail-row-view
coding/view internal/runtime/roamgui/coding/rail-view.ts#renderRailView component:rail-view
coding/view internal/runtime/roamgui/coding/session-here.ts#renderSessionHere component:session-here
coding/view internal/runtime/roamgui/coding/session-strip.ts#renderSessionStrip component:session-strip-view
coding/view internal/runtime/roamgui/coding/start-composer.ts#renderStartComposer component:start-composer
coding/view !view component:screen-title component:session-frame view:project
commands/api !api remote:pi-keys remote:pi-keys-file
commands/command internal/runtime/roamgui/chrome_shell/frame.ts#openPalette open
commands/command !command log-keys
commands/plugin !plugin commands
commands/slot !slot preference:keys registry:menu-opener
commands/view !view component:command-group component:command-item component:command-result-content component:menu-button
context/api !api thing:tools
context/plugin !plugin context
context/rpc !rpc ContextToolsKind.configure ContextToolsKind.switchTool
context/tool !tool config:config configure:configure handoffTool:handoff historyRead:read historySearch:search make:make switchOne:switch
control/api !api local:plugin-lists local:sources local:sources-store remote:agent-plugins remote:plugins thing:tools
control/command !command apply config config-check plugin-cancel plugin-check-updates plugin-install plugin-list plugin-look-up plugin-new plugin-remove plugin-retry plugin-sources plugin-switch plugin-update stop
control/plugin internal/runtime/plugins_roam_ops.go#plugin:control control
control/rpc !rpc AgentPlugins.errors AgentPluginsV3.apply AgentPluginsV3.config AgentPluginsV3.restart AgentPluginsV4.list AgentPluginsV4.switch AgentPluginsV5.checkUpdates AgentPluginsV5.install AgentPluginsV5.removeSource AgentPluginsV5.retrySource AgentPluginsV5.sources AgentPluginsV5.update AgentPluginsV7.new AgentPluginsV9.howStarted ControlPluginsV10.cancel ControlPluginsV11.changes ControlPluginsV4.apply ControlPluginsV4.details ControlPluginsV4.file ControlPluginsV4.more ControlPluginsV4.restart ControlPluginsV4.topics ControlPluginsV6.switch ControlPluginsV7.checkUpdates ControlPluginsV7.install ControlPluginsV7.lookUp ControlPluginsV7.removeSource ControlPluginsV7.retrySource ControlPluginsV7.setAutomatic ControlPluginsV7.update ControlPluginsV9.recheck PluginToolsKind.switchTool SOURCE_METHODS.cancel SOURCE_METHODS.checkUpdates SOURCE_METHODS.install SOURCE_METHODS.lookUp SOURCE_METHODS.removeSource SOURCE_METHODS.retrySource SOURCE_METHODS.setAutomatic SOURCE_METHODS.update SourcesObject.add SourcesObject.list SourcesStore.checked SourcesStore.forget SourcesStore.ran SourcesStore.setAutomatic SourcesStore.updates
control/tool !tool applyTool:apply configTool:config errorsTool:errors listTool:list newTool:new restartTool:restart sourceTools:check_updates sourceTools:install sourceTools:remove sourceTools:retry sourceTools:sources sourceTools:update switchTool:switch
debug/api !api local:followed-tasks remote:session-debug
debug/plugin !plugin debug
debug/rpc !rpc SessionDebug.conversation SessionDebug.entry SessionDebug.inspect SessionDebug.overview SessionDebug.steps
debug/slot !slot sidePart:session-info
docs/api !api remote:docs thing:tools
docs/plugin !plugin docs
docs/rpc !rpc Docs.list Docs.outline Docs.read
docs/tool !tool listTool:list readTool:read
environments/api !api interface:machine local:keeper local:machine-rows remote:machines thing:this-device
environments/plugin internal/runtime/plugins_roam_platform.go#plugin:environments environments
environments/rpc !rpc MachineKeeper.forget MachineKeeper.home MachineKeeper.place MachineKeeper.reconnect MachineKeeper.scratch
environments/slot !slot registry:connections registry:envs registry:fetches registry:hosts registry:machine-settings-parts registry:processes registry:uploads
files/api internal/files/files_service.go#NewFilesService remote:files
files/api internal/files/folders.go#NewFoldersStore remote:folder
files/api internal/files/contract_web.go#DownloadRoutePath route:download
files/api internal/files/contract_web.go#PageRoutePath route:page
files/api internal/files/contract_web.go#UploadRoutePath route:upload
files/api !api local:attach-slots local:file-changes local:folder-rows local:place-folders-of remote:file
files/command internal/runtime/roamgui/files_prompt/files_browser.ts#renderFolderBrowseButton browse
files/http internal/server/files_download.go#Server.handleWorkspaceFileDownload GET:download/:workspace/:machine/*
files/http internal/server/files_page.go#Server.handleFilesPage GET:page/:workspace/:machine/*
files/http !http PUT:upload/:workspace/:machine/*
files/plugin !plugin files
files/rpc internal/files/files_service.go#FilesService.Attach Files.attach
files/rpc internal/files/files_service.go#FilesService.Complete Files.complete
files/rpc internal/files/files_service.go#FilesService.Download Files.download
files/rpc internal/files/files_service.go#FilesService.Entry Files.entry
files/rpc internal/files/files_service.go#FilesService.Info Files.info
files/rpc internal/files/files_service.go#FilesService.Page Files.page
files/rpc internal/files/files_service.go#FilesService.Read Files.read
files/rpc internal/files/files_service.go#FilesService.Search Files.search
files/rpc internal/files/files_service.go#FilesService.Upload Files.upload
files/rpc internal/files/folders.go#FoldersStore.More FolderListing.more
files/rpc internal/files/folders.go#FoldersStore.Reload FolderListing.refresh
files/rpc !rpc AttachSlots.issue AttachSlots.take FileChanges.tell FileShown.refresh Files.folder Files.makeFolder Files.nearestFolder Files.refresh FolderRows.refresh
files/slot internal/files/contract_web.go#NewViewerRegistry registry:viewers
files/slot internal/runtime/roamgui/files_prompt/file_view.ts#renderFilePane sidePart:file
files/slot internal/runtime/roamgui/files_prompt/files_browser.ts#renderFilesPane sidePart:pane
files/slot !slot pageSlot:asked-line pageSlot:conversation-spots pageSlot:show-hidden registry:place-folders registry:types
files/view !view component:file-links component:file-picker component:folder-picker
git/plugin !plugin git
harness/api !api interface:agent-tools local:shows remote:shown-things thing:codemode thing:places
harness/event !event ShownThings.shownPart Shows.shown Shows.shownPart
harness/plugin internal/runtime/plugins_roam.go#plugin:harness harness
harness/rpc !rpc CodemodeKind.configure CodemodeKind.switchCodemode CodemodeKind.switchTool PlacesToolsKind.switchTool PlacesToolsKindV2.switchTool Shows.show Shows.showPart toolSwitches.switchTool
harness/slot !slot registry:held registry:interface-parts registry:kind-tools registry:parts registry:plugins registry:session registry:session-settings registry:settings
harness/tool !tool addMemberTool:add-member archiveTool:archive archivedTool:archived askElevationTool:ask-elevation askTool:ask candidatesTool:candidates config:config configure:configure dropElevationTool:drop-elevation groupTool:group groupsTool:groups hideTool:hide inviteLinkTool:invite-link inviteTool:invite invitesTool:invites make:make makeGroupTool:make-group moveTool:move openTool:open previewInviteTool:preview-invite previewMoveTool:preview-move previewPrivateTool:preview-private removeGroupTool:remove-group removeMemberTool:remove-member removeTool:remove renameGroupTool:rename-group renameTool:rename replyExtension:reply requestSchemaTool:request-schema requestThingTool:request requestsTool:requests restoreTool:restore revokeInviteTool:revoke-invite rolesTool:roles setPrivateTool:set-private setRoleExtraTool:set-role-extra setRoleTool:set-role showThingsTool:show-things switchOne:switch switchesTools:config switchesTools:make switchesTools:switch things:things unsetRoleTool:unset-role withdrawTool:withdraw workspaces:workspaces
home/plugin internal/runtime/plugins_roam.go#plugin:home home
home/slot !slot pageSlot:intro-seen registry:parts
home/view internal/runtime/roamgui/onboarding/home.ts#renderHome app:app
home/view internal/runtime/roamgui/onboarding/home.ts#providerChoice component:provider-choice
home/view !view component:act component:building-logo component:global-things-of component:hero component:mark-flight component:mini component:provider-square component:slot-square component:square-group component:thing-square
host-bridge/command !command pi-look-up
host-bridge/plugin internal/runtime/plugins_roam_workspace.go#plugin:host-bridge host-bridge
host-bridge/slot !slot registry:drag-mentions
html-widgets/api !api local:open-frames local:store remote:frame route:frame thing:widget
html-widgets/event !event entry:send
html-widgets/http !http GET:frame/:workspace/:widget/:version
html-widgets/plugin !plugin html-widgets
html-widgets/rpc !rpc OpenFrames.answer OpenFrames.closed OpenFrames.present OpenFrames.run OpenFrames.seen WidgetFrame.answer WidgetFrame.closed WidgetFrame.present WidgetFrame.seen WidgetKind.changeState WidgetKind.edit WidgetKind.frame WidgetKind.readVersion WidgetKind.report WidgetKind.run WidgetKind.send WidgetKind.writeVersion WidgetsStore.changeState WidgetsStore.clear WidgetsStore.edit WidgetsStore.read WidgetsStore.report WidgetsStore.write
html-widgets/tool !tool changeState:change-state edit:edit errors:errors frames:frames make:make read:read run:run state:state write:write
html-widgets/view !view view:widget
layout/command !command close next-tab previous-tab select-all split-down split-right tab zoom
layout/plugin internal/runtime/plugins_roam.go#plugin:layout layout
layout/view internal/runtime/roamgui/chrome_shell/pane-splits.ts#createPaneSplits component:panes
layout/view !view component:tab component:tab-bar component:tab-menu
markdown-documents/api !api local:store thing:document
markdown-documents/event !event entry:comments
markdown-documents/plugin !plugin markdown-documents
markdown-documents/rpc !rpc DocumentKind.readText DocumentKind.writeText DocumentKindV1.edit DocumentKindV1.readVersion DocumentKindV1.send DocumentKindV1.writeVersion DocumentKindV2.saveUrl DocumentsStore.clear DocumentsStore.newest
markdown-documents/slot !slot pageSlot:comment-drafts pageSlot:editing
markdown-documents/tool !tool edit:edit make:make read:read write:write
markdown-documents/view !view view:document
mcp/api internal/mcp/connection.go#local:connection local:connection
mcp/api internal/mcp/files_store.go#local:files-store local:files-store
mcp/api internal/mcp/sign_ins.go#local:sign-ins local:sign-ins
mcp/api internal/mcp/store.go#local:store local:store
mcp/api internal/mcp/file_status.go#remote:file-status remote:file-status
mcp/api !api local:file-board local:file-credentials local:file-reporters remote:file-auth remote:file-report remote:settings-servers thing:files thing:server
mcp/event !event request:sign-in
mcp/plugin !plugin mcp
mcp/rpc internal/mcp/connection.go#rpc:McpConnection.call McpConnection.call
mcp/rpc internal/mcp/connection.go#rpc:McpConnection.challenge McpConnection.challenge
mcp/rpc internal/mcp/connection.go#rpc:McpConnection.reconnect McpConnection.reconnect
mcp/rpc internal/mcp/files_store.go#rpc:McpFilesStore.clear McpFilesStore.clear
mcp/rpc internal/mcp/files_store.go#rpc:McpFilesStore.set McpFilesStore.set
mcp/rpc internal/mcp/sign_ins.go#rpc:McpSignIns.deleted McpSignIns.deleted
mcp/rpc internal/mcp/sign_ins.go#rpc:McpSignIns.drop McpSignIns.drop
mcp/rpc internal/mcp/sign_ins.go#rpc:McpSignIns.followSource McpSignIns.followSource
mcp/rpc internal/mcp/sign_ins.go#rpc:McpSignIns.keep McpSignIns.keep
mcp/rpc internal/mcp/sign_ins.go#rpc:McpSignIns.makeWithSource McpSignIns.makeWithSource
mcp/rpc internal/mcp/sign_ins.go#rpc:McpSignIns.setTransport McpSignIns.setTransport
mcp/rpc internal/mcp/store.go#rpc:McpStore.clear McpStore.clear
mcp/rpc internal/mcp/store.go#rpc:McpStore.dropToken McpStore.dropToken
mcp/rpc internal/mcp/store.go#rpc:McpStore.forget McpStore.forget
mcp/rpc internal/mcp/store.go#rpc:McpStore.ids McpStore.ids
mcp/rpc internal/mcp/store.go#rpc:McpStore.make McpStore.make
mcp/rpc internal/mcp/store.go#rpc:McpStore.setToken McpStore.setToken
mcp/rpc internal/mcp/store.go#rpc:McpStore.setTransport McpStore.setTransport
mcp/rpc !rpc FileBoard.put McpFileAuth.token McpFileAuth.unauthorized McpFileCredentials.challenge McpFileCredentials.drop McpFileCredentials.keep McpFileCredentials.token McpFileCredentials.unauthorized McpFileReport.report McpFilesKind.signIn McpFilesKind.signOut McpFilesKind.startSignIn McpFilesKindV1.set McpFilesStore.addPending McpFilesStore.dropSignIn McpFilesStore.forget McpFilesStore.setSignIn McpFilesStore.withSignIns McpServerV1.call McpServerV1.reconnect McpServerV1.setTransport McpServerV2.signIn McpServerV2.signOut McpServerV2.startSignIn McpServerV5.setAlias McpSignIns.make McpSignIns.setAlias McpStore.recover McpStore.setAlias
mcp/slot internal/mcp/contract_server.go#ServeSignInSources registry:sign-in-sources
mcp/tool !tool askSignIn:ask-sign-in config:config configure:configure make:make reconnect:reconnect
mentions/api !api local:expansion remote:mentions
mentions/plugin !plugin mentions
mentions/rpc !rpc Expansion.expand Mentions.check
mentions/slot internal/mentions/contract_web.go#NewMentionTypeRegistry registry:types
mentions/slot !slot registry:expanders registry:slash-rewrites
model-tools/api !api local:store thing:tools
model-tools/plugin !plugin model-tools
model-tools/rpc !rpc ModelToolsKind.switchTool ModelToolsStore.remove ModelToolsStore.set ModelToolsStore.switchTool
model-tools/tool !tool classifyTool:classify config:config imagesTool:generate-images make:make modelsTool:models switchOne:switch
onboarding/api !api local:store remote:tracks
onboarding/command internal/runtime/roamgui/onboarding/tour_steps.ts#skipTour end-tour
onboarding/command internal/runtime/roamgui/onboarding/tour_steps.ts#nextStep next-step
onboarding/command internal/runtime/roamgui/onboarding/tour_steps.ts#prevStep previous-step
onboarding/plugin !plugin onboarding
onboarding/rpc !rpc Onboarding.finish Onboarding.open Onboarding.reach OnboardingStore.finish OnboardingStore.opened OnboardingStore.reach OnboardingStore.workspaceOf
onboarding/view internal/runtime/roamgui/onboarding/web.ts#renderHub app:app
onboarding/view internal/runtime/roamgui/onboarding/tour_stage.ts#renderShowAroundChip component:show-around
ports/api !api local:machine-ports remote:forwards-on thing:forwards
ports/plugin !plugin ports
ports/rpc !rpc PortsKind.close PortsKind.closePort PortsKind.forwardPort PortsKind.forwardsOn PortsKind.open PortsKind.setPublic PortsKind.switchTool
ports/slot !slot registry:carriers
ports/tool !tool closeTool:close listTool:list openTool:open
preferences/api internal/preferences/contract_server.go#local:store local:store
preferences/api internal/preferences/contract.go#remote:mine remote:mine
preferences/plugin !plugin preferences
preferences/rpc internal/preferences/contract.go#rpc:MyPreferences.set MyPreferences.set
preferences/rpc internal/preferences/contract_server.go#rpc:PreferenceStore.set PreferenceStore.set
preferences/slot !slot registry:declarations registry:profile-rows registry:sections registry:views
preferences/view !view component:choice
prompt/api internal/prompt/agents_files_object.go#local:agents-files-at local:agents-files-at
prompt/api internal/prompt/agents_files_store.go#local:agents-files-store local:agents-files-store
prompt/api internal/prompt/skills_object.go#local:skills-at local:skills-at
prompt/api internal/prompt/store.go#local:store local:store
prompt/api internal/prompt/templates_object.go#local:templates-at local:templates-at
prompt/api internal/prompt/agents_files_list.go#remote:agents-files-list remote:agents-files-list
prompt/api internal/prompt/skills_list.go#remote:skills-list remote:skills-list
prompt/api internal/prompt/templates_list.go#remote:templates-list remote:templates-list
prompt/api !api local:skills-store local:templates-store thing:agents-files thing:instructions thing:skills thing:templates
prompt/plugin !plugin prompt
prompt/rpc internal/prompt/agents_files_store.go#rpc:AgentsFilesStore.clear AgentsFilesStore.clear
prompt/rpc internal/prompt/agents_files_store.go#rpc:AgentsFilesStore.set AgentsFilesStore.set
prompt/rpc internal/prompt/store.go#rpc:PromptStore.clear PromptStore.clear
prompt/rpc internal/prompt/store.go#rpc:PromptStore.set PromptStore.set
prompt/rpc !rpc AgentsFilesKind.set InstructionsKind.set SkillsKind.set Store.clear Store.set TemplatesKind.set
prompt/slot !slot pageSlot:instructions-saves
prompt/tool !tool makeAgentsFiles:make makeInstructions:make makeSkills:make makeTemplates:make readAgentsFiles:config readInstructions:read readSkills:config readTemplates:config setAgentsFiles:configure setSkills:configure setTemplates:configure writeInstructions:write
providers/api internal/providers/contract_server.go#local:model-provider-account local:model-provider-account
providers/api internal/providers/contract_server.go#local:model-providers local:model-providers
providers/api internal/providers/contract_server.go#local:session-model-set local:session-model-set
providers/api internal/providers/contract.go#remote:model-provider-models remote:model-provider-models
providers/api internal/providers/contract.go#remote:session-models remote:session-models
providers/api !api interface:model-provider local:models-keeper local:provider-catalog local:provider-model-rows local:provider-setup local:provider-variables remote:keys remote:model-provider-prompt-cache remote:worker-definitions thing:amazon-bedrock thing:ant-ling thing:anthropic thing:azure thing:baseten thing:cerebras thing:cloudflare-ai-gateway thing:cloudflare-workers-ai thing:compatible thing:deepseek thing:fireworks thing:github-copilot thing:google thing:google-vertex thing:groq thing:huggingface thing:kimi-coding thing:meta thing:minimax thing:minimax-cn thing:mistral thing:moonshotai thing:moonshotai-cn thing:nvidia thing:openai thing:openai-codex thing:opencode thing:opencode-go thing:openrouter thing:qwen-token-plan thing:qwen-token-plan-cn thing:qwen-token-plan-individual thing:qwen-token-plan-individual-cn thing:radius thing:together thing:typesafe thing:vercel-ai-gateway thing:xai thing:xiaomi thing:xiaomi-token-plan-ams thing:xiaomi-token-plan-cn thing:xiaomi-token-plan-sgp thing:zai thing:zai-coding-cn
providers/command !command change-model thinking-level
providers/plugin internal/runtime/plugins_roam_platform.go#plugin:providers providers
providers/rpc internal/providers/contract_server.go#rpc:ModelProviderStore.authorize ModelProviderStore.authorize
providers/rpc internal/providers/contract_server.go#rpc:ModelProviderStore.create ModelProviderStore.create
providers/rpc internal/providers/contract_server.go#rpc:ModelProviderStore.device ModelProviderStore.device
providers/rpc internal/providers/contract_server.go#rpc:ModelProviderStore.remove ModelProviderStore.remove
providers/rpc internal/providers/contract_server.go#rpc:ModelProviderStore.replace ModelProviderStore.replace
providers/rpc internal/providers/contract_server.go#rpc:ModelProviderStore.settle ModelProviderStore.settle
providers/rpc internal/providers/contract.go#rpc:SessionModels.definition SessionModels.definition
providers/rpc internal/providers/contract.go#rpc:SessionModels.list SessionModels.list
providers/rpc !rpc CONFIG_METHODS.model CONFIG_METHODS.replaceConfig CONFIG_METHODS.setConnection CONFIG_METHODS.setHeader CONFIG_METHODS.setModel CONFIG_METHODS.setOverride CONFIG_METHODS.signInAt ModelProviderAccount.bound ModelProviderAccount.definition ModelProviderAccount.model ModelProviderAccount.refresh ModelProviderStore.catalogAuth ModelProviderStore.createConnected ModelProviderStore.createKept ModelProviderStore.logins ModelProviderStore.ownerValues ModelProviderStore.placeOf ModelProviderStore.replaceConfig ModelProviderStore.request ModelProviderStore.saveCatalog ModelProviderStore.setConnection ModelProviderStore.setHeader ModelProviderStore.setHeaderValue ModelProviderStore.setKeyValue ModelProviderStore.setModel ModelProviderStore.setOverride ModelProviderStore.setPromptCache ModelProviderStore.settleKept ModelProviderStore.signInAt ModelProviderV1.authorize ModelProviderV1.signInAgain ModelProviderV3.refreshModels ModelProviderV4.setPromptCache ProviderCatalog.refresh ProviderKeys.setHeader ProviderKeys.setKey ProviderKeys.values ProviderVariables.read SessionModels.typed WorkerDefinitions.definition builtInModelProvider.model builtInModelProvider.replaceConfig builtInModelProvider.setConnection builtInModelProvider.setHeader builtInModelProvider.setModel builtInModelProvider.setOverride builtInModelProvider.signInAt
providers/slot !slot pageSlot:recent-providers registry:code registry:model-definitions registry:model-provider-types registry:typed-models
providers/tool !tool configTools:config configTools:configure modelsTool:models
providers/view internal/runtime/roamgui/auth_providers/model_picker.ts#renderModelPicker component:model-picker
providers/view !view component:model-choices component:model-commands component:models-refreshed-row component:models-row component:prompt-cache-settings component:provider-mark component:thinking-choices
public-address/api !api local:store thing:address
public-address/plugin !plugin public-address
public-address/rpc !rpc PublicAddressKind.change PublicAddressStore.change
public-address/tool !tool config:config configure:configure
radius/api !radius local:account-sign-in local:api local:channels local:credential local:device-agent local:device-forwards local:holder local:mcp-sync local:models-offered local:provider-sync local:remote local:reported-access local:store local:sync remote:machines remote:my-link remote:targets remote:this-device thing:account thing:machine thing:models
radius/command !radius radius-login radius-logout radius-open radius-pis radius-status
radius/plugin !radius radius
radius/rpc !radius DeviceForwardsStore.close DeviceForwardsStore.open DeviceForwardsStore.setPublic McpSync.gone McpSync.setOn McpSync.writeSwitch ProviderSync.gone ProviderSync.setOn ProviderSync.writeSwitch RadiusAccount.replaceDevice RadiusAccount.setDevice RadiusAccountSignIn.adopt RadiusAccountSignIn.carried RadiusAccountSignIn.carriedHeld RadiusAccountSignIn.signIn RadiusAccountSignIn.signOut RadiusAccountSignIn.startCommandSignIn RadiusAccountSignIn.token RadiusAccountV1.addMachine RadiusAccountV1.cancel RadiusAccountV1.setModels RadiusAccountV1.setSync RadiusAccountV1.signIn RadiusAccountV1.signOut RadiusAccountV2.setTools RadiusAccountV3.setRemote RadiusAccountV4.signInWith RadiusAccountV5.setModels RadiusAccountV7.enroll RadiusAccountV8.setRemoteName RadiusApi.enroll RadiusApi.list RadiusApi.remove RadiusChannels.forget RadiusChannels.target RadiusCredential.authorize RadiusCredential.credential RadiusCredential.credentialHeld RadiusCredential.settle RadiusCredential.signIn RadiusCredential.signOut RadiusDeviceAgent.disable RadiusDeviceAgent.enable RadiusDeviceAgent.read RadiusDeviceAgent.replace RadiusMachines.remove RadiusModelsOffered.definition RadiusModelsOffered.refresh RadiusRemote.setName RadiusRemote.setOn RadiusStore.clear RadiusStore.report RadiusStore.set RadiusSync.add RadiusSync.gone RadiusSync.made RadiusSync.setOn RadiusSync.wake RadiusSync.writeSwitch RadiusTargets.target RadiusThisDevice.replaceDevice RadiusThisDevice.setDevice
radius/slot !radius registry:access
radius/view !radius component:mark component:sign-in
runner/plugin internal/runtime/plugins_roam.go#plugin:runner runner
search/api !api local:index remote:feed remote:history remote:sessions
search/command !command messages
search/plugin !plugin search
search/rpc !rpc SearchFeed.bookmark SearchFeed.index SearchFeed.trim SearchHistory.search SearchIndex.bookmark SearchIndex.history SearchIndex.index SearchIndex.matches SearchIndex.matchingSessions SearchIndex.remove SearchIndex.trim SearchIndex.visibleMatches SessionSearch.search
secrets/api internal/secrets/encrypted_value_store.go#local:encrypted-value-store local:encrypted-value-store
secrets/api internal/roamsecrets/server.go#local:file-provisioner local:file-provisioner
secrets/api internal/secrets/contract.go#local:secrets local:secrets
secrets/api internal/roamsecrets/vault_migration.go#local:vault-migration local:vault-migration
secrets/api !api interface:vault local:vault-carry-over remote:recovery remote:vault-settings thing:file thing:macos-keychain thing:settings
secrets/plugin internal/runtime/plugins_roam_platform.go#plugin:secrets secrets
secrets/rpc internal/roamsecrets/server.go#rpc:EncryptedValueStore.advance EncryptedValueStore.advance
secrets/rpc internal/secrets/encrypted_value_store.go#rpc:EncryptedValueStore.discard EncryptedValueStore.discard
secrets/rpc internal/secrets/encrypted_value_store.go#rpc:EncryptedValueStore.insert EncryptedValueStore.insert
secrets/rpc internal/roamsecrets/server.go#rpc:EncryptedValueStore.move EncryptedValueStore.move
secrets/rpc internal/secrets/encrypted_value_store.go#rpc:EncryptedValueStore.read EncryptedValueStore.read
secrets/rpc internal/roamsecrets/server.go#rpc:EncryptedValueStore.registerKey EncryptedValueStore.registerKey
secrets/rpc internal/secrets/encrypted_value_store.go#rpc:EncryptedValueStore.remove EncryptedValueStore.remove
secrets/rpc internal/secrets/encrypted_value_store.go#rpc:EncryptedValueStore.replace EncryptedValueStore.replace
secrets/rpc internal/roamsecrets/server.go#rpc:EncryptedValueStore.vaultSelection EncryptedValueStore.vaultSelection
secrets/rpc internal/roamsecrets/server.go#rpc:FileVaultProvisioner.provision FileVaultProvisioner.provision
secrets/rpc internal/secrets/contract.go#rpc:Secrets.get Secrets.get
secrets/rpc internal/roamsecrets/server.go#rpc:Secrets.keepOnly Secrets.keepOnly
secrets/rpc internal/secrets/contract.go#rpc:Secrets.put Secrets.put
secrets/rpc internal/secrets/contract.go#rpc:Secrets.remove Secrets.remove
secrets/rpc internal/secrets/contract.go#rpc:Secrets.replace Secrets.replace
secrets/rpc internal/roamsecrets/vault_migration.go#rpc:VaultMigration.cancel VaultMigration.cancel
secrets/rpc internal/roamsecrets/vault_migration.go#rpc:VaultMigration.finish VaultMigration.finish
secrets/rpc internal/roamsecrets/vault_migration.go#rpc:VaultMigration.prepare VaultMigration.prepare
secrets/rpc internal/roamsecrets/vault_migration.go#rpc:VaultMigration.status VaultMigration.status
secrets/rpc internal/roamsecrets/vault_migration.go#rpc:VaultMigration.switchVault VaultMigration.switchVault
secrets/rpc !rpc EncryptedValueStore.adopt EncryptedValueStore.dropSource Secrets.seal Secrets.stageRecoveryKey Secrets.unseal Secrets.unstageRecoveryKey VaultCarryOver.attempt VaultRecovery.recoveryKey VaultSettings.change VaultSettings.inventory
secrets/slot !slot registry:backends
secrets/view !view component:recovery-key-row
sessions/api internal/sessions/defaults.go#local:defaults-store local:defaults-store
sessions/api internal/sessions/facts.go#local:facts-publisher local:facts-publisher
sessions/api internal/sessions/worker_conversation.go#local:followed-conversation local:followed-conversation
sessions/api internal/roamsessions/presence.go#local:here-rows local:here-rows
sessions/api internal/roamsessions/presence.go#local:presences local:presences
sessions/api internal/sessions/session_access.go#local:session-of local:session-of
sessions/api internal/sessions/store.go#local:store local:store
sessions/api internal/sessions/contract.go#remote:agent-things remote:agent-things
sessions/api internal/roamsessions/own.go#remote:here remote:here
sessions/api internal/sessions/contract.go#remote:own-agent remote:own-agent
sessions/api internal/roamsessions/own.go#remote:presence remote:presence
sessions/api internal/roamsessions/own.go#remote:recent-folders remote:recent-folders
sessions/api internal/sessions/contract.go#remote:start remote:start
sessions/api !api local:given-rows local:place-folders remote:agent-conversation remote:control remote:conversation-choice remote:deliveries thing:agent thing:defaults workspace:session
sessions/command !command archive change-location default-location default-model default-thinking delete make-default move rename restore switch
sessions/event !event entry:chat
sessions/plugin internal/runtime/plugins_roam.go#plugin:sessions sessions
sessions/rpc internal/sessions/store.go#rpc:AgentStore.insert AgentStore.insert
sessions/rpc internal/sessions/store.go#rpc:AgentStore.moveLocation AgentStore.moveLocation
sessions/rpc internal/sessions/store.go#rpc:AgentStore.remove AgentStore.remove
sessions/rpc internal/sessions/store.go#rpc:AgentStore.report AgentStore.report
sessions/rpc internal/sessions/store.go#rpc:AgentStore.setCompaction AgentStore.setCompaction
sessions/rpc internal/sessions/store.go#rpc:AgentStore.setModel AgentStore.setModel
sessions/rpc internal/sessions/defaults.go#rpc:DefaultsStore.remove DefaultsStore.remove
sessions/rpc internal/sessions/defaults.go#rpc:DefaultsStore.set DefaultsStore.set
sessions/rpc internal/sessions/facts.go#rpc:FactsPublisher.publish FactsPublisher.publish
sessions/rpc internal/roamsessions/own.go#rpc:OwnAgent.name OwnAgent.name
sessions/rpc internal/sessions/contract.go#rpc:OwnAgent.report OwnAgent.report
sessions/rpc !rpc AgentConversation.abort AgentConversation.cancelCompaction AgentConversation.compact AgentConversation.entries AgentConversation.image AgentConversation.submit AgentConversation.take AgentConversation.withdraw AgentKindV1.moveLocation AgentKindV1.setCompaction AgentKindV1.setModel AgentKindV4.addAgent AgentKindV4.archiveAgent AgentKindV4.setMain AgentKindV4.setTools AgentStore.addAgent AgentStore.archive AgentStore.named AgentStore.remember AgentStore.setMain AgentStore.setTools DefaultsStore.setFields OwnAgent.archive QuestionDeliveries.deliver RequestDeliveriesV3.main SessionControl.answer SessionControl.send SessionControl.stop SessionDefaultsKindV1.setFields
sessions/slot !slot mark:read-at pageSlot:deleting pageSlot:moving registry:removed
sessions/tool !tool archiveOwnTool:archive editDefaults:configure editSession:configure makeDefaults:make makeSession:make readDefaults:config readSession:config
sessions/view internal/runtime/roamgui/chrome_shell/sessions.ts#mountSessions component:conversation-picker
sessions/view internal/runtime/roamgui/coding/session-rows.ts#renderSessionMarkIcon component:session-mark
sessions/view !view component:first-login component:location-command component:location-page component:location-picker component:make-default-command component:place-defaults-commands component:place-page component:session-commands component:session-location
shell-env/api !api local:env
shell-env/plugin !plugin shell-env
shell-env/slot !slot registry:followers
sign-in/api internal/signin/contract.go#local:flow local:flow
sign-in/api internal/signin/contract.go#local:sign-ins local:sign-ins
sign-in/api internal/signin/contract.go#remote:mine remote:mine
sign-in/api internal/roamsignin/people.go#remote:people remote:people
sign-in/api !api local:device-links
sign-in/command internal/signin/providers.go#OwnerServerCommand owner-link
sign-in/http !http device-link:GET:/ device-link:GET:/link.css device-link:POST:/ owner:GET:/ owner:GET:/link.css owner:POST:/
sign-in/plugin internal/runtime/plugins_roam_platform.go#plugin:sign-in sign-in
sign-in/rpc internal/signin/contract.go#rpc:MySignIns.more MySignIns.more
sign-in/rpc internal/signin/contract.go#rpc:MySignIns.revoke MySignIns.revoke
sign-in/rpc internal/roamsignin/people.go#rpc:PeopleSignIns.endSignIns PeopleSignIns.endSignIns
sign-in/rpc internal/signin/contract.go#rpc:SignInFlow.complete SignInFlow.complete
sign-in/rpc internal/signin/contract.go#rpc:SignInFlow.identify SignInFlow.identify
sign-in/rpc internal/signin/contract.go#rpc:SignInFlow.revokeIdentity SignInFlow.revokeIdentity
sign-in/rpc internal/signin/contract.go#rpc:SignIns.issue SignIns.issue
sign-in/rpc internal/signin/contract.go#rpc:SignIns.revoke SignIns.revoke
sign-in/rpc internal/signin/contract.go#rpc:SignIns.revokeOf SignIns.revokeOf
sign-in/rpc internal/signin/contract.go#rpc:SignIns.urlToken SignIns.urlToken
sign-in/rpc internal/signin/contract.go#rpc:SignIns.verify SignIns.verify
sign-in/rpc !rpc DeviceLinks.forget DeviceLinks.mint DeviceLinks.redeem MySignIns.linkDevice SignInFlow.personOf SignInFlow.syncPeople
sign-in/slot !slot registry:providers registry:relayed-identities
sign-in/view internal/runtime/roamgui/chrome_shell/me-another-device.ts#createAnotherDeviceView component:sign-in-another-device
ssh/api internal/ssh/access.go#NewAccess local:access
ssh/api internal/ssh/store.go#OpenFileStore local:store
ssh/api internal/ssh/config_hosts.go#ConfigHostsService.List remote:config-hosts
ssh/api internal/ssh/draft.go#NewDraftService remote:draft
ssh/api internal/ssh/targets.go#TargetsService.Target remote:targets
ssh/api internal/ssh/ssh_host.go#HostService.Making thing:host
ssh/api !api local:host-key-rows local:run-rows
ssh/plugin !plugin ssh
ssh/rpc internal/ssh/access.go#Access.Change SshAccess.change
ssh/rpc internal/ssh/access.go#Access.ChangeSignIn SshAccess.changeSignIn
ssh/rpc internal/ssh/access.go#Access.Create SshAccess.create
ssh/rpc internal/ssh/access.go#Access.Forget SshAccess.forget
ssh/rpc internal/ssh/access.go#Access.Prepare SshAccess.prepare
ssh/rpc internal/ssh/access.go#Access.Report SshAccess.report
ssh/rpc internal/ssh/access.go#Access.StageKey SshAccess.stageKey
ssh/rpc internal/ssh/access.go#Access.StageManagedKey SshAccess.stageManagedKey
ssh/rpc internal/ssh/access.go#Access.StagePassword SshAccess.stagePassword
ssh/rpc internal/ssh/access.go#Access.Test SshAccess.test
ssh/rpc internal/ssh/config_hosts.go#ConfigHostsService.List SshConfigHosts.list
ssh/rpc internal/ssh/draft.go#DraftService.StageKey SshDraft.stageKey
ssh/rpc internal/ssh/draft.go#DraftService.StageManagedKey SshDraft.stageManagedKey
ssh/rpc internal/ssh/draft.go#DraftService.StagePassword SshDraft.stagePassword
ssh/rpc internal/ssh/draft.go#DraftService.Test SshDraft.test
ssh/rpc internal/ssh/ssh_host.go#HostService.SetAddress SshHostV2.setAddress
ssh/rpc internal/ssh/ssh_host.go#HostService.SetSignIn SshHostV2.setSignIn
ssh/rpc internal/ssh/store.go#FileStore.Clear SshStore.clear
ssh/rpc internal/ssh/store.go#FileStore.Set SshStore.set
ssh/rpc internal/ssh/targets.go#TargetsService.Target SshTargets.target
ssh/rpc !rpc SshAccess.adopt SshAccess.dropStaged SshAccess.prepareServed SshAccess.stageCarried SshAccess.stale SshHostV1.setAddress
subagents/api internal/subagents/contract.go#mustSubagentToolsKind thing:tools
subagents/api !api local:switches-store
subagents/command !command switch
subagents/event !event awaited quiet
subagents/plugin !plugin subagents
subagents/rpc !rpc SubagentToolsKind.set SubagentToolsKind.switchTool SubagentToolsStore.clear SubagentToolsStore.set SubagentToolsStore.switchTool
subagents/slot !slot pageSlot:reveal sidePart:pane
subagents/tool internal/subagents/tool.go#answerAction subagentTools:answer
subagents/tool internal/subagents/tool.go#listAction subagentTools:list
subagents/tool internal/subagents/tool.go#sendAction subagentTools:send
subagents/tool internal/subagents/tool.go#spawnAction subagentTools:spawn
subagents/tool internal/subagents/tool.go#stopAction subagentTools:stop
subagents/tool !tool config:config make:make subagentTools:update switchOne:switch
subagents/view internal/runtime/roamgui/subagents_ops/subagents-bar.ts#createSubagentsPanel component:bar
subagents/view !view component:conversation-commands
terminals/api internal/terminals/host.go#NewTerminalHost local:host
terminals/api internal/terminals/store.go#local:store local:store
terminals/api internal/terminals/own.go#remote:machine-terminals remote:machine-terminals
terminals/api internal/terminals/own.go#remote:terminal-tools remote:terminal-tools
terminals/api internal/terminals/own.go#remote:terminals remote:terminals
terminals/api internal/terminals/own.go#FormatAttachPath route:attach
terminals/api !api local:kept-rows local:screen-rows thing:tools
terminals/command internal/runtime/roamgui/terminals_ui/terminals-pane.ts#openNew new
terminals/command internal/runtime/roamgui/terminals_ui/terminals-pane.ts#selectTerminal open
terminals/command internal/runtime/roamgui/terminals_ui/terminal-view.ts#triggerPaste paste
terminals/http internal/server/terminal.go#Server.handleTerminalWS WS:attach/:session/:terminal
terminals/plugin !plugin terminals
terminals/rpc internal/terminals/machine_terminals.go#MachineListing.Kill KeptRows.kill
terminals/rpc internal/terminals/own.go#rpc:MachineTerminals.kill MachineTerminals.kill
terminals/rpc internal/terminals/own.go#rpc:TerminalTools.capture TerminalTools.capture
terminals/rpc internal/terminals/own.go#rpc:TerminalTools.close TerminalTools.close
terminals/rpc internal/terminals/own.go#rpc:TerminalTools.cursor TerminalTools.cursor
terminals/rpc internal/terminals/own.go#rpc:TerminalTools.list TerminalTools.list
terminals/rpc internal/terminals/own.go#rpc:TerminalTools.open TerminalTools.open
terminals/rpc internal/terminals/own.go#rpc:TerminalTools.read TerminalTools.read
terminals/rpc internal/terminals/own.go#rpc:TerminalTools.send TerminalTools.send
terminals/rpc internal/terminals/own.go#rpc:Terminals.attach Terminals.attach
terminals/rpc internal/terminals/own.go#rpc:Terminals.close Terminals.close
terminals/rpc internal/terminals/own.go#rpc:Terminals.open Terminals.open
terminals/rpc internal/terminals/own.go#rpc:Terminals.rename Terminals.rename
terminals/rpc internal/terminals/running.go#RunningTerminal.Resize Terminals.resize
terminals/rpc internal/terminals/running.go#RunningTerminal.Theme Terminals.theme
terminals/rpc internal/terminals/store.go#rpc:TerminalsStore.beginCall TerminalsStore.beginCall
terminals/rpc internal/terminals/store.go#rpc:TerminalsStore.clear TerminalsStore.clear
terminals/rpc internal/terminals/store.go#rpc:TerminalsStore.dropCall TerminalsStore.dropCall
terminals/rpc internal/terminals/store.go#rpc:TerminalsStore.endCall TerminalsStore.endCall
terminals/rpc internal/terminals/store.go#rpc:TerminalsStore.insert TerminalsStore.insert
terminals/rpc internal/terminals/store.go#rpc:TerminalsStore.remove TerminalsStore.remove
terminals/rpc internal/terminals/store.go#rpc:TerminalsStore.rename TerminalsStore.rename
terminals/rpc internal/terminals/store.go#rpc:TerminalsStore.setEnded TerminalsStore.setEnded
terminals/rpc internal/terminals/store.go#rpc:TerminalsStore.setKept TerminalsStore.setKept
terminals/rpc internal/terminals/store.go#rpc:TerminalsStore.setReadAt TerminalsStore.setReadAt
terminals/slot internal/runtime/roamgui/terminals_ui/terminals-pane.ts#createTerminalsPane sidePart:pane
terminals/slot !slot pageSlot:list-width registry:running
terminals/tool internal/terminals/tools.go#buildCaptureTool captureTool:capture
terminals/tool internal/terminals/tools.go#buildCloseTool closeTool:close
terminals/tool internal/terminals/tools.go#buildListTool listTool:list
terminals/tool internal/terminals/tools.go#buildOpenTool openTool:open
terminals/tool internal/terminals/tools.go#buildReadTool readTool:read
terminals/tool internal/terminals/tools.go#buildSendTool sendTool:send
things/command internal/runtime/roamgui/things/sheets-and-links.ts#openCreateInviteSheet invite-link
things/command !command copy-link share
things/plugin internal/runtime/plugins_roam_workspace.go#plugin:things things
things/slot !slot registry:public-address-parts registry:share-parts
things/view internal/runtime/roamgui/things/qr-code.ts#renderQrSvg component:qr-code
things/view internal/runtime/roamgui/things/sheets-and-links.ts#openThingRowSheet component:settings-detail-sheet
things/view !view component:request-browser component:target-commands component:thing-settings-pane component:titled-page component:workspace-settings-pane
tools/api !api local:coding-store thing:coding
tools/plugin internal/runtime/plugins_roam_workspace.go#plugin:tools tools
tools/rpc !rpc CodingToolsKind.configure CodingToolsKind.switchTool CodingToolsKindV1.switchTool CodingToolsStore.configure CodingToolsStore.remove CodingToolsStore.set CodingToolsStore.switchTool
tools/tool !tool config:config configure:configure make:make switchOne:switch
transcript/api !api remote:chat-member
transcript/command !command chat-mode compact detail queue send send-other stop stop-run
transcript/event !event entry:elevation-ended entry:reply entry:request entry:request-status
transcript/plugin internal/runtime/plugins_roam.go#plugin:transcript transcript
transcript/slot internal/runtime/roamgui/transcript/detail-picker.ts#createDetailPicker preference:detail
transcript/slot internal/runtime/roamgui/transcript/steps-view.ts#createStepsView sidePart:steps
transcript/slot !slot pageSlot:chat-mode pageSlot:draft pageSlot:drafts pageSlot:steps-shown-in-areas pageSlot:uploads registry:composer-parts registry:entry-renderers registry:session-parts registry:tool-cards sidePart:note sidePart:summary
transcript/view internal/runtime/roamgui/transcript/attach-drop.ts#createAttachDropZone component:attach-drop
transcript/view internal/runtime/roamgui/transcript/session-composer.ts#createSessionComposer component:session-composer
transcript/view internal/runtime/roamgui/transcript/session-view.ts#createSessionView view:session
transcript/view !view component:answer-foot component:composer component:composer-footer-view component:entry-link component:message-mention component:path-chip component:sender-line component:session-commands component:thing-item component:transcript component:transcript-column component:transcript-dock component:working-mark
translations/plugin !plugin translations
vcs/api !api local:store remote:review thing:tools
vcs/event !event entry:comments
vcs/plugin !plugin vcs
vcs/rpc !rpc CommentsStore.add CommentsStore.clear CommentsStore.edit CommentsStore.get CommentsStore.list CommentsStore.open CommentsStore.remove CommentsStore.setThread Vcs.comment Vcs.edit Vcs.files Vcs.list Vcs.patch Vcs.remove Vcs.reply Vcs.resolve Vcs.send Vcs.stack
vcs/slot !slot registry:backends sidePart:changes
vcs/tool !tool commentTool:comment commentsTool:comments replyTool:reply resolveTool:resolve
```
