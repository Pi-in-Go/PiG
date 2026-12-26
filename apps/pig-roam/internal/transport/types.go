package transport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// HostsMax is the upstream pi.public-address maximum number of configured hostnames.
const HostsMax = 32

// Public address kinds ranked ["relay", "host"].
const (
	PublicAddressKindRelay = "relay"
	PublicAddressKindHost  = "host"
)

// PublicAddressRank defines the canonical origin precedence: relay outranks host.
var PublicAddressRank = []string{PublicAddressKindRelay, PublicAddressKindHost}

// BackendKind identifies a pluggable transport driver.
type BackendKind string

const (
	BackendLAN    BackendKind = "lan"
	BackendProxy  BackendKind = "proxy"
	BackendTSNet  BackendKind = "tsnet"
	BackendIroh   BackendKind = "iroh"
	BackendPortal BackendKind = "portal"
)

// StatusKind is the canonical transport status state machine.
type StatusKind string

const (
	StatusOff        StatusKind = "off"
	StatusConnecting StatusKind = "connecting"
	StatusOnline     StatusKind = "online"
	StatusOffline    StatusKind = "offline"
)

// Lane identifies one of the four isolated PiG Roam deployment lanes.
type Lane string

const (
	LanePersonal    Lane = "personal"
	LaneMainstAI    Lane = "mainstai"
	LaneGameADE     Lane = "game-ade"
	LaneSecureMicro Lane = "secure-micro"
)

// RelayMode controls relay usage for P2P transports such as Iroh.
type RelayMode string

const (
	RelayModeDefault RelayMode = "default"
	RelayModeCustom  RelayMode = "custom"
	RelayModeNone    RelayMode = "none"
)

// DiscoveryMode controls peer discovery for P2P transports such as Iroh.
type DiscoveryMode string

const (
	DiscoveryPkarr DiscoveryMode = "pkarr"
	DiscoveryMDNS  DiscoveryMode = "mdns"
	DiscoveryNone  DiscoveryMode = "none"
)

// ParseLane validates and normalizes a lane string. Empty defaults to LanePersonal.
func ParseLane(raw string) (Lane, error) {
	switch Lane(strings.ToLower(strings.TrimSpace(raw))) {
	case "", LanePersonal:
		return LanePersonal, nil
	case LaneMainstAI:
		return LaneMainstAI, nil
	case LaneGameADE:
		return LaneGameADE, nil
	case LaneSecureMicro:
		return LaneSecureMicro, nil
	default:
		return "", fmt.Errorf("invalid lane %q (expected personal, mainstai, game-ade, or secure-micro)", raw)
	}
}

// Status describes the live state of a transport backend.
type Status struct {
	Kind         StatusKind
	PublicURL    string
	RelayKind    string   // "host" (lan/proxy) or "relay" (tsnet/iroh/portal)
	AllowedHosts []string // Contributed to Http registry (DNS-rebinding allowlist)
	Problem      string
}

// VerifiedIdentity is produced by a backend after validating cryptographic
// transport identity and the per-process RemoteMark secret.
type VerifiedIdentity struct {
	Provider string // e.g. "iroh", "tsnet", "portal", "proxy-oidc"
	Subject  string // e.g. Ed25519 EndpointId, Tailscale login, MainstAI user ID
	RoleHint string // "owner" | "peer" | "guest" | "joining"
	Origin   string // Public origin of the channel
}

// PairOptions configures minting a short-lived pairing artifact.
type PairOptions struct {
	RoleHint string
	TTL      time.Duration
	Label    string
}

// PairArtifact is a short-lived pairing payload returned by a backend.
type PairArtifact struct {
	Provider  string
	Token     string
	Ticket    string
	URL       string
	RoleHint  string
	ExpiresAt time.Time
}

// BackendConfig carries runtime and policy configuration for starting a backend.
type BackendConfig struct {
	Lane                Lane
	Policy              *LanePolicy
	Locked              bool
	AuthEnabled         bool
	HasOwner            bool
	BindHost            string
	ListenPort          int
	Hosts               []string
	TrustedProxyCIDRs   []string
	TLSRequired         bool
	TrustedLAN          bool
	MDNS                bool
	ControlURL          string
	TailscaleSocketPath string
	RelayMode           RelayMode
	RelayURLs           []string
	Discovery           DiscoveryMode
	GatewayURL          string
}

