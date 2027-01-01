### Fixed

- PiG Roam: an exported backup contains the data of JavaScript plugins. Importing it on another computer lost their tables and documents without a word. An import checks the whole file before it replaces anything and keeps the previous data until the new data is in place. <!-- fix: db3528bf95 --> <!-- cause: the export predates the separate plugin database, server/plugins.sqlite, and was not extended when plugins moved into it --> <!-- tests: TestRealJSPluginDataSurvivesJSONBackupAndRestore, TestRealJSPluginConsistentCopyWhileWriting, TestFailedWorkerImportKeepsPluginData, TestCorruptPluginsArchiveFailsImportBackupWithoutDisruptingRuntime -->
- PiG Roam: switching on scheduled backup answers that it is not available yet. It answered that it was on, and no backup was made. <!-- fix: db3528bf95 --> <!-- cause: the setting was stored although nothing starts the schedule --> <!-- tests: TestNoPhantomScheduledBackup -->

### Upgrading

- PiG Roam: export your backup again after the update. Backups from earlier versions do not contain the data of JavaScript plugins. When you move to another computer, update both first.
