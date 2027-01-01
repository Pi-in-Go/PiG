### Fixed

- Concurrent callers releasing the same Chord worker lock now wait for closure and receive the same result. <!-- fix: 8d0084f6bf --> <!-- cause: A second caller could see the released flag before the first caller finished closing the listener and published its error. --> <!-- tests: TestProcessLockConcurrentReleaseWaitsForFirstCloseAndSharesItsError -->
