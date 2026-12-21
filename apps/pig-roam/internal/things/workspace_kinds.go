package things

import (
	"fmt"
	"slices"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Workspace kinds (Pi, Plain), workspace tick definitions, and workspace kind validation.
// Ported from apps/p4/plugins/things/workspace.ts:281-446.

const (
	// WorkspaceKindPi is the built-in root Pi workspace kind (apps/p4/plugins/things/workspace.ts:435).
	WorkspaceKindPi = "p4.things.pi"
	// WorkspaceKindPlain is the built-in plain workspace kind (apps/p4/plugins/things/workspace.ts:442).
	WorkspaceKindPlain = "p4.things.plain"
)

// Stored workspace ticks (apps/p4/plugins/things/workspace.ts:291).
const (
	TickLink         = "link"
	TickHide         = "hide"
	TickRename       = "rename"
	TickManagePeople = "managePeople"
	TickManageTicks  = "manageTicks"

	// Internal ticks granted by admission, never stored (apps/p4/plugins/things/workspace.ts:285).
	TickPresent = "present"
	TickMake    = "make"
)

var storedWorkspaceTicks = []string{
	TickHide,
	TickLink,
	TickManagePeople,
	TickManageTicks,
	TickRename,
}

// IsManagementTick reports whether tick is managePeople or manageTicks
// (apps/p4/plugins/things/workspace.ts:300).
func IsManagementTick(tick string) bool {
	return tick == TickManagePeople || tick == TickManageTicks
}

// IsInternalWorkspaceTick reports whether tick is an internal workspace tick ("present" or "make").
func IsInternalWorkspaceTick(tick string) bool {
	return tick == TickPresent || tick == TickMake
}

// WorkspaceKindInfo describes a registered workspace kind (apps/p4/plugins/things/workspace.ts:340).
type WorkspaceKindInfo struct {
	Name         string
	Leaf         bool
	Agent        bool
	Makers       Makers
	MadeIn       []string // nil means any non-leaf workspace
	Input        contracts.Schema
	DefaultTicks DefaultTicks
	ShowsPeople  *bool // defaults to true when nil
	ShowsThings  *bool // defaults to true when nil
	Views        []string
	Summary      *DefinedSummary
}

// ShowsPeopleDefault returns true unless explicitly set to false.
func (w WorkspaceKindInfo) ShowsPeopleDefault() bool {
	return w.ShowsPeople == nil || *w.ShowsPeople
}

// ShowsThingsDefault returns true unless explicitly set to false.
func (w WorkspaceKindInfo) ShowsThingsDefault() bool {
	return w.ShowsThings == nil || *w.ShowsThings
}

// WorkspaceContractKindInfo returns the KindInfo for p4.things.workspace (apps/p4/plugins/things/workspace.ts:400).
var WorkspaceContractKindInfo = func() KindInfo {
	label := func(k MessageKey) *contracts.MessageData {
		m := Message(k)
		return &m
	}
	ticks := []TickInfo{
		{Name: TickHide, Label: label(MsgTickHide)},
		{Name: TickLink, Label: label(MsgTickLink)},
		{Name: TickManagePeople, Label: label(MsgTickManagePeople)},
		{Name: TickManageTicks, Label: label(MsgTickManageTicks)},
		{Name: TickRename, Label: label(MsgTickRename)},
	}
	forMap := make(map[string]TickFor, len(ticks))
	for _, t := range ticks {
		forMap[t.Name] = TickForAll
	}
	return KindInfo{
		Name:       WorkspaceKindName,
		For:        forMap,
		Makers:     MakersPlugin,
		Workspaces: WorkspacesOne,
		Stacking:   StackingAll,
		Input:      contracts.Obj(),
		Ticks:      ticks,
	}
}()

// DefineWorkspace validates and returns a WorkspaceKindInfo (apps/p4/plugins/things/workspace.ts:361).
func DefineWorkspace(name string, info WorkspaceKindInfo) (*WorkspaceKindInfo, error) {
	info.Name = name
	if info.Makers == "" {
		info.Makers = MakersPlugin
	}
	if info.Input.Node == nil {
		info.Input = contracts.Obj()
	}
	if err := checkWorkspaceKind(name, info.DefaultTicks); err != nil {
		return nil, err
	}
	return &info, nil
}

func checkWorkspaceKind(name string, defaults DefaultTicks) error {
	filterStored := func(ticks []string) []string {
		var out []string
		for _, t := range ticks {
			if !IsMakeTick(t) {
				out = append(out, t)
			}
		}
		return out
	}
	stored := DefaultTicks{
		Everyone: filterStored(defaults.Everyone),
		Agents:   filterStored(defaults.Agents),
		Guests:   filterStored(defaults.Guests),
	}
	if err := CheckDefaults(name, stored, func(tick string) (TickFor, bool) {
		return TickForOf(&WorkspaceContractKindInfo, tick)
	}); err != nil {
		return err
	}
	for _, tick := range defaults.Agents {
		if IsManagementTick(tick) {
			return fmt.Errorf(`%s.defaultTicks.agents: "%s" goes to named parties only`, name, tick)
		}
	}
	return nil
}

// Built-in workspace kinds Pi and Plain (apps/p4/plugins/things/workspace.ts:435-446).
var (
	PiWorkspaceKind = &WorkspaceKindInfo{
		Name:   WorkspaceKindPi,
		Leaf:   false,
		Makers: MakersPlugin,
		Input:  contracts.Obj(),
	}
	PlainWorkspaceKind = &WorkspaceKindInfo{
		Name:   WorkspaceKindPlain,
		Leaf:   false,
		Makers: MakersPeople,
		Input:  contracts.Obj(),
	}
)

// DefaultWorkspaceKinds returns a fresh map containing the built-in Pi and Plain workspace kinds.
func DefaultWorkspaceKinds() map[string]*WorkspaceKindInfo {
	return map[string]*WorkspaceKindInfo{
		WorkspaceKindPi:    PiWorkspaceKind,
		WorkspaceKindPlain: PlainWorkspaceKind,
	}
}

// StoredWorkspaceTicks returns a copy of the stored workspace tick names.
func StoredWorkspaceTicks() []string {
	return slices.Clone(storedWorkspaceTicks)
}
