package transport

import (
	"math"
	"strconv"
	"strings"
	"time"
)

// Radius remote-link reconnect backoff and Retry-After parsing.
// Upstream: apps/roam/plugins/radius/remote-link.ts (6549fef8).

const (
	// RadiusRetryMin is the initial reconnect wait.
	RadiusRetryMin = 1 * time.Second
	// RadiusRetryMax is the normal maximum reconnect wait.
	RadiusRetryMax = 30 * time.Second
	// RadiusOccupiedMax is the longest wait while another host holds the server (5 min).
	RadiusOccupiedMax = 5 * time.Minute
	// RadiusStableDuration is how long a connection must last to reset the backoff to RadiusRetryMin.
	RadiusStableDuration = 60 * time.Second
	// RadiusRetryAfterCap is the maximum wait honored from a Retry-After header (1 hour).
	RadiusRetryAfterCap = 1 * time.Hour
	// RadiusRefusalBodyTimeout is how long a refusal's body may take after its headers.
	RadiusRefusalBodyTimeout = 5 * time.Second
)

// RadiusLinkEndedKind describes how one Radius host link attempt ended.
type RadiusLinkEndedKind string

const (
	RadiusLinkFailed   RadiusLinkEndedKind = "failed"
	RadiusLinkOccupied RadiusLinkEndedKind = "occupied"
	RadiusLinkClosed   RadiusLinkEndedKind = "closed"
	RadiusLinkReplaced RadiusLinkEndedKind = "replaced"
)

// RadiusLinkEnded records how one Radius host link attempt ended.
type RadiusLinkEnded struct {
	Kind   RadiusLinkEndedKind
	Wait   time.Duration
	Lasted time.Duration
}

// RadiusLinkBackoff computes reconnect waits: starting at RadiusRetryMin, doubling to the limit of how the last
// attempt ended (RadiusRetryMax normally, RadiusOccupiedMax while another host holds the server), at least what
// Radius asked for via Retry-After, and up to a quarter longer at random (random in [0, 1]).
type RadiusLinkBackoff struct {
	next time.Duration
}

// NewRadiusLinkBackoff creates a fresh RadiusLinkBackoff starting at RadiusRetryMin.
func NewRadiusLinkBackoff() *RadiusLinkBackoff {
	return &RadiusLinkBackoff{next: RadiusRetryMin}
}

// After returns the wait duration after ended, with random in [0, 1].
func (b *RadiusLinkBackoff) After(ended RadiusLinkEnded, random float64) time.Duration {
	if b.next <= 0 {
		b.next = RadiusRetryMin
	}
	longest := RadiusRetryMax
	var least time.Duration
	switch ended.Kind {
	case RadiusLinkFailed:
		least = ended.Wait
	case RadiusLinkOccupied:
		longest = RadiusOccupiedMax
		least = ended.Wait
	case RadiusLinkClosed, RadiusLinkReplaced:
		if ended.Lasted >= RadiusStableDuration {
			b.next = RadiusRetryMin
		}
	}
	wait := max(min(b.next, longest), least)
	b.next = min(b.next*2, longest)
	return time.Duration(math.Round(float64(wait) * (1.0 + random/4.0)))
}

// RadiusRetryAfter parses a refusal's Retry-After header in seconds (digits only, capped at 1 hour);
// without a valid digits-only header, returns 60s for HTTP 429 and 0 for any other status.
func RadiusRetryAfter(status int, header string) time.Duration {
	digits := strings.TrimSpace(header)
	if digits != "" && isASCIIDigits(digits) {
		secs, err := strconv.ParseUint(digits, 10, 64)
		if err != nil || secs > uint64(RadiusRetryAfterCap/time.Second) {
			return RadiusRetryAfterCap
		}
		return time.Duration(secs) * time.Second
	}
	if status == 429 {
		return 60 * time.Second
	}
	return 0
}

func isASCIIDigits(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
