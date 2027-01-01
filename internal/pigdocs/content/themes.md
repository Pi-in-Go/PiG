# Themes

Themes control the colors PiG uses in interactive mode and HTML exports. PiG
includes the `system`, `dark`, and `light` themes. You can use your terminal's
own palette, select a fixed theme, follow light/dark appearance automatically,
or create a custom theme.

## Use your terminal's colors

The `system` theme is the default. It builds PiG's colors from your terminal's
theme so PiG matches the terminal instead of bringing its own palette:

- PiG queries the terminal's default foreground and background colors and its
  16 ANSI colors.
- Each PiG color takes its hue from one ANSI color, for example errors from red
  and links from blue.
- PiG sets each color's lightness for minimum contrast. Body text keeps at
  least a 4.5:1 WCAG contrast ratio on the background and every panel.
- When the terminal switches between light and dark, PiG queries the colors
  again and rebuilds the theme.

The theme adapts to what the terminal reports:

| Terminal reports | Result |
|---|---|
| Background and ANSI colors | Colors from the terminal palette, placed for the actual background. |
| Background only | PiG's own hues, placed for the actual background. |
| Nothing | ANSI color indices and the terminal's default colors, rendered by the terminal. Secondary text is faint, and panels have no background color. |

PiG asks the terminal for its colors at startup and waits at most 100 ms before
showing the startup header. If the terminal does not answer in time, PiG uses
the ANSI color fallback and still applies the colors if they arrive later (for
example over a slow SSH connection). `system` is a reserved name: a custom
theme with that name is ignored.

## Choose a theme

Open `/settings` and select **Theme**. PiG writes the choice to the applicable
settings file (`~/.pig/agent/settings.json` for user settings):

```json
{
  "theme": "dark"
}
```

Without a `theme` setting, PiG uses `system`.

### Automatic switching

Choose **Automatic** in the theme submenu to select separate themes for light
and dark terminal appearance, or set the pair directly (light first, dark
second):

```json
{
  "theme": "light/dark"
}
```

PiG decides whether the terminal is light or dark from its reported background
and foreground colors. If the terminal does not report its background, PiG uses
the terminal's light/dark notification (DEC mode 2031), then the `COLORFGBG`
environment variable, then dark. The same decision picks the active theme of a
`light/dark` pair and the appearance of `system`. Live switching requires
terminal support for DEC mode 2031 color-scheme notifications. PiG preserves
the pair when terminal appearance changes; selecting a single theme, including
through an extension, disables automatic switching. Theme names cannot contain
`/` because PiG reserves it for this format.

Use `--use-theme` to choose the initial theme for one invocation without
changing the saved setting:

```bash
pig --use-theme light
pig --use-theme light/dark
```

## Create a custom theme

