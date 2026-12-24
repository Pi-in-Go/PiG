package subprocess

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func reserveCellStream(t *testing.T, m *cellSocket, h *Host, name string, group *cellGroup) *cellStream {
	t.Helper()
	me := &managedExt{config: ExtConfig{Name: name}, packedProcess: new(packedProcessState)}
	s, err := m.reserve(h, me, group)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func cellTestFrame(route uint32, payload string) []byte {
	data := binary.BigEndian.AppendUint32(nil, uint32(4+len(payload)))
	data = binary.BigEndian.AppendUint32(data, route)
	return append(data, payload...)
}

func TestCellTransportRejectsInvalidFrames(t *testing.T) {
	for _, tc := range []struct {
		name        string
		size, route uint32
		want        string
	}{
		{"short length", 3, 1, "invalid cell frame"},
		{"oversized", MaxFrameSize + 5, 1, "invalid cell frame"},
		{"empty envelope", 4, 1, "invalid cell frame"},
		{"EOF with payload", 5, cellEOF | 1, "invalid cell frame"},
		{"inbound broadcast", 5, cellBroadcast | 1, "invalid cell frame"},
		{"inbound ping", 5, cellPing | 1, "invalid cell frame"},
		{"zero route", 5, 0, "unassigned cell route"},
		{"future route", 5, 2, "unassigned cell route"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := new(cellSocket)
			s := reserveCellStream(t, m, new(Host), "live", new(cellGroup))
			wire, peer := net.Pipe()
			m.start(wire, t.Context().Done())
			// No body follows. Validation must fail on the header, not while trying to read or discard the payload.
			header := binary.BigEndian.AppendUint32(nil, tc.size)
			_, err := peer.Write(binary.BigEndian.AppendUint32(header, tc.route))
			_ = peer.Close()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.receive(t.Context()); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("read error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestMalformedCellPayloadFailsOnlyItsRoute(t *testing.T) {
	m, h, group := new(cellSocket), new(Host), new(cellGroup)
	bad := reserveCellStream(t, m, h, "bad", group)
	peer := reserveCellStream(t, m, h, "peer", group)
	wire, worker := net.Pipe()
	defer func() { _ = worker.Close() }()
	if err := worker.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	m.start(wire, t.Context().Done())
	bad.owner.Start(t.Context())
	result := make(chan error, 1)
	go func() {
		_, err := bad.owner.Request(t.Context(), &Envelope{Type: MsgRequest, Request: &RequestPayload{Method: MethodToolCall}})
		result <- err
	}()
	var header [8]byte
	if _, err := io.ReadFull(worker, header[:]); err != nil {
		t.Fatal(err)
	}
	if _, err := io.CopyN(io.Discard, worker, int64(binary.BigEndian.Uint32(header[:]))-4); err != nil {
		t.Fatal(err)
	}
	send := func(id uint32, data string) {
		t.Helper()
		if _, err := worker.Write(cellTestFrame(id, data)); err != nil {
			t.Fatal(err)
		}
	}
	send(bad.id, `{"`+strings.Repeat("x", readBufferBytes)+`":!}`)
	// Do not read the host's EOF yet: backpressure on it must not stall
	// inbound sibling delivery. Late responses never revive this request.
	send(bad.id, `{"type":"response","id":"late","response":{}}`)
	send(peer.id, `{"type":"response","id":"peer","response":{}}`)
	reply := func(s *cellStream, id string) {
		t.Helper()
		env, err := s.receive(t.Context())
		if err != nil || env.ID != id {
			t.Fatalf("route %d: %+v, %v", s.id, env, err)
		}
		releaseResponse(env)
	}
	reply(peer, "peer")
	if _, err := io.ReadFull(worker, header[:]); err != nil || !bytes.Equal(header[:], cellTestFrame(cellEOF|bad.id, "")) {
		t.Fatalf("expected only the failed route's EOF, got %x, %v", header, err)
	}
	if err := <-result; !errors.Is(err, errMalformedCellFrame) || len(err.Error()) > 128 {
		t.Fatalf("pending call: %v", err)
	}
	if err := bad.owner.Send(&Envelope{Type: MsgRequest}); !errors.Is(err, errMalformedCellFrame) {
		t.Fatalf("retired route accepted new work: %v", err)
	}
	replacement := reserveCellStream(t, m, h, "bad", new(cellGroup))
	send(bad.id|cellEOF, "")
	send(bad.id, "!")
	send(replacement.id, `{"type":"response","id":"new","response":{}}`)
	reply(replacement, "new")
}

func TestCellTransportTruncationFollowsCompleteReplies(t *testing.T) {
	m, h, group := new(cellSocket), new(Host), new(cellGroup)
	first := reserveCellStream(t, m, h, "first", group)
	second := reserveCellStream(t, m, h, "second", group)
	wire, peer := net.Pipe()
	m.start(wire, t.Context().Done())
	reply := cellTestFrame(first.id, `{"type":"response","id":"ok","response":{}}`)
	partial := cellTestFrame(second.id, `{"type":"response","id":"lost","response":{}}`)
	_, err := peer.Write(append(reply, partial[:len(partial)-1]...))
	_ = peer.Close()
	if err != nil {
		t.Fatal(err)
	}
	env, err := first.receive(t.Context())
	if err != nil || env.ID != "ok" {
		t.Fatalf("complete reply: %+v, %v", env, err)
	}
	releaseResponse(env)
	for _, stream := range []*cellStream{first, second} {
		if _, err := stream.receive(t.Context()); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("route %d: truncated payload error = %v", stream.id, err)
		}
	}
}

func TestCellTransportExitDrainsBeforeReadDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := new(cellSocket)
		s := reserveCellStream(t, m, new(Host), "live", new(cellGroup))
		wire, peer := net.Pipe()
		defer func() { _ = peer.Close() }()
		exited := make(chan struct{})
		m.start(wire, exited)
		close(exited)
		synctest.Wait()
		if _, err := peer.Write(cellTestFrame(s.id, `{"type":"response","id":"last","response":{}}`)); err != nil {
			t.Fatal(err)
		}
		env, err := s.receive(t.Context())
		if err != nil || env.ID != "last" {
			t.Fatalf("final reply: %+v, %v", env, err)
		}
		releaseResponse(env)
		if _, err := s.receive(t.Context()); !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("read without peer EOF after process exit: %v", err)
		}
	})
}

