// SPDX-License-Identifier: MIT

package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPluginFileSwitches(t *testing.T) {
	for _, tc := range []struct {
		name, cfg string
		want      bool
	}{
		{"off", `{"plugins":{"off":["review.notes"]}}`, false},
		{"unset", "", true},
		{"in both lists", `{"plugins":{"off":["review.notes"],"on":["review.notes"]}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "plugins", "review")
			if err := os.MkdirAll(path, 0700); err != nil {
				t.Fatal(err)
			}
			if tc.cfg != "" {
				if err := os.WriteFile(filepath.Join(dir, "pi.json"), []byte(tc.cfg), 0600); err != nil {
					t.Fatal(err)
				}
			}
			for file, contents := range map[string]string{
				"plugin.json": `{"name":"review.notes","version":"1.0.0"}`,
				"server.ts":   `import { defineFacet } from "@pig-roam/app/v1"; export default defineFacet(() => {});`,
				"worker.ts":   `import { defineFacet } from "@pig-roam/app/v1"; export default defineFacet(() => {});`,
				"web.ts":      `import { defineFacet } from "@pig-roam/app/v1/web"; export default defineFacet(() => {});`,
			} {
				if err := os.WriteFile(filepath.Join(path, file), []byte(contents), 0600); err != nil {
					t.Fatal(err)
				}
			}
			rt, err := Start(t.Context(), Options{DataDir: dir, HomeDir: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			defer rt.Close(t.Context())
			check := func(want bool) {
				t.Helper()
				app := rt.ChordApp()
				if app == nil {
					t.Fatal(rt.Status().ChordError)
				}
				for _, kind := range []string{"server", "worker", "web"} {
					scripts, err := app.Plugins.Component.Scripts(kind, t.Context())
					if err != nil {
						t.Fatal(err)
					}
					found := false
					for _, s := range scripts {
						if s.Plugin.Name == "review.notes" {
							found = true
						}
					}
					if found != want {
						t.Errorf("%s executable set includes review.notes = %v; want %v", kind, found, want)
					}
				}
			}
			check(tc.want)
			if tc.name == "unset" {
				for _, off := range []bool{true, false} {
					cfg := "{}"
					if off {
						cfg = `{"plugins":{"off":["review.notes"]}}`
					}
					if err := os.WriteFile(filepath.Join(dir, "pi.json"), []byte(cfg), 0600); err != nil {
						t.Fatal(err)
					}
					if res, err := rt.Apply(t.Context()); err != nil || !res.OK {
						t.Fatalf("Apply: %+v, %v", res, err)
					}
					check(!off)
				}
			}
		})
	}
}
