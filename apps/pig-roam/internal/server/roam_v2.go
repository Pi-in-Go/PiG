package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/platform"
	kerneltransport "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/transport"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/webui"
)

// TransportBackendSpec pairs a transport backend kind with its configuration
// and optional live Backend instance for policy validation and wiring.
type TransportBackendSpec struct {
	Kind    transport.BackendKind
	Config  transport.BackendConfig
	Backend transport.Backend
}

type v2LanePolicyJSON struct {
	Lane                       transport.Lane            `json:"lane"`
	Locked                     bool                      `json:"locked"`
	AllowedBackends            map[string]bool           `json:"allowedBackends"`
	AllowPublicRelays          bool                      `json:"allowPublicRelays"`
	AllowPortal                bool                      `json:"allowPortal"`
	AllowTrustedLAN            bool                      `json:"allowTrustedLAN"`
	RequireHeadscaleControlURL bool                      `json:"requireHeadscaleControlURL"`
	AllowedIrohRelayModes      []transport.RelayMode     `json:"allowedIrohRelayModes"`
	AllowedIrohDiscovery       []transport.DiscoveryMode `json:"allowedIrohDiscovery"`
}

type v2BackendStatusJSON struct {
	Kind         transport.BackendKind `json:"kind"`
	Status       transport.StatusKind  `json:"status"`
	PublicURL    string                `json:"publicUrl,omitempty"`
	RelayKind    string                `json:"relayKind,omitempty"`
	AllowedHosts []string              `json:"allowedHosts,omitempty"`
	Problem      string                `json:"problem,omitempty"`
}

type v2TransportStatusResponse struct {
	Lane               transport.Lane            `json:"lane"`
	LanePolicy         v2LanePolicyJSON          `json:"lanePolicy"`
	Rank               []string                  `json:"rank"`
	PublicBase         transport.PublicBase      `json:"publicBase"`
	PublicAddresses    []transport.PublicAddress `json:"publicAddresses"`
	Backends           []v2BackendStatusJSON     `json:"backends"`
	PlatformRegistries platform.Summary          `json:"platformRegistries"`
}

type v2PlatformRegistriesResponse struct {
	Lane              transport.Lane             `json:"lane"`
	PolicyLocked      bool                       `json:"policyLocked"`
	PublicBase        transport.PublicBase       `json:"publicBase"`
	PublicAddresses   []transport.PublicAddress  `json:"publicAddresses"`
	Relays            []platform.Relay           `json:"relays"`
	RolePersons       []platform.RolePerson      `json:"rolePersons"`
	RelayedIdentities []platform.RelayedIdentity `json:"relayedIdentities"`
}

type v2PairRequest struct {
	Role       string `json:"role"`
	TTLSeconds int    `json:"ttlSeconds"`
	Label      string `json:"label"`
	Backend    string `json:"backend"`
}

type v2PairResponse struct {
	TokenID   string         `json:"tokenId"`
	Token     string         `json:"token"`
	Ticket    string         `json:"ticket"`
	Role      string         `json:"role"`
	URL       string         `json:"url"`
	ExpiresAt string         `json:"expiresAt"`
	Lane      transport.Lane `json:"lane"`
}

