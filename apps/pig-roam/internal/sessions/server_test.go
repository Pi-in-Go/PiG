package sessions

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

type fakeRunner struct {
	mu         sync.Mutex
	storedList []base.SessionId
	removed    []base.SessionId
	removeErr  map[base.SessionId]error
	storedErr  error
}

func (r *fakeRunner) Start(_ contracts.Address, _ context.Context) (base.StartedWorker, error) {
	return base.StartedWorker{}, nil
}
func (r *fakeRunner) Stop(_ base.SessionId) error { return nil }
func (r *fakeRunner) Retry(_ base.SessionId)      {}
func (r *fakeRunner) Remove(session base.SessionId, _ context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.removeErr != nil {
		if err, ok := r.removeErr[session]; ok {
			return err
		}
	}
	r.removed = append(r.removed, session)
	return nil
}
func (r *fakeRunner) Stored(_ context.Context) ([]base.SessionId, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.storedErr != nil {
		return nil, r.storedErr
	}
	return append([]base.SessionId(nil), r.storedList...), nil
}
func (r *fakeRunner) State() map[base.SessionId]base.WorkerState { return nil }
func (r *fakeRunner) PIDs() []int                                { return nil }
func (r *fakeRunner) Reload(_ context.Context) (base.WorkerReloadResult, error) {
	return base.WorkerReloadResult{}, nil
}

type testServerRig struct {
	t           *testing.T
	dir         string
	workRoot    string
	world       *things.World
	chordStore  store.Store
	host        host.Host
	agentStore  *host.Reference
	defStore    *host.Reference
	factsPub    *host.Reference
	runner      *fakeRunner
	curWorkers  map[SessionID]string
	mu          sync.Mutex
	modelOffers map[string]bool // "workspace:provider:model" -> true
}

func newTestServerRig(t *testing.T) *testServerRig {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	workRoot := filepath.Join(dir, "work")

	w, err := things.OpenWorld(filepath.Join(dir, "things.db"))
	if err != nil {
		t.Fatalf("OpenWorld: %v", err)
	}
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(filepath.Join(dir, "chord.db"), chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		_ = w.Close()
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
	cs, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		_ = w.Close()
		t.Fatalf("OpenStore: %v", err)
	}

	rig := &testServerRig{
		t:           t,
		dir:         dir,
		workRoot:    workRoot,
		world:       w,
		chordStore:  cs,
		runner:      &fakeRunner{},
		curWorkers:  make(map[SessionID]string),
		modelOffers: make(map[string]bool),
	}

	srvAddr := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:      &srvAddr,
		Principal:    base.ServerPrincipalValue,
		PrincipalKey: base.PrincipalKeyFunc,
		Store:        cs,
		OnError:      func(e host.HostError) { t.Errorf("host error: %s %v", e.Kind, e.Failure) },
	})
	if err != nil {
		_ = cs.Close(ctx)
		_ = w.Close()
		t.Fatalf("CreateHost: %v", err)
	}
	rig.host = h

	facets, _ := ServerSetup(ServerOptions{
		World:    w,
		WorkRoot: func() string { return workRoot },
		CurrentWorker: func(session SessionID) (string, bool) {
			rig.mu.Lock()
			defer rig.mu.Unlock()
			inc, ok := rig.curWorkers[session]
			return inc, ok
		},
		Runner: func(_ context.Context) (base.WorkerRunner, error) {
			return rig.runner, nil
		},
		ModelChecker: func(_ context.Context, ws WorkspaceID, m ModelChoice) (bool, error) {
			rig.mu.Lock()
			defer rig.mu.Unlock()
			return rig.modelOffers[string(ws)+":"+string(m.Provider)+":"+string(m.Model)] ||
				rig.modelOffers["*:"+string(m.Provider)+":"+string(m.Model)], nil
		},
	})
	report, err := h.Load(facets, ctx)
	if err != nil || len(report.Failed) > 0 {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		_ = w.Close()
		t.Fatalf("Load: err=%v failed=%v", err, report.Failed)
	}
	BindWorldHooks(w, h)

	rig.agentStore, err = h.Get(ctx, AgentStore, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get AgentStore: %v", err)
	}
	rig.defStore, err = h.Get(ctx, DefaultsStore, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get DefaultsStore: %v", err)
	}
	rig.factsPub, err = h.Get(ctx, FactsPublisher, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get FactsPublisher: %v", err)
	}

	t.Cleanup(func() {
		rig.factsPub.Release()
		rig.defStore.Release()
		rig.agentStore.Release()
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		_ = w.Close()
	})
	return rig
}

