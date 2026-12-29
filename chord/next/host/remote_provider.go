package host

import (
	"context"
	"fmt"
	"math"
	"sync/atomic"
	"time"

	chordctx "github.com/Pi-in-Go/PiG/chord/context"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/link"
	chordtelemetry "github.com/Pi-in-Go/PiG/chord/next/telemetry"
	"github.com/Pi-in-Go/PiG/telemetry"
)

// Ports packages/chord/src/remote/provider.ts. The provider side of one origin on a link (§3, §22, W1; decision
// "Relay flow control per origin"): the holds the peer sent for that origin, served here or relayed, by their ids; the
// calls on them, at most this side's N at once; and the window: at most K unacknowledged `bound` and `state` messages of
// this host's own, with what waits meanwhile, and the sender of every message in flight, so each `ack` reaches the host
// that sent its message.

// providerWindow is how many of this host's own `bound` and `state` messages may be unacknowledged per origin.
const providerWindow = 2

// providerEntry is a hold of a provider side: a *hold served here or a *relayedHold. The id is the key it is held under.
type providerEntry interface {
	// caller is whom the hold acts for.
	caller() caller
	holdCaller() *caller
	follow(members []int, n int)
	retry(message *link.RetryMessage)
	drop()
}

// servedCall is a call on a hold served here: whether its result carries byte segments, the abort of its handler's
// context, and that context itself, which is its node of the call chain: a commit under the call marks it (committed),
// so an unbind for its object's failure, a denial included, leaves it to answer from the instance it runs on
// (unboundByFailure).
type servedCall struct {
	context.Context
	hold          *hold
	bytes         bool
	abort         func(cause error)
	committedFlag atomic.Bool
}

var _ callNode = (*servedCall)(nil)

func newServedCall(h *hold, bytes bool, scope context.Context) *servedCall {
	signal, abort := chordctx.WithCancel(chordctx.Background())
	return &servedCall{
		Context: chordctx.WithAbortSignal(scope, signal),
		hold:    h,
		bytes:   bytes,
		abort:   abort,
	}
}

func (c *servedCall) UnwrapContext() context.Context { return c.Context }

func (c *servedCall) Value(key any) any {
	if key == callChainKey.Token() {
		return callNode(c)
	}
	return c.Context.Value(key)
}

func (c *servedCall) String() string { return fmt.Sprint(c.Context) + ".Served" }

func (*servedCall) on() oldWorkSource { return nil }

func (c *servedCall) up() callNode { return chainOf(c.Context) }

func (c *servedCall) committed() bool { return c.committedFlag.Load() }

func (c *servedCall) commit() {
	if !c.committedFlag.CompareAndSwap(false, true) {
		return
	}
	if up := c.up(); up != nil {
		up.commit()
	}
}

// runningCall is a call being handled: on a hold served here (served), or relayed (relayed).
type runningCall struct {
	hold    providerEntry
	served  *servedCall
	relayed *relayedCall
}

// relayState is a relaying origin: its number on upstream links, and the open upstream links it relayed holds to.
type relayState struct {
	origin int
	links  orderedTable[*hostLink, struct{}]
}

// providerSide is the provider side of one origin on a link. Ids are the origin's; a message naming an id this side does
// not know is ignored (Q1), one reusing a live id is a protocol error, and so are more concurrent calls than this side
// announced. This host's own `bound` and `state` messages go through the window: locally served holds wait while it is
// full (their ops in their members' pending queues, their bindings for the next slot). A relay forwards upstream
// messages at once (each upstream host keeps its own window for the origin it sees), so a slow consumer stalls only its
// origin.
type providerSide struct {
	link *hostLink
	// origin is whose work this side serves: 0 for the peer's own, a relay's number for one of its downstream links.
	origin  int
	calls   orderedTable[int, *runningCall]
	entries orderedTable[int, providerEntry]
	// limit is the call window this side announced (0: none, on a trusted link).
	limit int
	// sent is the sender of each `bound` and `state` message in flight, in order: the consumer acknowledges in order. A
	// nil sender is this host.
	sent []*sentRelayed
	// events are the event flush's entries for this origin's holds served here, until it sends them (sendEvents).
	events []link.WireEvent
	// tickets are the sender of each `event` message of this origin in flight, in order: an event `ack` consumes the first
	// ones. A nil ticket is this host's own message; else the upstream link a relay forwarded it from.
	tickets []*hostLink
	// eventsInFlight is this host's own `event` messages in flight: at most the host's `eventWindow`.
	eventsInFlight int
	// inFlight is this host's own messages in flight.
	inFlight int
	// ownSent and ownAcked count this host's own `bound` and `state` messages sent, and acknowledged by its consumer.
	ownSent, ownAcked int
	// fenced are the served holds with a binding fence not acknowledged yet (design §22): each drops its fences as the `ack`s
	// of this host's own messages arrive. Only holds that rebind are ever in it, and only until their `bound` is
	// acknowledged. Made by the first.
	fenced_ map[*hold]struct{}
	// touchedHolds are the holds the current batch touched, in order; its flush sends or queues them.
	touchedHolds []*hold
	// waiting are the holds whose ops wait in their pending queues for a slot.
	waiting orderedTable[*hold, struct{}]
	// waitingSince is when the first hold started waiting for a slot; zero while none waits.
	waitingSince time.Time
	// binding are the holds waiting for a slot to send their rebinding `bound` (pushes; first bindings go via answering).
	binding orderedTable[*hold, struct{}]
	// answering are the holds whose first binding goes in this turn's `bound`, past the window.
	answering orderedTable[*hold, struct{}]
	// answersScheduled is whether the turn's answers are scheduled: one microtask per turn, however often its set
	// empties meanwhile.
	answersScheduled bool
	// bindingTurn: the waiting bindings take the next slot: the last one went to waiting state while they waited.
	bindingTurn bool
	// relay is set once a hold of this origin is relayed.
	relay *relayState
	// linkCaller is whom the holds of a link other than the parent act for: the link's principal, the peer's
	// incarnation, and the web origin the link was admitted from.
	linkCaller *caller
}

// newProviderSide makes the provider side of origin on l that accepts limit concurrent calls.
func newProviderSide(l *hostLink, origin int, limit int) *providerSide {
	return &providerSide{link: l, origin: origin, limit: limit}
}

