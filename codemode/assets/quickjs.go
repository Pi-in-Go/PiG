// Package assets carries the one copy of the quickjs-wasi module that the binary embeds. The codemode sandbox runs it, and the Node extension runtime writes it into its extracted tree, so neither carries its own.
package assets

import _ "embed"

// Ports packages/codemode/src/wasm.ts (the quickjs.wasm module bytes that loadQuickJSWasm compiles)

// The module is one zstd frame (260 KB, not 637 KB); raw/quickjs.wasm (a data-only directory: its own go.mod keeps it out of the root module zip) is the same bytes uncompressed, the file the oracle tests and the refresh steps in PROVENANCE.md read.
//
//go:generate go run ../../automation/gen/zstdfile raw/quickjs.wasm quickjs.wasm.zst
//go:embed quickjs.wasm.zst
var quickJSWasmFrame []byte

// QuickJSWasmFrame returns the embedded zstd frame of quickjs.wasm. The caller must not modify it.
func QuickJSWasmFrame() []byte { return quickJSWasmFrame }