func (s *Server) initV2Transport(cfg Config) error {
	lane, err := transport.ParseLane(string(cfg.Lane))
	if err != nil {
		return err
	}
	policy := transport.DefaultLanePolicy(lane)

	bridge := cfg.TransportBridge
	if bridge == nil {
		bridge, err = transport.NewLoopbackBridge(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s.Handler().ServeHTTP(w, r)
		}))
		if err != nil {
			return fmt.Errorf("init loopback bridge: %w", err)
		}
	}

	allowed := make(map[kerneltransport.BackendKind]bool, len(policy.AllowedBackends))
	for k, v := range policy.AllowedBackends {
		allowed[kerneltransport.BackendKind(k)] = v
	}
	authEnabled := s.signInWorks()
	kState := kerneltransport.State{
		Lane:            kerneltransport.LaneID(lane),
		PolicyLocked:    policy.Locked,
		AllowedBackends: allowed,
		AuthEnabled:     authEnabled,
		HasOwner:        authEnabled,
		ActiveBackends:  make(map[kerneltransport.BackendKind]kerneltransport.BackendConfig),
		PairingTokens:   make(map[string]kerneltransport.PairingToken),
		AuthorizedPeers: make(map[string]kerneltransport.AuthorizedPeer),
	}

	backends := make([]transport.Backend, 0, 1+len(cfg.TransportBackends)+len(cfg.TransportSpecs))
	if cfg.Transport != nil {
		backends = append(backends, cfg.Transport)
	}
	for _, b := range cfg.TransportBackends {
		if b != nil {
			backends = append(backends, b)
		}
	}

	relayPolicy := cfg.PlatformRelayPolicy
	if policy.Locked {
		relayPolicy.PolicyLocked = true
		laneAllowedKinds := make(map[string]bool, len(policy.AllowedBackends))
		for k, v := range policy.AllowedBackends {
			if !v {
				continue
			}
			if k == transport.BackendPortal && !policy.AllowPortal {
				continue
			}
			norm := strings.ToLower(strings.TrimSpace(string(k)))
			if norm != "" {
				laneAllowedKinds[norm] = true
			}
		}
		if len(relayPolicy.AllowedKinds) == 0 {
			if len(laneAllowedKinds) == 0 {
				relayPolicy.DenyAll = true
				relayPolicy.AllowedKinds = nil
			} else {
				relayPolicy.AllowedKinds = laneAllowedKinds
			}
		} else {
			intersected := make(map[string]bool, len(relayPolicy.AllowedKinds))
			for k, v := range relayPolicy.AllowedKinds {
				if !v {
					continue
				}
				norm := strings.ToLower(strings.TrimSpace(k))
				if norm != "" && laneAllowedKinds[norm] {
					intersected[norm] = true
				}
			}
			if len(intersected) == 0 {
				relayPolicy.DenyAll = true
				relayPolicy.AllowedKinds = nil
			} else {
				relayPolicy.AllowedKinds = intersected
			}
		}
	}

	s.lane = lane
	s.transportPolicy = policy
	s.transportBridge = bridge
	s.transportKernel = kState
	s.platformRegistries = platform.NewRegistries(platform.Config{
		RelayPolicy: relayPolicy,
		NowMs:       func() int64 { return time.Now().UnixMilli() },
	})
	s.pairingManager = transport.NewPairingManager()
	s.v2WebUI = webui.NewHandler()

	for _, spec := range cfg.TransportSpecs {
		bcfg := spec.Config
		if bcfg.Lane == "" {
			bcfg.Lane = lane
		}
		if err := s.ValidateTransportBackend(spec.Kind, bcfg); err != nil {
			return fmt.Errorf("transport backend %q rejected by lane %q: %w", spec.Kind, lane, err)
		}
		if spec.Backend != nil {
			backends = append(backends, spec.Backend)
		}
	}
	s.transportBackends = backends
	return nil
}

// ValidateTransportBackend validates and records a transport backend configuration
// against the active LanePolicy and internal/kernel/transport policy locks.
func (s *Server) ValidateTransportBackend(kind transport.BackendKind, cfg transport.BackendConfig) error {
	if cfg.Lane == "" {
		cfg.Lane = s.lane
	}
	if err := s.transportPolicy.ValidateBackend(kind, cfg); err != nil {
		return err
	}

	kcfg := kerneltransport.BackendConfig{
		Kind:          kerneltransport.BackendKind(kind),
		NonLoopback:   !transport.IsLoopbackHost(cfg.BindHost) && strings.TrimSpace(cfg.BindHost) != "",
		TrustedLAN:    cfg.TrustedLAN,
		ControlURL:    cfg.ControlURL,
		RelayMode:     kerneltransport.RelayMode(cfg.RelayMode),
		RelayURLs:     append([]string(nil), cfg.RelayURLs...),
		DiscoveryMode: kerneltransport.DiscoveryMode(cfg.Discovery),
	}

	s.transportKernelMu.Lock()
	defer s.transportKernelMu.Unlock()

	st := s.transportKernel
	if cfg.AuthEnabled {
		st.AuthEnabled = true
	}
	if cfg.HasOwner {
		st.HasOwner = true
	}
	next, _, kerr := kerneltransport.Step(st, kerneltransport.Input{
		Kind:    kerneltransport.InputConfigureBackend,
		Backend: kcfg,
	}, kerneltransport.Env{NowMs: time.Now().UnixMilli()})
	if kerr != nil {
		return kerr
	}
	s.transportKernel = next
	return nil
}

