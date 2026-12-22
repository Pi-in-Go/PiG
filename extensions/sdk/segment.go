package sdk

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

// pig additive (D20): a packed event shares a request and reply, not a Context or mutable handler arguments. Only the host commits a consumed prefix.
type segmentReply struct {
	Taken  int               `json:"taken"`
	Result any               `json:"result,omitempty"`
	Prefix *segmentTransform `json:"prefix,omitempty"`
}

type eventSegment struct {
	event   string
	payload eventArgsMemoEntry
	reply   segmentReply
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
	s := eventSegment{event: req.Event}
	if req.Stream != nil {
		// applyEventStream already detached this snapshot from the advancing replica.
		s.payload.master = req.streamData
	} else if len(req.Args) != 0 {
		s.payload.master, s.payload.order, _ = unmarshalFrameObject(req.Args)
	}
	lead.parent.segment = segmentLead
	more, err := s.invoke(lead, req.HandlerID)
	// The request still carries cancellation to the tail, but a retained lead Context must not acquire a later member's cancellation reason.
	lead.parent.signal.fire(nil)
	for index, step := range req.Segment {
		if !more || lead.parent.request.Err() != nil {
			break
		}
		member := e.conn.cellMember(uint32(step[0]))
		if member == nil || !member.joinSegment(e.conn, uint32(step[0])) {
			break
		}
		more, err = s.invokeTail(lead, member, index+1, step[1])
	}
	_ = e.conn.respond(lead.requestID, s.reply, err)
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

func (s *eventSegment) invokeTail(lead Context, member *Extension, index, handlerID int) (bool, error) {
	defer member.requestWG.Done()
	id := fmt.Sprintf("s%d:%s:%d", lead.parent.conn.cellID(), lead.requestID, index)
	ctx, scope := member.armRequestFrom(id, lead.parent.request, true)
	defer scope.end()
	ctx.parent.segment = segmentTail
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
	return s.invoke(ctx, handlerID)
}

func (s *eventSegment) invoke(ctx Context, handlerID int) (more bool, err error) {
	s.reply.Taken++
	before := ctx.parent.conn.callID.Load()
	defer func() {
		if r := recover(); r != nil {
			reportRecoveredPanic(s.event, r)
			err = fmt.Errorf("handler panicked: %v", r)
		}
		if err != nil && s.event == "input" {
			s.reply.Prefix, _ = s.reply.Result.(*segmentTransform)
			s.reply.Result = nil
		}
		// Calls made outside Context (e.g. a late registration) may also have changed host state. Resume through the host to publish it before the next callback.
		effect := ctx.parent.finishSegment(err != nil)
		more = more && err == nil && !effect && before == ctx.parent.conn.callID.Load()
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
	c.finishParentLocked(p.id)
	if p.segment == segmentPromoted {
		_ = c.sendLocked(envelope{Type: msgRequestState, RequestState: &requestStateMsg{RequestID: p.id, State: "completed", Reason: "segment"}})
	}
	return p.segment == segmentPromoted || p.segment == segmentLeadEffect
}
