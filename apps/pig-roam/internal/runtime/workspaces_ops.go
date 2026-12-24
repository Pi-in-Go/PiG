package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"time"
)

const (
	recentWorkspacesFileName = "recent_workspaces.json"
	maxRecentWorkspaces      = 12
)

// RecentWorkspace describes one recently selected workspace directory.
type RecentWorkspace struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	LastUsed string `json:"lastUsed"`
	// Unopened marks the folder the server runs in, which nobody chose as a project.
	Unopened bool `json:"unopened,omitempty"`
}

func (r *Runtime) recentWorkspacesPath() (string, error) {
	if r == nil || strings.TrimSpace(r.dataDir) == "" {
		return "", errors.New("runtime data directory is unavailable")
	}
	return filepath.Join(r.dataDir, recentWorkspacesFileName), nil
}

func normalizeWorkspacePath(dir string) (string, error) {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return "", errors.New("workspace path is required")
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("resolve workspace path: %w", err)
	}
	return filepath.Clean(abs), nil
}

func validateWorkspaceDir(dir string) (string, error) {
	abs, err := normalizeWorkspacePath(dir)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("workspace directory unavailable: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("workspace path is not a directory: %s", abs)
	}
	return abs, nil
}

func workspaceDisplayName(absPath string) string {
	base := filepath.Base(absPath)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return absPath
	}
	return base
}

func sameWorkspacePath(a, b string) bool {
	ca := filepath.Clean(strings.TrimSpace(a))
	cb := filepath.Clean(strings.TrimSpace(b))
	if goruntime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func sanitizeRecentWorkspaces(entries []RecentWorkspace) []RecentWorkspace {
	out := make([]RecentWorkspace, 0, len(entries))
	for _, e := range entries {
		p := strings.TrimSpace(e.Path)
		if p == "" {
			continue
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = filepath.Clean(abs)
		} else {
			p = filepath.Clean(p)
		}
		dup := false
		for _, existing := range out {
			if sameWorkspacePath(existing.Path, p) {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		name := strings.TrimSpace(e.Name)
		if name == "" {
			name = workspaceDisplayName(p)
		}
		out = append(out, RecentWorkspace{
			Path:     p,
			Name:     name,
			LastUsed: strings.TrimSpace(e.LastUsed),
		})
		if len(out) >= maxRecentWorkspaces {
			break
		}
	}
	return out
}

func (r *Runtime) readRecentWorkspacesLocked() []RecentWorkspace {
	path, err := r.recentWorkspacesPath()
	if err != nil {
		return []RecentWorkspace{}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return []RecentWorkspace{}
	}
	var list []RecentWorkspace
	if err := json.Unmarshal(raw, &list); err != nil {
		return []RecentWorkspace{}
	}
	return sanitizeRecentWorkspaces(list)
}

func (r *Runtime) writeRecentWorkspacesLocked(list []RecentWorkspace) error {
	path, err := r.recentWorkspacesPath()
	if err != nil {
		return err
	}
	cleaned := sanitizeRecentWorkspaces(list)
	raw, err := json.MarshalIndent(cleaned, "", "  ")
	if err != nil {
		return fmt.Errorf("encode recent workspaces: %w", err)
	}
	raw = append(raw, '\n')
	if err := writeFileAtomic0600(path, raw); err != nil {
		return fmt.Errorf("write recent workspaces: %w", err)
	}
	return nil
}

// ListRecentWorkspaces returns the MRU list of recent workspaces (up to 12).
// If currentCWD is non-empty and not yet present in the list, it is included at the front.
func (r *Runtime) ListRecentWorkspaces(currentCWD string) []RecentWorkspace {
	var list []RecentWorkspace
	if r != nil {
		r.mu.Lock()
		list = r.readRecentWorkspacesLocked()
		r.mu.Unlock()
	} else {
		list = []RecentWorkspace{}
	}

	if abs, err := normalizeWorkspacePath(currentCWD); err == nil {
		found := false
		for _, item := range list {
			if sameWorkspacePath(item.Path, abs) {
				found = true
				break
			}
		}
		if !found {
			entry := RecentWorkspace{
				Path:     abs,
				Name:     workspaceDisplayName(abs),
				LastUsed: time.Now().UTC().Format(time.RFC3339),
				Unopened: true,
			}
			list = append([]RecentWorkspace{entry}, list...)
			if len(list) > maxRecentWorkspaces {
				list = list[:maxRecentWorkspaces]
			}
		}
	}
	return list
}

// RecordWorkspace validates that dir is an existing directory, prepends/dedupes it in the MRU list,
// and atomically persists up to 12 recent workspaces to <dataDir>/recent_workspaces.json (0600).
func (r *Runtime) RecordWorkspace(dir string) ([]RecentWorkspace, error) {
	abs, err := validateWorkspaceDir(dir)
	if err != nil {
		return nil, err
	}
	entry := RecentWorkspace{
		Path:     abs,
		Name:     workspaceDisplayName(abs),
		LastUsed: time.Now().UTC().Format(time.RFC3339),
	}
	if r == nil {
		return []RecentWorkspace{entry}, nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	existing := r.readRecentWorkspacesLocked()
	updated := make([]RecentWorkspace, 0, maxRecentWorkspaces)
	updated = append(updated, entry)
	for _, item := range existing {
		if sameWorkspacePath(item.Path, abs) {
			continue
		}
		updated = append(updated, item)
		if len(updated) >= maxRecentWorkspaces {
			break
		}
	}
	if err := r.writeRecentWorkspacesLocked(updated); err != nil {
		return nil, err
	}
	r.cwd = abs
	if r.instanceFile != "" {
		_ = r.writeInstanceFileLocked()
	}
	return updated, nil
}

// RemoveRecentWorkspace removes dir from the persisted MRU list and returns the updated list.
func (r *Runtime) RemoveRecentWorkspace(dir string) ([]RecentWorkspace, error) {
	abs, err := normalizeWorkspacePath(dir)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return []RecentWorkspace{}, nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	existing := r.readRecentWorkspacesLocked()
	updated := make([]RecentWorkspace, 0, len(existing))
	for _, item := range existing {
		if sameWorkspacePath(item.Path, abs) {
			continue
		}
		updated = append(updated, item)
	}
	if err := r.writeRecentWorkspacesLocked(updated); err != nil {
		return nil, err
	}
	return updated, nil
}
