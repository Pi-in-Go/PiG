package roamproviders

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamauth"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/state"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

func openTestHost(t *testing.T, facets []host.HostFacet) (host.Host, func()) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.sqlite")
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(dbPath, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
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
		OnError: func(e host.HostError) {
			t.Logf("host error: %s: %+v", e.Kind, e)
		},
	})
	if err != nil {
		_ = cs.Close(ctx)
		t.Fatalf("CreateHost: %v", err)
	}
	report, err := h.Load(facets, ctx)
	if err != nil || len(report.Failed) > 0 {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Load: err=%v failed=%+v", err, report.Failed)
	}
	return h, func() {
		_ = h.Close(context.Background())
		_ = cs.Close(context.Background())
	}
}

func TestServeEnvLoginsForwarding(t *testing.T) {
	var mu sync.Mutex
	vars := []string{"A_KEY", "B_KEY"}
	notFollowed := []string{}
	keys := map[string]string{"A_KEY": "sk-a", "B_KEY": "sk-b"}

	facet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		if err := fh.Serve(
			ModelProviderStore,
			host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
				ss := plain.(host.StoreSelf)
				tbl := ss.Table(providers.RowsTable)
				rowsQ := ss.Queries(tbl, host.QueriesOptions{
					Reads: []string{"provider"},
					Map: func(r store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						return delta.NewJsonObject(0), nil
					},
				}, map[string]host.QueryBuilder{
					"one": {
						Build: func(_ delta.JsonValue) *store.Query {
							return store.NewQuery(providers.RowsTable)
						},
					},
				})
				return contracts.MembersImplementation{
					State: map[string]chord.Watchable[delta.JsonValue]{
						"notFollowed": host.Expose(state.NewConstant(delta.JsonValue([]any{}))),
					},
					Queries: map[string]map[string]contracts.NamedQuery[delta.JsonValue, delta.JsonValue]{
						"rows": rowsQ,
					},
					Methods: map[string]contracts.MethodFunction{
						"create":  func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) { return nil, nil },
						"replace": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) { return nil, nil },
						"remove":  func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) { return nil, nil },
						"authorize": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
							return delta.JsonObjectOf("auth", delta.NewJsonObject(0)), nil
						},
						"settle": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) { return true, nil },
						"device": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) { return "dev-1", nil },
						"variables": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
							mu.Lock()
							defer mu.Unlock()
							out := make([]any, len(vars))
							for i, v := range vars {
								out[i] = v
							}
							return out, nil
						},
						"keyChanged": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
							obj := args.(*delta.JsonObject)
							v := jsonStr(obj, "variable")
							k := jsonStr(obj, "key")
							mu.Lock()
							defer mu.Unlock()
							if _, ok := keys[v]; !ok {
								return false, nil
							}
							keys[v] = k
							return true, nil
						},
						"setNotFollowed": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
							obj := args.(*delta.JsonObject)
							arr, _ := obj.Value("variables").([]any)
							mu.Lock()
							notFollowed = nil
							for _, item := range arr {
								if s, ok := item.(string); ok {
									notFollowed = append(notFollowed, s)
								}
							}
							mu.Unlock()
							return nil, nil
						},
					},
				}, nil
			}),
			host.ServeOptions{Untraced: true},
		); err != nil {
			return err
		}
		return ServeEnvLogins(fh)
	})

	h, cleanup := openTestHost(t, []host.HostFacet{{Name: PluginName, Facet: facet}})
	defer cleanup()

	ctx := context.Background()
	envRef, err := h.Get(ctx, EnvLogins, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("get EnvLogins: %v", err)
	}
	defer envRef.Release()

	gotVars, err := envRef.Call("variables", delta.NewJsonObject(0), ctx)
	if err != nil {
		t.Fatalf("variables: %v", err)
	}
	if arr, ok := gotVars.([]any); !ok || len(arr) != 2 || arr[0] != "A_KEY" || arr[1] != "B_KEY" {
		t.Fatalf("variables = %v", gotVars)
	}

	changed, err := envRef.Call("keyChanged", delta.JsonObjectOf("variable", "A_KEY", "key", "sk-a-2"), ctx)
	if err != nil || changed != true || keys["A_KEY"] != "sk-a-2" {
		t.Fatalf("keyChanged(A_KEY) = (%v, %v), keys=%v", changed, err, keys)
	}
	notChanged, err := envRef.Call("keyChanged", delta.JsonObjectOf("variable", "NO_KEY", "key", "sk-none"), ctx)
	if err != nil || notChanged != false {
		t.Fatalf("keyChanged(NO_KEY) = (%v, %v)", notChanged, err)
	}

	if _, err := envRef.Call("notFollowed", delta.JsonObjectOf("variables", []any{"B_KEY"}), ctx); err != nil {
		t.Fatalf("notFollowed: %v", err)
	}
	if !slices.Equal(notFollowed, []string{"B_KEY"}) {
		t.Fatalf("notFollowed = %v, want [B_KEY]", notFollowed)
	}
}

