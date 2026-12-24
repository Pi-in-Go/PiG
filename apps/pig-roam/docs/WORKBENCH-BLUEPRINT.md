# PiG Native Go Desktop Workbench Blueprint (`Chord v2` + `apps/p3 v1.7.0` + `mygo v0.10.0`)

> **Status Update (`cmd/pig-roam-desktop`, `apps/p4`):** `cmd/pig-roam-desktop` now builds and tests directly against official upstream `github.com/egoist/mygo v1.0.0-beta.13` (bringing `golang.org/x/net v0.64.0` via root/module resolution while keeping auto-updates disabled/omitted). `Pi-in-Go/mygo-pig` has `0` commits ahead of upstream (`1,588` behind) and is unused (`#31`).

## Summary

- **`mygo v0.8.3 → v0.10.0` upgrade is clean for our shell and native UI**: zero breaking Go API changes affect `apps/p2desktop/shell/mygoshell` or `shell/mygoshell/native` (the only breaking change in `v0.9.0`–`v0.10.0` is the removal of `sqlite.LibraryPath` / `MYGO_SQLITE_LIBRARY`, which we do not use). Both fork patches from `handoffs/0.8.0/mygo-upstream/` (`ExtractArchive` symlink escape and `golang.org/x/net v0.62.0`) are **still unfixed in `v0.10.0`**, so we keep `golang.org/x/net v0.62.0` via MVS in our module's `go.mod` and keep the updater disabled (or carry the 1-file `ExtractArchive` patch in `mygo-pig`).
- **`mygo v0.10.0` supplies nearly every VS Code-class workbench primitive natively in Go (zero cgo)**: `ui/editor` (full code editor, LSP hooks, inline/split `DiffView` with off-thread diffing and hunk revert/keep, `gitdiff` gutter marks, `fold`, `find`/`replace`, `patch`), `ui/markdown` (incremental reparse, `CodeLink`, `OnTask`, streaming), `ui.Split`/`ui.SplitVertical`/`ui.SplitPercent`/`ui.Tabs`/`ui.Outline` (`Generation`-cached virtualized trees), and **`plugins/terminal`** (Ghostty `libghostty-vt` via `purego`, zero cgo), plus the `mygo_nowebview` build tag on Windows.
- **Upstream `earendil-works/pi` `apps/p3` (`v1.7.0`)** consists of **23 base files** in `apps/p3/src/` and **19 built-in plugins** in `apps/p3/plugins/` (`backup`, `canvas`, `checklist`, `chrome`, `control`, `environments`, `files`, `harness`, `layout`, `notes`, `prompt`, `providers`, `runner`, `sessions`, `sign-in`, `terminals`, `things`, `tools`, `transcript`).
- **Chord Protocol v2 gaps on PiG `main`** center on the variant-removal & per-member authorization shift (`grantable(...)`, `flags`, variant-free `contracts.RemoteDeclaration` / `surfaces_variant.go`), `self.Follow(over, attach)` reactive re-attachment, `Store.SetOutbox` runtime toggling, `Plugins.Apply` single-call rollout, and `tui.TuiScope` `Live` / grant-aware helpers.
- **`internal/surfacehost` adapts cleanly to `p3`**: keep the in-process `link.MemoryLinkPair` third-surface-host architecture (zero webview, zero JS bridge), drop `Variants` from `DesktopScripts`, swap `p2runtime.OwnerPrincipal` for `P3Principal{Kind: "person", ...}`, and replace `p2` `screens/` with `p3` contract readers (`things`, `sessions`, `transcript`, `files`, `terminals`, `layout`).

---

## 1. `egoist/mygo v0.10.0` vs Pinned `v0.8.3` Audit

### 1.1 Fork Patch Status (`handoffs/0.8.0/mygo-upstream/`)

| Patch | File in `mygo` | Status in `v0.10.0` | Action Required |
|---|---|---|---|
| **1. `ExtractArchive` symlink-parent escape** (`1-extractarchive-symlink-escape.patch`) | `internal/update/update.go:240-296` | **STILL UNFIXED.** `tar.TypeSymlink` still checks only `resolved := path.Join(path.Dir(name), hdr.Linkname)` and `!fs.ValidPath(resolved)`, without `Lstat`-ing intermediate parent dirs below `dir`. | Safe while `updates` is omitted from `mygo.json` (updater is inert). Carry the 1-file `Lstat` patch on `mygo-pig/v0.10.0` before enabling auto-updates. |
| **4. `golang.org/x/net v0.62.0`** (`4-x-net-v0.62.0.patch`) | `go.mod` | **STILL UNFIXED.** `mygo v0.10.0` `go.mod` still pins `golang.org/x/net v0.59.0` (GO-2026-6860 reachable via `ui/richtext/html.go:347`). | Already mitigated by MVS: `apps/p3desktop/go.mod` explicitly requires `golang.org/x/net v0.62.0` (matching `apps/p2desktop/go.mod`). Re-run `govulncheck ./...` on bump. |

