# Terminal UI

PiG provides a Go-native terminal interface matching the observable behavior of upstream Pi: startup header, transcript, editor, overlays, and footer. This page covers interactive usage, the component and event model for extensions, and how to build responsive custom UI.

PiG does not expose its internal Go TUI packages as a stable application SDK. Node extensions use Pi's `@earendil-works/pi-tui` compatibility runtime, while Go (`extensions/sdk/tui`), Rust (`extensions/sdk-rs`), and Python (`extensions/sdk-py`) extensions use the matching SDK helpers and kits. For declarative views shared between terminal and web, see [Extension views](ui-views.md) (D614).

## Start the TUI

Run `pig` without print or RPC mode:

```bash
pig
```

The TUI uses the current working directory, settings, model selection, trusted Resources, and active Piglet.

### Main areas

| Area | Purpose |
|---|---|
| Header | Startup identity and operational information. |
| Transcript | User messages, assistant output, tools, results, notices, and extension content. |
| Editor | Prompts, commands, paths, and file references. |
| Footer | Working directory, model, context, usage, and status. |
| Overlay | Owns focus for selectors, settings, tree navigation, or extension UI. |

### Core interaction

- `/` opens command completion; `@` searches project files; `Tab` completes paths and commands.
- `Enter` submits; `Shift+Enter` or `Ctrl+J` inserts a newline.
- `Escape` cancels the active dialog, compaction, Bash command, or model turn.
- `Ctrl+C` clears the editor (press again within 500 ms to exit); `Ctrl+D` on an empty editor exits.

See [Keybindings](keybindings.md) for the complete list.

### Modes

PiG supports regular and fullscreen terminal modes (`tuiMode` in [Settings](settings.md)). The TUI handles terminal resize, measures width in terminal cells, and preserves Unicode and ANSI boundaries.

## Choose an integration point

Pick the smallest UI mechanism that fits. Do not create a second terminal renderer inside an extension; PiG supplies the active theme and keybindings to each surface.

