### Fixed

- Recognize newly added upstream Pi source files from pin-bump `PORT_MAP.md` and `upstream-sync/*.toml` patches in CI pre-flight `test-expectation` checks. <!-- fix: 165340260d --> <!-- cause: preflight test-expectation only checked main's old inventory, rejecting Pi-Behavior-Change citations to newly added Pi files in a pin bump --> <!-- tests: automation/ci/preflight/rules_test.go -->
