# `@pig-roam/skin-dsh`

Unofficial look-alike skin of the DSH web GUI layout for PiG Roam, bound to the `pig-dsh` harness. This plugin displays PiG's own name and brand mark (`renderBrandMark`) and is not affiliated with or endorsed by DeepSeek.

## Features

- **Three-column Shell**: 280px left sidebar (56px icon rail below 1024px, overlay drawer below 768px) with pointer-captured drag resize handles, `clamp(680px, 64%, 880px)` chat column, 76px conversation header aligned with the right sidebar's 38px tab strip + 38px pane header, 28px panel radius, and 0.5px hairline strokes inside elevation shadows.
- **Themes**: Exact `--dsw-*` light and dark palettes (`body[data-ds-dark-theme]`).
- **Sidebar & Workspaces**: PiG brand mark + `DSH` pill, New Session elevated button, Plugins panel nav, collapsible workspace tree with live search, pin/rename/archive/delete actions, and footer More menu (Settings, Keyboard shortcuts, Theme toggle).
- **Conversation & Trajectory**: EmptyHero screen, right-aligned user bubbles with secret masking, collapsible TurnProcess summary with reasoning and typed tool cards, Markdown + code blocks, interactive approval/clarify/plan takeovers, 28px-radius composer with `/` and `@` triggers, and Developer Tools Trajectory ledger.
- **Right Sidebar, Settings & Shortcuts**: Docking right sidebar (Files, Preview, Changes Review, Guide), 824×800 Settings modal (General, Models, Plugins), and web-honourable keyboard shortcuts.
- **Verification**: Go e2e tests (`internal/server/skin_dsh_e2e_test.go`) verify plugin compilation, asset serving, interactive streams, and usage passthrough; browser DOM rendering is verified by the recorded comparison, not by CI.
## Install & Apply

```bash
cp -R skins/dsh ~/.pig-roam/default/plugins/dsh
pig-roam apply
```
