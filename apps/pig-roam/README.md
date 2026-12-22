<h1 align="center">PiG Roam</h1>

<p align="center">
  Go-native desktop, mobile, and web GUI for PiG in <code>PiG/apps/pig-roam</code>, mirroring upstream Pi Roam (<code>apps/p4</code>) with dynamic harness skins and six-language localization.
</p>

<p align="center">
  <a href="https://github.com/Pi-in-Go/PiG/actions/workflows/pig-roam-ci.yml"><img src="https://github.com/Pi-in-Go/PiG/actions/workflows/pig-roam-ci.yml/badge.svg?branch=main" alt="PiG Roam CI"></a>
  <img src="https://img.shields.io/badge/Go-1.27+-00ADD8" alt="Go: 1.27+">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue" alt="License: MIT"></a>
  <br>
  <a href="https://github.com/earendil-works/pi"><img src="https://img.shields.io/badge/Upstream-Pi%20Roam%20(apps/p4)-8A2BE2" alt="Upstream: Pi Roam (apps/p4)"></a>
  <a href="https://pi-in-go.dev"><img src="https://img.shields.io/badge/PiG-pi--in--go.dev-25c99b" alt="PiG: pi-in-go.dev"></a>
</p>

---

**PiG Roam** (`github.com/Pi-in-Go/PiG/apps/pig-roam`) is a single Go codebase living in the [PiG](https://github.com/Pi-in-Go/PiG) monorepo. It runs as a standalone web UI, a responsive mobile web UI, an iOS/Android app, and a native desktop app (macOS, Windows, Linux via WebView) on top of PiG's `chord`, `durable`, `coding`, `ai`, and `env` packages, localized across `en`, `de`, `ja`, `zh`, `ko`, `es`, and `fr`.

State and config live isolated under `$PIG_ROAM_HOME` (fallback `$PIGGY_HOME`) or `~/.pig-roam`. To import portable state from upstream or legacy installs without executing code, run `pig-roam eat <p4|pi-roam|piggy|PATH>`.

## Quick start

```sh
GOWORK=off go build -o dist/pig-roam-cli ./cmd/pig-roam
./dist/pig-roam-cli
```

For the native desktop shell (`PiGRoam.app` / `pig-roam`):

```sh
GOWORK=off go -C cmd/pig-roam-desktop build -o ../../dist/pig-roam .
```

## Layout

```text
cmd/pig-roam/          CLI, HTTP server, and web UI entry point (pig-roam-cli)
cmd/pig-roam-desktop/  native desktop & mobile shell (mygo WebView, dev.piingo.pigroam)
internal/              Chord runtime, Durable sessions, Things world, i18n (de/ja/zh/ko/es/fr), HTTP API, @pig-roam/* web entry
skins/                 dynamic GUI skins (@pig-roam/skin-*: Hermes, OpenCode, DSH)
scripts/               branding invariant gate (check-branding.py) and parity checker (check-portmap.py)
docs/parity/           canonical PORT_MAP.md, DIVERGENCES.md, inventory (*.jsonl), and handover
```

## Development

```sh
GOWORK=off go test -race -count=1 ./...
make branding-check
make portmap-check
```

## Upstream and license

Mirrors [earendil-works/pi](https://github.com/earendil-works/pi) `apps/p4` (Pi Roam). See [`provenance.json`](provenance.json), [`docs/parity/DIVERGENCES.md`](docs/parity/DIVERGENCES.md), and [`docs/parity/inventory/`](docs/parity/inventory/) for pinned scope and parity status.
