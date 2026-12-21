package secrets

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

func openTestValueStore(t *testing.T, dbPath, writer string) (*host.Reference, func()) {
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
	srvAddr := contracts.Address{Kind: "server"}
	h, err := host.CreateHost(host.HostOptions{
		Address:   &srvAddr,
		Principal: data.Principal(delta.JsonObjectOf("kind", "server")),
		Store:     cs,
		OnError:   func(e host.HostError) { t.Errorf("host error: %s %v", e.Kind, e.Failure) },
	})
	if err != nil {
		_ = cs.Close(ctx)
		t.Fatalf("CreateHost: %v", err)
	}
	facet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return ServeEncryptedValueStore(fh)
	})
	report, err := h.Load([]host.HostFacet{{Name: PluginName, Facet: facet}}, ctx)
	if err != nil || len(report.Failed) > 0 {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Load: err=%v failed=%v", err, report.Failed)
	}
	ref, err := h.Get(ctx, EncryptedValueStore, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Get EncryptedValueStore: %v", err)
	}
	if _, err := ref.Call("beginWrites", delta.JsonObjectOf("writer", writer), ctx); err != nil {
		ref.Release()
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("beginWrites: %v", err)
	}
	return ref, func() {
		ref.Release()
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
	}
}

func makeValueRow(ref, tokenHash, thing, vault, keyRef, nonce, ct, tag, rev string) *delta.JsonObject {
	return delta.JsonObjectOf(
		"reference", ref,
		"tokenHash", tokenHash,
		"thing", thing,
		"vault", vault,
		"keyReference", keyRef,
		"nonce", nonce,
		"ciphertext", ct,
		"tag", tag,
		"revision", rev,
	)
}

func rowAssociation(row *delta.JsonObject) *delta.JsonObject {
	return delta.JsonObjectOf(
		"reference", jsonString(row, "reference"),
		"tokenHash", jsonString(row, "tokenHash"),
		"thing", jsonString(row, "thing"),
		"vault", jsonString(row, "vault"),
	)
}

func sameValueRow(a, b *delta.JsonObject) bool {
	if a == nil || b == nil {
		return false
	}
	for _, k := range []string{"reference", "tokenHash", "thing", "vault", "keyReference", "nonce", "ciphertext", "tag", "revision"} {
		if jsonString(a, k) != jsonString(b, k) {
			return false
		}
	}
	return true
}

