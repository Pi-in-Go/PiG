package transcript

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
)

// PluginName is the transcript plugin's name (apps/p4/plugins/transcript/plugin.ts).
const PluginName = "pi.transcript"

// PluginID builds a namespaced identifier `pi.transcript.<short>`.
func PluginID(short string) string { return PluginName + "." + short }

// SessionView is a session's own view token (`pi.transcript.session`, contract.ts).
var SessionView = PluginID("session")

// Detail is how much of a turn the transcript shows (detail.ts).
// 1: only its answer and results, its notes, thinking and calls on one line per turn.
// 2 (default): its texts, thinking and calls on a line between them.
// 3: its thinking as a row of its own, closed, only runs of calls on lines.
// 4: its thinking open in full and each call a row of its own, no lines.
type Detail int

const (
	DetailSummary Detail = 1
	DetailDefault Detail = 2
	DetailThought Detail = 3
	DetailFull    Detail = 4
)

// DetailPreferenceName is the preference key owned by the transcript plugin (detail.ts, server.ts).
var DetailPreferenceName = PluginID("detail")

// DetailPreferenceVersion is the schema version of the detail preference.
const DetailPreferenceVersion = 1

// IsValidDetail reports whether d is a valid detail level (1, 2, 3, or 4).
func IsValidDetail(d Detail) bool {
	return d >= DetailSummary && d <= DetailFull
}

// ParseDetail parses a detail preference value, falling back to DetailDefault (2).
func ParseDetail(v any) Detail {
	if !IsNumber(v) {
		return DetailDefault
	}
	n := Num(v)
	if n != math.Trunc(n) {
		return DetailDefault
	}
	d := Detail(int(n))
	if !IsValidDetail(d) {
		return DetailDefault
	}
	return d
}

// DetailPreferenceSpec describes the detail preference contribution (server.ts, detail.ts).
type DetailPreferenceSpec struct {
	Name    string
	Version int
	Values  []Detail
	Default Detail
}

// PreferencesContribution returns the preference spec contributed by the transcript server facet (server.ts).
func PreferencesContribution() DetailPreferenceSpec {
	return DetailPreferenceSpec{
		Name:    DetailPreferenceName,
		Version: DetailPreferenceVersion,
		Values:  []Detail{DetailSummary, DetailDefault, DetailThought, DetailFull},
		Default: DetailDefault,
	}
}

// ShownRun identifies the run the steps view shows: its conversation and its first step's id (`stepId`);
// nil when none (steps-shown.ts).
type ShownRun struct {
	Conversation string
	Run          string
}

var stepsShownPrefix = PluginID("steps-shown")

// StepsShownKey returns the page-state key for the steps view's shown run in `session` (steps-shown.ts).
func StepsShownKey(session string) string {
	return stepsShownPrefix + ":" + session
}

// TouchMediaQuery is the CSS media query for coarse-pointer (touch) input (touch.ts).
const TouchMediaQuery = "(pointer: coarse)"

// MessageLabels holds the words around Elanor's Message component (message-labels.ts).
type MessageLabels struct {
	You      string
	Role     string
	ShowMore string
	ShowLess string
	Queued   func(mode string) string
}

// ResolveMessageLabels builds MessageLabels using a translation lookup function `t` (message-labels.ts).
func ResolveMessageLabels(t func(key string) string) MessageLabels {
	return MessageLabels{
		You:      t("you"),
		Role:     t("messageRole"),
		ShowMore: t("showMore"),
		ShowLess: t("showLess"),
		Queued: func(mode string) string {
			if mode == "steer" {
				return t("queuedSteer")
			}
			return t("queuedFollowUp")
		},
	}
}

// WaitingLines tracks the waiting lines on screen of one shown conversation by their row key (in-place.ts).
// Element is an opaque handle (in browsers, an HTMLElement reference).
type WaitingLines struct {
	mu    sync.Mutex
	lines map[string]any
}

// NewWaitingLines creates an empty WaitingLines registry.
func NewWaitingLines() *WaitingLines {
	return &WaitingLines{lines: make(map[string]any)}
}

// Show registers `element` as the waiting line for `key` and returns an unregister function.
func (w *WaitingLines) Show(key string, element any) func() {
	w.mu.Lock()
	w.lines[key] = element
	w.mu.Unlock()
	return func() {
		w.mu.Lock()
		if w.lines[key] == element {
			delete(w.lines, key)
		}
		w.mu.Unlock()
	}
}

// Get returns the waiting line element registered for `key`, or nil.
func (w *WaitingLines) Get(key string) any {
	w.mu.Lock()
	el := w.lines[key]
	w.mu.Unlock()
	return el
}

// ParseDurationMs parses a CSS duration token value in milliseconds ("300ms", "0.3s", or 0 when invalid/unset; list/glide.ts).
func ParseDurationMs(raw string) float64 {
	value := strings.TrimSpace(raw)
	if value == "" {
		return 0
	}
	if strings.HasSuffix(value, "ms") {
		n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(value, "ms")), 64)
		if err != nil || math.IsNaN(n) {
			return 0
		}
		return n
	}
	numStr := strings.TrimSpace(strings.TrimSuffix(value, "s"))
	n, err := strconv.ParseFloat(numStr, 64)
	if err != nil || math.IsNaN(n) {
		return 0
	}
	return n * 1000
}

// GlideStart computes the initial scrollTop for gliding toward the end from at most one clientHeight before the end (list/glide.ts).
func GlideStart(scrollTop, scrollHeight, clientHeight float64) float64 {
	limit := scrollHeight - 2*clientHeight
	if limit > scrollTop {
		return limit
	}
	return scrollTop
}

// GlidePosition computes the interpolated scrollTop at elapsed `elapsedMs` of `durationMs` on the cubic ease-out curve (list/glide.ts).
func GlidePosition(from, scrollHeight, clientHeight, elapsedMs, durationMs float64) (pos float64, done bool) {
	var t float64
	if durationMs <= 0 {
		t = 1
	} else {
		t = elapsedMs / durationMs
		if t > 1 {
			t = 1
		} else if t < 0 {
			t = 0
		}
	}
	end := scrollHeight - clientHeight
	eased := 1 - math.Pow(1-t, 3)
	return from + (end-from)*eased, t >= 1
}

// OptEpoch represents an optional EpochMs timestamp (`EpochMs | undefined`).
type OptEpoch struct {
	At float64
	Ok bool
}

// String returns a concise representation for debugging.
func (o OptEpoch) String() string {
	if !o.Ok {
		return "none"
	}
	return fmt.Sprintf("%g", o.At)
}
