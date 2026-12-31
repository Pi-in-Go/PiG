# Sessions

A session is one conversation with its full history. PiG saves its log from the first user message. The active branch supplies conversation history for the next model request. Use `--no-session` to keep the Session log in memory.

Every Session has an ID, including print (`-p`), JSON, RPC, and `--no-session` runs. A new Session gets a UUIDv7 unless you supply `--session-id`. Extensions can read the ID before the first model response. `--no-session` disables Session file persistence; it does not remove the ID or prevent an extension from keeping its own session-keyed data.

## Continue or switch sessions

PiG saves sessions automatically unless you start it with `--no-session`.

```bash
pig --continue
pig --resume
```

`--continue` opens the most recent session for the current directory. `--resume` (or `-r`) opens the session picker. In interactive mode, `/resume` opens the same picker and `/new` starts a new session.

Each session records the working directory it was created in and never changes it. PiG runs a session in its working directory, so tools, `@path` references, project configuration, and context files resolve from there.

| Entry point | Working directory |
|---|---|
| `--continue` | The current directory |
| `--resume`, `/resume`, `--session`, `/import` | The session's working directory, which can differ from the current directory |
| `--fork`, or a `--session` ID from another directory that you choose to fork | The current directory, in a new session |

If a session's working directory no longer exists, for example after the project folder was renamed, interactive mode asks how to open it:

- **Continue** runs the session in the current directory. PiG does not store that choice, so it asks again the next time you open the session.
- **Fork** copies the session into the current directory as a new session with a new ID, like `--fork`. The original stays unchanged. The copy is stored like other new sessions for the current directory.
- **Cancel** leaves the current session open, or exits at startup.

Other modes exit with an error.

Use `/name` or `--name` to assign a recognizable session name. Run `/session` to inspect the current session file, ID, message count, token usage, and cost.

### Working with sessions

| Command | What it does |
|---|---|
| `/new` | Start a session with no history |
| `/resume` | Open the session picker |
| `/tree` | Show the session as a tree and move to any point |
| `/fork` | Select a user message and continue from before it in a new session |
| `/clone` | Duplicate the active branch at the current position and switch to the copy |
| `/name` | Give the session a name |
| `/export` | Write the session to a file |
| `/share` | Upload the session to PiG's unlisted, expiring share service |

### Naming and finding

An unnamed session is identified by its time and first message, which is hard to recognize later. `/name` gives it a name, and `ctrl+n` in the session list filters to named sessions.

Run `pig -r` or `/resume` to open the session picker. Search matches the session ID, name, user and assistant message text, and working directory. Separate words must all match. Unquoted words use fuzzy matching; double quotes match a phrase with whitespace normalized. Use `re:<pattern>` for a case-insensitive regular expression.

The `/resume` picker includes the current Session when its file is saved and matches the selected scope and filters. Its name or first-message preview uses the accent color. Selecting it reloads the same Session and reports `Resumed session`. You cannot delete the active Session from the picker.

Press `ctrl+s` to cycle Threaded, Recent, and Fuzzy order. A nonempty search uses match quality in Threaded and Fuzzy modes, with newer activity breaking score ties. Recent mode keeps the incoming session order. The picker starts on the first row. Editing the search retains the selected row index and clamps it when results shrink. Press `Enter` to resume the highlighted session.

