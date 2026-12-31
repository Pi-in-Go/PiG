### Fixed

- Durable benchmark samples on macOS now report measured CPU time and resident memory instead of zeros. <!-- fix: 7fda08349a --> <!-- cause: All non-Linux targets shared a fallback that returned zero for every resource counter. --> <!-- tests: TestDarwinUsageMatchesProcessCounters -->
