package layout

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// Each pane grid's arrangement, per person, device and host: one storage record
// per grid, `pi.layout.grid:<person>:<key>` (`GridRecordKey`) = `{ lastUse, grid }`
// (`grid`: the host's JSON, read back through the host's own parse function, a
// trust boundary), with no shared index, so two browser tabs writing different
// grids never clobber each other (on one grid the last write wins). Bounded
// without a cap: on a quota failure this person's records are evicted least
// recently used first, one at a time, the write retried; if it never fits, the
// evicted ones are written back and this grid stays in page state for the
// page's life, as it does when storage is refused. Records are scanned only on
// a quota failure.
//
// Upstream: apps/p4/plugins/layout/grid-store.ts.

// ErrQuotaExceeded is returned by GridStorage.SetItem when storage is full
// (matching the browser's DOMException with name "QuotaExceededError").
var ErrQuotaExceeded = errors.New("layout: quota exceeded")

// GridStorage is the part of browser Storage that GridStore uses.
// Any error from SetItem other than ErrQuotaExceeded is treated as storage
// being refused/unavailable.
// Upstream: grid-store.ts:19.
type GridStorage interface {
	GetItem(name string) (value string, ok bool, err error)
	SetItem(name, value string) error
	RemoveItem(name string) error
	Key(index int) (name string, ok bool)
	Len() int
}

// gridRecordData is one record as stored.
// Upstream: grid-store.ts:22.
type gridRecordData struct {
	LastUse float64 `json:"lastUse"`
	Grid    any     `json:"grid"`
}

// gridPrefix is the layout plugin's name for its records in storage.
// Upstream: grid-store.ts:25 (`GRID`).
const gridPrefix = PluginName + ".grid"

// GridRecordKey is the storage name of person's grid key: the layout plugin's
// name for its records, then `:`, the person, `:`, and the host's key. A
// person's id (a UUID) holds no `:`, so the key, last, may hold any.
// Upstream: grid-store.ts:124 (`gridRecord`).
func GridRecordKey(person base.PersonId, key string) string {
	return gridPrefix + ":" + string(person) + ":" + key
}

// GridStore holds the grids of one page: written through to storage where it
// takes them, else kept in memory for the page's life.
// Upstream: grid-store.ts:28.
type GridStore struct {
	mu       sync.Mutex
	storage  GridStorage
	now      func() float64
	pageOnly map[string]gridRecordData
}

// NewGridStore creates a GridStore over storage using now as its clock
// (defaults to current Unix milliseconds when nil).
// Upstream: grid-store.ts:34.
func NewGridStore(storage GridStorage, now func() float64) *GridStore {
	if now == nil {
		now = func() float64 { return float64(time.Now().UnixMilli()) }
	}
	return &GridStore{
		storage:  storage,
		now:      now,
		pageOnly: make(map[string]gridRecordData),
	}
}

// Read returns person's grid key and records its use; ok is false when none is
// stored.
// Upstream: grid-store.ts:40.
func (s *GridStore) Read(person base.PersonId, key string) (any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	grid, ok := s.peekLocked(person, key)
	if ok {
		s.writeLocked(person, key, grid)
	}
	return grid, ok
}

// Peek returns person's grid key without recording its use; ok is false when
// none is stored.
// Upstream: grid-store.ts:47.
func (s *GridStore) Peek(person base.PersonId, key string) (any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.peekLocked(person, key)
}

func (s *GridStore) peekLocked(person base.PersonId, key string) (any, bool) {
	name := GridRecordKey(person, key)
	if rec, ok := s.pageOnly[name]; ok {
		return rec.Grid, true
	}
	if rec, ok := s.storedLocked(name); ok {
		return rec.Grid, true
	}
	return nil, false
}

// Write stores person's grid key with its latest use timestamp. On quota
// failure, it evicts this person's least recently used records one at a time;
// if it never fits, evicted records are restored and the grid stays in
// page-only memory.
// Upstream: grid-store.ts:53.
func (s *GridStore) Write(person base.PersonId, key string, grid any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writeLocked(person, key, grid)
}