A theme is one JSON file conforming to the
[theme JSON schema](https://pi.dev/schemas/theme.schema.json). Built-in themes
use OKHSL colors with `vars` for shared values so you can adjust hue,
saturation, or lightness directly.

1. Save the file as `~/.pig/agent/themes/my-theme.json` (or
   `$PIG_CODING_AGENT_DIR/themes/my-theme.json`).
2. Set `name` to `my-theme`.
3. Give every required role in `colors` a value. Reuse values through `vars`.
4. Select `my-theme` in `/settings`, or run `pig --use-theme my-theme`.

A minimal file:

```json
{
  "name": "my-theme",
  "appearance": "dark",
  "vars": { "primary": "#00aaff", "ink": "#e6e6e6" },
  "colors": { "accent": "primary", "text": "ink" }
}
```

This file is not complete: `colors` needs all 51 required roles listed below.
Name the file after the theme. PiG hot-reloads the active user theme at once
only from `<agent-dir>/themes/<name>.json`. Run `/reload` after changing a
theme from any other source. To test a file without installing it, run
`pig --theme ./my-theme.json`.

## Understand the theme file

| Property | Required | Responsibility |
|---|---|---|
| `$schema` | No | Enables editor validation and completion against the [published schema](https://pi.dev/schemas/theme.schema.json). |
| `name` | Yes | Names the theme in selectors and settings. Must be unique, cannot contain `/`, and cannot be `system`. |
| `appearance` | No | `"dark"` or `"light"`: the background the theme is made for. PiG detects it from the colors when omitted. |
| `vars` | No | Reusable color values. A variable can refer to another variable. |
| `colors` | Yes | One color for each terminal UI role. |
| `export` | No | `pageBg`, `cardBg`, and `infoBg` for HTML exports. PiG derives them from `userMessageBg` when omitted. |

A color can have one of six forms:

| Form | Example | Meaning |
|---|---|---|
| RGB hexadecimal | `"#0af"` or `"#00aaff"` | A three-digit or six-digit sRGB color. |
| OKLCH | `"oklch(62% 0.1 200)"` | Perceptual lightness, chroma, and hue. |
| OKHSL | `"okhsl(250 60% 55%)"` | Hue, saturation, and lightness. Every value is inside the sRGB gamut. |
| 256-color index | `39` | An ANSI palette index from `0` to `255`. |
| Variable reference | `"primary"` | The value of an entry in `vars`. |
| Terminal default | `""` | The foreground or background color of the terminal. |

Terminal default colors render as the terminal's own colors; where a concrete
value is needed (HTML export or extension color math), PiG uses the terminal's
reported default colors or a black/white guess based on `appearance`.

PiG resolves chained variable references. A missing variable or a circular
reference makes the theme invalid. Theme objects are strict: any unknown key at
the top level or under `colors` or `export` fails validation (a typo such as
`accentt` fails with `must not have additional properties`). Put custom
reusable colors under `vars`. A missing required role fails too. PiG uses
truecolor when available, gamut-maps OKLCH to sRGB, approximates colors for
256-color terminals, and converts OKHSL to hex in HTML exports.

The interactive screen reports an invalid theme at startup and at `/reload`.
Print mode and `pig status --json` do not check theme files, so open `pig` and
select the theme to test it. If colors look wrong, check terminal color support
and overrides in [Terminal setup](terminal-setup.md).

## Find the color to change

Theme colors name interface roles, not single components.

| Area | Color names |
|---|---|
| General interface | `accent`, `border`, `borderAccent`, `borderMuted`, `text`, `muted`, `dim`, `success`, `error`, `warning` |
| Selection | `selectedBg` |
| Messages | `userMessageBg`, `userMessageText`, `customMessageBg`, `customMessageText`, `customMessageLabel`, `thinkingText` |
| Tool execution | `toolPendingBg`, `toolSuccessBg`, `toolErrorBg`, `toolTitle`, `toolOutput` |
| Markdown | `mdHeading`, `mdLink`, `mdLinkUrl`, `mdCode`, `mdCodeBlock`, `mdCodeBlockBorder`, `mdQuote`, `mdQuoteBorder`, `mdHr`, `mdListBullet` |
| Tool diffs | `toolDiffAdded`, `toolDiffRemoved`, `toolDiffContext` |
| Syntax highlighting | `syntaxComment`, `syntaxKeyword`, `syntaxFunction`, `syntaxVariable`, `syntaxString`, `syntaxNumber`, `syntaxType`, `syntaxOperator`, `syntaxPunctuation` |
| Thinking levels and shell mode | `thinkingOff`, `thinkingMinimal`, `thinkingLow`, `thinkingMedium`, `thinkingHigh`, `thinkingXhigh`, `bashMode` |
| HTML export | `export.pageBg`, `export.cardBg`, `export.infoBg` (optional; derived from `userMessageBg`) |

The first eight rows are the 51 required roles. Five more roles are optional
and use a fallback when omitted:

| Optional color | Fallback |
|---|---|
| `scrollbarTrack` | `muted` |
| `scrollbarThumb` | `text` |
| `searchMatchBg` | `selectedBg` |
| `searchMatchText` | `text` |
| `thinkingMax` | `thinkingXhigh` |

## Load a theme from a project or package

Place a project theme in `.pig/themes/`. Project themes load only after
[project trust](trust.md) is granted.

### Theme sources

PiG can load theme Resources from:

- `~/.pig/agent/themes/`;
- `.pig/themes/` (trusted project Resources);
- configured Package members;
- explicit `themes` settings paths (see [Config](config.md) and [Settings](settings.md));
- an active Piglet's permitted Resource set.

Each loaded theme must have a unique name. PiG reports duplicate names as
resource collisions.

### Packages and Piglets

A [Package](packages.md) can distribute a theme Resource. Installing the
Package makes the theme available to normal Resource discovery and filters.

A [Piglet](piglets.md) can select Resources for one agent application and
control ambient discovery. The Piglet does not copy or rewrite the theme. A
Package never activates a Piglet.

### Reload

Use `/reload` after you change a theme file or Resource configuration:

```text
/reload
```

A failed Resource reload leaves the previous working extension set active.
Theme parse errors are reported instead of silently selecting another authored
theme.

### Extension access

Extensions can list themes, inspect a named theme, and request a theme change
through the public UI context. A subprocess extension receives serializable
theme data; it cannot transfer a live host theme object across the process
boundary.

### Security

A theme is data, but the Package that distributes it can also contain
executable extensions or instruction Resources. Review complete Package
membership before installation.

### Upstream compatibility

PiG follows Pi theme behavior where the Go TUI exposes the same observable
contract. The TypeScript package `@earendil-works/pi-tui` remains an upstream
Pi package, not a PiG Go API. The theme file format above is the same as
upstream Pi's, with PiG paths.

## Related documentation

- [Settings](settings.md)
- [Config](config.md)
- [Packages](packages.md)
- [Piglets](piglets.md)
- [Terminal UI](tui.md)
