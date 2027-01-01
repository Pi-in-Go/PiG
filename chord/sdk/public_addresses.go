// SPDX-License-Identifier: MIT

package sdk

import (
	"fmt"
	"net/url"
	"strings"
	"sync"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// Upstream contract and registry names (apps/roam/src/things/contract.server.ts,
// apps/roam/src/things/public-base.ts, apps/roam/src/things/public-address-object.ts).
const (
	PublicAddressKindRelay = "relay"
	PublicAddressKindHost  = "host"

	PublicAddressesRegistryName       = "pi.things.public-addresses"
	PublicBaseContractName            = "pi.things.public-base"
	PublicAddressesBridgeContractName = "pi.things.public-addresses-bridge"
)

// PublicAddressRank is upstream's canonical ranking of public address kinds:
// a relay reaches the server from anywhere; a host name where its name resolves.
var PublicAddressRank = []string{PublicAddressKindRelay, PublicAddressKindHost}

// PublicAddress describes where others reach this Roam server, matching upstream's
// PublicAddress tagged union:
//   - kind "relay": Base (copied-link base, no trailing '/') and JoinURL (invite join base, no trailing '/')
//   - kind "host":  Origin (https://host or http://host:port, no trailing '/')
type PublicAddress struct {
	Kind    string `json:"kind"`
	Base    string `json:"base,omitempty"`
	JoinURL string `json:"joinUrl,omitempty"`
	Origin  string `json:"origin,omitempty"`
}

// RelayPublicAddress constructs a kind "relay" PublicAddress.
func RelayPublicAddress(base, joinURL string) PublicAddress {
	return PublicAddress{
		Kind:    PublicAddressKindRelay,
		Base:    base,
		JoinURL: joinURL,
	}
}

// HostPublicAddress constructs a kind "host" PublicAddress.
func HostPublicAddress(origin string) PublicAddress {
	return PublicAddress{
		Kind:   PublicAddressKindHost,
		Origin: origin,
	}
}

// BaseURL returns where a copied address starts for this public address:
// Base for a relay, Origin for a host.
func (a PublicAddress) BaseURL() string {
	if a.Kind == PublicAddressKindRelay {
		return a.Base
	}
	return a.Origin
}

// InviteURL formats an invite link token for this public address, matching
// upstream apps/roam/src/things/workspace-object.ts:inviteUrl:
//   - relay: <joinUrl>/<link> (token in path; relay sign-ins preserve path and drop fragment)
//   - host:  <origin><invitePath>#<link> (token in fragment)
func (a PublicAddress) InviteURL(invitePath, link string) string {
	if a.Kind == PublicAddressKindRelay {
		return a.JoinURL + "/" + link
	}
	return a.Origin + invitePath + "#" + link
}

// PublicAddressEntry pairs a contributing plugin name with its raw PublicAddress
// value for forwarding across a Chord link (NodeHost or GoPluginHost).
type PublicAddressEntry struct {
	Plugin string
	Value  any
}

// PublicAddresses is the Chord registry token ("pi.things.public-addresses", v1)
// contributed to by server facets, JS plugins, and native Go plugins.
var PublicAddresses = mustDefinePublicAddressesRegistry()

func mustDefinePublicAddressesRegistry() registries.Registry[any, any] {
	r, err := registries.DefineRegistry[any, any](PublicAddressesRegistryName, registries.DefineRegistryOptions{Version: 1})
	if err != nil {
		panic("chord/sdk: define PublicAddresses registry: " + err.Error())
	}
	return r
}

var (
	goPluginBridgeContractOnce sync.Once
	goPluginBridgeContract     *contracts.Contract
)

// GoPluginPublicAddressesBridgeContract returns the remote Chord contract served
// on every native Go plugin host to stream its PublicAddresses contributions over
// chord/next/link protocol v6.
func GoPluginPublicAddressesBridgeContract() *contracts.Contract {
	goPluginBridgeContractOnce.Do(func() {
		c, err := contracts.Remote(PublicAddressesBridgeContractName, contracts.RemoteDeclaration{
			Version: 1,
			Params:  contracts.Params{contracts.Prop("plugin", contracts.Str())},
			HostAddress: func(params *delta.JsonObject) (contracts.Address, error) {
				name, _ := params.Value("plugin").(string)
				return GoPluginAddress(name), nil
			},
			State: []contracts.RemoteStateEntry{
				contracts.StateEntry("entries", contracts.Unknown()),
			},
		})
		if err != nil {
			panic("chord/sdk: declare GoPluginPublicAddressesBridgeContract: " + err.Error())
		}
		goPluginBridgeContract = c
	})
	return goPluginBridgeContract
}

// ServerPublicAddressesBridgeContract returns the remote Chord contract served
// on the NodeHost (Server address) to stream JS plugins' PublicAddresses
// contributions over the NodeHost link.
func ServerPublicAddressesBridgeContract(serverKind *contracts.HostKind) (*contracts.Contract, error) {
	return contracts.Remote(PublicAddressesBridgeContractName, contracts.RemoteDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		HostAddress: func(*delta.JsonObject) (contracts.Address, error) {
			return serverKind.Address(nil), nil
		},
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("entries", contracts.Unknown()),
		},
	})
}

