package chrome

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Mirrors apps/p4/plugins/chrome/test/entry-positions.test.ts.

type fakeStorage struct {
	items    map[string]string
	refusing bool
}

func newFakeStorage() *fakeStorage {
	return &fakeStorage{items: make(map[string]string)}
}

func (s *fakeStorage) GetItem(name string) (string, bool, error) {
	v, ok := s.items[name]
	return v, ok, nil
}

func (s *fakeStorage) SetItem(name, value string) error {
	if s.refusing {
		return errors.New("QuotaExceededError: full")
	}
	s.items[name] = value
	return nil
}

// storedKeys returns the keys of the stored JSON object in exact order (oldest first).
func storedKeys(t *testing.T, s *fakeStorage) []string {
	t.Helper()
	raw, ok := s.items[ScrollRecordKey]
	if !ok {
		return nil
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		t.Fatalf("stored record is not a JSON object: %q (err=%v)", raw, err)
	}
	var keys []string
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			t.Fatalf("decode key: %v", err)
		}
		keys = append(keys, k.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatalf("decode value: %v", err)
		}
	}
	return keys
}

func TestEntryPositions(t *testing.T) {
	t.Run("keeps each entry's position in one record, merged with what another frame wrote", func(t *testing.T) {
		storage := newFakeStorage()
		one := NewEntryPositions(storage)
		two := NewEntryPositions(storage)
		one.Set("a", Position{Top: 800, Left: 0})
		two.Set("b", Position{Top: 350, Left: 20})

		if got, ok := one.Get("a"); !ok || got != (Position{800, 0}) {
			t.Fatalf("one.Get(a) = %+v, %v", got, ok)
		}
		if got, ok := one.Get("b"); !ok || got != (Position{350, 20}) {
			t.Fatalf("one.Get(b) = %+v, %v (one frame reads another's)", got, ok)
		}
		if got, ok := two.Get("a"); !ok || got != (Position{800, 0}) {
			t.Fatalf("two.Get(a) = %+v, %v (another frame's write keeps the first frame's entry)", got, ok)
		}
		var storageKeys []string
		for k := range storage.items {
			storageKeys = append(storageKeys, k)
		}
		if !reflect.DeepEqual(storageKeys, []string{"pi.chrome.scroll"}) {
			t.Fatalf("storage keys = %v, want [pi.chrome.scroll]", storageKeys)
		}
		if _, ok := one.Get("c"); ok {
			t.Fatal("expected c to be absent")
		}
	})

	t.Run("keeps the latest 100 positions, an entry written again the latest", func(t *testing.T) {
		storage := newFakeStorage()
		positions := NewEntryPositions(storage)
		for i := 0; i < 100; i++ {
			positions.Set(fmt.Sprintf("e%d", i), Position{Top: float64(i), Left: 0})
		}
		positions.Set("e0", Position{Top: 5, Left: 0})
		positions.Set("new", Position{Top: 1, Left: 0})

		ids := storedKeys(t, storage)
		if len(ids) != 100 {
			t.Fatalf("len(ids) = %d, want 100", len(ids))
		}
		if _, ok := positions.Get("e1"); ok {
			t.Fatal("expected oldest e1 to be dropped")
		}
		if got, ok := positions.Get("e0"); !ok || got != (Position{5, 0}) {
			t.Fatalf("e0 = %+v, %v (written again, kept)", got, ok)
		}
		lastTwo := ids[len(ids)-2:]
		if !reflect.DeepEqual(lastTwo, []string{"e0", "new"}) {
			t.Fatalf("lastTwo = %v, want [e0 new]", lastTwo)
		}
	})

	t.Run("reads a mangled record as none, and skips its broken entries", func(t *testing.T) {
		storage := newFakeStorage()
		positions := NewEntryPositions(storage)
		for _, text := range []string{"not json", "null", "[1,2]", `"text"`} {
			storage.items[ScrollRecordKey] = text
			if _, ok := positions.Get("a"); ok {
				t.Fatalf("expected absent for mangled record %q", text)
			}
		}
		storage.items[ScrollRecordKey] = `{"a":[1,2],"b":"x","c":[1],"d":["1",2],"e":null,"f":[1e309,0]}`
		if got, ok := positions.Get("a"); !ok || got != (Position{1, 2}) {
			t.Fatalf("Get(a) = %+v, %v, want {1 2}", got, ok)
		}
		for _, id := range []string{"b", "c", "d", "e", "f"} {
			if _, ok := positions.Get(id); ok {
				t.Fatalf("expected broken entry %q to be skipped", id)
			}
		}
		positions.Set("g", Position{Top: 3, Left: 4})
		if got := storedKeys(t, storage); !reflect.DeepEqual(got, []string{"a", "g"}) {
			t.Fatalf("stored keys = %v, want [a g]", got)
		}
	})

	t.Run("keeps a position storage refuses as the frame's own, until storage takes a write again", func(t *testing.T) {
		storage := newFakeStorage()
		positions := NewEntryPositions(storage)
		storage.refusing = true
		positions.Set("a", Position{Top: 800, Left: 0})
		if got, ok := positions.Get("a"); !ok || got != (Position{800, 0}) {
			t.Fatalf("positions.Get(a) = %+v, %v", got, ok)
		}
		if _, ok := NewEntryPositions(storage).Get("a"); ok {
			t.Fatal("another frame should not see refused position")
		}
		storage.refusing = false
		positions.Set("a", Position{Top: 900, Left: 0})
		if got, ok := NewEntryPositions(storage).Get("a"); !ok || got != (Position{900, 0}) {
			t.Fatalf("other frame Get(a) = %+v, %v", got, ok)
		}
		if got, ok := positions.Get("a"); !ok || got != (Position{900, 0}) {
			t.Fatalf("positions.Get(a) = %+v, %v", got, ok)
		}
	})

	t.Run("moves a position to the entry a replace put in its place, in one write", func(t *testing.T) {
		storage := newFakeStorage()
		positions := NewEntryPositions(storage)
		positions.Set("a", Position{Top: 800, Left: 0})
		positions.Set("b", Position{Top: 100, Left: 0})
		positions.Move("a", "c")
		if _, ok := positions.Get("a"); ok {
			t.Fatal("replaced entry's position should be gone")
		}
		if got, ok := positions.Get("c"); !ok || got != (Position{800, 0}) {
			t.Fatalf("Get(c) = %+v, %v", got, ok)
		}
		if got := storedKeys(t, storage); !reflect.DeepEqual(got, []string{"b", "c"}) {
			t.Fatalf("stored = %v, want [b c]", got)
		}
		positions.Move("none", "d")
		if _, ok := positions.Get("d"); ok {
			t.Fatal("nothing to move")
		}
	})

	t.Run("keeps the latest 100 positions as the frame's own too", func(t *testing.T) {
		storage := newFakeStorage()
		storage.refusing = true
		positions := NewEntryPositions(storage)
		for i := 0; i < 101; i++ {
			positions.Set(fmt.Sprintf("e%d", i), Position{Top: float64(i), Left: 0})
		}
		if _, ok := positions.Get("e0"); ok {
			t.Fatal("frame's oldest e0 should be dropped")
		}
		if got, ok := positions.Get("e100"); !ok || got != (Position{100, 0}) {
			t.Fatalf("Get(e100) = %+v, %v", got, ok)
		}
	})

	t.Run("keeps a position as the frame's own without storage", func(t *testing.T) {
		positions := NewEntryPositions(nil)
		positions.Set("a", Position{Top: 800, Left: 10})
		if got, ok := positions.Get("a"); !ok || got != (Position{800, 10}) {
			t.Fatalf("Get(a) = %+v, %v", got, ok)
		}
	})
}
