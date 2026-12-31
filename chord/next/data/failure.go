package data

import (
	"bytes"
	"strings"

	"github.com/Pi-in-Go/PiG/internal/chord/chordjson"
	"github.com/Pi-in-Go/PiG/internal/jsstring"
)

// Ports packages/chord/src/data/failure.ts: failure causes. Transient (the object's own effect failed: retry
// later), broken (its own code, a cycle or authority: retry by hand), waiting (not its fault: no provider, no fitting
// version, a dependency that failed; woken by an event) or denied (an admission refused the caller: woken by the
// decision). The failing stage decides, never the error code.

// FailureKind is the kind of a FailureCause, from the failing stage, never from the error code.
type FailureKind string

// The kinds of FailureCause: transient (the object's own effect failed: retry later), broken (its own code, a cycle or
// authority: retry by hand), waiting (not its fault: no provider, no fitting version, a dependency that failed; woken
// by an event) or denied (its admission, a dependency's or a route's refused the caller (slice 14): no backoff, woken by
// the decision).
const (
	FailureTransient FailureKind = "transient"
	FailureBroken    FailureKind = "broken"
	FailureWaiting   FailureKind = "waiting"
	FailureDenied    FailureKind = "denied"
)

// FailureCause is why an object, or a request, is failed.
type FailureCause struct {
	Kind  FailureKind
	Error *ChordError
}

// KeptCause is cause as a store keeps it: its error an inert copy (KeptChordError); cause itself when it is one already.
func KeptCause(cause FailureCause) FailureCause {
	kept := KeptChordError(cause.Error)
	if kept == cause.Error {
		return cause
	}
	return FailureCause{Kind: cause.Kind, Error: kept}
}

// BrokenOpen marks an open's failure as broken (bad configuration): `return nil, Broken(err)`. Its message is its
// cause's, and Unwrap returns the cause.
type BrokenOpen struct{ cause error }

// Broken marks an open's failure as broken (bad configuration).
func Broken(cause error) error { return &BrokenOpen{cause: cause} }

// Error returns the cause's message.
func (err *BrokenOpen) Error() string { return err.cause.Error() }

// Unwrap returns the cause.
func (err *BrokenOpen) Unwrap() error { return err.cause }

// OpenFailure is the cause of an error returned by an open: broken when it came from Broken, transient otherwise.
func OpenFailure(thrown error, label string) FailureCause {
	if broken, ok := thrown.(*BrokenOpen); ok { //nolint:errorlint // upstream's instanceof: only the marker itself is a broken open
		return FailureCause{Kind: FailureBroken, Error: AsChordError(broken.cause, label)}
	}
	return FailureCause{Kind: FailureTransient, Error: AsChordError(thrown, label)}
}

const (
	// messageLimit is the longest message a `waiting` cause of a dependent carries (telemetry's rule for error messages),
	// in UTF-16 code units as JavaScript counts them.
	messageLimit = 500
	// waitingPrefix is how a dependent's message names its blocker: the nearest one first.
	waitingPrefix = "waiting for "
	// waitingSeparator follows a blocker's label.
	waitingSeparator = ": "
	// clippedMarker marks a clipped label or root.
	clippedMarker = "…"
	// rootLimit is the most of the 500 characters the root cause takes when both are long.
	rootLimit = 320
)

// WaitingFor is the `waiting` cause of a dependent parked on blocker, which failed with err: `unavailable`, its message
// always "waiting for <blocker>: <root cause>" (the root found through any "waiting for …: " of err's message), so a
// ring of waiting attempts passing causes round reaches the same message after one round; within 500 characters, the
// label clipped first, the root only past its share. err is its cause.
func WaitingFor(blocker string, err *ChordError) FailureCause {
	root := rootMessage(err.Message)
	label := blocker
	room := messageLimit - len(waitingPrefix) - len(waitingSeparator)
	if utf16Len(label)+utf16Len(root) > room {
		rootRoom := max(rootLimit, room-utf16Len(label))
		if utf16Len(root) > rootRoom {
			root = clipped(root, rootRoom)
		}
		if utf16Len(label)+utf16Len(root) > room {
			label = clipped(label, room-utf16Len(root))
		}
	}
	message := waitingPrefix + label + waitingSeparator + root
	init := ChordErrorInit{Code: CodeUnavailable, Message: message}
	// A version refusal, here or along the chain, keeps its reason: it heals with another host's reload.
	if err.Code == CodeContractMismatch || (err.Code == CodeUnavailable && err.Reason == ReasonVersion) {
		init.Reason = ReasonVersion
	}
	// A state, not a throw: stackless.
	return FailureCause{Kind: FailureWaiting, Error: Stackless(init, err)}
}

func utf16Len(text string) int { return jsstring.Length(text) }

// clipped is text within length UTF-16 code units, clipped with "…" when longer. JavaScript slices code units; a cut
// through a surrogate pair leaves a lone surrogate, which jsstring holds as WTF-8.
func clipped(text string, length int) string {
	if utf16Len(text) <= length {
		return text
	}
	return jsstring.Slice(text, 0, max(length-1, 0)) + clippedMarker // the marker is one code unit
}

// rootMessage is the root cause in a "waiting for X: root" message: past every leading "waiting for …: ".
func rootMessage(message string) string {
	rest := message
	for {
		tail, ok := strings.CutPrefix(rest, waitingPrefix)
		if !ok {
			break
		}
		_, after, found := strings.Cut(tail, waitingSeparator)
		if !found {
			break
		}
		rest = after
	}
	return rest
}

// SameCause compares a wake's kind, code, reason, message and details. Pi compares the serialized details, not a canonical key: field order and omitted versus null matter.
func SameCause(a, b FailureCause) bool {
	left, right := a.Error, b.Error
	if a.Kind != b.Kind || left.Code != right.Code || left.Reason != right.Reason || left.Message != right.Message || left.HasDetails != right.HasDetails {
		return false
	}
	if !left.HasDetails || left == right {
		return true
	}
	x, err := chordjson.Marshal(left.Details)
	if err != nil {
		return false
	}
	y, err := chordjson.Marshal(right.Details)
	return err == nil && bytes.Equal(x, y)
}
