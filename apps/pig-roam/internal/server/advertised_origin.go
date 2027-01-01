package server

import (
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
)

func isLoopbackHostname(host string) bool {
	h := strings.TrimSpace(host)
	if h == "" {
		return true
	}
	if split, _, err := net.SplitHostPort(h); err == nil {
		h = split
	}
	h = strings.Trim(h, "[]")
	if strings.EqualFold(h, "localhost") || strings.HasSuffix(strings.ToLower(h), ".localhost") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// parsePublicBaseURL validates a configured or advertised public base URL. It
// accepts only http/https URLs with a non-empty host and no userinfo, query,
// or fragment so invite secrets remain solely in the fragment.
func parsePublicBaseURL(raw string) (base string, loopback bool, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false, false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", false, false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", false, false
	}
	if u.Host == "" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", false, false
	}
	cleanPath := strings.TrimRight(u.Path, "/")
	return u.Scheme + "://" + u.Host + cleanPath, isLoopbackHostname(u.Hostname()), true
}

func (s *Server) onlineTransportAddresses() []transport.PublicAddress {
	if s == nil {
		return nil
	}
	var addrs []transport.PublicAddress
	for _, b := range s.transportBackends {
		if b == nil {
			continue
		}
		st := b.Status()
		if st.Kind != transport.StatusOnline {
			continue
		}
		base, _, ok := parsePublicBaseURL(st.PublicURL)
		if !ok {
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
			Origin: base,
			Source: string(b.Kind()),
		})
	}
	return addrs
}

// collectPublicAddresses ranks browser origins only. Provider-native addresses remain visible in backend status.
func (s *Server) collectPublicAddresses(port int) []transport.PublicAddress {
	var addrs []transport.PublicAddress

	configured := ""
	if s != nil {
		configured = strings.TrimSpace(s.cfg.PublicURL)
	}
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

	if s != nil {
		addrs = append(addrs, s.onlineTransportAddresses()...)

		if len(addrs) == 0 {
			host := strings.TrimSpace(s.cfg.Host)
			if host != "" && !isLoopbackHostname(host) {
				if origin, err := transport.ResolveLANOrigin(host, port, "http", s.cfg.DiscoverLANIP); err == nil {
					if base, _, ok := parsePublicBaseURL(origin); ok {
						addrs = append(addrs, transport.PublicAddress{
							Kind:   transport.PublicAddressKindHost,
							Origin: base,
							Source: "lan",
						})
					}
				}
			}
		}
	}

	if len(addrs) == 0 {
		return nil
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

// A configured URL overrides transport preferences for navigation without hiding the ranked host or relay.
func advertisedBase(addrs []transport.PublicAddress) transport.PublicBase {
	base := transport.ResolvePublicAddresses(addrs)
	for _, addr := range addrs {
		if addr.Source == "public-url" {
			base.Base = addr.Origin
			break
		}
	}
	return base
}

func (s *Server) resolveAdvertisedOrigin(port int) (base string, loopback bool, ok bool) {
	return parsePublicBaseURL(advertisedBase(s.collectPublicAddresses(port)).Base)
}

func localFallbackOrigin(host string, port int) string {
	h := strings.TrimSpace(host)
	if h == "" || transport.IsWildcardHost(h) {
		h = "127.0.0.1"
	}
	bare := strings.Trim(h, "[]")
	if port > 0 {
		return "http://" + net.JoinHostPort(bare, strconv.Itoa(port))
	}
	if ip := net.ParseIP(bare); ip != nil && ip.To4() == nil {
		return "http://[" + ip.String() + "]"
	}
	return "http://" + bare
}

// resolveExternalOrigin resolves the server's advertised origin for port,
// falling back to local http://<host>[:<port>] when no configured, online
// transport, or LAN origin is available.
func (s *Server) resolveExternalOrigin(port int) string {
	if base, _, ok := s.resolveAdvertisedOrigin(port); ok {
		return base
	}
	host := ""
	if s != nil {
		host = strings.TrimSpace(s.cfg.Host)
	}
	return localFallbackOrigin(host, port)
}

func (s *Server) resolveRequestPort(r *http.Request) int {
	if s != nil {
		if port := s.currentListenPort(); port > 0 {
			return port
		}
	}
	if r != nil {
		if _, pStr, err := net.SplitHostPort(strings.TrimSpace(r.Host)); err == nil {
			if p, perr := strconv.Atoi(pStr); perr == nil && p > 0 && p <= 65535 {
				return p
			}
		}
	}
	return 0
}
