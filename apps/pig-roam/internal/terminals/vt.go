package terminals

// Shared headless terminal interface and lightweight fallback for systems
// where the embedded libghostty-vt module cannot be initialized.

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// Cell attribute flags matching ghostty.ts:74-82.
const (
	CellBold          = 1
	CellItalic        = 2
	CellFaint         = 4
	CellUnderline     = 8
	CellStrikethrough = 16
	CellInverse       = 32
	CellInvisible     = 64
	CellBlink         = 128
	CellOverline      = 256
)

// Cell is one cell of a rendered row; colors are 0xRRGGBB, or -1 for terminal default.
type Cell struct {
	Text  string
	Width int // 0 (wide tail), 1, or 2
	Fg    int
	Bg    int
	Flags int
}

// FrameRow is one row in a rendered Frame.
type FrameRow struct {
	Y       int
	Cells   []Cell
	Wrapped bool
}

// FrameCursor describes the cursor when visible in the viewport.
type FrameCursor struct {
	X        int
	Y        int
	Style    string // "bar", "block", "underline", "hollow"
	Blinking bool
	Color    *int
}

// Frame is a snapshot of changed or all viewport rows.
type Frame struct {
	Dirty      string // "none", "partial", "full"
	Cols       int
	Rows       int
	Foreground int
	Background int
	Cursor     *FrameCursor
	Changed    []FrameRow
}

// Colors configures foreground, background, cursor, and 16 ANSI colors (0..15).
type Colors struct {
	Foreground int
	Background int
	Cursor     *int
	Palette    []int
}

// Scrollbar describes scrollback position: total rows, viewport offset, and viewport length.
type Scrollbar struct {
	Total  int
	Offset int
	Length int
}

// TerminalOptions configures a new VtTerminal.
type TerminalOptions struct {
	Cols        int
	Rows        int
	Scrollback  int
	Colors      *Colors
	OnReply     func(data []byte)
	ColorScheme func() string // "light", "dark", or ""
}

// Ghostty is a factory for headless VtTerminal instances (pure Go or custom).
type Ghostty interface {
	NewTerminal(opts TerminalOptions) VtTerminal
}

// VtTerminal is the headless terminal interface consumed by RunningTerminal,
// CaptureScreen, Viewer, and agent key typing.
type VtTerminal interface {
	Cols() int
	Rows() int
	Write(data []byte)
	Resize(cols, rows int)
	SetColors(colors Colors)
	Mode(value int, ansi bool) bool
	AlternateScreen() bool
	MouseTracking() bool
	Title() string
	Scrollbar() Scrollbar
	Scroll(delta int)
	ScrollBottom()
	Frame(all bool) Frame
	Snapshot() []byte
	Text() string
	EncodeKey(input KeyInput) ([]byte, bool)
	EncodePaste(text string) []byte
	Err() error // permanent engine failure; the VT must be discarded
	Free()
}

// PureGoGhostty implements Ghostty with a pure-Go VT screen buffer.
type PureGoGhostty struct{}

// NewTerminal creates a pure-Go VtTerminal.
func (PureGoGhostty) NewTerminal(opts TerminalOptions) VtTerminal {
	return newPureVt(opts)
}

type vtRow struct {
	cells   []Cell
	wrapped bool
	dirty   bool
}

type vtScreen struct {
	lines       []vtRow // active rows (len == rows)
	scrollback  []vtRow
	cursorX     int
	cursorY     int
	savedX      int
	savedY      int
	scrollTop   int
	scrollBot   int
	pendingWrap bool
}

type vtState int

const (
	vtGround vtState = iota
	vtEsc
	vtEscInterm
	vtCSI
	vtDiscardCSI
	vtOSC
	vtDiscardOSC
	vtOSCEsc
	vtStr
	vtStrEsc
)

// pureVt is a pure-Go VT100/xterm terminal emulator supporting scrollback,
// alternate screen, OSC title & color queries, DSR/DECRQM/color-scheme queries,
// snapshots, plain text extraction, and key/paste encoding.
type pureVt struct {
	mu            sync.Mutex
	cols          int
	rows          int
	maxScroll     int
	onReply       func([]byte)
	colorScheme   func() string
	fgDefault     int
	bgDefault     int
	cursorColor   *int
	palette       [256]int
	title         string
	altScreen     bool
	primary       vtScreen
	alternate     vtScreen
	decModes      map[int]bool
	ansiModes     map[int]bool
	viewOffset    int // rows from top of scrollback+active
	viewportDirty bool
	atBottom      bool
	curFg         int
	curBg         int
	curFlags      int
	cursorHidden  bool
	freed         bool

	// Parser state
	state   vtState
	utf8Buf []byte
	params  bytes.Buffer
	oscBuf  bytes.Buffer
}

func newPureVt(opts TerminalOptions) *pureVt {
	cols := opts.Cols
	if cols < 1 {
		cols = 80
	}
	rows := opts.Rows
	if rows < 1 {
		rows = 24
	}
	maxScroll := opts.Scrollback
	if maxScroll < 0 {
		maxScroll = 0
	}
	vt := &pureVt{
		cols:        cols,
		rows:        rows,
		maxScroll:   maxScroll,
		onReply:     opts.OnReply,
		colorScheme: opts.ColorScheme,
		fgDefault:   0xe6e6e6,
		bgDefault:   0x141414,
		palette:     defaultXtermPalette(),
		decModes:    make(map[int]bool),
		ansiModes:   make(map[int]bool),
		atBottom:    true,
		curFg:       -1,
		curBg:       -1,
	}
	vt.primary = newVtScreen(cols, rows)
	vt.alternate = newVtScreen(cols, rows)
	if opts.Colors != nil {
		vt.setColorsLocked(*opts.Colors)
	}
	return vt
}

