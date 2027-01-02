package subprocess

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"math/rand/v2"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	sdkjson "github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

// The subprocess wire is a state machine on top of a shared physical socket:
// an admission reserves one never-reused route, frames on that route are
// delivered once and in order, EOF retires only that route, a malformed frame
// fails only its route, cancellation abandons a request without letting its
// late response reach a later request, and the eight event-argument slots are
// shared by every admission of one process without evicting a live occupant.
// These traces drive that machine through randomized operation sequences and
// check the model invariants after every step.

const pbtSubprocessTraces = 300

// ---------------------------------------------------------------------------
// Cell frame mux: routes, EOF retirement, malformed frames, detach, split
// writes, broadcast-free delivery and observer order.
// ---------------------------------------------------------------------------

type pbtObservedFrame struct {
	name string
	id   string
}

type pbtHostWireFrame struct {
	route   uint32
	payload []byte
}

type pbtMuxStream struct {
	s        *cellStream
	name     string
	group    uint32
	expected []string
}

type pbtCellMuxTrace struct {
	t          *testing.T
	rng        *rand.Rand
	ctx        context.Context
	m          *cellSocket
	h          *Host
	peer       net.Conn
	obs        chan pbtObservedFrame
	hostFrames chan pbtHostWireFrame
	live       map[uint32]*pbtMuxStream
	byName     map[string]*pbtMuxStream
	retired    map[uint32]bool
	groups     []*cellGroup
	nextRoute  uint32
	seq        uint64
}

func TestSubprocessStateMachinePBT(t *testing.T) {
	for trace := range pbtSubprocessTraces {
		seed := uint64(trace) + 1
		rng := rand.New(rand.NewPCG(seed, seed*0x9e3779b97f4a7c15+7))
		component := trace % 3
		name := fmt.Sprintf("trace-%03d", trace)
		switch component {
		case 0:
			name += "-cell-mux"
		case 1:
			name += "-event-refs"
		case 2:
			name += "-conn-mux"
		}
		t.Run(name, func(t *testing.T) {
			switch component {
			case 0:
				runPBTSubprocessCellMux(t, rng, trace)
			case 1:
				runPBTSubprocessEventRefs(t, rng, trace)
			case 2:
				runPBTSubprocessConnMux(t, rng, trace)
			}
		})
	}
}

func runPBTSubprocessCellMux(t *testing.T, rng *rand.Rand, trace int) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	m := new(cellSocket)
	h := new(Host)
	obs := make(chan pbtObservedFrame, 256)
	h.SetInboundObserver(func(name string, env *Envelope) {
		obs <- pbtObservedFrame{name: name, id: env.ID}
	})
	wire, peer := net.Pipe()
	defer func() {
		_ = peer.Close()
		_ = wire.Close()
	}()
	if err := peer.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	m.start(wire, ctx.Done())
	hostFrames := make(chan pbtHostWireFrame, 256)
	go func() {
		for {
			var header [8]byte
			if _, err := io.ReadFull(peer, header[:]); err != nil {
				return
			}
			size := binary.BigEndian.Uint32(header[:4])
			route := binary.BigEndian.Uint32(header[4:])
			if size < 4 {
				return
			}
			var payload []byte
			if size > 4 {
				payload = make([]byte, size-4)
				if _, err := io.ReadFull(peer, payload); err != nil {
					return
				}
			}
			hostFrames <- pbtHostWireFrame{route: route, payload: payload}
		}
	}()
	tr := &pbtCellMuxTrace{
		t: t, rng: rng, ctx: ctx, m: m, h: h, peer: peer, obs: obs, hostFrames: hostFrames,
		live: make(map[uint32]*pbtMuxStream), byName: make(map[string]*pbtMuxStream),
		retired: make(map[uint32]bool),
	}
	tr.admit("seed-a", tr.newGroup())
	tr.admit("seed-b", tr.newGroup())
	steps := 8 + rng.IntN(4)
	for step := range steps {
		tr.step(step)
	}
	tr.finish()
	_ = trace
}

func (tr *pbtCellMuxTrace) newGroup() *cellGroup {
	g := new(cellGroup)
	tr.groups = append(tr.groups, g)
	return g
}