// Backend is a single pluggable transport driver.
type Backend interface {
	Kind() BackendKind
	Start(ctx context.Context, cfg BackendConfig, bridge *LoopbackBridge) error
	Stop(ctx context.Context) error
	Status() Status
	Pair(ctx context.Context, opts PairOptions) (PairArtifact, error)
	Revoke(ctx context.Context, subject string) error
}

// LanePolicy enforces per-lane zero-trust transport isolation and hard locks.
type LanePolicy struct {
	Lane                       Lane
	Locked                     bool
	AllowedBackends            map[BackendKind]bool
	AllowPublicRelays          bool
	AllowPortal                bool
	AllowTrustedLAN            bool
	RequireHeadscaleControlURL bool
	AllowedIrohRelayModes      []RelayMode
	AllowedIrohDiscovery       []DiscoveryMode
}

// DefaultLanePolicy returns the canonical zero-trust policy for lane.
func DefaultLanePolicy(lane Lane) LanePolicy {
	switch lane {
	case LaneSecureMicro:
		return LanePolicy{
			Lane:   LaneSecureMicro,
			Locked: true,
			AllowedBackends: map[BackendKind]bool{
				BackendLAN:    true,
				BackendProxy:  true,
				BackendTSNet:  true,
				BackendIroh:   true,
				BackendPortal: false,
			},
			AllowPublicRelays:          false,
			AllowPortal:                false,
			AllowTrustedLAN:            false,
			RequireHeadscaleControlURL: true,
			AllowedIrohRelayModes:      []RelayMode{RelayModeCustom, RelayModeNone},
			AllowedIrohDiscovery:       []DiscoveryMode{DiscoveryNone, DiscoveryMDNS},
		}
	case LaneMainstAI:
		return LanePolicy{
			Lane:   LaneMainstAI,
			Locked: false,
			AllowedBackends: map[BackendKind]bool{
				BackendLAN:    true,
				BackendProxy:  true,
				BackendTSNet:  true,
				BackendIroh:   true,
				BackendPortal: true,
			},
			AllowPublicRelays:          true,
			AllowPortal:                true,
			AllowTrustedLAN:            true,
			RequireHeadscaleControlURL: false,
			AllowedIrohRelayModes:      []RelayMode{RelayModeDefault, RelayModeCustom, RelayModeNone},
			AllowedIrohDiscovery:       []DiscoveryMode{DiscoveryPkarr, DiscoveryMDNS, DiscoveryNone},
		}
	case LaneGameADE:
		return LanePolicy{
			Lane:   LaneGameADE,
			Locked: false,
			AllowedBackends: map[BackendKind]bool{
				BackendLAN:    true,
				BackendProxy:  true,
				BackendTSNet:  true,
				BackendIroh:   true,
				BackendPortal: true,
			},
			AllowPublicRelays:          true,
			AllowPortal:                true,
			AllowTrustedLAN:            true,
			RequireHeadscaleControlURL: false,
			AllowedIrohRelayModes:      []RelayMode{RelayModeDefault, RelayModeCustom, RelayModeNone},
			AllowedIrohDiscovery:       []DiscoveryMode{DiscoveryPkarr, DiscoveryMDNS, DiscoveryNone},
		}
	default:
		return LanePolicy{
			Lane:   LanePersonal,
			Locked: false,
			AllowedBackends: map[BackendKind]bool{
				BackendLAN:    true,
				BackendProxy:  true,
				BackendTSNet:  true,
				BackendIroh:   true,
				BackendPortal: true,
			},
			AllowPublicRelays:          true,
			AllowPortal:                true,
			AllowTrustedLAN:            true,
			RequireHeadscaleControlURL: false,
			AllowedIrohRelayModes:      []RelayMode{RelayModeDefault, RelayModeCustom, RelayModeNone},
			AllowedIrohDiscovery:       []DiscoveryMode{DiscoveryPkarr, DiscoveryMDNS, DiscoveryNone},
		}
	}
}