*Note on `go.mod` changes `v0.8.3 → v0.10.0`*: Go directive remains `go 1.27.3`; `purego v0.11.1`, `typesetting v0.3.5`, `x/image v0.46.0`, `x/text v0.43.0` are unchanged. New direct deps in `mygo` (`mewkiz/flac`, `tphakala/go-aac`, `go.digitalxero.dev/rpm`) are only linked if imported (audio/CLI).

### 1.2 Breaking API Changes vs `apps/p2desktop/shell/mygoshell` (`refs/claude/p2-int`)

Audited release notes `v0.8.3 → v0.9.0 → v0.9.1 → v0.9.2 → v0.10.0` against `apps/p2desktop/shell/mygoshell/{mygoshell.go,native_window.go}` and `shell/mygoshell/native/*.go`:
- **Breaking Go API changes:** Only `sqlite.LibraryPath` and `MYGO_SQLITE_LIBRARY` removal (`v0.9.0`). **Zero impact** on `mygoshell` or `native`.
- **Behavioral changes to account for:**
  - `v0.9.2`: `RequestSingleInstanceLock()` now waits for a shutting-down instance to exit before returning (improves relaunch reliability).
  - `v0.9.1`: Build tag `-tags mygo_nowebview` strips WebView2 completely on Windows for pure-native builds.
  - `v0.10.0`: Attached popups (`SelectBase`, `ComboboxBase`, `PopoverBase`) auto-clamp to window height; triple-click selects whole paragraph in multi-line text inputs.
  - `v0.9.1`–`v0.10.0`: `ui.Tester` now has per-tester text systems (parallel UI tests), `ListState.MoveAnimation`, `ListState.EndReached`, `ListState.RowHeight`, `Element.TruncateStart` (`…/theme/picker.go`), and 12–20% faster layout.

### 1.3 Workbench-Relevant Packages in `mygo v0.10.0`

| Package | Key Files (`v0.10.0`) | Capabilities Ready for Workbench |
|---|---|---|
| **`ui/editor`** | `editor.go`, `state.go`, `buffer.go`, `view.go`, `paint.go`, `edit.go`, `commands.go`, `keymap.go`, `multicursor.go`, `brackets.go`, `languages.go`, `lexer.go`, `lexers.go`, `syntax.go`, `line_styles.go`, `lineends.go`, `access.go` | Piece-table/rope `Buffer` (shared across views), multi-cursor, soft wrap, `State.ScrollMargin`, `State.SetLineStyles`, `State.LineBackgrounds`, `State.GutterMarks`, `State.Bindings`, `State.ContextMenu`, mixed line-ending preservation, built-in syntax highlighting (Go, TS/JS, Rust, Python, Svelte, HCL, Nix, etc.). |
| **`ui/editor` (Diff & Git)** | `diffview.go`, `diffmodel.go`, `difflayout.go`, `diffside.go`, `diffparts.go`, `gitdiff.go`, `patch.go` | `DiffState` supports split (`SplitPercent`) and unified layouts, editable `New` side sharing a `*Buffer` with a normal editor, off-thread diffing for 50 MB diffs (`v0.9.1`), `HunkActions` (Revert/Keep per hunk — ideal for agent edit review), `Annotations` (inline review comments), `ScrollPastEnd` + `DiffState.Focus()` (`v0.10.0`). `State.DiffBase` renders Git gutter bars/wedges + `gotoHunk` via `gitdiff.go`. `patch.go` parses unified diffs/patches. |
| **`ui/editor` (LSP, Fold, Find)** | `lsp.go`, `fold.go`, `find.go`, `replace.go`, `snippet.go` | `lsp.go`: `OnCompletion` (`CompletionRequest`, fuzzy filtering, `Snippet`), `OnHover` (`HoverRequest`, `HoverDelay`), `OnDefinition` (Cmd+Click link + F12), `Diagnostic` (underlines + hover + scrollbar marks), `Inlay` (inline + trailing with ellipsis). `fold.go`: bracket/indent/import folding + custom `Folder` interface. `find.go` / `replace.go`: regex, whole-word, case-sensitive, in-selection, incremental dirty-line re-search. |
| **`ui/markdown`** | `view.go`, `spans.go`, `code.go`, `table.go`, `copy.go`, `image.go`, `reveal.go`, `theme.go`, `parser/` | Streaming markdown (`v0.10.0`: 14 allocs vs 1,706 on edit), `Options.CodeLink` (turn `` `src/app.go:12` `` into clickable editor links), `Options.OnTask` (clickable checkboxes), `Options.AnchorBlock`, `Options.CodeBlock` / `Code` map (custom mermaid/diff blocks), `Options.Math` / `InlineMath`. |
| **`ui` (Layout & Trees)** | `split.go`, `tabs.go`, `outline.go`, `tree.go`, `table.go`, `splitbutton.go` | `ui.Split` / `ui.SplitVertical` / `ui.SplitPercent` / `ui.SplitVerticalPercent` with `.SplitReset(v)` double-click reset and keyboard-focusable dividers. `ui.Tabs` / `ui.TabsBase`. `ui.Outline` (`OutlineState[K]` with `Generation` caching for 400k-file trees, virtualized rows, custom `Prefix`). |
| **`plugins/terminal`** | `ghostty.go`, `box.go`, `font.go`, `images.go`, `internal/vt/*`, `internal/pty/*` | Native Ghostty `libghostty-vt` terminal emulator loaded via `purego` (no cgo), PTY on macOS/Linux/Windows, Kitty/image protocol, search, selection, `Options.NoExitMessage`, `Options.OnDrop`. Can also be driven directly from `p3/plugins/terminals` byte/screen feed! |

