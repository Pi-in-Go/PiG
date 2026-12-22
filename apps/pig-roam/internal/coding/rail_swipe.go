package coding

import "math"

// Upstream apps/p4/plugins/coding/rail-swipe.ts: the phone's swipe that opens
// the rail drawer: a horizontal drag toward the inline end past SwipeShow
// follows the finger 1:1, settles by fling velocity or >50% position, and
// leaves edge swipes (< SwipeEdge), form inputs, touch-action:none elements,
// active text selections, and scrollable containers to the page.

const (
	// OwnDragSelector matches fields where horizontal drags move carets/sliders.
	OwnDragSelector = "input, textarea, select, [contenteditable=''], [contenteditable='true']"
	// SwipeEdge is the width (px) at the screen's inline start reserved for the OS back gesture.
	SwipeEdge = 48.0
	// SwipeShow is how far (px) a decided drag travels before the drawer mounts.
	SwipeShow = 24.0
	// SwipeSheetWait is how long (ms) a settled-open drawer waits for its sheet before handing back.
	SwipeSheetWait = 1000
)

// ScrollerNode captures the geometry and overflow needed by ScrollerTakes.
type ScrollerNode struct {
	ScrollWidth float64
	ClientWidth float64
	ScrollLeft  float64
	OverflowX   string
}

// ScrollerTakes reports whether any horizontal scroller in ancestors (walking
// from target up to, excluding, root) can still scroll the way the finger pushes.
func ScrollerTakes(ancestors []ScrollerNode, towardEnd bool) bool {
	for _, el := range ancestors {
		room := el.ScrollWidth - el.ClientWidth
		if room < 1 {
			continue
		}
		if el.OverflowX != "auto" && el.OverflowX != "scroll" {
			continue
		}
		offset := math.Abs(el.ScrollLeft)
		if towardEnd {
			if offset > 0.5 {
				return true
			}
		} else {
			if offset < room-0.5 {
				return true
			}
		}
	}
	return false
}

// OwnsDrags reports whether any ancestor has touch-action set to "none".
func OwnsDrags(touchActions []string) bool {
	for _, ta := range touchActions {
		if ta == "none" {
			return true
		}
	}
	return false
}

// SwipePaint is the visual state of a drawer during a drag (progress in [0, 1]).
type SwipePaint struct {
	Progress    float64
	TranslatePx float64
	Opacity     float64
}

// ComputeSwipePaint calculates the drawer translation and backdrop opacity for
// dragged px across drawerWidth px with direction sign (1 LTR, -1 RTL).
func ComputeSwipePaint(dragged, drawerWidth float64, sign int) (SwipePaint, bool) {
	if drawerWidth <= 0 {
		return SwipePaint{}, false
	}
	progress := math.Min(1, math.Max(0, dragged/drawerWidth))
	return SwipePaint{
		Progress:    progress,
		TranslatePx: (progress - 1) * drawerWidth * float64(sign),
		Opacity:     progress,
	}, true
}

// SwipeSettleDecision is the outcome computed when a drawer swipe ends.
type SwipeSettleDecision struct {
	Opened   bool
	Duration int
	Progress float64
}

// DecideSwipeSettle decides whether the drawer opens or closes on release and
// calculates its settle duration (ms).
func DecideSwipeSettle(dragged, drawerWidth, velocity float64, sign int) SwipeSettleDecision {
	toward := velocity * float64(sign)
	var opened bool
	if math.Abs(toward) > Fling {
		opened = toward > 0
	} else {
		opened = drawerWidth > 0 && dragged/drawerWidth > 0.5
	}
	if drawerWidth <= 0 {
		return SwipeSettleDecision{Opened: opened}
	}
	progress := math.Min(1, math.Max(0, dragged/drawerWidth))
	target := 0.0
	dirVel := -toward
	if opened {
		target = 1.0
		dirVel = toward
	}
	remaining := math.Abs(target-progress) * drawerWidth
	return SwipeSettleDecision{
		Opened:   opened,
		Duration: SettleDuration(remaining, drawerWidth, dirVel),
		Progress: progress,
	}
}

// SwipeBeginEnv captures the DOM context checked when deciding if a touch may
// begin a rail swipe.
type SwipeBeginEnv struct {
	InMain       bool
	InOwnDrag    bool
	TouchActions []string
	RTL          bool
	WindowWidth  float64
	DrawerOpen   bool
}