// Ports apps/p4/plugins/secrets/test/encrypted-value-store.test.ts.
func TestEncryptedValueStore(t *testing.T) {
	ctx := context.Background()
	first := makeValueRow("reference", "token-hash", "thing", "vault", "key-1", "nonce-1", "ciphertext-1", "tag-1", "revision-1")
	second := makeValueRow("reference", "token-hash", "thing", "vault", "key-2", "nonce-2", "ciphertext-2", "tag-2", "revision-2")
	third := makeValueRow("reference", "token-hash", "thing", "vault", "key-3", "nonce-3", "ciphertext-3", "tag-3", "revision-3")

	t.Run("keeps one row scoped to its exact token, thing and vault", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "store.sqlite")
		values, cleanup := openTestValueStore(t, dbPath, "writer")
		defer cleanup()

		res, err := values.Call("insert", delta.JsonObjectOf("writer", "writer", "row", first), ctx)
		if err != nil || jsonString(res.(*delta.JsonObject), "kind") != "inserted" {
			t.Fatalf("insert 1 = (%v, %v), want inserted", res, err)
		}
		collisionRow := makeValueRow("reference", "token-hash", "thing", "vault", "key-1", "nonce-1", "ciphertext-1", "tag-1", "collision")
		res, err = values.Call("insert", delta.JsonObjectOf("writer", "writer", "row", collisionRow), ctx)
		if err != nil || jsonString(res.(*delta.JsonObject), "kind") != "collision" {
			t.Fatalf("insert collision = (%v, %v), want collision", res, err)
		}

		got, err := values.Call("read", rowAssociation(first), ctx)
		if err != nil || !sameValueRow(got.(*delta.JsonObject), first) {
			t.Fatalf("read = (%v, %v), want first", got, err)
		}

		for _, bad := range []*delta.JsonObject{
			delta.JsonObjectOf("reference", "reference", "tokenHash", "another-token-hash", "thing", "thing", "vault", "vault"),
			delta.JsonObjectOf("reference", "reference", "tokenHash", "token-hash", "thing", "another-thing", "vault", "vault"),
			delta.JsonObjectOf("reference", "reference", "tokenHash", "token-hash", "thing", "thing", "vault", "another-vault"),
		} {
			_, err := values.Call("read", bad, ctx)
			assertSecretError(t, err, ErrAccessDenied)
		}

		_, err = values.Call("remove", delta.JsonObjectOf("reference", "reference", "tokenHash", "another-token-hash", "thing", "thing", "vault", "vault"), ctx)
		assertSecretError(t, err, ErrAccessDenied)

		if _, err := values.Call("remove", rowAssociation(first), ctx); err != nil {
			t.Fatalf("remove 1: %v", err)
		}
		if _, err := values.Call("remove", rowAssociation(first), ctx); err != nil {
			t.Fatalf("remove 2 (idempotent): %v", err)
		}
		got, err = values.Call("read", rowAssociation(first), ctx)
		if err != nil || got != nil {
			t.Fatalf("read after remove = (%v, %v), want (nil, nil)", got, err)
		}

		// Writer fencing.
		if _, err := values.Call("beginWrites", delta.JsonObjectOf("writer", "next-writer"), ctx); err != nil {
			t.Fatalf("beginWrites next-writer: %v", err)
		}
		nextRow := makeValueRow("next-reference", "token-hash", "thing", "vault", "key-1", "nonce-1", "ciphertext-1", "tag-1", "revision-1")
		res, err = values.Call("insert", delta.JsonObjectOf("writer", "writer", "row", nextRow), ctx)
		if err != nil || jsonString(res.(*delta.JsonObject), "kind") != "changed" {
			t.Fatalf("stale writer insert = (%v, %v), want changed", res, err)
		}
		got, err = values.Call("read", rowAssociation(nextRow), ctx)
		if err != nil || got != nil {
			t.Fatalf("read after stale insert = (%v, %v), want nil", got, err)
		}
		res, err = values.Call("insert", delta.JsonObjectOf("writer", "next-writer", "row", nextRow), ctx)
		if err != nil || jsonString(res.(*delta.JsonObject), "kind") != "inserted" {
			t.Fatalf("next-writer insert = (%v, %v), want inserted", res, err)
		}
	})

	t.Run("accepts only one replacement for a revision and discards only the named provisional version", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "store.sqlite")
		values, cleanup := openTestValueStore(t, dbPath, "writer")
		defer cleanup()

		if _, err := values.Call("insert", delta.JsonObjectOf("writer", "writer", "row", first), ctx); err != nil {
			t.Fatalf("insert: %v", err)
		}

		var wg sync.WaitGroup
		errs := make([]error, 2)
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, errs[0] = values.Call("replace", delta.JsonObjectOf("row", second, "expectedRevision", "revision-1"), ctx)
		}()
		go func() {
			defer wg.Done()
			_, errs[1] = values.Call("replace", delta.JsonObjectOf("row", third, "expectedRevision", "revision-1"), ctx)
		}()
		wg.Wait()

		replaced, changed := 0, 0
		for _, err := range errs {
			if err == nil {
				replaced++
			} else if IsSecretError(err, ErrChanged) {
				changed++
			} else {
				t.Fatalf("unexpected replace error: %v", err)
			}
		}
		if replaced != 1 || changed != 1 {
			t.Fatalf("replaced=%d changed=%d, want 1 and 1", replaced, changed)
		}

		winnerRaw, err := values.Call("read", rowAssociation(first), ctx)
		if err != nil {
			t.Fatalf("read winner: %v", err)
		}
		winner := winnerRaw.(*delta.JsonObject)
		if !sameValueRow(winner, second) && !sameValueRow(winner, third) {
			t.Fatalf("winner did not match second or third: %v", winner)
		}

		wrongThing := makeValueRow("reference", "token-hash", "another-thing", "vault", "key-1", "nonce-1", "ciphertext-1", "tag-1", "revision-1")
		_, err = values.Call("replace", delta.JsonObjectOf("row", wrongThing), ctx)
		assertSecretError(t, err, ErrAccessDenied)

		if _, err := values.Call("replace", delta.JsonObjectOf("row", first), ctx); err != nil {
			t.Fatalf("unconditional replace: %v", err)
		}
		got, err := values.Call("read", rowAssociation(first), ctx)
		if err != nil || !sameValueRow(got.(*delta.JsonObject), first) {
			t.Fatalf("read after unconditional replace = (%v, %v)", got, err)
		}

		if _, err := values.Call("discard", delta.JsonObjectOf("reference", "reference", "revision", "revision-2"), ctx); err != nil {
			t.Fatalf("discard wrong revision: %v", err)
		}
		got, err = values.Call("read", rowAssociation(first), ctx)
		if err != nil || !sameValueRow(got.(*delta.JsonObject), first) {
			t.Fatalf("discard with wrong revision deleted row")
		}
		if _, err := values.Call("discard", delta.JsonObjectOf("reference", "reference", "revision", "revision-1"), ctx); err != nil {
			t.Fatalf("discard matching revision: %v", err)
		}
		got, err = values.Call("read", rowAssociation(first), ctx)
		if err != nil || got != nil {
			t.Fatalf("read after matching discard = (%v, %v), want nil", got, err)
		}

		missingRow := makeValueRow("missing-reference", "token-hash", "thing", "vault", "key-1", "nonce-1", "ciphertext-1", "tag-1", "revision-1")
		_, err = values.Call("replace", delta.JsonObjectOf("row", missingRow), ctx)
		assertSecretError(t, err, ErrItemMissing)
	})

	t.Run("keeps ciphertext across a process restart", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "store.sqlite")
		values1, cleanup1 := openTestValueStore(t, dbPath, "writer")
		if _, err := values1.Call("insert", delta.JsonObjectOf("writer", "writer", "row", first), ctx); err != nil {
			cleanup1()
			t.Fatalf("insert: %v", err)
		}
		cleanup1()

		values2, cleanup2 := openTestValueStore(t, dbPath, "writer")
		defer cleanup2()
		got, err := values2.Call("read", rowAssociation(first), ctx)
		if err != nil || !sameValueRow(got.(*delta.JsonObject), first) {
			t.Fatalf("read after restart = (%v, %v), want first", got, err)
		}
	})
}

