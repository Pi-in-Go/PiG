package secrets

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

const (
	// DefaultVaultThingID is the fixed local file-vault Thing ID used by the
	// standalone NamedVault wrapper when running outside a full Things graph.
	DefaultVaultThingID ThingID = "p4.secrets.file.default"
	// DefaultOwnerThingID is the opaque Thing ID owning named runtime secrets.
	DefaultOwnerThingID ThingID = "p4.secrets.runtime.named"
)

// namedIndexTable maps human-readable secret keys (used by PiG Roam's REST/CLI
// compatibility layer) to their opaque Secrets token and timestamp. Plaintext
// never enters this table.
var namedIndexTable = mustDefineTable(
	PluginID("named-index"),
	store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{
			store.Col("key", store.Str()),
			store.Col("token", store.Str()),
			store.Col("updatedAt", store.Str()),
		},
		Key: []string{"key"},
	},
)

var namedIndexContract = mustLocalContract(
	PluginID("named-index-store"),
	contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("get", contracts.NewMethod(
				contracts.Obj(contracts.Prop("key", contracts.Str())),
				contracts.Union([]contracts.Schema{
					contracts.Obj(
						contracts.Prop("key", contracts.Str()),
						contracts.Prop("token", contracts.Str()),
						contracts.Prop("updatedAt", contracts.Str()),
					),
					contracts.Nul(),
				}),
			)),
			contracts.Mem("set", contracts.NewMethod(
				contracts.Obj(
					contracts.Prop("key", contracts.Str()),
					contracts.Prop("token", contracts.Str()),
					contracts.Prop("updatedAt", contracts.Str()),
				),
			)),
			contracts.Mem("delete", contracts.NewMethod(
				contracts.Obj(contracts.Prop("key", contracts.Str())),
			)),
			contracts.Mem("list", contracts.NewMethod(
				contracts.Obj(),
				contracts.Arr(contracts.Obj(
					contracts.Prop("key", contracts.Str()),
					contracts.Prop("token", contracts.Str()),
					contracts.Prop("updatedAt", contracts.Str()),
				)),
			)),
		},
	},
)

func serveNamedIndex(h host.FacetHost) error {
	return h.Serve(
		namedIndexContract,
		host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			tbl := self.Table(namedIndexTable)
			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"get": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						key := jsonString(args.(*delta.JsonObject), "key")
						res, err := self.Tx(func(tx documents.Tx) (any, error) {
							row, err := tx.Get(tbl, map[string]any{"key": key})
							if err != nil || row == nil {
								return nil, err
							}
							return delta.JsonObjectOf(
								"key", rowString(row, "key"),
								"token", rowString(row, "token"),
								"updatedAt", rowString(row, "updatedAt"),
							), nil
						}, ctx)
						return res, err
					},
					"set": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						row := map[string]any{
							"key":       jsonString(obj, "key"),
							"token":     jsonString(obj, "token"),
							"updatedAt": jsonString(obj, "updatedAt"),
						}
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							return nil, tx.Put(tbl, row)
						}, ctx)
						return nil, err
					},
					"delete": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						key := jsonString(args.(*delta.JsonObject), "key")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							return nil, tx.Delete(tbl, map[string]any{"key": key})
						}, ctx)
						return nil, err
					},
					"list": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						res, err := self.Tx(func(tx documents.Tx) (any, error) {
							q := store.NewQuery(namedIndexTable).OrderBy(
								func(row, _ store.ColumnRefs) *store.ColumnRef { return row["key"] },
								"asc",
							)
							it := tx.Rows(tbl, q)
							defer it.Close()
							out := make([]delta.JsonValue, 0)
							for {
								row, ok, err := it.Next(ctx)
								if err != nil {
									return nil, err
								}
								if !ok {
									break
								}
								out = append(out, delta.JsonObjectOf(
									"key", rowString(row, "key"),
									"token", rowString(row, "token"),
									"updatedAt", rowString(row, "updatedAt"),
								))
							}
							return out, nil
						}, ctx)
						if err != nil {
							return nil, err
						}
						return res.([]delta.JsonValue), nil
					},
				},
			}, nil
		}),
		host.ServeOptions{Untraced: true},
	)
}

// NamedSecretEntry is one named secret stored in NamedVault.
type NamedSecretEntry struct {
	Key       string
	Value     string
	UpdatedAt time.Time
}

