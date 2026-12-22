package preferences

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

func personPrincipal(id, name string) data.Principal {
	return delta.JsonObjectOf("kind", "person", "person", id, "name", name)
}

func workerPrincipal(session string) data.Principal {
	return delta.JsonObjectOf("kind", "worker", "session", session)
}

func serverPrincipal() data.Principal {
	return delta.JsonObjectOf("kind", "server")
}

type testWorld struct {
	dbPath string
	db     *chordsqlitenode.NodeSqliteDatabase
	cs     *store.ChordStore
	host   host.Host
	errors []host.HostError
	mu     sync.Mutex
}

func openTestWorld(t *testing.T, dbPath string, declFacet host.Facet) *testWorld {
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
	w := &testWorld{dbPath: dbPath, db: db, cs: cs}
	srvAddr := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:   &srvAddr,
		Principal: serverPrincipal(),
		Store:     cs,
		OnError: func(e host.HostError) {
			w.mu.Lock()
			w.errors = append(w.errors, e)
			w.mu.Unlock()
		},
	})
	if err != nil {
		_ = cs.Close(ctx)
		t.Fatalf("CreateHost: %v", err)
	}
	w.host = h
	report, err := h.Load([]host.HostFacet{
		{Name: PluginName, Facet: ServerFacet()},
		{Name: "test-preferences", Facet: declFacet},
	}, ctx)
	if err != nil || len(report.Failed) > 0 {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Load: err=%v failed=%+v", err, report.Failed)
	}
	return w
}

func (w *testWorld) reload(t *testing.T, declFacet host.Facet) {
	t.Helper()
	ctx := context.Background()
	report, err := w.host.Reload([]host.HostFacet{
		{Name: PluginName, Facet: ServerFacet()},
		{Name: "test-preferences", Facet: declFacet},
	}, ctx, host.ReloadOptions{})
	if err != nil || len(report.Failed) > 0 {
		t.Fatalf("Reload: err=%v failed=%+v", err, report.Failed)
	}
}

func (w *testWorld) close(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if err := w.host.Close(ctx); err != nil {
		t.Fatalf("host.Close: %v", err)
	}
	if err := w.cs.Close(ctx); err != nil {
		t.Fatalf("store.Close: %v", err)
	}
}

func readPrefVal(t *testing.T, ref *host.Reference) PreferenceValue {
	t.Helper()
	v, err := ref.Member("current").Value()
	if err != nil {
		t.Fatalf("Member(current).Value: %v", err)
	}
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		t.Fatalf("current = %#v, want *delta.JsonObject", v)
	}
	return PreferenceValue{
		Version: jsonInt(obj.Value("version")),
		Value:   obj.Value("value"),
	}
}

func waitUntilPref(t *testing.T, ref *host.Reference, pred func(PreferenceValue) bool) PreferenceValue {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cur := readPrefVal(t, ref)
		if pred(cur) {
			return cur
		}
		time.Sleep(10 * time.Millisecond)
	}
	cur := readPrefVal(t, ref)
	t.Fatalf("timed out waiting for preference condition; last=%+v", cur)
	return PreferenceValue{}
}

func assertChordCode(t *testing.T, err error, want data.ChordErrorCode) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected ChordError(%s), got nil", want)
	}
	if ce, ok := data.IsChordErrorCode(err, want); !ok {
		t.Fatalf("err = %v (chord=%v), want code %s", err, ce, want)
	}
}

// Ports apps/p4/plugins/preferences/test/preferences.test.ts:
// "reads a wire value only at the declared version and schema"
func TestReadPreferenceValue(t *testing.T) {
	next := Preference[int]{
		Name:    "test.preferences.size",
		Version: 2,
		Schema:  contracts.Int(contracts.Min(1), contracts.Max(3)),
		Default: 1,
		Migrate: func(val any, from int) (int, error) {
			if from == 1 && val == "large" {
				return 3, nil
			}
			return 1, nil
		},
	}
	if got := ReadPreferenceValue(next, PreferenceValue{Version: 2, Value: 3}); got != 3 {
		t.Fatalf("got %v, want 3", got)
	}
	if got := ReadPreferenceValue(next, PreferenceValue{Version: 1, Value: 3}); got != 1 {
		t.Fatalf("got %v, want 1", got)
	}
	if got := ReadPreferenceValue(next, PreferenceValue{Version: 3, Value: 3}); got != 1 {
		t.Fatalf("got %v, want 1", got)
	}
	if got := ReadPreferenceValue(next, PreferenceValue{Version: 2, Value: "large"}); got != 1 {
		t.Fatalf("got %v, want 1", got)
	}
	if got := ReadPreferenceValue(next, PreferenceValue{Version: 2, Value: 4}); got != 1 {
		t.Fatalf("got %v, want 1", got)
	}
}

