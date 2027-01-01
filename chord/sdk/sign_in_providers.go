// SPDX-License-Identifier: MIT

package sdk

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// Upstream contract and registry names (apps/roam/plugins/sign-in/contract.server.ts).
const (
	SignInPrefix                      = "/_pi-roam/sign-in/"
	SignInProvidersRegistryName       = "pi.sign-in.providers"
	SignInProvidersBridgeContractName = "pi.sign-in.providers-bridge"
	SignInFlowBridgeContractName      = "pi.sign-in.flow-bridge"
)

// SignInHTTPRequest is the HTTP request passed to a SignInRoute handler.
type SignInHTTPRequest struct {
	Method   string
	Path     string
	RawQuery string
	Headers  http.Header
	Origin   string
	Nonce    string
	Body     []byte
}

// Query parses RawQuery into url.Values.
func (r SignInHTTPRequest) Query() url.Values {
	v, _ := url.ParseQuery(r.RawQuery)
	if v == nil {
		return url.Values{}
	}
	return v
}

// JSON decodes Body into a Chord JSON value.
func (r SignInHTTPRequest) JSON() (delta.JsonValue, error) {
	if len(r.Body) == 0 {
		return nil, errors.New("empty request body")
	}
	return delta.DecodeJson(r.Body)
}

// SignInHTTPResponse is the HTTP response returned by a SignInRoute handler.
// Kind is one of "html", "json", "redirect", "bytes", "error".
type SignInHTTPResponse struct {
	Kind    string
	Status  int
	Headers http.Header
	Body    string
	Bytes   []byte
	Mime    string
	Value   any
	To      string
	Message string
}

// SignInCompleteRequest is the payload for SignInFlow.complete.
type SignInCompleteRequest struct {
	Provider string   `json:"provider"`
	Subject  string   `json:"subject"`
	Name     string   `json:"name"`
	Makes    string   `json:"makes"` // "person" | "none"
	Groups   []string `json:"groups,omitzero"`
	Label    string   `json:"label"`
	Kind     string   `json:"kind"` // "browser" | "device"
}

