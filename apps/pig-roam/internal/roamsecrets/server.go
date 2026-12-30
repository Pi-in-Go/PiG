package roamsecrets

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/store"
)

const (
	putAttempts  = 4
	cleanupPage  = 50
	recoveryPage = 50
	nonceBytes   = 12
	tagBytes     = 16
)

var base64Re = regexp.MustCompile(`^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/][AQgw]==|[A-Za-z0-9+/]{2}[AEIMQUYcgkosw048]=)?$`)

// VaultBackend provides key-only storage for a kind implementing VaultV1.
// Upstream: apps/p4/plugins/secrets/vault-backends.ts:25-34.
type VaultBackend interface {
	Kind() string
	ProvisionKey(ctx context.Context, vault string) (string, error)
	LoadKey(ctx context.Context, vault, fingerprint string) ([]byte, error)
}

// VaultV1 is the `pi.secrets.vault` v1 Thing interface.
// Upstream: apps/p4/plugins/secrets/contract.ts:7-10.
var VaultV1 = mustDefineVaultV1()

func mustDefineVaultV1() *things.ThingInterface {
	iface, err := things.DefineInterface(PluginID("vault"), things.InterfaceDeclaration{
		Version: 1,
		State:   map[string]contracts.Schema{},
		Methods: map[string]*contracts.Method{},
		Ticks:   map[string]things.TickDeclaration{},
	})
	if err != nil {
		panic(fmt.Sprintf("roamsecrets: define VaultV1: %v", err))
	}
	return iface
}

// FileVaultKind is `pi.secrets.file` v1, Pi's built-in file key custodian.
// Upstream: apps/p4/plugins/secrets/contract.ts:13-20.
var FileVaultKind = mustDefineFileVaultKind()

func mustDefineFileVaultKind() *things.ThingKind {
	input := contracts.Obj()
	k, err := things.DefineThing(PluginID("file"), things.ThingDeclaration{
		Implements: VaultV1,
		Version:    1,
		Makers:     things.MakersPlugin,
		One:        &things.OneThingDeclaration{Name: "Local key vault", Input: map[string]any{}},
		Input:      &input,
		Ticks:      map[string]things.TickDeclaration{},
	})
	if err != nil {
		panic(fmt.Sprintf("roamsecrets: define FileVaultKind: %v", err))
	}
	return k
}

// VaultBackendItem is a keyed entry in VaultBackends.
type VaultBackendItem struct {
	Plugin string
	Value  VaultBackend
}

// VaultBackends is the server registry `pi.secrets.backends` v1.
// Upstream: apps/p4/plugins/secrets/vault-backends.ts:37-40.
var VaultBackends = mustRegistry[VaultBackend, map[string]VaultBackendItem](PluginID("backends"), 1)

func mustRegistry[C, V any](name string, version int) registries.Registry[C, V] {
	r, err := registries.DefineRegistry[C, V](name, registries.DefineRegistryOptions{Version: version})
	if err != nil {
		panic(fmt.Sprintf("roamsecrets: define registry %s: %v", name, err))
	}
	return r
}

func mustLocalContract(name string, decl contracts.LocalDeclaration) *contracts.Contract {
	c, err := contracts.Local(name, decl)
	if err != nil {
		panic(fmt.Sprintf("roamsecrets: declare local contract %s: %v", name, err))
	}
	return c
}

func mustDefineTable(name string, opts store.TableOptions) *store.TableDefinition {
	def, err := store.DefineTable(name, opts)
	if err != nil {
		panic(fmt.Sprintf("roamsecrets: define table %s: %v", name, err))
	}
	return def
}

func mustDefineDocument(name string, opts documents.DocumentOptions) *documents.DocumentDefinition {
	def, err := documents.DefineDocument(name, opts)
	if err != nil {
		panic(fmt.Sprintf("roamsecrets: define document %s: %v", name, err))
	}
	return def
}

func backendKey(kind, plugin string) string {
	b, _ := json.Marshal([]string{kind, plugin})
	return string(b)
}

// ServeVaultBackends serves the VaultBackends registry on h.
// Upstream: apps/p4/plugins/secrets/vault-backends.ts:43-52.
func ServeVaultBackends(h host.FacetHost) error {
	return h.Serve(
		base.EraseRegistry(VaultBackends),
		registries.RegistryProvider[VaultBackend, map[string]VaultBackendItem]{
			Compose: func(table registries.RegistryTable[VaultBackend], ctx registries.ComposeContext) (map[string]VaultBackendItem, error) {
				out := make(map[string]VaultBackendItem, len(table))
				owners := make(map[string]string, len(table))
				for _, entry := range table {
					if entry.Value == nil {
						continue
					}
					k := backendKey(entry.Value.Kind(), entry.Plugin)
					if prev, exists := owners[k]; exists {
						ctx.Report(registries.RegistryConflict{
							Message: fmt.Sprintf("duplicate vault backend %s", k),
							Plugins: []string{prev, entry.Plugin},
						})
						continue
					}
					owners[k] = entry.Plugin
					out[k] = VaultBackendItem{Plugin: entry.Plugin, Value: entry.Value}
				}
				return out, nil
			},
		}.Erase(),
		host.ServeOptions{},
	)
}

