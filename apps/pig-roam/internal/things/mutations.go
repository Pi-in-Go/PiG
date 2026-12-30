package things

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/chord/sqlite"
	"github.com/google/uuid"
)

// Transactional mutations on World:
// - Workspace: MakeThing, MakeWorkspace, LinkThing, UnlinkThing, MoveThing, ArchiveWorkspace,
//   RemoveWorkspace, MoveWorkspace, MoveReport, HideThing, SetShowsThings, RenameThing, SetView,
//   RenameWorkspace, SetWorkspaceView, PutIn, TakeOut, HideParty, SetShowsPeople, MakeGroup,
//   Invite, SetTick, PutGuestsBack
// - People & Groups: CreatePerson, RenamePerson, MakeGroupDirect, AddToGroup, RemoveFromGroup
// - Marks: SetMark (MyMarks.set)
// - DefaultApp: DefaultApp, SetDefaultApp
// - Invites: RedeemInvite, SpendInvite
// - Cleanup: DeleteEverythingFrom (automated source retirement + orphan person settlement)
// - SecretRecords: Fenced two-phase secret reservation/commit/recovery
// - Facts: SetFacts

// Without specifies what to omit when creating or linking a thing/workspace.
type Without struct {
	Everyone        []string
	Agents          []string
	InheritedPeople bool // workspace creation only; independent of the kind's default ticks
}

func (w Without) omits(party string, tick string) bool {
	if party == EveryoneKey {
		return slices.Contains(w.Everyone, tick)
	}
	if party == AgentsKey {
		return slices.Contains(w.Agents, tick)
	}
	return false
}

// TickInput describes one tick row to write (Gives == nil deletes the row).
type TickInput struct {
	Workspace string
	Thing     string
	Party     Party
	Tick      string
	Gives     *bool
}

// CreatePerson creates a person row in p4.things.persons.
func (w *World) CreatePerson(name string, madeBy Source, owner bool) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(name) < 1 || len(name) > 200 {
		return "", InvalidArgs("things: person name must be 1..200 chars")
	}
	id := uuid.NewString()
	srcJSON, _ := json.Marshal(madeBy)
	srcKey := SourceKey(madeBy)
	err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		return tx.Run(
			`INSERT INTO "p4.things.persons" ("person","name","owner","madeBy","madeByKey") VALUES (?,?,?,?,?)`,
			id, name, boolToInt(owner), string(srcJSON), srcKey,
		)
	})
	if err != nil {
		return "", err
	}
	if err := w.reloadLiveLocked(); err != nil {
		return "", err
	}
	return id, nil
}

// RenamePerson implements Person.renamePerson (auth: self only, not even another owner).
func (w *World) RenamePerson(caller Caller, personID, name string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" && (caller.Kind != "person" || caller.Person != personID) {
		return Denied("things: only the person themself may rename", Message(MsgNotGiven))
	}
	if len(name) < 1 || len(name) > 200 {
		return InvalidArgs("things: person name must be 1..200 chars")
	}
	if w.persons[personID] == nil {
		return InvalidArgs("things: no such person")
	}
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		return tx.Run(`UPDATE "p4.things.persons" SET "name" = ? WHERE "person" = ?`, name, personID)
	}); err != nil {
		return err
	}
	return w.reloadLiveLocked()
}

func (w *World) validateMakeThingLocked(caller Caller, workspace, kindName, name string) (*KindInfo, error) {
	// Permission before structure.
	if caller.Kind != "server" {
		ans := w.answersLocked(workspace, caller)[workspace]
		if ans == nil || !MayMake(ans.Makes, kindName) {
			return nil, Denied("things: may not make this kind here", Message(MsgMayNotMake))
		}
	}
	if w.workspaces[workspace] == nil {
		return nil, InvalidArgs("things: no such workspace", Message(MsgNotHere))
	}
	info := w.kinds[kindName]
	if info == nil {
		return nil, InvalidArgs("things: no such kind " + kindName)
	}
	if len(name) < 1 || len(name) > 200 {
		return nil, InvalidArgs("things: name must be 1..200 chars")
	}
	if info.Stacking == StackingNearest {
		for _, lk := range w.links[workspace] {
			if lk.Kind == kindName {
				return nil, InvalidArgs("things: nearest-stacking kind already linked here", Message(MsgOneHere))
			}
		}
	}
	return info, nil
}

