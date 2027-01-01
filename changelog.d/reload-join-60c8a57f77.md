### Fixed

- Closing a session’s model services now waits for a cancelled credential or model catalog read to release its file lock. Before, removing the agent directory right after could fail with “directory not empty”. <!-- fix: 60c8a57f77 --> <!-- cause: the last cancelled reader returned without joining the reload that still used the lock directory in the agent directory --> <!-- tests: TestAuthStorageCancelledReadJoinsItsReload, TestFileModelsStoreCancelledReadJoinsItsReload -->