// testCustodian is a controllable KeyCustodian for testing Secrets operations
// (rotation, forgotten key, short key, failing key, paused key delivery, key zeroing).
type testCustodian struct {
	mu            sync.Mutex
	calls         [][3]string
	issued        [][]byte
	versions      map[string]byte
	active        string
	activeBytes   int
	activeFailure error
	pauseStarted  chan struct{}
	pauseRelease  chan struct{}
}

func newTestCustodian() *testCustodian {
	return &testCustodian{
		versions: map[string]byte{
			"key-1": 1,
			"key-2": 2,
		},
		active:      "key-1",
		activeBytes: SecretKeyBytes,
	}
}

func (c *testCustodian) ActiveKey(_ context.Context, vault ThingID) (string, []byte, error) {
	c.mu.Lock()
	c.calls = append(c.calls, [3]string{"active", vault, ""})
	started := c.pauseStarted
	release := c.pauseRelease
	c.pauseStarted = nil
	c.pauseRelease = nil
	c.mu.Unlock()

	if started != nil {
		close(started)
		<-release
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.activeFailure != nil {
		return "", nil, c.activeFailure
	}
	fill, ok := c.versions[c.active]
	if !ok {
		return "", nil, data.NewPluginError(PluginID("key-missing"), "untrusted custodian diagnostic")
	}
	buf := bytes.Repeat([]byte{fill}, c.activeBytes)
	c.issued = append(c.issued, buf)
	return c.active, buf, nil
}

func (c *testCustodian) KeyByReference(_ context.Context, vault ThingID, keyRef string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, [3]string{"read", vault, keyRef})
	fill, ok := c.versions[keyRef]
	if !ok {
		return nil, data.NewPluginError(PluginID("key-missing"), "untrusted custodian diagnostic")
	}
	buf := bytes.Repeat([]byte{fill}, SecretKeyBytes)
	c.issued = append(c.issued, buf)
	return buf, nil
}

