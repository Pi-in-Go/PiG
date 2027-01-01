package transport

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// Loopback bridge header names. All X-PiG-Transport-* headers supplied by untrusted
// clients are scrubbed before the bridge injects verified values.
const (
	RemoteMarkBytes = 32

	HeaderRemoteMark    = "X-PiG-Transport-Mark"
	HeaderProvider      = "X-PiG-Transport-Provider"
	HeaderSubject       = "X-PiG-Transport-Subject"
	HeaderRoleHint      = "X-PiG-Transport-Role"
	HeaderOrigin        = "X-PiG-Transport-Origin"
	HeaderForwardedHost = "X-Forwarded-Host"

	transportHeaderPrefix = "x-pig-transport-"
	radiusHeaderPrefix    = "x-pi-radius-"
	forwardedHeaderPrefix = "x-forwarded-"
)

type identityContextKey struct{}

// IdentityFromContext extracts the verified transport identity injected by LoopbackBridge.
func IdentityFromContext(ctx context.Context) (VerifiedIdentity, bool) {
	if ctx == nil {
		return VerifiedIdentity{}, false
	}
	id, ok := ctx.Value(identityContextKey{}).(VerifiedIdentity)
	return id, ok
}

// LoopbackBridge bridges remote transport channels onto Roam's loopback HTTP handler
// using an ephemeral 32-byte per-process random secret verified in constant time.
// It scrubs untrusted client headers, enforces Host allowlists, and forwards verified
// principal metadata without bypassing downstream authentication.
type LoopbackBridge struct {
	secret       [RemoteMarkBytes]byte
	encodedMark  string
	target       http.Handler
	mu           sync.RWMutex
	allowedHosts []string
}

// NewLoopbackBridge creates a LoopbackBridge with a fresh 32-byte CSPRNG per-process secret.
func NewLoopbackBridge(target http.Handler, allowedHosts ...string) (*LoopbackBridge, error) {
	var secret [RemoteMarkBytes]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return nil, err
	}
	b := &LoopbackBridge{
		secret:      secret,
		encodedMark: base64.RawURLEncoding.EncodeToString(secret[:]),
		target:      target,
	}
	if len(allowedHosts) > 0 {
		b.allowedHosts = append([]string(nil), allowedHosts...)
	}
	return b, nil
}

// SetAllowedHosts replaces the DNS-rebinding host allowlist enforced by the bridge.
func (b *LoopbackBridge) SetAllowedHosts(hosts []string) {
	b.mu.Lock()
	b.allowedHosts = append([]string(nil), hosts...)
	b.mu.Unlock()
}

// AllowedHosts returns a copy of the bridge's configured host allowlist.
func (b *LoopbackBridge) AllowedHosts() []string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return append([]string(nil), b.allowedHosts...)
}

