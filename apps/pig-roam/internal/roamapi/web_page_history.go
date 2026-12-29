package roamapi

import (
	"context"
	"net/url"
	"slices"
	"sync"
)

// PageHistory: single owner of page history moves, queuing moves behind
// active traversals and preventing duplicate adjacent entries
// (apps/p4/src/api/v1/web/page-history.ts).

// HistoryEntry models an entry in the browser's Navigation API.
type HistoryEntry struct {
	Key   string
	Index int
	URL   string
	State any
}

// NavigationEvent models a Navigation API "navigate" event.
type NavigationEvent struct {
	NavigationType string
	Info           any
}

// EntryChange models a Navigation API "currententrychange" event.
type EntryChange struct {
	NavigationType string
	FromIndex      int
	HasFrom        bool
}

// TraverseResult notifies when a traversal commits.
type TraverseResult struct {
	Committed <-chan error
}

// HistoryNavigation abstracts the browser Navigation API used by PageHistory and SheetCoordinator.
type HistoryNavigation interface {
	CurrentEntry() *HistoryEntry
	Entries() []HistoryEntry
	ActivationFromIndex() (int, bool)
	TraverseTo(key string, info any) TraverseResult
	AddNavigateListener(fn func(NavigationEvent)) func()
	AddEntryChangeListener(fn func(EntryChange)) func()
}

// HistoryAPI abstracts window.history state methods.
type HistoryAPI interface {
	State() any
	PushState(state any, url string) error
	ReplaceState(state any, url string) error
}

// HistoryWindow combines HistoryAPI and HistoryNavigation.
type HistoryWindow interface {
	History() HistoryAPI
	Navigation() HistoryNavigation
}

// EntryState builds the state for a new history entry from the current state.
type EntryState func(current any) map[string]any

// ReplaceState builds the state for a replace move; returning ok=false writes nothing.
type ReplaceState func(current any) (state map[string]any, write bool)

// Told notifies a pushStack caller whether its entry was made or dropped/refused.
type Told struct {
	Made    func()
	NotMade func()
}

// NavigationStep describes how a navigation interacts with open sheets.
type NavigationStep string

const (
	StepPush    NavigationStep = "push"
	StepReplace NavigationStep = "replace"
	StepRenew   NavigationStep = "renew"
	StepStay    NavigationStep = "stay"
)

type moveKind string

const (
	movePush     moveKind = "push"
	moveReplace  moveKind = "replace"
	moveTraverse moveKind = "traverse"
)

type historyMove struct {
	kind    moveKind
	url     string
	state   EntryState
	replace ReplaceState
	told    *Told
	key     string
}

type ownNavigationInfo struct{ token string }

var ownNavInfo = &ownNavigationInfo{token: "pi.history"}

// PageHistory serializes history mutations for one HistoryWindow.
type PageHistory struct {
	mu         sync.Mutex
	window     HistoryWindow
	waiting    []*historyMove
	traversing bool
	leave      func(here bool) NavigationStep
	depth      int
	later      []func()
	onReport   func(string, error)
}

var (
	historyOwnersMu sync.Mutex
	historyOwners   = make(map[HistoryWindow]*PageHistory)
)

// HistoryOf returns the singleton PageHistory for win.
func HistoryOf(win HistoryWindow) *PageHistory {
	historyOwnersMu.Lock()
	defer historyOwnersMu.Unlock()
	if owner, ok := historyOwners[win]; ok {
		return owner
	}
	owner := NewPageHistory(win)
	historyOwners[win] = owner
	return owner
}

// NewPageHistory creates a PageHistory bound to win.
func NewPageHistory(win HistoryWindow) *PageHistory {
	ph := &PageHistory{
		window: win,
		onReport: func(what string, err error) {
			ReportError(what, err, context.Background())
		},
	}
	win.Navigation().AddNavigateListener(func(ev NavigationEvent) {
		ph.Operation(func() {
			if ev.NavigationType == "traverse" && ev.Info != ownNavInfo {
				ph.dropWaitingLocked()
			}
		})
	})
	return ph
}

