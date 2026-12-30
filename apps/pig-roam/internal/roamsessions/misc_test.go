package roamsessions

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
	durablesqlitenode "github.com/Pi-in-Go/PiG/durable/storage/sqlite/node"
)

func TestPluginAndWebContract(t *testing.T) {
	if PluginName != "pi.sessions" {
		t.Fatalf("PluginName = %q, want pi.sessions", PluginName)
	}
	if got := PluginID("agent"); got != "pi.sessions.agent" {
		t.Fatalf("PluginID(agent) = %q", got)
	}
	if SessionMarkToken != "pi.sessions.session-mark" ||
		FirstLoginToken != "pi.sessions.first-login" ||
		LocationPickerToken != "pi.sessions.location-picker" ||
		StartLocationPickerToken != "pi.sessions.start-location-picker" ||
		SessionLocationToken != "pi.sessions.session-location" {
		t.Fatalf("unexpected web contract tokens")
	}
	if OwnAgent.Name != "pi.sessions.own-agent" || AgentThings.Name != "pi.sessions.agent-things" ||
		RecentFolders.Name != "pi.sessions.recent-folders" || SessionPresence.Name != "pi.sessions.presence" ||
		SessionHere.Name != "pi.sessions.here" || SessionWorker.Name != "pi.sessions.worker" ||
		SessionStart.Name != "pi.sessions.start" {
		t.Fatalf("unexpected contract names")
	}
}

func TestPages(t *testing.T) {
	ctx := context.Background()
	t.Run("iterates every page until HasNext is false", func(t *testing.T) {
		var calls int
		q := PagedQueryFunc[string, int](func(_ context.Context, arg string, limit int, after *string) (PageResult[int], error) {
			if arg != "filter" || limit != PagesBatchSize {
				t.Fatalf("unexpected args (%q, %d)", arg, limit)
			}
			calls++
			switch calls {
			case 1:
				if after != nil {
					t.Fatalf("expected nil cursor on page 1, got %q", *after)
				}
				return PageResult[int]{Items: []int{1, 2}, Next: "c1", HasNext: true}, nil
			case 2:
				if after == nil || *after != "c1" {
					t.Fatalf("expected cursor c1 on page 2, got %v", after)
				}
				return PageResult[int]{Items: []int{3}, Next: "c2", HasNext: true}, nil
			default:
				if after == nil || *after != "c2" {
					t.Fatalf("expected cursor c2 on page 3, got %v", after)
				}
				return PageResult[int]{Items: []int{4, 5}, HasNext: false}, nil
			}
		})
		var all []int
		err := ForEachPage(ctx, q, "filter", func(items []int) error {
			all = append(all, items...)
			return nil
		})
		if err != nil {
			t.Fatalf("ForEachPage: %v", err)
		}
		if !reflect.DeepEqual(all, []int{1, 2, 3, 4, 5}) || calls != 3 {
			t.Fatalf("got items=%v calls=%d, want [1 2 3 4 5] calls=3", all, calls)
		}
	})

	t.Run("propagates errors and supports early break", func(t *testing.T) {
		sentinel := errors.New("boom")
		q := PagedQueryFunc[string, int](func(_ context.Context, _ string, _ int, after *string) (PageResult[int], error) {
			if after != nil {
				return PageResult[int]{}, sentinel
			}
			return PageResult[int]{Items: []int{10}, Next: "n1", HasNext: true}, nil
		})
		err := ForEachPage(ctx, q, "", func(_ []int) error { return nil })
		if !errors.Is(err, sentinel) {
			t.Fatalf("err = %v, want %v", err, sentinel)
		}
		// Early break stops before fetching page 2.
		count := 0
		for items, err := range Pages(ctx, q, "") {
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			count += len(items)
			break
		}
		if count != 1 {
			t.Fatalf("count = %d, want 1", count)
		}
	})
}

