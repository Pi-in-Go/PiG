package roamsignin

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

// Ports apps/p4/plugins/sign-in/test/messages.test.ts.
func TestMessagesCatalog(t *testing.T) {
	if Messages.Namespace != PluginName {
		t.Fatalf("Messages.Namespace = %q, want %q", Messages.Namespace, PluginName)
	}
	simple := []string{
		"owner", "invite", "signingIn", "linkUsed", "continueToPi",
		"yourName", "yourNameHint", "join", "refusedInvalid", "refusedExpired",
		"refusedGone", "refusedInviter", "refusedGroupGone", "linkFailed",
		"ownerNotSignedOut",
	}
	for _, key := range simple {
		txt, err := Messages.T(key)
		if err != nil || txt == "" || txt == key {
			t.Fatalf("Messages.T(%q) = (%q, %v)", key, txt, err)
		}
	}
	if txt, err := Messages.T("stillSignedIn", "Ada"); err != nil || txt != "You're already signed in as Ada." {
		t.Fatalf("stillSignedIn = (%q, %v)", txt, err)
	}
	if txt, err := Messages.T("nextTime", "https://pi.example"); err != nil || txt != "Next time, open PiG Roam at https://pi.example: this browser stays signed in." {
		t.Fatalf("nextTime = (%q, %v)", txt, err)
	}
}

type memTabStorage struct {
	mu   sync.Mutex
	data map[string]string
}

func newMemTabStorage() *memTabStorage {
	return &memTabStorage{data: make(map[string]string)}
}

func (m *memTabStorage) GetItem(k string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.data[k]
	return v, ok
}

func (m *memTabStorage) SetItem(k, v string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[k] = v
}

func (m *memTabStorage) RemoveItem(k string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, k)
}

// Ports apps/p4/plugins/sign-in/contract.web.ts behavior.
func TestContractWebPageSignInAndSignOut(t *testing.T) {
	st := newMemTabStorage()
	if got := PageSignIn(st); got != "" {
		t.Fatalf("empty PageSignIn = %q", got)
	}
	st.SetItem(PageSignInStorage, "si-123.secret")
	if got := PageSignIn(st); got != "si-123" {
		t.Fatalf("PageSignIn = %q, want si-123", got)
	}

	// 204 succeeds -> forgets token and reloads.
	var forgotten []string
	reloads := 0
	var gotAuth string
	err := SignOutPage(context.Background(), SignOutOptions{
		BaseURL: "http://example.invalid",
		Storage: st,
		DoRequest: func(req *http.Request) (*http.Response, error) {
			gotAuth = req.Header.Get("Authorization")
			return &http.Response{
				StatusCode: http.StatusNoContent,
				Body:       io.NopCloser(strings.NewReader("")),
			}, nil
		},
		ForgetSignIn: func(tok string) { forgotten = append(forgotten, tok) },
		Reload:       func() { reloads++ },
	})
	if err != nil {
		t.Fatalf("SignOutPage 204: %v", err)
	}
	if gotAuth != "Bearer si-123.secret" || !slices.Equal(forgotten, []string{"si-123.secret"}) || reloads != 1 {
		t.Fatalf("auth=%q forgotten=%v reloads=%d", gotAuth, forgotten, reloads)
	}

	// 401 is treated as already ended -> forgets & reloads.
	err = SignOutPage(context.Background(), SignOutOptions{
		BaseURL: "http://example.invalid",
		Storage: st,
		DoRequest: func(_ *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusUnauthorized, Body: io.NopCloser(strings.NewReader(""))}, nil
		},
		ForgetSignIn: func(tok string) { forgotten = append(forgotten, tok) },
		Reload:       func() { reloads++ },
	})
	if err != nil || reloads != 2 {
		t.Fatalf("SignOutPage 401: err=%v reloads=%d", err, reloads)
	}

	// 403 returns Chord CodeForbidden without forgetting or reloading.
	err = SignOutPage(context.Background(), SignOutOptions{
		BaseURL: "http://example.invalid",
		Storage: st,
		DoRequest: func(_ *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(strings.NewReader(""))}, nil
		},
		ForgetSignIn: func(tok string) { forgotten = append(forgotten, tok) },
		Reload:       func() { reloads++ },
	})
	if _, ok := data.IsChordErrorCode(err, data.CodeForbidden); !ok || reloads != 2 {
		t.Fatalf("SignOutPage 403: err=%v reloads=%d", err, reloads)
	}

	// 500 returns error without forgetting or reloading.
	err = SignOutPage(context.Background(), SignOutOptions{
		BaseURL: "http://example.invalid",
		Storage: st,
		DoRequest: func(_ *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader(""))}, nil
		},
		ForgetSignIn: func(tok string) { forgotten = append(forgotten, tok) },
		Reload:       func() { reloads++ },
	})
	if err == nil || reloads != 2 {
		t.Fatalf("SignOutPage 500: err=%v reloads=%d", err, reloads)
	}
}

