package chrome

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"strconv"
	"strings"
)

// The main area's scroll positions per history entry (`entry-scroll.ts`), kept
// in the tab's session storage so a reload or an apply of the chrome finds
// them. One record for the tab, read and written whole at each step: the frames
// of one origin in the tab share it, each writing its own entries into what is
// there. It keeps the latest 100 positions only. Where storage refuses or is
// full, a position lives in the frame's memory instead.
//
// Upstream: apps/p4/plugins/chrome/entry-positions.ts.

// Position is where a scroller is scrolled to: its top and its left offsets.
type Position struct {
	Top  float64
	Left float64
}

// EntryStorage is the storage backend where positions are kept (the tab's
// session storage, or nil when unavailable).
type EntryStorage interface {
	GetItem(key string) (value string, ok bool, err error)
	SetItem(key, value string) error
}

// ScrollRecordKey is the session storage key for entry positions (`pi.chrome.scroll`).
var ScrollRecordKey = PluginID("scroll")

// MaxKeptPositions is the maximum number of positions retained (twice the 50
// entries a browser keeps of a tab's history).
const MaxKeptPositions = 100

// orderedPositions is an insertion-ordered map of entry ID -> Position (oldest first).
type orderedPositions struct {
	order []string
	byID  map[string]Position
}

func newOrderedPositions() *orderedPositions {
	return &orderedPositions{byID: make(map[string]Position)}
}

func (m *orderedPositions) get(id string) (Position, bool) {
	pos, ok := m.byID[id]
	return pos, ok
}

func (m *orderedPositions) delete(id string) {
	if _, ok := m.byID[id]; !ok {
		return
	}
	delete(m.byID, id)
	for i, k := range m.order {
		if k == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
}

func (m *orderedPositions) set(id string, pos Position) {
	if _, exists := m.byID[id]; !exists {
		m.order = append(m.order, id)
	}
	m.byID[id] = pos
}

func (m *orderedPositions) setLatest(id string, pos Position) {
	m.delete(id)
	m.set(id, pos)
	for len(m.order) > MaxKeptPositions {
		old := m.order[0]
		m.order = m.order[1:]
		delete(m.byID, old)
	}
}

func (m *orderedPositions) marshalJSON() string {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, id := range m.order {
		if i > 0 {
			buf.WriteByte(',')
		}
		keyJSON, _ := json.Marshal(id)
		buf.Write(keyJSON)
		buf.WriteString(":[")
		pos := m.byID[id]
		buf.WriteString(strconv.FormatFloat(pos.Top, 'g', -1, 64))
		buf.WriteByte(',')
		buf.WriteString(strconv.FormatFloat(pos.Left, 'g', -1, 64))
		buf.WriteByte(']')
	}
	buf.WriteByte('}')
	return buf.String()
}

// EntryPositions stores scroll positions of a tab's history entries by entry ID.
type EntryPositions struct {
	storage  EntryStorage
	pageOnly *orderedPositions
}

// NewEntryPositions creates an EntryPositions backed by storage (which may be nil).
func NewEntryPositions(storage EntryStorage) *EntryPositions {
	return &EntryPositions{
		storage:  storage,
		pageOnly: newOrderedPositions(),
	}
}

// Get returns entry id's position if kept (checking frame-only fallback first,
// then shared storage).
func (p *EntryPositions) Get(id string) (Position, bool) {
	if pos, ok := p.pageOnly.get(id); ok {
		return pos, true
	}
	stored := p.stored()
	if stored == nil {
		return Position{}, false
	}
	return stored.get(id)
}

// Set keeps position as entry id's latest position, dropping the oldest beyond
// MaxKeptPositions.
func (p *EntryPositions) Set(id string, position Position) {
	record := p.stored()
	if record == nil {
		record = newOrderedPositions()
	}
	p.keep(record, id, position)
}

// Move moves entry from's position (if kept) to entry to in a single write.
func (p *EntryPositions) Move(from, to string) {
	record := p.stored()
	if record == nil {
		record = newOrderedPositions()
	}
	pos, ok := p.pageOnly.get(from)
	if !ok {
		pos, ok = record.get(from)
	}
	if !ok {
		return
	}
	p.pageOnly.delete(from)
	record.delete(from)
	p.keep(record, to, pos)
}

func (p *EntryPositions) keep(record *orderedPositions, id string, position Position) {
	record.setLatest(id, position)
	if p.written(record) {
		p.pageOnly.delete(id)
	} else {
		p.pageOnly.setLatest(id, position)
	}
}

func (p *EntryPositions) written(record *orderedPositions) bool {
	if p.storage == nil {
		return false
	}
	return p.storage.SetItem(ScrollRecordKey, record.marshalJSON()) == nil
}

func (p *EntryPositions) stored() *orderedPositions {
	if p.storage == nil {
		return nil
	}
	text, ok, err := p.storage.GetItem(ScrollRecordKey)
	if err != nil || !ok {
		return nil
	}
	return parsePositionsRecord(text)
}

// parsePositionsRecord parses a JSON object of `id -> [top, left]` preserving
// key order, returning nil if the record is not a valid JSON object, and
// skipping any entry whose value is not an array starting with two finite numbers.
func parsePositionsRecord(text string) *orderedPositions {
	dec := json.NewDecoder(strings.NewReader(text))
	tok, err := dec.Token()
	if err != nil {
		return nil
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '{' {
		return nil
	}
	positions := newOrderedPositions()
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil
		}
		id, ok := keyTok.(string)
		if !ok {
			return nil
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil
		}
		if pos, valid := parsePositionPair(raw); valid {
			positions.set(id, pos)
		}
	}
	endTok, err := dec.Token()
	if err != nil {
		return nil
	}
	if endDelim, ok := endTok.(json.Delim); !ok || endDelim != '}' {
		return nil
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil
	}
	return positions
}

func parsePositionPair(raw json.RawMessage) (Position, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return Position{}, false
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '[' {
		return Position{}, false
	}
	var vals [2]float64
	for i := 0; i < 2; i++ {
		if !dec.More() {
			return Position{}, false
		}
		elemTok, err := dec.Token()
		if err != nil {
			return Position{}, false
		}
		num, ok := elemTok.(json.Number)
		if !ok {
			return Position{}, false
		}
		f, err := strconv.ParseFloat(num.String(), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return Position{}, false
		}
		vals[i] = f
	}
	return Position{Top: vals[0], Left: vals[1]}, true
}
