package roamproviders

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// ProviderModelsOptions configures ServeModelProviderModels.
type ProviderModelsOptions struct {
	// ResolveInfo optionally overrides how a provider Thing's live info is read
	// (default reads ModelProviderStore.rows.one + ModelProviderTypes).
	ResolveInfo func(ctx context.Context, provider ProviderID) (providerName string, models []ModelInfo, ok bool)
}

// ServeModelProviderModels serves ModelProviderModels (`pi.providers.model-provider-models` v1),
// admitting the server, sessions' workers, and any signed-in person (`admitSignedIn`).
// Upstream: apps/p4/plugins/providers/model-provider-models.ts:26-71.
func ServeModelProviderModels(h host.FacetHost, opts ...ProviderModelsOptions) error {
	var opt ProviderModelsOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	return h.Serve(
		ModelProviderModels,
		host.AdmittedFactory(func(params *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			provider := ProviderID(jsonStr(params, "provider"))
			if opt.ResolveInfo != nil {
				name, models, ok := opt.ResolveInfo(context.Background(), provider)
				if !ok {
					name = ""
					models = []ModelInfo{}
				}
				modelsJSON := make([]any, len(models))
				for i, m := range models {
					modelsJSON[i] = ModelInfoToJSON(m)
				}
				return contracts.MembersImplementation{
					State: map[string]chord.Watchable[delta.JsonValue]{
						"providerName": host.Expose(state.NewConstant(delta.JsonValue(name))),
						"models":       host.Expose(state.NewConstant(delta.JsonValue(modelsJSON))),
					},
				}, nil
			}

			storeRef := self.Get(ModelProviderStore, delta.NewJsonObject(0))
			rowQuery := self.LiveQuery(storeRef.Queries("rows")["one"], delta.JsonObjectOf("provider", string(provider)), 1)

			providerName := self.Derive([]any{rowQuery}, func(vals []any) (delta.JsonValue, error) {
				found := firstRowObj(vals[0])
				if found == nil {
					return "", nil
				}
				ptype := jsonStr(found, "providerType")
				if ptype == "" {
					return "", nil
				}
				if name, ok := builtInProviderDisplayName(ptype); ok {
					return name, nil
				}
				return ptype, nil
			})

			models := self.Derive([]any{rowQuery}, func(vals []any) (delta.JsonValue, error) {
				found := firstRowObj(vals[0])
				if found == nil {
					return []any{}, nil
				}
				ptype := ProviderTypeID(jsonStr(found, "providerType"))
				accountRef := self.Get(ModelProviderAccount, delta.JsonObjectOf(
					"provider", string(provider),
					"providerType", string(ptype),
				))
				accVal, err := accountRef.Member("account").Value()
				if err != nil {
					return []any{}, nil
				}
				accObj, _ := accVal.(*delta.JsonObject)
				if accObj == nil {
					return []any{}, nil
				}
				if infos, ok := accObj.Value("infos").([]any); ok {
					return infos, nil
				}
				return []any{}, nil
			})

			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"providerName": providerName,
					"models":       models,
				},
			}, nil
		}),
		host.ServeOptions{Admit: admitSignedIn},
	)
}

func admitSignedIn(_ *delta.JsonObject, _ data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
	return host.Expose(state.NewConstant(host.Allow(delta.NewJsonObject(0)))), nil
}

func builtInProviderDisplayName(providerType string) (string, bool) {
	// Consult internal/providers BuiltInProviders table.
	for _, bp := range builtInProviderNames {
		if bp.id == providerType {
			return bp.name, true
		}
	}
	return "", false
}

type providerNameEntry struct {
	id   string
	name string
}

var builtInProviderNames = initBuiltInProviderNames()

func initBuiltInProviderNames() []providerNameEntry {
	out := make([]providerNameEntry, len(providers.BuiltInProviders))
	for i, bp := range providers.BuiltInProviders {
		out[i] = providerNameEntry{
			id:   bp.ProviderType,
			name: bp.Name,
		}
	}
	return out
}

var _ = base.ServerAddress
