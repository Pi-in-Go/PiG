### Fixed

- PiG Roam plugins can query and update records on live Things across Apply and restart. A write cannot commit after its owner is removed. <!-- fix: 942c9c7e9a --> <!-- cause: The Things facet served a different contract from its clients under the same name and version. --> <!-- tests: TestRuntimeSecretRecordsBindingAcrossApply, TestServerFacetSecretRecordsBindingAndReopen, TestServerFacetSecretRecordsPendingRecovery -->
- Apply keeps the list of server plugins that reloaded when it publishes updated web content. <!-- fix: 942c9c7e9a --> <!-- cause: The web publication pass replaced the first reload report with an empty one. --> <!-- tests: TestRuntimeSecretRecordsBindingAcrossApply -->