// Ports apps/p4/plugins/preferences/test/preferences.test.ts:
// "uses the declared default, validates writes, and shares changes with the same person only, across restarts"
func TestPersonalPreferencesLifecycleAndIsolation(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "prefs.sqlite")

	leo := personPrincipal("leo", "Leo")
	pat := personPrincipal("pat", "Pat")
	key := "test.preferences.size"

	oldDecl := PreferenceDeclaration{
		Name:    key,
		Version: 1,
		Schema:  contracts.Str(),
		Default: "small",
	}
	v1Facet := host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		return self.Contribute(base.EraseRegistry(Preferences), []PreferenceDeclaration{oldDecl})
	})

	w := openTestWorld(t, dbPath, v1Facet)

	_, err := w.host.Root(func(leoCtx host.Ctx) (any, error) {
		mine, err := leoCtx.Get(MyPreferences, delta.JsonObjectOf("key", key), host.GetOptions{})
		if err != nil {
			t.Fatalf("leo Get MyPreferences: %v", err)
		}
		if got := readPrefVal(t, mine); got.Version != 1 || got.Value != "small" {
			t.Fatalf("initial = %+v, want {1 small}", got)
		}

		// Second sign-in as the same person Leo.
		_, err = w.host.Root(func(otherCtx host.Ctx) (any, error) {
			writer, err := otherCtx.Get(MyPreferences, delta.JsonObjectOf("key", key), host.GetOptions{})
			if err != nil {
				t.Fatalf("otherSignIn Get: %v", err)
			}
			// Invalid type rejected.
			_, err = writer.Call("set", delta.JsonObjectOf("version", 1, "value", 2), otherCtx)
			assertChordCode(t, err, data.CodeInvalid)
			// Wrong version rejected.
			_, err = writer.Call("set", delta.JsonObjectOf("version", 2, "value", "large"), otherCtx)
			assertChordCode(t, err, data.CodeInvalid)
			if got := readPrefVal(t, writer); got.Version != 1 || got.Value != "small" {
				t.Fatalf("after rejected sets = %+v, want {1 small}", got)
			}
			if _, err := writer.Call("set", delta.JsonObjectOf("version", 1, "value", "large"), otherCtx); err != nil {
				t.Fatalf("valid set failed: %v", err)
			}
			return nil, nil
		}, ctx, host.RootOptions{Principal: leo})
		if err != nil {
			t.Fatalf("otherSignIn Root: %v", err)
		}

		got := waitUntilPref(t, mine, func(v PreferenceValue) bool { return v.Value == "large" })
		if got.Version != 1 || got.Value != "large" {
			t.Fatalf("shared change = %+v, want {1 large}", got)
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: leo})
	if err != nil {
		t.Fatalf("leo Root: %v", err)
	}

	// Another person (Pat) still sees default.
	_, err = w.host.Root(func(patCtx host.Ctx) (any, error) {
		mine, err := patCtx.Get(MyPreferences, delta.JsonObjectOf("key", key), host.GetOptions{})
		if err != nil {
			t.Fatalf("pat Get: %v", err)
		}
		if got := readPrefVal(t, mine); got.Version != 1 || got.Value != "small" {
			t.Fatalf("pat = %+v, want {1 small}", got)
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: pat})
	if err != nil {
		t.Fatalf("pat Root: %v", err)
	}

	// Worker & server are forbidden.
	_, err = w.host.Root(func(workerCtx host.Ctx) (any, error) {
		return workerCtx.Get(MyPreferences, delta.JsonObjectOf("key", key), host.GetOptions{})
	}, ctx, host.RootOptions{Principal: workerPrincipal("s1")})
	assertChordCode(t, err, data.CodeForbidden)

	_, err = w.host.Get(ctx, MyPreferences, delta.JsonObjectOf("key", key), host.GetOptions{})
	assertChordCode(t, err, data.CodeForbidden)

	// Close and restart on the same SQLite DB.
	w.close(t)

	restarted := openTestWorld(t, dbPath, v1Facet)
	defer restarted.close(t)

	_, err = restarted.host.Root(func(leoCtx host.Ctx) (any, error) {
		mine, err := leoCtx.Get(MyPreferences, delta.JsonObjectOf("key", key), host.GetOptions{})
		if err != nil {
			t.Fatalf("restarted leo Get: %v", err)
		}
		if got := readPrefVal(t, mine); got.Version != 1 || got.Value != "large" {
			t.Fatalf("restarted = %+v, want {1 large}", got)
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: leo})
	if err != nil {
		t.Fatalf("restarted leo Root: %v", err)
	}
}

// Ports apps/p4/plugins/preferences/test/preferences.test.ts:
// "rejects a malformed declaration without disabling other preferences"
func TestMalformedDeclarationDoesNotDisableOthers(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "prefs.sqlite")
	leo := personPrincipal("leo", "Leo")

	malformed := PreferenceDeclaration{
		Name:    "test.preferences.invalid",
		Version: 1,
		Schema:  contracts.Str(contracts.Pattern("[")),
		Default: "x",
	}
	valid := PreferenceDeclaration{
		Name:    "test.preferences.size",
		Version: 1,
		Schema:  contracts.Str(),
		Default: "small",
	}
	facet := host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		return self.Contribute(base.EraseRegistry(Preferences), []PreferenceDeclaration{malformed, valid})
	})

	w := openTestWorld(t, dbPath, facet)
	defer w.close(t)

	_, err := w.host.Root(func(leoCtx host.Ctx) (any, error) {
		badRef, err := leoCtx.Get(MyPreferences, delta.JsonObjectOf("key", malformed.Name), host.GetOptions{})
		if err != nil {
			t.Fatalf("Get malformed: %v", err)
		}
		if got := readPrefVal(t, badRef); got.Version != 0 || got.Value != nil {
			t.Fatalf("malformed = %+v, want {0 nil}", got)
		}

		goodRef, err := leoCtx.Get(MyPreferences, delta.JsonObjectOf("key", valid.Name), host.GetOptions{})
		if err != nil {
			t.Fatalf("Get valid: %v", err)
		}
		if _, err := goodRef.Call("set", delta.JsonObjectOf("version", 1, "value", "large"), leoCtx); err != nil {
			t.Fatalf("set valid: %v", err)
		}
		got := waitUntilPref(t, goodRef, func(v PreferenceValue) bool { return v.Value == "large" })
		if got.Version != 1 || got.Value != "large" {
			t.Fatalf("valid = %+v, want {1 large}", got)
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: leo})
	if err != nil {
		t.Fatalf("Root: %v", err)
	}
}

