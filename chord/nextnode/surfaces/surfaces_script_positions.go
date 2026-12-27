package surfaces

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Ports packages/chord/src/node/surfaces/script-positions.ts (decision "Page positions in published scripts"): where a
// position a page's stack names in a plugin's registered script is in the plugin's sources, through the script's inline
// source map. A map is parsed at the first position looked up in its script and kept on the published entry, so it goes
// with the last kept set showing it.

// PagePosition is where a page's position in a published plugin script is in the plugin's sources; lines and columns from 1.
type PagePosition struct {
	// Plugin is the plugin's name (Chord's: its folder's path).
	Plugin string
	// Source is the file, relative to the plugin's directory (`web.tsx`, `../shared/rows.ts`), as its source map names it.
	Source string
	Line   int
	Column int
	// Name is the original name the map gives: given the frame's function (fn), its name at its declaration; without, the
	// identifier's at the position; empty where the map has none.
	Name string
}

// pagePositionOf looks up 0-based line:column in script; fn (optional, minified function name from stack) is resolved
// to its original name at its nearest whole-word occurrence at or before line:column.
func pagePositionOf(script *published, line, column int, fn string) (PagePosition, bool) {
	sm, starts := script.parsed()
	if sm == nil {
		return PagePosition{}, false
	}
	entry, found := sm.findEntry(line, generatedColumn(script, line, column))
	if !found || !entry.hasSource {
		return PagePosition{}, false
	}
	name := entry.name
	if fn != "" {
		name = originalNameOf(script, sm, starts, line, column, fn)
	}
	return PagePosition{
		Plugin: script.plugin,
		Source: strings.ReplaceAll(entry.originalSource, "\\", "/"),
		Line:   entry.originalLine + 1,
		Column: entry.originalColumn + 1,
		Name:   name,
	}, true
}

// originalNameOf is the original name of identifier fn at its nearest whole-word occurrence at or before line:column.
func originalNameOf(script *published, sm *parsedSourceMap, starts []int, line, column int, fn string) string {
	text := script.combined
	at := len(text)
	if line >= 0 && line < len(starts) {
		at = starts[line]
	}
	at += column
	for at >= 0 {
		at = lastIndexOfFrom(text, fn, at)
		if at < 0 {
			return ""
		}
		beforeOK := at == 0 || !isIdentifierByte(text[at-1])
		afterAt := at + len(fn)
		afterOK := afterAt >= len(text) || !isIdentifierByte(text[afterAt])
		if beforeOK && afterOK {
			break
		}
		at--
	}
	if at < 0 {
		return ""
	}
	found := lineOf(starts, at)
	entry, ok := sm.findEntry(found, generatedColumn(script, found, at-starts[found]))
	if !ok || !entry.hasSource {
		return ""
	}
	return entry.name
}

// lastIndexOfFrom matches JavaScript's String.prototype.lastIndexOf(needle, fromIndex): the greatest index i <= from
// such that text[i:i+len(needle)] == needle, or -1 if none.
func lastIndexOfFrom(text, needle string, from int) int {
	if len(needle) == 0 {
		return min(max(from, 0), len(text))
	}
	if from < 0 || len(needle) > len(text) {
		return -1
	}
	end := min(from+len(needle), len(text))
	return strings.LastIndex(text[:end], needle)
}

func isIdentifierByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '$'
}

func generatedColumn(script *published, line, column int) int {
	if line == 0 {
		return column - script.shift
	}
	return column
}

