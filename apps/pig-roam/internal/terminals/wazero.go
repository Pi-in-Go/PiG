package terminals

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

// libghostty-vt 1.0.1-small, MIT (ghostty/LICENSE), from pi v1.10.0
// apps/p4/plugins/terminals/vendor/ghostty/ghostty-vt.wasm. gzip -n -9 |
// base64 | fold -w 96 keeps the single-binary payload in text-only patches.
// The wasm32 offsets below and in wazero_frame.go are from this build's
// ghostty_type_json. Do not change the digest without checking that ABI.
//
//go:embed ghostty/vt.wasm.gz.b64
var ghosttyPayload []byte

const ghosttyDigest = "e226900d2126faab515668e5400b69fc78ba3d99aaf9525b325f79707b29bf01"

// WazeroGhostty compiles once, but isolates each terminal's heap, callbacks,
// and function table. No WASI imports, filesystem, or browser module.
type WazeroGhostty struct{}

type vtRuntime struct {
	runtime       wazero.Runtime
	guest, bridge wazero.CompiledModule
}

var loadVT = sync.OnceValues(func() (*vtRuntime, error) {
	z, err := gzip.NewReader(base64.NewDecoder(base64.StdEncoding, bytes.NewReader(ghosttyPayload)))
	if err != nil {
		return nil, err
	}
	defer z.Close()
	wasm, err := io.ReadAll(z)
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(wasm)) != ghosttyDigest {
		return nil, errors.New("libghostty-vt digest mismatch")
	}
	ctx := context.Background()
	r := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().WithMemoryLimitPages(2048))
	guest, err := r.CompileModule(ctx, wasm)
	if err != nil {
		r.Close(ctx)
		return nil, err
	}
	bridge, err := r.CompileModule(ctx, callbackBridge())
	if err != nil {
		r.Close(ctx)
		return nil, err
	}
	_, err = r.NewHostModuleBuilder("h").NewFunctionBuilder().WithFunc(ptyReply).Export("r").NewFunctionBuilder().WithFunc(ptyScheme).Export("s").Instantiate(ctx)
	if err != nil {
		r.Close(ctx)
		return nil, err
	}
	return &vtRuntime{r, guest, bridge}, nil
})

// Wazero has no public table setter. Like upstream ghostty.ts, install
// callbacks by growing the guest's exported table, never by rewriting its
// code. The adapter imports the table and two host functions. install()
// returns (table.grow (ref.func $reply) 1, table.grow (ref.func $scheme) 1).
func callbackBridge() []byte {
	b := []byte("\x00asm\x01\x00\x00\x00")
	section := func(id byte, body string) { // All section lengths fit a single LEB byte.
		b = append(b, id, byte(len(body)))
		b = append(b, body...)
	}
	section(1, "\x03\x60\x04\x7f\x7f\x7f\x7f\x00\x60\x03\x7f\x7f\x7f\x01\x7f\x60\x00\x02\x7f\x7f")
	section(2, "\x03\x01h\x01r\x00\x00\x01h\x01s\x00\x01\x02vt\x19__indirect_function_table\x01\x70\x00\x00")
	section(3, "\x01\x02")
	section(7, "\x01\x07install\x00\x02")
	section(9, "\x01\x03\x00\x02\x00\x01") // declare both function references
	section(10, "\x01\x10\x00\xd2\x00\x41\x01\xfc\x0f\x00\xd2\x01\x41\x01\xfc\x0f\x00\x0b")
	return b
}

type vtContextKey struct{}

func ptyReply(ctx context.Context, _, _ uint32, ptr, size uint32) {
	t := ctx.Value(vtContextKey{}).(*wasmVT)
	t.replies = append(t.replies, bytes.Clone(t.read(ptr, size)))
}

func ptyScheme(ctx context.Context, _, _ uint32, out uint32) uint32 {
	t := ctx.Value(vtContextKey{}).(*wasmVT)
	switch t.scheme {
	case "light":
		t.mem.WriteUint32Le(out, 0)
	case "dark":
		t.mem.WriteUint32Le(out, 1)
	default:
		return 0
	}
	return 1
}

// NewTerminal falls back only at construction, before any program state exists.
func (WazeroGhostty) NewTerminal(opts TerminalOptions) VtTerminal {
	if opts.Cols <= 0 {
		opts.Cols = 80
	}
	if opts.Rows <= 0 {
		opts.Rows = 24
	}
	t, err := newWasmVT(opts)
	if err != nil {
		return PureGoGhostty{}.NewTerminal(opts)
	}
	return t
}

// UsesWazero reports the engine actually selected, including initialization fallback.
func UsesWazero(v VtTerminal) bool { _, ok := v.(*wasmVT); return ok }

