package sdk

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

// pig:cell-mux-v1

// pig additive (D20): a packed runner keeps one physical socket across admissions, including while parked with no live members. Only physical EOF or failure retires it.
var packedCells = struct {
	sync.Mutex
	byAddress map[string]*packedCell
}{byAddress: make(map[string]*packedCell)}

const (
	cellBroadcast uint32 = 1 << 30
	cellPing      uint32 = 2 << 30
	cellEOF       uint32 = 3 << 30
	cellIDMask           = cellBroadcast - 1

	maxCellBacklogFrames = 4096
	maxCellBacklogBytes  = 16 << 20
)

var errCellBacklogOverflow = errors.New("packed cell member backlog overflow")

// The host reserves slots across the entire physical socket. Keep the last
// generation after release so delayed stores cannot resurrect an old body.
type eventArgsSlot struct {
	group uint32
	ref   uint64
	body  cachedEventArgs
}

type cachedEventArgs struct {
	raw   json.RawMessage
	entry eventArgsMemoEntry
}

const maxEventArgsRefs = 8

type packedCell struct {
	eventArgs [maxEventArgsRefs]eventArgsSlot // under packedCells.Mutex
	wire      net.Conn
	members   map[uint32]*packedMember // under packedCells.Mutex; the host never reuses an admission ID
	through   uint32
	ahead     map[uint32]bool
	writeMu   sync.Mutex
	header    [8]byte
	batch     net.Buffers
}

type backlogEnvelope struct {
	env  envelope
	size int
}

// RunWithSocket owns and closes this handle, not the shared socket. Only the cell reader and writer perform physical I/O.
type packedMember struct {
	net.Conn
	mux          *packedCell
	id, group    uint32
	owner        *conn
	ext          *Extension // under packedCells.Mutex
	stop         chan struct{}
	stopOnce     sync.Once
	discard      chan struct{}
	discardOnce  sync.Once
	backlogMu    sync.Mutex
	backlog      []backlogEnvelope
	backlogBytes int
	ended        bool
	backlogSig   chan struct{}
	revision     uint64
	err          error // published by owner.done
}

func dialHostSocket(path string) (net.Conn, error) {
	address, packed := strings.CutPrefix(path, "pig-cell:")
	if !packed {
		return net.Dial("unix", path) //nolint:gosec // G704: a unix socket the host that started this process created and named; no network address is reached.
	}
	route, address, _ := strings.Cut(address, ":")
	scope, address, _ := strings.Cut(address, ":")
	id, idErr := strconv.ParseUint(route, 10, 30)
	group, groupErr := strconv.ParseUint(scope, 10, 30)
	if idErr != nil || groupErr != nil || id == 0 || group == 0 || address == "" {
		return nil, errors.New("invalid packed cell address")
	}
	packedCells.Lock()
	defer packedCells.Unlock()
	m := packedCells.byAddress[address]
	if m == nil {
		wire, err := net.Dial("unix", address) //nolint:gosec // G704: a unix socket the host that started this process created and named; no network address is reached.
		if err != nil {
			return nil, err
		}
		m = &packedCell{wire: wire, members: make(map[uint32]*packedMember)}
		packedCells.byAddress[address] = m
		go m.serve(address)
	}
	if !m.claim(uint32(id)) {
		return nil, fmt.Errorf("packed cell route %d already admitted or retired: %w", id, net.ErrClosed)
	}
	s := &packedMember{
		Conn:       m.wire,
		mux:        m,
		id:         uint32(id),
		group:      uint32(group),
		stop:       make(chan struct{}),
		discard:    make(chan struct{}),
		backlogSig: make(chan struct{}, 1),
	}
	s.owner = makeConn(s)
	m.members[s.id] = s
	go s.pump()
	return s, nil
}

// Admissions are assigned consecutively but factories can dial out of order. An EOF before a factory dials claims its route too. Keep only the gaps in that order, not a tombstone for each retired generation. The registry lock is held.
func (m *packedCell) claim(id uint32) bool {
	if id <= m.through || m.ahead[id] {
		return false
	}
	if id != m.through+1 {
		if m.ahead == nil {
			m.ahead = make(map[uint32]bool)
		}
		m.ahead[id] = true
		return true
	}
	m.through++
	for m.ahead[m.through+1] {
		m.through++
		delete(m.ahead, m.through)
	}
	return true
}

