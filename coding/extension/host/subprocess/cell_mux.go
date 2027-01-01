package subprocess

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"strconv"
	"sync"
	"sync/atomic"
)

// pig additive (D20): one reader and one serialized writer serve all admissions on the physical transport.
type cellTransport interface {
	// Select the owner before reading the body. Drain rejected frames without allocating; return nil for an accepted logical EOF. The caller releases each non-nil frame.
	readFrame(accept func(id uint32, eof bool) (bool, error)) (*frameBuffer, error)
	writeFrame(route uint32, prefix, args, suffix []byte, progress *atomic.Uint64) error
	close()
	liveness(exited, done <-chan struct{})
}

// A group is one admission batch of one Host. A retained process can serve
// several concurrently, including two generations of the same extension.
type cellGroup struct {
	segments segmentRegistry
	id       uint32
	catalog  cellCatalogState
	state    cellState
}

// A process has eight slots across all admissions. The SDK selects a slot by
// (group XOR ref) mod 8, but matches the entire pair. The increasing generation
// keeps a delayed store or release from touching a later occupant. In particular
// a release queued on one member need not reach the SDK before a sibling runs.
//
// pig additive (D20): packed cells are PiG's, so the number of shared event bodies has no upstream value.
const maxCellEventArgsRefs = 8

func (s *cellStream) reserveEventRef() (uint64, bool) {
	m := s.mux
	m.mu.Lock()
	defer m.mu.Unlock()
	slot := bits.TrailingZeros8(^m.eventSlots)
	if slot == maxCellEventArgsRefs {
		return 0, false
	}
	m.eventSlots |= 1 << slot
	m.eventGeneration = uint64(uint32(m.eventGeneration) + maxCellEventArgsRefs)
	if m.eventGeneration == 0 {
		m.eventGeneration = maxCellEventArgsRefs
	}
	return m.eventGeneration | (uint64(slot)^uint64(s.group.id))%maxCellEventArgsRefs, true
}

func (s *cellStream) freeEventRef(ref uint64) {
	slot := (ref ^ uint64(s.group.id)) % maxCellEventArgsRefs
	s.mux.mu.Lock()
	s.mux.eventSlots &^= 1 << slot
	s.mux.mu.Unlock()
}

func (s *cellStream) releaseEventRef(ref uint64) {
	if !s.owner.closed.Load() {
		_ = s.owner.Send(&Envelope{
			Type: MsgNotify,
			Notify: &NotifyPayload{
				Method: "args_release",
				Args:   append(strconv.AppendUint([]byte(`{"ref":`), ref, 10), '}'),
			},
		})
	}
	s.freeEventRef(ref)
}

type cellSocket struct {
	eventSlots      uint8 // under mu
	eventGeneration uint64
	address         string
	transport       cellTransport
	writeMu         sync.Mutex // includes observation and every chunk of a large frame
	mu              sync.Mutex
	next            uint32
	members         map[uint32]*cellStream
	err             error
}

type cellStream struct {
	id      uint32
	mux     *cellSocket
	group   *cellGroup
	owner   *Conn
	observe func(string, *Envelope)
	inbox   chan *Envelope
	stop    chan struct{} // local cancellation, including a blocked delivery
	readErr error         // published by closing inbox, after preceding frames
	// Frames that arrive while inbox is full wait here, so a member that stops draining delays only itself, as it does on a socket of its own.
	backlogMu    sync.Mutex
	backlog      []backlogFrame
	backlogBytes int
	ended        bool          // no frame follows the backlog
	room         chan struct{} // a receive took frames from the backlog
	// A rejected route leaves the receive map immediately. Its own reader
	// still owes the peer an EOF, never a blocking write on the mux reader.
	eofPending bool // mux.mu
}

// backlogFrame is one decoded frame and the size it had on the wire.
type backlogFrame struct {
	env  *Envelope
	size int
}

// maxMemberBacklog bounds the wire bytes one stalled member can hold in the host. Past it the shared reader waits for that member, so a flood cannot grow the host without limit.
//
// pig additive (D20): Pi loads extensions in process and has no shared socket.
const maxMemberBacklog = 16 << 20