func newVtScreen(cols, rows int) vtScreen {
	s := vtScreen{
		lines:     make([]vtRow, rows),
		scrollTop: 0,
		scrollBot: rows - 1,
	}
	for i := range s.lines {
		s.lines[i] = newBlankRow(cols)
	}
	return s
}

func newBlankRow(cols int) vtRow {
	cells := make([]Cell, cols)
	for i := range cells {
		cells[i] = Cell{Width: 1, Fg: -1, Bg: -1}
	}
	return vtRow{cells: cells, dirty: true}
}

func (vt *pureVt) active() *vtScreen {
	if vt.altScreen {
		return &vt.alternate
	}
	return &vt.primary
}

func (vt *pureVt) Cols() int {
	vt.mu.Lock()
	defer vt.mu.Unlock()
	return vt.cols
}

func (vt *pureVt) Rows() int {
	vt.mu.Lock()
	defer vt.mu.Unlock()
	return vt.rows
}

func (vt *pureVt) Title() string {
	vt.mu.Lock()
	defer vt.mu.Unlock()
	return vt.title
}

func (vt *pureVt) AlternateScreen() bool {
	vt.mu.Lock()
	defer vt.mu.Unlock()
	return vt.altScreen
}

func (vt *pureVt) MouseTracking() bool {
	vt.mu.Lock()
	defer vt.mu.Unlock()
	return vt.decModes[1000] || vt.decModes[1002] || vt.decModes[1003]
}

func (vt *pureVt) Mode(value int, ansi bool) bool {
	vt.mu.Lock()
	defer vt.mu.Unlock()
	if ansi {
		return vt.ansiModes[value]
	}
	return vt.decModes[value]
}

func (vt *pureVt) SetColors(colors Colors) {
	vt.mu.Lock()
	defer vt.mu.Unlock()
	vt.setColorsLocked(colors)
}

func (vt *pureVt) setColorsLocked(colors Colors) {
	vt.fgDefault = colors.Foreground
	vt.bgDefault = colors.Background
	if colors.Cursor != nil {
		c := *colors.Cursor
		vt.cursorColor = &c
	} else {
		vt.cursorColor = nil
	}
	vt.palette = defaultXtermPalette()
	for i := 0; i < len(colors.Palette) && i < 256; i++ {
		vt.palette[i] = colors.Palette[i]
	}
}

func (vt *pureVt) Resize(cols, rows int) {
	vt.mu.Lock()
	defer vt.mu.Unlock()
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	if cols == vt.cols && rows == vt.rows {
		return
	}
	vt.cols = cols
	vt.rows = rows
	resizeScreen(&vt.primary, cols, rows, vt.maxScroll)
	resizeScreen(&vt.alternate, cols, rows, 0)
	if vt.atBottom {
		vt.clampScrollLocked()
	}
}

func resizeScreen(s *vtScreen, cols, rows, maxScroll int) {
	for i := range s.lines {
		s.lines[i] = resizeRow(s.lines[i], cols)
	}
	for i := range s.scrollback {
		s.scrollback[i] = resizeRow(s.scrollback[i], cols)
	}
	if rows > len(s.lines) {
		// Pull lines back from scrollback if available, or append blank rows.
		need := rows - len(s.lines)
		pull := need
		if pull > len(s.scrollback) {
			pull = len(s.scrollback)
		}
		if pull > 0 && maxScroll > 0 {
			restored := s.scrollback[len(s.scrollback)-pull:]
			s.scrollback = s.scrollback[:len(s.scrollback)-pull]
			// A new array: restored is the tail of the scrollback's, which goes on growing.
			s.lines = append(slices.Clip(restored), s.lines...)
			s.cursorY += pull
		}
		for len(s.lines) < rows {
			s.lines = append(s.lines, newBlankRow(cols))
		}
	} else if rows < len(s.lines) {
		// Blank lines below the cursor go first, so that the cursor's line stays in view.
		for len(s.lines) > rows && len(s.lines)-1 > s.cursorY && rowIsBlank(s.lines[len(s.lines)-1]) {
			s.lines = s.lines[:len(s.lines)-1]
		}
		drop := len(s.lines) - rows
		if maxScroll > 0 {
			for i := 0; i < drop; i++ {
				s.scrollback = append(s.scrollback, s.lines[i])
			}
			if len(s.scrollback) > maxScroll {
				s.scrollback = s.scrollback[len(s.scrollback)-maxScroll:]
			}
		}
		s.lines = append([]vtRow(nil), s.lines[drop:]...)
		s.cursorY -= drop
		if s.cursorY < 0 {
			s.cursorY = 0
		}
	}
	if s.cursorX >= cols {
		s.cursorX = cols - 1
	}
	if s.cursorY >= rows {
		s.cursorY = rows - 1
	}
	s.scrollTop = 0
	s.scrollBot = rows - 1
	s.pendingWrap = false
}

func resizeRow(row vtRow, cols int) vtRow {
	if len(row.cells) == cols {
		row.dirty = true
		return row
	}
	cells := make([]Cell, cols)
	copyCount := len(row.cells)
	if cols < copyCount {
		copyCount = cols
	}
	copy(cells, row.cells[:copyCount])
	for i := copyCount; i < cols; i++ {
		cells[i] = Cell{Width: 1, Fg: -1, Bg: -1}
	}
	return vtRow{cells: cells, wrapped: row.wrapped, dirty: true}
}

func (vt *pureVt) Write(data []byte) {
	vt.mu.Lock()
	var replies [][]byte
	for _, b := range data {
		if r := vt.feedByte(b); len(r) > 0 {
			replies = append(replies, r...)
		}
	}
	cb := vt.onReply
	vt.mu.Unlock()
	if cb != nil {
		for _, r := range replies {
			cb(r)
		}
	}
}

