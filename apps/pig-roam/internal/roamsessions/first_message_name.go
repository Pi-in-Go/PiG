package roamsessions

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// A session named from its first message, on the server: while A's row keeps
// the session's stand-in name, the session is renamed (as the server) if its
// current workspace name still equals that stand-in, and the stand-in is
// cleared either way. Safe to repeat.
// Upstream: apps/p4/plugins/sessions/first-message-name.ts.

// AgentStandInRow is the subset of an agent row needed by NameSession.
type AgentStandInRow struct {
	AgentThing AgentThingID
	StandIn    string
}

// AgentStandInStore looks up a session's agent row and clears its stand-in.
type AgentStandInStore interface {
	AgentOfSession(ctx context.Context, session SessionID) (AgentStandInRow, bool, error)
	Named(ctx context.Context, agentThing AgentThingID) error
}

// WorkspaceRenamer reads a workspace's current name and renames it as the server.
type WorkspaceRenamer interface {
	RenameIfMatches(ctx context.Context, session SessionID, expectedName, newName string) error
}

// NameSession names session to name if A's row still has a non-empty stand-in
// name and the workspace's current name still matches that stand-in; clears the
// stand-in either way (including when name == "" or when someone already
// renamed the workspace).
// Upstream: apps/p4/plugins/sessions/first-message-name.ts (`nameSession`).
func NameSession(
	ctx context.Context,
	store AgentStandInStore,
	renamer WorkspaceRenamer,
	session SessionID,
	name string,
) error {
	if store == nil {
		return invalidArgs("sessions: nil agent stand-in store")
	}
	row, ok, err := store.AgentOfSession(ctx, session)
	if err != nil {
		return err
	}
	if !ok || row.StandIn == "" {
		return nil
	}
	// No name given: nothing to rename, only the wait ends.
	if name != "" {
		if renamer == nil {
			return invalidArgs("sessions: nil workspace renamer")
		}
		if err := renamer.RenameIfMatches(ctx, session, row.StandIn, name); err != nil {
			return err
		}
	}
	return store.Named(ctx, row.AgentThing)
}

// NameSessionOnHost runs NameSession against a Chord AgentStore reference
// (`agents.ofSession` + `named`) and a Workspace contract on h, executing the
// workspace read + `setName` inside h.Root as the server principal.
// Upstream: apps/p4/plugins/sessions/first-message-name.ts (`nameSession`).
func NameSessionOnHost(
	ctx context.Context,
	storeRef *host.Reference,
	h host.Host,
	workspaceContract *contracts.Contract,
	session SessionID,
	name string,
) error {
	if storeRef == nil || h == nil || workspaceContract == nil {
		return invalidArgs("sessions: nil store, host, or workspace contract")
	}
	return NameSession(
		ctx,
		chordStandInStore{ref: storeRef},
		chordWorkspaceRenamer{host: h, wsContract: workspaceContract},
		session,
		name,
	)
}

type chordStandInStore struct {
	ref *host.Reference
}

func (s chordStandInStore) AgentOfSession(ctx context.Context, session SessionID) (AgentStandInRow, bool, error) {
	qs := s.ref.Queries("agents")
	q := qs["ofSession"]
	if q == nil {
		return AgentStandInRow{}, false, invalidArgs("sessions: missing query agents.ofSession")
	}
	page, err := q.Page(delta.JsonObjectOf("session", string(session)), 1, ctx, contracts.QueryPageOptions{})
	if err != nil {
		return AgentStandInRow{}, false, err
	}
	if len(page.Items) == 0 {
		return AgentStandInRow{}, false, nil
	}
	obj, ok := page.Items[0].(*delta.JsonObject)
	if !ok || obj == nil {
		return AgentStandInRow{}, false, nil
	}
	return AgentStandInRow{
		AgentThing: AgentThingID(jsonStr(obj, "agentThing")),
		StandIn:    jsonStr(obj, "standIn"),
	}, true, nil
}

func (s chordStandInStore) Named(ctx context.Context, agentThing AgentThingID) error {
	_, err := s.ref.Call("named", delta.JsonObjectOf("agentThing", string(agentThing)), ctx)
	return err
}

type chordWorkspaceRenamer struct {
	host       host.Host
	wsContract *contracts.Contract
}

func (r chordWorkspaceRenamer) RenameIfMatches(ctx context.Context, session SessionID, expectedName, newName string) error {
	_, err := r.host.Root(func(server host.Ctx) (any, error) {
		ref, err := server.Get(r.wsContract, delta.JsonObjectOf("workspace", string(session)), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		defer ref.Release()
		infoMem := ref.Member("info")
		if infoMem == nil {
			return nil, nil
		}
		infoVal, err := infoMem.Value()
		if err != nil {
			return nil, err
		}
		infoObj, _ := infoVal.(*delta.JsonObject)
		if jsonStr(infoObj, "name") == expectedName {
			if _, err := ref.Call("setName", delta.JsonObjectOf("name", newName), server); err != nil {
				return nil, err
			}
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: base.ServerPrincipalValue})
	return err
}
