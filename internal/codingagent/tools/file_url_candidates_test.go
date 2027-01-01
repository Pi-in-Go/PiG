package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/internal/nodeurl"
	"github.com/Pi-in-Go/PiG/internal/pioracle"
)

// packages/coding-agent/src/core/tools/path-utils.ts varies decoded names, not URL syntax. Spelling is the URL shown by the tool, not just the place it probes.
func TestFileURLCandidatesMatchPi(t *testing.T) {
	dir := t.TempDir()
	var inputs []string
	for _, prefix := range []string{"file:///C:/", "file://localhost/C:/", "file:///C|/", "file:///C:/old/../", `file:///C:/notes\`} {
		for _, name := range []string{"10%20AM.txt", "d'%C3%A9cran%20PM.png", "a%E3%80%80b", "na%C3%AFve%09%25%23%3F", "a%2Fb%20AM.txt", "bad%FF%20AM.txt"} {
			for _, tail := range []string{"", "?#", "?a=b c#L1", "#a b"} {
				inputs = append(inputs, prefix+name+tail)
			}
		}
	}
	var want [][]PathCandidate
	pioracle.Run(t, `
const {readCandidates} = await load("pi-coding-agent/core/tools/path-utils.js");
emit(input.urls.map(url => { try { return readCandidates(url, input.cwd); } catch { return null; } }));
`, map[string]any{"urls": inputs, "cwd": dir}, &want)
	if len(want) != len(inputs) {
		t.Fatalf("Pi returned %d rows for %d inputs", len(want), len(inputs))
	}
	for i, input := range inputs {
		got, err := ReadCandidates(input, dir)
		if (err != nil) != (want[i] == nil) || !slices.Equal(got, want[i]) {
			t.Errorf("%s: got %+v (%v), Pi %+v", input, got, err, want[i])
		}
	}
}

func TestEditFileURLReportsTheResolvedSpelling(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "10\u202fAM.txt")
	if err := os.WriteFile(path, []byte("before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fileURL := nodeurl.PathToFileURL(path, runtime.GOOS == "windows")
	input := strings.Replace(strings.Replace(fileURL, "file:///", "file://localhost/", 1), "10%E2%80%AFAM.txt", "10%20AM.txt", 1)
	// path-utils.ts urlForms re-encodes each path segment with encodeURIComponent, which leaves '~' unescaped (e.g. RUNNER~1) whereas pathToFileURL escapes '~' as %7E.
	want := strings.ReplaceAll(fileURL, "%7E", "~")
	args, err := json.Marshal(map[string]any{"path": input, "edits": []map[string]string{{"oldText": "before", "newText": "after"}}})
	if err != nil {
		t.Fatal(err)
	}
	tool := &EditTool{CWD: dir, Queue: NewFileMutationQueue()}
	result, err := tool.Execute(t.Context(), "edit", args, nil)
	if err != nil || result.IsError || !strings.Contains(result.Text(), want) {
		t.Fatalf("edit %s: %v, %q; want %s", input, err, result.Text(), want)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "after\n" {
		t.Fatalf("edited file = %q (%v)", data, err)
	}
}
