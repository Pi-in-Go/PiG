# Terminal setup

Most modern terminals work with PiG without extra setup. Use this page when modified keys, scrolling, links, images, colors, or input-method editor (IME) positioning do not behave as expected.

PiG uses extended-key protocols so terminals can distinguish combinations such as `Shift+Enter` and `Alt+Enter` from plain `Enter`. Terminal proxies, multiplexers, and built-in IDE terminals can alter or strip that information.

## Troubleshooting

| Symptom | Start here |
|---|---|
| `Shift+Enter` submits instead of inserting a newline | Your terminal's section below; for tmux, see [Run PiG in tmux](tmux.md) |
| `Alt+Enter` does not queue a follow-up | [WezTerm](#wezterm), [Alacritty](#alacritty), or [Windows Terminal](#windows-terminal) |
| Fullscreen scrolling is unusually slow | [iTerm2](#iterm2) |
| Links work but show no hover preview | [Ghostty](#ghostty) |
| Inline images or colors are not detected | [Override detected capabilities](#override-detected-capabilities) |
| An IME candidate window appears in the wrong place | [WezTerm](#wezterm) or [IntelliJ IDEA](#intellij-idea-integrated-terminal) |
| Modified keys fail only inside tmux | [Run PiG in tmux](tmux.md) |
| After PiG exits, moving the mouse or typing inserts text like `[<35;12;5M` or `[;;;129:3u` | [Recover the terminal after PiG was killed](#recover-the-terminal-after-pig-was-killed) |

Use `/hotkeys` to inspect active shortcuts. See [Keybindings](keybindings.md) to change them.

### Keys that do not respond

A terminal sends a key to PiG only if it does not consume the key itself. Check whether the key works outside PiG; if the terminal binds it to a command, unbind it there or rebind the PiG action in [Keybindings](keybindings.md).

### tmux

`tmux` must enable extended keys, or modified keys such as `Shift+Enter` and `Ctrl+Enter` arrive unmodified. PiG warns at startup when it detects the wrong setting (it stays quiet if a sandbox blocks querying tmux).

Add both lines to `~/.tmux.conf` and reload your config in an active server (or open a new tmux session):

```tmux
set -g extended-keys on
set -g extended-keys-format csi-u
```

`extended-keys-format xterm` also forwards modified keys with less information; PiG warns about it and works best with `csi-u`. See [Run PiG in tmux](tmux.md) for passthrough, hyperlinks, and full tmux setup.

### Termux

Termux reports window size changes differently from desktop terminals. PiG detects `TERMUX_VERSION` and skips full-buffer repaints on resize, because the repaint costs more than it fixes there.

## Kitty

Kitty supports the required keyboard protocol without additional configuration.

## iTerm2

Regular terminal mode works without additional configuration.

### Fix slow fullscreen scrolling

In fullscreen mode, PiG owns the viewport, so iTerm2 sends mouse-wheel reports instead of scrolling native terminal history. Fast trackpad gestures can then move only about one line at a time.

1. Open **iTerm2 > Settings > Advanced**.
2. Search for **Trackpad scrolls fast?**.
3. Set it to **No**.

This setting is iTerm2-wide and can affect native trackpad scrolling (tracked in [iTerm2 issue 9619](https://gitlab.com/gnachman/iterm2/-/work_items/9619)).

## Apple Terminal

PiG enables enhanced key reporting when available. If Terminal.app still sends plain Return or `ESC` + Return for `Shift+Enter`, PiG checks the local macOS Shift modifier state and treats it as `Shift+Enter`. `ESC` + Return without Shift remains `Alt+Enter`.

This fallback works only when PiG runs on the same Mac as Terminal.app, not over SSH.

## Ghostty

Add this mapping to Ghostty's configuration if `Alt+Backspace` does not work:

```text
keybind = alt+backspace=text:\x1b\x7f
```

Ghostty reads `~/Library/Application Support/com.mitchellh.ghostty/config` on macOS and `~/.config/ghostty/config` on Linux.

Older Claude Code configs may include:

```text
keybind = shift+enter=text:\n
```

That sends a raw linefeed, which PiG cannot distinguish from `Ctrl+J`. Remove it if an older Claude Code setup is the only reason it is there; PiG already binds `Ctrl+J` for newlines, and keeping that mapping prevents PiG and tmux from receiving a real `Shift+Enter`.

### Open links in fullscreen mode

Links remain clickable in fullscreen mode, but Ghostty suppresses its hover underline and URL preview while PiG captures mouse input. Hold `Shift+Command` on macOS or `Shift+Ctrl` on Linux for Ghostty's native link handling.

## WezTerm

WezTerm normally reports `Shift+Enter` through xterm extended keys. To enable the Kitty keyboard protocol explicitly in `~/.wezterm.lua`:

```lua
local wezterm = require 'wezterm'
local config = wezterm.config_builder()
config.enable_kitty_keyboard = true
return config
```

### Forward Alt+Enter on macOS

WezTerm binds `Option+Enter` to fullscreen by default on macOS. Forward it to PiG's follow-up queue in `config.keys`:

```lua
local wezterm = require 'wezterm'
local config = wezterm.config_builder()
config.keys = {
  {
    key = 'Enter',
    mods = 'ALT',
    action = wezterm.action.SendString('\x1b[13;3u'),
  },
}
return config
```

### Position an IME candidate window in WSL

If CJK IME candidates do not follow PiG's text cursor in WSL, enable the hardware cursor:

```bash
PI_HARDWARE_CURSOR=1 pig
```

Or set `"showHardwareCursor": true` in [Settings](settings.md).

## Alacritty

Alacritty normally reports `Shift+Enter`. On macOS, `Option+Enter` can arrive as plain `Enter`. Add this to `~/.config/alacritty/alacritty.toml` and restart Alacritty:

```toml
[[keyboard.bindings]]
key = "Enter"
mods = "Alt"
chars = "\u001b[13;3u"
```

## VS Code integrated terminal

VS Code 1.109.5 and newer enable the Kitty keyboard protocol by default. For older versions, add a terminal binding to `keybindings.json`:

```json
{
  "key": "shift+enter",
  "command": "workbench.action.terminal.sendSequence",
  "args": { "text": "\u001b[13;2u" },
  "when": "terminalFocus"
}
```

User `keybindings.json` locations:

- macOS: `~/Library/Application Support/Code/User/keybindings.json`
- Linux: `~/.config/Code/User/keybindings.json`
- Windows: `%APPDATA%\Code\User\keybindings.json`

## Zed integrated terminal

Add these bindings to Zed's `keymap.json`:

```json
{
  "context": "Terminal",
  "bindings": {
    "shift-enter": ["terminal::SendText", "\u001b[13;2u"],
    "ctrl--": ["terminal::SendText", "\u001b[45;5u"],
    "ctrl-alt-]": ["terminal::SendText", "\u001b[93;7u"]
  }
}
```

## Windows Terminal

Windows Terminal uses PiG's Windows and WSL shortcut defaults. See [Keybindings](keybindings.md).

### Forward Shift+Enter

On native Windows, PiG checks the local Shift state and treats plain Return or `ESC` + Return as `Shift+Enter` while Shift is held. That fallback does not work in WSL or over SSH. To forward it explicitly, open Windows Terminal's `settings.json` (`Ctrl+Shift+,` or **Settings > Open JSON file**) and add to `actions`:

```json
{
  "command": { "action": "sendInput", "input": "\u001b[13;2u" },
  "keys": "shift+enter"
}
```

Fully close and reopen Windows Terminal to apply.

### Use Alt+Enter for follow-ups

Windows Terminal binds `Alt+Enter` to fullscreen by default, so PiG uses `Ctrl+Q` for follow-ups on Windows and WSL. To use `Alt+Enter` instead, forward the key in Windows Terminal and bind `app.message.followUp` to `alt+enter` in `~/.pig/agent/keybindings.json`. See [Keybindings](keybindings.md).

## xfce4-terminal and Terminator

These terminals cannot reliably distinguish modified Enter keys from plain `Enter`, so shortcuts such as `Ctrl+Enter` or `Shift+Enter` may not work. Use a terminal with modern extended-key support (Kitty, Ghostty, WezTerm, iTerm2, Windows Terminal, or a compatible Alacritty build) when you need them.

## IntelliJ IDEA integrated terminal

IntelliJ IDEA's built-in terminal cannot reliably distinguish `Shift+Enter` from plain `Enter`. Use `Ctrl+J` for a newline or run PiG in a terminal with extended-key support.

If an IME candidate window does not follow the text cursor, enable the hardware cursor:

```bash
PI_HARDWARE_CURSOR=1 pig
```

Or set `"showHardwareCursor": true` in [Settings](settings.md).

## Override detected capabilities

PiG automatically detects OSC 8 hyperlinks, inline image protocols, and truecolor support from environment variables. A terminal proxy or multiplexer can make that detection inaccurate.

| Capability | Environment variable | Setting |
|---|---|---|
| Hyperlinks | `PI_HYPERLINKS=1\|0\|auto` | `terminal.hyperlinks: true\|false\|"auto"` |
| Inline images | `PI_IMAGE_PROTOCOL=kitty\|iterm2\|none\|auto` | `terminal.images: "kitty"\|"iterm2"\|false\|"auto"` |
| Truecolor | `PI_TRUE_COLOR=1\|0\|auto` | `terminal.trueColor: true\|false\|"auto"` |

Settings take precedence over environment variables. An unset value or `auto` keeps automatic detection.

GNU screen forwards truecolor only with `truecolor on` in `~/.screenrc` (screen 4.7+), so PiG uses 256 colors when `TERM` starts with `screen`. Set `PI_TRUE_COLOR=1` if you enabled it.

Only force a capability supported by the complete terminal path; unsupported escape sequences can corrupt rendering. See [Environment variables](environment-variables.md) and [Settings](settings.md).

### What PiG detects

PiG reads environment variables rather than querying the terminal for capabilities, avoiding startup delays on non-responding terminals.

| Terminal | Images | True color | Hyperlinks |
|---|---|---|---|
| Kitty | yes | yes | yes |
| Ghostty | yes | yes | yes |
| WezTerm | yes | yes | yes |
| iTerm2 | yes | yes | yes |
| Warp | yes | yes | yes |
| VS Code | no | yes | yes |
| Alacritty | no | yes | yes |
| Zed | no | yes | yes |
| Windows Terminal | no | yes | yes |
| JetBrains | no | yes | no |
| Apple Terminal | no | with `COLORTERM` | no |

PiG inspects `TERM_PROGRAM`, `TERM`, and `COLORTERM` first, and also recognizes `KITTY_WINDOW_ID`, `GHOSTTY_RESOURCES_DIR`, `WEZTERM_PANE`, `ITERM_SESSION_ID`, `WARP_SESSION_ID`, and `WT_SESSION`. An unrecognized terminal gets true color only when `COLORTERM=truecolor` or `COLORTERM=24bit`, with images and hyperlinks off.

Inside `tmux` or `screen`, PiG turns images off because the multiplexer sits between PiG and the outer terminal. Hyperlinks stay off in `screen`; in `tmux`, PiG queries whether the attached client forwards hyperlinks and enables them only when it does.

### Images

PiG renders inline images when the terminal supports the Kitty graphics protocol or the iTerm2 protocol, and writes the file path instead everywhere else so no information is lost. Inside `tmux` or `screen`, run outside the multiplexer or set `PI_IMAGE_PROTOCOL` when your multiplexer forwards the protocol.

## Display problems

| Symptom | Cause | What to do |
|---|---|---|
| PiG exits with `Rendered line N exceeds terminal width` | a component wrote a row wider than the terminal | fix the component to truncate its rows to the render width; the crash log lists every rendered row with its width |
| colors look wrong | the terminal reports no true color | set `COLORTERM=truecolor` if the terminal supports it |
| a stray `[?62;22c` appears | the terminal answered a capability query late | PiG consumes this answer; report it with the terminal name |
| in fullscreen mode, rows show text that belongs elsewhere after the transcript scrolls | the terminal does not move rows inside a scroll region correctly | set `PIG_TUI_SCROLL_ROWS=0`, and report it with the terminal name |

In fullscreen mode, when the transcript grows or scrolls, PiG moves unchanged rows with a scroll region and draws only rows that changed; Pi draws every row that changed (D205). The screen is identical while writing a fraction of the bytes, which helps most over tmux or SSH. Set `PIG_TUI_SCROLL_ROWS=0` to draw every changed row, as Pi does.

Fullscreen mode can also send only the cells a frame changes (D624). It is opt-in in 0.8.0: set `"terminal": {"screenWriter": "writer"}` in the global settings file, or `PIG_TUI_SCREEN_WRITER=writer`, to turn it on (with neither, or with `PIG_TUI_SCREEN_WRITER=pi`, PiG writes what Pi writes). With it on, a changed row is written from its first cell through its last changed cell, unchanged frames are skipped, and partially written rows are written whole after 250 ms of quiet. The screen is identical, with roughly 10% fewer bytes on long streamed answers and 80% fewer on file writes. Programs that inspect raw output (`script`, `tmux pipe-pane`, CI logs) see different bytes for the same text. `PIG_TUI_SCREEN_WRITER_LOG=path` records incoming and outgoing writes for bug reports (the file contains screen bytes, including typed text).

Set `PIG_RENDER_DEBUG` to any value for render diagnostics, or `PI_TUI_WRITE_LOG` (a file path or existing directory) to capture the raw terminal write stream.

As in Pi, a row wider than the terminal is fatal only on a differential render. PiG then writes `pi-tui-crash.log` to the agent directory (or the system temp directory if there is none) with the terminal width, offending row and width, and every rendered row, restores the terminal, prints the error with the log path, and exits with status 1. First renders, forced full renders, and post-resize full renders emit an over-wide row unchanged.

## Recover the terminal after PiG was killed

PiG enables key, mouse, and paste reporting while running, plus the alternate screen in fullscreen mode, and disables them on exit. If PiG is killed (`kill -9`, Task Manager, out of memory), those modes stay active and the shell prints their reports into the prompt.

The real fix is to find what killed PiG (OOM killer, wrapper script, or IDE) and stop it. To reset the affected pane immediately (starting and quitting PiG again is not enough):

bash or zsh:

```bash
printf '\e[<16u\e[=0;1u\e[>4;0m\e[?2004;1000;1002;1003;1004;1006l\e[?7;25h'
```

PowerShell:

```powershell
$e = [char]27; [Console]::Write("$e[<16u$e[=0;1u$e[>4;0m$e[?2004;1000;1002;1003;1004;1006l$e[?7;25h")
```

If the prompt still shows PiG's last screen, also run `printf '\e[?1049l'` or `[Console]::Write("$([char]27)[?1049l")` — only in that case, otherwise it disrupts the shell's line editor.

If you cannot type in the pane, start PiG in another tab and ask it to reset the other terminal tab with the reset sequence from PiG's terminal-setup docs, then press `Ctrl+C` in the fixed tab to clear the line.

## Program status

PiG reports its state with the [Program Status Protocol (OSC 7501)](https://www.superlogical.com/rex/docs/build/program-status), so terminals and agent dashboards can show whether it is working, waiting for you, done, or failed:

| State | When |
|---|---|
| `working` | An agent run or compaction is in progress. Message: session name. |
| `blocked` | An extension dialog, blocking custom component, or login waits for you. Message: dialog title or blocked message. |
| `done` | A run finished. Message: session name. |
| `error` | A run ended with an unretried error. Message: first line of the error. |
| `idle` | PiG started, or you cancelled the run. |

Reports never include prompts or model output. The reported `app` is `pig` (D2). PiG sends reports only after the terminal answers its support query; `tmux` and `screen` do not forward them. Set `PI_PROGRAM_STATUS=1` to report without querying, or `PI_PROGRAM_STATUS=0` to disable reporting.

## Program resume

PiG tells supporting terminals how to restore the session after a terminal restart using the [Program Resume Protocol (OSC 7577)](https://www.superlogical.com/rex/docs/build/program-resume). Terminals that support it set `OSC7577_TOKEN`; PiG reports only when that variable is present.

The reported command contains everything needed to resume without PiG's environment: `pig --session <id>` (or a Piglet binary's own name, D2; or the session file path when opened from outside the session directory), `--agent-dir` and `--session-dir` when non-default, and any startup restriction or resource flags as typed (`-t`/`--tools`, extensions, skills, prompt templates, themes, context files, system prompts, project trust, `--models`). The terminal runs it in the session's directory.

PiG updates the command on start, resume, fork, and after a new session's first message. It clears the command while a new session has no messages, when you quit (`Ctrl+D`, `Ctrl+C` twice, `/quit`), or when you open a session from another directory while startup flags were given. When the terminal closes or restarts (`SIGHUP`, `SIGTERM`), PiG leaves the command in place so the terminal can resume it.

Terminals resume a command only when a trust rule allows it. For example, in Rex's `init.lua`:

```lua
local function trust_pig(name, ...)
	rex.set("resume.trust.pig_" .. name, { command = { "pig", ... } })
end

local id = rex.match.uuid
trust_pig("plain", "--session", id)
trust_pig("readonly", "--session", id, "-t", "read,grep,find,ls")
```

PiG removes `OSC7577_TOKEN` from its own environment at startup so shells, editors, MCP servers, and extension processes it spawns cannot inspect or forge resume commands.

## Related

- [Run PiG in tmux](tmux.md) covers tmux extended keys, passthrough, and hyperlinks.
- [Keybindings](keybindings.md) lists actions and default keys.
- [Settings](settings.md) and [Environment variables](environment-variables.md) list configuration options and overrides.
- [Config](config.md) lists the files and directories PiG reads.
