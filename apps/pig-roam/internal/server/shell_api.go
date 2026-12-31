package server

import (
	"bytes"
	"context"
	"errors"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/admission"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
)

func (s *Server) requestOrigin(r *http.Request) admission.Origin {
	if _, ok := transport.IdentityFromContext(r.Context()); ok {
		return admission.OriginRemote
	}
	return admission.ClassifyOrigin(r.RemoteAddr == "", isLoopbackRemoteAddr(r.RemoteAddr))
}

func (s *Server) requestAuthLevel(r *http.Request) admission.AuthLevel {
	p := s.principalOf(r)
	if p == nil {
		return admission.AuthNone
	}
	if s.isOwnerPrincipal(p) {
		return admission.AuthOwner
	}
	return admission.AuthSignedIn
}

func (s *Server) hostMatchesLoopbackOrBind(r *http.Request) bool {
	host := strings.TrimSpace(r.Host)
	if host == "" {
		return true
	}
	hostname := extractHostname(host)
	if isLoopbackHost(hostname) {
		return true
	}
	cfgHost := extractHostname(strings.TrimSpace(s.cfg.Host))
	return cfgHost != "" && cfgHost != "0.0.0.0" && cfgHost != "::" && strings.EqualFold(hostname, cfgHost)
}

// requireHostGuard prevents DNS rebinding attacks:
//   - When --allow-remote is false, Host must be loopback or match the configured bind host.
//   - Even when --allow-remote is true, a loopback peer (127.0.0.1 / ::1) must present a
//     loopback Host or the configured bind host so a hostile page cannot DNS-rebind to
//     loopback and bypass remote authentication.
func (s *Server) requireHostGuard(w http.ResponseWriter, r *http.Request) bool {
	dec := admission.Decide(admission.Input{
		Origin:                    s.requestOrigin(r),
		Action:                    admission.ActionHostGuard,
		AllowRemote:               s.cfg.AllowRemote,
		HostMatchesLoopbackOrBind: s.hostMatchesLoopbackOrBind(r),
	})
	if dec.Allowed {
		return true
	}
	writeJSONError(w, http.StatusForbidden, "invalid Host header (DNS rebinding refused)")
	return false
}

// RouteAudience specifies the authorization requirement attached directly to a
// registered mux handler (never inferred from URL string prefixes).
type RouteAudience int

const (
	// AudienceOwner is the default: requires a verified owner Bearer session.
	AudienceOwner RouteAudience = iota
	// AudienceSignedIn allows any verified signed-in person (owner, member, or guest);
	// each handler enforces its own per-principal World checks.
	AudienceSignedIn
	// AudiencePublic allows unauthenticated GET/HEAD (or POST for sign-in/sign-out) so browsers
	// can load the HTML shell, static bundles/assets, health, and sign-in/sign-out flows.
	AudiencePublic
	// AudienceShared lets any verified signed-in person read (GET/HEAD): the handler must limit the answer to what is
	// shared with them (readerOf). Every other method is the owner's.
	AudienceShared
	// AudienceChat lets any verified signed-in person in, for every method: the handler asks mayIn or mayInRun whether
	// they may do this in the chat it is about.
	AudienceChat
)

func (a RouteAudience) String() string {
	switch a {
	case AudienceOwner:
		return "owner"
	case AudienceSignedIn:
		return "signed-in"
	case AudiencePublic:
		return "public"
	case AudienceShared:
		return "shared"
	case AudienceChat:
		return "chat"
	default:
		return "owner"
	}
}

// RegisteredRoute describes one route registered on the server mux and its audience.
type RegisteredRoute struct {
	Pattern  string
	Audience RouteAudience
}

// isUnsafeRequestPath refuses any request whose raw/escaped path contains percent-encoded
// path separators or dots (%2f, %5c, %2e in any case), backslashes, NUL bytes, or whose
// cleaned path differs from itself (preventing path-normalization and encoded-prefix bypasses).
func isUnsafeRequestPath(r *http.Request) bool {
	raw := r.URL.RawPath
	if raw == "" {
		raw = r.URL.EscapedPath()
	}
	lower := strings.ToLower(raw)
	if strings.Contains(lower, "%2f") ||
		strings.Contains(lower, "%5c") ||
		strings.Contains(lower, "%2e") ||
		strings.Contains(lower, "%25") ||
		strings.Contains(lower, "%00") ||
		strings.Contains(r.URL.Path, "\\") ||
		strings.ContainsRune(r.URL.Path, '\x00') {
		return true
	}
	// Refuse uncleaned paths (e.g. //foo, /a/../b, /a/./b) while preserving a single trailing slash.
	p := r.URL.Path
	if p == "" {
		return true
	}
	cleaned := path.Clean(p)
	if strings.HasSuffix(p, "/") && cleaned != "/" {
		cleaned += "/"
	}
	return cleaned != p
}

