package sessions

import (
	"context"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// Ports upstream apps/p4/plugins/sessions/test/agent-thing.test.ts,
// session.test.ts (defaults inheritance + startLocation + model requirement),
// agent-things.test.ts (farthest-first/nearest-last ordering), and ReadAt mark monotonicity.
func TestAgentThingMethodsDefaultsAndAgentThings(t *testing.T) {
	ctx := context.Background()

	t.Run("AgentKind setModel, moveLocation, and setCompaction via Chord remote", func(t *testing.T) {
		rig := newTestServerRig(t)
		pi := WorkspaceID(rig.world.Pi())

		// Register a MachineV1 interface + test machine kind so CheckMove can validate machine ticks.
		useLbl := Msg("tickUse")
		workLbl := Msg("tickWork")
		machineIface, err := things.DefineInterface(MachineInterfaceName, things.InterfaceDeclaration{
			Version: 1,
			Ticks: map[string]things.TickDeclaration{
				"use":  {Label: &useLbl, For: things.TickForPeople},
				"work": {Label: &workLbl, For: things.TickForAgents},
			},
			DefaultTicks: things.DefaultTicks{
				Everyone: []string{"use"},
				Agents:   []string{"work"},
			},
		})
		if err != nil {
			t.Fatalf("DefineInterface machine: %v", err)
		}
		rig.world.RegisterInterfaceOwner(machineIface)

		testBoxKind, err := things.DefineThing("p4.environments.test-box", things.ThingDeclaration{
			Version:    1,
			Implements: machineIface,
			Makers:     things.MakersPeople,
		})
		if err != nil {
			t.Fatalf("DefineThing test-box: %v", err)
		}
		rig.world.RegisterKind(testBoxKind)

		boxID, err := rig.world.MakeThing(things.ServerCaller(), string(pi), testBoxKind.Name, "Box", nil, things.Without{}, false)
		if err != nil {
			t.Fatalf("MakeThing box: %v", err)
		}

		sessID, agentID, err := CreateSession(ctx, rig.world, rig.agentStore, rig.defStore, nil, pi, "Work", things.ServerCaller(), SessionMakeInput{}, "")
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}

		// Hold AgentKind remote contract as server.
		getCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		ref, err := rig.host.Get(getCtx, AgentKind.Contract, delta.JsonObjectOf(
			"workspace", string(sessID),
			"thing", agentID,
		), host.GetOptions{})
		if err != nil {
			t.Fatalf("Get AgentKind: %v", err)
		}
		defer ref.Release()

		// setModel refused when model not offered.
		if _, err := ref.Call("setModel", delta.JsonObjectOf(
			"model", delta.JsonObjectOf("provider", "p1", "model", "m1", "thinking", "off"),
		), ctx); err == nil {
			t.Fatal("expected unoffered model to be refused")
		}

		// Offer model to session -> setModel succeeds.
		rig.offerModel(WorkspaceID(sessID), "p1", "m1")
		if _, err := ref.Call("setModel", delta.JsonObjectOf(
			"model", delta.JsonObjectOf("provider", "p1", "model", "m1", "thinking", "medium"),
		), ctx); err != nil {
			t.Fatalf("setModel offered: %v", err)
		}
		row := rig.agentRow(agentID)
		gotModel := ParseModelChoice(row.Value("model"))
		if gotModel == nil || gotModel.Model != "m1" || gotModel.Thinking != "medium" {
			t.Fatalf("stored model = %+v, want m1/medium", gotModel)
		}

		// Clearing model to null checks nothing and succeeds.
		if _, err := ref.Call("setModel", delta.JsonObjectOf("model", nil), ctx); err != nil {
			t.Fatalf("setModel null: %v", err)
		}

		// moveLocation to non-machine thing refused.
		if _, err := ref.Call("moveLocation", delta.JsonObjectOf(
			"location", delta.JsonObjectOf("machine", "not-a-machine", "folder", "/tmp"),
		), ctx); err == nil {
			t.Fatal("expected moveLocation to non-machine refused")
		}

		// moveLocation to Box (which gives Agents work tick) succeeds.
		if _, err := ref.Call("moveLocation", delta.JsonObjectOf(
			"location", delta.JsonObjectOf("machine", boxID, "folder", "/work/repo"),
		), ctx); err != nil {
			t.Fatalf("moveLocation Box: %v", err)
		}
		row = rig.agentRow(agentID)
		gotLoc := ParseLocation(row.Value("location"))
		if gotLoc == nil || string(gotLoc.Machine) != boxID || gotLoc.Folder != "/work/repo" {
			t.Fatalf("stored location = %+v, want %s:/work/repo", gotLoc, boxID)
		}

		// setCompaction on MainConversation succeeds and stores policy + modelOverrides.
		if _, err := ref.Call("setCompaction", delta.JsonObjectOf(
			"conversation", string(MainConversation),
			"compaction", delta.JsonObjectOf(
				"enabled", true,
				"reserveTokens", int64(4096),
				"modelOverrides", delta.JsonObjectOf(
					"p1/m1", delta.JsonObjectOf("keepRecentTokens", int64(2048)),
				),
			),
		), ctx); err != nil {
			t.Fatalf("setCompaction: %v", err)
		}
		sq, _ := refQuery(rig.agentStore, "settings", "ofAgentThing")
		sp, err := sq.Page(delta.JsonObjectOf("agentThing", agentID), 10, ctx, contracts.QueryPageOptions{})
		if err != nil || len(sp.Items) != 1 {
			t.Fatalf("settings after setCompaction = (%d, %v), want 1", len(sp.Items), err)
		}

		// setCompaction on unknown conversation refused with noConversation.
		if _, err := ref.Call("setCompaction", delta.JsonObjectOf(
			"conversation", "99",
			"compaction", nil,
		), ctx); err == nil {
			t.Fatal("expected setCompaction on unknown conversation refused")
		}
	})

	t.Run("SessionDefaultsKind set, NearestDefaults inheritance, and explicit null override", func(t *testing.T) {
		rig := newTestServerRig(t)
		pi := WorkspaceID(rig.world.Pi())

		// Make defaults in Pi.
		piDefID, err := rig.world.MakeThing(things.ServerCaller(), string(pi), SessionDefaultsKind.Name, "Defaults", delta.JsonObjectOf(
			"defaults", delta.JsonObjectOf(
				"model", delta.JsonObjectOf("provider", "p1", "model", "far-model", "thinking", "low"),
				"location", nil,
				"shared", true,
				"opensWith", nil,
			),
		), things.Without{}, false)
		if err != nil {
			t.Fatalf("MakeThing Pi defaults: %v", err)
		}

		// Update Pi defaults through SessionDefaultsKind.set remote method.
		defRef, err := rig.host.Get(ctx, SessionDefaultsKind.Contract, delta.JsonObjectOf(
			"workspace", string(pi),
			"thing", piDefID,
		), host.GetOptions{})
		if err != nil {
			t.Fatalf("Get SessionDefaultsKind: %v", err)
		}
		defer defRef.Release()
		const folder = `C:\work dir\project`
		if _, err := defRef.Call("set", delta.JsonObjectOf(
			"defaults", delta.JsonObjectOf(
				"model", delta.JsonObjectOf("provider", "p1", "model", "far-model", "thinking", "medium"),
				"location", delta.JsonObjectOf("machine", "m1", "folder", folder),
				"shared", true,
				"opensWith", nil,
			),
		), ctx); err != nil {
			t.Fatalf("SessionDefaultsKind.set: %v", err)
		}
		saved, err := NearestDefaults(ctx, rig.world, rig.defStore, pi)
		if err != nil || saved.Location == nil || saved.Location.Machine != "m1" || saved.Location.Folder != folder {
			t.Fatalf("saved defaults location = (%+v, %v), want m1 at %q", saved.Location, err, folder)
		}

		// Create child workspace with nearer defaults.
		projID, err := rig.world.MakeWorkspace(things.ServerCaller(), string(pi), things.WorkspaceKindPlain, "Project", nil, things.Without{})
		if err != nil {
			t.Fatalf("MakeWorkspace Project: %v", err)
		}
		if _, err := rig.world.MakeThing(things.ServerCaller(), projID, SessionDefaultsKind.Name, "Project Defaults", delta.JsonObjectOf(
			"defaults", delta.JsonObjectOf(
				"model", delta.JsonObjectOf("provider", "p1", "model", "near-model", "thinking", "high"),
				"location", nil,
				"shared", false,
				"opensWith", nil,
			),
		), things.Without{}, false); err != nil {
			t.Fatalf("MakeThing Project defaults: %v", err)
		}

		near, err := NearestDefaults(ctx, rig.world, rig.defStore, WorkspaceID(projID))
		if err != nil {
			t.Fatalf("NearestDefaults: %v", err)
		}
		if near.Model == nil || near.Model.Model != "near-model" || near.Shared != false {
			t.Fatalf("NearestDefaults(Project) = %+v, want near-model / shared=false", near)
		}

		// Create session in Project omitting model -> inherits near-model (after offering it).
		rig.offerModel(WorkspaceID(projID), "p1", "near-model")
		_, a1, err := CreateSession(ctx, rig.world, rig.agentStore, rig.defStore, func(_ context.Context, _ WorkspaceID, m ModelChoice) (bool, error) {
			return m.Model == "near-model", nil
		}, WorkspaceID(projID), "Inherited", things.ServerCaller(), SessionMakeInput{}, "")
		if err != nil {
			t.Fatalf("CreateSession inherited: %v", err)
		}
		if got := ParseModelChoice(rig.agentRow(a1).Value("model")); got == nil || got.Model != "near-model" {
			t.Fatalf("inherited model = %+v, want near-model", got)
		}

		// Create session with explicit null model -> stays null despite defaults.
		_, a2, err := CreateSession(ctx, rig.world, rig.agentStore, rig.defStore, nil, WorkspaceID(projID), "Explicit Null", things.ServerCaller(), SessionMakeInput{
			HasModel: true,
			Model:    nil,
		}, "")
		if err != nil {
			t.Fatalf("CreateSession explicit null: %v", err)
		}
		if got := ParseModelChoice(rig.agentRow(a2).Value("model")); got != nil {
			t.Fatalf("explicit null model = %+v, want nil", got)
		}
	})

	t.Run("GivenThingsOf sorts farthest-first nearest-last by depth then ID", func(t *testing.T) {
		rig := newTestServerRig(t)
		pi := WorkspaceID(rig.world.Pi())

		projID, err := rig.world.MakeWorkspace(things.ServerCaller(), string(pi), things.WorkspaceKindPlain, "Proj", nil, things.Without{})
		if err != nil {
			t.Fatalf("MakeWorkspace Proj: %v", err)
		}
		if _, err := rig.world.MakeThing(things.ServerCaller(), string(pi), SessionDefaultsKind.Name, "PiDef", delta.JsonObjectOf("defaults", FirstDefaults.toJSON()), things.Without{}, false); err != nil {
			t.Fatalf("MakeThing PiDef: %v", err)
		}
		if _, err := rig.world.MakeThing(things.ServerCaller(), projID, SessionDefaultsKind.Name, "ProjDef", delta.JsonObjectOf("defaults", FirstDefaults.toJSON()), things.Without{}, false); err != nil {
			t.Fatalf("MakeThing ProjDef: %v", err)
		}
		sessID, _, err := CreateSession(ctx, rig.world, rig.agentStore, rig.defStore, nil, WorkspaceID(projID), "Chat", things.ServerCaller(), SessionMakeInput{}, "")
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}

		given := GivenThingsOf(rig.world, sessID)
		if len(given) < 2 {
			t.Fatalf("expected at least 2 given things, got %+v", given)
		}
		for i := 1; i < len(given); i++ {
			prev, cur := given[i-1], given[i]
			if prev.Depth < cur.Depth || (prev.Depth == cur.Depth && prev.Thing > cur.Thing) {
				t.Fatalf("GivenThingsOf not sorted farthest-first/nearest-last: %+v", given)
			}
		}
	})

	t.Run("ReadAt mark rises monotonically on World", func(t *testing.T) {
		rig := newTestServerRig(t)
		pi := WorkspaceID(rig.world.Pi())
		annID, err := rig.world.CreatePerson("Ann", things.ManualSource(), true)
		if err != nil {
			t.Fatalf("CreatePerson Ann: %v", err)
		}
		sessID, _, err := CreateSession(ctx, rig.world, rig.agentStore, rig.defStore, nil, pi, "Chat", things.ServerCaller(), SessionMakeInput{}, "")
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}

		if err := rig.world.SetMark(things.PersonCaller(annID), string(sessID), string(sessID), ReadAtMarkName, int64(500)); err != nil {
			t.Fatalf("SetMark 500: %v", err)
		}
		// Lower value is refused because ReadAt has rises=true.
		if err := rig.world.SetMark(things.PersonCaller(annID), string(sessID), string(sessID), ReadAtMarkName, int64(200)); err == nil {
			t.Fatal("expected lowering ReadAt mark to be refused")
		}
		// Higher value succeeds.
		if err := rig.world.SetMark(things.PersonCaller(annID), string(sessID), string(sessID), ReadAtMarkName, int64(750)); err != nil {
			t.Fatalf("SetMark 750: %v", err)
		}
	})
}
