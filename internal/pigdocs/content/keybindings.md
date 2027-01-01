# Keybindings

PiG reads keybindings from `~/.pig/agent/keybindings.json`. The file is optional. If it is absent, PiG uses the defaults in this page. Set `PIG_CODING_AGENT_DIR` to read the file from a different directory.

Run `/hotkeys` to list the keys that are active in the current session.

## Assign keybindings

Create `~/.pig/agent/keybindings.json` (see [Config](config.md)) and map each action identifier to one key or a list of keys:

```json
{
  "app.tools.expand": ["ctrl+e"],
  "app.session.new": "ctrl+shift+n",
  "app.session.tree": ["ctrl+shift+t", "alt+shift+t"]
}
```

A binding in the file replaces the default for that action; it does not add to it. Actions you do not name keep their defaults. Set an action to `[]` to leave it unbound:

```json
{
  "tui.altScreen.pageUp": []
}
```

After editing `keybindings.json`, run `/reload` to apply the changes to the active session.

A custom `tui.input.submit` binding submits messages and slash commands through the normal interactive handler. Enabling `PIG_DEBUG_KEYS` does not change that binding.

If two actions claim the same key, PiG records the conflict and keeps both bindings. Both actions then answer that key, so give one of them a different key.

## Key syntax

<a id="key-names"></a>

Write a key as its name, or as `modifier+key`. Modifiers are `ctrl`, `shift`, `alt`, and `super`, and can be combined. Valid keys are:

- **Letters:** `a-z`
- **Digits:** `0-9`
- **Special:** `escape`, `esc`, `enter`, `return`, `tab`, `space`, `backspace`, `delete`, `insert`, `clear`, `home`, `end`, `pageUp`, `pageDown`, `up`, `down`, `left`, `right`
- **Function:** `f1`-`f12`
- **Symbols:** `` ` ``, `-`, `=`, `[`, `]`, `\`, `;`, `'`, `,`, `.`, `/`, `!`, `@`, `#`, `$`, `%`, `^`, `&`, `*`, `(`, `)`, `_`, `+`, `|`, `~`, `{`, `}`, `:`, `<`, `>`, `?`

Examples: `ctrl+o`, `ctrl+shift+x`, `alt+ctrl+x`, `ctrl+shift+alt+x`, `super+k`, `ctrl+super+k`, `ctrl+1`, `ctrl+backspace`.

`super` bindings require a terminal that reports the modifier separately, typically through the Kitty keyboard protocol. Terminals do not all report the same keys; if a binding does not respond, the terminal usually consumed it first. See [Terminal setup](terminal-setup.md).

## Actions

<a id="defaults"></a>

Several actions share a key, such as `ctrl+s` for `app.session.toggleSort`, `app.models.save`, and `app.thinking.save`. Each applies only in its own selector, so they do not conflict.

### Terminal UI

<a id="terminal-ui-actions"></a>

Actions named `tui.*` control the editor, lists, and the fullscreen transcript. Rebind them in `keybindings.json` the same way as `app.*` actions.

#### Cursor movement

| Action | Default key | Effect |
|---|---|---|
| `tui.editor.cursorUp` | `up` | Move cursor up, or browse older history at the top |
| `tui.editor.cursorDown` | `down` | Move cursor down, or browse newer history at the bottom |
| `tui.editor.historyPrevious` | none | Select the previous prompt history entry |
| `tui.editor.historyNext` | none | Select the next prompt history entry |
| `tui.editor.cursorLeft` | `left`, `ctrl+b` | Move cursor left |
| `tui.editor.cursorRight` | `right`, `ctrl+f` | Move cursor right |
| `tui.editor.cursorWordLeft` | `alt+left`, `ctrl+left`, `alt+b` | Move cursor one word left |
| `tui.editor.cursorWordRight` | `alt+right`, `ctrl+right`, `alt+f` | Move cursor one word right |
| `tui.editor.cursorLineStart` | `home`, `ctrl+a` | Move to line start |
| `tui.editor.cursorLineEnd` | `end`, `ctrl+e` | Move to line end |
| `tui.editor.jumpForward` | `ctrl+]` | Jump forward to a character |
| `tui.editor.jumpBackward` | `ctrl+alt+]` | Jump backward to a character |
| `tui.editor.pageUp` | `pageUp`, `ctrl+pageUp` | Scroll the editor up one page |
| `tui.editor.pageDown` | `pageDown`, `ctrl+pageDown` | Scroll the editor down one page |

