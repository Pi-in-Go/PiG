// Package chrome ports the non-UI modules of upstream apps/p4/plugins/chrome:
// the plugin's names (plugin.ts), its message catalog (messages.ts), its
// personal preferences (preferences.ts, language-preference.ts), the Plugins
// chip's state (chip-state.ts), the web contract's tokens and the frame's
// choice (contract.web.ts), what the frame tells its parts (shown-page.ts),
// Sign out (sign-out.ts), the app switcher's entries (switcher.ts), the main
// area's scroll positions per history entry (entry-positions.ts), the restore
// of a scroller's position (restore.ts), the arrival logic of entry-scroll.ts,
// and the server facet that serves Chord's language choice (server.ts).
//
// The `.tsx` components and `.module.css` files are the browser shell's and are
// out of scope; the DOM/browser-driven upstream tests (`frame*.test.ts`,
// `entry-*.test.ts`, `phone-bar.test.ts`, ...) run in a browser there, while
// the pure logic they exercise is covered here over fakes.
package chrome

// PluginName is the chrome plugin's name; each of its names is `pi.chrome.<short>`.
// Upstream: apps/p4/plugins/chrome/plugin.ts.
const PluginName = "pi.chrome"

// PluginID builds a `pi.chrome.<short>` identifier (upstream `chromePlugin.id(short)`).
func PluginID(short string) string {
	return PluginName + "." + short
}
