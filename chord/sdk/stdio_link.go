// SPDX-License-Identifier: MIT

package sdk

import (
	"bufio"
	"encoding/binary"
	"io"
	"sync"

	"github.com/Pi-in-Go/PiG/chord/next/link"
)

// maxFrameBytes bounds a single framed protocol v6 message on stdio pipes (64 MiB).
const maxFrameBytes = 64 * 1024 * 1024

// StreamLink implements chord/next/link.Link over an arbitrary byte stream pair
// (such as stdin/stdout pipes) using 4-byte big-endian length-prefixed framing.
//
// Messages arriving before OnMessage is registered are queued and delivered in
// strict arrival order once the listener is attached.
type StreamLink struct {
	writeMu sync.Mutex
	writer  io.WriteCloser
	closer  io.Closer

	mu            sync.Mutex
	closed        bool
	ending        bool
	draining      bool
	listener      func([]byte)
	queued        [][]byte
	closeListener func()
	done          chan struct{}
	doneOnce      sync.Once
}

var _ link.Link = (*StreamLink)(nil)

// NewStreamLink creates a framed Link reading from r and writing to w.
// If r also implements io.Closer, Close closes it as well as w.
func NewStreamLink(r io.Reader, w io.WriteCloser) *StreamLink {
	var rc io.Closer
	if c, ok := r.(io.Closer); ok {
		rc = c
	}
	sl := &StreamLink{
		writer: w,
		closer: rc,
		done:   make(chan struct{}),
	}
	//portlint:allow golifetime exits when r reaches EOF or Close() closes r
	go sl.readLoop(r)
	return sl
}

// Done returns a channel that is closed when the link closes.
func (s *StreamLink) Done() <-chan struct{} {
	return s.done
}

// Send writes one length-prefixed frame to the underlying writer.
func (s *StreamLink) Send(message []byte) {
	if len(message) > maxFrameBytes {
		s.Close()
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()

	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(message)))

	s.writeMu.Lock()
	if s.writer == nil {
		s.writeMu.Unlock()
		return
	}
	_, err := s.writer.Write(hdr[:])
	if err == nil && len(message) > 0 {
		_, err = s.writer.Write(message)
	}
	s.writeMu.Unlock()
	if err != nil {
		s.Close()
	}
}

// OnMessage registers the single incoming-message listener and drains any queued frames first.
func (s *StreamLink) OnMessage(listener func(message []byte)) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.listener = listener
	if s.draining {
		s.mu.Unlock()
		return
	}
	s.draining = true
	handedOver := false
	defer func() {
		if !handedOver {
			s.mu.Lock()
			s.draining = false
			s.queued = nil
			var onClose func()
			if s.ending {
				onClose = s.closeLocked()
			}
			s.mu.Unlock()
			if onClose != nil {
				onClose()
			}
		}
	}()
	for {
		if s.closed || s.listener == nil || len(s.queued) == 0 {
			if len(s.queued) == 0 {
				s.queued = nil
			}
			s.draining = false
			var onClose func()
			if s.ending {
				onClose = s.closeLocked()
			}
			s.mu.Unlock()
			handedOver = true
			if onClose != nil {
				onClose()
			}
			return
		}
		msg, current := s.queued[0], s.listener
		s.queued[0] = nil
		s.queued = s.queued[1:]
		s.mu.Unlock()
		current(msg)
		s.mu.Lock()
	}
}

// OnClose registers the close listener; invokes it immediately if already closed.
func (s *StreamLink) OnClose(listener func()) {
	if listener == nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		listener()
		return
	}
	s.closeListener = listener
	s.mu.Unlock()
}

// Closed reports whether the link is closed.
func (s *StreamLink) Closed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// Close closes the link and its underlying stream(s). Idempotent.
func (s *StreamLink) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	onClose := s.closeLocked()
	s.mu.Unlock()

	s.closeStreams()
	if onClose != nil {
		onClose()
	}
}

func (s *StreamLink) closeStreams() {
	s.writeMu.Lock()
	w := s.writer
	s.writer = nil
	s.writeMu.Unlock()
	if w != nil {
		_ = w.Close()
	}
	if s.closer != nil {
		_ = s.closer.Close()
	}
}

func (s *StreamLink) closeLocked() func() {
	s.doneOnce.Do(func() { close(s.done) })
	s.closed = true
	s.ending = false
	onClose := s.closeListener
	s.listener = nil
	s.closeListener = nil
	s.queued = nil
	return onClose
}

func (s *StreamLink) deliver(msg []byte) {
	s.mu.Lock()
	if s.closed || s.ending {
		s.mu.Unlock()
		return
	}
	listener := s.listener
	if listener == nil || s.draining {
		s.queued = append(s.queued, msg)
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	listener(msg)
}

func (s *StreamLink) ended() {
	s.mu.Lock()
	if s.closed || s.ending {
		s.mu.Unlock()
		return
	}
	if s.draining {
		s.ending = true
		s.mu.Unlock()
		return
	}
	onClose := s.closeLocked()
	s.mu.Unlock()

	s.closeStreams()
	if onClose != nil {
		onClose()
	}
}

func (s *StreamLink) readLoop(r io.Reader) {
	br := bufio.NewReaderSize(r, 64*1024)
	var hdr [4]byte
	for {
		if _, err := io.ReadFull(br, hdr[:]); err != nil {
			s.ended()
			return
		}
		n := binary.BigEndian.Uint32(hdr[:])
		if n > maxFrameBytes {
			s.ended()
			return
		}
		payload := make([]byte, n)
		if n > 0 {
			if _, err := io.ReadFull(br, payload); err != nil {
				s.ended()
				return
			}
		}
		s.deliver(payload)
	}
}
