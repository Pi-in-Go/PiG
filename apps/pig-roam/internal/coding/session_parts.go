package coding

// Upstream apps/p4/plugins/coding/session-parts.ts: the coding app's rule over
// `SessionParts`: `Header` takes every header entry in plugin order; `Side`
// takes every side entry in plugin order; `Toggles` takes the side entries
// opened by a toggle (`Opens == SideOpensToggle`).

// SessionPartSlot is the slot of a SessionPart entry.
type SessionPartSlot string

const (
	SlotHeader SessionPartSlot = "header"
	SlotSide   SessionPartSlot = "side"
)

// SideOpens is how a side entry is opened: by a header toggle ("toggle") or
// programmatically via open ("open").
type SideOpens string

const (
	SideOpensToggle SideOpens = "toggle"
	SideOpensOpen   SideOpens = "open"
)

// SidePlacement controls where a side entry opens the first time in an area grid.
type SidePlacement string

const (
	PlacementBeside SidePlacement = "beside"
	PlacementBelow  SidePlacement = "below"
	PlacementApart  SidePlacement = "apart"
)

// SessionPart is one entry of the SessionParts registry.
type SessionPart struct {
	Slot      SessionPartSlot
	Part      string
	Title     *MessageData
	Icon      ComponentRef
	Component ComponentRef
	Opens     SideOpens
	Placement SidePlacement
	PieceOf   func(value any) []string
}

// FrameParts is the parts the rule picks from the registry's entries.
type FrameParts struct {
	Header  []SessionPart
	Side    []SessionPart
	Toggles []SessionPart
}

// ComposeFrameParts splits entries (in plugin order) into header, side, and toggles.
func ComposeFrameParts(entries []SessionPart) FrameParts {
	out := FrameParts{
		Header:  []SessionPart{},
		Side:    []SessionPart{},
		Toggles: []SessionPart{},
	}
	for _, entry := range entries {
		switch entry.Slot {
		case SlotHeader:
			out.Header = append(out.Header, entry)
		case SlotSide:
			out.Side = append(out.Side, entry)
			if entry.Opens == SideOpensToggle {
				out.Toggles = append(out.Toggles, entry)
			}
		}
	}
	return out
}
