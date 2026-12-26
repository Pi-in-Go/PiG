package transport

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	// tailscaleCGNAT is 100.64.0.0/10 (RFC 6598 / Tailscale IPv4 range).
	_, tailscaleCGNAT, _ = net.ParseCIDR("100.64.0.0/10")
	// rfc1918Nets are the three private IPv4 blocks.
	rfc1918Nets = func() []*net.IPNet {
		cidrs := []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"}
		out := make([]*net.IPNet, 0, len(cidrs))
		for _, c := range cidrs {
			_, n, _ := net.ParseCIDR(c)
			out = append(out, n)
		}
		return out
	}()
)

// SelectPrimaryLANIPv4 picks the best non-loopback IPv4 address from candidates,
// preferring:
//  1. Tailscale CGNAT (100.64.0.0/10)
//  2. RFC1918 private IPv4 (10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16)
//  3. Global unicast IPv4 (non-loopback, non-link-local, non-multicast, non-unspecified)
//
// Returns nil if no usable IPv4 candidate exists.
func SelectPrimaryLANIPv4(candidates []net.IP) net.IP {
	var best net.IP
	bestRank := 0 // 3 = Tailscale CGNAT, 2 = RFC1918, 1 = Global unicast

	for _, raw := range candidates {
		ip4 := raw.To4()
		if ip4 == nil {
			continue
		}
		if ip4.IsLoopback() || ip4.IsUnspecified() || ip4.IsLinkLocalUnicast() ||
			ip4.IsLinkLocalMulticast() || ip4.IsMulticast() {
			continue
		}
		rank := ipv4PriorityRank(ip4)
		if rank > bestRank {
			bestRank = rank
			best = append(net.IP(nil), ip4...)
			if bestRank == 3 {
				break
			}
		}
	}
	return best
}

func ipv4PriorityRank(ip4 net.IP) int {
	if tailscaleCGNAT.Contains(ip4) {
		return 3
	}
	for _, n := range rfc1918Nets {
		if n.Contains(ip4) {
			return 2
		}
	}
	return 1
}

// DiscoverPrimaryLANIPv4 inspects active network interfaces and returns the
// highest-priority non-loopback IPv4 address.
func DiscoverPrimaryLANIPv4() (net.IP, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var candidates []net.IP
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			switch v := a.(type) {
			case *net.IPNet:
				candidates = append(candidates, v.IP)
			case *net.IPAddr:
				candidates = append(candidates, v.IP)
			}
		}
	}
	best := SelectPrimaryLANIPv4(candidates)
	if best == nil {
		return nil, errors.New("no non-loopback IPv4 address found")
	}
	return best, nil
}

// ResolveAdvertisedHost returns an explicit non-loopback, non-wildcard bindHost as-is,
// or falls back to discover() when bindHost is wildcard ("" / "0.0.0.0" / "::").
func ResolveAdvertisedHost(bindHost string, discover func() (net.IP, error)) (string, error) {
	h := strings.TrimSpace(stripHostPort(bindHost))
	if h != "" && !IsWildcardHost(h) {
		if IsLoopbackHost(h) {
			return "", fmt.Errorf("bind host %q is loopback; specify a non-loopback host or wildcard", bindHost)
		}
		return h, nil
	}
	if discover == nil {
		discover = DiscoverPrimaryLANIPv4
	}
	ip, err := discover()
	if err != nil {
		return "", err
	}
	if ip == nil {
		return "", errors.New("no non-loopback IPv4 address found")
	}
	return ip.String(), nil
}

// ResolveLANOrigin resolves a reachable non-loopback origin ("scheme://host[:port]")
// for a wildcard ("", "0.0.0.0", "::") or explicit non-loopback bindHost.
// Loopback bind hosts return an error so callers can preserve local-only defaults.
func ResolveLANOrigin(bindHost string, port int, scheme string, discover func() (net.IP, error)) (string, error) {
	host, err := ResolveAdvertisedHost(bindHost, discover)
	if err != nil {
		return "", err
	}
	sc := strings.ToLower(strings.TrimSpace(scheme))
	if sc == "" {
		sc = "http"
	}
	hostPort := host
	if port > 0 {
		hostPort = net.JoinHostPort(host, strconv.Itoa(port))
	} else if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
		hostPort = "[" + host + "]"
	}
	return sc + "://" + hostPort, nil
}