// sentRelayed is a relayed `bound` or `state` message in flight: the upstream link it was forwarded from and, for a `bound`,
// the holds it bound (their queued calls go before its `ack` does: ack).
type sentRelayed struct {
	from  *hostLink
	bound bool
	holds []int
}

// relayedCause is the error of a wire error a relayed hold failed with, labelled by its hold; a malformed one is an error
// (a protocol error).
func relayedCause(wire link.WireError, hold int) (*data.ChordError, error) {
	received, err := link.ErrorFromWire(wire)
	if err != nil {
		return nil, err
	}
	return data.AsChordError(received, fmt.Sprintf("hold %d", hold)), nil
}

// relayedFailure is what the calls of relayed hold `hold` still waiting for the upstream window are answered when upstream
// fails it with cause: its error, `forbidden/revoked` for a denial (access withdrawn under a call that waits, as under one in
// flight: slice 14 §2.3).
func relayedFailure(cause link.WireCause, hold int) (*data.ChordError, error) {
	err, malformed := relayedCause(cause.Error, hold)
	if malformed != nil {
		return nil, malformed
	}
	if cause.Kind == string(data.FailureDenied) {
		return revoked(fmt.Sprintf("hold %d", hold), err), nil
	}
	return err, nil
}

// entryID is the id a provider entry is held under.
func entryID(entry providerEntry) int {
	switch typed := entry.(type) {
	case *hold:
		return typed.id
	case *relayedHold:
		return typed.id
	}
	panic("providerSide: an entry that is neither served nor relayed")
}

// message handles one message of this origin; a call whose arguments wait for an asynchronous inflate returns its
// handling. An error is a protocol error.
func (p *providerSide) message(message link.ProviderMessage) (*link.Handling, error) {
	switch typed := message.(type) {
	case *link.HoldMessage:
		return nil, p.hold(typed)
	case *link.ReleaseMessage:
		p.release(typed.Hold)
		p.settle()
	case *link.CallMessage:
		return p.call(typed)
	case *link.AbortMessage:
		p.abort(typed.Call)
		p.settle()
	case *link.RetryMessage:
		if entry, found := p.entries.get(typed.Hold); found {
			entry.retry(typed)
		}
	case *link.FollowMessage:
		if entry, found := p.entries.get(typed.Hold); found {
			entry.follow(typed.Members, typed.N)
		}
	case *link.AckMessage:
		if !typed.Events.Ok {
			p.ack()
		} else {
			p.eventAck(typed.Events.Value)
		}
		p.settle()
	case *link.PrincipalMessage:
		p.holdsActAs(typed.Holds, typed.Principal)
	}
	return nil, nil
}

// closed: the link closed, or the origin did (`closed`): every hold is released (relayed ones by one `closed` to each
// upstream link) and every call aborted.
func (p *providerSide) closed() {
	closing := p.link.host.closing()
	entries := p.entries.values()
	p.entries.clear()
	closed := data.NewChordError(data.ChordErrorInit{Code: data.CodeUnavailable, Message: "the link closed"}, nil)
	var relayed []*relayedCall
	for _, call := range p.calls.values() {
		if call.served != nil {
			call.served.abort(closed)
		} else {
			relayed = append(relayed, call.relayed)
		}
	}
	p.calls.clear()
	// Relayed calls end with their upstream windows (unrelay below): `closed` aborts them upstream.
	endAll(relayed)
	// While the host closes, it ends its objects itself.
	for _, entry := range entries {
		if served, isServed := entry.(*hold); isServed && !closing {
			served.release()
		} else {
			entry.drop()
		}
	}
	// A batch flushing later finds nothing of this side.
	p.touchedHolds = nil
	p.events = nil
	p.answering.clear()
	relay := p.relay
	if relay == nil {
		return
	}
	p.link.host.relays.delete(relay.origin)
	for _, upstream := range relay.links.keys() {
		upstream.send(&link.ClosedMessage{Origin: relay.origin})
		upstream.consumer.unrelay(relay.origin)
	}
}

// send sends message on the link with this origin.
func (p *providerSide) send(message link.OriginMessage) {
	if p.origin == 0 {
		p.link.send(message)
		return
	}
	p.link.send(link.WithOrigin(message, link.Some(p.origin)))
}

// revokeUnbound ends with err every hold of this origin that acts for a principal revoked names and holds nothing:
// served here but unbound (before the publication, refused), or relayed and waiting for its route's link.
func (p *providerSide) revokeUnbound(revoked func(principal data.Principal) bool, err *data.ChordError) {
	for _, entry := range p.entries.values() {
		// A hold arriving on a link acts for a principal: the link's, or one its parent named.
		if !revoked(entry.caller().principal) {
			continue
		}
		switch typed := entry.(type) {
		case *hold:
			if typed.unbound() {
				typed.end(err)
			}
		case *relayedHold:
			if typed.waiting() {
				typed.revoked(err)
			}
		}
	}
}

// actAs: the link's peer is principal from now on: every hold on it acts for it, relayed ones at their hosts too.
func (p *providerSide) actAs(principal data.Principal) {
	if p.linkCaller == nil {
		return
	}
	p.linkCaller.principal = principal
	p.tellRoutes(p.entries.values(), principal)
}

// holdsActAs: a `principal` message of the parent: the holds ids name act for principal from now on (unknown ids: Q1).
func (p *providerSide) holdsActAs(ids []int, principal data.Principal) {
	var holds []providerEntry
	for _, id := range ids {
		entry, found := p.entries.get(id)
		if !found {
			continue
		}
		entry.holdCaller().principal = principal
		holds = append(holds, entry)
	}
	p.tellRoutes(holds, principal)
}

// tellRoutes tells the hosts behind this one's routes that those of holds relayed to them act for principal, one message
// per link, which follows each `hold` it names. One on no link now names its principal when it is held again; a parent
// reads none.
func (p *providerSide) tellRoutes(holds []providerEntry, principal data.Principal) {
	var told orderedTable[*hostLink, []int]
	for _, entry := range holds {
		relayed, ok := entry.(*relayedHold)
		if !ok {
			continue
		}
		upstream := relayed.upstreamLink()
		if upstream == nil || upstream.role != linkRoleRoute {
			continue
		}
		ids, _ := told.get(upstream)
		told.set(upstream, append(ids, relayed.id))
	}
	for _, upstream := range told.keys() {
		ids, _ := told.get(upstream)
		upstream.send(&link.PrincipalMessage{Origin: link.Some(p.relay.origin), Holds: ids, Principal: principal})
	}
}

