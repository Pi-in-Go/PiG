//go:build !pig_strip_node_extensions

package subprocess

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension/host/subprocess/internal/noderuntimepack"
	"github.com/Pi-in-Go/PiG/internal/fspublish"
)

func TestNodeRuntimeMaterializesOncePerContentHash(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(t.TempDir(), "first")
	if err := materializeNodeRuntime(t.Context(), root, first); err != nil {
		t.Fatal(err)
	}
	savedArchive, savedDigest := nodeRuntimeArchive, nodeRuntimeDigest
	t.Cleanup(func() { nodeRuntimeArchive = savedArchive; nodeRuntimeDigest = savedDigest })
	// A corrupt archive makes any decode fail: a cache hit must not decode.
	const corrupt = "\xff"
	nodeRuntimeArchive = corrupt
	second := filepath.Join(t.TempDir(), "second")
	if err := materializeNodeRuntime(t.Context(), root, second); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join(first, "runtime.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(second, "runtime.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("pruning shared materialization damaged the launcher's owned tree")
	}
	nodeRuntimeArchive = savedArchive
	if err := materializeNodeRuntime(t.Context(), root, filepath.Join(t.TempDir(), "recreated")); err != nil {
		t.Fatal(err)
	}
	nodeRuntimeArchive = corrupt
	nodeRuntimeDigest = func() []byte { return []byte("changed runtime content") }
	if err := materializeNodeRuntime(t.Context(), root, filepath.Join(t.TempDir(), "changed")); !errors.Is(err, noderuntimepack.ErrTruncated) {
		t.Fatalf("new runtime reused stale contents: %v", err)
	}
}