// VerifyMark checks presented against the per-process 32-byte secret in constant time.
func (b *LoopbackBridge) VerifyMark(presented string) bool {
	if presented == "" {
		return false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(presented)
	if err != nil || len(decoded) != RemoteMarkBytes {
		return false
	}
	return subtle.ConstantTimeCompare(decoded, b.secret[:]) == 1
}

// hopByHopHeaders lists RFC 9110 hop-by-hop headers stripped from relayed requests.
var hopByHopHeaders = map[string]struct{}{
	"connection":          {},
	"keep-alive":          {},
	"proxy-authenticate":  {},
	"proxy-authorization": {},
	"te":                  {},
	"trailer":             {},
	"transfer-encoding":   {},
	"upgrade":             {},
}

// ScrubUntrustedHeaders removes hop-by-hop, Cookie, Host, Forwarded, X-Forwarded-*,
// X-Pi-Radius-*, and X-PiG-Transport-* headers from an untrusted client header map.
func ScrubUntrustedHeaders(h http.Header) {
	if h == nil {
		return
	}
	// First collect any additional header names listed in Connection.
	var connListed []string
	for _, val := range h.Values("Connection") {
		for _, tok := range strings.Split(val, ",") {
			if name := strings.TrimSpace(tok); name != "" {
				connListed = append(connListed, strings.ToLower(name))
			}
		}
	}

	for key := range h {
		lk := strings.ToLower(key)
		if _, isHop := hopByHopHeaders[lk]; isHop {
			delete(h, key)
			continue
		}
		if lk == "host" || lk == "cookie" || lk == "forwarded" {
			delete(h, key)
			continue
		}
		if strings.HasPrefix(lk, forwardedHeaderPrefix) ||
			strings.HasPrefix(lk, radiusHeaderPrefix) ||
			strings.HasPrefix(lk, transportHeaderPrefix) {
			delete(h, key)
			continue
		}
		for _, extra := range connListed {
			if lk == extra {
				delete(h, key)
				break
			}
		}
	}
}

// Forward scrubs untrusted headers from r, validates Host admission, injects the
// per-process RemoteMark and verified identity headers, and invokes the loopback target.
func (b *LoopbackBridge) Forward(w http.ResponseWriter, r *http.Request, id VerifiedIdentity) {
	if b.target == nil {
		http.Error(w, "loopback bridge has no target handler", http.StatusBadGateway)
		return
	}
	if strings.TrimSpace(id.Provider) == "" || strings.TrimSpace(id.Subject) == "" {
		http.Error(w, "verified transport identity required", http.StatusUnauthorized)
		return
	}

	// Enforce DNS-rebinding Host allowlist on the incoming request host before rewriting.
	if r.Host != "" && !IsAllowedHost(r.Host, b.AllowedHosts()) {
		http.Error(w, "misdirected request: host not allowed", http.StatusMisdirectedRequest)
		return
	}

	forwarded := r.Clone(r.Context())
	forwarded.Header = r.Header.Clone()
	ScrubUntrustedHeaders(forwarded.Header)

	// Normalize Host to loopback for the internal listener while preserving verified
	// public host via X-Forwarded-Host.
	forwarded.Host = "127.0.0.1"
	if strings.TrimSpace(forwarded.RemoteAddr) == "" {
		forwarded.RemoteAddr = "transport:" + strings.TrimSpace(id.Provider)
	}
	verifiedOrigin := strings.TrimSpace(id.Origin)
	if canon := CanonicalOrigin(verifiedOrigin); canon != "" {
		verifiedOrigin = canon
	}
	if fwdHost := hostFromOrigin(verifiedOrigin); fwdHost != "" {
		forwarded.Header.Set(HeaderForwardedHost, fwdHost)
	}
	forwarded.Header.Set(HeaderRemoteMark, b.encodedMark)
	forwarded.Header.Set(HeaderProvider, id.Provider)
	forwarded.Header.Set(HeaderSubject, id.Subject)
	if id.RoleHint != "" {
		forwarded.Header.Set(HeaderRoleHint, id.RoleHint)
	}
	if verifiedOrigin != "" {
		forwarded.Header.Set(HeaderOrigin, verifiedOrigin)
	}

	b.target.ServeHTTP(w, forwarded)
}

// Middleware verifies incoming RemoteMark headers on the loopback HTTP server.
//   - Requests carrying any X-PiG-Transport-* header without a valid 32-byte RemoteMark
//     are rejected fail-closed with 403 Forbidden.
//   - Validly marked requests have their VerifiedIdentity attached to r.Context() and
//     the raw RemoteMark header stripped before calling next.
//   - Unmarked local loopback requests pass through with no VerifiedIdentity in context.
func (b *LoopbackBridge) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hasTransportHeader := false
		for key := range r.Header {
			if strings.HasPrefix(strings.ToLower(key), transportHeaderPrefix) {
				hasTransportHeader = true
				break
			}
		}

		if !hasTransportHeader {
			next.ServeHTTP(w, r)
			return
		}

		mark := r.Header.Get(HeaderRemoteMark)
		if !b.VerifyMark(mark) {
			http.Error(w, "invalid transport mark", http.StatusForbidden)
			return
		}

		rawOrigin := strings.TrimSpace(r.Header.Get(HeaderOrigin))
		if canon := CanonicalOrigin(rawOrigin); canon != "" {
			rawOrigin = canon
		}
		id := VerifiedIdentity{
			Provider: strings.TrimSpace(r.Header.Get(HeaderProvider)),
			Subject:  strings.TrimSpace(r.Header.Get(HeaderSubject)),
			RoleHint: strings.TrimSpace(r.Header.Get(HeaderRoleHint)),
			Origin:   rawOrigin,
		}
		if id.Provider == "" || id.Subject == "" {
			http.Error(w, "incomplete verified transport identity", http.StatusForbidden)
			return
		}

		// Strip raw secret mark so downstream handlers and workers never observe it.
		r2 := r.Clone(context.WithValue(r.Context(), identityContextKey{}, id))
		r2.Header = r.Header.Clone()
		r2.Header.Del(HeaderRemoteMark)
		for key := range r2.Header {
			if strings.EqualFold(key, HeaderRemoteMark) {
				delete(r2.Header, key)
			}
		}
		next.ServeHTTP(w, r2)
	})
}

// HostGuardMiddleware enforces DNS-rebinding protection: rejects any request whose
// Host header is neither loopback nor present in allowedHosts() with 421 Misdirected Request.
func HostGuardMiddleware(allowedHosts func() []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var allowed []string
		if allowedHosts != nil {
			allowed = allowedHosts()
		}
		if !IsAllowedHost(r.Host, allowed) {
			http.Error(w, "misdirected request: host not allowed", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// CanonicalOrigin normalizes a configured http(s) origin to "scheme://host"
// with lowercase scheme and host and default ports (:80, :443) omitted.
// Returns "" if raw is not a valid http(s) origin.
func CanonicalOrigin(raw string) string {
	return normalizeHTTPOrigin(raw, true)
}

// MatchesVerifiedOrigin reports whether requestOrigin is a valid browser Origin
// header matching the authoritative verifiedOrigin. Client-supplied forwarding
// headers are never consulted.
func MatchesVerifiedOrigin(requestOrigin, verifiedOrigin string) bool {
	req := normalizeHTTPOrigin(requestOrigin, false)
	if req == "" {
		return false
	}
	ver := CanonicalOrigin(verifiedOrigin)
	if ver == "" {
		return false
	}
	return req == ver
}

func normalizeHTTPOrigin(raw string, allowTrailingSlash bool) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.EqualFold(s, "null") {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	if u.Path != "" && (!allowTrailingSlash || u.Path != "/") {
		return ""
	}
	host := strings.ToLower(u.Host)
	if h, p, err := net.SplitHostPort(host); err == nil {
		if p == "" {
			return ""
		}
		if (scheme == "http" && p == "80") || (scheme == "https" && p == "443") {
			if strings.Contains(h, ":") {
				host = "[" + h + "]"
			} else {
				host = h
			}
		}
	}
	return scheme + "://" + host
}

func hostFromOrigin(origin string) string {
	u, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Host
}

// ErrBridgeRequired is returned when a bridged backend is started without a LoopbackBridge.
var ErrBridgeRequired = errors.New("loopback bridge is required")
