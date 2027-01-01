package sdk

import (
	"runtime"
	"testing"
	"weak"
)

// Two routes have independent handler queues. A late store and a late release
// must not evict the new owner of a slot, or restore a released body.
func TestEventRefDelayedFrames(t *testing.T) {
	path, accepted := listenForReport(t)
	first := packedTestMember(t, "pig-cell:1:1:"+path).conn
	host := <-accepted
	defer func() { _ = host.Close() }()
	other := packedTestMember(t, "pig-cell:2:2:"+path).conn
	for _, id := range []uint64{9, 10, 11, 12, 13, 14, 15, 16} {
		first.storeEventArgsRef(id, []byte(`{"turn":"old"}`), eventArgsMemoEntry{})
	}
	// Slot 3 (group 1, ref 10) has been released at the host, but the
	// receiver still holds it when the next occupant arrives on group 2.
	other.storeEventArgsRef(17, []byte(`{"turn":"new"}`), eventArgsMemoEntry{})
	first.releaseEventArgsRef(10)
	first.storeEventArgsRef(10, []byte(`{"turn":"late"}`), eventArgsMemoEntry{})
	if _, ok := first.loadEventArgsRef(9, false); !ok {
		t.Fatal("lost another live dispatch")
	}
	if _, ok := first.loadEventArgsRef(10, false); ok {
		t.Fatal("resurrected a released body")
	}
	if got, ok := other.loadEventArgsRef(17, true); !ok || string(got.raw) != `{"turn":"new"}` {
		t.Fatal("lost the new occupant")
	}
}

// An interrupted dispatch may lose the release with its stream. A still-running
// process must not keep the retired session's potentially huge event around.
func TestReviewOnceRetiredGroup(t *testing.T) {
	path, accepted := listenForReport(t)
	first := packedTestMember(t, "pig-cell:1:1:"+path).conn
	host := <-accepted
	defer func() { _ = host.Close() }()
	second := packedTestMember(t, "pig-cell:2:1:"+path).conn
	other := packedTestMember(t, "pig-cell:3:3:"+path).conn
	store := func(c *conn) weak.Pointer[byte] {
		body := make([]byte, 1<<20)
		c.storeEventArgsRef(1, body, eventArgsMemoEntry{})
		return weak.Make(&body[0])
	}
	retired, live := store(first), store(other)
	writePackedFrame(t, host, cellEOF|1, "")
	<-first.done
	runtime.GC()
	if retired.Value() == nil {
		t.Fatal("released before the sibling could read it")
	}
	writePackedFrame(t, host, cellEOF|2, "")
	<-second.done
	runtime.GC()
	if retired.Value() != nil {
		t.Error("retired group's 1 MiB body still retained after the last EOF")
	}
	if live.Value() == nil {
		t.Error("retiring another session released the live session's copy")
	}
}
