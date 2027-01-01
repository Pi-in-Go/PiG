<a id="cli-and-modes-reference"></a>

# Commands

PiG commands include top-level CLI verbs and subcommands, slash commands inside the TUI, and `pig docs` commands for the embedded reference bundle. Run `pig --help` or append `--help` to a command for the exact interface in your installed version, including options registered by loaded extensions.

```sh
pig [options] [--] [@files...] [messages...]
pig install <source> [-l]
pig remove <source> [-l]
pig uninstall <source> [-l]
pig update [target] [options]
pig list
pig config [-l] [--approve|--no-approve]
pig auth <login|logout|check|print-api-key|print-bearer-token> [options]
pig mcp <add|remove|list|login|logout> [options]
```

<a id="modes"></a>

## Invocation and output

```sh
pig
pig --print "Summarize this repository"
git diff | pig --print "Review this change"
pig --mode json "Inspect this repository" > events.jsonl
```

With terminal stdin and stdout, PiG opens the terminal UI unless `--print`, `--mode json`, or `--mode rpc` selects another interface. When either stream is redirected and neither JSON nor RPC mode is selected, PiG uses print mode. See [CLI Integration](cli-integration.md), [JSON Event Stream](json.md), and [RPC Protocol](rpc.md).

| Input | Behavior |
|---|---|
| `message` | Provide an initial prompt |
| `@path` | Include a text file or image in the first prompt (resolved from cwd) |
| Piped stdin | Prepend its contents to the first prompt |
| `--` | Stop option parsing so a prompt can begin with `-` |

RPC mode rejects `@file` arguments. JSON and RPC modes reserve stdout for protocol records. `--mode text` does not force one-shot execution when stdin and stdout are terminals; use `--print` for that.

### CLI verbs

| Verb or flag | Purpose |
|---|---|
| `pig` | Start interactive TUI in current directory. |
| `pig --print <prompt>`, `pig -p <prompt>` | One-shot: send prompt, print final assistant text to stdout, exit. |
| `-p`, `--print` | Run once and print the final response. If the model reaches its token limit, PiG prints the partial response and a warning on stderr and exits 1. |
| `--mode text` | Select text output; still open the TUI when stdin and stdout are terminals. |
| `--mode json` | Write a session header and events as JSON Lines. |
| `--mode rpc` | Read commands and write responses and events as JSON Lines. |
| `pig --mode json <prompt>` | One-shot: write JSONL events to stdout, then exit. |
| `pig --mode rpc` | Start the JSONL RPC command loop on stdin/stdout. |
| `--listen <path>` | Serve one RPC session per connection on the Unix socket at path; requires `--mode rpc` (D232). Every top-level session has its own extension processes, so no extension process, and none of its module-level state, is shared between connections; child sessions of one connection share cells within that connection's tree (D671) (extensions compiled into the host program run in the server process; see [RPC](rpc.md)). |
| `--listen-share-extensions` | With `--listen`, let the sessions and their child sessions share extension processes (D232). Warning: module-level state (Node module variables, `process.env`, `globalThis`; Go, Rust, Python and Lisp package variables) is then shared between sessions. |
| `--no-stdin` | Ignore piped stdin. Use it when the process that starts PiG leaves the stdin pipe open and never closes it. Without it, PiG waits for end of input, as Pi does. |
| `--export <file> [output]` | Export a session file to HTML and exit; derive the destination when `output` is omitted. |
| `pig --version`, `pig -v` | Print the pinned Pi version, exactly as `pi --version` does. `pig version` prints the PiG release and the Pi version in separate fields. |
| `pig version` | Detailed pig/pi/Go/platform/build banner. |
| `pig diagnose` | Print resolved config + binary identity. |
| `-h`, `--help` | Show help, including flags registered by loaded extensions, then exit. |
| `-v`, `--version` | Print the pinned Pi version. |

<a id="model-options"></a>

## Models

```sh
pig --model sonnet:high
```

See [Models](models.md) for model selection and [Providers](providers.md) for credentials.

