package roamsessions

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"
)

// liveAccessHub serves base.SessionAccess with live grant/revoke updates for tests.
type liveAccessHub struct {
	mu       sync.Mutex
	granted  map[string]*base.SessionAccessAnswer // session|callerKey -> answer
	nextID   uint64
	watchers map[string]map[uint64]host.FollowObserver[any]
}

func newLiveAccessHub() *liveAccessHub {
	return &liveAccessHub{
		granted:  make(map[string]*base.SessionAccessAnswer),
		watchers: make(map[string]map[uint64]host.FollowObserver[any]),
	}
}

func (a *liveAccessHub) set(ctx context.Context, session SessionID, principal data.Principal, ans *base.SessionAccessAnswer) {
	key := string(session) + "|" + string(base.CallerKeyOf(principal))
	a.mu.Lock()
	if ans == nil {
		delete(a.granted, key)
	} else {
		a.granted[key] = ans
	}
	m := a.watchers[key]
	obs := make([]host.FollowObserver[any], 0, len(m))
	for _, o := range m {
		obs = append(obs, o)
	}
	a.mu.Unlock()

	encoded := base.EncodeSessionAccessAnswer(ans)
	call := chord.WatchCall[any]{
		Kind:  chord.WatchCallValue,
		Value: encoded,
		Ops:   []delta.Op{{"r", encoded}},
	}
	for _, o := range obs {
		o.Advance(call, ctx)
	}
}

