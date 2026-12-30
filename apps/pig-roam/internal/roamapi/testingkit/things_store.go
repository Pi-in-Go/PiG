package testingkit

import (
	"context"
	"errors"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// TestThings facade over *things.World for setup and assertions
// (apps/p4/src/api/v1/testing/things-store.ts).

// Row types mirrored from things layer.
type (
	ThingRow         = things.ThingRow
	WorkspaceRow     = things.WorkspaceRow
	RoleRow          = things.TickRow
	SwitchRow        = things.SwitchRow
	PersonRow        = things.PersonRow
	GroupRow         = things.GroupRow
	GroupMemberRow   = things.GroupMemberRow
	GroupMemberNamed = things.GroupMemberInfo
)

// PlaceRow describes where a thing lives in a workspace.
type PlaceRow struct {
	Thing     roamapi.ThingID     `json:"thing"`
	Workspace roamapi.WorkspaceID `json:"workspace"`
	Kind      roamapi.KindName    `json:"kind"`
	Name      string            `json:"name"`
}

// TestThings wraps a *things.World as server code for test setup and inspection.
type TestThings struct {
	Pi    roamapi.WorkspaceID
	world *things.World
	mu    sync.Mutex
}

var (
	thingsFacadesMu sync.Mutex
	thingsFacades   = make(map[host.Host]*TestThings)
)

// NewThingsStore returns the singleton TestThings facade for (h, world).
func NewThingsStore(h host.Host, world *things.World) (*TestThings, error) {
	if world == nil {
		return nil, errors.New("testingkit.NewThingsStore: nil world")
	}
	if h == nil {
		return &TestThings{Pi: roamapi.WorkspaceID(world.Pi()), world: world}, nil
	}
	thingsFacadesMu.Lock()
	defer thingsFacadesMu.Unlock()
	if tt, ok := thingsFacades[h]; ok {
		return tt, nil
	}
	tt := &TestThings{
		Pi:    roamapi.WorkspaceID(world.Pi()),
		world: world,
	}
	thingsFacades[h] = tt
	return tt, nil
}

// World returns the underlying *things.World.
func (t *TestThings) World() *things.World {
	return t.world
}

// MachineOwner returns the machine owner's PersonRow.
func (t *TestThings) MachineOwner(ctx context.Context) (PersonRow, error) {
	if err := ctx.Err(); err != nil {
		return PersonRow{}, err
	}
	id := t.world.MachineOwner()
	info, err := t.world.PersonDetails(things.PersonCaller(id), id)
	if err != nil {
		return PersonRow{}, err
	}
	return PersonRow{
		Person: info.Person,
		Name:   info.Name,
		Owner:  info.Owner,
	}, nil
}

// Make creates a thing of kind in workspace.
func (t *TestThings) Make(kind, name string, workspace roamapi.WorkspaceID, input any, by things.Source, ctx context.Context) (roamapi.ThingID, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	caller := callerOfSource(by)
	id, err := t.world.MakeThing(caller, string(workspace), kind, name, input, things.Without{}, false)
	return roamapi.ThingID(id), err
}

// MakeWorkspace creates a workspace of kind below parent.
func (t *TestThings) MakeWorkspace(kind string, parent roamapi.WorkspaceID, name string, input any, _ things.Source, ctx context.Context) (roamapi.WorkspaceID, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	id, err := t.world.MakeWorkspace(things.ServerCaller(), string(parent), kind, name, input, things.Without{})
	return roamapi.WorkspaceID(id), err
}

// RemoveWorkspace removes workspace under parent.
func (t *TestThings) RemoveWorkspace(parent, workspace roamapi.WorkspaceID, ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return t.world.RemoveWorkspace(things.ServerCaller(), string(parent), string(workspace))
}

// SetArchived archives or restores workspace below parent.
func (t *TestThings) SetArchived(parent, workspace roamapi.WorkspaceID, archived bool, ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return t.world.ArchiveWorkspace(things.ServerCaller(), string(parent), string(workspace), archived)
}

// Move moves thing from fromWS to toWS.
func (t *TestThings) Move(toWS, fromWS roamapi.WorkspaceID, thing roamapi.ThingID, ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return t.world.MoveThing(things.ServerCaller(), string(toWS), string(fromWS), string(thing), things.Without{})
}

// MoveWorkspace moves workspace from parent to toParent.
func (t *TestThings) MoveWorkspace(parent, workspace, toParent roamapi.WorkspaceID, ctx context.Context) (things.MovedUses, error) {
	if err := ctx.Err(); err != nil {
		return things.MovedUses{}, err
	}
	return t.world.MoveWorkspace(things.ServerCaller(), string(parent), string(workspace), string(toParent))
}

// MoveReport previews moving workspace from parent to toParent.
func (t *TestThings) MoveReport(parent, workspace, toParent roamapi.WorkspaceID, ctx context.Context) (*things.MoveReport, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return t.world.MoveReport(things.ServerCaller(), string(parent), string(workspace), string(toParent))
}

// Rename renames thing in workspace.
func (t *TestThings) Rename(workspace roamapi.WorkspaceID, thing roamapi.ThingID, name string, ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return t.world.RenameThing(things.ServerCaller(), string(workspace), string(thing), name)
}

// RenameWorkspace renames child workspace under parent.
func (t *TestThings) RenameWorkspace(parent, workspace roamapi.WorkspaceID, name string, ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return t.world.RenameWorkspace(things.ServerCaller(), string(parent), string(workspace), name)
}

// SetRole puts party into workspace (or grants tick on thing) with role.
func (t *TestThings) SetRole(workspace roamapi.WorkspaceID, thing roamapi.ThingID, party things.Party, role string, source, _ things.Source, ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if thing == "" {
		if err := t.world.PutIn(things.ServerCaller(), string(workspace), party, source); err != nil {
			return err
		}
		if role != "" {
			gives := true
			_ = t.world.SetTick(things.ServerCaller(), things.TickInput{
				Workspace: string(workspace),
				Thing:     string(workspace),
				Party:     party,
				Tick:      role,
				Gives:     &gives,
			}, source)
		}
		return nil
	}
	gives := true
	return t.world.SetTick(things.ServerCaller(), things.TickInput{
		Workspace: string(workspace),
		Thing:     string(thing),
		Party:     party,
		Tick:      role,
		Gives:     &gives,
	}, source)
}

// UnsetRole removes party from workspace (or clears tick on thing).
func (t *TestThings) UnsetRole(workspace roamapi.WorkspaceID, thing roamapi.ThingID, party things.Party, role string, ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if thing == "" {
		return t.world.TakeOut(things.ServerCaller(), string(workspace), party)
	}
	return t.world.SetTick(things.ServerCaller(), things.TickInput{
		Workspace: string(workspace),
		Thing:     string(thing),
		Party:     party,
		Tick:      role,
		Gives:     nil,
	})
}

// SetSwitch sets a hide/show switch on thing in workspace.
func (t *TestThings) SetSwitch(workspace roamapi.WorkspaceID, thing roamapi.ThingID, shown bool, ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return t.world.HideThing(things.ServerCaller(), string(workspace), string(thing), shown)
}

// SetDefaults sets showsThings on workspace.
func (t *TestThings) SetDefaults(workspace roamapi.WorkspaceID, showsThings bool, ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return t.world.SetShowsThings(things.ServerCaller(), string(workspace), showsThings)
}

// SetDefaultApp sets the install's default app.
func (t *TestThings) SetDefaultApp(app string, ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return t.world.SetDefaultApp(things.ServerCaller(), app)
}

// CreatePerson creates a new person made by madeBy.
func (t *TestThings) CreatePerson(name string, madeBy things.Source, ctx context.Context) (roamapi.PersonID, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	id, err := t.world.CreatePerson(name, madeBy, false)
	return roamapi.PersonID(id), err
}

// RenamePerson renames person.
func (t *TestThings) RenamePerson(person roamapi.PersonID, name string, ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return t.world.RenamePerson(things.ServerCaller(), string(person), name)
}

// MakeGroup creates a group managed by managedBy.
func (t *TestThings) MakeGroup(name string, managedBy things.ManagedBy, ctx context.Context) (roamapi.GroupID, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	id, err := t.world.MakeGroupDirect(name, managedBy, false)
	return roamapi.GroupID(id), err
}

// MakeWorkspaceGroup creates a group managed by workspace.
func (t *TestThings) MakeWorkspaceGroup(workspace roamapi.WorkspaceID, name string, ctx context.Context) (roamapi.GroupID, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	id, err := t.world.MakeGroup(things.ServerCaller(), string(workspace), name)
	return roamapi.GroupID(id), err
}

// AddToGroup puts person into group attributed to source.
func (t *TestThings) AddToGroup(group roamapi.GroupID, person roamapi.PersonID, source things.Source, ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return t.world.AddGroupMember(things.ServerCaller(), string(group), string(person), source)
}

// RemoveFromGroup removes person from group.
func (t *TestThings) RemoveFromGroup(group roamapi.GroupID, person roamapi.PersonID, ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return t.world.RemoveGroupMember(things.ServerCaller(), string(group), string(person))
}

// DeleteEverythingFrom removes all rows owned by source.
func (t *TestThings) DeleteEverythingFrom(source things.Source, ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return t.world.DeleteEverythingFrom(source)
}

// CreateInvite creates an invite link in workspace.
func (t *TestThings) CreateInvite(args things.InviteArgs, ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return t.world.CreateInvite(things.ServerCaller(), args)
}

// RedeemInvite redeems an invite link for signedInPerson or newcomerName.
func (t *TestThings) RedeemInvite(link, signedInPerson, newcomerName string, ctx context.Context) (things.RedeemResult, error) {
	if err := ctx.Err(); err != nil {
		return things.RedeemResult{}, err
	}
	return t.world.RedeemInvite(link, signedInPerson, newcomerName)
}

// SetFacts updates a row's facts (touchedAt, attention, summary).
func (t *TestThings) SetFacts(rowID string, touchedAt int64, attention things.Attention, summary any, madeAt int64, ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return t.world.SetFacts(rowID, touchedAt, attention, summary, madeAt)
}

// SetMark sets person's mark value on rowID in workspace.
func (t *TestThings) SetMark(person roamapi.PersonID, workspace roamapi.WorkspaceID, rowID, markName string, value any, ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return t.world.SetMark(things.PersonCaller(string(person)), string(workspace), rowID, markName, value)
}

// Workspace returns workspace's WorkspaceInfo, or nil when absent.
func (t *TestThings) Workspace(workspace roamapi.WorkspaceID, ctx context.Context) (*things.WorkspaceInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := t.world.WorkspaceInfo(things.ServerCaller(), string(workspace))
	if err != nil {
		return nil, nil
	}
	return info, nil
}

// Children returns the child rows right below parent.
func (t *TestThings) Children(parent roamapi.WorkspaceID, ctx context.Context) ([]things.ChildRow, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return t.world.WorkspaceChildren(things.ServerCaller(), string(parent))
}

// Person returns person's details, or nil when absent.
func (t *TestThings) Person(person roamapi.PersonID, ctx context.Context) (*things.PersonInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := t.world.PersonDetails(things.PersonCaller(string(person)), string(person))
	if err != nil {
		return nil, nil
	}
	return info, nil
}

// Persons returns every PersonRow in id order from the underlying DB.
func (t *TestThings) Persons(ctx context.Context) ([]PersonRow, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := t.world.DB().All(`SELECT id, name, owner FROM things_persons ORDER BY id`)
	if err != nil {
		return nil, err
	}
	out := make([]PersonRow, 0, len(rows))
	for _, r := range rows {
		id, _ := r["id"].(string)
		name, _ := r["name"].(string)
		ownerVal := false
		switch v := r["owner"].(type) {
		case int64:
			ownerVal = v != 0
		case float64:
			ownerVal = v != 0
		case bool:
			ownerVal = v
		}
		out = append(out, PersonRow{
			Person: id,
			Name:   name,
			Owner:  ownerVal,
		})
	}
	return out, nil
}

// Group returns group's details, or nil when absent.
func (t *TestThings) Group(group roamapi.GroupID, ctx context.Context) (*things.GroupInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := t.world.GroupDetails(things.ServerCaller(), string(group))
	if err != nil {
		return nil, nil
	}
	return info, nil
}

// GroupsOf returns the groups person belongs to.
func (t *TestThings) GroupsOf(person roamapi.PersonID, ctx context.Context) ([]things.PersonGroup, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return t.world.PersonGroups(things.ServerCaller(), string(person))
}

func callerOfSource(s things.Source) things.Caller {
	switch s.Kind {
	case "person":
		return things.PersonCaller(s.Person)
	case "agent":
		return things.AgentCaller(s.Session)
	default:
		return things.ServerCaller()
	}
}
