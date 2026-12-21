package coding

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// Upstream apps/p4/plugins/coding/starter.ts: once per Pi, at the coding
// plugin's first start there, Pi's OpensWith is set to the coding app if it is
// still nil; any other view or app (the owner's choice) is kept; and the record
// is written either way so later changes in Pi's Settings are never undone.

var (
	// StarterTableName is upstream `codingPlugin.table("starter", ...)`.
	StarterTableName = PluginID("starter")
	// StarterStoreName is upstream `codingPlugin.local("starter-store", ...)`.
	StarterStoreName = PluginID("starter-store")
	// StarterContributionName is upstream `contribute(host, codingPlugin.id("starter"), ...)`.
	StarterContributionName = PluginID("starter")
)

// StarterStore tracks whether a Pi's initial OpensWith has already been decided.
type StarterStore interface {
	IsDecided(ctx context.Context, pi string) (bool, error)
	Decide(ctx context.Context, pi string) error
}

// MemoryStarterStore is an in-memory StarterStore for tests and ephemeral hosts.
type MemoryStarterStore struct {
	mu      sync.Mutex
	decided map[string]bool
}

// NewMemoryStarterStore creates an empty MemoryStarterStore.
func NewMemoryStarterStore() *MemoryStarterStore {
	return &MemoryStarterStore{decided: map[string]bool{}}
}

// IsDecided reports whether pi has already been decided.
func (s *MemoryStarterStore) IsDecided(_ context.Context, pi string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.decided[pi], nil
}

// Decide records that pi's OpensWith has been decided.
func (s *MemoryStarterStore) Decide(_ context.Context, pi string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.decided[pi] = true
	return nil
}

// FileStarterStore persists decided Pi IDs as JSON inside a directory.
type FileStarterStore struct {
	mu   sync.Mutex
	path string
}

// NewFileStarterStore returns a FileStarterStore backed by `<dir>/starter.json`.
func NewFileStarterStore(dir string) *FileStarterStore {
	return &FileStarterStore{path: filepath.Join(dir, "starter.json")}
}

func (s *FileStarterStore) loadLocked() (map[string]bool, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	var m map[string]bool
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]bool{}
	}
	return m, nil
}

// IsDecided reports whether pi is persisted as decided.
func (s *FileStarterStore) IsDecided(_ context.Context, pi string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.loadLocked()
	if err != nil {
		return false, err
	}
	return m[pi], nil
}

// Decide persists pi as decided.
func (s *FileStarterStore) Decide(_ context.Context, pi string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.loadLocked()
	if err != nil {
		return err
	}
	m[pi] = true
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(s.path, data, 0o644)
}

// StarterWorkspaceRef represents a held Workspace reference for Pi during StarterPass.
type StarterWorkspaceRef interface {
	OpensWith() *OpensWith
	SetOpensWith(ctx context.Context, ow *OpensWith) error
	Release()
}

// StarterDeps provides the server lookups needed by StarterPass.
type StarterDeps interface {
	Pi(ctx context.Context) (string, error)
	Store() StarterStore
	HoldWorkspace(ctx context.Context, workspace string) (StarterWorkspaceRef, error)
}

// StarterPass runs one starter pass (upstream `starterPass`):
// if Pi is not yet recorded as decided, it holds Pi's workspace, sets OpensWith
// to CodingApp if currently nil (preserving any existing view or app), releases
// the reference, and records Pi as decided.
func StarterPass(ctx context.Context, deps StarterDeps) error {
	pi, err := deps.Pi(ctx)
	if err != nil {
		return err
	}
	store := deps.Store()
	decided, err := store.IsDecided(ctx, pi)
	if err != nil {
		return err
	}
	if decided {
		return nil
	}
	ref, err := deps.HoldWorkspace(ctx, pi)
	if err != nil {
		return err
	}
	var setErr error
	func() {
		defer ref.Release()
		if ref.OpensWith() == nil {
			setErr = ref.SetOpensWith(ctx, &OpensWith{Kind: OpensWithApp, App: CodingApp})
		}
	}()
	if setErr != nil {
		return setErr
	}
	return store.Decide(ctx, pi)
}

// StarterHost is the subset of a server host used by ServeStarter.
type StarterHost interface {
	ServeStarterStore(name string, store StarterStore)
	ContributeOnLive(id string, pass func(ctx context.Context) error)
	StarterDeps() StarterDeps
}

// ServeStarter registers the starter store and on-live starter pass on host.
func ServeStarter(host StarterHost) {
	deps := host.StarterDeps()
	host.ServeStarterStore(StarterStoreName, deps.Store())
	host.ContributeOnLive(StarterContributionName, func(ctx context.Context) error {
		return StarterPass(ctx, deps)
	})
}