func (vt *pureVt) feedByte(b byte) [][]byte {
	var replies [][]byte
	switch vt.state {
	case vtEsc:
		vt.handleEsc(b)
		return nil
	case vtEscInterm:
		if b >= 0x20 && b <= 0x2f {
			return nil
		}
		vt.state = vtGround
		return nil
	case vtCSI:
		if b >= 0x40 && b <= 0x7e {
			replies = vt.handleCSI(b, vt.params.String())
			vt.params.Reset()
			vt.state = vtGround
			return replies
		}
		if b == 0x1b {
			vt.params.Reset()
			vt.state = vtEsc
			return nil
		}
		if vt.params.Len() >= 4096 {
			vt.params.Reset()
			vt.state = vtDiscardCSI
			return nil
		}
		vt.params.WriteByte(b)
		return nil
	case vtDiscardCSI:
		if b == 0x1b {
			vt.state = vtEsc
		} else if b >= 0x40 && b <= 0x7e {
			vt.state = vtGround
		}
		return nil
	case vtDiscardOSC:
		if b == 0x1b {
			vt.state = vtStrEsc
		} else if b == 7 || b == 0x9c {
			vt.state = vtGround
		}
		return nil
	case vtOSC:
		switch b {
		case 0x07:
			replies = vt.handleOSC(vt.oscBuf.String())
			vt.oscBuf.Reset()
			vt.state = vtGround
			return replies
		case 0x1b:
			vt.state = vtOSCEsc
			return nil
		case 0x9c:
			replies = vt.handleOSC(vt.oscBuf.String())
			vt.oscBuf.Reset()
			vt.state = vtGround
			return replies
		default:
			if vt.oscBuf.Len() >= 64*1024 {
				vt.oscBuf.Reset()
				vt.state = vtDiscardOSC
				return nil
			}
			vt.oscBuf.WriteByte(b)
			return nil
		}
	case vtOSCEsc:
		if b == '\\' {
			replies = vt.handleOSC(vt.oscBuf.String())
			vt.oscBuf.Reset()
			vt.state = vtGround
			return replies
		}
		vt.oscBuf.Reset()
		vt.state = vtGround
		vt.handleEsc(b)
		return nil
	case vtStr:
		if b == 0x1b {
			vt.state = vtStrEsc
		} else if b == 0x9c {
			vt.state = vtGround
		}
		return nil
	case vtStrEsc:
		if b == '\\' {
			vt.state = vtGround
			return nil
		}
		vt.state = vtGround
		vt.handleEsc(b)
		return nil
	}

	// Ground state
	if len(vt.utf8Buf) > 0 {
		if b < 0x80 || b >= 0xc0 {
			// Broken UTF-8 sequence; drop buffered prefix and process b normally.
			vt.utf8Buf = vt.utf8Buf[:0]
		} else {
			vt.utf8Buf = append(vt.utf8Buf, b)
			if utf8.FullRune(vt.utf8Buf) {
				r, _ := utf8.DecodeRune(vt.utf8Buf)
				vt.utf8Buf = vt.utf8Buf[:0]
				vt.putRune(r)
			}
			return nil
		}
	}

	if b >= 0xc0 {
		vt.utf8Buf = append(vt.utf8Buf[:0], b)
		if utf8.FullRune(vt.utf8Buf) {
			r, _ := utf8.DecodeRune(vt.utf8Buf)
			vt.utf8Buf = vt.utf8Buf[:0]
			vt.putRune(r)
		}
		return nil
	}

	switch b {
	case 0x1b:
		vt.state = vtEsc
	case '\r':
		s := vt.active()
		s.cursorX = 0
		s.pendingWrap = false
	case '\n', '\v', '\f':
		vt.lineFeed()
	case '\b':
		s := vt.active()
		if s.cursorX > 0 {
			s.cursorX--
		}
		s.pendingWrap = false
	case '\t':
		s := vt.active()
		next := (s.cursorX/8 + 1) * 8
		if next >= vt.cols {
			next = vt.cols - 1
		}
		s.cursorX = next
		s.pendingWrap = false
	case 0x9b:
		vt.params.Reset()
		vt.state = vtCSI
	case 0x9d:
		vt.oscBuf.Reset()
		vt.state = vtOSC
	case 0x90, 0x98, 0x9e, 0x9f:
		vt.state = vtStr
	default:
		if b >= 0x20 && b != 0x7f && b < 0x80 {
			vt.putRune(rune(b))
		}
	}
	return nil
}

func (vt *pureVt) handleEsc(b byte) {
	switch b {
	case '[':
		vt.params.Reset()
		vt.state = vtCSI
	case ']':
		vt.oscBuf.Reset()
		vt.state = vtOSC
	case 'P', 'X', '^', '_':
		vt.state = vtStr
	case 'M':
		s := vt.active()
		if s.cursorY == s.scrollTop {
			vt.scrollDownRegion(s, s.scrollTop, s.scrollBot, 1)
		} else if s.cursorY > 0 {
			s.cursorY--
		}
		s.pendingWrap = false
		vt.state = vtGround
	case '7':
		s := vt.active()
		s.savedX = s.cursorX
		s.savedY = s.cursorY
		vt.state = vtGround
	case '8':
		s := vt.active()
		s.cursorX = clampInt(s.savedX, 0, vt.cols-1)
		s.cursorY = clampInt(s.savedY, 0, vt.rows-1)
		s.pendingWrap = false
		vt.state = vtGround
	case 'c':
		vt.altScreen = false
		vt.primary = newVtScreen(vt.cols, vt.rows)
		vt.alternate = newVtScreen(vt.cols, vt.rows)
		vt.decModes = make(map[int]bool)
		vt.ansiModes = make(map[int]bool)
		vt.curFg, vt.curBg, vt.curFlags = -1, -1, 0
		vt.cursorHidden = false
		vt.title = ""
		vt.atBottom = true
		vt.viewOffset = 0
		vt.state = vtGround
	default:
		if b >= 0x20 && b <= 0x2f {
			vt.state = vtEscInterm
		} else {
			vt.state = vtGround
		}
	}
}

