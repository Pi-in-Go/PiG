### Fixed

- On Windows, PiG Roam now distinguishes files with backing storage from directory links when it refreshes plugins. A failed file read leaves the previous copy intact. <!-- fix: 953fd0a68a --> <!-- cause: The mirror skipped every reparse point and truncated the previous copy before it finished reading the source. --> <!-- tests: TestPluginMirrorReadFailureKeepsPreviousAsset, TestPluginMirrorSkipsNameRedirectsAtBothDepths, TestPluginMirrorRetainsWindowsCompressedData -->
