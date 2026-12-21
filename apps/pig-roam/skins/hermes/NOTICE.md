# Third-Party Notices & Attribution

This plugin (`@pig-roam/skin-hermes`) is an unofficial look-alike skin of the Hermes Desktop GUI layout for PiG Roam. It displays PiG's own name and brand mark and is not affiliated with Nous Research.

## Upstream Reference Sources

Design tokens, geometry constants, and interaction patterns were ported from the MIT-licensed Hermes Agent repository (`apps/desktop/` and `apps/shared/`):

| Skin File | Upstream Reference Path | Licence | Notes |
| --- | --- | --- | --- |
| `tokens.ts` | `apps/shared/src/theme-presets.ts`, `apps/desktop/src/styles.css`, `apps/desktop/src/themes/presets.ts` | MIT | Exact `nous`, `github`, and `catppuccin` colour tokens, radii, spacing, and font stacks. |
| `panes.ts` | `apps/desktop/src/app/chat/sidebar/*`, `apps/desktop/src/app/right-sidebar/*`, `apps/desktop/src/app/chat/right-rail/*` | MIT | Clean-room TypeScript DOM implementation of left sidebar, Files, Review, Preview, and Terminal panes. |
| `overlays.ts` | `apps/desktop/src/app/command-palette/*`, `apps/desktop/src/app/session-switcher.tsx`, `apps/desktop/src/app/settings/*`, `apps/desktop/src/lib/keybinds/actions.ts` | MIT | Clean-room TypeScript DOM implementation of overlays and web-honourable keybinds. |
| `icons.ts` | `@tabler/icons-react` (Tabler Icons) & `@vscode/codicons` (Microsoft VS Code Codicons) | MIT / CC-BY-4.0 | Exact SVG path glyphs from Tabler Icons (MIT, https://tabler.io/icons) and VS Code Codicons (CC-BY-4.0, https://github.com/microsoft/vscode-codicons) matching upstream `src/lib/icons.ts` and `codicon.tsx`. |
| `terminal.ts`, `assets/xterm.mjs`, `assets/addon-fit.mjs`, `assets/xterm.css` | `@xterm/xterm@6.0.0` & `@xterm/addon-fit@0.11.0` (bundled by upstream `apps/desktop/package.json:113,118`) | MIT | Full MIT licence text in `assets/LICENSE-xterm.txt`; vendored under `assets/`, statically bundled by esbuild, with xterm's 3 internal `<style>` injections routed to `document.adoptedStyleSheets` via `documentOverride` for 0 CSP violations under `style-src 'self'`. |
| `emoji.ts`, `assets/emojibase/en/data.json`, `assets/emojibase/en/shortcodes/emojibase.json` | `emojibase-data@16.0.3` (upstream `pnpm-lock.yaml` & `apps/desktop/src/app/chat/composer/hooks/use-emoji-completions.ts:31-82`) | MIT | Full MIT licence text in `assets/LICENSE-emojibase.txt`; lazy-loaded on first `:` trigger via `shell.pluginAssetUrl("@pig-roam/skin-hermes", ...)`. |
## Fonts

- **UI Sans**: Uses the upstream system font stack (`Segoe WPC`, `Segoe UI`, `-apple-system`, `BlinkMacSystemFont`, `SF Pro Text`, `system-ui`, `sans-serif`) — no proprietary fonts bundled.
- **Monospace**: Bundles `JetBrainsMono-{Regular,Bold,Italic}.woff2` in `assets/` (JetBrains Mono 2.305, the files upstream ships in `apps/desktop/src/fonts/`; SIL Open Font License 1.1, full text in `assets/LICENSE-JetBrainsMono.txt`), served via `shell.pluginAssetUrl("@pig-roam/skin-hermes", ...)` with upstream's system monospace fallback chain. Upstream's proprietary `Collapse-Bold.woff2` display face is intentionally not bundled; system UI sans is used instead.