// MakeThing implements Workspace.makeThing (and server-level make).
func (w *World) MakeThing(caller Caller, workspace, kindName, name string, input any, without Without, fixed bool) (string, error) {
	w.mu.Lock()
	locked := true
	defer func() {
		if locked {
			w.mu.Unlock()
		}
	}()

	info, err := w.validateMakeThingLocked(caller, workspace, kindName, name)
	if err != nil {
		return "", err
	}

	thingID := uuid.NewString()
	var makingFn func(thingID string, workspace string, input any) error
	if h := w.hooks[kindName]; h != nil {
		makingFn = h.Making
	}

	// Two-phase make: release w.mu across external h.Making so hook callbacks
	// into World cannot deadlock, then re-acquire and re-validate before committing.
	if makingFn != nil {
		w.mu.Unlock()
		locked = false
		makingErr := makingFn(thingID, workspace, input)
		w.mu.Lock()
		locked = true
		if makingErr != nil {
			w.pendingJobs = append(w.pendingJobs, JobRecord{
				Kind:    JobRetire,
				Payload: map[string]any{"thing": thingID, "kind": kindName},
			})
			return "", makingErr
		}
		info, err = w.validateMakeThingLocked(caller, workspace, kindName, name)
		if err != nil {
			w.pendingJobs = append(w.pendingJobs, JobRecord{
				Kind:    JobRetire,
				Payload: map[string]any{"thing": thingID, "kind": kindName},
			})
			return "", err
		}
	}

	now := w.now()
	madeBy := callerToSource(caller)
	srcJSON, _ := json.Marshal(madeBy)
	srcKey := SourceKey(madeBy)
	kindPluginSrc := PluginSource(PluginOfName(kindName))
	ver := int64(1)
	if info.Contract != nil {
		ver = int64(info.Contract.Version)
	}

	err = w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		if err := tx.Run(
			`INSERT INTO "p4.things.things" ("thing","kind","name","view","madeBy","madeByKey","madeAt","linkCount","fixed","touchedAt","attention","summary","summaryVersion","archivedAt") VALUES (?,?,?,?,?,?,?,1,?,?,?,'null',0,0)`,
			thingID, kindName, name, NoView, string(srcJSON), srcKey, now, boolToInt(fixed), now, string(AttentionNone),
		); err != nil {
			return err
		}
		if err := tx.Run(
			`INSERT INTO "p4.things.links" ("workspace","thing","kind","archivedAt") VALUES (?,?,?,0)`,
			workspace, thingID, kindName,
		); err != nil {
			return err
		}
		// Write default ticks (plugin-sourced) minus without.
		if err := writeDefaultTicksTx(tx, workspace, thingID, kindName, ver, info.DefaultTicks, without, kindPluginSrc); err != nil {
			return err
		}
		// Write maker ticks for person/agent makers.
		if makerP, ok := makerPartyOf(madeBy); ok {
			aud := AudienceOf(makerP.Kind)
			for _, t := range info.Ticks {
				if tf, exists := info.For[t.Name]; exists && IsFor(tf, true, aud) {
					if err := putTickTx(tx, workspace, thingID, kindName, makerP, t.Name, true, ver, madeBy); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		if makingFn != nil {
			w.pendingJobs = append(w.pendingJobs, JobRecord{
				Kind:    JobRetire,
				Payload: map[string]any{"thing": thingID, "kind": kindName},
			})
		}
		return "", err
	}
	if err := w.reloadLiveLocked(); err != nil {
		return "", err
	}
	w.pendingJobs = append(w.pendingJobs, JobRecord{
		Kind:    JobMade,
		Payload: map[string]any{"thing": thingID, "workspace": workspace, "kind": kindName},
	})
	return thingID, nil
}

// MakeWorkspace implements Workspace.makeWorkspace.
func (w *World) MakeWorkspace(caller Caller, parent, kindName, name string, input any, without Without) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if caller.Kind != "server" {
		ans := w.answersLocked(parent, caller)[parent]
		if ans == nil || !MayMake(ans.Makes, kindName) {
			return "", Denied("things: may not make workspace here", Message(MsgMayNotMake))
		}
	}
	parentRow := w.workspaces[parent]
	if parentRow == nil {
		return "", InvalidArgs("things: no such parent workspace", Message(MsgNotHere))
	}
	parentKind := w.workspaceKinds[parentRow.Kind]
	if parentKind == nil || parentKind.Leaf {
		return "", InvalidArgs("things: leaf workspace holds no workspaces", Message(MsgLeafHoldsNoWorkspaces))
	}
	wsKind := w.workspaceKinds[kindName]
	if wsKind == nil {
		return "", InvalidArgs("things: no such workspace kind " + kindName)
	}
	if wsKind.MadeIn != nil && !slices.Contains(wsKind.MadeIn, parentRow.Kind) {
		return "", InvalidArgs("things: workspace kind not allowed here", Message(MsgNotMadeHere))
	}
	if len(name) < 1 || len(name) > 200 {
		return "", InvalidArgs("things: name must be 1..200 chars")
	}

	wsID := uuid.NewString()
	now := w.now()
	madeBy := callerToSource(caller)
	srcJSON, _ := json.Marshal(madeBy)
	srcKey := SourceKey(madeBy)
	pathText := parentRow.PathText + wsID + "/"
	wsPluginSrc := PluginSource(PluginOfName(kindName))

	err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		if err := tx.Run(
			`INSERT INTO "p4.things.workspaces" ("workspace","kind","name","sort","view","madeBy","madeByKey","madeAt","parent","showsThings","showsPeople","pathText","touchedAt","attention","summary","summaryVersion","archivedAt","archived") VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,'null',0,0,0)`,
			wsID, kindName, name, FoldName(name), NoView, string(srcJSON), srcKey, now, parent,
			boolToInt(wsKind.ShowsThingsDefault()), boolToInt(!without.InheritedPeople && wsKind.ShowsPeopleDefault()), pathText, now, string(AttentionNone),
		); err != nil {
			return err
		}
		// If wsKind.Agent, put the workspace's own session agent party in.
		if wsKind.Agent {
			agParty := AgentParty(wsID)
			if err := putMemberTx(tx, wsID, agParty, ThingsPluginSource()); err != nil {
				return err
			}
		}
		// Write default ticks on workspace's own thing.
		if err := writeDefaultTicksTx(tx, wsID, wsID, WorkspaceKindName, 2, wsKind.DefaultTicks, without, wsPluginSrc); err != nil {
			return err
		}
		// Maker ticks: person gets all stored workspace ticks + @make:*; agent gets link, hide, rename + @make:*.
		if makerP, ok := makerPartyOf(madeBy); ok {
			// Ticks alone do not give presence. Put the maker in before
			// committing so a private place is never shared or inaccessible.
			if without.InheritedPeople {
				if err := putMemberTx(tx, wsID, makerP, ManualSource()); err != nil {
					return err
				}
			}
			if makerP.Kind == "person" {
				for _, t := range StoredWorkspaceTicks() {
					if err := putTickTx(tx, wsID, wsID, WorkspaceKindName, makerP, t, true, 2, madeBy); err != nil {
						return err
					}
				}
				if err := putTickTx(tx, wsID, wsID, WorkspaceKindName, makerP, MakeAny, true, 2, madeBy); err != nil {
					return err
				}
			} else if makerP.Kind == "agent" {
				for _, t := range []string{TickLink, TickHide, TickRename, MakeAny} {
					if err := putTickTx(tx, wsID, wsID, WorkspaceKindName, makerP, t, true, 2, madeBy); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if err := w.reloadLiveLocked(); err != nil {
		return "", err
	}
	w.pendingJobs = append(w.pendingJobs, JobRecord{
		Kind:    JobMade,
		Payload: map[string]any{"workspace": wsID, "parent": parent, "kind": kindName},
	})
	return wsID, nil
}

// LinkThing implements Workspace.linkThing.
func (w *World) LinkThing(caller Caller, workspace, thingID string, without Without) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if caller.Kind != "server" {
		if !w.hasWorkspaceTickLocked(workspace, caller, TickLink) {
			return Denied("things: needs link tick here", Message(MsgMayNotLink))
		}
		// Caller must have Link and access at the ancestor where the thing is linked, and it must not be hidden here.
		acc := w.accessOfLocked(workspace)
		th, ok := acc.Things[thingID]
		if !ok {
			return InvalidArgs("things: thing not available from above", Message(MsgNotHere))
		}
		if th.At == workspace {
			return InvalidArgs("things: already linked here", Message(MsgOneHere))
		}
		if !w.hasWorkspaceTickLocked(th.At, caller, TickLink) {
			return Denied("things: needs link tick at ancestor", Message(MsgMayNotLink))
		}
		if w.answersLocked(th.At, caller)[thingID] == nil {
			return Denied("things: no access at ancestor", Message(MsgNotGiven))
		}
	}

	thingRow := w.things[thingID]
	if thingRow == nil || w.workspaces[workspace] == nil {
		return InvalidArgs("things: no such thing or workspace", Message(MsgNotHere))
	}
	if thingRow.Fixed {
		return InvalidArgs("things: fixed thing cannot be linked elsewhere", Message(MsgFixedHereOnly))
	}
	info := w.kinds[thingRow.Kind]
	if info != nil && info.Workspaces == WorkspacesOne {
		return InvalidArgs("things: kind allows only one workspace", Message(MsgFixedHereOnly))
	}
	if w.links[workspace][thingID] != nil {
		return InvalidArgs("things: already linked here", Message(MsgOneHere))
	}
	if info != nil && info.Stacking == StackingNearest {
		for _, lk := range w.links[workspace] {
			if lk.Kind == thingRow.Kind {
				return InvalidArgs("things: nearest-stacking kind already linked here", Message(MsgOneHere))
			}
		}
	}

	ver := int64(1)
	if info != nil && info.Contract != nil {
		ver = int64(info.Contract.Version)
	}
	err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		if err := tx.Run(
			`INSERT INTO "p4.things.links" ("workspace","thing","kind","archivedAt") VALUES (?,?,?,0)`,
			workspace, thingID, thingRow.Kind,
		); err != nil {
			return err
		}
		if err := tx.Run(`UPDATE "p4.things.things" SET "linkCount" = "linkCount" + 1 WHERE "thing" = ?`, thingID); err != nil {
			return err
		}
		if info != nil {
			if err := writeDefaultTicksTx(tx, workspace, thingID, thingRow.Kind, ver, info.DefaultTicks, without, PluginSource(PluginOfName(thingRow.Kind))); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return w.reloadLiveLocked()
}

// UnlinkThing implements Workspace.unlinkThing.
// expect may be "", "remove", or "delete". Returns "removed" or "deleted".
func (w *World) UnlinkThing(caller Caller, workspace, thingID, expect string) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if caller.Kind != "server" && !w.hasWorkspaceTickLocked(workspace, caller, TickLink) {
		return "", Denied("things: needs link tick", Message(MsgNotGiven))
	}
	if w.links[workspace][thingID] == nil {
		return "", InvalidArgs("things: not linked here", Message(MsgNotLinkedHere))
	}
	thingRow := w.things[thingID]
	if thingRow == nil {
		return "", InvalidArgs("things: no such thing", Message(MsgNotHere))
	}
	if thingRow.Fixed {
		return "", InvalidArgs("things: fixed thing stays", Message(MsgFixedStays))
	}

	// Count remaining live links and check for archived links elsewhere.
	otherLive := 0
	for wsID, m := range w.links {
		if wsID != workspace && m[thingID] != nil {
			otherLive++
		}
	}
	var archivedLinkStamp int64
	if otherLive == 0 {
		row, err := w.db.Get(`SELECT "archivedAt" FROM "p4.things.links" WHERE "thing" = ? AND "archivedAt" != 0 LIMIT 1`, thingID)
		if err != nil {
			return "", err
		}
		if row != nil {
			archivedLinkStamp = row["archivedAt"].(int64)
		}
	}

	lastLink := otherLive == 0 && archivedLinkStamp == 0
	if lastLink && expect == "remove" {
		return "", InvalidArgs("things: last link deletes thing", Message(MsgLastLink))
	}

	outcome := "removed"
	err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		if err := tx.Run(`DELETE FROM "p4.things.links" WHERE "workspace" = ? AND "thing" = ?`, workspace, thingID); err != nil {
			return err
		}
		if err := tx.Run(`DELETE FROM "p4.things.ticks" WHERE "workspace" = ? AND "thing" = ?`, workspace, thingID); err != nil {
			return err
		}
		if otherLive > 0 {
			return tx.Run(`UPDATE "p4.things.things" SET "linkCount" = "linkCount" - 1 WHERE "thing" = ?`, thingID)
		}
		if archivedLinkStamp != 0 {
			// Only archived links remain: archive the thing and its marks under archivedLinkStamp.
			if err := tx.Run(`UPDATE "p4.things.things" SET "linkCount" = "linkCount" - 1, "archivedAt" = ? WHERE "thing" = ?`, archivedLinkStamp, thingID); err != nil {
				return err
			}
			return tx.Run(`UPDATE "p4.things.marks" SET "archivedAt" = ? WHERE "row" = ? AND "archivedAt" = 0`, archivedLinkStamp, thingID)
		}
		// Last link: delete thing and retire its source rows.
		outcome = "deleted"
		return w.deleteThingTx(tx, thingID, thingRow.Kind)
	})
	if err != nil {
		return "", err
	}
	if err := w.reloadLiveLocked(); err != nil {
		return "", err
	}
	return outcome, nil
}

// MoveThing implements Workspace.moveThing (atomic unlink+link preserving linkCount).
func (w *World) MoveThing(caller Caller, toWorkspace, fromWorkspace, thingID string, without Without) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if caller.Kind != "server" {
		if !w.hasWorkspaceTickLocked(toWorkspace, caller, TickLink) || !w.hasWorkspaceTickLocked(fromWorkspace, caller, TickLink) {
			return Denied("things: needs link at both workspaces", Message(MsgMayNotMove))
		}
		if w.answersLocked(fromWorkspace, caller)[thingID] == nil {
			return Denied("things: no access at source workspace", Message(MsgNotGiven))
		}
	}
	if w.links[fromWorkspace][thingID] == nil {
		return InvalidArgs("things: not linked at source", Message(MsgNotLinkedHere))
	}
	thingRow := w.things[thingID]
	if thingRow == nil || w.workspaces[toWorkspace] == nil {
		return InvalidArgs("things: missing thing or destination", Message(MsgNotHere))
	}
	if thingRow.Fixed {
		return InvalidArgs("things: fixed thing stays", Message(MsgFixedStays))
	}
	if w.links[toWorkspace][thingID] != nil {
		return InvalidArgs("things: already linked at destination", Message(MsgOneHere))
	}
	info := w.kinds[thingRow.Kind]
	if info != nil && info.Stacking == StackingNearest {
		for _, lk := range w.links[toWorkspace] {
			if lk.Kind == thingRow.Kind {
				return InvalidArgs("things: nearest-stacking kind already linked at destination", Message(MsgOneHere))
			}
		}
	}

	ver := int64(1)
	if info != nil && info.Contract != nil {
		ver = int64(info.Contract.Version)
	}
	err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		if err := tx.Run(`DELETE FROM "p4.things.links" WHERE "workspace" = ? AND "thing" = ?`, fromWorkspace, thingID); err != nil {
			return err
		}
		if err := tx.Run(`DELETE FROM "p4.things.ticks" WHERE "workspace" = ? AND "thing" = ?`, fromWorkspace, thingID); err != nil {
			return err
		}
		if err := tx.Run(`INSERT INTO "p4.things.links" ("workspace","thing","kind","archivedAt") VALUES (?,?,?,0)`, toWorkspace, thingID, thingRow.Kind); err != nil {
			return err
		}
		if info != nil {
			if err := writeDefaultTicksTx(tx, toWorkspace, thingID, thingRow.Kind, ver, info.DefaultTicks, without, PluginSource(PluginOfName(thingRow.Kind))); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return w.reloadLiveLocked()
}

// HideThing implements Workspace.hideThing.
func (w *World) HideThing(caller Caller, workspace, thingID string, shown bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" && !w.hasWorkspaceTickLocked(workspace, caller, TickHide) {
		return Denied("things: needs hide tick", Message(MsgNotGiven))
	}
	if w.workspaces[workspace] == nil {
		return InvalidArgs("things: no such workspace", Message(MsgNotHere))
	}
	if w.links[workspace][thingID] != nil {
		return InvalidArgs("things: cannot hide thing linked directly here", Message(MsgFromAboveOnly))
	}
	return w.setSwitchLocked(workspace, ThingItem(thingID), shown)
}

