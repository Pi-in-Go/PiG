### Fixed

- PiG Roam rejects relay registrations when a locked configuration disables every configured kind or provider. <!-- fix: 383470b044 --> <!-- cause: Normalization treated a configured restriction with no enabled entries as an omitted restriction. --> <!-- tests: TestRelayPolicyIntersection -->
