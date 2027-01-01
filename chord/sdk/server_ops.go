// SPDX-License-Identifier: MIT

package sdk

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// Upstream registry names and versions (apps/roam/src/api/v1/server.ts,
// apps/roam/src/things/contract.server.ts, apps/roam/plugins/sign-in/contract.server.ts,
// apps/roam/plugins/environments/contract.server.ts, packages/chord/src/node/http/authenticate.ts).
const (
	ServerCommandsRegistryName          = "pi.server-commands"
	PageHeadScriptsRegistryName         = "pi.page-head-scripts"
	AuthenticatorsRegistryName          = "chord.http.authenticators"
	LinkOpenedRegistryName              = "pi.link-opened"
	PiRelaysRegistryName                = "pi.things.pi-relays"
	RelayedIdentitiesRegistryName       = "pi.sign-in.relayed-identities"
	EnvironmentsConnectionsRegistryName = "pi.environments.connections"
)

// Registry tokens for native Go plugins.
var (
	ServerCommands          = mustDefineSDKRegistry(ServerCommandsRegistryName, 1)
	PageHeadScripts         = mustDefineSDKRegistry(PageHeadScriptsRegistryName, 1)
	Authenticators          = mustDefineSDKRegistry(AuthenticatorsRegistryName, 1)
	LinkOpened              = mustDefineSDKRegistry(LinkOpenedRegistryName, 1)
	PiRelays                = mustDefineSDKRegistry(PiRelaysRegistryName, 1)
	RelayedIdentities       = mustDefineSDKRegistry(RelayedIdentitiesRegistryName, 1)
	EnvironmentsConnections = mustDefineSDKRegistry(EnvironmentsConnectionsRegistryName, 1)
)

// ServerCommandContribution is one command dispatched over server.sock.
type ServerCommandContribution struct {
	Name string
	Run  func(ctx context.Context, args delta.JsonValue) (delta.JsonValue, error)
}

// JSONValue encodes the descriptor sent across pi.hooks.plugin for the `run` slot.
func (c ServerCommandContribution) JSONValue() (*delta.JsonObject, error) {
	name := strings.TrimSpace(c.Name)
	if name == "" {
		return nil, errors.New("chord/sdk: server command name is required")
	}
	return delta.JsonObjectOf("name", name), nil
}

// PageHeadScriptContribution is an inline script run in every page's head.
type PageHeadScriptContribution struct {
	Source string
	When   string // "always" | "signedOut"
}

// JSONValue validates and encodes the script contribution.
func (s PageHeadScriptContribution) JSONValue() (*delta.JsonObject, error) {
	if s.When != "always" && s.When != "signedOut" {
		return nil, fmt.Errorf("chord/sdk: page head script when must be always or signedOut, got %q", s.When)
	}
	return delta.JsonObjectOf("source", s.Source, "when", s.When), nil
}

// LinkOpenedContribution is a /chord link hook contributor.
type LinkOpenedContribution struct {
	Opened func(ctx context.Context, request HTTPRequest) (closeLink bool, err error)
	Closed func(ctx context.Context, linkID uint64) error
}

// AuthenticatorContribution decides who an HTTP request is (fail-closed: return nil for unknown).
type AuthenticatorContribution struct {
	Authenticate func(ctx context.Context, request HTTPRequest) (data.Principal, error)
}

// PiLookUp is what a relay answers for a Pi id.
type PiLookUp struct {
	Kind  string            `json:"kind"`
	Relay string            `json:"relay,omitempty"`
	Pi    map[string]string `json:"pi,omitempty"`
}

// PiLookUp kinds.
const (
	PiLookUpNotClaimed  = "notClaimed"
	PiLookUpPi          = "pi"
	PiLookUpSignedOut   = "signedOut"
	PiLookUpUnreachable = "unreachable"
)

