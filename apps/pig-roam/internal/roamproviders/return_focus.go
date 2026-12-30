package roamproviders

// CloseReason explains why a model picker dropdown closed.
// Upstream: apps/p4/plugins/providers/return-focus.ts:14.
type CloseReason string

const (
	CloseReasonItemPress    CloseReason = "item-press"
	CloseReasonEscapeKey    CloseReason = "escape-key"
	CloseReasonTriggerPress CloseReason = "trigger-press"
	CloseReasonOutsidePress CloseReason = "outside-press"
	CloseReasonTabKey       CloseReason = "tab-key"
)

// ClosesToFocus is the set of close reasons that immediately return focus to `returnFocus`.
// Upstream: apps/p4/plugins/providers/return-focus.ts:17.
var ClosesToFocus = map[CloseReason]bool{
	CloseReasonItemPress:    true,
	CloseReasonEscapeKey:    true,
	CloseReasonTriggerPress: true,
}

// FocusEnvironment models DOM focus, selection, and screen-reader announcements
// for testing ReturnFocusController without a browser.
type FocusEnvironment interface {
	ActiveElement() string // "" or "body" when on nothing, "popup" when inside popup, or another control id
	HasNonCollapsedSelection() bool
	ScheduleMicrotask(fn func())
	Announce(text string, triggerAttached bool)
}

// ReturnFocusController implements the model picker's focus-return rules
// (`useReturnFocus` in apps/p4/plugins/providers/return-focus.ts:23-45).
type ReturnFocusController struct {
	returnFocus     func()
	triggerAttached bool
	env             FocusEnvironment
}

// NewReturnFocusController creates a ReturnFocusController.
func NewReturnFocusController(returnFocus func(), triggerAttached bool, env FocusEnvironment) *ReturnFocusController {
	return &ReturnFocusController{
		returnFocus:     returnFocus,
		triggerAttached: triggerAttached,
		env:             env,
	}
}

// HasFinalFocus reports whether a FinalFocus hook should be wired (non-nil when returnFocus is set).
// Upstream: apps/p4/plugins/providers/return-focus.ts:44.
func (c *ReturnFocusController) HasFinalFocus() bool {
	return c != nil && c.returnFocus != nil
}

// Closed handles `onOpenChange` close reasons: item-press, escape-key, and trigger-press
// schedule `returnFocus` via microtask when returnFocus is provided.
// Upstream: apps/p4/plugins/providers/return-focus.ts:29-31.
func (c *ReturnFocusController) Closed(reason CloseReason) {
	if c == nil || c.returnFocus == nil || !ClosesToFocus[reason] {
		return
	}
	if c.env != nil {
		c.env.ScheduleMicrotask(c.returnFocus)
	} else {
		c.returnFocus()
	}
}

// FinalFocus handles popup unmount: returns focus only when focus is on nothing
// (no active non-collapsed selection) or still inside the popup. Always returns false
// so Base UI does not move focus back to the trigger itself.
// Upstream: apps/p4/plugins/providers/return-focus.ts:35-40.
func (c *ReturnFocusController) FinalFocus() bool {
	if c == nil || c.returnFocus == nil || c.env == nil {
		return false
	}
	focused := c.env.ActiveElement()
	onNothing := (focused == "" || focused == "body") && !c.env.HasNonCollapsedSelection()
	if onNothing || focused == "popup" {
		c.returnFocus()
	}
	return false
}

// Picked announces the picked label at the trigger when returnFocus is set and trigger is attached.
// Upstream: apps/p4/plugins/providers/return-focus.ts:41-43.
func (c *ReturnFocusController) Picked(text string) {
	if c == nil || c.returnFocus == nil || !c.triggerAttached || c.env == nil {
		return
	}
	c.env.Announce(text, true)
}