func (vt *pureVt) putRune(r rune) {
	s := vt.active()
	w := runeCellWidth(r)
	if s.pendingWrap && w > 0 {
		s.lines[s.cursorY].wrapped = true
		s.cursorX = 0
		s.pendingWrap = false
		if s.cursorY >= s.scrollBot {
			vt.scrollUp(s, 1)
		} else if s.cursorY+1 < vt.rows {
			s.cursorY++
		}
	}
	if w == 0 {
		// Combining mark: attach to previous cell if any (after the last column the cursor still stands on it).
		col := s.cursorX - 1
		if s.pendingWrap {
			col = s.cursorX
		}
		if col > 0 && col < vt.cols && s.lines[s.cursorY].cells[col].Width == 0 {
			col-- // the second half of a wide character
		}
		if col < 0 {
			col = 0
		}
		if col < vt.cols {
			s.lines[s.cursorY].cells[col].Text += string(r)
			s.lines[s.cursorY].dirty = true
		}
		return
	}
	if w == 2 && s.cursorX == vt.cols-1 && vt.cols >= 2 {
		s.lines[s.cursorY].cells[s.cursorX] = Cell{Width: 1, Fg: -1, Bg: -1}
		s.lines[s.cursorY].wrapped = true
		s.cursorX = 0
		if s.cursorY >= s.scrollBot {
			vt.scrollUp(s, 1)
		} else if s.cursorY+1 < vt.rows {
			s.cursorY++
		}
	}
	row := &s.lines[s.cursorY]
	row.cells[s.cursorX] = Cell{
		Text:  string(r),
		Width: w,
		Fg:    vt.curFg,
		Bg:    vt.curBg,
		Flags: vt.curFlags,
	}
	row.dirty = true
	if w == 2 && s.cursorX+1 < vt.cols {
		row.cells[s.cursorX+1] = Cell{
			Text:  "",
			Width: 0,
			Fg:    vt.curFg,
			Bg:    vt.curBg,
			Flags: vt.curFlags,
		}
	}
	if s.cursorX+w >= vt.cols {
		s.cursorX = vt.cols - 1
		s.pendingWrap = true
	} else {
		s.cursorX += w
	}
}

func (vt *pureVt) lineFeed() {
	s := vt.active()
	s.pendingWrap = false
	if s.cursorY == s.scrollBot {
		vt.scrollUp(s, 1)
		return
	}
	if s.cursorY+1 < vt.rows {
		s.cursorY++
	}
}

func (vt *pureVt) scrollUp(s *vtScreen, n int) {
	if n <= 0 {
		return
	}
	top, bot := s.scrollTop, s.scrollBot
	if top < 0 {
		top = 0
	}
	if bot >= vt.rows {
		bot = vt.rows - 1
	}
	for k := 0; k < n; k++ {
		if !vt.altScreen && top == 0 && vt.maxScroll > 0 {
			s.scrollback = append(s.scrollback, s.lines[0])
			if len(s.scrollback) > vt.maxScroll {
				s.scrollback = s.scrollback[len(s.scrollback)-vt.maxScroll:]
			}
		}
		for y := top; y < bot; y++ {
			s.lines[y] = s.lines[y+1]
			s.lines[y].dirty = true
		}
		s.lines[bot] = newBlankRow(vt.cols)
	}
	if vt.atBottom {
		vt.clampScrollLocked()
	}
}

func (vt *pureVt) scrollDownRegion(s *vtScreen, top, bot, n int) {
	if top < 0 {
		top = 0
	}
	if bot >= vt.rows {
		bot = vt.rows - 1
	}
	for k := 0; k < n; k++ {
		for y := bot; y > top; y-- {
			s.lines[y] = s.lines[y-1]
			s.lines[y].dirty = true
		}
		s.lines[top] = newBlankRow(vt.cols)
	}
}

