package chrome

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/preferences"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

// Mirrors apps/p4/plugins/chrome/test/locale-choice.test.ts:
// "shares the stored language with Chord's follower, for the same person only"

type chromeWorld struct {
	cs     *store.ChordStore
	host   host.Host
	mu     sync.Mutex
	errors []host.HostError
}

func openChromeWorld(t *testing.T, dbPath string) *chromeWorld {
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
	w := &chromeWorld{cs: cs}
	srvAddr := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:   &srvAddr,
		Principal: delta.JsonObjectOf("kind", "server"),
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
		{Name: preferences.PluginName, Facet: preferences.ServerFacet()},
	}, ctx)
	if err != nil || len(report.Failed) > 0 {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Load: err=%v failed=%+v", err, report.Failed)
	}
	return w
}

func (w *chromeWorld) close(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if err := w.host.Close(ctx); err != nil {
		t.Fatalf("host.Close: %v", err)
	}
	if err := w.cs.Close(ctx); err != nil {
		t.Fatalf("store.Close: %v", err)
	}
}

func (w *chromeWorld) hostErrors() []host.HostError {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]host.HostError, len(w.errors))
	copy(out, w.errors)
	return out
}

func waitPick(ref *host.Reference, want delta.JsonValue) error {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		v, err := ref.Member("pick").Value()
		if err == nil && v == want {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	v, err := ref.Member("pick").Value()
	return fmt.Errorf("timed out waiting for pick=%#v; got %#v (err=%v)", want, v, err)
}

func waitPref(ref *host.Reference, wantVal delta.JsonValue) error {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		v, err := ref.Member("current").Value()
		if err == nil {
			if obj, ok := v.(*delta.JsonObject); ok && obj != nil {
				if obj.Value("value") == wantVal {
					return nil
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	v, err := ref.Member("current").Value()
	return fmt.Errorf("timed out waiting for preference value=%#v; got %#v (err=%v)", wantVal, v, err)
}

func TestLocaleChoiceSharesStoredLanguagePerPersonAndPersists(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "chrome.sqlite")
	leo := delta.JsonObjectOf("kind", "person", "person", "leo", "name", "Leo")
	pat := delta.JsonObjectOf("kind", "person", "person", "pat", "name", "Pat")
	worker := delta.JsonObjectOf("kind", "worker", "session", "s1")

	pi := openChromeWorld(t, dbPath)

	_, err := pi.host.Root(func(leoCtx host.Ctx) (any, error) {
		choice, err := leoCtx.Get(surfaces.LocaleChoice, delta.NewJsonObject(0), host.GetOptions{})
		if err != nil {
			return nil, fmt.Errorf("Get LocaleChoice: %w", err)
		}
		mine, err := leoCtx.Get(preferences.MyPreferences, delta.JsonObjectOf("key", Language.Name), host.GetOptions{})
		if err != nil {
			return nil, fmt.Errorf("Get MyPreferences: %w", err)
		}
		if v, err := choice.Member("pick").Value(); err != nil || v != nil {
			return nil, fmt.Errorf("initial pick = %#v (err=%v), want nil", v, err)
		}
		if _, err := choice.Call("choose", "de", leoCtx); err != nil {
			return nil, fmt.Errorf("choose(de): %w", err)
		}
		if err := waitPref(mine, "de"); err != nil {
			return nil, err
		}
		if _, err := mine.Call("set", delta.JsonObjectOf("version", 1, "value", "en"), leoCtx); err != nil {
			return nil, fmt.Errorf("mine.set(en): %w", err)
		}
		if err := waitPick(choice, "en"); err != nil {
			return nil, err
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: leo})
	if err != nil {
		pi.close(t)
		t.Fatalf("leo Root: %v", err)
	}

	// Another person (Pat) still sees nil.
	_, err = pi.host.Root(func(patCtx host.Ctx) (any, error) {
		choice, err := patCtx.Get(surfaces.LocaleChoice, delta.NewJsonObject(0), host.GetOptions{})
		if err != nil {
			return nil, fmt.Errorf("pat Get LocaleChoice: %w", err)
		}
		if v, err := choice.Member("pick").Value(); err != nil || v != nil {
			return nil, fmt.Errorf("pat pick = %#v (err=%v), want nil", v, err)
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: pat})
	if err != nil {
		pi.close(t)
		t.Fatalf("pat Root: %v", err)
	}

	// Server principal sees nil.
	srvChoice, err := pi.host.Get(ctx, surfaces.LocaleChoice, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		pi.close(t)
		t.Fatalf("server Get LocaleChoice: %v", err)
	}
	if v, err := srvChoice.Member("pick").Value(); err != nil || v != nil {
		srvChoice.Release()
		pi.close(t)
		t.Fatalf("server pick = %#v (err=%v), want nil", v, err)
	}
	srvChoice.Release()

	// Worker principal calling choose is rejected with forbidden.
	_, err = pi.host.Root(func(wCtx host.Ctx) (any, error) {
		choice, err := wCtx.Get(surfaces.LocaleChoice, delta.NewJsonObject(0), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		return choice.Call("choose", "de", wCtx)
	}, ctx, host.RootOptions{Principal: worker})
	if _, ok := data.IsChordErrorCode(err, data.CodeForbidden); !ok {
		pi.close(t)
		t.Fatalf("worker choose err = %v, want forbidden", err)
	}

	if errs := pi.hostErrors(); len(errs) != 0 {
		pi.close(t)
		t.Fatalf("unexpected host errors: %+v", errs)
	}

	pi.close(t)

	// Restart on the same store: Leo's choice ("en") persists.
	restarted := openChromeWorld(t, dbPath)
	defer restarted.close(t)
	_, err = restarted.host.Root(func(leoCtx host.Ctx) (any, error) {
		choice, err := leoCtx.Get(surfaces.LocaleChoice, delta.NewJsonObject(0), host.GetOptions{})
		if err != nil {
			return nil, fmt.Errorf("restarted Get LocaleChoice: %w", err)
		}
		return nil, waitPick(choice, "en")
	}, ctx, host.RootOptions{Principal: leo})
	if err != nil {
		t.Fatalf("restarted leo Root: %v", err)
	}
}
