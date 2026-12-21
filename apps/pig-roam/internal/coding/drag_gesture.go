package coding

import "math"

// Upstream apps/p4/plugins/coding/drag-gesture.ts: a one-finger drag along one
// axis that a gesture takes over from the page (the rail drawer's swipe):
// axis decision past DragDecide within DragMaxAngle, 1:1 tracking, velocity
// over DragVelocityWindow, and settle duration continuing finger velocity.

const (
	// DragDecide is movement (px) before the axis is decided.
	DragDecide = 6.0
	// DragMaxAngle is the steepest angle (degrees from axis) that still counts as the gesture.
	DragMaxAngle = 35.0
	// DragVelocityWindow is the window (ms) before release over which velocity is measured.
	DragVelocityWindow = 100.0
	// Fling is px/ms: a release faster than this settles in the fling's direction regardless of position.
	Fling = 0.3
	// SettleEasing is the ease-out cubic-bezier for settling transitions.
	SettleEasing = "cubic-bezier(0.2, 0.8, 0.4, 1)"

	easingSlope   = 4.0
	settleFastest = 120.0
	settleSlowest = 320.0
)

// SettleDuration returns how long (ms, rounded) a settle over remaining of
// total px takes, released at toward px/ms toward its destination.
func SettleDuration(remaining, total, toward float64) int {
	slow := settleFastest + (settleSlowest-settleFastest)*math.Min(1, remaining/math.Max(total, 1))
	if toward > 0 {
		return int(math.Round(math.Min(slow, math.Max(settleFastest, (easingSlope*remaining)/toward))))
	}
	return int(math.Round(slow))
}

// DragAxis is "x" (horizontal) or "y" (vertical).
type DragAxis string

const (
	AxisX DragAxis = "x"
	AxisY DragAxis = "y"
)

// TouchPoint represents one touch contact.
type TouchPoint struct {
	ID      int
	ClientX float64
	ClientY float64
}

// TouchSample records one along-axis sample at a timestamp (ms).
type TouchSample struct {
	At float64
	T  float64
}

// DragGesture defines the callbacks driven by DragTracker.
type DragGesture[C any] struct {
	Axis  DragAxis
	Begin func(touch TouchPoint) (C, bool)
	Take  func(ctx C, along float64, cancelable bool) bool
	Move  func(ctx C, along float64)
	// End is called on release; hasVelocity=false means cancelled (settle back).
	End func(ctx C, velocity float64, hasVelocity bool)
}

type dragCandidate[C any] struct {
	id  int
	x   float64
	y   float64
	ctx C
}

type activeDrag[C any] struct {
	id      int
	from    float64
	samples []TouchSample
	ctx     C
}

// DragTracker is the pure state machine of upstream `trackDrags`.
type DragTracker[C any] struct {
	gesture   DragGesture[C]
	candidate *dragCandidate[C]
	drag      *activeDrag[C]
}

// NewDragTracker constructs a DragTracker for gesture.
func NewDragTracker[C any](gesture DragGesture[C]) *DragTracker[C] {
	return &DragTracker[C]{gesture: gesture}
}

func (t *DragTracker[C]) along(p TouchPoint) float64 {
	if t.gesture.Axis == AxisX {
		return p.ClientX
	}
	return p.ClientY
}

// Cancel ends any in-progress drag without velocity.
func (t *DragTracker[C]) Cancel() {
	current := t.drag
	t.candidate = nil
	t.drag = nil
	if current != nil && t.gesture.End != nil {
		t.gesture.End(current.ctx, 0, false)
	}
}

// Start handles a touchstart event. totalTouches is event.touches.length.
func (t *DragTracker[C]) Start(changed []TouchPoint, totalTouches int) {
	if t.drag != nil || t.candidate != nil || totalTouches > 1 {
		t.Cancel()
		return
	}
	if len(changed) == 0 || t.gesture.Begin == nil {
		return
	}
	touch := changed[0]
	if ctx, ok := t.gesture.Begin(touch); ok {
		t.candidate = &dragCandidate[C]{
			id:  touch.ID,
			x:   touch.ClientX,
			y:   touch.ClientY,
			ctx: ctx,
		}
	}
}

// Move handles a touchmove event. Returns true if the gesture owns the touch
// and consumed/prevented the move.
func (t *DragTracker[C]) Move(changed []TouchPoint, timeStamp float64, cancelable bool) bool {
	var targetID int
	switch {
	case t.drag != nil:
		targetID = t.drag.id
	case t.candidate != nil:
		targetID = t.candidate.id
	default:
		return false
	}
	var touch *TouchPoint
	for i := range changed {
		if changed[i].ID == targetID {
			touch = &changed[i]
			break
		}
	}
	if touch == nil {
		return false
	}
	if t.drag != nil {
		pos := t.along(*touch)
		t.drag.samples = append(t.drag.samples, TouchSample{At: pos, T: timeStamp})
		for len(t.drag.samples) > 2 && timeStamp-t.drag.samples[0].T > DragVelocityWindow {
			t.drag.samples = t.drag.samples[1:]
		}
		if t.gesture.Move != nil {
			t.gesture.Move(t.drag.ctx, pos-t.drag.from)
		}
		return true
	}
	cur := t.candidate
	dx := touch.ClientX - cur.x
	dy := touch.ClientY - cur.y
	if math.Hypot(dx, dy) < DragDecide {
		return false
	}
	t.candidate = nil
	primary, cross := dx, dy
	if t.gesture.Axis == AxisY {
		primary, cross = dy, dx
	}
	if math.Abs(cross) > math.Abs(primary)*math.Tan(DragMaxAngle*math.Pi/180) {
		return false
	}
	if t.gesture.Take == nil || !t.gesture.Take(cur.ctx, primary, cancelable) {
		return false
	}
	from := t.along(*touch)
	t.drag = &activeDrag[C]{
		id:      cur.id,
		from:    from,
		samples: []TouchSample{{At: from, T: timeStamp}},
		ctx:     cur.ctx,
	}
	if t.gesture.Move != nil {
		t.gesture.Move(cur.ctx, 0)
	}
	return true
}

// End handles a touchend or touchcancel event.
func (t *DragTracker[C]) End(changed []TouchPoint, timeStamp float64, cancelled bool) {
	var targetID int
	switch {
	case t.drag != nil:
		targetID = t.drag.id
	case t.candidate != nil:
		targetID = t.candidate.id
	default:
		return
	}
	matched := false
	for _, p := range changed {
		if p.ID == targetID {
			matched = true
			break
		}
	}
	if !matched {
		return
	}
	current := t.drag
	t.candidate = nil
	t.drag = nil
	if current == nil || t.gesture.End == nil {
		return
	}
	if cancelled {
		t.gesture.End(current.ctx, 0, false)
		return
	}
	var recent []TouchSample
	for _, s := range current.samples {
		if timeStamp-s.T <= DragVelocityWindow {
			recent = append(recent, s)
		}
	}
	vel := 0.0
	if len(recent) > 0 {
		first := recent[0]
		last := recent[len(recent)-1]
		if last.T > first.T {
			vel = (last.At - first.At) / (last.T - first.T)
		}
	}
	t.gesture.End(current.ctx, vel, true)
}

// VisibilityHidden cancels any active drag when the document becomes hidden.
func (t *DragTracker[C]) VisibilityHidden() {
	t.Cancel()
}
