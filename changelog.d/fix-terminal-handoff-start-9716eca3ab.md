### Fixed

- Resume the terminal when a Node extension calls `tui.start()` while another extension uses the terminal handoff; the call no longer fails with "terminal is busy" and leaves the terminal suspended. <!-- fix: 9716eca3ab --> <!-- cause: terminalHandoff refused a start whenever another operation held its lock, and the Node runtime sends one start per stop and does not repeat it --> <!-- tests: TestTerminalStartWaitsForAConcurrentHandoffOperation, TestTerminalOwnerCheckDoesNotWaitForAStopInProgress -->