// relayed: a pending hold turned out to be relayed: it takes the hold's place in the table.
func (p *providerSide) relayed(entry *relayedHold) { p.entries.set(entry.id, entry) }

// relayTo is this origin's number on upstream links (one per host, never reused), with l as one it relays to.
func (p *providerSide) relayTo(l *hostLink) int {
	if p.relay == nil {
		p.relay = &relayState{origin: p.link.host.relayOrigin(p)}
	}
	p.relay.links.set(l, struct{}{})
	return p.relay.origin
}

// forward forwards a message from upstream link from for this origin's relayed holds, with this origin: `bound` and
// `state` join the window's senders (their `ack` goes back to from), a reply ends its call, `gone` forgets its hold. A
// link answers only for what was relayed over it: an entry, a notice or a reply naming a hold (or a call) this origin
// did not relay over from is dropped (Q1); a `bound` or `state` left without entries is forwarded empty so acks credit in order.
// Parts travel unchecked and unparsed: the end that parses a part checks it against its own link's limits.
func (p *providerSide) forward(message link.ConsumerMessage, from *hostLink) error {
	relay := p.relay
	if relay == nil {
		return nil
	}
	if _, linked := relay.links.get(from); !linked {
		return nil
	}
	switch forwarded := link.WithOrigin(message, link.Optional[int]{}).(type) {
	case *link.BoundMessage:
		// Forwarded also when no entry is left: acknowledged here, it would credit the upstream's oldest message of this
		// origin, another sender's when the upstream is itself a relay (a provider behind it would push past its window).
		// The downstream's ack of the empty message credits this one, in order.
		kept, all := relayedOver(p, forwarded.Holds, func(entry link.BoundEntry) int { return entry.Hold }, from)
		// A relayed hold whose latest upstream hold this `bound` answers is held upstream as a rebinding from now on,
		// also when its entry is filtered here (withheld while it travelled): its provider spent the hold's first answer
		// on it, and the empty message carries it on (invariant 2). A hold of the id upstream on another link is another
		// hold: the `bound` answers an earlier one, released. Only the entries left show.
		answers := false
		for _, entry := range forwarded.Holds {
			raw, found := p.entries.get(entry.Hold)
			if !found {
				continue
			}
			relayed, ok := raw.(*relayedHold)
			if !ok {
				continue
			}
			first := relayed.answeredOver(from)
			if first && relayed.heldOn(from) {
				answers = true
			}
		}
		// A downstream's first answer goes after this host's own waiting state for the origin, as a call's answer does:
		// else the consumer would see a commit of this host in the answer before the state that carries it.
		if answers && p.waiting.len() > 0 {
			p.sendWaiting(p.link.context)
		}
		holds := make([]int, len(kept))
		for index, entry := range kept {
			holds[index] = entry.Hold
		}
		p.sent = append(p.sent, &sentRelayed{from: from, bound: true, holds: holds})
		if !all {
			narrowed := *forwarded
			narrowed.Holds = kept
			forwarded = &narrowed
		}
		p.send(forwarded)
	case *link.StateMessage:
		kept, all := relayedOver(p, forwarded.Holds, func(entry link.StateEntry) int { return entry.Hold }, from)
		p.sent = append(p.sent, &sentRelayed{from: from})
		if !all {
			narrowed := *forwarded
			narrowed.Holds = kept
			forwarded = &narrowed
		}
		p.send(forwarded)
	case *link.ResultMessage:
		p.forwardReply(forwarded.Call, forwarded, from)
	case *link.ErrorMessage:
		p.forwardReply(forwarded.Call, forwarded, from)
	case *link.EventMessage:
		// Forwarded at once, never dropped for congestion and never acknowledged here, also with no entry left: the
		// downstream's acks, in order, return each ticket to its sender.
		events, all := relayedOver(p, forwarded.Events, func(entry link.WireEvent) int { return entry.Hold }, from)
		p.tickets = append(p.tickets, from)
		if !all {
			narrowed := *forwarded
			narrowed.Events = events
			forwarded = &narrowed
		}
		p.send(forwarded)
	case *link.GoneMessage:
		entry := p.relayedHold(forwarded.Hold, from)
		if entry == nil {
			return nil
		}
		cause, err := relayedCause(forwarded.Error, entry.id)
		if err != nil {
			return err
		}
		p.rejectQueued(map[*relayedHold]struct{}{entry: {}}, func(*relayedHold) *data.ChordError { return cause })
		entry.lost()
		p.send(forwarded)
	case *link.FailedMessage:
		entry := p.relayedHold(forwarded.Hold, from)
		if entry == nil {
			return nil
		}
		cause, err := relayedFailure(forwarded.Cause, entry.id)
		if err != nil {
			return err
		}
		p.rejectQueued(map[*relayedHold]struct{}{entry: {}}, func(*relayedHold) *data.ChordError { return cause })
		p.send(forwarded)
	case *link.LoadingMessage:
		entry := p.relayedHold(forwarded.Hold, from)
		if entry == nil {
			return nil
		}
		err := data.NewChordError(data.ChordErrorInit{Code: data.CodeUnavailable, Message: fmt.Sprintf("hold %d: rebinding", entry.id)}, nil)
		p.rejectQueued(map[*relayedHold]struct{}{entry: {}}, func(*relayedHold) *data.ChordError { return err })
		p.send(forwarded)
	}
	return nil
}

// forwardReply forwards a reply of a call this origin relayed over from.
func (p *providerSide) forwardReply(id int, reply link.OriginMessage, from *hostLink) {
	call, found := p.calls.get(id)
	if found && call.relayed != nil && call.relayed.hold.heldOn(from) {
		p.reply(id, reply)
	}
}

// unlinked: an upstream link closed: nothing more is relayed to it, nor accepted from it.
func (p *providerSide) unlinked(l *hostLink) {
	if p.relay != nil {
		p.relay.links.delete(l)
	}
}