func (c *testCustodian) allIssuedCleared() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, buf := range c.issued {
		for _, b := range buf {
			if b != 0 {
				return false
			}
		}
	}
	return true
}

func (c *testCustodian) callCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.calls)
}

type secretsTestWorld struct {
	dataDir      string
	dbPath       string
	vault        ThingID
	custodian    *testCustodian
	chordStore   *store.ChordStore
	chordHost    host.Host
	secrets      *SecretsClient
	records      *host.Reference
	thingSecrets *host.Reference
	values       *host.Reference
	provisioner  *host.Reference
}

func (w *secretsTestWorld) close() {
	ctx := context.Background()
	if w.secrets != nil {
		w.secrets.Release()
	}
	if w.records != nil {
		w.records.Release()
	}
	if w.thingSecrets != nil {
		w.thingSecrets.Release()
	}
	if w.values != nil {
		w.values.Release()
	}
	if w.provisioner != nil {
		w.provisioner.Release()
	}
	if w.chordHost != nil {
		_ = w.chordHost.Close(ctx)
	}
	if w.chordStore != nil {
		_ = w.chordStore.Close(ctx)
	}
}

func openSecretsTestWorld(t *testing.T, dataDir, dbPath string, vault ThingID, cust KeyCustodian, checkOwner func(ThingID) error) *secretsTestWorld {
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
	srvAddr := contracts.Address{Kind: "server"}
	h, err := host.CreateHost(host.HostOptions{
		Address:   &srvAddr,
		Principal: data.Principal(delta.JsonObjectOf("kind", "server")),
		Store:     cs,
		OnError:   func(e host.HostError) { t.Errorf("host error: %s %v", e.Kind, e.Failure) },
	})
	if err != nil {
		_ = cs.Close(ctx)
		t.Fatalf("CreateHost: %v", err)
	}
	facet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		if err := ServeLocalSecretRecords(fh, LocalSecretRecordsOptions{CheckOwner: checkOwner}); err != nil {
			return err
		}
		return ServeServerFacet(fh, ServerFacetOptions{
			DataDir:     func() string { return dataDir },
			FileVaultID: func() ThingID { return vault },
			Custodian:   cust,
		})
	})
	report, err := h.Load([]host.HostFacet{{Name: PluginName, Facet: facet}}, ctx)
	if err != nil || len(report.Failed) > 0 {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Load: err=%v failed=%v", err, report.Failed)
	}
	secRef, err := h.Get(ctx, Secrets, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Get Secrets: %v", err)
	}
	recRef, err := h.Get(ctx, SecretRecords, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		secRef.Release()
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Get SecretRecords: %v", err)
	}
	tsRef, err := h.Get(ctx, ThingSecrets, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		secRef.Release()
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Get ThingSecrets: %v", err)
	}
	valRef, err := h.Get(ctx, EncryptedValueStore, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		tsRef.Release()
		secRef.Release()
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Get EncryptedValueStore: %v", err)
	}
	provRef, err := h.Get(ctx, FileVaultProvisioner, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		valRef.Release()
		tsRef.Release()
		secRef.Release()
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Get FileVaultProvisioner: %v", err)
	}
	tc, _ := cust.(*testCustodian)
	return &secretsTestWorld{
		dataDir:      dataDir,
		dbPath:       dbPath,
		vault:        vault,
		custodian:    tc,
		chordStore:   cs,
		chordHost:    h,
		records:      recRef,
		secrets:      NewSecretsClient(secRef),
		thingSecrets: tsRef,
		values:       valRef,
		provisioner:  provRef,
	}
}

