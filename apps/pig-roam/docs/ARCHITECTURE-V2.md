# PiG Roam v2 Architecture

PiG Roam v2 is a pure-Go (`CGO_ENABLED=0`), single-binary, plugin-extensible workspace and agent host with strict per-lane isolation, a bundled React 19 frontend, a pluggable self-hosted transport mesh, and a compiler-enforced formal verification pipeline.

---

## 1. Core vs. Plugin Boundary

PiG Roam v2 enforces a **zero-core-divergence** boundary between the minimal base host and all product features.

### Minimal Base Host (Core)
The core host contains only what must exist before plugins load:
1. **Process Bootstrap & Supervision**: CLI entrypoint, per-instance exclusive `server.sock` lock, worker IPC lifecycle, and listen-host validation (`127.0.0.1` default; explicit opt-in for non-loopback).
2. **Principals, Facets & Base Routes**: `Principal` (`person` | `worker` | `server`), `server`/`worker`/`web` facet host registries, and `/_pi-roam/` base routes.
3. **Plugin Lifecycle, Policy & Rollout**: Discovery, dependency closure, layered `AdminPluginsSection` policy (`ownFolder`, `sources`, `allowSources`, `required`, `deny`), transactional 3-step rollout (`server` → `workers` → `web`), and enforcement of the 6 base-required plugins (`pi.sign-in`, `pi.chrome`, `pi.things`, `pi.host-bridge`, `pi.control`, `pi.runner`).
4. **Layered Config & Private Storage**: Self-contained instance directories (`0700` dirs, `0600` files) under `$PIG_ROAM_HOME/<lane>` (default `~/.pig-roam/<lane>`) with POSIX owner trust checks and locked `pi.json` policy keys.
5. **Things, Workspaces & Access Engine**: Rooted workspace DAG (`Pi`), role rungs (`viewer`/`participant`/`editor`/`admin`), inert-ancestor presence (`OnPath`), group access hierarchy (`change`/`see`/`none`), invites, `PublicAddresses`, and `PiRelays`.
6. **HTTP Security & Strict `#30` CSP Middleware**:
   - Baseline header: `default-src 'none'; script-src 'self' 'nonce-<per-request>'; style-src 'self'; font-src 'self'; connect-src 'self' ws: wss:; img-src 'self' data: blob:; media-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'`.
   - Rejects any plugin CSP contribution containing `'wasm-unsafe-eval'`, `'unsafe-eval'`, or `'unsafe-inline'`.
   - DNS-rebinding `Host` allowlist (`127.0.0.1`, `localhost`, `[::1]`, plus registered `Http.hosts`).
   - Non-trust of `X-Forwarded-*` and `Forwarded` headers from untrusted peers.

### Product Capabilities as Plugins
Every feature beyond the base host lives in a versioned plugin using standard extension seams:
- **`pi.harness` & `pi.runner`**: Native in-process agent runtime (`PiG/durable`) and session worker supervision.
- **`pi.terminals`**: PTY lifecycle and server-side `libghostty-vt` over `wazero`, streaming JSON cell frames to a pure-DOM/Canvas web renderer (zero browser WASM, zero `wasm-unsafe-eval`).
- **`pig.skins`**: Dynamic themes and component-token overrides via external CSP-safe stylesheets.
- **`pig.harness-adapters`**: Optional external CLI subprocess harness adapters alongside the native `PiG/durable` default.
- **`pig.transport-mesh`**: Self-hosted multiplayer and remote access (`lan`, `proxy`, `tsnet`, `iroh`, `portal`).
- **`pig.enterprise-portal`**: Hosted portal SSO, `RelayedIdentities`, and `host-bridge` chrome integration.
- **`pig.sandbox-workspace`**: Dedicated sandbox workspace kind, side views, and asset tools.
- **`pig.sovereign-desk`**: Sovereign air-gapped project desk with audit hooks and locked device policy.

---

## 2. Four-Lane Zero-Trust Isolation