func lineStarts(text string) []int {
	starts := []int{0}
	for i := range len(text) {
		if text[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func lineOf(starts []int, at int) int {
	low, high := 0, len(starts)-1
	for low < high {
		middle := (low + high + 1) >> 1
		if starts[middle] <= at {
			low = middle
		} else {
			high = middle - 1
		}
	}
	return low
}

const sourceMapComment = "//# sourceMappingURL="

var inlineSourceMapPattern = regexp.MustCompile(`//# sourceMappingURL=data:application/json;base64,([A-Za-z0-9+/=]+)\s*$`)

// mapOf extracts and parses the inline source map comment on its own line before the closing call.
func mapOf(text string) *parsedSourceMap {
	at := strings.LastIndex(text, sourceMapComment)
	if at < 0 {
		return nil
	}
	end := strings.IndexByte(text[at:], '\n')
	line := text[at:]
	if end >= 0 {
		line = text[at : at+end]
	}
	match := inlineSourceMapPattern.FindStringSubmatch(line)
	if match == nil {
		return nil
	}
	decoded, err := base64.StdEncoding.DecodeString(match[1])
	if err != nil {
		return nil
	}
	sm, err := parseSourceMap(decoded)
	if err != nil {
		return nil
	}
	return sm
}

type sourceMapEntry struct {
	originalSource string
	hasSource      bool
	originalLine   int
	originalColumn int
	name           string
}

type sourceMapping struct {
	line, column int
	sourceMapEntry
}

type parsedSourceMap struct {
	mappings []sourceMapping
}

func parseSourceMap(text []byte) (*parsedSourceMap, error) {
	var raw struct {
		Sources  []string `json:"sources"`
		Names    []string `json:"names"`
		Mappings string   `json:"mappings"`
	}
	if err := json.Unmarshal(text, &raw); err != nil {
		return nil, err
	}
	m := &parsedSourceMap{}
	if err := m.parse(raw.Sources, raw.Names, raw.Mappings); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *parsedSourceMap) parse(sources, names []string, mappings string) error {
	var line, column, sourceIndex, sourceLine, sourceColumn, nameIndex int
	var source string
	var hasSource bool
	if len(sources) > 0 {
		source, hasSource = sources[0], true
	}
	at := 0
	isSeparator := func() bool { return at >= len(mappings) || mappings[at] == ',' || mappings[at] == ';' }
	for {
		if at < len(mappings) && mappings[at] == ',' {
			at++
		} else {
			for at < len(mappings) && mappings[at] == ';' {
				line++
				column = 0
				at++
			}
			if at >= len(mappings) {
				return nil
			}
		}
		delta, err := decodeVLQ(mappings, &at)
		if err != nil {
			return err
		}
		column += delta
		if isSeparator() {
			m.mappings = append(m.mappings, sourceMapping{line: line, column: column})
			continue
		}
		if delta, err = decodeVLQ(mappings, &at); err != nil {
			return err
		}
		if delta != 0 {
			sourceIndex += delta
			hasSource = sourceIndex >= 0 && sourceIndex < len(sources)
			source = ""
			if hasSource {
				source = sources[sourceIndex]
			}
		}
		if delta, err = decodeVLQ(mappings, &at); err != nil {
			return err
		}
		sourceLine += delta
		if delta, err = decodeVLQ(mappings, &at); err != nil {
			return err
		}
		sourceColumn += delta
		name := ""
		if !isSeparator() {
			if delta, err = decodeVLQ(mappings, &at); err != nil {
				return err
			}
			nameIndex += delta
			if nameIndex >= 0 && nameIndex < len(names) {
				name = names[nameIndex]
			}
		}
		m.mappings = append(m.mappings, sourceMapping{
			line: line, column: column,
			sourceMapEntry: sourceMapEntry{
				originalSource: source,
				hasSource:      hasSource,
				originalLine:   sourceLine,
				originalColumn: sourceColumn,
				name:           name,
			},
		})
	}
}

const vlqAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

func decodeVLQ(text string, at *int) (int, error) {
	result, shift := 0, 0
	for {
		if *at >= len(text) {
			return 0, errors.New("source map: mappings end inside a VLQ")
		}
		digit := strings.IndexByte(vlqAlphabet, text[*at])
		if digit < 0 {
			return 0, fmt.Errorf("source map: %q is no base64 digit", text[*at])
		}
		*at++
		result += (digit & 0x1f) << shift
		shift += 5
		if digit&0x20 == 0 {
			break
		}
	}
	negative := result&1 == 1
	result >>= 1
	if negative {
		return -result, nil
	}
	return result, nil
}

func (m *parsedSourceMap) findEntry(line, column int) (sourceMapEntry, bool) {
	first, count := 0, len(m.mappings)
	before := func(mapping sourceMapping) bool {
		return line < mapping.line || (line == mapping.line && column < mapping.column)
	}
	for count > 1 {
		step := count >> 1
		middle := first + step
		if before(m.mappings[middle]) {
			count = step
		} else {
			first = middle
			count -= step
		}
	}
	if first >= len(m.mappings) {
		return sourceMapEntry{}, false
	}
	mapping := m.mappings[first]
	if first == 0 && before(mapping) {
		return sourceMapEntry{}, false
	}
	return mapping.sourceMapEntry, true
}
