### Fixed

- A panic in a custom HTTP response body's `Read` now ends the stream with an error instead of terminating the embedding program. The client can start another turn. [#759](https://github.com/Pi-in-Go/PiG/issues/759) <!-- fix: 26ca7f53c2 --> <!-- cause: A background reader could panic beyond the caller's recovery boundary. --> <!-- tests: TestBodyReadinessPanickingReadBecomesTerminalError, TestStreamSimpleBodyReadPanicContainedAndClientRemainsUsable -->
