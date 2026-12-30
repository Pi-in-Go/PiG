package transport

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Canonical PiG Roam Iroh ALPN protocol identifiers.
const (
	ALPNIrohHTTP = "pig-roam/http/1"
	ALPNIrohPair = "pig-roam/pair/1"
	ALPNIrohSync = "pig-roam/sync/1"

	// MaxPairingTTL caps single-use pairing tokens at 5 minutes (§5.1).
	MaxPairingTTL = 5 * time.Minute
	// PairingTokenBytes is the CSPRNG entropy size (256-bit) of each pairing token.
	PairingTokenBytes = 32
)

// IrohDriverConfig configures an IrohDriver instance.
type IrohDriverConfig struct {
	RelayMode RelayMode
	RelayURLs []string
	Discovery DiscoveryMode
	ALPNs     []string
}

// IrohEndpointInfo describes a running Iroh endpoint's public addressing metadata.
type IrohEndpointInfo struct {
	EndpointID  string   `json:"endpoint_id"`
	RelayURLs   []string `json:"relay_urls,omitempty"`
	DirectAddrs []string `json:"direct_addrs,omitempty"`
	ALPNs       []string `json:"alpns,omitempty"`
}

// IrohDriver abstracts the underlying P2P QUIC endpoint implementation
// (pure-Go go-iroh, loopback reference driver, or companion sidecar) with zero CGO.
type IrohDriver interface {
	Start(ctx context.Context, cfg IrohDriverConfig) (IrohEndpointInfo, error)
	Stop(ctx context.Context) error
	ClosePeer(endpointID string) error
}

// LoopbackIrohDriver is a pure-Go, CGO-free IrohDriver implementation using stdlib
// Ed25519 endpoint identity and tracked peer session closers ready for QUIC wiring.
type LoopbackIrohDriver struct {
	mu       sync.Mutex
	running  bool
	pub      ed25519.PublicKey
	priv     ed25519.PrivateKey
	info     IrohEndpointInfo
	sessions map[string][]func()
	closed   map[string]int
}

// NewLoopbackIrohDriver creates a pure-Go LoopbackIrohDriver.
func NewLoopbackIrohDriver() *LoopbackIrohDriver {
	return &LoopbackIrohDriver{
		sessions: make(map[string][]func()),
		closed:   make(map[string]int),
	}
}

// Start generates an Ed25519 EndpointId and prepares the driver for incoming streams.
func (d *LoopbackIrohDriver) Start(_ context.Context, cfg IrohDriverConfig) (IrohEndpointInfo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if len(d.pub) == 0 {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return IrohEndpointInfo{}, err
		}
		d.pub = pub
		d.priv = priv
	}
	alpns := cfg.ALPNs
	if len(alpns) == 0 {
		alpns = []string{ALPNIrohHTTP, ALPNIrohPair, ALPNIrohSync}
	}
	d.info = IrohEndpointInfo{
		EndpointID:  hex.EncodeToString(d.pub),
		RelayURLs:   append([]string(nil), cfg.RelayURLs...),
		DirectAddrs: []string{"127.0.0.1:0"},
		ALPNs:       append([]string(nil), alpns...),
	}
	d.running = true
	return d.info, nil
}

// Stop closes all tracked peer sessions and marks the driver stopped.
func (d *LoopbackIrohDriver) Stop(_ context.Context) error {
	d.mu.Lock()
	all := d.sessions
	d.sessions = make(map[string][]func())
	d.running = false
	d.mu.Unlock()

	for _, closers := range all {
		for _, fn := range closers {
			fn()
		}
	}
	return nil
}

// RegisterPeerSession registers an active stream/connection closer for endpointID
// so ClosePeer can tear it down immediately on revocation.
func (d *LoopbackIrohDriver) RegisterPeerSession(endpointID string, closeFn func()) {
	if closeFn == nil {
		return
	}
	d.mu.Lock()
	d.sessions[endpointID] = append(d.sessions[endpointID], closeFn)
	d.mu.Unlock()
}

