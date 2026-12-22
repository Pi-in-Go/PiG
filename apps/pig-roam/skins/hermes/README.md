# PiG Roam Hermes Skin (`@pig-roam/skin-hermes`)

An **unofficial look-alike skin** of the Hermes Desktop GUI layout for PiG Roam, carrying PiG's own name and brand mark (`renderBrandMark`) and bound to the `pig-hermes` Go harness. Not affiliated with or endorsed by Nous Research.

## What It Provides

- **Shell**: 34px desktop titlebar (44px on coarse touch pointers) with PiG's brand mark, left/right sidebar toggles, side-flip, layout presets (`default`, `focus`, `basic`, `terminal`, `quad`), theme toggle, and settings trigger; resizable 3-column split workspace (`237px` left sidebar, main chat + collapsible bottom terminal deck, `237px` right rail for Files / Review / Preview); and 20px customizable statusbar.
- **Theme**: Default `nous` theme in dark and light modes with exact upstream colour, spacing, typography, and radius tokens (`apps/shared/src/theme-presets.ts` and `apps/desktop/src/styles.css`), plus `github` and `catppuccin` presets.
- **Chat & Composer**: Sticky user message bubbles, markdown/code/GFM table rendering, thinking disclosures, quiet scaffold rows folding consecutive read/search tool runs (`Explored N files`), specialized tool cards (file edit diff, terminal, web/browser, memory, generic), error cards, pending approval stack, collapsible git/workspace status stack, prompt queue, attachment chips, model & reasoning pills, and Up/Down prompt history.
- **Overlays & Keyboard**: Command Palette (`⌘K` / `⌘P`) with nested Theme and Color Mode pages, MRU Session Switcher (`⌃Tab`), Settings overlay (`⌘,`), Command Center (`⌘.`), right-click context menus, in-transcript Find bar (`⌘F`), and web-honourable shortcuts from upstream `keybinds.jsonl`.

## Installation

Copy `skins/hermes` into your PiG Roam instance's `plugins/` directory and apply:

```sh
cp -R skins/hermes ~/.pig-roam/default/plugins/hermes
pig-roam apply
```

Then activate `hermes.desktop` in PiG Roam (or via `setActiveSkin("hermes.desktop")`).

## Known Gaps

See `SHELL-REQUESTS.md` for shell APIs needed to back interactive PTY terminals, live approval RPCs, subagent telemetry, and gateway config persistence.
