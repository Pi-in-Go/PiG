# Using PiG

Run `pig` in the directory you want to work in to start the interactive TUI. PiG uses that directory to discover files, instructions and configuration, and to group saved sessions. PiG commands include top-level CLI verbs, slash commands inside the TUI, and keyboard shortcuts. The interactive use follows Pi 1.12.0 ([Pi's terminal usage guide](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/usage.md)).

PiG may ask whether you trust the working directory before loading its project resources. See [Project trust](/docs/latest/security#project-trust).

The transcript shows your prompts, PiG's responses, tool calls, results, and errors. You write prompts and commands in the editor. The footer shows the current folder, session, model, context usage, and accumulated usage and cost.

- [Command line](/docs/latest/cli) lists the CLI verbs, the generic subcommands, and the `pig docs` commands for the embedded reference bundle.
- [Slash commands](/docs/latest/slash-commands) lists the commands you type in the TUI editor.
- [Keybindings](/docs/latest/keybindings) describes how to change the default shortcuts.

## Enter a prompt

Type a request and press `Enter` to send it. Use `Shift+Enter` or `Ctrl+J` to add a line, or press `Ctrl+G` to edit a longer prompt in your configured external editor.

To include files or images:

- Type `@` to search for a file and insert its path into your prompt. The `@` only opens the search: selected files and folders are inserted as plain paths, and the search continues inside a selected folder.
- Press `Tab` to complete a path.
- Paste an image or drag it into a compatible terminal.

### Autocomplete

Use `Tab` to accept a suggestion and `Escape` to dismiss the menu. Provider arguments for `/login` show the provider name and its authentication methods. Command-argument and fuzzy-file suggestions show descriptions when the terminal is wide enough. Ordinary directory listings show entry names without an extra path description.

Type `/` to open command completion. Symbol prefixes such as `@`, `#`, and extension-provided triggers work after whitespace or CJK punctuation. PiG combines rapid symbol keystrokes into one request after 20 ms. Press `Tab` to complete a bare path immediately.

A single forced suggestion is applied without opening a menu. Multiple suggestions stay open while you refine the prefix. `Tab` accepts the highlighted item and closes the menu. `Enter` accepts a command argument without submitting the prompt. Moving the cursor refreshes an open menu, and undo restores the text and cursor from before completion.

### Prompt history

The editor keeps the most recent 100 prompts. It ignores empty entries and consecutive duplicates after trimming surrounding whitespace. Trimming follows Pi's JavaScript rules: it removes a byte-order mark (U+FEFF) at either end but preserves the next-line character (U+0085). Editor submission uses the same rule.

Use Up at the start of the editor to browse older prompts. Use Down at the end of a recalled prompt to browse newer prompts and restore the draft.

### Word navigation and large pastes

Word movement and deletion preserve Chinese, Japanese, Thai, Lao, Khmer and Burmese dictionary boundaries and ASCII punctuation stops. A large paste appears as a compact marker. Left/Right, word actions, Backspace/Delete, and mouse positioning treat a registered marker as one unit. Manually typed marker-like text remains ordinary text.

### Editor scrolling

The editor border shows centered counts for hidden lines above or below the visible input. Narrow borders truncate the indicator without discarding the whole label. Border coloring applies after the row is laid out.

### Editor text positions

The native editor counts logical cursor columns in UTF-16 code units, as Pi does. It preserves an unpaired surrogate until later input joins or edits it. Terminal output encodes unpaired surrogates as replacement characters. Left/Right and deletion still use grapheme boundaries rather than splitting a complete emoji.

## Follow PiG's work

PiG shows each tool call and result while it works. Press `Ctrl+O` to expand or collapse tool output. Press `Ctrl+T` to show or hide thinking blocks.

The startup header lists the instructions and resources PiG loaded. The editor border indicates the current thinking level. The footer updates as the model uses context and reports usage.

PiG does not ask before every tool call. Review commands and changed files, and use a sandbox for untrusted or unattended work. See [Security](/docs/latest/security).

## Change direction

You can send more input while PiG is working:

| What you want | Action |
|---|---|
| Adjust the current task | Type a message and press `Enter` |
| Add work after the current task | Type a message and press `Alt+Enter` (`Ctrl+Q` on Windows and WSL) |
| Return queued messages to the editor | Press `Alt+Up` (`Alt+Q` on Windows and WSL) |
| Stop the current task | Press `Escape` |

A message sent with `Enter` waits until the current response and its tool calls finish, then steers the next response. A follow-up sent with `Alt+Enter` waits until PiG finishes the current task. Aborting returns queued messages to the editor. Returning queued messages to the editor keeps queued extension custom messages queued. Pi 1.12.0 drops those custom messages (D135, [Pi #9886](https://github.com/earendil-works/pi/issues/9886)).

Windows Terminal reserves some Alt shortcuts. See [Terminal setup](/docs/latest/terminal-setup) for the Windows alternatives.

## Change the model or settings

Type `/` to search the available commands. The commands you will use most often are:

- `/model` selects a model. Press `Ctrl+L` to open the same selector.
- `/thinking` selects how much reasoning the current model uses. Press `Shift+Tab` to cycle through supported levels.
- `/login` and `/logout` manage provider access.
- `/settings` changes common preferences.

Prompt templates, skills, and extensions can add more commands to the same menu. See [Models](/docs/latest/models), [Configuration](/docs/latest/configuration), or the complete [Slash commands](/docs/latest/slash-commands) reference.

## Continue or start over

PiG saves sessions automatically unless session persistence is disabled with `--no-session`.

- `/new` starts a new session.
- `/resume` opens another saved session.
- `/name` gives the current session a recognizable name.
- `/session` shows its file, ID, message count, token usage, and cost.

Use `/tree`, `/fork`, or `/clone` when you want to explore another approach without losing existing work. Use `/compact` to reduce the conversation history sent to the model. See [Sessions](/docs/latest/sessions) for these workflows.

After leaving PiG, run `pig --continue` from the same folder to resume its most recent session.

## Run a terminal command

Prefix a command with `!` to run it and include its output in the conversation:

```text
!git status
```

Use `!!` when you want to run a command without sending its output to the model. See [Shell aliases](/docs/latest/shell-aliases) to configure the shell and aliases used for `!` and `!!`.

## Copy, export, or share results

Press `Ctrl+X` or run `/copy` to copy the last assistant response. Use `/export` to save the session as HTML or JSONL.

Use `/share` to upload an unlisted session share to `pi-in-go.dev` that expires after 30 days (Pi shares a secret GitHub gist or a Radius artifact, D64). Review the session first because it can contain prompts, tool output, file contents, and credentials exposed during the conversation.

## Adjust the terminal

Fullscreen mode, the default, keeps the editor and status area fixed while the transcript scrolls within the terminal window. Regular mode uses the terminal's normal scrollback. Choose a mode through `/settings` or `--tui-mode`.

Terminal support for mouse input, keyboard shortcuts, and inline images varies. See [Terminal setup](/docs/latest/terminal-setup) for platform-specific configuration and [Keybindings](/docs/latest/keybindings) for every configurable shortcut. Run `/hotkeys` to inspect the shortcuts active in your current session.

## Collect diagnostic information

When troubleshooting terminal rendering or conversation state, run `/debug`. PiG writes the rendered terminal lines and current session messages to `pig-debug.log` in your agent directory (`~/.pig/agent/pig-debug.log`). Review this file before sharing it: it can contain prompts, model responses, tool output, file contents, and terminal data.

To package a bug report for a PiG issue without uploading anything, run `/bug [description]` (D62).

## Keyboard shortcuts

| Key | Action |
|---|---|
| `Enter` | Submit message. |
| `Shift+Enter` / `Ctrl+J` | Newline in editor. |
| `Esc` | Cancel the active dialog, compaction, Bash command, or model turn. An extension tool that ignores its abort signal is abandoned after 3 seconds; Pi waits for it without a limit (D111). |
| `Ctrl+C` | Clear the editor; press it again within 500 ms to exit. |
| `Ctrl+D` | Exit on empty editor. |
| `Ctrl+P` / `Shift+Ctrl+P` | Cycle to next/previous scoped model (provider-qualified). |
| `Shift+Tab` | Cycle thinking level on reasoning-capable models. |
| `Tab` | Autocomplete (slash commands, paths, mentions). |
| `Ctrl+L` | Open the model selector. |
| `Ctrl+O` | Expand or collapse tool output. |
| `Ctrl+T` | Show or hide thinking blocks. |
| `Ctrl+G` | Open the current editor buffer in `externalEditor`, `$VISUAL`, `$EDITOR`, Notepad on Windows, or `nano` elsewhere. |
| `Ctrl+X` | Copy the last assistant message, as `/copy` does. |

Extensions can register more shortcuts. An extension shortcut on a key of a reserved built-in action, such as `app.interrupt` or `tui.input.submit`, is skipped with a warning. An extension shortcut on the key of another built-in action replaces that action with a warning. When two extensions register one key, the later one wins with a warning.

## Core-vs-extension precedence

Built-in commands always win, as in Pi. When an extension registers a slash command with a built-in name, the built-in command runs, autocomplete skips the extension command, and PiG shows a warning. When two extensions register the same name, each command gets an invocation name with a numeric suffix, such as `/deploy:1` and `/deploy:2`. The same rule applies to CLI command paths: core paths are dispatched before contributed top-level or nested paths.