// upstreamDropped: the upstream link of relayed hold entry dropped with err: its calls fail, in flight or still waiting for
// the upstream window (never resent), the hold goes loading downstream, and its path's next link holds it again.
func (p *providerSide) upstreamDropped(entry *relayedHold, err *data.ChordError) {
	p.rejectRelayed(entry, err)
	p.send(&link.LoadingMessage{Hold: entry.id})
}

// withheld: a route's admission holds relayed hold entry back with cause (slice 14 §2.3): its calls, in flight or waiting, are
// answered with the cause's error (`forbidden/revoked` for a denial: access withdrawn under a running call), and the hold is
// told `failed` with the cause.
func (p *providerSide) withheld(entry *relayedHold, cause data.FailureCause) {
	err := cause.Error
	if cause.Kind == data.FailureDenied {
		err = revoked(fmt.Sprintf("hold %d", entry.id), err)
	}
	p.rejectRelayed(entry, err)
	p.send(&link.FailedMessage{Hold: entry.id, Cause: link.WireCause{Kind: string(cause.Kind), Error: wireError(cause.Error)}})
}

// rejectRelayed answers err to every call of relayed hold entry, in flight or still waiting for the upstream window. The
// waiting ones leave their window before any slot is counted free, so a freed slot never forwards a call being rejected.
func (p *providerSide) rejectRelayed(entry *relayedHold, err *data.ChordError) {
	var rejected []int
	for _, id := range p.calls.keys() {
		call, found := p.calls.get(id)
		if !found || call.hold != providerEntry(entry) || call.relayed == nil {
			continue
		}
		call.relayed.unqueue()
		rejected = append(rejected, id)
	}
	answer := link.WireErrorOf(err)
	for _, id := range rejected {
		p.reply(id, &link.ErrorMessage{Call: id, Error: answer})
	}
}

// rejectQueued answers the calls of the relayed holds holds still waiting for the upstream window with errOf(hold), in
// one pass over the calls however many holds; they leave their window before any slot is counted free.
func (p *providerSide) rejectQueued(holds map[*relayedHold]struct{}, errOf func(*relayedHold) *data.ChordError) {
	var rejected []*relayedCall
	for _, call := range p.calls.values() {
		if call.relayed != nil {
			if _, ok := holds[call.relayed.hold]; ok && call.relayed.unqueue() {
				rejected = append(rejected, call.relayed)
			}
		}
	}
	for _, call := range rejected {
		id := call.message.Call
		p.reply(id, &link.ErrorMessage{Call: id, Error: link.WireErrorOf(errOf(call.hold))})
	}
}

// forget forgets a hold (released, refused or gone) and every call on it; local calls are aborted with err (its object's
// end for a gone hold, nil for `released`).
func (p *providerSide) forget(entry providerEntry, err *data.ChordError) {
	id := entryID(entry)
	if current, found := p.entries.get(id); found && current == entry {
		p.entries.delete(id)
	}
	var reason error = err
	if err == nil {
		reason = data.NewChordError(data.ChordErrorInit{Code: data.CodeReleased, Message: fmt.Sprintf("hold %d: released", id)}, nil)
	}
	var relayed []*relayedCall
	for _, callID := range p.calls.keys() {
		call, found := p.calls.get(callID)
		if !found || call.hold != entry {
			continue
		}
		p.calls.delete(callID)
		if call.served != nil {
			call.served.abort(reason)
		} else {
			relayed = append(relayed, call.relayed)
		}
	}
	// The forwarded ones end upstream with the hold (its `release`, sent before this, or the upstream's `gone`).
	endAll(relayed)
	if served, isServed := entry.(*hold); isServed {
		p.unbind(served)
		delete(p.fenced_, served)
	}
	p.settle()
}

// settle drops this side from its link once it holds nothing: no holds, no calls, nothing in flight. Its origin's next
// hold makes a new one (origins are never reused), so a long-lived link keeps records only for live work.
func (p *providerSide) settle() {
	if p.entries.len() == 0 && p.calls.len() == 0 && len(p.sent) == 0 && len(p.tickets) == 0 {
		p.link.drop(p)
	}
}

// unbound: a served hold left its object's binding (its type removed or its version no longer bound; slice 7b §6,
// model §5): as unbind, and its calls in flight rejected with err (each slot freed once).
func (p *providerSide) unbound(h *hold, err *data.ChordError) {
	p.unbind(h)
	for _, id := range p.calls.keys() {
		call, found := p.calls.get(id)
		if !found || call.hold != providerEntry(h) {
			continue
		}
		p.rejectCall(id, call, err)
	}
}

// unboundByFailure: a served hold left its object's binding with its object's failure (a live failure, a denial:
// `forbidden/revoked`): as unbound, except that a call that committed is left to answer from the instance it runs on,
// as a caller on this host's is (§6, "A call that committed answers"): one a readmission spared answers with its result,
// one on a failing instance with that instance's failure. A removal and a link's end reject them all.
func (p *providerSide) unboundByFailure(h *hold, err *data.ChordError) {
	p.unbind(h)
	for _, id := range p.calls.keys() {
		call, found := p.calls.get(id)
		if !found || call.hold != providerEntry(h) || (call.served != nil && call.served.committed()) {
			continue
		}
		p.rejectCall(id, call, err)
	}
}

// rejectCall rejects call id with err: a served one's handler aborted, its slot freed once.
func (p *providerSide) rejectCall(id int, call *runningCall, err *data.ChordError) {
	if call.served != nil {
		call.served.abort(err)
	}
	p.reply(id, &link.ErrorMessage{Call: id, Error: wireError(err)})
}

// reply: a call ended with reply (a result or an error, its own or forwarded from upstream): its slot is free; nothing is sent
// for one already gone. The state waiting for a slot goes first, past the window if it is full (decision "A call's answer
// follows its state"): when the call settles at the consumer, every change this host committed before answering is applied
// there. At most one extra message per answer, acknowledged before the call its answer frees a slot for (one direction keeps
// its order): running calls and messages past the window stay within this side's N together.
func (p *providerSide) reply(id int, reply link.OriginMessage) {
	call, _ := p.calls.get(id)
	if !p.calls.delete(id) {
		return
	}
	if call.relayed != nil {
		call.relayed.end(reply)
	}
	if p.waiting.len() > 0 {
		p.sendWaiting(p.link.context)
	}
	p.send(reply)
	p.settle()
}