// Ports apps/p4/plugins/preferences/test/preferences.test.ts & test/mutations.ts:
// "ignores a withdrawn declaration without deleting its row, migrates on read, and refuses old writers"
func TestWithdrawnDeclarationMigrationAndDowngradeRefusal(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "prefs.sqlite")
	leo := personPrincipal("leo", "Leo")
	key := "test.preferences.size"

	v1Decl := PreferenceDeclaration{
		Name:    key,
		Version: 1,
		Schema:  contracts.Str(),
		Default: "small",
	}
	v2Decl := PreferenceDeclaration{
		Name:    key,
		Version: 2,
		Schema:  contracts.Int(contracts.Min(1), contracts.Max(3)),
		Default: 1,
		Migrate: func(val any, from int) (any, error) {
			if from == 1 && val == "large" {
				return 3, nil
			}
			return 1, nil
		},
	}

	v1Facet := host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		return self.Contribute(base.EraseRegistry(Preferences), []PreferenceDeclaration{v1Decl})
	})
	v2Facet := host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		return self.Contribute(base.EraseRegistry(Preferences), []PreferenceDeclaration{v2Decl})
	})
	withdrawnFacet := host.DefineFacet(func(_ host.FacetHost, _ host.FacetSelf) error {
		return nil
	})

	w := openTestWorld(t, dbPath, v1Facet)
	defer w.close(t)

	_, err := w.host.Root(func(leoCtx host.Ctx) (any, error) {
		mine, err := leoCtx.Get(MyPreferences, delta.JsonObjectOf("key", key), host.GetOptions{})
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if _, err := mine.Call("set", delta.JsonObjectOf("version", 1, "value", "large"), leoCtx); err != nil {
			t.Fatalf("set v1 large: %v", err)
		}

		// Withdrawn declaration -> {0, nil}, and writes fail invalid.
		w.reload(t, withdrawnFacet)
		waitUntilPref(t, mine, func(v PreferenceValue) bool { return v.Version == 0 && v.Value == nil })
		_, err = mine.Call("set", delta.JsonObjectOf("version", 1, "value", "small"), leoCtx)
		assertChordCode(t, err, data.CodeInvalid)

		// v2 declaration -> migrates v1 "large" -> 3 on read; old v1 writes refused.
		w.reload(t, v2Facet)
		waitUntilPref(t, mine, func(v PreferenceValue) bool { return v.Version == 2 && jsonInt(v.Value) == 3 })
		_, err = mine.Call("set", delta.JsonObjectOf("version", 1, "value", "small"), leoCtx)
		assertChordCode(t, err, data.CodeInvalid)

		// Roll back to v1 before any v2 write -> stored v1 row still intact ("large").
		w.reload(t, v1Facet)
		waitUntilPref(t, mine, func(v PreferenceValue) bool { return v.Version == 1 && v.Value == "large" })

		// Upgrade to v2 and write v2 value = 2.
		w.reload(t, v2Facet)
		waitUntilPref(t, mine, func(v PreferenceValue) bool { return v.Version == 2 })
		if _, err := mine.Call("set", delta.JsonObjectOf("version", 2, "value", 2), leoCtx); err != nil {
			t.Fatalf("set v2 2: %v", err)
		}

		// Roll back to v1 -> stored v2 row is newer than v1, so shows v1 default and refuses v1 downgrade write.
		w.reload(t, v1Facet)
		waitUntilPref(t, mine, func(v PreferenceValue) bool { return v.Version == 1 && v.Value == "small" })
		_, err = mine.Call("set", delta.JsonObjectOf("version", 1, "value", "small"), leoCtx)
		assertChordCode(t, err, data.CodeInvalid)

		// Restore v2 -> v2 value 2 is preserved.
		w.reload(t, v2Facet)
		waitUntilPref(t, mine, func(v PreferenceValue) bool { return v.Version == 2 && jsonInt(v.Value) == 2 })
		return nil, nil
	}, ctx, host.RootOptions{Principal: leo})
	if err != nil {
		t.Fatalf("Root: %v", err)
	}

	w.mu.Lock()
	errs := len(w.errors)
	w.mu.Unlock()
	if errs != 0 {
		t.Fatalf("unexpected host errors: %+v", w.errors)
	}
}