// Ports apps/p4/plugins/secrets/test/server.test.ts and apps/p4/plugins/secrets/test/secrets.test.ts.
func TestSecretsServerAndOperations(t *testing.T) {
	ctx := context.Background()
	firstVal := make([]byte, 113)
	for i := range firstVal {
		firstVal[i] = byte((97*i + 71) & 255)
	}
	secondVal := make([]byte, 127)
	for i := range secondVal {
		secondVal[i] = byte((59*i + 19) & 255)
	}

	t.Run("FileVaultProvisioner provisions key and FileVaultCustodian reads it", func(t *testing.T) {
		root := t.TempDir()
		dataDir := filepath.Join(root, "data")
		if err := os.Mkdir(dataDir, 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		const vault ThingID = "vault-prov-1"
		w := openSecretsTestWorld(t, dataDir, filepath.Join(root, "store.sqlite"), vault, nil, nil)
		defer w.close()

		if _, err := w.provisioner.Call("provision", delta.JsonObjectOf("vault", vault), ctx); err != nil {
			t.Fatalf("provision: %v (cause: %v)", err, lastVaultCauseForTest())
		}
		keyFile := FileVaultKeyPath(dataDir, vault)
		info, err := os.Lstat(keyFile)
		if err != nil {
			t.Fatalf("lstat keyFile: %v", err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Fatalf("keyFile mode = %o, want 0600", info.Mode().Perm())
		}

		token, rev, err := w.secrets.Put(ctx, "thing-1", firstVal)
		if err != nil {
			t.Fatalf("Put: %v", err)
		}
		got, gotRev, err := w.secrets.Get(ctx, "thing-1", token)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		defer ZeroBytes(got)
		if !bytes.Equal(got, firstVal) || gotRev != rev {
			t.Fatalf("Get mismatch")
		}
	})

	t.Run("refuses put when file vault ID is empty", func(t *testing.T) {
		root := t.TempDir()
		dataDir := filepath.Join(root, "data")
		_ = os.Mkdir(dataDir, 0o700)
		w := openSecretsTestWorld(t, dataDir, filepath.Join(root, "store.sqlite"), "", newTestCustodian(), nil)
		defer w.close()

		_, _, err := w.secrets.Put(ctx, "thing-1", []byte{1})
		assertSecretError(t, err, ErrVaultFailed)
	})

	t.Run("round trips bytes, revisions, rotation, CAS, oversized refusal, and key-independent removal", func(t *testing.T) {
		root := t.TempDir()
		dataDir := filepath.Join(root, "data")
		_ = os.Mkdir(dataDir, 0o700)
		cust := newTestCustodian()
		const vault ThingID = "vault-1"
		const thing ThingID = "thing-1"
		const other ThingID = "thing-other"

		w := openSecretsTestWorld(t, dataDir, filepath.Join(root, "store.sqlite"), vault, cust, nil)
		defer w.close()

		token, initialRev, err := w.secrets.Put(ctx, thing, firstVal)
		if err != nil {
			t.Fatalf("Put: %v", err)
		}

		// Other Thing cannot access or use token as a key-lookup oracle.
		beforeDenied := cust.callCount()
		_, _, err = w.secrets.Get(ctx, other, token)
		assertSecretError(t, err, ErrAccessDenied)
		_, err = w.secrets.Replace(ctx, other, token, secondVal, nil)
		assertSecretError(t, err, ErrAccessDenied)
		if err := w.secrets.Remove(ctx, other, token); err != nil {
			t.Fatalf("Remove other: %v", err)
		}
		if cust.callCount() != beforeDenied {
			t.Fatalf("other Thing triggered custodian call")
		}

		// Rotate active key; existing secret still decrypts via key-1, replace uses key-2.
		cust.mu.Lock()
		cust.active = "key-2"
		cust.mu.Unlock()

		got1, rev1, err := w.secrets.Get(ctx, thing, token)
		if err != nil {
			t.Fatalf("Get after rotate: %v", err)
		}
		defer ZeroBytes(got1)
		if !bytes.Equal(got1, firstVal) || rev1 != initialRev {
			t.Fatalf("Get mismatch after rotate")
		}

		nextRev, err := w.secrets.Replace(ctx, thing, token, secondVal, &rev1)
		if err != nil {
			t.Fatalf("Replace: %v", err)
		}
		if nextRev == rev1 {
			t.Fatalf("Replace reused revision")
		}
		got2, rev2, err := w.secrets.Get(ctx, thing, token)
		if err != nil {
			t.Fatalf("Get after replace: %v", err)
		}
		defer ZeroBytes(got2)
		if !bytes.Equal(got2, secondVal) || rev2 != nextRev {
			t.Fatalf("Get after replace mismatch")
		}

		// Stale revision fails before custody.
		beforeStale := cust.callCount()
		_, err = w.secrets.Replace(ctx, thing, token, firstVal, &rev1)
		assertSecretError(t, err, ErrChanged)
		if cust.callCount() != beforeStale {
			t.Fatalf("stale revision requested a key")
		}

		// Oversized value rejected by contract before custody.
		oversized := make([]byte, MaxSecretValueBytes+1)
		if _, _, err := w.secrets.Put(ctx, thing, oversized); err == nil {
			t.Fatalf("expected error for oversized put")
		}
		if _, err := w.secrets.Replace(ctx, thing, token, oversized, nil); err == nil {
			t.Fatalf("expected error for oversized replace")
		}
		if cust.callCount() != beforeStale {
			t.Fatalf("oversized write requested a key")
		}

		// Neither plaintext nor opaque token appears in SQLite file.
		dbBytes, err := os.ReadFile(w.dbPath)
		if err != nil {
			t.Fatalf("read db file: %v", err)
		}
		if bytes.Contains(dbBytes, firstVal) || bytes.Contains(dbBytes, secondVal) || bytes.Contains(dbBytes, []byte(token)) {
			t.Fatalf("plaintext or opaque token leaked into SQLite database")
		}

		// Key-independent idempotent remove works even when key is forgotten.
		cust.mu.Lock()
		delete(cust.versions, "key-2")
		cust.mu.Unlock()
		_, _, err = w.secrets.Get(ctx, thing, token)
		assertSecretError(t, err, ErrKeyMissing)

		beforeRemove := cust.callCount()
		if err := w.secrets.Remove(ctx, thing, token); err != nil {
			t.Fatalf("Remove 1: %v", err)
		}
		if err := w.secrets.Remove(ctx, thing, token); err != nil {
			t.Fatalf("Remove 2: %v", err)
		}
		if cust.callCount() != beforeRemove {
			t.Fatalf("removal requested a key")
		}
		if !cust.allIssuedCleared() {
			t.Fatalf("a custodian key buffer was not zeroed")
		}
	})

	t.Run("keeps conditional and unconditional winner when stale replace finishes later", func(t *testing.T) {
		for _, conditional := range []bool{true, false} {
			name := "unconditional"
			if conditional {
				name = "conditional"
			}
			t.Run(name, func(t *testing.T) {
				root := t.TempDir()
				dataDir := filepath.Join(root, "data")
				_ = os.Mkdir(dataDir, 0o700)
				cust := newTestCustodian()
				w := openSecretsTestWorld(t, dataDir, filepath.Join(root, "store.sqlite"), "vault-1", cust, nil)
				defer w.close()

				token, rev, err := w.secrets.Put(ctx, "thing-1", firstVal)
				if err != nil {
					t.Fatalf("Put: %v", err)
				}
				started := make(chan struct{})
				release := make(chan struct{})
				cust.mu.Lock()
				cust.pauseStarted = started
				cust.pauseRelease = release
				cust.mu.Unlock()

				staleDone := make(chan error, 1)
				go func() {
					_, err := w.secrets.Replace(ctx, "thing-1", token, firstVal, &rev)
					staleDone <- err
				}()
				<-started

				var exp *string
				if conditional {
					exp = &rev
				}
				winRev, err := w.secrets.Replace(ctx, "thing-1", token, secondVal, exp)
				if err != nil {
					close(release)
					t.Fatalf("winning replace: %v", err)
				}
				close(release)
				assertSecretError(t, <-staleDone, ErrChanged)

				got, gotRev, err := w.secrets.Get(ctx, "thing-1", token)
				if err != nil {
					t.Fatalf("Get: %v", err)
				}
				defer ZeroBytes(got)
				if !bytes.Equal(got, secondVal) || gotRev != winRev {
					t.Fatalf("winning replacement not preserved")
				}
				if !cust.allIssuedCleared() {
					t.Fatalf("key copy was retained")
				}
			})
		}
	})

	t.Run("clears invalid key copies, sanitizes diagnostics and commits no rows", func(t *testing.T) {
		root := t.TempDir()
		dataDir := filepath.Join(root, "data")
		_ = os.Mkdir(dataDir, 0o700)
		cust := newTestCustodian()
		w := openSecretsTestWorld(t, dataDir, filepath.Join(root, "store.sqlite"), "vault-1", cust, nil)
		defer w.close()

		cust.activeBytes = 31
		_, _, err := w.secrets.Put(ctx, "thing-1", firstVal)
		assertSecretError(t, err, ErrVaultFailed)
		if !cust.allIssuedCleared() {
			t.Fatalf("invalid key copy was not zeroed")
		}

		cust.activeBytes = SecretKeyBytes
		cust.activeFailure = fmt.Errorf("untrusted custodian diagnostic")
		_, _, err = w.secrets.Put(ctx, "thing-1", firstVal)
		assertSecretError(t, err, ErrVaultFailed)

		page, err := w.values.Queries("rows")["all"].Page(delta.NewJsonObject(0), 10, ctx, contracts.QueryPageOptions{})
		if err != nil || len(page.Items) != 0 {
			t.Fatalf("expected 0 encrypted rows, got %d (err=%v)", len(page.Items), err)
		}
	})

	t.Run("retire cleans every page of a deleted Thing without key lookup", func(t *testing.T) {
		root := t.TempDir()
		dataDir := filepath.Join(root, "data")
		_ = os.Mkdir(dataDir, 0o700)
		cust := newTestCustodian()
		w := openSecretsTestWorld(t, dataDir, filepath.Join(root, "store.sqlite"), "vault-1", cust, nil)
		defer w.close()

		const thing ThingID = "thing-retire"
		for range 51 {
			if _, _, err := w.secrets.Put(ctx, thing, firstVal); err != nil {
				t.Fatalf("Put: %v", err)
			}
		}
		cust.mu.Lock()
		delete(cust.versions, "key-1")
		cust.mu.Unlock()
		before := cust.callCount()

		if _, err := w.thingSecrets.Call("retire", delta.JsonObjectOf("thing", thing), ctx); err != nil {
			t.Fatalf("retire: %v", err)
		}
		if cust.callCount() != before {
			t.Fatalf("retire requested a vault key")
		}
		page, err := w.values.Queries("rows")["all"].Page(delta.NewJsonObject(0), 10, ctx, contracts.QueryPageOptions{})
		if err != nil || len(page.Items) != 0 {
			t.Fatalf("expected 0 encrypted rows after retire, got %d (err=%v)", len(page.Items), err)
		}
		bindingsPage, err := w.records.Queries("secrets")["ofThing"].Page(delta.JsonObjectOf("thing", thing), 10, ctx, contracts.QueryPageOptions{})
		if err != nil || len(bindingsPage.Items) != 0 {
			t.Fatalf("expected 0 bindings after retire, got %d (err=%v)", len(bindingsPage.Items), err)
		}
	})

	t.Run("startup recovery clears pending and orphaned encrypted rows while preserving committed rows", func(t *testing.T) {
		root := t.TempDir()
		dataDir := filepath.Join(root, "data")
		_ = os.Mkdir(dataDir, 0o700)
		dbPath := filepath.Join(root, "store.sqlite")
		cust := newTestCustodian()

		w1 := openSecretsTestWorld(t, dataDir, dbPath, "vault-1", cust, nil)
		committedToken, committedRev, err := w1.secrets.Put(ctx, "thing-keep", firstVal)
		if err != nil {
			w1.close()
			t.Fatalf("Put committed: %v", err)
		}
		// Inject an orphaned encrypted row directly (no binding in SecretRecords).
		if _, err := w1.values.Call("beginWrites", delta.JsonObjectOf("writer", "crashed-writer"), ctx); err != nil {
			w1.close()
			t.Fatalf("beginWrites crashed-writer: %v", err)
		}
		orphan := makeValueRow("orphan-ref", "orphan-hash", "thing-keep", "vault-1", "key-1", "nonce", "ct", "tag", "rev-orphan")
		if _, err := w1.values.Call("insert", delta.JsonObjectOf("writer", "crashed-writer", "row", orphan), ctx); err != nil {
			w1.close()
			t.Fatalf("insert orphan: %v", err)
		}
		w1.close()

		// Reopen: activateWrites runs on startup, fencing old writers and sweeping orphan.
		w2 := openSecretsTestWorld(t, dataDir, dbPath, "vault-1", cust, nil)
		defer w2.close()

		got, rev, err := w2.secrets.Get(ctx, "thing-keep", committedToken)
		if err != nil {
			t.Fatalf("Get committed after recovery: %v", err)
		}
		defer ZeroBytes(got)
		if !bytes.Equal(got, firstVal) || rev != committedRev {
			t.Fatalf("committed secret altered after recovery")
		}
		page, err := w2.values.Queries("rows")["all"].Page(delta.NewJsonObject(0), 10, ctx, contracts.QueryPageOptions{})
		if err != nil || len(page.Items) != 1 {
			t.Fatalf("expected exactly 1 committed row after recovery, got %d (err=%v)", len(page.Items), err)
		}
	})
}

func TestNamedVaultRoundTripAndPersistence(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	root := t.TempDir()
	dataDir := filepath.Join(root, "instance")

	v1, err := OpenNamedVault(ctx, dataDir)
	if err != nil {
		t.Fatalf("OpenNamedVault 1: %v (cause: %v)", err, lastVaultCauseForTest())
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	if err := v1.Set(ctx, "OPENAI_API_KEY", "sk-1234567890abcdef", now); err != nil {
		_ = v1.Close(ctx)
		t.Fatalf("Set: %v", err)
	}
	if err := v1.Close(ctx); err != nil {
		t.Fatalf("Close 1: %v", err)
	}

	// Verify key lives OUTSIDE dataDir.
	keyPath := FileVaultKeyPath(dataDir, DefaultVaultThingID)
	if filepath.Dir(filepath.Dir(keyPath)) != root {
		t.Fatalf("expected key beside dataDir, got %s", keyPath)
	}
	if _, err := os.Lstat(keyPath); err != nil {
		t.Fatalf("key missing at %s: %v", keyPath, err)
	}

	// Reopen and verify persistence.
	v2, err := OpenNamedVault(ctx, dataDir)
	if err != nil {
		t.Fatalf("OpenNamedVault 2: %v", err)
	}
	defer func() { _ = v2.Close(ctx) }()

	got, ts, ok, err := v2.Get(ctx, "OPENAI_API_KEY")
	if err != nil || !ok || got != "sk-1234567890abcdef" {
		t.Fatalf("Get = (%q, %v, %v, %v)", got, ts, ok, err)
	}
	if err := v2.Delete(ctx, "OPENAI_API_KEY"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	_, _, ok, err = v2.Get(ctx, "OPENAI_API_KEY")
	if err != nil || ok {
		t.Fatalf("expected deleted secret absent, got ok=%v err=%v", ok, err)
	}
}
