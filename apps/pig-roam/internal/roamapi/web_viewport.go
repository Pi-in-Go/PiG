package roamapi

import "sync"

// Viewport breakpoint and tracker (apps/p4/src/api/v1/web/viewport.ts).

const (
	// NarrowViewportQuery is the CSS media query for phone-width viewports (< 48rem).
	NarrowViewportQuery = "(width < 48rem)"
	// NarrowViewportMaxPx is the pixel equivalent of 48rem at a 16px root font size (768px).
	NarrowViewportMaxPx = 768
)

// IsNarrowViewport reports whether widthPx falls below 48rem (768px).
func IsNarrowViewport(widthPx int) bool {
	return widthPx < NarrowViewportMaxPx
}

// ViewportTracker tracks whether the viewport is narrow and notifies subscribers
// when crossing the 48rem boundary.
type ViewportTracker struct {
	mu          sync.Mutex
	narrow      bool
	listeners   map[int]func()
	nextID      int
	queryMade   int
	initialized bool
}

// NewViewportTracker creates a ViewportTracker initialized at widthPx.
func NewViewportTracker(widthPx int) *ViewportTracker {
	return &ViewportTracker{
		narrow:    IsNarrowViewport(widthPx),
		listeners: make(map[int]func()),
	}
}

// IsNarrow returns whether the viewport is currently narrow, lazily initializing
// the single underlying query on first read.
func (v *ViewportTracker) IsNarrow() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.initialized {
		v.initialized = true
		v.queryMade++
	}
	return v.narrow
}

// QueryMadeCount returns how many times the underlying media query was created (0 or 1).
func (v *ViewportTracker) QueryMadeCount() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.queryMade
}

// Resize updates the viewport width and notifies subscribers if narrow status changed.
func (v *ViewportTracker) Resize(widthPx int) {
	v.mu.Lock()
	if !v.initialized {
		v.initialized = true
		v.queryMade++
	}
	next := IsNarrowViewport(widthPx)
	if next == v.narrow {
		v.mu.Unlock()
		return
	}
	v.narrow = next
	cbs := make([]func(), 0, len(v.listeners))
	for _, fn := range v.listeners {
		cbs = append(cbs, fn)
	}
	v.mu.Unlock()
	for _, fn := range cbs {
		fn()
	}
}

// Subscribe registers fn to run when crossing 48rem and returns an unsubscribe func.
func (v *ViewportTracker) Subscribe(fn func()) func() {
	v.mu.Lock()
	if !v.initialized {
		v.initialized = true
		v.queryMade++
	}
	id := v.nextID
	v.nextID++
	v.listeners[id] = fn
	v.mu.Unlock()
	return func() {
		v.mu.Lock()
		delete(v.listeners, id)
		v.mu.Unlock()
	}
}
