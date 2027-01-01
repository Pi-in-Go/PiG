// SPDX-License-Identifier: MIT

package sdk

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"sync"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

const (
	HooksHostBridgeContractName   = "pi.hooks.host"
	HooksPluginBridgeContractName = "pi.hooks.plugin"

	ServerRuntimeRegistryName = "pi.server-runtime"
	WorkerRuntimeRegistryName = "pi.worker-runtime"
	ThingsContractName        = "pi.things.things"
	SessionAccessContractName = "pi.session-access"
	HttpRegistryName          = "chord.http"
)

// HTTPRequest is an HTTP request delivered to a native Go plugin's Http route handler.
type HTTPRequest struct {
	Method    string
	Path      string
	RawQuery  string
	Params    map[string]string
	Headers   http.Header
	Origin    string
	Body      []byte
	Principal data.Principal
}

// HTTPResponse is an HTTP response returned by a native Go plugin's Http route handler.
type HTTPResponse struct {
	Kind    string // "json" | "text" | "html" | "bytes" | "redirect" | "empty" | "error"
	Status  int
	Headers http.Header
	Body    string
	Bytes   []byte
	Value   any
	To      string
	Mime    string
	Message string
}

// HTTPRouteHandler handles one contributed Http route in a native Go plugin.
type HTTPRouteHandler func(ctx context.Context, req HTTPRequest) (HTTPResponse, error)

// HTTPRoute defines one HTTP route in an HTTPContribution.
type HTTPRoute struct {
	Key       string // e.g. "GET /api/custom/:id"
	Public    bool
	CrossSite bool
	Handler   HTTPRouteHandler
}

// HTTPContribution is contributed to sdk.Http by a native Go plugin.
type HTTPContribution struct {
	Routes []HTTPRoute
}

// Http is the Chord registry token ("chord.http", v1) for native Go plugins.
var Http = mustDefineSDKRegistry(HttpRegistryName, 1)

// SessionAccessContract returns the native remote contract "pi.session-access" (v1).
func SessionAccessContract(serverKind *contracts.HostKind) (*contracts.Contract, error) {
	if serverKind == nil {
		serverKind = GoPluginParentHostKind()
	}
	answerSchema := contracts.Union([]contracts.Schema{
		contracts.Nul(),
		contracts.Obj(
			contracts.Prop("agentThing", contracts.Str()),
			contracts.Prop("ticks", contracts.Arr(contracts.Str())),
		),
	})
	return contracts.Remote(SessionAccessContractName, contracts.RemoteDeclaration{
		Version: 1,
		Params: contracts.Params{
			contracts.Prop("session", contracts.Str()),
			contracts.Prop("callerKey", contracts.Str()),
		},
		HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
			return serverKind.Address(nil), nil
		},
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("answer", answerSchema),
		},
	})
}

func mustDefineSDKRegistry(name string, version int) registries.Registry[any, any] {
	r, err := registries.DefineRegistry[any, any](name, registries.DefineRegistryOptions{Version: version})
	if err != nil {
		panic(fmt.Sprintf("chord/sdk: define registry %q: %v", name, err))
	}
	return r
}

// HooksHostBridgeContract returns "pi.hooks.host" (v1) addressed to serverKind.
func HooksHostBridgeContract(serverKind *contracts.HostKind) (*contracts.Contract, error) {
	if serverKind == nil {
		serverKind = GoPluginParentHostKind()
	}
	admitSchema := contracts.Obj()
	return contracts.Remote(HooksHostBridgeContractName, contracts.RemoteDeclaration{
		Version:   1,
		Params:    contracts.Params{},
		Admission: &admitSchema,
		HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
			return serverKind.Address(nil), nil
		},
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("snapshots", contracts.Unknown()),
		},
		Methods: []contracts.RemoteMethodEntry{
			contracts.Meth("call", contracts.NewMethod(contracts.Unknown(), contracts.Unknown())),
		},
	})
}