// A slow reader can take longer than one heartbeat to consume a frame. A stall in the middle of the next chunk must still close the wire and credit only bytes actually accepted.
func TestCellTransportRenewsWriteDeadlinePerChunk(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := new(cellSocket)
		s := reserveCellStream(t, m, new(Host), "writer", new(cellGroup))
		wire, peer := net.Pipe()
		defer func() { _ = peer.Close() }()
		m.start(wire, t.Context().Done())
		payload := `{"data":"` + strings.Repeat("x", writeChunk) + `"}`
		sent := make(chan error, 1)
		go func() { sent <- s.owner.sendCellCatalog(encodedEnvelope(payload)) }()
		want := cellTestFrame(cellBroadcast|s.group.id, payload)
		got := make([]byte, len(want)-1)
		for _, part := range [][]byte{got[:8+writeChunk], got[8+writeChunk:]} {
			time.Sleep(3 * defaultHeartbeatTimeout / 4)
			if _, err := io.ReadFull(peer, part); err != nil {
				t.Fatalf("slow reader cut off mid-frame: %v", err)
			}
		}
		if !bytes.Equal(got, want[:len(got)]) {
			t.Fatal("corrupt route, size or payload")
		}
		if err := <-sent; !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("stalled writer: %v", err)
		}
		if n := s.owner.writeProgress.Load(); n != uint64(len(got)) {
			t.Fatalf("credited %d bytes, peer received %d", n, len(got))
		}
		if _, err := peer.Read(got[:1]); !errors.Is(err, io.EOF) {
			t.Fatalf("partial write did not close transport: %v", err)
		}
	})
}

func TestCellTransportDetachReleasesBackpressure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, h, group := new(cellSocket), new(Host), new(cellGroup)
		blocked := reserveCellStream(t, m, h, "blocked", group)
		sibling := reserveCellStream(t, m, h, "sibling", group)
		wire, peer := net.Pipe()
		defer func() { _ = peer.Close() }()
		m.start(wire, t.Context().Done())
		// One small frame past the inbox waits in the backlog; a frame of the whole budget then has to wait for the member.
		small := cellTestFrame(blocked.id, `{"type":"notify","notify":{"method":"test"}}`)
		burst := bytes.Repeat(small, cap(blocked.inbox)+1)
		burst = append(burst, cellTestFrame(blocked.id, `{"type":"notify","notify":{"method":"test","args":"`+strings.Repeat("x", maxMemberBacklog)+`"}}`)...)
		burst = append(burst, cellTestFrame(sibling.id, `{"type":"response","id":"next","response":{}}`)...)
		written := make(chan error, 1)
		go func() { _, err := peer.Write(burst); written <- err }()
		synctest.Wait()
		if len(blocked.inbox) != cap(blocked.inbox) || len(blocked.backlog) != 1 || len(sibling.inbox) != 0 {
			t.Fatal("reader passed a member whose backlog budget is spent")
		}
		go blocked.detach()
		var header [8]byte
		if _, err := io.ReadFull(peer, header[:]); err != nil || !bytes.Equal(header[:], cellTestFrame(cellEOF|blocked.id, "")) {
			t.Fatalf("logical EOF: %x, %v", header, err)
		}
		env, err := sibling.receive(t.Context())
		if err != nil || env.ID != "next" {
			t.Fatalf("sibling reply: %+v, %v", env, err)
		}
		releaseResponse(env)
	})
}