func (r *testServerRig) setCurrentWorker(session SessionID, inc string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if inc == "" {
		delete(r.curWorkers, session)
	} else {
		r.curWorkers[session] = inc
	}
}

func (r *testServerRig) offerModel(ws WorkspaceID, provider ProviderID, model ModelID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.modelOffers[string(ws)+":"+string(provider)+":"+string(model)] = true
}

func (r *testServerRig) agentRow(at AgentThingID) *delta.JsonObject {
	r.t.Helper()
	q, err := refQuery(r.agentStore, "agents", "one")
	if err != nil {
		r.t.Fatalf("query agents.one: %v", err)
	}
	p, err := q.Page(delta.JsonObjectOf("agentThing", at), 1, context.Background(), contracts.QueryPageOptions{})
	if err != nil {
		r.t.Fatalf("page agents.one: %v", err)
	}
	if len(p.Items) == 0 {
		return nil
	}
	return p.Items[0].(*delta.JsonObject)
}

// Ports apps/p4/plugins/sessions/test/store.test.ts.
func TestAgentStoreAndFence(t *testing.T) {
	ctx := context.Background()

	t.Run("Fence matrix", func(t *testing.T) {
		if got := Fence("", 0, "inc1", "whole", 1, false); got != FenceStale {
			t.Fatalf("non-current = %s, want stale", got)
		}
		if got := Fence("", 0, "inc1", "changes", 1, true); got != FenceSendWhole {
			t.Fatalf("new incarnation changes = %s, want sendWhole", got)
		}
		if got := Fence("", 0, "inc1", "whole", 1, true); got != FenceApply {
			t.Fatalf("new incarnation whole = %s, want apply", got)
		}
		if got := Fence("inc1", 3, "inc1", "changes", 3, true); got != FenceBehind {
			t.Fatalf("same inc seq<=row.seq = %s, want behind", got)
		}
		if got := Fence("inc1", 3, "inc1", "changes", 4, true); got != FenceApply {
			t.Fatalf("same inc seq==row.seq+1 = %s, want apply", got)
		}
		if got := Fence("inc1", 3, "inc1", "changes", 5, true); got != FenceSendWhole {
			t.Fatalf("same inc gap changes = %s, want sendWhole", got)
		}
		if got := Fence("inc1", 3, "inc1", "whole", 5, true); got != FenceApply {
			t.Fatalf("same inc gap whole = %s, want apply", got)
		}
	})

	t.Run("insert ownFolder creates 0700 folder before row; remove deletes runner data then rows", func(t *testing.T) {
		rig := newTestServerRig(t)
		_, err := rig.agentStore.Call("insert", delta.JsonObjectOf(
			"agentThing", "a1",
			"session", "s1",
			"model", nil,
			"location", delta.JsonObjectOf("kind", "ownFolder", "machine", "m1"),
		), ctx)
		if err != nil {
			t.Fatalf("insert: %v", err)
		}
		row := rig.agentRow("a1")
		if row == nil {
			t.Fatal("expected row a1")
		}
		loc := ParseLocation(row.Value("location"))
		wantFolder := filepath.Join(rig.workRoot, rig.world.Pi(), "s1")
		if loc == nil || loc.Machine != "m1" || string(loc.Folder) != wantFolder {
			t.Fatalf("location = %+v, want machine=m1 folder=%s", loc, wantFolder)
		}
		st, err := os.Stat(wantFolder)
		if err != nil {
			t.Fatalf("stat ownFolder: %v", err)
		}
		if runtime.GOOS != "windows" && st.Mode().Perm() != 0o700 {
			t.Fatalf("ownFolder mode = %o, want 0700", st.Mode().Perm())
		}

		// Failing runner.Remove keeps rows intact for retry.
		rig.runner.removeErr = map[base.SessionId]error{"s1": errors.New("disk busy")}
		if _, err := rig.agentStore.Call("remove", delta.JsonObjectOf("agentThing", "a1"), ctx); err == nil {
			t.Fatal("expected remove to fail when runner.Remove fails")
		}
		if rig.agentRow("a1") == nil {
			t.Fatal("expected row a1 to remain after failed runner.Remove")
		}

		// Succeeding runner.Remove deletes rows.
		rig.runner.removeErr = nil
		if _, err := rig.agentStore.Call("remove", delta.JsonObjectOf("agentThing", "a1"), ctx); err != nil {
			t.Fatalf("remove retry: %v", err)
		}
		if rig.agentRow("a1") != nil {
			t.Fatal("expected row a1 to be deleted")
		}
	})

	t.Run("report fencing, monotonic timestamps, pending index, and ended conversation pruning", func(t *testing.T) {
		rig := newTestServerRig(t)
		_, err := rig.agentStore.Call("insert", delta.JsonObjectOf(
			"agentThing", "a1",
			"session", "s1",
			"model", nil,
			"location", delta.JsonObjectOf("kind", "nowhere"),
		), ctx)
		if err != nil {
			t.Fatalf("insert: %v", err)
		}
		rig.setCurrentWorker("s1", "w1")

		// Changes first on new incarnation -> sendWhole.
		ans, err := rig.agentStore.Call("report", delta.JsonObjectOf(
			"session", "s1",
			"incarnation", "w1",
			"report", delta.JsonObjectOf("kind", "changes", "seq", int64(1), "busy", int64(1)),
		), ctx)
		if err != nil || jsonStr(ans.(*delta.JsonObject), "kind") != "sendWhole" {
			t.Fatalf("first changes = %v, %v; want sendWhole", ans, err)
		}

		// Whole report applies and sets pending=1 (busy=1).
		ans, err = rig.agentStore.Call("report", delta.JsonObjectOf(
			"session", "s1",
			"incarnation", "w1",
			"report", delta.JsonObjectOf(
				"kind", "whole",
				"seq", int64(1),
				"run", RunState{Kind: "busy"}.toJSON(),
				"busy", int64(1),
				"conversations", []any{
					ConversationInfo{Conversation: MainConversation, Name: "main", Run: RunState{Kind: "busy"}, LastActivityAt: 100}.toJSON(),
					ConversationInfo{Conversation: "2", Name: "sub", Run: RunState{Kind: "idle"}, LastActivityAt: 200}.toJSON(),
				},
				"lastMessageAt", int64(200),
				"answeredAt", int64(150),
				"wakeAt", nil,
				"active", false,
			),
		), ctx)
		if err != nil || jsonStr(ans.(*delta.JsonObject), "kind") != "applied" {
			t.Fatalf("whole report = %v, %v; want applied", ans, err)
		}

		// Set per-conversation setting on subagent "2".
		if _, err := rig.agentStore.Call("setCompaction", delta.JsonObjectOf(
			"agentThing", "a1",
			"conversation", "2",
			"compaction", delta.JsonObjectOf("enabled", true),
		), ctx); err != nil {
			t.Fatalf("setCompaction on subagent 2: %v", err)
		}

		// Changes report seq=2 ends subagent "2" and tries to move timestamps backwards (ignored).
		ans, err = rig.agentStore.Call("report", delta.JsonObjectOf(
			"session", "s1",
			"incarnation", "w1",
			"report", delta.JsonObjectOf(
				"kind", "changes",
				"seq", int64(2),
				"run", RunState{Kind: "idle"}.toJSON(),
				"busy", int64(0),
				"ended", []any{"2"},
				"lastMessageAt", int64(50),
				"answeredAt", int64(50),
			),
		), ctx)
		if err != nil || jsonStr(ans.(*delta.JsonObject), "kind") != "applied" {
			t.Fatalf("changes report = %v, %v; want applied", ans, err)
		}
		row := rig.agentRow("a1")
		if jsonInt64(row, "lastMessageAt") != 200 || jsonInt64(row, "answeredAt") != 150 {
			t.Fatalf("timestamps regressed: lastMsg=%d answered=%d", jsonInt64(row, "lastMessageAt"), jsonInt64(row, "answeredAt"))
		}
		// Settings for ended conversation "2" must be pruned.
		sq, _ := refQuery(rig.agentStore, "settings", "ofAgentThing")
		sp, _ := sq.Page(delta.JsonObjectOf("agentThing", "a1"), 10, ctx, contracts.QueryPageOptions{})
		if len(sp.Items) != 0 {
			t.Fatalf("expected ended conversation settings pruned, got %d", len(sp.Items))
		}

		// Behind report returns server seq.
		ans, err = rig.agentStore.Call("report", delta.JsonObjectOf(
			"session", "s1",
			"incarnation", "w1",
			"report", delta.JsonObjectOf("kind", "changes", "seq", int64(2)),
		), ctx)
		if err != nil || jsonStr(ans.(*delta.JsonObject), "kind") != "behind" || jsonInt64(ans.(*delta.JsonObject), "seq") != 2 {
			t.Fatalf("behind report = %v, %v; want behind seq=2", ans, err)
		}

		// Older incarnation is stale.
		rig.setCurrentWorker("s1", "w2")
		ans, err = rig.agentStore.Call("report", delta.JsonObjectOf(
			"session", "s1",
			"incarnation", "w1",
			"report", delta.JsonObjectOf("kind", "changes", "seq", int64(3)),
		), ctx)
		if err != nil || jsonStr(ans.(*delta.JsonObject), "kind") != "stale" {
			t.Fatalf("stale report = %v, %v; want stale", ans, err)
		}

		// Unknown session returns gone.
		ans, err = rig.agentStore.Call("report", delta.JsonObjectOf(
			"session", "missing",
			"incarnation", "w1",
			"report", delta.JsonObjectOf("kind", "changes", "seq", int64(1)),
		), ctx)
		if err != nil || jsonStr(ans.(*delta.JsonObject), "kind") != "gone" {
			t.Fatalf("gone report = %v, %v; want gone", ans, err)
		}
	})
}

