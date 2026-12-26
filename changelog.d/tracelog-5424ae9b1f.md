### Added

- Correlated JSONL trace logging via `PIG_TRACE_LOG`: records process lifecycle (`process.start`, `process.exit`), HTTP request timings (`http.request`), and retry attempts (`retry.attempt`) with `PIG_TRACE_ID` and `PIG_TRACE_PARENT_ID` correlation across child processes, and surfaces recent failed HTTP requests in `pig diagnose`.
