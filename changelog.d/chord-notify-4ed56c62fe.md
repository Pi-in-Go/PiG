### Fixed

- Cancelling a Chord change listener now prevents a queued notification from running after its source ends. <!-- fix: 4ed56c62fe --> <!-- cause: The host could deliver the last notification before asynchronous cancellation cleanup ran. --> <!-- tests: TestNativeSourceLosingItsValue, TestNotifyChangesReleasesAbortedFollowersBeforeDelivery -->
