### Fixed

- PiG Roam no longer leaves a stream open when its sign-in ends just after the request was let in. <!-- fix: 2ef49d84e7 --> <!-- cause: the check that ties a stream to its sign-in took "no sign-in any more" for "needs no sign-in" --> <!-- tests: TestNothingOpensUnderASignInThatJustEnded -->
