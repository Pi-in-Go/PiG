// SPDX-License-Identifier: MIT

package things

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestPiRelays(t *testing.T) {
	const serverID = "server-1"
	const defaultRoute = "/w/abc?q=1#f"

	named := &PiLookUp{
		Kind:   PiLookUpFound,
		Relay:  "test.a",
		Fields: map[string]string{"server": serverID},
	}
	unreachable := &PiLookUp{
		Kind:  PiLookUpUnreachable,
		Relay: "test.b",
	}
	notClaimed := PiLookUp{Kind: PiLookUpNotClaimed}

	t.Run("asks relays in plugin order and stops on first answer", func(t *testing.T) {
		reg := NewPiRelayRegistry(nil)
		var askedA, askedB, askedC []string
		// Register out of order to verify deterministic alphabetical plugin order.
		_ = reg.Register("test-relay-c", PiRelayFunc(func(_ context.Context, id string) (*PiLookUp, error) {
			askedC = append(askedC, id)
			return named, nil
		}))
		_ = reg.Register("test-relay-b", PiRelayFunc(func(_ context.Context, id string) (*PiLookUp, error) {
			askedB = append(askedB, id)
			return unreachable, nil
		}))
		_ = reg.Register("test-relay-a", PiRelayFunc(func(_ context.Context, id string) (*PiLookUp, error) {
			askedA = append(askedA, id)
			return nil, nil
		}))

		got := reg.LookUp(context.Background(), serverID, defaultRoute)
		if !reflect.DeepEqual(got, *unreachable) {
			t.Fatalf("LookUp = %+v, want %+v", got, *unreachable)
		}
		if len(askedA) != 1 || len(askedB) != 1 || len(askedC) != 0 {
			t.Fatalf("asked counts = (%d,%d,%d), want (1,1,0)", len(askedA), len(askedB), len(askedC))
		}
	})

	t.Run("reports error with plugin name and continues to next relay", func(t *testing.T) {
		var reportedPlugin string
		var reportedErr error
		reg := NewPiRelayRegistry(func(plugin string, err error) {
			reportedPlugin = plugin
			reportedErr = err
		})
		_ = reg.Register("test-relay-a", PiRelayFunc(func(context.Context, string) (*PiLookUp, error) {
			return nil, errors.New("the relay broke")
		}))
		_ = reg.Register("test-relay-b", PiRelayFunc(func(context.Context, string) (*PiLookUp, error) {
			return unreachable, nil
		}))

		got := reg.LookUp(context.Background(), serverID, defaultRoute)
		if !reflect.DeepEqual(got, *unreachable) {
			t.Fatalf("LookUp = %+v, want %+v", got, *unreachable)
		}
		if reportedPlugin != "test-relay-a" || reportedErr == nil || !strings.Contains(reportedErr.Error(), "the relay broke") {
			t.Fatalf("reported = (%q, %v), want test-relay-a / 'the relay broke'", reportedPlugin, reportedErr)
		}
	})

	t.Run("recovers panic in relay, reports plugin, and continues", func(t *testing.T) {
		var reportedPlugin string
		var reportedErr error
		reg := NewPiRelayRegistry(func(plugin string, err error) {
			reportedPlugin = plugin
			reportedErr = err
		})
		_ = reg.Register("test-relay-a", PiRelayFunc(func(context.Context, string) (*PiLookUp, error) {
			panic("boom")
		}))
		_ = reg.Register("test-relay-b", PiRelayFunc(func(context.Context, string) (*PiLookUp, error) {
			return unreachable, nil
		}))

		got := reg.LookUp(context.Background(), serverID, defaultRoute)
		if !reflect.DeepEqual(got, *unreachable) {
			t.Fatalf("LookUp = %+v, want %+v", got, *unreachable)
		}
		if reportedPlugin != "test-relay-a" || reportedErr == nil || !strings.Contains(reportedErr.Error(), "boom") {
			t.Fatalf("reported = (%q, %v), want test-relay-a / boom", reportedPlugin, reportedErr)
		}
	})

	t.Run("starts no further relay once context is cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		var askedA, askedB int
		reg := NewPiRelayRegistry(nil)
		_ = reg.Register("test-relay-a", PiRelayFunc(func(context.Context, string) (*PiLookUp, error) {
			askedA++
			cancel()
			return nil, nil
		}))
		_ = reg.Register("test-relay-b", PiRelayFunc(func(context.Context, string) (*PiLookUp, error) {
			askedB++
			return unreachable, nil
		}))

		got := reg.LookUp(ctx, serverID, defaultRoute)
		if !reflect.DeepEqual(got, notClaimed) {
			t.Fatalf("LookUp = %+v, want notClaimed", got)
		}
		if askedA != 1 || askedB != 0 {
			t.Fatalf("asked = (%d,%d), want (1,0)", askedA, askedB)
		}
	})

	routeCases := []struct {
		name     string
		route    string
		answers  []*PiLookUp
		expected PiLookUp
		asked    []int
	}{
		{"no relay", defaultRoute, nil, notClaimed, nil},
		{"no relay claims id", defaultRoute, []*PiLookUp{nil}, notClaimed, []int{1}},
		{"plugin route /x/<plugin>/", "/x/acme.polls/poll/1", []*PiLookUp{named}, *named, []int{1}},
		{"under /_pi-roam/ rejected", "/_pi-roam/invite/abc", []*PiLookUp{named}, notClaimed, []int{0}},
		{"under /_p4/ rejected", "/_p4/signed-in", []*PiLookUp{named}, notClaimed, []int{0}},
		{"percent-encoded /_pi-roam/ rejected", "/%5Fpi-roam/invite/abc", []*PiLookUp{named}, notClaimed, []int{0}},
		{"percent-encoded /_p4/ rejected", "/_p%34/invite/", []*PiLookUp{named}, notClaimed, []int{0}},
		{"invalid UTF-8 segment rejected", "/%E0%A4%A/w", []*PiLookUp{named}, notClaimed, []int{0}},
		{"dot segment .. rejected", "/w/../_p4/signed-in", []*PiLookUp{named}, notClaimed, []int{0}},
		{"percent-encoded .. rejected", "/w/%2e%2e/%5Fpi-roam/invite/abc", []*PiLookUp{named}, notClaimed, []int{0}},
		{"percent-encoded . rejected", "/w/%2E/abc", []*PiLookUp{named}, notClaimed, []int{0}},
		{"encoded / in segment rejected", "/w/a%2Fb/abc", []*PiLookUp{named}, notClaimed, []int{0}},
		{"encoded backslash in segment rejected", "/w/a%5cb/abc", []*PiLookUp{named}, notClaimed, []int{0}},
		{"encoded NUL in segment rejected", "/w/a%00b/abc", []*PiLookUp{named}, notClaimed, []int{0}},
		{"encoded slash/backslash/NUL in query and fragment allowed", "/w/abc?to=a%2Fb%5c%00#a%2Fb", []*PiLookUp{named}, *named, []int{1}},
		{"dots inside segment allowed", "/w/a..b/abc?q=..#..", []*PiLookUp{named}, *named, []int{1}},
	}

	for _, tc := range routeCases {
		t.Run(tc.name, func(t *testing.T) {
			reg := NewPiRelayRegistry(nil)
			counts := make([]int, len(tc.answers))
			for i, ans := range tc.answers {
				idx := i
				a := ans
				_ = reg.Register("test-relay-"+string(rune('0'+idx)), PiRelayFunc(func(context.Context, string) (*PiLookUp, error) {
					counts[idx]++
					return a, nil
				}))
			}
			got := reg.LookUp(context.Background(), serverID, tc.route)
			if !reflect.DeepEqual(got, tc.expected) {
				t.Fatalf("LookUp(%q) = %+v, want %+v", tc.route, got, tc.expected)
			}
			if len(tc.asked) > 0 && !reflect.DeepEqual(counts, tc.asked) {
				t.Fatalf("asked(%q) = %v, want %v", tc.route, counts, tc.asked)
			}
		})
	}
}
