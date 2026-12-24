// SPDX-License-Identifier: MIT

package runtime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ScratchRoot is where the folders of chats without a project are made (upstream environments' scratchRootOf).
// It is "" without a data directory.
func (r *Runtime) ScratchRoot() string {
	if r == nil || strings.TrimSpace(r.dataDir) == "" {
		return ""
	}
	return filepath.Join(r.dataDir, "scratch")
}

// NewScratchFolder makes an empty folder for a chat without a project. Nothing ever removes one, as upstream.
func (r *Runtime) NewScratchFolder() (string, error) {
	root := r.ScratchRoot()
	if root == "" {
		return "", errors.New("runtime data directory is unavailable")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", fmt.Errorf("make scratch folder: %w", err)
	}
	dir, err := os.MkdirTemp(root, "chat-")
	if err != nil {
		return "", fmt.Errorf("make scratch folder: %w", err)
	}
	// The name a session's record and the file list give it.
	return filepath.EvalSymlinks(dir)
}

// InScratch reports whether dir is a folder made by NewScratchFolder, or inside one.
func (r *Runtime) InScratch(dir string) bool {
	root := r.ScratchRoot()
	if root == "" || dir == "" {
		return false
	}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	rel, err := filepath.Rel(root, dir)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}