// answer: a hold's object is live for the first time since it was held: its `bound` answers the `hold`, past the window,
// in one message with every hold of this origin that binds for the first time in the same turn (a page's holds of
// objects live already, a publication waking several): queued now, sent at the end of the turn (a microtask).
func (p *providerSide) answer(h *hold) {
	if !p.answersScheduled {
		p.answersScheduled = true
		p.link.host.loop().Queue(p.sendAnswers)
	}
	p.answering.set(h, struct{}{})
}

// rebind: a hold's object is live again (after a reload's restart, a failure, an admission's change), or a relay marked
// its hold `rebind`: its `bound` goes now when a slot is free and nothing waits, else with the next free slot's
// rebindings.
func (p *providerSide) rebind(h *hold) {
	if p.free() {
		p.sendOwn(&link.BoundMessage{Holds: []link.BoundEntry{h.boundEntry(p.link.context)}})
		return
	}
	p.binding.set(h, struct{}{})
}

// unbind: a hold stopped waiting for a slot or for its turn's answers: it was forgotten.
func (p *providerSide) unbind(h *hold) {
	p.waiting.delete(h)
	p.binding.delete(h)
	p.answering.delete(h)
	// Nothing waits any more: no wait to record.
	if p.waiting.len() == 0 {
		p.waitingSince = time.Time{}
	}
}

// touched: a hold's members changed in the current batch; its flush sends or queues it.
func (p *providerSide) touched(h *hold) {
	if len(p.touchedHolds) == 0 {
		p.link.host.batch.Flushing(func(ctx context.Context) error {
			p.flush(ctx)
			return nil
		})
	}
	p.touchedHolds = append(p.touchedHolds, h)
}

// relayedOver is the entries whose holds this origin relayed over from, in one pass: the same slice (all true) when all
// are, else a copy made at the first one that is not.
func relayedOver[E any](p *providerSide, entries []E, holdOf func(entry E) int, from *hostLink) (kept []E, all bool) {
	var narrowed []E
	copied := false
	for index, entry := range entries {
		relayed := p.relayedHold(holdOf(entry), from) != nil
		switch {
		case copied:
			if relayed {
				narrowed = append(narrowed, entry)
			}
		case !relayed:
			narrowed = append(make([]E, 0, len(entries)), entries[:index]...)
			copied = true
		}
	}
	if !copied {
		return entries, true
	}
	return narrowed, false
}

// relayedHold is the hold id of this origin when it is relayed over from; nil otherwise.
func (p *providerSide) relayedHold(id int, from *hostLink) *relayedHold {
	entry, found := p.entries.get(id)
	if !found {
		return nil
	}
	relayed, isRelayed := entry.(*relayedHold)
	if !isRelayed || !relayed.heldOn(from) {
		return nil
	}
	return relayed
}

// hold handles a hold message: a protocol error for a live id or compressed params (params are never compressed),
// otherwise admitted (hold.start, placed once the host published). Its activation chain is kept only from a trusted link
// (Q5); its decoded limit is the link's, or the smaller one a parent stamped (Q2), and travels with it when it is
// relayed.
func (p *providerSide) hold(message *link.HoldMessage) error {
	if _, live := p.entries.get(message.Hold); live {
		return fmt.Errorf("hold %d: the id is in use", message.Hold)
	}
	if _, deflated := message.Params.(*link.DeflatedPart); deflated {
		return fmt.Errorf("hold %d: compressed params", message.Hold)
	}
	l := p.link
	// Whom it acts for is decided here once (callerOf), never passed on: a relay names it only on a route link.
	request := holdRequest{
		Type: message.Type, Version: message.Version, Fingerprint: message.Fingerprint, Params: message.Params,
		Address: message.Address, Trace: message.Trace, TraceOrder: message.TraceOrder, Rebind: message.Rebind,
	}
	if message.Chain != nil && l.trusted {
		request.Chain = message.Chain
	}
	limit := l.limits.Decoded
	if l.role == linkRoleParent && message.Limit.Ok {
		limit = math.Min(limit, float64(message.Limit.Value))
	}
	if !math.IsInf(limit, 1) {
		// A part's size is a whole byte count, so `size > limit` holds for exactly the same sizes against floor(limit); a limit past 2^53 bytes exceeds every part.
		//portlint:allow numbers the wire limit is an integer in Go's Request (link Optional[int]); floor(limit) capped at Number.MAX_SAFE_INTEGER rejects the same sizes as Pi's float limit (provider.ts:331-335, link/part.go `float64(size) > limits.Decoded`)
		request.Limit = link.Some(int(math.Min(math.Floor(limit), 1<<53-1)))
	}
	limits := l.limits
	if limit != l.limits.Decoded {
		limits = link.Limits{Part: l.limits.Part, Decoded: limit}
	}
	follows := link.NoFollowSet
	if message.Follows != nil {
		follows = *message.Follows
	}
	h := newHold(message.Hold, p, p.callerOf(message), limits, follows)
	p.entries.set(message.Hold, h)
	h.start(request)
	return nil
}

// callerOf is whom a hold acts for: on a parent link the hold's own principal and incarnation when it names them,
// everywhere else the link's principal, the peer's incarnation, and its admitted origin (a child cannot claim to be
// someone else). The admitted origin is never sent: a hold relayed here from another host has none.
func (p *providerSide) callerOf(message *link.HoldMessage) *caller {
	l := p.link
	if l.role != linkRoleParent {
		if p.linkCaller == nil {
			p.linkCaller = &caller{principal: l.principal, incarnation: l.peer(), admittedOrigin: l.admittedOrigin}
		}
		return p.linkCaller
	}
	// The message schema checked a principal's shape on an untrusted link; a trusted parent is believed.
	from := &caller{principal: message.Principal, incarnation: message.Incarnation}
	if from.principal == nil {
		from.principal = l.principal
	}
	if from.incarnation == "" {
		from.incarnation = l.peer()
	}
	return from
}

