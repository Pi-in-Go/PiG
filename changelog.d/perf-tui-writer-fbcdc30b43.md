### Changed
- Reduced TUI frame-buffer, ANSI line-wrapping, and markdown layout allocations by reusing `boundedTerminalWriter` and alt-screen byte buffers, streaming tokens directly in `widthx.wrapSingleLine`, and skipping dead streaming memos on finished Markdown renders (#767).

### Fixed
- Avoided excess per-row heap retention in `Markdown.layoutRows` by slicing `staticSpaces` directly for common padding/trailing-space cases instead of allocating a `strings.Builder`, and synced the embedded SDK `widthx` copy and bundles (#767). <!-- fix: fbcdc30b43 --> <!-- cause: Markdown.layoutRows allocated a strings.Builder for padded or trailing-space rows, retaining excess heap bytes per rendered message, and extensions/sdk/tui/internal/widthx lagged behind tui/widthx --> <!-- tests: TestWholeMessageRetention, TestSDKTuiCopiesAreCurrent -->
