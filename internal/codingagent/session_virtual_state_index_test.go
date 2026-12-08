// SPDX-License-Identifier: MIT

package codingagent

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
)

func TestVirtualRouterStateReadsNoUnrelatedCustomBodies(t *testing.T) {
	dir := t.TempDir()
	mgr := NewSessionManagerWithDir(dir, filepath.Join(dir, "sessions"))
	writer, err := mgr.Create("", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.AppendMessage(mkUserMsg("question")); err != nil {
		t.Fatal(err)
	}
	state, err := writer.AppendCustomEntry(extension.VirtualModelStateEntry, map[string]any{"provider": "fake", "modelId": "virtual", "state": map[string]any{"mode": true}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.AppendCustomEntry("other", strings.Repeat("z", 3<<20)); err != nil {
		t.Fatal(err)
	}
	reopened, err := mgr.Open(writer.Path())
	if err != nil {
		t.Fatal(err)
	}
	before := reopened.EntryReads()
	got := VirtualRouterStateEntries(reopened)
	if len(got) != 1 || got[0].Base().ID != state || reopened.EntryReads()-before != 1 {
		t.Fatalf("router state count=%d reads=%d", len(got), reopened.EntryReads()-before)
	}
}