---

## 2. Upstream `earendil-works/pi` `apps/p3` (`v1.7.0`) Audit

### 2.1 Base Runtime (`apps/p3/src/`) — 23 Files

| File | Size (B) | Responsibility | Go Port Target |
|---|---:|---|---|
| `app.ts` | 2,615 | `P3Principal` (`person`, `worker`, `server`), `API` (`v1`), `KINDS`, `callerKey()` | `apps/p3/runtime` |
| `bin.ts` | 20,000 | CLI (`p3`, `server`, `status`, `stop`, `restart`, `apply`, `list`) | `cmd/p3` or `apps/p3/cli` |
| `server.ts` | 25,756 | Server bootstrap: `server.sock`, SQLite store, Chord host, HTTP, plugins, session worker route + admission, `ServerRuntime` | `apps/p3/server` |
| `supervisor.ts` | 5,757 | Background server supervisor (`supervisor.sock`), crash restart loop | `apps/p3/supervisor` |
| `worker.ts` | 7,647 | Session worker bootstrap: `processLock`, per-session SQLite store, IPC link, `WorkerRuntime` + `WorkerBusy` | `apps/p3/worker` |
| `files.ts` | 8,484 | Data dir (`~/.pi/p3/<name>`), `pi.json`, `~/p3-work/<pi>/<session>`, 0700 / socket-length checks | `apps/p3/runtime/files.go` |
| `local-socket.ts` | 16,118 | Unix domain socket lock + JSON request/response channel (`server.sock`, `supervisor.sock`) | `apps/p3/runtime/socket.go` |
| `install.ts` | 4,150 | Packaged vs source path resolution (`WEB_ENTRY`, plugin roots) | `apps/p3/runtime/install.go` |
| `minimum-node.ts` | 1,012 | Node ≥ 26.3.1 check | *N/A in Go* |
| `api/v1/{index,server,worker,web,control,forward,granted,providers,terminal-daemon,testing}.ts`, `css.d.ts` | 65,785 (11 files) | Public plugin API v1, registries (`ServerRuntime`, `WorkerRunners`, `WorkerRunnerWraps`, `ServerCommands`, `LinkOpened`, `PageRoot`, `PageConnection`, `Components`), `until`, `forward`, `withGranted`, `contribute`, test helpers | `apps/p3/api/v1` (Go packages, zero JS bridge needed for built-in Go plugins) |
| `web/{page.tsx,page.css,reset.css}` | 4,274 (3 files) | Web page host bootstrap (`PageRoot`, `Components`, `PageConnection`) | Optional web surface (or served via `chord/nextnode/surfaces`) |

### 2.2 Built-in Plugins (`apps/p3/plugins/`) — 19 Plugins

Counts exclude `package.json`, `test/`, and `vendor/ghostty/ghostty-vt.wasm` (shown separately).

