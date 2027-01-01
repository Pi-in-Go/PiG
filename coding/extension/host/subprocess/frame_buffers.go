package subprocess

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"math"
	"math/bits"
	"sync"

	sdkjson "github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

// Frames of up to pooledFrameMax bytes are read into reused buffers. A larger frame is rare and gets a buffer of its own, which the collector reclaims, so one large frame never pins memory in the pool.
const (
	// pooledFrameMinShift is log2 of the smallest pooled buffer: 512 bytes holds a typical streaming delta envelope, and a smaller class would only add pools.
	// pig additive (D112): Pi reads each frame into a fresh Buffer; pooling is a Go allocation choice with no observable effect.
	pooledFrameMinShift = 9
	// pooledFrameMaxShift is log2 of the largest pooled buffer: 1 MiB covers every ordinary frame, and a larger frame is read into a buffer of its own so the pool never pins one.
	// pig additive (D112): see pooledFrameMinShift.
	pooledFrameMaxShift = 20
	pooledFrameMin      = 1 << pooledFrameMinShift
	pooledFrameMax      = 1 << pooledFrameMaxShift
)

// frameBuffer holds one frame payload. Its bytes are valid until release.
type frameBuffer struct {
	data  []byte
	class int
}

// frameBufferPools holds one pool per power-of-two size from pooledFrameMin to pooledFrameMax.
var frameBufferPools [pooledFrameMaxShift - pooledFrameMinShift + 1]sync.Pool

// frameClass is the pool index for a payload of n bytes, or -1 when n is too large to pool.
func frameClass(n int) int {
	if n > pooledFrameMax {
		return -1
	}
	return bits.Len(uint(max(n, pooledFrameMin)-1)) - pooledFrameMinShift
}

// readFrameBuffer reads exactly n payload bytes from r into a pooled buffer when n is small enough to pool. The caller releases the buffer once it no longer reads its bytes.
func readFrameBuffer(r io.Reader, n int) (*frameBuffer, error) {
	frame := acquireFrameBuffer(n)
	if _, err := io.ReadFull(r, frame.data); err != nil {
		frame.release()
		return nil, err
	}
	return frame, nil
}

func acquireFrameBuffer(n int) *frameBuffer {
	class := frameClass(n)
	if class < 0 {
		return &frameBuffer{data: make([]byte, n), class: -1}
	}
	if pooled, ok := frameBufferPools[class].Get().(*frameBuffer); ok {
		pooled.data = pooled.data[:n]
		return pooled
	}
	return &frameBuffer{data: make([]byte, n, pooledFrameMin<<class), class: class}
}

// release returns the buffer to its pool. The caller must not use the bytes afterwards.
func (frame *frameBuffer) release() {
	if frame.class < 0 {
		return
	}
	frameBufferPools[frame.class].Put(frame)
}

// An encodedFrame owns its length prefix and JSON until the writer releases it. jsontext appends directly to a bytes.Buffer.
//
// An immutable host-encoded event (Envelope.encodedEvent) is a split frame: buf holds the envelope encoded with the 1-byte placeholder argsPlaceholder for Args, argsAt is the placeholder's offset in buf, and args is the caller's Args. The wire payload is buf[4:argsAt] + args + buf[argsAt+1:], skipping per-handler JSON re-encoding and copying of Args.
type encodedFrame struct {
	buf    bytes.Buffer
	enc    jsontext.Encoder
	fused  *fusedEvent
	argsAt int
	args   []byte
}

func (f *encodedFrame) payloadSize() int64 {
	if f.argsAt != 0 {
		return int64(f.buf.Len() - 4 - len(argsPlaceholder) + len(f.args))
	}
	size := int64(f.buf.Len() - 4)
	if f.fused != nil {
		size += f.fused.memberSize()
	}
	return size
}

func (f *encodedFrame) parts() (prefix, args, suffix []byte) {
	b := f.buf.Bytes()
	if f.argsAt == 0 {
		return b[4:], nil, nil
	}
	return b[4:f.argsAt], f.args, b[f.argsAt+len(argsPlaceholder):]
}