The dedicated history actions (`tui.editor.historyPrevious`, `tui.editor.historyNext`) browse prompt history regardless of cursor position and take precedence over application actions using the same key.

#### Text editing

| Action | Default key | Effect |
|---|---|---|
| `tui.editor.deleteCharBackward` | `backspace`, `shift+backspace` | Delete character backward |
| `tui.editor.deleteCharForward` | `delete`, `shift+delete`, `ctrl+d` | Delete character forward |
| `tui.editor.deleteWordBackward` | `ctrl+w`, `alt+backspace` | Delete word backward |
| `tui.editor.deleteWordForward` | `alt+d`, `alt+delete` | Delete word forward |
| `tui.editor.deleteToLineStart` | `ctrl+u` | Delete to line start |
| `tui.editor.deleteToLineEnd` | `ctrl+k` | Delete to line end |
| `tui.editor.yank` | `ctrl+y` | Paste the most recently deleted text |
| `tui.editor.yankPop` | `alt+y` | Cycle through deleted text after a yank |
| `tui.editor.undo` | `ctrl+-` (`ctrl+z` on Windows; `alt+z` on WSL) | Undo the last edit |

Undo groups consecutive word characters. A space starts a new group, and each newline or paste is a separate edit. Undo restores the cursor and any large-paste content with the text. Submission clears the undo stack.

Consecutive word or line deletions accumulate in the kill ring. Typing or replacing the editor text ends that accumulation. Yank-pop replaces the last yank, including multiline text, and keeps the ring's rotated order.

#### Input and selection

During initial theme detection and managed-tool setup, submitting keeps the text in the editor and shows `Startup is still in progress`. Submit again after startup completes.

| Action | Default key | Effect |
|---|---|---|
| `tui.input.newLine` | `shift+enter`, `ctrl+j` | Insert a new line |
| `tui.input.submit` | `enter` | Submit input |
| `tui.input.tab` | `tab` | Tab or autocomplete |
| `tui.input.copy` | `ctrl+c` | Copy selection |
| `tui.select.up` | `up` | Move selection up |
| `tui.select.down` | `down` | Move selection down |
| `tui.select.pageUp` | `pageUp` | Page up in a list |
| `tui.select.pageDown` | `pageDown` | Page down in a list |
| `tui.select.confirm` | `enter` | Confirm selection |
| `tui.select.cancel` | `escape`, `ctrl+c` | Cancel selection |

#### Fullscreen

<a id="fullscreen-transcript"></a>

These actions apply when `tuiMode` is `fullscreen`. They take precedence over editor actions that use the same key. While an overlay or a scrollable list such as autocomplete, `/settings`, or the model selector has focus, the scrolling and prompt-jump actions go to it instead of the transcript, so `tui.select.pageUp` and `tui.select.pageDown` move the list selection. Transcript search actions keep working.

| Action | Default key | Effect |
|---|---|---|
| `tui.altScreen.pageUp` | `pageUp` | Scroll the transcript up one page |
| `tui.altScreen.pageDown` | `pageDown` | Scroll the transcript down one page |
| `tui.altScreen.halfPageUp` | none | Scroll the transcript up half a page |
| `tui.altScreen.halfPageDown` | none | Scroll the transcript down half a page |
| `tui.altScreen.lineUp` | none | Scroll the transcript up one line |
| `tui.altScreen.lineDown` | none | Scroll the transcript down one line |
| `tui.altScreen.previousPrompt` | `ctrl+shift+up`, `ctrl+up` (`ctrl+up` only on Windows and WSL) | Jump to the previous prompt |
| `tui.altScreen.nextPrompt` | `ctrl+shift+down`, `ctrl+down` (`ctrl+down` only on Windows and WSL) | Jump to the next prompt |
| `tui.altScreen.search` | `ctrl+shift+f` (`ctrl+f` on Windows and WSL) | Search the transcript |
| `tui.altScreen.searchNext` | `enter`, `ctrl+g` | Select the next match while searching |
| `tui.altScreen.searchPrevious` | `shift+enter`, `ctrl+shift+g` | Select the previous match while searching |
| `tui.altScreen.searchClose` | `escape` | Close transcript search |
| `tui.altScreen.top` | `ctrl+home` | Scroll to the start of the transcript |
| `tui.altScreen.bottom` | `ctrl+end` | Scroll to the end of the transcript and follow new output |