| # | Plugin | Source Files (non-test) | Approx. Source KB | Test Files | Complexity | Core Contracts & Facets | Direct Plugin Dependencies |
|---|---|---:|---:|---:|---|---|---|
| 1 | **`things`** | 31 | ~296 KB | 17 | **Very High** | `ThingsStore`, `Workspace`, `Roots`, `WorkspaceChildren`, `Group`, `Me`, `MyAnswer`, `OwnerAccess`, `serveThing`, `defineThing`, `defineWorkspace`, ACL/ticks/grants/invites/migrations; `server`, `worker`, `web` | *(none — foundational)* |
| 2 | **`sign-in`** | 6 | ~27 KB | 5 | **Medium** | `SignIns`, owner link, invite redemption, HTTP `Authenticators`, `LinkOpened` revocation; `server` | `things` |
| 3 | **`control`** | 1 | ~2.6 KB | 0 | **Low** | `ServerCommands` (`stop`, `apply`); `server` | `ServerRuntime` |
| 4 | **`runner`** | 3 | ~24 KB | 4 | **Medium** | `LocalRunner` (`WorkerRunners`), `WorkerProcess` fork/IPC/idle-exit/reload; `server`, `worker` | `ServerRuntime`, `WorkerRuntime` |
| 5 | **`environments`** | 11 | ~61 KB | 8 | **High** | `MACHINE_KIND`, `ThisDevice`, `TerminalHost`, `Machine`, `ring.ts`, `pi-env` daemon bridge; `server`, `worker`, `web` | `things`, `sessions` (worker) |
| 6 | **`providers`** | 15 | ~109 KB | 13 | **High** | `ProvidersStore`, `CatalogStore`, `ModelSettings`, `SessionModels`, OAuth/API-key sign-in, model overrides; `server`, `worker`, `web` | `things`, `sessions` |
| 7 | **`sessions`** | 14 | ~75 KB | 5 | **High** | `SessionKind` (`defineWorkspace`), `SessionDefaultsKind`, `SessionsStore`, `SessionFacts`, `SessionWorker`, `holding.ts`, `waker.ts`, `sweep.ts`, `followSession`; `server`, `worker`, `web` | `things`, `environments`, `providers` |
| 8 | **`prompt`** | 10 | ~38 KB | 9 | **Medium** | `InstructionsKind`, `SkillsKind`, front-matter YAML, confined folder reader + watcher; `server`, `worker`, `web` | `things`, `sessions` |
| 9 | **`tools`** | 4 | ~4.8 KB | 3 | **Low** | Coding tools flag kind (`read`/`write`/`edit`/`bash`) + harness part; `server`, `worker`, `web` | `things`, `sessions`, `harness` |
| 10 | **`harness`** | 9 | ~89 KB | 7 | **Very High** | Durable agent loop on worker, `agent-parts.ts`, `roster.ts`, `reporter.ts`, `subagents.ts`, `model-list.ts`, `activity.ts`; `server`, `worker`, `web` | `things`, `sessions`, `providers`, `prompt`, `environments` |
| 11 | **`transcript`** | 8 | ~39 KB | 1 | **Medium** | `Transcript` (`view`, `entries`, `send`, `stop` with `TRANSCRIPT_GRANTS`), `earlier.ts`, `session-view.tsx`, `transcript-pane.tsx`, `composer.tsx`; `worker`, `web` | `sessions`, `harness`, `layout`, `things` |
| 12 | **`files`** | 8 | ~50 KB | 5 | **Medium** | `FilesKind` (`entries`, `search`, `open`, `upload`, `rename`, `remove`), HTTP transfer routes (`transfers.ts`), `staging.ts`, `places.ts`; `server`, `web` | `things`, `environments` |
| 13 | **`terminals`** | 14 | ~125 KB | 12 | **High** | `TerminalsKind`, `TerminalLink`, `ScreenFeed`, `viewer-socket.ts`, `socket.ts`, `answering.ts`, `ghostty-screen.tsx` (+ `ghostty-vt.wasm` 845 KB for web); `server`, `worker`, `web` | `things`, `environments`, `sessions`, `harness` |
| 14 | **`layout`** | 7 | ~34 KB | 1 | **Medium** | `tree.ts` (`PaneNode` = `PaneSplit` \| `PaneGroup`, `MIN_SHARE=0.1`, `openPane`, `closePane`, `movePane`, `splitPane`, `resizeSplit`, `keepPanes`), `PaneLayout` component; `web` | `chrome`/`things` (host only) |
| 15 | **`chrome`** | 8 | ~27 KB | 4 | **Medium** | `PageRoot` (`Frame`), `TopBar`, `CornerMenu`, `MePage`, `ViewBoundary`, `Connection`, route dispatch (`/`, `/me`, `/w/<ws>/t/<thing>`); `web` | `things`, `layout` |
| 16 | **`notes`** | 7 | ~35 KB | 5 | **Low–Med** | `NotesKind` (reference kind plugin), SQLite store, harness tools, view; `server`, `worker`, `web` | `things`, `harness` |
| 17 | **`checklist`** | 6 | ~22 KB | 5 | **Low** | `ChecklistKind`, SQLite store, harness tools, view; `server`, `worker`, `web` | `things`, `harness` |
| 18 | **`canvas`** | 10 | ~50 KB | 7 | **Medium** | `CanvasKind` (flag ticks, live events, drawing board, toolbar), harness tools; `server`, `worker`, `web` | `things`, `harness` |
| 19 | **`backup`** | 5 | ~18 KB | 4 | **Low–Med** | `Backups`, `BackupsList`, `SessionBackup`, Chord `sync` outbox upload to `FileSystemSyncRemote`; `server`, `worker` | `things`, `sessions`, `chord/sync` |

