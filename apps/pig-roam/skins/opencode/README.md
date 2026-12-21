# `@pig-roam/skin-opencode`

Unofficial look-alike skin of the OpenCode GUI layout for PiG Roam, bound to the `pig-opencode` harness. This plugin displays PiG's own name and brand mark and is not affiliated with OpenCode or Anomaly.

## Features

- **Shell**: Deep-canvas background (`--v2-background-bg-deep`) with 8px desktop / 1px mobile insets and 10px rounded raised panels (`--v2-background-bg-base`), 36px horizontal titlebar (default), vertical sidebar with 136px–640px resize and left-edge hover-peek, inbox layout, and toast notifications.
- **Themes**: Light and dark `v2` color, elevation, typography, and radius tokens.
- **Home & Draft**: Two-column Home (256px projects rail + 720px grouped sessions list with search, collapsing on tablet/mobile) and centered New-Session Draft screen with PiG mark, composer, and project/branch location bar.
- **Session**: Sticky session identity header, grouped timeline (context-gathering summary, read groups, collapsible file-edit accordions with inline `+/-` diffs, shell cards, turn diff summary, thinking blocks), composer with permission/question/elicitation docks, `@` mention and `/` slash popovers, model/agent/variant chips, attachments, and optional right side panel (Review/Files/Context/Details) and bottom pane.
- **Command Palette & Settings**: Unified `⌘K`/`⌘P` palette, web-honourable keyboard shortcuts, and full Settings screen (Preferences, Appearance, Notifications, Shortcuts, Providers, Models, Extensions, Projects, Worktrees, Server, Experimental, About).

## Install & Apply

```bash
cp -R skins/opencode ~/.pig-roam/default/plugins/opencode
pig-roam apply
```