// NamedVault is a self-contained Chord-backed secrets store for a PiG Roam
// dataDir. It stores encrypted values in `<dataDir>/secrets.sqlite` through
// the real EncryptedValueStore + Secrets contracts and keeps the file-vault
// key outside dataDir via FileVaultCustodian.
type NamedVault struct {
	mu      sync.Mutex
	dataDir string
	vaultID ThingID
	ownerID ThingID

	chordStore *store.ChordStore
	chordHost  host.Host
	secrets    *SecretsClient
	index      *host.Reference
	closed     bool
}

// OpenNamedVault opens (or creates) the Chord-backed secrets store at
// `<dataDir>/secrets.sqlite`, provisions the protected file-vault key beside
// dataDir if absent, and activates writer fencing / crash recovery.
func OpenNamedVault(ctx context.Context, dataDir string) (*NamedVault, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cleanDir := filepath.Clean(dataDir)
	if err := os.MkdirAll(cleanDir, 0o700); err != nil {
		return nil, fmt.Errorf("secrets: ensure dataDir: %w", err)
	}
	if err := ProvisionFileVaultKey(cleanDir, DefaultVaultThingID); err != nil {
		return nil, err
	}

	dbPath := filepath.Join(cleanDir, "secrets.sqlite")
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(dbPath, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		return nil, fmt.Errorf("secrets: open sqlite: %w", err)
	}
	cs, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		return nil, fmt.Errorf("secrets: open chord store: %w", err)
	}

	srvAddr := contracts.Address{Kind: "server"}
	h, err := host.CreateHost(host.HostOptions{
		Address:   &srvAddr,
		Principal: data.Principal(delta.JsonObjectOf("kind", "server")),
		Store:     cs,
		OnError:   func(host.HostError) {},
	})
	if err != nil {
		_ = cs.Close(ctx)
		return nil, fmt.Errorf("secrets: create chord host: %w", err)
	}

	facet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		if err := ServeLocalSecretRecords(fh, LocalSecretRecordsOptions{}); err != nil {
			return err
		}
		if err := ServeServerFacet(fh, ServerFacetOptions{
			DataDir:     func() string { return cleanDir },
			FileVaultID: func() ThingID { return DefaultVaultThingID },
		}); err != nil {
			return err
		}
		return serveNamedIndex(fh)
	})
	report, err := h.Load([]host.HostFacet{{Name: PluginName, Facet: facet}}, ctx)
	if err != nil {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		return nil, fmt.Errorf("secrets: load facet: %w", err)
	}
	if len(report.Failed) > 0 {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		return nil, fmt.Errorf("secrets: plugin load failed: %w", report.Failed[0].Error)
	}

	secRef, err := h.Get(ctx, Secrets, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		return nil, fmt.Errorf("secrets: get Secrets: %w", err)
	}
	idxRef, err := h.Get(ctx, namedIndexContract, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		secRef.Release()
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		return nil, fmt.Errorf("secrets: get named index: %w", err)
	}

	return &NamedVault{
		dataDir:    cleanDir,
		vaultID:    DefaultVaultThingID,
		ownerID:    DefaultOwnerThingID,
		chordStore: cs,
		chordHost:  h,
		secrets:    NewSecretsClient(secRef),
		index:      idxRef,
	}, nil
}

// Secrets returns the underlying SecretsClient for direct Thing-scoped
// put/get/replace/remove operations.
func (v *NamedVault) Secrets() *SecretsClient { return v.secrets }

// NamedVaultStatus describes the read-only metadata of an open NamedVault.
// It never reads key material, derives fingerprints, provisions keys, or
// accesses stored secret values.
type NamedVaultStatus struct {
	Vault      ThingID
	KeyPresent bool
}

// Status reports the vault ID and key-file presence metadata for this
// already-open NamedVault using stat metadata only, without reading key
// material, provisioning keys, or accessing stored secret values.
func (v *NamedVault) Status() (NamedVaultStatus, error) {
	if v == nil {
		return NamedVaultStatus{}, SecretError(ErrVaultFailed)
	}
	v.mu.Lock()
	closed := v.closed
	dataDir := v.dataDir
	vaultID := v.vaultID
	v.mu.Unlock()
	if closed || strings.TrimSpace(dataDir) == "" || strings.TrimSpace(vaultID) == "" {
		return NamedVaultStatus{}, SecretError(ErrVaultFailed)
	}
	present, err := lstatExists(FileVaultKeyPath(dataDir, vaultID))
	if err != nil {
		return NamedVaultStatus{}, SanitizeVaultError(err)
	}
	return NamedVaultStatus{
		Vault:      vaultID,
		KeyPresent: present,
	}, nil
}

