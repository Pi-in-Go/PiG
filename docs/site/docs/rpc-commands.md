# RPC commands

This page lists the commands an RPC client writes to PiG on standard input, with example records and their responses. [RPC mode](/docs/latest/rpc) describes how to start the process and frame records. Shared message values use the shapes in [Message types](/docs/latest/message-types). The commands are those of Pi 1.12.0's `RpcCommand` union ([Pi's RPC command reference](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/rpc-commands.md)), plus `get_extensions` (D101).

## Supported commands

| Command | Required fields | Purpose |
|---|---|---|
| `prompt` | `message` | Accept a prompt, queue it with `streamingBehavior`, or run a registered extension command. |
| `steer` | `message` | Queue a steering message in the active turn. |
| `follow_up` | `message` | Queue a message after the active turn settles. |
| `abort` | none | Cancel the current prompt and wait for it to settle. |
| `clear_queue` | none | Remove queued steering and follow-up messages and return their text. |
| `new_session` | optional `parentSession` | Replace the active Session with a fresh Session. |
| `get_commands` | none | List extension, prompt-template, and Skill commands. |
| `get_extensions` | none | List the resolved paths of the loaded extensions. |
| `get_state` | none | Read current Session, queue, and model state. |
| `set_model` | `provider`, `modelId` | Select an available model. |
| `cycle_model` | none | Select the next available or scoped model. |
| `get_available_models` | none | List available full model records. |
| `set_thinking_level` | `level` | Set the effective thinking level. |
| `cycle_thinking_level` | none | Select the next supported level. |
| `get_available_thinking_levels` | none | List levels supported by the current model. |
| `set_steering_mode` | `mode` | Set and persist `all` or `one-at-a-time`. |
| `set_follow_up_mode` | `mode` | Set and persist `all` or `one-at-a-time`. |
| `compact` | none | Run manual compaction and return its result. |
| `set_auto_compaction` | `enabled` | Persist automatic-compaction state. |
| `set_auto_retry` | `enabled` | Set automatic retry for this Session. |
| `abort_retry` | none | Cancel the active retry delay. |
| `bash` | `command` | Run a shell command and stream output records. |
| `abort_bash` | none | Cancel active RPC Bash commands. |
| `get_session_stats` | none | Read Session statistics. |
| `export_html` | none | Export the Session to HTML. |
| `switch_session` | `sessionPath` | Replace the active Session from a file. |
| `fork` | `entryId` | Fork before a user message and return its text. |
| `clone` | none | Clone at the active leaf and switch to the clone. |
| `get_fork_messages` | none | List user messages that can identify a fork point. |
| `get_entries` | optional `since` | Read Session entries after an entry ID. |
| `get_tree` | none | Read the Session entry tree and active leaf. |
| `get_last_assistant_text` | none | Read the last assistant text, when present. Messages without text from an aborted or failed turn, or that only call tools, are skipped. |
| `set_session_name` | `name` | Set the current Session name. |
| `get_messages` | none | Read current Agent messages. |

Unknown command types return `success:false`.

## Prompting

### prompt

Send a user prompt to the Agent. PiG acknowledges the prompt after extension input handling and model authentication preflight succeed. Events continue streaming asynchronously after acceptance.

```json
{"id":"prompt-1","type":"prompt","message":"Find the test entry points"}
```

With optional images (`ImageContent` format):

```json
{"type":"prompt","message":"What's in this image?","images":[{"type":"image","data":"base64-encoded-data","mimeType":"image/png"}]}
```

**During streaming**: If the Agent is already running, set `streamingBehavior` to `"steer"` or `"followUp"`:

```json
{"type":"prompt","message":"New instruction","streamingBehavior":"steer"}
```

- `"steer"`: Queue the message while the Agent is running. It is delivered after the current assistant turn finishes executing its tool calls, before the next model call.
- `"followUp"`: Wait until the Agent finishes. The message is delivered only when the Agent stops.

PiG rejects a second prompt without `streamingBehavior` while a run is active. The Agent counts as running from the moment PiG accepts a prompt, including while extension `before_agent_start` handlers run. A prompt with `streamingBehavior` sent in that time joins the starting run, and an `abort` stops the run as soon as it starts.

**Extension commands**: A registered extension command such as `/review strict` runs immediately through `prompt`, even during streaming. Prompt templates and skills (`/skill:<name>`) expand before sending or queueing.