// EffectivePolicy resolves the active LanePolicy for cfg.
func (cfg BackendConfig) EffectivePolicy() LanePolicy {
	if cfg.Policy != nil {
		return *cfg.Policy
	}
	lane := cfg.Lane
	if lane == "" {
		lane = LanePersonal
	}
	p := DefaultLanePolicy(lane)
	if cfg.Locked {
		p.Locked = true
	}
	return p
}

// ValidateRemoteAuth enforces invariant §5.3: non-loopback or remote backends
// cannot start without authentication enabled and at least one owner identity.
func ValidateRemoteAuth(authEnabled, hasOwner bool) error {
	if !authEnabled {
		return errors.New("refusing to start remote transport: authentication must be enabled")
	}
	if !hasOwner {
		return errors.New("refusing to start remote transport: at least one owner identity is required")
	}
	return nil
}

// ValidateBackend checks whether kind with cfg is permitted by this LanePolicy.
func (p LanePolicy) ValidateBackend(kind BackendKind, cfg BackendConfig) error {
	if !p.AllowedBackends[kind] {
		return fmt.Errorf("lane %q forbids transport backend %q", p.Lane, kind)
	}

	switch kind {
	case BackendPortal:
		if !p.AllowPortal {
			return fmt.Errorf("lane %q hard-blocks portal backend", p.Lane)
		}
	case BackendLAN:
		if !p.AllowTrustedLAN && (cfg.TrustedLAN || !cfg.TLSRequired) {
			return fmt.Errorf("lane %q requires TLS on LAN and forbids plaintext trusted_lan", p.Lane)
		}
	case BackendTSNet:
		if p.RequireHeadscaleControlURL {
			ctrl := strings.TrimSpace(cfg.ControlURL)
			if ctrl == "" {
				return fmt.Errorf("lane %q requires an explicit self-hosted Headscale control_url for tsnet", p.Lane)
			}
			u, err := url.Parse(ctrl)
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
				return fmt.Errorf("lane %q requires a valid Headscale control_url, got %q", p.Lane, ctrl)
			}
			host := strings.ToLower(u.Hostname())
			if host == "controlplane.tailscale.com" || strings.HasSuffix(host, ".tailscale.com") {
				return fmt.Errorf("lane %q forbids public Tailscale control plane %q", p.Lane, host)
			}
		}
	case BackendIroh:
		relayMode := cfg.RelayMode
		if relayMode == "" {
			relayMode = RelayModeDefault
		}
		if !p.AllowPublicRelays && relayMode == RelayModeDefault {
			return fmt.Errorf("lane %q forbids public iroh relays (relay_mode=%q)", p.Lane, relayMode)
		}
		if len(p.AllowedIrohRelayModes) > 0 && !slices.Contains(p.AllowedIrohRelayModes, relayMode) {
			return fmt.Errorf("lane %q forbids iroh relay_mode %q", p.Lane, relayMode)
		}
		if relayMode == RelayModeCustom {
			if len(cfg.RelayURLs) == 0 {
				return fmt.Errorf("iroh relay_mode %q requires at least one custom relay_url", relayMode)
			}
			for _, rawURL := range cfg.RelayURLs {
				u, err := url.Parse(strings.TrimSpace(rawURL))
				if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
					return fmt.Errorf("invalid iroh custom relay_url %q", rawURL)
				}
				if !p.AllowPublicRelays && isPublicN0RelayHost(u.Hostname()) {
					return fmt.Errorf("lane %q forbids public n0 relay host %q", p.Lane, u.Hostname())
				}
			}
		}
		discovery := cfg.Discovery
		if discovery == "" {
			if p.AllowPublicRelays {
				discovery = DiscoveryPkarr
			} else {
				discovery = DiscoveryNone
			}
		}
		if !p.AllowPublicRelays && discovery == DiscoveryPkarr {
			return fmt.Errorf("lane %q forbids public pkarr discovery", p.Lane)
		}
		if len(p.AllowedIrohDiscovery) > 0 && !slices.Contains(p.AllowedIrohDiscovery, discovery) {
			return fmt.Errorf("lane %q forbids iroh discovery mode %q", p.Lane, discovery)
		}
	}

	return nil
}

