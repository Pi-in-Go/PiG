package roamthings

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Choosing the version a holder through an interface binds, on both server and page.
// Upstream: apps/p4/src/things/binding.ts.

// Refusal codes returned in PluginError by SelectBinding and SelectPageBinding.
var (
	CodeNotOnThisHost     = PluginID("not-on-this-host")
	CodeUninstalled       = PluginID("uninstalled")
	CodeInterfaceVersion  = PluginID("interface-version")
	CodeInterfaceMismatch = PluginID("interface-mismatch")
)

// Bindable is one version a holder may bind: its version number, contract fingerprint,
// and the interface identity it implements (if any).
type Bindable struct {
	Version     int                       `json:"version"`
	Fingerprint string                    `json:"fingerprint"`
	Implements  *things.InterfaceIdentity `json:"implements,omitempty"`
	Contract    *contracts.Contract       `json:"-"`
}

// BindingRegistration is a kind's registered served versions from a plugin.
type BindingRegistration struct {
	Plugin string
	Served []Bindable
}

// OwnerRegistration is an interface owner's registered version history from a plugin.
type OwnerRegistration struct {
	Plugin   string
	Versions []things.InterfaceIdentity
}

// BindingSelection is the result of SelectBinding or SelectPageBinding.
type BindingSelection struct {
	Bound   bool
	Binding Bindable
	Error   *PluginError
}

// SelectBinding selects the newest version in item.Served implementing exactly wants,
// provided the installed owner does not contradict wants.
func SelectBinding(
	wants things.InterfaceIdentity,
	kind string,
	item *BindingRegistration,
	owner *OwnerRegistration,
) BindingSelection {
	if item == nil {
		return refusedBinding(
			CodeUninstalled,
			fmt.Sprintf("%s is not installed on this server: install its plugin", kind),
			map[string]any{"kind": kind},
		)
	}
	if owner != nil && things.Contradicts(wants, owner.Versions) {
		declarer := things.PluginOfName(wants.Name)
		return refusedBinding(
			CodeInterfaceMismatch,
			fmt.Sprintf("%s v%d of this code differs from its owner's (%s): update this code or the owner",
				wants.Name, wants.Version, declarer),
			map[string]any{
				"kind":      kind,
				"interface": wants.Name,
				"version":   wants.Version,
				"owner":     declarer,
			},
		)
	}
	for i := len(item.Served) - 1; i >= 0; i-- {
		face := item.Served[i].Implements
		if face == nil {
			continue
		}
		if face.Name == wants.Name && face.Version == wants.Version && face.Fingerprint == wants.Fingerprint {
			return BindingSelection{Bound: true, Binding: item.Served[i]}
		}
	}
	return noBinding(wants, kind, things.PluginOfName(kind), item.Served)
}

// AdvertisedKindView is a kind's server advertisement for page binding.
type AdvertisedKindView struct {
	Kind        string
	Plugin      string
	Implements  string
	Override    bool
	OnePerPlace bool
	Served      []Bindable
	Ticks       []TableTick
	Roles       []RoleValue
}

// AdvertisedInterfaceOwner is an interface owner's advertisement in ThingKindsView.
type AdvertisedInterfaceOwner struct {
	Plugin   string
	Versions []things.InterfaceIdentity
}

// Advertised is what the server advertises for binding (ThingKindsView).
type Advertised struct {
	Kinds      map[string]AdvertisedKindView
	Interfaces map[string]AdvertisedInterfaceOwner
}

// AdvertisedKinds copies a kinds record into a map keyed by kind name.
func AdvertisedKinds(kinds map[string]AdvertisedKindView) map[string]AdvertisedKindView {
	out := make(map[string]AdvertisedKindView, len(kinds))
	for k, v := range kinds {
		out[k] = v
	}
	return out
}

// PageKindVersion is one version in a page's local version chain for a kind.
type PageKindVersion struct {
	Version     int
	Fingerprint string
	Contract    *contracts.Contract
}

// SelectPageBinding selects a binding on the page: what the server would bind decides first,
// then the newest version both the server binds and this page's chain knows, else CodeNotOnThisHost.
func SelectPageBinding(
	wants things.InterfaceIdentity,
	kind string,
	chain []PageKindVersion,
	advertised Advertised,
) BindingSelection {
	served, hasServed := advertised.Kinds[kind]
	var owner *OwnerRegistration
	if owned, ok := advertised.Interfaces[wants.Name]; ok {
		owner = &OwnerRegistration{Plugin: owned.Plugin, Versions: owned.Versions}
	}
	if !hasServed {
		return SelectBinding(wants, kind, nil, owner)
	}
	onServer := SelectBinding(wants, kind, &BindingRegistration{Plugin: served.Plugin, Served: served.Served}, owner)
	if !onServer.Bound {
		return onServer
	}
	if chain == nil {
		return notOnThisPage(kind, served.Plugin, "its page facet isn't loaded")
	}
	shared := sharedBindings(served.Served, chain)
	chosen := SelectBinding(wants, kind, &BindingRegistration{Plugin: served.Plugin, Served: shared}, owner)
	if chosen.Bound {
		return chosen
	}
	return notOnThisPage(kind, served.Plugin, "this page has another build of it")
}

func sharedBindings(served []Bindable, chain []PageKindVersion) []Bindable {
	var out []Bindable
	for _, b := range served {
		for _, known := range chain {
			if known.Version == b.Version && known.Fingerprint == b.Fingerprint {
				cp := b
				cp.Contract = known.Contract
				out = append(out, cp)
				break
			}
		}
	}
	return out
}

func notOnThisPage(kind, plugin, why string) BindingSelection {
	return refusedBinding(
		CodeNotOnThisHost,
		fmt.Sprintf("%s isn't on this page (%s): reload the page or check the %s plugin's web facet", kind, why, plugin),
		map[string]any{"kind": kind, "plugin": plugin},
	)
}

func noBinding(wants things.InterfaceIdentity, kind, plugin string, served []Bindable) BindingSelection {
	var has []int
	for _, b := range served {
		if b.Implements != nil && b.Implements.Name == wants.Name && !slices.Contains(has, b.Implements.Version) {
			has = append(has, b.Implements.Version)
		}
	}
	if slices.Contains(has, wants.Version) {
		return refusedBinding(
			CodeInterfaceMismatch,
			fmt.Sprintf("%s implements another %s v%d than this code: update the %s plugin or this code",
				kind, wants.Name, wants.Version, plugin),
			map[string]any{
				"kind":      kind,
				"interface": wants.Name,
				"version":   wants.Version,
				"plugin":    plugin,
			},
		)
	}
	newer := false
	for _, v := range has {
		if v > wants.Version {
			newer = true
			break
		}
	}
	versionsDesc := "in no version"
	if len(has) > 0 {
		parts := make([]string, len(has))
		for i, v := range has {
			parts[i] = fmt.Sprintf("v%d", v)
		}
		versionsDesc = strings.Join(parts, ", ")
	}
	action := fmt.Sprintf("update the %s plugin", plugin)
	if newer {
		action = "update this code"
	}
	return refusedBinding(
		CodeInterfaceVersion,
		fmt.Sprintf("%s implements %s %s on this server; this code needs v%d: %s",
			kind, wants.Name, versionsDesc, wants.Version, action),
		map[string]any{
			"kind":   kind,
			"has":    has,
			"wants":  wants.Version,
			"plugin": plugin,
		},
	)
}

func refusedBinding(code, message string, details map[string]any) BindingSelection {
	return BindingSelection{
		Bound: false,
		Error: &PluginError{
			Code:    code,
			Message: "things: " + message,
			Details: details,
		},
	}
}