func (c *conn) cellID() uint32 {
	if s, ok := c.nc.(*packedMember); ok {
		return s.id
	}
	return 0
}

func (c *conn) bindCellMember(ext *Extension) {
	if s, ok := c.nc.(*packedMember); ok {
		packedCells.Lock()
		s.ext = ext
		packedCells.Unlock()
	}
}

func (c *conn) cellMember(id uint32) *Extension {
	s, ok := c.nc.(*packedMember)
	if !ok {
		return nil
	}
	packedCells.Lock()
	defer packedCells.Unlock()
	peer := s.mux.members[id]
	if peer == nil || peer.group != s.group || s.mux.members[s.id] != s {
		return nil
	}
	return peer.ext
}

func (m *packedCell) serve(address string) {
	err := m.read()
	_ = m.wire.Close()
	packedCells.Lock()
	delete(packedCells.byAddress, address)
	members := m.members
	m.members = nil
	clear(m.eventArgs[:])
	packedCells.Unlock()
	for _, s := range members {
		s.finish(err, true)
	}
}

func (m *packedCell) member(id, kind uint32) *packedMember {
	packedCells.Lock()
	defer packedCells.Unlock()
	s := m.members[id]
	if s == nil && kind == cellEOF {
		m.claim(id)
	}
	if kind == cellBroadcast && s != nil && s.ext == nil {
		return nil
	}
	return s
}

func (m *packedCell) read() error {
	reader := bufio.NewReaderSize(m.wire, 64<<10)
	var header [8]byte
	for {
		if _, err := io.ReadFull(reader, header[:]); err != nil {
			return err
		}
		size, route := binary.BigEndian.Uint32(header[:]), binary.BigEndian.Uint32(header[4:])
		id, kind := route&cellIDMask, route&cellEOF
		if id == 0 || size < 4 || size > MaxFrameSize+4 || (size == 4) != (kind == cellEOF) {
			return fmt.Errorf("invalid cell frame size %d route %d", size, route)
		}
		var member *packedMember
		if kind != cellBroadcast {
			member = m.member(id, kind)
			if member == nil {
				// A reply can cross local cancellation. Do not allocate its body or deliver it to another generation.
				if _, err := reader.Discard(int(size - 4)); err != nil {
					return err
				}
				continue
			}
			if kind == cellEOF {
				member.detach(io.EOF, false)
				continue
			}
		}
		data := make([]byte, size-4)
		if _, err := io.ReadFull(reader, data); err != nil {
			return err
		}
		if kind == cellBroadcast {
			if err := m.publish(id, data); err != nil {
				m.rejectGroup(id, err)
			}
		} else if err := member.receive(data, nil); err != nil {
			// The frame boundary is intact: a bad envelope or backlog overflow only ends its own logical stream.
			if member.detach(err, true) {
				_ = member.write(nil)
			}
		}
	}
}

// A malformed publication invalidates only the affected admission. Never hold the registry lock while closing a stream or writing its EOF.
func (m *packedCell) rejectGroup(group uint32, err error) {
	packedCells.Lock()
	var rejected []*packedMember
	for _, s := range m.members {
		if s.group == group {
			rejected = append(rejected, s)
		}
	}
	packedCells.Unlock()
	for _, s := range rejected {
		if s.detach(err, true) {
			_ = s.write(nil)
		}
	}
}

func (s *packedMember) enqueue(env envelope, size int) error {
	s.backlogMu.Lock()
	defer s.backlogMu.Unlock()
	if s.ended {
		return nil
	}
	if len(s.backlog) == 0 {
		select {
		case s.owner.incoming <- env:
			return nil
		default:
		}
	}
	if len(s.backlog) >= maxCellBacklogFrames || s.backlogBytes+size > maxCellBacklogBytes {
		return errCellBacklogOverflow
	}
	s.backlog = append(s.backlog, backlogEnvelope{env: env, size: size})
	s.backlogBytes += size
	select {
	case s.backlogSig <- struct{}{}:
	default:
	}
	return nil
}

