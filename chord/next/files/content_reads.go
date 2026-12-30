package files

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"sync"
	"syscall"
)

// Ports packages/chord/src/node/files/content-reads.ts:
// One watcher's reads, at most 8 descriptors open at once, each bounded by its caller's context.

const (
	descriptorsLimit = 8
	readChunkSize    = 64 * 1024
)

// ContentRead is what a read of a file's contents gave.
type ContentRead struct {
	Kind  string // "bytes", "gone", "other", "unknown"
	Hash  string // populated when Kind == "bytes"
	Error error  // populated when Kind == "unknown"
}

// Listing is what a listing of a directory gave: its entries' names, nothing there (or no directory), or no answer.
type Listing struct {
	Kind  string   // "listed", "gone", "unknown"
	Names []string // populated when Kind == "listed"
	Error error    // populated when Kind == "unknown"
}

// StatRead is what an lstat gave: the stats (never following a link), nothing there, or no answer.
type StatRead struct {
	Kind  string      // "stats", "gone", "unknown"
	Stats os.FileInfo // populated when Kind == "stats"
	Error error       // populated when Kind == "unknown"
}

// LinkRead is what a readlink gave: the link's target, nothing there (or no link), or no answer.
type LinkRead struct {
	Kind   string // "link", "gone", "unknown"
	Target string // populated when Kind == "link"
	Error  error  // populated when Kind == "unknown"
}

type readWaiter struct {
	ch chan struct{}
}

// ContentReads limits concurrent filesystem reads for one watcher to at most 8 at once in FIFO order.
type ContentReads struct {
	mu      sync.Mutex
	open    int
	waiting []*readWaiter
}

// NewContentReads constructs a new ContentReads limiter.
func NewContentReads() *ContentReads {
	return &ContentReads{}
}

// Read reads and hashes the file at path once a descriptor is free; returns (nil, false) when ctx ended first.
func (r *ContentReads) Read(path string, ctx context.Context) (*ContentRead, bool) {
	return runLimited(r, ctx, func() (*ContentRead, bool) {
		return readOnce(path, ctx)
	})
}

// List lists the directory at path once a descriptor is free; returns (nil, false) when ctx ended first.
func (r *ContentReads) List(path string, ctx context.Context) (*Listing, bool) {
	return runLimited(r, ctx, func() (*Listing, bool) {
		return listOnce(path), true
	})
}

// Stat returns the lstat of path once a turn is free; returns (nil, false) when ctx ended first.
func (r *ContentReads) Stat(path string, ctx context.Context) (*StatRead, bool) {
	return runLimited(r, ctx, func() (*StatRead, bool) {
		return statOnce(path), true
	})
}

// Readlink returns the target of the symbolic link at path once a turn is free; returns (nil, false) when ctx ended first.
func (r *ContentReads) Readlink(path string, ctx context.Context) (*LinkRead, bool) {
	return runLimited(r, ctx, func() (*LinkRead, bool) {
		return readlinkOnce(path), true
	})
}

// Perform runs call once a descriptor is free; returns ctx's cause error if ctx ended while waiting, before starting, or by its end.
func (r *ContentReads) Perform(call func() (any, error), ctx context.Context) (any, error) {
	return PerformTyped(r, call, ctx)
}

// PerformTyped runs call once a descriptor is free, returning a typed result.
func PerformTyped[T any](r *ContentReads, call func() (T, error), ctx context.Context) (T, error) {
	var zero T
	if ctxEnded(ctx) || !r.admit(ctx) {
		return zero, ctxReason(ctx)
	}
	defer r.release()
	if ctxEnded(ctx) {
		return zero, ctxReason(ctx)
	}
	v, err := call()
	if ctxEnded(ctx) {
		return zero, ctxReason(ctx)
	}
	return v, err
}

func runLimited[T any](r *ContentReads, ctx context.Context, fn func() (*T, bool)) (*T, bool) {
	if ctxEnded(ctx) || !r.admit(ctx) {
		return nil, false
	}
	defer r.release()
	if ctxEnded(ctx) {
		return nil, false
	}
	res, ok := fn()
	if !ok || ctxEnded(ctx) {
		return nil, false
	}
	return res, true
}

