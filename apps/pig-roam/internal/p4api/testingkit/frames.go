package testingkit

import (
	"bytes"
	"sync"
)

// Chord binary link frame decoding and gating for tests
// (apps/p4/src/api/v1/testing/frames.ts).

const (
	frameKindMask        = 0x1f
	frameKindHold        = 1
	frameKindRelease     = 2
	frameKindCall        = 3
	frameKindFollow      = 19
	frameFingerprintSize = 8
)

// SentFrameKind identifies the kind of frame decoded by FrameOf.
type SentFrameKind string

const (
	SentFrameHold    SentFrameKind = "hold"
	SentFrameRelease SentFrameKind = "release"
	SentFrameCall    SentFrameKind = "call"
	SentFrameFollow  SentFrameKind = "follow"
	SentFrameOther   SentFrameKind = "other"
)

// SentHold describes a decoded hold frame.
type SentHold struct {
	ID       uint64 `json:"id"`
	Contract string `json:"contract"`
	Params   string `json:"params"`
}

// SentFrame describes a decoded binary link frame.
type SentFrame struct {
	Kind     SentFrameKind `json:"kind"`
	ID       uint64        `json:"id,omitempty"`
	Contract string        `json:"contract,omitempty"`
	Params   string        `json:"params,omitempty"`
}

// FrameOf decodes a Chord binary link frame into a SentFrame.
func FrameOf(raw []byte) SentFrame {
	if len(raw) == 0 {
		return SentFrame{Kind: SentFrameOther}
	}
	kind := raw[0] & frameKindMask
	id, afterID := DecodeVarint(raw, 1)
	switch kind {
	case frameKindRelease:
		return SentFrame{Kind: SentFrameRelease, ID: id}
	case frameKindCall:
		return SentFrame{Kind: SentFrameCall, ID: id}
	case frameKindFollow:
		return SentFrame{Kind: SentFrameFollow, ID: id}
	case frameKindHold:
		nameLen, nameAt := DecodeVarint(raw, afterID)
		if nameAt+int(nameLen) > len(raw) {
			return SentFrame{Kind: SentFrameOther}
		}
		_, afterVer := DecodeVarint(raw, nameAt+int(nameLen))
		if afterVer+frameFingerprintSize > len(raw) {
			return SentFrame{Kind: SentFrameOther}
		}
		prefix, paramsAt := DecodeVarint(raw, afterVer+frameFingerprintSize)
		if prefix%2 == 1 {
			// Deflated params
			return SentFrame{Kind: SentFrameOther}
		}
		paramsLen := int(prefix / 2)
		if paramsAt+paramsLen > len(raw) {
			return SentFrame{Kind: SentFrameOther}
		}
		return SentFrame{
			Kind:     SentFrameHold,
			ID:       id,
			Contract: string(raw[nameAt : nameAt+int(nameLen)]),
			Params:   string(raw[paramsAt : paramsAt+paramsLen]),
		}
	default:
		return SentFrame{Kind: SentFrameOther}
	}
}

// DecodeVarint reads an unsigned LEB128 varint starting at at and returns (value, nextOffset).
func DecodeVarint(raw []byte, at int) (uint64, int) {
	var value uint64
	var shift uint
	next := at
	for ; next < len(raw); next++ {
		b := raw[next]
		value += uint64(b&0x7f) << shift
		shift += 7
		if b < 0x80 {
			return value, next + 1
		}
	}
	return value, next
}

// FrameRecorder records sent frames and optionally gates frames matching a
// substring until Release is called, mirroring frames.ts in pure Go.
type FrameRecorder struct {
	mu       sync.Mutex
	frames   [][]byte
	hasMatch bool
	match    string
	held     []heldFrame
	forward  func([]byte)
}

type heldFrame struct {
	data []byte
}

// NewFrameRecorder creates a FrameRecorder forwarding released frames to forward.
func NewFrameRecorder(forward func([]byte)) *FrameRecorder {
	return &FrameRecorder{forward: forward}
}

// Send records or gates raw.
func (r *FrameRecorder) Send(raw []byte) {
	cp := bytes.Clone(raw)
	r.mu.Lock()
	if len(r.held) > 0 || (r.hasMatch && stringsContains(cp, r.match)) {
		r.held = append(r.held, heldFrame{data: cp})
		r.mu.Unlock()
		return
	}
	r.frames = append(r.frames, cp)
	fwd := r.forward
	r.mu.Unlock()
	if fwd != nil {
		fwd(cp)
	}
}

// Gate holds back frames starting at the first frame containing match ("" matches every frame).
func (r *FrameRecorder) Gate(match string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hasMatch = true
	r.match = match
}

// Release releases up to count held frames (or all held frames when count <= 0).
func (r *FrameRecorder) Release(count int) {
	r.mu.Lock()
	n := len(r.held)
	if count > 0 && count < n {
		n = count
	}
	released := make([]heldFrame, n)
	copy(released, r.held[:n])
	r.held = r.held[n:]
	if len(r.held) == 0 {
		r.hasMatch = false
		r.match = ""
	}
	for _, h := range released {
		r.frames = append(r.frames, h.data)
	}
	fwd := r.forward
	r.mu.Unlock()
	if fwd != nil {
		for _, h := range released {
			fwd(h.data)
		}
	}
}

// SentFrames returns all frames sent (past the gate) so far, decoded.
func (r *FrameRecorder) SentFrames() []SentFrame {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]SentFrame, len(r.frames))
	for i, raw := range r.frames {
		out[i] = FrameOf(raw)
	}
	return out
}

// SentHolds returns all hold frames sent so far, decoded.
func (r *FrameRecorder) SentHolds() []SentHold {
	frames := r.SentFrames()
	var holds []SentHold
	for _, f := range frames {
		if f.Kind == SentFrameHold {
			holds = append(holds, SentHold{ID: f.ID, Contract: f.Contract, Params: f.Params})
		}
	}
	return holds
}

// HeldFrames returns all frames currently held back by the gate, decoded.
func (r *FrameRecorder) HeldFrames() []SentFrame {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]SentFrame, len(r.held))
	for i, h := range r.held {
		out[i] = FrameOf(h.data)
	}
	return out
}

func stringsContains(raw []byte, substr string) bool {
	if substr == "" {
		return true
	}
	return bytes.Contains(raw, []byte(substr))
}
