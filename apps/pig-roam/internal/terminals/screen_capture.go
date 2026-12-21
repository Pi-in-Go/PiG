package terminals

// A headless terminal's screen as the agents read it (capture, and a read while
// a full-screen program shows): plain text, the rows of the screen with up to
// some lines of scrollback before them, trailing blank lines left out.
// Ports apps/p4/plugins/terminals/screen-capture.ts.

import (
	"strings"
	"unicode"
)

// MaxCaptureScrollback is the maximum scrollback lines a capture answers.
const MaxCaptureScrollback = 5000

// CaptureScreen returns vt's screen as plain text, with up to scrollback lines
// (at most MaxCaptureScrollback) before it.
func CaptureScreen(vt VtTerminal, scrollback int) string {
	if scrollback < 0 {
		scrollback = 0
	}
	if scrollback > MaxCaptureScrollback {
		scrollback = MaxCaptureScrollback
	}
	sb := vt.Scrollbar()
	first := sb.Total - sb.Length - scrollback
	if first < 0 {
		first = 0
	}
	var lines []string
	vt.ScrollBottom()
	vt.Scroll(first - (sb.Total - sb.Length))
	next := first
	for {
		shown := vt.Scrollbar()
		frame := vt.Frame(true)
		rows := make([]string, len(frame.Changed))
		for i, row := range frame.Changed {
			rows[i] = plainCaptureRow(row.Cells)
		}
		skip := next - shown.Offset
		if skip < 0 {
			skip = 0
		}
		if skip < len(rows) {
			lines = append(lines, rows[skip:]...)
		}
		next = shown.Offset + len(rows)
		if shown.Offset+shown.Length >= shown.Total || len(rows) == 0 {
			break
		}
		vt.Scroll(shown.Length)
	}
	vt.ScrollBottom()
	for len(lines) > 0 && PlainText(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

func plainCaptureRow(cells []Cell) string {
	var b strings.Builder
	for _, c := range cells {
		if c.Width == 0 {
			continue
		}
		if c.Text == "" {
			b.WriteByte(' ')
		} else {
			b.WriteString(c.Text)
		}
	}
	return strings.TrimRightFunc(b.String(), unicode.IsSpace)
}