// PairingManager returns the server's transport.PairingManager for pairing token lifecycle operations.
func (s *Server) PairingManager() *transport.PairingManager {
	return s.pairingManager
}

// PlatformRegistries returns the server's product-neutral platform plugin registries
// (Relays, RolePersons, RelayedIdentities) for in-process plugins and embedded hosts.
func (s *Server) PlatformRegistries() *platform.Registries {
	if s == nil {
		return nil
	}
	return s.platformRegistries
}

// ExternalOrigin resolves the server's advertised origin for owner-link and invite URLs.
// Priority:
//  1. Explicit Config.PublicURL or PIG_ROAM_PUBLIC_URL
//  2. Highest-ranked online transport backend origin
//  3. transport.ResolveLANOrigin when Host is wildcard (0.0.0.0 / ::) or non-loopback
//  4. Loopback http://<host>:<port> for local-only runs
func (s *Server) ExternalOrigin(port int) string {
	if s == nil {
		return fmt.Sprintf("http://127.0.0.1:%d", port)
	}
	configured := strings.TrimSpace(s.cfg.PublicURL)
	if configured == "" {
		configured = strings.TrimSpace(os.Getenv("PIG_ROAM_PUBLIC_URL"))
	}
	if base, _, ok := parsePublicBaseURL(configured); ok {
		return base
	}

	if pub := s.collectPublicAddresses(port); len(pub) > 0 {
		resolved := transport.ResolvePublicAddresses(pub)
		if resolved.Base != "" {
			return resolved.Base
		}
	}

	host := strings.TrimSpace(s.cfg.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	if !isLoopbackHost(host) {
		if origin, err := transport.ResolveLANOrigin(host, port, "http", s.cfg.DiscoverLANIP); err == nil && origin != "" {
			return origin
		}
		if host == "0.0.0.0" || host == "::" {
			host = "127.0.0.1"
		}
	}
	if port > 0 {
		return "http://" + net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port))
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil && ip.To4() == nil {
		return "http://[" + ip.String() + "]"
	}
	return "http://" + host
}

func (s *Server) currentListenPort() int {
	if s == nil {
		return 0
	}
	if p := int(s.listenPort.Load()); p > 0 {
		return p
	}
	return s.cfg.Port
}