func (tr *pbtCellMuxTrace) admit(name string, group *cellGroup) *pbtMuxStream {
	tr.t.Helper()
	me := &managedExt{config: ExtConfig{Name: name}, packedProcess: new(packedProcessState)}
	s, err := tr.m.reserve(tr.h, me, group)
	if err != nil {
		tr.t.Fatalf("reserve %s: %v", name, err)
	}
	tr.nextRoute++
	if s.id != tr.nextRoute {
		tr.t.Fatalf("route = %d, want %d (routes are never reused)", s.id, tr.nextRoute)
	}
	if s.id > cellIDMask {
		tr.t.Fatalf("route %d exceeds mask", s.id)
	}
	if group.id == 0 {
		group.id = s.id
	}
	if s.group != group {
		tr.t.Fatalf("stream group mismatch")
	}
	model := &pbtMuxStream{s: s, name: name, group: group.id}
	tr.live[s.id] = model
	tr.byName[name] = model
	return model
}

func (tr *pbtCellMuxTrace) pickLive() *pbtMuxStream {
	if len(tr.live) == 0 {
		return nil
	}
	list := make([]*pbtMuxStream, 0, len(tr.live))
	for _, s := range tr.live {
		list = append(list, s)
	}
	// Map order is random; sort by route so the RNG chooses reproducibly.
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && list[j].s.id < list[j-1].s.id; j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
	return list[tr.rng.IntN(len(list))]
}

func (tr *pbtCellMuxTrace) newID() string {
	tr.seq++
	return fmt.Sprintf("pbt-%d", tr.seq)
}

func (tr *pbtCellMuxTrace) expectObserved(ms *pbtMuxStream, id string) {
	tr.t.Helper()
	select {
	case got := <-tr.obs:
		if got.name != ms.name || got.id != id {
			tr.t.Fatalf("observed %s:%s, want %s:%s", got.name, got.id, ms.name, id)
		}
	case <-tr.ctx.Done():
		tr.t.Fatalf("timed out waiting for observer %s:%s", ms.name, id)
	}
}

func (tr *pbtCellMuxTrace) waitHostFrame(route uint32, payload []byte) {
	tr.t.Helper()
	select {
	case got := <-tr.hostFrames:
		if got.route != route || !bytes.Equal(got.payload, payload) {
			tr.t.Fatalf("host frame route %d payload %q, want route %d payload %q", got.route, got.payload, route, payload)
		}
	case <-tr.ctx.Done():
		tr.t.Fatalf("timed out waiting for host frame route %d", route)
	}
}

func (tr *pbtCellMuxTrace) assertNoHostFrame() {
	tr.t.Helper()
	select {
	case got := <-tr.hostFrames:
		tr.t.Fatalf("unexpected host frame route %d payload %q", got.route, got.payload)
	default:
	}
}

func (tr *pbtCellMuxTrace) sendFrame(ms *pbtMuxStream, id string) {
	tr.t.Helper()
	payload := fmt.Sprintf(`{"type":"response","id":%q,"response":{}}`, id)
	if _, err := tr.peer.Write(cellTestFrame(ms.s.id, payload)); err != nil {
		tr.t.Fatalf("send frame route %d: %v", ms.s.id, err)
	}
	tr.expectObserved(ms, id)
	ms.expected = append(ms.expected, id)
	if len(ms.expected) >= 8 {
		tr.drainExpected(ms)
	}
}

func (tr *pbtCellMuxTrace) drainExpected(ms *pbtMuxStream) {
	tr.t.Helper()
	for len(ms.expected) > 0 {
		env, err := ms.s.receive(tr.ctx)
		if err != nil {
			tr.t.Fatalf("receive route %d: %v", ms.s.id, err)
		}
		want := ms.expected[0]
		ms.expected = ms.expected[1:]
		got := env.ID
		releaseResponse(env)
		if got != want {
			tr.t.Fatalf("route %d delivered %q, want %q", ms.s.id, got, want)
		}
	}
}

func (tr *pbtCellMuxTrace) retire(ms *pbtMuxStream, wantErr error, substr string) {
	tr.t.Helper()
	for {
		env, err := ms.s.receive(tr.ctx)
		if err != nil {
			if wantErr != nil && !errors.Is(err, wantErr) {
				tr.t.Fatalf("route %d error %v, want %v", ms.s.id, err, wantErr)
			}
			if substr != "" && !strings.Contains(err.Error(), substr) {
				tr.t.Fatalf("route %d error %q, want containing %q", ms.s.id, err, substr)
			}
			return
		}
		if len(ms.expected) == 0 {
			releaseResponse(env)
			tr.t.Fatalf("route %d delivered unexpected frame id %q", ms.s.id, env.ID)
		}
		want := ms.expected[0]
		ms.expected = ms.expected[1:]
		got := env.ID
		releaseResponse(env)
		if got != want {
			tr.t.Fatalf("route %d delivered %q, want %q", ms.s.id, got, want)
		}
	}
}

