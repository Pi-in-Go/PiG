package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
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

type managedTransportBackend struct {
	kind    transport.BackendKind
	cfg     transport.BackendConfig
	backend transport.Backend
	started bool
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
	TTLSeconds int64  `json:"ttlSeconds"`
	Label      string `json:"label"`
	Backend    string `json:"backend"`
}

type v2PairResponse struct {
	Backend   transport.BackendKind `json:"backend,omitempty"`
	Provider  string                `json:"provider,omitempty"`
	Token     string                `json:"token,omitempty"`
	Ticket    string                `json:"ticket,omitempty"`
	Role      string                `json:"role"`
	URL       string                `json:"url"`
	ExpiresAt string                `json:"expiresAt,omitempty"`
	Lane      transport.Lane        `json:"lane"`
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
	authEnabled, hasOwner := s.transportAuthState()
	kState := kerneltransport.State{
		Lane:            kerneltransport.LaneID(lane),
		PolicyLocked:    policy.Locked,
		AllowedBackends: allowed,
		AuthEnabled:     authEnabled,
		HasOwner:        hasOwner,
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
		kinds := make(map[string]bool, len(policy.AllowedBackends))
		if len(relayPolicy.AllowedKinds) == 0 {
			for k, enabled := range policy.AllowedBackends {
				if enabled {
					kinds[string(k)] = true
				}
			}
		} else {
			for k, enabled := range relayPolicy.AllowedKinds {
				kind := strings.ToLower(strings.TrimSpace(k))
				if enabled && policy.AllowedBackends[transport.BackendKind(kind)] {
					kinds[kind] = true
				}
			}
		}
		if !policy.AllowPortal {
			delete(kinds, string(transport.BackendPortal))
		}
		relayPolicy.AllowedKinds = kinds
		relayPolicy.DenyAll = relayPolicy.DenyAll || len(kinds) == 0
	}

	s.lane = lane
	s.transportPolicy = policy
	s.transportBridge = bridge
	s.transportKernel = kState
	s.platformRegistries = platform.NewRegistries(platform.Config{
		RelayPolicy: relayPolicy,
		NowMs:       func() int64 { return time.Now().UnixMilli() },
	})
	s.v2WebUI = webui.NewHandler()

	managed := make([]*managedTransportBackend, 0, len(cfg.TransportSpecs))
	for _, spec := range cfg.TransportSpecs {
		kind := spec.Kind
		if kind == "" && spec.Backend != nil {
			kind = spec.Backend.Kind()
		}
		if kind == "" {
			return errors.New("transport backend spec requires a kind")
		}
		if spec.Backend != nil && spec.Backend.Kind() != kind {
			return fmt.Errorf("transport backend spec kind %q does not match backend kind %q", kind, spec.Backend.Kind())
		}
		bcfg := cloneBackendConfig(spec.Config)
		if bcfg.Lane == "" {
			bcfg.Lane = lane
		}
		if err := s.ValidateTransportBackend(kind, bcfg); err != nil {
			return fmt.Errorf("transport backend %q rejected by lane %q: %w", kind, lane, err)
		}
		backend := spec.Backend
		if backend == nil {
			var err error
			backend, err = newBuiltInTransportBackend(kind)
			if err != nil {
				return err
			}
		}
		managed = append(managed, &managedTransportBackend{
			kind:    kind,
			cfg:     bcfg,
			backend: backend,
		})
		backends = append(backends, backend)
	}
	s.managedTransports = managed
	s.transportBackends = backends
	return nil
}

func cloneBackendConfig(cfg transport.BackendConfig) transport.BackendConfig {
	out := cfg
	if cfg.Policy != nil {
		p := *cfg.Policy
		out.Policy = &p
	}
	out.Hosts = slices.Clone(cfg.Hosts)
	out.TrustedProxyCIDRs = slices.Clone(cfg.TrustedProxyCIDRs)
	out.RelayURLs = slices.Clone(cfg.RelayURLs)
	return out
}

func newBuiltInTransportBackend(kind transport.BackendKind) (transport.Backend, error) {
	switch kind {
	case transport.BackendLAN:
		return transport.NewLANBackend(), nil
	case transport.BackendProxy:
		return transport.NewProxyBackend(), nil
	case transport.BackendTSNet:
		return transport.NewTailscaleBackend(nil), nil
	default:
		return nil, fmt.Errorf("transport backend %q requires an explicit TransportBackendSpec.Backend provider", kind)
	}
}

