### Fixed

- Chord now rejects cyclic query arguments instead of overflowing the stack. Equivalent JSON arguments still share a query. <!-- fix: 7cb614a735 --> <!-- cause: The host and the strict argument writer descended into objects without tracking ancestors. --> <!-- tests: TestNamedQueryTargetRefusesNonJSONArgumentsPastUnknownSchemaAndSharesEqualArguments, TestNodeHostCanonicalQueryArguments -->
- Chord now distinguishes missing error details from explicit null and preserves the order of detail fields when comparing failures. <!-- fix: 7cb614a735 --> <!-- cause: Equality ignored field presence and compared detail objects without their serialized order. --> <!-- tests: TestSameCauseKeepsDetailOrderAndPresence -->