// release handles a `release`: the hold is forgotten and released. A relayed one is released upstream first: forgetting it
// frees its forwarded calls' slots in the upstream window, and a call of another hold that takes one must reach the
// upstream after this release, which ends the forwarded ones there (else the upstream counts one call too many).
func (p *providerSide) release(id int) {
	entry, found := p.entries.get(id)
	if !found {
		return
	}
	if relayed, isRelayed := entry.(*relayedHold); isRelayed {
		relayed.release()
		p.forget(entry, nil)
		return
	}
	p.forget(entry, nil)
	entry.(*hold).release()
}

// call handles a call: one on a hold this side does not know is ignored (Q1), more than this side's N at once and
// compressed arguments from a child (clients never compress) are protocol errors. On a relayed hold it is forwarded, its
// arguments checked against this link's part limit first (the bytes are here). On a served hold that is not bound yet
// it is refused `not_ready`; its method is an index into the bound variant (one outside it is a protocol error) and its
// arguments are opened and parsed here within the hold's limits (past one the call fails `too_large/part`; a malformed
// part is a protocol error), absent ones `null`. Arguments this host must inflate asynchronously are inflated first,
// then the call is handled again.
func (p *providerSide) call(message *link.CallMessage) (*link.Handling, error) {
	if _, used := p.calls.get(message.Call); used {
		return nil, fmt.Errorf("call %d: the id is in use", message.Call)
	}
	entry, found := p.entries.get(message.Hold)
	if !found {
		return nil, nil
	}
	// No window announced (a trusted link): no count closes the link (decision "Call windows only for untrusted links").
	if p.limit != 0 && p.calls.len() >= p.limit {
		return nil, fmt.Errorf("call %d: more than %d calls", message.Call, p.limit)
	}
	part := message.Args
	if _, deflated := part.(*link.DeflatedPart); deflated && p.link.role == linkRoleChild {
		return nil, fmt.Errorf("call %d: compressed arguments from a child", message.Call)
	}
	if relayed, isRelayed := entry.(*relayedHold); isRelayed {
		if part != nil {
			if err := link.Oversized(part, p.link.limits.Part); err != nil {
				p.refuse(message.Call, err)
				return nil, nil
			}
		}
		relayedCall := newRelayedCall(relayed, message)
		p.calls.set(message.Call, &runningCall{hold: relayed, relayed: relayedCall})
		// Registered first: a hold without an upstream link answers at once.
		relayed.submit(relayedCall)
		return nil, nil
	}
	served := entry.(*hold)
	if !served.callable() {
		p.refuse(message.Call, served.refusal())
		return nil, nil
	}
	name, resultBytes, err := served.method(message.Method)
	if err != nil {
		return nil, err
	}
	if deflated, inflates := p.link.inflates(part, served.limits); inflates {
		handling := p.link.inflate([]inflatePart{{part: deflated, limit: served.limits.Decoded}}, func() error {
			_, err := p.call(message)
			return err
		})
		return handling, nil
	}
	var args any
	if part != nil {
		json, err := p.link.openPart(part, served.limits, p.link.context)
		if err != nil {
			if tooLarge, ok := data.IsChordErrorCode(err, data.CodeTooLarge); ok {
				p.refuse(message.Call, tooLarge)
				return nil, nil
			}
			return nil, err
		}
		if args, err = link.ParsePayload(json, message.Segments); err != nil {
			return nil, err
		}
	}
	// Old work of another host's reload (`call.old`), honoured only from a trusted link (decision "Reload restarts every
	// affected object"): it runs on open old attempts here, and counts as this host's old work while it runs.
	scope := p.link.context
	old := message.Old && p.link.trusted
	if old {
		scope = asRemoteOldWork(scope)
		p.link.host.oldWork.open()
	}
	servedCall := newServedCall(served, resultBytes, scope)
	p.calls.set(message.Call, &runningCall{hold: served, served: servedCall})
	// The caller's span over the link: its carrier with this host's adapter (absent or unknown: the adapter's root), the no-op
	// parent without one. It is the call's parent, not its scope: the handler's ctx stays the link's (Pi's `call(method, args,
	// parent, context)`), so an untraced type's handler records nothing.
	parent := telemetry.NoopTelemetryContext
	if extracted := chordtelemetry.ParentOf(message.Trace, p.link.host.telemetry); !chordtelemetry.Untraced(extracted) {
		parent = chordtelemetry.AsSpan(extracted)
	}
	p.run(message.Call, servedCall, name, args, parent, old)
	return nil, nil
}

// run starts a call's handler, in this section and so in message order (Pi's `#run` starts it synchronously), and sends its
// result (absent when nil) or error when it settled, unless it was aborted, released or gone meanwhile. A result that
// cannot be encoded is sent as its error. Nobody waits for it: the reaction is a microtask of the host's loop.
func (p *providerSide) run(id int, call *servedCall, method string, args any, parent telemetry.TelemetrySpan, old bool) {
	result := call.hold.call(method, args, call, parent)
	result.then(p.link.host.loop(), func(value any, err error) {
		if old {
			p.link.host.oldWork.close()
		}
		var reply link.OriginMessage
		if err != nil {
			reply = &link.ErrorMessage{Call: id, Error: link.WireErrorOf(err)}
		} else if value == nil {
			reply = &link.ResultMessage{Call: id}
		} else if encoded, encodeErr := p.result(id, value, call.bytes); encodeErr != nil {
			reply = &link.ErrorMessage{Call: id, Error: link.WireErrorOf(encodeErr)}
		} else {
			reply = encoded
		}
		p.reply(id, reply)
	})
}

// refuse answers call id with err before it was admitted: it took no slot.
func (p *providerSide) refuse(id int, err error) {
	p.send(&link.ErrorMessage{Call: id, Error: link.WireErrorOf(err)})
}

func (p *providerSide) abort(id int) {
	call, found := p.calls.get(id)
	if !found {
		return
	}
	p.calls.delete(id)
	if call.relayed != nil {
		// A call still waiting for its upstream window leaves it unsent; one forwarded is aborted upstream, then frees its
		// slot (the upstream counts it until the abort).
		if call.relayed.unqueue() {
			return
		}
		call.relayed.hold.abort(id)
		call.relayed.end(nil)
		return
	}
	call.served.abort(data.NewChordError(data.ChordErrorInit{Code: data.CodeAborted, Message: fmt.Sprintf("call %d: aborted by its caller", id)}, nil))
}