func TestNodeRuntimeCopyFallbackDoesNotOverwrite(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	target := filepath.Join(root, "target")
	if err := os.WriteFile(source, []byte("runtime bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := fspublish.LinkOrCopy(source, target); err != nil {
		t.Fatal(err)
	}
	if err := fspublish.LinkOrCopy(source, target); !errors.Is(err, os.ErrExist) {
		t.Fatalf("fallback overwrote existing destination: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "runtime bytes" {
		t.Fatalf("copied bytes = %q", got)
	}
}

// The launcher tree is linked on several workers, but a failure is reported as the sequential walk reported it: the first conflicting
// file in walk order, whichever worker reached a later conflict first.
func TestNodeRuntimeLinkReportsTheWalkOrderFirstFailure(t *testing.T) {
	cache := t.TempDir()
	warm := filepath.Join(t.TempDir(), "warm")
	if err := os.MkdirAll(warm, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := materializeNodeRuntime(t.Context(), cache, warm); err != nil {
		t.Fatal(err)
	}
	var files []string
	if err := filepath.WalkDir(warm, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			files = append(files, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(files) < 100 {
		t.Fatalf("runtime has %d files, too few to exercise the workers", len(files))
	}
	for range 5 {
		destination := filepath.Join(t.TempDir(), "launcher")
		// Adjacent conflicts are in flight together, so a worker can fail on the later one first.
		first, later := files[len(files)/3], files[len(files)/3+1]
		for _, conflict := range []string{later, first} {
			relative, _ := filepath.Rel(warm, conflict)
			target := filepath.Join(destination, relative)
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, []byte("occupied"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		err := materializeNodeRuntime(t.Context(), cache, destination)
		relative, _ := filepath.Rel(warm, first)
		if err == nil || !strings.Contains(err.Error(), filepath.Join(destination, relative)) {
			t.Fatalf("error = %v, want the walk-order first conflict %s", err, relative)
		}
	}
}

// Every index below the lowest failure runs and its error is the one reported, however fast later indices fail: a worker that claimed a lower index before a later one failed still runs it, as a sequential loop would. The skip-after-any-failure rule fails this test in 2 of 3 -race runs.
func TestLinkInWalkOrderRunsEveryIndexBelowTheFirstFailure(t *testing.T) {
	const n, failing = 64, 3
	for range 20000 {
		var ran [n]atomic.Bool
		err := linkInWalkOrder(t.Context(), n, func(i int) error {
			ran[i].Store(true)
			if i >= failing {
				return fmt.Errorf("link %d", i)
			}
			return nil
		})
		if err == nil || err.Error() != fmt.Sprintf("link %d", failing) {
			t.Fatalf("error = %v, want link %d", err, failing)
		}
		for i := range failing {
			if !ran[i].Load() {
				t.Fatalf("index %d below the first failure did not run", i)
			}
		}
	}
}

// A cancelled context stops the links: each remaining index reports the context error and nothing is linked.
func TestLinkInWalkOrderStopsOnACancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var linked atomic.Int64
	err := linkInWalkOrder(ctx, 32, func(int) error { linked.Add(1); return nil })
	if !errors.Is(err, context.Canceled) || linked.Load() != 0 {
		t.Fatalf("error = %v, linked = %d; want context.Canceled and 0", err, linked.Load())
	}
}

// A mid-flight cancellation stops remaining indices from invoking link and reports context.Canceled.
func TestLinkInWalkOrderStopsOnMidFlightCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var linked atomic.Int64
	err := linkInWalkOrder(ctx, 64, func(i int) error {
		linked.Add(1)
		if i == 0 {
			cancel()
			return nil
		}
		<-ctx.Done()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if got := linked.Load(); got > maxLinkWorkers {
		t.Fatalf("linked = %d after mid-flight cancel, want <= %d", got, maxLinkWorkers)
	}
}

func TestNodeRuntimeMaterializeStopsOnCancelledContext(t *testing.T) {
	cache := t.TempDir()
	warm := filepath.Join(t.TempDir(), "warm")
	if err := materializeNodeRuntime(t.Context(), cache, warm); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	destination := filepath.Join(t.TempDir(), "cancelled")
	if err := materializeNodeRuntime(ctx, cache, destination); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if _, err := os.Stat(filepath.Join(destination, "runtime.mjs")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cancelled materialization created runtime.mjs: err = %v", err)
	}
}

func TestNodeRuntimeMaterializeFailsWhenTargetDirIsAFile(t *testing.T) {
	cache := t.TempDir()
	destination := filepath.Join(t.TempDir(), "launcher")
	if err := os.MkdirAll(destination, 0o755); err != nil {
		t.Fatal(err)
	}
	blocker := filepath.Join(destination, "shims")
	if err := os.WriteFile(blocker, []byte("not a dir"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := materializeNodeRuntime(t.Context(), cache, destination); err == nil {
		t.Fatal("expected error when a target subdirectory path is occupied by a regular file")
	}
}

func BenchmarkNodeRuntimeStaging(b *testing.B) {
	b.Run("cold_runtime", func(b *testing.B) {
		b.ReportAllocs()
		base := b.TempDir()
		b.ResetTimer()
		for i := range b.N {
			b.StopTimer()
			iterDir := filepath.Join(base, fmt.Sprintf("iter-%d", i))
			cacheDir := filepath.Join(iterDir, "cache")
			dest := filepath.Join(iterDir, "runtime")
			b.StartTimer()

			if err := materializeNodeRuntime(b.Context(), cacheDir, dest); err != nil {
				b.Fatal(err)
			}

			b.StopTimer()
			_ = os.RemoveAll(iterDir)
			b.StartTimer()
		}
	})

	b.Run("warm_runtime_cold_launcher", func(b *testing.B) {
		b.ReportAllocs()
		base := b.TempDir()
		cacheDir := filepath.Join(base, "cache")
		warmDest := filepath.Join(base, "warm")
		if err := materializeNodeRuntime(b.Context(), cacheDir, warmDest); err != nil {
			b.Fatal(err)
		}
		_ = os.RemoveAll(warmDest)
		b.ResetTimer()
		for i := range b.N {
			b.StopTimer()
			dest := filepath.Join(base, fmt.Sprintf("launcher-%d", i))
			b.StartTimer()

			if err := materializeNodeRuntime(b.Context(), cacheDir, dest); err != nil {
				b.Fatal(err)
			}

			b.StopTimer()
			_ = os.RemoveAll(dest)
			b.StartTimer()
		}
	})

	makeTenExts := func(b *testing.B, root string) []nodeExtension {
		b.Helper()
		if err := os.MkdirAll(root, 0o755); err != nil {
			b.Fatal(err)
		}
		exts := make([]nodeExtension, 10)
		for i := range exts {
			name := fmt.Sprintf("bench-ext-%02d", i+1)
			entry := filepath.Join(root, name+".ts")
			if err := os.WriteFile(entry, []byte("export default function () {}\n"), 0o644); err != nil {
				b.Fatal(err)
			}
			exts[i] = nodeExtension{Name: name, Entry: entry, Hash: name}
		}
		return exts
	}

	b.Run("packed_cell_10_cold", func(b *testing.B) {
		b.ReportAllocs()
		base := b.TempDir()
		exts := makeTenExts(b, filepath.Join(base, "src"))
		b.ResetTimer()
		for i := range b.N {
			b.StopTimer()
			cacheRoot := filepath.Join(base, fmt.Sprintf("cold-%d", i))
			b.StartTimer()

			cell, err := buildNodePackedCell(b.Context(), cacheRoot, "packed-node:bench", exts)
			if err != nil {
				b.Fatal(err)
			}
			if cell.Cached {
				b.Fatal("expected cold packed cell build, got cached launcher")
			}

			b.StopTimer()
			if err := os.RemoveAll(cacheRoot); err != nil {
				b.Fatal(err)
			}
			b.StartTimer()
		}
	})

	b.Run("packed_cell_10_warm_runtime", func(b *testing.B) {
		b.ReportAllocs()
		base := b.TempDir()
		exts := makeTenExts(b, filepath.Join(base, "src"))
		cacheRoot := filepath.Join(base, "cache")
		if _, err := buildNodePackedCell(b.Context(), cacheRoot, "packed-node:bench", exts); err != nil {
			b.Fatal(err)
		}
		b.ResetTimer()
		for range b.N {
			b.StopTimer()
			if err := os.RemoveAll(filepath.Join(cacheRoot, "cells")); err != nil {
				b.Fatal(err)
			}
			b.StartTimer()

			cell, err := buildNodePackedCell(b.Context(), cacheRoot, "packed-node:bench", exts)
			if err != nil {
				b.Fatal(err)
			}
			if cell.Cached {
				b.Fatal("expected cold packed cell launcher with warm runtime, got cached launcher")
			}
		}
	})

	b.Run("packed_cell_10_warm", func(b *testing.B) {
		b.ReportAllocs()
		base := b.TempDir()
		exts := makeTenExts(b, filepath.Join(base, "src"))
		cacheRoot := filepath.Join(base, "cache")
		if _, err := buildNodePackedCell(b.Context(), cacheRoot, "packed-node:bench", exts); err != nil {
			b.Fatal(err)
		}
		for b.Loop() {
			cell, err := buildNodePackedCell(b.Context(), cacheRoot, "packed-node:bench", exts)
			if err != nil {
				b.Fatal(err)
			}
			if !cell.Cached {
				b.Fatal("expected warm packed cell cache hit")
			}
		}
	})
}
