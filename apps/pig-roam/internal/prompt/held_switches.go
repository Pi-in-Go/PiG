package prompt

import "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"

// Ported from apps/p4/plugins/prompt/held-switches.ts.

// SwitchesRef is a live held reference to a SkillsKind or TemplatesKind thing.
// Both kinds expose the same two readable switches ("user" and "project") under the "read" tick.
type SwitchesRef interface {
	harness.ThingRef
	Switches() Switches
}

// HeldSwitches reads the switches of the nearest held thing of kindName in holding
// (override kinds list nearest last). Returns nil when holding is nil, no thing of kindName
// is held, or the held thing does not grant TickRead (held-switches.ts:12-20).
func HeldSwitches(holding *harness.Holding, kindName string) *Switches {
	if holding == nil {
		return nil
	}
	slot := holding.Things[kindName]
	if len(slot) == 0 {
		return nil
	}
	nearest := slot[len(slot)-1]
	if !hasGrantedTick(nearest, TickRead) {
		return nil
	}
	ref, ok := nearest.Ref.(SwitchesRef)
	if !ok || ref == nil {
		return nil
	}
	sw := ref.Switches()
	return &sw
}

// HeldSwitchesFromWatchable reads HeldSwitches from a NativeWatchable[*harness.Holding].
func HeldSwitchesFromWatchable(held harness.NativeWatchable[*harness.Holding], kindName string) *Switches {
	if held == nil {
		return nil
	}
	return HeldSwitches(held.Value(), kindName)
}

func hasGrantedTick(held harness.HeldThing, tick string) bool {
	if held.Ref != nil {
		if g := held.Ref.Granted(); g != nil {
			return g[tick]
		}
	}
	return held.Granted != nil && held.Granted[tick]
}
