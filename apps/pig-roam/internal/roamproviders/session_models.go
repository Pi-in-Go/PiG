package roamproviders

import (
	"context"
	"slices"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// SessionModelsOptions configures ServeSessionModels.
type SessionModelsOptions struct {
	World           *things.World
	AnswersProvider func(workspace string, caller things.Caller) map[string]*things.Answer
	WatchWorld      func(onChange func()) func()
	SessionAccess   func(session base.SessionId, callerKey base.CallerKey) bool
}

// ServeSessionModels serves SessionModelSet (`pi.providers.session-model-set` v2)
// and SessionModels (`pi.providers.session-models` v3) on h.
// Upstream: apps/p4/plugins/providers/session-models.ts:75-316.
func ServeSessionModels(h host.FacetHost, opts SessionModelsOptions) error {
	answersOf := func(workspace string, caller things.Caller) map[string]*things.Answer {
		if opts.AnswersProvider != nil {
			return opts.AnswersProvider(workspace, caller)
		}
		if opts.World != nil {
			return opts.World.Answers(workspace, caller)
		}
		return map[string]*things.Answer{}
	}

	if err := h.Serve(
		SessionModelSet,
		host.LocalFactory(func(params *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			workspace := jsonStr(params, "workspace")
			agents := AgentsScope(jsonStr(params, "agents"))
			caller := things.AgentsCaller()
			if agents == AgentsOwn {
				caller = things.AgentCaller(workspace)
			}

			runtimeReg := self.Registry(base.EraseRegistry(base.ServerRuntimeRegistry))
			pubW := self.Writable(delta.JsonObjectOf(
				"complete", false,
				"providers", []any{},
				"rows", []any{},
				"kinds", delta.NewJsonObject(0),
			))

			var holding *providerHolding
			self.Open(
				func(ctx context.Context) (any, error) {
					rt, _ := runtimeReg.Value().(*base.ServerRuntime)
					var hh host.Host
					if rt != nil {
						hh = rt.Host
					}
					holding = newProviderHolding(hh, pubW, ctx)
					holding.sync(answersOf(workspace, caller))
					var unsub func()
					if opts.WatchWorld != nil {
						unsub = opts.WatchWorld(func() {
							holding.sync(answersOf(workspace, caller))
						})
					}
					return unsub, nil
				},
				func(v any, _ host.NativeCloseReason, _ context.Context) error {
					if unsub, ok := v.(func()); ok && unsub != nil {
						unsub()
					}
					if holding != nil {
						holding.release()
					}
					return nil
				},
			)

			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"set": self.Derive([]any{pubW}, func(vals []any) (delta.JsonValue, error) {
						if len(vals) == 0 || vals[0] == nil {
							return delta.JsonObjectOf(
								"complete", false,
								"providers", []any{},
								"rows", []any{},
								"kinds", delta.NewJsonObject(0),
							), nil
						}
						return vals[0], nil
					}),
				},
			}, nil
		}),
		host.ServeOptions{},
	); err != nil {
		return err
	}

	admitAgents := func(params *delta.JsonObject, principal data.Principal, self host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
		workspace := jsonStr(params, "workspace")
		agents := AgentsScope(jsonStr(params, "agents"))
		parsed, ok := base.ParsePrincipal(principal)
		if ok && parsed.Kind == "server" {
			return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf("granted", []any{"worker"})))), nil
		}
		if agents == AgentsNew {
			var caller things.Caller
			if ok {
				if c, okC := thingsCallerFromPrincipal(parsed); okC {
					caller = c
				}
			}
			if caller.Kind == "" {
				return host.Expose(state.NewConstant(host.Deny("providers: not present in this workspace", Message("notPresent")))), nil
			}
			ans := answersOf(workspace, caller)
			if _, present := ans[workspace]; !present {
				return host.Expose(state.NewConstant(host.Deny("providers: not present in this workspace", Message("notPresent")))), nil
			}
			return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf("granted", []any{})))), nil
		}
		// agents == "own"
		if ok && parsed.Kind == "worker" && string(parsed.Session) == workspace {
			return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf("granted", []any{"worker"})))), nil
		}
		if opts.SessionAccess != nil {
			if !opts.SessionAccess(base.SessionId(workspace), base.CallerKeyOf(principal)) {
				return host.Expose(state.NewConstant(host.Deny("providers: not let in on this session's agent", Message("notInSession")))), nil
			}
			return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf("granted", []any{})))), nil
		}
		ref := self.Get(base.SessionAccess, delta.JsonObjectOf(
			"session", workspace,
			"callerKey", string(base.CallerKeyOf(principal)),
		))
		return self.Derive([]any{ref.Member("answer")}, func(vals []any) (delta.JsonValue, error) {
			if len(vals) == 0 || vals[0] == nil || base.DecodeSessionAccessAnswer(vals[0]) == nil {
				return host.Deny("providers: not let in on this session's agent", Message("notInSession")), nil
			}
			return host.Allow(delta.JsonObjectOf("granted", []any{})), nil
		}), nil
	}

	return h.Serve(
		SessionModels,
		host.AdmittedFactory(func(params *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			workspace := jsonStr(params, "workspace")
			agents := jsonStr(params, "agents")
			setRef := self.Get(SessionModelSet, delta.JsonObjectOf(
				"workspace", workspace,
				"agents", agents,
			))
			defsReg := self.Registry(base.EraseRegistry(ModelDefinitions))

			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"complete": self.Derive([]any{setRef.Member("set")}, func(vals []any) (delta.JsonValue, error) {
						obj, _ := vals[0].(*delta.JsonObject)
						b, _ := obj.Value("complete").(bool)
						return b, nil
					}),
					"providers": self.Derive([]any{setRef.Member("set")}, func(vals []any) (delta.JsonValue, error) {
						obj, _ := vals[0].(*delta.JsonObject)
						if obj == nil {
							return []any{}, nil
						}
						if arr, ok := obj.Value("providers").([]any); ok {
							return arr, nil
						}
						return []any{}, nil
					}),
					"names": self.Derive([]any{setRef.Member("set")}, func(vals []any) (delta.JsonValue, error) {
						obj, _ := vals[0].(*delta.JsonObject)
						namesObj := delta.NewJsonObject(0)
						if obj == nil {
							return namesObj, nil
						}
						rowsArr, _ := obj.Value("rows").([]any)
						for _, raw := range rowsArr {
							if pr, ok := ProviderRowsFromJSON(raw); ok {
								namesObj.Set(string(pr.Provider), pr.Name)
							}
						}
						return namesObj, nil
					}),
				},
				Methods: map[string]contracts.MethodFunction{
					"definition": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						provider := ProviderID(jsonStr(obj, "provider"))
						model := ModelID(jsonStr(obj, "model"))
						setVal, err := setRef.Member("set").Value()
						if err != nil {
							return nil, NotOfferedError(provider, model)
						}
						setObj, _ := setVal.(*delta.JsonObject)
						if setObj == nil {
							return nil, NotOfferedError(provider, model)
						}
						rowsArr, _ := setObj.Value("rows").([]any)
						offered := false
						for _, raw := range rowsArr {
							pr, ok := ProviderRowsFromJSON(raw)
							if !ok || pr.Provider != provider {
								continue
							}
							for _, info := range pr.Models {
								if info.Model == model {
									offered = true
									break
								}
							}
							break
						}
						if !offered {
							return nil, NotOfferedError(provider, model)
						}
						kindsObj, _ := setObj.Value("kinds").(*delta.JsonObject)
						kindName := jsonStr(kindsObj, string(provider))
						defsMap, _ := defsReg.Value().(*providers.OrderedMap[string, providers.TableItem[ModelDefinitionSource]])
						if defsMap == nil {
							return nil, NotOfferedError(provider, model)
						}
						src, ok := defsMap.Get(kindName)
						if !ok {
							return nil, NotOfferedError(provider, model)
						}
						found, exists, err := src.Value.Definition(ctx, provider, model)
						if err != nil {
							return nil, err
						}
						if !exists || found == nil {
							return nil, NotOfferedError(provider, model)
						}
						return found, nil
					},
					"list": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						q := jsonStr(obj, "query")
						setVal, _ := setRef.Member("set").Value()
						setObj, _ := setVal.(*delta.JsonObject)
						var rowsArr []any
						if setObj != nil {
							rowsArr, _ = setObj.Value("rows").([]any)
						}
						parsed := make([]ProviderRows, 0, len(rowsArr))
						for _, raw := range rowsArr {
							if pr, ok := ProviderRowsFromJSON(raw); ok {
								parsed = append(parsed, pr)
							}
						}
						matched := FilteredRows(parsed, q)
						out := make([]any, len(matched))
						for i, pr := range matched {
							out[i] = ProviderRowsToJSON(pr)
						}
						return out, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{Admit: admitAgents},
	)
}

