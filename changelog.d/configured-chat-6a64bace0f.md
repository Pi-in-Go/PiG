### Fixed

- A model added in `models.json` now uses its registered chat API when the native provider neither declares that API nor lists a chat model that uses it. <!-- fix: 6a64bace0f --> <!-- cause: The composer reused the base chat stream without checking which APIs it implemented. --> <!-- tests: TestProviderComposerChatRouting, TestConfiguredChatAPIRoutesThroughTheLiveBaseCatalog, TestProviderComposerResolvesEachStreamModeAtRequestTime -->
