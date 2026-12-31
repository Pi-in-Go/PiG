package things

import "testing"

// TestThingsCapabilityGraphBinding verifies live World behavior against the
// four safety invariants of proof/tla/ThingsCapabilityGraph.tla:
//   - NoStaleAccessMemo
//   - RootPiAcyclic
//   - OnPathInertAncestors
//   - GroupAccessHierarchy
func TestThingsCapabilityGraphBinding(t *testing.T) {
	w, _, _, _ := openTestWorld(t)
	pi := w.Pi()
	ownerID := w.MachineOwner()
	owner := PersonCaller(ownerID)

	adaID, err := w.CreatePerson("Ada", ThingsPluginSource(), false)
	if err != nil {
		t.Fatalf("CreatePerson Ada: %v", err)
	}
	ada := PersonCaller(adaID)

	// RootPiAcyclic: root Pi has no parent and every child workspace reaches Pi.
	team, err := w.MakeWorkspace(owner, pi, WorkspaceKindPlain, "Team", nil, Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace Team: %v", err)
	}
	sub, err := w.MakeWorkspace(owner, team, WorkspaceKindPlain, "Sub", nil, Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace Sub: %v", err)
	}
	piInfo, err := w.WorkspaceInfo(ServerCaller(), pi)
	if err != nil || piInfo == nil || piInfo.Parent != "" {
		t.Fatalf("RootPiAcyclic violated: piInfo=%+v err=%v", piInfo, err)
	}

	// OnPathInertAncestors: granting presence on Sub puts Team and Pi OnPath,
	// but does NOT grant presence or mutation on those inert ancestors.
	if err := w.PutIn(owner, sub, PersonParty(adaID), ManualSource()); err != nil {
		t.Fatalf("PutIn sub: %v", err)
	}
	if !w.OnPath(sub, ada) || !w.OnPath(team, ada) || !w.OnPath(pi, ada) {
		t.Fatalf("expected Ada OnPath for sub, team, and pi")
	}
	teamInfo, err := w.WorkspaceInfo(ada, team)
	if err != nil || teamInfo == nil || teamInfo.Present {
		t.Fatalf("OnPathInertAncestors violated: Ada should be inert on Team, got %+v err=%v", teamInfo, err)
	}
	piAdaInfo, err := w.WorkspaceInfo(ada, pi)
	if err != nil || piAdaInfo == nil || piAdaInfo.Present {
		t.Fatalf("OnPathInertAncestors violated: Ada should be inert on Pi, got %+v err=%v", piAdaInfo, err)
	}

	// NoStaleAccessMemo: prime accessMemo for sub, then revoke access; subsequent
	// query must observe the revocation immediately (no stale memo).
	subInfo, err := w.WorkspaceInfo(ada, sub)
	if err != nil || subInfo == nil || !subInfo.Present {
		t.Fatalf("expected Ada present in sub: %+v err=%v", subInfo, err)
	}
	if err := w.TakeOut(owner, sub, PersonParty(adaID)); err != nil {
		t.Fatalf("TakeOut sub: %v", err)
	}
	if w.OnPath(sub, ada) || w.OnPath(team, ada) {
		t.Fatalf("NoStaleAccessMemo violated: Ada still OnPath after TakeOut")
	}

	// GroupAccessHierarchy: group membership grants "see", never "change", unless
	// caller manages the group.
	grp, err := w.MakeGroup(owner, team, "Readers")
	if err != nil {
		t.Fatalf("MakeGroup: %v", err)
	}
	if err := w.AddGroupMember(owner, grp, adaID, ManualSource()); err != nil {
		t.Fatalf("AddGroupMember: %v", err)
	}
	if got := w.GroupAccess(grp, ada); got != "see" {
		t.Fatalf("GroupAccessHierarchy violated: member Ada got %q, want \"see\"", got)
	}
	if got := w.GroupAccess(grp, owner); got != "change" {
		t.Fatalf("GroupAccessHierarchy: manager Owner got %q, want \"change\"", got)
	}
}
