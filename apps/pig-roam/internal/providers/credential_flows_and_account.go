package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// SignInLabels holds the labels of a provider's sign-in methods.
// Upstream: apps/p4/plugins/providers/credential-flows.ts:19.
type SignInLabels struct {
	OAuth  string
	APIKey string
}

// ServeCredentialFlows serves the CredentialFlows registry on h using FirstByKey.
// Upstream: apps/p4/plugins/providers/credential-flows.ts:14-16.
func ServeCredentialFlows(h host.FacetHost) error {
	return h.Serve(
		base.EraseRegistry(CredentialFlows),
		registries.RegistryProvider[[]CredentialFlow, *OrderedMap[FlowName, TableItem[CredentialFlow]]]{
			Compose: FirstByKey(func(f CredentialFlow) FlowName { return f.Flow }),
		}.Erase(),
		host.ServeOptions{},
	)
}

// ModelProviderFlow builds the CredentialFlow for a model provider kind: OAuth
// first when present, then API key, loading the provider lazily on run and
// refusing to start login if ctx was already cancelled while loading.
// Upstream: apps/p4/plugins/providers/credential-flows.ts:25-57.
func ModelProviderFlow(
	flow FlowName,
	labels SignInLabels,
	load func() (*ai.ModelsProvider, error),
	deviceID func(ctx context.Context) (string, error),
) CredentialFlow {
	var methods []CredentialMethod
	if labels.OAuth != "" {
		methods = append(methods, CredentialMethod{
			Method: string(SignInMethodOAuth),
			Label:  Message("providerText", labels.OAuth),
		})
	}
	if labels.APIKey != "" {
		methods = append(methods, CredentialMethod{
			Method: string(SignInMethodAPIKey),
			Label:  Message("providerText", labels.APIKey),
		})
	}
	return CredentialFlow{
		Flow:    flow,
		Methods: methods,
		Run: func(ctx context.Context, interaction CredentialInteraction, method string) (delta.JsonValue, error) {
			p, err := load()
			if err != nil {
				return nil, err
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			aiInteraction := ai.AuthInteraction{
				Prompt: interaction.Prompt,
				Notify: interaction.Notify,
			}
			var cred ai.Credential
			switch {
			case method == string(SignInMethodOAuth) && p.Auth.OAuth != nil && p.Auth.OAuth.Login != nil:
				var devID string
				if deviceID != nil {
					devID, err = deviceID(ctx)
					if err != nil {
						return nil, err
					}
					if err := ctx.Err(); err != nil {
						return nil, err
					}
				}
				cred, err = p.Auth.OAuth.Login(ctx, aiInteraction, ai.LoginOptions{
					GetDeviceID: func() string { return devID },
				})
			case method == string(SignInMethodAPIKey) && p.Auth.APIKey != nil && p.Auth.APIKey.Login != nil:
				cred, err = p.Auth.APIKey.Login(ctx, aiInteraction)
			default:
				return nil, fmt.Errorf("providers: %s has no sign-in by %s", flow, method)
			}
			if err != nil {
				return nil, err
			}
			return credentialToDelta(cred)
		},
	}
}

func credentialToDelta(cred ai.Credential) (delta.JsonValue, error) {
	raw, err := json.Marshal(cred)
	if err != nil {
		return nil, err
	}
	var m any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return goToDelta(m), nil
}

// LoaderOf memoizes a lazy provider load; concurrent callers share one load, and
// a failed load is forgotten so the next call retries.
// Upstream: apps/p4/plugins/providers/server.ts:65-77.
func LoaderOf(load func() (*ai.ModelsProvider, error)) func() (*ai.ModelsProvider, error) {
	var (
		mu      sync.Mutex
		done    chan struct{}
		cached  *ai.ModelsProvider
		loadErr error
	)
	return func() (*ai.ModelsProvider, error) {
		mu.Lock()
		if cached != nil {
			p := cached
			mu.Unlock()
			return p, nil
		}
		if done != nil {
			ch := done
			mu.Unlock()
			<-ch
			mu.Lock()
			p, err := cached, loadErr
			mu.Unlock()
			return p, err
		}
		ch := make(chan struct{})
		done = ch
		mu.Unlock()

		p, err := load()

		mu.Lock()
		if err == nil && p != nil {
			cached = p
			loadErr = nil
		} else {
			if err == nil {
				err = fmt.Errorf("providers: loader returned nil provider")
			}
			loadErr = err
			done = nil
		}
		mu.Unlock()
		close(ch)
		return p, err
	}
}

// BuiltInLoader returns a lazy loader for a built-in PiG ai provider by id.
func BuiltInLoader(providerType ProviderTypeID) func() (*ai.ModelsProvider, error) {
	return LoaderOf(func() (*ai.ModelsProvider, error) {
		for _, p := range ai.BuiltinProviders() {
			if p.ID == string(providerType) {
				return p, nil
			}
		}
		return nil, fmt.Errorf("providers: pi-ai has no provider %s", providerType)
	})
}

// ModelInfoFromAI converts a PiG ai.Model into a ModelInfo summary.
// Upstream: apps/p4/plugins/providers/model-provider-account.ts:123-132.
func ModelInfoFromAI(m *ai.Model) ModelInfo {
	name := m.DisplayName
	if name == "" {
		name = m.ID
	}
	return ModelInfo{
		Model:         ModelID(m.ID),
		Name:          name,
		Reasoning:     m.ProviderMeta.Reasoning,
		ContextWindow: m.Capabilities.ContextWindow,
		Cost: ModelCost{
			Input:      m.Capabilities.InputCostPer1M,
			Output:     m.Capabilities.OutputCostPer1M,
			CacheRead:  m.Capabilities.CacheReadCostPer1M,
			CacheWrite: m.Capabilities.CacheWriteCostPer1M,
		},
	}
}

// ModelInfoToJSON encodes a ModelInfo to a *delta.JsonObject.
func ModelInfoToJSON(info ModelInfo) *delta.JsonObject {
	return delta.JsonObjectOf(
		"model", string(info.Model),
		"name", info.Name,
		"reasoning", info.Reasoning,
		"contextWindow", float64(info.ContextWindow),
		"cost", delta.JsonObjectOf(
			"input", info.Cost.Input,
			"output", info.Cost.Output,
			"cacheRead", info.Cost.CacheRead,
			"cacheWrite", info.Cost.CacheWrite,
		),
	)
}

// ModelInfoFromJSON decodes a ModelInfo from a delta.JsonValue.
func ModelInfoFromJSON(v delta.JsonValue) (ModelInfo, bool) {
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return ModelInfo{}, false
	}
	costObj, _ := obj.Value("cost").(*delta.JsonObject)
	info := ModelInfo{
		Model:         ModelID(jsonStr(obj, "model")),
		Name:          jsonStr(obj, "name"),
		Reasoning:     jsonBool(obj, "reasoning"),
		ContextWindow: int(jsonFloat(obj, "contextWindow")),
		Cost: ModelCost{
			Input:      jsonFloat(costObj, "input"),
			Output:     jsonFloat(costObj, "output"),
			CacheRead:  jsonFloat(costObj, "cacheRead"),
			CacheWrite: jsonFloat(costObj, "cacheWrite"),
		},
	}
	return info, true
}

