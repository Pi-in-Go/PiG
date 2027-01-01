package tui

// Ports packages/tui/src/tui-main-screen.ts (BoundedTerminalWriter).

import (
	"encoding/binary"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Pi-in-Go/PiG/internal/jsstring"
)

const maxRenderWriteChars = 1024 * 1024

// maxRetainedRenderBuf caps the backing byte slice a renderer keeps between frames so a single huge chunk does not pin memory forever.
const maxRetainedRenderBuf = 4 * maxRenderWriteChars

// boundedTerminalWriter bounds each buffered render write in UTF-16 units, the upstream JavaScript string unit. A Unicode code point is never split across writes, and an unpaired surrogate (three WTF-8 bytes) counts as one unit.
// When writeBytes is set, bytes accumulate into buf and flush resets len(buf) to 0 so steady-state frames reuse the backing slice without reallocating.
type boundedTerminalWriter struct {
	buffer      strings.Builder
	buf         []byte
	bufferChars int
	write       func(string)
	writeBytes  func([]byte)
}

func (w *boundedTerminalWriter) grow(n int) {
	if n <= 0 {
		return
	}
	if w.writeBytes != nil {
		if cap(w.buf)-len(w.buf) < n {
			w.buf = slices.Grow(w.buf, n)
		}
		return
	}
	w.buffer.Grow(n)
}

func (w *boundedTerminalWriter) append(value string) {
	for value != "" {
		capacity := maxRenderWriteChars - w.bufferChars
		if capacity == 0 {
			w.flush()
			continue
		}
		end, units := renderPrefixWithinUTF16(value, capacity)
		if end == 0 {
			w.flush()
			continue
		}
		if w.writeBytes != nil {
			w.buf = append(w.buf, value[:end]...)
		} else {
			w.buffer.WriteString(value[:end])
		}
		w.bufferChars += units
		value = value[end:]
		if w.bufferChars == maxRenderWriteChars {
			w.flush()
		}
	}
}

// writeCSI appends ESC [ n suffix (e.g. "\x1b[3A") without allocating a temporary string.
func (w *boundedTerminalWriter) writeCSI(n int, suffix byte) {
	var tmp [24]byte
	b := append(tmp[:0], '\x1b', '[')
	b = strconv.AppendInt(b, int64(n), 10)
	b = append(b, suffix)
	if w.writeBytes != nil && maxRenderWriteChars-w.bufferChars >= len(b) {
		w.buf = append(w.buf, b...)
		w.bufferChars += len(b)
		if w.bufferChars == maxRenderWriteChars {
			w.flush()
		}
		return
	}
	w.append(string(b))
}

func renderPrefixWithinUTF16(value string, capacity int) (end, units int) {
	for end < len(value) && units < capacity {
		if len(value)-end >= 8 && capacity-units >= 8 && binary.LittleEndian.Uint64([]byte(value[end:end+8]))&0x8080808080808080 == 0 {
			end += 8
			units += 8
			continue
		}
		size, cost := 1, 1
		if value[end] >= utf8.RuneSelf {
			r, n := jsstring.DecodeRuneInString(value[end:])
			size = n
			if r > 0xffff {
				cost = 2
			} else if n == 1 {
				size, cost = surrogateUnitsAt(value[end:])
			}
		}
		if units+cost > capacity {
			break
		}
		end += size
		units += cost
	}
	return end, units
}

// surrogateUnitsAt is the byte length and UTF-16 length of the UTF-16 surrogate that value starts with, which a PiG string carries as WTF-8
// (ED A0..BF 80..BF, three bytes of invalid UTF-8): one unit, as Pi's buffer.length counts it, and two (six bytes) for a high surrogate
// directly followed by a low one, which Pi never splits. Any other byte is one byte and one unit. A lone surrogate counted as three bytes of
// invalid UTF-8 could be cut between them, and each part would be written as its own U+FFFD where Pi writes one.
func surrogateUnitsAt(value string) (size, cost int) {
	if !wtf8SurrogateAt(value) {
		return 1, 1
	}
	//portlint:allow utf16units value starts with one three-byte WTF-8 surrogate: the second byte below 0xB0 makes it a high surrogate, and the surrogate after it (bytes 3..5) is low from 0xB0; these index the encoding, not JS offsets
	if value[1] < 0xb0 && wtf8SurrogateAt(value[3:]) && value[4] >= 0xb0 {
		return 6, 2
	}
	return 3, 1
}

// wtf8SurrogateAt reports whether value starts with the three bytes of a UTF-16 surrogate, U+D800 to U+DFFF.
func wtf8SurrogateAt(value string) bool {
	//portlint:allow utf16units this parses the WTF-8 encoding of one surrogate (ED, A0..BF, 80..BF), a three-byte sequence the writer counts as one UTF-16 unit, so the byte checks are the encoding, not JS offsets
	return len(value) >= 3 && value[0] == 0xed && value[1]&0xe0 == 0xa0 && value[2]&0xc0 == 0x80
}

func (w *boundedTerminalWriter) WriteString(value string) { w.append(value) }
func (w *boundedTerminalWriter) flush() {
	if w.writeBytes != nil {
		if len(w.buf) == 0 {
			return
		}
		w.writeBytes(w.buf)
		w.buf = w.buf[:0]
		w.bufferChars = 0
		return
	}
	if w.buffer.Len() == 0 {
		return
	}
	w.write(w.buffer.String())
	w.buffer.Reset()
	w.bufferChars = 0
}
