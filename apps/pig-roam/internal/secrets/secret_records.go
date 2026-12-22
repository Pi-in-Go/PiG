package secrets

import (
	"context"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
)

const (
	// ThingsPluginName is the things plugin name prefix (`p4.things`).
	ThingsPluginName = "p4.things"
)

var (
	thingSecretRowSchema = contracts.Obj(
		contracts.Prop("tokenHash", contracts.Str()),
		contracts.Prop("thing", contracts.Str()),
		contracts.Prop("vault", contracts.Str()),
		contracts.Prop("reference", contracts.Str()),
	)

	secretWriteArgsSchema = contracts.Obj(
		contracts.Prop("writer", contracts.Str()),
		contracts.Prop("thing", contracts.Str()),
		contracts.Prop("tokenHash", contracts.Str()),
		contracts.Prop("reference", contracts.Str()),
		contracts.Prop("vault", contracts.Str()),
		contracts.Prop("revision", contracts.Str()),
	)

	secretReserveResultSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("reserved"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("collision"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("changed"))),
	})

	secretCommitResultSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("committed"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("collision"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("changed"))),
	})

	secretIdentityArgsSchema = contracts.Obj(
		contracts.Prop("thing", contracts.Str()),
		contracts.Prop("tokenHash", contracts.Str()),
		contracts.Prop("reference", contracts.Str()),
		contracts.Prop("vault", contracts.Str()),
	)

	secretRecordMembers = []contracts.LocalEntry{
		contracts.Mem("secrets", contracts.Queries(thingSecretRowSchema, []contracts.Property{
			contracts.Prop("one", contracts.Obj(
				contracts.Prop("tokenHash", contracts.Str()),
				contracts.Prop("thing", contracts.Str()),
			)),
			contracts.Prop("ofThing", contracts.Obj(
				contracts.Prop("thing", contracts.Str()),
			)),
		})),
		contracts.Mem("beginWrites", contracts.NewMethod(contracts.Obj(
			contracts.Prop("writer", contracts.Str()),
		))),
		contracts.Mem("checkOwner", contracts.NewMethod(contracts.Obj(
			contracts.Prop("thing", contracts.Str()),
		))),
		contracts.Mem("reserve", contracts.NewMethod(secretWriteArgsSchema, secretReserveResultSchema)),
		contracts.Mem("commit", contracts.NewMethod(secretWriteArgsSchema, secretCommitResultSchema)),
		contracts.Mem("claimPending", contracts.NewMethod(
			contracts.Obj(contracts.Prop("writer", contracts.Str())),
			contracts.Union([]contracts.Schema{secretWriteArgsSchema, contracts.Nul()}),
		)),
		contracts.Mem("settlePending", contracts.NewMethod(secretWriteArgsSchema)),
		contracts.Mem("cancelPending", contracts.NewMethod(secretWriteArgsSchema)),
		contracts.Mem("isBound", contracts.NewMethod(secretIdentityArgsSchema, contracts.Bool())),
		contracts.Mem("remove", contracts.NewMethod(contracts.Obj(
			contracts.Prop("tokenHash", contracts.Str()),
			contracts.Prop("thing", contracts.Str()),
		))),
	}
)

// SecretRecords is the Things-owned local contract `p4.things.secret-records` v4.
// Declared here with identical schema/version so secrets can bind to it without
// importing internal/things.
// Upstream: apps/p4/plugins/things/contract.server.ts:675-679.
var SecretRecords = mustLocalContract(
	ThingsPluginName+".secret-records",
	contracts.LocalDeclaration{
		Version: 4,
		Params:  contracts.Params{},
		Members: secretRecordMembers,
	},
)

// ThingSecrets is the local contract `p4.things.secrets` v4 served by the
// secrets plugin, proxying SecretRecords and adding retire({thing}).
//
// Note on PiG gap: upstream re-exposes `records.secrets` as a `queries` member
// on ThingSecrets (apps/p4/plugins/secrets/server.ts:73), which PiG v0.9.0's
// chord/next/host/host_members.go:61-69 explicitly rejects ("an object's own
// named queries: a reference's are not re-exposed"). Until PiG supports
// re-exposing queries members from a reference, ThingSecrets serves the
// methods (including retire) and Secrets reads the `secrets` queries directly
// from SecretRecords.
// Upstream: apps/p4/plugins/things/contract.server.ts:682-690.
var ThingSecrets = mustLocalContract(
	ThingsPluginName+".secrets",
	contracts.LocalDeclaration{
		Version: 4,
		Params:  contracts.Params{},
		Members: append(append([]contracts.LocalEntry{}, secretRecordMembers[1:]...),
			contracts.Mem("retire", contracts.NewMethod(contracts.Obj(
				contracts.Prop("thing", contracts.Str()),
			))),
		),
	},
)

