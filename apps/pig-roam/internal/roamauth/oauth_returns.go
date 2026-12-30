package roamauth

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
)

// OAuthReturn is a browser's returned authorization code and state, with the issuer when the provider sent one.
// Upstream: apps/p4/plugins/auth/contract.server.ts (`OAuthReturn`).
type OAuthReturn struct {
	Code  string `json:"code"`
	State string `json:"state"`
	ISS   string `json:"iss,omitempty"`
}

// OAuthReturnStatus is the outcome of delivering an OAuth callback request.
// Upstream: apps/p4/plugins/auth/contract.server.ts (`OAuthReturnHandler.receive`).
type OAuthReturnStatus string

const (
	OAuthReturnInvalid  OAuthReturnStatus = "invalid"
	OAuthReturnDenied   OAuthReturnStatus = "denied"
	OAuthReturnReceived OAuthReturnStatus = "received"
)

// OAuthAuthorization identifies a pending OAuth authorization request.
type OAuthAuthorization struct {
	State       string
	RedirectURL string
}

// OAuthReturnRequest describes an incoming OAuth redirect request by its transport origin, exact path, and query.
// Provide either RawQuery (parsed strictly, rejecting malformed percent-encoding and duplicate keys) or Query.
type OAuthReturnRequest struct {
	Origin   string
	Path     string
	RawQuery string
	Query    url.Values
}

// OAuthReturnWait is a pending wait for one OAuth browser return.
// Response yields *OAuthReturn (non-nil on success, nil on denial/close/abort) and is closed on settlement.
type OAuthReturnWait struct {
	Response <-chan *OAuthReturn
	done     chan struct{}
	result   *OAuthReturn
	closeFn  func()
}

// Close cancels this handle's wait (never affecting any later wait registered for the same state).
func (w *OAuthReturnWait) Close() {
	if w != nil && w.closeFn != nil {
		w.closeFn()
	}
}

// Wait blocks until the return settles and returns the delivered OAuthReturn (or nil if denied, closed, or aborted).
func (w *OAuthReturnWait) Wait() *OAuthReturn {
	if w == nil {
		return nil
	}
	<-w.done
	return w.result
}

// OAuthReturnHandler is the server-only handle for expecting and delivering one browser return.
// Upstream: apps/p4/plugins/auth/contract.server.ts (`OAuthReturnHandler`).
type OAuthReturnHandler interface {
	Expect(ctx context.Context, authorization OAuthAuthorization) (*OAuthReturnWait, error)
	Receive(request OAuthReturnRequest) OAuthReturnStatus
}

type pendingOAuthReturn struct {
	origin string
	path   string
	ctx    context.Context
	finish func(*OAuthReturn)
}

// OAuthReturns delivers an OAuth authorization response once to the server facet's matching, still-running attempt.
// Upstream: apps/p4/plugins/auth/oauth-returns.ts (`OAuthReturns`).
type OAuthReturns struct {
	mu      sync.Mutex
	pending map[string]*pendingOAuthReturn
}

// NewOAuthReturns creates an empty OAuthReturns receiver.
func NewOAuthReturns() *OAuthReturns {
	return &OAuthReturns{
		pending: make(map[string]*pendingOAuthReturn),
	}
}

// Expect registers fresh state before showing the authorization URL.
// Closing the returned wait or cancelling ctx settles the wait with nil.
// Upstream: apps/p4/plugins/auth/oauth-returns.ts (`expect`).
func (r *OAuthReturns) Expect(ctx context.Context, auth OAuthAuthorization) (*OAuthReturnWait, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		ch := make(chan *OAuthReturn)
		close(ch)
		done := make(chan struct{})
		close(done)
		return &OAuthReturnWait{
			Response: ch,
			done:     done,
			closeFn:  func() {},
		}, nil
	}

	redirect, origin, path, err := parseRedirectURL(auth.RedirectURL)
	if err != nil || redirect == nil || origin == "null" {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("auth: OAuth redirect URL has no origin")
	}

	r.mu.Lock()
	if r.pending == nil {
		r.pending = make(map[string]*pendingOAuthReturn)
	}
	if _, exists := r.pending[auth.State]; exists {
		r.mu.Unlock()
		return nil, errors.New("auth: OAuth state is already pending")
	}

	ch := make(chan *OAuthReturn, 1)
	done := make(chan struct{})
	wait := &OAuthReturnWait{
		Response: ch,
		done:     done,
	}

	var stopAbort func() bool
	var entry *pendingOAuthReturn

	finish := func(result *OAuthReturn) {
		r.mu.Lock()
		// A handle may outlive its entry, but can never close another entry.
		if r.pending[auth.State] != entry {
			r.mu.Unlock()
			return
		}
		delete(r.pending, auth.State)
		r.mu.Unlock()

		if stopAbort != nil {
			stopAbort()
		}
		wait.result = result
		if result != nil {
			ch <- result
		}
		close(ch)
		close(done)
	}

	entry = &pendingOAuthReturn{
		origin: origin,
		path:   path,
		ctx:    ctx,
		finish: finish,
	}
	r.pending[auth.State] = entry
	r.mu.Unlock()

	closeFn := func() { finish(nil) }
	wait.closeFn = closeFn
	stopAbort = context.AfterFunc(ctx, closeFn)

	// Re-check cancellation in case ctx aborted concurrently with registration.
	if ctx.Err() != nil {
		closeFn()
	}

	return wait, nil
}

