package roamapi

import (
	"slices"
	"strings"
	"sync"
)

// SheetStateKey is the field in history.state holding a sheet stack's marker.
const SheetStateKey = "p4sheet"

// SheetMarker is the marker stored in history.state for a sheet stack's entry.
type SheetMarker struct {
	Base string
}

// Sheet is one component's handle on the page's sheet stack.
type Sheet struct {
	Open   func(id string, ended ...func())
	Close  func()
	IsOpen func(id string) bool
}

type openSheet struct {
	key   string
	ended func()
}

type openingSheet struct {
	key    string
	ended  func()
	cancel func()
}

// SheetCoordinator coordinates modal sheet stacks in a single history entry
// (apps/p4/src/api/v1/web/sheet.ts).
type SheetCoordinator struct {
	mu        sync.Mutex
	window    HistoryWindow
	history   *PageHistory
	stack     []openSheet
	entry     string
	base      string
	opening   *openingSheet
	listeners map[int]func()
	nextSub   int
}

var (
	sheetCoordinatorsMu sync.Mutex
	sheetCoordinators   = make(map[HistoryWindow]*SheetCoordinator)
)

// SheetsOf returns the singleton SheetCoordinator for win.
func SheetsOf(win HistoryWindow) *SheetCoordinator {
	sheetCoordinatorsMu.Lock()
	defer sheetCoordinatorsMu.Unlock()
	if sc, ok := sheetCoordinators[win]; ok {
		return sc
	}
	sc := NewSheetCoordinator(win)
	sheetCoordinators[win] = sc
	return sc
}

// NewSheetCoordinator creates a SheetCoordinator bound to win.
func NewSheetCoordinator(win HistoryWindow) *SheetCoordinator {
	sc := &SheetCoordinator{
		window:    win,
		history:   HistoryOf(win),
		listeners: make(map[int]func()),
	}
	win.Navigation().AddEntryChangeListener(func(ev EntryChange) {
		sc.history.Operation(func() {
			sc.landed(ev)
		})
	})
	sc.history.OnNavigate(func(here bool) NavigationStep {
		return sc.leave(here)
	})
	if marker, ok := markerOf(win.History().State()); ok {
		sc.history.Operation(func() {
			fromIdx, hasFrom := win.Navigation().ActivationFromIndex()
			sc.pass(marker, fromIdx, hasFrom)
		})
	}
	return sc
}

// Subscribe registers changed for stack updates and returns an unsubscribe func.
func (sc *SheetCoordinator) Subscribe(changed func()) func() {
	sc.mu.Lock()
	id := sc.nextSub
	sc.nextSub++
	sc.listeners[id] = changed
	sc.mu.Unlock()
	return func() {
		sc.mu.Lock()
		delete(sc.listeners, id)
		sc.mu.Unlock()
	}
}

// Stack returns the keys of all open sheets, bottom first.
func (sc *SheetCoordinator) Stack() []string {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	out := make([]string, len(sc.stack))
	for i, s := range sc.stack {
		out[i] = s.key
	}
	return out
}

// Open opens sheet key on top of the stack (or pushes the stack's entry if first).
func (sc *SheetCoordinator) Open(key string, ended ...func()) {
	var endedFn func()
	if len(ended) > 0 {
		endedFn = ended[0]
	}
	sc.history.Operation(func() {
		sc.mu.Lock()
		if (sc.opening != nil && sc.opening.key == key) || sc.isOpenLocked(key) {
			sc.mu.Unlock()
			return
		}
		if len(sc.stack) > 0 {
			next := append(slices.Clone(sc.stack), openSheet{key: key, ended: endedFn})
			sc.setLocked(next)
			sc.mu.Unlock()
			return
		}
		if sc.opening != nil {
			sc.mu.Unlock()
			if endedFn != nil {
				sc.history.Later(endedFn)
			}
			return
		}
		sc.firstLocked(key, endedFn)
	})
}

func (sc *SheetCoordinator) firstLocked(key string, ended func()) {
	opening := &openingSheet{key: key, ended: ended}
	sc.opening = opening
	sc.mu.Unlock()

	nav := sc.window.Navigation()
	cancel := sc.history.PushStack(
		func(state any) map[string]any {
			sc.mu.Lock()
			if cur := nav.CurrentEntry(); cur != nil {
				sc.base = cur.Key
			}
			base := sc.base
			sc.mu.Unlock()
			out := baseState(state)
			out[SheetStateKey] = map[string]any{"base": base}
			return out
		},
		Told{
			Made: func() {
				sc.history.Operation(func() {
					sc.mu.Lock()
					if sc.opening != opening {
						sc.mu.Unlock()
						return
					}
					sc.opening = nil
					if cur := nav.CurrentEntry(); cur != nil {
						sc.entry = cur.Key
					}
					sc.setLocked([]openSheet{{key: key, ended: ended}})
					sc.mu.Unlock()
				})
			},
			NotMade: func() {
				sc.history.Operation(func() {
					sc.mu.Lock()
					sc.endOpeningLocked(opening)
					sc.mu.Unlock()
				})
			},
		},
	)

	sc.mu.Lock()
	opening.cancel = cancel
	sc.mu.Unlock()
}