// HooksPluginBridgeContract returns "pi.hooks.plugin" (v1) parameterized by plugin name.
func HooksPluginBridgeContract() *contracts.Contract {
	admitSchema := contracts.Obj()
	c, err := contracts.Remote(HooksPluginBridgeContractName, contracts.RemoteDeclaration{
		Version:   1,
		Params:    contracts.Params{contracts.Prop("plugin", contracts.Str())},
		Admission: &admitSchema,
		HostAddress: func(params *delta.JsonObject) (contracts.Address, error) {
			name, _ := params.Value("plugin").(string)
			return GoPluginAddress(name), nil
		},
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("entries", contracts.Unknown()),
		},
		Methods: []contracts.RemoteMethodEntry{
			contracts.Meth("invoke", contracts.NewMethod(contracts.Unknown(), contracts.Unknown())),
		},
	})
	if err != nil {
		panic("chord/sdk: declare HooksPluginBridgeContract: " + err.Error())
	}
	return c
}

// HooksBridgeFacet serves the unified "pi.hooks.plugin" (v1) bridge on a native
// Go plugin host, exposing Http (and future contributed registries) with strict
// server-only admission (Rule 1).
func HooksBridgeFacet() host.Facet {
	var mu sync.RWMutex
	liveSlots := map[string]map[string]map[string]func(context.Context, delta.JsonValue) (delta.JsonValue, error){}

	return host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		// Serve chord.http locally so Go plugins can self.Contribute(sdk.Http, sdk.HTTPContribution{...}).
		if err := fh.Serve(Http, registries.RegistryProvider[any, any]{
			Compose: func(table registries.RegistryTable[any], _ registries.ComposeContext) (any, error) {
				entries := make([]any, 0, len(table))
				slotMap := map[string]map[string]func(context.Context, delta.JsonValue) (delta.JsonValue, error){}
				seq := 0
				for _, item := range table {
					contrib, ok := item.Value.(HTTPContribution)
					if !ok {
						if ptr, ok2 := item.Value.(*HTTPContribution); ok2 && ptr != nil {
							contrib = *ptr
						} else {
							continue
						}
					}
					seq++
					contribID := fmt.Sprintf("%s#%d", item.Plugin, seq)
					slots := map[string]func(context.Context, delta.JsonValue) (delta.JsonValue, error){}
					rawRoutes := make([]any, 0, len(contrib.Routes))
					slotNames := make([]any, 0, len(contrib.Routes))
					for _, rt := range contrib.Routes {
						if rt.Key == "" || rt.Handler == nil {
							continue
						}
						handler := rt.Handler
						rawRoutes = append(rawRoutes, delta.JsonObjectOf(
							"key", rt.Key,
							"public", rt.Public,
							"crossSite", rt.CrossSite,
						))
						slotNames = append(slotNames, rt.Key)
						slots[rt.Key] = func(ctx context.Context, rawReq delta.JsonValue) (delta.JsonValue, error) {
							resp, err := handler(ctx, decodeSDKHTTPRequest(rawReq))
							if err != nil {
								return nil, err
							}
							return encodeSDKHTTPResponse(resp), nil
						}
					}
					slotMap[contribID] = slots
					entries = append(entries, delta.JsonObjectOf(
						"plugin", item.Plugin,
						"contribId", contribID,
						"value", delta.JsonObjectOf("routes", rawRoutes),
						"slots", slotNames,
					))
				}
				mu.Lock()
				liveSlots[HttpRegistryName] = slotMap
				mu.Unlock()
				return entries, nil
			},
		}.Erase(), host.ServeOptions{}); err != nil {
			return err
		}
		opsRegs, err := serveServerOpsRegistries(fh, &mu, liveSlots)
		if err != nil {
			return err
		}
		if err := serveSDKWorkerHookRegistries(fh, &mu, liveSlots); err != nil {
			return err
		}
		configRegs := []registries.Registry[any, any]{ConfigFiles, KeptDeclarations, LockedKeeps}
		for _, reg := range configRegs {
			if err := fh.Serve(reg, registries.RegistryProvider[any, any]{Compose: func(table registries.RegistryTable[any], _ registries.ComposeContext) (any, error) {
				entries := make([]any, 0, len(table))
				for _, item := range table {
					var values []any
					switch v := item.Value.(type) {
					case []ConfigFileDeclaration:
						for _, d := range v {
							values = append(values, d.JSON())
						}
					case []KeptDeclaration:
						for _, d := range v {
							values = append(values, d.JSON())
						}
					case []LockedKeep:
						for _, d := range v {
							values = append(values, d.JSON())
						}
					case interface{ JSON() *delta.JsonObject }:
						values = []any{v.JSON()}
					default:
						return nil, fmt.Errorf("%s: invalid contribution", reg.Name)
					}
					if len(values) > 0 {
						entries = append(entries, delta.JsonObjectOf("plugin", item.Plugin, "contribId", item.Plugin, "value", values, "slots", []any{}))
					}
				}
				return entries, nil
			}}.Erase(), host.ServeOptions{}); err != nil {
				return err
			}
		}

		// Serve pi.hooks.plugin with strict server-only admission (Rule 1).
		return fh.Serve(HooksPluginBridgeContract(), host.AdmittedFactory(func(_ *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			regs := make([]any, 0, 1+len(opsRegs)+len(configRegs)+len(sdkWorkerHookSpecs))
			regs = append(regs, self.Registry(Http))
			for _, tok := range opsRegs {
				regs = append(regs, self.Registry(tok))
			}
			configStart := len(regs)
			for _, reg := range configRegs {
				regs = append(regs, self.Registry(reg))
			}
			workerStart := len(regs)
			regs = append(regs, sdkWorkerHookWatches(self)...)
			entriesWatch := self.Derive(regs, func(vals []any) (delta.JsonValue, error) {
				httpEntries, _ := vals[0].([]any)
				if httpEntries == nil {
					httpEntries = []any{}
				}
				out := delta.JsonObjectOf(HttpRegistryName, httpEntries)
				for i, tok := range opsRegs {
					entries, _ := vals[i+1].([]any)
					if entries == nil {
						entries = []any{}
					}
					out.Set(tok.Name, entries)
				}
				for i, reg := range configRegs {
					entries, _ := vals[configStart+i].([]any)
					if entries == nil {
						entries = []any{}
					}
					out.Set(reg.Name, entries)
				}
				sdkWorkerHookAddEntries(out, vals[workerStart:])
				return out, nil
			})
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"entries": entriesWatch,
				},
				Methods: map[string]contracts.MethodFunction{
					"invoke": func(rawArgs delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := rawArgs.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.NewChordError(data.ChordErrorInit{Code: data.CodeInvalid, Message: "hookbridge: invoke expects object"}, nil)
						}
						hookName, _ := obj.Value("hook").(string)
						contribID, _ := obj.Value("contribId").(string)
						slot, _ := obj.Value("slot").(string)
						mu.RLock()
						fn := liveSlots[hookName][contribID][slot]
						mu.RUnlock()
						if fn == nil {
							return nil, data.NewChordError(data.ChordErrorInit{Code: data.CodeUnavailable, Message: "hookbridge: slot not found"}, nil)
						}
						return fn(ctx, obj.Value("args"))
					},
				},
			}, nil
		}), host.ServeOptions{
			Admit: func(_ *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
				if principal != nil {
					if kind, _ := principal.Value("kind").(string); kind == "roam-host" || kind == "server" {
						return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf()))), nil
					}
				}
				return host.Expose(state.NewConstant(host.Deny("hookbridge: server principal required"))), nil
			},
		})
	})
}

