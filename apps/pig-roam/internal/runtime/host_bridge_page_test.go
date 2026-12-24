// SPDX-License-Identifier: MIT

package runtime

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evanw/esbuild/pkg/api"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/hostbridge"
)

// The page drops a message that isn't exactly what it knows, without a word: each host's own values have to pass.
func TestThePageTakesTheAppsMessages(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	var messages []any
	for _, goos := range []string{"darwin", "windows", "linux"} {
		values := hostbridge.DefaultTitlebarValues(goos, 42, 1360)
		messages = append(messages,
			map[string]any{"kind": "hello", "version": 1, "sequence": 1, "values": values, "capabilities": []string{"pointer", "route"}},
			map[string]any{"kind": "values", "version": 1, "sequence": 2, "values": values})
	}
	sent, err := json.Marshal(messages)
	if err != nil {
		t.Fatal(err)
	}
	_, page, _ := strings.Cut(p4HostBridgeWebTS, "\n") // its import, which only the mounted view needs
	built := api.Transform("const defineFacet = (f: unknown) => f, getShell = () => null, registerView = () => {};\n"+page, api.TransformOptions{Loader: api.LoaderTS, Format: api.FormatESModule})
	if len(built.Errors) > 0 {
		t.Fatal(built.Errors)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "page.mjs"), built.Code, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "--input-type=module", "-e", `import { readHostBridgeMessage as read } from "./page.mjs";
const sent = `+string(sent)+`;
const dropped = sent.filter((m) => read(m) === undefined);
const taken = [-1, "0", null].filter((bad) => read({ ...sent[1], values: { ...sent[1].values, titlebarAreaInsetRight: bad } }));
if (dropped.length || taken.length) { console.log(JSON.stringify({ dropped, taken })); process.exit(1); }`)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the page drops what the app sends, or takes what it can't send: %v\n%s", err, out)
	}
}