### 2.3 Ordered Porting Waves (Strict Topological Order)

| Wave | Scope | Files (approx.) | Deliverable / Gate |
|---|---|---:|---|
| **Wave 0 — Chord Protocol v2 Parity** | `chord/next/{contracts,host,store,surfaces,tui}`, `chord/nextnode/plugins` | ~15–20 Go files | `grantable`, `flags`, variant-free `RemoteDeclaration`, `Self.Follow(over, attach)`, `Store.SetOutbox`, `Plugins.Apply`, `TuiScope.Live` |
| **Wave 1 — `p3` Base + Core Identity/Control** | `apps/p3/runtime`, `server`, `supervisor`, `worker`, `api/v1` + plugins: `things`, `sign-in`, `control`, `runner` | ~64 TS source files | Headless Go `p3` server starts, takes `server.sock`, creates owner/workspaces/things, forks Go session workers (or runs in-process workers for desktop). |
| **Wave 2 — Agent & Execution Spine** | `environments`, `providers`, `sessions`, `prompt`, `harness`, `tools`, `transcript` | ~71 TS source files | Full agent loop running on PiG's existing `durable` + `ai` + `coding` Go packages, streaming `Transcript` (`view`, `entries`, `send`, `stop`) over Chord v2. |
| **Wave 3 — IDE / Workbench Capabilities** | `files`, `terminals`, `layout`, `chrome` | ~37 TS source files | File browse/search/read/write/watch, PTY terminals (`TerminalLink` + `ScreenFeed`), split-pane tree (`layout/tree.ts` in Go), workspace chrome/routing. |
| **Wave 4 — Native Go Workbench Shell (`apps/p3desktop`)** | Rebase `surfacehost` onto `p3`, `mygo v0.10.0` shell (`ui/editor`, `ui/markdown`, `plugins/terminal`, `ui.Split`, `ui.Outline`) + `coding/uiview` | ~25–35 Go files | Full native Go VS Code-class workbench running in-process against Wave 1–3 Go `p3` server over `MemoryLinkPair`. |
| **Wave 5 — Secondary `p3` Plugins** | `notes`, `checklist`, `canvas`, `backup` | ~28 TS source files | Full `p3` feature parity including sync backup (`chord/sync`), notes, checklist, canvas. |

---

## 3. Chord Protocol v2 Go Gaps vs `apps/p3 v1.7.0`

Inspected `chord/next/{contracts,host,store,surfaces,tui}` and `chord/nextnode/plugins` on `PiG` `main` vs `apps/p3`:

| # | Feature Used by `p3 v1.7.0` | Current State on PiG `main` | Gap / Required Change |
|---|---|---|---|
| 1 | **Variant-free remote contracts + `grantable(...)` members + `flags`** (`plugins/transcript/contract.ts`, `plugins/things/kind.ts`, `plugins/files/kind.ts`) | `chord/next/contracts/declare.go` still requires `Variants []VariantEntry` (at least 1 variant) and has no `grantable` wrapper or `flags` map. `chord/next/surfaces/surfaces_variant.go` still switches on variants. | Implement Chord Protocol v2 contract model: replace `Variants` with flat `State`/`Methods`/`Events` + `Grantable` per-member markers + `Flags` (message-labeled boolean capabilities), and carry granted member/flag sets in admission (`allow({ grants, flags })`) and wire frames. |
| 2 | **`useLive` / `TuiScope.Live`** (`plugins/chrome/frame.tsx`: `useLive(useHold(Me, {}))`) | `chord/next/tui/tui_scope.go` has `Hold`, `WatchMember`, `WatchNative`, `WatchJSON`, but assumes variant-based `As(ref, variant)` rather than grant-aware `Live(ref)` returning available members + `granted.has(flag)`. | Add `tui.Live(scope, ref)` (and `Granted(flag)`) to `chord/next/tui` so native screens read live state & granted flags without variant boilerplate. |
| 3 | **`self.follow(over, attach)` reactive source** | `chord/next/host/host_attempt.go:121` has `Follow(attach FollowAttach[delta.JsonValue])` (single argument, attaches once at activation). | Add the `over` watchable overload (`FollowOver(over, attach)`) so objects can re-attach observers (e.g., Durable conversation view or terminal feed) when an upstream watchable changes without restarting the object. |
| 4 | **`Store.SetOutbox(on bool)` runtime toggle** (`plugins/backup`) | `chord/next/store/store.go:100` has `switchOutbox(...)` only during `OpenStore` (`StoreOptions.Outbox`). `Store` interface has no runtime `SetOutbox`. | Expose `SetOutbox(ctx, on bool) error` on `store.Store` / `*store.ChordStore`, serialized through the commit queue so `backup` can toggle outbox recording on live server/session stores. |
| 5 | **`Plugins.Apply(ctx)` single-call rollout** (`apps/p3/src/server.ts`, `plugins/control/server.ts`) | `chord/nextnode/plugins/plugins_plugins.go` has `Build` + `Rollout` separately; `p3` expects a serialized `apply(ctx)` orchestrating build → server reload → worker step → surface publish. | Add `Apply(ctx)` helper (or wire in `apps/p3/server`) with single-flight queueing and abort-before-build semantics. |
| 6 | **`ChordStore` concrete/interface alignment** | `chord/next/store` exposes `store.Store` interface and `*store.ChordStore` concrete type; `p3` passes `ChordStore` in `ServerRuntime` and `WorkerRuntime`. | Ensure `store.Store` exposes `Outbox()`, `SetOutbox()`, `Export()`, `OnCommitted()`, `LastSeq()`, `Close()` cleanly for `apps/p3/api/v1`. |
| 7 | **Minor API helpers** (`apps/p3/docs/chord-practices.md`) | `chord/nextnode/plugins/plugins_pluginfile.go` exists; `chord/context` has `Background`. | Export `WithoutAbortSignal` (value-preserving non-cancelling context) in `chord/context` for `server.ts` / `worker.ts`. |

