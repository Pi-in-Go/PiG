package subprocess

// orderedCompletion belongs to the request that receives the reply, even when a promoted member wrote the effects. The reader parks only the reply, not the connection or the request goroutine: later frames, interjections, cancellation, and transport failures still make progress. All fields are guarded by lead.pendingMu.
type orderedCompletion struct {
	lead  *Conn
	id    string
	lanes int
	reply *Envelope
}

// orderCompletion joins a handler that returned with outstanding writes to its call lane. A lead's own completion also waits for any member that installed a fence before the mux passed the lead's frames on.
func (c *Conn) orderCompletion(env *Envelope) bool {
	state := env.RequestState
	id := state.RequestID
	if state.Reason != "host_call" {
		if c.ackHolds.Load() == 0 {
			return false
		}
		c.pendingMu.Lock()
		held := c.effects[id] != nil
		c.pendingMu.Unlock()
		return held
	}
	c.stateMu.Lock()
	sink, ok := c.requestStates[id]
	c.stateMu.Unlock()
	if !ok {
		return false
	}
	if f := sink.memberOf; f != nil {
		c, id = f.lead, f.key.id
	}
	c.pendingMu.Lock()
	defer c.pendingMu.Unlock()
	if ch := c.pending[id]; ch == nil || sink.memberOf != nil && ch != sink.memberOf.reply {
		return false
	}
	fence := c.effects[id]
	if fence == nil {
		fence = &orderedCompletion{lead: c, id: id}
		setLazy(&c.effects, id, fence)
	}
	fence.lanes++
	state.effects = fence
	return true
}

func (f *orderedCompletion) applied() {
	c := f.lead
	c.pendingMu.Lock()
	defer c.pendingMu.Unlock()
	// Cancellation may already have retired this request and recycled the response channel.
	if c.effects[f.id] != f {
		return
	}
	f.lanes--
	if f.lanes != 0 {
		return
	}
	delete(c.effects, f.id)
	if f.reply != nil {
		select {
		case c.pending[f.id] <- f.reply: // pig additive (D20): a request takes one answer
		default: // The connection failed while the effect was being applied.
			releaseResponse(f.reply)
		}
	}
}