// JSONValue encodes the lookup for the bridge.
func (l PiLookUp) JSONValue() *delta.JsonObject {
	if l.Kind == "" || l.Kind == PiLookUpNotClaimed {
		return delta.JsonObjectOf("kind", PiLookUpNotClaimed)
	}
	if l.Kind == PiLookUpPi {
		pairs := make([]any, 0, len(l.Pi)*2)
		for k, v := range l.Pi {
			pairs = append(pairs, k, v)
		}
		return delta.JsonObjectOf("kind", l.Kind, "relay", l.Relay, "pi", delta.JsonObjectOf(pairs...))
	}
	return delta.JsonObjectOf("kind", l.Kind, "relay", l.Relay)
}

// ParsePiLookUp decodes a relay's answer; notClaimed and malformed shapes return false.
func ParsePiLookUp(raw delta.JsonValue) (PiLookUp, bool) {
	obj, ok := raw.(*delta.JsonObject)
	if !ok || obj == nil {
		return PiLookUp{}, false
	}
	kind, _ := obj.Value("kind").(string)
	switch kind {
	case PiLookUpPi:
		relay, _ := obj.Value("relay").(string)
		piObj, _ := obj.Value("pi").(*delta.JsonObject)
		if relay == "" || piObj == nil {
			return PiLookUp{}, false
		}
		pi := map[string]string{}
		for _, k := range piObj.Keys() {
			v, ok := piObj.Value(k).(string)
			if !ok {
				return PiLookUp{}, false
			}
			pi[k] = v
		}
		return PiLookUp{Kind: kind, Relay: relay, Pi: pi}, true
	case PiLookUpSignedOut, PiLookUpUnreachable:
		relay, _ := obj.Value("relay").(string)
		if relay == "" {
			return PiLookUp{}, false
		}
		return PiLookUp{Kind: kind, Relay: relay}, true
	default:
		return PiLookUp{}, false
	}
}

// PiRelayContribution is one relay's Pi id lookups.
type PiRelayContribution struct {
	LookUp func(ctx context.Context, pi, route string) (PiLookUp, error)
}

// RelayedIdentity is who stands behind a request a relay verified.
type RelayedIdentity struct {
	Kind     string `json:"kind"` // owner | identity | admission | joining
	Provider string `json:"provider"`
	Subject  string `json:"subject"`
}

// Valid reports whether r is a well-formed relayed identity.
func (r RelayedIdentity) Valid() bool {
	switch r.Kind {
	case "owner", "identity", "admission", "joining":
	default:
		return false
	}
	return strings.TrimSpace(r.Provider) != "" && strings.TrimSpace(r.Subject) != ""
}

// JSONValue encodes r for the bridge.
func (r RelayedIdentity) JSONValue() *delta.JsonObject {
	return delta.JsonObjectOf("kind", r.Kind, "provider", r.Provider, "subject", r.Subject)
}

// ParseRelayedIdentity decodes and validates a relayed identity.
func ParseRelayedIdentity(raw delta.JsonValue) (RelayedIdentity, bool) {
	obj, ok := raw.(*delta.JsonObject)
	if !ok || obj == nil {
		return RelayedIdentity{}, false
	}
	kind, _ := obj.Value("kind").(string)
	provider, _ := obj.Value("provider").(string)
	subject, _ := obj.Value("subject").(string)
	id := RelayedIdentity{Kind: kind, Provider: provider, Subject: subject}
	if !id.Valid() {
		return RelayedIdentity{}, false
	}
	return id, true
}

// RelayedIdentitySourceContribution is one relay's identities and sign-in route.
type RelayedIdentitySourceContribution struct {
	Relay      string
	Route      string
	Leave      string
	IdentityOf func(ctx context.Context, request HTTPRequest) (*RelayedIdentity, error)
	Joined     func(ctx context.Context, identity RelayedIdentity) error
}

// JSONValue encodes the source metadata (relay, route, leave) for the bridge.
func (s RelayedIdentitySourceContribution) JSONValue() (*delta.JsonObject, error) {
	relay := strings.TrimSpace(s.Relay)
	if relay == "" {
		return nil, errors.New("chord/sdk: relayed identity source relay is required")
	}
	return delta.JsonObjectOf("relay", relay, "route", strings.TrimSpace(s.Route), "leave", s.Leave), nil
}

