//go:build !pig_strip_node_extensions

package subprocess

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
)

// Adapted from origin/packed-hook-699 commit e4f999251b ("extensions: run packed
// hook handlers in one request") with positive synchronization in place of
// file/state polling.

// Pi runs the input handlers of every extension one after another over the live
// session (runner.ts emitInput), so a handler that follows a wait reads the
// thinking level the user chose meanwhile, also when both handlers run in one
// packed process.
func TestCellSegmentInputReadsStateChangedDuringAWait(t *testing.T) {
	root := t.TempDir()
	log := filepath.Join(root, "log")
	var level atomic.Pointer[string]
	set := func(value string) { level.Store(&value) }
	set("low")

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	port := ln.Addr().(*net.TCPAddr).Port

	h := NewHostWithConfigRoot(root, t.TempDir())
	bridge := NewUIBridge(nil)
	bridge.SetActions(&HostCallbacks{GetThinkingLevel: func() string { return *level.Load() }})
	h.SetUIBridge(bridge)
	loaded := loadSegmentMembers(t, h, root,
		fmt.Sprintf(`import {createConnection} from 'node:net';
export default pi => pi.on('input', () => new Promise((resolve, reject) => {
  const s = createConnection(%d, '127.0.0.1');
  s.once('end', () => resolve());
  s.once('error', reject);
  s.resume();
}));`, port),
		fmt.Sprintf(`import {appendFileSync} from 'node:fs';
export default pi => pi.on('input', () => appendFileSync(%q, pi.getThinkingLevel()));`, log))

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		set("high")
		_ = conn.Close()
	}()

	if _, err := inproc.NewRunner(loaded, root).EmitInput(t.Context(), "hello", nil, extension.InputSourceUser, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(log); string(got) != "high" {
		t.Errorf("the second handler read %q, want the level set during the first one's wait", got)
	}
}

// A process that ends without a stack trace inside a request for two members
// names neither, so recovery must not quarantine the first one for what the
// second did.
func TestCellSegmentInputCrashBlamesNoOtherMember(t *testing.T) {
	root := t.TempDir()
	h := NewHostWithConfigRoot(root, t.TempDir())
	crashNotified := make(chan struct{}, 4)
	h.SetCrashHandler(func(_ string, _ time.Duration, _ bool, reason string) {
		if match := stderrLogInNotice.FindStringSubmatch(reason); match != nil {
			t.Cleanup(func() { _ = os.Remove(match[1]) })
		}
		select {
		case crashNotified <- struct{}{}:
		default:
		}
	})
	loaded := loadSegmentMembers(t, h, root,
		`export default pi => pi.on('input', () => {});`,
		`export default pi => pi.on('input', e => { if (e.text === 'crash') process.exit(7); });`)
	runner := inproc.NewRunner(loaded, root)
	for _, text := range []string{"warm", "crash"} {
		_, _ = runner.EmitInput(t.Context(), text, nil, extension.InputSourceUser, "")
	}
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	select {
	case <-crashNotified:
	case <-timer.C:
		t.Fatal("the crash was never recovered")
	}
	h.transitionMu.Lock()
	crashes, fault := len(h.nodeCrashes), h.nodeFaults["member-0"]
	h.transitionMu.Unlock()
	if crashes == 0 {
		t.Fatal("expected recorded node crash")
	}
	if fault != "" {
		t.Errorf("member-0 was quarantined for the crash of member-1: %s", fault)
	}
}