| Need | Use |
|---|---|
| Select, confirm, input, or multi-line editor | `ui.select`, `ui.confirm`, `ui.input`, `ui.editor` ([UI bridge](extension-api.md#ui-bridge)) |
| Non-blocking feedback | `ui.notify` or `ui.setStatus` ([UI bridge](extension-api.md#ui-bridge)) |
| Persistent content near the editor, or custom header/footer | `setWidget`, `setHeader`, `setFooter` ([Widgets, headers, footers](extension-api.md#widgets-headers-footers)) |
| Replace the main editor or intercept raw input | `setEditorComponent`, `onTerminalInput` ([Autocomplete, terminal input, editor component](extension-api.md#autocomplete-terminal-input-editor-component)) |
| Temporary interactive screen or overlay | `ui.custom` ([Focused custom components](extension-api.md#focused-custom-components)) |
| Custom sign-in in the header | `ui.setLogin` ([Native login](extension-api.md#native-login)) |
| Declarative views for terminal and web | [Extension views](ui-views.md) (D614) |

## Understand the component model

A component renders an array of terminal lines for an available `width`, optionally handles keyboard and mouse input, and invalidates cached output when state or theme-dependent content changes.

- **Treat rendered lines as read-only**, including `super.render(width)` in subclasses. Built-in components (`Container`, `Box`, `Text`, `Markdown`) return cached arrays when unchanged; mutating them in place corrupts later frames. Copy before modifying (`const lines = [...super.render(width)]`), and return a new array when output changes so parents do not reuse stale rows.
- **Fit every line within `width` in visible terminal columns**, not bytes or string length. ANSI escapes, wide CJK glyphs, emoji and combining characters change display width. Use `visibleWidth`, `truncateToWidth`, `sliceByColumn` and `wrapTextWithAnsi` in Node. In Go, import `github.com/Pi-in-Go/PiG/extensions/sdk/tui` as `sdktui` and use `sdktui.VisibleWidth`, `sdktui.TruncateToWidth`, `sdktui.SliceByColumn` and `sdktui.WrapTextWithAnsi`.
- **Reapply styles on every line**: PiG resets SGR styling and OSC 8 hyperlinks at each line boundary.
- **Invalidate and request a render** after state changes (`invalidate()` + `tui.requestRender()` in Node, or the invalidation callback in Go/Rust/Python).

### Extension UI and timer-driven components

Extensions can contribute notifications, status entries, widgets, headers and typed login identity, message and entry renderers, focused custom components, terminal input handlers, and theme changes. Subprocess extensions send bounded serializable state; PiG keeps socket and JSON work off the TUI render loop and renders from local cached state.

Go, Rust, Python, and Node custom components can request frames from timer-owned state changes. PiG coalesces requests, caps timer frames at the 16 ms TUI interval, and keeps input-driven frames immediate. PiG Standard uses this public contract for PiG Runner (an ordinary fused Go extension; stock PiG has no Runner-specific hook).

## Compose built-in components

Node extensions (`@earendil-works/pi-tui`) and the subprocess SDK kits provide standard components:

- Content: `Text`, `Markdown`, `Image`, `TruncatedText`
- Layout: `Container`, `VStack`, `HStack`, `Box`, `Spacer`
- Text input: `Input`, `Editor`
- Selection and settings: `SelectList`, `SettingsList`
- Viewport and progress: `ScrollView`, `Loader`, `CancellableLoader`
- Pointer: `MouseRegion`

Prefer these over rebuilding selection, scrolling, text editing, or width handling.

## Handle keyboard input and focus

Use `matchesKey()` and `Key` (Go: `sdktui.MatchesKey`, `sdktui.Key`) to match terminal input across legacy sequences, Kitty CSI-u, and modifyOtherKeys. Use the injected `KeybindingsManager` for configurable application actions.

A component displaying a text cursor should implement `Focusable` and emit `CURSOR_MARKER` (Go: `sdktui.CursorMarker`) immediately before its visual cursor. In Node components, wrap the cursor cell in `renderFakeCursor()` so the TUI draws reverse video or hides it when `showHardwareCursor` is enabled. Containers wrapping `Input` or `Editor` must propagate their `focused` state to that child so CJK/IME candidate windows position correctly.

When replacing the main editor with `setEditorComponent`, extend `CustomEditor` (or wrap the host's base editor in Go/Rust/Python; see [Extension API](extension-api.md#autocomplete-terminal-input-editor-component)) to keep application shortcuts and agent controls. Forward keys your editor does not handle to the base implementation, and clear the factory to restore the default editor.

## Handle mouse input

Fullscreen mode (`tuiMode: fullscreen`) routes normalized mouse events (`handleMouse` / `MouseRegion`) to components. A handler can mark an event handled, capture a drag sequence, request focus, or request a render.

- Unhandled wheel events scroll the nearest `ScrollView`.
- Unhandled primary-button drags remain available for transcript selection.
- OSC 8 hyperlinks take precedence over enclosing click regions.

Regular mode leaves mouse input to the terminal so native scrollback works. Always provide a keyboard path even when fullscreen mouse input is available.

## Use custom screens and overlays

`ctx.ui.custom()` gives one component control of the interactive area and resolves when the component calls `done()`.

### Build a minimal custom screen

This Node extension shows the lifecycle: cache by width, truncate to `width`, match keybindings, invalidate on state change, request a render, and finish via `done()`.

```typescript
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import { truncateToWidth } from "@earendil-works/pi-tui";

export default function (pi: ExtensionAPI) {
  pi.registerCommand("pick-target", {
    description: "Pick a deployment target",
    handler: async (_args, ctx) => {
      if (ctx.mode !== "tui") {
        ctx.ui.notify("pick-target requires interactive mode", "error");
        return;
      }

      const choices = ["development", "staging", "production"];
      const selected = await ctx.ui.custom<string | undefined>((tui, theme, keybindings, done) => {
        let selectedIndex = 0;
        let cachedWidth: number | undefined;
        let cachedLines: string[] | undefined;

        const invalidate = () => {
          cachedWidth = undefined;
          cachedLines = undefined;
        };

        return {
          render(width: number): string[] {
            if (cachedLines && cachedWidth === width) return cachedLines;
            cachedWidth = width;
            cachedLines = [
              theme.fg("accent", "Choose a deployment target"),
              ...choices.map((c, i) => `${i === selectedIndex ? "> " : "  "}${c}`),
              theme.fg("dim", "up/down move, enter selects, escape cancels"),
            ].map((line) => truncateToWidth(line, width));
            return cachedLines;
          },
          handleInput(data: string): void {
            if (keybindings.matches(data, "tui.select.up")) {
              selectedIndex = (selectedIndex - 1 + choices.length) % choices.length;
            } else if (keybindings.matches(data, "tui.select.down")) {
              selectedIndex = (selectedIndex + 1) % choices.length;
            } else if (keybindings.matches(data, "tui.select.confirm")) {
              done(choices[selectedIndex]);
              return;
            } else if (keybindings.matches(data, "tui.select.cancel")) {
              done(undefined);
              return;
            } else {
              return;
            }
            invalidate();
            tui.requestRender();
          },
          invalidate,
        };
      });

      if (selected) ctx.ui.notify(`Selected ${selected}`, "info");
    },
  });
}
```

A component without a text cursor does not need `Focusable`; one containing `Input` or `Editor` must implement `Focusable` and propagate `focused`.

### Focused custom components

For subprocess extensions, `ui.custom` runs safely off the TUI loop:

1. the extension builds and renders the component locally;
2. PiG waits for exclusive terminal focus without blocking the TUI loop;
3. PiG opens a native focus-owning shell;
4. the extension sends replaceable line snapshots;
5. PiG sends ordered input to the extension;
6. the host rejects stale-width, out-of-order, or late frames;
7. close, cancellation, reload, disconnect, or shutdown stops the worker;
8. the SDK detaches invalidation before disposing the component.

PiG suppresses identical frames, and the host render path reads only the latest completed local frame.

### Program status and overlays

Custom components do not report PiG as waiting for the user by default, because `ui.custom` also hosts loaders and non-blocking UI. When waiting for an answer, pass `blocked: { kind: "question", message: "Pick a color" }` (Go SDK `RemoteOverlayOptions.Blocked`; options object in Rust/Python) so terminals supporting [Program status](terminal-setup.md#program-status) (OSC 7501) show PiG as blocked. `kind` is `"question"`, `"permission"`, or `"auth"`. An inline component reports blocked while visible; an overlay reports blocked from when it is shown until `done()`, including while hidden with `setHidden()` or covered by another overlay. When multiple blocking prompts are open, the most recently shown supplies `kind` and `message`.

Pass `overlay: true` to draw above existing content. `overlayOptions` control `width`, `minWidth`, `maxHeight`, `anchor`, `offsetX`/`offsetY`, `row`/`col`, `margin`, `nonCapturing`, and responsive visibility. Pass `onHandle` to receive an `OverlayHandle` (`setHidden()`, `isHidden()`, `focus()`, `unfocus()`, `isFocused()`, `getBounds()`).

- Focused overlays retain keyboard ownership across ordinary renders; explicitly release or redirect focus through the handle (`unfocus()` / `focus()`) when another component should take input while the overlay stays visible.
- Create a fresh component instance per interaction.
- End a `ctx.ui.custom()` overlay by calling `done()`; do not call `OverlayHandle.hide()` on it.

## Apply themes correctly

Use the `theme` passed to your extension or component callback.

Use `theme.style()` (Go: `UITheme.Style` with `ThemeStyle`) to combine foreground/background colors with text attributes (`bold`, `dim`, `italic`, `underline`, `inverse`, `strikethrough`):

```typescript
const label = new Text(
  theme.style("Done!", {
    fg: "success",
    bg: "toolSuccessBg",
    bold: true,
  }),
  0,
  0,
);
```

A color can be a semantic token or a concrete `Color`. Foreground tokens belong in `fg` and background tokens in `bg`; to use a token in the other slot, pass its concrete color from `theme.colors` (Go: `UITheme.Colors()`), e.g. `{ fg: theme.colors.userMessageBg }`. Use `theme.appearance` (`"dark"` or `"light"`) and color helpers such as `mixColors()` (Go: `tui.MixColors`) when deriving colors. Tokens set to the terminal default render with the terminal's own color, and PiG downsamples concrete colors to truecolor or 256-color output automatically. `theme.fg()` and `theme.bg()` remain available for single semantic colors.

Do not permanently store pre-styled ANSI strings unless `invalidate()` rebuilds them; a theme change clears render caches but cannot rewrite strings saved in component state. Use `getMarkdownTheme()` for theme-matched Markdown, and `/settings` to switch active themes (from trusted user, project, Package, and Piglet Resources). See [Themes](themes.md).

## Keep rendering responsive

Rendering runs on the interactive path:

- Cache expensive layout and syntax highlighting by width and content, and clear the cache in `invalidate()`.
- Keep default views compact and reveal detail on expansion or in a dedicated screen. For custom tool renderers, handle partial results and reuse the previous component when safe.
- Capture raw terminal writes with `PI_TUI_WRITE_LOG` (file path or directory) or enable `PIG_RENDER_DEBUG` when diagnosing layout or ANSI issues. Test narrow and wide widths, wide characters, resize events, theme changes, focus transitions, and both regular and fullscreen modes.

### Rendering failures

A renderer generation has a bounded inactivity contract: if it stalls, PiG cancels that generation and keeps the last valid frame. A failed extension must not perform blocking IPC on the TUI render loop; connection failure closes state owned by that extension and leaves unrelated UI available where possible.

### Accessibility and terminal behavior

PiG supports keyboard operation across all interactive surfaces. Theme and extension authors must preserve readable contrast, focus indication, terminal-cell width, and reduced-motion expectations. See [Terminal setup](terminal-setup.md).

## Login and header identity

The startup header shows PiG's pig head where Pi shows its logo (D2): the active sprite's 16-by-14 pixel pig, 16 cells by 7 lines, with the version beside its first line and the key hints, the `Press` line, the blank line and the onboarding line beside the next ones, as Pi lays its first lines beside its 2-line logo. Lines beside the head wrap in the cells right of it; the rest of the header wraps at the full width. The compact header is 2 lines taller than Pi's. The head needs truecolor, a terminal that aligns half blocks and 31 columns; otherwise, in 256-color terminals and narrow panes, a one-line bold `PiG.` mark takes the 4 cells of Pi's logo and the hints keep Pi's layout. Apple Terminal gets Pi's own Apple Terminal layout with the `PiG.` mark in place of Pi's wordmark. `quietStartup` hides the header as in Pi, and non-interactive modes have none.

In fullscreen mode (`tuiMode: fullscreen`), clicking the pig head in the header (or the `PiG.` mark) plays PiG's version of Pi's logo animation (D87): the screen dissolves into braille dust, the pig flies to the center, grows and spins, then turns into a big side-view pig in the sprite's colors that runs in place, and Escape or Ctrl+C sends it back to the header (press again to skip). Pi plays the same animation with its own logo. `/arminsayshi`, and its PiG alias `/pigsayhi`, plays Pi's fullscreen 3D egg with the sprite's pig head in place of Armin: the pig grows out of the center, spins and slides its blocks around as a puzzle (D87). Outside fullscreen mode it draws a pig head labeled `pigsayhi` with Pi's Armin effects (D87).

`/sprite` chooses the pig from fifteen built-in sprites: `pig-default` (the default), the color variants `pink`, `green`, `mint`, `sandy`, `grey`, `blush`, `lavender` and `cloud`, and the characters `pigrogu`, `darth-vader`, `kratos`, `piglet`, `spider-ham` and `sheriff`. The color sprites are the standard pig recolored; the characters are their original pixel art. `/sprite list` lists them, `/sprite set <id>` chooses one, `/sprite` alone opens a picker, and `/sprite preview [id]` shows a sprite's full art, the `PiG.` wordmark and the pig, with its name and tagline, in an overlay that any key closes. The choice is saved in `$PIG_HOME/state/pig-standard/login.json`, where the Pigpen games read it. The command comes from the built-in `pig-login` extension, so `--no-extensions` and `-builtin:pig-login` leave it out. The saved sprite still shows in the header.

An extension or Piglet adds sprites with `ctx.ui.registerSprite({ id, name, tagline, mascot, palette })` (D2): `mascot` is the 16-by-14 pig the header draws and `/sprite preview` shows beside the wordmark, each row a string of palette symbols, `.` transparent, and `palette` maps each symbol to a `#RRGGBB` color. The id is a lowercase slug of at most 32 characters and must not be a built-in id. A registered sprite appears after the built-in ones in `/sprite list` and the picker and is saved like any other. When the extension is not loaded, the header draws `pig-default` and the saved choice stays. Pi has no sprites.

An extension replaces the header with `ctx.ui.setHeader` as in Pi, and `setHeader(undefined)` and `/reload` restore the PiG header. An extension or Piglet can also replace it with its own native login through `ctx.ui.setLogin`, a validated login definition drawn in the same header slot. PiG Standard's `piglogin` extension uses that contract with its own artwork and `/sprite` command, and replaces the built-in one.

Preview one login extension without starting a model Session:

```bash
pig extension preview-login ./my-login-extension
```

## Examples and source

- Subprocess SDKs: Go (`extensions/sdk`, `extensions/sdk/tui`), Rust (`extensions/sdk-rs`), Python (`extensions/sdk-py`), and TypeScript PiG declarations (`extensions/sdk-ts`).
- Reference docs: [Extension API](extension-api.md), [Extension views](ui-views.md), and [Extensions](extensions.md) for lifecycle, state, tools, events, and mode behavior.

### Upstream distinction

`@earendil-works/pi-tui` is the TypeScript TUI package for upstream Pi, not PiG's internal Go API. Use the [upstream TUI documentation](https://pi.dev/docs/latest/tui) when writing an in-process TypeScript extension for Pi itself.

## Related documentation

- [Using PiG](usage.md)
- [Extensions](extensions.md)
- [Extension API](extension-api.md)
- [Keybindings](keybindings.md)
- [Themes](themes.md)
- [Terminal setup](terminal-setup.md)
