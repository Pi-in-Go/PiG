package roamapi

import "sync"

// PopupState models a menu's open state that automatically closes when the page
// traverses (Back/Forward) (apps/p4/src/api/v1/web/popup.ts).
type PopupState struct {
	mu      sync.Mutex
	open    bool
	unsub   func()
	nav     HistoryNavigation
	onClose func(bool)
}

// NewPopupState creates a PopupState bound to nav (may be nil in unit tests).
func NewPopupState(nav HistoryNavigation, onChange ...func(bool)) *PopupState {
	var cb func(bool)
	if len(onChange) > 0 {
		cb = onChange[0]
	}
	return &PopupState{nav: nav, onClose: cb}
}

// Open reports whether the popup is currently open.
func (p *PopupState) Open() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.open
}

// SetOpen changes the popup's open state, subscribing to traverse entry changes
// while open and unsubscribing when closed.
func (p *PopupState) SetOpen(open bool) {
	p.mu.Lock()
	if p.open == open {
		p.mu.Unlock()
		return
	}
	p.open = open
	if open && p.nav != nil {
		p.unsub = p.nav.AddEntryChangeListener(func(ev EntryChange) {
			if ev.NavigationType == "traverse" {
				p.SetOpen(false)
			}
		})
	} else if !open && p.unsub != nil {
		unsub := p.unsub
		p.unsub = nil
		p.mu.Unlock()
		unsub()
		if p.onClose != nil {
			p.onClose(false)
		}
		return
	}
	cb := p.onClose
	p.mu.Unlock()
	if cb != nil {
		cb(open)
	}
}

// Close releases any active navigation listener.
func (p *PopupState) Close() {
	p.SetOpen(false)
}
