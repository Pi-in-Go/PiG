package chrome

import "sync"

// The chrome's web contract (`@earendil-works/p4/v1/web/chrome`, target §18):
// the component tokens it offers others, ChromeVariant, and the frame's
// ChromeChoice controller (`useChrome`).
//
// Upstream: apps/p4/plugins/chrome/contract.web.ts.

// ChromeVariant is how an app's own bar draws the switcher and the account:
// whole ("default"), or their compact form in a collapsed sidebar ("compact").
type ChromeVariant string

const (
	VariantDefault ChromeVariant = "default"
	VariantCompact ChromeVariant = "compact"
)

// ComponentToken identifies a component exported by pi.chrome on the page.
type ComponentToken struct {
	ID string
}

// Component tokens exported by the chrome's web contract (`pi.chrome.<short>`).
var (
	AppSwitcherComponent   = ComponentToken{ID: PluginID("app-switcher")}
	AppTilesComponent      = ComponentToken{ID: PluginID("app-tiles")}
	TopBarSlotComponent    = ComponentToken{ID: PluginID("top-bar-slot")}
	ChromeMenuComponent    = ComponentToken{ID: PluginID("chrome-menu")}
	AccountComponent       = ComponentToken{ID: PluginID("account")}
	PersonInitialComponent = ComponentToken{ID: PluginID("person-initial")}
	PluginsPageComponent   = ComponentToken{ID: PluginID("plugins-page")}
)

// ChromeChoiceContextID is the named context identifier for the frame's
// visibility setter (`pi.chrome.chrome-choice`).
var ChromeChoiceContextID = PluginID("chrome-choice")

// PluginsPageTitledHost indicates the host's header names the Plugins page.
const PluginsPageTitledHost = "host"

// ChromeChoice tracks what an app with `frame: "app"` declared via `useChrome`:
// visible (`true`), hidden (`false`), or unset (`nil`) once the app unmounts.
// Upstream: ChromeChoice + useChrome in apps/p4/plugins/chrome/contract.web.ts.
type ChromeChoice struct {
	mu      sync.RWMutex
	visible *bool
	onSet   func(visible *bool)
}

// NewChromeChoice creates a ChromeChoice with an optional change callback.
func NewChromeChoice(onSet func(visible *bool)) *ChromeChoice {
	return &ChromeChoice{onSet: onSet}
}

// Set records whether the chrome shows around an app (`frame: "app"`).
// Passing nil forgets the choice (as on unmount).
func (c *ChromeChoice) Set(visible *bool) {
	if c == nil {
		return
	}
	var copyVal *bool
	if visible != nil {
		v := *visible
		copyVal = &v
	}
	c.mu.Lock()
	c.visible = copyVal
	cb := c.onSet
	c.mu.Unlock()
	if cb != nil {
		cb(copyVal)
	}
}

// UseChrome sets visibility and returns a cleanup function that forgets it
// (mirroring the unmount layout effect of upstream `useChrome(visible)`).
func (c *ChromeChoice) UseChrome(visible bool) func() {
	v := visible
	c.Set(&v)
	return func() {
		c.Set(nil)
	}
}

// Visible returns the current visibility choice, or nil when unset.
func (c *ChromeChoice) Visible() *bool {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.visible == nil {
		return nil
	}
	v := *c.visible
	return &v
}
