# Settings

> **Differs from Pi, or easy to get wrong**
> - Settings live in `~/.pig/agent/settings.json` and `<project>/.pig/settings.json`, never `~/.pi` or `.pi/` (D2).
> - The project file loads only in a trusted project. With `-p` there is no prompt and PiG ignores it: pass `--approve` ([project trust](trust.md)).
> - `pig status` shows the project trust decision and marks resources that an untrusted project's run ignores.

PiG reads settings from `~/.pig/agent/settings.json`. The file is optional. Every key is optional, and a key you leave out keeps its default.

Set `PIG_HOME` to move the whole configuration root. Set `PIG_CODING_AGENT_DIR` to move only the agent directory.

```json
{
  "defaultProvider": "anthropic",
  "defaultModel": "claude-sonnet-4",
  "theme": "dark",
  "compaction": { "enabled": true }
}
```

Use `/settings` to change a setting from inside a session. PiG writes the file for you and applies the change without a restart. When the file cannot be written, PiG prints `Failed to save settings: <error>`, so you know the change will not survive a restart; Pi 1.12.0 reports the failed write only in the settings warnings of a later start (D633).

## Where PiG reads settings

PiG merges two files. A key set in the project file overrides the same key in the global file, while resource arrays are combined. Global-only settings (`defaultProjectTrust`, `cacheWarming`, `httpProxy`, `selfUpdateCommand`, `extensionsAutoUpgrade`, `extensionsTypescriptRuntime`, `deviceId`) are ignored in a project file.

| Scope | Path |
|---|---|
| global | `~/.pig/agent/settings.json` |
| project | `<project>/.pig/settings.json` |

PiG reads the project file only after you trust the project. An untrusted project contributes nothing, so cloning a repository cannot change your shell, your model, or your packages before you agree to it. See [project trust](trust.md).

An empty default column means PiG has no value for the key until you set one, or the value depends on what it detects.

## Model and thinking

<a id="models-and-providers"></a>
<a id="model-cycling"></a>

