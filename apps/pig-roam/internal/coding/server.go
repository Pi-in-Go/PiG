package coding

// Upstream apps/p4/plugins/coding/server.ts: the coding plugin on the server:
// registers only the project workspace kind (`ServeProject`) and Pi opening
// with the coding app (`ServeStarter`). Serves no `pi.coding.coding` workspace
// kind: projects and sessions are made directly in Pi or any place.

// ServerHost combines the host interfaces needed by the coding plugin's server facet.
type ServerHost interface {
	ProjectHost
	StarterHost
}

// ServeCoding wires the coding plugin's server facet on host.
func ServeCoding(host ServerHost) {
	ServeProject(host)
	ServeStarter(host)
}
