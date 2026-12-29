package testingkit

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// TestModelProviderDir returns the relative directory path to the faux model provider plugin
// (apps/p4/src/api/v1/testing/test-model-provider.ts).
func TestModelProviderDir(root string) string {
	return filepath.Join(root, "src", "api", "v1", "testing", "faux-model-provider")
}

// TestModelProviderArgs configures TestModelProvider.
type TestModelProviderArgs struct {
	Workspace roamapi.WorkspaceID
	By        PagePerson
	Script    []string
	Name      string
}

// TestModelProvider creates a FauxModelProvider thing in args.Workspace owned by args.By.
func TestModelProvider(store *TestThings, args TestModelProviderArgs, ctx context.Context) (roamapi.ThingID, error) {
	if store == nil {
		return "", errors.New("testingkit.TestModelProvider: nil TestThings")
	}
	name := args.Name
	if name == "" {
		name = "Faux"
	}
	var input map[string]any
	if len(args.Script) > 0 {
		input = map[string]any{"script": args.Script}
	}
	return store.Make(FauxModelProvider.Name, name, args.Workspace, input, things.PersonSource(string(args.By.Person)), ctx)
}
