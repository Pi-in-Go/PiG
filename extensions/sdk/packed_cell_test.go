package sdk

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func writePackedFrame(t *testing.T, host net.Conn, route uint32, data string) {
	t.Helper()
	_ = host.SetWriteDeadline(time.Now().Add(5 * time.Second))
	frame := make([]byte, 8, len(data)+8)
	binary.BigEndian.PutUint32(frame, uint32(len(data)+4))
	binary.BigEndian.PutUint32(frame[4:], route)
	if _, err := host.Write(append(frame, data...)); err != nil {
		t.Fatal(err)
	}
}

func readPackedFrame(t *testing.T, host net.Conn) (uint32, envelope) {
	t.Helper()
	_ = host.SetReadDeadline(time.Now().Add(5 * time.Second))
	var header [8]byte
	if _, err := io.ReadFull(host, header[:]); err != nil {
		t.Fatal(err)
	}
	size, route := binary.BigEndian.Uint32(header[:]), binary.BigEndian.Uint32(header[4:])
	if size < 4 || size > MaxFrameSize+4 || (size == 4) != (route&cellEOF == cellEOF) {
		t.Fatalf("invalid cell frame size %d route %d", size, route)
	}
	var env envelope
	if size > 4 {
		data := make([]byte, size-4)
		if _, err := io.ReadFull(host, data); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &env); err != nil {
			t.Fatalf("decode cell route %d: %v", route, err)
		}
	}
	return route, env
}

func TestPackedCellFactoryAndPark(t *testing.T) {
	path, accepted := listenForReport(t)
	address := "pig-cell:1:1:" + path
	t.Setenv("PIG_EXT_SOCKET", address)
	factory, err := factoryConnection()
	if err != nil {
		t.Fatal(err)
	}
	host := <-accepted
	defer func() { _ = host.Close() }()
	pending, err := factory.beginCallFor("", "parseDate", "now")
	if err != nil {
		t.Fatal(err)
	}
	route, call := readPackedFrame(t, host)
	if route != 1 || call.Type != msgCall {
		t.Fatalf("factory sent %s on %d", call.Type, route)
	}
	writePackedFrame(t, host, 1, `{"type":"call_result","id":"`+call.ID+`","call_result":{"result":{"ms":16}}}`)
	if result, err := factory.waitCall(pending); err != nil || string(result.Result) != `{"ms":16}` {
		t.Fatalf("factory reply %v, %v", result, err)
	}
	ext := New("first")
	done := make(chan error, 1)
	go func() { done <- ext.RunWithSocket(address) }()
	if route, env := readPackedFrame(t, host); route != 1 || env.Type != msgRegister || factory.cellMember(1) != ext {
		t.Fatalf("factory connection not adopted: route %d type %s", route, env.Type)
	}
	writePackedFrame(t, host, 1, `{"type":"ready","ready":{"cwd":"/cell"}}`)
	for _, id := range []int{2, 3} {
		failed := fmt.Sprintf("pig-cell:%d:1:%s", id, path)
		if id == 2 {
			t.Setenv("PIG_EXT_SOCKET", failed)
			if _, err := factoryConnection(); err != nil {
				t.Fatal(err)
			}
		}
		if err := ReportLoadFailure(failed); err != nil {
			t.Fatal(err)
		}
		if route, _ := readPackedFrame(t, host); route != cellEOF|uint32(id) {
			t.Fatalf("failed member %d closed route %d", id, route)
		}
	}
	writePackedFrame(t, host, cellPing|1, `{"type":"ping","ping":{"nonce":"live"}}`)
	if route, env := readPackedFrame(t, host); route != 1 || env.Pong == nil || env.Pong.Nonce != "live" {
		t.Fatalf("sibling heartbeat: %d %+v", route, env)
	}
	writePackedFrame(t, host, 1, `{"type":"shutdown"}`)
	if err := awaitResult(t, done); err != nil {
		t.Fatal(err)
	}
	if route, _ := readPackedFrame(t, host); route != cellEOF|1 || factory.cellMember(1) != nil {
		t.Fatalf("retired member still present or missing EOF: %d", route)
	}
	// A parked process has no remaining logical stream. Its next generation still uses the original connection.
	go func() { done <- New("readmitted").RunWithSocket("pig-cell:4:4:" + path) }()
	if route, env := readPackedFrame(t, host); route != 4 || env.Type != msgRegister {
		t.Fatalf("readmission without a factory helper: route %d type %s", route, env.Type)
	}
	writePackedFrame(t, host, 4, `{"type":"shutdown"}`)
	if err := awaitResult(t, done); err != nil {
		t.Fatal(err)
	}
	if route, _ := readPackedFrame(t, host); route != cellEOF|4 {
		t.Fatalf("readmission closed route %d", route)
	}
	select {
	case extra := <-accepted:
		_ = extra.Close()
		t.Fatal("second physical connection")
	default:
	}
}

