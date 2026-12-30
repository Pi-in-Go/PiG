### Fixed
- Keep `durable.Conversation.Abort` backward-compatible for dual-mode `apps/pig-roam` builds while exposing `AbortWithResult` for withdrawn-input inspection. <!-- fix: 94c6f90ee8 --> <!-- cause: changing Abort to a two-value return broke apps/pig-roam builds running with GOWORK=off against released PiG --> <!-- tests: TestOnRunEndHookAndAbortWithdrawn -->

### Changed

- Port upstream Pi v1.10.0 to v1.12.0+8af3093b deltas across `ai`, `agent`, `codemode`, `mcp`, `tui`, `env`, `durable`, `coding-agent`, `chord`, and `apps/pig-roam`, updating the upstream pin and parity manifests.
