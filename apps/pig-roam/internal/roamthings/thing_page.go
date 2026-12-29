package roamthings

import (
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Kind and workspace page registrations (`thingPage`, `workspacePage`, `pluginTitle`,
// `interfaceHeading`, `interfaceViews`), face derivation (`thingFaceOf`, `workspaceFaceOf`),
// and hold answer projection (`ThingHoldOf`).
// Upstream: apps/p4/src/things/thing-page.ts.

// Page registry names under pi.things.
var (
	ThingPagesRegistryName        = PluginID("pages")
	PluginTitlesRegistryName      = PluginID("plugin-titles")
	WorkspacePagesRegistryName    = PluginID("workspace-pages")
	InterfaceHeadingsRegistryName = PluginID("interface-headings")
	InterfaceViewsRegistryName    = PluginID("interface-views")
)

// SettingsManage names one row of a Settings face's Manage section.
type SettingsManage string

const (
	ManageOpensWith     SettingsManage = "opensWith"
	ManageInheritThings SettingsManage = "inheritThings"
	ManageMove          SettingsManage = "move"
	ManageArchive       SettingsManage = "archive"
	ManageDelete        SettingsManage = "delete"
)

// EveryManage lists all five Manage rows offered by default.
var EveryManage = []SettingsManage{
	ManageOpensWith,
	ManageInheritThings,
	ManageMove,
	ManageArchive,
	ManageDelete,
}

// ThingManage names a Manage row applicable to a thing ("move" or "delete").
type ThingManage = SettingsManage

var (
	deleteOnly    = []ThingManage{ManageDelete}
	moveAndDelete = []ThingManage{ManageMove, ManageDelete}
)

// ThingFace declares optional overrides for a thing kind's Settings face.
type ThingFace struct {
	Share  *bool
	Manage []ThingManage // nil means derive
}

// ThingFaceShown is a fully resolved thing Settings face.
type ThingFaceShown struct {
	Share  bool
	Manage []ThingManage
}

// WorkspaceFace declares optional overrides for a workspace kind's Settings face.
type WorkspaceFace struct {
	Share  *bool
	Manage []SettingsManage // nil means EveryManage
}

// WorkspaceFaceShown is a fully resolved workspace Settings face.
type WorkspaceFaceShown struct {
	Share  bool
	Manage []SettingsManage
}

// HostedViewEntry describes one registered view entry of a thing, interface, or workspace.
type HostedViewEntry struct {
	View   string
	Title  contracts.MessageData
	Area   string // "main" | "page"
	Follow []string
}

// ThingPage is one thing kind's entry in ThingPages.
type ThingPage struct {
	Kind          string
	DeclaredViews []string
	Override      bool
	Versions      []PageKindVersion
	Follows       map[string][]string // view ID -> followed members
	Title         *contracts.MessageData
	Icon          string
	Views         []HostedViewEntry
	Settings      string // component token/name if present
	Status        string // component token/name if present
	Make          string // component token/name if present
	HiddenLine    *contracts.MessageData
	Face          *ThingFace
}

// PluginTitle is a plugin's heading title and icon in PluginTitles.
type PluginTitle struct {
	Plugin string
	Title  contracts.MessageData
	Icon   string
}

// OwnView is one workspace kind view: either its own HostedViewEntry or a named all-workspace view.
type OwnView struct {
	Kind  string // "own" | "named"
	View  string // populated when Kind == "named"
	Entry *HostedViewEntry
}

// WorkspacePage is one workspace kind's entry in WorkspacePages.
type WorkspacePage struct {
	Kind      string
	Title     contracts.MessageData
	Icon      string
	Make      string
	FixedLine *contracts.MessageData
	Face      *WorkspaceFace
	Views     []OwnView
}

// InterfaceHeading is an interface owner's heading and optional default ThingFace.
type InterfaceHeading struct {
	Interface things.InterfaceIdentity
	Title     contracts.MessageData
	Icon      string
	Face      *ThingFace
}

// InterfaceViewSet is one plugin's registered views for an interface version.
type InterfaceViewSet struct {
	Interface things.InterfaceIdentity
	Views     []HostedViewEntry
}

// ThingFaceOf resolves a thing kind's Settings face:
// kind's own face -> interface heading's face -> derived (Share iff kind has views; Manage delete-only iff override).
func ThingFaceOf(page *ThingPage, heading *InterfaceHeading) ThingFaceShown {
	var share bool
	switch {
	case page != nil && page.Face != nil && page.Face.Share != nil:
		share = *page.Face.Share
	case heading != nil && heading.Face != nil && heading.Face.Share != nil:
		share = *heading.Face.Share
	default:
		share = page != nil && len(page.DeclaredViews) > 0
	}

	var manage []ThingManage
	switch {
	case page != nil && page.Face != nil && page.Face.Manage != nil:
		manage = page.Face.Manage
	case heading != nil && heading.Face != nil && heading.Face.Manage != nil:
		manage = heading.Face.Manage
	case page != nil && page.Override:
		manage = deleteOnly
	default:
		manage = moveAndDelete
	}
	return ThingFaceShown{Share: share, Manage: manage}
}

// WorkspaceFaceOf resolves a workspace kind's Settings face (defaults: Share=true, Manage=EveryManage).
func WorkspaceFaceOf(page *WorkspacePage) WorkspaceFaceShown {
	share := true
	if page != nil && page.Face != nil && page.Face.Share != nil {
		share = *page.Face.Share
	}
	manage := EveryManage
	if page != nil && page.Face != nil && page.Face.Manage != nil {
		manage = page.Face.Manage
	}
	return WorkspaceFaceShown{Share: share, Manage: manage}
}

// CheckViews validates that registered view IDs match the kind's declared view IDs in exact order.
func CheckViews(kind, call string, declared, given []string) error {
	if len(given) == len(declared) {
		same := true
		for i := range declared {
			if given[i] != declared[i] {
				same = false
				break
			}
		}
		if same {
			return nil
		}
	}
	return fmt.Errorf(
		"%s: %s's views [%s] are not the kind's declared views [%s]",
		kind, call, strings.Join(given, ", "), strings.Join(declared, ", "),
	)
}

// HeadingOf picks the InterfaceHeading contributed by the interface's owning plugin.
func HeadingOf(headings map[string][]things.TableItem[InterfaceHeading], name, owner string) *InterfaceHeading {
	if owner == "" {
		return nil
	}
	for _, item := range headings[name] {
		if item.Plugin == owner {
			v := item.Value
			return &v
		}
	}
	return nil
}

// HoldKind represents the state of a held object on the page.
type HoldKind string

const (
	HoldLoading HoldKind = "loading"
	HoldDenied  HoldKind = "denied"
	HoldRefused HoldKind = "refused"
	HoldReady   HoldKind = "ready"
)

// HoldAnswer is a detailed hold answer distinguishing denied vs refused.
type HoldAnswer[R any] struct {
	Kind  HoldKind
	Ref   R
	Error error
}

// ThingHold is a simplified hold answer where refused maps to denied.
type ThingHold[R any] struct {
	Kind HoldKind // "loading" | "denied" | "ready"
	Ref  R
}

// ThingHoldOf converts HoldAnswer into ThingHold, collapsing refused into denied.
func ThingHoldOf[R any](held HoldAnswer[R]) ThingHold[R] {
	if held.Kind == HoldDenied || held.Kind == HoldRefused {
		return ThingHold[R]{Kind: HoldDenied}
	}
	return ThingHold[R]{Kind: held.Kind, Ref: held.Ref}
}
