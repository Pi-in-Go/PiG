package subprocess

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

// The lead owns the cancellation signal and the reply. A synchronous tail
// callback is invisible to the host until it needs a parent for work of its own.
// The group scopes both the request counters and the membership snapshot.
type segmentRegistry struct {
	mu     sync.Mutex
	active map[segmentKey]*segmentFlight
}

type segmentKey struct {
	stream uint32
	id     string
}

type segmentFlight struct {
	key     segmentKey
	lead    *Conn
	ctx     context.Context
	request *RequestPayload
	reply   chan *Envelope
	members []segmentMember
}

type segmentMember struct {
	conn  *Conn
	ctx   context.Context
	id    string
	index int
}

func (r *segmentRegistry) begin(lead *cellStream, ctx context.Context, env *Envelope, ch chan *Envelope) *segmentFlight {
	f := &segmentFlight{key: segmentKey{lead.id, env.ID}, lead: lead.owner, ctx: ctx, request: env.Request, reply: ch}
	r.mu.Lock()
	setLazy(&r.active, f.key, f)
	r.mu.Unlock()
	return f
}

// An ID is s<lead stream>:<lead ID>:<one-based tail index>. The physical
// reader promotes in dispatch order before sending any calls to the inbox.
func (r *segmentRegistry) promote(s *cellStream, id string) error {
	stream, rest, ok := strings.Cut(id, ":")
	lead, ordinal, hasIndex := strings.Cut(rest, ":")
	if !ok || !hasIndex || !strings.HasPrefix(stream, "s") || lead == "" {
		return fmt.Errorf("malformed cell member ID %q", id)
	}
	route, err := strconv.ParseUint(stream[1:], 10, 30)
	index, indexErr := strconv.Atoi(ordinal)
	if err != nil || route == 0 || indexErr != nil || index < 1 {
		return fmt.Errorf("invalid cell member ID %q", id)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	f := r.active[segmentKey{uint32(route), lead}]
	if f == nil {
		// A late start racing cancellation must never revive its parent.
		return nil
	}
	var steps segmentDispatch
	if f.request.Segment != nil {
		steps = *f.request.Segment
	}
	if index > len(steps) || steps[index-1].Route.Connection != s.owner || (len(f.members) > 0 && f.members[len(f.members)-1].index >= index) {
		return fmt.Errorf("out-of-order or misrouted cell member %q", id)
	}
	c := s.owner
	c.beginWork()
	ctx, _ := c.registerRequest(f.ctx, &Envelope{ID: id, Request: f.request}, f.reply, 0, f)
	f.members = append(f.members, segmentMember{c, ctx, id, index})
	// If this lane closed before registration its normal failure wakeup
	// already ran. Wake this flight alone, never tear down unrelated lanes.
	if err := c.checkSendState(false); err != nil {
		select {
		// pig additive (D20): a request takes one answer.
		case f.reply <- &Envelope{Type: MsgResponse, ID: id, Response: &ResponsePayload{Error: &ErrorInfo{Message: err.Error()}}}:
		default: // The lead or another failing member already answered.
		}
	}
	return nil
}

func (r *segmentRegistry) finish(f *segmentFlight, received bool) {
	r.mu.Lock()
	delete(r.active, f.key)
	r.mu.Unlock()
	// No further promotion can race unregistering or recycling the reply.
	for _, member := range f.members {
		if !received {
			member.conn.cancelHostCalls(member.id)
		}
		member.conn.unregisterRequest(member.ctx, member.id)
		member.conn.endWork()
	}
}
