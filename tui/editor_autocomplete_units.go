package tui

// Ports packages/tui/src/components/editor.ts

import (
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/internal/jsstring"
)

// removedTrigger records a completion item's Trigger (the `@` of a file search) that the editor
// removed from the text. The editor puts it back only in the lines it passes to the provider,
// while the cursor stays in that token.
type removedTrigger struct {
	trigger  string
	line     int
	col      int    // byte offset in e.lines[line] where trigger was removed
	before   string // e.lines[line][:col]
	inserted string // inserted token text without trigger (and without trailing space after a file)
}

// autocompleteToken records the token an open autocomplete list replaces, as the provider saw it
// (via completionView): its line, its byte start offset in the view line, the view line's text
// before it, the view token text, and the provider's prefix then.
type autocompleteToken struct {
	line   int
	start  int
	before string
	text   string
	prefix string
}

// isRemovedTriggerToken reports whether token matches the text from a removed trigger to the cursor
// while completion continues: an unquoted path or an open quoted one (editor.ts removedTriggerTokenRegex).
func isRemovedTriggerToken(token string) bool {
	if strings.HasPrefix(token, `"`) {
		return !strings.Contains(token[1:], `"`)
	}
	return !strings.ContainsFunc(token, autocompleteSeparator)
}

// baseAutocompleteView preserves the provider's byte-offset contract while the editor stores UTF-16 positions.
// A position inside a surrogate pair needs a split WTF-8 view; its UTF-16 units are unchanged.
func (e *Editor) baseAutocompleteView() ([]string, int, int) {
	row, col := e.cursor[0], e.cursor[1]
	line := e.lines[row]
	length := jsstring.Length(line)
	if col >= length {
		return e.lines, row, len(line) + col - length
	}
	if col < 0 {
		return e.lines, row, col
	}
	before := jsstring.Slice(line, 0, col)
	if strings.HasPrefix(line, before) {
		return e.lines, row, len(before)
	}
	lines := slices.Clone(e.lines)
	lines[row] = before + jsstring.Slice(line, col)
	return lines, row, len(before)
}

// completionView returns the lines and cursor byte column the provider sees: the editor's own, or,
// while the cursor is still in the token of a removed trigger, with that trigger back in place, so
// the provider sees the text it completed and continues there. Forgets the trigger once the token changed.
func (e *Editor) completionView() ([]string, int, int, *removedTrigger) {
	baseLines, row, baseByteCol := e.baseAutocompleteView()
	trigger := e.removedTrigger
	if trigger == nil {
		return baseLines, row, baseByteCol, nil
	}
	line := ""
	if row >= 0 && row < len(baseLines) {
		line = baseLines[row]
	}
	if trigger.line != row ||
		baseByteCol < trigger.col ||
		//portlint:allow utf16units editor autocomplete offsets are UTF-8 byte offsets
		baseByteCol > len(line) ||
		!strings.HasPrefix(line, trigger.before) {
		e.removedTrigger = nil
		return baseLines, row, baseByteCol, nil
	}
	//portlint:allow utf16units editor autocomplete offsets are UTF-8 byte offsets
	token := line[trigger.col:baseByteCol]
	if !strings.HasPrefix(token, trigger.inserted) || !isRemovedTriggerToken(token) {
		e.removedTrigger = nil
		return baseLines, row, baseByteCol, nil
	}
	viewLines := slices.Clone(baseLines)
	//portlint:allow utf16units editor autocomplete offsets are UTF-8 byte offsets
	viewLines[row] = trigger.before + trigger.trigger + line[trigger.col:]
	return viewLines, row, baseByteCol + len(trigger.trigger), trigger
}

// autocompleteView returns the provider's view of the buffer and cursor byte offset, including any removed trigger.
func (e *Editor) autocompleteView() ([]string, int, int) {
	lines, row, byteCol, _ := e.completionView()
	return lines, row, byteCol
}

// completionTextBeforeCursor returns the text before the cursor as the provider sees it (completionView).
func (e *Editor) completionTextBeforeCursor() string {
	lines, row, byteCol, _ := e.completionView()
	if row < 0 || row >= len(lines) {
		return ""
	}
	line := lines[row]
	//portlint:allow utf16units editor autocomplete offsets are UTF-8 byte offsets
	return line[:max(0, min(byteCol, len(line)))]
}