func packedTestMember(t *testing.T, address string) *Extension {
	t.Helper()
	nc, err := dialHostSocket(address)
	if err != nil {
		t.Fatal(err)
	}
	e := New(address)
	e.conn = newConn(nc)
	e.conn.start()
	adoptHelperConn(e.conn, address, e)
	t.Cleanup(func() {
		releaseHelperConn(e.conn)
		_ = nc.Close()
	})
	return e
}

func TestPackedCellPublicationPrecedesSegment(t *testing.T) {
	path, accepted := listenForReport(t)
	lead := packedTestMember(t, "pig-cell:1:1:"+path)
	host := <-accepted
	defer func() { _ = host.Close() }()
	tail := packedTestMember(t, "pig-cell:2:1:"+path)
	other := packedTestMember(t, "pig-cell:3:3:"+path)
	if lead.conn.cellID() != 1 || lead.conn.cellMember(2) != tail || lead.conn.cellMember(3) != nil {
		t.Fatal("member lookup crossed admission groups")
	}
	lead.session.subscribed.Store(true)
	tail.session.subscribed.Store(true)
	writePackedFrame(t, host, cellBroadcast|1, `{"type":"notify","notify":{"method":"state_update","args":{"state_revision":1,"state":{"model":{"id":"m","provider":"cloud"},"frontend":true,"settings":{"level":"high"}},"members":[{"stream":1,"page":1},{"stream":2,"page":2},{"stream":3}],"pages":[{"sessionId":"s","sessionName":"name","entryCount":1,"entriesAppended":[{"id":"a"}]},{"sessionId":"s","sessionName":"name","entryCount":1,"entriesAppended":[{"id":"b"}]}]}}}`)
	writePackedFrame(t, host, cellBroadcast|1, `{"type":"notify","notify":{"method":"state_update","args":{"state_revision":2,"members":[{"stream":2,"page":1}],"pages":[{"sessionId":"s","entryCount":2,"entriesAppended":[{"id":"c"}]}]}}}`)
	writePackedFrame(t, host, cellBroadcast|1, `{"type":"notify","notify":{"method":"state_update","args":{"state_revision":1,"members":[{"stream":2}],"state":{"model":null}}}}`)
	writePackedFrame(t, host, 1, `{"type":"request","id":"event","request":{"method":"event","segment":[[2,1]]}}`)
	lead.applyQueuedNotify(<-lead.conn.incoming)
	if env := <-lead.conn.incoming; env.Type != msgRequest || tail.conn.notifications.Load() != 2 || other.conn.notifications.Load() != 0 {
		t.Fatalf("out-of-order fanout: lead %s, tail %d, other %d", env.Type, tail.conn.notifications.Load(), other.conn.notifications.Load())
	}
	tail.applyQueuedNotify(<-tail.conn.incoming)
	tail.applyQueuedNotify(<-tail.conn.incoming)
	for _, e := range []*Extension{lead, tail} {
		if !e.frontend || e.modelProvider != "cloud" || e.sessionName != "name" || string(e.settingsRaw) != `{"level":"high"}` {
			t.Fatalf("lost state after page publication: %v %s %s %s", e.frontend, e.modelProvider, e.sessionName, e.settingsRaw)
		}
	}
	if a, b := lead.session.entries, tail.session.entries; len(a) != 1 || string(a[0]) != `{"id":"a"}` || len(b) != 2 || string(b[0]) != `{"id":"b"}` || string(b[1]) != `{"id":"c"}` {
		t.Fatalf("member sessions mixed: %s %s", a, b)
	}
}

