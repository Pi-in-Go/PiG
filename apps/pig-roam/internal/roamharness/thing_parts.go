package roamharness

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// ComposeThingHarnessParts composes ThingHarnessParts with first-by-plugin-name wins and
// duplicate-key conflict reporting (apps/p4/plugins/harness/thing-parts.ts:19).
func ComposeThingHarnessParts(
	table registries.RegistryTable[[]ThingHarness],
	ctx registries.ComposeContext,
) (map[string]registries.TableItem[ThingHarness], error) {
	return collectedByKey(table, func(item ThingHarness) string { return string(item.Kind) }, ctx.Report), nil
}

// ComposeInterfaceHarnessParts composes InterfaceHarnessParts with one entry per plugin and
// interface, all applied, reporting a plugin's second contribution for the same interface
// (apps/p4/plugins/harness/thing-parts.ts:22).
func ComposeInterfaceHarnessParts(
	table registries.RegistryTable[[]InterfaceHarness],
	ctx registries.ComposeContext,
) (map[string][]registries.TableItem[InterfaceHarness], error) {
	return collectedByPlugin(table, func(item InterfaceHarness) string { return item.Interface.Name }, ctx.Report), nil
}

// ComposeKindTools composes KindTools with first-by-plugin-name wins and duplicate-key
// conflict reporting (apps/p4/plugins/harness/thing-parts.ts:25).
func ComposeKindTools(
	table registries.RegistryTable[[]KindToolsEntry],
	ctx registries.ComposeContext,
) (map[string]registries.TableItem[KindToolsEntry], error) {
	return collectedByKey(table, func(item KindToolsEntry) string { return string(item.Kind) }, ctx.Report), nil
}

func collectedByKey[T any](
	table registries.RegistryTable[[]T],
	keyOf func(T) string,
	report func(registries.RegistryConflict),
) map[string]registries.TableItem[T] {
	byKey := make(map[string]registries.TableItem[T])
	for _, entry := range table {
		for _, item := range entry.Value {
			key := keyOf(item)
			if taken, exists := byKey[key]; exists {
				if report != nil {
					report(registries.RegistryConflict{
						Message: fmt.Sprintf("%q is contributed twice", key),
						Plugins: []string{taken.Plugin, entry.Plugin},
					})
				}
				continue
			}
			byKey[key] = registries.TableItem[T]{
				Value:  item,
				Plugin: entry.Plugin,
				Type:   entry.Type,
			}
		}
	}
	return byKey
}

func collectedByPlugin[T any](
	table registries.RegistryTable[[]T],
	keyOf func(T) string,
	report func(registries.RegistryConflict),
) map[string][]registries.TableItem[T] {
	byKey := make(map[string][]registries.TableItem[T])
	seen := make(map[string]map[string]bool)
	for _, entry := range table {
		for _, item := range entry.Value {
			key := keyOf(item)
			if seen[key] == nil {
				seen[key] = make(map[string]bool)
			}
			if seen[key][entry.Plugin] {
				if report != nil {
					report(registries.RegistryConflict{
						Message: fmt.Sprintf("%q is contributed twice by %s", key, entry.Plugin),
						Plugins: []string{entry.Plugin, entry.Plugin},
					})
				}
				continue
			}
			seen[key][entry.Plugin] = true
			byKey[key] = append(byKey[key], registries.TableItem[T]{
				Value:  item,
				Plugin: entry.Plugin,
				Type:   entry.Type,
			})
		}
	}
	return byKey
}

// ServeThingParts serves ThingHarnessParts, InterfaceHarnessParts, and KindTools on h
// (apps/p4/plugins/harness/thing-parts.ts:17).
func ServeThingParts(h host.FacetHost) error {
	if err := h.Serve(
		base.EraseRegistry(ThingHarnessParts),
		registries.RegistryProvider[[]ThingHarness, map[string]registries.TableItem[ThingHarness]]{
			Compose: ComposeThingHarnessParts,
		}.Erase(),
		host.ServeOptions{},
	); err != nil {
		return err
	}
	if err := h.Serve(
		base.EraseRegistry(InterfaceHarnessParts),
		registries.RegistryProvider[[]InterfaceHarness, map[string][]registries.TableItem[InterfaceHarness]]{
			Compose: ComposeInterfaceHarnessParts,
		}.Erase(),
		host.ServeOptions{},
	); err != nil {
		return err
	}
	return h.Serve(
		base.EraseRegistry(KindTools),
		registries.RegistryProvider[[]KindToolsEntry, map[string]registries.TableItem[KindToolsEntry]]{
			Compose: ComposeKindTools,
		}.Erase(),
		host.ServeOptions{},
	)
}

// ThingPartsFacet serves the parts and kind-tools registries alone as a Chord facet
// (apps/p4/plugins/harness/thing-parts.ts:30).
func ThingPartsFacet() host.Facet {
	return host.DefineFacet(func(h host.FacetHost, _ host.FacetSelf) error {
		return ServeThingParts(h)
	})
}