// SetShowsThings implements Workspace.setShowsThings.
func (w *World) SetShowsThings(caller Caller, workspace string, shown bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" && !w.hasWorkspaceTickLocked(workspace, caller, TickHide) {
		return Denied("things: needs hide tick", Message(MsgNotGiven))
	}
	if w.workspaces[workspace] == nil {
		return InvalidArgs("things: no such workspace", Message(MsgNotHere))
	}
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		return tx.Run(`UPDATE "p4.things.workspaces" SET "showsThings" = ? WHERE "workspace" = ?`, boolToInt(shown), workspace)
	}); err != nil {
		return err
	}
	return w.reloadLiveLocked()
}

// RenameThing implements Workspace.renameThing.
func (w *World) RenameThing(caller Caller, workspace, thingID, name string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" && !w.hasWorkspaceTickLocked(workspace, caller, TickRename) {
		return Denied("things: needs rename tick", Message(MsgNotGiven))
	}
	if w.links[workspace][thingID] == nil {
		return InvalidArgs("things: not linked here", Message(MsgNotLinkedHere))
	}
	if len(name) < 1 || len(name) > 200 {
		return InvalidArgs("things: name must be 1..200 chars")
	}
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		return tx.Run(`UPDATE "p4.things.things" SET "name" = ? WHERE "thing" = ?`, name, thingID)
	}); err != nil {
		return err
	}
	return w.reloadLiveLocked()
}

// SetView implements Workspace.setView.
func (w *World) SetView(caller Caller, workspace, thingID, view string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" && !w.hasWorkspaceTickLocked(workspace, caller, TickRename) {
		return Denied("things: needs rename tick", Message(MsgNotGiven))
	}
	if w.links[workspace][thingID] == nil {
		return InvalidArgs("things: not linked here", Message(MsgNotLinkedHere))
	}
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		return tx.Run(`UPDATE "p4.things.things" SET "view" = ? WHERE "thing" = ?`, view, thingID)
	}); err != nil {
		return err
	}
	return w.reloadLiveLocked()
}

// RenameWorkspace implements Workspace.renameWorkspace.
func (w *World) RenameWorkspace(caller Caller, parent, child, name string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" && !w.hasWorkspaceTickLocked(parent, caller, TickRename) {
		return Denied("things: needs rename tick", Message(MsgNotGiven))
	}
	ws := w.workspaces[child]
	if ws == nil || ws.Parent != parent {
		return InvalidArgs("things: not a workspace below this one", Message(MsgNotWorkspaceBelow))
	}
	if len(name) < 1 || len(name) > 200 {
		return InvalidArgs("things: name must be 1..200 chars")
	}
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		return tx.Run(`UPDATE "p4.things.workspaces" SET "name" = ?, "sort" = ? WHERE "workspace" = ?`, name, FoldName(name), child)
	}); err != nil {
		return err
	}
	return w.reloadLiveLocked()
}

// SetWorkspaceView implements Workspace.setWorkspaceView.
func (w *World) SetWorkspaceView(caller Caller, parent, child, view string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" && !w.hasWorkspaceTickLocked(parent, caller, TickRename) {
		return Denied("things: needs rename tick", Message(MsgNotGiven))
	}
	ws := w.workspaces[child]
	if ws == nil || ws.Parent != parent {
		return InvalidArgs("things: not a workspace below this one", Message(MsgNotWorkspaceBelow))
	}
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		return tx.Run(`UPDATE "p4.things.workspaces" SET "view" = ? WHERE "workspace" = ?`, view, child)
	}); err != nil {
		return err
	}
	return w.reloadLiveLocked()
}

// PutIn implements Workspace.putIn.
func (w *World) PutIn(caller Caller, workspace string, party Party, source Source) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" && !w.hasWorkspaceTickLocked(workspace, caller, TickManagePeople) {
		return Denied("things: needs managePeople tick", Message(MsgNotGiven))
	}
	if w.workspaces[workspace] == nil {
		return InvalidArgs("things: no such workspace", Message(MsgNotHere))
	}
	if party.Kind == "everyone" || party.Kind == "agents" {
		return InvalidArgs("things: cannot put everyone or agents into a workspace")
	}
	if party.Kind == "group" {
		g := w.groups[party.Group]
		if g == nil {
			return InvalidArgs("things: no such group")
		}
		if g.ManagedBy.Kind == "workspace" && !w.isOnWorkspacePathLocked(workspace, g.ManagedBy.Workspace) {
			return InvalidArgs("things: group outside subtree", Message(MsgGroupOutsideSubtree))
		}
	}
	if source.Kind == "" {
		source = ManualSource()
	}
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		return putMemberTx(tx, workspace, party, source)
	}); err != nil {
		return err
	}
	return w.reloadLiveLocked()
}

// TakeOut implements Workspace.takeOut.
func (w *World) TakeOut(caller Caller, workspace string, party Party) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" && !w.hasWorkspaceTickLocked(workspace, caller, TickManagePeople) {
		return Denied("things: needs managePeople tick", Message(MsgNotGiven))
	}
	if w.workspaces[workspace] == nil {
		return InvalidArgs("things: no such workspace", Message(MsgNotHere))
	}
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		return tx.Run(`DELETE FROM "p4.things.workspace-members" WHERE "workspace" = ? AND "partyKey" = ?`, workspace, PartyKey(party))
	}); err != nil {
		return err
	}
	return w.reloadLiveLocked()
}

// HideParty implements Workspace.hideParty.
func (w *World) HideParty(caller Caller, workspace string, party Party, shown bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" && !w.hasWorkspaceTickLocked(workspace, caller, TickManagePeople) {
		return Denied("things: needs managePeople tick", Message(MsgNotGiven))
	}
	if w.workspaces[workspace] == nil {
		return InvalidArgs("things: no such workspace", Message(MsgNotHere))
	}
	return w.setSwitchLocked(workspace, PartyItem(party), shown)
}

// SetShowsPeople implements Workspace.setShowsPeople.
func (w *World) SetShowsPeople(caller Caller, workspace string, shown bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" && !w.hasWorkspaceTickLocked(workspace, caller, TickManagePeople) {
		return Denied("things: needs managePeople tick", Message(MsgNotGiven))
	}
	if w.workspaces[workspace] == nil {
		return InvalidArgs("things: no such workspace", Message(MsgNotHere))
	}
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		return tx.Run(`UPDATE "p4.things.workspaces" SET "showsPeople" = ? WHERE "workspace" = ?`, boolToInt(shown), workspace)
	}); err != nil {
		return err
	}
	return w.reloadLiveLocked()
}

