### Fixed

- Interactive TUI: typing an extension slash command right after opening `/` no longer submits a stale built-in menu item when the remote Node editor's autocomplete query is still in flight. <!-- fix: c82fdd60e2 --> <!-- cause: editor-component.mjs sent ui.editor.inputDone before autocompleteRequestTask settled, letting Enter apply the prior `/` list to the new prefix --> <!-- tests: TestNodeEditorHoldsAKeyUntilItsSlashCommandMenuSettles -->

### Added

- Chord SDK: unified plugin hook bridge contracts and helpers (`chord/sdk/hookbridge.go`, `config_kept.go`, `public_addresses.go`, `server_ops.go`, `sign_in_providers.go`, `things_access.go`, `worker_hooks.go`), `host.ServedContracts`, and `plugins.NodeOptions.CoreModule` / `CoreRead`.
