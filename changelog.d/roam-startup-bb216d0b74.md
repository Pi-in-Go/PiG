### Fixed

- PiG Roam now honors saved network settings in both the server and desktop app. A command-line or environment override cannot replace a locked deployment profile. <!-- fix: bb216d0b74 --> <!-- cause: The server read the saved port but not the saved network settings, and desktop resolved the profile separately. --> <!-- tests: TestResolveStartupConfig, TestServerCLIStartupConfigParity, TestResolveDesktopNetworkConfig -->