// Operation runs fn as an atomic history operation, flushing deferred callbacks
// once the outermost operation finishes (even if fn panics).
func (ph *PageHistory) Operation(fn func()) {
	ph.mu.Lock()
	ph.depth++
	ph.mu.Unlock()

	defer func() {
		ph.mu.Lock()
		ph.depth--
		var callbacks []func()
		if ph.depth == 0 && len(ph.later) > 0 {
			callbacks = ph.later
			ph.later = nil
		}
		ph.mu.Unlock()
		for _, cb := range callbacks {
			ph.deliver(cb)
		}
	}()

	fn()
}

// Later schedules callback to run once the outermost Operation finishes, or
// immediately if outside any Operation.
func (ph *PageHistory) Later(callback func()) {
	if callback == nil {
		return
	}
	ph.mu.Lock()
	if ph.depth > 0 {
		ph.later = append(ph.later, callback)
		ph.mu.Unlock()
		return
	}
	ph.mu.Unlock()
	ph.deliver(callback)
}

// Push navigates to targetURL, letting sheets leave first via OnNavigate.
func (ph *PageHistory) Push(targetURL string, state EntryState) {
	ph.Operation(func() {
		ph.mu.Lock()
		here := !ph.traversing && ph.isHereLocked(targetURL)
		leave := ph.leave
		ph.mu.Unlock()

		var step NavigationStep
		if leave != nil {
			step = leave(here)
		} else if here {
			step = StepRenew
		} else {
			step = StepPush
		}
		if step == StepStay {
			return
		}
		kind := moveKind(step)
		if step == StepRenew {
			kind = moveReplace
		}
		m := &historyMove{kind: kind, url: targetURL}
		if kind == movePush {
			m.state = state
		} else {
			m.replace = func(cur any) (map[string]any, bool) {
				if state == nil {
					return map[string]any{}, true
				}
				return state(cur), true
			}
		}
		ph.ask(m)
	})
}

// PushStack pushes a sheet-stack entry over the current one, notifying told and
// returning a cancel function that drops the move if still waiting.
func (ph *PageHistory) PushStack(state EntryState, told Told) func() {
	t := told
	m := &historyMove{kind: movePush, url: "", state: state, told: &t}
	ph.Operation(func() {
		ph.ask(m)
	})
	return func() {
		ph.mu.Lock()
		defer ph.mu.Unlock()
		for i, w := range ph.waiting {
			if w == m {
				ph.waiting = slices.Delete(ph.waiting, i, i+1)
				return
			}
		}
	}
}

// Replace updates the current entry's address and state in place.
func (ph *PageHistory) Replace(targetURL string, state ReplaceState) {
	ph.Operation(func() {
		ph.ask(&historyMove{kind: moveReplace, url: targetURL, replace: state})
	})
}

// Traverse traverses to entry key.
func (ph *PageHistory) Traverse(key string) {
	ph.Operation(func() {
		ph.ask(&historyMove{kind: moveTraverse, key: key})
	})
}

// OnNavigate registers how a navigation leaves open sheets.
func (ph *PageHistory) OnNavigate(leave func(here bool) NavigationStep) {
	ph.mu.Lock()
	defer ph.mu.Unlock()
	ph.leave = leave
}

func (ph *PageHistory) ask(m *historyMove) {
	ph.mu.Lock()
	if !ph.traversing {
		ph.mu.Unlock()
		ph.make(m)
		return
	}
	if m.kind != moveReplace {
		ph.waiting = append(ph.waiting, m)
		ph.mu.Unlock()
		return
	}
	at := 0
	for i := len(ph.waiting) - 1; i >= 0; i-- {
		if ph.waiting[i].kind == moveTraverse {
			at = i + 1
			break
		}
	}
	for at < len(ph.waiting) && ph.waiting[at].kind == moveReplace {
		at++
	}
	ph.waiting = slices.Insert(ph.waiting, at, m)
	ph.mu.Unlock()
}