// Close closes owner's topmost sheet (or opening sheet) and every sheet above it.
func (sc *SheetCoordinator) Close(owner string) {
	prefix := owner + ":"
	sc.history.Operation(func() {
		sc.mu.Lock()
		if sc.opening != nil && strings.HasPrefix(sc.opening.key, prefix) {
			sc.endOpeningLocked(sc.opening)
			sc.mu.Unlock()
			return
		}
		at := -1
		for i := len(sc.stack) - 1; i >= 0; i-- {
			if strings.HasPrefix(sc.stack[i].key, prefix) {
				at = i
				break
			}
		}
		if at != -1 {
			sc.closeToLocked(at)
			return
		}
		sc.mu.Unlock()
	})
}

// Release closes all of owner's open sheets from the lowest one up, plus any opening sheet.
func (sc *SheetCoordinator) Release(owner string) {
	prefix := owner + ":"
	sc.history.Operation(func() {
		sc.mu.Lock()
		if sc.opening != nil && strings.HasPrefix(sc.opening.key, prefix) {
			sc.endOpeningLocked(sc.opening)
		}
		at := -1
		for i, s := range sc.stack {
			if strings.HasPrefix(s.key, prefix) {
				at = i
				break
			}
		}
		if at != -1 {
			sc.closeToLocked(at)
			return
		}
		sc.mu.Unlock()
	})
}

// IsOpen reports whether sheet key is currently open.
func (sc *SheetCoordinator) IsOpen(key string) bool {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	return sc.isOpenLocked(key)
}

func (sc *SheetCoordinator) isOpenLocked(key string) bool {
	for _, s := range sc.stack {
		if s.key == key {
			return true
		}
	}
	return false
}

// OpenOf returns the keys of owner's open sheets, bottom first.
func (sc *SheetCoordinator) OpenOf(owner string) []string {
	prefix := owner + ":"
	sc.mu.Lock()
	defer sc.mu.Unlock()
	var out []string
	for _, s := range sc.stack {
		if strings.HasPrefix(s.key, prefix) {
			out = append(out, s.key)
		}
	}
	return out
}

func (sc *SheetCoordinator) closeToLocked(to int) {
	sc.setLocked(slices.Clone(sc.stack[:to]))
	base := sc.base
	sc.mu.Unlock()
	if to == 0 {
		sc.history.Traverse(base)
	}
}

func (sc *SheetCoordinator) endOpeningLocked(opening *openingSheet) {
	if sc.opening != opening {
		return
	}
	sc.opening = nil
	if opening.cancel != nil {
		opening.cancel()
	}
	if opening.ended != nil {
		sc.history.Later(opening.ended)
	}
}

func (sc *SheetCoordinator) leave(here bool) NavigationStep {
	sc.mu.Lock()
	if sc.opening != nil {
		sc.endOpeningLocked(sc.opening)
	}
	if len(sc.stack) == 0 {
		sc.mu.Unlock()
		if here {
			return StepRenew
		}
		return StepPush
	}
	if !here {
		sc.mu.Unlock()
		return StepReplace
	}
	sc.closeToLocked(0)
	return StepStay
}

func (sc *SheetCoordinator) landed(ev EntryChange) {
	sc.mu.Lock()
	marker, hasMarker := markerOf(sc.window.History().State())
	cur := sc.window.Navigation().CurrentEntry()
	if hasMarker && len(sc.stack) > 0 && cur != nil && cur.Key == sc.entry {
		sc.mu.Unlock()
		return
	}
	sc.setLocked(nil)
	sc.mu.Unlock()
	if hasMarker && ev.NavigationType == "traverse" {
		sc.pass(marker, ev.FromIndex, ev.HasFrom)
	}
}

func (sc *SheetCoordinator) pass(marker SheetMarker, fromIndex int, hasFrom bool) {
	nav := sc.window.Navigation()
	cur := nav.CurrentEntry()
	if cur == nil {
		sc.history.Traverse(marker.Base)
		return
	}
	entries := nav.Entries()
	target := marker.Base
	if hasFrom && cur.Index > fromIndex && cur.Index+1 < len(entries) {
		target = entries[cur.Index+1].Key
	}
	sc.history.Traverse(target)
}

func (sc *SheetCoordinator) setLocked(next []openSheet) {
	if len(next) == len(sc.stack) {
		return
	}
	var gone []openSheet
	if len(next) < len(sc.stack) {
		gone = sc.stack[len(next):]
	}
	sc.stack = next
	for _, fn := range sc.listeners {
		sc.history.Later(fn)
	}
	for _, s := range gone {
		if s.ended != nil {
			sc.history.Later(s.ended)
		}
	}
}

func markerOf(state any) (SheetMarker, bool) {
	m, ok := state.(map[string]any)
	if !ok || m == nil {
		return SheetMarker{}, false
	}
	raw, exists := m[SheetStateKey]
	if !exists || raw == nil {
		return SheetMarker{}, false
	}
	switch v := raw.(type) {
	case SheetMarker:
		if v.Base == "" {
			return SheetMarker{}, false
		}
		return v, true
	case map[string]any:
		base, ok := v["base"].(string)
		if !ok {
			return SheetMarker{}, false
		}
		return SheetMarker{Base: base}, true
	default:
		return SheetMarker{}, false
	}
}

func baseState(state any) map[string]any {
	out := make(map[string]any)
	m, ok := state.(map[string]any)
	if !ok || m == nil {
		return out
	}
	for k, v := range m {
		if k != SheetStateKey {
			out[k] = v
		}
	}
	return out
}