// ack answers the oldest message in flight: this host's own frees a slot, a relayed one is acknowledged to its upstream
// link (closed meanwhile: nothing to do). An ack crossing nothing in flight is ignored.
func (p *providerSide) ack() {
	if len(p.sent) == 0 {
		return
	}
	sender := p.sent[0]
	p.sent[0] = nil
	p.sent = p.sent[1:]
	if sender == nil {
		p.inFlight--
		p.ownAcked++
		for h := range p.fenced_ {
			if h.acknowledged() {
				delete(p.fenced_, h)
			}
		}
		p.slotFreed()
		return
	}
	if sender.bound {
		// The holds it bound, then one pass over the calls (never one per hold): theirs still waiting for the upstream
		// window are rejected.
		rebound := map[*relayedHold]struct{}{}
		for _, id := range sender.holds {
			if entry := p.relayedHold(id, sender.from); entry != nil {
				rebound[entry] = struct{}{}
			}
		}
		if len(rebound) > 0 {
			p.rejectQueued(rebound, func(h *relayedHold) *data.ChordError {
				return data.NewChordError(data.ChordErrorInit{Code: data.CodeUnavailable, Message: fmt.Sprintf("hold %d: rebound", h.id)}, nil)
			})
		}
	}
	// A relayed message implies the relay's number.
	sender.from.send(&link.AckMessage{Origin: link.Some(p.relay.origin)})
}

// eventAck: an event `ack`: its consumer consumed count more `event` messages of this origin, the first tickets: this
// host's own free slots of its event window, a relayed one is returned to its upstream link (summed per link into one
// ack; a link closed meanwhile takes nothing). Separate from the state window and its fence.
func (p *providerSide) eventAck(count int) {
	var returned orderedTable[*hostLink, int]
	for range count {
		if len(p.tickets) == 0 {
			break
		}
		ticket := p.tickets[0]
		p.tickets[0] = nil
		p.tickets = p.tickets[1:]
		if ticket == nil {
			p.eventsInFlight--
			continue
		}
		sum, _ := returned.get(ticket)
		returned.set(ticket, sum+1)
	}
	// A relayed ticket implies the relay's number.
	for _, upstream := range returned.keys() {
		events, _ := returned.get(upstream)
		upstream.send(&link.AckMessage{Origin: link.Some(p.relay.origin), Events: link.Some(events)})
	}
}

// nextOwn is the number the next of this host's own `bound` and `state` messages gets (counted from 1).
func (p *providerSide) nextOwn() int { return p.ownSent + 1 }

// fenced: h has a binding fence its consumer has not acknowledged (a rebinding's `bound` is about to go out): the `ack`s of
// this host's own messages tell it until none is left.
func (p *providerSide) fenced(h *hold) {
	if p.fenced_ == nil {
		p.fenced_ = map[*hold]struct{}{}
	}
	p.fenced_[h] = struct{}{}
}

// acknowledged is whether its consumer acknowledged this host's own message number own, so applied it: a call it sent after
// that arrives after the `ack` (one direction keeps its order).
func (p *providerSide) acknowledged(own int) bool { return p.ownAcked >= own }

// flush is the end of a batch: while a slot is free and nothing waits, one `state` message with an entry per touched
// hold; otherwise each touched hold's ops join its pending queues until a slot frees.
func (p *providerSide) flush(ctx context.Context) {
	holds := p.touchedHolds
	// The side closed during the batch: nothing is sent.
	if len(holds) == 0 {
		return
	}
	p.touchedHolds = nil
	if p.free() {
		// A hold touched in this batch may have left its binding since (a reload unbound it).
		var entries []link.StateEntry
		for _, h := range holds {
			if h.bound() {
				entries = append(entries, h.entry(ctx))
			}
		}
		if len(entries) > 0 {
			p.sendOwn(&link.StateMessage{Holds: entries})
		}
		return
	}
	// A bound hold never waits for its binding.
	for _, h := range holds {
		if !h.bound() {
			continue
		}
		h.queue()
		p.waiting.set(h, struct{}{})
		if p.waitingSince.IsZero() {
			p.waitingSince = time.Now()
		}
	}
}

// free reports whether this host's next message goes out now: a slot is free and nothing waits for one.
func (p *providerSide) free() bool {
	return p.binding.len() == 0 && p.waiting.len() == 0 && p.inFlight < providerWindow
}

// slotFreed: a slot may be free: while there is room, the waiting state goes out as one message and the waiting bindings
// as one `bound`, taking turns when both wait (state first), so neither a hold that keeps changing nor a stream of new
// holds starves the other.
func (p *providerSide) slotFreed() {
	ctx := p.link.context
	for p.inFlight < providerWindow {
		switch {
		case p.binding.len() > 0 && (p.waiting.len() == 0 || p.bindingTurn):
			holds := p.binding.keys()
			p.binding.clear()
			p.bindingTurn = false
			// Every snapshot in one synchronous step: the binding shows all of them at one moment.
			entries := make([]link.BoundEntry, len(holds))
			for index, h := range holds {
				entries[index] = h.boundEntry(ctx)
			}
			p.sendOwn(&link.BoundMessage{Holds: entries})
		case p.waiting.len() > 0:
			p.sendWaiting(ctx)
		default:
			return
		}
	}
}

// sendWaiting sends the waiting state as one `state` message, taking a slot: a freed one, or one past the window before an
// answer. Waiting bindings take the next slot.
func (p *providerSide) sendWaiting(ctx context.Context) {
	holds := p.waiting.keys()
	p.waiting.clear()
	p.waited()
	p.bindingTurn = p.binding.len() > 0
	entries := make([]link.StateEntry, 0, len(holds))
	for _, h := range holds {
		entry := h.pendingEntry(ctx)
		if len(entry.Members) > 0 || len(entry.Failed) > 0 || len(entry.Retired) > 0 {
			entries = append(entries, entry)
		}
	}
	if len(entries) > 0 {
		p.sendOwn(&link.StateMessage{Holds: entries})
	}
}

