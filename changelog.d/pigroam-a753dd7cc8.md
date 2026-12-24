### Fixed

- PiG Roam no longer cancels an answer in a session file when another page of that session closes just as this one connects. <!-- fix: a753dd7cc8 --> <!-- cause: a page counted as following a run only after it was answered, so another page that left in between was taken for the last one --> <!-- tests: TestAPageLeavingAsAnotherIsAnsweredDoesNotEndTheRun -->