// recordAutocompleteToken records the token the open autocomplete list was computed for.
func (e *Editor) recordAutocompleteToken(prefix string) {
	lines, row, viewCol, _ := e.completionView()
	line := ""
	if row >= 0 && row < len(lines) {
		line = lines[row]
	}
	start := viewCol - len(prefix)
	before := ""
	text := ""
	if start >= 0 && start <= len(line) {
		before = line[:start]
		//portlint:allow utf16units editor autocomplete offsets are UTF-8 byte offsets
		text = line[start:min(viewCol, len(line))]
	}
	e.autocompleteToken = &autocompleteToken{
		line:   row,
		start:  start,
		before: before,
		text:   text,
		prefix: prefix,
	}
}

// currentAutocompletePrefix returns the prefix to apply the open list's item with, adapting to characters
// typed before the refreshed list arrived, or ("", false) when the cursor left the token or text before it changed.
func (e *Editor) currentAutocompletePrefix() (string, bool) {
	token := e.autocompleteToken
	if token == nil || token.start < 0 || e.cursor[0] != token.line {
		return "", false
	}
	lines, row, viewCol, _ := e.completionView()
	line := ""
	if row >= 0 && row < len(lines) {
		line = lines[row]
	}
	//portlint:allow utf16units editor autocomplete offsets are UTF-8 byte offsets
	if viewCol < token.start || viewCol > len(line) || !strings.HasPrefix(line, token.before) {
		return "", false
	}
	//portlint:allow utf16units editor autocomplete offsets are UTF-8 byte offsets
	text := line[token.start:viewCol]
	if text == token.text {
		return token.prefix, true
	}
	return text, true
}

// insertCompletion applies a completion item to the editor's text, given the prefix it replaces before the cursor.
// Maps the provider's result back from completionView: removes any view-restored trigger the provider left in place,
// and removes and remembers the item's own Trigger (e.g. `@`) so completion continues inside an accepted directory.
func (e *Editor) insertCompletion(item AutocompleteItem, prefix string) {
	if e.autocomplete == nil {
		return
	}
	e.saveHistory()
	e.lastAction = ""
	viewLines, cursorLine, viewCol, shown := e.completionView()
	newLines, nl, nc := e.autocomplete.ApplyCompletion(viewLines, cursorLine, viewCol, item, prefix)
	e.removedTrigger = nil

	// The provider replaces `prefix` before the cursor and keeps the rest of the line;
	// a provider that rewrote more leaves the editor nothing it can map back.
	start := viewCol - len(prefix)
	var line string
	if cursorLine >= 0 && cursorLine < len(newLines) {
		line = newLines[cursorLine]
	}
	viewLine := ""
	if cursorLine >= 0 && cursorLine < len(viewLines) {
		viewLine = viewLines[cursorLine]
	}
	cursorCol := nc
	if nl == cursorLine && start >= 0 && start <= len(viewLine) && strings.HasPrefix(line, viewLine[:start]) {
		// A trigger the view put back before the replaced range is the editor's own, still in the provider's result.
		//portlint:allow utf16units editor autocomplete offsets are UTF-8 byte offsets
		if shown != nil && shown.col < start && shown.col+len(shown.trigger) <= len(line) {
			//portlint:allow utf16units editor autocomplete offsets are UTF-8 byte offsets
			line = line[:shown.col] + line[shown.col+len(shown.trigger):]
			start -= len(shown.trigger)
			cursorCol -= len(shown.trigger)
		}
		trigger := item.Trigger
		if trigger != "" &&
			strings.HasPrefix(item.Value, trigger) &&
			start >= 0 &&
			start <= len(line) &&
			strings.HasPrefix(line[start:], trigger) &&
			cursorCol >= start+len(trigger) {
			line = line[:start] + line[start+len(trigger):]
			cursorCol -= len(trigger)
			insEnd := min(cursorCol, start+len(item.Value)-len(trigger))
			insEnd = max(start, min(insEnd, len(line)))
			e.removedTrigger = &removedTrigger{
				trigger:  trigger,
				line:     cursorLine,
				col:      start,
				before:   line[:start],
				inserted: line[start:insEnd],
			}
		}
		newLines = slices.Clone(newLines)
		newLines[cursorLine] = line
		nc = cursorCol
	}
	e.applyAutocompleteState(newLines, nl, nc)
}

func (e *Editor) applyAutocompleteState(lines []string, row, byteCol int) {
	col := byteCol
	if row >= 0 && row < len(lines) && byteCol >= 0 {
		line := lines[row]
		col = jsstring.Length(line[:min(byteCol, len(line))]) + max(0, byteCol-len(line))
	}
	e.lines = make([]string, len(lines))
	for i, line := range lines {
		e.lines[i] = jsstring.Canonical(line)
	}
	e.cursor[0] = row
	e.setCursorCol(col)
}
