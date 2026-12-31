### Fixed

- On Windows, PiG Roam warns when its data directory is outside your user profile. It still accepts a directory you have restricted yourself. <!-- fix: f91427bf19 --> <!-- cause: The Windows data directory checks rejected the profile and drive root but did not warn for a location outside USERPROFILE. --> <!-- tests: TestWindowsDataDirProfileBoundaries, TestWindowsInsideFolder, TestWindowsPrivateFixtureSocketLifecycle -->