// MakeGroup implements Workspace.makeGroup (creates a workspace-managed group and puts it in).
func (w *World) MakeGroup(caller Caller, workspace, name string) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" && !w.hasWorkspaceTickLocked(workspace, caller, TickManagePeople) {
		return "", Denied("things: needs managePeople tick", Message(MsgNotGiven))
	}
	if w.workspaces[workspace] == nil {
		return "", InvalidArgs("things: no such workspace", Message(MsgNotHere))
	}
	if len(name) < 1 || len(name) > 200 {
		return "", InvalidArgs("things: group name must be 1..200 chars")
	}
	groupID := uuid.NewString()
	mb := ManagedByWorkspace(workspace)
	mbJSON, _ := json.Marshal(mb)
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		if err := tx.Run(
			`INSERT INTO "p4.things.groups" ("group","name","managedBy","managedByKey","outside") VALUES (?,?,?,?,0)`,
			groupID, name, string(mbJSON), ManagedByKey(mb),
		); err != nil {
			return err
		}
		return putMemberTx(tx, workspace, GroupParty(groupID), ManualSource())
	}); err != nil {
		return "", err
	}
	if err := w.reloadLiveLocked(); err != nil {
		return "", err
	}
	return groupID, nil
}

// MakeGroupDirect creates a group with an explicit ManagedBy and outside flag (server API).
func (w *World) MakeGroupDirect(name string, managedBy ManagedBy, outside bool) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	groupID := uuid.NewString()
	mbJSON, _ := json.Marshal(managedBy)
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		return tx.Run(
			`INSERT INTO "p4.things.groups" ("group","name","managedBy","managedByKey","outside") VALUES (?,?,?,?,?)`,
			groupID, name, string(mbJSON), ManagedByKey(managedBy), boolToInt(outside),
		)
	}); err != nil {
		return "", err
	}
	if err := w.reloadLiveLocked(); err != nil {
		return "", err
	}
	return groupID, nil
}

// requireGroupManagerLocked verifies groupID exists and caller manages it at write time
// (ERNDL-1724: single manager guard shared across Group member & invite mutations).
func (w *World) requireGroupManagerLocked(groupID string, caller Caller) (*GroupRow, error) {
	g := w.groups[groupID]
	if g == nil {
		return nil, InvalidArgs("things: no such group")
	}
	if !w.managesGroupLocked(g, caller) {
		return nil, Denied("things: group not managed by caller", Message(MsgGroupNotManaged))
	}
	return g, nil
}

// AddGroupMember implements Group.addMember.
func (w *World) AddGroupMember(caller Caller, groupID, personID string, source Source) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, err := w.requireGroupManagerLocked(groupID, caller); err != nil {
		return err
	}
	if w.persons[personID] == nil {
		return InvalidArgs("things: no such person")
	}
	if source.Kind == "" {
		source = ManualSource()
	}
	srcJSON, _ := json.Marshal(source)
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		return tx.Run(
			`INSERT OR REPLACE INTO "p4.things.group-members" ("group","person","source","sourceKey") VALUES (?,?,?,?)`,
			groupID, personID, string(srcJSON), SourceKey(source),
		)
	}); err != nil {
		return err
	}
	return w.reloadLiveLocked()
}

// RemoveGroupMember implements Group.removeMember (preserves provider and thing/share sourced rows).
func (w *World) RemoveGroupMember(caller Caller, groupID, personID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, err := w.requireGroupManagerLocked(groupID, caller); err != nil {
		return err
	}
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		for sk, row := range w.groupMembers[groupID][personID] {
			if TakenByRemoveMember(row.Source) {
				if err := tx.Run(`DELETE FROM "p4.things.group-members" WHERE "group" = ? AND "person" = ? AND "sourceKey" = ?`, groupID, personID, sk); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return w.reloadLiveLocked()
}

// SetTick implements Workspace.setTick (manual row) and server SetTicks.
func (w *World) SetTick(caller Caller, input TickInput, source ...Source) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" && !w.hasWorkspaceTickLocked(input.Workspace, caller, TickManageTicks) {
		return Denied("things: needs manageTicks", Message(MsgWhoMayNeedsManage))
	}
	src := ManualSource()
	if len(source) > 0 && source[0].Kind != "" {
		src = source[0]
	}

	own := input.Thing == input.Workspace
	var link *LinkRow
	if !own {
		link = w.links[input.Workspace][input.Thing]
	}
	if input.Gives != nil && *input.Gives && link == nil && !own {
		return InvalidArgs("things: not linked here; ticks given where linked", Message(MsgBelowLink))
	}
	var kind string
	if own {
		if w.workspaces[input.Workspace] == nil {
			return InvalidArgs("things: no such workspace", Message(MsgNotHere))
		}
		kind = WorkspaceKindName
	} else if link != nil {
		kind = link.Kind
	} else if th := w.things[input.Thing]; th != nil {
		kind = th.Kind
	} else {
		return InvalidArgs("things: no such thing", Message(MsgNotHere))
	}

	var info *KindInfo
	if kind == WorkspaceKindName {
		info = &WorkspaceContractKindInfo
	} else {
		info = w.kinds[kind]
	}
	if info == nil {
		return InvalidArgs("things: no such kind " + kind)
	}

	if input.Gives != nil {
		var forWhom TickFor
		var ok bool
		if IsMakeTick(input.Tick) && own && kind == WorkspaceKindName {
			forWhom, ok = w.makeTickForLocked(input.Tick)
		} else {
			forWhom, ok = TickForOf(info, input.Tick)
		}
		if !ok {
			return InvalidArgs(fmt.Sprintf("things: %s has no tick %s", kind, input.Tick))
		}
		if *input.Gives && !IsFor(forWhom, true, AudienceOf(input.Party.Kind)) {
			return InvalidArgs(
				fmt.Sprintf("things: %s of %s cannot be given to %s", input.Tick, kind, PartyKey(input.Party)),
				Message(MsgTickNotFor, input.Tick, PartyKey(input.Party)),
			)
		}
		if err := w.placementRefusalLocked(input.Workspace, input.Thing, input.Party, input.Tick, *input.Gives); err != nil {
			return err
		}
	}

	ver := int64(w.lookup.VersionOf(kind))
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		if input.Gives == nil {
			return tx.Run(
				`DELETE FROM "p4.things.ticks" WHERE "workspace" = ? AND "thing" = ? AND "partyKey" = ? AND "tick" = ? AND "sourceKey" = ?`,
				input.Workspace, input.Thing, PartyKey(input.Party), input.Tick, SourceKey(src),
			)
		}
		return putTickTx(tx, input.Workspace, input.Thing, kind, input.Party, input.Tick, *input.Gives, ver, src)
	}); err != nil {
		return err
	}
	return w.reloadLiveLocked()
}

func (w *World) makeTickForLocked(tick string) (TickFor, bool) {
	name, isAny := MakeTickTarget(tick)
	if isAny {
		return TickForAll, true
	}
	if k := w.kinds[name]; k != nil {
		return audienceOfMakers(k.Makers)
	}
	if ws := w.workspaceKinds[name]; ws != nil {
		return audienceOfMakers(ws.Makers)
	}
	if _, isIface := w.interfaceOwner[name]; isIface {
		return TickForAll, true
	}
	return "", false
}

func audienceOfMakers(m Makers) (TickFor, bool) {
	switch m {
	case MakersAnyone:
		return TickForAll, true
	case MakersPeople:
		return TickForPeople, true
	default:
		return "", false
	}
}

// SetMark implements MyMarks.set (apps/p4/plugins/things/my-marks.ts).
func (w *World) SetMark(caller Caller, workspace, rowID, markName string, value any) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "person" {
		return Denied("things: marks are a person's", Message(MsgNotGiven))
	}
	// Caller must be let in on rowID in workspace.
	if w.answersLocked(workspace, caller)[rowID] == nil {
		return Denied("things: not let in on row", Message(MsgNotGiven))
	}
	spec := w.marks[markName]
	if spec == nil {
		return InvalidArgs("things: no mark " + markName)
	}
	if spec.Validate != nil {
		if err := spec.Validate(value); err != nil {
			return InvalidArgs(fmt.Sprintf("things: mark %s: %v", markName, err))
		}
	}
	var currentVal any = spec.Fallback
	if byRow := w.markRows[caller.Person]; byRow != nil {
		if byMark := byRow[rowID]; byMark != nil {
			if existing := byMark[markName]; existing != nil {
				currentVal = existing.Value
			}
		}
	}
	if spec.Rises {
		newNum, ok1 := toFloat64(value)
		curNum, ok2 := toFloat64(currentVal)
		if !ok1 || !ok2 {
			return InvalidArgs("things: rising mark requires numeric value")
		}
		if newNum < curNum {
			return InvalidArgs("things: mark only rises", Message(MsgMarkBelow))
		}
		if newNum == curNum {
			return nil
		}
	}

	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		if value == spec.Fallback {
			return tx.Run(`DELETE FROM "p4.things.marks" WHERE "person" = ? AND "row" = ? AND "mark" = ?`, caller.Person, rowID, markName)
		}
		valJSON, _ := json.Marshal(value)
		return tx.Run(
			`INSERT OR REPLACE INTO "p4.things.marks" ("person","row","mark","value","archivedAt") VALUES (?,?,?,?,0)`,
			caller.Person, rowID, markName, string(valJSON),
		)
	}); err != nil {
		return err
	}
	return w.reloadLiveLocked()
}

// DefaultApp returns the persisted default app view ID (DefaultApp.app).
func (w *World) DefaultApp(caller Caller) (string, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if caller.Kind != "person" && caller.Kind != "server" {
		return "", Denied("things: default app is for persons", Message(MsgNotGiven))
	}
	return w.homeApp, nil
}

