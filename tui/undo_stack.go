package tui

// undo_stack.go: generic undo stack.
//
// Ports upstream packages/tui/src/undo-stack.ts.

// UndoStackLimit is the maximum number of undo steps retained.
const UndoStackLimit = 1000

// UndoStack stores detached state snapshots for undo/redo style flows.
// Holds at most UndoStackLimit snapshots; pushing more drops the oldest.
type UndoStack[S any] struct {
	stack []S
}

// Push stores a snapshot, dropping the oldest snapshot when full.
func (u *UndoStack[S]) Push(state S) {
	if len(u.stack) >= UndoStackLimit {
		copy(u.stack, u.stack[1:])
		u.stack[len(u.stack)-1] = state
		return
	}
	u.stack = append(u.stack, state)
}

// Pop returns the most recent snapshot.
func (u *UndoStack[S]) Pop() (S, bool) {
	var zero S
	if len(u.stack) == 0 {
		return zero, false
	}
	last := u.stack[len(u.stack)-1]
	u.stack[len(u.stack)-1] = zero
	u.stack = u.stack[:len(u.stack)-1]
	return last, true
}

// Clear removes all snapshots.
func (u *UndoStack[S]) Clear() {
	u.stack = nil
}

// Len reports the number of snapshots.
func (u *UndoStack[S]) Len() int { return len(u.stack) }