// Ports apps/p4/plugins/sessions/test/facts.test.ts, status.test.ts, and session-access.test.ts.
func TestFactsStatusAndSessionAccess(t *testing.T) {
	ctx := context.Background()

	t.Run("FactsOf and MarkOf priority", func(t *testing.T) {
		f := FactsOf(FactsSource{
			CreatedAt:     10,
			LastMessageAt: 0,
			Run:           RunState{Kind: "failed", Reason: "rate_limit", Detail: "secret transcript quote"},
			Busy:          1,
			AnsweredAt:    50,
		})
		if f.TouchedAt != 10 || f.Attention != things.AttentionFailed || f.Summary.Run != "failed" || f.Summary.Reason != "rate_limit" {
			t.Fatalf("unexpected FactsOf: %+v", f)
		}
		readBefore := EpochMs(40)
		readAfter := EpochMs(50)
		if got := MarkOf(things.AttentionFailed, &f.Summary, &readBefore); got != "failed" {
			t.Fatalf("MarkOf failed = %s, want failed", got)
		}
		if got := MarkOf(things.AttentionWorking, &f.Summary, &readBefore); got != "unread" {
			t.Fatalf("MarkOf unread > working = %s, want unread", got)
		}
		if got := MarkOf(things.AttentionWorking, &f.Summary, &readAfter); got != "working" {
			t.Fatalf("MarkOf working = %s, want working", got)
		}
		if got := MarkOf(things.AttentionNone, &f.Summary, nil); got != "idle" {
			t.Fatalf("MarkOf nil readAt = %s, want idle", got)
		}
	})

	t.Run("CreateSession, private sharing, SessionAccess, OwnAgent admission, and Facts healing", func(t *testing.T) {
		rig := newTestServerRig(t)
		pi := WorkspaceID(rig.world.Pi())

		annID, err := rig.world.CreatePerson("Ann", things.ManualSource(), false)
		if err != nil {
			t.Fatalf("CreatePerson Ann: %v", err)
		}
		bobID, err := rig.world.CreatePerson("Bob", things.ManualSource(), false)
		if err != nil {
			t.Fatalf("CreatePerson Bob: %v", err)
		}
		if err := rig.world.PutIn(things.ServerCaller(), string(pi), things.PersonParty(annID), things.ManualSource()); err != nil {
			t.Fatalf("PutIn Ann: %v", err)
		}
		if err := rig.world.PutIn(things.ServerCaller(), string(pi), things.PersonParty(bobID), things.ManualSource()); err != nil {
			t.Fatalf("PutIn Bob: %v", err)
		}
		giveTrue := true
		if err := rig.world.SetTick(things.ServerCaller(), things.TickInput{
			Workspace: string(pi),
			Thing:     string(pi),
			Party:     things.PersonParty(annID),
			Tick:      things.MakeAny,
			Gives:     &giveTrue,
		}); err != nil {
			t.Fatalf("SetTick MakeAny for Ann: %v", err)
		}

		// Create a private session (shared=false) made by Ann.
		sessID, agentID, err := CreateSession(
			ctx, rig.world, rig.agentStore, rig.defStore, nil,
			pi, "Secret Chat", things.PersonCaller(annID),
			SessionMakeInput{HasShared: true, Shared: false},
			"",
		)
		if err != nil {
			t.Fatalf("CreateSession private: %v", err)
		}
		if rig.agentRow(agentID) == nil {
			t.Fatal("expected AgentStore row created by making hook")
		}

		// MayAsk trust boundary.
		annPrincipal := base.PersonPrincipal(base.PersonId(annID), "Ann", "si1")
		bobPrincipal := base.PersonPrincipal(base.PersonId(bobID), "Bob", "si2")
		if err := MayAsk(annPrincipal, sessID, base.CallerKeyOf(bobPrincipal)); err == nil {
			t.Fatal("expected person asking about another person to be forbidden")
		}
		if err := MayAsk(annPrincipal, sessID, base.CallerKeyOf(annPrincipal)); err != nil {
			t.Fatalf("expected person asking about self allowed: %v", err)
		}
		if err := MayAsk(base.WorkerPrincipal("other"), sessID, base.CallerKeyOf(annPrincipal)); err == nil {
			t.Fatal("expected other session worker to be forbidden")
		}
		if err := MayAsk(base.WorkerPrincipal(sessID), sessID, base.CallerKeyOf(annPrincipal)); err != nil {
			t.Fatalf("expected own worker allowed: %v", err)
		}

		// Private session: Bob (from above) has no access; Server does.
		if ans := ComputeSessionAccess(rig.world, sessID, agentID, base.CallerKeyOf(bobPrincipal)); ans != nil {
			t.Fatalf("expected Bob denied on private session, got %+v", ans)
		}
		if ans := ComputeSessionAccess(rig.world, sessID, agentID, base.CallerKeyOf(base.ServerPrincipalValue)); ans == nil {
			t.Fatal("expected Server to have access to private session")
		}

		// OwnAgent admission: own worker allowed while live, denied with workEnded when archived.
		workerP := base.WorkerPrincipal(sessID)
		if d := AdmitOwnAgent(rig.world, sessID, workerP); jsonStr(d.(*delta.JsonObject), "kind") != "allow" {
			t.Fatalf("expected own worker allowed while live, got %v", d)
		}
		if d := AdmitOwnAgent(rig.world, sessID, base.WorkerPrincipal("other")); jsonStr(d.(*delta.JsonObject), "kind") != "deny" {
			t.Fatalf("expected other worker denied, got %v", d)
		}

		// HealFacts publishes initial facts to World.
		healed, err := HealFacts(ctx, rig.agentStore, rig.world, func(ctx context.Context, s SessionID) error {
			_, err := PublishSessionFacts(ctx, rig.agentStore, rig.world, s)
			return err
		})
		if err != nil || healed != 1 {
			t.Fatalf("HealFacts = (%d, %v), want (1, nil)", healed, err)
		}

		// Archive session -> OwnAgent denied with workEnded, SessionAccess -> nil.
		if _, err := rig.world.ArchiveWorkspace(things.ServerCaller(), string(pi), string(sessID), true); err != nil {
			t.Fatalf("ArchiveWorkspace: %v", err)
		}
		if d := AdmitOwnAgent(rig.world, sessID, workerP); jsonStr(d.(*delta.JsonObject), "kind") != "deny" {
			t.Fatalf("expected own worker denied after archive, got %v", d)
		}
		if ans := ComputeSessionAccess(rig.world, sessID, agentID, base.CallerKeyOf(base.ServerPrincipalValue)); ans != nil {
			t.Fatalf("expected archived session access nil, got %+v", ans)
		}
	})
}

