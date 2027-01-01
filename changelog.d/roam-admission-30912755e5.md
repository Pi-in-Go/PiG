### Fixed

- PiG Roam treats a connection arriving through a verified transport as remote, even when the bridge connects locally. Browser requests use the verified public origin. <!-- fix: 30912755e5 --> <!-- cause: Local socket information replaced remote origin information at the bridge. --> <!-- tests: TestLiveAdmissionLoopbackBridgeOriginAndWorkspaceNavigation, TestLoopbackBridgeMarkAndHeaderScrubbing -->
- A worker with an empty session identifier can no longer match an empty session in the access check. <!-- fix: 30912755e5 --> <!-- cause: Equality alone accepted two missing identifiers. --> <!-- tests: TestMayAskMatchesExportedTLATableExhaustively -->
