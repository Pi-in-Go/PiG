package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
)

// Tables and persistent document for ModelProviderStore.
// Upstream: apps/p4/plugins/providers/model-provider-store.ts:66-111.
var (
	// RowsTable is `p4.providers.model-providers` v1 (key: provider).
	RowsTable = mustDefineTable(PluginID("model-providers"), store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{
			store.Col("provider", store.Str()),
			store.Col("providerType", store.Str()),
			store.Col("method", store.Json(SignInMethodSchema, store.JsonColumnOptions{Version: 1})),
			store.Col("token", store.Str()),
			store.Col("revision", store.Str()),
			store.Col("failedAt", store.Int()),
			store.Col("models", store.Json(contracts.Union([]contracts.Schema{contracts.Arr(contracts.Str()), contracts.Nul()}), store.JsonColumnOptions{Version: 1})),
			store.Col("holder", store.Str()),
		},
		Key: []string{"provider"},
	})

	// DeviceTable is `p4.providers.device` v1 (key: slot).
	DeviceTable = mustDefineTable(PluginID("device"), store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{
			store.Col("slot", store.Str()),
			store.Col("device", store.Str()),
		},
		Key: []string{"slot"},
	})

	// PendingCredentialsTable is `p4.providers.pending-credentials` v1 (key: provider).
	PendingCredentialsTable = mustDefineTable(PluginID("pending-credentials"), store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{
			store.Col("provider", store.Str()),
			store.Col("operation", store.Str()),
			store.Col("signIn", store.Bool()),
			store.Col("expectedRevision", store.Str()),
			store.Col("change", store.Json(ProviderChangeSchema, store.JsonColumnOptions{Version: 1})),
		},
		Key: []string{"provider"},
	})

	// CredentialRecoveryDoc is the persisted document `p4.providers.credential-recovery` v1.
	CredentialRecoveryDoc = mustDefineState(PluginID("credential-recovery"), documents.DocumentOptions{
		Schema:         contracts.Obj(contracts.Prop("incarnation", contracts.Str())),
		Version:        1,
		Initial:        func() *delta.JsonObject { return delta.JsonObjectOf("incarnation", "") },
		Persist:        true,
		CheckpointWhen: func(*delta.JsonObject, []delta.Op, documents.CheckpointInfo) bool { return true },
	})
)

func mustDefineTable(name string, opts store.TableOptions) *store.TableDefinition {
	def, err := store.DefineTable(name, opts)
	if err != nil {
		panic(fmt.Sprintf("providers: define table %s: %v", name, err))
	}
	return def
}

func mustDefineState(name string, opts documents.DocumentOptions) *documents.DocumentDefinition {
	def, err := documents.DefineDocument(name, opts)
	if err != nil {
		panic(fmt.Sprintf("providers: define state %s: %v", name, err))
	}
	return def
}

const (
	piDeviceSlot = "pi"
	// RetryAfter is how long a model provider whose refresh failed is refused at once before retrying.
	RetryAfter = 2 * time.Minute
	// WaitTimeout bounds waiting for an existing refresh or credential replacement.
	WaitTimeout = 60 * time.Second
	// PollInterval is how often a waiter polls for lease release.
	PollInterval = 50 * time.Millisecond
)

// NoAmbientAuthContext isolates model providers from server environment variables and local files.
// Upstream: apps/p4/plugins/providers/model-provider-store.ts:117.
var NoAmbientAuthContext = ai.AuthContext{
	Env:        func(string) (string, bool) { return "", false },
	FileExists: func(string) bool { return false },
}

// StoreOptions customizes timers and clock for tests.
type StoreOptions struct {
	Now          func() time.Time
	RetryAfter   time.Duration
	WaitTimeout  time.Duration
	PollInterval time.Duration
	ProcessID    string
	OnError      func(label, detail string)
}

var processOrigin = fmt.Sprintf("%d@%d", os.Getpid(), time.Now().UnixNano())

