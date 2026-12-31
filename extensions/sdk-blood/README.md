# PiG Bloodlang Extension SDK (`extensions/sdk-blood`)

First-class Bloodlang (`v0.0.28`) SDK for building PiG subprocess extensions over the standard `AF_UNIX` length-prefixed JSON wire (`coding/extension/host/subprocess/protocol.go`).

## Features

- **Exact `protocol.go` wire compatibility**: 4-byte big-endian `u32` length prefix + JSON `Envelope` (`MaxFrameSize = 128 MiB`) over `PIG_EXT_SOCKET`.
- **Reusable `std.bytes.Bytes` framing buffers**: `FrameBuffer` reuses `tx` and `rx` allocations across frames.
- **Handshake & dispatch**: `register` / `ready`, `tool_call` -> `ToolResult`, lifecycle `event` (`on`), slash `command`, heartbeat `ping` / `pong`, and graceful `shutdown`.
- **Omit-means-retain `state_update` deltas (`#756`)**: `StateReplica` merges partial `state_update` notifications while retaining omitted keys (`commands`, `systemPromptOptions`, etc.) and incrementally appending `session.entriesAppended`.
- **Lazy compaction branch paging (`#726`)**: `CompactionBranchPager` reads `_pigBranchEntriesToken` on `session_before_compact` and pages `compaction.branchPage` only when requested.
- **Host calls**: `ctx.get_state()`, `ctx.ui_notify(msg, level)`, `ctx.log(msg)`, and generic `ctx.call(method, args_json)`.

## Quick Start

Add `pig_sdk` in a Blood workspace (`workspace.blood` listing both your extension and `sdk-blood`, or a `.Git` dependency) and reference it in your extension's `package.blood`:

```blood
// workspace.blood
Workspace { members: ["my-ext", "sdk-blood"] }

// my-ext/package.blood
Package {
    name: "my_ext"
    version: "0.1.0"
    entry: "my_ext.main"
    deps: [
        Dep { name: "pig_sdk", source: .Path { path: "../sdk-blood" } }
    ]
}
```

Implement `main`:

```blood
namespace my_ext

pub fn main() fails { pig_sdk.SdkError } {
    provide { std.sys.Host, std.tasks.PoolTasks } {
        let ext = pig_sdk.Extension.new("my-ext", "0.1.0")
        ext.tool("hello", "Say hello", pig_sdk.empty_schema())
        let _ = ext.on("session_start")

        ext.run({ (mut ctx: pig_sdk.Context, req: pig_sdk.RequestPayload) -> std.Result<pig_sdk.ResponsePayload, pig_sdk.SdkError> =>
            try {
                if req.method == pig_sdk.METHOD_TOOL_CALL && req.tool == "hello" {
                    ctx.ui_notify("hello called", "info")?
                    pig_sdk.ResponsePayload.tool_result(pig_sdk.ToolResult.text("Hello from Blood!"))
                } else {
                    pig_sdk.ResponsePayload.empty()
                }
            }
        })?
    }
}
```

## Testing

```sh
blood test
```