func isPublicN0RelayHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "iroh.network" || strings.HasSuffix(h, ".iroh.network") ||
		h == "n0.computer" || strings.HasSuffix(h, ".n0.computer")
}

// PublicAddress represents an origin contributed by a transport backend.
type PublicAddress struct {
	Kind    string // "relay" or "host"
	Origin  string
	Base    string
	JoinURL string
	Source  string
}

// PublicBase is the resolved composition of active PublicAddresses.
type PublicBase struct {
	Base       string   // Highest-ranked origin (relay > host)
	Host       string   // First "host" origin (preferred for device sign-in links)
	Relay      string   // First "relay" origin
	JoinURL    string   // Join URL from highest-ranked address that provides one
	Duplicates []string // Duplicate origins or kinds observed during composition
}

// ResolvePublicAddresses composes active public origins ranked ["relay", "host"].
// One winner is chosen per kind; additional entries of the same kind are reported in Duplicates.
func ResolvePublicAddresses(addrs []PublicAddress) PublicBase {
	var out PublicBase
	winners := make(map[string]PublicAddress, 2)

	for _, addr := range addrs {
		kind := strings.ToLower(strings.TrimSpace(addr.Kind))
		origin := strings.TrimRight(strings.TrimSpace(addr.Origin), "/")
		if origin == "" {
			origin = strings.TrimRight(strings.TrimSpace(addr.Base), "/")
		}
		if origin == "" || (kind != PublicAddressKindRelay && kind != PublicAddressKindHost) {
			continue
		}
		addr.Kind = kind
		addr.Origin = origin
		if addr.Base == "" {
			addr.Base = origin
		}
		if existing, exists := winners[kind]; exists {
			out.Duplicates = append(out.Duplicates, fmt.Sprintf("%s:%s (kept %s)", kind, origin, existing.Origin))
			continue
		}
		winners[kind] = addr
	}

	if h, ok := winners[PublicAddressKindHost]; ok {
		out.Host = h.Origin
	}
	if r, ok := winners[PublicAddressKindRelay]; ok {
		out.Relay = r.Origin
	}

	for _, kind := range PublicAddressRank {
		if w, ok := winners[kind]; ok {
			if out.Base == "" {
				out.Base = w.Base
			}
			if out.JoinURL == "" && w.JoinURL != "" {
				out.JoinURL = w.JoinURL
			}
		}
	}
	return out
}