A **lane** is a completely independent PiG Roam instance with its own root directory, SQLite stores, `server.sock`, Chord host, worker process group, secret vault, and browser `(host, port)` origin. No lane shares mutable runtime state, credentials, or browser storage with another lane.

| Dimension | Lane 1: `personal` | Lane 2: `enterprise` | Lane 3: `sandbox` | Lane 4: `sovereign` |
|---|---|---|---|---|
| **Instance Root** | `~/.pig-roam/personal` | `~/.pig-roam/enterprise` | `~/.pig-roam/sandbox` | `/var/lib/pig-roam/sovereign` (`0700`) |
| **Credentials & Origin** | Local owner link + isolated vault; distinct loopback/LAN port | Portal-issued `RelayedIdentities`; dedicated loopback port | Local owner link + isolated vault; distinct loopback port | On-prem IdP / hardware-backed local owner link; dedicated on-prem origin |
| **Plugin Policy** | `BASE_REQUIRED` + coding + `pig.skins` + `pig.harness-adapters` + `pig.transport-mesh` | `BASE_REQUIRED` + coding + `pig.enterprise-portal`; denies mesh/sandbox/sovereign | `BASE_REQUIRED` + coding + `pig.sandbox-workspace` + `pig.skins`; denies portal/sovereign | `BASE_REQUIRED` + `pig.sovereign-desk`; `ownFolder: false`, closed signed sources |
| **Transport Posture** | Loopback default; opt-in `iroh`/`tsnet`/`lan`/`proxy`/`portal` | `portal` primary default; loopback-only bind | `lan` (mDNS) + `iroh` P2P QUIC multiplayer | `proxy` (mTLS/HTTPS) primary; `portal` & public relays **hard-blocked**; plaintext LAN **forbidden**; `tsnet` requires self-hosted Headscale `control_url` |

---

## 3. Desktop/Mobile Shell (`mygo v1.0.0-beta.17`) & Bundled React 19 Frontend

### Native Shell (`cmd/pig-roam-desktop`)
Upgraded to `github.com/egoist/mygo v1.0.0-beta.17`:
- **High-refresh WebViews & isolation**: `PageOptions.HighRefreshRate` (120 Hz ProMotion / WebKitGTK), `PageOptions.RuntimeName` isolation, and `Page.OnConsoleMessage` error forwarding.
- **Native file drag (`host-bridge` v1 `fileDrag`)**: Powered by `mygo/transfer` (`FilePromise`) backed by single-use authenticated download tickets.
- **Cross-platform polish**: Automatic macOS traffic-light vertical centering, `mygo_appstore`-safe builds, Linux scaled hidden titlebar icons, Windows captionless resize edges, and iOS/Android per-instance WebView `Session`/`Cookies` isolation + QR code pairing via `plugins/camera.ReadCodes`.

### Bundled TypeScript + React 19 Frontend (`web/` → `internal/webui/`)
Replaces 30K+ lines of Go-string JS with a real TypeScript workspace (`React 19.3`, `Elanor`, `@base-ui/react`, `Shiki` JS regex engine, `KaTeX`, `Pele`, `CodeMirror 6`):
- **Build-time bundling (`esbuild 0.28.2`)**: Emits hashed ESM chunks, layered CSS (`@layer reset, elanor, katex`), and pre-compressed `.gz` assets embedded via `//go:embed` in `internal/webui`.
- **Zero runtime Node.js requirement**: Stock UI is served directly from `embed.FS` with immutable cache headers and per-request CSP nonces.
- **Strict `#30` CSP**: `<Elanor.CSPProvider disableStyleElements>` eliminates inline `<style>` tags; `shiki/engine/javascript` eliminates browser WASM; `pi.terminals` renders server-side `libghostty-vt` cell frames.
- **Single host-package boundary**: 18 singleton host packages (`react`, `react-dom`, Elanor, Base UI subpaths, `/v1*` APIs) are shared across all plugin web facets.

---

## 4. Self-Hosted Multiplayer Transport Mesh (`pig.transport-mesh`)