func (s *packedMember) pump() {
	defer s.owner.finishRead()
	for {
		s.backlogMu.Lock()
		for len(s.backlog) == 0 && !s.ended {
			s.backlogMu.Unlock()
			select {
			case <-s.backlogSig:
			case <-s.discard:
				return
			}
			s.backlogMu.Lock()
		}
		if len(s.backlog) == 0 && s.ended {
			s.backlogMu.Unlock()
			return
		}
		item := s.backlog[0]
		s.backlogMu.Unlock()

		select {
		case s.owner.incoming <- item.env:
			s.backlogMu.Lock()
			if len(s.backlog) > 0 {
				s.backlogBytes -= item.size
				s.backlog[0] = backlogEnvelope{}
				s.backlog = s.backlog[1:]
				if len(s.backlog) == 0 {
					s.backlog = nil
				}
			}
			s.backlogMu.Unlock()
		case <-s.discard:
			return
		}
	}
}

func (s *packedMember) receive(data []byte, state *packedState) error {
	select {
	case <-s.stop:
		return nil
	default:
	}
	if state == nil {
		// The IO-worker ping bit still carries the ordinary ping envelope. Its pong uses the member's unmarked route.
		return s.owner.receiveFrame(data, nil)
	}
	if state.revision > s.revision {
		s.revision = state.revision
		return s.owner.enqueueSized(envelope{Type: msgNotify, Notify: &notifyMsg{Method: "state_update", cell: state}}, len(state.page))
	}
	return nil
}

func (s *packedMember) finish(err error, discard bool) {
	s.stopOnce.Do(func() { close(s.stop) })
	s.backlogMu.Lock()
	if !s.ended {
		s.err = err
		s.ended = true
	}
	if discard {
		clear(s.backlog)
		s.backlog = nil
		s.backlogBytes = 0
	}
	s.backlogMu.Unlock()
	if discard {
		s.discardOnce.Do(func() { close(s.discard) })
	}
	select {
	case s.backlogSig <- struct{}{}:
	default:
	}
}

func (s *packedMember) detach(err error, discard bool) bool {
	packedCells.Lock()
	live := s.mux.members[s.id] == s
	if live {
		delete(s.mux.members, s.id)
		last := true
		for _, other := range s.mux.members {
			if other.group == s.group {
				last = false
				break
			}
		}
		if last {
			for i := range s.mux.eventArgs {
				if slot := &s.mux.eventArgs[i]; slot.group == s.group {
					slot.body = cachedEventArgs{}
				}
			}
		}
	}
	packedCells.Unlock()
	if live {
		s.finish(err, discard)
	}
	return live
}

func (s *packedMember) Close() error {
	if s.detach(net.ErrClosed, true) {
		return s.write(nil)
	}
	return nil
}

// A nil body is the logical EOF. A partial write cannot be recovered on a framed stream, so a wedged physical writer ends every member.
func (s *packedMember) write(data []byte) error {
	m := s.mux
	m.writeMu.Lock()
	defer m.writeMu.Unlock()
	route := s.id
	if data == nil {
		route |= cellEOF
	} else {
		select {
		case <-s.stop:
			return net.ErrClosed
		default:
		}
	}
	binary.BigEndian.PutUint32(m.header[:], uint32(len(data)+4))
	binary.BigEndian.PutUint32(m.header[4:], route)
	// Refresh the deadline on progress so a large frame need not fit in a single heartbeat interval.
	m.batch = append(m.batch[:0], m.header[:])
	for {
		chunk := data[:min(len(data), smallFrameBytes)]
		data = data[len(chunk):]
		m.batch = append(m.batch, chunk)
		parts := m.batch
		_ = m.wire.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, err := m.batch.WriteTo(m.wire)
		clear(parts)
		m.batch = parts[:0]
		if err != nil {
			_ = m.wire.Close()
			return err
		}
		if len(data) == 0 {
			return nil
		}
	}
}

// A cell decodes the immutable shared fields once. Each main loop selects its own log page and applies the same state path as an ordinary notification. GetFlag reads the host directly, including for members with private flag changes.
type packedState struct {
	revision uint64
	shared   *stateFields
	page     json.RawMessage
}

func (c *conn) isPacked() bool {
	member, ok := c.nc.(*packedMember)
	return ok && member.mux != nil
}

func (s *packedMember) eventSlot(ref uint64) *eventArgsSlot {
	return &s.mux.eventArgs[(ref^uint64(s.group))%maxEventArgsRefs]
}

func (c *conn) storeEventArgsRef(ref uint64, raw json.RawMessage, entry eventArgsMemoEntry) {
	s := c.nc.(*packedMember)
	packedCells.Lock()
	defer packedCells.Unlock()
	slot := s.eventSlot(ref)
	if s.mux.members[s.id] == s && ref > slot.ref {
		*slot = eventArgsSlot{s.group, ref, cachedEventArgs{raw, entry}}
	}
}