func jsonBool(obj *delta.JsonObject, key string) bool {
	if obj == nil {
		return false
	}
	b, _ := obj.Value(key).(bool)
	return b
}

func jsonFloat(obj *delta.JsonObject, key string) float64 {
	if obj == nil {
		return 0
	}
	switch n := obj.Value(key).(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	default:
		return 0
	}
}

// ProviderRowsToJSON encodes ProviderRows to a *delta.JsonObject.
func ProviderRowsToJSON(r ProviderRows) *delta.JsonObject {
	models := make([]any, len(r.Models))
	for i, m := range r.Models {
		models[i] = ModelInfoToJSON(m)
	}
	return delta.JsonObjectOf(
		"provider", string(r.Provider),
		"providerName", r.ProviderName,
		"models", models,
	)
}

// ProviderRowsFromJSON decodes ProviderRows from a delta.JsonValue.
func ProviderRowsFromJSON(v delta.JsonValue) (ProviderRows, bool) {
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return ProviderRows{}, false
	}
	rawModels, _ := obj.Value("models").([]any)
	models := make([]ModelInfo, 0, len(rawModels))
	for _, rm := range rawModels {
		if info, ok := ModelInfoFromJSON(rm); ok {
			models = append(models, info)
		}
	}
	return ProviderRows{
		Provider:     ProviderID(jsonStr(obj, "provider")),
		ProviderName: jsonStr(obj, "providerName"),
		Models:       models,
	}, true
}