func (s *Server) transportAuthState() (authEnabled bool, hasOwner bool) {
	if s == nil {
		return false, false
	}
	if s.cfg.Runtime != nil {
		if w := s.cfg.Runtime.ThingsWorld(); w != nil {
			ownerID := strings.TrimSpace(w.MachineOwner())
			hasOwner = ownerID != "" && w.IsOwner(ownerID)
		}
	}
	return s.signInWorks(), hasOwner
}

func (s *Server) startTransportBackends(ctx context.Context) error {
	if len(s.managedTransports) == 0 {
		return nil
	}
	s.transportOpMu.Lock()
	defer s.transportOpMu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	rollback := func(cause error) error {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return errors.Join(cause, s.stopStartedTransportsLocked(stopCtx))
	}

	authEnabled, hasOwner := s.transportAuthState()
	listenPort := s.currentListenPort()
	policy := s.transportPolicy

	for _, m := range s.managedTransports {
		if m.started {
			continue
		}
		if err := ctx.Err(); err != nil {
			return rollback(err)
		}
		bcfg := cloneBackendConfig(m.cfg)
		bcfg.Lane = s.lane
		p := policy
		bcfg.Policy = &p
		bcfg.Locked = policy.Locked || m.cfg.Locked
		bcfg.AuthEnabled = authEnabled
		bcfg.HasOwner = hasOwner
		if bcfg.ListenPort == 0 && listenPort > 0 {
			bcfg.ListenPort = listenPort
		}
		if err := m.backend.Start(ctx, bcfg, s.transportBridge); err != nil {
			return rollback(fmt.Errorf("start transport backend %q: %w", m.kind, err))
		}
		m.started = true
		if err := ctx.Err(); err != nil {
			return rollback(err)
		}
	}
	s.syncTransportBridgeHostsLocked()
	return nil
}

func (s *Server) stopTransportBackends(ctx context.Context) error {
	if len(s.managedTransports) == 0 {
		return nil
	}
	s.transportOpMu.Lock()
	defer s.transportOpMu.Unlock()
	return s.stopStartedTransportsLocked(ctx)
}

func (s *Server) stopStartedTransportsLocked(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	var errs []error
	for i := len(s.managedTransports) - 1; i >= 0; i-- {
		m := s.managedTransports[i]
		if !m.started {
			continue
		}
		m.started = false
		if err := m.backend.Stop(ctx); err != nil {
			errs = append(errs, fmt.Errorf("stop transport backend %q: %w", m.kind, err))
		}
	}
	s.syncTransportBridgeHostsLocked()
	return errors.Join(errs...)
}