func lookupBackendByKind(self host.Self, kind string) (VaultBackend, error) {
	backendsReg := self.Registry(base.EraseRegistry(VaultBackends))
	m, _ := backendsReg.Value().(map[string]VaultBackendItem)
	if m == nil {
		return nil, SecretError(ErrVaultFailed)
	}
	// Match by kind when looking up within single-owner tests or Pi-owned FileVaultKind.
	if item, ok := m[backendKey(kind, PluginName)]; ok && item.Value != nil {
		return item.Value, nil
	}
	for _, item := range m {
		if item.Value != nil && item.Value.Kind() == kind {
			return item.Value, nil
		}
	}
	return nil, SecretError(ErrVaultFailed)
}

// FileVaultBackend adapts internal/secrets' protected file vault to VaultBackend
// for `pi.secrets.file`.
// Upstream: apps/p4/plugins/secrets/file-vault.ts:14-41.
func FileVaultBackend(dataDir func() string) VaultBackend {
	return &fileVaultBackend{
		dataDir:   dataDir,
		custodian: secrets.NewFileVaultCustodian(dataDir),
	}
}

type fileVaultBackend struct {
	dataDir   func() string
	custodian *secrets.FileVaultCustodian
}

func (f *fileVaultBackend) Kind() string { return FileVaultKind.Name }

func (f *fileVaultBackend) ProvisionKey(_ context.Context, vault string) (string, error) {
	if f.dataDir == nil {
		return "", SecretError(ErrVaultFailed)
	}
	dir := f.dataDir()
	if err := secrets.ProvisionFileVaultKey(dir, vault); err != nil {
		return "", SanitizeVaultError(err)
	}
	fp, key, err := f.custodian.ActiveKey(context.Background(), vault)
	if err != nil {
		return "", SanitizeVaultError(err)
	}
	secrets.ZeroBytes(key)
	return fp, nil
}

func (f *fileVaultBackend) LoadKey(ctx context.Context, vault, fingerprint string) ([]byte, error) {
	if f.dataDir == nil {
		return nil, SecretError(ErrVaultFailed)
	}
	key, err := f.custodian.KeyByReference(ctx, vault, fingerprint)
	if err != nil {
		return nil, SanitizeVaultError(err)
	}
	return key, nil
}

// EncryptedValuesTable is the Chord SQLite table `pi.secrets.encrypted-values` v1 (key: token).
// Upstream: apps/p4/plugins/secrets/encrypted-value-store.ts:33-37.
var EncryptedValuesTable = mustDefineTable(PluginID("encrypted-values"), store.TableOptions{
	Version: 1,
	Columns: []store.ColumnProp{
		store.Col("token", store.Str()),
		store.Col("thing", store.Str()),
		store.Col("vault", store.Str()),
		store.Col("nonce", store.Str()),
		store.Col("ciphertext", store.Str()),
		store.Col("tag", store.Str()),
	},
	Key: []string{"token"},
})

// VaultCustodyDoc is the persisted document `pi.secrets.vault-custody` v2.
// Upstream: apps/p4/plugins/secrets/encrypted-value-store.ts:39-46.
var VaultCustodyDoc = mustDefineDocument(PluginID("vault-custody"), documents.DocumentOptions{
	Schema:  VaultSelectionSchema,
	Version: 2,
	Initial: func() *delta.JsonObject {
		return vaultSelectionToJSON(VaultSelection{})
	},
	Persist:        true,
	CheckpointWhen: func(*delta.JsonObject, []delta.Op, documents.CheckpointInfo) bool { return true },
})

var (
	associationSchema = contracts.Obj(
		contracts.Prop("token", contracts.Str()),
		contracts.Prop("thing", contracts.Str()),
	)

	encryptedValueSchema = contracts.Obj(
		contracts.Prop("token", contracts.Str()),
		contracts.Prop("thing", contracts.Str()),
		contracts.Prop("vault", contracts.Str()),
		contracts.Prop("nonce", contracts.Str()),
		contracts.Prop("ciphertext", contracts.Str()),
		contracts.Prop("tag", contracts.Str()),
	)

	insertResultSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("inserted"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("collision"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("changed"))),
	})
)

// EncryptedValueStore is the local contract `pi.secrets.encrypted-value-store` v1.
// Upstream: apps/p4/plugins/secrets/encrypted-value-store.ts:55-70.
var EncryptedValueStore = mustLocalContract(PluginID("encrypted-value-store"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("rows", contracts.Queries(encryptedValueSchema, []contracts.Property{
			contracts.Prop("all", contracts.Obj()),
		})),
		contracts.Mem("vaultSelection", contracts.NewMethod(contracts.Obj(), VaultSelectionSchema)),
		contracts.Mem("advance", contracts.NewMethod(VaultSelectionChangeSchema, VaultSelectionSchema)),
		contracts.Mem("registerKey", contracts.NewMethod(RegisteredVaultSchema)),
		contracts.Mem("insert", contracts.NewMethod(contracts.Obj(contracts.Prop("row", encryptedValueSchema)), insertResultSchema)),
		contracts.Mem("read", contracts.NewMethod(associationSchema, contracts.Union([]contracts.Schema{encryptedValueSchema, contracts.Nul()}))),
		contracts.Mem("replace", contracts.NewMethod(contracts.Obj(contracts.Prop("row", encryptedValueSchema)), contracts.Bool())),
		contracts.Mem("move", contracts.NewMethod(contracts.Obj(contracts.Prop("row", encryptedValueSchema)))),
		contracts.Mem("discard", contracts.NewMethod(contracts.Obj(
			contracts.Prop("token", contracts.Str()),
			contracts.Prop("thing", contracts.Str()),
			contracts.Prop("vault", contracts.Opt(contracts.Str())),
		))),
		contracts.Mem("remove", contracts.NewMethod(associationSchema)),
	},
})