func (vt *pureVt) handleCSI(final byte, raw string) [][]byte {
	private := false
	if strings.HasPrefix(raw, "?") {
		private = true
		raw = raw[1:]
	} else if strings.HasPrefix(raw, ">") {
		raw = raw[1:]
	}
	nums := parseCSIParams(raw)
	arg := func(idx, def int) int {
		if idx < len(nums) && nums[idx] > 0 {
			return nums[idx]
		}
		return def
	}
	arg0 := func(idx, def int) int {
		if idx < len(nums) && nums[idx] >= 0 {
			return nums[idx]
		}
		return def
	}

	s := vt.active()
	switch final {
	case 'A':
		s.cursorY = maxInt(s.scrollTop, s.cursorY-arg(0, 1))
		s.pendingWrap = false
	case 'B':
		s.cursorY = minInt(s.scrollBot, s.cursorY+arg(0, 1))
		s.pendingWrap = false
	case 'C':
		s.cursorX = minInt(vt.cols-1, s.cursorX+arg(0, 1))
		s.pendingWrap = false
	case 'D':
		s.cursorX = maxInt(0, s.cursorX-arg(0, 1))
		s.pendingWrap = false
	case 'E':
		s.cursorY = minInt(s.scrollBot, s.cursorY+arg(0, 1))
		s.cursorX = 0
		s.pendingWrap = false
	case 'F':
		s.cursorY = maxInt(s.scrollTop, s.cursorY-arg(0, 1))
		s.cursorX = 0
		s.pendingWrap = false
	case 'G':
		s.cursorX = clampInt(arg(0, 1)-1, 0, vt.cols-1)
		s.pendingWrap = false
	case 'H', 'f':
		row := clampInt(arg(0, 1)-1, 0, vt.rows-1)
		col := clampInt(arg(1, 1)-1, 0, vt.cols-1)
		s.cursorY = row
		s.cursorX = col
		s.pendingWrap = false
	case 'd':
		s.cursorY = clampInt(arg(0, 1)-1, 0, vt.rows-1)
		s.pendingWrap = false
	case 'J':
		mode := arg0(0, 0)
		switch mode {
		case 0:
			clearRowRange(&s.lines[s.cursorY], s.cursorX, vt.cols)
			for y := s.cursorY + 1; y < vt.rows; y++ {
				s.lines[y] = newBlankRow(vt.cols)
			}
		case 1:
			for y := 0; y < s.cursorY; y++ {
				s.lines[y] = newBlankRow(vt.cols)
			}
			clearRowRange(&s.lines[s.cursorY], 0, s.cursorX+1)
		case 2, 3:
			for y := 0; y < vt.rows; y++ {
				s.lines[y] = newBlankRow(vt.cols)
			}
			if mode == 3 && !vt.altScreen {
				s.scrollback = nil
			}
		}
		s.pendingWrap = false
	case 'K':
		mode := arg0(0, 0)
		switch mode {
		case 0:
			clearRowRange(&s.lines[s.cursorY], s.cursorX, vt.cols)
		case 1:
			clearRowRange(&s.lines[s.cursorY], 0, s.cursorX+1)
		case 2:
			s.lines[s.cursorY] = newBlankRow(vt.cols)
		}
	case 'S':
		vt.scrollUp(s, arg(0, 1))
	case 'T':
		vt.scrollDownRegion(s, s.scrollTop, s.scrollBot, arg(0, 1))
	case 'r':
		top := clampInt(arg(0, 1)-1, 0, vt.rows-1)
		bot := clampInt(arg(1, vt.rows)-1, 0, vt.rows-1)
		if top < bot {
			s.scrollTop = top
			s.scrollBot = bot
		} else {
			s.scrollTop = 0
			s.scrollBot = vt.rows - 1
		}
		s.cursorX = 0
		s.cursorY = 0
		s.pendingWrap = false
	case 'm':
		vt.applySGR(nums)
	case 'h', 'l':
		set := final == 'h'
		for _, m := range nums {
			if m < 0 {
				continue
			}
			if private {
				vt.decModes[m] = set
				switch m {
				case 25:
					vt.cursorHidden = !set
				case 47, 1047, 1049:
					if m == 1049 && set {
						vt.primary.savedX = vt.primary.cursorX
						vt.primary.savedY = vt.primary.cursorY
					}
					if set != vt.altScreen {
						vt.altScreen = set
						vt.viewportDirty = true
						if set {
							vt.alternate = newVtScreen(vt.cols, vt.rows)
						}
						if !set && m == 1049 {
							vt.primary.cursorX = clampInt(vt.primary.savedX, 0, vt.cols-1)
							vt.primary.cursorY = clampInt(vt.primary.savedY, 0, vt.rows-1)
						}
						vt.atBottom = true
						vt.clampScrollLocked()
					}
				}
			} else {
				vt.ansiModes[m] = set
			}
		}
	case 'n':
		mode := arg0(0, 0)
		if private && mode == 996 && vt.colorScheme != nil {
			scheme := vt.colorScheme()
			switch scheme {
			case ColorSchemeDark:
				return [][]byte{[]byte("\x1b[?997;1n")}
			case ColorSchemeLight:
				return [][]byte{[]byte("\x1b[?997;2n")}
			}
		} else if !private && mode == 6 {
			return [][]byte{[]byte(fmt.Sprintf("\x1b[%d;%dR", s.cursorY+1, s.cursorX+1))}
		} else if !private && mode == 5 {
			return [][]byte{[]byte("\x1b[0n")}
		}
	case 'c':
		if !private && arg0(0, 0) == 0 {
			return [][]byte{[]byte("\x1b[?62;22c")}
		}
	}
	return nil
}

func (vt *pureVt) applySGR(nums []int) {
	if len(nums) == 0 {
		nums = []int{0}
	}
	for i := 0; i < len(nums); i++ {
		n := nums[i]
		if n < 0 {
			n = 0
		}
		switch {
		case n == 0:
			vt.curFg, vt.curBg, vt.curFlags = -1, -1, 0
		case n == 1:
			vt.curFlags |= CellBold
		case n == 2:
			vt.curFlags |= CellFaint
		case n == 3:
			vt.curFlags |= CellItalic
		case n == 4:
			vt.curFlags |= CellUnderline
		case n == 5, n == 6:
			vt.curFlags |= CellBlink
		case n == 7:
			vt.curFlags |= CellInverse
		case n == 8:
			vt.curFlags |= CellInvisible
		case n == 9:
			vt.curFlags |= CellStrikethrough
		case n == 22:
			vt.curFlags &^= CellBold | CellFaint
		case n == 23:
			vt.curFlags &^= CellItalic
		case n == 24:
			vt.curFlags &^= CellUnderline
		case n == 25:
			vt.curFlags &^= CellBlink
		case n == 27:
			vt.curFlags &^= CellInverse
		case n == 28:
			vt.curFlags &^= CellInvisible
		case n == 29:
			vt.curFlags &^= CellStrikethrough
		case n == 53:
			vt.curFlags |= CellOverline
		case n == 55:
			vt.curFlags &^= CellOverline
		case n >= 30 && n <= 37:
			vt.curFg = vt.palette[n-30]
		case n == 39:
			vt.curFg = -1
		case n >= 40 && n <= 47:
			vt.curBg = vt.palette[n-40]
		case n == 49:
			vt.curBg = -1
		case n >= 90 && n <= 97:
			vt.curFg = vt.palette[8+n-90]
		case n >= 100 && n <= 107:
			vt.curBg = vt.palette[8+n-100]
		case n == 38 || n == 48:
			isFg := n == 38
			if i+1 < len(nums) {
				switch nums[i+1] {
				case 5:
					if i+2 < len(nums) {
						idx := clampInt(nums[i+2], 0, 255)
						if isFg {
							vt.curFg = vt.palette[idx]
						} else {
							vt.curBg = vt.palette[idx]
						}
						i += 2
					}
				case 2:
					if i+4 < len(nums) {
						r := clampInt(nums[i+2], 0, 255)
						g := clampInt(nums[i+3], 0, 255)
						b := clampInt(nums[i+4], 0, 255)
						rgb := (r << 16) | (g << 8) | b
						if isFg {
							vt.curFg = rgb
						} else {
							vt.curBg = rgb
						}
						i += 4
					}
				}
			}
		}
	}
}

