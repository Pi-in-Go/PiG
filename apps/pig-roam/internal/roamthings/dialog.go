package roamthings

import "sync"

// Dialog sheet lifecycle controller (`useDialog`): opens under sheet ID `"dialog"`
// and invokes onClose exactly once when the sheet ends (closed, cancelled, or never opened).
// Upstream: apps/p4/src/things/dialog.ts.

// DialogSheetID is the dialog's sheet identifier ("dialog").
const DialogSheetID = "dialog"

// SheetHost abstracts the page's sheet stack used by DialogController.
type SheetHost interface {
	Open(id string, onEnded func()) func()
	IsOpen(id string) bool
}

// DialogController manages one dialog's mount/unmount and single-fire onClose guarantee.
type DialogController struct {
	host    SheetHost
	mu      sync.Mutex
	onClose func()
	closed  bool
	cleanup func()
}

// OpenDialog opens DialogSheetID on host, calling onClose at most once when the sheet ends.
func OpenDialog(host SheetHost, onClose func()) *DialogController {
	d := &DialogController{host: host, onClose: onClose}
	if host != nil {
		d.cleanup = host.Open(DialogSheetID, func() {
			d.fireClosed()
		})
	}
	return d
}

// SetOnClose updates the close callback (matching React ref updated on every render).
func (d *DialogController) SetOnClose(onClose func()) {
	d.mu.Lock()
	d.onClose = onClose
	d.mu.Unlock()
}

// IsOpen reports whether DialogSheetID is currently open on host.
func (d *DialogController) IsOpen() bool {
	if d.host == nil {
		return false
	}
	return d.host.IsOpen(DialogSheetID)
}

// Unmount releases the dialog's sheet registration.
func (d *DialogController) Unmount() {
	d.mu.Lock()
	cleanup := d.cleanup
	d.cleanup = nil
	d.mu.Unlock()
	if cleanup != nil {
		cleanup()
	}
}

func (d *DialogController) fireClosed() {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	d.closed = true
	cb := d.onClose
	d.mu.Unlock()
	if cb != nil {
		cb()
	}
}
