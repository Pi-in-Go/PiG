package data

import (
	"context"
	"errors"
	"reflect"
)

// Ports packages/chord/src/data/kept.ts (design §5, "A kept error keeps no code"):
//   - HandedOut(err): for an error handed to app code now (in Go, errors keep no V8 frame receivers, so err is returned).
//   - KeptError(err) / KeptChordError(err): for an error Chord stores or tells later (an inert copy carrying only
//     platform error types, message text, JSON data, and copied causes, holding nothing of plugin code or closures).

// HandedOut returns err for immediate hand-off to app code. Upstream formats V8 stacks to text so frames release their
// receivers; Go errors retain no receivers, so err is returned as-is.
func HandedOut(err error) error { return err }

// keptStdError is an inert copy of a non-Chord, non-Plugin error with an optional copied cause.
type keptStdError struct {
	message string
	cause   error
}

func (e *keptStdError) Error() string { return e.message }
func (e *keptStdError) Unwrap() error { return e.cause }

// keptMultiError is an inert copy of a multi-error (interface{ Unwrap() []error }).
type keptMultiError struct {
	message string
	errs    []error
}

func (e *keptMultiError) Error() string   { return e.message }
func (e *keptMultiError) Unwrap() []error { return e.errs }

var (
	unreadableError = &keptStdError{message: "an error that could not be read"}
	errorStringType = reflect.TypeOf(errors.New(""))
)

// isKeptError reports whether err is already an inert platform error that needs no copying. In Go, *errors.errorString
// (errors.New), *PluginError, and a *ChordError with no cause hold only plain strings/JSON data and no stack frames or
// plugin code, so they are already inert.
func isKeptError(err error) bool {
	if err == nil || err == context.Canceled || err == context.DeadlineExceeded { //nolint:errorlint // exact identity check; wrapped plugin errors must still be copied
		return true
	}
	switch e := err.(type) { //nolint:errorlint // exact type check; wrapped plugin errors must still be copied
	case *ChordError:
		return e == nil || e.kept || e.Cause == nil
	case *PluginError:
		return true
	case *keptStdError, *keptMultiError:
		return true
	}
	return reflect.TypeOf(err) == errorStringType
}

// isComparable reports whether err's concrete type can be used as a map key without panicking.
func isComparable(err error) bool {
	t := reflect.TypeOf(err)
	return t != nil && t.Comparable()
}

// KeptChordError returns an inert copy of err, or err itself when it is nil or already inert.
func KeptChordError(err *ChordError) *ChordError {
	if err == nil || err.kept {
		return err
	}
	if copied, ok := KeptError(err).(*ChordError); ok { //nolint:errorlint // KeptError returns the inert *ChordError shell directly
		return copied
	}
	return Stackless(ChordErrorInit{Code: err.Code, Reason: err.Reason, Message: err.Message, Details: err.Details, HasDetails: err.HasDetails}, nil)
}

// KeptError returns an inert copy of err for a store that keeps it or a watch told later: a *ChordError, *PluginError,
// or inert platform error with its message text and copied cause chain (shared and cyclic causes walked iteratively
// without recursion). Never panics; an error that cannot be read becomes an inert error saying so.
func KeptError(err error) (result error) {
	if isKeptError(err) {
		return err
	}
	defer func() {
		// upstream: packages/chord/src/data/kept.ts:keptError
		if recover() != nil {
			result = unreadableError
		}
	}()
	return copiedTree(err)
}

type copyFrame struct {
	original error
	kept     error
}

func copiedTree(root error) error {
	rootShell := shellError(root)
	multi, cause := causesOfError(root)
	if cause == nil && len(multi) == 0 {
		return rootShell
	}
	copies := map[error]error{}
	if isComparable(root) {
		copies[root] = rootShell
	}
	pending := []copyFrame{{original: root, kept: rootShell}}
	link := func(v error) error {
		if v == nil || isKeptError(v) {
			return v
		}
		if isComparable(v) {
			if existing, ok := copies[v]; ok {
				return existing
			}
			sh := shellError(v)
			copies[v] = sh
			pending = append(pending, copyFrame{original: v, kept: sh})
			return sh
		}
		sh := shellError(v)
		pending = append(pending, copyFrame{original: v, kept: sh})
		return sh
	}

	for len(pending) > 0 {
		top := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		errs, c := causesOfError(top.original)
		switch dst := top.kept.(type) { //nolint:errorlint // top.kept is always a freshly constructed shell type
		case *ChordError:
			if c != nil {
				dst.Cause = link(c)
			}
		case *keptStdError:
			if c != nil {
				dst.cause = link(c)
			}
		case *keptMultiError:
			if len(errs) > 0 {
				dst.errs = make([]error, len(errs))
				for i, child := range errs {
					dst.errs[i] = link(child)
				}
			}
		}
	}
	return rootShell
}

func shellError(err error) (res error) {
	defer func() {
		// upstream: packages/chord/src/data/kept.ts:keptError
		if recover() != nil {
			res = unreadableError
		}
	}()
	if ce, ok := IsChordError(err); ok {
		return &ChordError{
			Code:       ce.Code,
			Reason:     ce.Reason,
			Message:    ce.Message,
			Details:    ce.Details,
			HasDetails: ce.HasDetails,
			kept:       true,
		}
	}
	if pe, ok := err.(*PluginError); ok && pe != nil { //nolint:errorlint // upstream's instanceof
		return &PluginError{
			Code:       pe.Code,
			Message:    pe.Message,
			Details:    pe.Details,
			HasDetails: pe.HasDetails,
			kept:       true,
		}
	}
	msg := err.Error()
	if _, ok := err.(interface{ Unwrap() []error }); ok {
		return &keptMultiError{message: msg}
	}
	return &keptStdError{message: msg}
}

func causesOfError(err error) (multi []error, single error) {
	defer func() {
		// upstream: packages/chord/src/data/kept.ts:causesOf
		if recover() != nil {
			multi = nil
			single = nil
		}
	}()
	if m, ok := err.(interface{ Unwrap() []error }); ok {
		return m.Unwrap(), nil
	}
	if u, ok := err.(interface{ Unwrap() error }); ok {
		return nil, u.Unwrap()
	}
	return nil, nil
}