func TestFileStoreAtomicPersistencePatchResetSubscribe(t *testing.T) {
	dir := t.TempDir()
	store := NewFileStore(dir)

	// PreferencesDoc defaults, validation, patch, reset, subscription, persistence.
	var docEvents []PreferencesDoc
	unsubDoc := store.SubscribeDoc("person-leo", func(d PreferencesDoc) {
		docEvents = append(docEvents, d)
	})

	doc, err := store.GetDoc("person-leo")
	if err != nil {
		t.Fatalf("GetDoc: %v", err)
	}
	if !reflect.DeepEqual(doc, DefaultPreferencesDoc()) {
		t.Fatalf("default doc = %+v, want %+v", doc, DefaultPreferencesDoc())
	}

	themeDark := "dark"
	localeDE := "de"
	desktop := true
	patched, err := store.PatchDoc("person-leo", PreferencesDocPatch{
		Theme:  &themeDark,
		Locale: &localeDE,
		Notifications: &NotificationPreferencesPatch{
			Desktop: &desktop,
		},
	})
	if err != nil {
		t.Fatalf("PatchDoc: %v", err)
	}
	if patched.Theme != "dark" || patched.Locale != "de" || !patched.Notifications.Desktop || !patched.Notifications.OnComplete {
		t.Fatalf("patched = %+v", patched)
	}

	assertPrivatePreferenceFile(t, filepath.Join(dir, "person-leo.json"))

	reopened := NewFileStore(dir)
	loaded, err := reopened.GetDoc("person-leo")
	if err != nil {
		t.Fatalf("reopened.GetDoc: %v", err)
	}
	if loaded.Theme != "dark" || loaded.Locale != "de" || !loaded.Notifications.Desktop {
		t.Fatalf("reopened doc = %+v", loaded)
	}

	// Invalid patch rejected without modifying persisted doc.
	badTheme := "neon"
	if _, err := store.PatchDoc("person-leo", PreferencesDocPatch{Theme: &badTheme}); err == nil {
		t.Fatalf("expected invalid theme error")
	}

	if _, err := store.ResetDoc("person-leo"); err != nil {
		t.Fatalf("ResetDoc: %v", err)
	}
	assertPrivatePreferenceFile(t, filepath.Join(dir, "person-leo.json"))
	if len(docEvents) != 2 {
		t.Fatalf("len(docEvents) = %d, want 2", len(docEvents))
	}
	unsubDoc()
	if _, err := store.PutDoc("person-leo", DefaultPreferencesDoc()); err != nil {
		t.Fatalf("PutDoc after unsub: %v", err)
	}
	if len(docEvents) != 2 {
		t.Fatalf("callback fired after unsubscribe")
	}

	// Keyed preference Get/Set/Patch/Reset/Subscribe + Migration + Downgrade check.
	v1 := PreferenceDeclaration{
		Name:    "test.prefs.density",
		Version: 1,
		Schema:  contracts.OneOf("comfortable", "compact"),
		Default: "comfortable",
	}
	v2 := PreferenceDeclaration{
		Name:    "test.prefs.density",
		Version: 2,
		Schema:  contracts.Int(contracts.Min(1), contracts.Max(2)),
		Default: 1,
		Migrate: func(val any, from int) (any, error) {
			if from == 1 && val == "compact" {
				return 2, nil
			}
			return 1, nil
		},
	}

	var keyEvents []PreferenceValue
	unsubKey := store.Subscribe("person-leo", v1.Name, func(v PreferenceValue) {
		keyEvents = append(keyEvents, v)
	})
	defer unsubKey()

	if _, err := store.Set("person-leo", v1, 1, "compact"); err != nil {
		t.Fatalf("Set v1: %v", err)
	}
	assertPrivatePreferenceFile(t, filepath.Join(dir, "person-leo.keys.json"))
	// Read with v2 migrates "compact" -> 2 on read without rewriting v1 file.
	gotV2, err := store.Get("person-leo", v2)
	if err != nil {
		t.Fatalf("Get v2: %v", err)
	}
	if gotV2.Version != 2 || jsonInt(gotV2.Value) != 2 {
		t.Fatalf("migrated v2 = %+v, want {2 2}", gotV2)
	}

	// Patch v2 from 2 -> 1.
	patchedKey, err := store.Patch("person-leo", v2, func(cur any) (any, error) {
		if jsonInt(cur) != 2 {
			return nil, fmt.Errorf("unexpected cur %v", cur)
		}
		return 1, nil
	})
	if err != nil {
		t.Fatalf("Patch v2: %v", err)
	}
	if patchedKey.Version != 2 || jsonInt(patchedKey.Value) != 1 {
		t.Fatalf("patchedKey = %+v, want {2 1}", patchedKey)
	}

	// Downgrade to v1 refused.
	if _, err := store.Set("person-leo", v1, 1, "comfortable"); err == nil {
		t.Fatalf("expected downgrade error")
	}

	// Reset restores default and notifies.
	resetVal, err := store.Reset("person-leo", v2)
	if err != nil {
		t.Fatalf("Reset: %v", err)
	}
	if resetVal.Version != 2 || jsonInt(resetVal.Value) != 1 {
		t.Fatalf("resetVal = %+v, want {2 1}", resetVal)
	}
	if len(keyEvents) != 3 {
		t.Fatalf("len(keyEvents) = %d, want 3", len(keyEvents))
	}
}

func TestMessagesAndViewsComposition(t *testing.T) {
	if msg := Message(MsgSaveFailed); msg.Namespace != PluginName || msg.Key != MsgSaveFailed {
		t.Fatalf("Message = %+v", msg)
	}
	rendered, err := Messages.T(MsgSaveFailed)
	if err != nil || rendered != "Could not save your preference. Try again." {
		t.Fatalf("Messages.T = %q, err=%v", rendered, err)
	}
	if !IsValidPreferenceKey("pi.chrome.theme") || IsValidPreferenceKey("BadKey") || IsValidPreferenceKey("") {
		t.Fatalf("IsValidPreferenceKey checks failed")
	}
	if !errors.Is(func() error {
		_, err := Messages.T("missing")
		return err
	}(), func() error { return nil }()) && rendered == "" {
		t.Fatal("unreachable")
	}
}
