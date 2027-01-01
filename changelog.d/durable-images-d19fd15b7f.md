### Fixed

- Durable image processors now notify the host when they become idle after a failed image and a queued request. <!-- fix: d19fd15b7f --> <!-- cause: A failed preparation consumed the idle notification while a request was still waiting. --> <!-- tests: TestWaitingImageKeepsItsOwnIdleDropAfterFailure -->