func (tr *pbtCellMuxTrace) remove(ms *pbtMuxStream) {
	delete(tr.live, ms.s.id)
	delete(tr.byName, ms.name)
	tr.retired[ms.s.id] = true
}

func (tr *pbtCellMuxTrace) step(step int) {
	if len(tr.live) == 0 {
		tr.admit(fmt.Sprintf("s-%d-%d", step, len(tr.byName)), tr.newGroup())
	}
	switch op := tr.rng.IntN(100); {
	case op < 20:
		tr.sendFrame(tr.pickLive(), tr.newID())
	case op < 30:
		ms := tr.pickLive()
		// Malformed JSON on a live route must fail only that route, after its
		// queued frames, and send its logical EOF once.
		bad := `{"type":"response","id":"` + strings.Repeat("x", 3+tr.rng.IntN(40)) + `":!}`
		if _, err := tr.peer.Write(cellTestFrame(ms.s.id, bad)); err != nil {
			tr.t.Fatalf("send malformed: %v", err)
		}
		tr.retire(ms, nil, "malformed JSON envelope")
		tr.remove(ms)
		ms.s.detach()
		tr.waitHostFrame(cellEOF|ms.s.id, nil)
		ms.s.detach()
		tr.assertNoHostFrame()
	case op < 40:
		ms := tr.pickLive()
		if _, err := tr.peer.Write(cellTestFrame(ms.s.id|cellEOF, "")); err != nil {
			tr.t.Fatalf("send EOF: %v", err)
		}
		tr.retire(ms, io.EOF, "")
		tr.remove(ms)
		// A second EOF for the same route is dropped by the reader.
		if _, err := tr.peer.Write(cellTestFrame(ms.s.id|cellEOF, "")); err != nil {
			tr.t.Fatalf("send duplicate EOF: %v", err)
		}
		if canary := tr.pickLive(); canary != nil {
			tr.sendFrame(canary, tr.newID())
		}
	case op < 50:
		ms := tr.pickLive()
		ms.s.detach()
		tr.waitHostFrame(cellEOF|ms.s.id, nil)
		ms.s.detach()
		tr.assertNoHostFrame()
		tr.remove(ms)
	case op < 60:
		// A frame for a retired route is drained without touching any live
		// route or a later admission that took a new route.
		var candidates []uint32
		for id := uint32(1); id <= tr.nextRoute; id++ {
			if _, ok := tr.live[id]; !ok {
				candidates = append(candidates, id)
			}
		}
		if len(candidates) == 0 {
			return
		}
		route := candidates[tr.rng.IntN(len(candidates))]
		ghost := `{"type":"response","id":"ghost","response":{}}`
		if _, err := tr.peer.Write(cellTestFrame(route, ghost)); err != nil {
			tr.t.Fatalf("send retired frame: %v", err)
		}
		canary := tr.pickLive()
		if canary == nil {
			canary = tr.admit(fmt.Sprintf("canary-%d", step), tr.newGroup())
		}
		tr.sendFrame(canary, tr.newID())
	case op < 70:
		ms := tr.pickLive()
		args, err := json.Marshal(map[string]any{
			"text":   strings.Repeat("a<&>\u2028\n", 1+tr.rng.IntN(16)),
			"nested": map[string]any{"args": 0},
			"n":      tr.rng.IntN(1000),
		})
		if err != nil {
			tr.t.Fatal(err)
		}
		id := tr.newID()
		env := &Envelope{Type: MsgRequest, ID: id, Request: &RequestPayload{Method: "event", Event: "turn_end", HandlerID: 1, Args: args}, encodedEvent: true}
		oracle, err := sdkjson.Marshal(env)
		if err != nil {
			tr.t.Fatal(err)
		}
		frame, err := encodeFrame(env)
		if err != nil {
			tr.t.Fatal(err)
		}
		if frame.argsAt == 0 {
			frame.release()
			tr.t.Fatalf("encodedEvent request did not take the split-frame path")
		}
		if got := frame.payload(); !bytes.Equal(got, oracle) {
			frame.release()
			tr.t.Fatalf("split payload differs from the SDK encoding: %d vs %d bytes", len(got), len(oracle))
		}
		if err := ms.s.writeFrame(ms.s.id, nil, frame, false); err != nil {
			frame.release()
			tr.t.Fatalf("split write: %v", err)
		}
		frame.release()
		tr.waitHostFrame(ms.s.id, oracle)
		var decoded Envelope
		if err := json.Unmarshal(oracle, &decoded); err != nil {
			tr.t.Fatalf("decode split frame: %v", err)
		}
		var wantArgs, gotArgs any
		if err := json.Unmarshal(args, &wantArgs); err != nil {
			tr.t.Fatal(err)
		}
		if err := json.Unmarshal(decoded.Request.Args, &gotArgs); err != nil {
			tr.t.Fatal(err)
		}
		if decoded.ID != id || decoded.Request.Event != "turn_end" || !reflect.DeepEqual(gotArgs, wantArgs) {
			tr.t.Fatalf("split frame decoded as %+v args=%s", decoded, decoded.Request.Args)
		}
	case op < 78:
		// A canceled receive consumes no queued frame and does not detach the
		// route; the next frame still arrives.
		ms := tr.pickLive()
		tr.drainExpected(ms)
		canceled, cancel := context.WithCancel(tr.ctx)
		cancel()
		if _, err := ms.s.receive(canceled); !errors.Is(err, context.Canceled) {
			tr.t.Fatalf("receive with canceled context: %v", err)
		}
		tr.sendFrame(ms, tr.newID())
	default:
		if len(tr.live) < 5 {
			var group *cellGroup
			if len(tr.groups) == 0 || tr.rng.IntN(3) == 0 {
				group = tr.newGroup()
			} else {
				group = tr.groups[tr.rng.IntN(len(tr.groups))]
			}
			tr.admit(fmt.Sprintf("s-%d-%d", step, len(tr.byName)), group)
		}
	}
}

