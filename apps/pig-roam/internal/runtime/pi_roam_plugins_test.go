// SPDX-License-Identifier: MIT

package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAdoptPiRoamPlugins(t *testing.T) {
	root := t.TempDir()
	write := func(path, text string) {
		t.Helper()
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("bare/plugin.json", `{"name":"shaun.copy-block","version":"0.1.0"}`)
	write("own/plugin.json", `{"name":"a.own"}`)
	write("own/package.json", `{"name":"own-package"}`)
	write("reserved/plugin.json", `{"name":"pi.coding"}`)
	write("escape/plugin.json", `{"name":"../x.y"}`)
	write("broken/plugin.json", `{`)
	write("ours/web.ts", ``)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "plugin.json"), []byte(`{"name":"a.linked"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	linked := os.Symlink(outside, filepath.Join(root, "linked")) == nil

	problems := strings.Join(adoptPiRoamPlugins(root), "\n")
	for _, name := range []string{"reserved", "escape", "broken"} {
		if !strings.Contains(problems, name+": ") {
			t.Errorf("%s was not reported in:\n%s", name, problems)
		}
		if _, err := os.Stat(filepath.Join(root, name, "package.json")); err == nil {
			t.Errorf("%s got a package.json", name)
		}
	}
	raw, err := os.ReadFile(filepath.Join(root, "bare", "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	var made struct{ Name, Version string }
	if err := json.Unmarshal(raw, &made); err != nil || made.Name != "shaun.copy-block" || made.Version != "0.1.0" {
		t.Errorf("bare: %s, %v", raw, err)
	}
	if raw, _ := os.ReadFile(filepath.Join(root, "own", "package.json")); string(raw) != `{"name":"own-package"}` {
		t.Errorf("a plugin's own package.json was changed: %s", raw)
	}
	if _, err := os.Stat(filepath.Join(root, "ours", "package.json")); err == nil {
		t.Error("a folder with no plugin.json got a package.json")
	}
	if _, err := os.Stat(filepath.Join(outside, "package.json")); linked && err == nil {
		t.Error("a linked folder was written to")
	}
	if again := adoptPiRoamPlugins(root); len(again) != 3 {
		t.Errorf("a second pass reported %q", again)
	}
}