func (s *Server) syncTransportBridgeHostsLocked() {
	if s.transportBridge == nil {
		return
	}
	var hosts []string
	seen := make(map[string]struct{})
	for _, b := range s.transportBackends {
		if b == nil {
			continue
		}
		st := b.Status()
		if st.Kind != transport.StatusOnline {
			continue
		}
		for _, h := range st.AllowedHosts {
			norm := strings.ToLower(strings.TrimSpace(h))
			if norm == "" {
				continue
			}
			if _, ok := seen[norm]; !ok {
				seen[norm] = struct{}{}
				hosts = append(hosts, norm)
			}
		}
	}
	s.transportBridge.SetAllowedHosts(hosts)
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

	authEnabled, hasOwner := s.transportAuthState()

	s.transportKernelMu.Lock()
	defer s.transportKernelMu.Unlock()

	st := s.transportKernel
	st.AuthEnabled = authEnabled
	st.HasOwner = hasOwner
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

// PairingManager returns the PairingManager of the configured Iroh transport backend,
// or nil when no Iroh backend is configured.
func (s *Server) PairingManager() *transport.PairingManager {
	if s == nil {
		return nil
	}
	for _, b := range s.transportBackends {
		if iroh, ok := b.(*transport.IrohBackend); ok {
			return iroh.Pairing()
		}
	}
	return nil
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
	return s.resolveExternalOrigin(port)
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

var pairBackendOrder = []transport.BackendKind{
	transport.BackendIroh,
	transport.BackendTSNet,
	transport.BackendPortal,
	transport.BackendLAN,
	transport.BackendProxy,
}

func pairBackendPriority(kind transport.BackendKind) int {
	if idx := slices.Index(pairBackendOrder, kind); idx >= 0 {
		return idx
	}
	return len(pairBackendOrder)
}

func (s *Server) selectPairingBackend(requested transport.BackendKind) (transport.Backend, int, string) {
	var best transport.Backend
	bestPrio := len(pairBackendOrder) + 1
	var inactive []string
	for _, b := range s.transportBackends {
		if b == nil {
			continue
		}
		kind := b.Kind()
		if requested != "" && kind != requested {
			continue
		}
		if !s.transportPolicy.AllowedBackends[kind] {
			continue
		}
		st := b.Status()
		if st.Kind != transport.StatusOnline {
			entry := fmt.Sprintf("%s: %s", kind, st.Kind)
			if st.Problem != "" {
				entry += " (" + st.Problem + ")"
			}
			inactive = append(inactive, entry)
			continue
		}
		if prio := pairBackendPriority(kind); best == nil || prio < bestPrio {
			best, bestPrio = b, prio
		}
	}
	if best != nil {
		return best, 0, ""
	}
	if len(inactive) > 0 {
		return nil, http.StatusServiceUnavailable, fmt.Sprintf("transport backend not online for pairing (%s)", strings.Join(inactive, ", "))
	}
	if requested != "" {
		return nil, http.StatusServiceUnavailable, fmt.Sprintf("transport backend %q is not configured on this server", requested)
	}
	return nil, http.StatusServiceUnavailable, "no transport backend is configured; configure and start a pairing-capable transport backend"
}

func pairErrorHTTPStatus(err error, selected transport.Backend) int {
	switch {
	case errors.Is(err, transport.ErrPairingUnsupported), errors.Is(err, errors.ErrUnsupported):
		return http.StatusNotImplemented
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded),
		selected.Status().Kind != transport.StatusOnline:
		return http.StatusServiceUnavailable
	default:
		return http.StatusBadRequest
	}
}

func (s *Server) handleV2TransportPair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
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

	requestedBackend := transport.BackendKind(strings.ToLower(strings.TrimSpace(req.Backend)))
	if requestedBackend != "" && !s.transportPolicy.AllowedBackends[requestedBackend] {
		writeJSONError(w, http.StatusForbidden, fmt.Sprintf("lane %q forbids transport backend %q", s.lane, requestedBackend))
		return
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

	const maxPairingTTLSeconds = int64(transport.MaxPairingTTL / time.Second)
	if req.TTLSeconds < 0 {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("ttlSeconds must be between 1 and %d", maxPairingTTLSeconds))
		return
	}
	if req.TTLSeconds > maxPairingTTLSeconds {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("ttlSeconds %d exceeds maximum pairing TTL of %d seconds", req.TTLSeconds, maxPairingTTLSeconds))
		return
	}
	ttl := transport.MaxPairingTTL
	if req.TTLSeconds > 0 {
		ttl = time.Duration(req.TTLSeconds) * time.Second
	}

	selected, statusCode, msg := s.selectPairingBackend(requestedBackend)
	if selected == nil {
		writeJSONError(w, statusCode, msg)
		return
	}

	artifact, err := selected.Pair(r.Context(), transport.PairOptions{
		RoleHint: role,
		TTL:      ttl,
		Label:    strings.TrimSpace(req.Label),
	})
	if err != nil {
		writeJSONError(w, pairErrorHTTPStatus(err, selected), fmt.Sprintf("transport backend %q pairing failed: %v", selected.Kind(), err))
		return
	}
	if strings.TrimSpace(artifact.Token) == "" && strings.TrimSpace(artifact.Ticket) == "" && strings.TrimSpace(artifact.URL) == "" {
		writeJSONError(w, http.StatusNotImplemented, fmt.Sprintf("transport backend %q does not support pairing", selected.Kind()))
		return
	}

	var expiresAt string
	if !artifact.ExpiresAt.IsZero() {
		expiresAt = artifact.ExpiresAt.UTC().Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, v2PairResponse{
		Backend:   selected.Kind(),
		Provider:  cmp.Or(strings.TrimSpace(artifact.Provider), string(selected.Kind())),
		Token:     artifact.Token,
		Ticket:    artifact.Ticket,
		Role:      cmp.Or(strings.TrimSpace(artifact.RoleHint), role),
		URL:       artifact.URL,
		ExpiresAt: expiresAt,
		Lane:      s.lane,
	})
}