// SignInCompleteResult is the answer from SignInFlow.complete.
type SignInCompleteResult struct {
	Kind   string `json:"kind"` // "signed-in" | "refused"
	Person string `json:"person,omitempty"`
	SignIn string `json:"signIn,omitempty"`
	Token  string `json:"token,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// SignInFlowClient lets a native Go sign-in provider complete sign-ins on the host.
type SignInFlowClient interface {
	Complete(ctx context.Context, req SignInCompleteRequest) (SignInCompleteResult, error)
	PersonOf(ctx context.Context, provider, subject string) (string, error)
	RevokeIdentity(ctx context.Context, provider, subject string) error
}

// SignInRoute handles one route ("GET /", "GET /callback", "POST /", ...) of a SignInProvider.
type SignInRoute func(ctx context.Context, req SignInHTTPRequest, flow SignInFlowClient) (SignInHTTPResponse, error)

// SignInProvider describes one sign-in provider contributed to SignInProviders.
type SignInProvider struct {
	Name   string
	Title  string
	Routes map[string]SignInRoute
}

// SignInProviders is the Chord registry token ("pi.sign-in.providers", v1)
// matching upstream @earendil-works/pi-roam/v1/server/sign-in.
var SignInProviders = mustDefineSignInProvidersRegistry()

func mustDefineSignInProvidersRegistry() registries.Registry[any, any] {
	r, err := registries.DefineRegistry[any, any](SignInProvidersRegistryName, registries.DefineRegistryOptions{Version: 1})
	if err != nil {
		panic("chord/sdk: define SignInProviders registry: " + err.Error())
	}
	return r
}

var (
	goPluginSignInBridgeOnce sync.Once
	goPluginSignInBridge     *contracts.Contract

	goHostSignInFlowOnce sync.Once
	goHostSignInFlow     *contracts.Contract

	goHostKindOnce sync.Once
	goHostKind     *contracts.HostKind
)

// GoPluginParentHostKind returns the Chord HostKind ("roam-go-host") used to
// route host-provided contracts (such as SignInFlow) from a Go plugin back to
// its parent Roam host over protocol v6.
func GoPluginParentHostKind() *contracts.HostKind {
	goHostKindOnce.Do(func() {
		kind, err := contracts.NewHostKind("roam-go-host")
		if err != nil {
			panic("chord/sdk: declare roam-go-host kind: " + err.Error())
		}
		goHostKind = kind
	})
	return goHostKind
}

// GoPluginSignInProvidersBridgeContract returns the remote Chord contract served
// on every native Go plugin host to expose its SignInProviders contributions and
// dispatch their HTTP routes over chord/next/link protocol v6.
func GoPluginSignInProvidersBridgeContract() *contracts.Contract {
	goPluginSignInBridgeOnce.Do(func() {
		c, err := contracts.Remote(SignInProvidersBridgeContractName, contracts.RemoteDeclaration{
			Version: 1,
			Params:  contracts.Params{contracts.Prop("plugin", contracts.Str())},
			HostAddress: func(params *delta.JsonObject) (contracts.Address, error) {
				name, _ := params.Value("plugin").(string)
				return GoPluginAddress(name), nil
			},
			State: []contracts.RemoteStateEntry{
				contracts.StateEntry("providers", contracts.Unknown()),
			},
			Methods: []contracts.RemoteMethodEntry{
				contracts.Meth("handle", contracts.NewMethod(
					contracts.Unknown(),
					contracts.Unknown(),
				)),
			},
		})
		if err != nil {
			panic("chord/sdk: declare GoPluginSignInProvidersBridgeContract: " + err.Error())
		}
		goPluginSignInBridge = c
	})
	return goPluginSignInBridge
}

// GoHostSignInFlowContract returns the remote Chord contract served on the
// parent Roam Go host ("roam-go-host") so native Go sign-in providers can call
// SignInFlow.complete / personOf / revokeIdentity over protocol v6.
func GoHostSignInFlowContract() *contracts.Contract {
	goHostSignInFlowOnce.Do(func() {
		c, err := contracts.Remote(SignInFlowBridgeContractName, contracts.RemoteDeclaration{
			Version: 1,
			Params:  contracts.Params{},
			HostAddress: func(*delta.JsonObject) (contracts.Address, error) {
				return GoPluginParentHostKind().Address(nil), nil
			},
			Methods: []contracts.RemoteMethodEntry{
				contracts.Meth("complete", contracts.NewMethod(contracts.Unknown(), contracts.Unknown())),
				contracts.Meth("personOf", contracts.NewMethod(contracts.Unknown(), contracts.Unknown())),
				contracts.Meth("revokeIdentity", contracts.NewMethod(contracts.Unknown(), contracts.Unknown())),
			},
		})
		if err != nil {
			panic("chord/sdk: declare GoHostSignInFlowContract: " + err.Error())
		}
		goHostSignInFlow = c
	})
	return goHostSignInFlow
}

type composedSignInProviders struct {
	descriptors []any
	byName      map[string]SignInProvider
}

type remoteSignInFlowClient struct {
	host host.Host
}

func (c remoteSignInFlowClient) Complete(ctx context.Context, req SignInCompleteRequest) (SignInCompleteResult, error) {
	if c.host == nil {
		return SignInCompleteResult{}, errors.New("chord/sdk: sign-in flow host unavailable")
	}
	ref, err := c.host.Get(ctx, GoHostSignInFlowContract(), delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		return SignInCompleteResult{}, err
	}
	defer ref.Release()

	args := delta.JsonObjectOf(
		"provider", req.Provider,
		"subject", req.Subject,
		"name", req.Name,
		"makes", req.Makes,
		"label", req.Label,
		"kind", req.Kind,
	)
	if req.Groups != nil {
		groups := make([]any, len(req.Groups))
		for i, g := range req.Groups {
			groups[i] = g
		}
		args.Set("groups", groups)
	}
	res, err := ref.Call("complete", args, ctx)
	if err != nil {
		return SignInCompleteResult{}, err
	}
	obj, _ := res.(*delta.JsonObject)
	if obj == nil {
		return SignInCompleteResult{}, errors.New("chord/sdk: invalid SignInFlow.complete response")
	}
	out := SignInCompleteResult{}
	out.Kind, _ = obj.Value("kind").(string)
	out.Person, _ = obj.Value("person").(string)
	out.Reason, _ = obj.Value("reason").(string)
	if issued, ok := obj.Value("issued").(*delta.JsonObject); ok && issued != nil {
		out.SignIn, _ = issued.Value("signIn").(string)
		out.Token, _ = issued.Value("token").(string)
	}
	return out, nil
}

func (c remoteSignInFlowClient) PersonOf(ctx context.Context, provider, subject string) (string, error) {
	if c.host == nil {
		return "", errors.New("chord/sdk: sign-in flow host unavailable")
	}
	ref, err := c.host.Get(ctx, GoHostSignInFlowContract(), delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		return "", err
	}
	defer ref.Release()
	res, err := ref.Call("personOf", delta.JsonObjectOf("provider", provider, "subject", subject), ctx)
	if err != nil {
		return "", err
	}
	person, _ := res.(string)
	return person, nil
}

func (c remoteSignInFlowClient) RevokeIdentity(ctx context.Context, provider, subject string) error {
	if c.host == nil {
		return errors.New("chord/sdk: sign-in flow host unavailable")
	}
	ref, err := c.host.Get(ctx, GoHostSignInFlowContract(), delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		return err
	}
	defer ref.Release()
	_, err = ref.Call("revokeIdentity", delta.JsonObjectOf("provider", provider, "subject", subject), ctx)
	return err
}

// SignInProvidersBridgeFacet serves SignInProviders locally on a Go plugin host
// and exposes its providers + route dispatch over GoPluginSignInProvidersBridgeContract.
func SignInProvidersBridgeFacet(hRef *host.Host) Facet {
	return DefineFacet(func(h FacetHost, _ FacetSelf) error {
		if err := h.Serve(SignInProviders, registries.RegistryProvider[any, any]{
			Compose: func(table registries.RegistryTable[any], _ registries.ComposeContext) (any, error) {
				out := composedSignInProviders{
					descriptors: make([]any, 0, len(table)),
					byName:      make(map[string]SignInProvider, len(table)),
				}
				for _, item := range table {
					var prov SignInProvider
					switch v := item.Value.(type) {
					case SignInProvider:
						prov = v
					case *SignInProvider:
						if v != nil {
							prov = *v
						}
					default:
						continue
					}
					name := strings.TrimSpace(prov.Name)
					if name == "" {
						continue
					}
					if _, exists := out.byName[name]; exists {
						continue
					}
					out.byName[name] = prov
					routeKeys := make([]string, 0, len(prov.Routes))
					for rk := range prov.Routes {
						routeKeys = append(routeKeys, rk)
					}
					sort.Strings(routeKeys)
					routeVals := make([]any, len(routeKeys))
					for i, rk := range routeKeys {
						routeVals[i] = rk
					}
					out.descriptors = append(out.descriptors, delta.JsonObjectOf(
						"plugin", item.Plugin,
						"name", name,
						"title", delta.JsonObjectOf("default", prov.Title),
						"routes", routeVals,
					))
				}
				return out, nil
			},
		}, ServeOptions{}); err != nil {
			return err
		}

		return h.Serve(GoPluginSignInProvidersBridgeContract(), RemoteFactory(func(_ *delta.JsonObject, _ data.Principal, self Self) (contracts.MembersImplementation, error) {
			reg := self.Registry(SignInProviders)
			providersState := self.Derive([]any{reg}, func(values []any) (delta.JsonValue, error) {
				if comp, ok := values[0].(composedSignInProviders); ok {
					return comp.descriptors, nil
				}
				return []any{}, nil
			})
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"providers": providersState,
				},
				Methods: map[string]contracts.MethodFunction{
					"handle": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						if obj == nil {
							return nil, errors.New("sign-in bridge: missing args")
						}
						provName, _ := obj.Value("provider").(string)
						routeKey, _ := obj.Value("routeKey").(string)
						reqObj, _ := obj.Value("request").(*delta.JsonObject)

						comp, _ := reg.Value().(composedSignInProviders)
						prov, ok := comp.byName[provName]
						if !ok {
							return delta.JsonObjectOf("kind", "error", "status", float64(http.StatusNotFound)), nil
						}
						handler, ok := prov.Routes[routeKey]
						if !ok {
							return delta.JsonObjectOf("kind", "error", "status", float64(http.StatusNotFound)), nil
						}

						req := decodeBridgeHTTPRequest(reqObj)
						var flowClient SignInFlowClient
						if hRef != nil && *hRef != nil {
							flowClient = remoteSignInFlowClient{host: *hRef}
						}
						resp, err := handler(ctx, req, flowClient)
						if err != nil {
							return nil, err
						}
						return encodeBridgeHTTPResponse(resp), nil
					},
				},
			}, nil
		}), ServeOptions{})
	})
}

func decodeBridgeHTTPRequest(obj *delta.JsonObject) SignInHTTPRequest {
	req := SignInHTTPRequest{Headers: make(http.Header)}
	if obj == nil {
		return req
	}
	req.Method, _ = obj.Value("method").(string)
	req.Path, _ = obj.Value("path").(string)
	req.RawQuery, _ = obj.Value("rawQuery").(string)
	req.Origin, _ = obj.Value("origin").(string)
	req.Nonce, _ = obj.Value("nonce").(string)
	if b64, ok := obj.Value("bodyBase64").(string); ok && b64 != "" {
		if decoded, err := base64.StdEncoding.DecodeString(b64); err == nil {
			req.Body = decoded
		}
	}
	if hdrs, ok := obj.Value("headers").([]any); ok {
		for _, item := range hdrs {
			entry, _ := item.(*delta.JsonObject)
			if entry == nil {
				continue
			}
			k, _ := entry.Value("name").(string)
			if k == "" {
				continue
			}
			if vals, ok := entry.Value("values").([]any); ok {
				for _, v := range vals {
					if s, ok := v.(string); ok {
						req.Headers.Add(k, s)
					}
				}
			}
		}
	}
	return req
}

func encodeBridgeHTTPResponse(resp SignInHTTPResponse) *delta.JsonObject {
	out := delta.NewJsonObject(8)
	kind := resp.Kind
	if kind == "" {
		kind = "error"
	}
	out.Set("kind", kind)
	if resp.Status != 0 {
		out.Set("status", float64(resp.Status))
	}
	if resp.Body != "" {
		out.Set("body", resp.Body)
	}
	if len(resp.Bytes) > 0 {
		out.Set("bodyBase64", base64.StdEncoding.EncodeToString(resp.Bytes))
	}
	if resp.Mime != "" {
		out.Set("mime", resp.Mime)
	}
	if resp.Value != nil {
		out.Set("value", normalizeJSONValue(resp.Value))
	}
	if resp.To != "" {
		out.Set("to", resp.To)
	}
	if resp.Message != "" {
		out.Set("message", resp.Message)
	}
	if len(resp.Headers) > 0 {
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
		out.Set("headers", hdrs)
	}
	return out
}

func normalizeJSONValue(v any) delta.JsonValue {
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	decoded, err := delta.DecodeJson(raw) //perf:ok cold sign-in bridge helper converting Go struct to delta.JsonValue
	if err != nil {
		return fmt.Sprint(v)
	}
	return decoded
}