func (s *GridStore) writeLocked(person base.PersonId, key string, grid any) {
	name := GridRecordKey(person, key)
	raw, err := marshalNoEscape(gridRecordData{LastUse: s.now(), Grid: grid})
	if err == nil && s.storage != nil && s.fitsLocked(person, name, string(raw)) {
		delete(s.pageOnly, name)
		return
	}
	s.pageOnly[name] = gridRecordData{LastUse: s.now(), Grid: grid}
}

// Drop deletes person's grid key from both page-only memory and storage.
// Upstream: grid-store.ts:61.
func (s *GridStore) Drop(person base.PersonId, key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name := GridRecordKey(person, key)
	delete(s.pageOnly, name)
	if s.storage != nil {
		// Storage refused: the record was page state only.
		_ = s.storage.RemoveItem(name)
	}
}

type writeOutcome int

const (
	writeWritten writeOutcome = iota
	writeFull
	writeRefused
)

func tryWrite(storage GridStorage, name, text string) writeOutcome {
	err := storage.SetItem(name, text)
	if err == nil {
		return writeWritten
	}
	if errors.Is(err, ErrQuotaExceeded) {
		return writeFull
	}
	return writeRefused
}

type evictedEntry struct {
	name string
	text string
}

// fitsLocked writes text as name; on a quota failure evicts person's other
// records least recently used first, one at a time, retrying, and writes the
// evicted back when it never fits.
// Upstream: grid-store.ts:75.
func (s *GridStore) fitsLocked(person base.PersonId, name, text string) bool {
	first := tryWrite(s.storage, name, text)
	if first != writeFull {
		return first == writeWritten
	}
	var evicted []evictedEntry
	for _, victim := range s.leastRecentLocked(person, name) {
		old, ok, err := s.storage.GetItem(victim)
		if err != nil || !ok {
			continue
		}
		_ = s.storage.RemoveItem(victim)
		evicted = append(evicted, evictedEntry{name: victim, text: old})
		if tryWrite(s.storage, name, text) == writeWritten {
			return true
		}
	}
	for _, entry := range evicted {
		tryWrite(s.storage, entry.name, entry.text)
	}
	return false
}

// leastRecentLocked returns person's stored record keys except `except`,
// ordered least recently used first.
// Upstream: grid-store.ts:92.
func (s *GridStore) leastRecentLocked(person base.PersonId, except string) []string {
	prefix := gridPrefix + ":" + string(person) + ":"
	type candidate struct {
		name    string
		lastUse float64
	}
	var found []candidate
	n := s.storage.Len()
	for i := 0; i < n; i++ {
		name, ok := s.storage.Key(i)
		if !ok || name == except || !strings.HasPrefix(name, prefix) {
			continue
		}
		lastUse := 0.0
		if rec, ok := s.storedLocked(name); ok {
			lastUse = rec.LastUse
		}
		found = append(found, candidate{name: name, lastUse: lastUse})
	}
	sort.SliceStable(found, func(i, j int) bool {
		return found[i].lastUse < found[j].lastUse
	})
	out := make([]string, len(found))
	for i, c := range found {
		out[i] = c.name
	}
	return out
}

// storedLocked parses record name from storage (false if missing, unreadable,
// or malformed).
// Upstream: grid-store.ts:105.
func (s *GridStore) storedLocked(name string) (gridRecordData, bool) {
	if s.storage == nil {
		return gridRecordData{}, false
	}
	text, ok, err := s.storage.GetItem(name)
	if err != nil || !ok {
		return gridRecordData{}, false
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(text), &raw); err != nil || raw == nil {
		return gridRecordData{}, false
	}
	lastUse, hasLastUse := raw["lastUse"].(float64)
	grid, hasGrid := raw["grid"]
	if !hasLastUse || !hasGrid {
		return gridRecordData{}, false
	}
	return gridRecordData{LastUse: lastUse, Grid: grid}, true
}

