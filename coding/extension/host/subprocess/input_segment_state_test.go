//go:build !pig_strip_node_extensions

package subprocess

import (
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
)

// Pi runs the input handlers of every extension one after another over the live session (runner.ts emitInput), so a handler that follows a wait reads the thinking level the user chose meanwhile, also when both handlers run in one packed process.
func TestCellSegmentInputReadsStateChangedDuringAWait(t *testing.T) {
	root := t.TempDir()
	log := filepath.Join(root, "log")
	var level atomic.Pointer[string]
	set := func(value string) { level.Store(&value) }
	set("low")
	h := NewHostWithConfigRoot(root, t.TempDir())
	bridge := NewUIBridge(nil)
	bridge.SetActions(&HostCallbacks{GetThinkingLevel: func() string { return *level.Load() }})
	h.SetUIBridge(bridge)
	loaded := loadSegmentMembers(t, h, root,
		fmt.Sprintf(`import {existsSync, writeFileSync} from 'node:fs';
export default pi => pi.on('input', async () => { writeFileSync(%q, ''); while (!existsSync(%q)) await new Promise(r => setTimeout(r, 2)); });`, log+".waiting", log+".changed"),
		fmt.Sprintf(`import {appendFileSync} from 'node:fs';
export default pi => pi.on('input', () => appendFileSync(%q, pi.getThinkingLevel()));`, log))
	go func() {
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
			if _, err := os.Stat(log + ".waiting"); err == nil {
				set("high")
				break
			}
		}
		_ = os.WriteFile(log+".changed", nil, 0o600)
	}()
	if _, err := inproc.NewRunner(loaded, root).EmitInput(t.Context(), "hello", nil, extension.InputSourceUser, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(log); string(got) != "high" {
		t.Errorf("the second handler read %q, want the level set during the first one's wait", got)
	}
}

// A process that ends without a stack trace inside a request for two members names neither, so recovery must not quarantine the first one for what the second did.
func TestCellSegmentInputCrashBlamesNoOtherMember(t *testing.T) {
	root := t.TempDir()
	h := NewHostWithConfigRoot(root, t.TempDir())
	loaded := loadSegmentMembers(t, h, root,
		`export default pi => pi.on('input', () => {});`,
		`export default pi => pi.on('input', e => { if (e.text === 'crash') process.exit(7); });`)
	runner := inproc.NewRunner(loaded, root)
	for _, text := range []string{"warm", "crash"} {
		_, _ = runner.EmitInput(t.Context(), text, nil, extension.InputSourceUser, "")
	}
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		h.transitionMu.Lock()
		crashes, fault := len(h.nodeCrashes), h.nodeFaults["member-0"]
		h.transitionMu.Unlock()
		if crashes != 0 {
			if fault != "" {
				t.Errorf("member-0 was quarantined for the crash of member-1: %s", fault)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the crash was never recovered")
		}
	}
}