| Option | Purpose |
|---|---|
| `--provider <name>` | Restrict `--model` lookup to one provider. Requires `--model`. |
| `--model <pattern>` | Override model for this run by exact ID or fuzzy ID/name match. Accepts `provider/id` and an optional `:<thinking>` suffix. If several providers match, PiG prefers one with credentials, otherwise asks for `--provider`. |
| `--api-key <key>` | Non-persistent API-key override for this run. Requires a model selected through `--model` or `--models`. |
| `--thinking <level>` | Set the thinking level: `off`, `minimal`, `low`, `medium`, `high`, `xhigh`, or `max`. Overrides a `--model` suffix and is clamped to the model's capabilities. |
| `--models <patterns>` | Scope Ctrl+P model cycling to comma-separated patterns (exact IDs, fuzzy matches, case-insensitive globs, optional `:<thinking>` suffixes). It is not an allow list. Without `--model`, a new session starts on the saved default model when the scope includes it, and otherwise on the first matching model. |
| `--list-models [search]` | List available models, with optional fuzzy search, then exit. |

<a id="session-options"></a>

## Sessions

```sh
pig --continue
```

See [Sessions](sessions.md) for resuming, forking, naming, and storing sessions.

| Option | Purpose |
|---|---|
| `-c`, `--continue` | Continue the most recent session for the current directory. |
| `-r`, `--resume` | Open the session selector to resume a session in its working directory. Press Tab to include sessions from other directories. |
| `--session <path\|id>` | Use a session file or full/partial session UUID. If the ID only matches sessions stored for another directory, PiG offers to fork it into the current directory. |
| `--session-id <id>` | Use the current directory's existing session with the exact ID, or create it otherwise; may be combined with `--no-session` for provider cache affinity without disk persistence. IDs accept letters, numbers, `.`, `_`, and `-`. |
| `--fork <path\|id>` | Fork a session file or partial UUID into a new session in the current directory. |
| `--session-dir <dir>` | Directory for session storage and lookup. Overrides `PIG_CODING_AGENT_SESSION_DIR` and the `sessionDir` setting. |
| `--agent-dir <dir>` | Config directory for settings, auth, models, resources, and default session storage. Overrides `PIG_CODING_AGENT_DIR`, is passed to child processes, and works with subcommands such as `pig --agent-dir <dir> install <source>`. |
| `--no-session` | Use an in-memory session that is not persisted. |
| `-n`, `--name <name>` | Set the session display name. |

Constraints: session IDs must start and end with a letter or number; `--fork` cannot be combined with `--session`, `--continue`, `--resume`, or `--no-session`; `--session-id` cannot be combined with `--session`, `--continue`, or `--resume` (combine it with `--fork` to choose the new ID).

<a id="tool-options"></a>

## Tools

```bash
pig --tools read,grep,find,ls -p "Review the code in src/"
```

