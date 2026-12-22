package ssh

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	// MaxStaged is the maximum number of staged secrets one person may hold at once.
	// Upstream: apps/p4/plugins/ssh/staging.ts:30 (`MAX_STAGED`).
	MaxStaged = 5
	// DefaultStagedTTL is how long a staged secret waits before automatic expiry.
	// Upstream: apps/p4/plugins/ssh/staging.ts:33 (`KEPT_MS`).
	DefaultStagedTTL = 15 * time.Minute
)

// StagedKind discriminates a staged password from a staged private key.
type StagedKind string

const (
	StagedPassword StagedKind = "password"
	StagedKeyKind  StagedKind = "key"
)

// Staged holds a staged secret in memory before it is vaulted on create/changeSignIn.
// Upstream: apps/p4/plugins/ssh/staging.ts:18-27 (`Staged`).
type Staged struct {
	Kind       StagedKind
	Password   []byte
	Managed    bool
	PrivateKey []byte
	Passphrase []byte
	PublicKey  string
}

type stagedEntry struct {
	person PersonID
	staged Staged
	timer  *time.Timer
}

// Staging holds per-person one-time staged secrets with bounded concurrency and TTL expiry.
// Upstream: apps/p4/plugins/ssh/staging.ts (`Staging`).
type Staging struct {
	ttl time.Duration

	mu      sync.Mutex
	entries map[SecretHandle]*stagedEntry
}

// NewStaging creates a Staging store with the default 15-minute TTL (or custom ttl if > 0).
func NewStaging(ttl ...time.Duration) *Staging {
	d := DefaultStagedTTL
	if len(ttl) > 0 && ttl[0] > 0 {
		d = ttl[0]
	}
	return &Staging{
		ttl:     d,
		entries: make(map[SecretHandle]*stagedEntry),
	}
}

// Room returns tooManyStaged if person already has MaxStaged secrets waiting.
// Upstream: apps/p4/plugins/ssh/staging.ts:46-51 (`room`).
func (s *Staging) Room(person PersonID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.roomLocked(person)
}

func (s *Staging) roomLocked(person PersonID) error {
	waiting := 0
	for _, entry := range s.entries {
		if entry.person == person {
			waiting++
		}
	}
	if waiting < MaxStaged {
		return nil
	}
	msg := Message("tooManyStaged")
	return invalidErr("ssh: too many staged secrets", &msg)
}

// Put stages secret for person and returns its one-time handle.
// Upstream: apps/p4/plugins/ssh/staging.ts:54-61 (`put`).
func (s *Staging) Put(person PersonID, staged Staged) (SecretHandle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.roomLocked(person); err != nil {
		return "", err
	}
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	handle := SecretHandle(hex.EncodeToString(raw[:]))
	entry := &stagedEntry{
		person: person,
		staged: staged,
	}
	entry.timer = time.AfterFunc(s.ttl, func() {
		s.drop(handle)
	})
	s.entries[handle] = entry
	return handle, nil
}

// Peek returns person's staged secret under handle without consuming it.
// Upstream: apps/p4/plugins/ssh/staging.ts:64-68 (`peek`).
func (s *Staging) Peek(person PersonID, handle SecretHandle) (Staged, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[handle]
	if !ok || entry.person != person {
		return Staged{}, staleHandleErr()
	}
	return entry.staged, nil
}

// Take consumes and returns person's staged secret under handle (caller must zero bytes).
// Upstream: apps/p4/plugins/ssh/staging.ts:71-77 (`take`).
func (s *Staging) Take(person PersonID, handle SecretHandle) (Staged, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[handle]
	if !ok || entry.person != person {
		return Staged{}, staleHandleErr()
	}
	if entry.timer != nil {
		entry.timer.Stop()
	}
	delete(s.entries, handle)
	return entry.staged, nil
}

// Close drops and zeroes every staged secret.
// Upstream: apps/p4/plugins/ssh/staging.ts:80-82 (`close`).
func (s *Staging) Close() {
	s.mu.Lock()
	entries := make([]*stagedEntry, 0, len(s.entries))
	for k, e := range s.entries {
		delete(s.entries, k)
		entries = append(entries, e)
	}
	s.mu.Unlock()

	for _, e := range entries {
		if e.timer != nil {
			e.timer.Stop()
		}
		ClearStaged(&e.staged)
	}
}

func (s *Staging) drop(handle SecretHandle) {
	s.mu.Lock()
	entry, ok := s.entries[handle]
	if ok {
		delete(s.entries, handle)
	}
	s.mu.Unlock()
	if !ok {
		return
	}
	if entry.timer != nil {
		entry.timer.Stop()
	}
	ClearStaged(&entry.staged)
}

// ClearStaged zeroes every secret byte slice in staged.
// Upstream: apps/p4/plugins/ssh/staging.ts:94-100 (`clearStaged`).
func ClearStaged(staged *Staged) {
	if staged == nil {
		return
	}
	zeroBytes(staged.Password)
	zeroBytes(staged.PrivateKey)
	zeroBytes(staged.Passphrase)
}

func staleHandleErr() error {
	msg := Message("staleHandle")
	return invalidErr("ssh: no such staged secret", &msg)
}

// CheckKey verifies that a pasted private key (with optional passphrase) opens cleanly in a
// throwaway ssh-agent inside dir and returns its public key line.
// Upstream: apps/p4/plugins/ssh/staging.ts:114-134 (`checkKey`).
func CheckKey(
	ctx context.Context,
	privateKey []byte,
	passphrase []byte,
	broker *AskpassBroker,
	dir string,
	agentOpts ...AgentOptions,
) (string, error) {
	var randBuf [4]byte
	_, _ = rand.Read(randBuf[:])
	home := filepath.Join(dir, "k-"+hex.EncodeToString(randBuf[:]))
	if len(filepath.Join(home, "agent.sock")) >= 96 {
		shortHome, err := os.MkdirTemp("", "p4-ak-*")
		if err != nil {
			return "", err
		}
		_ = os.RemoveAll(shortHome) // Agent.startAgent creates Dir freshly with mode 0700.
		home = shortHome
	}
	agent := NewAgent(AgentPaths{
		Dir:     home,
		PIDFile: filepath.Join(home, "agent.pid"),
		Socket:  filepath.Join(home, "agent.sock"),
	}, agentOpts...)
	defer func() {
		_ = agent.Close()
		_ = os.RemoveAll(home)
	}()

	var askEnv AskpassEnv
	if len(passphrase) > 0 && broker != nil {
		grant := broker.Grant(passphrase, 1)
		defer grant.Revoke()
		askEnv = grant.Env
	}

	if err := agent.Load(ctx, "", "", privateKey, askEnv); err != nil {
		msg := Message("badKey")
		return "", invalidErr("ssh: a pasted key that doesn't open", &msg)
	}
	pubKeys, err := agent.PublicKeys(ctx)
	if err != nil || len(pubKeys) == 0 {
		return "", invalidErr("ssh: a pasted key with no public key", nil)
	}
	return pubKeys[0], nil
}
