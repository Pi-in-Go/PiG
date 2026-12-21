package environments

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// ServeHosts serves MachineHosts on h, the first connector by plugin name keeping each kind.
// Upstream: apps/p4/plugins/environments/hosts.ts (`serveHosts`).
func ServeHosts(h host.FacetHost) error {
	return h.Serve(
		base.EraseRegistry(MachineHosts),
		registries.RegistryProvider[*MachineConnector, map[base.KindName]*MachineConnector]{
			Compose: ComposeMachineHosts,
		}.Erase(),
		host.ServeOptions{},
	)
}

// ComposeMachineHosts maps machine kinds to connectors, keeping the first contribution by plugin name per kind.
// Upstream: apps/p4/plugins/environments/hosts.ts (`byKind`).
func ComposeMachineHosts(
	table registries.RegistryTable[*MachineConnector],
	_ registries.ComposeContext,
) (map[base.KindName]*MachineConnector, error) {
	kinds := make(map[base.KindName]*MachineConnector, len(table))
	for _, entry := range table {
		if entry.Value == nil {
			continue
		}
		if _, exists := kinds[entry.Value.Kind]; !exists {
			kinds[entry.Value.Kind] = entry.Value
		}
	}
	return kinds, nil
}
