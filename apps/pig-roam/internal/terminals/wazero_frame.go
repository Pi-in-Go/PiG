package terminals

import "encoding/binary"

// Render-state selectors and wasm32 layouts are pinned with ghosttyDigest.
func (t *wasmVT) Frame(all bool) Frame {
	t.mu.Lock()
	defer t.mu.Unlock()
	f := Frame{Cols: t.cols, Rows: t.rows, Dirty: "none"}
	if t.err != nil {
		return f
	}
	if t.render == 0 {
		t.render = t.create("render_state_new")
		t.iter = t.create("render_state_row_iterator_new")
		t.cells = t.create("render_state_row_cells_new")
	}
	s := t.scratch
	t.call("render_state_update", t.render, t.handle)
	get := func(field uint32) { t.call("render_state_get", t.render, field, s) }
	get(3)
	switch t.word(0) {
	case 0:
	case 1:
		f.Dirty = "partial"
	default:
		f.Dirty = "full"
	}
	// GhosttyRenderStateColors and GhosttyRenderStateCursor both start
	// with the caller's struct size. Never retain slices across guest calls.
	clear(t.read(s, 784))
	t.put(0, 784)
	get(19)
	f.Background = t.rgb(4)
	f.Foreground = t.rgb(7)
	var color *int
	if t.flag(13) {
		v := t.rgb(10)
		color = &v
	}
	clear(t.read(s, 20))
	t.put(0, 20)
	get(18)
	if t.flag(4) && t.flag(11) {
		x, _ := t.mem.ReadUint16Le(s + 6)
		y, _ := t.mem.ReadUint16Le(s + 8)
		if x > 0 && t.flag(10) {
			x--
		}
		styles := [...]string{"bar", "block", "underline", "hollow"}
		i := t.word(16)
		if i >= uint32(len(styles)) {
			i = 1
		}
		f.Cursor = &FrameCursor{X: int(x), Y: int(y), Style: styles[i], Blinking: t.flag(12), Color: color}
	}
	if !all && f.Dirty == "none" {
		return f
	}
	t.put(0, t.iter)
	get(4)
	for y := 0; t.call("render_state_row_iterator_next", t.iter) != 0; y++ {
		if !all && f.Dirty != "full" {
			t.call("render_state_row_get", t.iter, 1, s)
			if !t.flag(0) {
				continue
			}
		}
		t.call("render_state_row_get", t.iter, 2, s)
		t.rawGet("row_get", 1)
		row := FrameRow{Y: y, Wrapped: t.flag(0), Cells: make([]Cell, 0, t.cols)}
		t.put(0, t.cells)
		t.call("render_state_row_get", t.iter, 3, s)
		width := 1
		for t.call("render_state_row_cells_next", t.cells) != 0 {
			c := Cell{Text: t.cellText(), Width: width, Fg: -1, Bg: -1}
			width = 1
			if c.Text != "" {
				t.cellGet(1)
				t.rawGet("cell_get", 3)
				if t.word(0) == 1 {
					c.Width = 2
					width = 0
				}
			}
			t.cellGet(8)
			if t.flag(0) {
				clear(t.read(s, 16))
				t.cellGet(2)
				c.Flags = styleFlags(binary.LittleEndian.Uint16(t.read(s+12, 2)))
				if t.cellGet(6) == 0 {
					c.Fg = t.rgb(0)
				}
			}
			if t.cellGet(5) == 0 {
				c.Bg = t.rgb(0)
			}
			row.Cells = append(row.Cells, c)
		}
		f.Changed = append(f.Changed, row)
	}
	t.call("render_state_clean", t.render)
	return f
}

func (t *wasmVT) rgb(off uint32) int {
	b := t.read(t.scratch+off, 3)
	return int(b[0])<<16 | int(b[1])<<8 | int(b[2])
}

// Raw rows and cells are passed by value (i64), not by address.
func (t *wasmVT) rawGet(name string, field uint64) {
	t.stack[0], _ = t.mem.ReadUint64Le(t.scratch)
	t.stack[1], t.stack[2] = field, uint64(t.scratch)
	t.invoke(name)
}
func (t *wasmVT) cellGet(field uint32) int32 {
	return int32(t.call("render_state_row_cells_get", t.cells, field, t.scratch))
}
func (t *wasmVT) cellText() string {
	read := func(p, n uint32) int32 {
		t.put(0, p)
		t.put(4, n)
		t.put(8, 0) // GhosttyBuffer
		return t.cellGet(9)
	}
	p := t.scratch + 1024
	rc := read(p, 128)
	if rc == -3 { // OUT_OF_SPACE: an unusually long grapheme cluster
		n := t.word(8)
		p = t.alloc(n)
		if t.err != nil {
			return ""
		}
		defer t.call("wasm_free", p, n)
		rc = read(p, n)
	}
	if rc != 0 || t.err != nil {
		return ""
	}
	return string(t.read(p, t.word(8)))
}
func styleFlags(bits uint16) int {
	flags := 0
	for i, flag := range [...]int{CellBold, CellItalic, CellFaint, CellBlink, CellInverse, CellInvisible, CellStrikethrough, CellOverline} {
		if bits&(1<<i) != 0 {
			flags |= flag
		}
	}
	if bits&0x700 != 0 {
		flags |= CellUnderline
	}
	return flags
}
