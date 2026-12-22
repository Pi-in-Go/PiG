package subprocess

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
)

// A fused extension (D31) uses the same framed byte stream as a socket. The SDK identifies it by ReadFrameParts, which also enables sharing decoded event arguments across fused handlers.
type fusedExtConn struct {
	net.Conn
	header [4]byte
	// A byte reader may consume the header and payload over several calls.
	pendingHeader []byte
	remaining     int
}

func newFusedConn() (net.Conn, *fusedExtConn) {
	host, ext := net.Pipe()
	return host, &fusedExtConn{Conn: ext}
}

// ReadFrameParts returns one complete, independently owned envelope. The SDK may keep raw members after the writer has recycled its frame.
func (c *fusedExtConn) ReadFrameParts() (shell, args []byte, err error) {
	size, err := c.readSize()
	if err != nil {
		return nil, nil, err
	}
	shell = make([]byte, size)
	if _, err := io.ReadFull(c.Conn, shell); err != nil {
		return nil, nil, err
	}
	return shell, nil, nil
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
