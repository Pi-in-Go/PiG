package coding

// Upstream apps/p4/plugins/coding/thing-place.ts: where a thing opened in a
// session's area lives (`ThingPlace`): loading, denied (gone, archived, not let
// in: one answer), or its workspace.

// PlacedKind is the state of a thing's resolved place.
type PlacedKind string

const (
	PlacedLoading PlacedKind = "loading"
	PlacedDenied  PlacedKind = "denied"
	PlacedReady   PlacedKind = "ready"
)

// Placed is where a thing lives for the reader.
type Placed struct {
	Kind      PlacedKind
	Workspace string // populated when Kind == PlacedReady
}

var (
	// PlacedLoadingValue is the loading Placed state.
	PlacedLoadingValue = Placed{Kind: PlacedLoading}
	// PlacedDeniedValue is the denied Placed state.
	PlacedDeniedValue = Placed{Kind: PlacedDenied}
)

// HoldOutcomeKind is whether a reference hold succeeded or was refused.
type HoldOutcomeKind string

const (
	HoldOutcomeHeld    HoldOutcomeKind = "held"
	HoldOutcomeRefused HoldOutcomeKind = "refused"
)

// RefStateKind is a held reference's lifecycle state.
type RefStateKind string

const (
	RefStateNone   RefStateKind = ""
	RefStateLive   RefStateKind = "live"
	RefStateEnded  RefStateKind = "ended"
	RefStateFailed RefStateKind = "failed"
)

// FailureCauseKind is why a held reference failed.
type FailureCauseKind string

const (
	CauseTransient FailureCauseKind = "transient"
	CauseWaiting   FailureCauseKind = "waiting"
	CauseDenied    FailureCauseKind = "denied"
	CauseOther     FailureCauseKind = "other"
)

// ThingPlaceSnapshot captures the reactive inputs of upstream `useThingPlace`.
type ThingPlaceSnapshot struct {
	Outcome      HoldOutcomeKind
	RefState     RefStateKind
	FailureCause FailureCauseKind
	HasLive      bool
	HasWorkspace bool
	Workspace    string
}

// ResolveThingPlace implements upstream `useThingPlace`'s pure resolution rule:
//   - Refused outcome -> Denied
//   - Live with workspace defined -> empty string is Denied, non-empty is Ready
//   - Ended ref state -> Denied
//   - Failed ref state with cause neither transient nor waiting -> Denied
//   - Otherwise -> Loading
func ResolveThingPlace(snap ThingPlaceSnapshot) Placed {
	if snap.Outcome == HoldOutcomeRefused {
		return PlacedDeniedValue
	}
	if snap.HasLive && snap.HasWorkspace {
		if snap.Workspace == "" {
			return PlacedDeniedValue
		}
		return Placed{Kind: PlacedReady, Workspace: snap.Workspace}
	}
	if snap.RefState == RefStateEnded {
		return PlacedDeniedValue
	}
	if snap.RefState == RefStateFailed && snap.FailureCause != CauseTransient && snap.FailureCause != CauseWaiting {
		return PlacedDeniedValue
	}
	return PlacedLoadingValue
}
