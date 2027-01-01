# PiG extensions

> **Differs from Pi, or easy to get wrong**
> - Extensions load from `~/.pig/agent/extensions` and a trusted `.pig/extensions`, never from `~/.pi` (D2).
> - In these folders, only top-level `.ts` or `.js` files, or a folder with an `index.ts` or `index.js`, load. There PiG ignores a `.mjs` file without an error. `pig -e ./file.mjs` loads a `.mjs` file.
> - An untrusted project loads nothing. With `-p` there is no prompt: pass `--approve` ([project trust](trust.md)).
> - Pi extensions are TypeScript. In PiG, prefer Go, then Rust, then Python. Lisp is also supported.

PiG extensions are external programs that add tools, commands, events, providers, renderers, and UI behavior. PiG hosts them through the current subprocess wire. A Piglet Binary can fuse a compatible Go factory, but fused behavior must match subprocess behavior.

PiG does not use PigScript, embedded JavaScript, WASM, dynamic Go plugins, or an authored extension manifest.

To show one GUI in the terminal and in a web page, mount a view: [Extension views](ui-views.md) (D614).

## Table of Contents

- [Quick Start](#quick-start)
  - [Scaffold](#scaffold)
  - [Validation](#validation)
- [Extension Locations](#extension-locations)
  - [Discovery](#discovery)
  - [Identity and capabilities](#identity-and-capabilities)
  - [Product boundary](#product-boundary)
- [Available Imports](#available-imports)
  - [Tool parameter schemas and TypeBox](#tool-parameter-schemas-and-typebox)
- [Writing an Extension](#writing-an-extension)
  - [Source forms](#source-forms)
  - [TypeScript async is a contract, not a goroutine instruction](#typescript-async-is-a-contract-not-a-goroutine-instruction)
  - [Extension Styles](#extension-styles)
  - [Reload](#reload)
  - [Upgrade a Go extension written for an older SDK](#upgrade-a-go-extension-written-for-an-older-sdk)
- [Events](#events)
- [ExtensionContext](#extensioncontext)
  - [Session context](#session-context)
- [ExtensionCommandContext](#extensioncommandcontext)
- [ExtensionAPI Methods](#extensionapi-methods)
  - [Authentication inspection](#authentication-inspection)
- [State Management](#state-management)
- [Custom Tools](#custom-tools)
  - [Tool Exposure](#tool-exposure)
  - [Calling Other Tools](#calling-other-tools)
  - [Dynamic Tool Loading](#dynamic-tool-loading)
- [MCP Servers](#mcp-servers)
- [Custom UI](#custom-ui)
  - [Native login identity](#native-login-identity)
- [Error Handling](#error-handling)
  - [Liveness](#liveness)
- [Mode Behavior](#mode-behavior)
- [Examples Reference](#examples-reference)

## Quick Start

Scaffold, validate, and test a Go extension:

```bash
pig extension init ./my-extension --lang go
pig install ./my-extension --validate-only --json
pig -e ./my-extension
```

A minimal Go factory registers an event handler, a tool, and a command:

```go
package myextension

import sdk "github.com/Pi-in-Go/PiG/extensions/sdk"

func Extension() *sdk.Extension {
	ext := sdk.New("my-extension")

	ext.OnSessionStart(func(ctx sdk.Context, _ map[string]any) (any, error) {
		ctx.Notify("Extension loaded!", "info")
		return nil, nil
	})

	ext.Tool("greet", "Greet someone by name", sdk.Schema{
		"type":       "object",
		"properties": map[string]any{"name": map[string]any{"type": "string"}},
		"required":   []string{"name"},
	}, func(ctx sdk.Context, args map[string]any) (any, error) {
		name, _ := args["name"].(string)
		return "Hello, " + name + "!", nil
	})

	ext.Command("hello", "Say hello", func(ctx sdk.Context, args string) error {
		if args == "" {
			args = "world"
		}
		ctx.Notify("Hello "+args+"!", "info")
		return nil
	})

	return ext
}
```

For quick TypeScript tests, drop a `.ts` file in `~/.pig/agent/extensions/` or run `pig -e ./my-extension.ts`. See [Extension API](extension-api.md) for Python and Rust quickstarts.

### Scaffold

Create a factory:

```bash
pig extension init ./my-extension --lang go
```

Create a Go login factory with a neutral example definition:

```bash
pig extension init ./my-pig --lang go --login
```

The login scaffold contains a valid neutral grid, palette, and `SetLogin` session-start handler. Replace its art and identity text for your extension.

Create a standalone:

```bash
pig extension init ./my-extension --lang go --isolated
```

Supported scaffold languages are Go, Python, Rust, and Lisp. The scaffold writes no YAML file. PiG stages the matching SDK under the active config root.

For Lisp, `pig extension init ./my-extension --lang lisp` writes `my-extension.asd` and `my-extension.lisp`. The `.lisp` file calls `pig:define-extension` with `:tool`, `:command`, and `:on` forms, and it needs SBCL 2.6.9. Validate it as in the next section.

### Validation

Validate one source:

```bash
pig install ./my-extension --validate-only --json
```

Validate a set:

```bash
pig install --validate-only --json ./ext-a ./ext-b
```

Validation resolves the source form, builds or launches it, accepts runtime registration, verifies identity, detects duplicate capabilities, and reports the placement plan. It does not install the source.

## Extension Locations

> **Security:** Extensions run with your full system permissions and can execute arbitrary code. Only install from sources you trust.

Auto-discovered extensions load from `~/.pig/agent/extensions` (global) and `<cwd>/.pig/extensions` (project-local, trusted projects only).

| Location | Scope |
|---|---|
| `~/.pig/agent/extensions/*.ts` or `*.js` | Global (single file) |
| `~/.pig/agent/extensions/*/index.ts` or `index.js` | Global (subdirectory) |
| `~/.pig/agent/extensions/*/package.json` with a `pi.extensions` field | Global (manifest subdirectory) |
| `.pig/extensions/...` | Project-local, same layouts (requires trust) |

Discovery goes one level deep. PiG ignores a `.mjs` file and a `.js` file in a subfolder that has no `index`. The ignored file gives no error, and `pig install <path> --validate-only` can still call it valid. An untrusted project loads nothing from `.pig/extensions`: in a print run (`-p`) there is no prompt, so pass `--approve` or trust the project first ([project trust](trust.md)).

Additional paths and packages can be configured in `settings.json`:

```json
{
  "packages": ["npm:@foo/bar@1.0.0", "git:github.com/user/repo@v1"],
  "extensions": ["/path/to/local/extension", "builtin:example"]
}
```

See [Settings](settings.md) and [Packages](packages.md).

### Discovery

PiG collects extensions from these sources:

1. `~/.pig/agent/extensions`
2. trusted `<cwd>/.pig/extensions`
3. configured Package extension members
4. selected Piglet composition
5. exact paths in settings
6. explicit `-e` paths
7. embedded or fused Piglet Binary components

`--no-extensions` disables ambient discovery and settings, but it preserves explicit `-e` paths. Project discovery requires trust. Startup and `/reload` use the same normalized resolver.

PiG does not discover `~/.pig/extensions`. PiG never reads Pi's `~/.pi/agent/extensions` unless you select Pi's directories (D2, [config](config.md)).

### Identity and capabilities

The selecting Package or Piglet name supplies the expected extension identity. Direct directory selections use the directory name, and direct files use the file stem. Runtime registration must match that identity. Runtime registration is the only source for tools, commands, events, providers, renderers, descriptions, and other capabilities.

A Package contributes only exact members from its extension inventory. Source markers at an arbitrary Package root do not make that Package an extension.

### Product boundary

`plugin.json` is cross-tool marketplace metadata. It does not contain PiG runtime fields. A deployment resource can point at extension source or artifacts and calls the same PiG validation path. It does not define the local PiG runtime source contract.

## Available Imports

**Native PiG SDKs** are staged automatically by `pig` under `<config-root>/state/pigsdk/`:

- **Go:** `github.com/Pi-in-Go/PiG/extensions/sdk` (run `pig reload --sdk-path` to print the staged directory). Includes Pi helper exports in Go case: `TruncateHead`, `TruncateTail`, `TruncateLine`, `FormatSize`, `WithFileMutationQueue`, `IsToolCallEventType`, `StringEnum`, `AgentDir`, `ConfigDirName`, `Version`, `PackageDir`, and `GetShellConfig`.
- **Rust:** `pig_sdk`
- **Python:** `pig_sdk`
- **Lisp:** `pig:define-extension` (SBCL 2.6.9)

**Node / TypeScript** extensions run through PiG's Pi-compatible Node runtime and resolve Pi's host-provided packages automatically:

| Package | Purpose |
|---|---|
| `@earendil-works/pi-coding-agent` | Extension types (`ExtensionAPI`, `ExtensionContext`, events) and helpers |
| `@earendil-works/pi-agent-core` | Agent message and tool types |
| `typebox`, `typebox/compile`, `typebox/value` | Schema definitions for tool parameters |
| `@earendil-works/pi-ai` and its `compat`, `models`, `oauth` and `providers/all` subpaths | AI utilities (`StringEnum`, model types, provider and OAuth helpers) |
| `@earendil-works/pi-tui` | TUI components for custom rendering |

Legacy `@mariozechner/*` and `@sinclair/typebox` names map to the same modules. Node built-ins (`node:fs`, `node:path`) and local `node_modules/` packages work as expected. For distributed Packages installed with `pig install`, put third-party runtime packages in `dependencies` (not `devDependencies`) and omit the host-provided packages above. For PiG-only TypeScript declarations such as `setLogin`, `viewTheme`, and `viewLines`, see `extensions/sdk-ts`.

### Tool parameter schemas and TypeBox

PiG validates tool arguments as JSON Schema regardless of language or schema builder. Before validation, loosely typed arguments are coerced: numeric strings to numbers, `"true"` to `true`, a single value to a one-item array, and `null` in an optional property dropped.

TypeBox features outside JSON Schema do not apply to tool arguments:

- `Type.Refine()` refinements are not run; validate such constraints inside `execute()`.
- `Type.BigInt()`, `Type.Undefined()`, and `Type.Void()` reject every argument; `Type.Codec()` does not decode before `execute()`.
- Custom formats registered via `Format.Set()` are ignored; standard JSON Schema formats plus `url` and `json-pointer-uri-fragment` are checked.
- Property names match literally (not as regexes), and `additionalProperties` applies only to undeclared properties.

## Writing an Extension

### Source forms

PiG accepts exactly two forms.

#### Conventional factory

Use one standard factory for the language:

- Go: `func Extension() *sdk.Extension`
- Rust: `pub fn new_extension() -> Extension` in `src/lib.rs`
- Python: `def new_extension() -> Extension` in one module
- Node: one Pi-compatible default export
- Lisp: `pig:define-extension`, which defines `NEW-EXTENSION` (needs SBCL 2.6.9)

PiG generates the runner. Go, Rust, and Python factories can share a language-specific [runtime cell](runtime-cells.md). Node factories run in isolated Node processes.

#### Exact standalone

Use an exact executable or conventional executable source:

- Go: an exact module with executable `package main`
- Rust: an exact crate with `src/main.rs` and no factory library
- Python: executable `main.py` with a shebang
- Node: an exact executable script with a shebang
- Native: an exact executable file

Every standalone runs in an isolated process.

PiG rejects mixed languages, an ambiguous root with several factories, factory-plus-standalone roots, nonstandard factory symbols, missing entrypoints, and identity mismatches. Select one exact factory package inside a containing Go module or workspace. PiG uses the containing module or workspace as the build closure.

### TypeScript async is a contract, not a goroutine instruction

The Go SDK already dispatches every inbound handler on its own goroutine. Keep awaited work inside the handler and return its error. The request-scoped `sdk.Context` is cancelled when the handler returns.

Translate `await Promise.all` into owned concurrent work that joins before the handler returns. Never use a naked fire-and-forget goroutine. A deliberately unawaited task needs independent cancellation, error reporting, and shutdown draining.

In Node extensions, an `async` factory is awaited before `session_start`, `resources_discover`, and provider registration flush—use it for one-time startup discovery (such as fetching a model list). Do not start background processes, sockets, watchers, or timers in any factory, because factories also run during inspection and validation when no session starts. Start long-lived resources in `session_start` (or on demand) and close them in an idempotent `session_shutdown` handler.

### Extension Styles

- **Single file:** `~/.pig/agent/extensions/my-extension.ts` for small Node extensions, or an exact standalone file passed with `-e`.
- **Directory with entrypoint:** `~/.pig/agent/extensions/my-extension/index.ts` (Node) or a Go/Rust/Python/Lisp factory directory created by `pig extension init`.
- **Package with dependencies:** a directory with `package.json` declaring `dependencies` and `"pi": { "extensions": ["./src/index.ts"] }` (Node), or a Go module / Rust crate with its own dependency manifest.

### Reload

`/reload` resolves the same extension inputs as startup and preserves their first-seen order. PiG reuses valid build artifacts and calls the factory of every configured, embedded, fused, and built-in extension again, so what a factory creates is new. An extension whose source did not change keeps its process: a Go package variable or a Python module variable keeps its value. An edited Go extension runs its new build in a new process (D70; [Go hot reload](go-hot-reload.md)). It starts and validates replacements, checks registration, and publishes the successful set. A failed extension is removed and reported while other extensions load.

### Upgrade a Go extension written for an older SDK

PiG compiles a Go extension against the SDK of the pig that runs it, so an SDK release can break an extension written for an earlier one (D109). Pi has no equivalent: it loads extension source in process. When a build fails on a changed SDK symbol, pig reports `go build: written for an older SDK` and names each changed API with its old and new shape, instead of printing only the compiler log:

```text
Extension "ask" was written for an older SDK:
  Context.GetSessionID: func() string -> func() (string, error) (SDK 0.3.0)
  SendMessageOptions.TriggerTurn: bool -> *bool (SDK 0.2.0)
Run: pig extension upgrade /home/me/.pig/agent/extensions/ask
```

A build that also fails on an error that is not an SDK change, in the extension or in another extension of the same packed cell, keeps the plain build message.

`pig extension upgrade [<name|path>...] [--all] [--dry-run] [--summary]` rewrites the extension with the rules in `extensions/sdk/upgrade`. The rules parse and type-check the Go source, edit only the SDK uses they recognize, and format the result with `go/format`. The command copies the original files to `<config root>/state/extension-upgrade/<time>-<name>/` first (`<time>-<name>-2/` and so on when that directory exists), prints a unified diff, rebuilds the extension, and reports one status per extension: `upgraded`, `up to date`, `needs manual changes`, `failed` or `skipped`. `--dry-run` prints the diff and changes nothing. `--summary` prints one line per extension. With no argument, the command upgrades every Go extension that settings, packages, the agent directory and a trusted project directory load.

The type check does not run in the `pig` binary. `pig` builds the program in `extensions/sdk/upgrade/driver` from the SDK it stages, with the Go toolchain that builds the extension, and runs it. The Go build cache keeps the program. The first analysis after a Go or SDK update compiles it, which takes a few seconds on a cold build cache. Later analyses start it in a fraction of a second. The build needs no network.

Before, written for SDK 0.2.0:

```go
ext.OnSessionStart(func(ctx sdk.Context, _ map[string]any) (any, error) {
	id := ctx.GetSessionID()
	return nil, ctx.SendMessage("note", id, true, sdk.SendMessageOptions{TriggerTurn: true})
})
```

After `pig extension upgrade`:

```go
ext.OnSessionStart(func(ctx sdk.Context, _ map[string]any) (any, error) {
	id, err := ctx.GetSessionID()
	if err != nil {
		return nil, err
	}
	return nil, ctx.SendMessage("note", id, true, sdk.SendMessageOptions{TriggerTurn: sdk.Bool(true)})
})
```

The rules rewrite the host-backed getters, the optional boolean fields, and `ContextUsage.Tokens` and `Percent`. A getter call moves out of its statement, including an `if` or `switch` init statement, together with any `Cwd`, `Mode`, `HasUI`, `Width`, `Height` or `ToolCallID` call before it so the calls keep their order. A `ConfigHome` call that is the only argument of a variadic call, such as `fmt.Println(ctx.ConfigHome())`, still compiles because its value and its error both become arguments, so the error is printed or passed on instead of handled. When the extension's `go.mod` requires an SDK older than 0.5.0, the rules find that call and rewrite it the same way, and list it rather than discard its error. A call whose parameter for the error has the type `error`, such as `check(home string, errs ...error)`, already receives the error and stays. A function that returns an error returns the getter's error. In a function that does not, a host-backed getter's error is discarded with a comment, which keeps the old SDK's empty value on failure, while a `ConfigHome` call is listed for you instead: the old `ConfigHome` could not fail, and an empty configuration root would make its paths relative to the working directory. A use that cannot move without changing the order of evaluation, such as one in a `select` case, and a getter's method value passed where the old signature is wanted, are listed with the reason. A change with no safe rewrite, such as the typed `SetEditorComponent` factory, the `ToolConstrainedSampling` union, the `AutocompleteProviderFactory` type or a provider object's `*sdk.Credential`, is reported with its remedy and the file stays as it was. An upgrade is all or nothing: if writing a file or the rebuild of the upgraded extension fails, pig restores every file it changed and the report says so.

Interactive startup lists a drifted extension and asks `Run pig extension upgrade <path>... now? [y/N]` before it exits. Yes upgrades and rebuilds them, then loads the extensions again in the same process and continues startup, so a `--fork`, `--session-id` or `--name` takes effect once. No exits as Pi does on an extension load error. Print, JSON and RPC modes print the command to standard error and exit 1, and write nothing to standard output.

Set `extensionsAutoUpgrade` to `true` in the global settings file to run the rules at startup and after `pig update` without the question. Each upgraded extension gets a backup and one line on standard error. The setting is off by default, a project settings file cannot turn it on, and only the rules run; no agent edits an extension.

When two loaded extensions register the same tool and one directory is a copy of the other, pig names both directories and suggests removing the older copy. Pi's tool-conflict error stays as it is.

## Events

A prompt starts a run in this order:

1. Extension commands (`/name`) run their handler directly (`input` does not fire).
2. `input` handlers can intercept, transform, or consume the text.
3. Skill commands (`/skill:name`) and [prompt templates](prompt-templates.md) expand.
4. `before_agent_start` runs (can inject messages or modify system prompt / `systemPromptOptions`), then the agent loop starts.

Handlers run in extension load order, then registration order within each extension. `pi.on` / `ext.OnEvent` returns an unsubscribe function; adding or removing handlers does not affect a dispatch already in progress.

| Category | Events | Typical use |
|---|---|---|
| **Startup** | `project_trust` | Decide or defer project trust from a global/CLI extension |
| **Resources** | `resources_discover`, `mcp_servers_change` | Add dynamic skills/prompts/themes; react to MCP server changes |
| **Session** | `session_start`, `session_info_changed`, `session_before_switch`, `session_before_fork`, `session_before_compact`, `session_compact`, `session_compact_failed`, `session_before_tree`, `session_tree`, `session_shutdown` | Initialize/reconstruct state, guard navigation, customize compaction, clean up resources |
| **Agent** | `before_agent_start`, `agent_start`, `agent_end`, `agent_before_settle`, `agent_settled`, `ui_prompt_start`, `ui_prompt_end`, `turn_start`, `turn_end`, `message_start`, `message_update`, `message_end`, `tool_execution_start`, `tool_execution_update`, `tool_execution_end`, `context`, `context_with_system`, `before_provider_headers`, `before_provider_request`, `after_provider_response`, `provider_stream_event`, `cache_warming_decision` | Shape prompts/context, observe streaming and provider traffic, run post-run hooks |
| **Model** | `model_select`, `thinking_level_select` | React to active model or reasoning-level changes |
| **Tool** | `tool_call`, `tool_result` | Gate or block calls (`{ block: true, reason }`), rewrite or annotate results |
| **User Bash** | `user_bash` | Intercept `!` / `!!` shell commands (e.g. route to SSH or sandbox) |
| **Input** | `input` | Transform or handle raw user input before expansion |

In Go, prefer typed helpers (`OnSessionStart`, `OnSessionShutdown`, `OnToolResult`, `OnProjectTrust`, `OnSessionBeforeCompact`, `OnProviderStreamEvent`, `OnMcpServersChange`) and use `OnEvent(name, handler)` for other named events. See [Events and hooks](events.md) for Go examples and cross-harness hook bridges.

## ExtensionContext

Every handler receives `ctx` (`sdk.Context` in Go, `ExtensionContext` in TypeScript). In Go SDK 0.3+, host-backed getters return `(value, error)` rather than silent fallbacks, and nullable fields use pointers.

- **`ctx.ui`:** Dialogs, notifications, status, widgets, custom components, and login. See [Custom UI](#custom-ui).
- **`ctx.mode` / `ctx.hasUI`:** Run mode (`"tui"`, `"rpc"`, `"json"`, `"print"`) and whether interactive UI calls are available. See [Mode Behavior](#mode-behavior).
- **`ctx.cwd`:** Session working directory. Use `sdk.ConfigDirName` / `CONFIG_DIR_NAME` instead of hardcoding `.pi` or `.pig`.
- **`ctx.isProjectTrusted()`:** Whether project-local trust is active (including temporary decisions and `--approve`). Check this before reading project-local extension config.
- **`ctx.sessionManager`:** Read-only access to `getEntries()`, `getBranch()`, `getLeafId()`, `getSessionId()`, `getSessionFile()`, `getSessionName()`, `getTree()`, and `buildContextEntries()`. See [Session Format](session-format.md).
- **`ctx.modelRegistry` / `ctx.model` / `ctx.thinkingLevel` / `ctx.scopedModels`:** Inspect models, resolved provider auth, active model, thinking level, and `--models`/`enabledModels` scoping. Use `streamSimple()` / `complete()` for chat models and `classify()` / `generateImages()` for decision and image models ([Models](models.md)).
- **`ctx.signal` / `ctx.Done()`:** Cooperative cancellation tied to the active turn or request. Pass it to HTTP requests, subprocesses, and nested model calls.
- **`ctx.isIdle()` / `ctx.abort()` / `ctx.hasPendingMessages()` / `ctx.shutdown()`:** Query agent state, abort the active turn, or request graceful shutdown (emits `session_shutdown`; deferred until idle in TUI/RPC, no-op in print mode).
- **`ctx.getContextUsage()`:** Current `{ tokens, contextWindow, percent }`. `tokens` and `percent` are nullable (e.g. after compaction); in Go check `usage != nil` and pointer fields (or use `TokensOr(0)` / `PercentOr(0)`).
- **`ctx.compact(options)`:** Trigger compaction asynchronously with `onComplete` and `onError` callbacks.
- **`ctx.getSystemPrompt()`:** Current effective system prompt string (reflects chained `before_agent_start` edits so far).

Tool handlers receive `ExtensionToolContext`, which adds `ctx.tools` and `ctx.executeTool()` (see [Calling Other Tools](#calling-other-tools)). See [Extension API](extension-api.md) for the complete host call table.

### Session context

PiG loads session history for an extension only when the extension reads it. A persisted session is read from its local JSONL file and reconciled with the host cursor. If the file is unavailable, the host sends ordered pages of at most 4 MB. Later appends use the same bounded path.

## ExtensionCommandContext

Command handlers receive `ExtensionCommandContext`, which adds session-control methods that are excluded from event handlers because they can deadlock during event dispatch:

- **`ctx.getSystemPromptOptions()`:** Returns the base inputs used to build the system prompt (active tools, snippets, rules, context files, skills). Treat as sensitive extension-local data.
- **`ctx.waitForIdle()`:** Waits until the agent, retries, auto-compaction, and queued continuations settle. Call this before mutating session state.
- **`ctx.newSession(options?)`:** Start a new session.
- **`ctx.fork(entryId, options?)`:** Fork the session from an entry.
- **`ctx.navigateTree(targetId, options?)`:** Move the active branch to another entry.
- **`ctx.switchSession(sessionPath, options?)`:** Switch to another session file.
- **`ctx.reload()`:** Reload extensions, skills, prompts, and themes.

Session-replacement methods return `{ cancelled: boolean }`; check it to detect cancellation by the user or a `session_before_*` handler.

## ExtensionAPI Methods

Core registration and host methods (shown with canonical Pi names; Go/Rust/Python SDKs expose idiomatic equivalents on `Extension` and `Context`):

- **Events & bus:** `pi.on(event, handler)` subscribes to lifecycle events. `pi.events` provides inter-extension pub/sub across all supported languages: [Event bus](event-bus.md).
- **Tools:** `pi.registerTool(def)` (works at load time and at runtime), `pi.getActiveTools()`, `pi.getAllTools()`, `pi.setActiveTools(names)`, `pi.registerPendingNamespace(ns, ready)` / `pi.getPendingNamespaces()`.
- **Messages & session:**
  - `pi.sendMessage(msg, { deliverAs, triggerTurn })` injects a custom message into LLM context (`deliverAs`: `"steer"` default, `"followUp"`, `"nextTurn"`; in Go use `sdk.Bool(...)` for `TriggerTurn`).
  - `pi.sendUserMessage(content, options?)` sends a user message (pass `expandPromptTemplates: true` to dispatch slash commands).
  - `pi.appendEntry(customType, data?)` persists durable non-LLM data in the session JSONL.
  - `pi.appendUsage(record)` records external model usage not carried by session messages.
  - `pi.setSessionName(name)` / `pi.getSessionName()` / `pi.setLabel(entryId, label)` manage session display metadata.
- **Commands, shortcuts, flags, exec, settings:** `pi.registerCommand(name, opts)`, `pi.getCommands()`, `pi.registerShortcut(key, opts)`, `pi.registerFlag(name, opts)`, `pi.exec(cmd, args, opts?)`, `pi.getSettings()`.
- **Renderers & transformers:** `pi.registerMessageRenderer(customType, fn)`, `pi.registerEntryRenderer(customType, fn)` (for TUI-only `appendEntry` items), `pi.registerToolRenderer(resolver)`, `pi.registerMarkdownTransformer(fn, opts?)`.
- **Providers, virtual models, MCP:** `pi.registerProvider(name, cfg)` / `pi.unregisterProvider(name)` ([Custom providers](custom-provider.md)), `pi.registerVirtualModel(model)` / `pi.unregisterVirtualModel(provider, id)` ([Virtual models](virtual-models.md)), `pi.registerMcpServer(name, cfg)` / `pi.unregisterMcpServer(name)` / `pi.getMcpServers()` ([MCP Servers](#mcp-servers)).

See [Extension API](extension-api.md) for wire framing, cancellation, and language-specific bindings.

### Authentication inspection

An extension declares OAuth through runtime provider registration. Before a session, `pig login --list` inspects each enabled extension independently. For a source extension, a valid projection for the exact source configuration and immutable artifact digest avoids startup. A projection miss starts registration inspection. Factory construction executes extension code, but PiG dispatches no session, tool, command, event, shortcut, or renderer handler. One broken extension produces a diagnostic and does not remove healthy OAuth targets. Embedded packed members are inspected independently through the complete compiled artifact.

Duplicate provider IDs fail and name both owners. Login starts only the owning extension and checks its live registration. Embedded and fused extensions use the same registration contract.

## State Management

Store branch-dependent extension state in tool result `details` and reconstruct it from `ctx.sessionManager.getBranch()` on `session_start` and `session_tree` (when `/tree` switches branches). Rebuild from `getBranch()`, not `getEntries()`, so abandoned branches do not leak into active state:

```go
reconstruct := func(ctx sdk.Context) error {
	items = nil
	branch, err := ctx.GetBranch()
	if err != nil {
		return err
	}
	for _, entry := range branch {
		if entry.ToolName == "my_tool" {
			items = extractItems(entry.Details)
		}
	}
	return nil
}
```

Use `appendEntry(customType, data)` for durable state that should survive restarts without entering LLM context. See [Session Format](session-format.md).

## Custom Tools

Register LLM-callable tools with `pi.registerTool()` / `ext.RegisterTool()`.

- **`promptSnippet`:** Short one-line entry in the `<tools>` section of the default system prompt (omitted from that section when unset).
- **`promptGuidelines`:** Bullets appended flat to `<rules>` while the tool is active. Always name the tool explicitly (`"Use my_tool when..."`, never `"Use this tool when..."`).
- **File mutation safety:** Tools run in parallel by default. Wrap the full read-modify-write window for any file write in `withFileMutationQueue(absolutePath, fn)` (`sdk.WithFileMutationQueue` in Go) on a path resolved against `ctx.cwd` so your tool shares the same per-file queue as built-in `edit` and `write`.
- **Output truncation:** Cap large output with `truncateHead` / `truncateTail` (`sdk.TruncateHead` / `sdk.TruncateTail`) so a tool does not overflow context.
- **Overriding built-in tools & custom rendering:** Registering a tool with a built-in name overrides it; supply `renderCall` / `renderResult` (or `SetToolRenderers` in Go) to customize TUI output.

### Tool Exposure

An extension in any supported language can register MCP servers (`registerMcpServer`), virtual models (`registerVirtualModel`) and tools with `exposure`, `namespace`, `annotations`, `outputSchema`, `defaultActive` and `prepareLoadout`, and a tool can call other tools through `ctx.executeTool()`. `prepareLoadout` receives each tool's prompt guidelines (`getPromptGuidelines`); the default system prompt leaves hidden tools out of its tool list and rules, and names no tool in the skills hint when the file reader is hidden. See [MCP servers](mcp.md#extensions), [virtual models](virtual-models.md) and [codemode](codemode.md).

`namespace: { name, description, instructions }` groups related tools, as MCP servers do. Codemode lists a namespace under one heading with its `description`. `instructions` holds longer usage guidance, such as MCP server instructions. It is not listed, and codemode scripts read it with `describeNamespace(name)`. A server config given to `registerMcpServer` accepts the same `description` as an `mcpServers` entry in `mcp.json`.

A tool that reaches other tools can declare `reachesTools(input)` (`"all"` or words naming target tools/namespaces) so lazy providers such as MCP can finish registering needed tools in `tool_call` before execution.

### Calling Other Tools

Inside a tool handler, `ctx.tools` lists callable tools and `ctx.executeTool(name, args, options)` runs one (`ctx.Tools()` and `ctx.ExecuteTool()` in Go). Nested calls never throw or return a transport error for tool failures—unknown tools, validation errors, blocked calls, and tool errors return an outcome with `isError: true`.

Nested calls run argument validation, `tool_call`/`tool_result` handlers, and `tool_execution_*` events with `parentToolCallId` and assigned IDs `<parent id>/<n>`. They do not add transcript entries; the session records bounded metadata (`nestedCalls`, up to 256 calls, omitting large args) on the parent tool result and rolls nested `usage` into the parent result.

### Dynamic Tool Loading

`registerTool()` works both during extension load and after startup (in `session_start`, commands, or event handlers). New tools refresh immediately in the active session without `/reload` and activate automatically unless `defaultActive: false` or a non-direct `exposure` is set. Use `setActiveTools()` to toggle tools at runtime and `registerPendingNamespace()` when tools arrive asynchronously.

## MCP Servers

`registerMcpServer(name, config)` and `unregisterMcpServer(name)` work in any supported language and manage MCP servers for the current session. `config` matches an `mcpServers` entry in `mcp.json`: `command`, `args`, `env`, `cwd` for stdio servers; `url`, `headers`, `oauth` for HTTP servers; plus `exposure`, `toolExposure`, `description`, `enabled`, and `timeout`.

```go
err := ext.RegisterMcpServer("jira", sdk.McpServerConfig{
	URL:      "https://mcp.example.com/jira",
	Exposure: "codemode",
})
```

Servers registered during load connect at session start alongside `mcp.json`; servers registered later connect immediately, and `unregisterMcpServer()` closes the connection and removes its tools. Registrations are session-scoped and not saved to disk. A same-named entry in `mcp.json` takes precedence (shown by `/mcp`). Re-registering your own server replaces it; colliding with another extension's server name or passing an invalid config fails. Custom MCP extensions can read registered servers via `getMcpServers()` and subscribe to `mcp_servers_change`. See [MCP servers](mcp.md#extensions).

## Custom UI

Extensions interact with users via `ctx.ui`:

- **Dialogs:** `select(title, options)`, `confirm(title, message)`, `input(title, placeholder)`, `editor(title, prefill)`, and non-blocking `notify(message, level)`. Dialogs accept `{ timeout }` (live countdown; returns `undefined`/`false` on timeout) and `{ signal }` (`ctx.Done()` in Go) for cancellation.
- **Chrome & status:** `setStatus(key, text)` (`ClearStatus` in Go to clear), `setWidget(key, lines, opts)`, `setWorkingMessage` / `setWorkingIndicator`, `setHiddenThinkingLabel`, `setTitle`, `setHeader`, `setFooter`, `setEditorComponent`, `addAutocompleteProvider`, and `setTheme`.
- **Custom components:** `ui.custom` runs a focused TUI component or overlay in the extension process while PiG owns the focus shell and terminal input. See [Terminal UI](tui.md) and [Extension API](extension-api.md#focused-custom-components).
- **Cross-surface GUIs:** Mount a view to render in both the terminal and a web frontend: [Extension views](ui-views.md) (D614).

### Native login identity

An extension can call `SetLogin` during `session_start`. PiG validates the typed definition and renders it through the shared header slot. Widths below 66 columns use compact text. Quiet startup keeps the login hidden. Rendering uses local cached data and performs no per-render IPC.

Preview the result before loading a session:

```bash
pig extension preview-login <path>
```

The preview requires exactly one extension. Use `/reload` after an edit. A login remains an extension Resource. Activate it through a Piglet `extensions` entry, user extension policy, or `pig -e <path>`. Verify activation by starting or reloading through that path and checking the identity name. Keep product identities outside Stock PiG and select them through an ordinary Piglet extension entry. See [Extension API](extension-api.md#native-login) for the exact grids, palette, validation errors, and SDK calls, and [Stock PiG and PiG Standard](built-in-extensions.md) for the built-in `/sprite` flow.

## Error Handling

- Extension handler errors are logged and the agent continues.
- `tool_call` handler errors fail-safe and block the tool call.
- `user_bash` handler errors block the command instead of falling through to local execution.
- Tool `execute` errors (thrown or returned with `isError: true`) are reported to the LLM as an error tool result and execution continues.

### Liveness

The SDK answers heartbeat directly. Tools, commands, events, and shortcuts have no completion or inactivity timeout. Their caller-owned context controls cancellation. Renderers use generation-scoped inactivity and retain the last completed frame. A pong proves transport health.

See [Extension API](extension-api.md) for the wire protocol and cancellation contract.

## Mode Behavior

| Mode | `ctx.mode` | `ctx.hasUI` | Notes |
|---|---|---|---|
| Interactive | `"tui"` | `true` | Full TUI with terminal rendering |
| RPC (`--mode rpc`) | `"rpc"` | `true` | Dialogs and notifications via JSON protocol; `custom()` returns `undefined` and component factories are ignored. See [RPC Extension UI](rpc-extension-ui.md) |
| JSON (`--mode json`) | `"json"` | `false` | Event stream to stdout; UI methods are no-ops |
| Print (`-p`) | `"print"` | `false` | Extensions run but cannot prompt |

Guard terminal-only features (`custom()`, component factories, terminal input) with `ctx.mode === "tui"`. Guard dialogs and notifications that work in both TUI and RPC with `ctx.hasUI`.

## Examples Reference

Working PiG extension examples in the repository (`examples/extensions/` and `examples/`):

| Example | Language / focus | Key APIs |
|---|---|---|
| `examples/extensions/go-factory/` | Go conventional factory | `sdk.New`, `Tool`, `Command`, `OnSessionStart` |
| `examples/extensions/rust-factory/` | Rust conventional factory | `new_extension`, `Extension::tool` |
| `examples/extensions/python-factory/` | Python conventional factory | `new_extension`, `@ext.tool`, `@ext.on_session_start` |
| `examples/extensions/node-factory/` | Node Pi-compatible factory | Default export, `ExtensionAPI` |
| `examples/extensions/plan-mode/` | Stateful Go extension | `before_agent_start`, tool gating, session persistence, commands |
| `examples/ui-view-web/` | Cross-surface Extension view | View mounting, intents, terminal + web rendering ([Extension views](ui-views.md)) |

For deeper coverage of specific extension capabilities, see:

- **Wire protocol & multi-language SDKs:** [Extension API](extension-api.md), [Runtime cells](runtime-cells.md), [Go hot reload](go-hot-reload.md)
- **Events & inter-extension messaging:** [Events and hooks](events.md), [Event bus](event-bus.md)
- **Tools, MCP & models:** [MCP servers](mcp.md), [Codemode](codemode.md), [Custom providers](custom-provider.md), [Virtual models](virtual-models.md)
- **UI & views:** [Terminal UI](tui.md), [Extension views](ui-views.md), [RPC Extension UI](rpc-extension-ui.md)
- **Packaging & composition:** [Extend and modify PiG](extend-pig.md), [Packages](packages.md), [Piglets](piglets.md), [Stock PiG and PiG Standard](built-in-extensions.md)