// GridStores is the registry `pi.layout.grids` v1 holding the page's GridStore.
// Upstream: grid-store.ts:140.
var GridStores = mustRegistry[*GridStore, *GridStore](PluginID("grids"), 1)

func mustRegistry[C, V any](name string, version int) registries.Registry[C, V] {
	reg, err := registries.DefineRegistry[C, V](name, registries.DefineRegistryOptions{Version: version})
	if err != nil {
		panic(fmt.Sprintf("layout: define registry %s: %v", name, err))
	}
	return reg
}

// StoredGridOptions configures a StoredGridHold, mirroring useStoredGrid's
// options (`parse` and `initial`).
// Upstream: grid-store.ts:153.
type StoredGridOptions[G any] struct {
	Parse   func(value any) (G, bool)
	Initial G
}

// StoredGridHold is the non-UI state model of upstream `useStoredGrid`:
// it holds a host's grid key for a signed-in person, reads once per
// (store, person, key) meeting, drops writes before store and person are known,
// and re-reads from storage whenever a key is met again (so another tab's newer
// write wins).
// Upstream: grid-store.ts:151-187.
type StoredGridHold[G any] struct {
	store   *GridStore
	person  base.PersonId
	key     string
	options StoredGridOptions[G]

	hasMeeting bool
	meetingID  uint64
	stored     G
	hasStored  bool

	hasWritten       bool
	writtenMeetingID uint64
	written          G
}

// NewStoredGridHold creates a StoredGridHold and opens its initial meeting.
func NewStoredGridHold[G any](store *GridStore, person base.PersonId, key string, options StoredGridOptions[G]) *StoredGridHold[G] {
	h := &StoredGridHold[G]{options: options}
	h.Meet(store, person, key)
	return h
}

// Meet updates the hold's (store, person, key). Whenever any of the three
// changes, a new meeting starts: storage is peeked and parsed, and use is
// recorded via Read.
func (h *StoredGridHold[G]) Meet(store *GridStore, person base.PersonId, key string) {
	if h.hasMeeting && h.store == store && h.person == person && h.key == key {
		return
	}
	h.store = store
	h.person = person
	h.key = key
	h.hasStored = false
	var zero G
	h.stored = zero
	if store == nil || person == "" {
		h.hasMeeting = false
		return
	}
	h.hasMeeting = true
	h.meetingID++
	if value, ok := store.Peek(person, key); ok && h.options.Parse != nil {
		if parsed, valid := h.options.Parse(value); valid {
			h.stored = parsed
			h.hasStored = true
		}
	}
	// Record use, mirroring useEffect(() => store.read(person, key)).
	store.Read(person, key)
}

// SetOptions refreshes Parse and Initial without re-reading storage for the
// current meeting (mirroring useStoredGrid's latest ref).
func (h *StoredGridHold[G]) SetOptions(options StoredGridOptions[G]) {
	h.options = options
}

// Grid returns the currently shown grid: the value written during this meeting,
// else the parsed stored value, else Initial.
func (h *StoredGridHold[G]) Grid() G {
	if h.hasWritten && h.hasMeeting && h.writtenMeetingID == h.meetingID {
		return h.written
	}
	if h.hasMeeting && h.hasStored {
		return h.stored
	}
	return h.options.Initial
}

// Set writes grid for the current meeting. Before store and person are known,
// the write is dropped so it cannot hide an unread record.
func (h *StoredGridHold[G]) Set(grid G) {
	if !h.hasMeeting || h.store == nil || h.person == "" {
		return
	}
	h.hasWritten = true
	h.writtenMeetingID = h.meetingID
	h.written = grid
	h.store.Write(h.person, h.key, grid)
}

// Drop deletes the stored record for the current person and key.
func (h *StoredGridHold[G]) Drop() {
	if h.store == nil || h.person == "" {
		return
	}
	h.store.Drop(h.person, h.key)
}
