### Fixed

- In print and JSON mode, two Node extensions working at the same time no longer sometimes stop answering for good, for example when one extension streams from a model another extension provides. <!-- fix: 8f2f02c3be --> <!-- cause: a report that one loop turn was taken was dropped when it arrived while the process waited for another turn, so the wait for it never ended --> <!-- tests: TestNodeTurnTakenDuringAnotherTurnsWaitIsNotLost -->