// MachineConnectionContribution is the environments keeper side: reach a machine's host and read its status.
type MachineConnectionContribution struct {
	Reach  func(ctx context.Context, workspace, machine, kind string) (delta.JsonValue, error)
	Status func(machine string) string
}

type sdkSlotFunc = func(ctx context.Context, args delta.JsonValue) (delta.JsonValue, error)

type sdkLiveSlots = map[string]map[string]map[string]sdkSlotFunc

// serveServerOpsRegistries serves the Batch C contribution registries locally on a
// Go plugin host and extracts descriptors + live slots for pi.hooks.plugin.
func serveServerOpsRegistries(h host.FacetHost, mu *sync.RWMutex, liveSlots sdkLiveSlots) ([]registries.Registry[any, any], error) {
	type spec struct {
		name    string
		tok     registries.Registry[any, any]
		extract func(value any) (any, map[string]sdkSlotFunc, bool)
	}
	specs := []spec{
		{ServerCommandsRegistryName, ServerCommands, extractServerCommand},
		{PageHeadScriptsRegistryName, PageHeadScripts, extractPageHeadScript},
		{AuthenticatorsRegistryName, Authenticators, extractAuthenticator},
		{LinkOpenedRegistryName, LinkOpened, extractLinkOpened},
		{PiRelaysRegistryName, PiRelays, extractPiRelay},
		{RelayedIdentitiesRegistryName, RelayedIdentities, extractRelayedIdentitySource},
	}
	out := make([]registries.Registry[any, any], 0, len(specs))
	for _, s := range specs {
		s := s
		if err := h.Serve(s.tok, registries.RegistryProvider[any, any]{
			Compose: func(table registries.RegistryTable[any], _ registries.ComposeContext) (any, error) {
				entries := make([]any, 0, len(table))
				slotMap := map[string]map[string]sdkSlotFunc{}
				seq := 0
				for _, item := range table {
					seq++
					contribID := fmt.Sprintf("%s#%d", item.Plugin, seq)
					value, slots, ok := s.extract(item.Value)
					if !ok {
						continue
					}
					if slots == nil {
						slots = map[string]sdkSlotFunc{}
					}
					slotMap[contribID] = slots
					names := make([]string, 0, len(slots))
					for k := range slots {
						names = append(names, k)
					}
					sort.Strings(names)
					slotVals := make([]any, len(names))
					for i, n := range names {
						slotVals[i] = n
					}
					entries = append(entries, delta.JsonObjectOf(
						"plugin", item.Plugin,
						"contribId", contribID,
						"value", value,
						"slots", slotVals,
					))
				}
				mu.Lock()
				liveSlots[s.name] = slotMap
				mu.Unlock()
				return entries, nil
			},
		}.Erase(), host.ServeOptions{}); err != nil {
			return nil, err
		}
		out = append(out, s.tok)
	}
	return out, nil
}

func extractServerCommand(raw any) (any, map[string]sdkSlotFunc, bool) {
	var cmd ServerCommandContribution
	switch v := raw.(type) {
	case ServerCommandContribution:
		cmd = v
	case *ServerCommandContribution:
		if v == nil {
			return nil, nil, false
		}
		cmd = *v
	default:
		return nil, nil, false
	}
	val, err := cmd.JSONValue()
	if err != nil || cmd.Run == nil {
		return nil, nil, false
	}
	return val, map[string]sdkSlotFunc{
		"run": func(ctx context.Context, args delta.JsonValue) (delta.JsonValue, error) {
			return cmd.Run(ctx, args)
		},
	}, true
}

func extractPageHeadScript(raw any) (any, map[string]sdkSlotFunc, bool) {
	var script PageHeadScriptContribution
	switch v := raw.(type) {
	case PageHeadScriptContribution:
		script = v
	case *PageHeadScriptContribution:
		if v == nil {
			return nil, nil, false
		}
		script = *v
	default:
		return nil, nil, false
	}
	val, err := script.JSONValue()
	if err != nil {
		return nil, nil, false
	}
	return val, nil, true
}