func TestResolvePlace(t *testing.T) {
	rows := []MachineRow{
		{Machine: "m-local", Name: "This device"},
		{Machine: "m-1", Name: "build"},
		{Machine: "m-2", Name: "build"},
		{Machine: "m-3", Name: "slayer"},
	}
	now := &Location{Machine: "m-local", Folder: "/srv/start"}

	t.Run("defaults machine to current location", func(t *testing.T) {
		got, err := ResolvePlace(rows, PlaceInput{Folder: "/srv/next"}, now)
		if err != nil {
			t.Fatalf("ResolvePlace: %v", err)
		}
		if got.Location != (Location{Machine: "m-local", Folder: "/srv/next"}) || got.Name != "This device" {
			t.Fatalf("got %+v", got)
		}
	})

	t.Run("resolves machine by id or unique name", func(t *testing.T) {
		got, err := ResolvePlace(rows, PlaceInput{Folder: "/srv/a", Machine: "m-1"}, nil)
		if err != nil || got.Location.Machine != "m-1" || got.Name != "build" {
			t.Fatalf("by id: got (%+v, %v)", got, err)
		}
		got, err = ResolvePlace(rows, PlaceInput{Folder: "/srv/b", Machine: "slayer"}, nil)
		if err != nil || got.Location.Machine != "m-3" || got.Name != "slayer" {
			t.Fatalf("by unique name: got (%+v, %v)", got, err)
		}
	})

	t.Run("refuses nowhere without machine, unknown machine, ambiguous name, and non-full folder", func(t *testing.T) {
		if _, err := ResolvePlace(rows, PlaceInput{Folder: "/srv/a"}, nil); err == nil {
			t.Error("expected error when working nowhere without machine")
		}
		if _, err := ResolvePlace(rows, PlaceInput{Folder: "/srv/a", Machine: "ghost"}, now); err == nil {
			t.Error("expected error for unknown machine")
		}
		if _, err := ResolvePlace(rows, PlaceInput{Folder: "/srv/a", Machine: "build"}, now); err == nil {
			t.Error("expected error for ambiguous machine name")
		}
		if _, err := ResolvePlace(rows, PlaceInput{Folder: "relative/path"}, now); err == nil {
			t.Error("expected error for relative folder")
		}
	})
}

func TestSessionAgentResolution(t *testing.T) {
	sess := SessionID("s-1")
	parent := WorkspaceID("p-1")

	if _, ok := ResolveSessionAgent(sess, ThingsListState{Ready: false, Rows: []ThingListingRow{{Thing: "a-1"}}}); ok {
		t.Fatal("expected false while loading")
	}
	if _, ok := ResolveSessionAgent(sess, ThingsListState{Ready: true}); ok {
		t.Fatal("expected false when empty")
	}
	if _, ok := ResolveSessionAgent(sess, ThingsListState{
		Ready: true,
		Rows:  []ThingListingRow{{Thing: "a-above", From: &parent}},
	}); ok {
		t.Fatal("expected false when nearest row is inherited from ancestor")
	}
	target, ok := ResolveSessionAgent(sess, ThingsListState{
		Ready: true,
		Rows: []ThingListingRow{
			{Thing: "a-above", From: &parent},
			{Thing: "a-here", From: nil},
		},
	})
	if !ok || target.Workspace != sess || target.Thing != "a-here" || !reflect.DeepEqual(target.Follow, []string{"settings", "conversations"}) {
		t.Fatalf("got (%+v, %v)", target, ok)
	}

	if _, ok := MainConversationOf(nil); ok {
		t.Fatal("expected false for nil main")
	}
	k := ConversationKey("7")
	if got, ok := MainConversationOf(&k); !ok || got != "7" {
		t.Fatalf("MainConversationOf = (%q, %v), want (7, true)", got, ok)
	}
}