// PublicBaseContract returns upstream's PublicBase remote contract
// ("pi.things.public-base", v1) placed on serverKind.
func PublicBaseContract(serverKind *contracts.HostKind) (*contracts.Contract, error) {
	return contracts.Remote(PublicBaseContractName, contracts.RemoteDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		HostAddress: func(*delta.JsonObject) (contracts.Address, error) {
			return serverKind.Address(nil), nil
		},
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("base", contracts.Union([]contracts.Schema{contracts.Str(), contracts.Nul()})),
			contracts.StateEntry("host", contracts.Union([]contracts.Schema{contracts.Str(), contracts.Nul()})),
		},
	})
}

// ValidatePublicAddressURL validates a public address URL (origin, base, or joinUrl)
// fail-closed:
//   - only http:// and https:// schemes
//   - non-empty hostname
//   - no userinfo/credentials
//   - no query or fragment
//   - no ASCII C0/DEL or C1 control characters
//   - trailing slashes trimmed from path
func ValidatePublicAddressURL(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			return "", false
		}
	}
	if strings.ContainsAny(trimmed, "?#") {
		return "", false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	if u.Opaque != "" || u.User != nil || u.Hostname() == "" {
		return "", false
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", false
	}
	cleanPath := strings.TrimRight(u.EscapedPath(), "/")
	return scheme + "://" + u.Host + cleanPath, true
}

// ParsePublicAddress decodes and validates a PublicAddress contribution.
// A nil value represents a valid withdrawal: returns (nil, true).
// An invalid or hostile contribution returns (nil, false).
func ParsePublicAddress(raw any) (*PublicAddress, bool) {
	if raw == nil {
		return nil, true
	}
	switch v := raw.(type) {
	case PublicAddress:
		return validatePublicAddressStruct(v)
	case *PublicAddress:
		if v == nil {
			return nil, true
		}
		return validatePublicAddressStruct(*v)
	case map[string]any:
		kind, _ := v["kind"].(string)
		base, _ := v["base"].(string)
		joinURL, _ := v["joinUrl"].(string)
		origin, _ := v["origin"].(string)
		return validatePublicAddressStruct(PublicAddress{
			Kind:    kind,
			Base:    base,
			JoinURL: joinURL,
			Origin:  origin,
		})
	case *delta.JsonObject:
		if v == nil {
			return nil, true
		}
		kind, _ := v.Value("kind").(string)
		base, _ := v.Value("base").(string)
		joinURL, _ := v.Value("joinUrl").(string)
		origin, _ := v.Value("origin").(string)
		return validatePublicAddressStruct(PublicAddress{
			Kind:    kind,
			Base:    base,
			JoinURL: joinURL,
			Origin:  origin,
		})
	default:
		return nil, false
	}
}

