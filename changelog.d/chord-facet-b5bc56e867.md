### Fixed

- Chord reports `script.run is not a function` and keeps the previous facet when a replacement script has no function. It no longer relies on recovering a processor fault on Windows. <!-- fix: b5bc56e867 --> <!-- cause: Calling a missing function raised a hardware exception instead of a normal plugin error. --> <!-- tests: TestKeepsAPluginsOldFacetWhenItsNewScriptPanicsOrHasNoFunctionAndReportsIt -->
