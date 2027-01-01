### Fixed

- Pull requests that change a nested Go module and select Windows or macOS impact tests now run the compile checks those tests require. <!-- fix: a18072e481 --> <!-- cause: The compile gates could skip a non-root Go change even when the impact planner selected native tests that required both gates. --> <!-- tests: TestCIResultRequiresEveryPlannedJob -->
