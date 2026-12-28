package tui

// child_lines.go: ChildLines and ChildLinesAnchor for scroll anchoring across rewraps.
//
// Ports upstream ChildLines / ChildLinesAnchor / getRenderedChildLines from packages/tui/src/tui.ts.

import (
	"reflect"
	"slices"
	"unicode/utf8"

	"github.com/Pi-in-Go/PiG/tui/widthx"
)

type childEntry struct {
	nested     bool
	lines      []string
	childLines *ChildLines
}

func (e childEntry) height() int {
	if e.nested {
		return e.childLines.Height
	}
	return len(e.lines)
}

// ChildLines holds the structured child output of a Container from its last render.
type ChildLines struct {
	Width    int
	Children []Component
	entries  []childEntry
	Height   int
	joined   []string
}

// JoinLines returns all lines flattened into a single slice, caching the result.
func (cl *ChildLines) JoinLines() []string {
	if cl.joined == nil {
		lines := make([]string, cl.Height)
		appendChildEntries(cl.entries, lines, 0)
		cl.joined = lines
	}
	return cl.joined
}

func appendChildEntries(entries []childEntry, into []string, at int) int {
	for _, entry := range entries {
		if entry.nested {
			at = appendChildEntries(entry.childLines.entries, into, at)
			continue
		}
		copy(into[at:], entry.lines)
		at += len(entry.lines)
	}
	return at
}

// ChildLinesAnchor identifies a place in a container's output that survives rewrapping.
// The leaf child is found by its index path so repeated instances of one component stay apart.
// Inside it the place is the visible text above it, which rewrapping does not change.
type ChildLinesAnchor struct {
	Path           []int
	Component      Component
	TextBefore     int
	Blank          bool
	BlankRowsAbove int
}

// AnchorAt returns the anchor for row, or nil if row is out of range.
func (cl *ChildLines) AnchorAt(row int) *ChildLinesAnchor {
	if row < 0 || row >= cl.Height {
		return nil
	}
	var path []int
	current := cl
	offset := row
	for {
		index := 0
		for index < len(current.entries) && offset >= current.entries[index].height() {
			offset -= current.entries[index].height()
			index++
		}
		if index >= len(current.entries) {
			return nil
		}
		entry := current.entries[index]
		path = append(path, index)
		if entry.nested {
			current = entry.childLines
			continue
		}
		textBefore := 0
		for line := range offset {
			textBefore += countAnchorText(entry.lines[line])
		}
		anchor := &ChildLinesAnchor{
			Path:       path,
			Component:  current.Children[index],
			TextBefore: textBefore,
		}
		if countAnchorText(entry.lines[offset]) == 0 {
			blankRowsAbove := 0
			for blankRowsAbove < offset && countAnchorText(entry.lines[offset-blankRowsAbove-1]) == 0 {
				blankRowsAbove++
			}
			anchor.Blank = true
			anchor.BlankRowsAbove = blankRowsAbove
		}
		return anchor
	}
}

// RowOf returns the row that shows anchor in these lines, or (0, false) when another component is at the anchor's path.
func (cl *ChildLines) RowOf(anchor *ChildLinesAnchor) (int, bool) {
	if anchor == nil {
		return 0, false
	}
	baseRow, lines, ok := followChildPath(cl, anchor.Path, anchor.Component)
	if !ok {
		return 0, false
	}
	index := 0
	count := 0
	if !anchor.Blank {
		// The row holding the first character after the text above.
		for index < len(lines) && count+countAnchorText(lines[index]) <= anchor.TextBefore {
			count += countAnchorText(lines[index])
			index++
		}
	} else {
		// The first row after the text above, then as many blank rows on as were above the anchor.
		for index < len(lines) && count < anchor.TextBefore {
			count += countAnchorText(lines[index])
			index++
		}
		for blank := 0; blank < anchor.BlankRowsAbove && index+1 < len(lines); blank++ {
			if countAnchorText(lines[index+1]) > 0 {
				break
			}
			index++
		}
	}
	// Text cut off at this width (code blocks, tool output) can leave less text than was above the anchor.
	return baseRow + min(index, max(0, len(lines)-1)), true
}