---

## 4. Adapting `apps/p2desktop/internal/surfacehost` to `p3` + Chord Protocol v2

On `follow/p2-int`, `apps/p2desktop/internal/surfacehost` (`host.go`, `desktopsurface.go`, `brand.go`) already proves the **third Chord surface host** pattern:
- Connects to the in-process server via `link.MemoryLinkPair()` (zero WebSocket, zero loopback serialization, zero JS bridge).
- Runs `surfaces.StartClient(...)` with compiled-in Go facets (`surfaces.RegisteredScript`) and gives each UI component a `*tui.TuiScope` whose `changed` callback calls `window.Invalidate()`.

### Exact Changes Required for `apps/p3desktop/internal/surfacehost`:

1. **Drop Variants in `desktopsurface.go`**:
   - Rewrite `DesktopScripts` (`chord.desktop.scripts`) from `Variants: [Var("main", ...)]` to variant-free Chord Protocol v2 `State: [Prop("set", surfaces.ScriptSetSchema)]`.
   - Remove `Variant: "main"` from `ScriptsFacet`'s `contracts.Implementation`.
2. **Swap `p2` Principal for `p3` Principal (`host.go`)**:
   - Replace `p2runtime.OwnerPrincipal{Access: p2runtime.AccessLocal}` with `p3runtime.PersonPrincipal{ID: ownerID, Name: ownerName}` (in `p3`, "the owner is a person" whose row in `things` carries the owner flag; admissions check `things` data, never a special principal kind).
   - Remove `Origin` / `Cookie` loopback upload hacks where `files` / `terminals` can be called directly in-process (keep optional `Origin` + owner cookie only if sharing the HTTP transfer route for large streaming uploads/downloads).
3. **Add `p3` Surface Registries to `core` facets (`host.go`)**:
   - In addition to `chord.themes`, `chord.translations`, and `BrandHostFacets()`, register `p3`'s page-equivalent core registries (`PageConnection`, `Views`, `ThingParts`, `Components`) so native views can be contributed modularly by Go facets just like `p3`'s web facets.
4. **Replace `internal/screens/*` with `p3` Contract Adapters**:
   - `screens/workspace.go` → holds `things.Roots`, `things.WorkspaceChildren`, `things.Workspace` (replaces `p2` `sessions.go` + `tree.go`).
   - `screens/transcript.go` → holds `transcript.Transcript` (`view`, `entries`, `send`, `stop`) + `sessions.SessionKind` (`row`, `detail`, `setModel`) + `coding/uiview` mounts (replaces `p2` `chat.go`).
   - `screens/files.go` → holds `files.FilesKind` (`entries`, `search`, `open`, `upload`, `rename`, `remove`) + local `os.ReadFile`/`os.WriteFile` fast-path for `this-device` machine.
   - `screens/terminal.go` → holds `terminals.TerminalsKind` + in-process `TerminalLink`/`ScreenFeed` feeding `mygo/plugins/terminal` (Ghostty VT).
   - `screens/providers.go` → holds `p3/plugins/providers` contracts (model catalog, OAuth/API-key sign-in).