func (tr *pbtCellMuxTrace) finish() {
	tr.t.Helper()
	// Drain what is queued, then confirm no live route has an extra frame and
	// every previously observed route still exists in the live model.
	for _, ms := range tr.live {
		tr.drainExpected(ms)
		ms.s.backlogMu.Lock()
		backlog := len(ms.s.backlog)
		ms.s.backlogMu.Unlock()
		if backlog != 0 || len(ms.s.inbox) != 0 {
			tr.t.Fatalf("route %d has unconsumed frames: inbox=%d backlog=%d", ms.s.id, len(ms.s.inbox), backlog)
		}
	}
	select {
	case got := <-tr.obs:
		tr.t.Fatalf("unexpected observed frame %s:%s", got.name, got.id)
	default:
	}
	tr.assertNoHostFrame()
}

// ---------------------------------------------------------------------------
// Shared event-argument slots: eight slots owned by the process, reserved and
// freed across admissions, with a generation that keeps stale references from
// matching a later occupant.
// ---------------------------------------------------------------------------

type pbtHeldRef struct {
	ref    uint64
	slot   int
	stream *cellStream
	group  uint32
}

func runPBTSubprocessEventRefs(t *testing.T, rng *rand.Rand, trace int) {
	m := new(cellSocket)
	h := new(Host)
	var allStreams []*cellStream
	var owners []*Conn
	type groupModel struct {
		group   *cellGroup
		streams []*cellStream
	}
	var groups []*groupModel
	for range 3 {
		g := new(cellGroup)
		gm := &groupModel{group: g}
		for range 2 {
			me := &managedExt{config: ExtConfig{Name: "refs"}, packedProcess: new(packedProcessState)}
			s, err := m.reserve(h, me, g)
			if err != nil {
				t.Fatalf("reserve: %v", err)
			}
			gm.streams = append(gm.streams, s)
			allStreams = append(allStreams, s)
			owners = append(owners, s.owner)
		}
		groups = append(groups, gm)
	}
	held := make(map[uint64]pbtHeldRef)
	seen := make(map[uint64]bool)
	closedOwners := make(map[*Conn]bool)
	var mask uint8
	var gen uint64
	checkMux := func() {
		t.Helper()
		m.mu.Lock()
		gotMask, gotGen := m.eventSlots, m.eventGeneration
		m.mu.Unlock()
		if gotMask != mask || gotGen != gen {
			t.Fatalf("trace %d: mux event slots = %#x gen %d, model = %#x gen %d", trace, gotMask, gotGen, mask, gen)
		}
	}
	drainReleases := func() []uint64 {
		var refs []uint64
		for _, owner := range owners {
			for {
				select {
				case fr := <-owner.outCh:
					if fr.frame == nil {
						t.Fatalf("unexpected outbound frame without an encoded payload")
					}
					payload := bytes.Clone(fr.frame.payload())
					fr.frame.release()
					var env Envelope
					if err := json.Unmarshal(payload, &env); err != nil {
						t.Fatalf("release payload: %v", err)
					}
					if env.Type != MsgNotify || env.Notify == nil || env.Notify.Method != "args_release" {
						t.Fatalf("release frame = %s", payload)
					}
					var args struct {
						Ref uint64 `json:"ref"`
					}
					if err := json.Unmarshal(env.Notify.Args, &args); err != nil {
						t.Fatalf("release args: %v", err)
					}
					refs = append(refs, args.Ref)
				default:
					goto nextOwner
				}
			}
		nextOwner:
		}
		return refs
	}
	reserve := func(s *cellStream) (uint64, bool) {
		t.Helper()
		free := ^mask
		if free == 0 {
			ref, ok := s.reserveEventRef()
			if ok || ref != 0 {
				t.Fatalf("trace %d: reserve past capacity returned %d,%v", trace, ref, ok)
			}
			checkMux()
			return 0, false
		}
		slot := bits.TrailingZeros8(free)
		gen = uint64(uint32(gen) + maxCellEventArgsRefs)
		if gen == 0 {
			gen = maxCellEventArgsRefs
		}
		want := gen | ((uint64(slot) ^ uint64(s.group.id)) % maxCellEventArgsRefs)
		before := make(map[uint64]uint64, len(held))
		for ref, entry := range held {
			before[ref] = entry.ref
		}
		ref, ok := s.reserveEventRef()
		if !ok {
			t.Fatalf("trace %d: reserve failed with slot %d free", trace, slot)
		}
		if ref != want {
			t.Fatalf("trace %d: ref = %d, want %d (gen %d slot %d group %d)", trace, ref, want, gen, slot, s.group.id)
		}
		if seen[ref] {
			t.Fatalf("trace %d: event ref %d reused", trace, ref)
		}
		seen[ref] = true
		if gotSlot := int((ref ^ uint64(s.group.id)) % maxCellEventArgsRefs); gotSlot != slot {
			t.Fatalf("trace %d: ref %d maps to slot %d, want %d", trace, ref, gotSlot, slot)
		}
		if _, dup := held[ref]; dup {
			t.Fatalf("trace %d: ref %d already held", trace, ref)
		}
		for other := range held {
			if _, still := before[other]; !still {
				t.Fatalf("trace %d: reserve evicted held ref %d", trace, other)
			}
		}
		mask |= 1 << slot
		held[ref] = pbtHeldRef{ref: ref, slot: slot, stream: s, group: s.group.id}
		checkMux()
		return ref, true
	}
	free := func(entry pbtHeldRef, release bool) {
		t.Helper()
		// Any member of the owning admission may free the slot: the group id,
		// not the member, names the low bits of the reference.
		var siblings []*cellStream
		for _, gm := range groups {
			if gm.group.id == entry.group {
				siblings = gm.streams
				break
			}
		}
		var s *cellStream
		if len(siblings) == 0 {
			s = entry.stream
		} else {
			s = siblings[rng.IntN(len(siblings))]
		}
		beforeOthers := make(map[uint64]pbtHeldRef, len(held))
		for ref, other := range held {
			if ref != entry.ref {
				beforeOthers[ref] = other
			}
		}
		if release {
			s.releaseEventRef(entry.ref)
			refs := drainReleases()
			expectSend := closedOwners[s.owner]
			if expectSend {
				if len(refs) != 0 {
					t.Fatalf("trace %d: closed owner sent release %v", trace, refs)
				}
			} else if len(refs) != 1 || refs[0] != entry.ref {
				t.Fatalf("trace %d: release sent %v, want [%d]", trace, refs, entry.ref)
			}
		} else {
			s.freeEventRef(entry.ref)
			if refs := drainReleases(); len(refs) != 0 {
				t.Fatalf("trace %d: free sent releases %v", trace, refs)
			}
		}
		delete(held, entry.ref)
		mask &^= 1 << entry.slot
		for ref, other := range beforeOthers {
			got, ok := held[ref]
			if !ok || got != other {
				t.Fatalf("trace %d: freeing %d disturbed held ref %d", trace, entry.ref, ref)
			}
		}
		checkMux()
	}
	pickStream := func() *cellStream { return allStreams[rng.IntN(len(allStreams))] }
	pickHeld := func() (pbtHeldRef, bool) {
		if len(held) == 0 {
			return pbtHeldRef{}, false
		}
		refs := make([]uint64, 0, len(held))
		for ref := range held {
			refs = append(refs, ref)
		}
		for i := 1; i < len(refs); i++ {
			for j := i; j > 0 && refs[j] < refs[j-1]; j-- {
				refs[j], refs[j-1] = refs[j-1], refs[j]
			}
		}
		return held[refs[rng.IntN(len(refs))]], true
	}
	// Fill all eight slots across the admissions, then prove a ninth fails.
	for range maxCellEventArgsRefs {
		reserve(pickStream())
	}
	if ref, ok := pickStream().reserveEventRef(); ok || ref != 0 {
		t.Fatalf("trace %d: ninth event ref accepted: %d", trace, ref)
	}
	// Free from two different admissions and refill: the slot is reusable by
	// any admission with a newer generation, never equal to the old ref.
	var freed []uint64
	for range 2 {
		entry, ok := pickHeld()
		if !ok {
			t.Fatalf("trace %d: no held ref to free", trace)
		}
		freed = append(freed, entry.ref)
		free(entry, rng.IntN(2) == 0)
	}
	for range 2 {
		ref, ok := reserve(pickStream())
		if !ok {
			t.Fatalf("trace %d: reserve after free failed", trace)
		}
		for _, old := range freed {
			if ref == old {
				t.Fatalf("trace %d: new ref %d equals a freed ref", trace, ref)
			}
		}
	}
	for step := range 10 + rng.IntN(5) {
		if rng.IntN(100) < 55 {
			reserve(pickStream())
		} else if entry, ok := pickHeld(); ok {
			free(entry, rng.IntN(2) == 0)
		}
		_ = step
	}
	// Releasing through a closed connection sends nothing but still frees the
	// slot for the next admission.
	if entry, ok := pickHeld(); ok {
		entry.stream.owner.closed.Store(true)
		closedOwners[entry.stream.owner] = true
		entry.stream.releaseEventRef(entry.ref)
		if refs := drainReleases(); len(refs) != 0 {
			t.Fatalf("trace %d: closed owner sent release %v", trace, refs)
		}
		delete(held, entry.ref)
		mask &^= 1 << entry.slot
		checkMux()
		reserve(pickStream())
	}
	for _, entry := range held {
		free(entry, rng.IntN(2) == 0)
	}
	if mask != 0 {
		t.Fatalf("trace %d: final slot mask %#x", trace, mask)
	}
	if refs := drainReleases(); len(refs) != 0 {
		t.Fatalf("trace %d: trailing release frames %v", trace, refs)
	}
}

