package coding

import "context"

// Upstream apps/p4/plugins/coding/contract.web.ts: the coding app's own
// registries and view tokens (`@earendil-works/p4/v1/web/coding`).
// UI component references (React ComponentType) are represented as opaque
// identifiers (`ComponentRef`), keeping all data and rules pure Go.

// Registry names contributed by the coding plugin.
var (
	CodingRailSectionsName = PluginID("rail-sections")
	CodingRailRowsName     = PluginID("rail-rows")
	CodingRailActionsName  = PluginID("rail-actions")
)

// Component token names exposed by the coding plugin.
var (
	RailViewToken      = PluginID("rail-view")
	RailRowViewToken   = PluginID("rail-row-view")
	StartComposerToken = PluginID("start-composer")
	SessionFrameToken  = PluginID("session-frame")
)

// ComponentRef identifies a UI component supplied by a plugin or view registry.
// An empty string means no component was provided.
type ComponentRef string

// RowKind distinguishes a workspace row from a thing row in the rail.
type RowKind string

const (
	RowKindWorkspace RowKind = "workspace"
	RowKindThing     RowKind = "thing"
)

// PresenceKind distinguishes a present child workspace from an inert one on the path.
type PresenceKind string

const (
	PresencePresent PresenceKind = "present"
	PresenceInert   PresenceKind = "inert"
)

// ChildPresence carries a workspace row's presence facts in the rail.
type ChildPresence struct {
	Kind      PresenceKind
	TouchedAt int64
	Attention string
	Summary   *string
	Marks     map[string]any
}

// RailRow is one row in the coding rail: a workspace (a place or a session), or
// a thing listed at a level in the things view.
type RailRow struct {
	Kind RowKind

	// Workspace fields (when Kind == RowKindWorkspace).
	Workspace     string
	WorkspaceKind string
	Presence      ChildPresence

	// Thing fields (when Kind == RowKindThing).
	Thing     string
	ThingKind string
	From      *string // nil means living at this level
	LetIn     bool
	Fixed     bool
	Hidden    bool

	// Shared fields.
	Name string
	Path []string
}

// CodingRailSection is a group of the rail in order (e.g. Active 10, Places 50).
type CodingRailSection struct {
	ID      string
	Title   *MessageData
	Order   int
	Section ComponentRef
	Hold    ComponentRef
}

// RailAction is a menu item on rail rows (order 50-89 sits between the base items).
type RailAction struct {
	ID        string
	Title     MessageData
	Order     int
	Icon      ComponentRef
	AppliesTo func(row RailRow) bool
	Run       func(ctx context.Context, row RailRow) error
}

// CodingRailRow customizes how rows of one kind look in the rail and what their menu adds.
type CodingRailRow struct {
	Kind    string
	Icon    ComponentRef
	Line    ComponentRef
	Actions []RailAction
}

// StartComposerProps mirrors upstream StartComposerProps.
type StartComposerProps struct {
	Place     string
	OnStarted func(sessionID string)
}

// SessionFrameProps mirrors upstream SessionFrameProps.
type SessionFrameProps struct {
	Session string
}