// LANBackend exposes PiG Roam on the local network or Tailscale CGNAT interface.
type LANBackend struct {
	mu         sync.RWMutex
	discoverIP func() (net.IP, error)
	status     Status
	revoked    map[string]struct{}
	now        func() time.Time
}

// NewLANBackend creates a LANBackend using DiscoverPrimaryLANIPv4.
func NewLANBackend() *LANBackend {
	return &LANBackend{
		discoverIP: DiscoverPrimaryLANIPv4,
		status:     Status{Kind: StatusOff, RelayKind: PublicAddressKindHost},
		revoked:    make(map[string]struct{}),
		now:        time.Now,
	}
}

// Kind implements Backend.
func (b *LANBackend) Kind() BackendKind { return BackendLAN }

// Start validates lane policy and auth invariants, selects the advertised LAN address,
// and transitions the backend to StatusOnline.
func (b *LANBackend) Start(_ context.Context, cfg BackendConfig, _ *LoopbackBridge) error {
	policy := cfg.EffectivePolicy()
	if err := policy.ValidateBackend(BackendLAN, cfg); err != nil {
		return err
	}
	if err := ValidateRemoteAuth(cfg.AuthEnabled, cfg.HasOwner); err != nil {
		return err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	host, err := ResolveAdvertisedHost(cfg.BindHost, b.discoverIP)
	if err != nil {
		b.status = Status{
			Kind:      StatusOffline,
			RelayKind: PublicAddressKindHost,
			Problem:   err.Error(),
		}
		return err
	}

	scheme := "https"
	if cfg.TrustedLAN && !cfg.TLSRequired {
		scheme = "http"
	}
	hostPort := host
	if cfg.ListenPort > 0 {
		hostPort = net.JoinHostPort(host, fmt.Sprintf("%d", cfg.ListenPort))
	}
	publicURL := fmt.Sprintf("%s://%s", scheme, hostPort)

	allowed := []string{hostPort}
	if hostPort != host {
		allowed = append(allowed, host)
	}
	b.status = Status{
		Kind:         StatusOnline,
		PublicURL:    publicURL,
		RelayKind:    PublicAddressKindHost,
		AllowedHosts: allowed,
	}
	return nil
}

// Stop transitions the LAN backend to StatusOff.
func (b *LANBackend) Stop(_ context.Context) error {
	b.mu.Lock()
	b.status = Status{Kind: StatusOff, RelayKind: PublicAddressKindHost}
	b.mu.Unlock()
	return nil
}

// Status returns the current LAN backend status.
func (b *LANBackend) Status() Status {
	b.mu.RLock()
	defer b.mu.RUnlock()
	st := b.status
	st.AllowedHosts = append([]string(nil), st.AllowedHosts...)
	return st
}

// Pair mints a short-lived pairing token and LAN host URL.
func (b *LANBackend) Pair(_ context.Context, opts PairOptions) (PairArtifact, error) {
	b.mu.RLock()
	st := b.status
	nowFn := b.now
	b.mu.RUnlock()

	if st.Kind != StatusOnline || st.PublicURL == "" {
		return PairArtifact{}, errors.New("lan backend is not online")
	}
	ttl := opts.TTL
	if ttl <= 0 || ttl > 5*time.Minute {
		ttl = 5 * time.Minute
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return PairArtifact{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	role := strings.TrimSpace(opts.RoleHint)
	if role == "" {
		role = "peer"
	}
	return PairArtifact{
		Provider:  string(BackendLAN),
		Token:     token,
		URL:       st.PublicURL,
		RoleHint:  role,
		ExpiresAt: nowFn().Add(ttl),
	}, nil
}

// Revoke marks subject as revoked on the LAN backend.
func (b *LANBackend) Revoke(_ context.Context, subject string) error {
	sub := strings.TrimSpace(subject)
	if sub == "" {
		return errors.New("subject must not be empty")
	}
	b.mu.Lock()
	b.revoked[sub] = struct{}{}
	b.mu.Unlock()
	return nil
}

// IsRevoked reports whether subject has been revoked.
func (b *LANBackend) IsRevoked(subject string) bool {
	b.mu.RLock()
	_, ok := b.revoked[strings.TrimSpace(subject)]
	b.mu.RUnlock()
	return ok
}
