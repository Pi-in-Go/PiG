package chrome

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/preferences"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// The chrome on the server: contributes its personal preferences (Theme and
// Language) to `p4.preferences.declarations`, and serves Chord's `LocaleChoice`
// from the person's `pi.chrome.language` preference.
//
// Upstream: apps/p4/plugins/chrome/server.ts.

// ServerFacet returns the host.Facet for `pi.chrome` on the server.
func ServerFacet() host.Facet {
	return host.DefineFacet(func(h host.FacetHost, self host.FacetSelf) error {
		return ServeServerFacet(h, self)
	})
}

// ServeServerFacet registers the chrome's preferences and serves LocaleChoice on h.
func ServeServerFacet(h host.FacetHost, self host.FacetSelf) error {
	if err := self.Contribute(
		base.EraseRegistry(preferences.Preferences),
		[]preferences.PreferenceDeclaration{
			Theme.Declaration(),
			Language.Declaration(),
		},
	); err != nil {
		return err
	}
	return h.Serve(
		surfaces.LocaleChoice,
		func(_ *delta.JsonObject, principal data.Principal, objSelf host.Self) (contracts.MembersImplementation, error) {
			parsed, ok := base.ParsePrincipal(principal)
			if !ok || parsed.Kind != "person" || parsed.Person == "" {
				return contracts.MembersImplementation{
					State: map[string]chord.Watchable[delta.JsonValue]{
						"pick": host.Expose(state.NewConstant(nil)),
					},
					Methods: map[string]contracts.MethodFunction{
						"choose": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
							return nil, data.Forbidden("language: only a person has a language preference")
						},
					},
				}, nil
			}
			// `self.Get` holds as this object's principal: MyPreferences admits that
			// person, never a supplied id.
			mine := objSelf.Get(preferences.MyPreferences, delta.JsonObjectOf("key", Language.Name))
			pick := objSelf.Derive([]any{mine.Member("current")}, func(vals []any) (delta.JsonValue, error) {
				cur := parsePreferenceValue(vals[0])
				lang, ok := ReadLanguage(cur)
				if !ok {
					return nil, nil
				}
				return lang, nil
			})
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"pick": pick,
				},
				Methods: map[string]contracts.MethodFunction{
					"choose": func(value delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return mine.Call("set", delta.JsonObjectOf(
							"version", Language.Version,
							"value", value,
						), ctx)
					},
				},
			}, nil
		},
		host.ServeOptions{},
	)
}

func parsePreferenceValue(v any) preferences.PreferenceValue {
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return preferences.PreferenceValue{}
	}
	var ver int
	switch raw := obj.Value("version").(type) {
	case int:
		ver = raw
	case int64:
		ver = int(raw)
	case float64:
		ver = int(raw)
	}
	return preferences.PreferenceValue{
		Version: ver,
		Value:   obj.Value("value"),
	}
}