// apps/roam/plugins/sessions/test/start-pass.test.ts:163 and reporter.test.ts:237: a manual compaction can be the only work on an idle conversation.
func TestActiveTaskKeepsIdleSessionPending(t *testing.T) {
	ctx := t.Context()
	rig := newTestServerRig(t)
	session, _, err := CreateSession(ctx, rig.world, rig.agentStore, rig.defStore, nil, WorkspaceID(rig.world.Pi()), "Compacting", things.ServerCaller(), SessionMakeInput{}, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = rig.host.Root(func(rc host.Ctx) (any, error) {
		own, err := rc.Get(OwnAgent, delta.JsonObjectOf("session", string(session)), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		rig.setCurrentWorker(session, rc.Incarnation())
		var sent *delta.JsonObject
		reporter := NewReporter(func(ctx context.Context, report *delta.JsonObject) (*delta.JsonObject, error) {
			sent = report
			answer, err := own.Call("report", report, ctx)
			if err != nil {
				return nil, err
			}
			return answer.(*delta.JsonObject), nil
		})
		wake := EpochMs(100)
		for _, step := range []struct {
			active     bool
			at         EpochMs
			sendActive bool
		}{
			{false, 0, true}, {true, 0, true}, {true, 100, false}, {true, 200, false},
			{true, 0, false}, {false, 0, true},
		} {
			obs := ReporterObservation{Active: step.active}
			if step.at != 0 {
				wake = step.at
				obs.WakeAt = &wake
			}
			kind, err := reporter.Report(rc, obs)
			if err != nil || kind != "applied" {
				return nil, fmt.Errorf("%+v: report %q: %v", step, kind, err)
			}
			if value, present := sent.Get("active"); present != step.sendActive || present && value != step.active {
				return nil, fmt.Errorf("%+v: active = %v, present = %v", step, value, present)
			}
			var started []SessionID
			err = RunStartPass(ctx, rig.runner, rig.agentStore, rig.world, func(_ context.Context, id SessionID) error {
				started = append(started, id)
				return nil
			}, nil)
			if err != nil {
				return nil, err
			}
			if step.active && (len(started) != 1 || started[0] != session) || !step.active && len(started) != 0 {
				return nil, fmt.Errorf("%+v: started %v for session %s", step, started, session)
			}
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: base.WorkerPrincipal(session)})
	if err != nil {
		t.Fatal(err)
	}
}

// Ports apps/p4/plugins/sessions/test/sweep.test.ts, start-pass.test.ts, and references.test.ts.
func TestSweepStartPassAndReferences(t *testing.T) {
	ctx := context.Background()

	t.Run("SweepGone removes orphaned sessions and keeps live ones", func(t *testing.T) {
		rig := newTestServerRig(t)
		_, _ = rig.agentStore.Call("insert", delta.JsonObjectOf(
			"agentThing", "a1", "session", "live-s1", "model", nil, "location", delta.JsonObjectOf("kind", "nowhere"),
		), ctx)
		rig.runner.storedList = []base.SessionId{"live-s1", "orphan-1", "orphan-2"}
		var reports []string
		SweepGone(ctx, rig.runner, rig.agentStore, func(what string, _ any) {
			reports = append(reports, what)
		})
		if len(rig.runner.removed) != 2 || rig.runner.removed[0] != "orphan-1" || rig.runner.removed[1] != "orphan-2" {
			t.Fatalf("removed = %v, want [orphan-1 orphan-2]", rig.runner.removed)
		}
		if len(reports) != 2 {
			t.Fatalf("expected 2 deletion reports, got %d", len(reports))
		}
	})

	t.Run("RunStartPass starts only live pending sessions", func(t *testing.T) {
		rig := newTestServerRig(t)
		pi := WorkspaceID(rig.world.Pi())
		s1, _, err := CreateSession(ctx, rig.world, rig.agentStore, rig.defStore, nil, pi, "Busy", things.ServerCaller(), SessionMakeInput{}, "")
		if err != nil {
			t.Fatalf("CreateSession s1: %v", err)
		}
		s2, _, err := CreateSession(ctx, rig.world, rig.agentStore, rig.defStore, nil, pi, "Idle", things.ServerCaller(), SessionMakeInput{}, "")
		if err != nil {
			t.Fatalf("CreateSession s2: %v", err)
		}
		// Mark s1 busy (pending=1); leave s2 idle (pending=0).
		rig.setCurrentWorker(s1, "w1")
		_, err = rig.agentStore.Call("report", delta.JsonObjectOf(
			"session", string(s1), "incarnation", "w1",
			"report", delta.JsonObjectOf(
				"kind", "whole", "seq", int64(1),
				"run", RunState{Kind: "busy"}.toJSON(), "busy", int64(1),
				"conversations", []any{}, "lastMessageAt", int64(0), "answeredAt", int64(0), "wakeAt", nil,
				"active", false,
			),
		), ctx)
		if err != nil {
			t.Fatalf("report s1 busy: %v", err)
		}
		_ = s2

		var started []SessionID
		var mu sync.Mutex
		err = RunStartPass(ctx, rig.runner, rig.agentStore, rig.world, func(_ context.Context, s SessionID) error {
			mu.Lock()
			started = append(started, s)
			mu.Unlock()
			return nil
		}, nil)
		if err != nil {
			t.Fatalf("RunStartPass: %v", err)
		}
		if len(started) != 1 || started[0] != s1 {
			t.Fatalf("started = %v, want [%s]", started, s1)
		}
	})

	t.Run("AllChoiceReferences counts session defaults, conversation choices, and defaults things", func(t *testing.T) {
		rig := newTestServerRig(t)
		_, _ = rig.agentStore.Call("insert", delta.JsonObjectOf(
			"agentThing", "a1", "session", "s1",
			"model", delta.JsonObjectOf("provider", "p1", "model", "m1", "thinking", "off"),
			"location", delta.JsonObjectOf("kind", "at", "location", delta.JsonObjectOf("machine", "mach1", "folder", "/work")),
		), ctx)
		_, _ = rig.agentStore.Call("setModel", delta.JsonObjectOf(
			"agentThing", "a1", "conversation", string(MainConversation),
			"model", delta.JsonObjectOf("provider", "p1", "model", "m2", "thinking", "low"),
		), ctx)
		_, _ = rig.defStore.Call("set", delta.JsonObjectOf(
			"sessionDefaults", "def1",
			"defaults", delta.JsonObjectOf(
				"model", delta.JsonObjectOf("provider", "p1", "model", "m1", "thinking", "off"),
				"location", delta.JsonObjectOf("machine", "mach1", "folder", "/proj"),
				"shared", true,
				"opensWith", nil,
			),
		), ctx)

		tallies, err := AllChoiceReferences(ctx, rig.agentStore, rig.defStore, []ThingID{"mach1", "p1"}, SubtreeSessions{
			Workspaces:   map[WorkspaceID]bool{"s1": true},
			Things:       map[ThingID]bool{"def1": true},
			ThingsOfKind: map[string][]ThingID{SessionDefaultsKind.Name: {"def1"}},
		})
		if err != nil {
			t.Fatalf("AllChoiceReferences: %v", err)
		}
		got := map[string]int{}
		for _, tally := range tallies {
			got[tally.What.Key+":"+string(tally.Thing)] = tally.Count
		}
		if got["choiceLocation:mach1"] != 1 || got["choiceModel:p1"] != 2 || got["choiceDefaults:mach1"] != 1 || got["choiceDefaults:p1"] != 1 {
			t.Fatalf("unexpected tallies: %v", got)
		}
	})
}

// Unused import guard for data.Principal in test helpers.
var _ data.Principal