func TestSourceInfo(t *testing.T) {
	if got := SourceInfo(roamauth.LoginSource{Kind: "stored"}, []string{"A_KEY"}); got.Kind != "stored" {
		t.Fatalf("stored = %+v", got)
	}
	if got := SourceInfo(roamauth.LoginSource{Kind: "env", Variable: "A_KEY"}, []string{"B_KEY"}); got.Kind != "env" || !got.Followed {
		t.Fatalf("followed env = %+v", got)
	}
	if got := SourceInfo(roamauth.LoginSource{Kind: "env", Variable: "A_KEY"}, []string{"A_KEY"}); got.Kind != "env" || got.Followed {
		t.Fatalf("unfollowed env = %+v", got)
	}
}

// Ports apps/p4/plugins/providers/test/session-models.test.ts + list-offers.ts.
func TestServeSessionModelsAndListOffers(t *testing.T) {
	var mu sync.Mutex
	withheld := false
	var watchNotify func()
	answersFn := func(workspace string, caller things.Caller) map[string]*things.Answer {
		mu.Lock()
		w := withheld
		mu.Unlock()
		if workspace == "pi" && caller.Kind == "agent" {
			return map[string]*things.Answer{}
		}
		if caller.Kind == "person" && caller.Person == "outsider" {
			return map[string]*things.Answer{}
		}
		out := map[string]*things.Answer{
			workspace: {Kind: "workspace"},
		}
		if !w {
			out["far-openai"] = &things.Answer{
				Kind:       "pi.providers.openai",
				Implements: ModelProviderV1.Name,
				Ticks:      []string{"use"},
				Depth:      2,
				Name:       "Far OpenAI",
			}
			out["near-anthropic"] = &things.Answer{
				Kind:       "pi.providers.anthropic",
				Implements: ModelProviderV1.Name,
				Ticks:      []string{"use"},
				Depth:      0,
				Name:       "Personal Anthropic",
			}
		}
		return out
	}

	var hostRef host.Host
	coreFacet := host.DefineFacet(func(fh host.FacetHost, self host.FacetSelf) error {
		if err := fh.Serve(
			base.EraseRegistry(base.ServerRuntimeRegistry),
			registries.RegistryProvider[*base.ServerRuntime, *base.ServerRuntime]{
				Compose: func(tb registries.RegistryTable[*base.ServerRuntime], _ registries.ComposeContext) (*base.ServerRuntime, error) {
					if len(tb) == 0 {
						return &base.ServerRuntime{Host: hostRef}, nil
					}
					return tb[0].Value, nil
				},
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		return self.Contribute(base.EraseRegistry(base.ServerRuntimeRegistry), &base.ServerRuntime{Host: hostRef})
	})

	providersFacet := host.DefineFacet(func(fh host.FacetHost, self host.FacetSelf) error {
		if err := fh.Serve(
			base.EraseRegistry(ModelDefinitions),
			registries.RegistryProvider[[]ModelDefinitionSource, *providers.OrderedMap[string, providers.TableItem[ModelDefinitionSource]]]{
				Compose: providers.FirstByKey(func(s ModelDefinitionSource) string { return s.Kind }),
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		if err := self.Contribute(base.EraseRegistry(ModelDefinitions), []ModelDefinitionSource{{
			Kind: "pi.providers.anthropic",
			Definition: func(_ context.Context, _ ProviderID, model ModelID) (delta.JsonValue, bool, error) {
				if model == "claude-opus" {
					return delta.JsonObjectOf("id", "claude-opus", "provider", "anthropic", "name", "Claude Opus"), true, nil
				}
				return nil, false, nil
			},
		}}); err != nil {
			return err
		}
		if err := ServeModelProviderModels(fh, ProviderModelsOptions{
			ResolveInfo: func(_ context.Context, provider ProviderID) (string, []ModelInfo, bool) {
				switch provider {
				case "far-openai":
					return "OpenAI", []ModelInfo{{Model: "gpt-5", Name: "GPT-5"}}, true
				case "near-anthropic":
					return "Anthropic", []ModelInfo{{Model: "claude-opus", Name: "Claude Opus"}}, true
				default:
					return "", nil, false
				}
			},
		}); err != nil {
			return err
		}
		return ServeSessionModels(fh, SessionModelsOptions{
			AnswersProvider: answersFn,
			WatchWorld: func(onChange func()) func() {
				mu.Lock()
				watchNotify = onChange
				mu.Unlock()
				return func() {}
			},
			SessionAccess: func(_ base.SessionId, callerKey base.CallerKey) bool {
				return string(callerKey) == "person:kim"
			},
		})
	})

	ctx := context.Background()
	dir := t.TempDir()
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(filepath.Join(dir, "test.sqlite"), chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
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
		OnError: func(e host.HostError) {
			t.Logf("host error: %s: %+v", e.Kind, e)
		},
	})
	if err != nil {
		_ = cs.Close(ctx)
		t.Fatalf("CreateHost: %v", err)
	}
	hostRef = h
	defer func() {
		_ = h.Close(context.Background())
		_ = cs.Close(context.Background())
	}()
	report, err := h.Load([]host.HostFacet{
		{Name: "p4.server", Facet: coreFacet},
		{Name: PluginName, Facet: providersFacet},
	}, ctx)
	if err != nil || len(report.Failed) > 0 {
		t.Fatalf("Load: err=%v failed=%+v", err, report.Failed)
	}

	workerPrincipal := base.WorkerPrincipal("s1")
	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var workerRef *host.Reference
	_, err = h.Root(func(rctx host.Ctx) (any, error) {
		var getErr error
		workerRef, getErr = rctx.Get(SessionModels, delta.JsonObjectOf("workspace", "s1", "agents", "own"), host.GetOptions{})
		if getErr != nil {
			return nil, getErr
		}
		if err := waitUntilBool(waitCtx, workerRef.Member("complete"), true); err != nil {
			return nil, err
		}
		provs, _ := workerRef.Member("providers").Value()
		arr, _ := provs.([]any)
		if len(arr) != 2 || arr[0] != "far-openai" || arr[1] != "near-anthropic" {
			t.Fatalf("providers nearest-last = %v, want [far-openai near-anthropic]", arr)
		}
		namesVal, _ := workerRef.Member("names").Value()
		namesObj, _ := namesVal.(*delta.JsonObject)
		if jsonStr(namesObj, "far-openai") != "Far OpenAI" || jsonStr(namesObj, "near-anthropic") != "Personal Anthropic" {
			t.Fatalf("names = %v", namesObj)
		}

		// definition returns pi-ai definition, or NotOfferedCode for missing model/provider.
		def, err := workerRef.Call("definition", delta.JsonObjectOf("provider", "near-anthropic", "model", "claude-opus"), rctx)
		if err != nil {
			t.Fatalf("definition: %v", err)
		}
		if defObj, _ := def.(*delta.JsonObject); jsonStr(defObj, "id") != "claude-opus" {
			t.Fatalf("definition = %v", def)
		}
		if _, err := workerRef.Call("definition", delta.JsonObjectOf("provider", "near-anthropic", "model", "missing"), rctx); err == nil {
			t.Fatalf("expected NotOffered error for missing model")
		} else if pe, ok := err.(*data.PluginError); !ok || pe.Code != NotOfferedCode {
			t.Fatalf("unexpected error for missing model: %v", err)
		}

		// list filters by provider name ("Personal") and model name.
		listVal, err := workerRef.Call("list", delta.JsonObjectOf("query", "personal"), rctx)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if listArr, _ := listVal.([]any); len(listArr) != 1 {
			t.Fatalf("list(personal) len = %d, want 1", len(listArr))
		}

		// ListOffers returns true for offered model, false for unlisted/missing.
		okOffer, err := ListOffers(waitCtx, h, workerRef, ModelChoice{Provider: "near-anthropic", Model: "claude-opus"})
		if err != nil || !okOffer {
			t.Fatalf("ListOffers(offered) = (%v, %v)", okOffer, err)
		}
		noOffer, err := ListOffers(waitCtx, h, workerRef, ModelChoice{Provider: "near-anthropic", Model: "nope"})
		if err != nil || noOffer {
			t.Fatalf("ListOffers(nope) = (%v, %v)", noOffer, err)
		}

		// Live withholding clears providers immediately.
		mu.Lock()
		withheld = true
		notify := watchNotify
		mu.Unlock()
		if notify != nil {
			notify()
		}
		deadline := time.Now().Add(2 * time.Second)
		cleared := false
		for time.Now().Before(deadline) {
			pv, _ := workerRef.Member("providers").Value()
			if arr, ok := pv.([]any); ok && len(arr) == 0 {
				cleared = true
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if !cleared {
			t.Fatalf("providers did not clear after withhold")
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: workerPrincipal})
	if err != nil {
		t.Fatalf("Root(worker): %v", err)
	}

	// Non-session workspace ("pi") with agents="own" lists none.
	piRef, err := h.Get(ctx, SessionModels, delta.JsonObjectOf("workspace", "pi", "agents", "own"), host.GetOptions{})
	if err != nil {
		t.Fatalf("get pi SessionModels: %v", err)
	}
	defer piRef.Release()
	if err := waitUntilBool(waitCtx, piRef.Member("complete"), true); err != nil {
		t.Fatalf("wait pi complete: %v", err)
	}
	if pv, _ := piRef.Member("providers").Value(); len(pv.([]any)) != 0 {
		t.Fatalf("pi own providers = %v, want empty", pv)
	}

	// SessionAccess admits Kim without worker tick, denies Ann.
	if _, err := h.Root(func(rctx host.Ctx) (any, error) {
		kimRef, err := rctx.Get(SessionModels, delta.JsonObjectOf("workspace", "s1", "agents", "own"), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		kimRef.Release()
		return nil, nil
	}, ctx, host.RootOptions{Principal: base.PersonPrincipal("kim", "Kim", "")}); err != nil {
		t.Fatalf("kim get SessionModels: %v", err)
	}

	if _, err := h.Root(func(rctx host.Ctx) (any, error) {
		_, err := rctx.Get(SessionModels, delta.JsonObjectOf("workspace", "s1", "agents", "own"), host.GetOptions{})
		return nil, err
	}, ctx, host.RootOptions{Principal: base.PersonPrincipal("ann", "Ann", "")}); err == nil {
		t.Fatalf("expected denied for ann")
	}

	// Present person admitted for agents="new", outsider denied.
	if _, err := h.Root(func(rctx host.Ctx) (any, error) {
		newRef, err := rctx.Get(SessionModels, delta.JsonObjectOf("workspace", "s1", "agents", "new"), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		newRef.Release()
		return nil, nil
	}, ctx, host.RootOptions{Principal: base.PersonPrincipal("kim", "Kim", "")}); err != nil {
		t.Fatalf("kim get agents=new: %v", err)
	}

	if _, err := h.Root(func(rctx host.Ctx) (any, error) {
		_, err := rctx.Get(SessionModels, delta.JsonObjectOf("workspace", "s1", "agents", "new"), host.GetOptions{})
		return nil, err
	}, ctx, host.RootOptions{Principal: base.PersonPrincipal("outsider", "Out", "")}); err == nil {
		t.Fatalf("expected denied for outsider on agents=new")
	}
}

// Ports apps/p4/plugins/providers/test/model-provider.test.ts:
// ServeBuiltInKind making/deleted hooks, info/source state, authorize, signInAgain, person-only check.
func TestServeBuiltInKind(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	w, err := things.OpenWorld(filepath.Join(dir, "things.sqlite"))
	if err != nil {
		t.Fatalf("OpenWorld: %v", err)
	}
	defer func() { _ = w.Close() }()
	w.RegisterInterfaceOwner(ModelProviderV1)

	db, err := chordsqlitenode.OpenNodeSqliteDatabase(filepath.Join(dir, "chord.sqlite"), chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
	cs, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	var mu sync.Mutex
	created := []string{}
	replaced := []string{}
	removed := []string{}

	var hostRef host.Host
	coreFacet := host.DefineFacet(func(fh host.FacetHost, self host.FacetSelf) error {
		if err := fh.Serve(
			base.EraseRegistry(base.ServerRuntimeRegistry),
			registries.RegistryProvider[*base.ServerRuntime, *base.ServerRuntime]{
				Compose: func(tb registries.RegistryTable[*base.ServerRuntime], _ registries.ComposeContext) (*base.ServerRuntime, error) {
					if len(tb) == 0 {
						return &base.ServerRuntime{Host: hostRef}, nil
					}
					return tb[0].Value, nil
				},
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		return self.Contribute(base.EraseRegistry(base.ServerRuntimeRegistry), &base.ServerRuntime{Host: hostRef})
	})

	anthropicKind := BuiltInModelProviders[2] // pi.providers.anthropic
	kindFacet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		if err := fh.Serve(
			ModelProviderStore,
			host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
				ss := plain.(host.StoreSelf)
				tbl := ss.Table(providers.RowsTable)
				rowsQ := ss.Queries(tbl, host.QueriesOptions{
					Reads: []string{"provider", "providerType", "method"},
					Map: func(r store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						return delta.JsonObjectOf(
							"provider", r["provider"],
							"providerType", "anthropic",
							"method", "api_key",
							"status", "signedIn",
							"source", delta.JsonObjectOf("kind", "env", "variable", "ANTHROPIC_API_KEY"),
						), nil
					},
				}, map[string]host.QueryBuilder{
					"one": {
						Build: func(_ delta.JsonValue) *store.Query {
							return store.NewQuery(providers.RowsTable)
						},
					},
				})
				return contracts.MembersImplementation{
					State: map[string]chord.Watchable[delta.JsonValue]{
						"notFollowed": host.Expose(state.NewConstant(delta.JsonValue([]any{}))),
					},
					Queries: map[string]map[string]contracts.NamedQuery[delta.JsonValue, delta.JsonValue]{
						"rows": rowsQ,
					},
					Methods: map[string]contracts.MethodFunction{
						"create": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
							mu.Lock()
							created = append(created, jsonStr(args.(*delta.JsonObject), "provider"))
							mu.Unlock()
							return nil, nil
						},
						"replace": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
							mu.Lock()
							replaced = append(replaced, jsonStr(args.(*delta.JsonObject), "attempt"))
							mu.Unlock()
							return nil, nil
						},
						"remove": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
							mu.Lock()
							removed = append(removed, jsonStr(args.(*delta.JsonObject), "provider"))
							mu.Unlock()
							return nil, nil
						},
						"authorize": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
							return delta.JsonObjectOf("auth", delta.JsonObjectOf("apiKey", "sk-test")), nil
						},
						"settle":         func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) { return true, nil },
						"variables":      func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) { return []any{}, nil },
						"keyChanged":     func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) { return false, nil },
						"setNotFollowed": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) { return nil, nil },
						"device":         func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) { return "dev-1", nil },
					},
				}, nil
			}),
			host.ServeOptions{Untraced: true},
		); err != nil {
			return err
		}
		if err := fh.Serve(
			ModelProviderAccount,
			host.LocalFactory(func(_ *delta.JsonObject, _ host.Self) (contracts.MembersImplementation, error) {
				return contracts.MembersImplementation{
					State: map[string]chord.Watchable[delta.JsonValue]{
						"account": host.Expose(state.NewConstant(delta.JsonValue(delta.JsonObjectOf(
							"providerType", "anthropic",
							"providerName", "Anthropic",
							"models", []any{},
							"infos", []any{ModelInfoToJSON(testModel("claude-sonnet", "Claude Sonnet"))},
						)))),
					},
				}, nil
			}),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		return ServeBuiltInKind(fh, anthropicKind, ModelProviderType{
			ProviderType: "anthropic",
			Name:         "Anthropic",
		}, w)
	})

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
	hostRef = h
	defer func() {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
	}()

	report, err := h.Load([]host.HostFacet{
		{Name: "p4.server", Facet: coreFacet},
		{Name: PluginName, Facet: kindFacet},
	}, ctx)
	if err != nil || len(report.Failed) > 0 {
		t.Fatalf("Load: err=%v failed=%+v", err, report.Failed)
	}

	// Touching the kind populates cachedHost, then making a thing triggers store.create.
	ownerID := w.MachineOwner()
	pi := w.Pi()
	probeRef, err := h.Get(ctx, anthropicKind.Contract, delta.JsonObjectOf("workspace", pi, "thing", "probe"), host.GetOptions{})
	if err != nil {
		t.Fatalf("probe Get: %v", err)
	}
	probeRef.Release()

	// Non-person make fails with invalid/args.
	if _, err := w.MakeThing(things.ServerCaller(), pi, anthropicKind.Name, "Bad", map[string]any{"attempt": "att-1"}, things.Without{}, false); err == nil {
		t.Fatalf("expected non-person make to be refused")
	}

	madeID, err := w.MakeThing(things.PersonCaller(ownerID), pi, anthropicKind.Name, "Anthropic Key", map[string]any{"attempt": "att-1", "byPerson": ownerID}, things.Without{}, false)
	if err != nil {
		t.Fatalf("MakeThing: %v", err)
	}
	mu.Lock()
	hasCreated := slices.Contains(created, madeID)
	mu.Unlock()
	if !hasCreated {
		t.Fatalf("expected store.create for %s, got %v", madeID, created)
	}

	// Owner reads info, source, calls authorize and signInAgain.
	ownerPrincipal := base.PersonPrincipal(base.PersonId(ownerID), "Owner", "")
	if _, err := h.Root(func(rctx host.Ctx) (any, error) {
		ref, err := rctx.Get(anthropicKind.Contract, delta.JsonObjectOf("workspace", pi, "thing", madeID), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		defer ref.Release()
		infoVal, _ := ref.Member("info").Value()
		infoObj, _ := infoVal.(*delta.JsonObject)
		if jsonStr(infoObj, "providerName") != "Anthropic" {
			return nil, fmt.Errorf("info = %v", infoObj)
		}
		if _, err := ref.Call("signInAgain", delta.JsonObjectOf("attempt", "att-2"), rctx); err != nil {
			return nil, err
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: ownerPrincipal}); err != nil {
		t.Fatalf("Root(owner kind): %v", err)
	}
	mu.Lock()
	hasReplaced := slices.Contains(replaced, "att-2")
	mu.Unlock()
	if !hasReplaced {
		t.Fatalf("expected store.replace for att-2, got %v", replaced)
	}

	if _, err := w.UnlinkThing(things.PersonCaller(ownerID), pi, madeID, "delete"); err != nil {
		t.Fatalf("UnlinkThing(delete): %v", err)
	}
	if err := things.NewJobRunner(w, nil).RunPending(ctx); err != nil {
		t.Fatalf("RunPending: %v", err)
	}
	mu.Lock()
	hasRemoved := slices.Contains(removed, madeID)
	mu.Unlock()
	if !hasRemoved {
		t.Fatalf("expected store.remove for %s, got %v", madeID, removed)
	}
}