// Receive claims a well-formed return once using the transport's origin and exact pathname, not values from the query.
// Upstream: apps/p4/plugins/auth/oauth-returns.ts (`receive`).
func (r *OAuthReturns) Receive(req OAuthReturnRequest) OAuthReturnStatus {
	query := req.Query
	if req.RawQuery != "" {
		raw := strings.TrimPrefix(req.RawQuery, "?")
		parsed, err := url.ParseQuery(raw)
		if err != nil {
			return OAuthReturnInvalid
		}
		query = parsed
	}
	if query == nil {
		return OAuthReturnInvalid
	}
	for _, vals := range query {
		if len(vals) > 1 {
			return OAuthReturnInvalid
		}
	}

	state, hasState := queryParam(query, "state")
	code, hasCode := queryParam(query, "code")
	errVal, hasErr := queryParam(query, "error")
	iss, hasISS := queryParam(query, "iss")
	errDesc, hasErrDesc := queryParam(query, "error_description")
	errURI, hasErrURI := queryParam(query, "error_uri")

	if !hasState || state == "" || (hasCode && code == "") || (hasISS && iss == "") || (hasCode == hasErr) {
		return OAuthReturnInvalid
	}
	if !validOAuthError(errVal, hasErr, errDesc, hasErrDesc, errURI, hasErrURI) {
		return OAuthReturnInvalid
	}

	r.mu.Lock()
	pending := r.pending[state]
	if pending == nil || pending.ctx.Err() != nil || req.Origin != pending.origin || req.Path != pending.path {
		r.mu.Unlock()
		return OAuthReturnInvalid
	}
	r.mu.Unlock()

	if !hasCode {
		pending.finish(nil)
		return OAuthReturnDenied
	}
	ret := &OAuthReturn{
		Code:  code,
		State: state,
	}
	if hasISS {
		ret.ISS = iss
	}
	pending.finish(ret)
	return OAuthReturnReceived
}

func queryParam(q url.Values, key string) (string, bool) {
	vals, ok := q[key]
	if !ok || len(vals) == 0 {
		return "", false
	}
	return vals[0], true
}

func parseRedirectURL(raw string) (*url.URL, string, string, error) {
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() {
		return nil, "null", "", errors.New("auth: invalid OAuth redirect URL")
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https", "ws", "wss":
		if u.Host == "" {
			return u, "null", u.EscapedPath(), nil
		}
		host := strings.ToLower(u.Hostname())
		port := u.Port()
		if port != "" && !isDefaultPort(scheme, port) {
			if strings.Contains(host, ":") {
				host = "[" + host + "]"
			}
			host += ":" + port
		} else if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		path := u.EscapedPath()
		if path == "" {
			path = "/"
		}
		return u, scheme + "://" + host, path, nil
	default:
		return u, "null", u.EscapedPath(), nil
	}
}

func isDefaultPort(scheme, port string) bool {
	return ((scheme == "http" || scheme == "ws") && port == "80") ||
		((scheme == "https" || scheme == "wss") && port == "443")
}

// isErrorText checks RFC 6749 §4.1.2.1: printable ASCII (0x20..0x7E) without quotes (0x22) or backslashes (0x5C).
func isErrorText(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b < 0x20 || b > 0x7e || b == '"' || b == '\\' {
			return false
		}
	}
	return true
}

func validOAuthError(errVal string, hasErr bool, desc string, hasDesc bool, uri string, hasURI bool) bool {
	if !hasErr {
		return !hasDesc && !hasURI
	}
	if !isErrorText(errVal) || strings.TrimSpace(errVal) == "" {
		return false
	}
	if hasDesc && !isErrorText(desc) {
		return false
	}
	if hasURI {
		if !isErrorText(uri) || strings.Contains(uri, " ") || !canParseRelativeURL(uri) {
			return false
		}
	}
	return true
}

func canParseRelativeURL(raw string) bool {
	base, err := url.Parse("https://oauth.invalid")
	if err != nil {
		return false
	}
	_, err = base.Parse(raw)
	return err == nil
}
