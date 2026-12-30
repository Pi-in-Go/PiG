### Added
- Pure Go PiG Roam Plugin SDK (`chord/sdk`) and Bloodlang `v0.0.28` Roam Plugin SDK (`chord/sdk-blood`) over `chord/next/link` protocol v6 with zero-Node polyglot native plugin discovery and lifecycle in `apps/pig-roam/internal/runtime` plus runnable `examples/roam-go-plugin/` and `examples/roam-blood-plugin/` examples.

### Fixed
- PiG Roam `Runtime.Apply` now propagates native plugin build/apply errors (`goErr` and `goRes.Failed`) and started/stopped native plugin reloads into `ApplyResult`, returned error, `recordApplyOutcomeWithFailures`, and `applyRecords` when Chord is active. <!-- fix: 1261fbf2db --> <!-- cause: Runtime.Apply only surfaced goPlugins.Apply failures on the inactive-Chord branch and discarded goErr and goRes.Failed when Chord was active. --> <!-- tests: TestApplyReportsNativePluginBuildFailureWhenChordIsActive -->