// HostBridgeClient provides typed Go SDK access to pi.hooks.host (ServerRuntime,
// Things, WorkerRuntime, etc.) from a native Go plugin.
type HostBridgeClient struct {
	ref *host.Reference
}

// DialHostBridge connects to pi.hooks.host on the parent server host.
func DialHostBridge(ctx context.Context, h host.Host, serverKind *contracts.HostKind) (*HostBridgeClient, error) {
	c, err := HooksHostBridgeContract(serverKind)
	if err != nil {
		return nil, err
	}
	ref, err := h.Get(ctx, c, delta.JsonObjectOf(), host.GetOptions{})
	if err != nil {
		return nil, err
	}
	return &HostBridgeClient{ref: ref}, nil
}

// Release releases the underlying Chord reference.
func (c *HostBridgeClient) Release() {
	if c != nil && c.ref != nil {
		c.ref.Release()
	}
}

// Call executes a live method call on a host-owned hook (e.g. Things or ServerRuntime).
func (c *HostBridgeClient) Call(ctx context.Context, hook, method string, args *delta.JsonObject) (delta.JsonValue, error) {
	return c.call(ctx, hook, method, delta.JsonObjectOf(), args)
}

func (c *HostBridgeClient) call(ctx context.Context, hook, method string, params, args *delta.JsonObject) (delta.JsonValue, error) {
	if c == nil || c.ref == nil {
		return nil, errors.New("chord/sdk: host bridge client is nil")
	}
	if args == nil {
		args = delta.JsonObjectOf()
	}
	return c.ref.Call("call", delta.JsonObjectOf(
		"hook", hook,
		"params", params,
		"method", method,
		"args", args,
	), ctx)
}

