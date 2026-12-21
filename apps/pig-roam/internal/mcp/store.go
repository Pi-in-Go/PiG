package mcp

import (
	"context"
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// StoredServer is one MCP server's persisted data in McpStore.
// Upstream: apps/p4/plugins/mcp/store.ts:39-43.
type StoredServer struct {
	Transport *McpTransport `json:"transport"`
	Source    string        `json:"source"`
	Token     string        `json:"token"`
	Retired   []string      `json:"retired"`
}

// Schemas for McpStore and persisted document versions.
var (
	StoredTransportSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("http")),
			contracts.Prop("url", contracts.Str()),
		),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("stdio")),
			contracts.Prop("command", contracts.Str()),
			contracts.Prop("args", contracts.Arr(contracts.Str())),
			optProp("folder", FolderPathSchema),
		),
		contracts.Nul(),
	})

	StoredV1Schema = contracts.Obj(
		contracts.Prop("transport", StoredTransportSchema),
		optProp("secret", contracts.Str()),
		optProp("retired", contracts.Arr(contracts.Str())),
	)

	StoredV2Schema = contracts.Obj(
		contracts.Prop("transport", StoredTransportSchema),
		contracts.Prop("token", contracts.Str()),
		contracts.Prop("retired", contracts.Arr(contracts.Str())),
	)

	StoredSchema = contracts.Obj(
		contracts.Prop("transport", StoredTransportSchema),
		contracts.Prop("source", contracts.Str()),
		contracts.Prop("token", contracts.Str()),
		contracts.Prop("retired", contracts.Arr(contracts.Str())),
	)
)

// MigrateStoredServer migrates a persisted v1 or v2 StoredServer document to v3.
// Upstream: apps/p4/plugins/mcp/store.ts:55-63.
func MigrateStoredServer(old *delta.JsonObject, from int) (*delta.JsonObject, error) {
	if old == nil {
		return initialStoredServerJSON(), nil
	}
	transport := old.Value("transport")
	var token string
	if from == 1 {
		token, _ = old.Value("secret").(string)
	} else {
		token, _ = old.Value("token").(string)
	}
	var retired []any
	if rawRetired, ok := old.Value("retired").([]any); ok {
		retired = make([]any, 0, len(rawRetired))
		for _, item := range rawRetired {
			if s, ok := item.(string); ok {
				retired = append(retired, s)
			}
		}
	} else {
		retired = []any{}
	}
	return delta.JsonObjectOf(
		"transport", transport,
		"source", "",
		"token", token,
		"retired", retired,
	), nil
}

func initialStoredServerJSON() *delta.JsonObject {
	return delta.JsonObjectOf(
		"transport", nil,
		"source", "",
		"token", "",
		"retired", []any{},
	)
}

// ServersDocument is the keyed persistent document `pi.mcp.servers` v3.
// Upstream: apps/p4/plugins/mcp/store.ts:66-75.
var ServersDocument = mustDefineDocument(PluginID("servers"), documents.DocumentOptions{
	Schema:  StoredSchema,
	Version: 3,
	Keyed:   true,
	Persist: true,
	Initial: initialStoredServerJSON,
	Migrate: MigrateStoredServer,
	CheckpointWhen: func(*delta.JsonObject, []delta.Op, documents.CheckpointInfo) bool {
		return true
	},
})

// McpStore is the server local contract `pi.mcp.store` v4.
// Upstream: apps/p4/plugins/mcp/store.ts:78-103.
var McpStore = mustDefineLocalContract(PluginID("store"), contracts.LocalDeclaration{
	Version: 4,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("servers", contracts.Keyed(StoredSchema)),
		contracts.Mem("make", contracts.NewMethod(contracts.Obj(
			contracts.Prop("server", McpServerIDSchema),
			contracts.Prop("transport", McpTransportSchema),
			contracts.Prop("source", contracts.Str()),
		))),
		contracts.Mem("setTransport", contracts.NewMethod(contracts.Obj(
			contracts.Prop("server", McpServerIDSchema),
			contracts.Prop("transport", McpTransportSchema),
		))),
		contracts.Mem("setToken", contracts.NewMethod(contracts.Obj(
			contracts.Prop("server", McpServerIDSchema),
			contracts.Prop("token", contracts.Str(contracts.Min(1))),
			contracts.Prop("url", contracts.Str()),
		), contracts.Bool())),
		contracts.Mem("dropToken", contracts.NewMethod(contracts.Obj(
			contracts.Prop("server", McpServerIDSchema),
		))),
		contracts.Mem("forget", contracts.NewMethod(contracts.Obj(
			contracts.Prop("server", McpServerIDSchema),
			contracts.Prop("tokens", contracts.Arr(contracts.Str())),
		))),
		contracts.Mem("clear", contracts.NewMethod(contracts.Obj(
			contracts.Prop("server", McpServerIDSchema),
		))),
		contracts.Mem("ids", contracts.NewMethod(contracts.Obj(), contracts.Arr(McpServerIDSchema))),
	},
})

func mustDefineDocument(name string, opts documents.DocumentOptions) *documents.DocumentDefinition {
	def, err := documents.DefineDocument(name, opts)
	if err != nil {
		panic(fmt.Sprintf("mcp: define document %s: %v", name, err))
	}
	return def
}

func mustDefineLocalContract(name string, decl contracts.LocalDeclaration) *contracts.Contract {
	c, err := contracts.Local(name, decl)
	if err != nil {
		panic(fmt.Sprintf("mcp: define local contract %s: %v", name, err))
	}
	return c
}

