package mcp

import (
	"context"
	"encoding/json"
	"net/url"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
	"github.com/Pi-in-Go/PiG/mcp/oauth"
)

// PiClientName is how Pi names itself as an OAuth client during dynamic client
// registration and token refreshes.
// Upstream: apps/p4/plugins/mcp/credential.ts:27.
const PiClientName = "PiG Roam"

// PiDocuments is Pi's Client ID Metadata Documents configuration for loopback
// OAuth redirects (`http://127.0.0.1/callback` and `http://localhost/callback`).
// Upstream: apps/p4/plugins/mcp/credential.ts:15-24.
var PiDocuments = &oauth.McpClientMetadataDocuments{
	BaseURL: "https://pi.dev/oauth",
	ListsRedirectURL: func(redirectURL string) bool {
		u, err := url.Parse(redirectURL)
		if err != nil {
			return false
		}
		host := u.Hostname()
		return u.Scheme == "http" &&
			(host == "127.0.0.1" || host == "localhost") &&
			u.Path == "/callback"
	},
}

// McpCredential is a finished sign-in's credential: the address signed in at and
// Pi's OAuth state there.
// Upstream: apps/p4/plugins/mcp/credential.ts:30.
type McpCredential struct {
	URL   string              `json:"url"`
	State oauth.McpOAuthState `json:"state"`
}

// EncodeCredential serializes state as the JSON bytes stored in Secrets.
// Upstream: apps/p4/plugins/mcp/credential.ts:33.
func EncodeCredential(state oauth.McpOAuthState) ([]byte, error) {
	return json.Marshal(state)
}

// SecretStoreBackend is the Secrets subset used by SecretOAuthStore.
type SecretStoreBackend interface {
	Get(ctx context.Context, thing secrets.ThingID, token string) (value []byte, revision string, err error)
	Replace(ctx context.Context, thing secrets.ThingID, token string, value []byte, expectedRevision *string) (string, error)
}

// SecretOAuthStore reads and refreshes one MCP server's OAuth state stored in
// Secrets under `token`: loaded once and cached in memory (with failed reads
// retried), replaced on save with zeroing of the encoded buffer, and serialized
// across concurrent refreshes via a mutex.
// Upstream: apps/p4/plugins/mcp/credential.ts:42-96.
type SecretOAuthStore struct {
	secrets SecretStoreBackend
	server  McpServerID
	token   string
	ctx     context.Context

	refreshMu sync.Mutex

	stateMu sync.Mutex
	cached  *oauth.McpOAuthState
	loading chan struct{}
	loadErr error
}

// NewSecretOAuthStore constructs a SecretOAuthStore for (server, token).
func NewSecretOAuthStore(ctx context.Context, store SecretStoreBackend, server McpServerID, token string) *SecretOAuthStore {
	if ctx == nil {
		ctx = context.Background()
	}
	return &SecretOAuthStore{
		secrets: store,
		server:  server,
		token:   token,
		ctx:     ctx,
	}
}

// Load returns a deep copy of the stored OAuth state, reading from Secrets on
// the first call (and retrying on later calls if a read failed).
func (s *SecretOAuthStore) Load(_ context.Context) (*oauth.McpOAuthState, error) {
	s.stateMu.Lock()
	if s.cached != nil {
		cp := s.cached.Clone()
		s.stateMu.Unlock()
		return &cp, nil
	}
	if s.loading != nil {
		ch := s.loading
		s.stateMu.Unlock()
		<-ch
		s.stateMu.Lock()
		defer s.stateMu.Unlock()
		if s.cached == nil {
			return nil, s.loadErr
		}
		cp := s.cached.Clone()
		return &cp, nil
	}
	ch := make(chan struct{})
	s.loading = ch
	s.loadErr = nil
	s.stateMu.Unlock()

	loaded, err := secrets.WithSecret(s.ctx, s.secrets, s.server, s.token, func(raw []byte, _ string) (oauth.McpOAuthState, error) {
		var st oauth.McpOAuthState
		if err := json.Unmarshal(raw, &st); err != nil {
			return oauth.McpOAuthState{}, err
		}
		return st, nil
	})

	s.stateMu.Lock()
	s.loading = nil
	if err != nil {
		s.loadErr = err
		close(ch)
		s.stateMu.Unlock()
		return nil, err
	}
	cp := loaded.Clone()
	s.cached = &cp
	out := loaded.Clone()
	close(ch)
	s.stateMu.Unlock()
	return &out, nil
}

// Save replaces the secret in Secrets with state, then caches a copy.
func (s *SecretOAuthStore) Save(ctx context.Context, state oauth.McpOAuthState) error {
	value, err := EncodeCredential(state)
	if err != nil {
		return err
	}
	defer secrets.ZeroBytes(value)

	writeCtx := s.ctx
	if ctx != nil && ctx.Err() == nil {
		// Use the store's long-lived context when present so an aborted request
		// does not drop rotated tokens mid-save.
		writeCtx = s.ctx
	}
	if _, err := s.secrets.Replace(writeCtx, s.server, s.token, value, nil); err != nil {
		return err
	}
	cp := state.Clone()
	s.stateMu.Lock()
	s.cached = &cp
	s.loadErr = nil
	s.stateMu.Unlock()
	return nil
}

// WithRefreshLock runs fn exclusively so rotated refresh tokens are used once.
func (s *SecretOAuthStore) WithRefreshLock(ctx context.Context, fn func(context.Context) error) error {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	return fn(ctx)
}