// ServeModelProviderStore serves ModelProviderStore (`p4.providers.model-providers` v3, untraced) on h.
// Upstream: apps/p4/plugins/providers/model-provider-store.ts:141-687.
func ServeModelProviderStore(h host.FacetHost, opts ...StoreOptions) error {
	var opt StoreOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	nowFn := opt.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	retryAfter := opt.RetryAfter
	if retryAfter <= 0 {
		retryAfter = RetryAfter
	}
	waitTimeout := opt.WaitTimeout
	if waitTimeout <= 0 {
		waitTimeout = WaitTimeout
	}
	pollInterval := opt.PollInterval
	if pollInterval <= 0 {
		pollInterval = PollInterval
	}
	me := opt.ProcessID
	if me == "" {
		me = processOrigin
	}
	reportErr := opt.OnError
	if reportErr == nil {
		reportErr = func(string, string) {}
	}

	return h.Serve(
		ModelProviderStore,
		host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			rows := self.Table(RowsTable)
			device := self.Table(DeviceTable)
			pendingCredentials := self.Table(PendingCredentialsTable)
			recovery := self.Document(CredentialRecoveryDoc).(*documents.Singleton)
			typesReg := self.Registry(base.EraseRegistry(ModelProviderTypes))
			runtimeReg := self.Registry(base.EraseRegistry(base.ServerRuntimeRegistry))
			secretsRef := self.Get(secrets.Secrets, delta.NewJsonObject(0))
			secretsClient := secrets.NewSecretsClient(secretsRef)

			turns := NewTurns()
			replacements := NewTurns()

			getHost := func() host.Host {
				rt, _ := runtimeReg.Value().(*base.ServerRuntime)
				if rt == nil {
					return nil
				}
				return rt.Host
			}

			readRow := func(provider ProviderID, ctx context.Context) (store.Row, error) {
				v, err := self.Tx(func(tx documents.Tx) (any, error) {
					return tx.Get(rows, map[string]any{"provider": string(provider)})
				}, ctx)
				if err != nil || v == nil {
					return nil, err
				}
				return v.(store.Row), nil
			}

			credentialOf := func(row store.Row, ctx context.Context) (ai.Credential, string, error) {
				type decoded struct {
					cred ai.Credential
					rev  string
				}
				out, err := secrets.WithSecret(ctx, secretsClient, rowString(row, "provider"), rowString(row, "token"), func(value []byte, rev string) (decoded, error) {
					cred, err := decodeCredential(value)
					if err != nil {
						return decoded{}, err
					}
					return decoded{cred: cred, rev: rev}, nil
				})
				return out.cred, out.rev, err
			}

			providerOf := func(providerType ProviderTypeID) (*ai.ModelsProvider, error) {
				offered, _ := typesReg.Value().(*OrderedMap[ProviderTypeID, TableItem[ModelProviderType]])
				item, ok := offered.Get(providerType)
				if !ok {
					return nil, UnknownProviderError(providerType)
				}
				p, err := item.Value.Load()
				if err != nil || p == nil {
					return nil, ProviderFailedError()
				}
				return p, nil
			}

			cooling := func(failedAt int64) bool {
				return failedAt > 0 && nowFn().UnixMilli()-failedAt < retryAfter.Milliseconds()
			}

			settleTx := func(provider ProviderID, expectedRevision string, change *delta.JsonObject, ctx context.Context, nextRevision string) (bool, error) {
				if nextRevision == "" {
					nextRevision = expectedRevision
				}
				v, err := self.Tx(func(tx documents.Tx) (any, error) {
					cur, err := tx.Get(rows, map[string]any{"provider": string(provider)})
					if err != nil {
						return false, err
					}
					if cur == nil || rowString(cur, "revision") != expectedRevision {
						return false, nil
					}
					upd := changeToRowMap(change)
					upd["revision"] = nextRevision
					if err := tx.Update(rows, map[string]any{"provider": string(provider)}, upd); err != nil {
						return false, err
					}
					return true, nil
				}, ctx)
				if err != nil {
					return false, err
				}
				return v.(bool), nil
			}

			ifStill := func(h host.Host, provider ProviderID, expectedRevision string, change *delta.JsonObject) {
				bg := context.Background()
				if _, err := settleTx(provider, expectedRevision, change, bg, expectedRevision); err == nil {
					return
				}
				if h == nil {
					return
				}
				_, _ = h.Root(func(rctx host.Ctx) (any, error) {
					ref, err := rctx.Get(ModelProviderStore, delta.NewJsonObject(0), host.GetOptions{})
					if err != nil {
						return nil, err
					}
					return ref.Call("settle", delta.JsonObjectOf(
						"provider", string(provider),
						"expectedRevision", expectedRevision,
						"change", change,
					), rctx)
				}, bg, host.RootOptions{})
			}

			prepareCredential := func(args *delta.JsonObject, ctx context.Context) (*delta.JsonObject, error) {
				provider := ProviderID(jsonStr(args, "provider"))
				operation := jsonStr(args, "operation")
				kind := jsonStr(args, "kind")
				expectedRevision := jsonStr(args, "expectedRevision")
				change, _ := args.Value("change").(*delta.JsonObject)

				v, err := self.Tx(func(tx documents.Tx) (any, error) {
					cur, err := tx.Get(rows, map[string]any{"provider": string(provider)})
					if err != nil {
						return nil, err
					}
					if cur == nil || rowString(cur, "revision") != expectedRevision {
						return delta.JsonObjectOf("kind", "changed"), nil
					}
					pending, err := tx.Get(pendingCredentials, map[string]any{"provider": string(provider)})
					if err != nil {
						return nil, err
					}
					if pending != nil {
						if rowString(pending, "operation") == operation {
							return delta.JsonObjectOf("kind", "prepared"), nil
						}
						return delta.JsonObjectOf("kind", "busy"), nil
					}
					if err := tx.Put(pendingCredentials, map[string]any{
						"provider":         string(provider),
						"operation":        operation,
						"signIn":           kind == "signIn",
						"expectedRevision": expectedRevision,
						"change":           change,
					}); err != nil {
						return nil, err
					}
					return delta.JsonObjectOf("kind", "prepared"), nil
				}, ctx)
				if err != nil {
					return nil, err
				}
				return v.(*delta.JsonObject), nil
			}

			cancelCredential := func(args *delta.JsonObject, ctx context.Context) error {
				provider := jsonStr(args, "provider")
				operation := jsonStr(args, "operation")
				_, err := self.Tx(func(tx documents.Tx) (any, error) {
					pending, err := tx.Get(pendingCredentials, map[string]any{"provider": provider})
					if err != nil {
						return nil, err
					}
					if pending != nil && rowString(pending, "operation") == operation {
						if err := tx.Delete(pendingCredentials, map[string]any{"provider": provider}); err != nil {
							return nil, err
						}
					}
					return nil, nil
				}, ctx)
				return err
			}

			settlePrepared := func(provider ProviderID, expectedRevision, revision, operation string, change *delta.JsonObject, ctx context.Context) (bool, error) {
				v, err := self.Tx(func(tx documents.Tx) (any, error) {
					cur, err := tx.Get(rows, map[string]any{"provider": string(provider)})
					if err != nil {
						return false, err
					}
					if cur == nil || rowString(cur, "revision") != expectedRevision {
						return false, nil
					}
					upd := changeToRowMap(change)
					upd["revision"] = revision
					if err := tx.Update(rows, map[string]any{"provider": string(provider)}, upd); err != nil {
						return false, err
					}
					pending, err := tx.Get(pendingCredentials, map[string]any{"provider": string(provider)})
					if err != nil {
						return false, err
					}
					if pending != nil && rowString(pending, "operation") == operation {
						if err := tx.Delete(pendingCredentials, map[string]any{"provider": string(provider)}); err != nil {
							return false, err
						}
					}
					return true, nil
				}, ctx)
				if err != nil {
					return false, err
				}
				return v.(bool), nil
			}

			settleCredential := func(args *delta.JsonObject, ctx context.Context) error {
				provider := ProviderID(jsonStr(args, "provider"))
				operation := jsonStr(args, "operation")
				kind := jsonStr(args, "kind")
				expectedRevision := jsonStr(args, "expectedRevision")
				revision := jsonStr(args, "revision")
				change, _ := args.Value("change").(*delta.JsonObject)

				ok, err := settlePrepared(provider, expectedRevision, revision, operation, change, ctx)
				if err != nil {
					return err
				}
				if ok {
					return nil
				}
				metadata := change
				if kind != "signIn" {
					m := delta.NewJsonObject(2)
					if v, has := change.Get("method"); has {
						m.Set("method", v)
					}
					if v, has := change.Get("models"); has {
						m.Set("models", v)
					}
					metadata = m
				}
				for {
					row, err := readRow(provider, ctx)
					if err != nil {
						return err
					}
					if row == nil || rowString(row, "revision") == revision {
						break
					}
					curRev, err := secrets.WithSecret(ctx, secretsClient, string(provider), rowString(row, "token"), func(_ []byte, rev string) (string, error) {
						return rev, nil
					})
					if err != nil {
						return err
					}
					if revision != curRev {
						break
					}
					settled, err := settlePrepared(provider, rowString(row, "revision"), revision, operation, metadata, ctx)
					if err != nil {
						return err
					}
					if settled {
						return nil
					}
				}
				return cancelCredential(delta.JsonObjectOf("provider", string(provider), "operation", operation), ctx)
			}

			isRetryableChordErr := func(err error) bool {
				var ce *data.ChordError
				return errors.As(err, &ce) && (ce.Code == data.CodeReleased || ce.Code == data.CodeUnavailable)
			}

			prepareMetadata := func(h host.Host, args *delta.JsonObject) (*delta.JsonObject, error) {
				bg := context.Background()
				res, err := prepareCredential(args, bg)
				if err == nil {
					return res, nil
				}
				if !isRetryableChordErr(err) || h == nil {
					return nil, err
				}
				v, err := h.Root(func(rctx host.Ctx) (any, error) {
					ref, err := rctx.Get(ModelProviderStore, delta.NewJsonObject(0), host.GetOptions{})
					if err != nil {
						return nil, err
					}
					return ref.Call("prepareCredential", args, rctx)
				}, bg, host.RootOptions{})
				if err != nil {
					return nil, err
				}
				return v.(*delta.JsonObject), nil
			}

			persistMetadata := func(h host.Host, args *delta.JsonObject) error {
				bg := context.Background()
				err := settleCredential(args, bg)
				if err == nil {
					return nil
				}
				if !isRetryableChordErr(err) || h == nil {
					return err
				}
				_, err = h.Root(func(rctx host.Ctx) (any, error) {
					ref, err := rctx.Get(ModelProviderStore, delta.NewJsonObject(0), host.GetOptions{})
					if err != nil {
						return nil, err
					}
					return ref.Call("settleCredential", args, rctx)
				}, bg, host.RootOptions{})
				return err
			}

			forgetMetadata := func(h host.Host, args *delta.JsonObject) error {
				bg := context.Background()
				err := cancelCredential(args, bg)
				if err == nil {
					return nil
				}
				if !isRetryableChordErr(err) || h == nil {
					return err
				}
				_, err = h.Root(func(rctx host.Ctx) (any, error) {
					ref, err := rctx.Get(ModelProviderStore, delta.NewJsonObject(0), host.GetOptions{})
					if err != nil {
						return nil, err
					}
					return ref.Call("cancelCredential", args, rctx)
				}, bg, host.RootOptions{})
				return err
			}

			reconcileReplacementFailure := func(h host.Host, provider ProviderID, token, expectedSecretRev string, prepared *delta.JsonObject, writeErr error) {
				if secrets.IsSecretError(writeErr, secrets.ErrChanged) {
					_ = forgetMetadata(h, prepared)
					return
				}
				if h == nil {
					return
				}
				bg := context.Background()
				revAny, err := h.Root(func(rctx host.Ctx) (any, error) {
					sref, err := rctx.Get(secrets.Secrets, delta.NewJsonObject(0), host.GetOptions{})
					if err != nil {
						return "", err
					}
					sc := secrets.NewSecretsClient(sref)
					return secrets.WithSecret(rctx, sc, string(provider), token, func(_ []byte, rev string) (string, error) {
						return rev, nil
					})
				}, bg, host.RootOptions{})
				if err != nil {
					return
				}
				rev, _ := revAny.(string)
				if rev == expectedSecretRev {
					_ = forgetMetadata(h, prepared)
				} else {
					settled := delta.JsonObjectOf(
						"operation", jsonStr(prepared, "operation"),
						"kind", jsonStr(prepared, "kind"),
						"provider", jsonStr(prepared, "provider"),
						"expectedRevision", jsonStr(prepared, "expectedRevision"),
						"revision", rev,
						"change", prepared.Value("change"),
					)
					_ = persistMetadata(h, settled)
				}
			}

			type leaseResult struct {
				kind string // "gone" | "cooling" | "held" | "pending" | "busy" | "leased"
				row  store.Row
			}

			acquireLease := func(provider ProviderID, ctx context.Context) (leaseResult, error) {
				deadline := nowFn().Add(waitTimeout)
				for {
					v, err := self.Tx(func(tx documents.Tx) (any, error) {
						row, err := tx.Get(rows, map[string]any{"provider": string(provider)})
						if err != nil {
							return leaseResult{}, err
						}
						if row == nil {
							return leaseResult{kind: "gone"}, nil
						}
						if cooling(rowInt64(row, "failedAt")) {
							return leaseResult{kind: "cooling"}, nil
						}
						if rowString(row, "holder") == me {
							return leaseResult{kind: "held"}, nil
						}
						pend, err := tx.Get(pendingCredentials, map[string]any{"provider": string(provider)})
						if err != nil {
							return leaseResult{}, err
						}
						if pend != nil {
							return leaseResult{kind: "pending"}, nil
						}
						if err := tx.Update(rows, map[string]any{"provider": string(provider)}, map[string]any{"holder": me}); err != nil {
							return leaseResult{}, err
						}
						return leaseResult{kind: "leased", row: row}, nil
					}, ctx)
					if err != nil {
						return leaseResult{}, err
					}
					res := v.(leaseResult)
					if res.kind != "held" {
						return res, nil
					}
					if !nowFn().Before(deadline) {
						return leaseResult{kind: "busy"}, nil
					}
					if err := sleepCtx(ctx, pollInterval); err != nil {
						return leaseResult{}, err
					}
				}
			}

			signedInChange := func(providerType ProviderTypeID, cred ai.Credential) (*delta.JsonObject, error) {
				pi, err := providerOf(providerType)
				if err != nil {
					return nil, err
				}
				modelsVal, err := modelsOfProvider(pi, cred)
				if err != nil {
					return nil, ModelsFailedError()
				}
				return delta.JsonObjectOf(
					"method", string(cred.Type),
					"models", modelsVal,
					"failedAt", float64(0),
					"holder", "",
				), nil
			}

			// Startup host-incarnation PendingCredentials crash recovery.
			// Upstream: apps/p4/plugins/providers/model-provider-store.ts:465-522.
			self.Open(
				func(ctx context.Context) (any, error) {
					h := getHost()
					if h == nil {
						return struct{}{}, nil
					}
					incarnation := h.Incarnation()
					docVal, err := recovery.Value()
					if err != nil {
						return nil, err
					}
					if jsonStr(docVal, "incarnation") == incarnation {
						return struct{}{}, nil
					}
					q := store.NewQuery(PendingCredentialsTable).OrderBy(
						func(row, _ store.ColumnRefs) *store.ColumnRef { return row["provider"] },
						"asc",
					)
					var after *string
					for {
						pageAny, err := self.Tx(func(tx documents.Tx) (any, error) {
							if after == nil {
								return tx.Page(pendingCredentials, q, 1)
							}
							return tx.Page(pendingCredentials, q, 1, store.PageOptions{After: after})
						}, ctx)
						if err != nil {
							return nil, err
						}
						page := pageAny.(store.Page)
						after = page.Next
						if len(page.Items) == 0 {
							break
						}
						prepared := page.Items[0]
						provider := ProviderID(rowString(prepared, "provider"))
						operation := rowString(prepared, "operation")
						expectedRev := rowString(prepared, "expectedRevision")
						signInFlag, _ := prepared["signIn"].(bool)
						changeObj, _ := prepared["change"].(*delta.JsonObject)

						cancelArgs := delta.JsonObjectOf("provider", string(provider), "operation", operation)
						row, err := readRow(provider, ctx)
						if err != nil {
							return nil, err
						}
						if row == nil || rowString(row, "revision") != expectedRev {
							if err := cancelCredential(cancelArgs, ctx); err != nil {
								return nil, err
							}
							if after == nil {
								break
							}
							continue
						}
						rev, err := secrets.WithSecret(ctx, secretsClient, string(provider), rowString(row, "token"), func(_ []byte, rev string) (string, error) {
							return rev, nil
						})
						if err != nil {
							if ctx.Err() != nil {
								return nil, ctx.Err()
							}
							if secrets.IsSecretError(err, secrets.ErrItemMissing) ||
								secrets.IsSecretError(err, secrets.ErrKeyMissing) ||
								secrets.IsSecretError(err, secrets.ErrAccessDenied) ||
								secrets.IsSecretError(err, secrets.ErrVaultFailed) {
								if after == nil {
									break
								}
								continue
							}
							return nil, err
						}
						if rev == expectedRev {
							if err := cancelCredential(cancelArgs, ctx); err != nil {
								return nil, err
							}
							if after == nil {
								break
							}
							continue
						}
						kind := "refresh"
						if signInFlag {
							kind = "signIn"
						}
						if err := settleCredential(delta.JsonObjectOf(
							"operation", operation,
							"kind", kind,
							"provider", string(provider),
							"expectedRevision", expectedRev,
							"revision", rev,
							"change", changeObj,
						), ctx); err != nil {
							return nil, err
						}
						if after == nil {
							break
						}
					}
					if _, err := recovery.Change(ctx, func(draft *delta.Object) (any, error) {
						draft.Set("incarnation", incarnation)
						return nil, nil
					}); err != nil {
						return nil, err
					}
					return struct{}{}, nil
				},
				func(_ any, _ host.NativeCloseReason, _ context.Context) error { return nil },
			)

			rowsQueries := self.Queries(
				rows,
				host.QueriesOptions{
					Map: func(row store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						status := string(ProviderStatusSignedIn)
						if rowInt64(row, "failedAt") > 0 {
							status = string(ProviderStatusSignInAgain)
						}
						return delta.JsonObjectOf(
							"provider", rowString(row, "provider"),
							"providerType", rowString(row, "providerType"),
							"method", row["method"],
							"status", status,
							"models", row["models"],
						), nil
					},
					Reads: []string{"provider", "providerType", "method", "failedAt", "models"},
				},
				map[string]host.QueryBuilder{
					"one": {
						Build: func(args delta.JsonValue) *store.Query {
							p := jsonStr(args.(*delta.JsonObject), "provider")
							return store.NewQuery(RowsTable).Where(func(row, _ store.ColumnRefs) store.Condition {
								return store.Eq(row["provider"], p)
							})
						},
					},
				},
			)

			return contracts.MembersImplementation{
				Queries: map[string]map[string]contracts.NamedQuery[delta.JsonValue, delta.JsonValue]{
					"rows": rowsQueries,
				},
				Methods: map[string]contracts.MethodFunction{
					"create": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						provider := ProviderID(jsonStr(obj, "provider"))
						providerType := ProviderTypeID(jsonStr(obj, "providerType"))
						cred, err := jsonValueToCredential(obj.Value("credential"))
						if err != nil {
							return nil, err
						}
						change, err := signedInChange(providerType, cred)
						if err != nil {
							return nil, err
						}
						existing, err := readRow(provider, ctx)
						if err != nil {
							return nil, err
						}
						if existing != nil {
							return nil, InvalidArgsError("providers: this model provider already has a credential")
						}
						type putRes struct {
							token string
							rev   string
						}
						pr, err := writeCredential(cred, func(val []byte) (putRes, error) {
							tok, rev, err := secretsClient.Put(ctx, string(provider), val)
							return putRes{token: tok, rev: rev}, err
						})
						if err != nil {
							return nil, err
						}
						keptAny, err := self.Tx(func(tx documents.Tx) (any, error) {
							if cur, err := tx.Get(rows, map[string]any{"provider": string(provider)}); err != nil {
								return false, err
							} else if cur != nil {
								return false, nil
							}
							rowMap := changeToRowMap(change)
							rowMap["provider"] = string(provider)
							rowMap["providerType"] = string(providerType)
							rowMap["token"] = pr.token
							rowMap["revision"] = pr.rev
							if err := tx.Put(rows, rowMap); err != nil {
								return false, err
							}
							return true, nil
						}, ctx)
						if err != nil {
							return nil, err
						}
						if !keptAny.(bool) {
							_ = secretsClient.Remove(ctx, string(provider), pr.token)
							return nil, InvalidArgsError("providers: this model provider already has a credential")
						}
						return nil, nil
					},
					"replace": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						provider := ProviderID(jsonStr(obj, "provider"))
						providerType := ProviderTypeID(jsonStr(obj, "providerType"))
						cred, err := jsonValueToCredential(obj.Value("credential"))
						if err != nil {
							return nil, err
						}
						err = replacements.Run(string(provider), func() error {
							metadata, err := signedInChange(providerType, cred)
							if err != nil {
								return err
							}
							h := getHost()
							var busyUntil time.Time
							hasBusyUntil := false
							for {
								row, err := readRow(provider, ctx)
								if err != nil {
									return err
								}
								if row == nil || ProviderTypeID(rowString(row, "providerType")) != providerType {
									return InvalidArgsError("providers: this model provider cannot sign in again")
								}
								if err := ctx.Err(); err != nil {
									return err
								}
								operation := uuid.NewString()
								prepArgs := delta.JsonObjectOf(
									"operation", operation,
									"kind", "signIn",
									"provider", string(provider),
									"expectedRevision", rowString(row, "revision"),
									"change", metadata,
								)
								prepared, err := prepareMetadata(h, prepArgs)
								if err != nil {
									return err
								}
								switch jsonStr(prepared, "kind") {
								case "busy":
									if !hasBusyUntil {
										if _, err := secrets.WithSecret(ctx, secretsClient, string(provider), rowString(row, "token"), func(_ []byte, _ string) (struct{}, error) {
											return struct{}{}, nil
										}); err != nil {
											return err
										}
										busyUntil = nowFn().Add(waitTimeout)
										hasBusyUntil = true
									} else if !nowFn().Before(busyUntil) {
										return CredentialBusyError()
									}
									if err := sleepCtx(ctx, pollInterval); err != nil {
										return err
									}
									continue
								case "changed":
									continue
								}
								rev, err := replaceCredentialOnHost(h, secretsClient, provider, rowString(row, "token"), cred, rowString(row, "revision"))
								if err != nil {
									reconcileReplacementFailure(h, provider, rowString(row, "token"), rowString(row, "revision"), prepArgs, err)
									if secrets.IsSecretError(err, secrets.ErrChanged) {
										continue
									}
									return err
								}
								return persistMetadata(h, delta.JsonObjectOf(
									"operation", operation,
									"kind", "signIn",
									"provider", string(provider),
									"expectedRevision", rowString(row, "revision"),
									"revision", rev,
									"change", metadata,
								))
							}
						})
						return nil, err
					},
					"remove": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						provider := jsonStr(args.(*delta.JsonObject), "provider")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							if err := tx.Delete(pendingCredentials, map[string]any{"provider": provider}); err != nil {
								return nil, err
							}
							if err := tx.Delete(rows, map[string]any{"provider": provider}); err != nil {
								return nil, err
							}
							return nil, nil
						}, ctx)
						return nil, err
					},
					"authorize": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						provider := ProviderID(jsonStr(args.(*delta.JsonObject), "provider"))
						return RunTurn(turns, string(provider), func() (delta.JsonValue, error) {
							row, err := readRow(provider, ctx)
							if err != nil {
								return nil, err
							}
							if row == nil {
								return nil, InvalidArgsError(fmt.Sprintf("providers: no model provider %s", provider))
							}
							if cooling(rowInt64(row, "failedAt")) {
								return nil, NeedsSignInError(provider)
							}
							h := getHost()
							pi, err := providerOf(ProviderTypeID(rowString(row, "providerType")))
							if err != nil {
								return nil, err
							}
							refreshFailed := false
							credStore := &storeCredentialAdapter{
								provider: provider,
								pi:       pi,
								read: func(rctx context.Context) (*ai.Credential, error) {
									r, err := readRow(provider, rctx)
									if err != nil || r == nil {
										return nil, err
									}
									c, _, err := credentialOf(r, rctx)
									if err != nil {
										return nil, err
									}
									return &c, nil
								},
								list: func(rctx context.Context) ([]ai.CredentialInfo, error) {
									r, err := readRow(provider, rctx)
									if err != nil || r == nil {
										return nil, err
									}
									return []ai.CredentialInfo{{ProviderID: pi.ID, Type: ai.CredentialType(rowString(r, "method"))}}, nil
								},
								modify: func(mctx context.Context, fn func(*ai.Credential) (*ai.Credential, error)) (*ai.Credential, error) {
									leased, err := acquireLease(provider, mctx)
									if err != nil {
										return nil, err
									}
									switch leased.kind {
									case "gone":
										return nil, nil
									case "cooling":
										refreshFailed = true
										return nil, errors.New("providers: the last refresh failed a moment ago")
									case "busy":
										return nil, errors.New("providers: a refresh of this model provider still runs")
									case "pending":
										return nil, errors.New("providers: a credential replacement has not settled")
									}
									lrow := leased.row
									lrev := rowString(lrow, "revision")
									releaseOnErr := func() {
										ch := delta.JsonObjectOf("holder", "")
										if refreshFailed {
											ch.Set("failedAt", float64(nowFn().UnixMilli()))
										}
										ifStill(h, provider, lrev, ch)
									}
									curCred, secretRev, err := credentialOf(lrow, mctx)
									if err != nil {
										releaseOnErr()
										return nil, err
									}
									if secretRev != lrev {
										releaseOnErr()
										return nil, errors.New("providers: the credential changed")
									}
									next, err := fn(&curCred)
									if err != nil {
										refreshFailed = true
										releaseOnErr()
										return nil, err
									}
									if next == nil {
										ifStill(h, provider, lrev, delta.JsonObjectOf("holder", ""))
										return &curCred, nil
									}
									change := delta.JsonObjectOf(
										"holder", "",
										"method", string(next.Type),
										"failedAt", float64(0),
									)
									if modelsVal, ok := rotatedModels(provider, pi, *next, reportErr); ok {
										change.Set("models", modelsVal)
									}
									operation := uuid.NewString()
									prepArgs := delta.JsonObjectOf(
										"operation", operation,
										"kind", "refresh",
										"provider", string(provider),
										"expectedRevision", lrev,
										"change", change,
									)
									prepared, err := prepareMetadata(h, prepArgs)
									if err != nil {
										releaseOnErr()
										return nil, err
									}
									if jsonStr(prepared, "kind") != "prepared" {
										releaseOnErr()
										return nil, errors.New("providers: the credential changed")
									}
									written, err := replaceCredentialOnHost(h, secretsClient, provider, rowString(lrow, "token"), *next, secretRev)
									if err != nil {
										reconcileReplacementFailure(h, provider, rowString(lrow, "token"), secretRev, prepArgs, err)
										releaseOnErr()
										return nil, err
									}
									if err := persistMetadata(h, delta.JsonObjectOf(
										"operation", operation,
										"kind", "refresh",
										"provider", string(provider),
										"expectedRevision", lrev,
										"revision", written,
										"change", change,
									)); err != nil {
										releaseOnErr()
										return nil, err
									}
									return next, nil
								},
							}
							models := ai.CreateModels(ai.CreateModelsOptions{
								Credentials: credStore,
								AuthContext: &NoAmbientAuthContext,
							})
							models.SetProvider(pi)
							result, err := models.GetAuth(ctx, pi.ID)
							if err != nil {
								reportErr(fmt.Sprintf("providers: model provider %s: its request auth failed", provider), NameOf(err))
								if refreshFailed {
									return nil, NeedsSignInError(provider)
								}
								return nil, AuthFailedError(provider)
							}
							if result == nil {
								ifStill(h, provider, rowString(row, "revision"), delta.JsonObjectOf("failedAt", float64(nowFn().UnixMilli())))
								return nil, NeedsSignInError(provider)
							}
							if rowInt64(row, "failedAt") > 0 {
								_, _ = settleTx(provider, rowString(row, "revision"), delta.JsonObjectOf("failedAt", float64(0)), ctx, rowString(row, "revision"))
							}
							return authResultToJSON(result), nil
						})
					},
					"settle": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						change, _ := obj.Value("change").(*delta.JsonObject)
						_, err := settleTx(ProviderID(jsonStr(obj, "provider")), jsonStr(obj, "expectedRevision"), change, ctx, jsonStr(obj, "expectedRevision"))
						return nil, err
					},
					"prepareCredential": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return prepareCredential(args.(*delta.JsonObject), ctx)
					},
					"settleCredential": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return nil, settleCredential(args.(*delta.JsonObject), ctx)
					},
					"cancelCredential": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return nil, cancelCredential(args.(*delta.JsonObject), ctx)
					},
					"device": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						v, err := self.Tx(func(tx documents.Tx) (any, error) {
							found, err := tx.Get(device, map[string]any{"slot": piDeviceSlot})
							if err != nil {
								return "", err
							}
							if found != nil {
								return rowString(found, "device"), nil
							}
							made := uuid.NewString()
							if err := tx.Put(device, map[string]any{"slot": piDeviceSlot, "device": made}); err != nil {
								return "", err
							}
							return made, nil
						}, ctx)
						if err != nil {
							return nil, err
						}
						return v.(string), nil
					},
				},
			}, nil
		}),
		host.ServeOptions{Untraced: true},
	)
}