func (vt *pureVt) handleOSC(payload string) [][]byte {
	semi := strings.IndexByte(payload, ';')
	if semi < 0 {
		return nil
	}
	cmd := payload[:semi]
	rest := payload[semi+1:]
	switch cmd {
	case "0", "2":
		vt.title = rest
	case "10":
		if rest == "?" {
			return [][]byte{[]byte(formatOSCColor(10, vt.fgDefault))}
		}
	case "11":
		if rest == "?" {
			return [][]byte{[]byte(formatOSCColor(11, vt.bgDefault))}
		}
	case "12":
		if rest == "?" {
			c := vt.fgDefault
			if vt.cursorColor != nil {
				c = *vt.cursorColor
			}
			return [][]byte{[]byte(formatOSCColor(12, c))}
		}
	case "4":
		parts := strings.SplitN(rest, ";", 2)
		if len(parts) == 2 && parts[1] == "?" {
			idx, err := strconv.Atoi(parts[0])
			if err == nil && idx >= 0 && idx < 256 {
				r := (vt.palette[idx] >> 16) & 0xff
				g := (vt.palette[idx] >> 8) & 0xff
				b := vt.palette[idx] & 0xff
				resp := fmt.Sprintf("\x1b]4;%d;rgb:%02x%02x/%02x%02x/%02x%02x\x07", idx, r, r, g, g, b, b)
				return [][]byte{[]byte(resp)}
			}
		}
	}
	return nil
}

func formatOSCColor(op, rgb int) string {
	r := (rgb >> 16) & 0xff
	g := (rgb >> 8) & 0xff
	b := rgb & 0xff
	return fmt.Sprintf("\x1b]%d;rgb:%02x%02x/%02x%02x/%02x%02x\x07", op, r, r, g, g, b, b)
}

func clearRowRange(row *vtRow, from, to int) {
	if from < 0 {
		from = 0
	}
	if to > len(row.cells) {
		to = len(row.cells)
	}
	for i := from; i < to; i++ {
		row.cells[i] = Cell{Width: 1, Fg: -1, Bg: -1}
	}
	row.dirty = true
}

func parseCSIParams(raw string) []int {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ";")
	out := make([]int, len(parts))
	for i, p := range parts {
		if p == "" {
			out[i] = -1
			continue
		}
		v, err := strconv.Atoi(p)
		if err != nil {
			out[i] = -1
			continue
		}
		out[i] = v
	}
	return out
}

func (vt *pureVt) Scrollbar() Scrollbar {
	vt.mu.Lock()
	defer vt.mu.Unlock()
	s := vt.active()
	sbLen := 0
	if !vt.altScreen {
		sbLen = len(s.scrollback)
	}
	total := sbLen + vt.rows
	vt.clampScrollLocked()
	return Scrollbar{
		Total:  total,
		Offset: vt.viewOffset,
		Length: vt.rows,
	}
}

func (vt *pureVt) Scroll(delta int) {
	vt.mu.Lock()
	defer vt.mu.Unlock()
	s := vt.active()
	sbLen := 0
	if !vt.altScreen {
		sbLen = len(s.scrollback)
	}
	maxOff := sbLen
	next := vt.viewOffset + delta
	if next < 0 {
		next = 0
	}
	if next >= maxOff {
		next = maxOff
		vt.atBottom = true
	} else {
		vt.atBottom = false
	}
	vt.viewportDirty = vt.viewportDirty || vt.viewOffset != next
	vt.viewOffset = next
}

func (vt *pureVt) ScrollBottom() {
	vt.mu.Lock()
	defer vt.mu.Unlock()
	vt.viewportDirty = vt.viewportDirty || !vt.atBottom
	vt.atBottom = true
	vt.clampScrollLocked()
}

func (vt *pureVt) clampScrollLocked() {
	sbLen := 0
	if !vt.altScreen {
		sbLen = len(vt.primary.scrollback)
	}
	if vt.atBottom || vt.viewOffset > sbLen {
		vt.viewOffset = sbLen
	}
	if vt.viewOffset < 0 {
		vt.viewOffset = 0
	}
}

func (vt *pureVt) Frame(all bool) Frame {
	vt.mu.Lock()
	defer vt.mu.Unlock()
	vt.clampScrollLocked()
	s := vt.active()
	all = all || vt.viewportDirty
	vt.viewportDirty = false
	dirtyKind := "none"
	changed := make([]FrameRow, 0, vt.rows)
	for y := range vt.rows {
		index := vt.viewOffset + y
		var row *vtRow
		if index < len(s.scrollback) {
			row = &s.scrollback[index]
		} else {
			row = &s.lines[index-len(s.scrollback)]
		}
		if all || row.dirty {
			if row.dirty {
				dirtyKind = "partial"
			}
			cells := make([]Cell, len(row.cells))
			copy(cells, row.cells)
			changed = append(changed, FrameRow{Y: y, Cells: cells, Wrapped: row.wrapped})
			row.dirty = false
		}
	}
	if all && len(changed) > 0 {
		dirtyKind = "full"
	}

	var cursor *FrameCursor
	sbLen := 0
	if !vt.altScreen {
		sbLen = len(s.scrollback)
	}
	cursorAbsY := sbLen + s.cursorY
	if !vt.cursorHidden && cursorAbsY >= vt.viewOffset && cursorAbsY < vt.viewOffset+vt.rows {
		cursor = &FrameCursor{
			X:     s.cursorX,
			Y:     cursorAbsY - vt.viewOffset,
			Style: "block",
			Color: vt.cursorColor,
		}
	}
	return Frame{
		Dirty:      dirtyKind,
		Cols:       vt.cols,
		Rows:       vt.rows,
		Foreground: vt.fgDefault,
		Background: vt.bgDefault,
		Cursor:     cursor,
		Changed:    changed,
	}
}

