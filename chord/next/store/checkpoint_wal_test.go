package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckpointWALTruncatesAndKeepsCommittedState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.sqlite")
	store := openStoreAt(t, path)
	if id := storeCreated(t, store); id != 2 {
		t.Fatalf("first id = %d, want 2", id)
	}
	walPath := path + "-wal"
	before, err := os.Stat(walPath)
	noError(t, err)
	if before.Size() == 0 {
		t.Fatal("committed state left an empty WAL, nothing to checkpoint")
	}
	noError(t, store.CheckpointWAL(background))
	after, err := os.Stat(walPath)
	noError(t, err)
	if after.Size() != 0 {
		t.Fatalf("WAL size after checkpoint = %d, want 0", after.Size())
	}
	noError(t, store.Close(background))
	reopened := openStoreAt(t, path)
	t.Cleanup(func() { _ = reopened.Close(background) })
	if reopened.LastSeq() != 1 {
		t.Fatalf("reopened lastSeq = %d, want 1", reopened.LastSeq())
	}
}

func TestCheckpointWALRefusesCanceledContextAndClosedStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.sqlite")
	store := openStoreAt(t, path)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := store.CheckpointWAL(ctx); err == nil {
		t.Fatal("canceled context checkpoint succeeded")
	}
	if id := storeCreated(t, store); id != 2 {
		t.Fatalf("store unusable after canceled checkpoint: first id = %d, want 2", id)
	}
	noError(t, store.Close(background))
	if err := store.CheckpointWAL(background); err == nil {
		t.Fatal("closed store checkpoint succeeded")
	}
}