func isPublicAuthPostPath(p string) bool {
	for _, prefix := range []string{"/_pig-roam/", "/_pi-roam/", "/_p4/"} {
		if strings.HasPrefix(p, prefix+"sign-in/") || strings.HasPrefix(p, prefix+"invite/") || p == prefix+"sign-out" {
			return true
		}
	}
	return false
}

// requireAudience enforces the route's declared RouteAudience directly inside the selected handler.
func (s *Server) requireAudience(w http.ResponseWriter, r *http.Request, audience RouteAudience) bool {
	if audience == AudiencePublic {
		// Public routes are only public for GET/HEAD, except sign-in/sign-out POSTs.
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			return true
		}
		if r.Method == http.MethodPost && isPublicAuthPostPath(r.URL.Path) {
			return true
		}
		// Non-GET/HEAD on any other public route falls through to owner check (or 405 from handler).
		audience = AudienceOwner
	}

	if audience == AudienceShared {
		audience = AudienceOwner
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			audience = AudienceSignedIn
		}
	}

	// Terminal WebSocket upgrades carry a single-use, 60s ticket minted by an already-authenticated
	// owner POST /api/terminals (which requires AudienceOwner + --allow-remote-terminal). Allow the
	// upgrade to reach handleTerminalWS so the ticket can be atomically verified and consumed.
	if audience == AudienceOwner &&
		r.Method == http.MethodGet &&
		strings.HasPrefix(r.URL.Path, "/api/terminals/") &&
		strings.HasSuffix(r.URL.Path, "/ws") &&
		strings.TrimSpace(r.URL.Query().Get("ticket")) != "" {
		return true
	}

	act := admission.ActionRouteOwner
	if audience == AudienceSignedIn || audience == AudienceChat {
		act = admission.ActionRouteSignedIn
	}
	dec := admission.Decide(admission.Input{
		Origin:        s.requestOrigin(r),
		Action:        act,
		AllowRemote:   s.cfg.AllowRemote,
		Auth:          s.requestAuthLevel(r),
		TrustedCaller: trustedCaller(r),
	})
	if dec.Allowed {
		return true
	}
	if dec.Reason == admission.ReasonOwnerRequired {
		writeJSONError(w, http.StatusForbidden, "owner access required")
		return false
	}
	if !s.signInWorks() {
		writeJSONError(w, http.StatusUnauthorized, s.signInOff())
		return false
	}
	writeJSONError(w, http.StatusUnauthorized, signInFirstMsg)
	return false
}

const (
	signInFirstMsg = "sign in first: open the link that `pig-roam owner-link` prints"
	signInOffMsg   = "signing in is not possible, because PiG Roam did not start fully; its log says why"
)

// trustedCaller says whether r needs no sign-in: only a call made inside this process does not, which names no address.
// Another program on this computer is not the owner. A variable, for the tests of what lies behind the sign-in.
var trustedCaller = func(r *http.Request) bool {
	if _, ok := transport.IdentityFromContext(r.Context()); ok {
		return false
	}
	return r.RemoteAddr == ""
}

func (s *Server) signInWorks() bool {
	return s.cfg.Runtime != nil && s.cfg.Runtime.SignInController() != nil && !s.cfg.Runtime.NeedsNode()
}

// signInOff says why nobody can sign in. Anyone may read it, so it names no folder of this computer.
func (s *Server) signInOff() string {
	if s.cfg.Runtime != nil && s.cfg.Runtime.NeedsNode() {
		return "this computer has no Node.js that PiG Roam can use. On it, run `pig-roam setup`, then start PiG Roam again"
	}
	return signInOffMsg
}

// principalOf returns who r is signed in as, nil for nobody.
func (s *Server) principalOf(r *http.Request) *base.P4Principal {
	if !s.signInWorks() {
		return nil
	}
	if _, principal, err := s.cfg.Runtime.SignInController().AuthenticateHTTP(r.Context(), r); err == nil {
		return principal
	}
	return nil
}

