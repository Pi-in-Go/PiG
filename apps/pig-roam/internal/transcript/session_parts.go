package transcript

// The value of SessionParts (apps/p4/plugins/transcript/session-parts.ts): every contribution's parts in plugin order,
// one slice; a part already taken, by another plugin or earlier in the same contribution, is reported naming both
// plugins and left out, so a side entry's segment in the address names one entry.

// SideOpens controls how a side entry opens: via a header toggle or only programmatically via open.
type SideOpens string

// SideOpens values.
const (
	SideOpensToggle SideOpens = "toggle"
	SideOpensOpen   SideOpens = "open"
)

// SidePlacement controls where a side entry opens when not open yet.
type SidePlacement string

// SidePlacement values.
const (
	SidePlacementBeside SidePlacement = "beside"
	SidePlacementBelow  SidePlacement = "below"
	SidePlacementApart  SidePlacement = "apart"
)

// SessionPart slot kinds.
const (
	SessionSlotHeader = "header"
	SessionSlotSide   = "side"
)

// SidePartToken identifies a typed side entry of SessionParts.
type SidePartToken[V any] struct {
	Part string
}

// SessionPart is one non-UI contribution to a session view: a header item or a side entry.
type SessionPart struct {
	Slot      string // "header" | "side"
	Part      string
	Title     MessageData
	PieceOf   func(value any) []string
	Placement SidePlacement
	Opens     SideOpens
}

// SidePart builds a side entry of SessionParts from its typed token, title, optional route formatter, placement, and
// open mode (defaulting placement to "beside" and opens to "toggle").
func SidePart[V any](
	token SidePartToken[V],
	title MessageData,
	format func(V) []string,
	placement SidePlacement,
	opens SideOpens,
) SessionPart {
	if placement == "" {
		placement = SidePlacementBeside
	}
	if opens == "" {
		opens = SideOpensToggle
	}
	pieceOf := func(value any) []string {
		if format == nil {
			return []string{}
		}
		v, ok := value.(V)
		if !ok {
			var zero V
			return format(zero)
		}
		return format(v)
	}
	return SessionPart{
		Slot:      SessionSlotSide,
		Part:      token.Part,
		Title:     title,
		PieceOf:   pieceOf,
		Placement: placement,
		Opens:     opens,
	}
}

// ComposedSessionParts returns every plugin's session parts in plugin order, keeping the first contribution of each
// part name and reporting duplicates with both plugin names.
func ComposedSessionParts(
	table []RegistryContribution[[]SessionPart],
	report func(RegistryConflict),
) []SessionPart {
	parts := []SessionPart{}
	owners := make(map[string]string)
	for _, contrib := range table {
		for _, part := range contrib.Value {
			if taken, exists := owners[part.Part]; exists {
				if report != nil {
					report(RegistryConflict{
						Message: "\"" + part.Part + "\" is contributed twice",
						Plugins: []string{taken, contrib.Plugin},
					})
				}
				continue
			}
			owners[part.Part] = contrib.Plugin
			parts = append(parts, part)
		}
	}
	return parts
}
