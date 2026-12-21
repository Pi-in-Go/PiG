package terminals

// A terminal's latest output for the agents' reads and waits: a bounded ring of
// raw bytes at absolute offsets since the program started (the machine's own
// offsets, so a read cursor stored before a restart still points at the same
// byte), with what fell out of it or never reached the server counted as skipped.
// Ports apps/p4/plugins/terminals/output-ring.ts.

import "sync"

// OutputRing keeps the last capacity bytes of a terminal's output, addressed by absolute offsets.
type OutputRing struct {
	mu     sync.Mutex
	buffer []byte
	// end is the absolute offset after the newest byte.
	end int
	// start is the absolute offset of the oldest byte kept.
	start int
}

// NewOutputRing allocates an OutputRing with capacity bytes.
func NewOutputRing(capacity int) *OutputRing {
	if capacity < 1 {
		capacity = 1
	}
	return &OutputRing{
		buffer: make([]byte, capacity),
	}
}

// End returns the offset after the newest byte.
func (r *OutputRing) End() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.end
}

// Start returns the offset of the oldest byte still kept.
func (r *OutputRing) Start() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.start
}

// Append appends data at the end; the oldest bytes are evicted once full.
func (r *OutputRing) Append(data []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	capacity := len(r.buffer)
	kept := data
	if len(data) > capacity {
		kept = data[len(data)-capacity:]
	}
	at := (r.end + len(data) - len(kept)) % capacity
	first := len(kept)
	if capacity-at < first {
		first = capacity - at
	}
	copy(r.buffer[at:at+first], kept[:first])
	if first < len(kept) {
		copy(r.buffer[:len(kept)-first], kept[first:])
	}
	r.end += len(data)
	if r.end-capacity > r.start {
		r.start = r.end - capacity
	}
}

// SkipTo moves the end forward to offset without bytes (output the server never got): everything before is gone.
func (r *OutputRing) SkipTo(offset int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if offset <= r.end {
		return
	}
	r.end = offset
	r.start = offset
}

// Since returns the bytes from from to the end, and skipped counts bytes after from the ring no longer has.
func (r *OutputRing) Since(from int) (out []byte, skipped int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	begin := from
	if r.start > begin {
		begin = r.start
	}
	if begin > r.end {
		begin = r.end
	}
	if r.start > from {
		skipped = r.start - from
	}
	length := r.end - begin
	capacity := len(r.buffer)
	at := begin % capacity
	out = make([]byte, length)
	first := length
	if capacity-at < first {
		first = capacity - at
	}
	copy(out[:first], r.buffer[at:at+first])
	if first < length {
		copy(out[first:], r.buffer[:length-first])
	}
	return out, skipped
}