Response:

```json
{"id":"prompt-1","type":"response","command":"prompt","success":true,"data":{"disposition":"started"}}
```

`data.disposition` is `"handled"` when an extension command or input handler consumed the prompt, `"queued"` when PiG queued it during a run, or `"started"` when PiG accepted it to start a run. `success: true` means the prompt was accepted, queued, or handled; later provider or tool failures arrive through the event stream, not as a second `response`.

<a id="steer-and-follow-up"></a>

### steer

Queue a steering message while the Agent is running. It is delivered after the current assistant turn finishes executing its tool calls, before the next model call. Skill commands and prompt templates expand; extension commands are not allowed (use `prompt` instead).

```json
{"type":"steer","message":"Stop and inspect the parser first."}
```

Optional `images` uses the same `ImageContent` format as `prompt`.

Response:

```json
{"type":"response","command":"steer","success":true,"data":{"disposition":"queued"}}
```

`data.disposition` is `"handled"` if an input handler consumed the message, or `"queued"` if PiG queued it. See [`set_steering_mode`](#set_steering_mode).

### follow_up

Queue a follow-up message to run after the active turn settles, once no tool calls or steering messages remain. Skill commands and prompt templates expand; extension commands are not allowed (use `prompt` instead).

```json
{"type":"follow_up","message":"Then update the documentation."}
```

Optional `images` uses the same `ImageContent` format as `prompt`.

Response:

```json
{"type":"response","command":"follow_up","success":true,"data":{"disposition":"queued"}}
```

`data.disposition` has the same `"handled"` or `"queued"` meaning as `steer`. `queue_update` events report both queues when a message enters or leaves them. See [`set_follow_up_mode`](#set_follow_up_mode).

### abort

Cancel the current prompt and wait for the Session to become idle before responding.

```json
{"id":"abort-1","type":"abort"}
```

Response:

```json
{"id":"abort-1","type":"response","command":"abort","success":true}
```

### clear_queue

Remove every queued steering and follow-up message and return their text. PiG writes a `queue_update` event with both queues empty, then the response. Queued extension custom messages stay queued because the response cannot return them; Pi 1.12.0 discards them (D135, [Pi #9886](https://github.com/earendil-works/pi/issues/9886)).

```json
{"id":"clear-1","type":"clear_queue"}
```

Response:

```json
{"id":"clear-1","type":"response","command":"clear_queue","success":true,"data":{"steering":["Stop and inspect the parser first."],"followUp":["Then update the documentation."]}}
```

To implement interactive Esc behavior, send `clear_queue` before `abort`, then restore the returned text in the client editor. `abort` continues queued messages when they remain in the Session.

### new_session

Start a fresh Session, optionally recording `parentSession`. Can be cancelled by a `session_before_switch` extension handler.

```json
{"type":"new_session","parentSession":"/optional/parent.jsonl"}
```

Response:

```json
{"type":"response","command":"new_session","success":true,"data":{"cancelled":false}}
```

If an extension cancelled the replacement, `data.cancelled` is `true`. When standard input ends while a replacement is still running, PiG finishes it and writes its response before exiting (D146).

## State

### get_state

Get current Session, queue, and model state.

```json
{"id":"state-1","type":"get_state"}
```

Response:

```json
{
  "id": "state-1",
  "type": "response",
  "command": "get_state",
  "success": true,
  "data": {
    "model": {"...": "..."},
    "thinkingLevel": "medium",
    "isStreaming": false,
    "isCompacting": false,
    "steeringMode": "all",
    "followUpMode": "one-at-a-time",
    "sessionFile": "/path/to/session.jsonl",
    "sessionId": "abc123",
    "sessionName": "my-feature-work",
    "autoCompactionEnabled": true,
    "messageCount": 5,
    "pendingMessageCount": 0
  }
}
```

`model` is a full [Model](#model-object) object, or Pi's `unknown` model record when no model is selected. `sessionFile` and `sessionName` are omitted when unset.

### get_messages

Get all messages in the current conversation.

```json
{"type":"get_messages"}
```

Response:

```json
{"type":"response","command":"get_messages","success":true,"data":{"messages":[...]}}
```

Messages are `AgentMessage` objects (see [Message types](/docs/latest/message-types)).

<a id="select-a-model"></a>

## Model

### set_model

Switch to a specific available model.

```json
{"id":"model-1","type":"set_model","provider":"openai","modelId":"gpt-5"}
```

A successful response contains the full selected [Model](#model-object) object in `data`. PiG applies the model after its authentication check, as Pi's awaited `setModel` does, so a `cycle_model` in the same input batch cycles from the previous model and answers first.

### cycle_model

Cycle to the next available or scoped model. Returns `data: null` if only one model is available.

```json
{"type":"cycle_model"}
```

Response:

```json
{"type":"response","command":"cycle_model","success":true,"data":{"model":{"...":"..."},"thinkingLevel":"medium","isScoped":false}}
```

### get_available_models

List all configured models as an array of full [Model](#model-object) objects.

```json
{"id":"models-1","type":"get_available_models"}
```

Response:

```json
{"id":"models-1","type":"response","command":"get_available_models","success":true,"data":{"models":[...]}}
```

<a id="thinking-level"></a>

## Thinking

### set_thinking_level

Set the reasoning/thinking level for models that support it.

```json
{"type":"set_thinking_level","level":"high"}
```

Accepted values are `"off"`, `"minimal"`, `"low"`, `"medium"`, `"high"`, `"xhigh"`, and `"max"`. `"xhigh"` and `"max"` are exposed only when supported by the selected model; model capabilities can clamp the effective level.

Response:

```json
{"type":"response","command":"set_thinking_level","success":true}
```

### cycle_thinking_level

Cycle through available thinking levels. Returns `data: null` if the model does not support thinking.

```json
{"type":"cycle_thinking_level"}
```

Response:

```json
{"type":"response","command":"cycle_thinking_level","success":true,"data":{"level":"high"}}
```

### get_available_thinking_levels

List the thinking levels supported by the current model. Returns `["off"]` for a model without reasoning support.

```json
{"type":"get_available_thinking_levels"}
```

Response:

```json
{"type":"response","command":"get_available_thinking_levels","success":true,"data":{"levels":["off","minimal","low","medium","high"]}}
```

## Queue modes

### set_steering_mode

Set and persist how steering messages (from `steer`) are delivered: `"all"` (deliver all after the current assistant turn's tool calls) or `"one-at-a-time"` (default, one per completed turn). A failed settings save returns an error response in PiG (D633).

```json
{"type":"set_steering_mode","mode":"one-at-a-time"}
```

Response:

```json
{"type":"response","command":"set_steering_mode","success":true}
```

### set_follow_up_mode

Set and persist how follow-up messages (from `follow_up`) are delivered: `"all"` (deliver all when the Agent finishes) or `"one-at-a-time"` (default, one per Agent completion).

```json
{"type":"set_follow_up_mode","mode":"one-at-a-time"}
```

Response:

```json
{"type":"response","command":"set_follow_up_mode","success":true}
```

<a id="compaction-and-retry"></a>

## Compaction

### compact

Manually compact conversation context to reduce token usage. `customInstructions` is optional.

```json
{"id":"compact-1","type":"compact","customInstructions":"Keep file names and unresolved errors."}
```

The response arrives after compaction finishes:

```json
{
  "id": "compact-1",
  "type": "response",
  "command": "compact",
  "success": true,
  "data": {
    "summary": "Summary of conversation...",
    "firstKeptEntryId": "abc123",
    "tokensBefore": 150000,
    "estimatedTokensAfter": 32000,
    "usage": {
      "input": 32000,
      "output": 1200,
      "cacheRead": 0,
      "cacheWrite": 0,
      "totalTokens": 33200,
      "cost": {"input": 0.01, "output": 0.02, "cacheRead": 0, "cacheWrite": 0, "total": 0.03}
    },
    "details": {}
  }
}
```

`estimatedTokensAfter` is a heuristic estimate over the rebuilt message context immediately after compaction, not a provider-exact token count. `usage` and `details` are optional and may be omitted by custom compaction handlers. A compaction failure returns `success: false`. Several `compact` commands of one input batch run one after another (D147); see [RPC mode](/docs/latest/rpc#framing).

### set_auto_compaction

Enable or disable automatic compaction when context approaches the limit.

```json
{"type":"set_auto_compaction","enabled":true}
```

Response:

```json
{"type":"response","command":"set_auto_compaction","success":true}
```

## Retry

### set_auto_retry

Enable or disable automatic retry on transient errors (overloaded, rate limit, 5xx) for the current Session.

```json
{"type":"set_auto_retry","enabled":true}
```

Response:

```json
{"type":"response","command":"set_auto_retry","success":true}
```

### abort_retry

Cancel an in-progress retry delay and stop retrying.

```json
{"type":"abort_retry"}
```

Response:

```json
{"type":"response","command":"abort_retry","success":true}
```

## Bash

### bash

Execute a shell command and record its output in the Session. Output streams as `bash_execution_update` events while the command runs (repeating the command's `id` when given); the response contains the final result. PiG removes each ANSI color code from the output whole, including when split across two output chunks.

```json
{"id":"bash-1","type":"bash","command":"go test ./...","excludeFromContext":false}
```

Set `excludeFromContext` to `true` to store the output in the Session without sending it to the model on the next prompt.

Response:

```json
{
  "id": "bash-1",
  "type": "response",
  "command": "bash",
  "success": true,
  "data": {
    "output": "ok  \tgithub.com/example/pkg\t0.12s\n",
    "exitCode": 0,
    "cancelled": false,
    "truncated": false
  }
}
```

When output is truncated, `data` includes `fullOutputPath`, or `fullOutputError` when the full output could not be saved.

**How bash results reach the model:** `bash` runs immediately and stores a `BashExecutionMessage` in the Session. On the next `prompt`, unless `excludeFromContext` is `true`, PiG includes it as a user message formatted with the command and output block (``Ran `<command>` `` followed by fenced output). Multiple `bash` commands can run before a prompt; each included result reaches the model on that next prompt.

### abort_bash

Cancel active RPC Bash commands.

```json
{"type":"abort_bash"}
```

Response:

```json
{"type":"response","command":"abort_bash","success":true}
```

<a id="session-data"></a>

## Session

### get_session_stats

Get token usage, cost statistics, and current context window usage.

```json
{"type":"get_session_stats"}
```

Response:

```json
{
  "type": "response",
  "command": "get_session_stats",
  "success": true,
  "data": {
    "sessionFile": "/path/to/session.jsonl",
    "sessionId": "abc123",
    "userMessages": 5,
    "assistantMessages": 5,
    "toolCalls": 12,
    "toolResults": 12,
    "totalMessages": 22,
    "tokens": {
      "input": 50000,
      "output": 10000,
      "cacheRead": 40000,
      "cacheWrite": 5000,
      "total": 105000
    },
    "cost": 0.45,
    "contextUsage": {
      "tokens": 60000,
      "contextWindow": 200000,
      "percent": 30
    }
  }
}
```

`tokens` and `cost` include assistant messages, tool-reported usage, and compaction or branch-summary generation across the full Session. `contextUsage` is omitted when no model or context window is available; its `tokens` and `percent` fields are `null` immediately after compaction until a post-compaction assistant response reports usage.

<a id="session-replacement-and-export"></a>

### export_html

Export the current persisted Session to HTML. Omit `outputPath` to use the default export path.

```json
{"type":"export_html","outputPath":"/tmp/session.html"}
```

Response:

```json
{"type":"response","command":"export_html","success":true,"data":{"path":"/tmp/session.html"}}
```

### switch_session

Load a different Session file. Can be cancelled by a `session_before_switch` extension handler.

```json
{"type":"switch_session","sessionPath":"/path/to/session.jsonl"}
```

Response:

```json
{"type":"response","command":"switch_session","success":true,"data":{"cancelled":false}}
```

PiG keeps the startup project Resources when the target Session uses a different working directory. Direct RPC Bash uses the target working directory; built-in tools, project settings, context files, prompts, skills, themes, and the system prompt still use the startup project (D61). When standard input ends while a replacement is still running, PiG finishes it and writes its response before exiting (D146).

### fork

Fork before a previous user message on the active branch. Can be cancelled by a `session_before_fork` extension handler.

```json
{"type":"fork","entryId":"a1b2c3d4"}
```

Response:

```json
{"type":"response","command":"fork","success":true,"data":{"text":"The original prompt text...","cancelled":false}}
```

### clone

Duplicate the active branch into a new Session at the current leaf. Can be cancelled by a `session_before_fork` extension handler.

```json
{"type":"clone"}
```

Response:

```json
{"type":"response","command":"clone","success":true,"data":{"cancelled":false}}
```

### get_fork_messages

List user messages available as fork points.

```json
{"type":"get_fork_messages"}
```

Response:

```json
{"type":"response","command":"get_fork_messages","success":true,"data":{"messages":[{"entryId":"abc123","text":"First prompt..."}]}}
```

### get_entries

Get Session entries in append order (excluding the session header). Pass `since` with the last entry ID you saw to return only entries strictly after it. Unlike `get_messages`, this includes pre-compaction history and abandoned branches.

```json
{"type":"get_entries","since":"a1b2c3d4"}
```

Response:

```json
{"type":"response","command":"get_entries","success":true,"data":{"entries":[...],"leafId":"def456"}}
```

`leafId` is the current leaf entry ID (`null` for an empty Session). An unknown `since` ID returns `success: false`.

### get_tree

Get the Session as a tree of entries (`{entry, children, label?, labelTimestamp?}`) and the active `leafId`.

```json
{"type":"get_tree"}
```

Response:

```json
{"type":"response","command":"get_tree","success":true,"data":{"tree":[{"entry":{"type":"message","id":"abc123","parentId":null,"...":"..."},"children":[]}],"leafId":"abc123"}}
```

### get_last_assistant_text

Get the text content of the last assistant message. Messages without text from an aborted or failed turn, or that only call tools, are skipped.

```json
{"type":"get_last_assistant_text"}
```

Response:

```json
{"type":"response","command":"get_last_assistant_text","success":true,"data":{"text":"The assistant's response..."}}
```

When no assistant text exists, `data` is an empty object (`{}`).

### set_session_name

Set a display name for the current Session. PiG writes `session_info_changed` before the success response.

```json
{"id":"name-1","type":"set_session_name","name":"Review authentication"}
```

Response:

```json
{"id":"name-1","type":"response","command":"set_session_name","success":true}
```

The current name is returned by `get_state` in `sessionName`. Pass `--name <name>` or `-n <name>` when starting `pig --mode rpc` to set the initial name.

An extension can also change Session metadata: `appendEntry` persists a custom entry and then writes `entry_appended`, and `setSessionName` writes `session_info_changed` (an empty name clears it and omits `name`).

<a id="command-catalogue"></a>

## Discoverable commands

### get_commands

List available extension commands, prompt templates, and skills. Run one through `prompt` by prefixing its name with `/`.

```json
{"type":"get_commands"}
```

Response:

```json
{
  "type": "response",
  "command": "get_commands",
  "success": true,
  "data": {
    "commands": [
      {
        "name": "fix-tests",
        "description": "Fix failing tests",
        "source": "prompt",
        "sourceInfo": {
          "path": "/home/user/myproject/.pig/agent/prompts/fix-tests.md",
          "source": "local",
          "scope": "project",
          "origin": "top-level"
        }
      }
    ]
  }
}
```

Each result contains:

- `name`: command name (invoke as `/name`);
- optional `description`;
- `source`: `"extension"`, `"prompt"`, or `"skill"` (skill names are prefixed with `skill:`);
- `sourceInfo` with `path`, `source` (`"local"`, `"auto"`, `"cli"`, etc.), `scope` (`"user"`, `"project"`, or `"temporary"`), `origin` (`"top-level"` or `"package"`), and optional `baseDir`.

Built-in interactive slash commands (`/settings`, `/hotkeys`, etc.) are not included and are not RPC commands.

## Loaded extensions

```json
{"type":"get_extensions"}
```

The result is `{"paths":[...]}`: the resolved path of each loaded extension in load order, hidden extensions included. PiG's built-in extensions appear as `builtin:<name>`. Pi's RPC protocol has no such command. Pi exposes the same list to in-process callers as `session.extensionRunner.getExtensionPaths()`, which its evaluation harness uses to reject unexpected extensions (D101).

## Model object

Model commands (`get_state`, `set_model`, `cycle_model`, `get_available_models`) return the full configured model definition. Costs are in US dollars per million tokens.

```json
{
  "id": "claude-sonnet-4-20250514",
  "name": "Claude Sonnet 4",
  "api": "anthropic-messages",
  "provider": "anthropic",
  "baseUrl": "https://api.anthropic.com",
  "reasoning": true,
  "input": ["text", "image"],
  "contextWindow": 200000,
  "maxTokens": 16384,
  "cost": {
    "input": 3.0,
    "output": 15.0,
    "cacheRead": 0.3,
    "cacheWrite": 3.75
  }
}
```

For model configuration, see [Configure a compatible endpoint](/docs/latest/models#configure-a-compatible-endpoint).

