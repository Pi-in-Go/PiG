package testingkit

import (
	"context"
	"errors"
	"net/url"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// PageWorld and StoreWrites abstractions (pure-Go without Playwright browser;
// apps/p4/src/api/v1/testing/page-world.ts).

// PageWorldAs specifies the principal role for a PageWorld ("owner", "guest", or a rung).
type PageWorldAs string

const (
	PageWorldOwner       PageWorldAs = "owner"
	PageWorldGuest       PageWorldAs = "guest"
	PageWorldAdmin       PageWorldAs = "admin"
	PageWorldEditor      PageWorldAs = "editor"
	PageWorldParticipant PageWorldAs = "participant"
	PageWorldViewer      PageWorldAs = "viewer"
)

// StoreWrites provides convenient test-time mutations on a workspace's Things store.
type StoreWrites struct {
	Things    *TestThings
	Workspace roamapi.WorkspaceID
}

// NewStoreWrites creates a StoreWrites rooted at defaultWorkspace.
func NewStoreWrites(tt *TestThings, defaultWorkspace roamapi.WorkspaceID) *StoreWrites {
	return &StoreWrites{Things: tt, Workspace: defaultWorkspace}
}

// Thing creates a thing of kind named name in workspace (or default).
func (w *StoreWrites) Thing(name, kind string, workspace ...roamapi.WorkspaceID) (roamapi.ThingID, error) {
	ws := w.resolveWorkspace(workspace...)
	return w.Things.Make(kind, name, ws, map[string]any{}, BY, context.Background())
}

// Person creates person name as an Editor in workspace (or default).
func (w *StoreWrites) Person(name string, workspace ...roamapi.WorkspaceID) (roamapi.PersonID, error) {
	ws := w.resolveWorkspace(workspace...)
	p, err := EditorIn(w.Things, name, ws, context.Background())
	return p.Person, err
}

// Group creates group name managed by people and puts it into workspace as Editor.
func (w *StoreWrites) Group(name string, workspace ...roamapi.WorkspaceID) (roamapi.GroupID, error) {
	ws := w.resolveWorkspace(workspace...)
	ctx := context.Background()
	gid, err := w.Things.MakeGroup(name, things.ManagedByPeople(), ctx)
	if err != nil {
		return "", err
	}
	if err := w.Things.SetRole(ws, "", things.GroupParty(string(gid)), "editor", BY, BY, ctx); err != nil {
		return "", err
	}
	return gid, nil
}

// WorkspaceMake creates a workspace of kind (default Place) under parent.
func (w *StoreWrites) WorkspaceMake(name string, parent roamapi.WorkspaceID, kind ...string) (roamapi.WorkspaceID, error) {
	k := Place.Name
	if len(kind) > 0 && kind[0] != "" {
		k = kind[0]
	}
	return w.Things.MakeWorkspace(k, parent, name, map[string]any{}, BY, context.Background())
}

// Role sets or unsets party's role in workspace/thing.
func (w *StoreWrites) Role(party things.Party, role string, unset bool, workspace roamapi.WorkspaceID, thing roamapi.ThingID) error {
	if workspace == "" {
		workspace = w.Workspace
	}
	if unset {
		return w.Things.UnsetRole(workspace, thing, party, role, context.Background())
	}
	return w.Things.SetRole(workspace, thing, party, role, BY, BY, context.Background())
}

// Hide hides thing in workspace (or default).
func (w *StoreWrites) Hide(thing roamapi.ThingID, workspace ...roamapi.WorkspaceID) error {
	ws := w.resolveWorkspace(workspace...)
	return w.Things.SetSwitch(ws, thing, false, context.Background())
}

// Rename renames a thing in parentWS or a child workspace under parentWS.
func (w *StoreWrites) Rename(parentWS roamapi.WorkspaceID, target roamapi.ThingOrWorkspaceID, name string) error {
	ctx := context.Background()
	ws, err := w.Things.Workspace(roamapi.WorkspaceID(target), ctx)
	if err == nil && ws != nil {
		return w.Things.RenameWorkspace(parentWS, roamapi.WorkspaceID(target), name, ctx)
	}
	return w.Things.Rename(parentWS, roamapi.ThingID(target), name, ctx)
}

func (w *StoreWrites) resolveWorkspace(ws ...roamapi.WorkspaceID) roamapi.WorkspaceID {
	if len(ws) > 0 && ws[0] != "" {
		return ws[0]
	}
	return w.Workspace
}

// PageDriver abstracts the page-level operations needed by PageWorld without a browser.
type PageDriver interface {
	Open(path string, ctx context.Context) error
	Close(ctx context.Context) error
}

// PageWorld coordinates a TestServer, Team workspace, signed-in person, StoreWrites,
// and optional PageDriver/FrameRecorder for non-browser world tests.
type PageWorld struct {
	*StoreWrites
	Server   *TestServer
	Driver   PageDriver
	Frames   *FrameRecorder
	Team     roamapi.WorkspaceID
	Pi       roamapi.WorkspaceID
	PersonID roamapi.PersonID
	Party    things.Party
}

// PageWorldOptions configures NewPageWorld.
type PageWorldOptions struct {
	ServerOptions TestServerOptions
	Name          string
	As            PageWorldAs
	Driver        PageDriver
	Recorder      *FrameRecorder
}

// NewPageWorld creates a Team workspace under Pi, provisions the requested person/role,
// and binds StoreWrites to Team.
func NewPageWorld(opts PageWorldOptions, ctx context.Context) (*PageWorld, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	srv, err := NewTestServer(opts.ServerOptions, ctx)
	if err != nil {
		return nil, err
	}
	srv.World.RegisterWorkspaceKind(Place)

	pi := srv.Things.Pi
	team, err := srv.Things.MakeWorkspace(Place.Name, pi, "Team", map[string]any{}, BY, ctx)
	if err != nil {
		_ = srv.Close(context.Background())
		return nil, err
	}
	name := opts.Name
	if name == "" {
		name = "Anna"
	}
	as := opts.As
	if as == "" {
		as = PageWorldEditor
	}
	personID, err := provisionPageWorldPerson(srv.Things, as, team, name, ctx)
	if err != nil {
		_ = srv.Close(context.Background())
		return nil, err
	}
	rec := opts.Recorder
	if rec == nil {
		rec = NewFrameRecorder(nil)
	}
	return &PageWorld{
		StoreWrites: NewStoreWrites(srv.Things, team),
		Server:      srv,
		Driver:      opts.Driver,
		Frames:      rec,
		Team:        team,
		Pi:          pi,
		PersonID:    personID,
		Party:       things.PersonParty(string(personID)),
	}, nil
}

// ProbeURL constructs the probe URL path matching upstream pageWorld.probe.
func (pw *PageWorld) ProbeURL(probe string, params map[string]string) string {
	ws := string(pw.Team)
	if w, ok := params["w"]; ok && w != "" {
		ws = w
	}
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	q.Set("probe", probe)
	q.Set("w", ws)
	return "/w/" + ws + "?" + q.Encode()
}

// Close closes the optional driver and the underlying TestServer.
func (pw *PageWorld) Close(ctx context.Context) error {
	var drvErr error
	if pw.Driver != nil {
		drvErr = pw.Driver.Close(ctx)
	}
	srvErr := pw.Server.Close(ctx)
	return errors.Join(drvErr, srvErr)
}

func provisionPageWorldPerson(tt *TestThings, as PageWorldAs, team roamapi.WorkspaceID, name string, ctx context.Context) (roamapi.PersonID, error) {
	switch as {
	case PageWorldOwner:
		o, err := Owner(tt, ctx)
		return o.Person, err
	case PageWorldGuest:
		o, err := Owner(tt, ctx)
		if err != nil {
			return "", err
		}
		link, err := tt.CreateInvite(things.InviteArgs{
			Workspace: string(team),
			Role:      "viewer",
		}, ctx)
		if err != nil {
			return "", err
		}
		res, err := tt.RedeemInvite(link, "", name, ctx)
		if err != nil {
			return "", err
		}
		if res.Kind != "made" {
			return "", errors.New("pageWorld: guest invite did not create person: " + res.Kind + " (owner " + string(o.Person) + ")")
		}
		return roamapi.PersonID(res.Person), nil
	default:
		pid, err := tt.CreatePerson(name, BY, ctx)
		if err != nil {
			return "", err
		}
		if err := tt.SetRole(team, "", things.PersonParty(string(pid)), string(as), BY, BY, ctx); err != nil {
			return "", err
		}
		return pid, nil
	}
}