func extractAuthenticator(raw any) (any, map[string]sdkSlotFunc, bool) {
	var auth AuthenticatorContribution
	switch v := raw.(type) {
	case AuthenticatorContribution:
		auth = v
	case *AuthenticatorContribution:
		if v == nil {
			return nil, nil, false
		}
		auth = *v
	default:
		return nil, nil, false
	}
	if auth.Authenticate == nil {
		return nil, nil, false
	}
	return delta.JsonObjectOf(), map[string]sdkSlotFunc{
		"authenticate": func(ctx context.Context, args delta.JsonValue) (delta.JsonValue, error) {
			p, err := auth.Authenticate(ctx, decodeSDKHTTPRequest(args))
			if err != nil {
				return nil, err
			}
			if p == nil {
				return nil, nil
			}
			return p, nil
		},
	}, true
}

func extractLinkOpened(raw any) (any, map[string]sdkSlotFunc, bool) {
	var hook LinkOpenedContribution
	switch v := raw.(type) {
	case LinkOpenedContribution:
		hook = v
	case *LinkOpenedContribution:
		if v == nil {
			return nil, nil, false
		}
		hook = *v
	default:
		return nil, nil, false
	}
	slots := map[string]sdkSlotFunc{}
	if hook.Opened != nil {
		slots["opened"] = func(ctx context.Context, args delta.JsonValue) (delta.JsonValue, error) {
			obj, _ := args.(*delta.JsonObject)
			var reqRaw delta.JsonValue
			if obj != nil {
				reqRaw = obj.Value("request")
			}
			closeLink, err := hook.Opened(ctx, decodeSDKHTTPRequest(reqRaw))
			if err != nil {
				return nil, err
			}
			return delta.JsonObjectOf("close", closeLink), nil
		}
	}
	if hook.Closed != nil {
		slots["closed"] = func(ctx context.Context, args delta.JsonValue) (delta.JsonValue, error) {
			obj, _ := args.(*delta.JsonObject)
			var linkID uint64
			if obj != nil {
				if n, ok := obj.Value("link").(float64); ok && n >= 0 {
					linkID = uint64(n)
				}
			}
			if err := hook.Closed(ctx, linkID); err != nil {
				return nil, err
			}
			return nil, nil
		}
	}
	if len(slots) == 0 {
		return nil, nil, false
	}
	return delta.JsonObjectOf(), slots, true
}

func extractPiRelay(raw any) (any, map[string]sdkSlotFunc, bool) {
	var relay PiRelayContribution
	switch v := raw.(type) {
	case PiRelayContribution:
		relay = v
	case *PiRelayContribution:
		if v == nil {
			return nil, nil, false
		}
		relay = *v
	default:
		return nil, nil, false
	}
	if relay.LookUp == nil {
		return nil, nil, false
	}
	return delta.JsonObjectOf(), map[string]sdkSlotFunc{
		"lookUp": func(ctx context.Context, args delta.JsonValue) (delta.JsonValue, error) {
			obj, _ := args.(*delta.JsonObject)
			var pi, route string
			if obj != nil {
				pi, _ = obj.Value("pi").(string)
				route, _ = obj.Value("route").(string)
			}
			look, err := relay.LookUp(ctx, pi, route)
			if err != nil {
				return nil, err
			}
			return look.JSONValue(), nil
		},
	}, true
}

func extractRelayedIdentitySource(raw any) (any, map[string]sdkSlotFunc, bool) {
	var src RelayedIdentitySourceContribution
	switch v := raw.(type) {
	case RelayedIdentitySourceContribution:
		src = v
	case *RelayedIdentitySourceContribution:
		if v == nil {
			return nil, nil, false
		}
		src = *v
	default:
		return nil, nil, false
	}
	val, err := src.JSONValue()
	if err != nil {
		return nil, nil, false
	}
	slots := map[string]sdkSlotFunc{}
	if src.IdentityOf != nil {
		slots["identityOf"] = func(ctx context.Context, args delta.JsonValue) (delta.JsonValue, error) {
			id, err := src.IdentityOf(ctx, decodeSDKHTTPRequest(args))
			if err != nil {
				return nil, err
			}
			if id == nil {
				return nil, nil
			}
			if !id.Valid() {
				return nil, errors.New("chord/sdk: relayed identity source returned an invalid identity")
			}
			return id.JSONValue(), nil
		}
	}
	if src.Joined != nil {
		slots["joined"] = func(ctx context.Context, args delta.JsonValue) (delta.JsonValue, error) {
			id, ok := ParseRelayedIdentity(args)
			if !ok {
				return nil, errors.New("chord/sdk: joined called with an invalid identity")
			}
			if err := src.Joined(ctx, id); err != nil {
				return nil, err
			}
			return nil, nil
		}
	}
	if len(slots) == 0 {
		return nil, nil, false
	}
	return val, slots, true
}

