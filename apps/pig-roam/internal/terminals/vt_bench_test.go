// SPDX-License-Identifier: MIT

package terminals

import (
	"fmt"
	"strings"
	"testing"
)

func benchmarkEngines(b *testing.B, run func(b *testing.B, vt VtTerminal)) {
	for name, make := range map[string]func(TerminalOptions) (VtTerminal, error){
		"ghostty": func(o TerminalOptions) (VtTerminal, error) { return newWasmVT(o) },
		"pure":    func(o TerminalOptions) (VtTerminal, error) { return newPureVt(o), nil },
	} {
		b.Run(name, func(b *testing.B) {
			vt, err := make(TerminalOptions{Cols: 120, Rows: 40, Scrollback: 1000})
			if err != nil {
				b.Fatal(err)
			}
			defer vt.Free()
			for i := range 40 {
				vt.Write(fmt.Appendf(nil, "\x1b[%d;1H\x1b[3%dm%s", i+1, i%8, strings.Repeat("text ", 24)[:119]))
			}
			vt.Frame(true)
			b.ReportAllocs()
			b.ResetTimer()
			run(b, vt)
		})
	}
}

// One typed character: a write and the frame that shows it.
func BenchmarkVTOneRowFrame(b *testing.B) {
	benchmarkEngines(b, func(b *testing.B, vt VtTerminal) {
		data := []byte("\x1b[20;10Hx")
		for i := range b.N {
			data[len(data)-1] = 'a' + byte(i%26)
			vt.Write(data)
			if f := vt.Frame(false); len(f.Changed) == 0 || len(f.Changed) > 2 {
				b.Fatalf("%d rows changed", len(f.Changed))
			}
		}
	})
}

func BenchmarkVTFullFrame(b *testing.B) {
	benchmarkEngines(b, func(b *testing.B, vt VtTerminal) {
		for range b.N {
			vt.Frame(true)
		}
	})
}

func BenchmarkVTWrite(b *testing.B) {
	benchmarkEngines(b, func(b *testing.B, vt VtTerminal) {
		data := []byte(strings.Repeat("some \x1b[32mgreen\x1b[0m output on a line\r\n", 100))
		b.SetBytes(int64(len(data)))
		for range b.N {
			vt.Write(data)
		}
	})
}
