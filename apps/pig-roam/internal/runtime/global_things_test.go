// SPDX-License-Identifier: MIT

package runtime

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// Upstream seeds one thing per settings kind in Global (each kind's `seed`); a restart keeps them and makes no more.
func TestGlobalHoldsItsSeededThings(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dataDir := filepath.Join(t.TempDir(), "instance")
	want := []string{
		"AGENTS.md files", "Backup", "Coding tools", "mcp.json", "Port forwards", "Prompt templates",
		"Public address", "Skills", "Subagents", "This device", "Vault",
	}
	for _, start := range []string{"first", "second"} {
		rt, err := Start(ctx, Options{DataDir: dataDir, DisableChord: true})
		if err != nil {
			t.Fatalf("%s Start: %v", start, err)
		}
		w := rt.ThingsWorld()
		snap, err := rt.ListManagedThings(things.PersonCaller(w.MachineOwner()), "")
		if err != nil {
			t.Fatalf("%s ListManagedThings: %v", start, err)
		}
		var names []string
		for _, row := range snap.Here {
			if app := slices.Contains([]string{"Home", "Coding", "Sessions", "Notes", "Plugins"}, row.Name); row.App != app {
				t.Errorf("%s start: %q app = %v, want %v", start, row.Name, row.App, app)
			}
			names = append(names, row.Name)
		}
		for _, name := range want {
			if n := len(slices.DeleteFunc(slices.Clone(names), func(s string) bool { return s != name })); n != 1 {
				t.Errorf("%s start: Global holds %d %q, want 1 (have %q)", start, n, name, names)
			}
		}
		if err := rt.Close(ctx); err != nil {
			t.Fatalf("%s Close: %v", start, err)
		}
	}
}