### Application

| Action | Default key | Effect |
|---|---|---|
| `app.interrupt` | `escape` | Cancel or abort |
| `app.clear` | `ctrl+c` | Clear editor (first) / exit (second) |
| `app.exit` | `ctrl+d` | Exit when editor is empty |
| `app.suspend` | `ctrl+z` (none on Windows) | Suspend to background |
| `app.editor.external` | `ctrl+g` | Open external editor (`externalEditor`, `$VISUAL`, `$EDITOR`, Notepad on Windows, or `nano` elsewhere) |
| `app.clipboard.pasteImage` | `ctrl+v` (`alt+v`, `ctrl+v` on Windows and WSL) | Paste files on macOS, images, or text from clipboard |

On native Windows, `app.suspend` has no default because Windows terminals do not support Unix job control. If you assign it manually, PiG shows a status message instead of suspending. WSL uses the normal `ctrl+z` and `fg` behavior.

### Sessions

<a id="session-control"></a>
<a id="actions-with-no-default-key"></a>

`app.session.new`, `app.session.tree`, `app.session.fork`, and `app.session.resume` have no default key; reach them with their slash commands (`/new`, `/tree`, `/fork`, `/resume`) or bind them in `keybindings.json`.

| Action | Default key | Effect |
|---|---|---|
| `app.session.new` | none | Start a new session (`/new`) |
| `app.session.tree` | none | Open session tree (`/tree`) |
| `app.session.fork` | none | Fork current session (`/fork`) |
| `app.session.resume` | none | Open session resume picker (`/resume`) |
| `app.session.togglePath` | `ctrl+p` | Toggle session path display |
| `app.session.toggleSort` | `ctrl+s` | Toggle session sort mode |
| `app.session.toggleNamedFilter` | `ctrl+n` | Toggle named session filter |
| `app.session.rename` | `ctrl+r` | Rename session |
| `app.session.delete` | `ctrl+d` | Delete session |
| `app.session.deleteNoninvasive` | `ctrl+backspace` | Delete session when query is empty |

### Models and Thinking

<a id="models"></a>

| Action | Default key | Effect |
|---|---|---|
| `app.model.select` | `ctrl+l` | Open model selector |
| `app.model.cycleForward` | `ctrl+p` | Cycle to next model |
| `app.model.cycleBackward` | `shift+ctrl+p` (`alt+p` on Windows and WSL) | Cycle to previous model |
| `app.models.save` | `ctrl+s` | Save the selected default model or scoped model configuration to settings |
| `app.thinking.cycle` | `shift+tab` | Cycle thinking level |
| `app.thinking.save` | `ctrl+s` | Save the selected thinking level as default in the thinking level selector |
| `app.thinking.toggle` | `ctrl+t` | Collapse or expand thinking blocks |

### Display and Message Queue

<a id="display"></a>
<a id="editing-and-messages"></a>

| Action | Default key | Effect |
|---|---|---|
| `app.tools.expand` | `ctrl+o` | Collapse or expand tool output |
| `app.message.copy` | `ctrl+x` | Copy the selected message in `/tree`; in fullscreen mode, copy the active selection when `fullscreenCopyOnSelect` is `false`; otherwise copy the last assistant message. On OAuth sign-in screens, copy the sign-in URL |
| `app.message.followUp` | `alt+enter` (`ctrl+q` on Windows and WSL) | Queue follow-up message |
| `app.message.dequeue` | `alt+up` (`alt+q` on Windows and WSL) | Restore queued messages to editor |

### Tree Navigation

<a id="session-tree"></a>