func (r *ContentReads) admit(ctx context.Context) bool {
	r.mu.Lock()
	if r.open < descriptorsLimit {
		r.open++
		r.mu.Unlock()
		return true
	}
	w := &readWaiter{ch: make(chan struct{})}
	r.waiting = append(r.waiting, w)
	r.mu.Unlock()

	if ctx == nil {
		<-w.ch
		return true
	}
	select {
	case <-w.ch:
		return true
	case <-ctx.Done():
		r.mu.Lock()
		// Check whether w was already handed a slot concurrently.
		select {
		case <-w.ch:
			r.mu.Unlock()
			r.release()
			return false
		default:
			for i, each := range r.waiting {
				if each == w {
					r.waiting = append(r.waiting[:i], r.waiting[i+1:]...)
					break
				}
			}
			r.mu.Unlock()
			return false
		}
	}
}

func (r *ContentReads) release() {
	r.mu.Lock()
	if len(r.waiting) == 0 {
		r.open--
		r.mu.Unlock()
		return
	}
	next := r.waiting[0]
	r.waiting = r.waiting[1:]
	close(next.ch)
	r.mu.Unlock()
}

func readOnce(path string, ctx context.Context) (*ContentRead, bool) {
	f, err := openReadNonblock(path)
	if err != nil {
		if isGoneErr(err) {
			return &ContentRead{Kind: "gone"}, true
		}
		if OutOfDescriptors(err) {
			return &ContentRead{Kind: "unknown", Error: err}, true
		}
		return &ContentRead{Kind: "other"}, true
	}
	defer func() { _ = f.Close() }()

	if ctxEnded(ctx) {
		return nil, false
	}
	info, err := f.Stat()
	if err != nil {
		if isGoneErr(err) {
			return &ContentRead{Kind: "gone"}, true
		}
		if OutOfDescriptors(err) {
			return &ContentRead{Kind: "unknown", Error: err}, true
		}
		return &ContentRead{Kind: "other"}, true
	}
	if ctxEnded(ctx) {
		return nil, false
	}
	if !info.Mode().IsRegular() {
		return &ContentRead{Kind: "other"}, true
	}

	bufSize := int(info.Size()) + 1
	if bufSize <= 0 || bufSize > readChunkSize {
		bufSize = readChunkSize
	}
	buf := make([]byte, bufSize)
	hasher := sha256.New()
	var total int64
	for {
		n, readErr := f.Read(buf)
		if ctxEnded(ctx) {
			return nil, false
		}
		if n > 0 {
			_, _ = hasher.Write(buf[:n])
			total += int64(n)
		}
		if readErr == io.EOF || n == 0 || (n < len(buf) && total >= info.Size() && readErr == nil) {
			return &ContentRead{Kind: "bytes", Hash: hex.EncodeToString(hasher.Sum(nil))}, true
		}
		if readErr != nil {
			if isGoneErr(readErr) {
				return &ContentRead{Kind: "gone"}, true
			}
			if OutOfDescriptors(readErr) {
				return &ContentRead{Kind: "unknown", Error: readErr}, true
			}
			return &ContentRead{Kind: "other"}, true
		}
		if n == len(buf) && len(buf) < readChunkSize {
			buf = make([]byte, readChunkSize)
		}
	}
}

func listOnce(path string) *Listing {
	entries, err := os.ReadDir(path)
	if err != nil {
		if OutOfDescriptors(err) {
			return &Listing{Kind: "unknown", Error: err}
		}
		return &Listing{Kind: "gone"}
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	return &Listing{Kind: "listed", Names: names}
}

func statOnce(path string) *StatRead {
	info, err := os.Lstat(path)
	if err != nil {
		if OutOfDescriptors(err) {
			return &StatRead{Kind: "unknown", Error: err}
		}
		return &StatRead{Kind: "gone"}
	}
	return &StatRead{Kind: "stats", Stats: info}
}

func readlinkOnce(path string) *LinkRead {
	target, err := os.Readlink(path)
	if err != nil {
		if OutOfDescriptors(err) {
			return &LinkRead{Kind: "unknown", Error: err}
		}
		return &LinkRead{Kind: "gone"}
	}
	return &LinkRead{Kind: "link", Target: target}
}

// OutOfDescriptors reports whether err indicates the process or system is out of file descriptors (EMFILE or ENFILE).
func OutOfDescriptors(err error) bool {
	return errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE)
}

func isExhaustedErr(err error) bool {
	return OutOfDescriptors(err) || errors.Is(err, syscall.ENOSPC)
}

func isGoneErr(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ENOTDIR)
}

func ctxEnded(ctx context.Context) bool {
	return ctx != nil && ctx.Err() != nil
}

func ctxReason(ctx context.Context) error {
	if ctx == nil {
		return context.Canceled
	}
	if err := context.Cause(ctx); err != nil {
		return err
	}
	return ctx.Err()
}