// rfc1123LabelRegex matches a lowercase RFC-1123 hostname (single or dotted labels).
var rfc1123HostRegex = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*$`)

// ValidateHost validates a lowercase RFC-1123 host (or IP literal) with optional :port.
func ValidateHost(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("host must not be empty")
	}
	if strings.ContainsAny(s, " \t\r\n/\\?#@") {
		return "", fmt.Errorf("invalid host %q: must be host or host:port without scheme or path", raw)
	}
	if s != strings.ToLower(s) {
		return "", fmt.Errorf("invalid host %q: must be lowercase", raw)
	}

	hostPart := s
	portPart := ""
	if strings.HasPrefix(s, "[") {
		h, p, err := net.SplitHostPort(s)
		if err != nil {
			// Bare bracketed IPv6 literal without port
			trimmed := strings.TrimPrefix(strings.TrimSuffix(s, "]"), "[")
			ip := net.ParseIP(trimmed)
			if ip == nil || ip.To4() != nil {
				return "", fmt.Errorf("invalid IPv6 host %q", raw)
			}
			return "[" + ip.String() + "]", nil
		}
		hostPart = h
		portPart = p
	} else if strings.Count(s, ":") == 1 {
		h, p, err := net.SplitHostPort(s)
		if err != nil {
			return "", fmt.Errorf("invalid host:port %q: %w", raw, err)
		}
		hostPart = h
		portPart = p
	} else if strings.Count(s, ":") > 1 {
		return "", fmt.Errorf("invalid host %q: IPv6 addresses must be bracketed", raw)
	}

	if portPart != "" {
		n, err := strconv.Atoi(portPart)
		if err != nil || n < 1 || n > 65535 {
			return "", fmt.Errorf("invalid port %q in host %q", portPart, raw)
		}
	}

	if ip := net.ParseIP(hostPart); ip != nil {
		if ip.To4() == nil {
			if portPart != "" {
				return net.JoinHostPort(ip.String(), portPart), nil
			}
			return "[" + ip.String() + "]", nil
		}
		if portPart != "" {
			return net.JoinHostPort(ip.String(), portPart), nil
		}
		return ip.String(), nil
	}

	if len(hostPart) > 253 || !rfc1123HostRegex.MatchString(hostPart) {
		return "", fmt.Errorf("invalid RFC-1123 host %q", raw)
	}
	if portPart != "" {
		return hostPart + ":" + portPart, nil
	}
	return hostPart, nil
}

// ApplyHostsChange atomically applies add and remove mutations to current hosts,
// validating every added hostname and enforcing HostsMax (32).
func ApplyHostsChange(current, add, remove []string) ([]string, error) {
	removeSet := make(map[string]struct{}, len(remove))
	for _, r := range remove {
		norm := strings.ToLower(strings.TrimSpace(r))
		if norm != "" {
			removeSet[norm] = struct{}{}
		}
	}

	seen := make(map[string]struct{}, len(current)+len(add))
	next := make([]string, 0, len(current)+len(add))
	for _, c := range current {
		norm := strings.ToLower(strings.TrimSpace(c))
		if norm == "" {
			continue
		}
		if _, rm := removeSet[norm]; rm {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		next = append(next, norm)
	}

	for _, a := range add {
		valid, err := ValidateHost(a)
		if err != nil {
			return nil, err
		}
		if _, dup := seen[valid]; dup {
			continue
		}
		seen[valid] = struct{}{}
		next = append(next, valid)
	}

	if len(next) > HostsMax {
		return nil, fmt.Errorf("host list exceeds HOSTS_MAX (%d > %d)", len(next), HostsMax)
	}
	return next, nil
}

// IsLoopbackHost reports whether host (with or without :port) is a loopback address.
func IsLoopbackHost(host string) bool {
	h := stripHostPort(host)
	if h == "" {
		return false
	}
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(h, "[]"))
	return ip != nil && ip.IsLoopback()
}

// IsWildcardHost reports whether host is empty, 0.0.0.0, or ::.
func IsWildcardHost(host string) bool {
	h := strings.TrimSpace(stripHostPort(host))
	if h == "" || h == "0.0.0.0" || h == "::" {
		return true
	}
	ip := net.ParseIP(strings.Trim(h, "[]"))
	return ip != nil && ip.IsUnspecified()
}

// IsAllowedHost checks DNS-rebinding admission: hostHeader must be loopback or in allowed.
func IsAllowedHost(hostHeader string, allowed []string) bool {
	h := strings.ToLower(strings.TrimSpace(hostHeader))
	if h == "" {
		return false
	}
	if IsLoopbackHost(h) {
		return true
	}
	bare := strings.ToLower(stripHostPort(h))
	for _, entry := range allowed {
		e := strings.ToLower(strings.TrimSpace(entry))
		if e == "" {
			continue
		}
		if h == e {
			return true
		}
		// Allow matching a portless allowlist entry against host:port.
		if !strings.Contains(e, ":") && bare == e {
			return true
		}
	}
	return false
}

func stripHostPort(hostport string) string {
	s := strings.TrimSpace(hostport)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "[") {
		if h, _, err := net.SplitHostPort(s); err == nil {
			return h
		}
		return strings.Trim(s, "[]")
	}
	if strings.Count(s, ":") == 1 {
		if h, _, err := net.SplitHostPort(s); err == nil {
			return h
		}
	}
	return s
}
