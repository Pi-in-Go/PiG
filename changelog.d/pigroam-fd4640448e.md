### Fixed

- PiG Roam lets go of its plugins' data folder when a plugin fails while PiG Roam is closing, so the next start does not find it in use. <!-- fix: fd4640448e --> <!-- cause: closing the plugin app stops at the first error, so a plugins' process that ended with an error at that moment left the app's store and folder lock open --> <!-- tests: TestAProcessThatFailsAsItClosesLeavesNothingOpen, TestApplyAndCloseAtOnce -->
