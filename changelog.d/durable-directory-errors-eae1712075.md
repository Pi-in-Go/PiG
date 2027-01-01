### Fixed

- On Windows, Durable and its JSONL storage now report `not_directory` when asked to flush an existing file as a directory. <!-- fix: eae1712075 --> <!-- cause: The directory checks returned a system error that the ordinary filesystem error translation did not classify as a directory type mismatch. --> <!-- tests: TestFilesystemFlushDirHandleAndCancellation, TestNodeFileSystemThroughTheJsonlFileSystemInterface -->