func TestCountedByPersonPure(t *testing.T) {
	rows := []signin.SignInRow{
		{SignIn: "s1", Principal: base.P4Principal{Kind: "person", Person: "bob", Name: "Bob", SignIn: "s1"}, LastUsedAt: 100},
		{SignIn: "s2", Principal: base.P4Principal{Kind: "person", Person: "ada", Name: "Ada", SignIn: "s2"}, LastUsedAt: 200},
		{SignIn: "s3", Principal: base.P4Principal{Kind: "person", Person: "ada", Name: "Ada", SignIn: "s3"}, LastUsedAt: 350},
		{SignIn: "w1", Principal: base.P4Principal{Kind: "worker", Session: "sess-1"}, LastUsedAt: 999},
	}
	got := CountedByPerson(rows)
	if len(got) != 2 || got[0].Person != "ada" || got[0].Count != 2 || got[0].LastUsedAt != 350 ||
		got[1].Person != "bob" || got[1].Count != 1 || got[1].LastUsedAt != 100 {
		t.Fatalf("CountedByPerson = %+v", got)
	}
}

// Ports apps/p4/plugins/sign-in/test/mine.test.ts, people.test.ts, server.ts, web.ts.
func TestServeMinePeopleServerAndWeb(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	w, err := things.OpenWorld(filepath.Join(dir, "things.sqlite"))
	if err != nil {
		t.Fatalf("OpenWorld: %v", err)
	}
	defer func() { _ = w.Close() }()

	db, err := chordsqlitenode.OpenNodeSqliteDatabase(filepath.Join(dir, "chord.sqlite"), chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
	cs, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	var clockMu sync.Mutex
	nowMs := int64(1_000_000)
	nowFn := func() int64 {
		clockMu.Lock()
		defer clockMu.Unlock()
		return nowMs
	}
	advanceClock := func(ms int64) {
		clockMu.Lock()
		nowMs = ms
		clockMu.Unlock()
	}

	var closedMu sync.Mutex
	var closedIDs []base.SignInId

	srvAddr := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:      &srvAddr,
		Principal:    base.ServerPrincipalValue,
		PrincipalKey: base.PrincipalKeyFunc,
		Store:        cs,
		OnError: func(e host.HostError) {
			t.Logf("host error: %s: %+v", e.Kind, e)
		},
	})
	if err != nil {
		_ = cs.Close(ctx)
		t.Fatalf("CreateHost: %v", err)
	}
	defer func() {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
	}()

	var handles *ServerFacetHandles
	signInFacet := host.DefineFacet(func(fh host.FacetHost, self host.FacetSelf) error {
		if err := fh.Serve(
			base.EraseRegistry(surfaces.Translations),
			registries.RegistryProvider[[]surfaces.Translation, *surfaces.TranslationIndex]{
				Compose: surfaces.ComposeTranslations,
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		if err := ServeWebFacet(fh, self); err != nil {
			return err
		}
		if err := self.Contribute(base.EraseRegistry(signin.SignInProvidersRegistry), signin.SignInProvider{
			Name:  "owner",
			Title: Message("owner"),
		}); err != nil {
			return err
		}
		var err error
		handles, err = ServeServerFacet(fh, self, ServerFacetOptions{
			World: w,
			SignInsOptions: signin.SignInsOptions{
				Now:             nowFn,
				DisableIdleLoop: true,
				CloseLinks: func(id base.SignInId) {
					closedMu.Lock()
					closedIDs = append(closedIDs, id)
					closedMu.Unlock()
				},
			},
		})
		return err
	})

	report, err := h.Load([]host.HostFacet{{Name: PluginName, Facet: signInFacet}}, ctx)
	if err != nil || len(report.Failed) > 0 {
		t.Fatalf("Load: err=%v failed=%+v", err, report.Failed)
	}
	if handles == nil || handles.Controller == nil {
		t.Fatalf("expected non-nil ServerFacetHandles")
	}

	// Verify web Translations contributed.
	idxRaw, err := h.Registry(ctx, base.EraseRegistry(surfaces.Translations), host.GetOptions{})
	if err != nil {
		t.Fatalf("Registry(Translations): %v", err)
	}
	if idx := idxRaw.Value().(*surfaces.TranslationIndex); idx.Catalogs[PluginName]["en"].Value.Messages == nil {
		t.Fatalf("missing pi.sign-in en translations")
	}

	ownerID := w.MachineOwner()
	adaID, err := w.CreatePerson("Ada", things.ManualSource(), false)
	if err != nil {
		t.Fatalf("CreatePerson Ada: %v", err)
	}
	boID, err := w.CreatePerson("Bo", things.ManualSource(), false)
	if err != nil {
		t.Fatalf("CreatePerson Bo: %v", err)
	}

	signInsRef, err := h.Get(ctx, signin.SignIns, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("get SignIns: %v", err)
	}
	defer signInsRef.Release()
	client := signin.NewSignInsClient(signInsRef)

	issue := func(person, name, provider, label string) signin.IssuedSignIn {
		issued, err := client.Issue(ctx, person, name, provider, person, label, signin.KindBrowser)
		if err != nil {
			t.Fatalf("Issue(%s, %s): %v", person, label, err)
		}
		return issued
	}

	// Issue 52 sign-ins for Ada to verify 50-per-page pagination & ordering.
	var adaSignIns []signin.IssuedSignIn
	for i := range 52 {
		advanceClock(1_000_000 + int64(i)*10)
		prov := "owner"
		if i == 0 {
			prov = "removed-provider"
		}
		adaSignIns = append(adaSignIns, issue(adaID, "Ada", prov, fmt.Sprintf("b%d", i)))
	}
	boSignIn := issue(boID, "Bo", "owner", "desk")
	_ = issue(ownerID, "Owner", "owner", "owner-browser")

	// Non-person principals refused on MySignIns.
	for _, p := range []data.Principal{base.WorkerPrincipal("s1"), base.ServerPrincipalValue} {
		if _, err := h.Root(func(rctx host.Ctx) (any, error) {
			return rctx.Get(MySignIns, delta.NewJsonObject(0), host.GetOptions{})
		}, ctx, host.RootOptions{Principal: p}); err == nil {
			t.Fatalf("expected MySignIns refusal for principal %v", p)
		}
	}

	// Ada reads MySignIns: page 1 has 50 items (b51..b2) with moreAfter=true, more loads all 52;
	// revoking Bo's returns false; revoking Ada's b1 returns true and closes link.
	adaPrincipal := base.PersonPrincipal(base.PersonId(adaID), "Ada", adaSignIns[0].SignIn)
	if _, err := h.Root(func(rctx host.Ctx) (any, error) {
		mine, err := rctx.Get(MySignIns, delta.NewJsonObject(0), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		defer mine.Release()

		w, err := mine.Member("list").Watch(rctx)
		if err != nil {
			return nil, err
		}
		defer func() { _, _ = w.Stop() }()
		w.Start(func(_ context.Context, _ chord.WatchCall[delta.JsonValue]) error { return nil })

		waitRows := func(wantLen int) (*delta.JsonObject, error) {
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				v, _ := mine.Member("list").Value()
				if obj, _ := v.(*delta.JsonObject); obj != nil {
					if arr, _ := obj.Value("rows").([]any); len(arr) == wantLen {
						return obj, nil
					}
				}
				time.Sleep(10 * time.Millisecond)
			}
			return nil, fmt.Errorf("timed out waiting for %d rows", wantLen)
		}

		p1, err := waitRows(50)
		if err != nil {
			return nil, err
		}
		if ma, _ := p1.Value("moreAfter").(bool); !ma {
			return nil, fmt.Errorf("page 1 moreAfter = false, want true")
		}
		rows1 := p1.Value("rows").([]any)
		if first := rows1[0].(*delta.JsonObject); jsonStr(first, "label") != "b51" || first.Value("via") == nil {
			return nil, fmt.Errorf("first row unexpected: %v", first)
		}
		if first := rows1[0].(*delta.JsonObject); first.Value("subject") != nil || first.Value("principal") != nil {
			return nil, fmt.Errorf("MySignIn leaked subject/principal: %v", first)
		}

		if _, err := mine.Call("more", nil, rctx); err != nil {
			return nil, err
		}
		p2, err := waitRows(52)
		if err != nil {
			return nil, err
		}
		if ma, _ := p2.Value("moreAfter").(bool); ma {
			return nil, fmt.Errorf("page 2 moreAfter = true, want false")
		}
		rows2 := p2.Value("rows").([]any)
		if last := rows2[51].(*delta.JsonObject); jsonStr(last, "label") != "b0" || last.Value("via") != nil {
			return nil, fmt.Errorf("last row (removed provider) unexpected: %v", last)
		}

		// Cannot revoke Bo's sign-in.
		revForeign, err := mine.Call("revoke", delta.JsonObjectOf("signIn", string(boSignIn.SignIn)), rctx)
		if err != nil || revForeign != false {
			return nil, fmt.Errorf("revoke foreign = (%v, %v)", revForeign, err)
		}
		// Can revoke own sign-in b1.
		revOwn, err := mine.Call("revoke", delta.JsonObjectOf("signIn", string(adaSignIns[1].SignIn)), rctx)
		if err != nil || revOwn != true {
			return nil, fmt.Errorf("revoke own = (%v, %v)", revOwn, err)
		}
		if _, err := waitRows(51); err != nil {
			return nil, err
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: adaPrincipal}); err != nil {
		t.Fatalf("Root(Ada MySignIns): %v", err)
	}

	closedMu.Lock()
	hasClosed := slices.Contains(closedIDs, adaSignIns[1].SignIn)
	closedMu.Unlock()
	if !hasClosed {
		t.Fatalf("expected CloseLinks to be called for revoked sign-in")
	}

	// Non-owner denied on PeopleSignIns.
	if _, err := h.Root(func(rctx host.Ctx) (any, error) {
		return rctx.Get(PeopleSignIns, delta.NewJsonObject(0), host.GetOptions{})
	}, ctx, host.RootOptions{Principal: adaPrincipal}); err == nil {
		t.Fatalf("expected PeopleSignIns denial for non-owner")
	}

	// Owner sees counts for Ada (51), Bo (1), Owner (1), cannot endSignIns(owner), can endSignIns(bo).
	ownerPrincipal := base.PersonPrincipal(base.PersonId(ownerID), "Owner", "")
	if _, err := h.Root(func(rctx host.Ctx) (any, error) {
		people, err := rctx.Get(PeopleSignIns, delta.NewJsonObject(0), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		defer people.Release()

		w, err := people.Member("people").Watch(rctx)
		if err != nil {
			return nil, err
		}
		defer func() { _, _ = w.Stop() }()
		w.Start(func(_ context.Context, _ chord.WatchCall[delta.JsonValue]) error { return nil })

		var arr []any
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			v, _ := people.Member("people").Value()
			if a, _ := v.([]any); len(a) == 3 {
				arr = a
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if len(arr) != 3 {
			return nil, fmt.Errorf("expected 3 people rows, got %d", len(arr))
		}

		// Refuses endSignIns on owner.
		if _, err := people.Call("endSignIns", delta.JsonObjectOf("person", ownerID), rctx); err == nil {
			return nil, fmt.Errorf("expected invalid error when ending owner's sign-ins")
		} else if _, isInvalid := data.IsChordErrorCode(err, data.CodeInvalid); !isInvalid {
			return nil, fmt.Errorf("unexpected error for owner endSignIns: %v", err)
		}

		// Ends Bo's sign-ins -> drops to 2 people rows.
		if _, err := people.Call("endSignIns", delta.JsonObjectOf("person", boID), rctx); err != nil {
			return nil, fmt.Errorf("endSignIns(Bo): %w", err)
		}
		deadline = time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			v, _ := people.Member("people").Value()
			if a, _ := v.([]any); len(a) == 2 {
				return nil, nil
			}
			time.Sleep(10 * time.Millisecond)
		}
		return nil, fmt.Errorf("expected 2 people rows after ending Bo's sign-ins")
	}, ctx, host.RootOptions{Principal: ownerPrincipal}); err != nil {
		t.Fatalf("Root(Owner PeopleSignIns): %v", err)
	}
}