type heldProviderModels struct {
	ref    *host.Reference
	cancel context.CancelFunc
	name   *string
	models []ModelInfo
	hasM   bool
}

type providerHolding struct {
	host host.Host
	out  state.Writable[any]
	ctx  context.Context

	mu        sync.Mutex
	providers []ProviderID
	kinds     map[ProviderID]string
	names     map[ProviderID]string
	synced    bool
	held      map[ProviderID]*heldProviderModels
	ended     bool
}

func newProviderHolding(hh host.Host, out state.Writable[any], ctx context.Context) *providerHolding {
	return &providerHolding{
		host:  hh,
		out:   out,
		ctx:   ctx,
		kinds: make(map[ProviderID]string),
		names: make(map[ProviderID]string),
		held:  make(map[ProviderID]*heldProviderModels),
	}
}

func (ph *providerHolding) sync(answers map[string]*things.Answer) {
	ph.mu.Lock()
	defer ph.mu.Unlock()
	if ph.ended {
		return
	}
	ph.synced = true

	type candidate struct {
		id    ProviderID
		kind  string
		name  string
		depth int
	}
	var list []candidate
	for thingID, ans := range answers {
		if ans == nil {
			continue
		}
		if ans.Implements != ModelProviderV1.Name {
			continue
		}
		if !slices.Contains(ans.Ticks, "use") {
			continue
		}
		list = append(list, candidate{
			id:    ProviderID(thingID),
			kind:  ans.Kind,
			name:  ans.Name,
			depth: ans.Depth,
		})
	}
	// Nearest last (descending depth), ties broken by provider ID ascending.
	slices.SortFunc(list, func(a, b candidate) int {
		if a.depth != b.depth {
			return b.depth - a.depth
		}
		if a.id < b.id {
			return -1
		}
		if a.id > b.id {
			return 1
		}
		return 0
	})

	ph.providers = make([]ProviderID, len(list))
	ph.kinds = make(map[ProviderID]string, len(list))
	ph.names = make(map[ProviderID]string, len(list))
	wanted := make(map[ProviderID]bool, len(list))
	for i, c := range list {
		ph.providers[i] = c.id
		ph.kinds[c.id] = c.kind
		ph.names[c.id] = c.name
		wanted[c.id] = true
	}

	for id, hpm := range ph.held {
		if wanted[id] {
			continue
		}
		hpm.cancel()
		if hpm.ref != nil {
			hpm.ref.Release()
		}
		delete(ph.held, id)
	}
	for _, id := range ph.providers {
		if _, ok := ph.held[id]; !ok {
			ph.held[id] = ph.holdLocked(id)
		}
	}
	ph.publishLocked()
}