After successful deletion, the row disappears before the Session list refresh starts. Other rows remain selectable during the refresh; the deleted row does not. Deletion first runs the `trash` command when it is on `PATH`. If `trash` succeeds or the file is already gone, PiG reports `Session moved to trash`. Otherwise PiG attempts permanent deletion and reports `Session deleted` on success or an error on failure. On Windows only `trash.com` or `trash.exe` counts, as in Pi. See [Keybindings](keybindings.md#sessions) for all picker shortcuts.

## Choose how to branch

PiG stores entries as a tree, so returning to an earlier point does not erase the branch you leave.

| Action | Result | Use it when |
|---|---|---|
| `/tree` | Moves within the current session file | Related alternatives should stay together |
| `/fork` | Creates a new session from an earlier user message | The alternative should become separate work |
| `/clone` | Copies the active branch into a new session | You want a separate copy of the current state |

In `/tree`, selecting a user message puts its text back in the editor so you can edit and submit it as a new branch. Selecting an assistant response or another entry continues after that entry with an empty editor.

When you leave a branch, PiG can summarize it and attach that summary to the branch you enter, preserving relevant work without including every message from the abandoned path. For the persisted tree and entry types, see [Session format](session-format.md).

### The session tree

`/tree` shows the session as its entries. Move to an entry and continue from there. Earlier work stays; the new turns branch from the point you chose.

Use this after a wrong turn. Rather than telling the model to forget, move above the mistake and continue, so the failed attempt never reaches the model again.

Search and filter changes keep the selected entry when it remains visible. Otherwise, selection moves to its nearest visible ancestor, or the last visible entry if no ancestor matches. An empty result retains the selection for the next filter change. Search and filter changes clear folded branches. Press the active non-default filter key again to return to the default view.

Filter the tree when it grows: `ctrl+u` shows your messages only, `ctrl+t` hides tool results, and `ctrl+l` shows labeled entries. See [Keybindings](keybindings.md#tree-navigation).

## Manage conversation context

The model receives the active branch, not every branch in the session file. PiG combines that history with the system prompt, discovered context files, available tools, and loaded skill descriptions. [How PiG works](how-pig-works.md) describes how those inputs are assembled.

The footer shows current context usage. When the active context approaches the model's limit, PiG compacts older history automatically by default. Compaction adds a summary and keeps recent messages without deleting the original session entries.

Run `/compact` to compact manually, optionally followed by instructions for what the summary should preserve. Configure automatic compaction and retained history through [Settings](settings.md#compaction).

Compaction can fail if the provider is unavailable or cannot accept the summarization request. Correct the provider problem and run `/compact` again. Disabling automatic compaction does not disable `/compact`. See [Compaction](compaction.md) for thresholds, retained boundaries, branch-summary behavior, and extension hooks.

### What a session keeps

The file keeps every entry: your messages, the model's replies, every tool call and its result, and each compaction. It is the complete record.

The model sees less than the file holds. Compaction replaces older entries with a summary for the model, and does not change the file. See [Compaction](compaction.md).

## Control session storage

By default, PiG stores sessions under `~/.pig/agent/sessions/`, grouped by working directory. Use `--session-dir`, `PIG_CODING_AGENT_SESSION_DIR` (or `PI_CODING_AGENT_SESSION_DIR`), or the `sessionDir` setting to choose another location. The CLI option has highest precedence.

Without one of these, a session opened by path or with another working directory still saves new sessions (`/new`, `/fork`, `/clone`) in the default folder of its working directory, not in the folder the opened file is in.

Use `--no-session` for an ephemeral run. An ephemeral session cannot be resumed after PiG exits.

### Where sessions are stored

Sessions live under `~/.pig/agent/sessions/`, in a directory per project. The directory name is the project path with separators replaced, wrapped in `--`, so sessions for different projects never mix.

Each session is one JSON Lines file: one entry per line, appended as the session runs. A crash costs at most the last line, because nothing is rewritten.

Set `sessionDir` in [settings](settings.md#sessions-and-context) to store sessions elsewhere.

## Export or share a session

Review exported or shared sessions first. They can contain prompts, model responses, tool arguments, command output, file contents, and extension messages.

### Importing and exporting

`/import <path>` asks before replacing the active Session. Relative paths start at the process working directory. Importing an external file never overwrites a stored Session: PiG uses the first free `name-N` suffix. A file already in the Session directory opens in place. If its working directory is missing, PiG offers **Continue**, **Fork**, or **Cancel**.

HTML export requires a Session file that has been written. `/export` uses the first path argument, with optional quotes, exactly as supplied. It does not append `.html` or create parent directories. Use a `.jsonl` path to export the current branch as JSON Lines.

After `/fork`, `/clone`, `/new`, or `/resume`, the transcript and footer reflect the current Session. Resuming an unnamed Session clears the previous name.

### Sharing a session

Run `/share` to upload the active branch, including an in-memory Session, to `https://pi-in-go.dev` (D64). PiG shows a privacy notice before it uploads. The artifact includes prompts, model responses, tool calls, tool output, the effective system prompt, and active tool schemas.

A share is unlisted, not private. Anyone with its URL can read and download it. The service accepts artifacts up to 8 MiB and deletes them after 30 days. Press `Escape` while the upload indicator is open to cancel the request. PiG never uploads a Session automatically. Use `/export` instead when the Session must stay local.

Pi's `sessionShareDestination` setting (`auto`, `gist`, or `radius`) has no effect in PiG. PiG never uploads a share to Radius or a GitHub gist (D64).

## Report a bug

Run `/bug [description]` in interactive mode to prepare a bug report archive (`pig-bug-report-<id>.zip`) in the current directory (D62). You can include the session transcript, omit it, or ask the current model to summarize what went wrong. Review any transcript or generated summary before sharing, because it can contain sensitive conversation data.

The archive includes your PiG version, operating system, model and provider configuration (with credentials redacted), loaded extensions, settings, recorded provider error diagnostics, and any pending crash log (which is cleared once attached). PiG records the report in the session as a `pi.bug-report` entry.

PiG is export-only for bug reports and never uploads them to `radius.pi.dev` (D62). After writing the zip, PiG prints a prefilled PiG GitHub issue link so you can inspect the archive and attach it yourself.

## Related

- [Compaction](compaction.md) covers what the model sees as a session grows.
- [Session format](session-format.md) documents the JSONL file and entry schema.
- [Keybindings](keybindings.md) lists the tree and session-list keys.
- [Commands](commands.md) lists every session command.
