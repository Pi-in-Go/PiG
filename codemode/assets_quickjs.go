//go:build !tinygo

package codemode

import (
	"sync"

	"github.com/Pi-in-Go/PiG/internal/quickjswasm"
	"github.com/Pi-in-Go/PiG/internal/zstdblob"
)

// Ports packages/codemode/src/wasm.ts (the quickjs.wasm module bytes that loadQuickJSWasm compiles)

// quickJSWasm decodes the embedded module once, on first use.
var quickJSWasm = sync.OnceValue(func() []byte {
	module, err := zstdblob.Decode(quickjswasm.QuickJSWasmFrame())
	if err != nil {
		panic("codemode: embedded quickjs.wasm.zst: " + err.Error())
	}
	return module
})

// QuickJSWasm returns the embedded quickjs-wasi module (assets/PROVENANCE.md). The caller must not modify it.
func QuickJSWasm() []byte { return quickJSWasm() }