// isOwner says whether r comes from the owner.
func (s *Server) isOwner(r *http.Request) bool {
	if principal := s.principalOf(r); principal != nil {
		return s.isOwnerPrincipal(principal)
	}
	return trustedCaller(r)
}

// readerOf says who reads, on a route of AudienceShared: all is true for an owner, and anybody else gets only what is
// shared with them. It answers the request itself, and returns ok false, for a sign-in that ended since the route let
// the request in.
func (s *Server) readerOf(w http.ResponseWriter, r *http.Request) (reader things.Caller, all, ok bool) {
	reader, _, ok = s.callerForRequest(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, signInFirstMsg)
		return things.Caller{}, false, false
	}
	return reader, s.cfg.Runtime.ThingsWorld().IsOwner(reader.Person), true
}

// requireRemoteAuth checks owner audience for legacy callers (e.g. direct handler calls in tests).
func (s *Server) requireRemoteAuth(w http.ResponseWriter, r *http.Request) bool {
	return s.requireAudience(w, r, AudienceOwner)
}

func (s *Server) isOwnerPrincipal(p *base.P4Principal) bool {
	if p == nil || p.Kind != "person" || s.cfg.Runtime == nil {
		return false
	}
	w := s.cfg.Runtime.ThingsWorld()
	if w == nil {
		return false
	}
	return w.IsOwner(string(p.Person))
}

func (s *Server) callerCanSend(r *http.Request) (canSend bool, person string, status int, errMsg string) {
	if principal := s.principalOf(r); principal != nil {
		if s.isOwnerPrincipal(principal) {
			return true, string(principal.Person), 0, ""
		}
		return false, string(principal.Person), http.StatusForbidden, readOnlyMsg
	}
	if trustedCaller(r) {
		return true, "", 0, ""
	}
	return false, "", http.StatusUnauthorized, signInFirstMsg
}

func (s *Server) handleSessionPermissions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	canSend, person, status, msg := s.callerCanSend(r)
	if !canSend && status == http.StatusUnauthorized {
		writeJSONError(w, status, msg)
		return
	}
	isOwner := canSend
	if chat := strings.TrimSpace(r.URL.Query().Get("conversationId")); !isOwner && chat != "" {
		canSend = s.sharedAccess(r.Context(), r, chat) >= runtime.MaySend
	}
	resp := map[string]any{
		"ok":       true,
		"canSend":  canSend,
		"readOnly": !canSend,
		"isOwner":  isOwner,
	}
	if person != "" {
		resp["person"] = person
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) guardMutation(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			if !s.requireHostGuard(w, r) {
				return
			}
		default:
			if !s.requireMutationGuard(w, r) {
				return
			}
		}
		next(w, r)
	}
}

