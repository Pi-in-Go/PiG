### Fixed

- Generating a model catalog from recorded provider data now matches the pinned Pi generator. Rolling Gemini aliases keep their own prices and effort levels, and model limits and availability reflect the current provider definitions. <!-- fix: ac454231bc --> <!-- cause: Obsolete provider overrides and a missing Google family pass were masked by stale reference hashes. --> <!-- tests: TestCatalogGenerationMatchesPi, TestGoogleModelGeneration, TestApplyGoogleFamilyRules, TestFireworksModelGeneration, TestCatalogImportBoundary -->