func (ph *providerHolding) holdLocked(provider ProviderID) *heldProviderModels {
	hctx, cancel := context.WithCancel(ph.ctx)
	hpm := &heldProviderModels{cancel: cancel}
	if ph.host == nil {
		return hpm
	}
	go func() {
		ref, err := ph.host.Get(hctx, ModelProviderModels, delta.JsonObjectOf("provider", string(provider)), host.GetOptions{})
		if err != nil {
			return
		}
		ph.mu.Lock()
		if ph.ended || ph.held[provider] != hpm {
			ph.mu.Unlock()
			ref.Release()
			return
		}
		hpm.ref = ref
		ph.mu.Unlock()

		go ph.watchMember(hctx, ref.Member("providerName"), func(v delta.JsonValue) {
			s, _ := v.(string)
			ph.mu.Lock()
			if !ph.ended && ph.held[provider] == hpm {
				hpm.name = &s
				ph.publishLocked()
			}
			ph.mu.Unlock()
		})
		go ph.watchMember(hctx, ref.Member("models"), func(v delta.JsonValue) {
			arr, _ := v.([]any)
			models := make([]ModelInfo, 0, len(arr))
			for _, item := range arr {
				if info, ok := ModelInfoFromJSON(item); ok {
					models = append(models, info)
				}
			}
			ph.mu.Lock()
			if !ph.ended && ph.held[provider] == hpm {
				hpm.models = models
				hpm.hasM = true
				ph.publishLocked()
			}
			ph.mu.Unlock()
		})
	}()
	return hpm
}