// All routes can be reserved before the first factory runs. A cancellation can reach the reader before the runner dials the member it retired.
func TestPackedCellCancelledBeforeAdmission(t *testing.T) {
	path, accepted := listenForReport(t)
	last := packedTestMember(t, "pig-cell:3:1:"+path).conn
	host := <-accepted
	defer func() { _ = host.Close() }()
	writePackedFrame(t, host, cellEOF|2, "")
	writePackedFrame(t, host, cellPing|3, `{"type":"ping","ping":{"nonce":"after"}}`)
	if route, env := readPackedFrame(t, host); route != 3 || env.Pong == nil {
		t.Fatalf("heartbeat: route %d, %+v", route, env)
	}
	first := packedTestMember(t, "pig-cell:1:1:"+path)
	if last.cellMember(1) != first {
		t.Fatal("unrelated out-of-order admission rejected")
	}
	if nc, err := dialHostSocket("pig-cell:2:1:" + path); err == nil {
		_ = nc.Close()
		t.Fatal("cancelled admission reopened and would wait forever for ready")
	}
}

func TestPackedCellBadEnvelopeIsLocal(t *testing.T) {
	path, accepted := listenForReport(t)
	first := packedTestMember(t, "pig-cell:1:1:"+path).conn
	host := <-accepted
	defer func() { _ = host.Close() }()
	other := packedTestMember(t, "pig-cell:2:2:"+path).conn
	writePackedFrame(t, host, cellBroadcast|1, `{"type":"notify","notify":{"method":"state_update","args":{"state_revision":1,"members":[{"stream":1,"page":1}]}}}`)
	if route, _ := readPackedFrame(t, host); route != cellEOF|1 {
		t.Fatalf("malformed broadcast closed %d", route)
	}
	<-first.done
	writePackedFrame(t, host, cellPing|2, `{"type":"ping","ping":{"nonce":"other"}}`)
	if route, env := readPackedFrame(t, host); route != other.cellID() || env.Pong == nil {
		t.Fatalf("other generation lost: %d, %+v", route, env)
	}
}

func TestPackedCellConcurrentCallsStayOnTheirRoutes(t *testing.T) {
	path, accepted := listenForReport(t)
	first := packedTestMember(t, "pig-cell:1:1:"+path).conn
	host := <-accepted
	defer func() { _ = host.Close() }()
	second := packedTestMember(t, "pig-cell:2:1:"+path).conn
	type sent struct {
		c    *conn
		call pendingCall
		err  error
	}
	calls := make(chan sent, 2)
	for _, c := range []*conn{first, second} {
		go func() {
			args := strings.Repeat(fmt.Sprint(c.cellID()), 130<<10)
			call, err := c.beginCallFor("", "large", args)
			calls <- sent{c, call, err}
		}()
	}
	for range 2 {
		route, env := readPackedFrame(t, host)
		if env.Call == nil || string(env.Call.Args) != `"`+strings.Repeat(fmt.Sprint(route), 130<<10)+`"` {
			t.Fatalf("interleaved body on route %d", route)
		}
		writePackedFrame(t, host, route, fmt.Sprintf(`{"type":"call_result","id":%q,"call_result":{"result":%d}}`, env.ID, route))
		writePackedFrame(t, host, cellEOF|route, "")
	}
	for range 2 {
		s := <-calls
		if s.err != nil {
			t.Fatal(s.err)
		}
		<-s.c.done
		result, err := s.c.waitCall(s.call)
		if err != nil || result == nil || string(result.Result) != fmt.Sprint(s.c.cellID()) {
			t.Fatalf("lost or misrouted final reply for %d: %v, %v", s.c.cellID(), result, err)
		}
	}
}

