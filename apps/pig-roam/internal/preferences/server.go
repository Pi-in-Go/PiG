package preferences

import (
	"context"
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

var unregisteredValue = delta.JsonObjectOf("version", 0, "value", nil)

// ServerFacet returns the host.Facet serving the preferences plugin on the server.
// Upstream: apps/p4/plugins/preferences/server.ts.
func ServerFacet() host.Facet {
	return host.DefineFacet(func(h host.FacetHost, _ host.FacetSelf) error {
		return ServeServerFacet(h)
	})
}

// ServeServerFacet registers Preferences registry composition, PreferenceStore,
// and MyPreferences on h.
// Upstream: apps/p4/plugins/preferences/server.ts:9-56.
func ServeServerFacet(h host.FacetHost) error {
	if err := h.Serve(
		base.EraseRegistry(Preferences),
		registries.RegistryProvider[[]PreferenceDeclaration, *OrderedMap[string, TableItem[PreferenceDeclaration]]]{
			Compose: ComposePreferences,
		}.Erase(),
		host.ServeOptions{},
	); err != nil {
		return err
	}
	if err := ServeStore(h); err != nil {
		return err
	}
	return h.Serve(
		MyPreferences,
		host.AdmittedFactory(func(params *delta.JsonObject, _ data.Principal, admitted host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			key := jsonString(params, "key")
			personVal, _ := admitted.Get("person")
			person, _ := personVal.(string)
			storeRef := self.Get(PreferenceStore, delta.NewJsonObject(0))
			declarations := self.Registry(base.EraseRegistry(Preferences))
			rowQuery := self.LiveQuery(
				storeRef.Queries("values")["one"],
				delta.JsonObjectOf("person", person, "key", key),
				1,
			)
			current := self.Derive([]any{declarations, rowQuery}, func(vals []any) (delta.JsonValue, error) {
				declared, _ := vals[0].(*OrderedMap[string, TableItem[PreferenceDeclaration]])
				var item TableItem[PreferenceDeclaration]
				var has bool
				if declared != nil {
					item, has = declared.Get(key)
				}
				if !has {
					return unregisteredValue, nil
				}
				var stored *PreferenceValue
				if qObj, _ := vals[1].(*delta.JsonObject); qObj != nil {
					if rowsArr, _ := qObj.Value("rows").([]any); len(rowsArr) > 0 {
						if rowObj, _ := rowsArr[0].(*delta.JsonObject); rowObj != nil {
							stored = &PreferenceValue{
								Version: jsonInt(rowObj.Value("version")),
								Value:   rowObj.Value("value"),
							}
						}
					}
				}
				eff := effectivePreference(item.Value, stored)
				return delta.JsonObjectOf("version", eff.Version, "value", eff.Value), nil
			})
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"current": current,
				},
				Methods: map[string]contracts.MethodFunction{
					"set": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						return storeRef.Call("set", delta.JsonObjectOf(
							"person", person,
							"key", key,
							"version", jsonInt(obj.Value("version")),
							"value", obj.Value("value"),
						), ctx)
					},
				},
			}, nil
		}),
		host.ServeOptions{Admit: admitPerson},
	)
}

func admitPerson(_ *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
	parsed, ok := base.ParsePrincipal(principal)
	if ok && parsed.Kind == "person" && parsed.Person != "" {
		return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf("person", string(parsed.Person))))), nil
	}
	return host.Expose(state.NewConstant(host.Deny("preferences: only a person has preferences"))), nil
}

// ComposePreferences validates contributed PreferenceDeclarations (key syntax,
// version >= 1, migration presence iff version > 1, valid schema and default),
// reports invalid ones without disabling valid declarations, and deduplicates
// by preference name keeping the first contribution.
// Upstream: apps/p4/plugins/preferences/server.ts:11-34.
func ComposePreferences(
	table registries.RegistryTable[[]PreferenceDeclaration],
	ctx registries.ComposeContext,
) (*OrderedMap[string, TableItem[PreferenceDeclaration]], error) {
	byKey := NewOrderedMap[string, TableItem[PreferenceDeclaration]]()
	for _, contrib := range table {
		for _, decl := range contrib.Value {
			if err := validateDeclaration(decl); err != nil {
				if ctx.Report != nil {
					ctx.Report(registries.RegistryConflict{
						Message: "invalid preference declaration",
						Plugins: []string{contrib.Plugin},
					})
				}
				continue
			}
			if taken, exists := byKey.Get(decl.Name); exists {
				if ctx.Report != nil {
					ctx.Report(registries.RegistryConflict{
						Message: fmt.Sprintf("%q is contributed twice", decl.Name),
						Plugins: []string{taken.Plugin, contrib.Plugin},
					})
				}
				continue
			}
			byKey.set(decl.Name, TableItem[PreferenceDeclaration]{Value: decl, Plugin: contrib.Plugin})
		}
	}
	return byKey, nil
}

func validateDeclaration(decl PreferenceDeclaration) error {
	if !IsValidPreferenceKey(decl.Name) {
		return fmt.Errorf("preferences: invalid key %q", decl.Name)
	}
	if decl.Version < 1 {
		return fmt.Errorf("preferences: invalid version %d", decl.Version)
	}
	if (decl.Version > 1) != (decl.Migrate != nil) {
		return fmt.Errorf("preferences: version %d migration mismatch", decl.Version)
	}
	if !IsJSONValue(decl.Default) {
		return fmt.Errorf("preferences: default is not JSON")
	}
	if err := CheckSchemaValue(decl.Schema, decl.Default); err != nil {
		return err
	}
	return nil
}

// effectivePreference resolves a stored row under the current declaration,
// migrating older versions on read without rewriting older stored rows.
// Upstream: apps/p4/plugins/preferences/server.ts:63-75.
func effectivePreference(decl PreferenceDeclaration, row *PreferenceValue) PreferenceValue {
	value := decl.Default
	if row != nil && row.Version >= 1 && row.Version <= decl.Version {
		candidate := row.Value
		var migErr error
		if row.Version != decl.Version {
			if decl.Migrate == nil {
				migErr = fmt.Errorf("preferences: no migrate function")
			} else {
				candidate, migErr = decl.Migrate(row.Value, row.Version)
			}
		}
		if migErr == nil && IsJSONValue(candidate) && CheckSchemaValue(decl.Schema, candidate) == nil {
			value = candidate
		}
	}
	return PreferenceValue{Version: decl.Version, Value: value}
}
