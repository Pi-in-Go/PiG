### Added

- `--pi-shim=pig|pi|off` (and `PIG_PI_SHIM`) chooses what runs when an extension or tool starts `pi` by name. `pig` runs this PiG binary, `pi` runs an installed upstream Pi, and `off`, the default, leaves command lookup alone (D670).
- A TypeScript extension that only reads `message_update` events can declare it with `"pi": {"messages": "read-only"}` in its package manifest or `pi.registerCapabilities({ messagesReadOnly: true })`. Declared readers share one frozen snapshot, so long streamed messages cost less (D19).

### Changed

- Extensions packed into one process share one connection to PiG, for Node and Bun and for compatible Go, Rust, Python and Lisp extensions. Streaming a message to extensions allocates about 80% fewer bytes in PiG (D20).
- `/reload` sends the model catalog once per packed process and releases the previous extension generation.
- The `pig` binary carries the QuickJS engine once instead of twice, which saves 256 KB.

### Fixed

- An extension that stops reading no longer delays replies to the other extensions in its process (D20). <!-- fix: e1b2dee851 --> <!-- cause: the shared cell reader blocked on one member's full inbox, so frames for the other members were not read --> <!-- tests: TestStalledCellMemberDelaysOnlyItself, TestNodeCellAnswersWhileASiblingsErrorListenerWaits -->