func (ph *PageHistory) make(m *historyMove) {
	hist := ph.window.History()
	nav := ph.window.Navigation()
	switch m.kind {
	case movePush, moveReplace:
		var below string
		if m.kind == moveReplace {
			below = ph.below(m.url)
		}
		var state map[string]any
		if m.kind == movePush {
			if m.state != nil {
				state = m.state(hist.State())
			}
		} else {
			var write bool
			if m.replace != nil {
				state, write = m.replace(hist.State())
			}
			if !write {
				return
			}
		}
		var err error
		if m.kind == movePush {
			err = hist.PushState(state, m.url)
		} else {
			err = hist.ReplaceState(state, m.url)
		}
		if err != nil {
			if m.kind == movePush && m.told != nil && m.told.NotMade != nil {
				ph.Later(m.told.NotMade)
			}
			if ph.onReport != nil {
				ph.onReport("pig-roam web: the browser refused a history write", err)
			}
			return
		}
		if m.kind == movePush && m.told != nil && m.told.Made != nil {
			ph.Later(m.told.Made)
		}
		if below != "" {
			ph.make(&historyMove{kind: moveTraverse, key: below})
		}
	case moveTraverse:
		cur := nav.CurrentEntry()
		if cur != nil && cur.Key == m.key {
			return
		}
		ph.mu.Lock()
		ph.traversing = true
		ph.mu.Unlock()

		res := nav.TraverseTo(m.key, ownNavInfo)
		over := func() {
			ph.Operation(func() {
				ph.mu.Lock()
				ph.traversing = false
				ph.mu.Unlock()
				ph.run()
			})
		}
		if res.Committed == nil {
			over()
			return
		}
		go func() {
			<-res.Committed
			over()
		}()
	}
}

func (ph *PageHistory) run() {
	for {
		ph.mu.Lock()
		if ph.traversing || len(ph.waiting) == 0 {
			ph.mu.Unlock()
			return
		}
		next := ph.waiting[0]
		ph.waiting = ph.waiting[1:]
		ph.mu.Unlock()
		ph.make(next)
	}
}

func (ph *PageHistory) isHereLocked(rawURL string) bool {
	cur := ph.window.Navigation().CurrentEntry()
	if cur == nil || cur.URL == "" {
		return false
	}
	here, err1 := url.Parse("http://page" + cur.URL)
	if u, err := url.Parse(cur.URL); err == nil && u.Scheme != "" {
		here = u
	} else if err1 != nil {
		return false
	}
	target, err2 := here.Parse(rawURL)
	if err2 != nil {
		return false
	}
	return sameAddress(target, here)
}

func (ph *PageHistory) below(rawURL string) string {
	if rawURL == "" {
		return ""
	}
	nav := ph.window.Navigation()
	cur := nav.CurrentEntry()
	if cur == nil || cur.URL == "" || cur.Index <= 0 {
		return ""
	}
	entries := nav.Entries()
	if cur.Index-1 >= len(entries) {
		return ""
	}
	below := entries[cur.Index-1]
	if below.URL == "" {
		return ""
	}
	base, _ := url.Parse("http://page")
	here, err1 := base.Parse(cur.URL)
	to, err2 := here.Parse(rawURL)
	back, err3 := here.Parse(below.URL)
	if err1 != nil || err2 != nil || err3 != nil {
		return ""
	}
	if !sameAddress(to, here) && sameAddress(to, back) {
		return below.Key
	}
	return ""
}

func (ph *PageHistory) dropWaitingLocked() {
	dropped := ph.waiting
	ph.waiting = nil
	for _, m := range dropped {
		if m.kind == movePush && m.told != nil && m.told.NotMade != nil {
			cb := m.told.NotMade
			if ph.depth > 0 {
				ph.later = append(ph.later, cb)
			} else {
				go ph.deliver(cb)
			}
		}
	}
}

func (ph *PageHistory) deliver(cb func()) {
	defer func() {
		if r := recover(); r != nil && ph.onReport != nil {
			ph.onReport("pig-roam web: a history callback failed", errFromPanic(r))
		}
	}()
	cb()
}

func errFromPanic(r any) error {
	if e, ok := r.(error); ok {
		return e
	}
	return &SafeError{Code: "panic", Message: ErrorLine(r)}
}

func sameAddress(a, b *url.URL) bool {
	return a.Scheme == b.Scheme && a.Host == b.Host && a.EscapedPath() == b.EscapedPath() && a.RawQuery == b.RawQuery
}
