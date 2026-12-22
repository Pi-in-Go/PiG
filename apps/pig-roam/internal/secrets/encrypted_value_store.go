package secrets

import (
	"context"
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
)

// EncryptedValuesTable is the Chord table `p4.secrets.encrypted-values` v1
// (key: reference).
// Upstream: apps/p4/plugins/secrets/encrypted-value-store.ts:31-42.
var EncryptedValuesTable = mustDefineTable(
	PluginID("encrypted-values"),
	store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{
			store.Col("reference", store.Str()),
			store.Col("tokenHash", store.Str()),
			store.Col("thing", store.Str()),
			store.Col("vault", store.Str()),
			store.Col("keyReference", store.Str()),
			store.Col("nonce", store.Str()),
			store.Col("ciphertext", store.Str()),
			store.Col("tag", store.Str()),
			store.Col("revision", store.Str()),
		},
		Key: []string{"reference"},
	},
)

// SecretWriterTable is the Chord table `p4.secrets.writer` v1 (key: row).
// Upstream: apps/p4/plugins/secrets/encrypted-value-store.ts:44-48.
var SecretWriterTable = mustDefineTable(
	PluginID("writer"),
	store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{
			store.Col("row", store.Str()),
			store.Col("writer", store.Str()),
		},
		Key: []string{"row"},
	},
)

func mustDefineTable(name string, opts store.TableOptions) *store.TableDefinition {
	def, err := store.DefineTable(name, opts)
	if err != nil {
		panic(fmt.Sprintf("secrets: define table %s: %v", name, err))
	}
	return def
}

var (
	associationProps = []contracts.Property{
		contracts.Prop("reference", contracts.Str()),
		contracts.Prop("tokenHash", contracts.Str()),
		contracts.Prop("thing", contracts.Str()),
		contracts.Prop("vault", contracts.Str()),
	}

	encryptedValueSchema = contracts.Obj(
		contracts.Prop("reference", contracts.Str()),
		contracts.Prop("tokenHash", contracts.Str()),
		contracts.Prop("thing", contracts.Str()),
		contracts.Prop("vault", contracts.Str()),
		contracts.Prop("keyReference", contracts.Str(contracts.Min(1), contracts.Max(200))),
		contracts.Prop("nonce", contracts.Str()),
		contracts.Prop("ciphertext", contracts.Str()),
		contracts.Prop("tag", contracts.Str()),
		contracts.Prop("revision", contracts.Str(contracts.Min(1), contracts.Max(200))),
	)

	associationSchema = contracts.Obj(associationProps...)

	insertResultSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("inserted"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("collision"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("changed"))),
	})
)

// EncryptedValueStore is the local contract `p4.secrets.encrypted-value-store`
// v2 (untraced). Neither plaintext nor encryption keys are accepted by this
// contract.
// Upstream: apps/p4/plugins/secrets/encrypted-value-store.ts:57-69.
var EncryptedValueStore = mustLocalContract(
	PluginID("encrypted-value-store"),
	contracts.LocalDeclaration{
		Version: 2,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("rows", contracts.Queries(encryptedValueSchema, []contracts.Property{
				contracts.Prop("all", contracts.Obj()),
			})),
			contracts.Mem("beginWrites", contracts.NewMethod(contracts.Obj(
				contracts.Prop("writer", contracts.Str()),
			))),
			contracts.Mem("insert", contracts.NewMethod(
				contracts.Obj(
					contracts.Prop("writer", contracts.Str()),
					contracts.Prop("row", encryptedValueSchema),
				),
				insertResultSchema,
			)),
			contracts.Mem("read", contracts.NewMethod(
				associationSchema,
				contracts.Union([]contracts.Schema{encryptedValueSchema, contracts.Nul()}),
			)),
			contracts.Mem("replace", contracts.NewMethod(
				contracts.Obj(
					contracts.Prop("row", encryptedValueSchema),
					contracts.Prop("expectedRevision", contracts.Opt(contracts.Str())),
				),
			)),
			contracts.Mem("discard", contracts.NewMethod(
				contracts.Obj(
					contracts.Prop("reference", contracts.Str()),
					contracts.Prop("revision", contracts.Str()),
				),
			)),
			contracts.Mem("remove", contracts.NewMethod(associationSchema)),
		},
	},
)

