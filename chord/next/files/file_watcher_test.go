package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestContentReadsBasicAndConcurrencyLimit(t *testing.T) {
	dir := t.TempDir()
	small := filepath.Join(dir, "small.txt")
	smallBytes := []byte("hello chord files")
	if err := os.WriteFile(small, smallBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	large := filepath.Join(dir, "large.bin")
	largeBytes := bytes.Repeat([]byte("0123456789abcdef"), 10*1024) // 160 KiB (> 64 KiB chunk)
	if err := os.WriteFile(large, largeBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(small, link); err != nil {
		t.Fatal(err)
	}

	reads := NewContentReads()
	ctx := context.Background()

	got, ok := reads.Read(small, ctx)
	if !ok || got.Kind != "bytes" || got.Hash != sha256Hex(smallBytes) {
		t.Fatalf("small read = (%+v, %v), want bytes %s", got, ok, sha256Hex(smallBytes))
	}

	got, ok = reads.Read(large, ctx)
	if !ok || got.Kind != "bytes" || got.Hash != sha256Hex(largeBytes) {
		t.Fatalf("large read = (%+v, %v), want bytes %s", got, ok, sha256Hex(largeBytes))
	}

	got, ok = reads.Read(filepath.Join(dir, "missing.txt"), ctx)
	if !ok || got.Kind != "gone" {
		t.Fatalf("missing read = (%+v, %v), want gone", got, ok)
	}

	got, ok = reads.Read(sub, ctx)
	if !ok || got.Kind != "other" {
		t.Fatalf("dir read = (%+v, %v), want other", got, ok)
	}

	listing, ok := reads.List(dir, ctx)
	if !ok || listing.Kind != "listed" || len(listing.Names) != 4 {
		t.Fatalf("list = (%+v, %v), want 4 entries", listing, ok)
	}

	st, ok := reads.Stat(link, ctx)
	if !ok || st.Kind != "stats" || st.Stats.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("lstat link = (%+v, %v), want symlink stats", st, ok)
	}

	lr, ok := reads.Readlink(link, ctx)
	if !ok || lr.Kind != "link" || lr.Target != small {
		t.Fatalf("readlink = (%+v, %v), want %s", lr, ok, small)
	}

	// Verify concurrency limit of 8 via Perform.
	var active, peak atomic.Int32
	gate := make(chan struct{})
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := reads.Perform(func() (any, error) {
				cur := active.Add(1)
				for {
					prev := peak.Load()
					if cur <= prev || peak.CompareAndSwap(prev, cur) {
						break
					}
				}
				<-gate
				active.Add(-1)
				return "ok", nil
			}, ctx)
			if err != nil {
				t.Errorf("Perform error: %v", err)
			}
		}()
	}
	// Give goroutines a moment to fill the 8 slots.
	deadline := time.Now().Add(time.Second)
	for active.Load() < 8 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if p := peak.Load(); p > 8 {
		t.Fatalf("peak concurrency = %d, want <= 8", p)
	}
	// Cancel a 17th waiter while all 8 slots are occupied.
	cancelCtx, cancel := context.WithCancelCause(ctx)
	wantCause := errors.New("stop waiting")
	cancel(wantCause)
	if _, err := reads.Perform(func() (any, error) { return nil, nil }, cancelCtx); !errors.Is(err, wantCause) {
		t.Fatalf("canceled Perform err = %v, want %v", err, wantCause)
	}
	close(gate)
	wg.Wait()
	if peak.Load() != 8 {
		t.Fatalf("peak concurrency = %d, want 8", peak.Load())
	}
}