---

## 5. Concrete Package/Module Layout & VS Code-Clone Workbench Architecture

### 5.1 Repository & Go Module Layout

Keep `mygo` isolated in its own nested module (not in root `go.work`, preserving `handoffs/next/specs/p2/mygo-supply-chain.md` rule 1 & rule 4):

```text
PiG/
├── chord/next/...                    # Chord Protocol v2 (Wave 0 upgrades)
├── chord/nextnode/...                # HTTP, plugins, workers, surfaces
├── chord/sync/...                    # Outbox sync (used by p3/plugins/backup)
├── apps/p3/                          # Go module (in root go.work, zero GUI deps)
│   ├── runtime/                      # P3Principal, files.go, socket.go, install.go
│   ├── api/v1/                       # ServerRuntime, WorkerRuntime, registries, helpers
│   ├── server/                       # startServer bootstrap
│   ├── worker/                       # session worker bootstrap (process + in-proc mode)
│   ├── supervisor/                   # background supervisor
│   ├── cmd/p3/                       # `p3` CLI
│   └── plugins/                      # 19 Go plugins matching apps/p3/plugins/*
│       ├── things/
│       ├── sign-in/
│       ├── control/
│       ├── runner/
│       ├── environments/
│       ├── providers/
│       ├── sessions/
│       ├── prompt/
│       ├── harness/
│       ├── tools/
│       ├── transcript/
│       ├── files/
│       ├── terminals/
│       ├── layout/                   # Pure Go port of layout/tree.ts (PaneNode)
│       ├── notes/
│       ├── checklist/
│       ├── canvas/
│       └── backup/
└── apps/p3desktop/                   # Separate go.mod + go.work (pins mygo v0.10.0 + x/net v0.62.0)
    ├── go.mod                        # Only module importing github.com/egoist/mygo
    ├── go.work                       # uses ., ../.., ../p3
    ├── mygo.json                     # No `updates` block; native icon/bundle metadata
    ├── cmd/pig-workbench/main.go     # Boots in-process p3 server + surfacehost + mygoshell
    ├── internal/
    │   ├── surfacehost/              # Adapted Chord v2 third surface host (MemoryLinkPair)
    │   ├── workbench/                # Pure Go workbench state (layout tree, open buffers, active pane, palette, git/LSP coordinators; testable headless)
    │   ├── lspclient/                # JSON-RPC stdio LSP bridge -> ui/editor.State callbacks
    │   ├── gitstatus/                # Git diff/status provider -> editor.State.DiffBase & DiffState
    │   └── screens/                  # Chord v2 TuiScope readers (workspace, transcript, files, terminals, providers)
    └── shell/
        ├── shell.go                  # Framework-neutral Platform/Window/Content interfaces
        └── mygoshell/                # ONLY package importing github.com/egoist/mygo
            ├── mygoshell.go          # App lifecycle, native menus, tray, single-instance
            ├── native_window.go      # mygo.NewWindow + ui.View(content.Build)
            └── native/               # VS Code-clone native UI views
                ├── workbench.go      # Root frame: Title/TopBar + ActivityBar + PrimarySidebar + SplitArea + BottomPanel + StatusBar
                ├── activitybar.go    # Collapsible icon rail (Explorer, Search, Git, Sessions/Tree, Extensions)
                ├── explorer.go       # ui.Outline[string] backed by files.FilesKind (Generation-cached)
                ├── search.go         # Workspace search backed by files.search
                ├── sourcecontrol.go  # Changed files list -> opens ui/editor.DiffView (split/unified + HunkActions)
                ├── splitlayout.go    # Renders layout.PaneNode recursively via ui.SplitPercent / ui.SplitVerticalPercent + draggable tab bars
                ├── editortab.go      # Wraps ui/editor.State (code, DiffBase git gutter, LSP hover/complete/def, fold, find/replace)
                ├── difftab.go        # Wraps ui/editor.DiffState (agent edit review with Revert/Keep hunk actions)
                ├── transcriptpane.go # Ported from p2desktop chat/activity/tooldetail + ui/markdown (CodeLink -> open file in editor!) + coding/uiview renderer
                ├── terminalpanel.go  # Bottom panel tabs wrapping mygo/plugins/terminal (Ghostty VT) bound to p3/plugins/terminals ScreenFeed
                ├── palette.go        # Cmd+P (Quick Open file/session) & Cmd+Shift+P (Command Palette) modal
                └── statusbar.go      # Branch, model/thinking level, context %, session cost, LSP diagnostics, connection state
```

### 5.2 VS Code-Clone Workbench Shell Architecture

