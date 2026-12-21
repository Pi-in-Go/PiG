// Package hostbridge ports upstream apps/p4/plugins/host-bridge (pi.host-bridge, ERNDL-1474):
// the wire constants and code-point counting (`wire.go`), the wire format schemas and trust-boundary
// readers (`schemas.go`), safe-area CSS custom property application (`safe_areas.go`), titlebar
// pointer hit-testing (`controls.go`), app and framed transports (`transport.go`), the reference
// host handshake and desktop window state machines (`reference_host.go`, `reference_window.go`),
// the full conformance suite (`conformance.go`), and the shared host test fixture builders and
// stand-ins (`fixture_shim.go`, `fixture_standin.go`, `fixture_build.go`).
package hostbridge

// PluginName is the host-bridge plugin's declared name (`pi.host-bridge`).
// Upstream: apps/p4/plugins/host-bridge/plugin.ts.
const PluginName = "pi.host-bridge"

// PluginID builds a `pi.host-bridge.<short>` identifier.
// Upstream: apps/p4/plugins/host-bridge/plugin.ts (`hostBridgePlugin.id`).
func PluginID(short string) string {
	return PluginName + "." + short
}
