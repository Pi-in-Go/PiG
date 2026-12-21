# Third-Party Notices & Attribution

This plugin (`@pig-roam/skin-opencode`) is an unofficial look-alike skin of the OpenCode GUI layout for PiG Roam. It displays PiG's own name and brand mark and is not affiliated with OpenCode or Anomaly.

## Upstream Reference Sources

Design tokens, SVG icon glyphs, layout geometry, and interaction patterns were ported from the MIT-licensed OpenCode repository (`opencode-v2.4.3`, Copyright (c) 2025 opencode):

| Skin File | Upstream Reference Path | Licence | Notes |
| --- | --- | --- | --- |
| `tokens.ts` | `packages/ui/src/styles/tokens/colors.css`, `packages/ui/src/styles/tokens/theme.css`, `packages/ui/src/styles/theme.css` | MIT | Exact v2 colour primitives, light/dark semantic tokens, elevations, typography scale, and radii. |
| `icons.ts` | `packages/ui/src/icons/catalog.ts` | MIT | Exact inline SVG stroke/fill glyphs for UI icons. |
| `styles.ts`, `web.ts` | `packages/app/src/shell/shell.tsx`, `packages/app/src/shell/titlebar/titlebar.tsx` | MIT | Clean-room TypeScript DOM implementation of deep-canvas shell, horizontal/vertical/inbox tab layouts, hover-peek sidebar, and toasts. |
| `home.ts` | `packages/app/src/home/route.tsx`, `packages/app/src/new-session/view.tsx` | MIT | Clean-room TypeScript DOM implementation of Home 2-column overview and New-Session draft screen. |
| `highlight.ts` | `packages/ui/src/context/highlight-theme.tsx`, `packages/ui/src/styles/theme.css`, `packages/session-ui/src/pierre/index.ts` | MIT | Uses OpenCode's exact `OpenCodeTheme` CSS syntax variables and intra-line diff emphasis tokens. Upstream uses `@pierre/highlights` (WASM TextMate grammars) + `@pierre/diffs`; to keep the runtime-compiled plugin lightweight without bundling WASM grammars, `highlight.ts` implements a lightweight multi-language tokenizer and prefix/suffix intra-line word diff highlighter. |
| `session.ts` | `packages/app/src/session/screen.tsx`, `packages/session-ui/src/timeline/`, `packages/session-ui/src/tools/tool-renderer.tsx`, `packages/app/src/composer/` | MIT | Clean-room TypeScript DOM implementation of grouped timeline, tool cards, composer, and interactive docks. |
| `terminal.ts` | `packages/gui-plugins/src/terminal/` | MIT | Integrated bottom PTY terminal pane wired to PiG Roam's WebSocket PTY API using `@xterm/xterm@6.0.0`, `@xterm/addon-fit@0.11.0`, and `@xterm/addon-webgl@0.19.0`. |
| `overlays.ts` | `packages/app/src/shell/commands/dialog.tsx`, `packages/app/src/settings/shell.tsx` | MIT | Clean-room TypeScript DOM implementation of Command Palette, Settings navigation/tabs, and web-honourable keybinds. |

## Bundled Fonts

Both upstream fonts are licensed under the **SIL Open Font License, Version 1.1**, which permits bundling and redistribution with copyright and full licence text intact. Embedded OpenType `name` table entries (IDs 0, 13, 14) were inspected directly on the upstream font binaries before bundling under `skins/opencode/assets/` and serving via `shell.pluginAssetUrl`:

- **Inter** (`assets/Inter.ttf`, full licence in `assets/Inter-OFL.txt`):
  - Upstream path: `packages/app/public/assets/Inter.ttf`
  - Embedded `name` ID 0: `Copyright 2016 The Inter Project Authors (https://github.com/rsms/inter)`
  - Embedded `name` ID 13/14: `SIL Open Font License, Version 1.1` (`https://openfontlicense.org`)
- **OpenMono** (`assets/OpenMono-{Regular,Bold,Italic}-latin.woff2`, full licence in `assets/OpenMono-OFL.txt`):
  - Upstream paths: `packages/app/src/assets/fonts/OpenMono-{Regular,Bold,Italic}-latin.woff2`, `packages/app/public/assets/OpenMono-OFL.txt`
  - Embedded `name` ID 0: `Copyright 2015-2026, Renzhi Li (aka. Belleve Invis, belleve@typeof.net). Copyright 2025, Ahmed Hatem (https://github.com/ahatem). Copyright 2026, Anomaly.`
  - Licence: SIL Open Font License, Version 1.1 (with exact upstream metric overrides `ascent-override: 96.5%; descent-override: 28.5%; line-gap-override: 0%`).

## Bundled Terminal Emulator

- **xterm.js** (`assets/xterm.js`, `assets/xterm.css`, `assets/addon-fit.js`, `assets/addon-webgl.js`, full MIT licence in `assets/xterm-LICENSE.txt`):
  - Packages: `@xterm/xterm@6.0.0`, `@xterm/addon-fit@0.11.0`, `@xterm/addon-webgl@0.19.0` (pure JavaScript/WebGL, MIT License, Copyright (c) 2017-2019 The xterm.js authors).
  - `assets/xterm.js` is modified from the published package: its `document.createElement("style")` calls are replaced with constructable stylesheets (`document.adoptedStyleSheets`), because the page's `style-src 'self'` policy blocks injected `<style>` elements. Nothing else is changed.
  - Served from `/plugins/@pig-roam/skin-opencode/assets/` via `<script src>` and `<link rel="stylesheet">` so the integrated terminal runs cleanly under PiG Roam's `script-src 'self'` and `style-src 'self'` CSP without `'unsafe-eval'` or `'wasm-unsafe-eval'`.