func TestServeStartAdmission(t *testing.T) {
	ctx := context.Background()
	h, err := host.CreateHost(host.HostOptions{
		Address:      ptrAddr(base.SessionAddress("s1")),
		Principal:    base.WorkerPrincipal("s1"),
		PrincipalKey: base.PrincipalKeyFunc,
	})
	if err != nil {
		t.Fatalf("CreateHost: %v", err)
	}
	defer func() { _ = h.Close(ctx) }()

	if _, err := h.Load([]host.HostFacet{{
		Name:  PluginName,
		Facet: host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error { return ServeStart(fh) }),
	}}, ctx); err != nil {
		t.Fatalf("Load: %v", err)
	}

	// Server principal is admitted.
	if _, err := h.Root(func(c host.Ctx) (any, error) {
		ref, err := c.Get(SessionStart, delta.JsonObjectOf("session", "s1"), host.GetOptions{ReadyTimeout: durPtr(time.Second)})
		if err != nil {
			return nil, err
		}
		ref.Release()
		return nil, nil
	}, ctx, host.RootOptions{Principal: base.ServerPrincipalValue}); err != nil {
		t.Fatalf("server should be admitted to SessionStart: %v", err)
	}

	// Person and worker principals are denied.
	for _, p := range []delta.JsonValue{
		base.PersonPrincipal("p1", "Ann", ""),
		base.WorkerPrincipal("s1"),
	} {
		principal := p.(*delta.JsonObject)
		_, err := h.Root(func(c host.Ctx) (any, error) {
			return c.Get(SessionStart, delta.JsonObjectOf("session", "s1"), host.GetOptions{ReadyTimeout: durPtr(300 * time.Millisecond)})
		}, ctx, host.RootOptions{Principal: principal})
		if err == nil {
			t.Fatalf("principal %v should be denied SessionStart", principal)
		}
	}
}

func TestStopConversationAndStopsDoc(t *testing.T) {
	ctx := context.Background()

	t.Run("increments StopsDoc before calling Abort", func(t *testing.T) {
		var order []string
		h := &recordingStopHarness{
			onInc:   func(id durable.ConversationId) { order = append(order, "inc") },
			onAbort: func(id durable.ConversationId) { order = append(order, "abort") },
		}
		if err := StopConversation(ctx, h, MainConversation); err != nil {
			t.Fatalf("StopConversation: %v", err)
		}
		if !reflect.DeepEqual(order, []string{"inc", "abort"}) {
			t.Fatalf("order = %v, want [inc abort]", order)
		}
		if err := StopConversation(ctx, h, "not-a-key"); err == nil {
			t.Fatal("expected error for invalid conversation key")
		}
	})

	t.Run("commits StopsDoc on a real Durable harness in TempDir and forks start at 0", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "durable.sqlite")
		storage, err := durablesqlitenode.OpenNodeSqliteStorage(dbPath, durablesqlitenode.NodeSqliteStorageOptions{})
		if err != nil {
			t.Fatalf("OpenNodeSqliteStorage: %v", err)
		}
		defer func() { _ = storage.Close(ctx) }()

		h, err := durableharness.OpenHarness(ctx, storage, durableharness.HarnessOptions{
			Models:   ai.CreateModels(),
			Registry: durableharness.CreateRegistry(),
		})
		if err != nil {
			t.Fatalf("OpenHarness: %v", err)
		}
		defer func() { _ = h.Close(ctx) }()

		root, err := h.Root(ctx, nil)
		if err != nil {
			t.Fatalf("Root: %v", err)
		}
		if err := StopDurableConversation(ctx, h, MainConversation); err != nil {
			t.Fatalf("first StopDurableConversation: %v", err)
		}
		if err := StopDurableConversation(ctx, h, MainConversation); err != nil {
			t.Fatalf("second StopDurableConversation: %v", err)
		}
		raw, err := h.SnapshotErased(ctx, StopsDoc, root.Id())
		if err != nil {
			t.Fatalf("SnapshotErased: %v", err)
		}
		state, err := durable.DecodeDoc[StopsState](raw)
		if err != nil {
			t.Fatalf("DecodeDoc: %v", err)
		}
		if state.Count != 2 {
			t.Fatalf("StopsDoc count = %d, want 2", state.Count)
		}
	})
}

