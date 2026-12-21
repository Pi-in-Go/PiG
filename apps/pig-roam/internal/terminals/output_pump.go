package terminals

// What the attach socket delivered, parsed into a terminal in time slices: up to
// OutputBudgetMs per frame, then acknowledged. A snapshot and a resize keep
// their place in the stream. Ports apps/p4/plugins/terminals/output-pump.ts.

import "time"

// Pump constants matching upstream output-pump.ts:24-27.
const (
	OutputBudgetMs   = 8
	OutputSliceBytes = 64 * 1024
)

// Delivered is one item delivered from the attach socket, in order.
type Delivered struct {
	Kind  string // "bytes", "snapshot", "size"
	Bytes []byte // for "bytes" and "snapshot"
	Cols  int    // for "snapshot" and "size"
	Rows  int    // for "snapshot" and "size"
}

// PumpTarget receives sliced output from an OutputPump.
type PumpTarget interface {
	Ready() bool
	Apply(delivered Delivered)
	Parsed(bytes int)
}

// FrameScheduler abstracts animation-frame scheduling so OutputPump is pure Go and deterministically testable.
type FrameScheduler interface {
	Request(fn func()) int
	Cancel(id int)
}

// OutputPump queues delivered items and parses them frame by frame.
type OutputPump struct {
	target    PumpTarget
	scheduler FrameScheduler
	now       func() time.Time
	queue     []Delivered
	frameID   int
}

// NewOutputPump constructs an OutputPump with the given target, frame scheduler, and optional clock.
func NewOutputPump(target PumpTarget, scheduler FrameScheduler, now func() time.Time) *OutputPump {
	if now == nil {
		now = time.Now
	}
	return &OutputPump{
		target:    target,
		scheduler: scheduler,
		now:       now,
	}
}

// Push queues delivered and schedules the next frame.
func (p *OutputPump) Push(delivered Delivered) {
	p.queue = append(p.queue, delivered)
	p.Resume()
}

// Drop clears the queue and returns the number of queued payload bytes dropped.
func (p *OutputPump) Drop() int {
	dropped := 0
	for _, d := range p.queue {
		if d.Kind != "size" {
			dropped += len(d.Bytes)
		}
	}
	p.queue = nil
	return dropped
}

// Resume schedules a parse frame if nothing is scheduled and items are queued.
func (p *OutputPump) Resume() {
	if p.frameID != 0 || len(p.queue) == 0 {
		return
	}
	p.frameID = p.scheduler.Request(func() {
		p.frameID = 0
		p.parse()
	})
}

// Stop cancels any pending frame and clears the queue.
func (p *OutputPump) Stop() {
	if p.frameID != 0 {
		p.scheduler.Cancel(p.frameID)
		p.frameID = 0
	}
	p.queue = nil
}

func (p *OutputPump) parse() {
	if !p.target.Ready() {
		return
	}
	deadline := p.now().Add(OutputBudgetMs * time.Millisecond)
	parsed := 0
	for len(p.queue) > 0 && p.now().Before(deadline) {
		next := p.queue[0]
		if next.Kind == "bytes" && len(next.Bytes) > OutputSliceBytes {
			head := next.Bytes[:OutputSliceBytes]
			tail := next.Bytes[OutputSliceBytes:]
			p.queue[0] = Delivered{Kind: "bytes", Bytes: tail}
			p.target.Apply(Delivered{Kind: "bytes", Bytes: head})
			parsed += OutputSliceBytes
			continue
		}
		p.queue = p.queue[1:]
		p.target.Apply(next)
		if next.Kind != "size" {
			parsed += len(next.Bytes)
		}
	}
	p.target.Parsed(parsed)
	p.Resume()
}
