### Fixed

- Windows and macOS pull request checks now select packages for the target OS and prepare the same tools and Pi source as the full native jobs. <!-- fix: e0c8a0154d --> <!-- cause: Impact jobs ran a Linux package list without the native test dependencies and handed large packages to a single Go test process. --> <!-- tests: TestHostedJobsInstallPinnedNpmBeforeOracle, automation/ci/test_impact_plan.py -->
