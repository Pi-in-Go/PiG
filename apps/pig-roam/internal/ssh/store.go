package ssh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// RetiredSecret records a replaced vault token waiting to leave the agent and vault.
// Upstream: apps/p4/plugins/ssh/store.ts (`retired`).
type RetiredSecret struct {
	Token     string `json:"token"`
	PublicKey string `json:"publicKey"`
}

// StoredAddressV1 is version 1's stored address (key nested inside address).
// Upstream: apps/p4/plugins/ssh/store.ts:29-36 (`StoredV1.address`).
type StoredAddressV1 struct {
	Host string      `json:"host"`
	User string      `json:"user,omitempty"`
	Port int         `json:"port,omitempty"`
	Key  StoredKeyV1 `json:"key"`
}

// StoredKeyV1 is version 1's key configuration inside address.
type StoredKeyV1 struct {
	Kind         string `json:"kind"` // "managed" | "system"
	IdentityFile string `json:"identityFile,omitempty"`
}

// StoredHostV1 is version 1's stored host document before the sign-in rework.
// Upstream: apps/p4/plugins/ssh/store.ts:28-40 (`StoredV1`).
type StoredHostV1 struct {
	Address   StoredAddressV1 `json:"address"`
	HostKeys  []string        `json:"hostKeys"`
	Token     string          `json:"token"`
	PublicKey string          `json:"publicKey"`
	Revision  int             `json:"revision"`
	Retired   []RetiredSecret `json:"retired"`
}

// StoredSignIn is a host's sign-in as persisted: vault tokens only, never secrets.
// Upstream: apps/p4/plugins/ssh/store.ts:43-49 (`StoredSignIn`).
type StoredSignIn struct {
	Kind         SignInKind `json:"kind"`
	Token        string     `json:"token,omitempty"`
	PublicKey    string     `json:"publicKey,omitempty"`
	Passphrase   string     `json:"passphrase,omitempty"`
	IdentityFile string     `json:"identityFile,omitempty"`
}

// StoredHost is version 2's stored data for one SSH host.
// Upstream: apps/p4/plugins/ssh/store.ts:54-65 (`Stored`).
type StoredHost struct {
	Address  SSHAddress      `json:"address"`
	HostKeys []string        `json:"hostKeys"`
	SignIn   StoredSignIn    `json:"signIn"`
	Revision int             `json:"revision"`
	Retired  []RetiredSecret `json:"retired"`
}

// Clone returns a deep copy of StoredHost.
func (h StoredHost) Clone() StoredHost {
	out := h
	out.HostKeys = append([]string(nil), h.HostKeys...)
	if out.HostKeys == nil {
		out.HostKeys = []string{}
	}
	out.Retired = append([]RetiredSecret(nil), h.Retired...)
	if out.Retired == nil {
		out.Retired = []RetiredSecret{}
	}
	return out
}

// BlankStoredHost returns the initial blank host value (for `at` before creation).
// Upstream: apps/p4/plugins/ssh/store.ts:87-93 (`Hosts.initial`).
func BlankStoredHost() StoredHost {
	return StoredHost{
		Address:  SSHAddress{Host: ""},
		HostKeys: []string{},
		SignIn:   StoredSignIn{Kind: SignInSystem},
		Revision: 0,
		Retired:  []RetiredSecret{},
	}
}

// MigrateHost converts a version 1 stored host document into version 2.
// Upstream: apps/p4/plugins/ssh/store.ts:71-79 (`migrateHost`).
func MigrateHost(old StoredHostV1) StoredHost {
	addr := SSHAddress{
		Host: old.Address.Host,
		Port: old.Address.Port,
		User: old.Address.User,
	}
	var signIn StoredSignIn
	if old.Address.Key.Kind == "managed" {
		signIn = StoredSignIn{
			Kind:      SignInManaged,
			Token:     old.Token,
			PublicKey: old.PublicKey,
		}
	} else {
		signIn = StoredSignIn{
			Kind:         SignInSystem,
			IdentityFile: old.Address.Key.IdentityFile,
		}
	}
	hostKeys := append([]string(nil), old.HostKeys...)
	if hostKeys == nil {
		hostKeys = []string{}
	}
	retired := append([]RetiredSecret(nil), old.Retired...)
	if retired == nil {
		retired = []RetiredSecret{}
	}
	return StoredHost{
		Address:  addr,
		HostKeys: hostKeys,
		SignIn:   signIn,
		Revision: old.Revision,
		Retired:  retired,
	}
}

