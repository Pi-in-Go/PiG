# PiG Roam third-party notices

## Upstream and embedded components

The following components use the MIT terms reproduced in `LICENSE`:

- [Pi apps/p4](https://github.com/earendil-works/pi/tree/23b38e60d3506a7fefc2b31db65e680f4d7a8350/apps/p4), Copyright (c) 2026 Earendil Inc. PiG Roam ports the desktop and web application to Go.
- [PiG](https://github.com/Pi-in-Go/PiG), Copyright Michael Kinsy. PiG also credits Pi, Copyright (c) 2025 Mario Zechner. Its third-party components have separate terms.
- [MyGo](https://github.com/egoist/mygo/tree/v1.0.0-beta.13), Copyright (c) 2026 MyGo contributors, used by the desktop shell.
- [Ghostty](https://github.com/ghostty-org/ghostty), Copyright (c) 2024 Mitchell Hashimoto, Ghostty contributors. See `internal/terminals/ghostty/LICENSE` in the source distribution.
- [models.dev](https://github.com/sst/models.dev) provider logos, Copyright (c) 2025 models.dev, in `internal/runtime/p4gui/auth_providers/provider-logos.svg`. The names and logos belong to their owners.
- [Oklab and OKHSL reference implementation](https://bottosson.github.io/posts/colorpicker/), Copyright (c) 2021 Björn Ottosson, ported for the terminal palette.

The following embedded components use other open-source licenses:

- [highlight.js](https://github.com/highlightjs/highlight.js/tree/10.7.3) (BSD-3-Clause), Copyright (c) 2006, Ivan Sagalaev, as PiG's Go port of it, for the colors of code. Its license is in the notices of the PiG module.
- The plugin library (`internal/pluginlib/dist/library.js.gz`) holds [React](https://github.com/facebook/react), [Elanor](https://www.npmjs.com/package/@earendil-works/elanor-react), [Base UI](https://github.com/mui/base-ui), [CodeMirror](https://codemirror.net/) and smaller packages (MIT), together with `@earendil-works/elanor-icons-react` (Apache-2.0). `internal/pluginlib/dist/licenses.txt` names each with its version and its license text; the app serves it at `/_p4/plugin-library/licenses.txt`.

## Optional skins in the source distribution

The skin directories contain component-specific credits, modifications and license texts:

- [DSH](skins/dsh/NOTICE.md): DeepSeek Harness design and glyphs (MIT), Montserrat (SIL Open Font License 1.1) and xterm.js with its add-ons (MIT).
- [Hermes](skins/hermes/NOTICE.md): Hermes Agent design and Tabler Icons (MIT), Microsoft VS Code Codicons ([CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)), JetBrains Mono (SIL Open Font License 1.1), Emojibase and xterm.js with its add-ons (MIT).
- [OpenCode](skins/opencode/NOTICE.md): OpenCode design and glyphs (MIT), Inter and OpenMono (SIL Open Font License 1.1) and xterm.js with its add-ons (MIT).

Keep each skin's `NOTICE.md` and the license files under its `assets/` directory with that skin when redistributing it.

## Go dependencies

The root and desktop `go.mod` and `go.sum` files identify the dependency versions used by each module. Binary distributions include the Go license and the license and notice files from the dependency modules for that target below. Some module notices cover additional components not present in every binary.