// Standalone secret-records tables used by ServeLocalSecretRecords when
// internal/things is not loaded on the host (e.g. unit tests or standalone
// PiG Roam runtime vault).
var (
	localSecretBindingsTable = mustDefineTable(
		PluginID("local-bindings"),
		store.TableOptions{
			Version: 1,
			Columns: []store.ColumnProp{
				store.Col("tokenHash", store.Str()),
				store.Col("thing", store.Str()),
				store.Col("vault", store.Str()),
				store.Col("reference", store.Str()),
			},
			Key: []string{"tokenHash"},
			Indexes: store.IndexRecords{
				{Name: "of_thing", Columns: []string{"thing"}},
			},
		},
	)

	localPendingSecretsTable = mustDefineTable(
		PluginID("local-pending"),
		store.TableOptions{
			Version: 1,
			Columns: []store.ColumnProp{
				store.Col("tokenHash", store.Str()),
				store.Col("writer", store.Str()),
				store.Col("thing", store.Str()),
				store.Col("vault", store.Str()),
				store.Col("reference", store.Str()),
				store.Col("revision", store.Str()),
			},
			Key: []string{"tokenHash"},
		},
	)

	localRecordWriterTable = mustDefineTable(
		PluginID("local-record-writer"),
		store.TableOptions{
			Version: 1,
			Columns: []store.ColumnProp{
				store.Col("row", store.Str()),
				store.Col("writer", store.Str()),
			},
			Key: []string{"row"},
		},
	)
)

// LocalSecretRecordsOptions customizes ServeLocalSecretRecords for tests or
// standalone hosts that do not run the full Things plugin.
type LocalSecretRecordsOptions struct {
	// CheckOwner, if non-nil, validates whether thing is eligible to own a
	// secret. When nil, any non-empty thing ID is accepted.
	CheckOwner func(thing ThingID) error
}

