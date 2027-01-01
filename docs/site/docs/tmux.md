# tmux Setup

PiG works inside tmux, but tmux strips modifier information from certain keys by default. Without configuration, `Shift+Enter` and `Ctrl+Enter` are usually indistinguishable from plain `Enter`. The setup is the same as for Pi 1.12.0 ([Pi's tmux guide](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/tmux.md)).

## Check your tmux version

```bash
tmux -V
```

For tmux 3.5 or newer, use the CSI-u configuration below. For tmux 3.2 through 3.4, use the older-version configuration. You also need a terminal emulator that supports extended keys (such as Ghostty, Kitty, iTerm2, WezTerm, or Windows Terminal).

## Enable extended keys in tmux 3.5 or newer

Add these lines to `~/.tmux.conf`:

```tmux
set -g extended-keys on
set -g extended-keys-format csi-u
```

PiG requests extended-key reporting automatically when the terminal does not provide the Kitty keyboard protocol directly. With `extended-keys-format csi-u`, tmux forwards modified keys in CSI-u format, which is the most reliable configuration.

## Restart tmux

The configuration applies to the tmux server. To activate it without closing your existing sessions, reload `~/.tmux.conf` into the running server:

```bash
tmux source-file ~/.tmux.conf
```

Then restart PiG (or open a new pane) so PiG queries the updated server options and requests extended-key reporting. If you prefer a fresh tmux server instead, exit your sessions cleanly once your work is saved and start `tmux` again.

## Verify modified keys

Start PiG inside tmux and check these keys:

1. `Shift+Enter` inserts a new line in the editor.
2. `Enter` submits the prompt.
3. `Alt+Enter` queues a follow-up on macOS and Linux. Windows and WSL use `Ctrl+Q` by default.

If these keys still act like plain `Enter`, check that the terminal outside tmux reports modified keys. See [Terminal setup](/docs/latest/terminal-setup).

## Use tmux 3.2 through 3.4

These versions support extended keys but not `extended-keys-format csi-u`. Add only:

```tmux
set -g extended-keys on
```

PiG supports the xterm `modifyOtherKeys` format used by these versions. Reload `~/.tmux.conf` (or start a fresh tmux server after closing your sessions) and repeat the verification steps.

For older versions, upgrade tmux or use PiG outside tmux rather than relying on modified Enter shortcuts.

## Why `csi-u` Is Recommended

With only:

```tmux
set -g extended-keys on
```

tmux defaults to `extended-keys-format xterm`. When an application requests extended key reporting, modified keys are forwarded in xterm `modifyOtherKeys` format such as:

- `Ctrl+C` → `\x1b[27;5;99~`
- `Ctrl+D` → `\x1b[27;5;100~`
- `Ctrl+Enter` → `\x1b[27;5;13~`

With `extended-keys-format csi-u`, the same keys are forwarded as:

- `Ctrl+C` → `\x1b[99;5u`
- `Ctrl+D` → `\x1b[100;5u`
- `Ctrl+Enter` → `\x1b[13;5u`

PiG supports both formats, but `csi-u` is the recommended tmux setup.

## What This Fixes

Without tmux extended keys, modified Enter keys collapse to legacy sequences:

| Key | Without extkeys | With `csi-u` |
|-----|-----------------|--------------|
| Enter | `\r` | `\r` |
| Shift+Enter | `\r` | `\x1b[13;2u` |
| Ctrl+Enter | `\r` | `\x1b[13;5u` |
| Alt/Option+Enter | `\x1b\r` | `\x1b[13;3u` |

This affects the default keybindings (`Enter` to submit, `Shift+Enter` for newline) and any custom keybindings using modified Enter.

## Known issues

| Issue | Affects | Remedy |
|---|---|---|
| Text such as `c0c/0c0c/0c0c` appears in the editor at startup ([tmux#4749](https://github.com/tmux/tmux/issues/4749)) | tmux 3.6 | Upgrade tmux. Changing PiG's theme does not help. |