type storeCredentialAdapter struct {
	provider ProviderID
	pi       *ai.ModelsProvider
	read     func(ctx context.Context) (*ai.Credential, error)
	list     func(ctx context.Context) ([]ai.CredentialInfo, error)
	modify   func(ctx context.Context, fn func(*ai.Credential) (*ai.Credential, error)) (*ai.Credential, error)
}

func (a *storeCredentialAdapter) Read(ctx context.Context, _ string) (*ai.Credential, error) {
	return a.read(ctx)
}

func (a *storeCredentialAdapter) List(ctx context.Context) ([]ai.CredentialInfo, error) {
	return a.list(ctx)
}

func (a *storeCredentialAdapter) Modify(ctx context.Context, _ string, fn func(*ai.Credential) (*ai.Credential, error)) (*ai.Credential, error) {
	return a.modify(ctx, fn)
}

func (a *storeCredentialAdapter) Delete(_ context.Context, _ string) error {
	return errors.New("providers: a model provider is removed through its store")
}

func replaceCredentialOnHost(
	h host.Host,
	fallback *secrets.SecretsClient,
	provider ProviderID,
	token string,
	cred ai.Credential,
	expectedRevision string,
) (string, error) {
	bg := context.Background()
	exp := expectedRevision
	if h != nil {
		v, err := h.Root(func(rctx host.Ctx) (any, error) {
			sref, err := rctx.Get(secrets.Secrets, delta.NewJsonObject(0), host.GetOptions{})
			if err != nil {
				return "", err
			}
			sc := secrets.NewSecretsClient(sref)
			return writeCredential(cred, func(val []byte) (string, error) {
				return sc.Replace(rctx, string(provider), token, val, &exp)
			})
		}, bg, host.RootOptions{})
		if err != nil {
			return "", err
		}
		return v.(string), nil
	}
	return writeCredential(cred, func(val []byte) (string, error) {
		return fallback.Replace(bg, string(provider), token, val, &exp)
	})
}

