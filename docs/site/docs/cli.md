# Command line

This page lists the `pig` command-line verbs, options, subcommands, and the `pig docs` commands for the embedded reference bundle. [Command line by example](/docs/latest/cli-examples) runs the common ones and shows their output. PiG follows the command line of Pi 1.12.0 ([Pi's command line reference](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/cli.md)). Run `pig --help` or append `--help` to a command for the exact interface of the installed binary. Top-level help also includes options registered by loaded extensions.

```sh
pig [options] [--] [@files...] [messages...]
pig install <source> [options]
pig remove <source> [options]
pig uninstall <source> [options]
pig update [target] [options]
pig list
pig config [options]
pig auth login <provider> [--api-key] [--no-browser]
pig auth logout <provider>
pig auth <check|print-api-key|print-bearer-token> [options]
pig mcp <add|remove|list|login|logout> [options]
```

## Invocation and output

```sh
pig
pig --print "Summarize this repository"
git diff | pig --print "Review this change"
pig --mode json "Inspect this repository" > events.jsonl
```

With terminal stdin and stdout, PiG opens the interactive terminal UI unless `--print`, `--mode json`, or `--mode rpc` selects another interface. When either stream is redirected and neither JSON nor RPC mode is selected, PiG uses print mode. See [CLI integration](/docs/latest/cli-integration) for choosing between interactive, print, JSON, RPC, and Go SDK integration.

| Input | Behavior |
|---|---|
| `message` | Provide an initial prompt |
| `@path` | Include a text file or image in the first prompt |
| Piped stdin | Prepend its contents to the first prompt |
| `--` | Stop option parsing so a prompt can begin with `-` |

PiG resolves `@path` from the current working directory. The working directory also controls project configuration, resource discovery, and session grouping. Text `@path` files are wrapped as `<file name="/absolute/path">\ncontent\n</file>\n` (adding the newline before `</file>` even when the file already ends with a newline, skipping empty files, with the first positional prompt following without an extra separator):

```bash
pig -p @notes.txt "Summarize these notes."
```

`--print` controls whether PiG runs once and exits. `--mode` selects the output interface. `--mode text` does not force one-shot execution when stdin and stdout are terminals; use `--print` for that behavior.

| Option | Behavior |
|---|---|
| `-p`, `--print` | Run the supplied prompts, write the final assistant text to stdout, then exit. When the model stops at its output token limit, PiG prints the partial text, writes `Response was truncated: the model reached its output token limit.` to stderr and exits 1 (Pi 1.2.0 added this; Pi 1.1.0 exited 0 without a warning). |
| `--mode text` | Select text output; still open the terminal UI when stdin and stdout are terminals |
| `--mode json` | Run the supplied prompts, write JSONL events to stdout, then exit. See [JSON event stream](json.md). |
| `--mode rpc` | Read JSONL commands from stdin and write responses and events to stdout until shutdown. See [RPC mode](rpc.md). |
| `--export <file> [output]` | Export a session file to HTML and exit; derive the destination when `output` is omitted |

RPC mode rejects `@file` arguments. JSON and RPC modes reserve stdout for protocol records.

### CLI verbs

| Verb | Purpose |
|---|---|
| `pig` | Start interactive TUI in current directory. |
| `pig --print <prompt>`, `pig -p <prompt>` | One-shot: send prompt, print response, exit. |
| `pig --mode json <prompt>` | One-shot: write JSONL events to stdout, then exit. |
| `pig --mode rpc` | Start the JSONL RPC command loop on stdin/stdout. |
| `pig --version`, `pig -v` | Print the pinned Pi version, exactly as `pi --version` does. `pig version` prints the PiG release and the Pi version in separate fields. |
| `pig version` | Detailed pig/pi/Go/platform/build banner. |
| `pig diagnose` | Print resolved config + binary identity. |

## Models

```sh
pig --model sonnet:high
```

See [Models](/docs/latest/models) for model selection and [Providers](/docs/latest/providers) for credentials.

| Option | Purpose |
|---|---|
| `--provider <name>` | Restrict `--model` lookup to one provider. Requires `--model`. |
| `--model <pattern>` | Select by exact ID or fuzzy ID/name match. Accepts `provider/id` and an optional `:<thinking>` suffix. If several providers match, PiG prefers one with credentials, otherwise it asks for `--provider`. |
| `--api-key <key>` | Use a non-persistent API-key override for this run. Requires a model selected through `--model` or `--models`. Does not choose between providers that offer the same model. |
| `--thinking <level>` | Set the thinking level: `off`, `minimal`, `low`, `medium`, `high`, `xhigh`, or `max`. Overrides a `--model` suffix and clamps to the model's capabilities. |
| `--models <patterns>` | Scope `Ctrl+P` model cycling to comma-separated model patterns (exact IDs, fuzzy matches, case-insensitive globs, and optional `:<thinking>` suffixes). It is not an allowlist. Without `--model`, a new session starts on the saved default model when the scope includes it, and otherwise on the first matching model. |
| `--list-models [search]` | List available models, optionally filtered by a fuzzy search, then exit. |

## Sessions

```sh
pig --continue
```

See [Sessions](/docs/latest/sessions) for resuming, forking, naming, and storing sessions.

| Option | Purpose |
|---|---|
| `-c`, `--continue` | Continue the most recent session for the current directory. |
| `-r`, `--resume` | Open the session selector and resume the chosen session in its working directory. Press Tab to include sessions from other directories. |
| `--session <path\|id>` | Open a session by file path or full/partial ID, and resume it in its working directory. If the ID only matches sessions stored for another directory, PiG offers to fork it into the current directory. |
| `--session-id <id>` | Use the current directory's existing session with the ID, or create it otherwise. IDs accept letters, numbers, `.`, `_`, and `-`. May be combined with `--no-session` for provider cache affinity without disk persistence. |
| `--fork <path\|id>` | Fork a session by file path or full/partial ID into a new session in the current directory. |
| `--session-dir <dir>` | Directory for session storage and lookup. Overrides `PIG_CODING_AGENT_SESSION_DIR` and the `sessionDir` setting. |
| `--agent-dir <dir>` | Config directory for settings, auth, models, resources, and default session storage instead of `~/.pig/agent`. Overrides `PIG_CODING_AGENT_DIR`, is passed to child processes, and works with subcommands such as `pig --agent-dir <dir> install <source>`. |
| `--no-session` | Use an in-memory session that is not persisted. |
| `-n`, `--name <name>` | Set the session display name. |

Constraints:

- Session IDs must start and end with a letter or number.
- `--fork` cannot be combined with `--session`, `--continue`, `--resume`, or `--no-session`.
- `--session-id` cannot be combined with `--session`, `--continue`, or `--resume`. Combine it with `--fork` to choose the new ID.

## Tools

```bash
pig --tools read,grep,find,ls -p "Review the code in src/"
```

The tool options select the tools the model can call for one run. See [Settings](/docs/latest/settings#tools) to change the default selection.

| Option | Effect |
|---|---|
| `--tools`, `-t <list>` | Replace the default selection with a comma-separated allowlist. It applies to built-in, extension, and custom tools. Entries are tool names or patterns where `*` matches any characters. MCP tools are kept unless an entry starts with `mcp__` (see [MCP tools](#mcp-tools)). A list of only `+name` and `-name` entries is not an allowlist: it adds tools to or removes them from the default selection, for example `pig --tools +codemode,-write`. These entries take exact tool names, not patterns, and cannot be mixed with plain names. A tool removed with `-name` stays removed after `/reload`. |
| `--exclude-tools`, `-xt <list>` | Turn off the named tools or patterns after all other selection options, MCP tools included. It applies to built-in, extension, and custom tools. An excluded tool cannot be called. |
| `--no-builtin-tools`, `-nbt` | Turn off the default built-in tools and keep extension and custom tools. |
| `--no-tools`, `-nt` | Start with every built-in, extension, custom, and MCP tool turned off. |

Without these options, PiG enables `read`, `bash`, `edit`, and `write`, unless the `defaultTools` setting changes the set. Extension tools stay enabled. An explicit empty active tool set also stays empty in the system prompt, including after reload.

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

Two built-in extensions add tools that are off by default. `codemode` runs JavaScript that calls the other tools, and `tool_search` finds tools that are not declared to the model. The `mcp` extension turns them on when an MCP server needs them. To enable them yourself, name them in `--tools` or in the `defaultTools` setting, for example `pig --tools read,bash,edit,write,codemode`. See [Codemode and tool search](codemode.md) and [MCP servers](mcp.md).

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

To enable `codemode` for every session, add `"defaultTools": ["+codemode"]` to `~/.pig/agent/settings.json` or `.pig/settings.json`, or pass `pig --tools +codemode` for one run. Enable `tool_search` the same way (`"+tool_search"`).

## Resources

```sh
pig --extension ./review.ts
```

See [Configuration](/docs/latest/configuration) for conventional directories and project trust, [Settings](/docs/latest/settings#resources) for configured paths, and [Packages](/docs/latest/packages) for package sources.

| Option | Purpose |
|---|---|
| `-e`, `--extension <path>` | Load an extension file or directory, or a built-in extension such as `builtin:mcp`. Repeatable. |
| `-ne`, `--no-extensions` | Skip discovered, configured, and built-in extensions; useful for isolating bugs. Explicit `-e` paths still load, so `pig -ne -e builtin:mcp` keeps only the built-in MCP support. |
| `--no-mcp` | Turn off the built-in MCP support for this run: no servers connect, and there are no MCP tools or `/mcp`. Does not affect an extension that replaces the built-in MCP support. |
| `--skill <path>` | Load a Skill file or directory. Repeatable. |
| `-ns`, `--no-skills` | Turn off discovered and configured skill loading. Explicit `--skill` paths still load. |
| `--prompt-template <path>` | Load a prompt template file or directory. Repeatable. |
| `-np`, `--no-prompt-templates` | Turn off discovered and configured prompt template loading. Explicit `--prompt-template` paths still load. |
| `--theme <path>` | Load a theme file or directory. Repeatable. |
| `--use-theme <name[/name]>` | Set the initial interactive theme for this run. |
| `--no-themes` | Turn off discovered and configured theme loading. Explicit `--theme` paths still load. |
| `-nc`, `--no-context-files` | Do not load `AGENTS.md` or `CLAUDE.md` files. |

Resource paths apply only to the current process. PiG resolves local extension, Skill, prompt-template, and theme arguments relative to the launch directory, and leaves package-source and remote-URL arguments unchanged during this step.

## Prompts and process

```sh
pig --append-system-prompt ./instructions.md
```

See [Configuration](/docs/latest/configuration) for saved configuration, [Security](/docs/latest/security#project-trust) for project trust, and [Environment variables](/docs/latest/environment-variables) for process controls.

| Option | Purpose |
|---|---|
| `--system-prompt <text\|path>` | Replace the default system prompt with text or the contents of an existing file. |
| `--append-system-prompt <text\|path>` | Append text or an existing file's contents to the system prompt. Repeatable. |
| `--tui-mode <mode>` | Set the TUI mode for this run: `fullscreen` (default) or `regular`. |
| `--verbose` | Force verbose startup, overriding `quietStartup`. |
| `-a`, `--approve` | Trust project-local files for this run. |
| `-na`, `--no-approve` | Ignore trust-gated project-local files for this run. |
| `--offline` | Turn off startup network operations, including model catalog refreshes, as `PIG_OFFLINE=1` or `PI_OFFLINE=1` does. |
| `-h`, `--help` | Show help, including options registered by loaded extensions, then exit. |
| `-v`, `--version` | Show the pinned Pi version, then exit. |
| `--no-stdin` | Ignore piped stdin. Use it when the process that starts PiG leaves the stdin pipe open and never closes it. Without it, PiG waits for end of input, as Pi does. Pi 1.12.0 has no such option and treats `--no-stdin` as an unknown extension flag (D150, [Pi #10415](https://github.com/earendil-works/pi/issues/10415)). |
| `--pi-shim=pig\|pi\|off` | Choose what runs when an extension or tool starts `pi` (D670). `pig` puts a temporary link to this PiG binary first on the session's `PATH`. `pi` selects an installed upstream Pi and fails if none is available apart from links to this binary. `off` (default) leaves normal command lookup alone. The flag overrides `PIG_PI_SHIM`. Nothing is installed in your shell or home directory. |
| `--listen <path>` | Serve one RPC session per connection on the Unix socket at path; requires `--mode rpc` (D232). Every top-level session has its own extension processes, so no extension process, and none of its module-level state, is shared between connections; child sessions of one connection share cells within that connection's tree (D671) (extensions compiled into the host program run in the server process; see the RPC page). Nobody is authenticated: keep the socket in a directory only you can write; PiG makes it private to you, and on Windows refuses a socket other users can reach. |
| `--listen-share-extensions` | With `--listen`, let the sessions and their child sessions share extension processes (D232). Warning: module-level state (Node module variables, `process.env`, `globalThis`; Go, Rust, Python and Lisp package variables) is then shared between sessions. |
| `--piglet <name\|path>` | Run a named Piglet or the Piglet file at a path. A Piglet Binary lays the selected Piglet over its own, unless it was built with `build.closed: true`, which makes it refuse the option ([Accept overlay Piglets](/docs/latest/piglet-binaries#accept-overlay-piglets)). See [Piglets](/docs/latest/piglets). |

Extensions can register additional long-form options, such as `--plan` from a plan-mode extension. Unknown short options are rejected.

## Package commands

```sh
pig install npm:@scope/package
```

See [Packages](/docs/latest/packages) for source formats, filtering, installation, and project scope.

### Common tasks

| Command | Task |
|---|---|
| `pig install <source> [-l]` | Install a package. |
| `pig list` | List configured packages. |
| `pig remove <source> [-l]` | Remove a package and its settings entry. |
| `pig config [-l] [--approve\|--no-approve]` | Configure which package resources load. |

Add `--local` or `-l` to `install`, `remove`, `uninstall`, or `config` to use project settings instead of global settings. Press Tab in `pig config` to switch global and project scope.

### Update PiG or packages

Bare `pig update` updates the `pig` binary, as `pi update` does.

| Command | Task |
|---|---|
| `pig update` | Update PiG. |
| `pig update --extensions` | Update all installed packages. |
| `pig update <source>` | Update one installed package. |
| `pig update --models` | Refresh model catalogs. |
| `pig update --all` | Update installed packages and then PiG. |

Add `--force` to reinstall PiG even when it is already the latest version.

Aliases and command options:

- `pig uninstall <source>` is an alias for `pig remove <source>`.
- `pig update --self`, `pig update self`, and `pig update pig` are aliases for `pig update`.
- `pig update --extension <source>` is an alias for `pig update <source>`.
- `-a`, `--approve` trusts project-local files for one command; `-na`, `--no-approve` ignores trust-gated project-local files.
- Append `-h` or `--help` to a command for its exact usage and option constraints.

### Custom update command

When a wrapper or another package manager provides PiG, set `PIG_SELF_UPDATE_COMMAND` (or Pi's name, `PI_SELF_UPDATE_COMMAND`) so `pig update` runs its update command:

```sh
export PIG_SELF_UPDATE_COMMAND="mise use -g npm:{packageName}@{version}"
```

`pig update` checks the signed release manifest first and runs the command only when the release is newer (or with `--force`), after printing the release note. `{packageName}`, `{version}` and `{installSpec}` (`{packageName}@{version}`) come from that release. The value is split on whitespace. For arguments with spaces, use the `selfUpdateCommand` setting in `~/.pig/agent/settings.json`, an argv array such as `["nix", "profile", "upgrade", "pig"]`. A project's settings file is never read for it.

The configured command is your explicit choice of the one owner of the update. It replaces PiG's own tier selection (standalone replace, package manager, immutable Piglet Binary, container image) and never falls through to one of them. Without an update source there is no release to fill the placeholders from, so the command does not run. Exit code 0 does not prove an update: `pig update` prints `Updated pig from X to Y` when `pig version` reports Y (from the replaced executable, else from `PATH`), and otherwise warns with the version it found.

## Credential commands

`pig auth login <provider>` logs in to a provider in the terminal and exits without starting a session. It signs in with an account and opens the browser, like `/login <provider>`. Providers without account sign-in ask for an API key. Logging in to Radius also configures the Radius MCP server in `~/.pig/agent/mcp.json` when no global server uses that login yet. It requires an interactive terminal.

| Option | Description |
|---|---|
| `--api-key` | Save an API key instead of signing in with an account; the key is read without echoing it |
| `--no-browser` | Do not open a browser; use another sign-in method such as a device code. Asks when there are several. Not allowed with `--api-key` |

`pig auth logout <provider>` removes credentials stored by `pig auth login` or `/login`, like `/logout`. Environment variables and `models.json` config are unchanged. It exits with status `0` when nothing is stored.

```sh
pig auth login radius
pig auth logout radius
pig auth check --provider openai --json
```

The other `pig auth` commands require `--provider <provider>` or `--model <model>`. See [Providers](/docs/latest/providers) for supported methods.

| Command | Description |
|---|---|
| `pig auth check` | Print `ready`, `not_ready`, or `invalid`; exit with status `0`, `1`, or `2` |
| `pig auth print-api-key` | Print the resolved API key; refuses a provider configured with OAuth |
| `pig auth print-bearer-token` | Print a resolved OAuth bearer token; refuses a provider configured with an API key |

| Option | Applies to | Description |
|---|---|---|
| `--provider <provider>` | All | Resolve credentials for a provider |
| `--model <model>` | All | Resolve credentials from a model; may be combined with `--provider` |
| `--json` | `auth check` | Write the structured result as JSON |
| `--credentials` | `auth check` | Emit the resolved credential when ready |
| `--no-refresh` | `auth check` | Do not refresh expired OAuth credentials (and leave `auth.json` and its directory untouched); refresh is the default |
| `--min-expiry <duration>` | `print-bearer-token` | Require remaining token lifetime using `ms`, `s`, `m`, or `h` (default `30m`), refreshing when less remains |

Credential-printing commands write secrets to stdout. PiG also offers top-level `pig login [provider]` (with `--list [--json]`) and `pig logout [provider]` for built-in and contributed providers.

## MCP commands

These commands work outside a session without loading extensions, so agents can run them through `bash`. See [MCP servers](mcp.md#mcp-commands).

| Command | Description |
|---|---|
| `pig mcp add <server> [options] -- <command> [args...]` | Add or replace a stdio server in `mcp.json`; `--env KEY=VALUE` (repeatable) and `--cwd <dir>` set its environment and working directory |
| `pig mcp add <server> [options] --url <url>` | Add or replace a streamable HTTP server; `--header KEY=VALUE` (repeatable), `--bearer-token-env-var <NAME>` (sends `Authorization: Bearer ${NAME}`), `--oauth-client-id`, `--oauth-client-secret`, `--oauth-callback-port`, `--oauth-client-name`, and `--oauth-client-registration` (`auto`, `cimd`, or `dcr`) configure authentication |
| `pig mcp remove <server> [-l]` | Remove a server from `mcp.json`; stored OAuth credentials are kept |
| `pig mcp list [--json]` | Connect to every enabled server and print its state, tools, and errors; exit with `1` when a config entry is invalid or an enabled server is not connected |
| `pig mcp login <server> [-l] [--timeout <seconds>]` | Sign in to an OAuth server: open the authorization page and wait for the browser; a terminal also accepts the pasted redirect URL. `--timeout` limits the whole sign-in, including requests to the authorization server (default 300 seconds). `-l` requires the server to be defined in the project's `.pig/mcp.json` |
| `pig mcp logout <server> [-l]` | Delete the stored OAuth credentials of a server |

`add` and `remove` change `~/.pig/agent/mcp.json`, or `.pig/mcp.json` in the current directory with `--local` (`-l`). `add` also takes `--exposure <mode>` (see [Exposure](mcp.md#control-tool-exposure)) and `--description <text>` and does not connect; run `pig mcp list` to check the server. Project `.pig/mcp.json` files are only read for projects that are already trusted.

## Generic subcommands

Product distributions may contribute additional top-level or nested command paths. Core command paths always win; use `pig --help` and the product's focused docs for contributed commands.

| Subcommand | Purpose |
|---|---|
| `pig login [provider]` | Authenticate a built-in or contributed target. Built-ins use `auth.json`; contributed providers may own their credential store. |
| `pig login --list [--json]` | List generic built-in and contributed authentication targets without reading credentials. |
| `pig logout [provider]` | Remove credentials through the same provider/store used by login and TUI `/logout`. |
| `pig install <path> --validate-only [--json]` | Validate without installing; emits structured diagnostics. |
| `pig install --validate-only [--json]` | With no source, check that every configured local Package path resolves; exit 1 and name each missing one (D216). |
| `pig install --validate-only --set "<p1>,<p2>"` | Validate a piglet-style extension set. |
| `pig extension init <path> [--name <matching-name>] [--lang go\|python\|rust\|lisp] [--login] [--isolated] [--force] [--json]` | Scaffold an extension that resolves the staged SDK offline (Go default). `--login` scaffolds a Go login factory with standard PiG art. |
| `pig extension upgrade [<name\|path>...] [--all] [--dry-run] [--summary]` | Rewrite Go extensions written for an older SDK with the SDK's tested rules: back up, show a diff, rebuild, report per extension (D109). See [Upgrade a Go extension](extensions.md#upgrade-a-go-extension-written-for-an-older-sdk). |
| `pig extension preview-login <path>` | Start exactly one extension and render the login set during `session_start`; no model session starts. |
| `pig extensions cache stats [--json]` | Inspect extension and runtime-cell cache classifications without changing use metadata. |
| `pig extensions cache prune [--retention <duration>] [--max-size <bytes>] [--failures] [--dry-run] [--json]` | Remove eligible inactive cache entries. Hard roots always remain. `--failures` also removes recorded build failures, so the next start compiles those extensions again. |
| `pig piglet prune [--keep <n>] [--max-size <size>] [--dry-run]` | Remove old built Piglet Binaries, keeping the newest `n` of each Piglet and target (default 2). Pulled installs always remain. |
| `pig reload` | Stage the embedded extension SDKs and drop extension builds an older SDK produced. |
| `pig package list [--json]` | Inspect configured Package state without starting runtimes. |
| `pig package validate <dir> [--json]` | Validate ordinary Package source and Resource membership without installing. |
| `pig package publish [<dir>] --to npm [--yes] [--tag <dist-tag>] [--access public\|restricted] [--otp <code>]` | Optional sugar over `npm publish` for a Package: validate it, check the catalog fields and that `name@version` is free, show npm's dry run, and publish only with `--yes`. PiG never handles an npm token. |
| `pig status [--json]` | Side-effect-free Package/Resource/Piglet health and canonical path overview; invalid state exits non-zero. It shows the project trust decision, marks resources that a run ignores (`ignored: untrusted` or `ignored: piglet-discovery`), and gives a skill or theme that the loader rejects a `health` text and `enabled: false`. |
| `pig piglet list\|show\|validate\|schema\|add\|pull\|update\|publish\|remove\|prune\|build\|keygen\|verify\|tree\|lineage\|trust` | Current Piglet source, signed release distribution, inspection, build, and Binary-signing surface (D18). Owned verbs use full words. |
| `pig piglet build <name> --format script --out <path\|->` | Write an explicit source-bound entry script: a POSIX shell script, or a cmd.exe batch file on Windows (D69). Creates no PiG state or records. |
| `pig piglet build <name> --format binary --out <path> [--sign-key <private-key>]` | Build a Piglet Binary and managed v1 resolution/Binary records. The optional Ed25519 signature is checked before command dispatch. |
| `pig piglet keygen <private-key>` | Create an Ed25519 private key and `<private-key>.pub` without replacing existing files. |
| `pig piglet publish <name\|path> --to github --repo <owner/repo> --sign-key <key> [--targets os/arch,...] [--artifacts <dir>] [--tag-prefix <name>/] [--dry-run\|--yes]` | Publish signed per-target Piglet Binaries, `SHA256SUMS`, and a signed release index as one GitHub Release. Dry run until `--yes`. See [Piglet Binaries](/docs/latest/piglet-binaries#publish-to-github-releases). |
| `pig piglet publish <name\|path> --to npm [--yes] [--tag <dist-tag>] [--access public\|restricted] [--otp <code>] [--npm-name <name>] [--package-map <alias>=<ref>] [--binaries github:<owner/repo>\|--no-binaries]` | Publish Piglet source to npm so `pig piglet add npm:<name>` installs it. Local Packages become `npm:` references. Dry run until `--yes`; refuses an existing `name@version`; PiG never handles an npm token. See `pig docs show publishing`. |
| `pig piglet verify <binary> [--source <name\|path>] [--workspace <dir>]` | Verify a Piglet Binary signature offline without running it. An unsigned Binary reports unsigned and exits non-zero. With `--source`, also bake that source as the build does and fail when the Binary records a different source or Piglet digest. `--workspace` names the workspace the build used (default: the current directory). |
| `pig piglet tree [name] [--depth <n>] [--json]` | Show the installed Piglets arranged by `extends`; `*` marks the selected one and `[installed]` one with a built Binary. |
| `pig piglet lineage <name\|path\|binary> [--source <name\|path>] [--json]` | Show an `extends` chain root first with what each link adds, removes or alters, or a signed Binary's recorded identity. Reads local files only. |
| `pig piglet trust [list\|add\|revoke\|require]` | Manage trusted and revoked signer keys and the required-signature policy. |
| `pig piglet build <name> --format image ...` | Reserved Piglet Image shape. It fails with `Piglet Image build is not implemented`. |
| `pig setup [status\|go\|container]` | Show the toolchains that extensions and Piglet builds use (default), install a verified Go toolchain under `$PIG_HOME/toolchains/go`, or show how to install a container runtime. |
| `pig verify [--json] [--checksums <file>] [--provenance] [--packages] [path...]` | Verify this binary, downloaded files, Piglet files, Packages, and extension directories by SHA-256 digest. Piglet Binary signatures are checked offline against the local trust policy. |
| `pig docs [sync\|path\|list\|show <name>]` | Materialize and read the documentation bundled with Stock PiG. |

`pig install` accepts one source. Missing sources and unknown options show the ordinary single-source usage, except that `--validate-only` with no source checks the configured local Packages (D216). Use `pig install --help` for the separate multi-source `--validate-only` forms (D28).

## `pig docs`

Stock PiG materializes its reference docs under `~/.pig/docs/` so the coding agent can read the API implemented by the running binary.

```
pig docs              # sync + summary (default)
pig docs sync         # force re-sync
pig docs path         # write the bundle if missing, print its directory
pig docs list         # list available files
pig docs show <name>  # print one doc to stdout
```

Each build writes its bundle to its own directory, `~/.pig/docs/bundle-<hash>/`, named by the content hash of its pages. Two PiG builds that share a config root (two installed versions, or Stock PiG beside a Piglet Binary) each keep their own bundle, so neither rewrites the other's docs and a running session's docs never change. A sync keeps the four most recently used bundles and removes older ones. Pages an older PiG wrote directly in `~/.pig/docs/` stay for that version. PiG writes the bundle before anything other than PiG can read it: before the first tool call, before an extension starts, at interactive and RPC start, and for `pig docs path`. A print or JSON run that calls no tool and starts no extension writes nothing. When the bundle is already there, a start reads one marker file.

When the config root cannot be written and holds no bundle of the running build, startup writes nothing and prints nothing (D157). The system prompt then has no docs section, and no other text names a docs page, because Pi's docs always exist and PiG does not name files that are not there (D22). `pig docs show` still prints the embedded pages. To give a read-only image its docs, run `pig docs sync` while the config root is still writable. `pig diagnose` reports a read-only config root and what PiG does not write there.
