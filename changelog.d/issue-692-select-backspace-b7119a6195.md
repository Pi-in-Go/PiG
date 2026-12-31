### Added

- `ai`: `StreamOptions.AwaitResponse` lets callers block `openAIProvider.Stream`, `openAIResponsesProvider.Stream`, and `anthropicProvider.Stream` until final HTTP response headers arrive and `OnResponse` completes, returning pre-stream HTTP or `OnResponse` errors synchronously with clean body closure and no partial stream events; `ProviderResponse.WillRetry` reports whether `retryTransport` or `RetryProviderRequest` will retry the attempt (`#692`).

### Fixed

- `tui`: `FilterableList` now handles Kitty CSI-u and `modifyOtherKeys` backspace sequences via `MatchesKeyID(data, Key.Backspace)` alongside `\x7f` and `\b` (`#662`). <!-- fix: b7119a6195dc209af05609152ea68cdf93e4b197 --> <!-- cause: FilterableList.HandleInput only checked raw "\x7f" and "\b" bytes for backspace, ignoring CSI-u sequences sent by Kitty-protocol terminals --> <!-- tests: TestFilterableListKittyAndModifyOtherKeysBackspace -->