// ThingsOwner calls Things.owner() live on the host.
func (c *HostBridgeClient) ThingsOwner(ctx context.Context) (string, error) {
	v, err := c.Call(ctx, ThingsContractName, "owner", nil)
	if err != nil {
		return "", err
	}
	s, _ := v.(string)
	return s, nil
}

// ThingsNameOf calls Things.nameOf({thing}) live on the host.
func (c *HostBridgeClient) ThingsNameOf(ctx context.Context, thingID string) (string, bool, error) {
	v, err := c.Call(ctx, ThingsContractName, "nameOf", delta.JsonObjectOf("thing", thingID))
	if err != nil {
		return "", false, err
	}
	if v == nil {
		return "", false, nil
	}
	s, _ := v.(string)
	return s, true, nil
}

// ServerRuntimeListening calls ServerRuntime.listening() live on the host.
func (c *HostBridgeClient) ServerRuntimeListening(ctx context.Context) (hostAddr string, port int, ok bool, err error) {
	v, err := c.Call(ctx, ServerRuntimeRegistryName, "listening", nil)
	if err != nil || v == nil {
		return "", 0, false, err
	}
	obj, okObj := v.(*delta.JsonObject)
	if !okObj || obj == nil {
		return "", 0, false, nil
	}
	h, _ := obj.Value("host").(string)
	p, _ := obj.Value("port").(float64)
	return h, int(p), true, nil
}

func decodeSDKHTTPRequest(raw delta.JsonValue) HTTPRequest {
	req := HTTPRequest{
		Params:  map[string]string{},
		Headers: make(http.Header),
	}
	obj, ok := raw.(*delta.JsonObject)
	if !ok || obj == nil {
		return req
	}
	req.Principal, _ = obj.Value("principal").(*delta.JsonObject)
	req.Method, _ = obj.Value("method").(string)
	req.Path, _ = obj.Value("path").(string)
	req.RawQuery, _ = obj.Value("rawQuery").(string)
	req.Origin, _ = obj.Value("origin").(string)
	if pObj, ok := obj.Value("params").(*delta.JsonObject); ok && pObj != nil {
		for _, k := range pObj.Keys() {
			if s, ok := pObj.Value(k).(string); ok {
				req.Params[k] = s
			}
		}
	}
	if hdrs, ok := obj.Value("headers").([]any); ok {
		for _, item := range hdrs {
			ho, ok := item.(*delta.JsonObject)
			if !ok || ho == nil {
				continue
			}
			n, _ := ho.Value("name").(string)
			if vals, ok := ho.Value("values").([]any); ok {
				for _, v := range vals {
					if sv, ok := v.(string); ok {
						req.Headers.Add(n, sv)
					}
				}
			}
		}
	}
	if b64, ok := obj.Value("bodyBase64").(string); ok && b64 != "" {
		if decoded, err := base64.StdEncoding.DecodeString(b64); err == nil {
			req.Body = decoded
		}
	}
	return req
}

func encodeSDKHTTPResponse(resp HTTPResponse) *delta.JsonObject {
	hdrs := make([]any, 0, len(resp.Headers))
	keys := make([]string, 0, len(resp.Headers))
	for k := range resp.Headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		vals := make([]any, len(resp.Headers[k]))
		for i, v := range resp.Headers[k] {
			vals[i] = v
		}
		hdrs = append(hdrs, delta.JsonObjectOf("name", k, "values", vals))
	}
	out := delta.JsonObjectOf(
		"kind", resp.Kind,
		"status", float64(resp.Status),
		"headers", hdrs,
		"body", resp.Body,
		"value", resp.Value,
		"to", resp.To,
		"mime", resp.Mime,
		"message", resp.Message,
	)
	if resp.Kind == "bytes" && len(resp.Bytes) > 0 {
		out.Set("bodyBase64", base64.StdEncoding.EncodeToString(resp.Bytes))
	}
	return out
}