// deliver queues env for the member without waiting for it to drain, up to maxMemberBacklog. It reports false when the member detached.
func (s *cellStream) deliver(env *Envelope, size int) bool {
	for {
		s.backlogMu.Lock()
		if len(s.backlog) == 0 {
			select {
			case <-s.stop:
				s.backlogMu.Unlock()
				return false
			case s.inbox <- env: // pig additive (D20): a full inbox sends the frame to the backlog below, never away
				s.backlogMu.Unlock()
				return true
			default:
			}
		}
		if len(s.backlog) == 0 || s.backlogBytes+size <= maxMemberBacklog {
			s.backlog = append(s.backlog, backlogFrame{env, size})
			s.backlogBytes += size
			s.backlogMu.Unlock()
			return true
		}
		s.backlogMu.Unlock()
		select {
		case <-s.room:
		case <-s.stop:
			return false
		}
	}
}

// refill moves waiting frames into the inbox after a receive made room, and closes the inbox once the last frame before the end is in it.
func (s *cellStream) refill() {
	s.backlogMu.Lock()
	defer s.backlogMu.Unlock()
	if len(s.backlog) == 0 {
		return
	}
	moved := 0
fill:
	for _, frame := range s.backlog {
		select {
		case s.inbox <- frame.env: // pig additive (D20): a full inbox leaves the frame in the backlog
			s.backlogBytes -= frame.size
			moved++
		default:
			break fill
		}
	}
	clear(s.backlog[:moved])
	if s.backlog = s.backlog[moved:]; len(s.backlog) == 0 {
		s.backlog = nil
		if s.ended {
			close(s.inbox)
		}
	}
	if moved > 0 {
		select {
		case s.room <- struct{}{}:
		default:
		}
	}
}

// finish ends the member's input with err after the frames already queued.
func (s *cellStream) finish(err error) {
	s.backlogMu.Lock()
	defer s.backlogMu.Unlock()
	s.readErr, s.ended = err, true
	if len(s.backlog) == 0 {
		close(s.inbox)
	}
}

// Reserve before writing the admission: a factory can call the host before it registers.
func (m *cellSocket) reserve(h *Host, me *managedExt, group *cellGroup) (*cellStream, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, errNodeCellExitedBeforeAdmission
	}
	if m.next == cellIDMask {
		return nil, errors.New("cell exhausted member routes")
	}
	m.next++
	if group.id == 0 {
		group.id = m.next
	}
	s := &cellStream{id: m.next, mux: m, group: group, owner: newConnWithOptions(me.config.Name, nil, h.liveness), observe: h.inboundObserver,
		inbox: make(chan *Envelope, 32), stop: make(chan struct{}), room: make(chan struct{}, 1)}
	s.owner.cell = s
	s.owner.onDispatch = func() { me.packedProcess.lastOwner.Store(&me.config.Name) }
	h.observeXref(s.owner)
	setLazy(&m.members, s.id, s)
	return s, nil
}

func (s *cellStream) address() string {
	return fmt.Sprintf("pig-cell:%d:%d:%s", s.id, s.group.id, s.mux.address)
}

func (m *cellSocket) serve(transport cellTransport, exited <-chan struct{}) {
	m.mu.Lock()
	m.transport = transport
	m.mu.Unlock()
	done := make(chan struct{})
	//portlint:allow golifetime the sole reader drains every accepted frame on process exit; closing the process socket ends both goroutines
	go func() {
		defer close(done)
		m.end(m.read())
		transport.close()
	}()
	//portlint:allow golifetime the reader closes done; process exit bounds a pending physical read
	go transport.liveness(exited, done)
}

var errMalformedCellFrame = errors.New("malformed JSON envelope")

