### Changed

- Node extensions hosted in one process can share a request for consecutive `before_agent_start`, `tool_call`, and `turn_end` handlers. Each handler still runs in order.

### Fixed

- After a packed handler waits, the next handler sees the latest session state. A shared process exit without an identified cause no longer blames the first extension in the request. <!-- fix: c3c3a846a9 --> <!-- cause: Shared dispatch kept the earlier state across a wait and associated the lead member with an unattributed exit. --> <!-- tests: TestCellSegmentInputReadsStateChangedDuringAWait, TestCellSegmentInputCrashBlamesNoOtherMember, TestPackedTurnHooksMatchIsolated -->
