### Changed
- Reduced subprocess extension `message_update` dispatch CPU by 2.2x–9.9x and heap allocations by 57%–80% by eliminating reflection and per-chunk state/delta allocations (#429).

### Fixed
- Cleared per-extension `stateScratch` after `entryCursor` bookkeeping in `Host.pushState` and reset scratch sub-structs in `UIBridge.snapshot` (#429). <!-- fix: 3ce18cf009 --> <!-- cause: clearing stateScratch before reading state.Session zeroed the aliased session pointer --> <!-- tests: TestStatePushRestartsCursorOnSessionReplacement, TestSessionLogLargerThanAPageReachesExtensionWhole -->