// Store is the persistence contract for SSH host documents (`pi.ssh.store` v2).
// Upstream: apps/p4/plugins/ssh/store.ts (`SshStore`).
type Store interface {
	Get(ctx context.Context, thing SSHHostID) (StoredHost, bool, error)
	At(ctx context.Context, thing SSHHostID) (StoredHost, error)
	Set(ctx context.Context, thing SSHHostID, host StoredHost) error
	Clear(ctx context.Context, thing SSHHostID) error
}

// MemoryStore is an in-memory Store implementation for tests and ephemeral servers.
type MemoryStore struct {
	mu    sync.RWMutex
	hosts map[SSHHostID]StoredHost
}

// NewMemoryStore creates an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{hosts: make(map[SSHHostID]StoredHost)}
}

func (s *MemoryStore) Get(_ context.Context, thing SSHHostID) (StoredHost, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	h, ok := s.hosts[thing]
	if !ok {
		return StoredHost{}, false, nil
	}
	return h.Clone(), true, nil
}

func (s *MemoryStore) At(ctx context.Context, thing SSHHostID) (StoredHost, error) {
	h, ok, err := s.Get(ctx, thing)
	if err != nil {
		return StoredHost{}, err
	}
	if !ok {
		return BlankStoredHost(), nil
	}
	return h, nil
}

func (s *MemoryStore) Set(_ context.Context, thing SSHHostID, host StoredHost) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hosts[thing] = host.Clone()
	return nil
}

func (s *MemoryStore) Clear(_ context.Context, thing SSHHostID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.hosts, thing)
	return nil
}

// persistedStoreEnvelope is the JSON file format for FileStore (supports v1->v2 migration on open).
type persistedStoreEnvelope struct {
	Version int                        `json:"version"`
	Hosts   map[string]json.RawMessage `json:"hosts"`
}

// FileStore persists SSH host documents to a JSON file on disk with automatic v1 -> v2 migration.
type FileStore struct {
	mu    sync.RWMutex
	path  string
	hosts map[SSHHostID]StoredHost
}

// OpenFileStore opens or initializes a FileStore at path, migrating any v1 records to v2.
func OpenFileStore(path string) (*FileStore, error) {
	fs := &FileStore{
		path:  path,
		hosts: make(map[SSHHostID]StoredHost),
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fs, nil
		}
		return nil, fmt.Errorf("ssh: read store: %w", err)
	}
	if len(raw) == 0 {
		return fs, nil
	}
	var env persistedStoreEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("ssh: decode store: %w", err)
	}
	for id, payload := range env.Hosts {
		switch env.Version {
		case 1:
			var v1 StoredHostV1
			if err := json.Unmarshal(payload, &v1); err != nil {
				return nil, fmt.Errorf("ssh: decode v1 host %q: %w", id, err)
			}
			fs.hosts[SSHHostID(id)] = MigrateHost(v1)
		case 0, 2:
			var v2 StoredHost
			if err := json.Unmarshal(payload, &v2); err != nil {
				return nil, fmt.Errorf("ssh: decode v2 host %q: %w", id, err)
			}
			fs.hosts[SSHHostID(id)] = v2.Clone()
		default:
			return nil, fmt.Errorf("ssh: unsupported store version %d", env.Version)
		}
	}
	return fs, nil
}

func (s *FileStore) Get(_ context.Context, thing SSHHostID) (StoredHost, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	h, ok := s.hosts[thing]
	if !ok {
		return StoredHost{}, false, nil
	}
	return h.Clone(), true, nil
}

func (s *FileStore) At(ctx context.Context, thing SSHHostID) (StoredHost, error) {
	h, ok, err := s.Get(ctx, thing)
	if err != nil {
		return StoredHost{}, err
	}
	if !ok {
		return BlankStoredHost(), nil
	}
	return h, nil
}

func (s *FileStore) Set(_ context.Context, thing SSHHostID, host StoredHost) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hosts[thing] = host.Clone()
	return s.flushLocked()
}

func (s *FileStore) Clear(_ context.Context, thing SSHHostID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.hosts, thing)
	return s.flushLocked()
}

func (s *FileStore) flushLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	env := struct {
		Version int                      `json:"version"`
		Hosts   map[SSHHostID]StoredHost `json:"hosts"`
	}{
		Version: 2,
		Hosts:   s.hosts,
	}
	data, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