func (vt *pureVt) Snapshot() []byte {
	vt.mu.Lock()
	defer vt.mu.Unlock()
	var buf bytes.Buffer
	if vt.altScreen {
		buf.WriteString("\x1b[?1049h")
	}
	s := vt.active()
	writeLines := func(rows []vtRow, trailingNewline bool) {
		for idx, r := range rows {
			// Find last non-empty cell
			last := len(r.cells) - 1
			for last >= 0 && r.cells[last].Text == "" && r.cells[last].Width != 0 && r.cells[last].Bg == -1 {
				last--
			}
			for c := 0; c <= last; c++ {
				cell := r.cells[c]
				if cell.Width == 0 {
					continue
				}
				if cell.Text == "" {
					buf.WriteByte(' ')
				} else {
					buf.WriteString(cell.Text)
				}
			}
			if idx < len(rows)-1 || trailingNewline {
				if !r.wrapped {
					buf.WriteString("\r\n")
				}
			}
		}
	}
	if !vt.altScreen && len(s.scrollback) > 0 {
		writeLines(s.scrollback, true)
	}
	// Trim trailing empty active rows when positioning cursor, or write active screen cleanly.
	lastActive := len(s.lines) - 1
	for lastActive > s.cursorY && rowIsBlank(s.lines[lastActive]) {
		lastActive--
	}
	writeLines(s.lines[:lastActive+1], false)
	if vt.title != "" {
		fmt.Fprintf(&buf, "\x1b]2;%s\x07", vt.title)
	}
	if vt.decModes[1] {
		buf.WriteString("\x1b[?1h")
	}
	if vt.decModes[2004] {
		buf.WriteString("\x1b[?2004h")
	}
	if vt.decModes[2031] {
		buf.WriteString("\x1b[?2031h")
	}
	if vt.cursorHidden {
		buf.WriteString("\x1b[?25l")
	}
	fmt.Fprintf(&buf, "\x1b[%d;%dH", s.cursorY+1, s.cursorX+1)
	return buf.Bytes()
}