Implements upstream `pi.public-address` (`HOSTS_MAX = 32`, atomic `HostsChange`, `Http.hosts` DNS-rebinding guard, `PublicAddresses` ranking `["relay", "host"]`) and `LoopbackBridge` (`RemoteMark` 32-byte per-process secret + header scrubbing) across five pluggable backends:
1. **`lan`**: Explicit LAN bind + optional pure-Go mDNS + TOFU/CA TLS (plaintext `trusted_lan` blocked in `sovereign`).
2. **`proxy`**: On-premises HTTPS/mTLS reverse proxy with strict `trusted_proxy_cidrs` header trust.
3. **`tsnet`**: Tailscale / self-hosted Headscale (`control_url`) via WireGuard `WhoIs` identity (`-tags tsnet` embedded or external `tailscaled` IPC).
4. **`iroh`**: Pure-Go P2P QUIC (`CGO_ENABLED=0`, Ed25519 RFC 7250 mutual TLS 1.3, NAT hole-punching, self-hosted `iroh-relay` or direct-only mode; optional companion sidecar for Rust `iroh` PQ-KEX parity).
5. **`portal`**: Outbound WSS credit-multiplexed gateway with server-isolated bearer tokens and push revocation.

**Transport Security Invariants**:
- Zero anonymous non-loopback access (requires auth enabled + at least one Owner).
- Single-use 256-bit SHA-256-hashed pairing tokens (max TTL 5 minutes) bound to a maximum role rung.
- Immediate fail-closed peer revocation tearing down active connections and streams.
- Per-lane `pi.json` policy locks (`lock: true`) enforced fail-closed at startup and commit time.

---

## 5. Formal Verification & Purity Pipeline

Every security-critical protocol is split into an **AST-pure deterministic Go kernel** (`internal/kernel/<domain>`) and an imperative shell (HTTP, SQLite, Chord, OS).

### Four Verification Layers
1. **Pure Deterministic Kernels (`internal/kernel/...`)**:
   - Every transition has the form `Step(state State, input Input, env Env) (State, []Effect, *KernelError)` with injected `NowMs` and deterministic ID generation.
   - Enforced by `cmd/roam-verify purity` (`go/parser` AST import-graph linter) banning `os`, `io/fs`, `net`, `net/http`, `database/sql`, `time`, `sync`, `math/rand`, `crypto/rand`, `context`, and all shell/runtime packages.
2. **TLA+ Protocol Specifications (`proof/tla/`)**:
   - `SessionTurnCompaction.tla`: Turn queue/compaction exclusivity, acyclic entry DAG, `SHELL` non-user authority.
   - `RemoteLoopbackPrivilege.tla`: Remote auth requirement, remote PTY opt-in, spoofed `X-Forwarded-*` rejection, `MayAsk` trust boundary, fragment-only invite secrets.
   - `MultiLaneCredentialIsolation.tla`: Vault custody readability, strict migration stage ordering, single-use principal-bound OAuth flows, cross-lane credential isolation.
   - `ChordSyncApplyOrdering.tla`: Monotonic apply sequences, stale disk write skipping, fenced reporter states, handover publish stop.
   - `ThingsCapabilityGraph.tla`: Access memo invalidation on mutation, acyclic `Pi`-rooted tree, inert-ancestor `OnPath`, group access hierarchy.
3. **Branch Reachability (`internal/kernel/reach`)**:
   - Zero-overhead `reach.Hit` / `reach.Sometimes` checkpoints (single nil-pointer check when inactive) active during tests and verification to guarantee every security guard and refusal branch is actually exercised.
4. **Mandatory Negative-Control Break-Gates (`cmd/roam-verify negcontrol`)**:
   - Programmatically injects concrete faults (`NC-01`..`NC-05`) violating purity, remote-loopback privilege, multi-lane credential isolation, `sovereign` relay locks, and pairing/host-cap invariants.
   - Asserts each fault fails with its exact pinned `FailureID`; if any gate fails to trip or returns an unexpected error, exits non-zero with `GATE_GREENWASH_DETECTED:<NC-ID>`.
