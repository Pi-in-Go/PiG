package coding

import (
	"math"
	"strconv"
)

// Upstream apps/p4/plugins/coding/rail-width.ts: the width of the desktop's
// sidebar as the person drags its border or steps it with the arrow keys,
// persisted under `pi.coding.rail-width`.

// RailWidthKey is the storage key for the desktop sidebar width.
var RailWidthKey = PluginID("rail-width")

// RailWidthKeyStep is how far an arrow key moves the sidebar border (px).
const RailWidthKeyStep = 16.0

// ParseRailWidth parses a stored width string (a trust boundary).
// Returns (width, true) when finite and > 0; otherwise (0, false).
func ParseRailWidth(raw string, present bool) (float64, bool) {
	if !present || raw == "" {
		return 0, false
	}
	kept, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(kept) || math.IsInf(kept, 0) || kept <= 0 {
		return 0, false
	}
	return kept, true
}

// DragRailWidth computes the sidebar width during or at the end of a pointer drag
// from `fromX` to `clientX`, starting from `startWidth`, clamped at >= 0.
func DragRailWidth(startWidth, fromX, clientX float64) float64 {
	return math.Max(0, startWidth+(clientX-fromX))
}

// StepRailWidth computes the next sidebar width for an arrow key ("ArrowLeft"
// or "ArrowRight"). Returns (next, true) if handled, or (0, false) otherwise.
func StepRailWidth(currentWidth float64, key string) (float64, bool) {
	switch key {
	case "ArrowLeft":
		return math.Max(0, currentWidth-RailWidthKeyStep), true
	case "ArrowRight":
		return math.Max(0, currentWidth+RailWidthKeyStep), true
	default:
		return 0, false
	}
}

// RailWidthStore abstracts browser key-value persistence for rail width.
type RailWidthStore interface {
	GetItem(key string) (string, bool)
	SetItem(key, value string)
}

// ReadRailWidth reads the stored width from store (nil store returns unset).
func ReadRailWidth(store RailWidthStore) (float64, bool) {
	if store == nil {
		return 0, false
	}
	raw, ok := store.GetItem(RailWidthKey)
	return ParseRailWidth(raw, ok)
}

// SaveRailWidth persists width to store if non-nil.
func SaveRailWidth(store RailWidthStore, width float64) {
	if store == nil {
		return
	}
	store.SetItem(RailWidthKey, strconv.FormatFloat(width, 'f', -1, 64))
}
