package chrome

// What the chrome's frame tells the chrome's parts an app places in its own bar
// or drawer (`AppSwitcher`, `ChromeMenu`): the page it draws (`ShownPage`), and
// whether the app's own bar is drawn now (`OwnBar`, with the Plugins chip's
// state: nil under the chrome's bar, while the chrome is hidden or after the
// app's view failed).
//
// Upstream: apps/p4/plugins/chrome/shown-page.ts.

// OwnBarState is what an app's own bar gets from the frame: the Plugins chip's state.
type OwnBarState struct {
	Chip ChipState
}

// FrameContext holds the frame's shared state for chrome parts placed by an app.
// Nil ShownPage indicates outside the chrome's frame; nil OwnBar indicates no
// app-owned bar is drawn now.
type FrameContext struct {
	ShownPage *PageShown
	OwnBar    *OwnBarState
}