func mustDefineRemoteContract(name string, decl contracts.RemoteDeclaration) *contracts.Contract {
	c, err := contracts.Remote(name, decl)
	if err != nil {
		panic(fmt.Sprintf("mcp: define remote contract %s: %v", name, err))
	}
	return c
}

// ServeStore serves McpStore on h.
// Upstream: apps/p4/plugins/mcp/store.ts:106-174.
func ServeStore(h host.FacetHost) error {
	return h.Serve(
		McpStore,
		host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			servers := self.Document(ServersDocument).(documents.KeyedHandle)

			return contracts.MembersImplementation{
				Keyed: map[string]contracts.KeyedWatchable[delta.JsonValue]{
					"servers": host.ExposeKeyed(servers),
				},
				Methods: map[string]contracts.MethodFunction{
					"make": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						server := jsonStr(obj, "server")
						transport := obj.Value("transport")
						source := jsonStr(obj, "source")
						_, err := servers.Change(ctx, server, func(draft *delta.Object) (any, error) {
							if err := draft.Set("transport", transport); err != nil {
								return nil, err
							}
							return nil, draft.Set("source", source)
						})
						return nil, err
					},
					"setTransport": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						server := jsonStr(obj, "server")
						nextTransportVal := obj.Value("transport")
						nextTransport, _ := transportFromJSON(nextTransportVal)
						_, err := servers.Change(ctx, server, func(draft *delta.Object) (any, error) {
							cur := storedFromJSON(draft.Snapshot())
							if cur.Token != "" && (nextTransport == nil || !sameAddress(cur.Transport, *nextTransport)) {
								cur.Retired = append(cur.Retired, cur.Token)
								if err := draft.Set("retired", stringsToAny(cur.Retired)); err != nil {
									return nil, err
								}
								if err := draft.Set("token", ""); err != nil {
									return nil, err
								}
							}
							return nil, draft.Set("transport", nextTransportVal)
						})
						return nil, err
					},
					"setToken": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						server := jsonStr(obj, "server")
						token := jsonStr(obj, "token")
						url := jsonStr(obj, "url")
						return servers.Change(ctx, server, func(draft *delta.Object) (any, error) {
							cur := storedFromJSON(draft.Snapshot())
							if cur.Transport == nil || cur.Transport.Kind != "http" || cur.Transport.URL != url {
								return false, nil
							}
							if cur.Token != "" {
								cur.Retired = append(cur.Retired, cur.Token)
								if err := draft.Set("retired", stringsToAny(cur.Retired)); err != nil {
									return nil, err
								}
							}
							if err := draft.Set("token", token); err != nil {
								return nil, err
							}
							return true, nil
						})
					},
					"dropToken": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						server := jsonStr(obj, "server")
						_, err := servers.Change(ctx, server, func(draft *delta.Object) (any, error) {
							cur := storedFromJSON(draft.Snapshot())
							if cur.Token != "" {
								cur.Retired = append(cur.Retired, cur.Token)
								if err := draft.Set("retired", stringsToAny(cur.Retired)); err != nil {
									return nil, err
								}
								return nil, draft.Set("token", "")
							}
							return nil, nil
						})
						return nil, err
					},
					"forget": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						server := jsonStr(obj, "server")
						dropSet := make(map[string]bool)
						if rawTokens, ok := obj.Value("tokens").([]any); ok {
							for _, item := range rawTokens {
								if s, ok := item.(string); ok {
									dropSet[s] = true
								}
							}
						}
						_, err := servers.Change(ctx, server, func(draft *delta.Object) (any, error) {
							cur := storedFromJSON(draft.Snapshot())
							kept := make([]string, 0, len(cur.Retired))
							for _, t := range cur.Retired {
								if !dropSet[t] {
									kept = append(kept, t)
								}
							}
							return nil, draft.Set("retired", stringsToAny(kept))
						})
						return nil, err
					},
					"ids": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						it := servers.Keys(ctx)
						var out []any
						for {
							k, ok, err := it.Next(ctx)
							if err != nil {
								return nil, err
							}
							if !ok {
								break
							}
							if s, ok := k.(string); ok {
								out = append(out, s)
							}
						}
						if out == nil {
							out = []any{}
						}
						return out, nil
					},
					"clear": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						server := jsonStr(obj, "server")
						return nil, servers.Retire(ctx, server)
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func storedFromJSON(v delta.JsonValue) StoredServer {
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return StoredServer{Retired: []string{}}
	}
	transport, _ := transportFromJSON(obj.Value("transport"))
	var retired []string
	if rawRetired, ok := obj.Value("retired").([]any); ok {
		retired = make([]string, 0, len(rawRetired))
		for _, item := range rawRetired {
			if s, ok := item.(string); ok {
				retired = append(retired, s)
			}
		}
	} else {
		retired = []string{}
	}
	return StoredServer{
		Transport: transport,
		Source:    jsonStr(obj, "source"),
		Token:     jsonStr(obj, "token"),
		Retired:   retired,
	}
}

func storedToJSON(s StoredServer) *delta.JsonObject {
	retired := make([]any, len(s.Retired))
	for i, t := range s.Retired {
		retired[i] = t
	}
	return delta.JsonObjectOf(
		"transport", transportToJSON(s.Transport),
		"source", s.Source,
		"token", s.Token,
		"retired", retired,
	)
}

func sameAddress(old *McpTransport, next McpTransport) bool {
	return old != nil && old.Kind == "http" && next.Kind == "http" && old.URL == next.URL
}

func jsonStr(obj *delta.JsonObject, key string) string {
	if obj == nil {
		return ""
	}
	s, _ := obj.Value(key).(string)
	return s
}

func stringsToAny(list []string) []any {
	out := make([]any, len(list))
	for i, s := range list {
		out[i] = s
	}
	return out
}