func (vt *pureVt) Text() string {
	vt.mu.Lock()
	defer vt.mu.Unlock()
	s := vt.active()
	var lines []string
	appendRows := func(rows []vtRow) {
		var cur strings.Builder
		for _, r := range rows {
			for _, cell := range r.cells {
				if cell.Width == 0 {
					continue
				}
				if cell.Text == "" {
					cur.WriteByte(' ')
				} else {
					cur.WriteString(cell.Text)
				}
			}
			if !r.wrapped {
				lines = append(lines, strings.TrimRight(cur.String(), " \t"))
				cur.Reset()
			}
		}
		if cur.Len() > 0 {
			lines = append(lines, strings.TrimRight(cur.String(), " \t"))
		}
	}
	if !vt.altScreen {
		appendRows(s.scrollback)
	}
	appendRows(s.lines)
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

func (vt *pureVt) EncodeKey(input KeyInput) ([]byte, bool) {
	vt.mu.Lock()
	appCursor := vt.decModes[1]
	vt.mu.Unlock()

	runes := []rune(input.Key)
	var single rune
	hasSingle := len(runes) == 1
	if hasSingle {
		single = runes[0]
	}
	printable := hasSingle && single >= 0x20 && single != 0x7f
	hasCode := input.Code != ""
	if !hasCode && !printable {
		return nil, false
	}

	modParam := 1
	if input.Shift {
		modParam += 1
	}
	if input.Alt {
		modParam += 2
	}
	if input.Ctrl {
		modParam += 4
	}

	prefixAlt := func(b []byte) ([]byte, bool) {
		if len(b) == 0 {
			return nil, false
		}
		if input.Alt {
			return append([]byte{0x1b}, b...), true
		}
		return b, true
	}

	switch input.Code {
	case "Enter", "NumpadEnter":
		return prefixAlt([]byte{'\r'})
	case "Escape":
		return prefixAlt([]byte{0x1b})
	case "Tab":
		if input.Shift {
			return prefixAlt([]byte("\x1b[Z"))
		}
		return prefixAlt([]byte{'\t'})
	case "Backspace":
		if input.Ctrl {
			return prefixAlt([]byte{0x08})
		}
		return prefixAlt([]byte{0x7f})
	case "ArrowUp":
		return encodeCursorKey('A', modParam, appCursor), true
	case "ArrowDown":
		return encodeCursorKey('B', modParam, appCursor), true
	case "ArrowRight":
		return encodeCursorKey('C', modParam, appCursor), true
	case "ArrowLeft":
		return encodeCursorKey('D', modParam, appCursor), true
	case "Home":
		return encodeCursorKey('H', modParam, appCursor), true
	case "End":
		return encodeCursorKey('F', modParam, appCursor), true
	case "Insert":
		return encodeTildeKey(2, modParam), true
	case "Delete":
		return encodeTildeKey(3, modParam), true
	case "PageUp":
		return encodeTildeKey(5, modParam), true
	case "PageDown":
		return encodeTildeKey(6, modParam), true
	case "F1":
		return encodeSS3OrCSI('P', modParam), true
	case "F2":
		return encodeSS3OrCSI('Q', modParam), true
	case "F3":
		return encodeSS3OrCSI('R', modParam), true
	case "F4":
		return encodeSS3OrCSI('S', modParam), true
	case "F5":
		return encodeTildeKey(15, modParam), true
	case "F6":
		return encodeTildeKey(17, modParam), true
	case "F7":
		return encodeTildeKey(18, modParam), true
	case "F8":
		return encodeTildeKey(19, modParam), true
	case "F9":
		return encodeTildeKey(20, modParam), true
	case "F10":
		return encodeTildeKey(21, modParam), true
	case "F11":
		return encodeTildeKey(23, modParam), true
	case "F12":
		return encodeTildeKey(24, modParam), true
	}

	if input.Ctrl {
		ch := single
		if !hasSingle && strings.HasPrefix(input.Code, "Key") && len(input.Code) == 4 {
			ch = rune(input.Code[3])
		}
		if ch >= 'A' && ch <= 'Z' {
			ch = ch - 'A' + 'a'
		}
		if ch >= 'a' && ch <= 'z' {
			return prefixAlt([]byte{byte(ch - 'a' + 1)})
		}
		switch ch {
		case ' ', '@', '2':
			return prefixAlt([]byte{0x00})
		case '[', '3':
			return prefixAlt([]byte{0x1b})
		case '\\', '4':
			return prefixAlt([]byte{0x1c})
		case ']', '5':
			return prefixAlt([]byte{0x1d})
		case '^', '6':
			return prefixAlt([]byte{0x1e})
		case '_', '7', '/':
			return prefixAlt([]byte{0x1f})
		case '?', '8':
			return prefixAlt([]byte{0x7f})
		}
	}

	if printable {
		return prefixAlt([]byte(string(single)))
	}
	if input.Code == "Space" {
		return prefixAlt([]byte{' '})
	}
	return nil, false
}

func encodeCursorKey(final byte, modParam int, appCursor bool) []byte {
	if modParam > 1 {
		return []byte(fmt.Sprintf("\x1b[1;%d%c", modParam, final))
	}
	if appCursor {
		return []byte{0x1b, 'O', final}
	}
	return []byte{0x1b, '[', final}
}

func encodeSS3OrCSI(final byte, modParam int) []byte {
	if modParam > 1 {
		return []byte(fmt.Sprintf("\x1b[1;%d%c", modParam, final))
	}
	return []byte{0x1b, 'O', final}
}

func encodeTildeKey(num, modParam int) []byte {
	if modParam > 1 {
		return []byte(fmt.Sprintf("\x1b[%d;%d~", num, modParam))
	}
	return []byte(fmt.Sprintf("\x1b[%d~", num))
}

func (vt *pureVt) EncodePaste(text string) []byte {
	vt.mu.Lock()
	bracketed := vt.decModes[2004]
	vt.mu.Unlock()

	var safe strings.Builder
	for _, r := range text {
		if r == '\n' || r == '\r' || r == '\t' || r >= 0x20 && r != 0x7f {
			if r == '\n' {
				safe.WriteByte('\r')
			} else {
				safe.WriteRune(r)
			}
		}
	}
	if !bracketed {
		return []byte(safe.String())
	}
	return []byte("\x1b[200~" + safe.String() + "\x1b[201~")
}

func (vt *pureVt) Err() error {
	vt.mu.Lock()
	defer vt.mu.Unlock()
	if vt.freed {
		return fmt.Errorf("terminal closed")
	}
	return nil
}

func (vt *pureVt) Free() {
	vt.mu.Lock()
	vt.freed = true
	vt.mu.Unlock()
}

func rowIsBlank(r vtRow) bool {
	for _, c := range r.cells {
		if c.Text != "" && c.Text != " " {
			return false
		}
	}
	return true
}

func runeCellWidth(r rune) int {
	if r == 0 {
		return 0
	}
	// Combining diacritics and zero-width marks.
	if (r >= 0x0300 && r <= 0x036f) ||
		(r >= 0x1ab0 && r <= 0x1aff) ||
		(r >= 0x1dc0 && r <= 0x1dff) ||
		(r >= 0x20d0 && r <= 0x20ff) ||
		(r >= 0xfe20 && r <= 0xfe2f) {
		return 0
	}
	// Common East Asian Wide / Emoji ranges.
	if r >= 0x1100 && (r <= 0x115f ||
		r == 0x2329 || r == 0x232a ||
		(r >= 0x2e80 && r <= 0xa4cf && r != 0x303f) ||
		(r >= 0xac00 && r <= 0xd7a3) ||
		(r >= 0xf900 && r <= 0xfaff) ||
		(r >= 0xfe10 && r <= 0xfe19) ||
		(r >= 0xfe30 && r <= 0xfe6f) ||
		(r >= 0xff00 && r <= 0xff60) ||
		(r >= 0xffe0 && r <= 0xffe6) ||
		(r >= 0x1f300 && r <= 0x1faff) ||
		(r >= 0x20000 && r <= 0x3fffd)) {
		return 2
	}
	return 1
}

func defaultXtermPalette() [256]int {
	var p [256]int
	base16 := [16]int{
		0x000000, 0xcd0000, 0x00cd00, 0xcdcd00, 0x0000ee, 0xcd00cd, 0x00cdcd, 0xe5e5e5,
		0x7f7f7f, 0xff0000, 0x00ff00, 0xffff00, 0x5c5cff, 0xff00ff, 0x00ffff, 0xffffff,
	}
	copy(p[:16], base16[:])
	levels := [6]int{0, 0x5f, 0x87, 0xaf, 0xd7, 0xff}
	for i := 16; i < 232; i++ {
		n := i - 16
		r := levels[n/36]
		g := levels[(n/6)%6]
		b := levels[n%6]
		p[i] = (r << 16) | (g << 8) | b
	}
	for i := 232; i < 256; i++ {
		v := 8 + (i-232)*10
		p[i] = (v << 16) | (v << 8) | v
	}
	return p
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
