package roamsecrets

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

// memoryCustodian simulates a second vault backend (distinct from FileVaultBackend)
// for testing vault migration without consulting the source key during preparation.
type memoryCustodian struct {
	kind string
	mu   sync.Mutex
	keys map[string][]byte
	fps  map[string]string
}

func newMemoryCustodian(kind string) *memoryCustodian {
	return &memoryCustodian{
		kind: kind,
		keys: make(map[string][]byte),
		fps:  make(map[string]string),
	}
}

func (m *memoryCustodian) Kind() string { return m.kind }

func (m *memoryCustodian) ProvisionKey(_ context.Context, vault string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if fp, ok := m.fps[vault]; ok {
		return fp, nil
	}
	key := make([]byte, SecretKeyBytes)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return "", err
	}
	sum := sha256.Sum256(key)
	fp := hex.EncodeToString(sum[:])
	m.keys[vault] = key
	m.fps[vault] = fp
	return fp, nil
}

func (m *memoryCustodian) LoadKey(_ context.Context, vault, fingerprint string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k, ok := m.keys[vault]
	if !ok || m.fps[vault] != fingerprint {
		return nil, SecretError(ErrKeyMissing)
	}
	out := make([]byte, len(k))
	copy(out, k)
	return out, nil
}

// Ports apps/p4/plugins/secrets/test/server.test.ts and vault-migration.test.ts.
func TestSecretsServerAndVaultMigration(t *testing.T) {
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatalf("mkdir dataDir: %v", err)
	}
	dbPath := filepath.Join(dir, "chord.sqlite")
	ctx := context.Background()

	db, err := chordsqlitenode.OpenNodeSqliteDatabase(dbPath, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
	cs, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	var mu sync.Mutex
	vaultKinds := map[string]string{"vault-1": FileVaultKind.Name}
	nextVaultSeq := 1
	memBackend := newMemoryCustodian("pi.secrets.memory")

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

	coreFacet := host.DefineFacet(func(fh host.FacetHost, self host.FacetSelf) error {
		if err := fh.Serve(
			base.EraseRegistry(base.ServerRuntimeRegistry),
			registries.RegistryProvider[*base.ServerRuntime, *base.ServerRuntime]{
				Compose: func(tb registries.RegistryTable[*base.ServerRuntime], _ registries.ComposeContext) (*base.ServerRuntime, error) {
					if len(tb) == 0 {
						return &base.ServerRuntime{Host: h, DataDir: dataDir}, nil
					}
					return tb[0].Value, nil
				},
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		return self.Contribute(base.EraseRegistry(base.ServerRuntimeRegistry), &base.ServerRuntime{Host: h, DataDir: dataDir})
	})

	secretsFacet := host.DefineFacet(func(fh host.FacetHost, self host.FacetSelf) error {
		return ServeServerFacet(fh, self, ServerFacetOptions{
			DataDir:     func() string { return dataDir },
			FileVaultID: func() string { return "vault-1" },
			ExtraBackends: []VaultBackend{
				memBackend,
			},
			ThingKindOf: func(_ context.Context, vault string) (string, bool, error) {
				mu.Lock()
				defer mu.Unlock()
				k, ok := vaultKinds[vault]
				return k, ok, nil
			},
			MakeVaultThing: func(_ context.Context, kind, _, _ string, _ any) (string, error) {
				mu.Lock()
				defer mu.Unlock()
				nextVaultSeq++
				id := "vault-" + string(rune('0'+nextVaultSeq))
				vaultKinds[id] = kind
				return id, nil
			},
		})
	})

	report, err := h.Load([]host.HostFacet{
		{Name: "p4.server", Facet: coreFacet},
		{Name: PluginName, Facet: secretsFacet},
	}, ctx)
	if err != nil || len(report.Failed) > 0 {
		t.Fatalf("Load: err=%v failed=%+v", err, report.Failed)
	}

	// Provision seed vault via FileVaultProvisioner (idempotent on retry).
	provRef, err := h.Get(ctx, FileVaultProvisioner, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("get FileVaultProvisioner: %v", err)
	}
	defer provRef.Release()
	if _, err := provRef.Call("provision", delta.JsonObjectOf("vault", "vault-1"), ctx); err != nil {
		t.Fatalf("provision seed vault: %v", err)
	}
	if _, err := provRef.Call("provision", delta.JsonObjectOf("vault", "vault-1"), ctx); err != nil {
		t.Fatalf("re-provision seed vault: %v", err)
	}

	secRef, err := h.Get(ctx, Secrets, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("get Secrets: %v", err)
	}
	defer secRef.Release()

	payload := []byte{1, 3, 5, 7, 9}
	tokRaw, err := secRef.Call("put", delta.JsonObjectOf("thing", "thing-1", "value", payload), ctx)
	if err != nil {
		t.Fatalf("Secrets.put: %v", err)
	}
	token := tokRaw.(string)

	gotRaw, err := secRef.Call("get", delta.JsonObjectOf("thing", "thing-1", "token", token), ctx)
	if err != nil {
		t.Fatalf("Secrets.get: %v", err)
	}
	if gotBytes := bytesFromJSON(gotRaw); !bytes.Equal(gotBytes, payload) {
		t.Fatalf("Secrets.get = %v, want %v", gotBytes, payload)
	}

	// Access denied for wrong thing.
	if _, err := secRef.Call("get", delta.JsonObjectOf("thing", "thing-other", "token", token), ctx); err == nil {
		t.Fatalf("expected access-denied for wrong thing")
	} else if pe, ok := err.(*data.PluginError); !ok || pe.Code != PluginID("access-denied") {
		t.Fatalf("wrong thing error = %v", err)
	}

	// Replace value.
	updated := []byte{2, 4, 6}
	if _, err := secRef.Call("replace", delta.JsonObjectOf("thing", "thing-1", "token", token, "value", updated), ctx); err != nil {
		t.Fatalf("Secrets.replace: %v", err)
	}
	got2, err := secRef.Call("get", delta.JsonObjectOf("thing", "thing-1", "token", token), ctx)
	if err != nil || !bytes.Equal(bytesFromJSON(got2), updated) {
		t.Fatalf("Secrets.get after replace = (%v, %v)", got2, err)
	}

	// Hide source file vault key during preparation: prepare must succeed without consulting source key!
	keyPath := secrets.FileVaultKeyPath(dataDir, "vault-1")
	if err := os.Rename(keyPath, keyPath+".retained"); err != nil {
		t.Fatalf("rename source key: %v", err)
	}

	migRef, err := h.Get(ctx, VaultMigration, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("get VaultMigration: %v", err)
	}
	defer migRef.Release()

	prepRaw, err := migRef.Call("prepare", delta.JsonObjectOf(
		"kind", "pi.secrets.memory",
		"person", "owner-1",
		"name", "Secondary memory vault",
		"input", delta.NewJsonObject(0),
	), ctx)
	if err != nil {
		t.Fatalf("VaultMigration.prepare: %v", err)
	}
	prepSel, ok := vaultSelectionFromJSON(prepRaw.(*delta.JsonObject))
	if !ok || prepSel.ActiveMigration == nil || prepSel.ActiveMigration.Target == nil || prepSel.ActiveMigration.Target.Fingerprint == nil {
		t.Fatalf("unexpected prepare state: %+v", prepSel)
	}

	// Restore source key for switch & finish ciphertext move.
	if err := os.Rename(keyPath+".retained", keyPath); err != nil {
		t.Fatalf("restore source key: %v", err)
	}
	if _, err := migRef.Call("switchVault", delta.NewJsonObject(0), ctx); err != nil {
		t.Fatalf("VaultMigration.switchVault: %v", err)
	}
	if _, err := migRef.Call("finish", delta.NewJsonObject(0), ctx); err != nil {
		t.Fatalf("VaultMigration.finish: %v", err)
	}

	// After finish, delete source file key: secret is now encrypted under target memory vault!
	_ = os.Remove(keyPath)
	afterMig, err := secRef.Call("get", delta.JsonObjectOf("thing", "thing-1", "token", token), ctx)
	if err != nil || !bytes.Equal(bytesFromJSON(afterMig), updated) {
		t.Fatalf("Secrets.get after migration = (%v, %v)", afterMig, err)
	}

	// KeepOnly retires other tokens of thing-1.
	tok2Raw, err := secRef.Call("put", delta.JsonObjectOf("thing", "thing-1", "value", []byte{9, 9}), ctx)
	if err != nil {
		t.Fatalf("Secrets.put 2: %v", err)
	}
	tok2 := tok2Raw.(string)
	if _, err := secRef.Call("keepOnly", delta.JsonObjectOf("thing", "thing-1", "token", tok2), ctx); err != nil {
		t.Fatalf("Secrets.keepOnly: %v", err)
	}
	if _, err := secRef.Call("get", delta.JsonObjectOf("thing", "thing-1", "token", token), ctx); err == nil {
		t.Fatalf("expected retired token to be inaccessible")
	}
}

func TestServeWebFacetTranslations(t *testing.T) {
	dir := t.TempDir()
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(filepath.Join(dir, "chord.sqlite"), chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	ctx := context.Background()
	cs, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	srvAddr := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:      &srvAddr,
		Principal:    base.ServerPrincipalValue,
		PrincipalKey: base.PrincipalKeyFunc,
		Store:        cs,
	})
	if err != nil {
		_ = cs.Close(ctx)
		t.Fatalf("CreateHost: %v", err)
	}
	defer func() {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
	}()

	webFacet := host.DefineFacet(func(fh host.FacetHost, self host.FacetSelf) error {
		if err := fh.Serve(
			base.EraseRegistry(surfaces.Translations),
			registries.RegistryProvider[[]surfaces.Translation, *surfaces.TranslationIndex]{
				Compose: surfaces.ComposeTranslations,
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		return ServeWebFacet(fh, self)
	})
	report, err := h.Load([]host.HostFacet{{Name: PluginName, Facet: webFacet}}, ctx)
	if err != nil || len(report.Failed) > 0 {
		t.Fatalf("Load: err=%v failed=%+v", err, report.Failed)
	}
	idxRaw, err := h.Registry(ctx, base.EraseRegistry(surfaces.Translations), host.GetOptions{})
	if err != nil {
		t.Fatalf("Registry(Translations): %v", err)
	}
	idx, _ := idxRaw.Value().(*surfaces.TranslationIndex)
	if idx == nil || idx.Catalogs[PluginName]["en"].Value.Messages == nil {
		t.Fatalf("missing pi.secrets en translations in %+v", idx)
	}
}
