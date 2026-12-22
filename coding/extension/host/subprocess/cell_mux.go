package subprocess

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
)

// pig additive (D20): one reader and one serialized writer serve all admissions on the physical transport.
type cellTransport interface {
	// Select the owner before reading the body. Drain rejected frames without allocating; return nil for an accepted logical EOF. The caller releases each non-nil frame.
	readFrame(accept func(id uint32, eof bool) (bool, error)) (*frameBuffer, error)
	writeFrame(route uint32, data []byte, progress *atomic.Uint64) error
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

type cellSocket struct {
	address   string
	transport cellTransport
	writeMu   sync.Mutex // includes observation and every chunk of a large frame
	mu        sync.Mutex
	next      uint32
	members   map[uint32]*cellStream
	err       error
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
	// A rejected route leaves the receive map immediately. Its own reader
	// still owes the peer an EOF, never a blocking write on the mux reader.
	eofPending bool // mux.mu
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
	s := &cellStream{id: m.next, mux: m, group: group, owner: NewConn(me.config.Name, nil), observe: h.inboundObserver,
		inbox: make(chan *Envelope, 32), stop: make(chan struct{})}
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

// Only the physical reader closes inboxes. Backpressure is bounded, and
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
			s.readErr = io.EOF
			close(s.inbox)
			continue
		}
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
			s.readErr = fmt.Errorf("cell route %d: %w", s.id, errMalformedCellFrame)
			close(s.inbox)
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
		select {
		case s.inbox <- env:
			if fence != nil {
				select {
				case <-fence.done:
				case <-s.stop:
				}
			}
		case <-s.stop:
			releaseResponse(env)
		}
	}
}

func (m *cellSocket) end(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.err = err
	for _, s := range m.members {
		s.readErr = err
		close(s.inbox)
	}
	m.members = nil
}

func (s *cellStream) receive(ctx context.Context) (*Envelope, error) {
	select {
	case env, ok := <-s.inbox:
		if !ok {
			return nil, &TransportError{Extension: s.owner.name, Operation: "read", Err: s.readErr}
		}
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
	m := s.mux
	m.writeMu.Lock()
	defer m.writeMu.Unlock()
	c := s.owner
	if data != nil && c.outbound != nil {
		c.outbound(data)
	}
	c.noteLargeFrame(len(data))
	var progress *atomic.Uint64
	if work {
		progress = &c.writeProgress
	}
	return m.transport.writeFrame(route, data, progress)
}