// Only the physical reader ends a member's input. A stalled member holds its frames in its own backlog, and
// detaching a member always releases a pending handoff without closing peers.
func (m *cellSocket) read() error {
	var s *cellStream
	accept := func(id uint32, eof bool) (bool, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if id == 0 || id > m.next {
			return false, fmt.Errorf("unassigned cell route %d", id)
		}
		// A reply in flight at cancellation belongs to the retired owner only.
		s = m.members[id]
		if eof && s != nil {
			delete(m.members, id)
		}
		return s != nil, nil
	}
	var decoder inboundDecoder
	for {
		s = nil // Do not pin a retired member while waiting for the next header.
		frame, err := m.transport.readFrame(accept)
		if err != nil {
			return err
		}
		if frame == nil {
			s.finish(io.EOF)
			continue
		}
		size := len(frame.data)
		env, err := decoder.decode(s.owner, frame.data)
		frame.release()
		if err != nil {
			// The complete body was consumed on an assigned route. Preserve
			// earlier replies, then let Conn.fail settle this member's waiters
			// and detach it. Never echo untrusted payloads in the diagnostic.
			m.mu.Lock()
			if m.members[s.id] == s {
				delete(m.members, s.id)
				s.eofPending = true
			}
			m.mu.Unlock()
			s.finish(fmt.Errorf("cell route %d: %w", s.id, errMalformedCellFrame))
			continue
		}
		if state := env.RequestState; state != nil && env.Type == MsgRequestState && state.State == "started" && state.Reason == "segment" {
			// Reserve the parent before the member can issue its first call.
			if err := s.group.segments.promote(s, state.RequestID); err != nil {
				return err
			}
		}
		// A segment's owner changes in physical order, not in the order
		// the Go scheduler happens to drain each member's inbox.
		if env.Type == MsgRequestState && env.RequestState != nil && env.RequestState.State == "started" {
			s.owner.onDispatch()
		}
		if s.observe != nil {
			s.observe(s.owner.name, env)
		}
		// A promoted member's reader must reserve its calls and install any completion fence on the lead before the lead's reply can retire the parent. The calls themselves can need this socket, so never join their execution here.
		var fence *dispatchMark
		if state := env.RequestState; env.Type == MsgRequestState && state != nil && state.State == "completed" && (state.Reason == "segment" || state.Reason == "host_call" && len(state.RequestID) > 0 && state.RequestID[0] == 's') {
			fence = &dispatchMark{done: make(chan struct{})}
			env.barrier = fence
		}
		if !s.deliver(env, size) {
			releaseResponse(env)
			continue
		}
		if fence != nil {
			select {
			case <-fence.done:
			case <-s.stop:
			}
		}
	}
}

func (m *cellSocket) end(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.err = err
	for _, s := range m.members {
		s.finish(err)
	}
	m.members = nil
}

func (s *cellStream) receive(ctx context.Context) (*Envelope, error) {
	select {
	case env, ok := <-s.inbox:
		if !ok {
			return nil, &TransportError{Extension: s.owner.name, Operation: "read", Err: s.readErr}
		}
		s.refill()
		return env, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *cellStream) detach() {
	m := s.mux
	m.mu.Lock()
	live := m.members[s.id] == s || s.eofPending
	if live {
		delete(m.members, s.id)
		s.eofPending = false
		close(s.stop)
	}
	sendEOF := live && m.transport != nil
	m.mu.Unlock()
	if sendEOF {
		_ = s.write(cellEOF|s.id, nil, false)
	}
}

func (c *Conn) closeTransport() error {
	if c.cell == nil {
		return c.conn.Close()
	}
	c.cell.detach()
	return nil
}

// The group outlives any individual representative. A publication collected
// before that member retired must still reach its siblings, before ready.
func (c *Conn) sendCellCatalog(data encodedEnvelope) error {
	if err := checkFrameSize(data); err != nil {
		return err
	}
	return c.cell.write(cellBroadcast|c.cell.group.id, data, true)
}

func (s *cellStream) write(route uint32, data []byte, work bool) error {
	return s.writeFrame(route, data, nil, work)
}

func (s *cellStream) writeFrame(route uint32, data []byte, frame *encodedFrame, work bool) error {
	m := s.mux
	m.writeMu.Lock()
	defer m.writeMu.Unlock()
	c := s.owner
	var args, suffix []byte
	if frame != nil {
		data, args, suffix = frame.parts()
		if c.outbound != nil {
			c.outbound(frame.payload())
		}
	} else if data != nil && c.outbound != nil {
		c.outbound(data)
	}
	c.noteLargeFrame(len(data) + len(args) + len(suffix))
	var progress *atomic.Uint64
	if work {
		progress = &c.writeProgress
	}
	return m.transport.writeFrame(route, data, args, suffix, progress)
}
