package things

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Declaration policy shared by kinds, interfaces, and workspace kinds.
// Ported from apps/p4/plugins/things/declaration.ts.

// DefaultTicks specifies what a new link of a thing of a kind starts with (apps/p4/plugins/things/declaration.ts:24).
type DefaultTicks struct {
	Everyone []string `json:"everyone,omitempty"`
	Agents   []string `json:"agents,omitempty"`
	Guests   []string `json:"guests,omitempty"`
}

// Clone returns a deep copy of DefaultTicks.
func (d DefaultTicks) Clone() DefaultTicks {
	out := DefaultTicks{}
	if d.Everyone != nil {
		out.Everyone = slices.Clone(d.Everyone)
	}
	if d.Agents != nil {
		out.Agents = slices.Clone(d.Agents)
	}
	if d.Guests != nil {
		out.Guests = slices.Clone(d.Guests)
	}
	return out
}

// TickInfo describes one declared tick on a kind or interface (matching upstream Chord TickInfo).
type TickInfo struct {
	Name  string
	Label *contracts.MessageData
	Gives []string
}

// TickDeclaration is a tick as a kind or interface declares it (apps/p4/plugins/things/kind.ts:75).
type TickDeclaration struct {
	Label *contracts.MessageData
	For   TickFor // defaults to TickForAll when empty
	Gives []string
}

// CheckTickName refuses a tick name containing "/" or "@" (apps/p4/plugins/things/declaration.ts:31).
func CheckTickName(name, what string) error {
	if strings.Contains(name, "/") || strings.Contains(name, Reserved) {
		return fmt.Errorf(`%s "%s" may hold no "/" or "@"`, what, name)
	}
	return nil
}

// Covers reports whether a tick for `given` may be given by (or to) one for `by`:
// `all` covers both audiences (apps/p4/plugins/things/declaration.ts:36).
func Covers(given, by TickFor) bool {
	return given == TickForAll || given == by
}

// CheckTicks enforces the declaration policy of ticks (apps/p4/plugins/things/declaration.ts:46):
//   - every tick name holds no "/" or "@"
//   - every tick has a label
//   - no tick gives "name"
//   - a tick only gives ticks whose `for` audience covers its own
func CheckTicks(what string, ticks []TickInfo, forOf func(tick string) (TickFor, bool)) error {
	for _, t := range ticks {
		if err := CheckTickName(t.Name, what+": a tick's name"); err != nil {
			return err
		}
		if t.Label == nil || !contracts.IsMessageData(*t.Label) {
			return fmt.Errorf("%s.ticks.%s: a tick needs a label", what, t.Name)
		}
		if slices.Contains(t.Gives, "name") {
			return fmt.Errorf(`%s.ticks.%s: "name" is on every reference, no tick gives it`, what, t.Name)
		}
		own, ok := forOf(t.Name)
		if !ok {
			own = TickForAll
		}
		for _, given := range t.Gives {
			if of, isTick := forOf(given); isTick && !Covers(of, own) {
				return fmt.Errorf(`%s.ticks.%s: gives "%s", which is not for %s`, what, t.Name, given, own)
			}
		}
	}
	return nil
}

// CheckDefaults refuses a default tick that is no tick for its party:
// everyone & guests require people; agents requires agents (apps/p4/plugins/things/declaration.ts:69).
func CheckDefaults(what string, defaults DefaultTicks, tickFor func(tick string) (TickFor, bool)) error {
	audiences := []struct {
		party    string
		named    []string
		audience TickFor
	}{
		{"everyone", defaults.Everyone, TickForPeople},
		{"agents", defaults.Agents, TickForAgents},
		{"guests", defaults.Guests, TickForPeople},
	}
	for _, a := range audiences {
		for _, tick := range a.named {
			of, ok := tickFor(tick)
			if !ok || !Covers(of, a.audience) {
				return fmt.Errorf(`%s.defaultTicks.%s: "%s" is no tick for %s`, what, a.party, tick, a.party)
			}
		}
	}
	return nil
}

// TickMappingHistory tracks tick evolution (renames, splits, removals) across contract versions
// since PiG v0.9.0 chord/next/contracts predates upstream Chord's native tick support.
// Each step maps old tick name -> slice of new tick names in the next version (empty slice = removed).
type TickMappingStep struct {
	FromVersion int
	// Images maps each tick name at FromVersion to its names at FromVersion+1.
	Images map[string][]string
}

// ComposeTickMapping returns the mapping from tick names at `fromVersion` to current tick names.
// Returns nil if fromVersion is not in history.
func ComposeTickMapping(steps []TickMappingStep, fromVersion, currentVersion int) map[string][]string {
	if fromVersion >= currentVersion {
		return nil
	}
	// Find starting index.
	start := -1
	for i, s := range steps {
		if s.FromVersion == fromVersion {
			start = i
			break
		}
	}
	if start < 0 {
		return nil
	}
	cur := make(map[string][]string, len(steps[start].Images))
	for k, v := range steps[start].Images {
		cur[k] = slices.Clone(v)
	}
	for i := start + 1; i < len(steps); i++ {
		step := steps[i]
		next := make(map[string][]string, len(cur))
		for orig, imgs := range cur {
			var mapped []string
			for _, img := range imgs {
				if stepImgs, ok := step.Images[img]; ok {
					mapped = append(mapped, stepImgs...)
				}
			}
			next[orig] = mapped
		}
		cur = next
	}
	return cur
}

// TickClosure computes the transitive closure of ticks given by each tick in ticks.
func TickClosure(ticks []TickInfo) map[string]map[string]bool {
	byName := make(map[string][]string, len(ticks))
	for _, t := range ticks {
		byName[t.Name] = t.Gives
	}
	out := make(map[string]map[string]bool, len(ticks))
	for _, t := range ticks {
		seen := map[string]bool{t.Name: true}
		queue := []string{t.Name}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			for _, g := range byName[cur] {
				if _, isTick := byName[g]; isTick && !seen[g] {
					seen[g] = true
					queue = append(queue, g)
				}
			}
		}
		out[t.Name] = seen
	}
	return out
}

// sortedKeys returns the keys of m in sorted order.
func sortedKeys[V any](m map[string]V) []string {
	keys := slices.Collect(maps.Keys(m))
	slices.Sort(keys)
	return keys
}
