package files

import (
	"context"
	"errors"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// Answer-written path resolution ported from apps/p4/plugins/files/file-path.ts
// and HomeLookup from apps/p4/plugins/files/file-source.ts:33.

// FilesHomeInfoClient is the subset of Files needed to resolve written paths in answers.
type FilesHomeInfoClient interface {
	Home(ctx context.Context) (string, error)
	Info(ctx context.Context, path string) (FileEntry, error)
}

// HomeLookup caches the machine's home folder once successfully retrieved; failed lookups retry next time
// (file-source.ts:36).
type HomeLookup struct {
	mu    sync.Mutex
	fetch func(ctx context.Context) (string, error)
	found string
	has   bool
}

// NewHomeLookup creates a HomeLookup backed by fetch.
func NewHomeLookup(fetch func(ctx context.Context) (string, error)) *HomeLookup {
	return &HomeLookup{fetch: fetch}
}

// Get returns the cached home folder or fetches it.
func (h *HomeLookup) Get(ctx context.Context) (string, error) {
	h.mu.Lock()
	if h.has {
		v := h.found
		h.mu.Unlock()
		return v, nil
	}
	h.mu.Unlock()

	v, err := h.fetch(ctx)
	if err != nil {
		return "", err
	}
	h.mu.Lock()
	h.found = v
	h.has = true
	h.mu.Unlock()
	return v, nil
}

// FilePathRead builds a mentions.PathRead-compatible resolver for machine through files,
// placing relative paths in folder (or machine home when folder is nil) (file-path.ts:21).
// Returns (nil, nil) when the path cannot form a valid FileSubject or the machine refuses it with invalid;
// non-invalid errors (e.g. lost connection) are propagated so callers can retry later.
func FilePathRead(files FilesHomeInfoClient, machine base.ThingId, folder *string) func(ctx context.Context, rawPath string) (*FileSubject, error) {
	home := NewHomeLookup(files.Home)
	return func(ctx context.Context, rawPath string) (*FileSubject, error) {
		full, ok, err := placeAnswerPath(ctx, home, folder, rawPath)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, nil
		}
		subj := FileSubject{Machine: machine, Path: full}
		if err := ValidateFileSubject(delta.JsonObjectOf("machine", string(subj.Machine), "path", subj.Path)); err != nil {
			return nil, nil
		}
		if _, err := files.Info(ctx, full); err != nil {
			var ce *data.ChordError
			if errors.As(err, &ce) && ce.Code == data.CodeInvalid {
				return nil, nil
			}
			return nil, err
		}
		return &subj, nil
	}
}

func placeAnswerPath(ctx context.Context, home *HomeLookup, folder *string, rawPath string) (string, bool, error) {
	if rawPath == "~" || stringsHasPrefix(rawPath, "~/") {
		h, err := home.Get(ctx)
		if err != nil {
			return "", false, err
		}
		return FilePath(h, rawPath[minLen(rawPath, 2):]), true, nil
	}
	if stringsHasPrefix(rawPath, "~") {
		return "", false, nil
	}
	baseFolder := folder
	if baseFolder == nil && !stringsHasPrefix(rawPath, "/") {
		h, err := home.Get(ctx)
		if err != nil {
			return "", false, err
		}
		baseFolder = &h
	}
	full, ok := FullPath(rawPath, baseFolder)
	return full, ok, nil
}

func stringsHasPrefix(s, prefix string) bool {
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}

func minLen(s string, n int) int {
	if len(s) < n {
		return len(s)
	}
	return n
}