func decodeCredential(value []byte) (ai.Credential, error) {
	if !utf8.Valid(value) {
		return ai.Credential{}, CredentialInvalidError("providers: the stored credential is invalid")
	}
	var cred ai.Credential
	if err := json.Unmarshal(value, &cred); err != nil {
		return ai.Credential{}, CredentialInvalidError("providers: the stored credential is invalid")
	}
	return cred, nil
}

func encodeCredential(cred ai.Credential) ([]byte, error) {
	raw, err := json.Marshal(cred)
	if err != nil {
		return nil, CredentialInvalidError("providers: the credential is not JSON")
	}
	if len(raw) > secrets.MaxSecretValueBytes {
		return nil, InvalidArgsError("providers: the credential is too large")
	}
	return raw, nil
}

func writeCredential[T any](cred ai.Credential, write func(value []byte) (T, error)) (T, error) {
	var zero T
	val, err := encodeCredential(cred)
	if err != nil {
		return zero, err
	}
	defer secrets.ZeroBytes(val)
	return write(val)
}

func jsonValueToCredential(v delta.JsonValue) (ai.Credential, error) {
	raw, err := json.Marshal(deltaToGo(v))
	if err != nil {
		return ai.Credential{}, CredentialInvalidError("providers: the credential is not JSON")
	}
	var cred ai.Credential
	if err := json.Unmarshal(raw, &cred); err != nil {
		return ai.Credential{}, CredentialInvalidError("providers: the credential is not JSON")
	}
	return cred, nil
}

