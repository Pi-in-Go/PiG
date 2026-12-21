package sessions

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
)

// DefaultsNamesSchema is the schema of one DefaultsStore.names item (defaults.ts:52).
var DefaultsNamesSchema = contracts.Obj(
	contracts.Prop("sessionDefaults", SessionDefaultsIDSchema),
	contracts.Prop("machine", contracts.Str()),
	contracts.Prop("provider", contracts.Str()),
)

// DefaultsStore is the local contract `p4.sessions.defaults-store` v1
// (upstream apps/p4/plugins/sessions/defaults.ts:62).
var DefaultsStore = mustLocalContract(PluginID("defaults-store"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("defaults", contracts.Queries(SessionDefaultsSchema, []contracts.Property{
			contracts.Prop("ofSessionDefaults", contracts.Obj(contracts.Prop("sessionDefaults", SessionDefaultsIDSchema))),
		})),
		contracts.Mem("set", contracts.NewMethod(contracts.Obj(
			contracts.Prop("sessionDefaults", SessionDefaultsIDSchema),
			contracts.Prop("defaults", SessionDefaultsSchema),
		))),
		contracts.Mem("remove", contracts.NewMethod(contracts.Obj(
			contracts.Prop("sessionDefaults", SessionDefaultsIDSchema),
		))),
		contracts.Mem("names", contracts.Queries(DefaultsNamesSchema, []contracts.Property{
			contracts.Prop("byMachine", contracts.Obj(contracts.Prop("things", contracts.Arr(ThingIDSchema)))),
			contracts.Prop("byProvider", contracts.Obj(contracts.Prop("things", contracts.Arr(ThingIDSchema)))),
			contracts.Prop("ofSessionDefaults", contracts.Obj(contracts.Prop("sessionDefaults", contracts.Arr(SessionDefaultsIDSchema)))),
		})),
	},
})

// ServeDefaultsStore serves `DefaultsStore` (`p4.sessions.defaults-store`) on h.
// Upstream: apps/p4/plugins/sessions/defaults.ts:86-130.
func ServeDefaultsStore(h host.FacetHost) error {
	return h.Serve(
		DefaultsStore,
		host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			rows := self.Table(DefaultsTable)

			defaultsQueries := self.Queries(
				rows,
				host.QueriesOptions{
					Map: func(row store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						return row["defaults"], nil
					},
					Reads: []string{"defaults"},
				},
				map[string]host.QueryBuilder{
					"ofSessionDefaults": {
						Build: func(args delta.JsonValue) *store.Query {
							sd := jsonStr(args.(*delta.JsonObject), "sessionDefaults")
							return store.NewQuery(DefaultsTable).Where(func(r, _ store.ColumnRefs) store.Condition {
								return store.Eq(r["sessionDefaults"], sd)
							})
						},
					},
				},
			)

			namesQueries := self.Queries(
				rows,
				host.QueriesOptions{
					Map: func(row store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						return delta.JsonObjectOf(
							"sessionDefaults", rowStr(row, "sessionDefaults"),
							"machine", rowStr(row, "machine"),
							"provider", rowStr(row, "provider"),
						), nil
					},
					Reads: []string{"sessionDefaults", "machine", "provider"},
				},
				map[string]host.QueryBuilder{
					"byMachine": {
						Build: func(args delta.JsonValue) *store.Query {
							ts := stringSliceFromJSON(args.(*delta.JsonObject), "things")
							return store.NewQuery(DefaultsTable).
								Where(func(r, _ store.ColumnRefs) store.Condition {
									return store.InArray(r["machine"], ts)
								}).
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["machine"] }, "asc")
						},
					},
					"byProvider": {
						Build: func(args delta.JsonValue) *store.Query {
							ts := stringSliceFromJSON(args.(*delta.JsonObject), "things")
							return store.NewQuery(DefaultsTable).
								Where(func(r, _ store.ColumnRefs) store.Condition {
									return store.InArray(r["provider"], ts)
								}).
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["provider"] }, "asc")
						},
					},
					"ofSessionDefaults": {
						Build: func(args delta.JsonValue) *store.Query {
							sds := stringSliceFromJSON(args.(*delta.JsonObject), "sessionDefaults")
							return store.NewQuery(DefaultsTable).
								Where(func(r, _ store.ColumnRefs) store.Condition {
									return store.InArray(r["sessionDefaults"], sds)
								})
						},
					},
				},
			)

			return contracts.MembersImplementation{
				Queries: map[string]map[string]contracts.NamedQuery[delta.JsonValue, delta.JsonValue]{
					"defaults": defaultsQueries,
					"names":    namesQueries,
				},
				Methods: map[string]contracts.MethodFunction{
					"set": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						sd := jsonStr(obj, "sessionDefaults")
						defVal := obj.Value("defaults")
						parsed := ParseSessionDefaults(defVal)
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							return nil, tx.Put(rows, store.Row{
								"sessionDefaults": sd,
								"defaults":        parsed.toJSON(),
								"machine":         string(MachineOf(parsed.Location)),
								"provider":        string(ProviderOf(parsed.Model)),
							})
						}, ctx)
						return nil, err
					},
					"remove": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						sd := jsonStr(args.(*delta.JsonObject), "sessionDefaults")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							return nil, tx.Delete(rows, map[string]any{"sessionDefaults": sd})
						}, ctx)
						return nil, err
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

// NearestDefaults resolves the nearest non-hidden `p4.sessions.defaults` thing at or
// above `workspace` (read as the server), falling back to FirstDefaults when none exists.
//
// Upstream: apps/p4/plugins/sessions/defaults.ts:162-174.
func NearestDefaults(ctx context.Context, world *things.World, defaultsRef *host.Reference, workspace WorkspaceID) (SessionDefaults, error) {
	if world == nil {
		return FirstDefaults, nil
	}
	rows, err := world.ThingsList(things.ServerCaller(), string(workspace), SessionDefaultsKind.Name, "")
	if err != nil {
		return FirstDefaults, nil
	}
	// Nearest is lowest depth (0 = here, 1 = parent, ...). If multiple at same depth,
	// pick the last non-hidden row in world's order (matching upstream findLast(!row.hidden)
	// on nearest-last ordering).
	var nearest *things.ThingListRow
	for i := range rows {
		r := &rows[i]
		if r.Hidden || r.Kind != SessionDefaultsKind.Name {
			continue
		}
		if nearest == nil || r.Depth <= nearest.Depth {
			nearest = r
		}
	}
	if nearest == nil || defaultsRef == nil {
		return FirstDefaults, nil
	}
	q, err := refQuery(defaultsRef, "defaults", "ofSessionDefaults")
	if err != nil {
		return FirstDefaults, err
	}
	page, err := q.Page(delta.JsonObjectOf("sessionDefaults", nearest.Thing), 1, ctx, contracts.QueryPageOptions{})
	if err != nil {
		return FirstDefaults, err
	}
	if len(page.Items) == 0 {
		return FirstDefaults, nil
	}
	return ParseSessionDefaults(page.Items[0]), nil
}
