// Package quickjswasm holds the one embedded copy of the quickjs-wasi module shared by codemode and the Node extension runtime.
package quickjswasm

import _ "embed"

// Ports packages/codemode/src/wasm.ts (the quickjs.wasm module bytes that loadQuickJSWasm compiles).

// The module is one zstd frame (260 KB, not 637 KB); codemode/assets/raw/quickjs.wasm (a data-only directory whose own go.mod keeps it out of the root module zip) is the same bytes uncompressed.
//
//go:generate go run ../../automation/gen/zstdfile ../../codemode/assets/raw/quickjs.wasm quickjs.wasm.zst
//go:embed quickjs.wasm.zst
var quickJSWasmFrame []byte

// QuickJSWasmFrame returns the embedded zstd frame of quickjs.wasm. The caller must not modify it.
func QuickJSWasmFrame() []byte { return quickJSWasmFrame }
