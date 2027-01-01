### Fixed

- A turn with several extensions takes less time and CPU again. Since 0.9.6, PiG encoded the same large event context once more for every extension. <!-- fix: 3311fc6143 --> <!-- cause: the change to encoding/json/v2 dropped split framing for subprocess transports --> <!-- tests: TestEncodedEventFrameDoesNotCopyLargeArgs, TestEventDispatchRejectsExcessiveArgumentDepth, TestShortEventWriteClosesTransport -->