func validatePublicAddressStruct(in PublicAddress) (*PublicAddress, bool) {
	switch in.Kind {
	case PublicAddressKindRelay:
		base, ok := ValidatePublicAddressURL(in.Base)
		if !ok {
			return nil, false
		}
		joinURL, ok := ValidatePublicAddressURL(in.JoinURL)
		if !ok {
			return nil, false
		}
		return &PublicAddress{
			Kind:    PublicAddressKindRelay,
			Base:    base,
			JoinURL: joinURL,
		}, true
	case PublicAddressKindHost:
		origin, ok := ValidatePublicAddressURL(in.Origin)
		if !ok {
			return nil, false
		}
		return &PublicAddress{
			Kind:   PublicAddressKindHost,
			Origin: origin,
		}, true
	default:
		return nil, false
	}
}

// DecodePublicAddressEntries decodes a bridge contract's `entries` JSON value
// into a slice of PublicAddressEntry values.
func DecodePublicAddressEntries(raw any) []PublicAddressEntry {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	out := make([]PublicAddressEntry, 0, len(items))
	for _, item := range items {
		switch obj := item.(type) {
		case *delta.JsonObject:
			if obj == nil {
				continue
			}
			pluginName, _ := obj.Value("plugin").(string)
			val, _ := obj.Get("value")
			out = append(out, PublicAddressEntry{Plugin: pluginName, Value: val})
		case map[string]any:
			pluginName, _ := obj["plugin"].(string)
			out = append(out, PublicAddressEntry{Plugin: pluginName, Value: obj["value"]})
		}
	}
	return out
}

func encodePublicAddressValue(raw any) delta.JsonValue {
	if raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case PublicAddress:
		return publicAddressToJSON(v)
	case *PublicAddress:
		if v == nil {
			return nil
		}
		return publicAddressToJSON(*v)
	case *delta.JsonObject:
		return v
	case map[string]any:
		obj := delta.NewJsonObject(len(v))
		for k, val := range v {
			obj.Set(k, val)
		}
		return obj
	default:
		return delta.JsonObjectOf("invalid", fmt.Sprint(v))
	}
}

func publicAddressToJSON(a PublicAddress) *delta.JsonObject {
	if a.Kind == PublicAddressKindRelay {
		return delta.JsonObjectOf("kind", a.Kind, "base", a.Base, "joinUrl", a.JoinURL)
	}
	if a.Kind == PublicAddressKindHost {
		return delta.JsonObjectOf("kind", a.Kind, "origin", a.Origin)
	}
	return delta.JsonObjectOf("kind", a.Kind)
}

// ComposePublicAddresses composes PublicAddresses according to upstream
// apps/roam/src/things/public-address-object.ts:
//   - accepts direct contributions and bridged []PublicAddressEntry slices
//   - rejects and reports invalid/hostile addresses fail-closed
//   - keeps the first valid contribution of each kind ("relay", "host"),
//     reporting subsequent conflicts via ctx.Report
//   - returns addresses ranked ["relay", "host"] (empty slice when none)
func ComposePublicAddresses(table registries.RegistryTable[any], ctx registries.ComposeContext) ([]PublicAddress, error) {
	var flat []PublicAddressEntry
	for _, entry := range table {
		switch v := entry.Value.(type) {
		case []PublicAddressEntry:
			for _, sub := range v {
				name := sub.Plugin
				if name == "" {
					name = entry.Plugin
				}
				flat = append(flat, PublicAddressEntry{Plugin: name, Value: sub.Value})
			}
		case []any:
			for _, sub := range DecodePublicAddressEntries(v) {
				name := sub.Plugin
				if name == "" {
					name = entry.Plugin
				}
				flat = append(flat, PublicAddressEntry{Plugin: name, Value: sub.Value})
			}
		default:
			flat = append(flat, PublicAddressEntry{Plugin: entry.Plugin, Value: entry.Value})
		}
	}

	byKind := make(map[string]struct {
		plugin string
		addr   PublicAddress
	}, len(PublicAddressRank))

	for _, item := range flat {
		parsed, ok := ParsePublicAddress(item.Value)
		if !ok {
			if ctx.Report != nil {
				ctx.Report(registries.RegistryConflict{
					Message: "invalid public address contribution rejected",
					Plugins: []string{item.Plugin},
				})
			}
			continue
		}
		if parsed == nil {
			continue
		}
		if existing, taken := byKind[parsed.Kind]; taken {
			if ctx.Report != nil {
				ctx.Report(registries.RegistryConflict{
					Message: `"` + parsed.Kind + `" is contributed twice`,
					Plugins: []string{existing.plugin, item.Plugin},
				})
			}
			continue
		}
		byKind[parsed.Kind] = struct {
			plugin string
			addr   PublicAddress
		}{plugin: item.Plugin, addr: *parsed}
	}

	if len(byKind) == 0 {
		return []PublicAddress{}, nil
	}
	ranked := make([]PublicAddress, 0, len(byKind))
	for _, kind := range PublicAddressRank {
		if entry, ok := byKind[kind]; ok {
			ranked = append(ranked, entry.addr)
		}
	}
	return ranked, nil
}