```text
┌──────────────────────────────────────────────────────────────────────────────┐
│ TopBar / TitleBar (p3/chrome)   [Workspace / Session switcher]  [Cmd+P] [⚙]  │
├──┬────────────────────┬──────────────────────────────────────────────────────┤
│A │ Primary Sidebar    │ Split Editor & Agent Area (p3/layout PaneNode tree)  │
│c │ (ui.Split, 240px)  │ ┌─────────────────────────┬────────────────────────┐ │
│t │                    │ │ [main.go] [diff: app.go]│ [Agent Transcript] [+] │ │
│i │ • Explorer         │ ├─────────────────────────┼────────────────────────┤ │
│v │   (ui.Outline +    │ │ ui/editor.State         │ transcriptpane.go      │ │
│i │    files.FilesKind)│ │ - DiffBase git gutter   │ - virtualized ui.List  │ │
│t │ • Search           │ │ - LSP hover/def/comp    │ - ui/markdown          │ │
│y │ • Source Control   │ │ - fold + find/replace   │   (CodeLink -> editor) │ │
│  │ • PiG Sessions &   │ │ - or ui/editor.DiffView │ - inline coding/uiview │ │
│B │   /tree branches   │ │   (HunkActions: Revert/ │ - tool activity drawer │ │
│a │ • Things/Notes     │ │    Keep agent edits)    │ - composer + model bar │ │
│r │                    │ ├─────────────────────────┴────────────────────────┤ │
│  │                    │ │ Bottom Panel (ui.SplitVertical, collapsible)     │ │
│  │                    │ │ [Terminal 1 (Ghostty)] [Terminal 2] [Problems]   │ │
│  │                    │ │ mygo/plugins/terminal <- p3/terminals ScreenFeed │ │
├──┴────────────────────┴──────────────────────────────────────────────────────┤
│ StatusBar: ⎇ main | claude-sonnet (high) | 42% ctx | $0.18 | 0 err 2 warn    │
└──────────────────────────────────────────────────────────────────────────────┘
```

### 5.3 Key Integration Flows

1. **Recursive `p3/layout` → `mygo` Split Tree (`splitlayout.go`)**:
   - `p3/plugins/layout/tree.ts` defines `PaneNode = PaneSplit{Direction: "row"|"column", Children: []PaneNode, Sizes: []float64}` | `PaneGroup{ID, Tabs, Active}` with `MIN_SHARE = 0.1`.
   - `splitlayout.go` walks `PaneNode` recursively:
     - `PaneSplit` with $N$ children nests `ui.SplitPercent` (`row`) or `ui.SplitVerticalPercent` (`column`), converting `Sizes[i]` into pairwise percentages and calling `layout.ResizeSplit(...)` on divider drag.
     - `PaneGroup` renders a tab strip (`ui.TabsBase` + close button + drag-to-reorder / drag-to-edge split) over the active pane's renderer (`editortab`, `difftab`, `transcriptpane`, `notes`, `checklist`, `canvas`).
2. **Code-to-Agent Tight Loop**:
   - **`ui/markdown` `Options.CodeLink`**: clicking `` `chord/next/host/host.go:42` `` in an agent message calls `workbench.OpenFile(path, line)` → `layout.OpenPane(tree, paneID, anchor)` beside the transcript pane and jumps `editor.State` to line 42.
   - **Agent Edit Review**: when the agent edits a file, `gitstatus` updates `editor.State.DiffBase` (live gutter bars) and offers one-click `ui/editor.DiffView` with `DiffState.HunkActions = true` (Revert / Keep per hunk) sharing the same `*editor.Buffer`.
   - **Inline `coding/uiview` (D614)**: tool cards in `transcriptpane.go` render structured `uiview` mounts natively using MyGo `ui` widgets directly inside the virtualized `ui.List`.
3. **Ghostty Terminal Parity (`terminalpanel.go`)**:
   - Instead of running a browser + `ghostty-vt.wasm` (845 KB) over WebSocket, `terminalpanel.go` embeds `mygo/plugins/terminal` (native `libghostty-vt` via `purego`, zero cgo) and feeds it directly from `p3/plugins/terminals` (`TerminalLink` / `ScreenFeed`) or local PTY, supporting both local and remote `p3/environments` machines.
4. **Build & Supply-Chain Discipline**:
   - Build native desktop binaries with `CGO_ENABLED=0` and `-tags mygo_nowebview` on Windows (strips WebView2).
   - Keep `github.com/egoist/mygo` imports strictly confined to `apps/p3desktop/shell/mygoshell/...` (enforced by a Go test, matching `apps/p2desktop`).
   - All `internal/workbench` and `internal/screens` logic stays framework-free and tested headlessly against the real in-process `p3` server, while `shell/mygoshell/native` is tested in parallel via `mygo v0.10.0`'s per-tester `ui.Tester` and `ui/golden`.