// SetDefaultApp implements DefaultApp.setApp (owner only).
func (w *World) SetDefaultApp(caller Caller, app string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" {
		if caller.Kind != "person" || w.persons[caller.Person] == nil || !w.persons[caller.Person].Owner {
			return Denied("things: only owners may set default app", Message(MsgNotGiven))
		}
	}
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		return tx.Run(`INSERT OR REPLACE INTO "p4.things.home" ("mark","app") VALUES ('home', ?)`, app)
	}); err != nil {
		return err
	}
	w.homeApp = app
	return nil
}

// ArchiveWorkspace implements Workspace.archiveWorkspace (archive=true archives live subtree; archive=false restores).
func (w *World) ArchiveWorkspace(caller Caller, parent, workspace string, archived bool) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" && !w.hasWorkspaceTickLocked(parent, caller, TickLink) {
		return false, Denied("things: needs link tick", Message(MsgNotGiven))
	}
	if archived {
		ws := w.workspaces[workspace]
		if ws == nil || ws.Parent != parent {
			return false, InvalidArgs("things: not a workspace below this one", Message(MsgNotWorkspaceBelow))
		}
		// Gather live subtree workspaces.
		var subtree []string
		var subtreeLines []SubtreeLine
		for id, row := range w.workspaces {
			if strings.HasPrefix(row.PathText, ws.PathText) {
				subtree = append(subtree, id)
				subtreeLines = append(subtreeLines, SubtreeLine{
					Workspace: id,
					Kind:      row.Kind,
					Parent:    row.Parent,
					PathText:  row.PathText,
				})
			}
		}
		told := HangingFrom(workspace, subtreeLines)
		err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
			stamp, err := w.nextArchiveStampTx(tx)
			if err != nil {
				return err
			}
			for _, wsID := range subtree {
				if err := tx.Run(`UPDATE "p4.things.workspaces" SET "archivedAt" = ?, "archived" = 1 WHERE "workspace" = ? AND "archivedAt" = 0`, stamp, wsID); err != nil {
					return err
				}
				if err := tx.Run(`UPDATE "p4.things.links" SET "archivedAt" = ? WHERE "workspace" = ? AND "archivedAt" = 0`, stamp, wsID); err != nil {
					return err
				}
				if err := tx.Run(`UPDATE "p4.things.ticks" SET "archivedAt" = ? WHERE "workspace" = ? AND "archivedAt" = 0`, stamp, wsID); err != nil {
					return err
				}
				if err := tx.Run(`UPDATE "p4.things.switches" SET "archivedAt" = ? WHERE "workspace" = ? AND "archivedAt" = 0`, stamp, wsID); err != nil {
					return err
				}
				if err := tx.Run(`UPDATE "p4.things.workspace-members" SET "archivedAt" = ? WHERE "workspace" = ? AND "archivedAt" = 0`, stamp, wsID); err != nil {
					return err
				}
				agKey := PartyKey(AgentParty(wsID))
				if err := tx.Run(`UPDATE "p4.things.workspace-members" SET "archivedAt" = ? WHERE "partyKey" = ? AND "archivedAt" = 0`, stamp, agKey); err != nil {
					return err
				}
				if err := tx.Run(`UPDATE "p4.things.ticks" SET "archivedAt" = ? WHERE "partyKey" = ? AND "archivedAt" = 0`, stamp, agKey); err != nil {
					return err
				}
				if err := tx.Run(`UPDATE "p4.things.switches" SET "archivedAt" = ? WHERE "itemKey" = ? AND "archivedAt" = 0`, stamp, agKey); err != nil {
					return err
				}
				if err := tx.Run(`UPDATE "p4.things.marks" SET "archivedAt" = ? WHERE "row" = ? AND "archivedAt" = 0`, stamp, wsID); err != nil {
					return err
				}
			}
			// Archive things that have no live link outside the subtree.
			subtreeSet := make(map[string]bool, len(subtree))
			for _, id := range subtree {
				subtreeSet[id] = true
			}
			for _, wsID := range subtree {
				for thingID := range w.links[wsID] {
					hasOutside := false
					for otherWS, m := range w.links {
						if !subtreeSet[otherWS] && m[thingID] != nil {
							hasOutside = true
							break
						}
					}
					if !hasOutside {
						if err := tx.Run(`UPDATE "p4.things.things" SET "archivedAt" = ? WHERE "thing" = ? AND "archivedAt" = 0`, stamp, thingID); err != nil {
							return err
						}
						if err := tx.Run(`UPDATE "p4.things.marks" SET "archivedAt" = ? WHERE "row" = ? AND "archivedAt" = 0`, stamp, thingID); err != nil {
							return err
						}
					}
				}
			}
			return nil
		})
		if err != nil {
			return false, err
		}
		w.recordWorkspaceChangeLocked(WorkspaceChange{
			Change:     WorkspaceChangeArchived,
			Top:        workspace,
			Workspaces: told,
		})
		return true, w.reloadLiveLocked()
	}

	// Restore archived workspace through nearest live ancestor (parent).
	row, err := w.db.Get(`SELECT "parent","archivedAt","pathText" FROM "p4.things.workspaces" WHERE "workspace" = ?`, workspace)
	if err != nil {
		return false, err
	}
	if row == nil {
		return false, InvalidArgs("things: no such workspace", Message(MsgNotWorkspaceBelow))
	}
	stamp := row["archivedAt"].(int64)
	if stamp == 0 {
		return false, nil // already live
	}
	if row["parent"].(string) != parent {
		return false, InvalidArgs("things: restore from nearest live ancestor", Message(MsgRestoreFromNearest))
	}
	pathText := row["pathText"].(string)
	var restoredLines []SubtreeLine
	err = w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		rows, err := tx.All(`SELECT "workspace","kind","parent","pathText" FROM "p4.things.workspaces" WHERE "archivedAt" = ? AND "pathText" LIKE ? ORDER BY "pathText" ASC`, stamp, pathText+"%")
		if err != nil {
			return err
		}
		for _, r := range rows {
			restoredLines = append(restoredLines, SubtreeLine{
				Workspace: r["workspace"].(string),
				Kind:      r["kind"].(string),
				Parent:    r["parent"].(string),
				PathText:  r["pathText"].(string),
			})
		}
		if err := tx.Run(`UPDATE "p4.things.workspaces" SET "archivedAt" = 0, "archived" = 0 WHERE "archivedAt" = ? AND "pathText" LIKE ?`, stamp, pathText+"%"); err != nil {
			return err
		}
		if err := tx.Run(`UPDATE "p4.things.links" SET "archivedAt" = 0 WHERE "archivedAt" = ?`, stamp); err != nil {
			return err
		}
		if err := tx.Run(`UPDATE "p4.things.ticks" SET "archivedAt" = 0 WHERE "archivedAt" = ?`, stamp); err != nil {
			return err
		}
		if err := tx.Run(`UPDATE "p4.things.switches" SET "archivedAt" = 0 WHERE "archivedAt" = ?`, stamp); err != nil {
			return err
		}
		if err := tx.Run(`UPDATE "p4.things.workspace-members" SET "archivedAt" = 0 WHERE "archivedAt" = ?`, stamp); err != nil {
			return err
		}
		if err := tx.Run(`UPDATE "p4.things.things" SET "archivedAt" = 0 WHERE "archivedAt" = ?`, stamp); err != nil {
			return err
		}
		return tx.Run(`UPDATE "p4.things.marks" SET "archivedAt" = 0 WHERE "archivedAt" = ?`, stamp)
	})
	if err != nil {
		return false, err
	}
	w.recordWorkspaceChangeLocked(WorkspaceChange{
		Change:     WorkspaceChangeRestored,
		Top:        workspace,
		Workspaces: HangingFrom(workspace, restoredLines),
	})
	return false, w.reloadLiveLocked()
}

func (w *World) nextArchiveStampTx(tx sqlite.SqliteExecutor) (int64, error) {
	now := w.now()
	row, err := tx.Get(`SELECT "archivedAt" FROM "p4.things.archive-clock" WHERE "clock" = 'clock'`)
	if err != nil {
		return 0, err
	}
	next := now
	if row != nil {
		last := row["archivedAt"].(int64)
		if next <= last {
			next = last + 1
		}
	}
	if err := tx.Run(`INSERT OR REPLACE INTO "p4.things.archive-clock" ("clock","archivedAt") VALUES ('clock', ?)`, next); err != nil {
		return 0, err
	}
	return next, nil
}

