package transport

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRadiusRetryAfter(t *testing.T) {
	if got := RadiusRetryAfter(503, " 120 "); got != 120*time.Second {
		t.Fatalf("503 ' 120 ' = %v, want 120s", got)
	}
	if got := RadiusRetryAfter(503, strings.Repeat("9", 310)); got != 3600*time.Second {
		t.Fatalf("503 overflow = %v, want 3600s", got)
	}
	if got := RadiusRetryAfter(429, "1e3"); got != 60*time.Second {
		t.Fatalf("429 '1e3' = %v, want 60s", got)
	}
	if got := RadiusRetryAfter(429, ""); got != 60*time.Second {
		t.Fatalf("429 empty = %v, want 60s", got)
	}
	if got := RadiusRetryAfter(503, "Wed, 21 Oct 2015 07:28:00 GMT"); got != 0 {
		t.Fatalf("503 HTTP-date = %v, want 0", got)
	}
}

func TestRadiusLinkBackoff(t *testing.T) {
	waits := func(random float64, ended ...RadiusLinkEnded) []int64 {
		b := NewRadiusLinkBackoff()
		out := make([]int64, len(ended))
		for i, e := range ended {
			out[i] = int64(b.After(e, random) / time.Second)
		}
		return out
	}

	failed := func(wait time.Duration) RadiusLinkEnded {
		return RadiusLinkEnded{Kind: RadiusLinkFailed, Wait: wait}
	}
	occupied := func(wait time.Duration) RadiusLinkEnded {
		return RadiusLinkEnded{Kind: RadiusLinkOccupied, Wait: wait}
	}
	closed := func(lasted time.Duration) RadiusLinkEnded {
		return RadiusLinkEnded{Kind: RadiusLinkClosed, Lasted: lasted}
	}

	// Doubles from 1 to 30 s, and to 5 min while another host holds the server.
	if got := waits(0, failed(0), failed(0), failed(0), failed(0), failed(0), failed(0), failed(0)); !slices.Equal(got, []int64{1, 2, 4, 8, 16, 30, 30}) {
		t.Fatalf("failed waits = %v", got)
	}
	occSeq := make([]RadiusLinkEnded, 11)
	for i := range occSeq {
		occSeq[i] = occupied(0)
	}
	if got := waits(0, occSeq...); !slices.Equal(got, []int64{1, 2, 4, 8, 16, 32, 64, 128, 256, 300, 300}) {
		t.Fatalf("occupied waits = %v", got)
	}
	if got := waits(0, append(occSeq, failed(0))...); got[len(got)-1] != 30 {
		t.Fatalf("occupied then failed = %d, want 30", got[len(got)-1])
	}

	// At least what Radius asked for.
	if got := waits(0, failed(60*time.Second), failed(3*time.Second), failed(0)); !slices.Equal(got, []int64{60, 3, 4}) {
		t.Fatalf("failed with Retry-After = %v", got)
	}
	if got := waits(0, occupied(60*time.Second), occupied(600*time.Second), occupied(0)); !slices.Equal(got, []int64{60, 600, 4}) {
		t.Fatalf("occupied with Retry-After = %v", got)
	}

	// Starts over only after a connection that lasted a minute.
	if got := waits(0, failed(0), failed(0), closed(59999*time.Millisecond), closed(60*time.Second), failed(0)); !slices.Equal(got, []int64{1, 2, 4, 1, 2}) {
		t.Fatalf("stable reset = %v, want [1 2 4 1 2]", got)
	}

	// Up to a quarter longer at random, never shorter.
	if got := waits(1, failed(60*time.Second)); !slices.Equal(got, []int64{75}) {
		t.Fatalf("spread at random=1 = %v, want [75]", got)
	}
}