func TestPackedCellMemberAndTransportFailure(t *testing.T) {
	path, accepted := listenForReport(t)
	first := packedTestMember(t, "pig-cell:1:1:"+path).conn
	host := <-accepted
	defer func() { _ = host.Close() }()
	second := packedTestMember(t, "pig-cell:2:1:"+path).conn
	if _, err := dialHostSocket("pig-cell:1:1:" + path); err == nil {
		t.Fatal("duplicate active route accepted")
	}
	pending, err := first.beginCallFor("", "read", nil)
	if err != nil {
		t.Fatal(err)
	}
	readPackedFrame(t, host)
	writePackedFrame(t, host, cellEOF|1, "")
	if _, err := first.waitCall(pending); !errors.Is(err, io.EOF) {
		t.Fatalf("member EOF: %v", err)
	}
	writePackedFrame(t, host, 1, "late reply")
	writePackedFrame(t, host, 2, `{"type":"ping","ping":{"nonce":"next"}}`)
	if route, env := readPackedFrame(t, host); route != 2 || env.Pong == nil || env.Pong.Nonce != "next" {
		t.Fatalf("lost live sibling: %d %+v", route, env)
	}
	pending, err = second.beginCallFor("", "waiting", nil)
	if err != nil {
		t.Fatal(err)
	}
	readPackedFrame(t, host)
	var oversized [8]byte
	binary.BigEndian.PutUint32(oversized[:], MaxFrameSize+5)
	binary.BigEndian.PutUint32(oversized[4:], 2)
	if _, err := host.Write(oversized[:]); err != nil {
		t.Fatal(err)
	}
	if _, err := second.waitCall(pending); err == nil || !strings.Contains(err.Error(), "invalid cell frame size") {
		t.Fatalf("lost transport error: %v", err)
	}
	expectEOF(t, host)
}

func TestPackedCellStalledMemberDoesNotBlockSiblingOrPing(t *testing.T) {
	path, accepted := listenForReport(t)
	stalled := packedTestMember(t, "pig-cell:1:1:"+path)
	host := <-accepted
	defer func() { _ = host.Close() }()
	sibling := packedTestMember(t, "pig-cell:2:1:"+path)

	const burst = 64 // exceeds the 16-slot incoming channel and old 32-frame stall point
	for i := range burst {
		writePackedFrame(t, host, 1, fmt.Sprintf(`{"type":"notify","notify":{"method":"burst","args":{"i":%d}}}`, i))
	}

	writePackedFrame(t, host, cellPing|2, `{"type":"ping","ping":{"nonce":"alive"}}`)
	if route, env := readPackedFrame(t, host); route != 2 || env.Pong == nil || env.Pong.Nonce != "alive" {
		t.Fatalf("stalled member starved sibling pong: route=%d env=%+v", route, env)
	}

	writePackedFrame(t, host, 2, `{"type":"notify","notify":{"method":"sibling","args":{"ok":true}}}`)
	select {
	case env := <-sibling.conn.incoming:
		if env.Notify == nil || env.Notify.Method != "sibling" {
			t.Fatalf("unexpected sibling frame: %+v", env)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stalled member blocked sibling frame delivery")
	}

	for i := range burst {
		select {
		case env := <-stalled.conn.incoming:
			if env.Notify == nil || env.Notify.Method != "burst" {
				t.Fatalf("frame %d = %+v", i, env)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out draining stalled member frame %d", i)
		}
	}
}

func TestPackedCellBacklogOverflowClosesOnlyStalledMember(t *testing.T) {
	path, accepted := listenForReport(t)
	stalled := packedTestMember(t, "pig-cell:1:1:"+path)
	host := <-accepted
	defer func() { _ = host.Close() }()
	sibling := packedTestMember(t, "pig-cell:2:1:"+path)

	go func() {
		for i := range cap(stalled.conn.incoming) + maxCellBacklogFrames + 1 {
			writePackedFrame(t, host, 1, fmt.Sprintf(`{"type":"notify","notify":{"method":"flood","args":{"i":%d}}}`, i))
		}
	}()

	if route, _ := readPackedFrame(t, host); route != cellEOF|1 {
		t.Fatalf("overflow closed route %d, want %d", route, cellEOF|1)
	}
	select {
	case <-stalled.conn.done:
	case <-time.After(2 * time.Second):
		t.Fatal("stalled member did not close after backlog overflow")
	}

	writePackedFrame(t, host, cellPing|2, `{"type":"ping","ping":{"nonce":"healthy"}}`)
	if route, env := readPackedFrame(t, host); route != 2 || env.Pong == nil || env.Pong.Nonce != "healthy" {
		t.Fatalf("sibling ping failed after peer overflow: route=%d env=%+v", route, env)
	}
	writePackedFrame(t, host, 2, `{"type":"notify","notify":{"method":"after"}}`)
	select {
	case env := <-sibling.conn.incoming:
		if env.Notify == nil || env.Notify.Method != "after" {
			t.Fatalf("unexpected sibling frame: %+v", env)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("sibling did not receive frame after peer overflow")
	}
}
