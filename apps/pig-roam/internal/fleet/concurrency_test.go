// SPDX-License-Identifier: MIT
package fleet

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestDiscoverModelsSharesOneProbe(t *testing.T) {
	dir := t.TempDir()
	name := "pig"
	if os.PathSeparator == '\\' {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	ResetModelCache()
	t.Cleanup(ResetModelCache)
	previous := runModelProbe
	t.Cleanup(func() { runModelProbe = previous })

	synctest.Test(t, func(t *testing.T) {
		var probes atomic.Int32
		runModelProbe = func(context.Context, string, []string) ([]byte, error) {
			probes.Add(1)
			time.Sleep(time.Second)
			return []byte("provider model context max-out thinking images\nacme m1 200K 8K yes no\n"), nil
		}
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				if models := DiscoverModels(dir); len(models) != 1 {
					t.Errorf("models = %+v, want one", models)
				}
			})
		}
		wg.Wait()
		if n := probes.Load(); n != 1 {
			t.Errorf("8 concurrent requests started %d probes, want 1", n)
		}
	})
}

func TestWorkspaceWalksStopWithTheirRequest(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "needle.txt"), []byte("needle"), 0o644); err != nil {
		t.Fatal(err)
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := SearchFiles(gone, root, "needle", 10); !errors.Is(err, context.Canceled) {
		t.Errorf("SearchFiles for a request that left = %v, want context.Canceled", err)
	}
	if _, err := ListFiles(gone, root, 10); !errors.Is(err, context.Canceled) {
		t.Errorf("ListFiles for a request that left = %v, want context.Canceled", err)
	}
}
