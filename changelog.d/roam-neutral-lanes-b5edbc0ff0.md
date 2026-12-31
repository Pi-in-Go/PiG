### Fixed
- PiG Roam locked lanes now always intersect `PlatformRelayPolicy.AllowedKinds` with the lane's permitted transport backends (and reject all relay registrations with `platform.ErrPolicyLocked` when the intersection is empty), even when `AllowedProviders` or disallowed `AllowedKinds` are supplied. <!-- fix: b5edbc0ff0 --> <!-- cause: initV2Transport skipped populating lane AllowedKinds whenever AllowedProviders or AllowedKinds was non-empty on PlatformRelayPolicy, allowing a locked lane to admit lane-forbidden relay kinds such as portal --> <!-- tests: TestLockedLanePlatformRelayPolicyEnforcement -->

### Changed
- Product-neutralized PiG Roam transport lane names to `personal`, `enterprise`, `sandbox`, and `sovereign`, and added a permanent product-neutrality guard to `apps/pig-roam/scripts/check-branding.py`.