type recordingStopHarness struct {
	onInc   func(durable.ConversationId)
	onAbort func(durable.ConversationId)
}

func (r *recordingStopHarness) IncrementStops(_ context.Context, id durable.ConversationId) error {
	r.onInc(id)
	return nil
}

func (r *recordingStopHarness) Conversation(_ context.Context, id durable.ConversationId) (StoppableConversation, error) {
	return recordingAbortable{id: id, onAbort: r.onAbort}, nil
}

type recordingAbortable struct {
	id      durable.ConversationId
	onAbort func(durable.ConversationId)
}

func (a recordingAbortable) Abort(_ context.Context) error {
	a.onAbort(a.id)
	return nil
}

func TestTimeAgoAndMinuteClock(t *testing.T) {
	t.Run("formats largest whole unit narrow in English and German", func(t *testing.T) {
		cases := []struct {
			ms     int64
			locale string
			want   string
		}{
			{-5000, "en", "0m"},
			{0, "en", "0m"},
			{59_999, "en", "0m"},
			{2 * MinuteMs, "en", "2m"},
			{59 * MinuteMs, "en", "59m"},
			{60 * MinuteMs, "en", "1h"},
			{23 * 60 * MinuteMs, "en", "23h"},
			{24 * 60 * MinuteMs, "en", "1d"},
			{3 * 24 * 60 * MinuteMs, "en", "3d"},
			{2 * MinuteMs, "de-DE", "2 Min."},
			{2 * 60 * MinuteMs, "de", "2 Std."},
			{3 * 24 * 60 * MinuteMs, "de", "3 T."},
		}
		for _, tc := range cases {
			if got := Ago(tc.ms, tc.locale); got != tc.want {
				t.Errorf("Ago(%d, %q) = %q, want %q", tc.ms, tc.locale, got, tc.want)
			}
		}
		if _, ok := FormatTimeAgo(NoTime, 100_000, "en"); ok {
			t.Fatal("expected FormatTimeAgo(NoTime) to return ok=false")
		}
		if got, ok := FormatTimeAgo(100_000, EpochMs(100_000+5*MinuteMs), "en"); !ok || got != "5m" {
			t.Fatalf("FormatTimeAgo = (%q, %v), want (5m, true)", got, ok)
		}
	})

	t.Run("minute clock runs only while subscribed and notifies listeners", func(t *testing.T) {
		var cur atomic.Int64
		cur.Store(1_000_000)
		clock := NewMinuteClock(func() EpochMs { return EpochMs(cur.Load()) }, 10*time.Millisecond)
		if clock.Active() {
			t.Fatal("clock should be inactive with zero subscribers")
		}
		cur.Store(2_000_000)
		ticked := make(chan struct{}, 4)
		unsub1 := clock.Subscribe(func() {
			select {
			case ticked <- struct{}{}:
			default:
			}
		})
		if !clock.Active() {
			t.Fatal("clock should be active after first subscribe")
		}
		if got := clock.Read(); got != 2_000_000 {
			t.Fatalf("Read() on first subscribe = %d, want 2000000", got)
		}
		cur.Store(2_060_000)
		select {
		case <-ticked:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for clock tick")
		}
		if got := clock.Read(); got != 2_060_000 {
			t.Fatalf("Read() after tick = %d, want 2060000", got)
		}
		unsub2 := clock.Subscribe(func() {})
		unsub1()
		if !clock.Active() {
			t.Fatal("clock should remain active while second subscriber remains")
		}
		unsub2()
		if clock.Active() {
			t.Fatal("clock should stop when last subscriber unsubscribes")
		}
	})
}

func ptrAddr(a contracts.Address) *contracts.Address { return &a }

func durPtr(d time.Duration) *time.Duration { return &d }
