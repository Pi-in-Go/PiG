package hostbridge

import (
	"fmt"
	"sync"
)

// BackgroundContext mirrors BACKGROUND_CONTEXT in shim-v1.ts (unused by stand-in error reporting).
// Upstream: apps/p4/plugins/host-bridge/spec/fixture/shim-v1.ts (`BACKGROUND_CONTEXT`).
var BackgroundContext any = nil

// FormatErrorReport formats an error report in the exact format logged by shim-v1.ts:
// `<what>: <error>`.
// Upstream: apps/p4/plugins/host-bridge/spec/fixture/shim-v1.ts (`reportError`).
func FormatErrorReport(what string, err any) string {
	switch e := err.(type) {
	case string:
		return what + ": " + e
	case error:
		return what + ": " + e.Error()
	default:
		return fmt.Sprintf("%s: %v", what, err)
	}
}

// ReportError logs an unawaited failure via sink (standing in for console.error in the stand-in).
// Upstream: apps/p4/plugins/host-bridge/spec/fixture/shim-v1.ts (`reportError`).
func ReportError(what string, err any, _ any, sink func(string)) {
	if sink != nil {
		sink(FormatErrorReport(what, err))
	}
}

// CompiledSchema represents a schema compiled once per schema instance so repeated checks do not
// re-read the schema definition (as verified by build.test.ts).
// Upstream: apps/p4/plugins/host-bridge/spec/fixture/shim-v1.ts (`checkValue`).
type CompiledSchema struct {
	Compile func() func(value any) string
}

// ValidatorCache compiles each *CompiledSchema at most once and reuses its validator function.
// Upstream: apps/p4/plugins/host-bridge/spec/fixture/shim-v1.ts (`checkValue`).
type ValidatorCache struct {
	mu    sync.Mutex
	cache map[*CompiledSchema]func(any) string
}

// NewValidatorCache creates a fresh ValidatorCache.
func NewValidatorCache() *ValidatorCache {
	return &ValidatorCache{
		cache: make(map[*CompiledSchema]func(any) string),
	}
}

// CheckValue validates value against schema, compiling schema on its first use and caching the
// compiled validator for all subsequent checks. Returns "" when valid or a diagnostic message.
func (c *ValidatorCache) CheckValue(schema *CompiledSchema, value any) string {
	if schema == nil || schema.Compile == nil {
		return "invalid schema"
	}
	c.mu.Lock()
	fn, ok := c.cache[schema]
	if !ok {
		fn = schema.Compile()
		c.cache[schema] = fn
	}
	c.mu.Unlock()
	return fn(value)
}

// HistoryDriver models the browser history methods used by shim-v1-web.ts (`history.pushState` /
// `history.replaceState`).
// Upstream: apps/p4/plugins/host-bridge/spec/fixture/shim-v1-web.ts.
type HistoryDriver interface {
	PushState(path string)
	ReplaceState(path string)
}

// Navigate goes to path in a new history entry (`history.pushState(null, "", path)`).
// Upstream: apps/p4/plugins/host-bridge/spec/fixture/shim-v1-web.ts (`navigate`).
func Navigate(history HistoryDriver, path string) {
	if history != nil {
		history.PushState(path)
	}
}

// Redirect replaces the current history entry with path (`history.replaceState(null, "", path)`).
// Upstream: apps/p4/plugins/host-bridge/spec/fixture/shim-v1-web.ts (`redirect`).
func Redirect(history HistoryDriver, path string) {
	if history != nil {
		history.ReplaceState(path)
	}
}

// MemoryHistory is an in-memory HistoryDriver recording pushed/replaced paths for unit tests.
type MemoryHistory struct {
	Entries []string
	Index   int
}

// NewMemoryHistory initializes MemoryHistory at initialPath.
func NewMemoryHistory(initialPath string) *MemoryHistory {
	return &MemoryHistory{
		Entries: []string{initialPath},
		Index:   0,
	}
}

// Current returns the active route path.
func (h *MemoryHistory) Current() string {
	if len(h.Entries) == 0 || h.Index < 0 || h.Index >= len(h.Entries) {
		return ""
	}
	return h.Entries[h.Index]
}

// PushState truncates forward entries and appends path as a new history entry.
func (h *MemoryHistory) PushState(path string) {
	if h.Index+1 < len(h.Entries) {
		h.Entries = h.Entries[:h.Index+1]
	}
	h.Entries = append(h.Entries, path)
	h.Index = len(h.Entries) - 1
}

// ReplaceState overwrites the current history entry with path.
func (h *MemoryHistory) ReplaceState(path string) {
	if len(h.Entries) == 0 {
		h.Entries = []string{path}
		h.Index = 0
		return
	}
	h.Entries[h.Index] = path
}
