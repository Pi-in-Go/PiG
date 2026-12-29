package roamsessions

import (
	"context"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

type liveGivesHub struct {
	mu       sync.Mutex
	answers  map[string]*delta.JsonObject // workspace:callerKey -> answers obj
	nextID   uint64
	watchers map[string]map[uint64]host.FollowObserver[any]
}

func newLiveGivesHub() *liveGivesHub {
	return &liveGivesHub{
		answers:  make(map[string]*delta.JsonObject),
		watchers: make(map[string]map[uint64]host.FollowObserver[any]),
	}
}

func (g *liveGivesHub) set(ctx context.Context, workspace, callerKey string, ans *delta.JsonObject) {
	key := workspace + "|" + callerKey
	g.mu.Lock()
	g.answers[key] = ans
	m := g.watchers[key]
	obs := make([]host.FollowObserver[any], 0, len(m))
	for _, o := range m {
		obs = append(obs, o)
	}
	g.mu.Unlock()

	call := chord.WatchCall[any]{
		Kind:  chord.WatchCallValue,
		Value: ans,
		Ops:   []delta.Op{{"r", ans}},
	}
	for _, o := range obs {
		o.Advance(call, ctx)
	}
}

func (g *liveGivesHub) serve(fh host.FacetHost) error {
	return fh.Serve(
		GivesContract,
		host.LocalFactory(func(params *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			key := jsonStr(params, "workspace") + "|" + jsonStr(params, "callerKey")
			followed := self.Follow(func(observer host.FollowObserver[any], _ context.Context) (*host.FollowAttachment[delta.JsonValue], error) {
				g.mu.Lock()
				cur := g.answers[key]
				if cur == nil {
					cur = delta.NewJsonObject(0)
				}
				g.nextID++
				id := g.nextID
				if g.watchers[key] == nil {
					g.watchers[key] = make(map[uint64]host.FollowObserver[any])
				}
				g.watchers[key][id] = observer
				g.mu.Unlock()
				return &host.FollowAttachment[delta.JsonValue]{
					Value: cur,
					Detach: func() {
						g.mu.Lock()
						delete(g.watchers[key], id)
						g.mu.Unlock()
					},
				}, nil
			})
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"answers": followed,
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func waitJSONMember(t *testing.T, ctx context.Context, mem *host.ReferenceMember, pred func(delta.JsonValue) bool) delta.JsonValue {
	t.Helper()
	w, err := mem.Watch(ctx)
	if err != nil {
		t.Fatalf("Watch: %v", err)
	}
	defer func() { _, _ = w.Stop() }()
	if pred(w.Value()) {
		return w.Value()
	}
	ch := make(chan delta.JsonValue, 16)
	w.Start(func(_ context.Context, call chord.WatchCall[delta.JsonValue]) error {
		if call.Kind == chord.WatchCallValue && pred(call.Value) {
			select {
			case ch <- call.Value:
			default:
			}
		}
		return nil
	})
	select {
	case v := <-ch:
		return v
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for member condition; last value = %v", w.Value())
		return nil
	}
}

func decodeGivenThings(v delta.JsonValue) []GivenThing {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]GivenThing, 0, len(arr))
	for _, item := range arr {
		out = append(out, ParseGivenThing(item))
	}
	return out
}

// Ports apps/p4/plugins/sessions/test/agent-things.test.ts.
func TestAgentThings(t *testing.T) {
	ctx := context.Background()
	hub := newLiveGivesHub()
	addr := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:      &addr,
		Principal:    base.ServerPrincipalValue,
		PrincipalKey: base.PrincipalKeyFunc,
	})
	if err != nil {
		t.Fatalf("CreateHost: %v", err)
	}
	defer func() { _ = h.Close(ctx) }()

	if _, err := h.Load([]host.HostFacet{{
		Name: PluginName,
		Facet: host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
			if err := hub.serve(fh); err != nil {
				return err
			}
			return ServeAgentThings(fh, GivesContract)
		}),
	}}, ctx); err != nil {
		t.Fatalf("Load: %v", err)
	}

	session := SessionID("s-robot")
	workerPrincipal := base.WorkerPrincipal(session)
	callerKey := string(base.CallerKeyOf(workerPrincipal))

	// Depth 1 (z-device, a-defaults) and depth 0 (agent-1), plus session's own workspace entry (excluded).
	hub.set(ctx, string(session), callerKey, delta.JsonObjectOf(
		string(session), delta.JsonObjectOf("kind", SessionWorkspaceName, "implements", "", "depth", 0),
		"t-device", delta.JsonObjectOf("kind", "test.local-device", "implements", "test.device", "depth", 1),
		"t-defaults", delta.JsonObjectOf("kind", SessionDefaultsKindName, "implements", "", "depth", 1),
		"t-agent", delta.JsonObjectOf("kind", AgentKindName, "implements", "", "depth", 0),
	))

	t.Run("lists what the session's agent party is given, nearest last, live", func(t *testing.T) {
		_, err := h.Root(func(c host.Ctx) (any, error) {
			ref, err := c.Get(AgentThings, delta.JsonObjectOf("session", string(session)), host.GetOptions{ReadyTimeout: durPtr(time.Second)})
			if err != nil {
				return nil, err
			}
			defer ref.Release()

			val := waitJSONMember(t, c, ref.Member("things"), func(v delta.JsonValue) bool {
				return len(decodeGivenThings(v)) == 3
			})
			got := decodeGivenThings(val)
			want := []GivenThing{
				{Thing: "t-defaults", Kind: SessionDefaultsKindName, Implements: "", Depth: 1},
				{Thing: "t-device", Kind: "test.local-device", Implements: "test.device", Depth: 1},
				{Thing: "t-agent", Kind: AgentKindName, Implements: "", Depth: 0},
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("things = %+v, want %+v", got, want)
			}

			// Hide t-device live: removed immediately for the worker.
			hub.set(ctx, string(session), callerKey, delta.JsonObjectOf(
				string(session), delta.JsonObjectOf("kind", SessionWorkspaceName, "implements", "", "depth", 0),
				"t-defaults", delta.JsonObjectOf("kind", SessionDefaultsKindName, "implements", "", "depth", 1),
				"t-agent", delta.JsonObjectOf("kind", AgentKindName, "implements", "", "depth", 0),
			))
			val2 := waitJSONMember(t, c, ref.Member("things"), func(v delta.JsonValue) bool {
				return len(decodeGivenThings(v)) == 2
			})
			got2 := decodeGivenThings(val2)
			want2 := []GivenThing{
				{Thing: "t-defaults", Kind: SessionDefaultsKindName, Implements: "", Depth: 1},
				{Thing: "t-agent", Kind: AgentKindName, Implements: "", Depth: 0},
			}
			if !reflect.DeepEqual(got2, want2) {
				t.Fatalf("after hiding things = %+v, want %+v", got2, want2)
			}
			return nil, nil
		}, ctx, host.RootOptions{Principal: workerPrincipal})
		if err != nil {
			t.Fatalf("Root: %v", err)
		}
	})

	t.Run("is for the session's own worker only", func(t *testing.T) {
		denied := []*delta.JsonObject{
			base.PersonPrincipal("p-ann", "Ann", ""),
			base.WorkerPrincipal("other"),
			base.ServerPrincipalValue,
		}
		for _, p := range denied {
			_, err := h.Root(func(c host.Ctx) (any, error) {
				return c.Get(AgentThings, delta.JsonObjectOf("session", string(session)), host.GetOptions{ReadyTimeout: durPtr(300 * time.Millisecond)})
			}, ctx, host.RootOptions{Principal: p})
			if err == nil {
				t.Errorf("expected principal %v to be denied AgentThings", p)
			}
		}
	})
}