// MoveWorkspace implements Workspace.moveWorkspace: rewrites subtree pathText (incl. archived rows)
// and deletes out-of-subtree workspace-managed group uses.
func (w *World) MoveWorkspace(caller Caller, parent, workspace, toParent string) (MovedUses, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" {
		if !w.hasWorkspaceTickLocked(parent, caller, TickLink) || !w.hasWorkspaceTickLocked(toParent, caller, TickLink) {
			return MovedUses{}, Denied("things: needs link at parent and destination", Message(MsgMayNotMoveWorkspace))
		}
	}
	ws := w.workspaces[workspace]
	if ws == nil || ws.Parent != parent || ws.Parent == NoParent {
		return MovedUses{}, InvalidArgs("things: not a live child workspace", Message(MsgNotWorkspaceBelow))
	}
	dest := w.workspaces[toParent]
	if dest == nil {
		return MovedUses{}, InvalidArgs("things: destination does not exist", Message(MsgNotHere))
	}
	if dest.Workspace == workspace || strings.HasPrefix(dest.PathText, ws.PathText) {
		return MovedUses{}, InvalidArgs("things: cannot move workspace into itself", Message(MsgMoveIntoItself))
	}
	destKind := w.workspaceKinds[dest.Kind]
	if destKind == nil || destKind.Leaf {
		return MovedUses{}, InvalidArgs("things: leaf holds no workspaces", Message(MsgLeafHoldsNoWorkspaces))
	}
	wsKind := w.workspaceKinds[ws.Kind]
	if wsKind != nil && wsKind.MadeIn != nil && !slices.Contains(wsKind.MadeIn, dest.Kind) {
		return MovedUses{}, InvalidArgs("things: workspace kind cannot move here", Message(MsgNotMovedHere))
	}

	oldPrefix := ws.PathText
	newPrefix := dest.PathText + workspace + "/"
	var uses MovedUses
	err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		// Rewrite parent on target workspace.
		if err := tx.Run(`UPDATE "p4.things.workspaces" SET "parent" = ? WHERE "workspace" = ?`, toParent, workspace); err != nil {
			return err
		}
		// Rewrite pathText on all rows in subtree (including archived rows).
		subRows, err := tx.All(`SELECT "workspace","pathText" FROM "p4.things.workspaces" WHERE "pathText" LIKE ?`, oldPrefix+"%")
		if err != nil {
			return err
		}
		subIDs := make([]string, 0, len(subRows))
		for _, r := range subRows {
			id := r["workspace"].(string)
			pt := r["pathText"].(string)
			newPT := newPrefix + strings.TrimPrefix(pt, oldPrefix)
			if err := tx.Run(`UPDATE "p4.things.workspaces" SET "pathText" = ? WHERE "workspace" = ?`, newPT, id); err != nil {
				return err
			}
			subIDs = append(subIDs, id)
		}
		// Prune out-of-subtree workspace-managed group uses in moved subtree.
		newAncestors := make(map[string]bool)
		for _, a := range PathOf(newPrefix) {
			newAncestors[a] = true
		}
		subSet := make(map[string]bool, len(subIDs))
		for _, id := range subIDs {
			subSet[id] = true
		}
		for gid, g := range w.groups {
			if g.ManagedBy.Kind != "workspace" {
				continue
			}
			mgr := g.ManagedBy.Workspace
			if newAncestors[mgr] || subSet[mgr] {
				continue
			}
			gKey := PartyKey(GroupParty(gid))
			for _, wsID := range subIDs {
				if n, err := tx.RunCounted(`DELETE FROM "p4.things.workspace-members" WHERE "workspace" = ? AND "partyKey" = ?`, wsID, gKey); err != nil {
					return err
				} else {
					uses.Members += int(n)
				}
				if n, err := tx.RunCounted(`DELETE FROM "p4.things.ticks" WHERE "workspace" = ? AND "partyKey" = ?`, wsID, gKey); err != nil {
					return err
				} else {
					uses.Ticks += int(n)
				}
				if n, err := tx.RunCounted(`DELETE FROM "p4.things.invites" WHERE "workspace" = ? AND "group" = ?`, wsID, gid); err != nil {
					return err
				} else {
					uses.Invites += int(n)
				}
			}
		}
		return nil
	})
	if err != nil {
		return MovedUses{}, err
	}
	return uses, w.reloadLiveLocked()
}

// MovedUses counts out-of-subtree group uses pruned by MoveWorkspace.
type MovedUses struct {
	Members int `json:"members"`
	Ticks   int `json:"ticks"`
	Invites int `json:"invites"`
}

// RemoveWorkspace implements Workspace.removeWorkspace: cuts top workspace line immediately
// and enqueues p4.things.remove.
func (w *World) RemoveWorkspace(caller Caller, parent, workspace string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" && !w.hasWorkspaceTickLocked(parent, caller, TickLink) {
		return Denied("things: needs link tick", Message(MsgNotGiven))
	}
	row, err := w.db.Get(`SELECT "parent","kind" FROM "p4.things.workspaces" WHERE "workspace" = ?`, workspace)
	if err != nil {
		return err
	}
	if row == nil || row["parent"].(string) != parent || row["parent"].(string) == NoParent {
		return InvalidArgs("things: not a child workspace", Message(MsgNotWorkspaceBelow))
	}
	kind := row["kind"].(string)
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		return tx.Run(`DELETE FROM "p4.things.workspaces" WHERE "workspace" = ?`, workspace)
	}); err != nil {
		return err
	}
	w.pendingJobs = append(w.pendingJobs, JobRecord{
		Kind:    JobRemove,
		Payload: map[string]any{"workspace": workspace, "kind": kind},
	})
	w.recordWorkspaceChangeLocked(WorkspaceChange{
		Change:     WorkspaceChangeRemoved,
		Top:        workspace,
		Workspaces: []ChangedWorkspace{{Workspace: workspace, Kind: kind}},
	})
	return w.reloadLiveLocked()
}

// InviteArgs holds arguments for Workspace.invite.
type InviteArgs struct {
	Workspace string
	Role      string // "member" or "guest"
	Note      string
	Several   bool
	ExpiresMs int64 // relative duration; defaults to 7 days
	Group     string
	By        Source
}

const (
	defaultInviteExpiresMs int64 = 7 * 24 * 60 * 60 * 1000
	inviteSweepLimit             = 100
)

