package prompt

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

type testPromptServerEnv struct {
	stores  ServiceStores
	world   *things.World
	svc     *Service
	cleanup func()
}

func openTestPromptServer(t *testing.T, dbDir string) *testPromptServerEnv {
	t.Helper()
	ctx := context.Background()

	db, err := chordsqlitenode.OpenNodeSqliteDatabase(filepath.Join(dbDir, "prompt.sqlite"), chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
	cs, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	srvAddr := contracts.Address{Kind: "server"}
	h, err := host.CreateHost(host.HostOptions{
		Address:   &srvAddr,
		Principal: data.Principal(delta.JsonObjectOf("kind", "server")),
		Store:     cs,
		OnError:   func(e host.HostError) { t.Errorf("host error: %s %v", e.Kind, e.Failure) },
	})
	if err != nil {
		_ = cs.Close(ctx)
		t.Fatalf("CreateHost: %v", err)
	}
	report, err := h.Load([]host.HostFacet{{Name: PluginName, Facet: ServerFacet()}}, ctx)
	if err != nil || len(report.Failed) > 0 {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Load: err=%v failed=%v", err, report.Failed)
	}

	instRef, err := h.Get(ctx, PromptStore, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get PromptStore: %v", err)
	}
	afRef, err := h.Get(ctx, AgentsFilesStore, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get AgentsFilesStore: %v", err)
	}
	skRef, err := h.Get(ctx, SkillsStore, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get SkillsStore: %v", err)
	}
	tpRef, err := h.Get(ctx, TemplatesStore, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get TemplatesStore: %v", err)
	}

	stores := ServiceStores{
		Instructions: NewPromptStoreClient(instRef),
		AgentsFiles:  NewAgentsFilesStoreClient(afRef),
		Skills:       NewSwitchesStoreClient(skRef),
		Templates:    NewSwitchesStoreClient(tpRef),
	}

	world, err := things.OpenWorld(filepath.Join(dbDir, "things.sqlite"))
	if err != nil {
		t.Fatalf("OpenWorld: %v", err)
	}
	svc := NewService(stores, world)
	svc.RegisterWithWorld(world)

	return &testPromptServerEnv{
		stores: stores,
		world:  world,
		svc:    svc,
		cleanup: func() {
			_ = world.Close()
			stores.Instructions.Release()
			stores.AgentsFiles.Release()
			stores.Skills.Release()
			stores.Templates.Release()
			_ = h.Close(ctx)
			_ = cs.Close(ctx)
		},
	}
}

// Mirrors apps/p4/plugins/prompt/test/{server,agents-files-server,skills-server,templates-server}.test.ts.
func TestPromptServerStoresPersistenceAndLifecycle(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	env1 := openTestPromptServer(t, dir)
	owner := things.PersonCaller(env1.world.MachineOwner())
	pi := env1.world.Pi()
	outsider := things.PersonCaller("outsider")
	agent := things.AgentCaller("sess-1")

	// 1. Instructions: initial text, empty default, invalid non-string rejected, 100k chars, delete & repeat clear.
	instA, err := env1.world.MakeThing(owner, pi, InstructionsKindName, "Rules", map[string]any{"text": "Be concise."}, things.Without{}, false)
	if err != nil {
		t.Fatalf("MakeThing instructions A: %v", err)
	}
	gotText, err := env1.svc.InstructionsText(ctx, owner, pi, InstructionsID(instA))
	if err != nil || gotText != "Be concise." {
		t.Fatalf("gotText=%q err=%v", gotText, err)
	}

	// Non-string input.text refused.
	if _, err := env1.world.MakeThing(owner, pi, InstructionsKindName, "Bad", map[string]any{"text": 42}, things.Without{}, false); err == nil {
		t.Fatal("expected non-string input.text to be rejected")
	}

	// Empty default when text omitted.
	instB, err := env1.world.MakeThing(owner, pi, InstructionsKindName, "Empty", map[string]any{}, things.Without{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if txt, err := env1.svc.InstructionsText(ctx, owner, pi, InstructionsID(instB)); err != nil || txt != "" {
		t.Fatalf("expected empty text, got %q err=%v", txt, err)
	}

	// No length limit: 100,000 characters persists cleanly.
	longText := strings.Repeat("a", 100_000)
	if err := env1.svc.SetInstructionsText(ctx, owner, pi, InstructionsID(instA), longText); err != nil {
		t.Fatalf("set 100k text: %v", err)
	}

	// Outsider cannot read or edit; agent cannot edit without edit tick.
	if _, err := env1.svc.InstructionsText(ctx, outsider, pi, InstructionsID(instA)); err == nil {
		t.Fatal("expected outsider read forbidden")
	}
	if err := env1.svc.SetInstructionsText(ctx, agent, pi, InstructionsID(instA), "hijack"); err == nil {
		t.Fatal("expected agent edit forbidden")
	}

	// Delete instB via JobRetire clears its store entry; repeat clear is safe.
	if err := env1.stores.Instructions.Set(ctx, InstructionsID(instB), "temp"); err != nil {
		t.Fatal(err)
	}
	if err := things.NewJobRunner(env1.world, nil).RunOne(ctx, things.JobRecord{
		Kind:    things.JobRetire,
		Payload: map[string]any{"thing": instB, "kind": InstructionsKindName},
	}); err != nil {
		t.Fatalf("JobRetire instB: %v", err)
	}
	if _, found, err := env1.stores.Instructions.Get(ctx, InstructionsID(instB)); err != nil || found {
		t.Fatalf("expected instB cleared after delete, found=%v err=%v", found, err)
	}
	if err := env1.stores.Instructions.Clear(ctx, InstructionsID(instB)); err != nil {
		t.Fatalf("repeat clear failed: %v", err)
	}

	// 2. AgentsFiles: defaults all-on, partial make input, partial set preserves other switches.
	afID, err := env1.world.MakeThing(owner, pi, AgentsFilesKindName, "Local AGENTS", map[string]any{"machineGlobal": false}, things.Without{}, false)
	if err != nil {
		t.Fatalf("MakeThing agents-files: %v", err)
	}
	afSw, err := env1.svc.AgentsFilesSwitches(ctx, owner, pi, AgentsFilesID(afID))
	if err != nil || !afSw.ServerGlobal || afSw.MachineGlobal || !afSw.WorkingFolder {
		t.Fatalf("afSw = %+v err=%v", afSw, err)
	}
	fBool := false
	if err := env1.svc.SetAgentsFilesSwitches(ctx, owner, pi, AgentsFilesID(afID), SomeAgentsFilesSwitches{WorkingFolder: &fBool}); err != nil {
		t.Fatal(err)
	}

	// 3. Skills & Templates switches: defaults all-on, partial make & set.
	skID, err := env1.world.MakeThing(owner, pi, SkillsKindName, "Local Skills", map[string]any{"user": false}, things.Without{}, false)
	if err != nil {
		t.Fatal(err)
	}
	tpID, err := env1.world.MakeThing(owner, pi, TemplatesKindName, "Local Templates", map[string]any{"project": false}, things.Without{}, false)
	if err != nil {
		t.Fatal(err)
	}

	// Close and reopen the SQLite-backed Chord host to verify persistence across server restart!
	env1.cleanup()
	env2 := openTestPromptServer(t, dir)
	defer env2.cleanup()

	persistedText, err := env2.svc.InstructionsText(ctx, owner, pi, InstructionsID(instA))
	if err != nil || len(persistedText) != 100_000 {
		t.Fatalf("after restart text len=%d err=%v", len(persistedText), err)
	}
	persistedAF, err := env2.svc.AgentsFilesSwitches(ctx, owner, pi, AgentsFilesID(afID))
	if err != nil || !persistedAF.ServerGlobal || persistedAF.MachineGlobal || persistedAF.WorkingFolder {
		t.Fatalf("after restart afSw=%+v err=%v", persistedAF, err)
	}
	persistedSK, err := env2.svc.SkillsSwitches(ctx, owner, pi, SkillsID(skID))
	if err != nil || persistedSK.User || !persistedSK.Project {
		t.Fatalf("after restart skSw=%+v err=%v", persistedSK, err)
	}
	persistedTP, err := env2.svc.TemplatesSwitches(ctx, owner, pi, TemplatesID(tpID))
	if err != nil || !persistedTP.User || persistedTP.Project {
		t.Fatalf("after restart tpSw=%+v err=%v", persistedTP, err)
	}
}
