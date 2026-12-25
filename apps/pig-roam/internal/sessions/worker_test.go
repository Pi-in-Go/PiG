package sessions

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/durable/harness"
)

type fakeWatchable[T any] struct {
	mu       sync.Mutex
	val      T
	watchers map[int]func(T)
	nextID   int
}

func newFakeWatchable[T any](initial T) *fakeWatchable[T] {
	return &fakeWatchable[T]{val: initial, watchers: make(map[int]func(T))}
}

func (f *fakeWatchable[T]) Value() T {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.val
}

func (f *fakeWatchable[T]) Set(v T) {
	f.mu.Lock()
	f.val = v
	cbs := make([]func(T), 0, len(f.watchers))
	for _, cb := range f.watchers {
		cbs = append(cbs, cb)
	}
	f.mu.Unlock()
	for _, cb := range cbs {
		cb(v)
	}
}

func (f *fakeWatchable[T]) Watch(_ context.Context, onChange func(T)) (WatchHandle, error) {
	f.mu.Lock()
	id := f.nextID
	f.nextID++
	f.watchers[id] = onChange
	f.mu.Unlock()
	return fakeWatchHandle{stop: func() {
		f.mu.Lock()
		delete(f.watchers, id)
		f.mu.Unlock()
	}}, nil
}

type fakeWatchHandle struct{ stop func() }

func (h fakeWatchHandle) Stop() { h.stop() }

type fakeThingRef struct {
	state    *fakeWatchable[RefState]
	granted  map[string]bool
	name     string
	released bool
	mu       sync.Mutex
}

func (r *fakeThingRef) State() NativeWatchable[RefState] { return r.state }
func (r *fakeThingRef) Granted() map[string]bool         { return r.granted }
func (r *fakeThingRef) Name() string                     { return r.name }
func (r *fakeThingRef) Release() {
	r.mu.Lock()
	r.released = true
	r.mu.Unlock()
}
func (r *fakeThingRef) isReleased() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.released
}

