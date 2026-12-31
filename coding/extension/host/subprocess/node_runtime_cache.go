package subprocess

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Pi-in-Go/PiG/coding/extension/host/runtimecell"
	"github.com/Pi-in-Go/PiG/internal/fspublish"
	"github.com/Pi-in-Go/PiG/internal/procpolicy"
)

// maxLinkWorkers caps concurrent hard-link workers so high-core hosts do not thrash filesystem metadata locks (such as APFS volume/vnode locks).
const maxLinkWorkers = 4

func cleanDirPrefix(cleanPath string) string {
	if strings.HasSuffix(cleanPath, string(filepath.Separator)) {
		return cleanPath
	}
	return cleanPath + string(filepath.Separator)
}

func mkdirExistingOK(path string) error {
	err := os.Mkdir(path, 0o755)
	if err == nil {
		return nil
	}
	if errors.Is(err, os.ErrExist) {
		if info, statErr := os.Stat(path); statErr == nil && info.IsDir() {
			return nil
		}
	}
	return err
}

// materializeNodeRuntime publishes one immutable tree per runtime content and version. Each launcher keeps a self-contained hard-linked tree, so cache pruning and Piglet artifact copies never depend on a shared path surviving. Filesystems without hard links receive ordinary copies.
//
// Ports packages/coding-agent/src/core/extensions/virtual-modules.ts (the shim tree that serves VIRTUAL_MODULES reaches each launcher through it).
func materializeNodeRuntime(ctx context.Context, cacheDir, destination string) (err error) {
	// pig additive (D92): a Piglet that strips node-extensions has no runtime to publish.
	if err := nodeRuntimeUnavailable(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	digest := sha256.Sum256(append([]byte(nodeRuntimeVersion), nodeRuntimeDigest()...))
	hash := hex.EncodeToString(digest[:])
	root := filepath.Join(cacheDir, "node-runtime-"+hash)
	// pig additive (D20): content-addressed runtime materialization shares the governed cell cache.
	entry, err := runtimecell.PublishArtifact(ctx, root, "content.sha256", hash, "node", func(scratch string) (string, error) {
		runtimeDir := filepath.Join(scratch, "runtime")
		if err := os.Mkdir(runtimeDir, 0o755); err != nil {
			return "", err
		}
		if err := extractNodeRuntime(runtimeDir); err != nil {
			return "", err
		}
		marker := filepath.Join(scratch, "content.sha256")
		if err := os.WriteFile(marker, []byte(hash), 0o644); err != nil {
			return "", err
		}
		return marker, nil
	}, "runtime")
	if err != nil {
		return err
	}
	// Protect the published source while linking; the launcher then owns its hard links independently.
	lease, err := runtimecell.AcquireArtifactUsageLease(entry.ArtifactPath)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lease.Release()) }()
	sourceClean := filepath.Clean(filepath.Join(entry.Dir, "runtime"))
	destClean := filepath.Clean(destination)
	if err := os.MkdirAll(destClean, 0o755); err != nil {
		return err
	}
	sourcePrefix := cleanDirPrefix(sourceClean)
	destPrefix := cleanDirPrefix(destClean)
	var files []string
	if err := filepath.WalkDir(sourceClean, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == sourceClean {
			return nil
		}
		if d.IsDir() {
			return mkdirExistingOK(destPrefix + strings.TrimPrefix(path, sourcePrefix))
		}
		files = append(files, path)
		return nil
	}); err != nil {
		return err
	}
	return linkInWalkOrder(ctx, len(files), func(i int) error {
		src := files[i]
		return fspublish.LinkOrCopy(src, destPrefix+strings.TrimPrefix(src, sourcePrefix))
	})
}

// linkInWalkOrder runs link(0..n-1) on up to maxLinkWorkers workers and returns the error of the lowest failing index, the one a sequential loop returns. After a failure at index f a worker skips only indices above f, so every index below the lowest failure runs.
func linkInWalkOrder(ctx context.Context, n int, link func(int) error) error {
	if n <= 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if n == 1 {
		return link(0)
	}
	// pig additive (D174): a Node extension's launch waits on these links; they run at the runtime default width, capped at maxLinkWorkers to avoid filesystem metadata lock contention.
	defer procpolicy.Widen()()
	workerCount := min(runtime.GOMAXPROCS(0), maxLinkWorkers, n)
	if workerCount <= 1 {
		for i := range n {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := link(i); err != nil {
				return err
			}
		}
		return nil
	}
	var next, firstFailed atomic.Int64
	firstFailed.Store(int64(n))
	var (
		mu       sync.Mutex
		firstErr error
	)
	var workers sync.WaitGroup
	for range workerCount {
		workers.Go(func() {
			for {
				i := next.Add(1) - 1
				if i >= firstFailed.Load() {
					return
				}
				err := ctx.Err()
				if err == nil {
					err = link(int(i))
				}
				if err != nil {
					mu.Lock()
					if i < firstFailed.Load() {
						firstFailed.Store(i)
						firstErr = err
					}
					mu.Unlock()
					return
				}
			}
		})
	}
	workers.Wait()
	return firstErr
}