| Action | Default key | Effect |
|---|---|---|
| `app.tree.foldOrUp` | `alt+left`, `ctrl+left` (`ctrl+left`, `alt+left` off macOS) | Fold current branch segment, or jump to the previous segment start |
| `app.tree.unfoldOrDown` | `alt+right`, `ctrl+right` (`ctrl+right`, `alt+right` off macOS) | Unfold current branch segment, or jump to the next segment start or branch end |
| `app.tree.editLabel` | `shift+l` | Edit the label on the selected tree node |
| `app.tree.toggleLabelTimestamp` | `shift+t` | Toggle label timestamps in the tree |
| `app.tree.filter.default` | `ctrl+d` | Set tree filter to default view |
| `app.tree.filter.noTools` | `ctrl+t` | Toggle tree filter: hide tool results |
| `app.tree.filter.userOnly` | `ctrl+u` | Toggle tree filter: user messages only |
| `app.tree.filter.labeledOnly` | `ctrl+l` | Toggle tree filter: labeled entries only |
| `app.tree.filter.all` | `ctrl+a` | Toggle tree filter: show all entries |
| `app.tree.filter.cycleForward` | `ctrl+o` | Cycle tree filter forward |
| `app.tree.filter.cycleBackward` | `shift+ctrl+o` | Cycle tree filter backward |

### Scoped Models Selector

Used inside the scoped models selector (opened via `/scoped-models`).

| Action | Default key | Effect |
|---|---|---|
| `app.models.enableAll` | `ctrl+a` | Enable all models (or all matching the current search) |
| `app.models.clearAll` | `ctrl+x` | Clear all models (or all matching the current search) |
| `app.models.toggleProvider` | `ctrl+p` | Toggle all models for the current provider |
| `app.models.reorderUp` | `alt+up` | Move the selected model up in the cycle order |
| `app.models.reorderDown` | `alt+down` | Move the selected model down in the cycle order |

## Platform differences

Some actions use a different key on each platform, because the terminal or operating system reserves the macOS key. WSL uses the Windows keys, except that `ctrl+z` still suspends and `alt+z` undoes. PiG detects WSL from `WSL_DISTRO_NAME`, `WSL_INTEROP`, or `WSLENV`.

| Action | macOS | Linux | WSL | Windows |
|---|---|---|---|---|
| `app.clipboard.pasteImage` | `ctrl+v` | `ctrl+v` | `alt+v, ctrl+v` | `alt+v, ctrl+v` |
| `app.suspend` | `ctrl+z` | `ctrl+z` | `ctrl+z` | none |
| `app.message.dequeue` | `alt+up` | `alt+up` | `alt+q` | `alt+q` |
| `app.message.followUp` | `alt+enter` | `alt+enter` | `ctrl+q` | `ctrl+q` |
| `app.model.cycleBackward` | `shift+ctrl+p` | `shift+ctrl+p` | `alt+p` | `alt+p` |
| `app.tree.foldOrUp` | `alt+left, ctrl+left` | `ctrl+left, alt+left` | `ctrl+left, alt+left` | `ctrl+left, alt+left` |
| `app.tree.unfoldOrDown` | `alt+right, ctrl+right` | `ctrl+right, alt+right` | `ctrl+right, alt+right` | `ctrl+right, alt+right` |
| `tui.editor.undo` | `ctrl+-` | `ctrl+-` | `alt+z` | `ctrl+z` |
| `tui.altScreen.previousPrompt` | `ctrl+shift+up, ctrl+up` | `ctrl+shift+up, ctrl+up` | `ctrl+up` | `ctrl+up` |
| `tui.altScreen.nextPrompt` | `ctrl+shift+down, ctrl+down` | `ctrl+shift+down, ctrl+down` | `ctrl+down` | `ctrl+down` |
| `tui.altScreen.search` | `ctrl+shift+f` | `ctrl+shift+f` | `ctrl+f` | `ctrl+f` |

## Related

- [Commands](commands.md) lists the slash commands.
- [Config](config.md) lists the files PiG reads.
- [Terminal setup](terminal-setup.md) covers keys the terminal intercepts.
