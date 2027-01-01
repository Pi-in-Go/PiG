# Themes

Themes control the colors PiG uses in interactive mode and HTML exports. PiG includes the `system`, `dark`, and `light` themes. Select one theme, follow your terminal's light or dark appearance, or create your own palette.

## Use your terminal's colors

The `system` theme is the default. It builds PiG's colors from your terminal's theme so PiG matches the terminal instead of bringing its own palette:

- PiG queries the terminal's default foreground and background colors and its 16 ANSI colors.
- Each color takes its hue from one ANSI color, for example errors from red and links from blue.
- PiG sets each color's lightness so it stands out from the background by a minimum contrast. Body text keeps at least a 4.5:1 WCAG contrast ratio on the background and every panel.
- When the terminal switches between light and dark, PiG queries the colors again and rebuilds the theme.

The theme adapts to what the terminal reports:

| Terminal reports | Result |
|---|---|
| Background and ANSI colors | Colors from the terminal palette, placed for the actual background. |
| Background only | PiG's own hues, placed for the actual background. |
| Nothing | ANSI color indices and the terminal's default colors, which the terminal renders itself. Secondary text is faint, and panels have no background color. |

PiG asks the terminal for its colors at startup. Terminals usually answer within a few milliseconds, and PiG waits at most 100 ms before showing the startup header. If the terminal does not answer in time, PiG uses the ANSI color fallback and still applies the colors if they arrive later, for example over a slow SSH connection. `system` is a reserved name: a custom theme with that name is ignored.

## Choose a theme

Open `/settings` and select **Theme**. You can use one theme for every terminal appearance or choose separate themes for light and dark terminals.

The selection is saved as the `theme` [setting](/docs/latest/settings) in `~/.pig/agent/settings.json`:

```json
{
  "theme": "dark"
}
```

Without a `theme` setting, PiG uses `system`.

Use `--use-theme` to choose the initial theme for one invocation without changing the saved setting ([Command line](/docs/latest/cli)):

```bash
pig --use-theme light
pig --use-theme light/dark
```

### Select a theme

Start PiG, run `/settings`, and select the active theme. PiG writes the choice to the applicable settings file.

### Automatic switching

Choose **Automatic** in the theme submenu to select separate themes for light and dark terminal appearance, or set the pair directly:

```json
{
  "theme": "light/dark"
}
```

The first name is the light theme and the second is the dark theme. Theme names cannot contain `/` because PiG reserves it for this format.

PiG decides whether the terminal is light or dark from its reported background and foreground colors. If the terminal does not report its background, PiG uses the terminal's light/dark notification (DEC mode 2031), then the `COLORFGBG` environment variable, then dark. The same decision picks the theme of a light/dark pair and the appearance of `system`. Live switching requires terminal support for DEC mode 2031 color-scheme notifications. PiG preserves the pair when the terminal appearance changes; selecting a single theme, including through an extension, disables automatic switching.

## Worked example: choose a theme