func (f *encodedFrame) payload() []byte {
	prefix, args, suffix := f.parts()
	if args == nil {
		return prefix
	}
	out := make([]byte, 0, len(prefix)+len(args)+len(suffix))
	out = append(out, prefix...)
	out = append(out, args...)
	return append(out, suffix...)
}

var (
	argsPlaceholder = sdkjson.RawMessage("0")
	argsMember      = []byte(`"args":0`)
)

var encodedFramePool sync.Pool

// The wire uses v1 omission, map order, raw string spelling and HTML/JS escapes. RawMessage values go through the encoder's WriteValue, so they are validated and compacted without modifying the caller's bytes.
func encodeFrame(env *Envelope) (*encodedFrame, error) {
	f, _ := encodedFramePool.Get().(*encodedFrame)
	if f == nil {
		f = new(encodedFrame)
		f.buf.Grow(pooledFrameMin)
	}
	f.buf.Reset()
	f.argsAt, f.args = 0, nil
	// Individually valid RawMessages may exceed the nesting limit when assembled into an event. Let the ordinary encoder report its exact error.
	if req := env.Request; env.encodedEvent && req != nil && len(req.Args) > 0 && env.Register == nil && env.Ready == nil && sdkjson.Valid(req.Args) {
		return f.encodeSplit(env)
	}
	// jsontext keeps 25% spare capacity on a bytes.Buffer. Growing from
	// a nearly full size class can double it past the retention ceiling.
	// Reserve the raw arguments, envelope and slack before the first flush.
	// Large requests need this most: the pool limit bounds retention, not
	// the size of the single allocation for a legal provider payload.
	if r := env.Request; r != nil && len(r.Args) > f.buf.Cap()/2 && len(r.Args) <= MaxFrameSize {
		n := len(r.Args) + len(r.Args)/4 + pooledFrameMin
		f.buf.Grow(n)
	}
	f.buf.Write([]byte{0, 0, 0, 0})
	if err := f.marshalInto(env); err != nil {
		f.release()
		return nil, err
	}
	binary.BigEndian.PutUint32(f.buf.Bytes(), uint32(f.buf.Len()-4))
	return f, nil
}

func (f *encodedFrame) marshalInto(env *Envelope) error {
	// Reject invalid UTF-8 while encoding, before it can turn into U+FFFD.
	// The SDK codec preserves WTF-8 surrogate units and supplies the wire's
	// marshal errors. A literal replacement character is ordinary text.
	f.enc.Reset(&f.buf, json.DefaultOptionsV1(), jsontext.AllowInvalidUTF8(false))
	if err := jsonv2.MarshalEncode(&f.enc, env); err != nil {
		f.buf.Truncate(4)
		//portlint:allow jsonescape host-runtime IPC frames retain the SDK's HTML and JS escapes
		if err := sdkjson.NewEncoder(&f.buf).Encode(env); err != nil {
			return err
		}
	}
	// Both stream encoders terminate a top-level value with a newline.
	f.buf.Truncate(f.buf.Len() - 1)
	return nil
}

func (f *encodedFrame) encodeSplit(env *Envelope) (*encodedFrame, error) {
	req := env.Request
	args := req.Args
	req.Args = argsPlaceholder
	f.buf.Write([]byte{0, 0, 0, 0})
	err := f.marshalInto(env)
	req.Args = args
	if err != nil {
		f.release()
		return nil, err
	}
	at := bytes.Index(f.buf.Bytes()[4:], argsMember)
	if at < 0 {
		f.release()
		return nil, errors.New("marshal envelope: request args member not found")
	}
	f.argsAt = 4 + at + len(argsMember) - len(argsPlaceholder)
	f.args = args
	binary.BigEndian.PutUint32(f.buf.Bytes(), uint32(min(f.payloadSize(), math.MaxUint32)))
	return f, nil
}

// Unlike size-classed reads, the next write may be tiny. Do not retain
// catalog-sized encoder buffers for subsequent control frames.
//
// pig additive (D19): Pi loads extensions in process and encodes no frames.
const maxPooledEncodedFrame = 128 << 10

func (f *encodedFrame) release() {
	f.fused = nil
	f.args = nil
	f.argsAt = 0
	if f.buf.Cap() > maxPooledEncodedFrame {
		return
	}
	encodedFramePool.Put(f)
}