func modelsOfProvider(pi *ai.ModelsProvider, cred ai.Credential) (delta.JsonValue, error) {
	if pi.FilterModels == nil {
		return nil, nil
	}
	var list []*ai.Model
	var err error
	if pi.GetModels != nil {
		list, err = pi.GetModels()
		if err != nil {
			return nil, err
		}
	}
	filtered := pi.FilterModels(list, &cred)
	out := make([]any, len(filtered))
	for i, m := range filtered {
		out[i] = m.ID
	}
	return out, nil
}

func rotatedModels(provider ProviderID, pi *ai.ModelsProvider, next ai.Credential, reportErr func(string, string)) (delta.JsonValue, bool) {
	val, err := modelsOfProvider(pi, next)
	if err != nil {
		reportErr(fmt.Sprintf("providers: model provider %s: its models", provider), "its provider could not tell them")
		return nil, false
	}
	return val, true
}

func authResultToJSON(r *ai.AuthResult) *delta.JsonObject {
	authObj := delta.NewJsonObject(3)
	if r.Auth.APIKey != "" {
		authObj.Set("apiKey", r.Auth.APIKey)
	}
	if len(r.Auth.Headers) > 0 {
		hdrs := delta.NewJsonObject(len(r.Auth.Headers))
		for k, v := range r.Auth.Headers {
			if v == nil {
				hdrs.Set(k, nil)
			} else {
				hdrs.Set(k, *v)
			}
		}
		authObj.Set("headers", hdrs)
	}
	if r.Auth.BaseURL != "" {
		authObj.Set("baseUrl", r.Auth.BaseURL)
	}
	out := delta.JsonObjectOf("auth", authObj)
	if len(r.Env) > 0 {
		envObj := delta.NewJsonObject(len(r.Env))
		for k, v := range r.Env {
			envObj.Set(k, v)
		}
		out.Set("env", envObj)
	}
	if r.Source != "" || r.SourcePresent {
		out.Set("source", r.Source)
	}
	return out
}

