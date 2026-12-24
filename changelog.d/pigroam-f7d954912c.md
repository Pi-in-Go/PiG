### Fixed

- PiG Roam on Windows no longer risks ending when a plugin waits for a service that is not there. <!-- fix: f7d954912c --> <!-- cause: the report was printed whole, which called the methods of errors that were not set; on some processors Go 1.27.5 ends a Windows program that recovers from such a fault --> <!-- tests: TestChordErrorTextNamesWhatTheReportSets -->