// ModelDefinitionToDelta serializes a PiG ai.Model to plain JSON (delta.JsonValue).
func ModelDefinitionToDelta(m *ai.Model) (delta.JsonValue, error) {
	if m == nil {
		return nil, nil
	}
	cp := *m
	cp.Provider = nil
	raw, err := json.Marshal(&cp)
	if err != nil {
		return nil, err
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return goToDelta(out), nil
}

// ModelDefinitionFromDelta decodes a plain JSON definition back into *ai.Model.
func ModelDefinitionFromDelta(v delta.JsonValue) (*ai.Model, error) {
	raw, err := json.Marshal(deltaToGo(v))
	if err != nil {
		return nil, err
	}
	var m ai.Model
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// shippedModels caches one ModelProviderType's shipped models, lazily converting
// each model to plain JSON and ModelInfo on the first cut that includes it.
// Upstream: apps/p4/plugins/providers/model-provider-account.ts:78-104.
type shippedModels struct {
	providerName string
	models       []*ai.Model

	mu   sync.Mutex
	made map[string]shippedEntry
}

type shippedEntry struct {
	definition delta.JsonValue
	info       *delta.JsonObject
}

func newShippedModels(providerName string, models []*ai.Model) *shippedModels {
	return &shippedModels{
		providerName: providerName,
		models:       models,
		made:         make(map[string]shippedEntry),
	}
}

func (s *shippedModels) cut(has map[string]bool) ([]any, []any) {
	defs := make([]any, 0)
	infos := make([]any, 0)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.models {
		if has != nil && !has[m.ID] {
			continue
		}
		entry, ok := s.made[m.ID]
		if !ok {
			def, err := ModelDefinitionToDelta(m)
			if err != nil {
				continue
			}
			entry = shippedEntry{
				definition: def,
				info:       ModelInfoToJSON(ModelInfoFromAI(m)),
			}
			s.made[m.ID] = entry
		}
		defs = append(defs, entry.definition)
		infos = append(infos, entry.info)
	}
	return defs, infos
}

type shippedCache struct {
	mu      sync.Mutex
	entries map[string]*shippedSlot // keyed by providerType + loader pointer identity
}

type shippedSlot struct {
	entry *ModelProviderType
	done  chan struct{}
	val   *shippedModels
	err   error
}

var globalShipped = &shippedCache{entries: make(map[string]*shippedSlot)}

func (c *shippedCache) get(t *ModelProviderType) (*shippedModels, error) {
	key := fmt.Sprintf("%s:%p", t.ProviderType, t)
	c.mu.Lock()
	slot, ok := c.entries[key]
	if ok {
		c.mu.Unlock()
		<-slot.done
		return slot.val, slot.err
	}
	slot = &shippedSlot{entry: t, done: make(chan struct{})}
	c.entries[key] = slot
	c.mu.Unlock()

	p, err := t.Load()
	if err == nil && p != nil {
		var list []*ai.Model
		if p.GetModels != nil {
			list, err = p.GetModels()
		}
		if err == nil {
			slot.val = newShippedModels(t.Name, list)
		}
	}
	if err != nil {
		slot.err = err
		c.mu.Lock()
		if c.entries[key] == slot {
			delete(c.entries, key)
		}
		c.mu.Unlock()
	}
	close(slot.done)
	return slot.val, slot.err
}

// ServeModelProviderAccount serves ModelProviderAccount (`p4.providers.model-provider-account` v1) on h.
// Upstream: apps/p4/plugins/providers/model-provider-account.ts:29-55.
func ServeModelProviderAccount(h host.FacetHost) error {
	return h.Serve(
		ModelProviderAccount,
		host.LocalFactory(func(params *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			provider := jsonStr(params, "provider")
			providerType := ProviderTypeID(jsonStr(params, "providerType"))
			typesReg := self.Registry(base.EraseRegistry(ModelProviderTypes))
			storeRef := self.Get(ModelProviderStore, delta.NewJsonObject(0))
			rowQuery := self.LiveQuery(storeRef.Queries("rows")["one"], delta.JsonObjectOf("provider", provider), 1)
			modelsWritable := self.Writable(nil)

			loaded := self.FollowOver(typesReg, func(val any, _ host.FollowObserver[any], _ context.Context) (*host.FollowAttachment[delta.JsonValue], error) {
				offered, _ := val.(*OrderedMap[ProviderTypeID, TableItem[ModelProviderType]])
				item, ok := offered.Get(providerType)
				if !ok {
					cur, _ := typesReg.Value().(*OrderedMap[ProviderTypeID, TableItem[ModelProviderType]])
					if _, still := cur.Get(providerType); !still {
						_ = modelsWritable.Set(nil)
					}
					return &host.FollowAttachment[delta.JsonValue]{Value: nil, Detach: func() {}}, nil
				}
				entryCopy := item.Value
				shipped, err := globalShipped.get(&entryCopy)
				if err != nil {
					return nil, err
				}
				cur, _ := typesReg.Value().(*OrderedMap[ProviderTypeID, TableItem[ModelProviderType]])
				if curItem, still := cur.Get(providerType); still && curItem.Plugin == item.Plugin {
					_ = modelsWritable.Set(shipped)
				}
				return &host.FollowAttachment[delta.JsonValue]{Value: shipped.providerName, Detach: func() {}}, nil
			})
			self.RetryOn(typesReg)

			account := self.Derive([]any{rowQuery, loaded, modelsWritable}, func(vals []any) (delta.JsonValue, error) {
				rowObj, _ := vals[0].(*delta.JsonObject)
				name, _ := vals[1].(string)
				shipped, _ := vals[2].(*shippedModels)
				if rowObj == nil || name == "" || shipped == nil {
					return nil, nil
				}
				rowsArr, _ := rowObj.Value("rows").([]any)
				if len(rowsArr) == 0 {
					return nil, nil
				}
				found, _ := rowsArr[0].(*delta.JsonObject)
				if found == nil || ProviderTypeID(jsonStr(found, "providerType")) != providerType {
					return nil, nil
				}
				var cutSet map[string]bool
				if rawModels := found.Value("models"); rawModels != nil {
					if arr, ok := rawModels.([]any); ok {
						cutSet = make(map[string]bool, len(arr))
						for _, m := range arr {
							if id, ok := m.(string); ok {
								cutSet[id] = true
							}
						}
					}
				}
				defs, infos := shipped.cut(cutSet)
				return delta.JsonObjectOf(
					"providerType", string(providerType),
					"providerName", shipped.providerName,
					"models", defs,
					"infos", infos,
				), nil
			})

			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"account": account,
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

// AccountDefinition reads model's plain JSON definition from ModelProviderAccount.
// Upstream: apps/p4/plugins/providers/model-provider-account.ts:110-120.
func AccountDefinition(ctx context.Context, h host.Host, providerType ProviderTypeID, provider ProviderID, model ModelID) (delta.JsonValue, bool, error) {
	ref, err := h.Get(ctx, ModelProviderAccount, delta.JsonObjectOf(
		"provider", string(provider),
		"providerType", string(providerType),
	), host.GetOptions{})
	if err != nil {
		return nil, false, err
	}
	defer ref.Release()
	accVal, err := ref.Member("account").Value()
	if err != nil {
		return nil, false, err
	}
	accObj, ok := accVal.(*delta.JsonObject)
	if !ok || accObj == nil {
		return nil, false, nil
	}
	infos, _ := accObj.Value("infos").([]any)
	models, _ := accObj.Value("models").([]any)
	for i, raw := range infos {
		if obj, ok := raw.(*delta.JsonObject); ok && ModelID(jsonStr(obj, "model")) == model {
			if i < len(models) {
				return models[i], true, nil
			}
		}
	}
	return nil, false, nil
}