func changeToRowMap(change *delta.JsonObject) map[string]any {
	out := make(map[string]any, 4)
	if change == nil {
		return out
	}
	if v, ok := change.Get("method"); ok {
		out["method"] = v
	}
	if v, ok := change.Get("holder"); ok {
		out["holder"] = v
	}
	if v, ok := change.Get("failedAt"); ok {
		switch n := v.(type) {
		case float64:
			out["failedAt"] = int64(n)
		case int64:
			out["failedAt"] = n
		case int:
			out["failedAt"] = int64(n)
		}
	}
	if v, ok := change.Get("models"); ok {
		out["models"] = v
	}
	return out
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func jsonStr(obj *delta.JsonObject, key string) string {
	if obj == nil {
		return ""
	}
	s, _ := obj.Value(key).(string)
	return s
}

func rowString(row store.Row, key string) string {
	if row == nil {
		return ""
	}
	s, _ := row[key].(string)
	return s
}

func rowInt64(row store.Row, key string) int64 {
	if row == nil {
		return 0
	}
	switch v := row[key].(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	default:
		return 0
	}
}

// deltaToGo converts a delta.JsonValue to standard encoding/json-marshalable Go values.
func deltaToGo(v delta.JsonValue) any {
	switch x := v.(type) {
	case *delta.JsonObject:
		if x == nil {
			return nil
		}
		m := make(map[string]any, x.Len())
		for _, k := range x.Keys() {
			m[k] = deltaToGo(x.Value(k))
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = deltaToGo(item)
		}
		return out
	default:
		return v
	}
}

// goToDelta converts standard Go JSON values into delta.JsonValue.
func goToDelta(v any) delta.JsonValue {
	switch x := v.(type) {
	case map[string]any:
		obj := delta.NewJsonObject(len(x))
		for k, val := range x {
			obj.Set(k, goToDelta(val))
		}
		return obj
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = goToDelta(item)
		}
		return out
	case int:
		return float64(x)
	case int64:
		return float64(x)
	default:
		return v
	}
}

// suppress unused sync import if needed
var _ = sync.Mutex{}
