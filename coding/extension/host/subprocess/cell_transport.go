package subprocess

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"runtime"
	"sync/atomic"
	"time"
)

// Each frame is BE32(4 + JSON length), BE32(route), then the unchanged envelope. The high bits distinguish scope, IO-worker ping and EOF; the remaining bits identify a never-reused admission, not a member name.
const (
	cellBroadcast uint32 = 1 << 30
	cellPing      uint32 = 2 << 30
	cellEOF       uint32 = 3 << 30
	cellIDMask           = cellBroadcast - 1
)

type socketCellTransport struct {
	wire   net.Conn
	reader *bufio.Reader
	header [8]byte // sole reader

	// The cell's writeMu covers the entire write, including partial writes.
	writeHeader [8]byte
	batch       net.Buffers
}

func (m *cellSocket) start(wire net.Conn, exited <-chan struct{}) {
	// Darwin's default 8 KiB Unix socket buffer stalls the shared writer
	// several times per ready frame. Request room for a burst of frames
	// once per physical cell; correctness doesn't depend on the granted size.
	if socket, ok := wire.(*net.UnixConn); ok && runtime.GOOS == "darwin" {
		_ = socket.SetWriteBuffer(1 << 20)
	}
	m.serve(&socketCellTransport{wire: wire, reader: bufio.NewReaderSize(wire, readBufferBytes)}, exited)
}

func (t *socketCellTransport) close() { _ = t.wire.Close() }

func (t *socketCellTransport) liveness(exited, done <-chan struct{}) {
	select {
	case <-exited:
		// Windows may not deliver EOF. Allow the reader to drain frames already sent before waking a pending read.
		_ = t.wire.SetReadDeadline(time.Now().Add(peerExitGrace))
	case <-done:
	}
}

func (t *socketCellTransport) readFrame(accept func(id uint32, eof bool) (bool, error)) (*frameBuffer, error) {
	for {
		if _, err := io.ReadFull(t.reader, t.header[:]); err != nil {
			return nil, err
		}
		size, route := binary.BigEndian.Uint32(t.header[:]), binary.BigEndian.Uint32(t.header[4:])
		kind := route & cellEOF
		// pig additive (D20): size counts the four route bytes before the payload; an EOF frame has only those.
		if size < 4 || size > MaxFrameSize+4 || (kind != 0 && kind != cellEOF) || (size == 4) != (kind == cellEOF) {
			return nil, fmt.Errorf("invalid cell frame size %d route %d", size, route)
		}
		live, err := accept(route&cellIDMask, kind == cellEOF)
		if err != nil {
			return nil, err
		}
		if !live {
			if _, err := t.reader.Discard(int(size - 4)); err != nil {
				return nil, err
			}
			continue
		}
		if kind == cellEOF {
			return nil, nil
		}
		return readFrameBuffer(t.reader, int(size-4))
	}
}

func (t *socketCellTransport) writeFrame(route uint32, prefix, args, suffix []byte, progress *atomic.Uint64) error {
	header := &t.writeHeader
	binary.BigEndian.PutUint32(header[:], uint32(4+len(prefix)+len(args)+len(suffix)))
	binary.BigEndian.PutUint32(header[4:], route)
	return writeFrameParts(t.wire, &t.batch, header[:], prefix, args, suffix, progress)
}

// The caller holds the physical writer lock until every chunk is written or the transport is closed. A partial frame cannot be abandoned and the stream resynchronized.
func writeFrameParts(wire net.Conn, batch *net.Buffers, cellHeader, prefix, args, suffix []byte, progress *atomic.Uint64) error {
	parts := [3][]byte{prefix, args, suffix}
	remaining := parts[:]
	if cellHeader != nil {
		*batch = append(*batch, cellHeader)
	}
	for len(remaining) != 0 {
		size := 0
		for len(remaining) != 0 && size < writeChunk {
			part := remaining[0]
			n := min(len(part), writeChunk-size)
			if n != 0 {
				*batch = append(*batch, part[:n])
				size += n
			}
			if n == len(part) {
				remaining = remaining[1:]
			} else {
				remaining[0] = part[n:]
			}
		}
		if len(*batch) == 0 {
			break
		}
		if cellHeader != nil {
			// A cancelled member cannot close a healthy sibling's socket. Bound a wedged physical writer independently of the member's heartbeat.
			_ = wire.SetWriteDeadline(time.Now().Add(defaultHeartbeatTimeout))
		}
		// WriteTo consumes the vector. Reuse its storage, not references to the caller's frame.
		chunk := *batch
		n, err := batch.WriteTo(wire)
		clear(chunk)
		*batch = chunk[:0]
		if progress != nil {
			progress.Add(uint64(n))
		}
		if err == nil && n != int64(size+len(cellHeader)) {
			err = io.ErrShortWrite
		}
		if err != nil {
			_ = wire.Close()
			return err
		}
		cellHeader = cellHeader[:0]
	}
	return nil
}
