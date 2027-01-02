### Added

- Add `grok-5-beta` to the `xai` provider catalog (`https://api.grok.com/v1`, 576,000-token context, 128,000 output tokens, tiered pricing above 255,999 input tokens, `low`/`medium`/`high`/`max` reasoning) and bump the upstream Pi pin to `1.12.0+dda8e30b`.

### Changed

- Reduce streaming assistant TUI allocations (`tui/assistant_message_block.go`) and message-history transform allocations (`ai/transform_messages.go`, `ai/tool_flow.go`).

### Fixed

- Extension subprocess host: wait for `setImmediate` callbacks scheduled by an `input` handler invoked during a `tool_call` turn before delivering `tool_result` <!-- fix: 29b90eda1c --> <!-- cause: awaitEventLoopTurn only took one event-loop turn, so an input handler triggered during that turn raced its setImmediate callback against tool_result --> <!-- tests: TestEventLoopTurnWaitsForAnInputHandlersImmediate, TestPrintMidRunInputCallbackRunsBeforeTheRunsNextEvent -->
- Chord plugin watcher: recover from `fsnotify` queue overflow (`ErrEventOverflow` / Windows `ERROR_NOTIFY_ENUM_DIR`) by re-arming directory watches and running a full rescan instead of shutting down the watcher <!-- fix: 29b90eda1c --> <!-- cause: plugins_watcher treated fsnotify overflow errors as fatal and exited the watch loop --> <!-- tests: TestALostEventNoticeKeepsWatchingAndMarksWhatChanged -->
