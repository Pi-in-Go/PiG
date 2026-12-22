package subprocess

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync/atomic"
)

// The pipe still orders the frames and owns backpressure, deadlines and shutdown. Only a peer reading by parts can take an immutable argument by reference (D31).
type fusedHostConn struct {
	net.Conn
	parts   atomic.Bool
	pending atomic.Pointer[fusedEvent]
}

type fusedEvent struct {
	host     *fusedHostConn
	args     []byte
	observed []byte
}

// Every request has a method, so the args member includes a comma.
func (e *fusedEvent) memberSize() int64 { return int64(len(`,"args":`)) + int64(len(e.args)) }

func (c *fusedHostConn) encodeEvent(env *Envelope) (*encodedFrame, error) {
	shell, request := *env, *env.Request
	args := request.Args
	request.Args = nil
	shell.Request = &request
	frame, err := encodeFrame(&shell)
	if err != nil {
		return nil, err
	}
	frame.fused = &fusedEvent{host: c, args: args[:len(args):len(args)]}
	return frame, nil
}

// A handoff occupies one ordinary write position. Count the argument as progress only once the SDK has accepted the frame.
func (c *Conn) writeFusedEvent(frame *encodedFrame, work bool) error {
	event := frame.fused
	c.noteLargeFrame(int(frame.payloadSize()))
	event.host.pending.Store(event)
	err := c.writeChunks(frame.buf.Bytes(), work)
	event.host.pending.Store(nil)
	if err == nil && work {
		c.writeProgress.Add(uint64(event.memberSize()))
	}
	return err
}

type fusedExtConn struct {
	net.Conn
	host   *fusedHostConn
	header [4]byte
	// A byte reader may consume the header and payload over several calls.
	pendingHeader []byte
	remaining     int
}

func newFusedConn() (net.Conn, *fusedExtConn) {
	h, ext := net.Pipe()
	host := &fusedHostConn{Conn: h}
	return host, &fusedExtConn{Conn: ext, host: host}
}

// ReadFrameParts returns one envelope and any separately held request args. Neither slice is recycled by the writer.
func (c *fusedExtConn) ReadFrameParts() (shell, args []byte, err error) {
	c.host.parts.Store(true)
	size, err := c.readSize()
	if err != nil {
		return nil, nil, err
	}
	// The single writer published the args before writing this header and cannot finish the write until we consume the nonempty envelope below.
	if event := c.host.pending.Load(); event != nil && size != 0 {
		args = event.args
	}
	shell = make([]byte, size)
	if _, err := io.ReadFull(c.Conn, shell); err != nil {
		return nil, nil, err
	}
	return shell, args, nil
}

// Read returns the length-prefixed stream to a byte reader. A peer uses either Read or ReadFrameParts.
func (c *fusedExtConn) Read(b []byte) (int, error) {
	if len(c.pendingHeader) == 0 && c.remaining == 0 {
		size, err := c.readSize()
		if err != nil {
			return 0, err
		}
		c.pendingHeader = c.header[:]
		c.remaining = size
	}
	if len(c.pendingHeader) != 0 {
		n := copy(b, c.pendingHeader)
		c.pendingHeader = c.pendingHeader[n:]
		return n, nil
	}
	n, err := c.Conn.Read(b[:min(len(b), c.remaining)])
	c.remaining -= n
	return n, err
}

func (c *fusedExtConn) readSize() (int, error) {
	if _, err := io.ReadFull(c.Conn, c.header[:]); err != nil {
		if errors.Is(err, io.ErrClosedPipe) {
			return 0, io.EOF
		}
		return 0, err
	}
	size := binary.BigEndian.Uint32(c.header[:])
	if size > MaxFrameSize {
		return 0, oversizedFrameError(int64(size))
	}
	return int(size), nil
}
