<h1 align="center">PiG Roam</h1>

<p align="center">
  Desktop, mobile, and web clients for PiG, based on upstream Pi Roam.
</p>

<p align="center">
  <a href="https://github.com/Pi-in-Go/PiG/actions/workflows/pig-roam-ci.yml"><img src="https://github.com/Pi-in-Go/PiG/actions/workflows/pig-roam-ci.yml/badge.svg?branch=main" alt="PiG Roam CI"></a>
  <img src="https://img.shields.io/badge/Go-1.27+-00ADD8" alt="Go: 1.27+">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue" alt="License: MIT"></a>
  <br>
  <a href="https://github.com/earendil-works/pi/tree/main/apps/roam"><img src="https://img.shields.io/badge/Upstream-Pi%20Roam-8A2BE2" alt="Upstream: Pi Roam"></a>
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

The server and the built-in PiG agent run in Go. The standard Chord plugin host needs Node.js for the bundled web interface and sign-in. A native plugin does not need Node.js to execute.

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
docs/parity/           plugin inventory, historical file map and recorded differences
```

## Development

```sh
GOWORK=off go test -race -count=1 ./...
make branding-check
make portmap-check
```

## Upstream and license

PiG is an independent project inspired by Pi. Pi is a trademark of Earendil Inc. PiG is not affiliated with, endorsed by, or sponsored by Earendil Inc.

The reference is [Pi Roam](https://github.com/earendil-works/pi/tree/main/apps/roam) at the [repository pin](../../.upstream/pin). The [current source map](../../docs/parity/PORT_MAP_ROAM.md) records which files the inventory covers. It does not establish behavioral parity. See [how to compare the applications](docs/parity/README.md), [historical provenance](provenance.json), and [known differences](docs/parity/DIVERGENCES.md).