// sendAnswers sends the turn's first bindings as one `bound`, past the window (answers: each hold's first), after the
// waiting state, its snapshots taken in one synchronous step; none when every hold left meanwhile (released, unbound) or
// the side closed.
func (p *providerSide) sendAnswers() {
	p.answersScheduled = false
	if p.answering.len() == 0 {
		return
	}
	ctx := p.link.context
	// Every change committed before the snapshots reaches the consumer first, as before a call's answer: else a hold
	// bound now would show a commit whose ops for another hold still wait (one commit torn across holds).
	if p.waiting.len() > 0 {
		p.sendWaiting(ctx)
	}
	holds := p.answering.keys()
	p.answering.clear()
	entries := make([]link.BoundEntry, len(holds))
	for index, h := range holds {
		entries[index] = h.boundEntry(ctx)
	}
	p.sendOwn(&link.BoundMessage{Holds: entries})
}

// waited: the waiting state went out (or its holds left): how long it waited for its slot is recorded.
func (p *providerSide) waited() {
	if p.waitingSince.IsZero() {
		return
	}
	p.link.host.metrics.Histogram("chord.backpressure.wait").Record(float64(time.Since(p.waitingSince))/float64(time.Millisecond), nil, nil)
	p.waitingSince = time.Time{}
}

// result is a call's result message, its part deflated above the threshold when this host compresses; with byte segments
// when its method's result schema has a `bytes()` leaf. Results are not validated: they are the provider's.
func (p *providerSide) result(id int, result any, bytes bool) (*link.ResultMessage, error) {
	payload, err := link.PayloadPart(result, bytes)
	if err != nil {
		return nil, err
	}
	value := p.link.part(payload.Json, p.link.context)
	return &link.ResultMessage{Call: id, Value: value, Segments: payload.Segments}, nil
}

// sendOwn sends one of this host's own `bound` or `state` messages, taking a slot.
func (p *providerSide) sendOwn(message link.OriginMessage) {
	p.inFlight++
	p.ownSent++
	p.sent = append(p.sent, nil)
	if _, ok := message.(*link.StateMessage); ok {
		p.link.host.metrics.Counter("chord.link.state_messages").Add(1, nil)
	}
	p.send(message)
}

// queueEvent is an event flush's entry for served hold hold's event member member (an index into its bound variant's).
// While this host's event window is full for this origin it is dropped as visited (counted), before anything is encoded:
// nothing waits for a slow consumer, and no value is encoded only to be dropped (the window cannot change during a flush:
// acks arrive in other turns, and this side sends one message per flush). Otherwise it is queued for this flush's message
// of this origin, its value encoded once for every hold and link of the host (part).
func (p *providerSide) queueEvent(hold, member int, entry *eventEntry, flush *eventFlush) {
	host := p.link.host
	if p.eventsInFlight >= host.eventWindow {
		host.metrics.Counter("chord.events.dropped").Add(1, telemetry.SpanAttributes{telemetry.Attr("reason", "window")})
		return
	}
	if len(p.events) == 0 {
		flush.sending(p)
	}
	if entry.part == nil {
		text, err := link.JsonPart(entry.value)
		if err != nil {
			panic(err)
		}
		entry.part = p.link.part(string(text), p.link.context)
		host.metrics.Counter("chord.events.encodes").Add(1, nil)
	}
	p.events = append(p.events, link.WireEvent{Hold: hold, Member: member, At: int(entry.at), Value: entry.part})
}

// sendEvents: the event flush visited every entry: this origin's admitted entries go as one `event` message, taking a
// slot.
func (p *providerSide) sendEvents() {
	events := p.events
	p.events = nil
	// The side closed during the flush.
	if len(events) == 0 {
		return
	}
	p.eventsInFlight++
	p.tickets = append(p.tickets, nil)
	p.link.host.metrics.Counter("chord.events.sent").Add(float64(len(events)), nil)
	p.send(&link.EventMessage{Events: events})
}

// orderedTableNode is one entry of an orderedTable; removed when deleted.
type orderedTableNode[K comparable, V any] struct {
	key     K
	value   V
	removed bool
}

// orderedTable is the Go form of a JavaScript Map (or Set, with an empty value) whose entries keep their insertion order;
// a re-set keeps the place. Pi's iterations over it either take a snapshot or only delete what they visit, so only
// snapshots (keys, values) are offered. The zero value is empty.
type orderedTable[K comparable, V any] struct {
	nodes []*orderedTableNode[K, V]
	index map[K]*orderedTableNode[K, V]
}

func (t *orderedTable[K, V]) len() int { return len(t.index) }

func (t *orderedTable[K, V]) get(key K) (V, bool) {
	node, found := t.index[key]
	if !found {
		var zero V
		return zero, false
	}
	return node.value, true
}

func (t *orderedTable[K, V]) set(key K, value V) {
	if node, found := t.index[key]; found {
		node.value = value
		return
	}
	if t.index == nil {
		t.index = map[K]*orderedTableNode[K, V]{}
	}
	node := &orderedTableNode[K, V]{key: key, value: value}
	t.nodes = append(t.nodes, node)
	t.index[key] = node
}

// delete removes key and reports whether it was there.
func (t *orderedTable[K, V]) delete(key K) bool {
	node, found := t.index[key]
	if !found {
		return false
	}
	node.removed = true
	delete(t.index, key)
	// A removed node stays in the list until the next compaction: it must keep neither the key nor the value alive.
	var zeroKey K
	var zeroValue V
	node.key, node.value = zeroKey, zeroValue
	if len(t.nodes) >= 2*len(t.index)+16 {
		live := make([]*orderedTableNode[K, V], 0, len(t.index))
		for _, each := range t.nodes {
			if !each.removed {
				live = append(live, each)
			}
		}
		t.nodes = live
	}
	return true
}

func (t *orderedTable[K, V]) clear() {
	t.nodes = nil
	clear(t.index)
}

// keys is the keys as they are now, in order.
func (t *orderedTable[K, V]) keys() []K {
	keys := make([]K, 0, len(t.index))
	for _, node := range t.nodes {
		if !node.removed {
			keys = append(keys, node.key)
		}
	}
	return keys
}

// values is the values as they are now, in order.
func (t *orderedTable[K, V]) values() []V {
	values := make([]V, 0, len(t.index))
	for _, node := range t.nodes {
		if !node.removed {
			values = append(values, node.value)
		}
	}
	return values
}