func (s *Server) collectPublicAddresses(port int) []transport.PublicAddress {
	var addrs []transport.PublicAddress

	for _, b := range s.transportBackends {
		if b == nil {
			continue
		}
		st := b.Status()
		if st.Kind != transport.StatusOnline || strings.TrimSpace(st.PublicURL) == "" {
			continue
		}
		relayKind := strings.ToLower(strings.TrimSpace(st.RelayKind))
		if relayKind != transport.PublicAddressKindRelay && relayKind != transport.PublicAddressKindHost {
			switch b.Kind() {
			case transport.BackendTSNet, transport.BackendIroh, transport.BackendPortal:
				relayKind = transport.PublicAddressKindRelay
			default:
				relayKind = transport.PublicAddressKindHost
			}
		}
		addrs = append(addrs, transport.PublicAddress{
			Kind:   relayKind,
			Origin: st.PublicURL,
			Source: string(b.Kind()),
		})
	}

	configured := strings.TrimSpace(s.cfg.PublicURL)
	if configured == "" {
		configured = strings.TrimSpace(os.Getenv("PIG_ROAM_PUBLIC_URL"))
	}
	if base, _, ok := parsePublicBaseURL(configured); ok {
		addrs = append(addrs, transport.PublicAddress{
			Kind:   transport.PublicAddressKindHost,
			Origin: base,
			Source: "public-url",
		})
	}

	hasHost := false
	for _, a := range addrs {
		if a.Kind == transport.PublicAddressKindHost {
			hasHost = true
			break
		}
	}
	if !hasHost {
		host := strings.TrimSpace(s.cfg.Host)
		if host != "" && !isLoopbackHost(host) {
			if origin, err := transport.ResolveLANOrigin(host, port, "http", s.cfg.DiscoverLANIP); err == nil && origin != "" {
				addrs = append(addrs, transport.PublicAddress{
					Kind:   transport.PublicAddressKindHost,
					Origin: origin,
					Source: "lan",
				})
			}
		}
	}

	// Order addresses in canonical rank order: ["relay", "host"].
	ranked := make([]transport.PublicAddress, 0, len(addrs))
	for _, kind := range transport.PublicAddressRank {
		for _, a := range addrs {
			if a.Kind == kind {
				ranked = append(ranked, a)
			}
		}
	}
	return ranked
}

func lanePolicyToJSON(p transport.LanePolicy) v2LanePolicyJSON {
	allowed := make(map[string]bool, len(p.AllowedBackends))
	for k, v := range p.AllowedBackends {
		allowed[string(k)] = v
	}
	return v2LanePolicyJSON{
		Lane:                       p.Lane,
		Locked:                     p.Locked,
		AllowedBackends:            allowed,
		AllowPublicRelays:          p.AllowPublicRelays,
		AllowPortal:                p.AllowPortal,
		AllowTrustedLAN:            p.AllowTrustedLAN,
		RequireHeadscaleControlURL: p.RequireHeadscaleControlURL,
		AllowedIrohRelayModes:      append([]transport.RelayMode(nil), p.AllowedIrohRelayModes...),
		AllowedIrohDiscovery:       append([]transport.DiscoveryMode(nil), p.AllowedIrohDiscovery...),
	}
}

func (s *Server) handleV2WebUI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.v2WebUI == nil {
		http.NotFound(w, r)
		return
	}
	http.StripPrefix("/_v2", s.v2WebUI).ServeHTTP(w, r)
}

func (s *Server) handleV2TransportStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	port := s.currentListenPort()
	addrs := s.collectPublicAddresses(port)
	pubBase := transport.ResolvePublicAddresses(addrs)

	backends := make([]v2BackendStatusJSON, 0, len(s.transportBackends))
	for _, b := range s.transportBackends {
		if b == nil {
			continue
		}
		st := b.Status()
		backends = append(backends, v2BackendStatusJSON{
			Kind:         b.Kind(),
			Status:       st.Kind,
			PublicURL:    st.PublicURL,
			RelayKind:    st.RelayKind,
			AllowedHosts: st.AllowedHosts,
			Problem:      st.Problem,
		})
	}

	writeJSON(w, http.StatusOK, v2TransportStatusResponse{
		Lane:               s.lane,
		LanePolicy:         lanePolicyToJSON(s.transportPolicy),
		Rank:               append([]string(nil), transport.PublicAddressRank...),
		PublicBase:         pubBase,
		PublicAddresses:    addrs,
		Backends:           backends,
		PlatformRegistries: s.platformRegistries.Summary(),
	})
}

func (s *Server) handleV2PlatformRegistries(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	addrs := s.collectPublicAddresses(s.currentListenPort())
	if addrs == nil {
		addrs = []transport.PublicAddress{}
	}
	pubBase := transport.ResolvePublicAddresses(addrs)
	snap := s.platformRegistries.Snapshot()

	writeJSON(w, http.StatusOK, v2PlatformRegistriesResponse{
		Lane:              s.lane,
		PolicyLocked:      snap.PolicyLocked,
		PublicBase:        pubBase,
		PublicAddresses:   addrs,
		Relays:            snap.Relays,
		RolePersons:       snap.RolePersons,
		RelayedIdentities: snap.RelayedIdentities,
	})
}