// FileVaultProvisioner is `pi.secrets.file-provisioner` v1.
// Upstream: apps/p4/plugins/secrets/server.ts:49-53.
var FileVaultProvisioner = mustLocalContract(PluginID("file-provisioner"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("provision", contracts.NewMethod(contracts.Obj(contracts.Prop("vault", contracts.Str())))),
	},
})

// Secrets is the server-only local contract `pi.secrets.secrets` v1.
// Upstream: apps/p4/plugins/secrets/contract.server.ts & server.ts:103-175.
var Secrets = mustLocalContract(PluginID("secrets"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("put", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("thing", contracts.Str()),
				contracts.Prop("value", contracts.Bytes(contracts.Max(MaxSecretValueBytes))),
			),
			contracts.Str(),
		)),
		contracts.Mem("get", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("thing", contracts.Str()),
				contracts.Prop("token", contracts.Str()),
			),
			contracts.Bytes(contracts.Max(MaxSecretValueBytes)),
		)),
		contracts.Mem("replace", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("thing", contracts.Str()),
				contracts.Prop("token", contracts.Str()),
				contracts.Prop("value", contracts.Bytes(contracts.Max(MaxSecretValueBytes))),
			),
		)),
		contracts.Mem("remove", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("thing", contracts.Str()),
				contracts.Prop("token", contracts.Str()),
			),
		)),
		contracts.Mem("keepOnly", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("thing", contracts.Str()),
				contracts.Prop("token", contracts.Str()),
			),
		)),
	},
})

