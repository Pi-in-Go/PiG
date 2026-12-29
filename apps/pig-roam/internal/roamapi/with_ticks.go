package roamapi

import (
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// WithTicks returns (ref, true) when ref is non-nil and its granted ticks/members
// include every tick in ticks; otherwise (nil, false)
// (apps/p4/src/api/v1/shared/with-ticks.ts).
func WithTicks(ref *host.Reference, ticks ...string) (*host.Reference, bool) {
	if ref == nil {
		return nil, false
	}
	granted, err := ref.Granted()
	if err != nil || granted == nil {
		return nil, false
	}
	for _, tick := range ticks {
		if !granted[tick] {
			return nil, false
		}
	}
	return ref, true
}

// TickMembersGiven returns the transitive closure of member names (and tick names)
// given by tick on contract c, guarding against cycles.
func TickMembersGiven(c *contracts.Contract, tick string) map[string]bool {
	out := make(map[string]bool)
	if c == nil {
		return out
	}
	ticks, err := contracts.TicksOf(c)
	if err != nil {
		return out
	}
	byName := make(map[string]contracts.TickInfo, len(ticks))
	for _, t := range ticks {
		byName[t.Name] = t
	}
	seen := make(map[string]bool)
	var walk func(name string)
	walk = func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		info, ok := byName[name]
		if !ok {
			return
		}
		for _, g := range info.Gives {
			out[g] = true
			if _, isTick := byName[g]; isTick {
				walk(g)
			}
		}
	}
	walk(tick)
	return out
}

// GuaranteedMembersForTicks returns the intersection of members guaranteed when
// all of ticks are checked together.
func GuaranteedMembersForTicks(c *contracts.Contract, ticks ...string) map[string]bool {
	out := make(map[string]bool)
	for _, tick := range ticks {
		for m := range TickMembersGiven(c, tick) {
			out[m] = true
		}
	}
	return out
}