type wasmVT struct {
	mu                       sync.Mutex
	ctx                      context.Context
	guest, bridge            api.Module
	mem                      api.Memory
	funcs                    map[string]api.Function
	stack                    [6]uint64
	err                      error
	cols, rows               int
	handle, scratch          uint32
	render, iter, cells      uint32
	encoder, event           uint32
	mouseEncoder, mouseEvent uint32
	mouseSize                [4]uint32
	mouseModesDirty          bool
	reply                    func([]byte)
	schemeOf                 func() string
	scheme                   string
	replies                  [][]byte
}

func newWasmVT(opts TerminalOptions) (*wasmVT, error) {
	r, err := loadVT()
	if err != nil {
		return nil, err
	}
	t := &wasmVT{cols: opts.Cols, rows: opts.Rows, reply: opts.OnReply, schemeOf: opts.ColorScheme, funcs: make(map[string]api.Function)}
	t.ctx = context.WithValue(context.Background(), vtContextKey{}, t)
	cfg := wazero.NewModuleConfig().WithName("")
	t.guest, err = r.runtime.InstantiateModule(t.ctx, r.guest, cfg)
	if err != nil {
		return nil, err
	}
	t.mem = t.guest.Memory()
	t.scratch = t.alloc(1024 + 128)
	t.handle = t.create("terminal_new", uint32(opts.Cols), uint32(opts.Rows))
	if t.err == nil && (t.reply != nil || t.schemeOf != nil) {
		ctx := experimental.WithImportResolver(t.ctx, func(name string) api.Module {
			if name == "vt" {
				return t.guest
			}
			return nil
		})
		t.bridge, err = r.runtime.InstantiateModule(ctx, r.bridge, cfg)
		if err != nil {
			t.Free()
			return nil, err
		}
		slots, err := t.bridge.ExportedFunction("install").Call(t.ctx)
		if err != nil {
			t.Free()
			return nil, err
		}
		if t.reply != nil {
			t.set(2, uint32(slots[0]))
		}
		if t.schemeOf != nil {
			t.set(8, uint32(slots[1]))
		}
	}
	t.put(0, uint32(max(opts.Scrollback, 0)))
	t.set(29, t.scratch)
	t.put(0, ^uint32(0))
	t.set(28, t.scratch)
	if opts.Colors != nil {
		t.SetColors(*opts.Colors)
	}
	if t.err != nil {
		err := t.err
		t.Free()
		return nil, err
	}
	return t, nil
}