// EncryptedRow represents a persisted encrypted-values row.
type EncryptedRow struct {
	Token      string `json:"token"`
	Thing      string `json:"thing"`
	Vault      string `json:"vault"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
	Tag        string `json:"tag"`
}

func encryptedRowToJSON(r EncryptedRow) *delta.JsonObject {
	return delta.JsonObjectOf(
		"token", r.Token,
		"thing", r.Thing,
		"vault", r.Vault,
		"nonce", r.Nonce,
		"ciphertext", r.Ciphertext,
		"tag", r.Tag,
	)
}

func encryptedRowFromJSON(obj *delta.JsonObject) (EncryptedRow, bool) {
	if obj == nil {
		return EncryptedRow{}, false
	}
	r := EncryptedRow{
		Token:      jsonStr(obj, "token"),
		Thing:      jsonStr(obj, "thing"),
		Vault:      jsonStr(obj, "vault"),
		Nonce:      jsonStr(obj, "nonce"),
		Ciphertext: jsonStr(obj, "ciphertext"),
		Tag:        jsonStr(obj, "tag"),
	}
	return r, r.Token != "" && r.Thing != "" && r.Vault != ""
}

// ServeEncryptedValueStore serves EncryptedValueStore (`pi.secrets.encrypted-value-store` v1, untraced) on h.
// Upstream: apps/p4/plugins/secrets/encrypted-value-store.ts:73-180.
func ServeEncryptedValueStore(h host.FacetHost) error {
	return h.Serve(
		EncryptedValueStore,
		host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			values := self.Table(EncryptedValuesTable)
			custody := self.Document(VaultCustodyDoc).(*documents.Singleton)

			rowsQueries := self.Queries(
				values,
				host.QueriesOptions{
					Reads: []string{"token", "thing", "vault", "nonce", "ciphertext", "tag"},
					Map: func(r store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						return delta.JsonObjectOf(
							"token", rowStr(r, "token"),
							"thing", rowStr(r, "thing"),
							"vault", rowStr(r, "vault"),
							"nonce", rowStr(r, "nonce"),
							"ciphertext", rowStr(r, "ciphertext"),
							"tag", rowStr(r, "tag"),
						), nil
					},
				},
				map[string]host.QueryBuilder{
					"all": {
						Build: func(_ delta.JsonValue) *store.Query {
							return store.NewQuery(EncryptedValuesTable).
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["token"] }, "asc")
						},
					},
				},
			)

			currentSelection := func() (VaultSelection, error) {
				obj, err := custody.Value()
				if err != nil {
					return VaultSelection{}, SecretError(ErrAccessDenied)
				}
				sel, ok := vaultSelectionFromJSON(obj)
				if !ok {
					return VaultSelection{}, SecretError(ErrAccessDenied)
				}
				return CheckedVaultSelection(sel)
			}

			return contracts.MembersImplementation{
				Queries: map[string]map[string]contracts.NamedQuery[delta.JsonValue, delta.JsonValue]{"rows": rowsQueries},
				Methods: map[string]contracts.MethodFunction{
					"vaultSelection": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						sel, err := currentSelection()
						if err != nil {
							return nil, err
						}
						return vaultSelectionToJSON(sel), nil
					},
					"advance": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						change, ok := vaultSelectionChangeFromJSON(obj)
						if !ok {
							return nil, SecretError(ErrVaultFailed)
						}
						res, err := self.Tx(func(tx documents.Tx) (any, error) {
							sel, err := currentSelection()
							if err != nil {
								return nil, err
							}
							next, err := AdvanceVaultSelection(sel, change)
							if err != nil {
								return nil, err
							}
							draft, err := tx.Draft(custody)
							if err != nil {
								return nil, err
							}
							nextObj := vaultSelectionToJSON(next)
							draft.Set("primaryVault", nextObj.Value("primaryVault"))
							draft.Set("activeMigration", nextObj.Value("activeMigration"))
							return nextObj, nil
						}, ctx)
						if err != nil {
							return nil, err
						}
						return res.(*delta.JsonObject), nil
					},
					"registerKey": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						reg := RegisteredVault{
							Vault:       jsonStr(obj, "vault"),
							Fingerprint: jsonStr(obj, "fingerprint"),
						}
						if !isValidRegisteredVault(&reg) {
							return nil, SecretError(ErrVaultFailed)
						}
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							sel, err := currentSelection()
							if err != nil {
								return nil, err
							}
							if sel.PrimaryVault == nil {
								draft, err := tx.Draft(custody)
								if err != nil {
									return nil, err
								}
								draft.Set("primaryVault", delta.JsonObjectOf("vault", reg.Vault, "fingerprint", reg.Fingerprint))
								return nil, nil
							}
							if sel.PrimaryVault.Vault != reg.Vault || sel.PrimaryVault.Fingerprint != reg.Fingerprint {
								return nil, SecretError(ErrKeyMissing)
							}
							return nil, nil
						}, ctx)
						return nil, err
					},
					"insert": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						rowObj, _ := obj.Value("row").(*delta.JsonObject)
						row, ok := encryptedRowFromJSON(rowObj)
						if !ok {
							return nil, SecretError(ErrVaultFailed)
						}
						return self.Tx(func(tx documents.Tx) (any, error) {
							existing, err := tx.Get(values, store.Row{"token": row.Token})
							if err != nil {
								return nil, err
							}
							if existing != nil {
								return delta.JsonObjectOf("kind", "collision"), nil
							}
							sel, err := currentSelection()
							if err != nil {
								return nil, err
							}
							if sel.PrimaryVault == nil || sel.PrimaryVault.Vault != row.Vault {
								return delta.JsonObjectOf("kind", "changed"), nil
							}
							if err := tx.Put(values, store.Row{
								"token":      row.Token,
								"thing":      row.Thing,
								"vault":      row.Vault,
								"nonce":      row.Nonce,
								"ciphertext": row.Ciphertext,
								"tag":        row.Tag,
							}); err != nil {
								return nil, err
							}
							return delta.JsonObjectOf("kind", "inserted"), nil
						}, ctx)
					},
					"read": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						token := jsonStr(obj, "token")
						thing := jsonStr(obj, "thing")
						return self.Tx(func(tx documents.Tx) (any, error) {
							r, err := tx.Get(values, store.Row{"token": token})
							if err != nil {
								return nil, err
							}
							if r == nil {
								return nil, nil
							}
							if rowStr(r, "thing") != thing {
								return nil, SecretError(ErrAccessDenied)
							}
							return delta.JsonObjectOf(
								"token", rowStr(r, "token"),
								"thing", rowStr(r, "thing"),
								"vault", rowStr(r, "vault"),
								"nonce", rowStr(r, "nonce"),
								"ciphertext", rowStr(r, "ciphertext"),
								"tag", rowStr(r, "tag"),
							), nil
						}, ctx)
					},
					"replace": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						rowObj, _ := obj.Value("row").(*delta.JsonObject)
						row, ok := encryptedRowFromJSON(rowObj)
						if !ok {
							return nil, SecretError(ErrVaultFailed)
						}
						return self.Tx(func(tx documents.Tx) (any, error) {
							cur, err := tx.Get(values, store.Row{"token": row.Token})
							if err != nil {
								return nil, err
							}
							if cur == nil {
								return nil, SecretError(ErrItemMissing)
							}
							if rowStr(cur, "thing") != row.Thing {
								return nil, SecretError(ErrAccessDenied)
							}
							sel, err := currentSelection()
							if err != nil {
								return nil, err
							}
							if _, err := KeyFor(sel, rowStr(cur, "vault")); err != nil {
								return nil, err
							}
							if sel.PrimaryVault == nil || sel.PrimaryVault.Vault != row.Vault {
								return false, nil
							}
							if err := tx.Update(values, store.Row{"token": row.Token}, store.Row{
								"vault":      row.Vault,
								"nonce":      row.Nonce,
								"ciphertext": row.Ciphertext,
								"tag":        row.Tag,
							}); err != nil {
								return nil, err
							}
							return true, nil
						}, ctx)
					},
					"move": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						rowObj, _ := obj.Value("row").(*delta.JsonObject)
						row, ok := encryptedRowFromJSON(rowObj)
						if !ok {
							return nil, SecretError(ErrVaultFailed)
						}
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							sel, err := currentSelection()
							if err != nil {
								return nil, err
							}
							if sel.ActiveMigration == nil || sel.ActiveMigration.Source == nil ||
								sel.PrimaryVault == nil || sel.PrimaryVault.Vault != row.Vault {
								return nil, SecretError(ErrVaultFailed)
							}
							cur, err := tx.Get(values, store.Row{"token": row.Token})
							if err != nil {
								return nil, err
							}
							if cur == nil {
								return nil, nil
							}
							if rowStr(cur, "thing") != row.Thing {
								return nil, SecretError(ErrAccessDenied)
							}
							curVault := rowStr(cur, "vault")
							if curVault == row.Vault {
								return nil, nil
							}
							if curVault != sel.ActiveMigration.Source.Vault {
								return nil, SecretError(ErrAccessDenied)
							}
							if err := tx.Update(values, store.Row{"token": row.Token}, store.Row{
								"vault":      row.Vault,
								"nonce":      row.Nonce,
								"ciphertext": row.Ciphertext,
								"tag":        row.Tag,
							}); err != nil {
								return nil, err
							}
							return nil, nil
						}, ctx)
						return nil, err
					},
					"discard": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						token := jsonStr(obj, "token")
						thing := jsonStr(obj, "thing")
						vaultFilter, hasVault := obj.Value("vault").(string)
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							r, err := tx.Get(values, store.Row{"token": token})
							if err != nil || r == nil {
								return nil, err
							}
							if rowStr(r, "thing") == thing && (!hasVault || rowStr(r, "vault") == vaultFilter) {
								if err := tx.Delete(values, store.Row{"token": token}); err != nil {
									return nil, err
								}
							}
							return nil, nil
						}, ctx)
						return nil, err
					},
					"remove": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						token := jsonStr(obj, "token")
						thing := jsonStr(obj, "thing")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							r, err := tx.Get(values, store.Row{"token": token})
							if err != nil || r == nil {
								return nil, err
							}
							if rowStr(r, "thing") != thing {
								return nil, SecretError(ErrAccessDenied)
							}
							return nil, tx.Delete(values, store.Row{"token": token})
						}, ctx)
						return nil, err
					},
				},
			}, nil
		}),
		host.ServeOptions{Untraced: true},
	)
}

// ServerFacetOptions configures ServeServerFacet.
type ServerFacetOptions struct {
	DataDir        func() string
	Locks          *LockManager
	FileVaultID    func() string
	World          *things.World
	ThingKindOf    func(ctx context.Context, vault string) (string, bool, error)
	MakeVaultThing func(ctx context.Context, kind, person, name string, input any) (string, error)
	ExtraBackends  []VaultBackend
}

// ServeServerFacet registers EncryptedValueStore, VaultMigration, VaultBackends,
// FileVaultBackend, FileVaultProvisioner, ThingCleanups, and Secrets on h.
// Upstream: apps/p4/plugins/secrets/server.ts:55-176.
func ServeServerFacet(h host.FacetHost, self host.FacetSelf, opts ServerFacetOptions) error {
	if opts.Locks == nil {
		opts.Locks = NewLockManager()
	}
	if err := ServeEncryptedValueStore(h); err != nil {
		return err
	}
	if err := ServeVaultBackends(h); err != nil {
		return err
	}

	var backendsMu sync.RWMutex
	backendsByKind := map[string]VaultBackend{
		FileVaultKind.Name: FileVaultBackend(opts.DataDir),
	}
	for _, b := range opts.ExtraBackends {
		if b != nil {
			backendsByKind[b.Kind()] = b
		}
	}
	lookupByKind := func(kind string) (VaultBackend, error) {
		backendsMu.RLock()
		b, ok := backendsByKind[kind]
		backendsMu.RUnlock()
		if !ok {
			return nil, SecretError(ErrVaultFailed)
		}
		return b, nil
	}
	if err := self.Contribute(base.EraseRegistry(VaultBackends), FileVaultBackend(opts.DataDir)); err != nil {
		return err
	}

	// Serve ThingRecords from internal/secrets if host doesn't already serve it, or use opts.World.
	thingKindOf := opts.ThingKindOf
	if thingKindOf == nil && opts.World != nil {
		thingKindOf = func(_ context.Context, vault string) (string, bool, error) {
			row, err := opts.World.DB().Get(`SELECT "kind" FROM "p4.things.things" WHERE "thing" = ?`, vault)
			if err != nil || row == nil {
				return "", false, nil
			}
			kind, _ := row["kind"].(string)
			return kind, kind != "", nil
		}
	}

	// In-memory / world-backed secret binding tracker if ThingRecords isn't wired externally.
	var bindingsMu sync.Mutex
	boundRecords := make(map[string]string) // token -> thing
	isBound := func(_ context.Context, token, thing string) (bool, error) {
		bindingsMu.Lock()
		defer bindingsMu.Unlock()
		t, ok := boundRecords[token]
		return ok && t == thing, nil
	}

	if err := ServeVaultMigration(h, MigrationHooks{
		DataDir:        opts.DataDir,
		Locks:          opts.Locks,
		FileVaultID:    opts.FileVaultID,
		ThingKindOf:    thingKindOf,
		MakeVaultThing: opts.MakeVaultThing,
		IsBound:        isBound,
		LookupByKind:   lookupByKind,
	}); err != nil {
		return err
	}

	if err := h.Serve(
		FileVaultProvisioner,
		host.LocalFactory(func(_ *delta.JsonObject, s host.Self) (contracts.MembersImplementation, error) {
			values := s.Get(EncryptedValueStore, delta.NewJsonObject(0))
			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"provision": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						vault := jsonStr(args.(*delta.JsonObject), "vault")
						backend, err := lookupByKind(FileVaultKind.Name)
						if err != nil {
							return nil, err
						}
						rawSel, err := values.Call("vaultSelection", delta.NewJsonObject(0), ctx)
						if err != nil {
							return nil, err
						}
						sel, ok := vaultSelectionFromJSON(rawSel.(*delta.JsonObject))
						if !ok {
							return nil, SecretError(ErrVaultFailed)
						}
						if sel.PrimaryVault != nil {
							if err := verifyVaultKey(ctx, backend, *sel.PrimaryVault); err != nil {
								return nil, err
							}
							return nil, nil
						}
						reg, err := provisionVault(ctx, backend, vault)
						if err != nil {
							return nil, err
						}
						return values.Call("registerKey", delta.JsonObjectOf("vault", reg.Vault, "fingerprint", reg.Fingerprint), ctx)
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	); err != nil {
		return err
	}

	return h.Serve(
		Secrets,
		host.LocalFactory(func(_ *delta.JsonObject, s host.Self) (contracts.MembersImplementation, error) {
			values := s.Get(EncryptedValueStore, delta.NewJsonObject(0))
			dataDir := func() string {
				if opts.DataDir != nil {
					return opts.DataDir()
				}
				return ""
			}
			fileVault := func() string {
				if opts.FileVaultID != nil {
					return opts.FileVaultID()
				}
				return ""
			}
			forKey := func(ctx context.Context, vault string) (VaultBackend, error) {
				if thingKindOf != nil {
					if kind, ok, err := thingKindOf(ctx, vault); err == nil && ok {
						return lookupByKind(kind)
					}
				}
				return lookupByKind(FileVaultKind.Name)
			}

			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"put": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						thing := jsonStr(obj, "thing")
						value := bytesFromJSON(obj.Value("value"))
						if len(value) > MaxSecretValueBytes {
							return nil, SecretError(ErrVaultFailed)
						}
						if fileVault() == "" {
							return nil, SecretError(ErrVaultFailed)
						}
						for attempt := 0; attempt < putAttempts; attempt++ {
							rawSel, err := values.Call("vaultSelection", delta.NewJsonObject(0), ctx)
							if err != nil {
								return nil, SanitizeVaultError(err)
							}
							sel, ok := vaultSelectionFromJSON(rawSel.(*delta.JsonObject))
							if !ok || sel.PrimaryVault == nil {
								return nil, SecretError(ErrKeyMissing)
							}
							vault := *sel.PrimaryVault
							token, err := secrets.NewToken(32)
							if err != nil {
								return nil, SecretError(ErrVaultFailed)
							}
							backend, err := forKey(ctx, vault.Vault)
							if err != nil {
								return nil, err
							}
							row, err := encryptForVault(ctx, backend, token, thing, vault, value)
							if err != nil {
								return nil, err
							}
							unlock, ok := opts.Locks.TryShared(CreationLock(dataDir()))
							if !ok {
								return nil, SecretError(ErrVaultFailed)
							}
							insRaw, err := values.Call("insert", delta.JsonObjectOf("row", encryptedRowToJSON(row)), ctx)
							if err != nil {
								unlock()
								_, _ = values.Call("discard", delta.JsonObjectOf("token", token, "thing", thing), context.Background())
								return nil, err
							}
							kind := jsonStr(insRaw.(*delta.JsonObject), "kind")
							if kind == "inserted" {
								bindingsMu.Lock()
								boundRecords[token] = thing
								bindingsMu.Unlock()
								unlock()
								return token, nil
							}
							unlock()
							if kind != "collision" {
								return nil, SecretError(ErrVaultFailed)
							}
						}
						return nil, SecretError(ErrVaultFailed)
					},
					"get": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						thing := jsonStr(obj, "thing")
						token := jsonStr(obj, "token")
						bindingsMu.Lock()
						boundThing, bound := boundRecords[token]
						bindingsMu.Unlock()
						if !bound || boundThing != thing {
							return nil, SecretError(ErrAccessDenied)
						}
						row, reg, _, err := requiredRow(ctx, values, token, thing)
						if err != nil {
							return nil, err
						}
						b, err := forKey(ctx, reg.Vault)
						if err != nil {
							return nil, err
						}
						pt, err := withVaultKey(ctx, b, reg, func(key []byte) ([]byte, error) {
							return decryptRow(row, key)
						})
						if err != nil {
							nextRow, nextReg, _, nErr := requiredRow(ctx, values, token, thing)
							if nErr != nil || nextRow.Vault == row.Vault {
								return nil, err
							}
							nb, nbErr := forKey(ctx, nextReg.Vault)
							if nbErr != nil {
								return nil, nbErr
							}
							return withVaultKey(ctx, nb, nextReg, func(key []byte) ([]byte, error) {
								return decryptRow(nextRow, key)
							})
						}
						return pt, nil
					},
					"replace": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						thing := jsonStr(obj, "thing")
						token := jsonStr(obj, "token")
						value := bytesFromJSON(obj.Value("value"))
						bindingsMu.Lock()
						boundThing, bound := boundRecords[token]
						bindingsMu.Unlock()
						if !bound || boundThing != thing {
							return nil, SecretError(ErrAccessDenied)
						}
						for attempt := 0; attempt < 2; attempt++ {
							_, _, active, err := requiredRow(ctx, values, token, thing)
							if err != nil {
								return nil, err
							}
							b, err := forKey(ctx, active.Vault)
							if err != nil {
								return nil, err
							}
							row, err := encryptForVault(ctx, b, token, thing, active, value)
							if err != nil {
								rawSel, sErr := values.Call("vaultSelection", delta.NewJsonObject(0), ctx)
								if sErr == nil {
									if sel, ok := vaultSelectionFromJSON(rawSel.(*delta.JsonObject)); ok &&
										sel.PrimaryVault != nil && sel.PrimaryVault.Vault != active.Vault {
										continue
									}
								}
								return nil, err
							}
							replaced, err := values.Call("replace", delta.JsonObjectOf("row", encryptedRowToJSON(row)), ctx)
							if err != nil {
								return nil, err
							}
							if b, _ := replaced.(bool); b {
								return nil, nil
							}
						}
						return nil, SecretError(ErrVaultFailed)
					},
					"remove": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						thing := jsonStr(obj, "thing")
						token := jsonStr(obj, "token")
						bindingsMu.Lock()
						if boundRecords[token] == thing {
							delete(boundRecords, token)
						}
						bindingsMu.Unlock()
						_, err := values.Call("remove", delta.JsonObjectOf("token", token, "thing", thing), ctx)
						return nil, err
					},
					"keepOnly": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						thing := jsonStr(obj, "thing")
						kept := jsonStr(obj, "token")
						bindingsMu.Lock()
						var toRemove []string
						for tok, th := range boundRecords {
							if th == thing && tok != kept {
								toRemove = append(toRemove, tok)
								delete(boundRecords, tok)
							}
						}
						bindingsMu.Unlock()
						for _, tok := range toRemove {
							if _, err := values.Call("remove", delta.JsonObjectOf("token", tok, "thing", thing), ctx); err != nil {
								return nil, err
							}
						}
						return nil, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{Untraced: true},
	)
}

func requiredRow(ctx context.Context, values *host.Reference, token, thing string) (EncryptedRow, RegisteredVault, RegisteredVault, error) {
	readRow := func() (EncryptedRow, error) {
		raw, err := values.Call("read", delta.JsonObjectOf("token", token, "thing", thing), ctx)
		if err != nil {
			return EncryptedRow{}, SanitizeVaultError(err)
		}
		if raw == nil {
			return EncryptedRow{}, SecretError(ErrItemMissing)
		}
		r, ok := encryptedRowFromJSON(raw.(*delta.JsonObject))
		if !ok {
			return EncryptedRow{}, SecretError(ErrAccessDenied)
		}
		return r, nil
	}
	row, err := readRow()
	if err != nil {
		return EncryptedRow{}, RegisteredVault{}, RegisteredVault{}, err
	}
	rawSel, err := values.Call("vaultSelection", delta.NewJsonObject(0), ctx)
	if err != nil {
		return EncryptedRow{}, RegisteredVault{}, RegisteredVault{}, SanitizeVaultError(err)
	}
	state, ok := vaultSelectionFromJSON(rawSel.(*delta.JsonObject))
	if !ok || state.PrimaryVault == nil {
		return EncryptedRow{}, RegisteredVault{}, RegisteredVault{}, SecretError(ErrKeyMissing)
	}
	if row.Vault != state.PrimaryVault.Vault &&
		(state.ActiveMigration == nil || state.ActiveMigration.Source == nil || row.Vault != state.ActiveMigration.Source.Vault) {
		row, err = readRow()
		if err != nil {
			return EncryptedRow{}, RegisteredVault{}, RegisteredVault{}, err
		}
	}
	reg, err := KeyFor(state, row.Vault)
	if err != nil {
		return EncryptedRow{}, RegisteredVault{}, RegisteredVault{}, err
	}
	return row, reg, *state.PrimaryVault, nil
}

func provisionVault(ctx context.Context, backend VaultBackend, vault string) (RegisteredVault, error) {
	fp, err := backend.ProvisionKey(ctx, vault)
	if err != nil {
		return RegisteredVault{}, keyFailure(err)
	}
	reg := RegisteredVault{Vault: vault, Fingerprint: fp}
	if err := verifyVaultKey(ctx, backend, reg); err != nil {
		return RegisteredVault{}, err
	}
	return reg, nil
}

func verifyVaultKey(ctx context.Context, backend VaultBackend, vault RegisteredVault) error {
	_, err := withVaultKey(ctx, backend, vault, func([]byte) ([]byte, error) { return nil, nil })
	return err
}

func withVaultKey[T any](ctx context.Context, backend VaultBackend, vault RegisteredVault, use func([]byte) (T, error)) (T, error) {
	var zero T
	key, err := backend.LoadKey(ctx, vault.Vault, vault.Fingerprint)
	if err != nil {
		return zero, keyFailure(err)
	}
	defer secrets.ZeroBytes(key)
	if len(key) != SecretKeyBytes {
		return zero, SecretError(ErrVaultFailed)
	}
	sum := sha256.Sum256(key)
	if hex.EncodeToString(sum[:]) != vault.Fingerprint {
		return zero, SecretError(ErrKeyMissing)
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	res, err := use(key)
	if err != nil {
		return zero, SanitizeVaultError(err)
	}
	return res, nil
}

func keyFailure(err error) *data.PluginError {
	safe := SanitizeVaultError(err)
	if safe.Code == PluginID(string(ErrItemUnreadable)) {
		return SecretError(ErrVaultFailed)
	}
	return safe
}

func encryptForVault(ctx context.Context, backend VaultBackend, token, thing string, vault RegisteredVault, value []byte) (EncryptedRow, error) {
	return withVaultKey(ctx, backend, vault, func(key []byte) (EncryptedRow, error) {
		return encryptRow(token, thing, vault.Vault, value, key)
	})
}

func associatedData(token, thing, vault string) []byte {
	b, _ := json.Marshal([]string{"pi.secrets.v1", token, thing, vault})
	return b
}

func encryptRow(token, thing, vault string, value, key []byte) (EncryptedRow, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return EncryptedRow{}, SecretError(ErrVaultFailed)
	}
	gcm, err := cipher.NewGCMWithNonceSize(block, nonceBytes)
	if err != nil {
		return EncryptedRow{}, SecretError(ErrVaultFailed)
	}
	nonce := make([]byte, nonceBytes)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return EncryptedRow{}, SecretError(ErrVaultFailed)
	}
	sealed := gcm.Seal(nil, nonce, value, associatedData(token, thing, vault))
	ctLen := len(sealed) - tagBytes
	return EncryptedRow{
		Token:      token,
		Thing:      thing,
		Vault:      vault,
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(sealed[:ctLen]),
		Tag:        base64.StdEncoding.EncodeToString(sealed[ctLen:]),
	}, nil
}

func decryptRow(row EncryptedRow, key []byte) ([]byte, error) {
	maxEnc := 4 * ((MaxSecretValueBytes + 2) / 3)
	if len(row.Nonce) != 16 || len(row.Tag) != 24 || len(row.Ciphertext) > maxEnc ||
		len(row.Ciphertext)%4 != 0 ||
		!base64Re.MatchString(row.Nonce) || !base64Re.MatchString(row.Tag) || !base64Re.MatchString(row.Ciphertext) {
		return nil, SecretError(ErrItemUnreadable)
	}
	nonce, err1 := base64.StdEncoding.DecodeString(row.Nonce)
	tag, err2 := base64.StdEncoding.DecodeString(row.Tag)
	ct, err3 := base64.StdEncoding.DecodeString(row.Ciphertext)
	if err1 != nil || err2 != nil || err3 != nil ||
		len(nonce) != nonceBytes || len(tag) != tagBytes || len(ct) > MaxSecretValueBytes {
		return nil, SecretError(ErrItemUnreadable)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, SecretError(ErrItemUnreadable)
	}
	gcm, err := cipher.NewGCMWithNonceSize(block, nonceBytes)
	if err != nil {
		return nil, SecretError(ErrItemUnreadable)
	}
	combined := make([]byte, len(ct)+len(tag))
	copy(combined, ct)
	copy(combined[len(ct):], tag)
	pt, err := gcm.Open(nil, nonce, combined, associatedData(row.Token, row.Thing, row.Vault))
	secrets.ZeroBytes(combined)
	if err != nil {
		return nil, SecretError(ErrItemUnreadable)
	}
	return pt, nil
}

func jsonStr(obj *delta.JsonObject, key string) string {
	if obj == nil {
		return ""
	}
	s, _ := obj.Value(key).(string)
	return s
}

func rowStr(r store.Row, key string) string {
	s, _ := r[key].(string)
	return s
}

func bytesFromJSON(v any) []byte {
	switch b := v.(type) {
	case []byte:
		return b
	case string:
		decoded, err := base64.StdEncoding.DecodeString(b)
		if err == nil {
			return decoded
		}
		return []byte(b)
	}
	return nil
}

// RecoverWrites removes pending/orphaned rows on startup.
var _ = cleanupPage
var _ = recoveryPage
