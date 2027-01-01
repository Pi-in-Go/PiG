### Fixed

- PiG Roam now distinguishes an unavailable session from one with no tasks, reports actual subagent task state, and counts only the sign-ins the caller can see. <!-- fix: 701d35af77 --> <!-- cause: The task view used example conversations and the sign-in summary always counted an empty list. --> <!-- tests: TestP4SubagentsTasksLiveTransitionsAndErrors, TestP4SignInSummaryLiveTransitionsAndCallerVisibility -->