// Calls are serialized per instance. Reuse the argument/result stack in the
// cell loop. A trap poisons this instance; never reuse stale guest results.
func (t *wasmVT) call(name string, args ...uint32) uint32 {
	for i, a := range args {
		t.stack[i] = uint64(a)
	}
	return t.invoke(name)
}
func (t *wasmVT) invoke(name string) uint32 {
	if t.err != nil {
		return 0
	}
	fn := t.funcs[name]
	if fn == nil {
		fn = t.guest.ExportedFunction("ghostty_" + name)
		t.funcs[name] = fn
	}
	if err := fn.CallWithStack(t.ctx, t.stack[:]); err != nil {
		t.err = err
		return 0
	}
	return uint32(t.stack[0])
}
func (t *wasmVT) alloc(n uint32) uint32 {
	p := t.call("wasm_alloc", n)
	if p == 0 && t.err == nil {
		t.err = errors.New("libghostty-vt allocation failed")
	}
	return p
}
func (t *wasmVT) create(name string, args ...uint32) uint32 {
	t.stack[0], t.stack[1] = 0, uint64(t.scratch)
	for i, a := range args {
		t.stack[i+2] = uint64(a)
	}
	if rc := t.invoke(name); rc != 0 {
		t.err = fmt.Errorf("%s: %d", name, int32(rc))
	}
	return t.word(0)
}
func (t *wasmVT) read(ptr, n uint32) []byte {
	b, ok := t.mem.Read(ptr, n)
	if !ok {
		t.err = errors.New("invalid libghostty-vt buffer")
		return nil
	}
	return b
}
func (t *wasmVT) put(off, v uint32)      { t.mem.WriteUint32Le(t.scratch+off, v) }
func (t *wasmVT) word(off uint32) uint32 { v, _ := t.mem.ReadUint32Le(t.scratch + off); return v }
func (t *wasmVT) flag(off uint32) bool   { v, _ := t.mem.ReadByte(t.scratch + off); return v != 0 }
func (t *wasmVT) set(option, ptr uint32) {
	if rc := t.call("terminal_set", t.handle, option, ptr); rc != 0 {
		t.err = fmt.Errorf("terminal option %d: %d", option, int32(rc))
	}
}
func (t *wasmVT) get(data uint32) bool {
	return t.call("terminal_get", t.handle, data, t.scratch) == 0 && t.err == nil
}
func (t *wasmVT) Cols() int { t.mu.Lock(); defer t.mu.Unlock(); return t.cols }
func (t *wasmVT) Rows() int { t.mu.Lock(); defer t.mu.Unlock(); return t.rows }
func (t *wasmVT) Write(data []byte) {
	if len(data) == 0 {
		return
	}
	// RunningTerminal takes its own lock in both callbacks. Never call out
	// while holding the guest lock (Screen and Close take them in reverse).
	var scheme string
	if t.schemeOf != nil {
		scheme = t.schemeOf()
	}
	t.mu.Lock()
	if t.err != nil {
		t.mu.Unlock()
		return
	}
	t.scheme = scheme
	n := uint32(len(data))
	ptr := t.scratch
	if n > 1024 {
		ptr = t.alloc(n)
	}
	if t.err == nil {
		t.mem.Write(ptr, data)
		t.call("terminal_vt_write", t.handle, ptr, n)
		t.mouseModesDirty = true
	}
	if n > 1024 {
		t.call("wasm_free", ptr, n)
	}
	replies := t.replies
	t.replies = nil
	t.mu.Unlock()
	for _, b := range replies {
		t.reply(b)
	}
}
func (t *wasmVT) Resize(cols, rows int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if cols > 0 && rows > 0 && cols <= 65535 && rows <= 65535 && t.call("terminal_resize", t.handle, uint32(cols), uint32(rows), 8, 16) == 0 && t.err == nil {
		t.cols, t.rows = cols, rows
	}
}
func (t *wasmVT) SetColors(c Colors) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.err != nil {
		return
	}
	write := func(i uint32, v int) {
		p := t.scratch + i*3
		t.mem.WriteByte(p, byte(v>>16))
		t.mem.WriteByte(p+1, byte(v>>8))
		t.mem.WriteByte(p+2, byte(v))
	}
	write(0, c.Foreground)
	t.set(12, t.scratch)
	write(0, c.Background)
	t.set(13, t.scratch)
	if c.Cursor != nil {
		write(0, *c.Cursor)
		t.set(14, t.scratch)
	} else {
		t.set(14, 0)
	}
	if c.Palette == nil {
		t.set(15, 0)
		return
	}
	t.call("color_palette_default", t.scratch)
	for i, v := range c.Palette[:min(256, len(c.Palette))] {
		write(uint32(i), v)
	}
	t.set(15, t.scratch)
}
func (t *wasmVT) mode(value int, ansi bool) bool {
	v := uint32(value) & 0x7fff
	if ansi {
		v |= 0x8000
	}
	t.put(0, v)
	return t.get(37) && t.flag(2)
}
func (t *wasmVT) Mode(value int, ansi bool) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.mode(value, ansi)
}
func (t *wasmVT) AlternateScreen() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.get(6) && t.word(0) == 1
}
func (t *wasmVT) MouseTracking() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.mouseTracking()
}
func (t *wasmVT) mouseTracking() bool {
	return t.get(11) && t.flag(0)
}
func (t *wasmVT) Title() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.get(12) {
		return ""
	}
	return string(t.read(t.word(0), t.word(4)))
}
func (t *wasmVT) Scrollbar() Scrollbar {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.get(9) {
		return Scrollbar{}
	}
	b := t.read(t.scratch, 24)
	return Scrollbar{int(binary.LittleEndian.Uint64(b)), int(binary.LittleEndian.Uint64(b[8:])), int(binary.LittleEndian.Uint64(b[16:]))}
}
func (t *wasmVT) Scroll(delta int) { t.scroll(2, delta) }
func (t *wasmVT) ScrollBottom()    { t.scroll(1, 0) }
func (t *wasmVT) scroll(tag uint32, delta int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.err != nil {
		return
	}
	clear(t.read(t.scratch, 24))
	t.put(0, tag)
	t.put(8, uint32(delta))
	t.call("terminal_scroll_viewport", t.handle, t.scratch)
}
func (t *wasmVT) Snapshot() []byte { return t.format(1) }
func (t *wasmVT) Text() string     { return string(t.format(0)) }
func (t *wasmVT) format(emit uint32) []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.err != nil {
		return nil
	}
	f := t.create("formatter_terminal_new", t.handle)
	defer t.call("formatter_free", f)
	set := func(option, v uint32) { t.put(0, v); t.call("formatter_set", f, option, t.scratch) }
	set(1, emit)
	set(2, 1)
	set(3, 1)
	if emit == 1 {
		set(5, 0xff6)
	} // include modes and cursor, not palette or tab stops
	if t.call("formatter_format_alloc", f, 0, t.scratch, t.scratch+4) != 0 || t.err != nil {
		return nil
	}
	p, n := t.word(0), t.word(4)
	out := bytes.Clone(t.read(p, n))
	t.call("free", 0, p, n)
	return out
}
func (t *wasmVT) Err() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.err
}

func (t *wasmVT) Free() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.guest == nil {
		return
	}
	// All guest objects and allocations belong to this one private memory.
	if t.bridge != nil {
		t.bridge.Close(t.ctx)
		t.bridge = nil
	}
	t.guest.Close(t.ctx)
	t.guest = nil
	t.funcs = nil
	t.err = errors.New("terminal closed")
}
