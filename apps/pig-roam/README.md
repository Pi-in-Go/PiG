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

PiG Roam puts your coding agents in one window: start a session, watch it work, answer it, and pick it up again from another screen. It runs on your computer. Open it as a desktop app, in a browser, or from your phone on the same network.

It is the Go version of [Pi Roam](https://github.com/earendil-works/pi) and works with the [`pig`](https://pi-in-go.dev) agent.

## Install

**macOS and Linux** (also Android in Termux):

```sh
curl -fsSL https://raw.githubusercontent.com/Pi-in-Go/PiG/main/apps/pig-roam/install.sh | sh
```

**Windows**, in PowerShell:

```powershell
irm https://raw.githubusercontent.com/Pi-in-Go/PiG/main/apps/pig-roam/install.ps1 | iex
```

Or download `pig-roam-<version>-windows-amd64-setup.exe` (or `arm64`) from the [releases page](https://github.com/Pi-in-Go/PiG/releases?q=apps%2Fpig-roam) and run it.

You need nothing else first. PiG Roam runs on Node.js and the `pig` agent. The installer fetches each one only when your computer does not have it. Every download is checked before it is used, and nothing needs administrator rights.

## Start

Open **PiG Roam** from your applications, or run:

```sh
pig-roam
```

Then pick a model provider, sign in or paste a key, and choose **Coding** to start a session.

On a server without a screen, `pig-roam start` runs it in the background and prints a link to open in a browser.

## Guides

- [Using PiG Roam](docs/guide.md): sign-in, phones and other computers, updating, your data, and what to do when something is wrong
- [Plugins](docs/plugins.md) and [writing your own](docs/plugin-authoring.md)
- [Skins](docs/skin-shell-api.md)
- [How it differs from Pi Roam](docs/parity/DIVERGENCES.md)

## Build from source

You need this only to change PiG Roam itself. It takes Go 1.27 or newer.

```sh
GOWORK=off go build -o dist/pig-roam-cli ./cmd/pig-roam
GOWORK=off go -C cmd/pig-roam-desktop build -o ../../dist/pig-roam .
```

The first is the server and command, the second also opens the desktop window. [Releasing](docs/RELEASING.md) describes the packages.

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
