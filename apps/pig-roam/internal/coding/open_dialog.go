package coding

// Upstream apps/p4/plugins/coding/open-dialog.ts: closing the one dialog a part
// of the coding app shows: a dialog's close clears the open dialog only while
// it is still that one, so a dialog ending late leaves any dialog opened since.

// DialogState holds at most one open dialog of type T.
type DialogState[T comparable] struct {
	open    T
	hasOpen bool
}

// NewDialogState creates a DialogState with no dialog open.
func NewDialogState[T comparable]() *DialogState[T] {
	return &DialogState[T]{}
}

// NewOpenDialogState creates a DialogState initially open to initial.
func NewOpenDialogState[T comparable](initial T) *DialogState[T] {
	return &DialogState[T]{open: initial, hasOpen: true}
}

// Open returns the currently open dialog and true, or zero and false when none is open.
func (d *DialogState[T]) Open() (T, bool) {
	return d.open, d.hasOpen
}

// Set opens dialog v.
func (d *DialogState[T]) Set(v T) {
	d.open = v
	d.hasOpen = true
}

// Clear closes whatever dialog is currently open.
func (d *DialogState[T]) Clear() {
	var zero T
	d.open = zero
	d.hasOpen = false
}

// CloseOf returns a close callback for dialog which: it clears state only if
// state is still open to which.
func CloseOf[T comparable](state *DialogState[T], which T) func() {
	return func() {
		if state != nil && state.hasOpen && state.open == which {
			state.Clear()
		}
	}
}