| Key | Type | Default | Meaning |
|---|---|---|---|
| `defaultProvider` | string |  | Provider for the saved default model. Set it with `defaultModel`. |
| `defaultModel` | string |  | Model ID within `defaultProvider`, without a provider prefix. A qualified ID such as `github-copilot/gpt-6-sol` is not supported here. |
| `defaultThinkingLevel` | string | `medium` | Thinking level for new sessions: `off`, `minimal`, `low`, `medium`, `high`, `xhigh` or `max`, subject to model support. |
| `modelThinkingLevels` | object |  | Per-model startup thinking level, keyed by exact `provider/modelId`. Overrides `defaultThinkingLevel`. |
| `thinkingBudgets` | object | Built-in budgets | Token budgets for `minimal`, `low`, `medium`, and `high` thinking levels. |
| `enabledModels` | `string[]` | All available models | Model patterns offered for startup selection and model cycling. Uses the same format as `--models`. |
| `hideThinkingBlock` | boolean | `false` | Hide thinking blocks in the transcript. |
| `notices.cacheMisses` | boolean | `false` | Show a notice when a response re-bills a significant part of the prompt cache, such as after a model switch or an idle gap. |
| `notices.cacheWarming` | boolean | `false` | Show the cost of cache warming requests. |
| `notices.compactionCosts` | boolean | `false` | Show the cost of compactions and branch summaries. |
| `notices.reasoningDrops` | boolean | `false` | Show a notice when a provider drops reasoning items from a request, such as OpenAI reasoning items after a prefix mismatch or Anthropic thinking blocks during recovery. |
| `cacheWarming` | `"off" \| "streaming" \| "idle"` | `"idle"` | Keeps eligible provider prompt caches warm with periodic requests. Global setting only: PiG ignores it in a project file. See [cache warming](#cache-warming). |

Legacy `showCacheMissNotices` is migrated to all four `notices.*` toggles. See [Models](models.md) for model selection and thinking controls.

### Cache warming

Cache warming is on by default, as in Pi. Each refresh is a real provider request that you pay for. PiG replays the last request with a one-token output limit shortly before the prompt cache expires, so the next request reads the cache instead of writing it again at full price.

- `off`: PiG never sends refreshes.
- `streaming`: only while the agent is running.
- `idle`: while the agent runs, and between runs for up to 30 minutes after the last request. This is the default.

A refresh is sent only when the model declares a prompt cache lifetime and PiG expects it to save at least $0.05 in avoided cache-miss cost. Warming stops when the conversation or model changes, after one hour (30 minutes when idle), and when the session ends. Refresh usage counts toward the session's token and cost totals, but it never enters the model's context. `/session` shows the mode, the next decision, and its estimated cost; extensions can override it with `cache_warming_decision`.

To turn cache warming off, choose `off` for **Cache warming** in `/settings`, or set it in `~/.pig/agent/settings.json`:

```json
{
  "cacheWarming": "off"
}
```

## Interaction

| Key | Type | Default | Meaning |
|---|---|---|---|
| `steeringMode` | `"all" \| "one-at-a-time"` | `"one-at-a-time"` | How queued steering messages are dispatched. |
| `followUpMode` | `"all" \| "one-at-a-time"` | `"one-at-a-time"` | How queued follow-up messages are dispatched. |
| `externalEditor` | string | `$VISUAL`, `$EDITOR`, platform default | Editor command opened by `app.editor.external`. |
| `doubleEscapeAction` | `"tree" \| "fork" \| "none"` | `"tree"` | Action bound to pressing Escape twice with an empty editor. |
| `treeFilterMode` | `"default" \| "no-tools" \| "user-only" \| "labeled-only" \| "all"` | `"default"` | Initial filter `/tree` opens with. |
| `defaultProjectTrust` | `"ask" \| "always" \| "never"` | `"ask"` | Trust decision applied to a project that has none. **Global setting only.** |
| `maskSecretInput` | boolean | `true` | PiG-only login-input privacy (D80). Show dots, a character count, and the last four characters; fewer than five characters show no suffix. `false` restores Pi's plain-text typing and submitted history. Change **Mask secret input** in `/settings`. Pi harmlessly ignores this key in shared settings. |

## Tools

| Key | Type | Default | Meaning |
|---|---|---|---|
| `defaultTools` | `string[]` | `read`, `bash`, `edit`, `write` | Tools active at startup. Plain names replace the defaults; `+name` adds a tool and `-name` removes one. An empty array turns off every built-in tool while keeping extension and SDK tools. |
| `codemode.mode` | `"on" \| "only"` | `"on"` | How the `codemode` tool presents tools while active. `on` appends script-calling notes to declared tools and lists only undeclared tools in the `codemode` section; `only` hides active built-in and extension tools from direct calls and lists their declarations under `codemode`. |
| `codemode.inlineBudget` | number | `0` | Estimated tokens (characters / 4) the `codemode` prompt section may spend on tool declarations. Tools that do not fit are named (or only their namespace is listed), and scripts look up their APIs with `api()`. |

The built-in tools are `read`, `bash`, `powershell`, `edit`, `write`, `grep`, `find`, and `ls`. `defaultTools` can also name `codemode` and `tool_search` (registered inactive by built-in extensions) and other inactive extension tools.

A list of only `+name` and `-name` entries changes the inherited selection instead of replacing it, so a project can adjust the tools a user chose. For example, this enables `codemode` next to the default tools:

```json
{
  "defaultTools": ["+codemode"]
}
```

`["-bash", "+powershell", "+grep"]` replaces `bash` with `powershell` and enables `grep`. In one list, plain names form the base selection, and `+name` and `-name` then apply in order.

`/reload` enables tools newly added to `defaultTools`. It does not turn off tools removed from it or turn on unchanged tools you turned off. `--tools` with plain names, `--no-tools`, and `--no-builtin-tools` override `defaultTools`, also on reload. `--tools` with only `+name` and `-name` entries (such as `pig --tools +codemode`) adjusts the resolved `defaultTools` selection and stays active across `/reload`. See [Tools](commands.md#tools).

## Sessions and context

<a id="session-behavior"></a>

| Key | Type | Default | Meaning |
|---|---|---|---|
| `sessionDir` | string | Agent session directory | Directory that holds session files. Relative paths resolve from the working directory. `PIG_CODING_AGENT_SESSION_DIR` (or `PI_CODING_AGENT_SESSION_DIR`) and `--session-dir` override this setting. |
| `sessionShareDestination` | `"auto" \| "gist" \| "radius"` | `"auto"` | Pi's `/share` destination. PiG accepts and keeps the value so a settings file shared with Pi stays valid, but PiG's `/share` always uploads to `https://pi-in-go.dev`, and `/settings` has no item for it (D64). |

### Compaction

<a id="per-model-compaction-overrides"></a>

| Key | Type | Default | Meaning |
|---|---|---|---|
| `compaction.enabled` | boolean | `true` | Enable automatic compaction. |
| `compaction.reserveTokens` | number | `16384` | Free context tokens below which automatic compaction starts. |
| `compaction.keepRecentTokens` | number | `20000` | Recent tokens retained without summarization. |
| `compaction.modelOverrides` | object |  | Per-model `reserveTokens` and `keepRecentTokens` keyed by exact `provider/modelId`. |

Compaction token values must be non-negative safe integers. Each value resolves independently from the matching model override, then the ordinary compaction setting, then the built-in default. Project and user objects merge before model lookup. See [Compaction](compaction.md).

### Branch summaries

| Key | Type | Default | Meaning |
|---|---|---|---|
| `branchSummary.reserveTokens` | number | `16384` | Tokens reserved when summarizing branch history. |
| `branchSummary.skipPrompt` | boolean | `false` | Skip the branch-summary prompt and write no summary. |

## Terminal and display

<a id="interface"></a>

| Key | Type | Default | Meaning |
|---|---|---|---|
| `theme` | string | `"system"` | Built-in or custom theme name. `system` derives colors from the terminal theme. |
| `quietStartup` | `boolean \| "header"` | `false` | `true` hides the startup header and loaded-resource listing. `"header"` keeps the header (version and key hints) while hiding the model scope line and loaded-resource listing. |
| `tuiMode` | `"regular" \| "fullscreen"` | `"fullscreen"` | Interactive terminal UI mode. |
| `fullscreenExitOutput` | `"transcript" \| "resume-hint"` | `"transcript"` | `transcript` prints the final transcript when fullscreen exits; `resume-hint` restores the previous screen and prints only the resume hint. |
| `fullscreenScrollbar` | `"auto" \| "always" \| "hidden"` | `"auto"` | Scrollbar in fullscreen mode. No effect in regular mode. |
| `fullscreenCopyOnSelect` | boolean | `true` | Copy selected fullscreen text automatically. When disabled, `ctrl+x` copies the active selection. No effect in regular mode. |
| `fullscreenWheelScrollLines` | `"auto" \| number` | `"auto"` | Lines per mouse-wheel event in fullscreen mode, from 1 to 100. `"auto"` moves one line per event in local macOS terminals, which already accelerate wheel and trackpad input; elsewhere, and over SSH, it speeds up fast wheel spins to at most 6 lines per event. Alt+wheel moves five times as far. A fractional value is rounded down, and any other value falls back to `"auto"`. No effect in regular mode. |
| `editorPaddingX` | number | `0` | Horizontal padding inside the editor, from 0 to 3 cells. |
| `outputPad` | `0 \| 1` | `1` | Horizontal transcript padding for messages, tool output, `!` command output, and summary blocks. |
| `autocompleteMaxVisible` | number | `5` | Visible rows in the autocomplete list, from 3 to 20. |
| `showHardwareCursor` | boolean | `false` | Use the terminal's own cursor instead of PiG's drawn cursor. When unset, `PI_HARDWARE_CURSOR=1` enables it. |
| `markdown.codeBlockIndent` | string | `"  "` | Prefix used to indent rendered code blocks. |
| `markdown.mermaid` | `"off" \| "final" \| "streaming"` | `"streaming"` | Mermaid diagram rendering mode. |
| `markdown.showLinkUrls` | boolean | `false` | Print link targets after link text, even when the terminal makes links clickable. |
| `startupSplash` | boolean | `true` | PiG-only (D87). Play a one-time fullscreen 3D pig sprite splash on first interactive startup when `quietStartup` is `false` and `radiusIntroShown` is `false`. Press any key to skip; replay on demand in fullscreen mode with the splash command. |
| `radiusIntroShown` | boolean | `false` | Preserved for settings compatibility with Pi (`settings.json` round-trip) and reused by PiG to record whether the one-time fullscreen startup splash has played (D2, D87). |

### Images and terminal

| Key | Type | Default | Meaning |
|---|---|---|---|
| `terminal.showImages` | boolean | `true` | Render inline images when the terminal accepts them. |
| `terminal.imageWidthCells` | number | `60` | Preferred width of a rendered inline image, in terminal cells. |
| `terminal.clearOnShrink` | boolean | `false` | Clear empty rows when rendered content shrinks. When unset, `PI_CLEAR_ON_SHRINK=1` enables it. |
| `terminal.showTerminalProgress` | boolean | `false` | Show OSC 9;4 progress in the terminal tab. |
| `images.autoResize` | boolean | `true` | Resize images to at most 2000 by 2000 pixels before sending them to a model. |
| `images.blockImages` | boolean | `false` | Prevent images from being sent to models and hide them in the transcript. |

### Terminal capability overrides

| Key | Type | Default | Meaning |
|---|---|---|---|
| `terminal.hyperlinks` | `boolean \| "auto"` | `"auto"` | Override OSC 8 hyperlink detection. |
| `terminal.images` | `"kitty" \| "iterm2" \| "auto" \| false` | `"auto"` | Override inline-image protocol detection. `false` turns images off. |
| `terminal.trueColor` | `boolean \| "auto"` | `"auto"` | Override true-color detection. |

A setting wins over the matching `PI_HYPERLINKS`, `PI_IMAGE_PROTOCOL`, or `PI_TRUE_COLOR` variable, and the variable wins over detection. `"auto"` and any other value leave detection in charge. Without true color, PiG draws the theme in the 256-color palette, as Pi does. See [Themes](themes.md) and [Terminal setup](terminal-setup.md).

## Network and retries

| Key | Type | Default | Meaning |
|---|---|---|---|
| `transport` | `"auto" \| "sse" \| "websocket" \| "websocket-cached"` | `"auto"` | Transport for providers that support more than one. |
| `httpProxy` | string |  | Global HTTP/HTTPS proxy URL. Sets only absent `HTTP_PROXY` and `HTTPS_PROXY` environment variables. Provider requests use CONNECT tunnels; `NO_PROXY` controls bypasses. **Global setting only.** |
| `httpIdleTimeoutMs` | `number \| "disabled"` | `300000` | HTTP header and body idle timeout in milliseconds. `0` or `"disabled"` turns it off. |
| `websocketConnectTimeoutMs` | `number \| "disabled"` | Provider default (`15000`) | WebSocket opening-handshake timeout in milliseconds. `0` or `"disabled"` turns it off. Explicit request options override the setting. |
| `retry.enabled` | boolean | `true` | Enable automatic agent-level retry for transient failures. |
| `retry.maxRetries` | number | `3` | Maximum agent-level retry attempts. An explicit `0` is kept. |
| `retry.baseDelayMs` | number | `2000` | Initial exponential-backoff delay in milliseconds. |
| `retry.maxAgentDelayMs` | number | `60000` | Cap on each agent-level retry delay in milliseconds. |
| `retry.provider.timeoutMs` | number | `httpIdleTimeoutMs` | Provider request timeout in milliseconds. |
| `retry.provider.maxRetries` | number | `0` | Provider-level retry attempts. |
| `retry.provider.maxRetryDelayMs` | number | `60000` | Maximum server-requested retry delay in milliseconds. `0` disables the limit. |

Keep `retry.provider.maxRetries` at `0` unless provider-level retries are required. Provider retries can delay PiG from handling quota and usage-limit errors itself.

## Shell

<a id="shell-and-tools"></a>

| Key | Type | Default | Meaning |
|---|---|---|---|
| `shellPath` | string | Platform default | Shell executable used by the bash tool. Supports a leading `~`. |
| `shellCommandPrefix` | string |  | Prefix prepended to every shell command. |
| `npmCommand` | `string[]` | `["npm"]` | Command and arguments used to run npm for package lookup and installation. |
| `selfUpdateCommand` | `string[]` |  | Command and arguments `pig update` runs to update PiG itself, with `{packageName}`, `{version}`, and `{installSpec}` placeholders. `PIG_SELF_UPDATE_COMMAND` (or `PI_SELF_UPDATE_COMMAND`) takes precedence. **Global setting only.** |

## Resources

Resource paths in user settings resolve from the agent directory. Paths in project settings resolve from `<project>/.pig`. Absolute paths and `~` are supported.

| Key | Type | Default | Meaning |
|---|---|---|---|
| `packages` | `object[]` | `[]` | npm, git, or local packages to load. See [packages](packages.md). |
| `extensions` | `string[]` | `[]` | Extension files or directories to load. See [extensions](extensions.md). |
| `skills` | `string[]` | `[]` | Skill files or directories to load. See [skills](skills.md). |
| `prompts` | `string[]` | `[]` | Prompt-template files or directories to load. |
| `themes` | `string[]` | `[]` | Theme files or directories to load. |
| `enableSkillCommands` | boolean | `true` | Register skills as `/skill:name` slash commands. |
| `extensionsAutoUpgrade` | boolean | `false` | PiG-only (D109). Run `pig extension upgrade` rules at startup and after `pig update` for Go extensions written for an older SDK, with a backup and one line per extension. **Global setting only.** Pi's `extensions` setting is an array and unrelated. |
| `extensionsTypescriptRuntime` | string | `"node"` | PiG-only (D19). Runtime that runs TypeScript and JavaScript extensions: `node` or the name of a runtime an extension or Piglet installed. When it cannot run, extensions fall back to Node; `pig extensions runtime status` shows why. `PIG_TS_RUNTIME` overrides it. **Global setting only.** |

Resource arrays support glob exclusions with `!pattern`, exact inclusion with `+path`, and exact exclusion with `-path`. PiG loads resources listed in both user-level and project settings.

The built-in extensions are `builtin:mcp`, `builtin:llama.cpp`, `builtin:codemode`, `builtin:tool-search`, and `builtin:pig-login` in `extensions`. They load by default; `-builtin:mcp` disables one. A `+builtin:<name>` or `-builtin:<name>` entry in project settings overrides the user setting. `pig config` lists them under Built-in. `--no-extensions` disables them too, and `-e builtin:<name>` loads one explicitly.

## Updates and warnings

| Key | Type | Default | Meaning |
|---|---|---|---|
| `collapseChangelog` | boolean | `false` | Show a condensed changelog after an update. Also condenses extension package changelogs to one line per package. |
| `lastChangelogVersion` | string |  | Last changelog version shown. PiG writes this. |
| `extensionChangelogVersions` | object |  | Last seen changelog version per extension package, keyed by package source and scope. PiG writes this. |
| `warnings.anthropicExtraUsage` | boolean | `true` | Warn when Anthropic subscription authentication may use paid extra usage. |
| `enableAnalytics` | boolean | `false` | Opt in to analytics data sharing. PiG stores the choice; nothing sends data. |
| `trackingId` | string |  | Analytics tracking identifier. PiG writes this on the first opt-in and keeps it when you toggle `enableAnalytics`. Bug reports omit it. |
| `deviceId` | string |  | Stable random ID of this installation. PiG writes it to the global settings file the first time a sign-in needs it and ignores a `deviceId` in a project file. Bug reports omit it. |

## Related

- [Config](config.md) lists every file PiG reads.
- [Environment variables](environment-variables.md) lists runtime overrides.
- [Keybindings](keybindings.md) covers `keybindings.json`.
- [Models](models.md) covers model selection.
