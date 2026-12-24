### Fixed

- PiG Roam no longer leaves a stream open when its sign-in ends just as the stream starts. <!-- fix: 2ef49d84e7, 2905b18abd --> <!-- cause: a stream was tied to its sign-in only after it had begun to answer, and the check took "no sign-in any more" for "needs no sign-in" --> <!-- tests: TestNothingOpensUnderASignInThatJustEnded, TestAFollowerThatSignsOutAsItsStreamStartsGetsNoMore -->