// RelayedIdentitySourceDescriptor is one relay source's public metadata as served by the host.
type RelayedIdentitySourceDescriptor struct {
	Plugin string `json:"plugin"`
	Relay  string `json:"relay"`
	Route  string `json:"route"`
	Leave  string `json:"leave"`
}

// ParseRelayedIdentitySources decodes the host's `entries`/`sources` answer.
func ParseRelayedIdentitySources(raw delta.JsonValue) []RelayedIdentitySourceDescriptor {
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]RelayedIdentitySourceDescriptor, 0, len(arr))
	for _, item := range arr {
		obj, ok := item.(*delta.JsonObject)
		if !ok || obj == nil {
			continue
		}
		relay, _ := obj.Value("relay").(string)
		if relay == "" {
			continue
		}
		plugin, _ := obj.Value("plugin").(string)
		route, _ := obj.Value("route").(string)
		leave, _ := obj.Value("leave").(string)
		out = append(out, RelayedIdentitySourceDescriptor{
			Plugin: plugin,
			Relay:  relay,
			Route:  route,
			Leave:  leave,
		})
	}
	return out
}

func (c *HostBridgeClient) callHookParams(ctx context.Context, hook, method string, params, args *delta.JsonObject) (delta.JsonValue, error) {
	if c == nil || c.ref == nil {
		return nil, errors.New("chord/sdk: host bridge client is nil")
	}
	if params == nil {
		params = delta.JsonObjectOf()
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

// LookUpPi asks the host's composed PiRelays for pi at route.
func (c *HostBridgeClient) LookUpPi(ctx context.Context, pi, route string) (PiLookUp, error) {
	v, err := c.callHookParams(ctx, PiRelaysRegistryName, "lookUp",
		delta.JsonObjectOf("pi", pi, "route", route), delta.JsonObjectOf())
	if err != nil {
		return PiLookUp{}, err
	}
	if v == nil {
		return PiLookUp{Kind: PiLookUpNotClaimed}, nil
	}
	look, ok := ParsePiLookUp(v)
	if !ok {
		return PiLookUp{}, errors.New("chord/sdk: invalid PiRelays lookup answer")
	}
	return look, nil
}

// RelayedIdentitySources lists the host's composed relayed identity sources.
func (c *HostBridgeClient) RelayedIdentitySources(ctx context.Context) ([]RelayedIdentitySourceDescriptor, error) {
	v, err := c.callHookParams(ctx, RelayedIdentitiesRegistryName, "entries", nil, nil)
	if err != nil {
		return nil, err
	}
	return ParseRelayedIdentitySources(v), nil
}

// MachineReach reaches a machine's host through the host's environments keeper.
func (c *HostBridgeClient) MachineReach(ctx context.Context, workspace, machine, kind string) (delta.JsonValue, error) {
	return c.callHookParams(ctx, EnvironmentsConnectionsRegistryName, "reach",
		delta.JsonObjectOf("workspace", workspace, "machine", machine, "kind", kind), delta.JsonObjectOf())
}

// MachineStatus returns a machine's live status ("ready" or "unavailable").
func (c *HostBridgeClient) MachineStatus(ctx context.Context, machine string) (string, error) {
	v, err := c.callHookParams(ctx, EnvironmentsConnectionsRegistryName, "status",
		delta.JsonObjectOf("machine", machine), delta.JsonObjectOf())
	if err != nil {
		return "", err
	}
	status, _ := v.(string)
	if status == "" {
		return "", errors.New("chord/sdk: environments.connections returned no status")
	}
	return status, nil
}