// ListKeys reports the names in the index without decrypting secret values.
func (v *NamedVault) ListKeys(ctx context.Context) (map[string]bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return nil, SecretError(ErrVaultFailed)
	}
	raw, err := v.index.Call("list", delta.NewJsonObject(0), ctx)
	if err != nil {
		return nil, err
	}
	items, _ := raw.([]delta.JsonValue)
	out := make(map[string]bool, len(items))
	for _, item := range items {
		obj := item.(*delta.JsonObject)
		if k := jsonString(obj, "key"); k != "" {
			out[k] = true
		}
	}
	return out, nil
}

// Close shuts down the Chord host and SQLite store.
func (v *NamedVault) Close(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	v.mu.Lock()
	if v.closed {
		v.mu.Unlock()
		return nil
	}
	v.closed = true
	sec := v.secrets
	idx := v.index
	h := v.chordHost
	cs := v.chordStore
	v.mu.Unlock()

	if sec != nil {
		sec.Release()
	}
	if idx != nil {
		idx.Release()
	}
	var err1, err2 error
	if h != nil {
		err1 = h.Close(ctx)
	}
	if cs != nil {
		err2 = cs.Close(ctx)
	}
	if err1 != nil {
		return err1
	}
	return err2
}

// Set stores or updates a named secret and returns its updated timestamp.
func (v *NamedVault) Set(ctx context.Context, key, value string, now time.Time) error {
	if ctx == nil {
		ctx = context.Background()
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return SecretError(ErrVaultFailed)
	}

	existingRaw, err := v.index.Call("get", delta.JsonObjectOf("key", key), ctx)
	if err != nil {
		return err
	}
	valBytes := []byte(value)
	defer ZeroBytes(valBytes)

	var token string
	if existingRaw != nil {
		token = jsonString(existingRaw.(*delta.JsonObject), "token")
		if _, err := v.secrets.Replace(ctx, v.ownerID, token, valBytes, nil); err != nil {
			if !IsSecretError(err, ErrItemMissing) && !IsSecretError(err, ErrAccessDenied) {
				return err
			}
			// Row missing; mint a fresh token.
			token = ""
		}
	}
	if token == "" {
		token, _, err = v.secrets.Put(ctx, v.ownerID, valBytes)
		if err != nil {
			return err
		}
	}
	_, err = v.index.Call("set", delta.JsonObjectOf(
		"key", key,
		"token", token,
		"updatedAt", now.UTC().Format(time.RFC3339Nano),
	), ctx)
	return err
}

// Get retrieves a named secret's plaintext value and timestamp.
func (v *NamedVault) Get(ctx context.Context, key string) (string, time.Time, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return "", time.Time{}, false, SecretError(ErrVaultFailed)
	}
	existingRaw, err := v.index.Call("get", delta.JsonObjectOf("key", key), ctx)
	if err != nil {
		return "", time.Time{}, false, err
	}
	if existingRaw == nil {
		return "", time.Time{}, false, nil
	}
	obj := existingRaw.(*delta.JsonObject)
	token := jsonString(obj, "token")
	updatedAt, _ := time.Parse(time.RFC3339Nano, jsonString(obj, "updatedAt"))

	val, err := WithSecret(ctx, v.secrets, v.ownerID, token, func(plain []byte, _ string) (string, error) {
		return string(plain), nil
	})
	if err != nil {
		return "", time.Time{}, false, err
	}
	return val, updatedAt, true, nil
}

// Delete removes a named secret without requiring the vault key.
func (v *NamedVault) Delete(ctx context.Context, key string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return SecretError(ErrVaultFailed)
	}
	existingRaw, err := v.index.Call("get", delta.JsonObjectOf("key", key), ctx)
	if err != nil {
		return err
	}
	if existingRaw != nil {
		token := jsonString(existingRaw.(*delta.JsonObject), "token")
		if err := v.secrets.Remove(ctx, v.ownerID, token); err != nil {
			return err
		}
	}
	_, err = v.index.Call("delete", delta.JsonObjectOf("key", key), ctx)
	return err
}

