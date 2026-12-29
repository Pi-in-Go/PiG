package roamsecrets

import (
	"context"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

const movePage = 16

// VaultMigration is the server-private local contract `pi.secrets.vault-migration` v2.
// Upstream: apps/p4/plugins/secrets/vault-migration.ts:30-43.
var VaultMigration = mustLocalContract(PluginID("vault-migration"), contracts.LocalDeclaration{
	Version: 2,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("status", contracts.NewMethod(contracts.Obj(), VaultSelectionSchema)),
		contracts.Mem("prepare", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("kind", contracts.Str()),
				contracts.Prop("person", contracts.Str()),
				contracts.Prop("name", contracts.Str(contracts.Min(1), contracts.Max(200))),
				contracts.Prop("input", contracts.Unknown()),
			),
			VaultSelectionSchema,
		)),
		contracts.Mem("cancel", contracts.NewMethod(contracts.Obj())),
		contracts.Mem("switchVault", contracts.NewMethod(contracts.Obj(), VaultSelectionSchema)),
		contracts.Mem("finish", contracts.NewMethod(contracts.Obj())),
	},
})

// CreationLock returns the lock name serializing secret creation commit against
// active-vault cutover (`pi.secrets.creation:<dataDir>`).
// Upstream: apps/p4/plugins/secrets/vault-migration.ts:46-48.
func CreationLock(dataDir string) string {
	return PluginID("creation") + ":" + dataDir
}

// VaultMigrationLock returns the control lock name for a data directory.
// Upstream: apps/p4/plugins/secrets/vault-migration.ts:63.
func VaultMigrationLock(dataDir string) string {
	return PluginID("vault-migration") + ":" + dataDir
}

// LockManager implements named shared/exclusive locks (Go equivalent of navigator.locks).
type LockManager struct {
	mu    sync.Mutex
	locks map[string]*namedLock
}

type namedLock struct {
	mu sync.RWMutex
}

// NewLockManager constructs a LockManager.
func NewLockManager() *LockManager {
	return &LockManager{locks: make(map[string]*namedLock)}
}

func (m *LockManager) get(name string) *namedLock {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.locks[name]
	if !ok {
		l = &namedLock{}
		m.locks[name] = l
	}
	return l
}

// TryShared attempts to acquire a shared lock immediately without blocking.
// Returns an unlock function and true if acquired, or (nil, false) if held exclusively.
func (m *LockManager) TryShared(name string) (func(), bool) {
	l := m.get(name)
	if !l.mu.TryRLock() {
		return nil, false
	}
	return l.mu.RUnlock, true
}

// AcquireExclusive acquires an exclusive lock, respecting ctx cancellation.
func (m *LockManager) AcquireExclusive(ctx context.Context, name string) (func(), error) {
	l := m.get(name)
	acquired := make(chan struct{})
	cancelWait := make(chan struct{})
	go func() {
		l.mu.Lock()
		select {
		case <-cancelWait:
			l.mu.Unlock()
		default:
			close(acquired)
		}
	}()
	select {
	case <-acquired:
		return l.mu.Unlock, nil
	case <-ctx.Done():
		close(cancelWait)
		return nil, ctx.Err()
	}
}

// MigrationHooks abstracts Things / OneThing / Records queries used by VaultMigration.
type MigrationHooks struct {
	DataDir        func() string
	Locks          *LockManager
	FileVaultID    func() string
	ThingKindOf    func(ctx context.Context, vault string) (string, bool, error)
	MakeVaultThing func(ctx context.Context, kind, person, name string, input any) (string, error)
	PendingFlush   func(ctx context.Context) error
	IsBound        func(ctx context.Context, token, thing string) (bool, error)
	LookupByKind   func(kind string) (VaultBackend, error)
}

