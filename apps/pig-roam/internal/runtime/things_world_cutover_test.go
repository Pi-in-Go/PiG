package runtime

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestThingsLegacyImportLeavesJSONUntouched verifies that an existing flat things.json
// is imported once into <dataDir>/things.db on first start and left untouched on disk.
func TestThingsLegacyImportLeavesJSONUntouched(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	dataDir := filepath.Join(t.TempDir(), "legacy-instance")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	legacyPayload := legacyThingsFilePayload{
		Things: []WorkspaceThing{
			{
				ID:          "custom-1",
				Name:        "Imported Note",
				Kind:        "notes.note",
				Route:       "notes",
				Description: "Carried over from legacy things.json",
				Pinned:      true,
			},
			{
				ID:          "custom-2",
				Name:        "Imported Board",
				Kind:        "boards.board",
				Route:       "home",
				Description: "Second legacy item",
				Pinned:      false,
			},
		},
	}
	legacyBytes, err := json.MarshalIndent(legacyPayload, "", "  ")
	if err != nil {
		t.Fatalf("Marshal legacy: %v", err)
	}
	legacyPath := filepath.Join(dataDir, legacyThingsFile)
	if err := os.WriteFile(legacyPath, legacyBytes, 0o600); err != nil {
		t.Fatalf("WriteFile legacy things.json: %v", err)
	}

	rt, err := Start(ctx, Options{DataDir: dataDir, DisableChord: true})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = rt.Close(context.Background()) }()

	list, err := rt.ListThings()
	if err != nil {
		t.Fatalf("ListThings: %v", err)
	}
	// 2 imported legacy things + 2 OneThing singletons ("This device", "Backup").
	if len(list) != 4 {
		t.Fatalf("expected 4 things (2 imported + This device + Backup), got %d: %+v", len(list), list)
	}
	foundPinned := false
	for _, item := range list {
		if item.Name == "Imported Note" && item.Pinned && item.Description == "Carried over from legacy things.json" && item.Route == "notes" {
			foundPinned = true
		}
	}
	if !foundPinned {
		t.Fatalf("expected Imported Note with pinned=true and description preserved, got %+v", list)
	}

	// Verify things.json was left completely untouched.
	afterBytes, err := os.ReadFile(legacyPath)
	if err != nil {
		t.Fatalf("ReadFile legacy things.json after import: %v", err)
	}
	if string(afterBytes) != string(legacyBytes) {
		t.Fatalf("expected legacy things.json to remain untouched")
	}

	// Mutating via CreateThing writes to things.db, not things.json.
	if _, err := rt.CreateThing(WorkspaceThing{Name: "New SQLite Thing", Kind: "notes.note"}); err != nil {
		t.Fatalf("CreateThing: %v", err)
	}
	afterMutBytes, _ := os.ReadFile(legacyPath)
	if string(afterMutBytes) != string(legacyBytes) {
		t.Fatalf("expected CreateThing not to modify legacy things.json")
	}
}