// List returns all named secrets sorted by key. Callers must mask values
// before returning metadata to external callers.
func (v *NamedVault) List(ctx context.Context) ([]NamedSecretEntry, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return nil, SecretError(ErrVaultFailed)
	}
	raw, err := v.index.Call("list", delta.NewJsonObject(0), ctx)
	if err != nil {
		return nil, err
	}
	items, _ := raw.([]delta.JsonValue)
	out := make([]NamedSecretEntry, 0, len(items))
	for _, item := range items {
		obj := item.(*delta.JsonObject)
		k := jsonString(obj, "key")
		token := jsonString(obj, "token")
		updatedAt, _ := time.Parse(time.RFC3339Nano, jsonString(obj, "updatedAt"))
		val, err := WithSecret(ctx, v.secrets, v.ownerID, token, func(plain []byte, _ string) (string, error) {
			return string(plain), nil
		})
		if err != nil {
			return nil, err
		}
		out = append(out, NamedSecretEntry{
			Key:       k,
			Value:     val,
			UpdatedAt: updatedAt,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// LegacyVaultPayload is the JSON schema of PiG Roam's legacy `<dataDir>/secrets.vault`
// plaintext blob, exported for migration tests.
type LegacyVaultPayload struct {
	Version int                         `json:"version"`
	Secrets map[string]LegacyVaultEntry `json:"secrets"`
}

// LegacyVaultEntry is one secret entry in LegacyVaultPayload.
type LegacyVaultEntry struct {
	Value     string    `json:"value"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// MigrateLegacyVault imports any existing `<dataDir>/secrets.vault` blob and
// in-data-dir `<dataDir>/vault.key` into v on first open. After successful
// migration, the legacy files are removed so backups of dataDir no longer
// contain vault.key or the old blob.
//
// If no legacy files exist, MigrateLegacyVault is a no-op.
func MigrateLegacyVault(ctx context.Context, dataDir string, v *NamedVault, decryptLegacy func(key, ciphertext []byte) ([]byte, error)) (migrated int, err error) {
	cleanDir := filepath.Clean(dataDir)
	legacyKeyPath := filepath.Join(cleanDir, "vault.key")
	legacyVaultPath := filepath.Join(cleanDir, "secrets.vault")

	vaultBytes, vaultErr := os.ReadFile(legacyVaultPath)
	vaultExists := vaultErr == nil
	if vaultErr != nil && !os.IsNotExist(vaultErr) {
		return 0, fmt.Errorf("secrets: read legacy secrets.vault: %w", vaultErr)
	}

	keyBytes, keyErr := os.ReadFile(legacyKeyPath)
	keyExists := keyErr == nil
	if keyErr != nil && !os.IsNotExist(keyErr) {
		return 0, fmt.Errorf("secrets: read legacy vault.key: %w", keyErr)
	}
	defer ZeroBytes(keyBytes)

	if !vaultExists && !keyExists {
		return 0, nil
	}

	if vaultExists && len(vaultBytes) > 0 {
		if !keyExists {
			return 0, fmt.Errorf("secrets: legacy secrets.vault exists without vault.key")
		}
		if len(keyBytes) != SecretKeyBytes {
			return 0, fmt.Errorf("secrets: invalid legacy vault.key length: %d", len(keyBytes))
		}
		plain, err := decryptLegacy(keyBytes, vaultBytes)
		if err != nil {
			return 0, fmt.Errorf("secrets: decrypt legacy secrets.vault: %w", err)
		}
		defer ZeroBytes(plain)

		var payload LegacyVaultPayload
		if err := json.Unmarshal(plain, &payload); err != nil {
			return 0, fmt.Errorf("secrets: decode legacy secrets.vault: %w", err)
		}
		keys := make([]string, 0, len(payload.Secrets))
		for k := range payload.Secrets {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			entry := payload.Secrets[k]
			if strings.TrimSpace(k) == "" || entry.Value == "" {
				continue
			}
			ts := entry.UpdatedAt
			if ts.IsZero() {
				ts = time.Now().UTC()
			}
			if err := v.Set(ctx, k, entry.Value, ts); err != nil {
				return migrated, fmt.Errorf("secrets: migrate key %q: %w", k, err)
			}
			migrated++
		}
	}

	// Remove legacy in-dataDir files after successful migration so vault.key
	// does not remain inside dataDir/backups.
	if vaultExists {
		if err := os.Remove(legacyVaultPath); err != nil && !os.IsNotExist(err) {
			return migrated, fmt.Errorf("secrets: remove legacy secrets.vault: %w", err)
		}
	}
	if keyExists {
		if err := os.Remove(legacyKeyPath); err != nil && !os.IsNotExist(err) {
			return migrated, fmt.Errorf("secrets: remove legacy vault.key: %w", err)
		}
	}
	return migrated, nil
}
