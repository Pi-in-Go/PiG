package home

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

func TestPluginAndContract(t *testing.T) {
	if PluginName != "pi.home" {
		t.Fatalf("PluginName = %q, want %q", PluginName, "pi.home")
	}
	if got := PluginID("default"); got != "pi.home.default" {
		t.Fatalf("PluginID(default) = %q, want %q", got, "pi.home.default")
	}
	if HomeApp != "pi.home.app" {
		t.Fatalf("HomeApp = %q, want %q", HomeApp, "pi.home.app")
	}
}

func TestMessagesCatalog(t *testing.T) {
	if len(Messages.Translations) == 0 {
		t.Fatal("expected at least one translation catalog")
	}
	own := Messages.Translations[0].Messages
	second := surfaces.Catalog{}
	for key := range own {
		text, err := Messages.T(key)
		if err != nil {
			t.Fatalf("Messages.T(%q): %v", key, err)
		}
		if len(text) == 0 || text == key {
			t.Fatalf("Messages.T(%q) = %q, want non-empty text distinct from key", key, text)
		}
		second[key] = "xx " + key
	}
	both, err := surfaces.DefineMessages(
		Messages.Namespace,
		surfaces.LocaleCatalog{Locale: "de", Catalog: second},
		surfaces.LocaleCatalog{Locale: "en", Catalog: own},
	)
	if err != nil {
		t.Fatalf("DefineMessages with override catalog: %v", err)
	}
	for key := range own {
		text, err := both.T(key)
		if err != nil {
			t.Fatalf("both.T(%q): %v", key, err)
		}
		if want := "xx " + key; text != want {
			t.Fatalf("both.T(%q) = %q, want %q", key, text, want)
		}
	}
	msg := Message(MsgApp)
	if msg.Namespace != PluginName || msg.Key != MsgApp || len(msg.Params) != 0 {
		t.Fatalf("Message(MsgApp) = %+v", msg)
	}
}

type testHomeHost struct {
	cs     *store.ChordStore
	host   host.Host
	mu     sync.Mutex
	errors []host.HostError
}

func openHomeHost(t *testing.T, dbPath string, facets []host.HostFacet) *testHomeHost {
	t.Helper()
	ctx := context.Background()
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(dbPath, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
	cs, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	th := &testHomeHost{cs: cs}
	srvAddr := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:   &srvAddr,
		Principal: delta.JsonObjectOf("kind", "server"),
		Store:     cs,
		OnError: func(e host.HostError) {
			th.mu.Lock()
			th.errors = append(th.errors, e)
			th.mu.Unlock()
		},
	})
	if err != nil {
		_ = cs.Close(ctx)
		t.Fatalf("CreateHost: %v", err)
	}
	th.host = h
	report, err := h.Load(facets, ctx)
	if err != nil || len(report.Failed) > 0 {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Load: err=%v failed=%+v", err, report.Failed)
	}
	return th
}

func (th *testHomeHost) close(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if err := th.host.Close(ctx); err != nil {
		t.Fatalf("host.Close: %v", err)
	}
	if err := th.cs.Close(ctx); err != nil {
		t.Fatalf("store.Close: %v", err)
	}
}

func (th *testHomeHost) hostErrors() []host.HostError {
	th.mu.Lock()
	defer th.mu.Unlock()
	out := make([]host.HostError, len(th.errors))
	copy(out, th.errors)
	return out
}

func waitUntil(t *testing.T, timeout time.Duration, pred func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if pred() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for condition")
}

// Mirrors apps/p4/plugins/home/test/server.test.ts:
// "makes the home app the install's default at its first start"
func TestServerFacetMakesHomeAppDefaultAtFirstStart(t *testing.T) {
	dir := t.TempDir()
	w, err := things.OpenWorld(filepath.Join(dir, "things.sqlite"), things.StoreConfig{})
	if err != nil {
		t.Fatalf("OpenWorld: %v", err)
	}
	defer func() { _ = w.Close() }()

	ownerCaller := things.PersonCaller(w.MachineOwner())

	th := openHomeHost(t, filepath.Join(dir, "chord.sqlite"), []host.HostFacet{
		{Name: PluginName, Facet: ServerFacet(NewWorldOfferer(w))},
	})
	defer th.close(t)

	// Parameterless local startup object is activated when acquired or on load.
	ctx := context.Background()
	ref, err := th.host.Get(ctx, defaultStartupContract, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("host.Get(%s): %v", DefaultObjectName, err)
	}
	defer ref.Release()

	waitUntil(t, 3*time.Second, func() bool {
		app, err := w.DefaultApp(ownerCaller)
		return err == nil && app == HomeApp
	})

	app, err := w.DefaultApp(ownerCaller)
	if err != nil {
		t.Fatalf("DefaultApp: %v", err)
	}
	if app != HomeApp {
		t.Fatalf("DefaultApp = %q, want %q", app, HomeApp)
	}
	if errs := th.hostErrors(); len(errs) != 0 {
		t.Fatalf("unexpected host errors: %+v", errs)
	}
}

