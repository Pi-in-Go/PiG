### Fixed

- PiG Roam reports a failed provider disconnect when it cannot read or update saved credentials. You can retry after correcting the file error. <!-- fix: 67b27e40ab --> <!-- cause: The server treated read errors as missing credentials and reported success after a failed deletion. --> <!-- tests: TestDisconnectReportsAuthJSONUpdateFailureAndSucceedsOnRetryAcrossShapes, TestDisconnectReportsUnreadableAuthJSONWithoutLoggingSecrets, TestDisconnectHandlesOtherCredentialSources -->
