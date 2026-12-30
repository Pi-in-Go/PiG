package codingagent

// Ports packages/coding-agent/src/modes/interactive/components/compacted-history-notice.ts.

import (
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/tui"
)

// CompactedHistoryNoticeComponent is the box at the top of a chat redrawn after
// a live compaction, saying the earlier messages are gone. Styled like the
// compaction summary it points to, so the two read as a pair.
//
// upstream: modes/interactive/components/compacted-history-notice.ts
type CompactedHistoryNoticeComponent struct {
	*tui.Box
}

// NewCompactedHistoryNoticeComponent creates a compacted-history notice box.
func NewCompactedHistoryNoticeComponent(tokensBefore, outputPad int) *CompactedHistoryNoticeComponent {
	box := tui.NewBox()
	box.PaddingX = outputPad
	box.PaddingY = 1
	box.BgFn = func(s string) string {
		return tui.ActiveTheme().Bg("customMessageBg", s)
	}
	tokens := formatCommaInt(tokensBefore)
	box.AddChild(tui.NewThemedText(func() string {
		return tui.ActiveTheme().Fg("customMessageLabel", "\x1b[1m[earlier messages compacted]\x1b[22m")
	}, 0, 0))
	box.AddChild(tui.NewSpacer(1))
	box.AddChild(tui.NewThemedText(func() string {
		t := tui.ActiveTheme()
		return t.Fg("customMessageText", fmt.Sprintf("Messages before this point (%s tokens) were compacted into the summary below. ", tokens)) +
			t.Fg("dim", "/tree shows the full history.")
	}, 0, 0))
	return &CompactedHistoryNoticeComponent{Box: box}
}

// SetOutputPad updates horizontal padding of the notice box.
func (c *CompactedHistoryNoticeComponent) SetOutputPad(outputPad int) {
	c.PaddingX = outputPad
}

func formatCommaInt(n int) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprintf("%d", n)
	//portlint:allow utf16units s is ASCII decimal digits from fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
		if rem < len(s) {
			b.WriteByte(',')
		}
	}
	for i := rem; i < len(s); i += 3 {
		if i > rem {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}
