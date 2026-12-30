package data_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/data"
)

type pluginCustomError struct {
	msg   string
	cause error
	state *int
}

func (e *pluginCustomError) Error() string { return e.msg }
func (e *pluginCustomError) Unwrap() error { return e.cause }

type panickingError struct{}

func (panickingError) Error() string { panic("getter exploded") }

type uncomparableError struct {
	msg  string
	data []string
}

func (e uncomparableError) Error() string { return e.msg }

func TestKeptErrorAndKeptCause(t *testing.T) {
	t.Run("drops plugin error class while preserving message and cause chain", func(t *testing.T) {
		secret := 42
		inner := &pluginCustomError{msg: "inner failure", state: &secret}
		outer := data.NewChordError(data.ChordErrorInit{Code: data.CodeUnavailable, Message: "outer"}, inner)

		kept := data.KeptError(outer)
		ce, ok := data.IsChordError(kept)
		if !ok {
			t.Fatalf("KeptError(*ChordError) = %T, want *ChordError", kept)
		}
		if ce == outer {
			t.Fatal("KeptError returned original mutable ChordError instead of inert copy")
		}
		if ce.Code != data.CodeUnavailable || ce.Message != "outer" {
			t.Fatalf("copied ChordError = %+v", ce)
		}
		if ce.Cause == nil || ce.Cause.Error() != "inner failure" {
			t.Fatalf("copied cause = %v", ce.Cause)
		}
		if _, isPlugin := ce.Cause.(*pluginCustomError); isPlugin { //nolint:errorlint // exact concrete type check
			t.Fatal("KeptError retained plugin error struct in cause")
		}
		// Already-inert copy is returned as-is.
		if data.KeptError(kept) != kept { //nolint:errorlint // exact pointer identity check
			t.Fatal("KeptError copied an already-inert error")
		}
	})

	t.Run("stackless without cause is already inert, with cause is copied", func(t *testing.T) {
		noCause := data.Stackless(data.ChordErrorInit{Code: data.CodeReleased, Reason: data.ReasonClosed, Message: "closed"}, nil)
		if data.KeptError(noCause) != noCause { //nolint:errorlint // exact pointer identity check
			t.Fatal("Stackless without cause should be kept as-is")
		}
		withCause := data.Stackless(data.ChordErrorInit{Code: data.CodeUnavailable, Message: "waiting"}, &pluginCustomError{msg: "boom"})
		if data.KeptError(withCause) == withCause { //nolint:errorlint // exact pointer identity check
			t.Fatal("Stackless with non-inert cause should be copied")
		}
	})

	t.Run("handles cyclic causes, shared causes, multi-errors, uncomparable errors, and panicking errors", func(t *testing.T) {
		a := &pluginCustomError{msg: "a"}
		b := &pluginCustomError{msg: "b", cause: a}
		a.cause = b // cycle
		keptCycle := data.KeptError(a)
		if keptCycle.Error() != "a" {
			t.Fatalf("cycle root = %q", keptCycle.Error())
		}
		unwrapped := errors.Unwrap(keptCycle)
		if unwrapped == nil || unwrapped.Error() != "b" {
			t.Fatalf("cycle child = %v", unwrapped)
		}
		if errors.Unwrap(unwrapped) != keptCycle { //nolint:errorlint // exact pointer identity check for cycle preservation
			t.Fatal("cycle link not preserved in inert copy")
		}

		joined := errors.Join(errors.New("one"), errors.New("two"))
		keptJoined := data.KeptError(joined)
		if !strings.Contains(keptJoined.Error(), "one") || !strings.Contains(keptJoined.Error(), "two") {
			t.Fatalf("kept joined = %q", keptJoined.Error())
		}

		uncomp := uncomparableError{msg: "uncomp", data: []string{"x"}}
		if got := data.KeptError(uncomp); got.Error() != "uncomp" {
			t.Fatalf("kept uncomparable = %q", got.Error())
		}

		if got := data.KeptError(panickingError{}); got.Error() != "an error that could not be read" {
			t.Fatalf("kept panicking = %q", got.Error())
		}

		if data.KeptError(context.Canceled) != context.Canceled { //nolint:errorlint // exact pointer identity check
			t.Fatal("context.Canceled should be returned as-is")
		}
	})

	t.Run("KeptCause copies non-inert cause and keeps inert cause", func(t *testing.T) {
		cause := data.FailureCause{
			Kind:  data.FailureTransient,
			Error: data.NewChordError(data.ChordErrorInit{Code: data.CodeUnavailable, Message: "oops"}, &pluginCustomError{msg: "inner"}),
		}
		kept := data.KeptCause(cause)
		if kept.Kind != cause.Kind || kept.Error == cause.Error || kept.Error.Message != "oops" {
			t.Fatalf("KeptCause = %+v", kept)
		}
		if data.KeptCause(kept) != kept {
			t.Fatal("KeptCause should return already-inert cause unchanged")
		}
	})

	t.Run("ThrownMessage never panics", func(t *testing.T) {
		if got := data.ThrownMessage(errors.New("hello")); got != "hello" {
			t.Fatalf("ThrownMessage(error) = %q", got)
		}
		if got := data.ThrownMessage(123); got != "123" {
			t.Fatalf("ThrownMessage(int) = %q", got)
		}
		if got := data.ThrownMessage(panickingError{}); !strings.HasPrefix(got, "[an unprintable ") {
			t.Fatalf("ThrownMessage(panicking) = %q", got)
		}
		ce := data.AsChordError(panickingError{}, "op")
		if !strings.Contains(ce.Message, "op: [an unprintable ") {
			t.Fatalf("AsChordError(panicking) = %q", ce.Message)
		}
	})

	t.Run("ChordErrorFromJson returns inert error", func(t *testing.T) {
		ce, err := data.ChordErrorFromJson(map[string]any{"code": "gone", "message": "bye"})
		if err != nil {
			t.Fatalf("ChordErrorFromJson: %v", err)
		}
		if data.KeptError(ce) != ce { //nolint:errorlint // exact pointer identity check
			t.Fatal("ChordErrorFromJson should return an inert ChordError")
		}
	})
}
