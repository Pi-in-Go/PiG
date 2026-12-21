package hostbridge

import (
	"encoding/json"
	"math"
	"unicode/utf8"
)

// Wire constants for ERNDL-1474 host-bridge v1.
// Upstream: apps/p4/plugins/host-bridge/spec/wire.ts.
const (
	// Version is the bridge protocol version carried by every message.
	Version = 1

	// Channel is the envelope channel name on the framed postMessage transport.
	Channel = "pi-host"

	// HostEventName is the DOM CustomEvent name the app dispatches on window.
	HostEventName = "pi-host"

	// Handler is the WebKit message handler name (macOS app; WebView2's channel has no name).
	Handler = "piHost"

	// CapabilitiesMax is the maximum number of capabilities a host's hello names.
	CapabilitiesMax = 16

	// CapabilityNameMax is the maximum number of code points in a capability name.
	CapabilityNameMax = 64

	// MaxSequence is the largest safe integer allowed on the wire (2^53 - 1).
	MaxSequence int64 = (1 << 53) - 1
)

// InThisVersion reports whether value says this bridge's version (Version == 1) at the trust
// boundary. A message in another version, without a numeric version, or not a map/object is
// ignored quietly before its shape is checked.
// Upstream: apps/p4/plugins/host-bridge/spec/wire.ts (`inThisVersion`).
func InThisVersion(value any) bool {
	m, ok := value.(map[string]any)
	if !ok || m == nil {
		return false
	}
	v, exists := m["version"]
	if !exists {
		return false
	}
	n, ok := asExactInt64(v)
	return ok && n == Version
}

// asExactInt64 converts a JSON/Go numeric value to an exact int64 without accepting strings,
// booleans, NaN, Inf, or fractional floats.
func asExactInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int8:
		return int64(n), true
	case int16:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case uint:
		if uint64(n) > math.MaxInt64 {
			return 0, false
		}
		return int64(n), true
	case uint8:
		return int64(n), true
	case uint16:
		return int64(n), true
	case uint32:
		return int64(n), true
	case uint64:
		if n > math.MaxInt64 {
			return 0, false
		}
		return int64(n), true
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n {
			return 0, false
		}
		// Reject values outside exact float64 integer / int64 bounds.
		if n < -float64(MaxSequence) || n > float64(MaxSequence) {
			return 0, false
		}
		return int64(n), true
	case float32:
		f := float64(n)
		if math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f {
			return 0, false
		}
		return int64(f), true
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i, true
		}
		f, err := n.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f {
			return 0, false
		}
		if f < -float64(MaxSequence) || f > float64(MaxSequence) {
			return 0, false
		}
		return int64(f), true
	default:
		return 0, false
	}
}

// isSafeJSInt checks whether v is a safe JS integer in [-(2^53-1), 2^53-1], used for
// Number.isSafeInteger checks (such as foreign hello version detection).
func isSafeJSInt(v any) (int64, bool) {
	n, ok := asExactInt64(v)
	if !ok {
		return 0, false
	}
	if n < -MaxSequence || n > MaxSequence {
		return 0, false
	}
	return n, true
}

// isWTF8Surrogate reports whether text[i:] begins with a 3-byte WTF-8 encoded UTF-16 surrogate
// (U+D800..U+DFFF, bytes 0xED 0xA0..0xBF 0x80..0xBF).
func isWTF8Surrogate(text string, i int) bool {
	if i+2 >= len(text) {
		return false
	}
	return text[i] == 0xED && text[i+1] >= 0xA0 && text[i+1] <= 0xBF && text[i+2] >= 0x80 && text[i+2] <= 0xBF
}

// CodePointsEnd returns the byte offset in UTF-8/WTF-8 text where its first max code points end.
// Every Unicode scalar value counts as one code point, and a WTF-8 lone surrogate also counts as
// one code point (as JSON Schema counts string lengths). At most max code points are scanned.
// Upstream: apps/p4/plugins/host-bridge/spec/wire.ts (`codePointsEnd`).
func CodePointsEnd(text string, max int) int {
	if max <= 0 {
		return 0
	}
	if len(text) <= max {
		return len(text)
	}
	end := 0
	for count := 0; count < max && end < len(text); count++ {
		if isWTF8Surrogate(text, end) {
			end += 3
			continue
		}
		_, size := utf8.DecodeRuneInString(text[end:])
		end += size
	}
	return end
}

// CodePointsEndUTF16 returns where units's first max code points end in UTF-16 code units
// (a surrogate pair counts as one code point; a lone surrogate counts as one too).
// Upstream: apps/p4/plugins/host-bridge/spec/wire.ts (`codePointsEnd`).
func CodePointsEndUTF16(units []uint16, max int) int {
	if max <= 0 {
		return 0
	}
	if len(units) <= max {
		return len(units)
	}
	end := 0
	for count := 0; count < max && end < len(units); count++ {
		unit := units[end]
		var low uint16
		if end+1 < len(units) {
			low = units[end+1]
		}
		if unit >= 0xD800 && unit <= 0xDBFF && low >= 0xDC00 && low <= 0xDFFF {
			end += 2
		} else {
			end++
		}
	}
	return end
}

// CutCodePoints returns the prefix of text containing at most max code points, always cutting on
// a code-point boundary.
func CutCodePoints(text string, max int) string {
	return text[:CodePointsEnd(text, max)]
}

// CountCodePoints returns the number of code points in text, counting each scalar value and each
// WTF-8 lone surrogate as one code point.
func CountCodePoints(text string) int {
	count := 0
	for i := 0; i < len(text); {
		if isWTF8Surrogate(text, i) {
			i += 3
		} else {
			_, size := utf8.DecodeRuneInString(text[i:])
			i += size
		}
		count++
	}
	return count
}