func mustLocalContract(name string, decl contracts.LocalDeclaration) *contracts.Contract {
	c, err := contracts.Local(name, decl)
	if err != nil {
		panic(fmt.Sprintf("secrets: declare contract %s: %v", name, err))
	}
	return c
}

// ServeEncryptedValueStore registers the EncryptedValueStore local contract on
// host with Untraced: true.
// Upstream: apps/p4/plugins/secrets/encrypted-value-store.ts:72-155.
func ServeEncryptedValueStore(h host.FacetHost) error {
	return h.Serve(
		EncryptedValueStore,
		host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			values := self.Table(EncryptedValuesTable)
			writers := self.Table(SecretWriterTable)

			rowsQueries := self.Queries(
				values,
				host.QueriesOptions{
					Map: func(row store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						return rowToJSONObject(row), nil
					},
					Reads: []string{
						"reference",
						"tokenHash",
						"thing",
						"vault",
						"keyReference",
						"nonce",
						"ciphertext",
						"tag",
						"revision",
					},
				},
				map[string]host.QueryBuilder{
					"all": {
						Build: func(_ delta.JsonValue) *store.Query {
							return store.NewQuery(EncryptedValuesTable).OrderBy(
								func(row, _ store.ColumnRefs) *store.ColumnRef { return row["reference"] },
								"asc",
							)
						},
					},
				},
			)

			return contracts.MembersImplementation{
				Queries: map[string]map[string]contracts.NamedQuery[delta.JsonValue, delta.JsonValue]{
					"rows": rowsQueries,
				},
				Methods: map[string]contracts.MethodFunction{
					"beginWrites": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						writer := jsonString(args.(*delta.JsonObject), "writer")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							existing, err := tx.Get(writers, map[string]any{"row": "current"})
							if err != nil {
								return nil, err
							}
							if existing == nil {
								if err := tx.Put(writers, map[string]any{"row": "current", "writer": writer}); err != nil {
									return nil, err
								}
							} else {
								if err := tx.Update(writers, map[string]any{"row": "current"}, map[string]any{"writer": writer}); err != nil {
									return nil, err
								}
							}
							return nil, nil
						}, ctx)
						return nil, err
					},
					"insert": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						writer := jsonString(obj, "writer")
						rowObj := obj.Value("row").(*delta.JsonObject)
						row := jsonObjectToEncryptedRowMap(rowObj)
						res, err := self.Tx(func(tx documents.Tx) (any, error) {
							cur, err := tx.Get(writers, map[string]any{"row": "current"})
							if err != nil {
								return nil, err
							}
							if cur == nil || rowString(cur, "writer") != writer {
								return delta.JsonObjectOf("kind", "changed"), nil
							}
							existing, err := tx.Get(values, map[string]any{"reference": row["reference"]})
							if err != nil {
								return nil, err
							}
							if existing != nil {
								return delta.JsonObjectOf("kind", "collision"), nil
							}
							if err := tx.Put(values, row); err != nil {
								return nil, err
							}
							return delta.JsonObjectOf("kind", "inserted"), nil
						}, ctx)
						if err != nil {
							return nil, err
						}
						return res.(delta.JsonValue), nil
					},
					"read": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						binding := args.(*delta.JsonObject)
						ref := jsonString(binding, "reference")
						res, err := self.Tx(func(tx documents.Tx) (any, error) {
							row, err := tx.Get(values, map[string]any{"reference": ref})
							if err != nil {
								return nil, err
							}
							if row == nil {
								return nil, nil
							}
							if err := checkRowBinding(row, binding); err != nil {
								return nil, err
							}
							return rowToJSONObject(row), nil
						}, ctx)
						if err != nil {
							return nil, err
						}
						return res, nil
					},
					"replace": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						rowObj := obj.Value("row").(*delta.JsonObject)
						expVal, hasExpected := obj.Get("expectedRevision")
						expectedRevision, _ := expVal.(string)
						ref := jsonString(rowObj, "reference")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							current, err := tx.Get(values, map[string]any{"reference": ref})
							if err != nil {
								return nil, err
							}
							if current == nil {
								return nil, SecretError(ErrItemMissing)
							}
							if err := checkRowBinding(current, rowObj); err != nil {
								return nil, err
							}
							if hasExpected && rowString(current, "revision") != expectedRevision {
								return nil, SecretError(ErrChanged)
							}
							set := map[string]any{
								"keyReference": jsonString(rowObj, "keyReference"),
								"nonce":        jsonString(rowObj, "nonce"),
								"ciphertext":   jsonString(rowObj, "ciphertext"),
								"tag":          jsonString(rowObj, "tag"),
								"revision":     jsonString(rowObj, "revision"),
							}
							if err := tx.Update(values, map[string]any{"reference": ref}, set); err != nil {
								return nil, err
							}
							return nil, nil
						}, ctx)
						return nil, err
					},
					"discard": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						ref := jsonString(obj, "reference")
						rev := jsonString(obj, "revision")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							// A provisional insert may have collided; never delete a newer winner.
							current, err := tx.Get(values, map[string]any{"reference": ref})
							if err != nil {
								return nil, err
							}
							if current != nil && rowString(current, "revision") == rev {
								if err := tx.Delete(values, map[string]any{"reference": ref}); err != nil {
									return nil, err
								}
							}
							return nil, nil
						}, ctx)
						return nil, err
					},
					"remove": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						binding := args.(*delta.JsonObject)
						ref := jsonString(binding, "reference")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							row, err := tx.Get(values, map[string]any{"reference": ref})
							if err != nil {
								return nil, err
							}
							if row != nil {
								if err := checkRowBinding(row, binding); err != nil {
									return nil, err
								}
								if err := tx.Delete(values, map[string]any{"reference": ref}); err != nil {
									return nil, err
								}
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

// checkRowBinding rejects a persisted row belonging to another token, thing or vault.
// Upstream: apps/p4/plugins/secrets/encrypted-value-store.ts:158-165.
func checkRowBinding(row store.Row, binding *delta.JsonObject) error {
	if rowString(row, "tokenHash") != jsonString(binding, "tokenHash") ||
		rowString(row, "thing") != jsonString(binding, "thing") ||
		rowString(row, "vault") != jsonString(binding, "vault") {
		return SecretError(ErrAccessDenied)
	}
	return nil
}

func rowString(row store.Row, key string) string {
	s, _ := row[key].(string)
	return s
}

func jsonString(obj *delta.JsonObject, key string) string {
	if obj == nil {
		return ""
	}
	s, _ := obj.Value(key).(string)
	return s
}

func rowToJSONObject(row store.Row) *delta.JsonObject {
	return delta.JsonObjectOf(
		"reference", rowString(row, "reference"),
		"tokenHash", rowString(row, "tokenHash"),
		"thing", rowString(row, "thing"),
		"vault", rowString(row, "vault"),
		"keyReference", rowString(row, "keyReference"),
		"nonce", rowString(row, "nonce"),
		"ciphertext", rowString(row, "ciphertext"),
		"tag", rowString(row, "tag"),
		"revision", rowString(row, "revision"),
	)
}

func jsonObjectToEncryptedRowMap(obj *delta.JsonObject) map[string]any {
	return map[string]any{
		"reference":    jsonString(obj, "reference"),
		"tokenHash":    jsonString(obj, "tokenHash"),
		"thing":        jsonString(obj, "thing"),
		"vault":        jsonString(obj, "vault"),
		"keyReference": jsonString(obj, "keyReference"),
		"nonce":        jsonString(obj, "nonce"),
		"ciphertext":   jsonString(obj, "ciphertext"),
		"tag":          jsonString(obj, "tag"),
		"revision":     jsonString(obj, "revision"),
	}
}