func TestFileWatcherTreeDirectoryWantSweepVerifyRereadSkip(t *testing.T) {
	root := t.TempDir()
	// Resolve symlinks on macOS (/var -> /private/var) so fsnotify paths match cleanly.
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}

	sub := filepath.Join(root, "sub")
	ignoredDir := filepath.Join(root, "node_modules")
	skipDir := filepath.Join(root, "tests")
	for _, d := range []string{sub, ignoredDir, skipDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	aPath := filepath.Join(root, "a.txt")
	bPath := filepath.Join(sub, "b.txt")
	ignPath := filepath.Join(ignoredDir, "dep.js")
	skipPath := filepath.Join(skipDir, "unit.test.ts")
	linkPath := filepath.Join(root, "a.link")

	for p, body := range map[string]string{
		aPath:    "v1",
		bPath:    "b1",
		ignPath:  "ignored",
		skipPath: "test1",
	} {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(aPath, linkPath); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var changes []FileChanges
	w := NewFileWatcher(FileWatcherOptions{
		Changed: func(c FileChanges) {
			mu.Lock()
			changes = append(changes, c)
			mu.Unlock()
		},
		Failed: func(err error) {
			t.Errorf("unexpected watch failure: %v", err)
		},
		Unread: func(paths []string, err error) {
			t.Errorf("unexpected unread %v: %v", paths, err)
		},
	})
	defer w.Close()

	if w.Reads() == nil {
		t.Fatal("Reads() returned nil")
	}

	w.Skip(map[string]struct{}{skipDir: {}})
	w.WatchTree(root)
	w.WatchTree(root) // second hold
	w.Want(aPath)
	w.Want(bPath)
	w.Want(linkPath)
	if got := w.Tracked(); got != 4 {
		t.Fatalf("Tracked() = %d, want 4 (1 target + 3 wanted)", got)
	}

	ctx := context.Background()
	if err := w.ScannedOver(root, ctx); err != nil {
		t.Fatalf("ScannedOver: %v", err)
	}
	if err := w.Listed(sub, ctx); err != nil {
		t.Fatalf("Listed: %v", err)
	}

	// Check wanted states.
	if st := w.State(aPath); st == nil || st.Kind != "file" || st.Hash != sha256Hex([]byte("v1")) {
		t.Fatalf("State(a) = %+v, want file v1", st)
	}
	if st := w.State(bPath); st == nil || st.Kind != "file" || st.Hash != sha256Hex([]byte("b1")) {
		t.Fatalf("State(b) = %+v, want file b1", st)
	}
	if st := w.State(linkPath); st == nil || st.Kind != "link" || st.Target != aPath {
		t.Fatalf("State(link) = %+v, want link -> %s", st, aPath)
	}
	if st := w.State(filepath.Join(root, "nope.txt")); st == nil || st.Kind != "gone" {
		t.Fatalf("State(nope) = %+v, want gone", st)
	}

	// Layout checks: node_modules ignored; skipDir is in root's names but unlisted itself.
	layout1 := w.Layout()
	if _, hasIgn := layout1.Names[root]["node_modules"]; hasIgn {
		t.Fatal("node_modules must not appear in layout")
	}
	if _, hasSkip := layout1.Names[root]["tests"]; !hasSkip {
		t.Fatal("skipped dir must still appear as parent entry")
	}
	if layout1.Names[skipDir] != nil {
		t.Fatalf("skipped dir should not be listed by tree, got %v", layout1.Names[skipDir])
	}
	if lt := layout1.Links[linkPath]; lt == nil || lt.Target != aPath {
		t.Fatalf("layout link = %+v, want %s", lt, aPath)
	}

	// Modify a.txt and verify via Reread and Verify.
	if err := os.WriteFile(aPath, []byte("v2-updated"), 0o644); err != nil {
		t.Fatal(err)
	}
	readSet, err := w.Reread([]string{aPath}, ctx)
	if err != nil {
		t.Fatalf("Reread: %v", err)
	}
	if _, ok := readSet[aPath]; !ok {
		t.Fatalf("Reread returned %v, expected %s", readSet, aPath)
	}
	if st := w.State(aPath); st == nil || st.Kind != "file" || st.Hash != sha256Hex([]byte("v2-updated")) {
		t.Fatalf("State(a) after Reread = %+v, want v2-updated", st)
	}

	// Create a new file and pick it up via Rescan.
	cPath := filepath.Join(sub, "c.txt")
	if err := os.WriteFile(cPath, []byte("c1"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.Want(cPath)
	if err := w.Rescan([]ScanTarget{{Kind: "directory", Path: cPath}}, ctx); err != nil {
		t.Fatalf("Rescan: %v", err)
	}
	if st := w.State(cPath); st == nil || st.Kind != "file" || st.Hash != sha256Hex([]byte("c1")) {
		t.Fatalf("State(c) = %+v, want c1", st)
	}

	// Verify reads all wanted files.
	if err := os.WriteFile(bPath, []byte("b2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.Verify(ctx); err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if st := w.State(bPath); st == nil || st.Kind != "file" || st.Hash != sha256Hex([]byte("b2")) {
		t.Fatalf("State(b) after Verify = %+v, want b2", st)
	}

	// Unskip tests dir and Sweep: tests dir should now be listed.
	w.Skip(nil)
	if err := w.Sweep(ctx); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	layout2 := w.Layout()
	if _, ok := layout2.Names[skipDir]["unit.test.ts"]; !ok {
		t.Fatalf("expected unit.test.ts in layout after unskip, got %v", layout2.Names[skipDir])
	}
	// Earlier layout1 must remain unchanged (immutable snapshot).
	if layout1.Names[skipDir] != nil {
		t.Fatal("layout1 was mutated after commit")
	}

	// Release want and UnwatchTree refcount.
	w.Release(aPath)
	if st := w.State(aPath); st != nil {
		t.Fatalf("State(a) after Release = %+v, want nil (hash dropped)", st)
	}
	w.UnwatchTree(root) // still 1 hold left (1 target + 3 wanted: b, link, c)
	if w.Tracked() != 4 {
		t.Fatalf("Tracked() = %d, want 4", w.Tracked())
	}
	w.UnwatchTree(root) // last hold gone -> entries forgotten (0 targets + 3 wanted)
	if w.Tracked() != 3 {
		t.Fatalf("Tracked() = %d, want 3", w.Tracked())
	}
	if len(w.Layout().Names) != 0 {
		t.Fatalf("expected empty layout after last UnwatchTree, got %v", w.Layout().Names)
	}

	// Directory-only watch does not list subdirectories.
	w.WatchDirectory(root)
	if err := w.Sweep(ctx); err != nil {
		t.Fatalf("Sweep dir: %v", err)
	}
	dirLayout := w.Layout()
	if dirLayout.Names[root] == nil {
		t.Fatal("expected root listed under WatchDirectory")
	}
	if dirLayout.Names[sub] != nil {
		t.Fatalf("WatchDirectory should not list sub, got %v", dirLayout.Names[sub])
	}
	w.UnwatchDirectory(root)

	if err := FlushDir(root); err != nil {
		t.Fatalf("FlushDir: %v", err)
	}

	// Closing rejects subsequent Sweep.
	w.Close()
	if err := w.Sweep(ctx); err == nil {
		t.Fatal("expected Sweep after Close to fail")
	}
}

func TestFileWatcherLiveFSNotifyEvent(t *testing.T) {
	root := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	targetFile := filepath.Join(root, "live.txt")
	if err := os.WriteFile(targetFile, []byte("initial"), 0o644); err != nil {
		t.Fatal(err)
	}

	gotCh := make(chan FileChanges, 4)
	w := NewFileWatcher(FileWatcherOptions{
		Changed: func(c FileChanges) {
			select {
			case gotCh <- c:
			default:
			}
		},
		Failed: func(err error) {
			t.Errorf("watch failed: %v", err)
		},
	})
	defer w.Close()

	w.WatchTree(root)
	w.Want(targetFile)
	if err := w.ScannedOver(root, context.Background()); err != nil {
		t.Fatal(err)
	}
	// Drain initial scan change notification if any.
	for len(gotCh) > 0 {
		<-gotCh
	}

	if err := os.WriteFile(targetFile, []byte("updated-via-fsnotify"), 0o644); err != nil {
		t.Fatal(err)
	}

	wantHash := sha256Hex([]byte("updated-via-fsnotify"))
	deadline := time.After(3 * time.Second)
	for {
		if st := w.State(targetFile); st != nil && st.Kind == "file" && st.Hash == wantHash {
			return
		}
		select {
		case <-gotCh:
		case <-deadline:
			t.Fatalf("timed out waiting for fsnotify update; state = %+v", w.State(targetFile))
		}
	}
}