// ServeVaultMigration serves VaultMigration (`pi.secrets.vault-migration` v2) on h.
// Upstream: apps/p4/plugins/secrets/vault-migration.ts:51-159.
func ServeVaultMigration(h host.FacetHost, hooks MigrationHooks) error {
	if hooks.Locks == nil {
		hooks.Locks = NewLockManager()
	}
	dataDir := func() string {
		if hooks.DataDir != nil {
			return hooks.DataDir()
		}
		return ""
	}
	forVault := func(ctx context.Context, self host.Self, vault string) (VaultBackend, error) {
		if hooks.ThingKindOf != nil {
			kind, ok, err := hooks.ThingKindOf(ctx, vault)
			if err != nil || !ok {
				return nil, SecretError(ErrVaultFailed)
			}
			if hooks.LookupByKind != nil {
				return hooks.LookupByKind(kind)
			}
			return lookupBackendByKind(self, kind)
		}
		return nil, SecretError(ErrVaultFailed)
	}
	forKey := func(ctx context.Context, self host.Self, vault string) (VaultBackend, error) {
		if hooks.ThingKindOf != nil {
			if kind, ok, err := hooks.ThingKindOf(ctx, vault); err == nil && ok {
				if hooks.LookupByKind != nil {
					return hooks.LookupByKind(kind)
				}
				return lookupBackendByKind(self, kind)
			}
		}
		// Compatibility fallback for interrupted seed / removed file Thing.
		if hooks.LookupByKind != nil {
			return hooks.LookupByKind(FileVaultKind.Name)
		}
		return lookupBackendByKind(self, FileVaultKind.Name)
	}

	return h.Serve(
		VaultMigration,
		host.LocalFactory(func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			values := self.Get(EncryptedValueStore, delta.NewJsonObject(0))
			runtimeReg := self.Registry(base.EraseRegistry(base.ServerRuntimeRegistry))
			resolvedDataDir := func() string {
				if d := dataDir(); d != "" {
					return d
				}
				if rt, ok := runtimeReg.Value().(*base.ServerRuntime); ok && rt != nil {
					return rt.DataDir
				}
				return ""
			}
			withControl := func(ctx context.Context, fn func() (delta.JsonValue, error)) (delta.JsonValue, error) {
				unlock, err := hooks.Locks.AcquireExclusive(ctx, VaultMigrationLock(resolvedDataDir()))
				if err != nil {
					return nil, err
				}
				defer unlock()
				return fn()
			}

			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"status": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return values.Call("vaultSelection", delta.NewJsonObject(0), ctx)
					},
					"prepare": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						kind := jsonStr(obj, "kind")
						person := jsonStr(obj, "person")
						name := jsonStr(obj, "name")
						var input any
						if obj != nil {
							input = obj.Value("input")
						}
						return withControl(ctx, func() (delta.JsonValue, error) {
							rawSel, err := values.Call("vaultSelection", delta.NewJsonObject(0), ctx)
							if err != nil {
								return nil, err
							}
							state, ok := vaultSelectionFromJSON(rawSel.(*delta.JsonObject))
							if !ok {
								return nil, SecretError(ErrVaultFailed)
							}
							if state.ActiveMigration == nil {
								seedVault := ""
								if hooks.FileVaultID != nil {
									seedVault = hooks.FileVaultID()
								}
								if state.PrimaryVault == nil || seedVault == "" {
									return nil, SecretError(ErrVaultFailed)
								}
								if hooks.LookupByKind != nil {
									if _, err := hooks.LookupByKind(kind); err != nil {
										return nil, err
									}
								} else if _, err := lookupBackendByKind(self, kind); err != nil {
									return nil, err
								}
								if hooks.MakeVaultThing == nil {
									return nil, SecretError(ErrVaultFailed)
								}
								vault, err := hooks.MakeVaultThing(ctx, kind, person, name, input)
								if err != nil {
									return nil, err
								}
								advRaw, err := values.Call("advance", vaultSelectionChangeToJSON(VaultSelectionChange{
									Kind:  "prepare",
									Vault: vault,
								}), ctx)
								if err != nil {
									return nil, err
								}
								state, ok = vaultSelectionFromJSON(advRaw.(*delta.JsonObject))
								if !ok {
									return nil, SecretError(ErrVaultFailed)
								}
							}
							if state.ActiveMigration == nil || state.PrimaryVault == nil {
								return nil, SecretError(ErrVaultFailed)
							}
							var vaultID string
							var fp *string
							if state.ActiveMigration.Source != nil {
								vaultID = state.PrimaryVault.Vault
								s := state.PrimaryVault.Fingerprint
								fp = &s
							} else if state.ActiveMigration.Target != nil {
								vaultID = state.ActiveMigration.Target.Vault
								fp = state.ActiveMigration.Target.Fingerprint
							}
							backend, err := forVault(ctx, self, vaultID)
							if err != nil {
								return nil, err
							}
							if backend.Kind() != kind {
								return nil, SecretError(ErrVaultFailed)
							}
							if fp != nil {
								if err := verifyVaultKey(ctx, backend, RegisteredVault{Vault: vaultID, Fingerprint: *fp}); err != nil {
									return nil, err
								}
								return vaultSelectionToJSON(state), nil
							}
							reg, err := provisionVault(ctx, backend, vaultID)
							if err != nil {
								return nil, err
							}
							return values.Call("advance", vaultSelectionChangeToJSON(VaultSelectionChange{
								Kind:   "verify",
								Target: &reg,
							}), ctx)
						})
					},
					"cancel": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return withControl(ctx, func() (delta.JsonValue, error) {
							_, err := values.Call("advance", vaultSelectionChangeToJSON(VaultSelectionChange{Kind: "cancel"}), ctx)
							return nil, err
						})
					},
					"switchVault": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return withControl(ctx, func() (delta.JsonValue, error) {
							rawSel, err := values.Call("vaultSelection", delta.NewJsonObject(0), ctx)
							if err != nil {
								return nil, err
							}
							state, ok := vaultSelectionFromJSON(rawSel.(*delta.JsonObject))
							if !ok || state.ActiveMigration == nil {
								return nil, SecretError(ErrVaultFailed)
							}
							if state.ActiveMigration.Source != nil {
								return vaultSelectionToJSON(state), nil
							}
							target := state.ActiveMigration.Target
							if target == nil || target.Fingerprint == nil {
								return nil, SecretError(ErrVaultFailed)
							}
							backend, err := forVault(ctx, self, target.Vault)
							if err != nil {
								return nil, err
							}
							if err := verifyVaultKey(ctx, backend, RegisteredVault{Vault: target.Vault, Fingerprint: *target.Fingerprint}); err != nil {
								return nil, err
							}
							unlockCreation, err := hooks.Locks.AcquireExclusive(ctx, CreationLock(resolvedDataDir()))
							if err != nil {
								return nil, err
							}
							defer unlockCreation()
							if hooks.PendingFlush != nil {
								if err := hooks.PendingFlush(ctx); err != nil {
									return nil, err
								}
							}
							if _, err := forVault(ctx, self, target.Vault); err != nil {
								return nil, err
							}
							return values.Call("advance", vaultSelectionChangeToJSON(VaultSelectionChange{Kind: "switch"}), ctx)
						})
					},
					"finish": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return withControl(ctx, func() (delta.JsonValue, error) {
							rawSel, err := values.Call("vaultSelection", delta.NewJsonObject(0), ctx)
							if err != nil {
								return nil, err
							}
							state, ok := vaultSelectionFromJSON(rawSel.(*delta.JsonObject))
							if !ok {
								return nil, SecretError(ErrVaultFailed)
							}
							if state.ActiveMigration == nil {
								return nil, nil
							}
							if state.ActiveMigration.Source == nil || state.PrimaryVault == nil {
								return nil, SecretError(ErrVaultFailed)
							}
							if err := moveCiphertext(ctx, values, hooks.IsBound, func(v string) (VaultBackend, error) {
								return forKey(ctx, self, v)
							}, state); err != nil {
								return nil, err
							}
							if _, err := values.Call("advance", vaultSelectionChangeToJSON(VaultSelectionChange{Kind: "complete"}), ctx); err != nil {
								return nil, err
							}
							return nil, nil
						})
					},
				},
			}, nil
		}),
		host.ServeOptions{Untraced: true},
	)
}