func followChildPath(cl *ChildLines, path []int, component Component) (int, []string, bool) {
	current := cl
	row := 0
	for depth, index := range path {
		if index < 0 || index >= len(current.entries) {
			return 0, nil, false
		}
		for previous := range index {
			row += current.entries[previous].height()
		}
		entry := current.entries[index]
		if depth == len(path)-1 {
			if !entry.nested && sameAnchorComponent(current.Children[index], component) {
				return row, entry.lines, true
			}
			return 0, nil, false
		}
		if !entry.nested {
			return 0, nil, false
		}
		current = entry.childLines
	}
	return 0, nil, false
}

func sameAnchorComponent(a, b Component) bool {
	if a == nil || b == nil {
		return a == b
	}
	ta, tb := reflect.TypeOf(a), reflect.TypeOf(b)
	if ta != tb || !ta.Comparable() {
		return false
	}
	return a == b
}

// countAnchorText returns the number of visible UTF-16 code units in a rendered line that keep their count
// at any width: escape sequences, spaces, NBSP, and box-drawing/block characters (U+2500..U+259F) are skipped.
func countAnchorText(line string) int {
	count := 0
	for i := 0; i < len(line); {
		if line[i] == 0x1b {
			if n := widthx.ExtractAnsi(line, i); n > 0 {
				i += n
				continue
			}
		}
		r, size := utf8.DecodeRuneInString(line[i:])
		if r > 0x20 && r != 0xa0 && (r < 0x2500 || r > 0x259f) {
			if r > 0xFFFF {
				count += 2
			} else {
				count++
			}
		}
		i += size
	}
	return count
}

type childLinesProvider interface {
	RenderedChildLines() *ChildLines
}

// GetRenderedChildLines returns the ChildLines a Container kept from its last render, or nil for other components.
func GetRenderedChildLines(component Component) *ChildLines {
	if p, ok := component.(childLinesProvider); ok {
		return p.RenderedChildLines()
	}
	return nil
}

// RenderChildLines ports upstream Container[RENDER_CHILD_LINES](width) (packages/tui/src/tui.ts:707):
// renders the container's children at width and returns their structured ChildLines snapshot.
func (c *Container) RenderChildLines(width int) *ChildLines {
	c.mu.Lock()
	defer c.mu.Unlock()
	lines := c.renderBorrowedLocked(width, false)
	if cl := c.renderedChildLinesLocked(); cl != nil {
		return cl
	}
	part := slices.Clone(lines)
	return &ChildLines{
		Width:    width,
		Children: slices.Clone(c.children),
		entries:  []childEntry{{lines: part}},
		Height:   len(part),
	}
}

// RenderedChildLines ports upstream Container[RENDERED_CHILD_LINES]() (packages/tui/src/tui.ts:713):
// returns the ChildLines snapshot of c's last uncapped render, or nil before render.
func (c *Container) RenderedChildLines() *ChildLines {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.renderedChildLinesLocked()
}

// renderedChildLinesLocked builds (and memoizes per renderVersion) the ChildLines snapshot of c's last uncapped render.
// c.mu must be held.
func (c *Container) renderedChildLinesLocked() *ChildLines {
	if !c.layoutValid {
		return nil
	}
	if c.lastChildLines != nil && c.lastChildLinesVer == c.renderVersion {
		return c.lastChildLines
	}
	n := len(c.builtKids)
	children := slices.Clone(c.builtKids)
	entries := make([]childEntry, n)
	height := 0
	start := 0
	leafTotal := 0
	for i, ch := range children {
		end := c.builtEnds[i]
		if nested, ok := ch.(*Container); ok {
			if nestedCL := nested.RenderedChildLines(); nestedCL != nil && nestedCL.Height == end-start {
				entries[i] = childEntry{nested: true, childLines: nestedCL}
				height += nestedCL.Height
				start = end
				continue
			}
		}
		leafTotal += end - start
		start = end
	}
	var leafLines []string
	if leafTotal > 0 {
		leafLines = make([]string, leafTotal)
	}
	leafPos := 0
	start = 0
	for i := range children {
		end := c.builtEnds[i]
		if entries[i].nested {
			start = end
			continue
		}
		count := end - start
		part := leafLines[leafPos : leafPos+count : leafPos+count]
		copy(part, c.renderedLines[start:end])
		entries[i] = childEntry{lines: part}
		leafPos += count
		height += count
		start = end
	}
	cl := &ChildLines{
		Width:    c.layoutWidth,
		Children: children,
		entries:  entries,
		Height:   height,
	}
	c.lastChildLines = cl
	c.lastChildLinesVer = c.renderVersion
	return cl
}
