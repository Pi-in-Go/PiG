# Third-Party Notices & Attribution

This plugin (`@pig-roam/skin-dsh`) is an unofficial look-alike skin of the DSH web GUI layout for PiG Roam. It renders PiG's own name and brand mark (`renderBrandMark`) and is not affiliated with or endorsed by DeepSeek.

## Brand Guidelines Compliance (`BRAND_GUIDELINES.md`)

Per upstream `BRAND_GUIDELINES.md` at commit `da0d984`:

> - In your project's descriptive text, you may use "DeepSeek Harness" to truthfully and accurately describe your project's relationship with DeepSeek Harness, for example, "built on DeepSeek Harness" or "compatible with DeepSeek Harness."
> - If you wish your project name to reflect its association with the DeepSeek Harness ecosystem, we recommend using the abbreviated "DSH" designation for naming, which is both clear and facilitates communication within the community.
> - When naming your project, please avoid using the full "DeepSeek Harness" trademark directly.
> - Additionally, please avoid using official brand materials in your promotions or presentations in a way that could cause misunderstanding, so as not to give users the false impression of official endorsement, cooperation, or authorization.

Accordingly, this skin:
- Uses only the abbreviated `DSH` designation (`@pig-roam/skin-dsh`, `dsh.web`, `pig-dsh`) and never uses the full trademark in any UI string or package name.
- Omits all official brand assets (`packages/client/ui-brand-official`, `FishLogo`, `BrandWordmark`, `PixelWhale`, `running-whale@2x.png`) and renders PiG's own brand mark via `renderBrandMark` in `sidebar.brand.*` and the conversation hero.

## Upstream Reference Sources (MIT)

Design tokens, SVG icon glyphs, layout geometry, and interaction patterns were ported from the MIT-licensed repository at commit `da0d984` (`LICENSE:1-21`):

| Skin File | Upstream Reference Path | Licence | Notes |
| --- | --- | --- | --- |
| `tokens.ts` | `packages/client/ui-theme/src/styles/design-platform.css`, `base.css`, `gradient-shadow-text.css` | MIT | Exact `--dsw-*` light/dark colour tokens, radii (`--dsw-radius-panel: 28px`), elevation shadows, and typography scale. |
| `icons.ts` | `packages/client/ui-primitives/src/client/icons/artwork.ts` | MIT | First-party custom SVG stroke/fill UI icons (`non-scaling-stroke`), excluding all brand whale marks. |
| `styles.ts`, `web.ts` | `packages/client/ui-layout/src/client/AppFrame.tsx`, `columns.ts`, `AppFrame.module.css` | MIT | Clean-room TypeScript DOM implementation of the three-column grid frame, responsive breakpoints (`1024px`, `768px`), and drag handles. |
| `sidebar.ts` | `packages/client/ui-sidebar/src/client/SidebarRoot.tsx`, `packages/client/ui-workspace/src/client/rows/WorkspaceBrowser.tsx` | MIT | Clean-room TypeScript DOM implementation of the left sidebar, rail mode, workspace tree, search, and footer More menu. |
| `conversation.ts` | `packages/client/ui-conversation/src/client/skeleton/*`, `packages/client/ui-chat/src/client/chat/*`, `packages/client/ui-tool/src/client/tool/*`, `packages/client/ui-trajectory/src/client/*` | MIT | Clean-room TypeScript DOM implementation of EmptyHero, 76px header, chat transcript, tool cards, 28px composer, and Trajectory view. |
| `panels.ts`, `terminal.ts` | `packages/client/ui-sidebar-right/src/client/shell/*`, `packages/client/ui-sidebar-terminal/src/client/*`, `packages/client/ui-settings-general/src/client/*`, `packages/client/ui-plugin-manager/src/client/*` | MIT | Clean-room TypeScript DOM implementation of the right sidebar docking panel, Terminal tab, Settings modal (`824×800`), Plugins, and Shortcuts overlay. |

## Bundled Third-Party Libraries & Fonts

- **Montserrat** (`skins/dsh/assets/montserrat-{light,regular,medium}.woff2`, weights 300/400/500, copied from `packages/client/ui-theme/src/styles/` at commit `da0d984`) is licensed under the **SIL Open Font License, Version 1.1**. The full unmodified OFL 1.1 licence text is bundled at `skins/dsh/assets/Montserrat-OFL.txt` (Copyright 2024 The Montserrat.Git Project Authors, `https://github.com/JulietaUla/Montserrat.git`). `web.ts` loads the bundled webfonts via `shell.pluginAssetUrl("@pig-roam/skin-dsh", "montserrat-*.woff2")` inside `registerSkin({ css })`.
- **`@xterm/xterm` v6.0.0, `@xterm/addon-fit` v0.11.0 & `@xterm/addon-webgl` v0.19.0** (`skins/dsh/assets/xterm.js`, `addon-fit.js`, `addon-webgl.js`, `xterm.css`, matching `packages/client/ui-sidebar-terminal/package.json:67-68`) are licensed under the **MIT License**. Full licence text bundled at `skins/dsh/assets/xterm-LICENSE.txt`:
Copyright (c) 2017-2019, The xterm.js authors (https://github.com/xtermjs/xterm.js)
Copyright (c) 2014-2016, SourceLair Private Company (https://www.sourcelair.com)
Copyright (c) 2012-2013, Christopher Jeffrey (https://github.com/chjj/)

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in
all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN
THE SOFTWARE.
```
