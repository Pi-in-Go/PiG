package sdk

import (
	"fmt"
	"time"

	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

// pig additive (D20): a packed event shares a request and reply, not a Context or mutable handler arguments. Only the host commits a consumed prefix.
type segmentReply struct {
	Taken  int               `json:"taken"`
	Result any               `json:"result,omitempty"`
	Prefix *segmentTransform `json:"prefix,omitempty"`
}

// segmentHandlerLimit ends a segment after a handler that ran this long. Meanwhile the user or the run may have changed the thinking level, the model, the tools, the queue or the abort state, and only a new request brings the next handler the host's current state.
const segmentHandlerLimit = 20 * time.Millisecond

// segmentReplyLimit ends a segment after a handler whose encoded reply is this large. Only the last handler of a segment can then make the segment's reply too large to frame, and the error belongs to it.
const segmentReplyLimit = 1 << 20

// Tests replace both.
var (
	segmentClock      = time.Now
	segmentFrameLimit = MaxFrameSize
)

type eventSegment struct {
	event   string
	args    json.RawMessage
	payload eventArgsMemoEntry
	reply   segmentReply
	prior   segmentReply // the reply before the last handler, with that handler taken
	encoded int          // the size of the last handler's own reply
	effects int64        // packedCell.effects when the segment began
}

func (e *Extension) eventHandler(id int) (EventFunc, bool) {
	e.eventMu.Lock()
	defer e.eventMu.Unlock()
	handler, ok := e.eventFuncs[id]
	return handler, ok
}

func (e *Extension) handleSegment(lead Context, req *requestMsg) {
	if req.streamErr != nil {
		_ = e.conn.respond(lead.requestID, segmentReply{Taken: 1}, req.streamErr)
		return
	}
	s := eventSegment{event: req.Event, args: req.Args, effects: e.conn.cellEffects()}
	if req.Stream != nil {
		// applyEventStream already detached this snapshot from the advancing replica.
		s.payload.master = req.streamData
	} else if len(req.Args) != 0 {
		s.payload.master, s.payload.order, _ = unmarshalFrameObject(req.Args)
	}
	lead.parent.segment = segmentLead
	more, err := s.invoke(lead, req.HandlerID, false)
	// The request still carries cancellation to the tail, but a retained lead Context must not acquire a later member's cancellation reason.
	lead.parent.signal.retire()
	for index, step := range req.Segment {
		if !more || lead.parent.request.Err() != nil {
			break
		}
		member := e.conn.cellMember(uint32(step[0]))
		if member == nil || !member.joinSegment(e.conn, uint32(step[0])) {
			break
		}
		more, err = s.invokeTail(lead, member, index+1, step[1], index+1 == len(req.Segment))
	}
	response, err := s.encode(lead.requestID, err)
	_ = e.conn.writeResponse(lead.requestID, response, err)
}

// encode is the response frame of the segment. A reply that cannot be framed fails the last handler, as the reply of an ordinary request does, and leaves what the handlers before it replied.
func (s *eventSegment) encode(id string, failure error) ([]byte, error) {
	frame, err := json.MarshalJS(responseEnvelope(id, s.reply, failure))
	if err != nil || len(frame) <= segmentFrameLimit {
		return frame, err
	}
	s.reply = s.prior
	return encodeResponse(id, s.reply, s.fail(frameTooLarge(len(frame), segmentFrameLimit)))
}

// fail records that the last handler failed. The host applies the input transforms before it from the prefix.
func (s *eventSegment) fail(err error) error {
	if s.event == "input" {
		s.reply.Prefix, _ = s.reply.Result.(*segmentTransform)
		s.reply.Result = nil
	}
	return err
}

// Admission and shutdown use the same lock: once admitted the member cannot finish its serve before this callback leaves. A member still loading or no longer in this cell ends the prefix.
func (e *Extension) joinSegment(lead *conn, stream uint32) bool {
	e.requestsMu.Lock()
	defer e.requestsMu.Unlock()
	if e.segmentConn == nil || lead.cellMember(stream) != e {
		return false
	}
	// A request already read on this stream must reserve its invocation place first. Resume on the host rather than blocking the cell reader.
	e.segmentConn.pendingMu.Lock()
	queued := len(e.segmentConn.unarmed) != 0
	e.segmentConn.pendingMu.Unlock()
	if queued {
		return false
	}
	e.requestWG.Add(1)
	return true
}

func (s *eventSegment) invokeTail(lead Context, member *Extension, index, handlerID int, last bool) (bool, error) {
	defer member.requestWG.Done()
	id := fmt.Sprintf("s%d:%s:%d", lead.parent.conn.cellID(), lead.requestID, index)
	ctx, scope := member.armRequestFrom(id, lead.parent.request, true)
	defer scope.end()
	ctx.parent.segment = segmentTail
	// Pi awaits every tool_call handler through the run's abort: an abort of the signal alone reaches this member and leaves the segment and its host calls running.
	lead.parent.signal.handTo(&scope.signal)
	defer ctx.place.Pass()

	// The physical reader enqueued prior state in wire order. Its consumer and the member's OnLoaded callbacks may still be running.
	if member.loadedDone != nil {
		select {
		case <-member.loadedDone:
		case <-ctx.parent.request.Done():
		case <-ctx.parent.runtime.Done():
		}
	}
	if ctx.parent.runtime.Err() == nil {
		member.waitNotifications(member.conn.notifications.Load(), ctx.parent.request.Done())
	}
	if ctx.parent.request.Err() != nil || ctx.parent.runtime.Err() != nil {
		ctx.parent.finishSegment(false)
		return false, nil
	}
	select {
	case <-member.conn.done:
		ctx.parent.finishSegment(false)
		return false, nil
	default:
	}
	return s.invoke(ctx, handlerID, last)
}

func (s *eventSegment) invoke(ctx Context, handlerID int, last bool) (more bool, err error) {
	s.reply.Taken++
	s.prior, s.encoded = s.reply, 0
	var started time.Time
	if !last {
		started = segmentClock()
	}
	defer func() {
		if r := recover(); r != nil {
			reportRecoveredPanic(s.event, r)
			err = fmt.Errorf("handler panicked: %v", r)
		}
		if err != nil {
			err = s.fail(err)
		}
		// A call or notification of any member of the cell may also have changed host state: a late registration, an event bus listener, a goroutine. Resume through the host to publish it before the next callback.
		effect := ctx.parent.finishSegment(err != nil)
		more = more && !last && err == nil && !effect && s.encoded < segmentReplyLimit && s.effects == ctx.parent.conn.cellEffects() && segmentClock().Sub(started) < segmentHandlerLimit
	}()
	handler, ok := ctx.ext.eventHandler(handlerID)
	if !ok {
		return false, fmt.Errorf("unknown event handler %d for %s", handlerID, s.event)
	}
	data, order := s.payload.copyArgs()
	if order != nil {
		ctx.req = &requestMsg{keyOrder: order}
		defer func() {
			ctx.req.keyMu.Lock()
			ctx.req.keyOrder = nil
			ctx.req.keyMu.Unlock()
		}()
	}
	if hookEvent(s.event) {
		return s.invokeHook(ctx, handler, data, order)
	}
	var members memberSnapshot
	if s.event != "input" {
		members = snapshotMembers(data)
	}
	ctx.ext.passStart(ctx.requestID, "event", ctx.place)
	result, err := callSegmentHandler(handler, ctx, s.event, data)
	if s.event != "input" {
		result = notificationReply(result, &members, data)
	}
	if result == nil {
		return true, err
	}
	// Observe custom marshalers while this member still owns the request. A serialization failure belongs to this handler, not to the entire flight.
	raw, encodeErr := json.MarshalJS(result)
	if encodeErr != nil {
		return false, encodeErr
	}
	s.encoded = len(raw)
	if s.event != "input" {
		// Only an unedited notification with no result can be folded locally. Leave both the edit envelope and any other return value to the ordinary host decoder.
		s.reply.Result = json.RawMessage(raw)
		return false, err
	}
	if err != nil {
		return false, err
	}
	return s.advanceInput(raw), nil
}

// Top-level assignments (even before a throw) go through the host's ordinary edit decoder. Nested writes stay private to this callback.
func notificationReply(result any, members *memberSnapshot, data map[string]any) any {
	if edits := members.edits(data); edits != nil {
		return eventEditsReply(result, edits)
	}
	return result
}

func callSegmentHandler(handler EventFunc, ctx Context, event string, data map[string]any) (result any, err error) {
	defer func() {
		if r := recover(); r != nil {
			reportRecoveredPanic(event, r)
			err = fmt.Errorf("handler panicked: %v", r)
		}
	}()
	return handler(ctx, data)
}

// The lead is already started. A tail is invisible until its first call, blocked report or failure. The host installs the parent on that member's lane before reading its calls.
type segmentState uint8

const (
	segmentLead segmentState = iota + 1
	segmentTail
	segmentLeadEffect
	segmentPromoted
)

func (p *requestParent) promoteSegmentLocked() error {
	switch p.segment {
	case segmentLead:
		p.segment = segmentLeadEffect
	case segmentTail:
		if err := p.conn.sendLocked(envelope{Type: msgRequestState, RequestState: &requestStateMsg{RequestID: p.id, State: "started", Reason: "segment"}}); err != nil {
			return err
		}
		p.segment = segmentPromoted
	}
	return nil
}

// finishSegment orders parent retirement and the tail's completion fence with concurrent calls made through a retained Context. The lead's response follows the entire prefix, not just its own handler.
func (p *requestParent) finishSegment(failed bool) bool {
	c := p.conn
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if failed {
		_ = p.promoteSegmentLocked()
	}
	c.finishParentLocked(p.id, p.segment == segmentTail || p.segment == segmentPromoted)
	if p.segment == segmentPromoted {
		_ = c.sendLocked(envelope{Type: msgRequestState, RequestState: &requestStateMsg{RequestID: p.id, State: "completed", Reason: "segment"}})
	}
	return p.segment == segmentPromoted || p.segment == segmentLeadEffect
}