// Mirrors apps/p4/plugins/home/test/server.test.ts:
// "starts on a Pi whose owner chose a default before the plugin's first start, the choice kept"
func TestServerFacetPreservesExistingOwnerChoice(t *testing.T) {
	dir := t.TempDir()
	thingsDB := filepath.Join(dir, "things.sqlite")

	// A Pi without the home plugin, where the owner chose a default.
	before, err := things.OpenWorld(thingsDB, things.StoreConfig{})
	if err != nil {
		t.Fatalf("OpenWorld(before): %v", err)
	}
	ownerCaller := things.PersonCaller(before.MachineOwner())
	if err := before.SetDefaultApp(ownerCaller, "test.launcher"); err != nil {
		t.Fatalf("SetDefaultApp: %v", err)
	}
	if err := before.Close(); err != nil {
		t.Fatalf("before.Close: %v", err)
	}

	// Reopen on the same store with the home plugin starting for the first time.
	after, err := things.OpenWorld(thingsDB, things.StoreConfig{})
	if err != nil {
		t.Fatalf("OpenWorld(after): %v", err)
	}
	defer func() { _ = after.Close() }()

	offerer := NewWorldOfferer(after)
	var called sync.WaitGroup
	called.Add(1)
	var once sync.Once
	wrapped := DefaultAppOffererFunc(func(ctx context.Context, app string) error {
		err := offerer.OfferDefaultApp(ctx, app)
		once.Do(func() { called.Done() })
		return err
	})

	th := openHomeHost(t, filepath.Join(dir, "chord.sqlite"), []host.HostFacet{
		{Name: PluginName, Facet: ServerFacet(wrapped)},
	})
	defer th.close(t)

	ctx := context.Background()
	ref, err := th.host.Get(ctx, defaultStartupContract, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("host.Get(%s): %v", DefaultObjectName, err)
	}
	defer ref.Release()

	done := make(chan struct{})
	go func() {
		called.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for home startup offer pass")
	}

	got, err := after.DefaultApp(ownerCaller)
	if err != nil {
		t.Fatalf("DefaultApp: %v", err)
	}
	if got != "test.launcher" {
		t.Fatalf("DefaultApp = %q, want %q (owner choice kept)", got, "test.launcher")
	}
	if errs := th.hostErrors(); len(errs) != 0 {
		t.Fatalf("unexpected host errors: %+v", errs)
	}
}

func TestServerFacetViaChordThingsContract(t *testing.T) {
	dir := t.TempDir()
	var mu sync.Mutex
	var offered string

	thingsStub := host.DefineFacet(func(h host.FacetHost, _ host.FacetSelf) error {
		return h.Serve(
			ThingsContract,
			func(_ *delta.JsonObject, _ host.Self) (contracts.MembersImplementation, error) {
				return contracts.MembersImplementation{
					Methods: map[string]contracts.MethodFunction{
						"offerDefaultApp": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
							obj, _ := args.(*delta.JsonObject)
							app, _ := obj.Value("app").(string)
							mu.Lock()
							if offered == "" {
								offered = app
							}
							mu.Unlock()
							return nil, nil
						},
					},
				}, nil
			},
			host.ServeOptions{},
		)
	})

	th := openHomeHost(t, filepath.Join(dir, "chord.sqlite"), []host.HostFacet{
		{Name: "p4.things", Facet: thingsStub},
		{Name: PluginName, Facet: ServerFacet(nil)},
	})
	defer th.close(t)

	ctx := context.Background()
	ref, err := th.host.Get(ctx, defaultStartupContract, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("host.Get: %v", err)
	}
	defer ref.Release()

	waitUntil(t, 3*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return offered == HomeApp
	})
	if errs := th.hostErrors(); len(errs) != 0 {
		t.Fatalf("unexpected host errors: %+v", errs)
	}

	// Verify WorldOfferer rejects nil world cleanly.
	if err := NewWorldOfferer(nil).OfferDefaultApp(ctx, HomeApp); err == nil {
		t.Fatal("expected error for nil WorldOfferer")
	}
	var _ data.Principal = delta.JsonObjectOf("kind", "server")
}