// ---------------------------------------------------------------------------
// Connection request multiplexing: concurrent requests, out-of-order and
// duplicate responses, cancellation and late responses, split-frame requests,
// and response-channel reuse after completion.
// ---------------------------------------------------------------------------

type pbtWireFrame struct {
	raw []byte
	env Envelope
}

type pbtRequestResult struct {
	resp *Envelope
	err  error
}

type pbtPendingRequest struct {
	id       string
	env      *Envelope
	oracle   []byte
	cancel   context.CancelFunc
	result   chan pbtRequestResult
	sent     bool
	done     bool
	canceled bool
}

func runPBTSubprocessConnMux(t *testing.T, rng *rand.Rand, trace int) {
	ctx, cancelTrace := context.WithTimeout(t.Context(), 10*time.Second)
	hostEnd, peer := net.Pipe()
	defer func() { _ = peer.Close() }()
	if err := peer.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	conn := NewConn(fmt.Sprintf("pbt-%d", trace), hostEnd)
	conn.Start(ctx)
	defer func() {
		cancelTrace()
		_ = peer.Close()
		select {
		case <-conn.Done():
		case <-time.After(2 * time.Second):
			t.Errorf("connection goroutines did not exit")
		}
	}()
	frames := make(chan pbtWireFrame, 256)
	go func() {
		for {
			var header [4]byte
			if _, err := io.ReadFull(peer, header[:]); err != nil {
				return
			}
			body := make([]byte, binary.BigEndian.Uint32(header[:]))
			if _, err := io.ReadFull(peer, body); err != nil {
				return
			}
			var env Envelope
			if err := json.Unmarshal(body, &env); err != nil {
				return
			}
			if env.Type == MsgPing {
				continue
			}
			frames <- pbtWireFrame{raw: body, env: env}
		}
	}()
	pending := make(map[string]*pbtPendingRequest)
	var order []string
	seq := 0
	incoming := conn.Incoming()

	waitIncomingSentinel := func() {
		t.Helper()
		for {
			select {
			case env := <-incoming:
				if env.Type == MsgNotify && env.Notify != nil && env.Notify.Method == "pbt-sentinel" {
					return
				}
				t.Fatalf("unexpected incoming frame %+v", env)
			case <-ctx.Done():
				t.Fatalf("timed out waiting for sentinel")
			}
		}
	}
	writeEnv := func(envs ...Envelope) {
		t.Helper()
		var wire []byte
		for i := range envs {
			body, err := sdkjson.Marshal(&envs[i])
			if err != nil {
				t.Fatal(err)
			}
			wire = binary.BigEndian.AppendUint32(wire, uint32(len(body)))
			wire = append(wire, body...)
		}
		if _, err := peer.Write(wire); err != nil {
			t.Fatalf("peer write: %v", err)
		}
	}
	sendSentinel := func() {
		t.Helper()
		writeEnv(Envelope{Type: MsgNotify, Notify: &NotifyPayload{Method: "pbt-sentinel"}})
		waitIncomingSentinel()
	}
	cancelSeen := make(map[string]int)
	validateCancel := func(fr pbtWireFrame) {
		t.Helper()
		p, ok := pending[fr.env.ID]
		if !ok || !p.canceled {
			t.Fatalf("cancel for id %q (canceled=%v, known=%v)", fr.env.ID, ok && p.canceled, ok)
		}
		if fr.env.Cancel == nil || fr.env.Cancel.RequestID != p.id || fr.env.Cancel.SignalOnly || fr.env.Cancel.Reason != context.Canceled.Error() {
			t.Fatalf("cancel payload %+v", fr.env.Cancel)
		}
		cancelSeen[fr.env.ID]++
		if cancelSeen[fr.env.ID] != 1 {
			t.Fatalf("cancel for id %q sent %d times", fr.env.ID, cancelSeen[fr.env.ID])
		}
	}
	handleHostFrame := func(fr pbtWireFrame) {
		t.Helper()
		switch fr.env.Type {
		case MsgRequest:
			p, ok := pending[fr.env.ID]
			if !ok {
				t.Fatalf("request id %q not launched", fr.env.ID)
			}
			if p.sent {
				t.Fatalf("request id %q sent twice", fr.env.ID)
			}
			if !bytes.Equal(fr.raw, p.oracle) {
				t.Fatalf("request %q on wire %s, want %s", fr.env.ID, fr.raw, p.oracle)
			}
			p.sent = true
		case MsgCancel:
			validateCancel(fr)
		default:
			t.Fatalf("unexpected host frame type %q id %q", fr.env.Type, fr.env.ID)
		}
	}
	readHostUntil := func(stop func(pbtWireFrame) bool) pbtWireFrame {
		for {
			select {
			case fr := <-frames:
				if stop(fr) {
					return fr
				}
				handleHostFrame(fr)
			case <-ctx.Done():
				t.Fatalf("timed out waiting for host frame")
			}
		}
	}
	launch := func(encodedEvent bool) *pbtPendingRequest {
		t.Helper()
		seq++
		id := fmt.Sprintf("r-%03d", seq)
		args, err := json.Marshal(map[string]any{
			"text":   strings.Repeat("x<&>\u2028", 1+rng.IntN(12)),
			"nested": map[string]any{"args": 0},
			"n":      seq,
		})
		if err != nil {
			t.Fatal(err)
		}
		env := &Envelope{Type: MsgRequest, ID: id, Request: &RequestPayload{Method: "event", Event: "evt", HandlerID: 1 + rng.IntN(4), Args: args}, encodedEvent: encodedEvent}
		oracle, err := sdkjson.Marshal(env)
		if err != nil {
			t.Fatal(err)
		}
		if encodedEvent {
			frame, err := encodeFrame(env)
			if err != nil {
				t.Fatal(err)
			}
			if frame.argsAt == 0 || !bytes.Equal(frame.payload(), oracle) {
				frame.release()
				t.Fatal("encoded event request did not take the split-frame path or differs from the SDK encoding")
			}
			frame.release()
		}
		reqCtx, cancel := context.WithCancel(ctx)
		result := make(chan pbtRequestResult, 1)
		p := &pbtPendingRequest{id: id, env: env, oracle: oracle, cancel: cancel, result: result}
		pending[id] = p
		order = append(order, id)
		go func() {
			resp, err := conn.Request(reqCtx, env)
			result <- pbtRequestResult{resp: resp, err: err}
		}()
		requestFr := readHostUntil(func(fr pbtWireFrame) bool {
			return fr.env.Type == MsgRequest && fr.env.ID == id
		})
		if requestFr.env.ID != id || p.sent || !bytes.Equal(requestFr.raw, oracle) {
			t.Fatalf("request %q frame was not observed once with its encoding", id)
		}
		p.sent = true
		return p
	}
	waitResult := func(p *pbtPendingRequest) pbtRequestResult {
		t.Helper()
		select {
		case r := <-p.result:
			p.done = true
			return r
		case <-ctx.Done():
			t.Fatalf("timed out waiting for request %q", p.id)
			return pbtRequestResult{}
		}
	}
	assertNoResult := func(p *pbtPendingRequest) {
		t.Helper()
		select {
		case r := <-p.result:
			t.Fatalf("request %q delivered a second result: %+v %v", p.id, r.resp, r.err)
		default:
		}
	}
	response := func(id, tag string) Envelope {
		return Envelope{Type: MsgResponse, ID: id, Response: &ResponsePayload{Result: json.RawMessage(`{"tag":"` + tag + `"}`)}}
	}
	respond := func(p *pbtPendingRequest, tag string) {
		t.Helper()
		writeEnv(response(p.id, tag))
		r := waitResult(p)
		if r.err != nil || r.resp == nil || r.resp.ID != p.id {
			t.Fatalf("request %q result = %+v, %v", p.id, r.resp, r.err)
		}
		if got := string(r.resp.Response.Result); got != `{"tag":"`+tag+`"}` {
			t.Fatalf("request %q result payload %s", p.id, got)
		}
		assertNoResult(p)
	}
	active := func(includeDone bool) []*pbtPendingRequest {
		var out []*pbtPendingRequest
		for _, id := range order {
			p := pending[id]
			if p.canceled || (!includeDone && p.done) {
				continue
			}
			out = append(out, p)
		}
		return out
	}
	launch(rng.IntN(2) == 0)
	launch(rng.IntN(2) == 0)
	steps := 5 + rng.IntN(3)
	for step := range steps {
		switch op := rng.IntN(100); {
		case op < 25:
			if list := active(false); len(list) > 0 {
				respond(list[rng.IntN(len(list))], fmt.Sprintf("ok-%d", step))
			} else {
				respond(launch(rng.IntN(2) == 0), fmt.Sprintf("ok-%d", step))
			}
		case op < 40:
			// A duplicate response must not reach a request twice, and a late
			// duplicate for a finished request must not reach a reused slot.
			var p *pbtPendingRequest
			if list := active(true); len(list) > 0 && rng.IntN(2) == 0 {
				p = list[rng.IntN(len(list))]
				if p.done {
					writeEnv(response(p.id, "dup-done"), response(p.id, "dup-done-2"))
					sendSentinel()
					assertNoResult(p)
					break
				}
			} else if list := active(false); len(list) > 0 {
				p = list[rng.IntN(len(list))]
			} else {
				p = launch(rng.IntN(2) == 0)
			}
			writeEnv(response(p.id, fmt.Sprintf("first-%d", step)), response(p.id, fmt.Sprintf("dup-%d", step)))
			r := waitResult(p)
			if r.err != nil || r.resp == nil || string(r.resp.Response.Result) != `{"tag":"first-`+fmt.Sprint(step)+`"}` {
				t.Fatalf("duplicate response for %q delivered %+v %v", p.id, r.resp, r.err)
			}
			sendSentinel()
			assertNoResult(p)
		case op < 60:
			// Cancel once: the request returns the context error once, the
			// cancel frame is written once, and a late response is ignored.
			if list := active(false); len(list) > 0 {
				p := list[rng.IntN(len(list))]
				p.canceled = true
				p.cancel()
				r := waitResult(p)
				if !errors.Is(r.err, context.Canceled) {
					t.Fatalf("canceled request %q error = %v", p.id, r.err)
				}
				cancelFr := readHostUntil(func(fr pbtWireFrame) bool {
					return fr.env.Type == MsgCancel && fr.env.ID == p.id
				})
				validateCancel(cancelFr)
				writeEnv(response(p.id, fmt.Sprintf("late-%d", step)))
				sendSentinel()
				select {
				case extra := <-p.result:
					t.Fatalf("canceled request %q delivered extra result %+v %v", p.id, extra.resp, extra.err)
				default:
				}
				// A late response for an unknown id is discarded silently.
				writeEnv(response(fmt.Sprintf("ghost-%d-%d", trace, step), "ghost"))
				sendSentinel()
			}
		case op < 80:
			launch(rng.IntN(2) == 0)
		default:
			// Out-of-order responses: answer every pending request in random order.
			list := active(false)
			for len(list) > 1 {
				i := rng.IntN(len(list))
				p := list[i]
				list = append(list[:i], list[i+1:]...)
				respond(p, fmt.Sprintf("ooo-%d-%s", step, p.id))
			}
		}
	}
	for _, p := range active(false) {
		respond(p, "final")
	}
	for _, p := range active(true) {
		if !p.done && !p.canceled {
			t.Fatalf("request %q left unfinished", p.id)
		}
	}
	// The connection's request map is empty once all responses settled and
	// canceled requests unregistered, so a final sentinel is processed and a
	// fresh request still round-trips on the same reused connection.
	sendSentinel()
	last := launch(true)
	respond(last, "after-reuse")
}

// Keep the compiler honest about the wire type when unused paths change.
var _ = pbtHostWireFrame{}