func (a *liveAccessHub) serve(fh host.FacetHost) error {
	return fh.Serve(
		base.SessionAccess,
		host.RemoteFactory(func(params *delta.JsonObject, _ data.Principal, self host.Self) (contracts.MembersImplementation, error) {
			key := jsonStr(params, "session") + "|" + jsonStr(params, "callerKey")
			followed := self.Follow(func(observer host.FollowObserver[any], _ context.Context) (*host.FollowAttachment[delta.JsonValue], error) {
				a.mu.Lock()
				cur := base.EncodeSessionAccessAnswer(a.granted[key])
				a.nextID++
				id := a.nextID
				if a.watchers[key] == nil {
					a.watchers[key] = make(map[uint64]host.FollowObserver[any])
				}
				a.watchers[key][id] = observer
				a.mu.Unlock()
				return &host.FollowAttachment[delta.JsonValue]{
					Value: cur,
					Detach: func() {
						a.mu.Lock()
						delete(a.watchers[key], id)
						a.mu.Unlock()
					},
				}, nil
			})
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"answer": followed,
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func waitRefState(t *testing.T, ctx context.Context, ref *host.Reference, pred func(*host.RefState) bool) *host.RefState {
	t.Helper()
	st := ref.State()
	if pred(st.Value()) {
		return st.Value()
	}
	w, err := st.Watch(ctx)
	if err != nil {
		t.Fatalf("State.Watch: %v", err)
	}
	defer func() { _, _ = w.Stop() }()
	if pred(w.Value()) {
		return w.Value()
	}
	ch := make(chan *host.RefState, 8)
	w.Start(func(_ context.Context, call chord.NativeWatchCall[*host.RefState]) error {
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
		t.Fatalf("timed out waiting for ref state; last=%+v", st.Value())
		return nil
	}
}

func decodePresentPeople(v delta.JsonValue) []PresentPerson {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]PresentPerson, 0, len(arr))
	for _, item := range arr {
		out = append(out, ParsePresentPerson(item))
	}
	return out
}

func decodeHereList(v delta.JsonValue) ([]PresentPerson, bool) {
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return nil, false
	}
	more, _ := obj.Value("moreAfter").(bool)
	return decodePresentPeople(obj.Value("rows")), more
}

func namesOf(people []PresentPerson) []string {
	out := make([]string, len(people))
	for i, p := range people {
		out[i] = p.Name
	}
	return out
}

func idsOf(people []PresentPerson) []PersonID {
	out := make([]PersonID, len(people))
	for i, p := range people {
		out[i] = p.Person
	}
	return out
}

func openLinkedTab(t *testing.T, ctx context.Context, server host.Host, principal data.Principal, session SessionID) (host.Host, *host.Reference) {
	t.Helper()
	toServer, fromClient := link.MemoryLinkPair()
	page, err := host.CreateHost(host.HostOptions{
		Principal:    principal,
		PrincipalKey: base.PrincipalKeyFunc,
	})
	if err != nil {
		t.Fatalf("CreateHost(page): %v", err)
	}
	t.Cleanup(func() { _ = page.Close(context.Background()) })
	if err := server.Accept(fromClient, host.LinkOptions{Principal: principal}, ctx); err != nil {
		t.Fatalf("Accept: %v", err)
	}
	if err := page.Connect(toServer, host.LinkOptions{Principal: base.ServerPrincipalValue}, ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if _, err := page.Load(nil, ctx); err != nil {
		t.Fatalf("page.Load: %v", err)
	}
	presence, err := page.Hold(ctx, SessionPresence, delta.JsonObjectOf("session", string(session)), host.GetOptions{})
	if err != nil {
		t.Fatalf("page.Hold(SessionPresence): %v", err)
	}
	return page, presence
}

func waitPresenceLists(t *testing.T, ctx context.Context, ref *host.Reference, names []string) {
	t.Helper()
	wantFirst := names
	if len(wantFirst) > FirstHere {
		wantFirst = names[:FirstHere]
	}
	waitJSONMember(t, ctx, ref.Member("count"), func(v delta.JsonValue) bool {
		switch n := v.(type) {
		case int:
			return n == len(names)
		case int64:
			return int(n) == len(names)
		case float64:
			return int(n) == len(names)
		default:
			return false
		}
	})
	waitJSONMember(t, ctx, ref.Member("first"), func(v delta.JsonValue) bool {
		return slices.Equal(namesOf(decodePresentPeople(v)), wantFirst)
	})
}

// Ports apps/p4/plugins/sessions/test/presence.test.ts.
func TestPresenceAndSessionHere(t *testing.T) {
	ctx := context.Background()

	setupServer := func(t *testing.T) (host.Host, *liveAccessHub) {
		t.Helper()
		access := newLiveAccessHub()
		addr := base.ServerAddress()
		srv, err := host.CreateHost(host.HostOptions{
			Address:      &addr,
			Principal:    base.ServerPrincipalValue,
			PrincipalKey: base.PrincipalKeyFunc,
		})
		if err != nil {
			t.Fatalf("CreateHost(server): %v", err)
		}
		t.Cleanup(func() { _ = srv.Close(context.Background()) })
		if _, err := srv.Load([]host.HostFacet{{
			Name: PluginName,
			Facet: host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
				if err := access.serve(fh); err != nil {
					return err
				}
				return ServePresence(fh)
			}),
		}}, ctx); err != nil {
			t.Fatalf("server.Load: %v", err)
		}
		return srv, access
	}

	grant := func(access *liveAccessHub, session SessionID, p data.Principal) {
		access.set(ctx, session, p, &base.SessionAccessAnswer{AgentThing: "at-1", Ticks: []string{"read"}})
	}

	t.Run("lists people holding it, once per person, until release or link drop", func(t *testing.T) {
		srv, access := setupServer(t)
		session := SessionID("s-fix")
		anna := base.PersonPrincipal("p-anna", "Anna", "")
		leo := base.PersonPrincipal("p-leo", "Leo", "")
		grant(access, session, anna)
		grant(access, session, leo)

		_, first := openLinkedTab(t, ctx, srv, anna, session)
		waitPresenceLists(t, ctx, first, []string{"Anna"})

		secondPage, second := openLinkedTab(t, ctx, srv, leo, session)
		waitPresenceLists(t, ctx, first, []string{"Anna", "Leo"})
		waitPresenceLists(t, ctx, second, []string{"Anna", "Leo"})

		// Anna's second tab still counts Anna once.
		_, again := openLinkedTab(t, ctx, srv, anna, session)
		waitPresenceLists(t, ctx, again, []string{"Anna", "Leo"})
		again.Release()
		waitPresenceLists(t, ctx, first, []string{"Anna", "Leo"})

		// Leo closes his tab (link drops).
		_ = secondPage.Close(ctx)
		waitPresenceLists(t, ctx, first, []string{"Anna"})
		first.Release()
	})

	t.Run("takes out a person who lost access: their hold denied, gone for everyone", func(t *testing.T) {
		srv, access := setupServer(t)
		session := SessionID("s-fix")
		anna := base.PersonPrincipal("p-anna", "Anna", "")
		leo := base.PersonPrincipal("p-leo", "Leo", "")
		grant(access, session, anna)
		grant(access, session, leo)

		_, annas := openLinkedTab(t, ctx, srv, anna, session)
		_, leos := openLinkedTab(t, ctx, srv, leo, session)
		waitPresenceLists(t, ctx, annas, []string{"Anna", "Leo"})

		access.set(ctx, session, leo, nil)
		waitRefState(t, ctx, leos, func(s *host.RefState) bool { return s.Kind != "live" })
		waitPresenceLists(t, ctx, annas, []string{"Anna"})
	})

	t.Run("isolates sessions and never lets a worker in", func(t *testing.T) {
		srv, access := setupServer(t)
		fix := SessionID("s-fix")
		other := SessionID("s-other")
		anna := base.PersonPrincipal("p-anna", "Anna", "")
		leo := base.PersonPrincipal("p-leo", "Leo", "")
		grant(access, fix, anna)
		grant(access, other, leo)

		_, annas := openLinkedTab(t, ctx, srv, anna, fix)
		waitPresenceLists(t, ctx, annas, []string{"Anna"})

		_, leos := openLinkedTab(t, ctx, srv, leo, other)
		waitPresenceLists(t, ctx, leos, []string{"Leo"})
		waitPresenceLists(t, ctx, annas, []string{"Anna"})

		_, workerRef := openLinkedTab(t, ctx, srv, base.WorkerPrincipal(fix), fix)
		waitRefState(t, ctx, workerRef, func(s *host.RefState) bool {
			return s.Kind != "live" && s.Kind != "loading"
		})
	})

	t.Run("caps first at 4 and pages SessionHere 50 then 60 with more", func(t *testing.T) {
		srv, access := setupServer(t)
		session := SessionID("s-crowd")
		names := make([]string, 60)
		principals := make([]data.Principal, 60)
		for i := range 60 {
			names[i] = fmt.Sprintf("Guest %02d", i)
			principals[i] = base.PersonPrincipal(PersonID(fmt.Sprintf("p-%02d", i)), names[i], "")
			grant(access, session, principals[i])
		}

		watcherPage, watcher := openLinkedTab(t, ctx, srv, principals[0], session)
		for i := 1; i < 60; i++ {
			openLinkedTab(t, ctx, srv, principals[i], session)
		}
		waitPresenceLists(t, ctx, watcher, names)

		here, err := watcherPage.Hold(ctx, SessionHere, delta.JsonObjectOf("session", string(session)), host.GetOptions{Follow: []string{"list"}})
		if err != nil {
			t.Fatalf("Hold(SessionHere): %v", err)
		}
		defer here.Release()

		page1Val := waitJSONMember(t, ctx, here.Member("list"), func(v delta.JsonValue) bool {
			rows, _ := decodeHereList(v)
			return len(rows) == 50
		})
		rows1, more1 := decodeHereList(page1Val)
		if !slices.Equal(namesOf(rows1), names[:50]) || !more1 {
			t.Fatalf("page1 len=%d more=%v", len(rows1), more1)
		}

		if _, err := here.Call("more", nil, ctx); err != nil {
			t.Fatalf("here.more: %v", err)
		}
		page2Val := waitJSONMember(t, ctx, here.Member("list"), func(v delta.JsonValue) bool {
			rows, _ := decodeHereList(v)
			return len(rows) == 60
		})
		rows2, more2 := decodeHereList(page2Val)
		if !slices.Equal(namesOf(rows2), names) || more2 {
			t.Fatalf("page2 len=%d more=%v", len(rows2), more2)
		}
	})

	t.Run("pages in UTF-16 order (mixed case, ties by id): join past end leaves page 1 intact until more", func(t *testing.T) {
		srv, access := setupServer(t)
		session := SessionID("s-names")
		var rawNames []string
		for i := range 48 {
			rawNames = append(rawNames, fmt.Sprintf("a%02d", i))
		}
		rawNames = append(rawNames, "Same", "Same", "b")
		for i := range 10 {
			rawNames = append(rawNames, fmt.Sprintf("C%d", i))
		}
		people := make([]PresentPerson, len(rawNames))
		principals := make([]data.Principal, len(rawNames))
		for i, name := range rawNames {
			id := PersonID(fmt.Sprintf("id-%02d", i))
			people[i] = PresentPerson{Person: id, Name: name}
			principals[i] = base.PersonPrincipal(id, name, "")
			grant(access, session, principals[i])
		}
		sorted := slices.Clone(people)
		slices.SortFunc(sorted, ComparePresentPerson)

		watcherPage, watcher := openLinkedTab(t, ctx, srv, principals[0], session)
		for i := 1; i < len(principals); i++ {
			openLinkedTab(t, ctx, srv, principals[i], session)
		}
		waitPresenceLists(t, ctx, watcher, namesOf(sorted))

		here, err := watcherPage.Hold(ctx, SessionHere, delta.JsonObjectOf("session", string(session)), host.GetOptions{Follow: []string{"list"}})
		if err != nil {
			t.Fatalf("Hold(SessionHere): %v", err)
		}
		defer here.Release()

		page1Val := waitJSONMember(t, ctx, here.Member("list"), func(v delta.JsonValue) bool {
			rows, _ := decodeHereList(v)
			return len(rows) == 50
		})
		rows1, _ := decodeHereList(page1Val)
		if !slices.Equal(idsOf(rows1), idsOf(sorted[:50])) {
			t.Fatalf("page1 ids mismatch")
		}

		// "z" sorts after every row: past page 1's end.
		zPerson := PresentPerson{Person: "id-z", Name: "z"}
		zPrincipal := base.PersonPrincipal(zPerson.Person, zPerson.Name, "")
		grant(access, session, zPrincipal)
		openLinkedTab(t, ctx, srv, zPrincipal, session)
		waitPresenceLists(t, ctx, watcher, append(namesOf(sorted), "z"))

		curVal, err := here.Member("list").Value()
		if err != nil {
			t.Fatalf("list.Value: %v", err)
		}
		curRows, _ := decodeHereList(curVal)
		if !slices.Equal(idsOf(curRows), idsOf(sorted[:50])) {
			t.Fatalf("join past end altered page 1: got %d rows", len(curRows))
		}

		if _, err := here.Call("more", nil, ctx); err != nil {
			t.Fatalf("here.more: %v", err)
		}
		allVal := waitJSONMember(t, ctx, here.Member("list"), func(v delta.JsonValue) bool {
			rows, _ := decodeHereList(v)
			return len(rows) == len(sorted)+1
		})
		allRows, more := decodeHereList(allVal)
		wantAll := append(slices.Clone(sorted), zPerson)
		if !slices.Equal(idsOf(allRows), idsOf(wantAll)) || more {
			t.Fatalf("all rows mismatch: got len=%d more=%v", len(allRows), more)
		}
	})
}

func TestBySessionPure(t *testing.T) {
	ref := func(session string, p data.Principal) host.Presence {
		return host.Presence{
			Params:      delta.JsonObjectOf("session", session),
			Principal:   p,
			Incarnation: "i",
		}
	}
	first := BySession([]host.Presence{
		ref("s1", base.PersonPrincipal("2", "Leo", "")),
		ref("s1", base.PersonPrincipal("1", "Anna", "")),
		ref("s1", base.PersonPrincipal("1", "Anna", "")),
		ref("s1", nil),
		ref("s1", base.WorkerPrincipal("s1")),
		ref("s2", base.PersonPrincipal("3", "Kim", "")),
	}, nil)

	wantFirst := map[SessionID][]PresentPerson{
		"s1": {
			{Person: "1", Name: "Anna"},
			{Person: "2", Name: "Leo"},
		},
		"s2": {
			{Person: "3", Name: "Kim"},
		},
	}
	if !reflect.DeepEqual(first, wantFirst) {
		t.Fatalf("first = %+v, want %+v", first, wantFirst)
	}

	next := BySession([]host.Presence{
		ref("s1", base.PersonPrincipal("1", "Anna", "")),
		ref("s1", base.PersonPrincipal("2", "Leo", "")),
	}, first)
	if &next["s1"][0] != &first["s1"][0] {
		t.Fatal("unchanged session should keep the exact same slice backing array")
	}
	if _, exists := next["s2"]; exists {
		t.Fatal("a session nobody holds should have no entry")
	}
}