// wrapAPIHostGuard wraps the server mux so every request is Host-checked against DNS rebinding,
// rejects unsafe/encoded paths before routing, rejects cross-origin requests, and enforces
// same-origin Origin on WebSocket upgrades. Per-route audience authorization is enforced by the
// wrapper attached directly to each registered mux handler in registerRoute.
func (s *Server) wrapAPIHostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.requireHostGuard(w, r) {
			return
		}
		if isUnsafeRequestPath(r) {
			writeJSONError(w, http.StatusForbidden, "invalid request path")
			return
		}
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin != "" && !sameRequestOrigin(r, origin) {
			writeJSONError(w, http.StatusForbidden, "cross-origin request refused")
			return
		}
		if r.URL.Path == "/chord" || strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
			// WebSocket upgrades bypass CORS; require an explicit same-origin Origin header
			// (non-empty and matching r.Host or the verified transport origin) so hostile pages cannot hijack /chord.
			if origin == "" || !sameRequestOrigin(r, origin) {
				writeJSONError(w, http.StatusForbidden, "same-origin Origin header required for WebSocket upgrade")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// requireMutationGuard enforces PiG Roam's Host (DNS rebinding), Content-Type, same-origin
// (Origin / Sec-Fetch-Site CSRF), and remote-authentication rules on mutating endpoints.
func (s *Server) requireMutationGuard(w http.ResponseWriter, r *http.Request) bool {
	if !s.requireHostGuard(w, r) {
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	secFetch := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
	if origin != "" {
		if !sameRequestOrigin(r, origin) {
			writeJSONError(w, http.StatusForbidden, "cross-origin mutation refused")
			return false
		}
	} else if secFetch != "" {
		if secFetch != "same-origin" {
			writeJSONError(w, http.StatusForbidden, "cross-site mutation refused")
			return false
		}
	} else if isBrowserUserAgent(r.Header.Get("User-Agent")) {
		writeJSONError(w, http.StatusForbidden, "Origin or Sec-Fetch-Site: same-origin header required")
		return false
	}
	// Content-Type check: mutating endpoints require application/json (or multipart/form-data
	// on /api/attachments). Empty-body DELETE/POST calls without Content-Type are allowed only
	// when ContentLength == 0 so non-JSON text/plain CSRF forms are always refused.
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if semi := strings.IndexByte(ct, ';'); semi >= 0 {
		ct = strings.TrimSpace(ct[:semi])
	}
	allowMultipart := r.URL.Path == "/api/attachments"
	if ct != "" {
		validCT := ct == "application/json" || (allowMultipart && ct == "multipart/form-data")
		if !validCT {
			writeJSONError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
			return false
		}
	} else if r.ContentLength > 0 || (r.ContentLength == -1 && r.Body != nil && r.Body != http.NoBody) {
		if r.Method != http.MethodDelete {
			writeJSONError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
			return false
		}
	}
	return true
}

func isBrowserUserAgent(ua string) bool {
	u := strings.ToLower(ua)
	return strings.Contains(u, "mozilla/") || strings.Contains(u, "chrome/") || strings.Contains(u, "safari/") || strings.Contains(u, "firefox/") || strings.Contains(u, "edg/")
}

func extractHostname(hostport string) string {
	if hostport == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return strings.Trim(h, "[]")
	}
	return strings.Trim(hostport, "[]")
}

// sameRequestOrigin compares a browser Origin header against the authoritative
// verified transport origin when present in request context, rather than any
// client-supplied forwarding headers, and otherwise falls back to r.Host.
func sameRequestOrigin(r *http.Request, origin string) bool {
	if id, ok := transport.IdentityFromContext(r.Context()); ok {
		if verified := transport.CanonicalOrigin(id.Origin); verified != "" {
			return transport.MatchesVerifiedOrigin(origin, verified)
		}
	}
	return sameOriginHost(origin, r.Host)
}

func sameOriginHost(origin, reqHost string) bool {
	if strings.EqualFold(origin, "null") {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	if reqHost == "" {
		return isLoopbackHost(u.Hostname())
	}
	return strings.EqualFold(u.Host, reqHost)
}
func (s *Server) handleChatPending(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	runID := strings.TrimSpace(r.URL.Query().Get("runId"))
	if !s.mayInRun(w, r, runID, runtime.MayRead) {
		return
	}
	pending := s.runner.PendingRequests(runID)
	writeJSON(w, http.StatusOK, map[string]any{
		"pending": pending,
		"count":   len(pending),
	})
}

func (s *Server) handleChatRespond(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.requireMutationGuard(w, r) {
		return
	}
	var req struct {
		RunID  string         `json:"runId"`
		ID     string         `json:"id"`
		Choice string         `json:"choice"`
		Reason string         `json:"reason"`
		Answer any            `json:"answer"`
		Values map[string]any `json:"values"`
		Cancel bool           `json:"cancel"`
	}
	if !decodeJSON(w, r, 256*1024, &req) {
		return
	}
	if strings.TrimSpace(req.ID) == "" {
		writeJSONError(w, http.StatusBadRequest, "id is required")
		return
	}
	if !s.mayInRun(w, r, strings.TrimSpace(req.RunID), runtime.MaySend) {
		return
	}
	err := s.runner.Respond(strings.TrimSpace(req.RunID), strings.TrimSpace(req.ID), harness.InteractiveResponse{
		Choice: strings.TrimSpace(req.Choice),
		Reason: strings.TrimSpace(req.Reason),
		Answer: req.Answer,
		Values: req.Values,
		Cancel: req.Cancel,
	})
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		s.writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true,
		"id": strings.TrimSpace(req.ID),
	})
}

func (s *Server) handleDurableConversationArchive(w http.ResponseWriter, r *http.Request, convID string) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.requireMutationGuard(w, r) {
		return
	}
	var req struct {
		Archived *bool `json:"archived"`
	}
	if r.Body != nil {
		if !decodeOptional(w, r, 16*1024, &req) {
			return
		}
	}
	archived := true
	if req.Archived != nil {
		archived = *req.Archived
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	conv, err := s.cfg.Runtime.ArchiveDurableConversation(ctx, convID, archived)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		} else if strings.Contains(err.Error(), "invalid") {
			status = http.StatusBadRequest
		}
		s.writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"conversation": conv,
	})
}

