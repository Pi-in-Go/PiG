package transport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
)

// ProxyBackend accepts configured HTTPS hosts and trusts forwarded headers only from configured peers.
type ProxyBackend struct {
	mu           sync.RWMutex
	locked       bool
	hosts        []string
	trustedCIDRs []netip.Prefix
	status       Status
	revoked      map[string]struct{}
}

// NewProxyBackend creates a new ProxyBackend.
func NewProxyBackend() *ProxyBackend {
	return &ProxyBackend{
		status:  Status{Kind: StatusOff, RelayKind: PublicAddressKindHost},
		revoked: make(map[string]struct{}),
	}
}

// Kind implements Backend.
func (b *ProxyBackend) Kind() BackendKind { return BackendProxy }

// Start validates policy, auth, trusted proxy CIDRs, and host allowlist (<= HOSTS_MAX).
func (b *ProxyBackend) Start(_ context.Context, cfg BackendConfig, _ *LoopbackBridge) error {
	policy := cfg.EffectivePolicy()
	if err := policy.ValidateBackend(BackendProxy, cfg); err != nil {
		return err
	}
	if err := ValidateRemoteAuth(cfg.AuthEnabled, cfg.HasOwner); err != nil {
		return err
	}

	hosts, err := ApplyHostsChange(nil, cfg.Hosts, nil)
	if err != nil {
		return err
	}
	if len(hosts) == 0 {
		return errors.New("proxy backend requires at least one allowed host")
	}

	cidrs := cfg.TrustedProxyCIDRs
	if len(cidrs) == 0 {
		cidrs = []string{"127.0.0.1/32", "::1/128"}
	}
	prefixes := make([]netip.Prefix, 0, len(cidrs))
	for _, raw := range cidrs {
		p, err := netip.ParsePrefix(strings.TrimSpace(raw))
		if err != nil {
			return fmt.Errorf("invalid trusted_proxy_cidr %q: %w", raw, err)
		}
		prefixes = append(prefixes, p)
	}

	b.mu.Lock()
	b.locked = policy.Locked || cfg.Locked
	b.hosts = hosts
	b.trustedCIDRs = prefixes
	b.status = Status{
		Kind:         StatusOnline,
		PublicURL:    "https://" + hosts[0],
		RelayKind:    PublicAddressKindHost,
		AllowedHosts: append([]string(nil), hosts...),
	}
	b.mu.Unlock()
	return nil
}

// Stop transitions the proxy backend to StatusOff.
func (b *ProxyBackend) Stop(_ context.Context) error {
	b.mu.Lock()
	b.status = Status{Kind: StatusOff, RelayKind: PublicAddressKindHost}
	b.mu.Unlock()
	return nil
}

// Status returns the current proxy backend status.
func (b *ProxyBackend) Status() Status {
	b.mu.RLock()
	defer b.mu.RUnlock()
	st := b.status
	st.AllowedHosts = append([]string(nil), st.AllowedHosts...)
	return st
}

// UpdateHosts atomically applies add/remove mutations to the Host allowlist.
// Refuses mutations when the backend policy is locked.
func (b *ProxyBackend) UpdateHosts(add, remove []string) ([]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.locked {
		return nil, errors.New("proxy host list is policy-locked")
	}
	next, err := ApplyHostsChange(b.hosts, add, remove)
	if err != nil {
		return nil, err
	}
	b.hosts = next
	if b.status.Kind == StatusOnline {
		if len(next) > 0 {
			b.status.PublicURL = "https://" + next[0]
		} else {
			b.status.PublicURL = ""
		}
		b.status.AllowedHosts = append([]string(nil), next...)
	}
	return append([]string(nil), next...), nil
}

// IsTrustedProxy reports whether remoteAddr's IP falls inside TrustedProxyCIDRs.
func (b *ProxyBackend) IsTrustedProxy(remoteAddr string) bool {
	b.mu.RLock()
	prefixes := b.trustedCIDRs
	b.mu.RUnlock()

	host := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = h
	}
	addr, err := netip.ParseAddr(strings.Trim(strings.TrimSpace(host), "[]"))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, p := range prefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// ValidateRequest validates an incoming reverse-proxied HTTP request:
//   - Peer IP must belong to TrustedProxyCIDRs.
//   - Effective Host (X-Forwarded-Host when trusted, else r.Host) must be in the Host allowlist.
//   - Origin header, if present, must use https and match an allowed host.
func (b *ProxyBackend) ValidateRequest(r *http.Request) error {
	if !b.IsTrustedProxy(r.RemoteAddr) {
		return fmt.Errorf("untrusted proxy peer %q", r.RemoteAddr)
	}

	b.mu.RLock()
	hosts := append([]string(nil), b.hosts...)
	b.mu.RUnlock()

	effectiveHost := strings.TrimSpace(r.Header.Get(HeaderForwardedHost))
	if effectiveHost == "" {
		effectiveHost = strings.TrimSpace(r.Host)
	}
	if !matchesHostList(effectiveHost, hosts) {
		return fmt.Errorf("host %q is not in proxy allowlist", effectiveHost)
	}

	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return fmt.Errorf("invalid proxy origin %q", origin)
		}
		if !matchesHostList(u.Host, hosts) {
			return fmt.Errorf("origin host %q is not in proxy allowlist", u.Host)
		}
	}
	return nil
}

// ErrPairingUnsupported indicates that a transport backend does not support pairing ticket minting.
var ErrPairingUnsupported = fmt.Errorf("pairing %w", errors.ErrUnsupported)

// Pair is not supported on reverse-proxy backends (handled by enterprise IdP / Roam sign-in).
func (b *ProxyBackend) Pair(_ context.Context, _ PairOptions) (PairArtifact, error) {
	return PairArtifact{}, fmt.Errorf("proxy backend does not mint pairing tickets: %w", ErrPairingUnsupported)
}

// Revoke records subject revocation for proxy-bridged identities.
func (b *ProxyBackend) Revoke(_ context.Context, subject string) error {
	sub := strings.TrimSpace(subject)
	if sub == "" {
		return errors.New("subject must not be empty")
	}
	b.mu.Lock()
	b.revoked[sub] = struct{}{}
	b.mu.Unlock()
	return nil
}

func matchesHostList(candidate string, allowed []string) bool {
	c := strings.ToLower(strings.TrimSpace(candidate))
	if c == "" {
		return false
	}
	bare := strings.ToLower(stripHostPort(c))
	for _, a := range allowed {
		al := strings.ToLower(strings.TrimSpace(a))
		if c == al || (!strings.Contains(al, ":") && bare == al) {
			return true
		}
	}
	return false
}
