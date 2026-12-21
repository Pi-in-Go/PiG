package layout

import (
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

// Mirrors apps/p4/plugins/layout/test/grid-store.test.ts and the grid-store
// rule in apps/p4/plugins/layout/test/mutations.ts.

// fakeStorage holds at most capacity characters (names and values), full past
// it, matching FakeStorage in upstream grid-store.test.ts.
type fakeStorage struct {
	items    map[string]string
	order    []string
	capacity int
	refuse   bool
}

func newFakeStorage(capacity int) *fakeStorage {
	return &fakeStorage{
		items:    make(map[string]string),
		capacity: capacity,
	}
}

func (f *fakeStorage) Len() int { return len(f.order) }

func (f *fakeStorage) Key(index int) (string, bool) {
	if index < 0 || index >= len(f.order) {
		return "", false
	}
	return f.order[index], true
}

func (f *fakeStorage) GetItem(name string) (string, bool, error) {
	if f.refuse {
		return "", false, errors.New("storage refused")
	}
	v, ok := f.items[name]
	return v, ok, nil
}

func (f *fakeStorage) SetItem(name, value string) error {
	if f.refuse {
		return errors.New("storage refused")
	}
	used := 0
	for k, v := range f.items {
		if k == name {
			continue
		}
		used += len(k) + len(v)
	}
	if used+len(name)+len(value) > f.capacity {
		return ErrQuotaExceeded
	}
	if _, exists := f.items[name]; !exists {
		f.order = append(f.order, name)
	}
	f.items[name] = value
	return nil
}

func (f *fakeStorage) RemoveItem(name string) error {
	if f.refuse {
		return errors.New("storage refused")
	}
	if _, exists := f.items[name]; !exists {
		return nil
	}
	delete(f.items, name)
	for i, k := range f.order {
		if k == name {
			f.order = append(f.order[:i], f.order[i+1:]...)
			break
		}
	}
	return nil
}

func (f *fakeStorage) sortedKeys() []string {
	keys := make([]string, 0, len(f.items))
	for k := range f.items {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func storeOn(storage GridStorage) *GridStore {
	now := 0.0
	return NewGridStore(storage, func() float64 {
		now++
		return now
	})
}

func TestGridStore(t *testing.T) {
	anna := base.PersonId("anna")
	leo := base.PersonId("leo")

	// Astra, ERNDL-1539 round 1, should 5 (and mutations.ts rule 4).
	t.Run("names a record by the layout plugin's name, `:`, the person and the host's key", func(t *testing.T) {
		got := GridRecordKey(anna, "w.x:y")
		want := "pi.layout.grid:anna:w.x:y"
		if got != want {
			t.Fatalf("a record's name: the plugin's name, then `:` — got %q, want %q", got, want)
		}
	})

	t.Run("keeps one record per grid with its last use, two grids apart", func(t *testing.T) {
		storage := newFakeStorage(10_000)
		store := storeOn(storage)
		store.Write(anna, "home", map[string]any{"tree": 1.0})
		store.Write(anna, "w.coding", map[string]any{"tree": 2.0})

		rawHome, ok, _ := storage.GetItem("pi.layout.grid:anna:home")
		if !ok {
			t.Fatalf("missing home record")
		}
		var parsedHome map[string]any
		if err := json.Unmarshal([]byte(rawHome), &parsedHome); err != nil {
			t.Fatalf("unmarshal home: %v", err)
		}
		wantHome := map[string]any{"lastUse": 1.0, "grid": map[string]any{"tree": 1.0}}
		if !reflect.DeepEqual(parsedHome, wantHome) {
			t.Fatalf("home = %#v, want %#v", parsedHome, wantHome)
		}

		gotCoding, ok := store.Read(anna, "w.coding")
		if !ok || !reflect.DeepEqual(gotCoding, map[string]any{"tree": 2.0}) {
			t.Fatalf("read w.coding = (%#v, %v)", gotCoding, ok)
		}
		rawCoding, _, _ := storage.GetItem("pi.layout.grid:anna:w.coding")
		var parsedCoding map[string]any
		_ = json.Unmarshal([]byte(rawCoding), &parsedCoding)
		if parsedCoding["lastUse"] != 3.0 {
			t.Fatalf("w.coding lastUse = %v, want 3", parsedCoding["lastUse"])
		}
	})

	t.Run("peeks a record as a render reads it, recording no use", func(t *testing.T) {
		storage := newFakeStorage(10_000)
		store := storeOn(storage)
		store.Write(anna, "home", map[string]any{"tree": 1.0})
		got, ok := store.Peek(anna, "home")
		if !ok || !reflect.DeepEqual(got, map[string]any{"tree": 1.0}) {
			t.Fatalf("peek home = (%#v, %v)", got, ok)
		}
		rawHome, _, _ := storage.GetItem("pi.layout.grid:anna:home")
		var parsedHome map[string]any
		_ = json.Unmarshal([]byte(rawHome), &parsedHome)
		if parsedHome["lastUse"] != 1.0 {
			t.Fatalf("home lastUse = %v, want 1", parsedHome["lastUse"])
		}
		if _, ok := store.Peek(anna, "none"); ok {
			t.Fatalf("expected peek(none) false")
		}
	})

	t.Run("evicts this person's least recently used records first, until the write fits", func(t *testing.T) {
		storage := newFakeStorage(222)
		store := storeOn(storage)
		store.Write(anna, "a", strings.Repeat("x", 20))
		store.Write(anna, "b", strings.Repeat("x", 20))
		store.Write(leo, "c", strings.Repeat("x", 10))
		store.Read(anna, "a")
		store.Write(anna, "d", strings.Repeat("x", 30))
		want := []string{
			"pi.layout.grid:anna:a",
			"pi.layout.grid:anna:d",
			"pi.layout.grid:leo:c",
		}
		if got := storage.sortedKeys(); !reflect.DeepEqual(got, want) {
			t.Fatalf("keys = %v, want %v", got, want)
		}
	})

	t.Run("writes the evicted back and keeps the grid in page state when it never fits", func(t *testing.T) {
		storage := newFakeStorage(120)
		store := storeOn(storage)
		store.Write(anna, "a", strings.Repeat("x", 20))
		store.Write(anna, "big", strings.Repeat("x", 500))
		wantKeys := []string{"pi.layout.grid:anna:a"}
		if got := storage.sortedKeys(); !reflect.DeepEqual(got, wantKeys) {
			t.Fatalf("keys = %v, want %v", got, wantKeys)
		}
		gotBig, ok := store.Read(anna, "big")
		if !ok || gotBig != strings.Repeat("x", 500) {
			t.Fatalf("read big = (%v, %v)", gotBig, ok)
		}
	})

	t.Run("keeps every grid in page state with storage refused, and drops a record", func(t *testing.T) {
		for _, storage := range []GridStorage{nil, &fakeStorage{items: map[string]string{}, refuse: true}} {
			store := storeOn(storage)
			store.Write(anna, "home", map[string]any{"tree": 1.0})
			got, ok := store.Read(anna, "home")
			if !ok || !reflect.DeepEqual(got, map[string]any{"tree": 1.0}) {
				t.Fatalf("read home = (%#v, %v)", got, ok)
			}
			store.Drop(anna, "home")
			if _, ok := store.Read(anna, "home"); ok {
				t.Fatalf("expected dropped home to be gone")
			}
		}
	})

	t.Run("reads a mangled record as none", func(t *testing.T) {
		storage := newFakeStorage(1000)
		_ = storage.SetItem("pi.layout.grid:anna:home", "{not json")
		_ = storage.SetItem("pi.layout.grid:anna:other", `{"grid":1}`)
		store := storeOn(storage)
		if _, ok := store.Read(anna, "home"); ok {
			t.Fatalf("expected mangled json to read as none")
		}
		if _, ok := store.Read(anna, "other"); ok {
			t.Fatalf("expected record without lastUse to read as none")
		}
	})
}

func TestStoredGridHoldAndRegistry(t *testing.T) {
	if GridStores.Name != "pi.layout.grids" || GridStores.Version != 1 {
		t.Fatalf("GridStores = (%q, v%d), want (pi.layout.grids, v1)", GridStores.Name, GridStores.Version)
	}

	// Mirrors the useStoredGrid rule from grid-store.test.ts (ERNDL-1274 round 1 recheck, must 3).
	t.Run("reads a key's record again when it meets the key again: another tab's newer write wins", func(t *testing.T) {
		storage := newFakeStorage(10_000)
		store := storeOn(storage)
		anna := base.PersonId("anna")
		parseStr := func(v any) (string, bool) {
			s, ok := v.(string)
			return s, ok
		}

		hold := NewStoredGridHold(store, anna, "A", StoredGridOptions[string]{
			Parse:   parseStr,
			Initial: "empty",
		})
		if got := hold.Grid(); got != "empty" {
			t.Fatalf("initial grid = %q, want empty", got)
		}
		hold.Set("first")
		if got := hold.Grid(); got != "first" {
			t.Fatalf("after set = %q, want first", got)
		}

		// Switch to B.
		hold.Meet(store, anna, "B")
		if got := hold.Grid(); got != "empty" {
			t.Fatalf("key B = %q, want empty", got)
		}

		// Another browser tab writes A directly to storage while this page shows B.
		_ = storage.SetItem(GridRecordKey(anna, "A"), `{"lastUse":999,"grid":"newer"}`)

		// Meet A again: must re-read storage and show "newer".
		hold.Meet(store, anna, "A")
		if got := hold.Grid(); got != "newer" {
			t.Fatalf("met A again = %q, want newer", got)
		}
	})

	t.Run("drops writes before store and person are known so an unread record is never hidden", func(t *testing.T) {
		storage := newFakeStorage(10_000)
		store := storeOn(storage)
		anna := base.PersonId("anna")
		store.Write(anna, "A", "saved")

		parseStr := func(v any) (string, bool) {
			s, ok := v.(string)
			return s, ok
		}
		hold := NewStoredGridHold(nil, "", "A", StoredGridOptions[string]{
			Parse:   parseStr,
			Initial: "empty",
		})
		hold.Set("premature")
		if got := hold.Grid(); got != "empty" {
			t.Fatalf("before person known, grid = %q, want empty", got)
		}
		hold.Meet(store, anna, "A")
		if got := hold.Grid(); got != "saved" {
			t.Fatalf("once known, grid = %q, want saved", got)
		}
		hold.Drop()
		if _, ok := store.Peek(anna, "A"); ok {
			t.Fatalf("expected dropped record to be removed")
		}
	})
}