Open the settings list, type `theme` to find the row and press `Enter`. Checked on PiG, a fresh start shows `system` (the theme made from your terminal's own colours):

```text
> theme
→ Theme                             system
  Default thinking level per model  none
  Color theme for the interface
  Type to search · Enter/Space to change · Esc to cancel
```

```text
Theme
Select a theme, or choose automatic to follow terminal appearance.
→ ✓ system     Theme created from your terminal's colors
    automatic  Use separate themes for light and dark terminal appearance
    dark
    light
  Enter to select · Esc to go back
```

The check mark shows the theme in use. Move to `dark` and press `Enter`. The colours change at once, the row now reads `Theme  dark`, and PiG has written the choice to `~/.pig/agent/settings.json`:

```json
{
  "lastChangelogVersion": "1.2.0",
  "theme": "dark"
}
```

## Create a custom theme

Copy one of the [built-in themes](https://github.com/earendil-works/pi/tree/main/packages/coding-agent/src/modes/interactive/theme) or create a new JSON file conforming to the [theme JSON schema](https://pi.dev/schemas/theme.schema.json). The built-in themes use OKHSL colors with variables for shared roles, so you can adjust hue, saturation, or lightness directly.

1. Save the file as `<agent-dir>/themes/my-theme.json`. The agent directory defaults to `~/.pig/agent`.
2. Set its `name` to `my-theme`.
3. Change values in `vars` and `colors`.
4. Select `my-theme` through `/settings`.

Use the theme name as the filename. PiG hot-reloads the active user theme only from `<agent-dir>/themes/<name>.json`. Run `/reload` after adding or changing a theme from any other source.

### Reload

In an interactive session, PiG watches the selected custom theme's file under `~/.pig/agent/themes/`. File notifications debounce for 100 ms before reload. A missing or invalid file leaves the last valid theme active. An operating-system watcher error stops notifications without terminating the session. Select the theme again to restart its watcher.

Theme previews do not replace the active watch registration. Themes from other Resource directories and Resource configuration changes still require `/reload`.

Use `/reload` after you change a theme file or Resource configuration:

```text
/reload
```

A failed Resource reload leaves the previous working extension set active. Theme parse errors are reported instead of silently selecting another authored theme.

## Understand the theme file

| Property | Required | Responsibility |
|---|---|---|
| `$schema` | No | Enables editor validation and completion against `https://pi.dev/schemas/theme.schema.json`. |
| `name` | Yes | Identifies the theme in selectors and settings. Must be unique, cannot contain `/`, and cannot be `system`. |
| `appearance` | No | `"dark"` or `"light"`: the background the theme is designed for. PiG detects it from the theme colors when omitted. |
| `vars` | No | Defines reusable color values. Variables can reference other variables. |
| `colors` | Yes | Assigns colors to terminal UI roles. The schema identifies required and optional roles. |
| `export` | No | Overrides page and panel backgrounds in HTML exports. |

PiG validates every theme file against Pi's strict theme schema at startup and on reload. Pi 1.2.0 made the schema strict, so a theme file that loaded in Pi 1.1.0 can now be rejected: only the documented top-level fields and color tokens are accepted. Define reusable custom colors under `vars`; custom keys under `colors` or `export` and extra top-level metadata are rejected.

A color can be written in six forms:

| Form | Example | Meaning |
|---|---|---|
| RGB hexadecimal | `"#0af"` or `"#00aaff"` | A three- or six-digit sRGB color. |
| OKLCH | `"oklch(62% 0.1 200)"` | Perceptual lightness, chroma, and hue. |
| OKHSL | `"okhsl(250 60% 55%)"` | Hue, saturation, and lightness. Saturation is relative to the most the sRGB gamut allows at that hue and lightness, so every value is in gamut and equal saturation looks equally colorful. |
| 256-color index | `39` | An ANSI palette index from `0` through `255`. |
| Variable reference | `"primary"` | The value of an entry in `vars`. |
| Terminal default | `""` | The terminal's default foreground or background color. |

Terminal default colors render as the terminal's own colors. Where PiG needs a concrete value, such as HTML export or extension color math, it uses the default colors the terminal reports, or a black or white guess based on the theme's appearance.

PiG resolves chained variable references. A missing variable or circular reference makes the theme invalid. PiG uses truecolor when available, gamut-maps OKLCH to sRGB, and approximates colors for 256-color terminals. HTML exports convert OKHSL values to hexadecimal because CSS does not support them. If colors differ from their source values, check your terminal's truecolor detection and contrast settings ([Terminal setup](/docs/latest/terminal-setup)).

Use the [theme JSON schema](https://pi.dev/schemas/theme.schema.json) for the exact properties, required colors, and accepted value types. PiG reports invalid theme files during startup and `/reload`.

## Find the color to change

Theme colors describe interface roles rather than individual components:

| Area | Color names |
|---|---|
| General interface | `accent`, `border*`, `text`, `muted`, `dim`, `success`, `error`, `warning` |
| Selection and fullscreen | `selectedBg`, `searchMatch*`, `scrollbar*` |
| Messages | `userMessage*`, `customMessage*`, `thinkingText` |
| Tool execution | `toolPendingBg`, `toolSuccessBg`, `toolErrorBg`, `toolTitle`, `toolOutput` |
| Markdown | `md*` |
| Tool diffs | `toolDiff*` |
| Syntax highlighting | `syntax*` |
| Editor modes | `thinking*`, `bashMode` |
| HTML export | `export.pageBg`, `export.cardBg`, `export.infoBg` |

Five colors are optional and inherit another color when omitted:

| Optional color | Fallback |
|---|---|
| `scrollbarTrack` | `muted` |
| `scrollbarThumb` | `text` |
| `searchMatchBg` | `selectedBg` |
| `searchMatchText` | `text` |
| `thinkingMax` | `thinkingXhigh` |

If `export` colors are omitted, PiG derives HTML page and panel backgrounds from `userMessageBg`.

## Load a theme from a project or package

Place a project theme in `.pig/themes/`. Project themes load only after [project trust](/docs/latest/security) is granted.

You can also load theme files and directories through the `themes` setting or distribute them in a Package. See [Configuration](/docs/latest/configuration), [Settings](/docs/latest/settings), and [Packages](/docs/latest/packages).

Each loaded theme must have a unique name. PiG reports duplicate names as resource collisions.

### Theme sources

PiG can load theme Resources from:

- `~/.pig/agent/themes/`;
- trusted project Resources (`.pig/themes/`);
- configured Package members;
- explicit settings paths;
- an active Piglet's permitted Resource set.

Project theme discovery requires project trust.

### Packages and Piglets

A Package can distribute a theme Resource. Installing the Package makes the theme available to normal Resource discovery and filters.

A Piglet can select Resources for one agent application and control ambient discovery. The Piglet does not copy or rewrite the theme.

A Package never activates a Piglet.

## Extension access

Extensions can list themes, inspect a named theme, and request a theme change through the public UI context. `ctx.ui.theme.sourcePath` reports the source file of the active theme, also for a theme loaded from a file that the active registry does not hold.

A subprocess extension receives serializable theme data. It cannot transfer a live host theme object across the process boundary.

## Security

A theme is data, but the Package that distributes it can also contain executable extensions or instruction Resources. Review complete Package membership before installation.

## Upstream compatibility

PiG follows the theme behavior of Pi 1.12.0 where the Go TUI exposes the same observable contract. The TypeScript package `@earendil-works/pi-tui` is a Pi package, not a PiG Go API.

See [Pi's theme documentation](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/themes.md) for the complete theme format and its color tokens.

## Related documentation

- [Settings](/docs/latest/settings)
- [Packages](/docs/latest/packages)
- [Piglets](/docs/latest/piglets)
- [Terminal UI](/docs/latest/tui)
