package terminals

// What the machine keeps with each kept terminal of this plugin (pi-env's tag):
// its owner (the session it was opened in), its id, its number, and the name
// and folder it was opened with. Read back from the machine: a trust boundary,
// checked by its schema. Ports apps/p4/plugins/terminals/kept-tag.ts.

import (
	"encoding/json"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// KeptOwner identifies whom a kept terminal belongs to: a session.
type KeptOwner struct {
	Kind    string         `json:"kind"`
	Session base.SessionId `json:"session"`
}

// KeptOwnerSchema validates a KeptOwner.
var KeptOwnerSchema = contracts.Union([]contracts.Schema{
	contracts.Obj(
		contracts.Prop("kind", contracts.Lit("session")),
		contracts.Prop("session", contracts.Str(contracts.Min(1))),
	),
})

// KeptTag is a kept terminal's tag as this plugin writes it at open.
type KeptTag struct {
	Owner    KeptOwner        `json:"owner"`
	Terminal TerminalId       `json:"terminal"`
	Number   int              `json:"number"`
	Name     string           `json:"name"`
	Folder   *base.FolderPath `json:"folder,omitempty"`
}

// KeptTagSchema validates a KeptTag returned by a machine.
var KeptTagSchema = contracts.Obj(
	contracts.Prop("owner", KeptOwnerSchema),
	contracts.Prop("terminal", TerminalIdSchema),
	contracts.Prop("number", contracts.Int(contracts.Min(1))),
	contracts.Prop("name", contracts.Str()),
	optProp("folder", contracts.Str(contracts.Min(1), contracts.Max(4096), contracts.Pattern(`^/`))),
)

// TagOf validates tag as returned by the machine and returns a KeptTag when it
// matches this plugin's schema, or nil for anything else.
// Ports tagOf in apps/p4/plugins/terminals/kept-tag.ts:112.
func TagOf(tag any) *KeptTag {
	if tag == nil {
		return nil
	}
	raw, err := json.Marshal(tag)
	if err != nil {
		return nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil
	}
	// Check exact allowed keys: owner, terminal, number, name, optional folder.
	for k := range fields {
		switch k {
		case "owner", "terminal", "number", "name", "folder":
		default:
			return nil
		}
	}
	var ownerRaw map[string]json.RawMessage
	if rawOwner, ok := fields["owner"]; !ok || json.Unmarshal(rawOwner, &ownerRaw) != nil {
		return nil
	}
	for k := range ownerRaw {
		if k != "kind" && k != "session" {
			return nil
		}
	}
	var parsed KeptTag
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}
	if parsed.Owner.Kind != "session" || parsed.Owner.Session == "" {
		return nil
	}
	if !IsValidTerminalId(string(parsed.Terminal)) {
		return nil
	}
	if parsed.Number < 1 {
		return nil
	}
	if _, ok := fields["name"]; !ok {
		return nil
	}
	// Ensure number was an integer in JSON, not a float like 1.5.
	var numFloat float64
	if rawNum, ok := fields["number"]; !ok || json.Unmarshal(rawNum, &numFloat) != nil || numFloat != float64(parsed.Number) {
		return nil
	}
	if parsed.Folder != nil && !base.IsValidFolderPath(string(*parsed.Folder)) {
		return nil
	}
	return &parsed
}