func (s *Server) handleDurableConversationPin(w http.ResponseWriter, r *http.Request, convID string) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.requireMutationGuard(w, r) {
		return
	}
	var req struct {
		Pinned *bool `json:"pinned"`
	}
	if r.Body != nil {
		if !decodeOptional(w, r, 16*1024, &req) {
			return
		}
	}
	pinned := true
	if req.Pinned != nil {
		pinned = *req.Pinned
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	conv, err := s.cfg.Runtime.PinDurableConversation(ctx, convID, pinned)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		} else if strings.Contains(err.Error(), "invalid") {
			status = http.StatusBadRequest
		}
		s.writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"conversation": conv,
	})
}

func (s *Server) handleDurableConversationCompact(w http.ResponseWriter, r *http.Request, convID string) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.requireMutationGuard(w, r) {
		return
	}
	var req struct {
		Summary string `json:"summary"`
	}
	if r.Body != nil {
		if !decodeOptional(w, r, 64*1024, &req) {
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	entry, err := s.cfg.Runtime.CompactDurableConversation(ctx, convID, req.Summary)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		} else if strings.Contains(err.Error(), "invalid") {
			status = http.StatusBadRequest
		}
		s.writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"conversationId": convID,
		"entry":          entry,
	})
}

// handlePluginAsset serves static files from <pluginDir>/assets/* under
// GET /plugins/<pluginName>/assets/<relPath> (supporting scoped @scope/name too).
func (s *Server) handlePluginAsset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	// Only static files under /plugins/<pluginName>/assets/<relPath> are public;
	// any other /plugins/* path requires owner auth.
	rawRest := strings.TrimPrefix(r.URL.Path, "/plugins/")
	const marker = "/assets/"
	idx := strings.Index(rawRest, marker)
	if idx <= 0 || idx+len(marker) >= len(rawRest) {
		if !s.requireAudience(w, r, AudienceOwner) {
			return
		}
		http.NotFound(w, r)
		return
	}
	if s.cfg.Runtime == nil {
		http.NotFound(w, r)
		return
	}
	pluginID := rawRest[:idx]
	relPath := rawRest[idx+len(marker):]
	if pluginID == "" || relPath == "" {
		http.NotFound(w, r)
		return
	}
	// Reject explicit traversal segments before hitting the filesystem.
	for _, seg := range strings.Split(strings.ReplaceAll(relPath, "\\", "/"), "/") {
		if seg == ".." {
			writeJSONError(w, http.StatusForbidden, "asset path escapes plugin assets directory")
			return
		}
	}

	assetPath, err := s.cfg.Runtime.PluginAssetPath(pluginID, relPath)
	if err != nil {
		switch {
		case strings.Contains(err.Error(), "escapes"):
			writeJSONError(w, http.StatusForbidden, err.Error())
		case errors.Is(err, os.ErrNotExist):
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
		return
	}

	if ct := pluginAssetContentType(assetPath); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	servePluginAsset(w, r, assetPath)
}

// maxInMemoryPluginAsset bounds what servePluginAsset reads into memory.
const maxInMemoryPluginAsset = 32 << 20

// servePluginAsset sends a plugin's asset without keeping the file open while
// the response is written. On Windows an open file cannot be deleted, so a
// plugin directory could not be removed or replaced while a browser was still
// fetching one of its fonts or stylesheets. Larger files are streamed.
func servePluginAsset(w http.ResponseWriter, r *http.Request, assetPath string) {
	info, err := os.Stat(assetPath)
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	if info.Size() > maxInMemoryPluginAsset {
		http.ServeFile(w, r, assetPath)
		return
	}
	data, err := os.ReadFile(assetPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, filepath.Base(assetPath), info.ModTime(), bytes.NewReader(data))
}

func pluginAssetContentType(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".ttf":
		return "font/ttf"
	case ".otf":
		return "font/otf"
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".ico":
		return "image/x-icon"
	case ".txt", ".md", ".license":
		return "text/plain; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	default:
		if ct := mime.TypeByExtension(filepath.Ext(path)); ct != "" {
			return ct
		}
		return ""
	}
}
