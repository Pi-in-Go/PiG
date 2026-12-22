//go:build !pig_strip_node_extensions

package subprocess

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Pi-in-Go/PiG/internal/testenv"
)

// Call first in a serial test: both checks are process-wide, and LIFO cleanup
// must release the fixture and shut down the Host before either check runs.
func checkNodeCellGoroutinesOnCleanup(t *testing.T) {
	t.Helper()
	baseline := testenv.BaselineGoroutines()
	t.Cleanup(func() {
		// LeakedGoroutines writes Go 1.27's goroutineleak profile before
		// reading its count. A reachable socket reader needs the ID check too.
		leaked, profile, err := testenv.LeakedGoroutines()
		if err != nil {
			t.Error(err)
		} else if leaked != 0 {
			t.Errorf("goroutineleak after Node cell shutdown: %d goroutine(s)\n%s", leaked, profile)
		}
		baseline.RequireEnded(t, goroutineGrace)
	})
}

func TestNodeCellReloadAndDeferredRetirementNoGoroutineLeak(t *testing.T) {
	checkNodeCellGoroutinesOnCleanup(t)
	gates := t.TempDir()
	t.Setenv(retirementGatesEnv, gates)
	caller := retirementNodeConfig(t, "")
	entry := filepath.Join(t.TempDir(), "sibling.mjs")
	nodeCellTrivialExtension(t, entry, "sibling")
	sibling := ExtConfig{Name: "sibling", Source: entry, Enabled: true}

	h := NewHostWithConfigRoot(t.TempDir(), t.TempDir())
	t.Cleanup(func() { h.Shutdown("test done") })
	t.Cleanup(func() { touchRetirementGate(t, gates, "release-command") })
	bridge := NewUIBridge(func() {})
	bridge.SetActions(&HostCallbacks{Reload: func(context.Context) error {
		// The successor belongs to the session, not the transient host call.
		_, err := h.Reload(t.Context())
		return err
	}})
	h.SetUIBridge(bridge)
	// The reload removes the sibling while the caller still owns the old cell.
	h.SetConfigLoader(func() ([]ExtConfig, error) { return []ExtConfig{caller}, nil })
	loaded, errs := h.LoadAll(t.Context(), []ExtConfig{caller, sibling})
	if len(errs) != 0 || len(loaded) != 2 {
		t.Fatalf("loaded %d extensions: %v", len(loaded), errs)
	}
	pid := h.MemberProcessID(caller.Name)
	if pid == 0 || pid != h.MemberProcessID(sibling.Name) {
		t.Fatal("caller and sibling did not share a Node cell")
	}
	h.mu.Lock()
	old := h.exts[caller.Name].connection()
	h.mu.Unlock()
	hold, ok := extensionNamed(h, caller.Name).Commands["retire-hold"]
	if !ok {
		t.Fatal("caller did not register retire-hold")
	}
	done := make(chan error, 1)
	go func() { done <- hold.Handler(t.Context(), "") }()
	awaitRetirementGate(t, gates, "reloaded", "command to resume after reload", done)
	// The process can be reused. Retirement is about the old stream, not
	// the PID; it must stay live until its command has returned.
	h.mu.Lock()
	next := h.exts[caller.Name]
	h.mu.Unlock()
	if next == nil || next.connection() == nil || next.connection() == old || extensionNamed(h, sibling.Name) != nil {
		t.Fatal("reload did not replace the caller's stream and remove its sibling")
	}
	select {
	case <-old.Done():
		t.Fatal("old stream ended before its command returned")
	default:
	}
	touchRetirementGate(t, gates, "release-command")
	if err := awaitRetirementCall(t, done, "reloading command to return"); err != nil {
		t.Fatal(err)
	}
	retired := make(chan error, 1)
	go func() { h.retirementTasks.Wait(); retired <- nil }()
	_ = awaitRetirementCall(t, retired, "the old generation to retire")
	select {
	case <-old.Done():
	default:
		t.Fatal("old generation left its stream open")
	}
	ping, ok := extensionNamed(h, caller.Name).Commands["retire-ping"]
	if !ok {
		t.Fatal("successor did not register retire-ping")
	}
	if err := ping.Handler(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(gates, "pinged")); err != nil {
		t.Fatalf("successor did not answer after retirement: %v", err)
	}
}