func (s *Server) handleV2TransportPair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.pairingManager == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "transport pairing manager not initialized")
		return
	}

	var req v2PairRequest
	if r.Body != nil {
		dec := json.NewDecoder(io.LimitReader(r.Body, 16<<10))
		if err := decodeSingleJSON(dec, &req, true); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
	}

	if rawBackend := strings.ToLower(strings.TrimSpace(req.Backend)); rawBackend != "" {
		kind := transport.BackendKind(rawBackend)
		if !s.transportPolicy.AllowedBackends[kind] {
			writeJSONError(w, http.StatusForbidden, fmt.Sprintf("lane %q forbids transport backend %q", s.lane, kind))
			return
		}
	}

	role := strings.TrimSpace(req.Role)
	if role == "" {
		role = "viewer"
	}
	switch role {
	case "viewer", "editor", "admin", "owner-device", "peer":
	default:
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid pairing role %q", role))
		return
	}

	ttl := transport.MaxPairingTTL
	if req.TTLSeconds != 0 {
		ttl = time.Duration(req.TTLSeconds) * time.Second
	}

	origin := s.ExternalOrigin(s.currentListenPort())
	endpointID := strings.TrimPrefix(strings.TrimPrefix(origin, "https://"), "http://")
	if endpointID == "" {
		endpointID = "127.0.0.1"
	}

	var idRaw [16]byte
	if _, err := rand.Read(idRaw[:]); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to generate token id")
		return
	}
	tokenID := hex.EncodeToString(idRaw[:])

	// Validate TTL and token minting invariants through internal/kernel/transport first.
	s.transportKernelMu.Lock()
	_, _, kerr := kerneltransport.Step(s.transportKernel, kerneltransport.Input{
		Kind:     kerneltransport.InputMintPairingToken,
		TokenID:  tokenID,
		RawToken: "probe-validation",
		MaxRole:  role,
		TTLMs:    ttl.Milliseconds(),
	}, kerneltransport.Env{NowMs: time.Now().UnixMilli()})
	s.transportKernelMu.Unlock()
	if kerr != nil {
		if kerr.Code == "ERR_POLICY_LOCKED" {
			writeJSONError(w, http.StatusForbidden, kerr.Error())
			return
		}
		writeJSONError(w, http.StatusBadRequest, kerr.Error())
		return
	}

	artifact, err := s.pairingManager.Mint(transport.PairOptions{
		RoleHint: role,
		TTL:      ttl,
		Label:    strings.TrimSpace(req.Label),
	}, transport.IrohEndpointInfo{
		EndpointID: endpointID,
		RelayURLs:  []string{origin},
	})
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Commit the minted token hash to the transport kernel state.
	s.transportKernelMu.Lock()
	next, _, kerr := kerneltransport.Step(s.transportKernel, kerneltransport.Input{
		Kind:     kerneltransport.InputMintPairingToken,
		TokenID:  tokenID,
		RawToken: artifact.Token,
		MaxRole:  role,
		TTLMs:    ttl.Milliseconds(),
	}, kerneltransport.Env{NowMs: time.Now().UnixMilli()})
	if kerr == nil {
		s.transportKernel = next
	}
	s.transportKernelMu.Unlock()
	if kerr != nil {
		writeJSONError(w, http.StatusBadRequest, kerr.Error())
		return
	}

	writeJSON(w, http.StatusOK, v2PairResponse{
		TokenID:   tokenID,
		Token:     artifact.Token,
		Ticket:    artifact.Ticket,
		Role:      artifact.RoleHint,
		URL:       origin,
		ExpiresAt: artifact.ExpiresAt.UTC().Format(time.RFC3339),
		Lane:      s.lane,
	})
}