func (c *conn) loadEventArgsRef(ref uint64, drop bool) (cachedEventArgs, bool) {
	s := c.nc.(*packedMember)
	packedCells.Lock()
	defer packedCells.Unlock()
	slot := s.eventSlot(ref)
	if slot.group != s.group || slot.ref != ref || slot.body.raw == nil {
		return cachedEventArgs{}, false
	}
	body := slot.body
	if drop {
		slot.body = cachedEventArgs{}
	}
	return body, true
}

func (c *conn) releaseEventArgsRef(ref uint64) {
	if !c.isPacked() {
		return
	}
	s := c.nc.(*packedMember)
	packedCells.Lock()
	defer packedCells.Unlock()
	slot := s.eventSlot(ref)
	if ref > slot.ref || ref == slot.ref && slot.group == s.group {
		*slot = eventArgsSlot{group: s.group, ref: ref}
	}
}

func (m *packedCell) publish(group uint32, data []byte) error {
	var frame struct {
		Type   string `json:"type"`
		Notify struct {
			Method string `json:"method"`
			Args   struct {
				Revision uint64            `json:"state_revision"`
				State    *stateFields      `json:"state"`
				Pages    []json.RawMessage `json:"pages"`
				Members  []struct {
					Stream uint32 `json:"stream"`
					Page   int    `json:"page"`
				} `json:"members"`
			} `json:"args"`
		} `json:"notify"`
	}
	if err := json.UnmarshalFrame(data, &frame); err != nil {
		return err
	}
	update := &frame.Notify.Args
	if frame.Type != msgNotify || frame.Notify.Method != "state_update" || update.Revision == 0 || update.Members == nil {
		return errors.New("invalid cell state publication")
	}
	if update.State != nil {
		// setHostTheme keeps this slice globally; it must not pin a frame containing other members' log pages.
		update.State.Theme = bytes.Clone(update.State.Theme)
	}
	for _, recipient := range update.Members {
		if recipient.Page < 0 || recipient.Page > len(update.Pages) {
			return errors.New("invalid cell state page")
		}
	}
	for _, recipient := range update.Members {
		s := m.member(recipient.Stream, cellBroadcast)
		if s == nil || s.group != group {
			continue
		}
		state := &packedState{revision: update.Revision, shared: update.State}
		if recipient.Page != 0 {
			state.page = update.Pages[recipient.Page-1]
		}
		if err := s.receive(nil, state); err != nil {
			if s.detach(err, true) {
				_ = s.write(nil)
			}
		}
	}
	return nil
}

type stateUpdatePayload struct {
	State stateFields `json:"state"`
}

type stateFields struct {
	HasUI *bool `json:"hasUI"`
	// Frontend and UIAbilities are omitted when absent. A shared snapshot always replaces them, a private page does not.
	Frontend bool            `json:"frontend"`
	Model    json.RawMessage `json:"model"`
	Session  json.RawMessage `json:"session"`
	Theme    json.RawMessage `json:"theme"`
	// Keybindings and TerminalCapabilities install the host's effective pi-tui globals.
	Keybindings          json.RawMessage `json:"keybindings"`
	TerminalCapabilities json.RawMessage `json:"terminalCapabilities"`
	// ToolsExpanded is always sent by the host; a state without it (a test host) changes nothing.
	ToolsExpanded *bool           `json:"toolsExpanded"`
	Settings      json.RawMessage `json:"settings"`
	McpServers    json.RawMessage `json:"mcpServers"`
	FooterData    *footerDataWire `json:"footerData"`
	UIAbilities   json.RawMessage `json:"uiAbilities"`
}

func (e *Extension) stateUpdate(n *notifyMsg) (stateUpdatePayload, bool) {
	var payload stateUpdatePayload
	if n.cell == nil {
		err := unmarshalFrameMember(n.Args, &payload)
		return payload, err == nil
	}
	if n.cell.shared == nil {
		// The shared session identity is unchanged. A private log append must not replay an earlier UI, settings or MCP snapshot.
		e.session.applySessionUpdate(n.cell.page)
		return payload, false
	}
	payload.State = *n.cell.shared
	if n.cell.page != nil {
		payload.State.Session = n.cell.page
	}
	return payload, true
}
