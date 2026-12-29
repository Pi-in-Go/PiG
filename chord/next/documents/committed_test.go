package documents

import (
	"context"
	"testing"
)

type observingObject struct {
	*object
	committed int
}

func (o *observingObject) Committed(context.Context) { o.committed++ }

func TestDocumentsCommittedAndEnded(t *testing.T) {
	base := newObject(t, objectOptions{})
	obs := &observingObject{object: base}
	docs := NewDocuments(obs)
	token := NewSealToken()

	def := slotListV1(t)
	var handle *Singleton
	var slot *SingletonSlot
	docs.Do(func() {
		raw, err := docs.Declare(def, token, nil)
		if err != nil {
			t.Fatalf("Declare: %v", err)
		}
		handle = raw.(*Singleton)
		slot = handle.Slot
		if err := slot.Hydrate(def, background); err != nil {
			t.Fatalf("Hydrate: %v", err)
		}
	})

	// No-op transaction does not call Committed.
	_, err := docs.Tx(func(_ *Transaction) (any, error) { return nil, nil }, token, background)
	if err != nil {
		t.Fatalf("noop Tx: %v", err)
	}
	if obs.committed != 0 {
		t.Fatalf("committed after noop = %d, want 0", obs.committed)
	}

	// Mutating transaction calls Committed once before adoption.
	_, err = docs.Tx(func(tx *Transaction) (any, error) {
		draft, err := tx.Draft(handle, "")
		if err != nil {
			return nil, err
		}
		_, err = draft.Array("items").Push("hello")
		return nil, err
	}, token, background)
	if err != nil {
		t.Fatalf("mutating Tx: %v", err)
	}
	if obs.committed != 1 {
		t.Fatalf("committed after write = %d, want 1", obs.committed)
	}

	if docs.Ended() || slot.Ended() {
		t.Fatal("Ended() should be false before End")
	}
	docs.Do(func() { docs.End() })
	if !docs.Ended() || !slot.Ended() {
		t.Fatal("Ended() should be true after End")
	}
}