func moveCiphertext(
	ctx context.Context,
	values *host.Reference,
	isBound func(ctx context.Context, token, thing string) (bool, error),
	forKey func(vault string) (VaultBackend, error),
	state VaultSelection,
) error {
	active := *state.PrimaryVault
	allQuery := values.Queries("rows")["all"]
	if allQuery == nil {
		return SecretError(ErrVaultFailed)
	}
	var after *string
	for {
		var opts contracts.QueryPageOptions
		if after != nil {
			opts.After = after
		}
		page, err := allQuery.Page(delta.NewJsonObject(0), movePage, ctx, opts)
		if err != nil {
			return err
		}
		for _, item := range page.Items {
			rowObj, _ := item.(*delta.JsonObject)
			row, ok := encryptedRowFromJSON(rowObj)
			if !ok {
				continue
			}
			bound := true
			if isBound != nil {
				bound, err = isBound(ctx, row.Token, row.Thing)
				if err != nil {
					return err
				}
			}
			if !bound {
				if row.Vault != active.Vault {
					if _, err := values.Call("discard", delta.JsonObjectOf(
						"token", row.Token,
						"thing", row.Thing,
						"vault", row.Vault,
					), ctx); err != nil {
						return err
					}
				}
				continue
			}
			reg, err := KeyFor(state, row.Vault)
			if err != nil {
				return err
			}
			srcBackend, err := forKey(reg.Vault)
			if err != nil {
				return err
			}
			plaintext, err := withVaultKey(ctx, srcBackend, reg, func(key []byte) ([]byte, error) {
				return decryptRow(row, key)
			})
			if err != nil {
				return err
			}
			func() {
				defer secrets.ZeroBytes(plaintext)
				if row.Vault == active.Vault {
					return
				}
				dstBackend, dErr := forKey(active.Vault)
				if dErr != nil {
					err = dErr
					return
				}
				nextRow, eErr := encryptForVault(ctx, dstBackend, row.Token, row.Thing, active, plaintext)
				if eErr != nil {
					err = eErr
					return
				}
				_, err = values.Call("move", delta.JsonObjectOf("row", encryptedRowToJSON(nextRow)), ctx)
			}()
			if err != nil {
				return err
			}
		}
		if page.Next == nil || *page.Next == "" {
			return nil
		}
		after = page.Next
	}
}

var _ = things.MakersPlugin