// ClosePeer immediately invokes all registered closers for endpointID.
func (d *LoopbackIrohDriver) ClosePeer(endpointID string) error {
	d.mu.Lock()
	closers := d.sessions[endpointID]
	delete(d.sessions, endpointID)
	d.closed[endpointID]++
	d.mu.Unlock()

	for _, fn := range closers {
		fn()
	}
	return nil
}

// ClosedCount reports how many times ClosePeer was called for endpointID (for diagnostics/tests).
func (d *LoopbackIrohDriver) ClosedCount(endpointID string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.closed[endpointID]
}

// AuthorizedPeer represents a peer Ed25519 EndpointId admitted via pairing.
type AuthorizedPeer struct {
	EndpointID string
	RoleHint   string
	Label      string
	PairedAt   time.Time
}

type pairingTokenRecord struct {
	hash      [sha256.Size]byte
	roleHint  string
	label     string
	expiresAt time.Time
	used      bool
}

// PairingManager manages single-use 256-bit pairing tokens (stored hashed) and
// the fail-closed AuthorizedPeers allowlist with immediate revocation.
type PairingManager struct {
	mu         sync.RWMutex
	tokens     []*pairingTokenRecord
	authorized map[string]AuthorizedPeer
	revoked    map[string]time.Time
	now        func() time.Time
}

// NewPairingManager constructs a PairingManager.
func NewPairingManager() *PairingManager {
	return &PairingManager{
		authorized: make(map[string]AuthorizedPeer),
		revoked:    make(map[string]time.Time),
		now:        time.Now,
	}
}