// CreateInvite implements Workspace.invite. Returns "<invite>.<secret>".
func (w *World) CreateInvite(caller Caller, args InviteArgs) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" && !w.hasWorkspaceTickLocked(args.Workspace, caller, TickManagePeople) {
		return "", Denied("things: needs managePeople tick", Message(MsgNotGiven))
	}
	if w.workspaces[args.Workspace] == nil {
		return "", InvalidArgs("things: no such workspace", Message(MsgNotHere))
	}
	if args.Role != "member" && args.Role != "guest" {
		return "", InvalidArgs("things: role must be member or guest")
	}
	if args.Role == "guest" {
		if guestsID := w.guestsGroupOfLocked(args.Workspace); guestsID != "" {
			if w.workspaceMembers[args.Workspace][PartyKey(GroupParty(guestsID))] == nil {
				return "", InvalidArgs("things: guests taken out", Message(MsgGuestsOut))
			}
		}
	}
	if args.Group != NoGroup {
		g, err := w.requireGroupManagerLocked(args.Group, caller)
		if err != nil {
			return "", err
		}
		if g.ManagedBy.Kind == "workspace" && !w.isOnWorkspacePathLocked(args.Workspace, g.ManagedBy.Workspace) {
			return "", InvalidArgs("things: group outside subtree", Message(MsgGroupOutsideSubtree))
		}
	}

	inviteID := uuid.NewString()
	secret, err := generateInviteSecret()
	if err != nil {
		return "", err
	}
	now := w.now()
	dur := args.ExpiresMs
	if dur <= 0 {
		dur = defaultInviteExpiresMs
	}
	by := args.By
	if by.Kind == "" {
		by = callerToSource(caller)
	}
	byJSON, _ := json.Marshal(by)
	err = w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		// Sweep up to 100 expired invites.
		if err := tx.Run(`DELETE FROM "p4.things.invites" WHERE "invite" IN (SELECT "invite" FROM "p4.things.invites" WHERE "expiresAt" <= ? ORDER BY "expiresAt" ASC LIMIT ?)`, now, inviteSweepLimit); err != nil {
			return err
		}
		return tx.Run(
			`INSERT INTO "p4.things.invites" ("invite","hash","workspace","role","note","expiresAt","several","group","by","byKey","redeemedBy") VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
			inviteID, hashToken(secret), args.Workspace, args.Role, args.Note, now+dur, boolToInt(args.Several), args.Group, string(byJSON), SourceKey(by), NoPerson,
		)
	})
	if err != nil {
		return "", err
	}
	return inviteID + "." + secret, nil
}

// RedeemResult is the outcome of RedeemInvite.
type RedeemResult struct {
	Kind      string // "joined", "made", "asks", "refused"
	Reason    string // for "refused": "invalid", "expired", "gone", "inviter", "guestsOut", "groupGone"
	Workspace string
	Path      []string
	Person    string
	Name      string
	Note      string
}

// RedeemInvite redeems an invite link "<invite>.<secret>" for a signed-in person, named newcomer, or unnamed newcomer.
func (w *World) RedeemInvite(link string, signedInPerson, newcomerName string) (RedeemResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	inviteID, secret, ok := strings.Cut(link, ".")
	if !ok || inviteID == "" || secret == "" {
		return RedeemResult{Kind: "refused", Reason: "invalid"}, nil
	}
	row, err := w.db.Get(`SELECT "invite","hash","workspace","role","note","expiresAt","several","group","by","byKey","redeemedBy" FROM "p4.things.invites" WHERE "invite" = ?`, inviteID)
	if err != nil {
		return RedeemResult{}, err
	}
	if row == nil || !matchesTokenHash(secret, row["hash"].(string)) {
		return RedeemResult{Kind: "refused", Reason: "invalid"}, nil
	}
	wsID := row["workspace"].(string)
	ws := w.workspaces[wsID]
	if ws == nil {
		_ = w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
			return tx.Run(`DELETE FROM "p4.things.invites" WHERE "invite" = ?`, inviteID)
		})
		return RedeemResult{Kind: "refused", Reason: "gone"}, nil
	}
	if row["expiresAt"].(int64) <= w.now() {
		return RedeemResult{Kind: "refused", Reason: "expired"}, nil
	}
	var by Source
	_ = json.Unmarshal([]byte(row["by"].(string)), &by)
	// Re-check inviter's live managePeople if inviter is person or agent.
	if by.Kind == "person" {
		if !w.hasWorkspaceTickLocked(wsID, PersonCaller(by.Person), TickManagePeople) {
			return RedeemResult{Kind: "refused", Reason: "inviter"}, nil
		}
	} else if by.Kind == "agent" {
		if !w.hasWorkspaceTickLocked(wsID, AgentCaller(by.Session), TickManagePeople) {
			return RedeemResult{Kind: "refused", Reason: "inviter"}, nil
		}
	}

	path := PathOf(ws.PathText)
	redeemedBy := row["redeemedBy"].(string)
	if redeemedBy != NoPerson {
		if signedInPerson != "" {
			return RedeemResult{Kind: "refused", Reason: "invalid"}, nil
		}
		marked := w.persons[redeemedBy]
		if marked == nil {
			return RedeemResult{Kind: "refused", Reason: "invalid"}, nil
		}
		return RedeemResult{Kind: "made", Workspace: wsID, Path: path, Person: marked.Person, Name: marked.Name}, nil
	}

	groupID := row["group"].(string)
	if groupID != NoGroup {
		g := w.groups[groupID]
		if g == nil || (g.ManagedBy.Kind == "workspace" && !w.isOnWorkspacePathLocked(wsID, g.ManagedBy.Workspace)) {
			return RedeemResult{Kind: "refused", Reason: "groupGone"}, nil
		}
	}
	role := row["role"].(string)
	guestsID := w.guestsGroupOfLocked(wsID)
	if role == "guest" && guestsID != "" && w.workspaceMembers[wsID][PartyKey(GroupParty(guestsID))] == nil {
		return RedeemResult{Kind: "refused", Reason: "guestsOut"}, nil
	}
	if signedInPerson == "" && newcomerName == "" {
		return RedeemResult{Kind: "asks", Note: row["note"].(string)}, nil
	}
	if signedInPerson != "" && w.persons[signedInPerson] == nil {
		return RedeemResult{Kind: "refused", Reason: "invalid"}, nil
	}

	several := row["several"].(int64) != 0
	actsAs := actsAsSource(by)
	actsJSON, _ := json.Marshal(actsAs)
	var personID string
	err = w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		if signedInPerson != "" {
			personID = signedInPerson
		} else {
			personID = uuid.NewString()
			byJSON, _ := json.Marshal(by)
			if err := tx.Run(
				`INSERT INTO "p4.things.persons" ("person","name","owner","madeBy","madeByKey") VALUES (?,?,0,?,?)`,
				personID, newcomerName, string(byJSON), SourceKey(by),
			); err != nil {
				return err
			}
		}
		if role == "member" {
			if w.workspaceMembers[wsID][PartyKey(PersonParty(personID))] == nil {
				if err := putMemberTx(tx, wsID, PersonParty(personID), actsAs); err != nil {
					return err
				}
			}
		} else {
			gid := guestsID
			if gid == "" {
				gid = uuid.NewString()
				mb := ManagedByWorkspace(wsID)
				mbJSON, _ := json.Marshal(mb)
				if err := tx.Run(
					`INSERT INTO "p4.things.groups" ("group","name","managedBy","managedByKey","outside") VALUES (?,?,?,?,1)`,
					gid, "Guests", string(mbJSON), ManagedByKey(mb),
				); err != nil {
					return err
				}
				if err := putMemberTx(tx, wsID, GroupParty(gid), ThingsPluginSource()); err != nil {
					return err
				}
			}
			if err := tx.Run(
				`INSERT OR REPLACE INTO "p4.things.group-members" ("group","person","source","sourceKey") VALUES (?,?,?,?)`,
				gid, personID, string(actsJSON), SourceKey(actsAs),
			); err != nil {
				return err
			}
		}
		if groupID != NoGroup {
			if err := tx.Run(
				`INSERT OR REPLACE INTO "p4.things.group-members" ("group","person","source","sourceKey") VALUES (?,?,?,?)`,
				groupID, personID, string(actsJSON), SourceKey(actsAs),
			); err != nil {
				return err
			}
		}
		if !several {
			if signedInPerson == "" {
				return tx.Run(`UPDATE "p4.things.invites" SET "redeemedBy" = ? WHERE "invite" = ?`, personID, inviteID)
			}
			return tx.Run(`DELETE FROM "p4.things.invites" WHERE "invite" = ?`, inviteID)
		}
		return nil
	})
	if err != nil {
		return RedeemResult{}, err
	}
	if err := w.reloadLiveLocked(); err != nil {
		return RedeemResult{}, err
	}
	if signedInPerson == "" {
		return RedeemResult{Kind: "made", Workspace: wsID, Path: path, Person: personID, Name: newcomerName}, nil
	}
	return RedeemResult{Kind: "joined", Workspace: wsID, Path: path}, nil
}

// IsMultiUseInvite reports whether link names an active multi-use invite.
func (w *World) IsMultiUseInvite(link string) bool {
	if w == nil {
		return false
	}
	inviteID, _, ok := strings.Cut(link, ".")
	if !ok || inviteID == "" {
		return false
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	row, err := w.db.Get(`SELECT "several" FROM "p4.things.invites" WHERE "invite" = ?`, inviteID)
	if err != nil || row == nil {
		return false
	}
	sev, _ := row["several"].(int64)
	return sev != 0
}

// SpendInvite completes the two-phase spend for a one-use newcomer invite link.
// Returns "spent" or "lost".
func (w *World) SpendInvite(link, personID string) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	inviteID, secret, ok := strings.Cut(link, ".")
	if !ok {
		return "lost", nil
	}
	row, err := w.db.Get(`SELECT "hash","redeemedBy" FROM "p4.things.invites" WHERE "invite" = ?`, inviteID)
	if err != nil {
		return "", err
	}
	if row == nil || !matchesTokenHash(secret, row["hash"].(string)) || row["redeemedBy"].(string) != personID {
		return "lost", nil
	}
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		return tx.Run(`DELETE FROM "p4.things.invites" WHERE "invite" = ?`, inviteID)
	}); err != nil {
		return "", err
	}
	return "spent", nil
}

// PutGuestsBack implements Workspace.putGuestsBack (v2).
func (w *World) PutGuestsBack(caller Caller, workspace string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" && !w.hasWorkspaceTickLocked(workspace, caller, TickManagePeople) {
		return Denied("things: needs managePeople tick", Message(MsgNotGiven))
	}
	if w.workspaces[workspace] == nil {
		return InvalidArgs("things: no such workspace", Message(MsgNotHere))
	}
	guestsID := w.guestsGroupOfLocked(workspace)
	if guestsID == "" {
		return nil
	}
	party := GroupParty(guestsID)
	if w.workspaceMembers[workspace][PartyKey(party)] != nil {
		return nil
	}
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		return putMemberTx(tx, workspace, party, ManualSource())
	}); err != nil {
		return err
	}
	return w.reloadLiveLocked()
}

// DeleteEverythingFrom retires an automated source and settles orphan non-owner persons made by it
// (apps/p4/plugins/things/cleanup.ts:43-75).
func (w *World) DeleteEverythingFrom(source Source) ([]string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !source.IsCleanupSource() {
		return nil, InvalidArgs("things: cleanup applies only to automated sources")
	}
	var signedOut []string
	err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		if err := w.deleteSourceRowsTx(tx, source); err != nil {
			return err
		}
		var err error
		signedOut, err = w.settleOrphanPersonsTx(tx, SourceKey(source))
		return err
	})
	if err != nil {
		return nil, err
	}
	for _, p := range signedOut {
		w.pendingJobs = append(w.pendingJobs, JobRecord{
			Kind:    JobSignOut,
			Payload: map[string]any{"person": p},
		})
	}
	return signedOut, w.reloadLiveLocked()
}

func (w *World) deleteThingTx(tx sqlite.SqliteExecutor, thingID, kind string) error {
	if err := tx.Run(`DELETE FROM "p4.things.links" WHERE "thing" = ?`, thingID); err != nil {
		return err
	}
	if err := tx.Run(`DELETE FROM "p4.things.ticks" WHERE "thing" = ?`, thingID); err != nil {
		return err
	}
	if err := tx.Run(`DELETE FROM "p4.things.switches" WHERE "itemKey" = ?`, ThingItemKey(thingID)); err != nil {
		return err
	}
	if err := tx.Run(`DELETE FROM "p4.things.marks" WHERE "row" = ?`, thingID); err != nil {
		return err
	}
	if err := w.deleteSourceRowsTx(tx, ThingSource(thingID)); err != nil {
		return err
	}
	if err := tx.Run(`DELETE FROM "p4.things.things" WHERE "thing" = ?`, thingID); err != nil {
		return err
	}
	w.pendingJobs = append(w.pendingJobs, JobRecord{
		Kind:    JobRetire,
		Payload: map[string]any{"thing": thingID, "kind": kind},
	})
	return nil
}

func (w *World) deleteSourceRowsTx(tx sqlite.SqliteExecutor, source Source) error {
	sk := SourceKey(source)
	if err := tx.Run(`DELETE FROM "p4.things.ticks" WHERE "sourceKey" = ?`, sk); err != nil {
		return err
	}
	if err := tx.Run(`DELETE FROM "p4.things.group-members" WHERE "sourceKey" = ?`, sk); err != nil {
		return err
	}
	if err := tx.Run(`DELETE FROM "p4.things.workspace-members" WHERE "sourceKey" = ?`, sk); err != nil {
		return err
	}
	if err := tx.Run(`DELETE FROM "p4.things.invites" WHERE "byKey" = ?`, sk); err != nil {
		return err
	}
	// Remove groups managed by this source.
	managed, err := tx.All(`SELECT "group" FROM "p4.things.groups" WHERE "managedByKey" = ?`, sk)
	if err != nil {
		return err
	}
	for _, r := range managed {
		gid := r["group"].(string)
		gKey := PartyKey(GroupParty(gid))
		if err := tx.Run(`DELETE FROM "p4.things.group-members" WHERE "group" = ?`, gid); err != nil {
			return err
		}
		if err := tx.Run(`DELETE FROM "p4.things.workspace-members" WHERE "partyKey" = ?`, gKey); err != nil {
			return err
		}
		if err := tx.Run(`DELETE FROM "p4.things.ticks" WHERE "partyKey" = ?`, gKey); err != nil {
			return err
		}
		if err := tx.Run(`DELETE FROM "p4.things.switches" WHERE "itemKey" = ?`, gKey); err != nil {
			return err
		}
		if err := tx.Run(`DELETE FROM "p4.things.invites" WHERE "group" = ?`, gid); err != nil {
			return err
		}
		if err := tx.Run(`DELETE FROM "p4.things.groups" WHERE "group" = ?`, gid); err != nil {
			return err
		}
	}
	return nil
}

func (w *World) settleOrphanPersonsTx(tx sqlite.SqliteExecutor, retiredSourceKey string) ([]string, error) {
	rows, err := tx.All(`SELECT "person" FROM "p4.things.persons" WHERE "madeByKey" = ? AND "owner" = 0`, retiredSourceKey)
	if err != nil {
		return nil, err
	}
	var forgotten []string
	for _, r := range rows {
		pid := r["person"].(string)
		pKey := PartyKey(PersonParty(pid))
		ownSrc := SourceKey(PersonSource(pid))
		// Check if anything non-self remains in group-members, workspace-members, or ticks.
		gm, err := tx.Get(`SELECT 1 FROM "p4.things.group-members" WHERE "person" = ? AND "sourceKey" != ? LIMIT 1`, pid, ownSrc)
		if err != nil {
			return nil, err
		}
		if gm != nil {
			continue
		}
		wm, err := tx.Get(`SELECT 1 FROM "p4.things.workspace-members" WHERE "partyKey" = ? AND "sourceKey" != ? LIMIT 1`, pKey, ownSrc)
		if err != nil {
			return nil, err
		}
		if wm != nil {
			continue
		}
		tk, err := tx.Get(`SELECT 1 FROM "p4.things.ticks" WHERE "partyKey" = ? AND "sourceKey" != ? LIMIT 1`, pKey, ownSrc)
		if err != nil {
			return nil, err
		}
		if tk != nil {
			continue
		}
		// Forget orphan person.
		if err := tx.Run(`DELETE FROM "p4.things.group-members" WHERE "person" = ?`, pid); err != nil {
			return nil, err
		}
		if err := tx.Run(`DELETE FROM "p4.things.workspace-members" WHERE "partyKey" = ?`, pKey); err != nil {
			return nil, err
		}
		if err := tx.Run(`DELETE FROM "p4.things.ticks" WHERE "partyKey" = ?`, pKey); err != nil {
			return nil, err
		}
		if err := tx.Run(`DELETE FROM "p4.things.switches" WHERE "itemKey" = ?`, pKey); err != nil {
			return nil, err
		}
		if err := tx.Run(`DELETE FROM "p4.things.marks" WHERE "person" = ?`, pid); err != nil {
			return nil, err
		}
		if err := tx.Run(`DELETE FROM "p4.things.invites" WHERE "byKey" = ?`, ownSrc); err != nil {
			return nil, err
		}
		if err := tx.Run(`DELETE FROM "p4.things.persons" WHERE "person" = ?`, pid); err != nil {
			return nil, err
		}
		forgotten = append(forgotten, pid)
	}
	return forgotten, nil
}

// SetFacts updates touchedAt, attention, summary, and summaryVersion on a thing or workspace.
func (w *World) SetFacts(rowID string, touchedAt int64, attention Attention, summary any, summaryVersion int64) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !attention.Valid() {
		return InvalidArgs("things: invalid attention " + string(attention))
	}
	sumJSON, err := json.Marshal(summary)
	if err != nil {
		return InvalidArgs("things: summary must be valid JSON")
	}
	if w.things[rowID] != nil {
		if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
			return tx.Run(
				`UPDATE "p4.things.things" SET "touchedAt" = ?, "attention" = ?, "summary" = ?, "summaryVersion" = ? WHERE "thing" = ?`,
				touchedAt, string(attention), string(sumJSON), summaryVersion, rowID,
			)
		}); err != nil {
			return err
		}
		return w.reloadLiveLocked()
	}
	if w.workspaces[rowID] != nil {
		if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
			return tx.Run(
				`UPDATE "p4.things.workspaces" SET "touchedAt" = ?, "attention" = ?, "summary" = ?, "summaryVersion" = ? WHERE "workspace" = ?`,
				touchedAt, string(attention), string(sumJSON), summaryVersion, rowID,
			)
		}); err != nil {
			return err
		}
		return w.reloadLiveLocked()
	}
	return InvalidArgs("things: no such thing or workspace")
}

func (w *World) setSwitchLocked(workspace string, item Item, shown bool) error {
	itemJSON, _ := json.Marshal(item)
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		return tx.Run(
			`INSERT OR REPLACE INTO "p4.things.switches" ("workspace","itemKey","item","shown","archivedAt") VALUES (?,?,?,?,0)`,
			workspace, ItemKey(item), string(itemJSON), boolToInt(shown),
		)
	}); err != nil {
		return err
	}
	return w.reloadLiveLocked()
}

func (w *World) guestsGroupOfLocked(workspace string) string {
	for gid, g := range w.groups {
		if g.Outside && g.ManagedBy.Kind == "workspace" && g.ManagedBy.Workspace == workspace {
			return gid
		}
	}
	return ""
}

func writeDefaultTicksTx(
	tx sqlite.SqliteExecutor,
	workspace, thing, kind string,
	version int64,
	defaults DefaultTicks,
	without Without,
	source Source,
) error {
	for _, t := range defaults.Everyone {
		if without.omits(EveryoneKey, t) {
			continue
		}
		if err := putTickTx(tx, workspace, thing, kind, EveryoneParty(), t, true, version, source); err != nil {
			return err
		}
	}
	for _, t := range defaults.Agents {
		if without.omits(AgentsKey, t) {
			continue
		}
		if err := putTickTx(tx, workspace, thing, kind, AgentsParty(), t, true, version, source); err != nil {
			return err
		}
	}
	return nil
}

func putTickTx(tx sqlite.SqliteExecutor, workspace, thing, kind string, party Party, tick string, gives bool, version int64, source Source) error {
	pJSON, _ := json.Marshal(party)
	sJSON, _ := json.Marshal(source)
	return tx.Run(
		`INSERT OR REPLACE INTO "p4.things.ticks" ("workspace","thing","kind","partyKey","party","tick","gives","version","source","sourceKey","archivedAt") VALUES (?,?,?,?,?,?,?,?,?,?,0)`,
		workspace, thing, kind, PartyKey(party), string(pJSON), tick, boolToInt(gives), version, string(sJSON), SourceKey(source),
	)
}

func putMemberTx(tx sqlite.SqliteExecutor, workspace string, party Party, source Source) error {
	pJSON, _ := json.Marshal(party)
	sJSON, _ := json.Marshal(source)
	return tx.Run(
		`INSERT OR REPLACE INTO "p4.things.workspace-members" ("workspace","partyKey","party","source","sourceKey","archivedAt") VALUES (?,?,?,?,?,0)`,
		workspace, PartyKey(party), string(pJSON), string(sJSON), SourceKey(source),
	)
}

func callerToSource(c Caller) Source {
	switch c.Kind {
	case "person":
		return PersonSource(c.Person)
	case "agent":
		return AgentSource(c.Session)
	default:
		return ThingsPluginSource()
	}
}

func makerPartyOf(s Source) (Party, bool) {
	switch s.Kind {
	case "person":
		return PersonParty(s.Person), true
	case "agent":
		return AgentParty(s.Session), true
	default:
		return Party{}, false
	}
}

func actsAsSource(by Source) Source {
	if by.Kind == "person" || by.Kind == "agent" {
		return ManualSource()
	}
	return by
}

func toFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case int32:
		return float64(n), true
	default:
		return 0, false
	}
}
