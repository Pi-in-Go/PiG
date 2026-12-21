package coding

// Upstream apps/p4/plugins/coding/rail-switches.ts: the rail's things switch,
// stored per person on this device under key `pi.coding.sidebar`.

// RailSwitchesKey is the storage key for the rail switches record.
const RailSwitchesKey = "pi.coding.sidebar"

// RailSwitches holds the rail's stored toggle state.
type RailSwitches struct {
	ShowThings bool `json:"showThings"`
}

// InitialRailSwitches is the switch state before the person toggles it.
var InitialRailSwitches = RailSwitches{ShowThings: false}

// ParseSwitches parses a stored JSON value (a trust boundary; earlier versions
// may hold extra fields such as `showTree`, which are ignored). Returns
// (switches, true) when valid, or (zero, false) otherwise.
func ParseSwitches(value any) (RailSwitches, bool) {
	obj, ok := value.(map[string]any)
	if !ok {
		return RailSwitches{}, false
	}
	show, ok := obj["showThings"].(bool)
	if !ok {
		return RailSwitches{}, false
	}
	return RailSwitches{ShowThings: show}, true
}