// SwipeTakeEnv captures the DOM context checked when deciding if a drag takes ownership.
type SwipeTakeEnv struct {
	HasSelection bool
	Scrollers    []ScrollerNode
}

// SwipeSession holds the mutable state of one active rail swipe.
type SwipeSession struct {
	Sign         int // 1 in LTR, -1 in RTL
	Uncancelable bool
	Shown        bool
	Dragged      float64
}

// RailSwipeController implements the headless state machine of `useRailSwipe`.
type RailSwipeController struct {
	Active  *SwipeSession
	Swiping bool
	Closing bool

	OnOpen     func()
	OnPaint    func(SwipePaint)
	OnSettle   func(SwipeSettleDecision)
	OnPutBack  func(sign int)
	OnHandBack func()
}

// Begin checks whether touch starts a candidate swipe.
func (c *RailSwipeController) Begin(touch TouchPoint, env SwipeBeginEnv) (*SwipeSession, bool) {
	if c.Active != nil || env.DrawerOpen {
		return nil, false
	}
	if !env.InMain || env.InOwnDrag || OwnsDrags(env.TouchActions) {
		return nil, false
	}
	sign := 1
	fromStart := touch.ClientX
	if env.RTL {
		sign = -1
		fromStart = env.WindowWidth - touch.ClientX
	}
	if fromStart < SwipeEdge {
		return nil, false
	}
	return &SwipeSession{Sign: sign}, true
}

// Take checks whether the decided drag takes ownership of the touch.
func (c *RailSwipeController) Take(s *SwipeSession, along float64, cancelable bool, env SwipeTakeEnv) bool {
	if along*float64(s.Sign) <= 0 {
		return false
	}
	if env.HasSelection || ScrollerTakes(env.Scrollers, true) {
		return false
	}
	s.Uncancelable = !cancelable
	c.Active = s
	return true
}

// Move advances the active swipe by along px from where it was taken.
func (c *RailSwipeController) Move(s *SwipeSession, along, drawerWidth float64) {
	past := along*float64(s.Sign) - SwipeShow
	if !s.Shown {
		if past <= 0 {
			return
		}
		s.Shown = true
		c.Swiping = true
	}
	s.Dragged = math.Max(0, past)
	if paint, ok := ComputeSwipePaint(s.Dragged, drawerWidth, s.Sign); ok && c.OnPaint != nil {
		c.OnPaint(paint)
	}
}

// End finishes the swipe, either putting it back immediately (on cancel or before
// the drawer mounted) or settling open/closed.
func (c *RailSwipeController) End(s *SwipeSession, velocity float64, hasVelocity bool, drawerWidth float64) {
	if !hasVelocity || !s.Shown {
		c.PutBack()
		return
	}
	decision := DecideSwipeSettle(s.Dragged, drawerWidth, velocity, s.Sign)
	if drawerWidth <= 0 {
		if decision.Opened {
			c.HandBack()
		} else {
			c.PutBack()
		}
		return
	}
	if c.OnSettle != nil {
		c.OnSettle(decision)
	}
	if !decision.Opened {
		c.Closing = true
		return
	}
	if c.OnOpen != nil {
		c.OnOpen()
	}
}

// PutBack resets the drawer off-screen immediately.
func (c *RailSwipeController) PutBack() {
	sign := 1
	if c.Active != nil {
		sign = c.Active.Sign
	}
	c.Closing = false
	c.Active = nil
	c.Swiping = false
	if c.OnPutBack != nil {
		c.OnPutBack(sign)
	}
}

// HandBack hands a settled-open drawer back to CSS control.
func (c *RailSwipeController) HandBack() {
	c.Closing = false
	c.Active = nil
	c.Swiping = false
	if c.OnHandBack != nil {
		c.OnHandBack()
	}
}

// Scrolled cancels an uncancelable swipe if scrolling occurred inside main.
func (c *RailSwipeController) Scrolled(inMain bool) bool {
	if c.Active != nil && c.Active.Uncancelable && inMain {
		c.PutBack()
		return true
	}
	return false
}

// Navigated cancels any active swipe or closing settle on navigation.
func (c *RailSwipeController) Navigated() {
	if c.Active != nil || c.Closing {
		c.PutBack()
	}
}
