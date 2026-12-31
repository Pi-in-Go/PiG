### Fixed

- PiG Roam now stops native plugin descendants during shutdown, including when the plugin exits first and a child keeps its pipes open. <!-- fix: 8339e403a0 --> <!-- cause: The host waited for the direct process and its output pipes without owning descendant cleanup. --> <!-- tests: TestRemotePluginCloseBoundedAndKillsGrandchild -->
- Applying native plugins now reports adoption errors and clears the recorded failure after a successful retry. <!-- fix: 8339e403a0 --> <!-- cause: The native-only apply path replaced adoption errors with the build result. --> <!-- tests: TestRuntimeApplyNativeOnlyPreservesAdoptAndNativeFailuresAndClearsOnRetry -->