// PublicBaseValues computes the PublicBase state ({base, host}) from composed
// PublicAddresses, matching upstream public-address-object.ts.
func PublicBaseValues(addrs []PublicAddress) (base any, hostOrigin any) {
	if len(addrs) > 0 {
		base = addrs[0].BaseURL()
	}
	for _, a := range addrs {
		if a.Kind == PublicAddressKindHost {
			hostOrigin = a.Origin
			break
		}
	}
	return base, hostOrigin
}

// ServePublicAddresses serves both PublicAddresses and PublicBase on h
// (1:1 port of upstream apps/roam/src/things/public-address-object.ts).
func ServePublicAddresses(h host.FacetHost, serverKind *contracts.HostKind) error {
	if err := h.Serve(PublicAddresses, registries.RegistryProvider[any, any]{
		Compose: func(table registries.RegistryTable[any], ctx registries.ComposeContext) (any, error) {
			return ComposePublicAddresses(table, ctx)
		},
	}, host.ServeOptions{}); err != nil {
		return err
	}
	pubBase, err := PublicBaseContract(serverKind)
	if err != nil {
		return err
	}
	return h.Serve(pubBase, host.RemoteFactory(func(_ *delta.JsonObject, _ data.Principal, self host.Self) (contracts.MembersImplementation, error) {
		addrs := self.Registry(PublicAddresses)
		base := self.Derive([]any{addrs}, func(values []any) (delta.JsonValue, error) {
			list, _ := values[0].([]PublicAddress)
			b, _ := PublicBaseValues(list)
			return b, nil
		})
		hostVal := self.Derive([]any{addrs}, func(values []any) (delta.JsonValue, error) {
			list, _ := values[0].([]PublicAddress)
			_, h := PublicBaseValues(list)
			return h, nil
		})
		return contracts.MembersImplementation{
			State: map[string]chord.Watchable[delta.JsonValue]{
				"base": base,
				"host": hostVal,
			},
		}, nil
	}), host.ServeOptions{})
}

// PublicAddressesBridgeFacet returns a Chord facet that serves PublicAddresses
// locally on a plugin host and streams its raw {plugin, value} entries over
// GoPluginPublicAddressesBridgeContract.
func PublicAddressesBridgeFacet() Facet {
	return DefineFacet(func(h FacetHost, _ FacetSelf) error {
		if err := h.Serve(PublicAddresses, registries.RegistryProvider[any, any]{
			Compose: func(table registries.RegistryTable[any], _ registries.ComposeContext) (any, error) {
				entries := make([]any, 0, len(table))
				for _, item := range table {
					entries = append(entries, delta.JsonObjectOf(
						"plugin", item.Plugin,
						"value", encodePublicAddressValue(item.Value),
					))
				}
				return entries, nil
			},
		}, ServeOptions{}); err != nil {
			return err
		}
		return h.Serve(GoPluginPublicAddressesBridgeContract(), RemoteFactory(func(_ *delta.JsonObject, _ data.Principal, self Self) (contracts.MembersImplementation, error) {
			reg := self.Registry(PublicAddresses)
			entries := self.Derive([]any{reg}, func(values []any) (delta.JsonValue, error) {
				if values[0] == nil {
					return []any{}, nil
				}
				return values[0], nil
			})
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"entries": entries,
				},
			}, nil
		}), ServeOptions{})
	})
}