func (ph *providerHolding) watchMember(ctx context.Context, member *host.ReferenceMember, onVal func(delta.JsonValue)) {
	w, err := member.Watch(ctx)
	if err != nil {
		return
	}
	defer func() { _, _ = w.Stop() }()
	if ctx.Err() != nil {
		return
	}
	onVal(w.Value())
	if !chord.StartUnlessEnded(func() {
		w.Start(func(_ context.Context, call chord.WatchCall[delta.JsonValue]) error {
			if call.Kind == chord.WatchCallValue {
				onVal(call.Value)
			}
			return nil
		})
	}) {
		return
	}
	<-ctx.Done()
}

func (ph *providerHolding) readyLocked(id ProviderID) bool {
	hpm := ph.held[id]
	return hpm != nil && hpm.name != nil && hpm.hasM
}

func (ph *providerHolding) publishLocked() {
	if ph.ended {
		return
	}
	before, _ := ph.out.Value().(*delta.JsonObject)
	var beforeProviders map[ProviderID]bool
	if before != nil {
		if arr, ok := before.Value("providers").([]any); ok {
			beforeProviders = make(map[ProviderID]bool, len(arr))
			for _, p := range arr {
				if s, ok := p.(string); ok {
					beforeProviders[ProviderID(s)] = true
				}
			}
		}
	}
	pending := !ph.synced
	if !pending {
		for _, id := range ph.providers {
			if !ph.readyLocked(id) {
				pending = true
				break
			}
		}
	}
	outProviders := make([]any, 0, len(ph.providers))
	outRows := make([]any, 0, len(ph.providers))
	for _, id := range ph.providers {
		if (pending && !beforeProviders[id]) || !ph.readyLocked(id) {
			continue
		}
		hpm := ph.held[id]
		providerName := *hpm.name
		displayName := ph.names[id]
		if displayName == "" {
			displayName = providerName
		}
		outProviders = append(outProviders, string(id))
		outRows = append(outRows, ProviderRowsToJSON(ProviderRows{
			Provider:     id,
			Name:         displayName,
			ProviderName: providerName,
			Models:       hpm.models,
		}))
	}
	kindsObj := delta.NewJsonObject(len(ph.kinds))
	for id, k := range ph.kinds {
		kindsObj.Set(string(id), k)
	}
	_ = ph.out.Set(delta.JsonObjectOf(
		"complete", !pending,
		"providers", outProviders,
		"rows", outRows,
		"kinds", kindsObj,
	))
}

func (ph *providerHolding) release() {
	ph.mu.Lock()
	defer ph.mu.Unlock()
	ph.ended = true
	for _, hpm := range ph.held {
		hpm.cancel()
		if hpm.ref != nil {
			hpm.ref.Release()
		}
	}
	clear(ph.held)
}
