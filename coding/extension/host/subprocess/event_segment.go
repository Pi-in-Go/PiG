package subprocess

import (
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/internal/eventsegment"
	"github.com/Pi-in-Go/PiG/internal/jsonopts"
)

func (me *managedExt) addEventProxy(ext *extension.Extension, event string, handlerID int) {
	handler := me.makeEventHandler(event, handlerID)
	conn := me.connection()
	if conn == nil || conn.cell == nil || !eventsegment.Segmented(event) {
		ext.AddJSONEventHandler(event, handlerID, handler)
		return
	}
	eventsegment.Register(ext, event, eventsegment.Step{
		Handler: handler,
		Route:   &eventsegment.Route{Owner: me, Connection: conn, Stream: conn.cell.id, HandlerID: handlerID},
	})
}

// prepareSegment admits a contiguous prefix. A change of generation, an
// unrelated runtime or a member awaiting state ends that prefix.
func (me *managedExt) prepareSegment(ctx context.Context, conn *Conn, cursor *eventsegment.Cursor) (segmentDispatch, error) {
	if cursor == nil || cursor.Steps[0].Route.Connection != conn || !conn.takesCalls() {
		return nil, me.host.pushStateTo(ctx, me, conn)
	}
	// The flight ends before the runner advances the cursor. Borrow the
	// admitted prefix directly instead of copying each registration.
	tail := cursor.Steps[1:1]
	for _, step := range cursor.Steps[1:] {
		route := step.Route
		if route == nil {
			break
		}
		owner := route.Owner.(*managedExt)
		next := route.Connection.(*Conn)
		if next.cell.group != conn.cell.group || owner.host != me.host || owner.connection() != next || !next.takesCalls() {
			break
		}
		tail = tail[:len(tail)+1]
	}
	if len(tail) == 0 {
		return nil, me.host.pushStateTo(ctx, me, conn)
	}
	n, err := me.publishSegmentState(ctx, conn, tail)
	if err != nil {
		return nil, err
	}
	for i, step := range tail[:n] {
		if next := step.Route.Connection.(*Conn); next != conn && next.queued.Load() != 0 && !next.flushForSegment(ctx) {
			return tail[:i], nil
		}
	}
	return tail[:n], nil
}

// flushForSegment joins outstanding writes locally. No bytes go on the wire.
func (c *Conn) flushForSegment(ctx context.Context) bool {
	done := c.writeResult()
	if c.enqueue(ctx, outboundFrame{result: done, fence: true}) != nil {
		c.writeResults.Put(done)
		return false
	}
	select {
	case err := <-done:
		c.writeResults.Put(done)
		return err == nil
	case <-ctx.Done():
	case <-c.done:
	}
	return false
}

// acceptSegment commits only an explicitly confirmed prefix. A handler exception ends that prefix (the runner reports it before continuing); a lost or malformed reply cannot authorize running any of the remaining callbacks again.
func acceptSegment(cursor *eventsegment.Cursor, event string, count int, response *ResponsePayload) error {
	var reply segmentReply
	if response == nil {
		return errors.New("missing segment response")
	}
	if len(response.Result) == 0 && response.Error != nil {
		return cursor.Steps[0].Route.Owner.(*managedExt).answerError(response.Error)
	}
	if err := jsonv2.Unmarshal(response.Result, &reply, jsonopts.Parse); err != nil {
		return fmt.Errorf("invalid segment response: %w", err)
	}
	if reply.Taken < 1 || reply.Taken > count {
		return fmt.Errorf("invalid consumed count %d for %d handlers", reply.Taken, count)
	}
	if len(reply.Prefix) != 0 {
		// The last handler failed or needs ordinary Go result coercion. The runner applies the earlier transforms first.
		prior, err := extension.UnmarshalInputEventResult(reply.Prefix)
		transform, ok := prior.(extension.InputEventResultTransform)
		if event != "input" || err != nil || !ok || reply.Taken == 1 {
			return errors.New("invalid input segment prefix")
		}
		cursor.Prefix = transform
	}
	cursor.Taken = reply.Taken
	cursor.Unknown = false
	response.Result = reply.Result
	if cell := cursor.Steps[reply.Taken-1].Route.Connection.(*Conn).cell; cell != nil && cell.owner.onDispatch != nil {
		cell.owner.onDispatch() // the last handler that ran owns what the process does next
	}
	if observe := cursor.Steps[0].Route.Owner.(*managedExt).host.invocationObserver; observe != nil {
		for _, step := range cursor.Steps[:reply.Taken] {
			observe(step.Route.Owner.(*managedExt).config.Name, event, step.Route.HandlerID)
		}
	}
	return nil
}