// ServeLocalSecretRecords serves the SecretRecords contract backed by Chord
// SQLite tables without requiring internal/things. It implements the exact
// writer fencing, two-phase reserve/commit, pending-write recovery, and
// binding checks of upstream apps/p4/plugins/things/secret-records.ts.
func ServeLocalSecretRecords(h host.FacetHost, opts LocalSecretRecordsOptions) error {
	return h.Serve(
		SecretRecords,
		host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			bindings := self.Table(localSecretBindingsTable)
			pending := self.Table(localPendingSecretsTable)
			writers := self.Table(localRecordWriterTable)

			checkOwner := func(thing ThingID) error {
				if opts.CheckOwner != nil {
					return opts.CheckOwner(thing)
				}
				if thing == "" {
					return SecretError(ErrAccessDenied)
				}
				return nil
			}

			isCurrent := func(tx documents.Tx, writer string) (bool, error) {
				row, err := tx.Get(writers, map[string]any{"row": "current"})
				if err != nil {
					return false, err
				}
				return row != nil && rowString(row, "writer") == writer, nil
			}

			samePending := func(row store.Row, obj *delta.JsonObject) bool {
				return rowString(row, "writer") == jsonString(obj, "writer") &&
					rowString(row, "tokenHash") == jsonString(obj, "tokenHash") &&
					rowString(row, "thing") == jsonString(obj, "thing") &&
					rowString(row, "vault") == jsonString(obj, "vault") &&
					rowString(row, "reference") == jsonString(obj, "reference") &&
					rowString(row, "revision") == jsonString(obj, "revision")
			}

			secretQueries := self.Queries(
				bindings,
				host.QueriesOptions{
					Map: func(row store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						return delta.JsonObjectOf(
							"tokenHash", rowString(row, "tokenHash"),
							"thing", rowString(row, "thing"),
							"vault", rowString(row, "vault"),
							"reference", rowString(row, "reference"),
						), nil
					},
					Reads: []string{"tokenHash", "thing", "vault", "reference"},
				},
				map[string]host.QueryBuilder{
					"one": {
						Build: func(args delta.JsonValue) *store.Query {
							obj := args.(*delta.JsonObject)
							th := jsonString(obj, "tokenHash")
							thing := jsonString(obj, "thing")
							return store.NewQuery(localSecretBindingsTable).Where(
								func(row, _ store.ColumnRefs) store.Condition {
									return store.And(
										store.Eq(row["tokenHash"], th),
										store.Eq(row["thing"], thing),
									)
								},
							)
						},
					},
					"ofThing": {
						Build: func(args delta.JsonValue) *store.Query {
							obj := args.(*delta.JsonObject)
							thing := jsonString(obj, "thing")
							return store.NewQuery(localSecretBindingsTable).Where(
								func(row, _ store.ColumnRefs) store.Condition {
									return store.Eq(row["thing"], thing)
								},
							).OrderBy(func(row, _ store.ColumnRefs) *store.ColumnRef {
								return row["tokenHash"]
							}, "asc")
						},
					},
				},
			)

			return contracts.MembersImplementation{
				Queries: map[string]map[string]contracts.NamedQuery[delta.JsonValue, delta.JsonValue]{
					"secrets": secretQueries,
				},
				Methods: map[string]contracts.MethodFunction{
					"beginWrites": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						writer := jsonString(args.(*delta.JsonObject), "writer")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							cur, err := tx.Get(writers, map[string]any{"row": "current"})
							if err != nil {
								return nil, err
							}
							if cur == nil {
								return nil, tx.Put(writers, map[string]any{"row": "current", "writer": writer})
							}
							return nil, tx.Update(writers, map[string]any{"row": "current"}, map[string]any{"writer": writer})
						}, ctx)
						return nil, err
					},
					"checkOwner": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						thing := jsonString(args.(*delta.JsonObject), "thing")
						return nil, checkOwner(thing)
					},
					"reserve": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						writer := jsonString(obj, "writer")
						thing := jsonString(obj, "thing")
						tokenHash := jsonString(obj, "tokenHash")
						res, err := self.Tx(func(tx documents.Tx) (any, error) {
							ok, err := isCurrent(tx, writer)
							if err != nil {
								return nil, err
							}
							if !ok {
								return delta.JsonObjectOf("kind", "changed"), nil
							}
							if err := checkOwner(thing); err != nil {
								return delta.JsonObjectOf("kind", "changed"), nil
							}
							existing, err := tx.Get(bindings, map[string]any{"tokenHash": tokenHash})
							if err != nil {
								return nil, err
							}
							if existing != nil {
								return delta.JsonObjectOf("kind", "collision"), nil
							}
							existingPend, err := tx.Get(pending, map[string]any{"tokenHash": tokenHash})
							if err != nil {
								return nil, err
							}
							if existingPend != nil {
								return delta.JsonObjectOf("kind", "collision"), nil
							}
							if err := tx.Put(pending, map[string]any{
								"tokenHash": tokenHash,
								"writer":    writer,
								"thing":     thing,
								"vault":     jsonString(obj, "vault"),
								"reference": jsonString(obj, "reference"),
								"revision":  jsonString(obj, "revision"),
							}); err != nil {
								return nil, err
							}
							return delta.JsonObjectOf("kind", "reserved"), nil
						}, ctx)
						if err != nil {
							return nil, err
						}
						return res.(delta.JsonValue), nil
					},
					"commit": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						writer := jsonString(obj, "writer")
						thing := jsonString(obj, "thing")
						tokenHash := jsonString(obj, "tokenHash")
						res, err := self.Tx(func(tx documents.Tx) (any, error) {
							ok, err := isCurrent(tx, writer)
							if err != nil {
								return nil, err
							}
							if !ok {
								return delta.JsonObjectOf("kind", "changed"), nil
							}
							pendRow, err := tx.Get(pending, map[string]any{"tokenHash": tokenHash})
							if err != nil {
								return nil, err
							}
							if pendRow == nil || !samePending(pendRow, obj) {
								return delta.JsonObjectOf("kind", "changed"), nil
							}
							if err := checkOwner(thing); err != nil {
								return delta.JsonObjectOf("kind", "changed"), nil
							}
							existing, err := tx.Get(bindings, map[string]any{"tokenHash": tokenHash})
							if err != nil {
								return nil, err
							}
							if existing != nil {
								return delta.JsonObjectOf("kind", "collision"), nil
							}
							if err := tx.Delete(pending, map[string]any{"tokenHash": tokenHash}); err != nil {
								return nil, err
							}
							if err := tx.Put(bindings, map[string]any{
								"tokenHash": tokenHash,
								"thing":     thing,
								"vault":     jsonString(obj, "vault"),
								"reference": jsonString(obj, "reference"),
							}); err != nil {
								return nil, err
							}
							return delta.JsonObjectOf("kind", "committed"), nil
						}, ctx)
						if err != nil {
							return nil, err
						}
						return res.(delta.JsonValue), nil
					},
					"claimPending": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						writer := jsonString(args.(*delta.JsonObject), "writer")
						res, err := self.Tx(func(tx documents.Tx) (any, error) {
							ok, err := isCurrent(tx, writer)
							if err != nil {
								return nil, err
							}
							if !ok {
								return nil, nil
							}
							q := store.NewQuery(localPendingSecretsTable).Where(
								func(row, _ store.ColumnRefs) store.Condition {
									return store.Ne(row["writer"], writer)
								},
							).OrderBy(func(row, _ store.ColumnRefs) *store.ColumnRef {
								return row["tokenHash"]
							}, "asc")
							page, err := tx.Page(pending, q, 1)
							if err != nil {
								return nil, err
							}
							if len(page.Items) == 0 {
								return nil, nil
							}
							row := page.Items[0]
							th := rowString(row, "tokenHash")
							if err := tx.Update(pending, map[string]any{"tokenHash": th}, map[string]any{"writer": writer}); err != nil {
								return nil, err
							}
							return delta.JsonObjectOf(
								"writer", writer,
								"thing", rowString(row, "thing"),
								"tokenHash", th,
								"reference", rowString(row, "reference"),
								"vault", rowString(row, "vault"),
								"revision", rowString(row, "revision"),
							), nil
						}, ctx)
						if err != nil {
							return nil, err
						}
						return res, nil
					},
					"settlePending": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						writer := jsonString(obj, "writer")
						tokenHash := jsonString(obj, "tokenHash")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							ok, err := isCurrent(tx, writer)
							if err != nil {
								return nil, err
							}
							if !ok {
								return nil, nil
							}
							row, err := tx.Get(pending, map[string]any{"tokenHash": tokenHash})
							if err != nil {
								return nil, err
							}
							if row != nil && samePending(row, obj) {
								return nil, tx.Delete(pending, map[string]any{"tokenHash": tokenHash})
							}
							return nil, nil
						}, ctx)
						return nil, err
					},
					"cancelPending": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						tokenHash := jsonString(obj, "tokenHash")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							row, err := tx.Get(pending, map[string]any{"tokenHash": tokenHash})
							if err != nil {
								return nil, err
							}
							if row != nil && samePending(row, obj) {
								return nil, tx.Delete(pending, map[string]any{"tokenHash": tokenHash})
							}
							return nil, nil
						}, ctx)
						return nil, err
					},
					"isBound": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						tokenHash := jsonString(obj, "tokenHash")
						thing := jsonString(obj, "thing")
						ref := jsonString(obj, "reference")
						vault := jsonString(obj, "vault")
						res, err := self.Tx(func(tx documents.Tx) (any, error) {
							row, err := tx.Get(bindings, map[string]any{"tokenHash": tokenHash})
							if err != nil {
								return false, err
							}
							bound := row != nil &&
								rowString(row, "thing") == thing &&
								rowString(row, "reference") == ref &&
								rowString(row, "vault") == vault
							return bound, nil
						}, ctx)
						if err != nil {
							return nil, err
						}
						return res.(bool), nil
					},
					"remove": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						tokenHash := jsonString(obj, "tokenHash")
						thing := jsonString(obj, "thing")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							row, err := tx.Get(bindings, map[string]any{"tokenHash": tokenHash})
							if err != nil {
								return nil, err
							}
							if row != nil && rowString(row, "thing") == thing {
								return nil, tx.Delete(bindings, map[string]any{"tokenHash": tokenHash})
							}
							return nil, nil
						}, ctx)
						return nil, err
					},
				},
			}, nil
		}),
		host.ServeOptions{Untraced: true},
	)
}