The tool options select the tools the model can call for one run. See [Settings](settings.md#tools) to change the default selection.

| Option | Effect |
|---|---|
| `--tools`, `-t <list>` | Replace the default selection with a comma-separated allowlist. It applies to built-in, extension, and custom tools. Entries are tool names or patterns where `*` matches any characters. MCP tools are kept unless an entry starts with `mcp__` (see [MCP tools](#mcp-tools)). A list of only `+name` and `-name` entries is not an allowlist: it adds tools to or removes them from the default selection, for example `pig --tools +codemode,-write`. These entries take exact tool names, not patterns, and cannot be mixed with plain names. A tool removed with `-name` stays removed after `/reload`. |
| `--exclude-tools`, `-xt <list>` | Turn off the named tools or patterns after all other selection options, MCP tools included. It applies to built-in, extension, and custom tools. An excluded tool cannot be called. |
| `--no-builtin-tools`, `-nbt` | Turn off the default built-in tools and keep extension and custom tools. |
| `--no-tools`, `-nt` | Start with every built-in, extension, custom, and MCP tool turned off. |

Without these options, PiG enables `read`, `bash`, `edit`, and `write`, unless the `defaultTools` setting changes the set. Extension tools stay enabled.

| Built-in tool | Purpose | On by default |
|---|---|---|
| `read` | Read text files and supported images | yes |
| `bash` | Run shell commands | yes |
| `powershell` | Run PowerShell commands on Windows | no |
| `edit` | Replace exact text in an existing file | yes |
| `write` | Create or overwrite a file | yes |
| `grep` | Search file contents | no |
| `find` | Find paths by glob pattern | no |
| `ls` | List directory contents | no |

A command that the `bash` tool runs writes to a pipe. Pi gives the command a socket pair. On Linux a command that opens `/dev/stdout` or `/dev/stderr` again, such as `echo x > /dev/stdout` or `tee /dev/stderr`, works under PiG and fails under Pi with `No such device or address` (D631).

Built-in extensions add two more tools. They are off by default; the MCP extension turns them on when an MCP server needs them (see [MCP](mcp.md#control-tool-exposure)). To enable them yourself, name them in `--tools` or `defaultTools`.

| Built-in extension | Purpose |
|---|---|
| `codemode` | Run JavaScript that calls the other tools, for example in parallel with `Promise.allSettled`; only the script's output reaches the model |
| `tool_search` | Search tools that are not declared to the model (`codemode` and `deferred` exposure, such as MCP tools) and declare the matches for the next call |

### Enable codemode

Add `codemode` to `~/.pig/agent/settings.json` or a trusted project's `.pig/settings.json` to keep the default tools and add `codemode`:

```json
{
  "defaultTools": ["+codemode"]
}
```

Or enable it for one run with `pig --tools +codemode`. Codemode is useful without MCP: scripts can run tool calls in parallel, filter large output before it reaches the model, call decision models through `models.classify()` (see [Use decision models](models.md#use-decision-models)), and generate images through `models.generateImages()` (see [Use image models](models.md#use-image-models)).

### How codemode works

Scripts run in an embedded QuickJS sandbox and call other tools through `tools.<name>(args)`. See [Codemode](codemode.md) for the script API, `store()`, `models`, and limits.

### Tool search

`tool_search` is off by default; enable it with `"defaultTools": ["+tool_search"]` or `--tools`. It ranks undeclared tools and declares matches for the next model call; loaded tools are recorded in the session and stay declared on that branch.

<a id="mcp-tools"></a>

`--tools` selects the tools declared to the model. It does not remove MCP tools, whose reach is set by their [exposure](mcp.md#control-tool-exposure): `pig --tools read,codemode` keeps every MCP tool callable from codemode scripts. An MCP tool that no entry names or matches is never declared directly, whatever its exposure; only `tool_search`, if listed, can load it. Once an entry starts with `mcp__`, `--tools` filters MCP tools too, so this keeps only the tools of the `radius` server:

```sh
pig --tools read,bash,codemode,'mcp__radius__*'
```

The MCP resource tools (`list_mcp_resources`, `list_mcp_resource_templates`, `read_mcp_resource`) count as MCP tools. To remove MCP tools, use `--exclude-tools 'mcp__*'` or `--no-mcp`.

For a read-only session, allow only the tools that cannot change files:

```bash
pig --tools read,grep,find,ls
```

To keep the default set without one tool, exclude it:

```bash
pig --exclude-tools bash
```

<a id="resource-options"></a>

## Resources

```sh
pig -e ./review.ts
```

See [Configuration](config.md) for conventional directories and project trust, [Settings](settings.md#resources) for configured paths, and [Packages](packages.md) for package sources.

| Option | Purpose |
|---|---|
| `-e`, `--extension <path>` | Load an extension file, directory, or built-in extension such as `builtin:mcp`. Repeatable. |
| `-ne`, `--no-extensions` | Skip discovered, configured, and built-in extensions; useful for isolating bugs. Explicit `-e` paths still load, so `pig -ne -e builtin:mcp` keeps only the built-in MCP support. |
| `--no-mcp` | Turn off the built-in MCP support for this run: no servers connect, and there are no MCP tools or `/mcp`. It does not affect an extension that replaces the built-in MCP support. |
| `--skill <path>` | Load a Skill file or directory. Repeat the option for several Skills. |
| `-ns`, `--no-skills` | Turn off skill discovery and loading. Explicit `--skill` paths still load. |
| `--prompt-template <path>` | Load a prompt template file or directory. Repeat it for more. |
| `-np`, `--no-prompt-templates` | Turn off prompt template discovery and loading. Explicit `--prompt-template` paths still load. |
| `--theme <path>` | Load a theme file or directory. Repeat it for more. |
| `--use-theme <name[/name]>` | Set the initial interactive theme for this run. |
| `--no-themes` | Turn off theme discovery and loading. Explicit `--theme` paths still load. |
| `-nc`, `--no-context-files` | Do not load `AGENTS.md` or `CLAUDE.md` files. |

Resource paths apply only to the current process. Relative paths resolve from the current working directory.

<a id="prompt-and-display-options"></a>
<a id="options"></a>

## Prompts and process

```sh
pig --append-system-prompt ./instructions.md
```

See [Configuration](config.md) for saved configuration, [Project trust](trust.md) for trust decisions, and [Environment variables](environment-variables.md) for process controls.

| Option | Purpose |
|---|---|
| `--system-prompt <text\|path>` | Replace the default system prompt with text or an existing file's contents. |
| `--append-system-prompt <text\|path>` | Append text or an existing file's contents to the system prompt. Repeat it to append more. |
| `--tui-mode <mode>` | Set the TUI mode for this run: `fullscreen` (the default) or `regular`. |
| `--verbose` | Force verbose startup, overriding `quietStartup`. |
| `-a`, `--approve` | Trust project-local files for this run. |
| `-na`, `--no-approve` | Ignore project-local files for this run. |
| `--offline` | Turn off startup network operations, as `PIG_OFFLINE=1` (or `PI_OFFLINE=1`) does. |
| `--pi-shim=pig\|pi\|off` | Choose what runs when an extension or tool starts `pi` (D670). `pig` puts a temporary link to this PiG binary first on the session's `PATH`. `pi` selects an installed upstream Pi and fails if none is available apart from links to this binary. `off` (default) leaves normal command lookup alone. The flag overrides `PIG_PI_SHIM`. Nothing is installed in your shell or home directory. |
| `--piglet <name\|path>` | Run a named Piglet or the Piglet file at a path. A Piglet Binary refuses it unless its Piglet set `build.allowOverlays`, which lays the selected Piglet over the Binary's own. See [Piglets](piglets.md). |

Extensions can register additional long-form options, such as `--plan` from a plan-mode extension. Unknown short options are rejected.

## Package commands

```sh
pig install npm:@scope/package
```

See [Packages](packages.md) for source formats, filtering, installation, and project scope.

### Common tasks

| Subcommand | Purpose |
|---|---|
| `pig install <source> [-l]` | Install a package through a core or contributed resolver. `-l` (`--local`) installs into `.pig/settings.json`. |
| `pig remove <source> [-l]` | Remove a package from settings. `pig uninstall` is an alias. |
| `pig list` | List installed Packages with Pi-compatible output. |
| `pig config [-l] [--approve\|--no-approve]` | Open the Resource filter TUI (global `~/.pig/agent/settings.json` by default, `.pig/settings.json` with `-l`). Press Tab to switch global and project scope. |

### Update PiG or packages

Bare `pig update` updates the `pig` binary, as `pi update` does.

| Subcommand | Purpose |
|---|---|
| `pig update` | Update the `pig` binary (`self` / `pig` / `--self` are aliases). |
| `pig update --extensions` | Update every installed package. |
| `pig update <source>` | Update one installed package (`--extension <source>` is an alias). |
| `pig update --models` | Refresh the model catalogs. |
| `pig update --all` | Update installed packages and then `pig`. |

Add `--force` to reinstall `pig` even when it is already on the latest version.

#### Custom update command

If a wrapper or another package manager provides PiG, set `PIG_SELF_UPDATE_COMMAND` (Pi's `PI_SELF_UPDATE_COMMAND` is also read, after it) so `pig update` runs that command:

```sh
export PIG_SELF_UPDATE_COMMAND="mise use -g npm:{packageName}@{version}"
```

`pig update` runs it when the signed release manifest names a newer release (or with `--force`), replacing `{packageName}`, `{version}`, and `{installSpec}` (`{packageName}@{version}`) with that release. The environment value is split on whitespace. For arguments containing spaces, set the global `selfUpdateCommand` argv array in `~/.pig/agent/settings.json` instead (project settings are ignored for this key).

### Aliases and command options

- `pig uninstall <source>` is an alias for `pig remove <source>`.
- `pig update --self`, `pig update self`, and `pig update pig` are aliases for `pig update`.
- `pig update --extension <source>` is an alias for `pig update <source>`.
- `-a`, `--approve` trusts project-local files for one command; `-na`, `--no-approve` ignores trust-gated project-local files.
- Append `-h` or `--help` to a command for its exact usage and option constraints.

### Generic subcommands

Product distributions may contribute additional top-level or nested command paths. Core command paths always win; use `pig --help` and the product's focused docs for contributed commands.

| Subcommand | Purpose |
|---|---|
| `pig install <path> --validate-only [--json]` | Validate without installing; emits structured diagnostics. |
| `pig install --validate-only [--json]` | With no source, check that every configured local Package path resolves; exit 1 and name each missing one (D216). |
| `pig install --validate-only --set "<p1>,<p2>"` | Validate a piglet-style extension set. |
| `pig extension init <path> [--name <matching-name>] [--lang go\|python\|rust\|lisp] [--login] [--isolated] [--force] [--json]` | Scaffold an extension that resolves the staged SDK offline (Go default). `--login` scaffolds a Go login factory with standard PiG art. |
| `pig extension upgrade [<name\|path>...] [--all] [--dry-run] [--summary]` | Rewrite Go extensions written for an older SDK with the SDK's tested rules: back up, show a diff, rebuild, report per extension (D109). See [Upgrade a Go extension](extensions.md). |
| `pig extension preview-login <path>` | Start exactly one extension and render the login set during `session_start`; no model session starts. |
| `pig extensions cache stats [--json]` | Inspect extension and runtime-cell cache classifications without changing use metadata. |
| `pig extensions cache prune [--retention <duration>] [--max-size <bytes>] [--failures] [--dry-run] [--json]` | Remove eligible inactive cache entries. Hard roots always remain. `--failures` also removes recorded build failures, so the next start compiles those extensions again. |
| `pig reload` | Stage the embedded extension SDKs and drop extension builds an older SDK produced. |
| `pig package list [--json]` | Inspect configured Package state without starting runtimes. |
| `pig package validate <dir> [--json]` | Validate ordinary Package source and Resource membership without installing. |
| `pig package publish [<dir>] --to npm [--yes] [--tag <dist-tag>] [--access public\|restricted] [--otp <code>]` | Optional sugar over `npm publish` for a Package: validate it, check the catalog fields and that `name@version` is free, show npm's dry run, and publish only with `--yes`. PiG never handles an npm token. |
| `pig status [--json]` | Side-effect-free Package/Resource/Piglet health and canonical path overview; invalid state exits non-zero. It shows the project trust decision, marks resources that a run ignores (`ignored: untrusted` or `ignored: piglet-discovery`), and gives a skill or theme that the loader rejects a `health` text and `enabled: false`. |
| `pig piglet list\|show\|validate\|schema\|add\|pull\|update\|publish\|remove\|prune\|build\|keygen\|verify\|tree\|lineage\|trust` | Current Piglet source, signed release distribution, inspection, build, and Binary-signing surface (D18). Owned verbs use full words. |
| `pig piglet prune [--keep <n>] [--max-size <size>] [--dry-run]` | Remove old built Piglet Binaries, keeping the newest `n` of each Piglet and target (default 2). Pulled installs always remain. |
| `pig piglet build <name> --format script --out <path\|->` | Write an explicit source-bound entry script: a POSIX shell script, or a cmd.exe batch file on Windows (D69). Creates no PiG state or records. |
| `pig piglet build <name> --format binary --out <path> [--sign-key <private-key>]` | Build a Piglet Binary and managed v1 resolution/Binary records. The optional Ed25519 signature is checked before command dispatch. |
| `pig piglet keygen <private-key>` | Create an Ed25519 private key and `<private-key>.pub` without replacing existing files. |
| `pig piglet publish <name\|path> --to github --repo <owner/repo> --sign-key <key> [--targets os/arch,...] [--artifacts <dir>] [--tag-prefix <name>/] [--dry-run\|--yes]` | Publish signed per-target Piglet Binaries, `SHA256SUMS`, and a signed release index as one GitHub Release. Dry run until `--yes`. See `pig docs show piglets`. |
| `pig piglet publish <name\|path> --to npm [--yes] [--tag <dist-tag>] [--access public\|restricted] [--otp <code>] [--npm-name <name>] [--package-map <alias>=<ref>] [--binaries github:<owner/repo>\|--no-binaries]` | Publish Piglet source to npm so `pig piglet add npm:<name>` installs it. Local Packages become `npm:` references. Dry run until `--yes`; refuses an existing `name@version`; PiG never handles an npm token. See `pig docs show publishing`. |
| `pig piglet verify <binary> [--source <name\|path>] [--workspace <dir>]` | Verify a Piglet Binary signature offline without running it. An unsigned Binary reports unsigned and exits non-zero. With `--source`, also bake that source as the build does and fail when the Binary records a different source or Piglet digest. `--workspace` names the workspace the build used (default: the current directory). |
| `pig piglet tree [name] [--depth <n>] [--json]` | Show the installed Piglets arranged by `extends`; `*` marks the selected one and `[installed]` one with a built Binary. |
| `pig piglet lineage <name\|path\|binary> [--source <name\|path>] [--json]` | Show an `extends` chain root first with what each link adds, removes or alters, or a signed Binary's recorded identity. Reads local files only. |
| `pig piglet trust [list\|add\|revoke\|require]` | Manage trusted and revoked signer keys and the required-signature policy. |
| `pig piglet build <name> --format image ...` | Reserved Piglet Image shape; currently fails clearly because the Image producer is not implemented. |
| `pig setup [status\|go\|container]` | Show the toolchains that extensions and Piglet builds use (default), install a verified Go toolchain under `$PIG_HOME/toolchains/go`, or show how to install a container runtime. |
| `pig verify [--json] [--checksums <file>] [--provenance] [--packages] [path...]` | Verify this binary, downloaded files, Piglet files, Packages, and extension directories by SHA-256 digest. Piglet Binary signatures are checked offline against the local trust policy. |
| `pig docs [sync\|path\|list\|show <name>]` | Materialize and read the documentation bundled with Stock PiG. |

### `pig docs`

Stock PiG materializes its reference docs under `~/.pig/docs/` so the coding
agent can read the API implemented by the running binary.

```
pig docs              # sync + summary (default)
pig docs sync         # force re-sync
pig docs path         # print this build's docs directory
pig docs list         # list available files
pig docs show <name>  # print one doc to stdout
```

Each build writes its bundle to its own directory, `~/.pig/docs/bundle-<hash>/`,
named by the content hash of its pages. Two PiG builds that share a config root
(two installed versions, or stock PiG beside a Piglet Binary) each keep their
own bundle, so neither rewrites the other's docs and a running session's docs
never change. A sync keeps the four most recently used bundles and removes
older ones. Pages an older PiG wrote directly in `~/.pig/docs/` stay for that
version. `EnsureSynced` runs at startup; a warm start reads one marker file.

When the config root cannot be written and holds no bundle of the running
build, startup writes nothing and prints nothing. The system prompt then has no
docs section, and no other text names a docs page, because Pi's docs always
exist and PiG does not name files that are not there (D22). `pig docs show`
still prints the embedded pages. To give a read-only image its docs, run
`pig docs sync` while the config root is still writable.

## Credential commands

`pig auth login <provider>` logs in to a provider in the terminal and exits, without starting a session. It signs in with an account and opens the browser, like `/login <provider>`, or asks for an API key when the provider has no account sign-in. Logging in to Radius also adds the Radius MCP server to `~/.pig/agent/mcp.json` when no global server uses that login yet. It requires an interactive terminal.

`pig auth logout <provider>` removes the credentials stored in `~/.pig/agent/auth.json` (like `/logout`), leaves environment variables and `models.json` untouched, and exits `0` when nothing is stored.

```sh
pig auth login radius
pig auth logout radius
pig auth check --provider openai --json
```

| Command | Purpose |
|---|---|
| `pig auth check` | Print `ready`, `not_ready`, or `invalid` and exit `0`, `1`, or `2`. |
| `pig auth print-api-key` | Print the resolved API key. Refuse OAuth credentials. |
| `pig auth print-bearer-token` | Print an OAuth bearer token. Refuse API keys. |
| `pig login [provider]` | Authenticate a built-in or contributed target. Built-ins use `auth.json`; contributed providers may own their credential store. |
| `pig login --list [--json]` | List generic built-in and contributed authentication targets without reading credentials. |
| `pig logout [provider]` | Remove credentials through the same provider/store used by `pig login` and TUI `/logout`. |

`auth check`, `print-api-key`, and `print-bearer-token` require `--provider <provider>`, `--model <model>`, or both. Credential-printing commands write secrets to stdout. See [Providers](providers.md).

| Option | Applies to | Effect |
|---|---|---|
| `--api-key` | `auth login` | Read a key without echoing it instead of signing in with an account. |
| `--no-browser` | `auth login` | Offer a non-browser method such as device code. Do not combine with `--api-key`. |
| `--provider <provider>` | `check` and both print commands | Resolve credentials for the provider. |
| `--model <model>` | `check` and both print commands | Resolve credentials for the model. |
| `--json` | `auth check` | Write the structured result. |
| `--credentials` | `auth check` | Emit the resolved credential when ready. |
| `--no-refresh` | `auth check` | Leave expired OAuth credentials, `auth.json` and its directory untouched. |
| `--min-expiry <duration>` | `print-bearer-token` | Refresh when less than this time remains. Default `30m`; units `ms`, `s`, `m`, `h`. |

## MCP commands

These commands configure and check MCP servers outside a session, so agents can run them through `bash`. See [MCP servers](mcp.md#mcp-commands).

| Command | Description |
|---|---|
| `pig mcp add <server> [options] -- <command> [args...]` | Add or replace a stdio server in `mcp.json`; `--env KEY=VALUE` (repeatable) and `--cwd <dir>` set its environment and working directory. Arguments after the command are passed to it. |
| `pig mcp add <server> [options] --url <url>` | Add or replace a streamable HTTP server; `--header KEY=VALUE` (repeatable), `--bearer-token-env-var <NAME>` (sends `Authorization: Bearer ${NAME}`), `--oauth-client-id`, `--oauth-client-secret`, `--oauth-callback-port`, `--oauth-client-name`, `--oauth-client-registration` (`auto`, `cimd`, or `dcr`), `--oauth-auth-server-metadata-url`, and `--oauth-scope` configure authentication. |
| `pig mcp remove <server> [-l]` | Remove a server from `mcp.json`; stored OAuth credentials are kept. |
| `pig mcp list [--json]` | Connect to every enabled server and print its state, tools, and errors; exit `1` when a config entry is invalid or an enabled server is not connected. |
| `pig mcp login <server> [-l] [--timeout <seconds>]` | Sign in to an OAuth server through the browser (a terminal also accepts a pasted redirect URL). `--timeout` limits the whole sign-in (default `300` seconds). `-l` requires the server to be defined in `.pig/mcp.json`. |
| `pig mcp logout <server> [-l]` | Delete the stored OAuth credentials of a server. |

`add`, `remove`, `login`, and `logout` target `~/.pig/agent/mcp.json` by default, or `.pig/mcp.json` in the current directory with `--local` (`-l`). `add` also takes `--exposure <mode>` (see [Control tool exposure](mcp.md#control-tool-exposure)) and `--description <text>` and does not connect; run `pig mcp list` to verify the server. Project `.pig/mcp.json` files are read only for trusted projects.

## Slash commands (TUI)

Type `/` in PiG's terminal editor to search the commands available in the current session. The dispatcher is exhaustive: every command below is a parity-mirrored upstream command except where noted as `[pig]`.

There is no `/exit` or `/clear` command. Pi has neither, and PiG matches Pi. To leave, use `/quit`. To clear the editor, press the `app.clear` key (`ctrl+c` by default). `/hotkeys` lists the current bindings.

<a id="core"></a>

## Models and settings

| Command | Description |
|---|---|
| `/settings` | Open the settings menu. |
| `/model [provider/model]` | Open the model selector or select a model. |
| `/thinking [level]` | Set the thinking level, or open the selector without a level. |
| `/scoped-models` | Enable/disable models for Ctrl+P cycling. |
| `/login [provider]` | Configure provider authentication. |
| `/logout` | Remove provider authentication. |
| `/llama` | Manage models on a local llama.cpp server. |

## Sessions and context

| Command | Description |
|---|---|
| `/new` | Start a new session in the same cwd. |
| `/resume` | Resume a different session. |
| `/name [name]` | Set the session display name, or show the current name when omitted. |
| `/session` | Show session info and stats. |
| `/tree` | Navigate session tree. |
| `/fork` | Fork from a previous user message. |
| `/clone` | Duplicate session at the current position. |
| `/compact [instructions]` | Manually compact the context, optionally with custom instructions. |
| `/import <path>` | Import and resume a JSONL session, preserving its ID and working directory. |

## Export and share

| Command | Description |
|---|---|
| `/copy` | Copy the last agent message to clipboard. |
| `/export [path]` | Export session (default HTML; specify `.jsonl`). |
| `/share` | Upload an unlisted Session share that expires after 30 days. |
| `/bug [description]` | Write a bug report archive to the current directory and print a prefilled PiG issue link to attach it to. Nothing is uploaded (D62). |

Review a session before exporting or sharing it. Sessions can contain prompts, tool arguments, command output, file contents, and credentials exposed during the conversation.

## Runtime and project

| Command | Description |
|---|---|
| `/trust` | Set the trust decision for the current project. |
| `/mcp` | Manage MCP servers: sign in, reconnect, enable or disable, and change exposure. |
| `/reload` | Reload keybindings, extensions, skills, prompts, themes, and context files. |
| `/reload --explain` | Same plus a placement/cell report. [pig] |
| `/hotkeys` | List keyboard shortcuts. |
| `/changelog` | Show changelog entries. |
| `/quit` | Exit pig. |
| `/sprite [list\|set <id>\|preview [id]\|create]` | Choose the pig the startup header shows, preview a sprite's full art, or design your own with the model (`create`; the picker's last item, "Create your own...", shows how). Registered by the built-in `pig-login` extension, so it is absent with `--no-extensions` or `-builtin:pig-login`. [pig] |

### Piglet composition

| Command | Description |
|---|---|
| `/piglet` | Inspect the Piglet active in this process. |

PiG Standard and other Piglets can add commands through selected extension Resources. Stock PiG does not register `/runner`, `/pig-runner`, or other product commands.

### Parity harness (only when `PIG_PARITY_HARNESS=1`)

`/probe-*` family - internal scenarios used by `test/parity/scenarios/`. Not user-facing.

## Commands added by resources

- Extensions can register commands via `register.commands[]` with their own arguments and completion behavior.
- Each prompt template is available under its template name.
- Skills are available as `/skill:name` when skill commands are enabled.

Use `/reload` after adding or changing a discovered command resource. See [Extensions](extensions.md), [Prompt Templates](prompt-templates.md), and [Skills](skills.md) for loading and naming rules.

## Keyboard shortcuts

| Key | Action |
|---|---|
| `Enter` | Submit message. |
| `Shift+Enter` / `Ctrl+J` | Newline in editor. |
| `Esc` | Cancel the active dialog, compaction, Bash command, or model turn. |
| `Ctrl+C` | Clear the editor; press it again within 500 ms to exit. |
| `Ctrl+D` | Exit on empty editor. |
| `Ctrl+P` / `Shift+Ctrl+P` | Cycle to next/previous scoped model (provider-qualified). |
| `Shift+Tab` | Cycle thinking level on reasoning-capable models. |
| `Tab` | Autocomplete (slash commands, paths, mentions). |
| `Ctrl+L` | Open the model selector. |
| `Ctrl+O` | Expand or collapse tool output. |
| `Ctrl+T` | Show or hide thinking blocks. |
| `Ctrl+G` | Open the current editor buffer in `externalEditor`, `$VISUAL`, `$EDITOR`, Notepad on Windows, or `nano` elsewhere. |

Extensions may install additional shortcuts via `register.shortcuts[]`. The dispatcher rejects duplicates across the host and all loaded extensions.

## Core-vs-extension precedence

Core commands always win. If an extension registers a slash command whose name collides with a built-in, the built-in handler runs and the extension command is suppressed with a diagnostic. The same rule applies to CLI command paths: core paths are dispatched before contributed top-level or nested paths.
