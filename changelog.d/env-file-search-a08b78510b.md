### Fixed

- Local and remote environments can now search files through PiG’s `pi-env` daemon. Results include ranked paths, matching character positions and the walk’s progress. <!-- fix: a08b78510b --> <!-- cause: The clients supported file search but the daemon did not expose or implement the search operations. The client tests used fixed responses. --> <!-- tests: TestOpenFileSearchRemoteAndLocal, TestOpenFileSearchMatchesPinnedDaemon, TestOpenFileSearchReplacementKeepsItsOwnHandle, TestSearchCloseRacingDeferredFocus -->