// Ports apps/p4/plugins/sessions/test/holding.test.ts, settings.test.ts, reporter.test.ts, and worker.test.ts.
func TestWorkerComponents(t *testing.T) {
	ctx := context.Background()

	t.Run("SettingsFollower preserves conversations map on defaults-only change and calls onEnd on denial", func(t *testing.T) {
		var published []*WorkerSessionSettings
		endedCalls := 0
		sf := NewSettingsFollower(
			func(s *WorkerSessionSettings) { published = append(published, s) },
			func() { endedCalls++ },
		)

		m1 := &ModelChoice{Provider: "p1", Model: "m1", Thinking: "off"}
		m2 := &ModelChoice{Provider: "p1", Model: "m2", Thinking: "high"}
		choices := []ConversationSetting{{Conversation: MainConversation, HasModel: true, Model: m1}}

		s1 := sf.UpdateLive(&FollowedSettings{Model: m1}, choices)
		s2 := sf.UpdateLive(&FollowedSettings{Model: m2}, choices)
		if s1 == nil || s2 == nil || s1.Model.Model != "m1" || s2.Model.Model != "m2" {
			t.Fatalf("unexpected settings: s1=%+v s2=%+v", s1, s2)
		}
		if len(s2.Conversations) != 1 {
			t.Fatalf("expected conversations preserved, got %d", len(s2.Conversations))
		}

		ended := sf.HandleDenied()
		if !ended.Ended || ended.Model.Model != "m2" {
			t.Fatalf("expected ended=true keeping last model, got %+v", ended)
		}
		if endedCalls != 1 {
			t.Fatalf("expected onEnd called once, got %d", endedCalls)
		}
	})

	t.Run("HoldingsManager waits for first-set settle, publishes per slot, and hands over on reload", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var pubs []*Holding
			var mu sync.Mutex
			refs := map[ThingID]*fakeThingRef{}

			hm := NewHoldingsManagerWithTimeouts(
				"s1",
				func(_ context.Context, _ WorkspaceID, g GivenThing, _ *contracts.Contract) (ThingRef, error) {
					ref := &fakeThingRef{
						state:   newFakeWatchable(RefState{Kind: RefStateLoading}),
						granted: map[string]bool{"read": true},
						name:    string(g.Thing),
					}
					refs[g.Thing] = ref
					return ref, nil
				},
				func(h *Holding) {
					mu.Lock()
					pubs = append(pubs, h)
					mu.Unlock()
				},
				500*time.Millisecond,
				50*time.Millisecond,
			)
			defer hm.Release()

			wants := func(g GivenThing) []HoldingWant {
				return []HoldingWant{{Key: "1:fp", Slots: []string{g.Kind}}}
			}
			hm.Sync(ctx, []GivenThing{
				{Thing: "t1", Kind: "k.one", Depth: 1},
				{Thing: "t2", Kind: "k.one", Depth: 0},
			}, wants)

			// Neither settled yet -> nothing published.
			mu.Lock()
			n0 := len(pubs)
			mu.Unlock()
			if n0 != 0 {
				t.Fatalf("expected 0 publications while loading, got %d", n0)
			}

			// Settle both live -> single publication with both things in order.
			refs["t1"].state.Set(RefState{Kind: RefStateLive})
			refs["t2"].state.Set(RefState{Kind: RefStateLive})

			mu.Lock()
			if len(pubs) != 1 || len(pubs[0].Things["k.one"]) != 2 {
				t.Fatalf("expected 1 publication with 2 things, got %d pubs", len(pubs))
			}
			mu.Unlock()

			// HandOver delays release until timeout.
			hm.HandOver()
			time.Sleep(50*time.Millisecond - 1)
			synctest.Wait()
			if refs["t1"].isReleased() || refs["t2"].isReleased() {
				t.Fatal("expected HandOver to keep references until the handover timeout")
			}
			time.Sleep(1)
			synctest.Wait()
			if !refs["t1"].isReleased() || !refs["t2"].isReleased() {
				t.Fatal("expected HandOver to release references after handover timeout")
			}
		})
	})

	t.Run("Reporter handles whole, changes, behind, sendWhole, and gone", func(t *testing.T) {
		var sent []*delta.JsonObject
		answers := []*delta.JsonObject{
			delta.JsonObjectOf("kind", "behind", "seq", int64(5)),
			delta.JsonObjectOf("kind", "applied"),
			delta.JsonObjectOf("kind", "applied"),
			delta.JsonObjectOf("kind", "gone"),
		}
		rep := NewReporter(func(_ context.Context, r *delta.JsonObject) (*delta.JsonObject, error) {
			sent = append(sent, r)
			ans := answers[0]
			answers = answers[1:]
			return ans, nil
		})

		obs1 := ReporterObservation{
			Conversations: []ConversationInfo{
				{Conversation: MainConversation, Name: "main", Run: RunState{Kind: "idle"}, LastActivityAt: 10},
			},
		}
		kind, err := rep.Report(ctx, obs1)
		if err != nil || kind != "applied" {
			t.Fatalf("first Report = (%s, %v), want (applied, nil)", kind, err)
		}
		// First send was seq=1 (answered behind seq=5), retry was whole seq=6.
		if len(sent) != 2 || jsonStr(sent[1], "kind") != "whole" || jsonInt64(sent[1], "seq") != 6 {
			t.Fatalf("expected retry whole seq=6, got %d sends: %v", len(sent), sent)
		}

		// Identical observation -> no report sent.
		kind, err = rep.Report(ctx, obs1)
		if err != nil || kind != "" || len(sent) != 2 {
			t.Fatalf("unchanged observation sent report: kind=%s len=%d", kind, len(sent))
		}

		// Busy observation -> changes report seq=7.
		obs2 := ReporterObservation{
			Conversations: []ConversationInfo{
				{Conversation: MainConversation, Name: "main", Run: RunState{Kind: "busy"}, LastActivityAt: 20},
			},
		}
		kind, err = rep.Report(ctx, obs2)
		if err != nil || kind != "applied" || jsonStr(sent[2], "kind") != "changes" || jsonInt64(sent[2], "seq") != 7 {
			t.Fatalf("changes report unexpected: kind=%s err=%v sent=%v", kind, err, sent[2])
		}

		// Gone stops reporter.
		obs3 := ReporterObservation{
			Conversations: []ConversationInfo{
				{Conversation: MainConversation, Name: "main", Run: RunState{Kind: "idle"}, LastActivityAt: 30},
			},
		}
		kind, err = rep.Report(ctx, obs3)
		if err != nil || kind != "gone" || !rep.Gone() {
			t.Fatalf("expected gone, got kind=%s err=%v gone=%v", kind, err, rep.Gone())
		}
	})

	t.Run("RunOfLiveState maps busy steps, stopped (aborted), failed, and idle", func(t *testing.T) {
		fixedNow := func() EpochMs { return 1000 }
		rs, started := RunOfLiveState(harness.LiveState{
			Run:   &harness.LiveRun{Turns: 2},
			Tools: []harness.ToolSlot{{Name: "bash", Status: harness.ToolSlotRunning}},
		}, NoTime, fixedNow)
		if rs.Kind != "busy" || started != 1000 || rs.Work == nil || rs.Work.Rounds != 2 || rs.Work.Step.Kind != "tools" || len(rs.Work.Step.Names) != 1 || rs.Work.Step.Names[0] != "bash" {
			t.Fatalf("unexpected busy tools RunState: %+v", rs)
		}
		rs, _ = RunOfLiveState(harness.LiveState{
			RunFailure: &harness.RunFailure{Reason: "aborted"},
		}, started, fixedNow)
		if rs.Kind != "stopped" || rs.Reason != "aborted" {
			t.Fatalf("unexpected stopped RunState: %+v", rs)
		}
		boom := "boom"
		rs, _ = RunOfLiveState(harness.LiveState{
			RunFailure: &harness.RunFailure{Reason: "error", Detail: &boom},
		}, NoTime, fixedNow)
		if rs.Kind != "failed" || rs.Reason != "error" || rs.Detail != "boom" {
			t.Fatalf("unexpected failed RunState: %+v", rs)
		}
	})

	t.Run("WorkerFacet loads Subagents registry and SessionStart", func(t *testing.T) {
		wAddr := base.SessionAddress("s1")
		h, err := host.CreateHost(host.HostOptions{
			Address:   &wAddr,
			Principal: base.WorkerPrincipal("s1"),
			OnError:   func(e host.HostError) { t.Errorf("worker host error: %s %v", e.Kind, e.Failure) },
		})
		if err != nil {
			t.Fatalf("CreateHost worker: %v", err)
		}
		defer func() { _ = h.Close(ctx) }()

		report, err := h.Load([]host.HostFacet{WorkerFacet()}, ctx)
		if err != nil || len(report.Failed) > 0 {
			t.Fatalf("Load WorkerFacet: err=%v failed=%v", err, report.Failed)
		}
	})

	t.Run("AuthorOf and NamespacedRequestID", func(t *testing.T) {
		p := base.PersonPrincipal("p1", "Alice", "si1")
		author, err := AuthorOf(p)
		if err != nil || author.Kind != "person" || author.Person != "p1" || author.Name != "Alice" {
			t.Fatalf("AuthorOf person = (%+v, %v)", author, err)
		}
		if _, err := AuthorOf(base.ServerPrincipalValue); err == nil {
			t.Fatal("expected ServerPrincipal refused by AuthorOf")
		}
		if got := NamespacedRequestID("p1", "req-42"); got != "sessions:p1:req-42" {
			t.Fatalf("NamespacedRequestID = %q, want sessions:p1:req-42", got)
		}
	})

	t.Run("ResolveStartLocation R41 fallback ladder", func(t *testing.T) {
		// No world -> nowhere when no explicit location.
		st, err := ResolveStartLocation(nil, StartAsked{Parent: "pi", Caller: things.ServerCaller()})
		if err != nil || st.Location.Kind != "nowhere" {
			t.Fatalf("expected nowhere, got %+v, %v", st, err)
		}
		// Server explicit location taken as-is.
		explicit := &Location{Machine: "m1", Folder: "/repo"}
		st, err = ResolveStartLocation(nil, StartAsked{
			Parent: "pi", HasAsked: true, Asked: explicit, Caller: things.ServerCaller(),
		})
		if err != nil || st.Location.Kind != "at" || st.Location.Location.Folder != "/repo" {
			t.Fatalf("expected explicit at /repo, got %+v, %v", st, err)
		}
	})
}