// Mint generates a single-use 256-bit pairing token and encodes an endpoint ticket.
func (m *PairingManager) Mint(opts PairOptions, info IrohEndpointInfo) (PairArtifact, error) {
	if strings.TrimSpace(info.EndpointID) == "" {
		return PairArtifact{}, errors.New("endpoint ID is required to mint pairing ticket")
	}

	ttl := opts.TTL
	if ttl <= 0 || ttl > MaxPairingTTL {
		ttl = MaxPairingTTL
	}
	role := strings.TrimSpace(opts.RoleHint)
	if role == "" {
		role = "peer"
	}

	var raw [PairingTokenBytes]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return PairArtifact{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	hash := sha256.Sum256([]byte(token))

	ticketJSON, err := json.Marshal(info)
	if err != nil {
		return PairArtifact{}, err
	}
	ticket := base64.RawURLEncoding.EncodeToString(ticketJSON)

	m.mu.Lock()
	now := m.now()
	expiresAt := now.Add(ttl)
	m.pruneExpiredLocked(now)
	m.tokens = append(m.tokens, &pairingTokenRecord{
		hash:      hash,
		roleHint:  role,
		label:     strings.TrimSpace(opts.Label),
		expiresAt: expiresAt,
	})
	m.mu.Unlock()

	return PairArtifact{
		Provider:  string(BackendIroh),
		Token:     token,
		Ticket:    ticket,
		URL:       "iroh://" + info.EndpointID,
		RoleHint:  role,
		ExpiresAt: expiresAt,
	}, nil
}

// Redeem verifies token in constant time, atomically consumes it (single-use),
// and registers peerEndpointID in the AuthorizedPeers table.
func (m *PairingManager) Redeem(token, peerEndpointID string) (AuthorizedPeer, error) {
	tok := strings.TrimSpace(token)
	peerID := strings.TrimSpace(peerEndpointID)
	if tok == "" || peerID == "" {
		return AuthorizedPeer{}, errors.New("token and peer endpoint ID are required")
	}
	candidateHash := sha256.Sum256([]byte(tok))

	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now()
	var matched *pairingTokenRecord
	for _, rec := range m.tokens {
		if subtle.ConstantTimeCompare(rec.hash[:], candidateHash[:]) == 1 {
			matched = rec
		}
	}
	if matched == nil {
		return AuthorizedPeer{}, errors.New("invalid pairing token")
	}
	if matched.used {
		return AuthorizedPeer{}, errors.New("pairing token has already been used")
	}
	if now.After(matched.expiresAt) {
		return AuthorizedPeer{}, errors.New("pairing token has expired")
	}

	matched.used = true
	delete(m.revoked, peerID)
	peer := AuthorizedPeer{
		EndpointID: peerID,
		RoleHint:   matched.roleHint,
		Label:      matched.label,
		PairedAt:   now,
	}
	m.authorized[peerID] = peer
	return peer, nil
}

// IsAuthorized performs a fail-closed authorization check for peerEndpointID.
func (m *PairingManager) IsAuthorized(peerEndpointID string) (AuthorizedPeer, bool) {
	peerID := strings.TrimSpace(peerEndpointID)
	if peerID == "" {
		return AuthorizedPeer{}, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if _, isRevoked := m.revoked[peerID]; isRevoked {
		return AuthorizedPeer{}, false
	}
	peer, ok := m.authorized[peerID]
	return peer, ok
}

// Revoke removes peerEndpointID from AuthorizedPeers and records its revocation timestamp.
func (m *PairingManager) Revoke(peerEndpointID string) bool {
	peerID := strings.TrimSpace(peerEndpointID)
	if peerID == "" {
		return false
	}
	m.mu.Lock()
	_, existed := m.authorized[peerID]
	delete(m.authorized, peerID)
	m.revoked[peerID] = m.now()
	m.mu.Unlock()
	return existed
}

func (m *PairingManager) pruneExpiredLocked(now time.Time) {
	kept := m.tokens[:0]
	for _, rec := range m.tokens {
		if !rec.used && !now.After(rec.expiresAt) {
			kept = append(kept, rec)
		}
	}
	m.tokens = kept
}

// IrohBackend implements the P2P QUIC Iroh transport backend over an IrohDriver.
type IrohBackend struct {
	mu      sync.RWMutex
	driver  IrohDriver
	pairing *PairingManager
	bridge  *LoopbackBridge
	info    IrohEndpointInfo
	status  Status
}

// NewIrohBackend creates an IrohBackend with the provided driver (or LoopbackIrohDriver if nil).
func NewIrohBackend(driver IrohDriver) *IrohBackend {
	if driver == nil {
		driver = NewLoopbackIrohDriver()
	}
	return &IrohBackend{
		driver:  driver,
		pairing: NewPairingManager(),
		status:  Status{Kind: StatusOff, RelayKind: PublicAddressKindRelay},
	}
}

// Kind implements Backend.
func (b *IrohBackend) Kind() BackendKind { return BackendIroh }

// Pairing returns the backend's PairingManager.
func (b *IrohBackend) Pairing() *PairingManager { return b.pairing }

// Start validates lane policy (blocking public n0 relays and pkarr in Secure Micro),
// starts the IrohDriver, and publishes the endpoint status.
func (b *IrohBackend) Start(ctx context.Context, cfg BackendConfig, bridge *LoopbackBridge) error {
	policy := cfg.EffectivePolicy()
	if err := policy.ValidateBackend(BackendIroh, cfg); err != nil {
		return err
	}
	if err := ValidateRemoteAuth(cfg.AuthEnabled, cfg.HasOwner); err != nil {
		return err
	}
	if bridge == nil {
		return ErrBridgeRequired
	}

	relayMode := cfg.RelayMode
	if relayMode == "" {
		relayMode = RelayModeDefault
	}
	discovery := cfg.Discovery
	if discovery == "" {
		if policy.AllowPublicRelays {
			discovery = DiscoveryPkarr
		} else {
			discovery = DiscoveryNone
		}
	}

	b.mu.Lock()
	b.bridge = bridge
	b.status = Status{Kind: StatusConnecting, RelayKind: PublicAddressKindRelay}
	driver := b.driver
	b.mu.Unlock()

	info, err := driver.Start(ctx, IrohDriverConfig{
		RelayMode: relayMode,
		RelayURLs: cfg.RelayURLs,
		Discovery: discovery,
		ALPNs:     []string{ALPNIrohHTTP, ALPNIrohPair, ALPNIrohSync},
	})
	if err != nil {
		b.mu.Lock()
		b.status = Status{
			Kind:      StatusOffline,
			RelayKind: PublicAddressKindRelay,
			Problem:   err.Error(),
		}
		b.mu.Unlock()
		return err
	}

	b.mu.Lock()
	b.info = info
	b.status = Status{
		Kind:      StatusOnline,
		PublicURL: "iroh://" + info.EndpointID,
		RelayKind: PublicAddressKindRelay,
	}
	b.mu.Unlock()
	return nil
}

// Stop stops the underlying IrohDriver and transitions to StatusOff.
func (b *IrohBackend) Stop(ctx context.Context) error {
	b.mu.Lock()
	driver := b.driver
	b.status = Status{Kind: StatusOff, RelayKind: PublicAddressKindRelay}
	b.mu.Unlock()
	return driver.Stop(ctx)
}

// Status returns the current Iroh backend status.
func (b *IrohBackend) Status() Status {
	b.mu.RLock()
	defer b.mu.RUnlock()
	st := b.status
	st.AllowedHosts = append([]string(nil), st.AllowedHosts...)
	return st
}

// Pair mints a single-use 256-bit pairing token and EndpointTicket.
func (b *IrohBackend) Pair(_ context.Context, opts PairOptions) (PairArtifact, error) {
	b.mu.RLock()
	online := b.status.Kind == StatusOnline
	info := b.info
	b.mu.RUnlock()

	if !online {
		return PairArtifact{}, errors.New("iroh backend is not online")
	}
	return b.pairing.Mint(opts, info)
}

// CompletePair redeems a single-use pairing token on ALPN pig-roam/pair/1 and
// authorizes peerEndpointID.
func (b *IrohBackend) CompletePair(token, peerEndpointID string) (AuthorizedPeer, error) {
	b.mu.RLock()
	online := b.status.Kind == StatusOnline
	b.mu.RUnlock()

	if !online {
		return AuthorizedPeer{}, errors.New("iroh backend is not online")
	}
	return b.pairing.Redeem(token, peerEndpointID)
}

// HandleHTTPStream authorizes peerEndpointID fail-closed and forwards the HTTP request
// over ALPN pig-roam/http/1 into the LoopbackBridge.
func (b *IrohBackend) HandleHTTPStream(w http.ResponseWriter, r *http.Request, peerEndpointID string) {
	b.mu.RLock()
	online := b.status.Kind == StatusOnline
	bridge := b.bridge
	origin := b.status.PublicURL
	b.mu.RUnlock()

	if !online || bridge == nil {
		http.Error(w, "iroh backend is not online", http.StatusServiceUnavailable)
		return
	}
	peer, ok := b.pairing.IsAuthorized(peerEndpointID)
	if !ok {
		http.Error(w, "unauthorized iroh peer", http.StatusForbidden)
		return
	}
	bridge.Forward(w, r, VerifiedIdentity{
		Provider: string(BackendIroh),
		Subject:  peer.EndpointID,
		RoleHint: peer.RoleHint,
		Origin:   origin,
	})
}

// Revoke immediately revokes subject's peer authorization and closes all active
// connections/streams belonging to subject via IrohDriver.ClosePeer.
func (b *IrohBackend) Revoke(_ context.Context, subject string) error {
	sub := strings.TrimSpace(subject)
	if sub == "" {
		return errors.New("subject must not be empty")
	}
	b.pairing.Revoke(sub)
	b.mu.RLock()
	driver := b.driver
	b.mu.RUnlock()
	if err := driver.ClosePeer(sub); err != nil {
		return fmt.Errorf("close iroh peer %q: %w", sub, err)
	}
	return nil
}
