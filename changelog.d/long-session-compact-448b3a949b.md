### Fixed
- Page `session_before_compact` `branchEntries` over `compaction.branchPage` and add uniform lazy registration across all SDKs so compaction on large sessions no longer exceeds the 128 MiB IPC frame limit. <!-- fix: 448b3a949b --> <!-- cause: session_before_compact previously serialized all branch entries into a single IPC request frame --> <!-- tests: TestSessionBeforeCompactLargeBranchDispatchesUnderMaxFrameSize, TestOnSessionBeforeCompactLazyTransfersZeroPagesWhenUntouched -->

### Changed
- Reduce memory and rendering overhead on large persisted sessions via lazy compaction indexing, bounded JSONL line buffers, faster tree flattening, and preserved Kitty image caches.
