package ai

// Ports packages/ai/src/auth/oauth/callback-server.ts.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/internal/nodeurl"
)

// OAuthCallbackServerOptions configures the loopback redirect handler shared by the browser sign-in flows.
type OAuthCallbackServerOptions[T any] struct {
	// ProviderName is used on the browser page, for example "OpenAI".
	ProviderName string
	// Host is the address to listen on.
	Host string
	// Port is the port to listen on; 0 picks a free port.
	Port int
	Path string
	// RedirectHost is the host in the redirect URI when it differs from Host, for example "localhost".
	RedirectHost string
	// State is the expected state parameter. Nil skips the check for providers that send none.
	State *string
	// Complete finishes the sign-in with the received code before the browser page is sent, so the page can show
	// exchange failures. Its context is the one passed to StartOAuthCallbackServer.
	Complete func(ctx context.Context, code string) (T, error)
	// CompleteWithRedirect is Complete with the server's RedirectURI passed as the third argument.
	// When non-nil, it takes precedence over Complete.
	CompleteWithRedirect func(ctx context.Context, code, redirectURI string) (T, error)
	// Timeout ends the wait with an error. Zero means no timeout.
	Timeout time.Duration
}

// oauthCallbackHeaderTimeout is the loopback servers' request-header deadline. Node's http.Server enforces its own
// default; Go's has none, and a silent local client must not hold a login server open.
const oauthCallbackHeaderTimeout = 10 * time.Second

type oauthCallbackServerCoreOptions struct {
	providerName         string
	host                 string
	port                 int
	path                 string
	redirectHost         string
	state                *string
	complete             func(ctx context.Context, code string) (any, error)
	completeWithRedirect func(ctx context.Context, code, redirectURI string) (any, error)
	timeout              time.Duration
}

type oauthCallbackServerCore struct {
	redirectURI string
	options     oauthCallbackServerCoreOptions
	ctx         context.Context
	server      *http.Server
	served      chan struct{}
	cancelStop  context.CancelFunc
	done        chan struct{}
	stopCtx     func() bool
	timer       *time.Timer
	mu          sync.Mutex
	claimed     bool
	settled     bool
	value       any
	hasValue    bool
	err         error
}

// OAuthCallbackServer waits for one browser redirect.
type OAuthCallbackServer[T any] struct {
	// RedirectURI is the URI the provider redirects the browser to.
	RedirectURI string

	core *oauthCallbackServerCore
}

func startOAuthCallbackServerCore(ctx context.Context, options oauthCallbackServerCoreOptions) (*oauthCallbackServerCore, error) {
	if ctx.Err() != nil {
		return nil, errors.New("Login cancelled")
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(options.host, strconv.Itoa(options.port)))
	if err != nil {
		return nil, err
	}
	address, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		_ = listener.Close()
		return nil, errors.New("OAuth callback server did not bind to TCP")
	}
	redirectHost := options.redirectHost
	if redirectHost == "" {
		redirectHost = options.host
	}
	if strings.Contains(redirectHost, ":") {
		redirectHost = "[" + redirectHost + "]"
	}
	s := &oauthCallbackServerCore{
		redirectURI: fmt.Sprintf("http://%s:%d%s", redirectHost, address.Port, options.path),
		options:     options,
		ctx:         ctx,
		served:      make(chan struct{}),
		done:        make(chan struct{}),
	}
	s.server = &http.Server{Handler: http.HandlerFunc(s.handle), ReadHeaderTimeout: oauthCallbackHeaderTimeout}
	go func() {
		defer close(s.served)
		_ = s.server.Serve(listener) // returns when Close shuts the server down
	}()
	// finish reads both under the lock, so a watcher that fires at once waits for the assignments.
	s.mu.Lock()
	s.stopCtx = context.AfterFunc(ctx, func() { s.finish(nil, false, errors.New("Login cancelled")) })
	if options.timeout > 0 {
		s.timer = time.AfterFunc(options.timeout, func() { s.finish(nil, false, fmt.Errorf("%s sign-in timed out", options.providerName)) })
	}
	s.mu.Unlock()
	return s, nil
}

// StartOAuthCallbackServer listens for the provider's redirect. Cancelling ctx ends the wait with "Login cancelled".
func StartOAuthCallbackServer[T any](ctx context.Context, options OAuthCallbackServerOptions[T]) (*OAuthCallbackServer[T], error) {
	var complete func(context.Context, string) (any, error)
	if options.Complete != nil {
		fn := options.Complete
		complete = func(ctx context.Context, code string) (any, error) { return fn(ctx, code) }
	}
	var completeWithRedirect func(context.Context, string, string) (any, error)
	if options.CompleteWithRedirect != nil {
		fn := options.CompleteWithRedirect
		completeWithRedirect = func(ctx context.Context, code, redirectURI string) (any, error) { return fn(ctx, code, redirectURI) }
	}
	core, err := startOAuthCallbackServerCore(ctx, oauthCallbackServerCoreOptions{
		providerName:         options.ProviderName,
		host:                 options.Host,
		port:                 options.Port,
		path:                 options.Path,
		redirectHost:         options.RedirectHost,
		state:                options.State,
		complete:             complete,
		completeWithRedirect: completeWithRedirect,
		timeout:              options.Timeout,
	})
	if err != nil {
		return nil, err
	}
	return &OAuthCallbackServer[T]{RedirectURI: core.redirectURI, core: core}, nil
}

// finish settles the wait once. A nil value with hasValue false is the cancelled outcome.
func (s *oauthCallbackServerCore) finish(value any, hasValue bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.settled {
		return
	}
	s.settled = true
	if s.timer != nil {
		s.timer.Stop()
	}
	if s.stopCtx != nil {
		s.stopCtx()
	}
	if hasValue {
		s.value, s.hasValue = value, true
	}
	s.err = err
	close(s.done)
}

func (s *oauthCallbackServerCore) sendPage(w http.ResponseWriter, status int, html string) {
	writeOAuthPage(w, status, html)
}

// writeOAuthPage sends a complete response before returning. Node's response.end() reaches the socket before the
// server closes its connections; Go buffers until the handler returns, so an immediate Close would drop the page.
func writeOAuthPage(w http.ResponseWriter, status int, html string) { writePage(w, status, html, true) }

// writePage is writeOAuthPage with the cache-control header optional.
func writePage(w http.ResponseWriter, status int, html string, noStore bool) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(html)))
	if noStore {
		w.Header().Set("Cache-Control", "no-store")
	}
	w.Header().Set("Connection", "close")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(html))
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
}

// requestPathAndQuery is the pathname and search parameters of new URL(request.url, base); a request target `new URL` rejects has neither.
func requestPathAndQuery(r *http.Request, base string) (string, url.Values) {
	resolved, err := nodeurl.ResolveURL(r.RequestURI, base)
	if err != nil {
		return "", url.Values{}
	}
	return resolved.Pathname, nodeurl.SearchParams(resolved.Query)
}

func (s *oauthCallbackServerCore) handle(w http.ResponseWriter, r *http.Request) {
	// callback-server.ts parses request.url with new URL(url, "http://localhost"): the pathname stays percent-encoded,
	// dot segments (including "%2e") and backslashes resolve, and a leading "//" names an authority.
	pathname, query := requestPathAndQuery(r, "http://localhost")
	if r.Method != http.MethodGet || pathname != s.options.path {
		s.sendPage(w, http.StatusNotFound, OAuthErrorHTML("Callback route not found.", ""))
		return
	}
	if s.options.state != nil && query.Get("state") != *s.options.state {
		s.sendPage(w, http.StatusBadRequest, OAuthErrorHTML("State mismatch.", ""))
		return
	}
	s.mu.Lock()
	unavailable := s.claimed || s.settled
	s.mu.Unlock()
	if unavailable {
		s.sendPage(w, http.StatusConflict, OAuthErrorHTML("This sign-in has already been handled.", ""))
		return
	}
	providerName := s.options.providerName
	if failure := query.Get("error"); failure != "" {
		description := failure
		if values, present := query["error_description"]; present {
			description = values[0]
		}
		s.sendPage(w, http.StatusBadRequest, OAuthErrorHTML(providerName+" authorization failed.", description))
		s.finish(nil, false, fmt.Errorf("%s authorization failed: %s", providerName, description))
		return
	}
	code := query.Get("code")
	if code == "" {
		s.sendPage(w, http.StatusBadRequest, OAuthErrorHTML("Missing authorization code.", ""))
		return
	}
	s.mu.Lock()
	if s.claimed || s.settled {
		s.mu.Unlock()
		s.sendPage(w, http.StatusConflict, OAuthErrorHTML("This sign-in has already been handled.", ""))
		return
	}
	s.claimed = true
	s.mu.Unlock()
	var value any
	var err error
	if s.options.completeWithRedirect != nil {
		value, err = s.options.completeWithRedirect(s.ctx, code, s.redirectURI)
	} else {
		value, err = s.options.complete(s.ctx, code)
	}
	if err != nil {
		s.sendPage(w, http.StatusBadGateway, OAuthErrorHTML(providerName+" sign-in failed.", err.Error()))
		s.finish(nil, false, err)
		return
	}
	s.sendPage(w, http.StatusOK, OAuthSuccessHTML("Signed in to "+providerName+". You may now close this page."))
	s.finish(value, true, nil)
}

func (s *oauthCallbackServerCore) wait() (any, bool, error) {
	<-s.done
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.value, s.hasValue, s.err
}

func (s *oauthCallbackServerCore) cancel() {
	s.mu.Lock()
	claimed := s.claimed
	s.mu.Unlock()
	if !claimed {
		s.finish(nil, false, nil)
	}
}

func (s *oauthCallbackServerCore) close() {
	if s.cancelStop != nil {
		s.cancelStop()
		s.finish(nil, false, errors.New("OAuth redirect closed"))
		return
	}
	s.finish(nil, false, errors.New("OAuth callback server closed"))
	if s.server != nil {
		_ = s.server.Close()
	}
	if s.served != nil {
		<-s.served
	}
}

// AppOAuthRedirectOptions configures CatchOAuthRedirectInApp.
type AppOAuthRedirectOptions[T any] struct {
	// ProviderName is used in error messages, for example "Radius".
	ProviderName string
	Accepts      AuthRedirectAccepts
	// State is the expected state parameter. Nil skips the check when the provider sends none.
	State *string
	// Complete finishes the sign-in with the received code and the app's redirect URI.
	Complete func(ctx context.Context, code, redirectURI string) (T, error)
}

// CatchOAuthRedirectInApp asks the app to catch the browser's redirect (AuthInteraction.CatchRedirect).
// Returns (nil, nil) when the app has no catcher or cannot catch this request; the flow then starts its own
// callback server. The result behaves as an OAuthCallbackServer so WaitForCallbackOrManualInput races it
// against the pasted redirect URL.
func CatchOAuthRedirectInApp[T any](
	ctx context.Context,
	catchRedirect func(ctx context.Context, request AuthRedirectRequest) (*AuthRedirect, error),
	options AppOAuthRedirectOptions[T],
) (*OAuthCallbackServer[T], error) {
	if catchRedirect == nil {
		return nil, nil
	}
	stopCtx, cancelStop := context.WithCancel(ctx)
	redirect, err := catchRedirect(stopCtx, AuthRedirectRequest{Accepts: options.Accepts, State: options.State})
	if err != nil {
		cancelStop()
		return nil, err
	}
	if redirect == nil {
		cancelStop()
		return nil, nil
	}
	core := &oauthCallbackServerCore{
		redirectURI: redirect.URI,
		ctx:         ctx,
		cancelStop:  cancelStop,
		done:        make(chan struct{}),
	}
	core.mu.Lock()
	core.stopCtx = context.AfterFunc(stopCtx, func() {
		if ctx.Err() != nil {
			core.finish(nil, false, errors.New("Login cancelled"))
		} else {
			core.finish(nil, false, errors.New("OAuth redirect closed"))
		}
	})
	core.mu.Unlock()
	go func() {
		defer cancelStop()
		address, err := redirect.Wait(stopCtx)
		if err != nil {
			core.finish(nil, false, err)
			return
		}
		core.mu.Lock()
		if core.settled {
			core.mu.Unlock()
			return
		}
		core.claimed = true
		core.mu.Unlock()
		code, err := AuthorizationCodeFromRedirect(address, options.ProviderName, options.State)
		if err != nil {
			core.finish(nil, false, err)
			return
		}
		value, err := options.Complete(ctx, code, redirect.URI)
		if err != nil {
			core.finish(nil, false, err)
			return
		}
		core.finish(value, true, nil)
	}()
	return &OAuthCallbackServer[T]{RedirectURI: redirect.URI, core: core}, nil
}

// AuthorizationCodeFromRedirect extracts the authorization code from the address the browser was sent back to,
// caught by the app or pasted by the user. Fails when the address is not a valid URL, carries a different state
// than expected (when non-nil), carries a provider error, or has no code.
func AuthorizationCodeFromRedirect(address, providerName string, state *string) (string, error) {
	parsed, err := nodeurl.ParseURL(strings.TrimSpace(address))
	if err != nil {
		return "", errors.New("Expected the full address from the browser's address bar")
	}
	query := nodeurl.SearchParams(parsed.Query)
	if state != nil && query.Get("state") != *state {
		return "", errors.New("State mismatch")
	}
	if authErr := query.Get("error"); authErr != "" {
		description := authErr
		if values, present := query["error_description"]; present {
			description = values[0]
		}
		return "", fmt.Errorf("%s authorization failed: %s", providerName, description)
	}
	code := query.Get("code")
	if code == "" {
		return "", errors.New("Missing authorization code")
	}
	return code, nil
}

// Wait returns the result of Complete, or ok=false after Cancel. It fails when the provider redirects with an error,
// Complete fails, the context ends or the timeout elapses.
func (s *OAuthCallbackServer[T]) Wait() (value T, ok bool, err error) {
	raw, ok, err := s.core.wait()
	if ok && raw != nil {
		value = raw.(T)
	}
	return value, ok, err
}

// Cancel stops waiting for the browser unless a callback is already being completed.
func (s *OAuthCallbackServer[T]) Cancel() { s.core.cancel() }

// Close fails a pending wait, stops the listener and drops every connection (callback-server.ts:145-148). Node's
// server.close() also closes idle connections, so a browser's spare connection cannot keep the server alive past its
// login; http.Server.Close additionally ends a connection whose Complete is still running.
func (s *OAuthCallbackServer[T]) Close() { s.core.close() }

// OAuthCallbackOrManualInput is the outcome of WaitForCallbackOrManualInput: the callback result or the pasted input.
type OAuthCallbackOrManualInput[T any] struct {
	// Callback is true when the browser callback completed the sign-in.
	Callback bool
	Value    T
	Input    string
}

func waitForCallbackOrManualInputCore(ctx context.Context, interaction AuthInteraction, callback *oauthCallbackServerCore, prompt AuthManualCodePrompt) (isCallback bool, value any, input string, err error) {
	if interaction.Prompt == nil {
		return false, nil, "", errors.New("manual code input is unavailable")
	}
	// The callback server owns cancellation of the parent context: it ends the wait with "Login cancelled". The manual
	// prompt ends when this wait does, as upstream aborts its own controller in finally. Without a callback server the
	// parent context also ends the prompt, since nothing else would.
	promptParent := ctx
	if callback != nil {
		promptParent = context.WithoutCancel(ctx)
	}
	manualCtx, cancelManual := context.WithCancel(promptParent)
	var mu sync.Mutex
	var manualInput string
	var manualErr error
	manualDone := make(chan struct{})
	go func() {
		defer close(manualDone)
		in, promptErr := interaction.Prompt(manualCtx, prompt)
		mu.Lock()
		manualInput, manualErr = in, promptErr
		mu.Unlock()
		if callback != nil {
			callback.cancel()
		}
	}()
	defer func() {
		cancelManual()
		<-manualDone
	}()
	manualFailure := func() error {
		mu.Lock()
		defer mu.Unlock()
		return manualErr
	}
	if callback != nil {
		val, ok, waitErr := callback.wait()
		if waitErr != nil {
			return false, nil, "", waitErr
		}
		if err := manualFailure(); err != nil {
			return false, nil, "", err
		}
		if ok {
			return true, val, "", nil
		}
	}
	<-manualDone
	if err := manualFailure(); err != nil {
		return false, nil, "", err
	}
	mu.Lock()
	defer mu.Unlock()
	return false, nil, manualInput, nil
}

// WaitForCallbackOrManualInput waits for the browser callback, or for the user to paste the code or redirect URL when
// the browser cannot reach the loopback server (for example over SSH). Without a callback server only the manual prompt
// is used. The manual prompt's context ends, and the prompt is joined, before it returns.
func WaitForCallbackOrManualInput[T any](ctx context.Context, interaction AuthInteraction, callback *OAuthCallbackServer[T], prompt AuthManualCodePrompt) (OAuthCallbackOrManualInput[T], error) {
	var core *oauthCallbackServerCore
	if callback != nil {
		core = callback.core
	}
	isCallback, raw, input, err := waitForCallbackOrManualInputCore(ctx, interaction, core, prompt)
	if err != nil {
		return OAuthCallbackOrManualInput[T]{}, err
	}
	if isCallback {
		var value T
		if raw != nil {
			value = raw.(T)
		}
		return OAuthCallbackOrManualInput[T]{Callback: true, Value: value}, nil
	}
	return OAuthCallbackOrManualInput[T]{Input: input}, nil
}

// oauthCallbackHost is where the browser sign-in flows listen: PI_OAUTH_CALLBACK_HOST, or the IPv4 loopback address.
func oauthCallbackHost() string {
	return firstNonEmptyString(os.Getenv("PI_OAUTH_CALLBACK_HOST"), "127.0.0.1")
}

// manualCodeInteraction answers a flow's manual_code prompt with the caller's manual-code callbacks. A callback without
// a context cannot be interrupted, so it runs on its own goroutine and its result is dropped when the prompt's context
// ends first. Without any callback the prompt stays open until its context ends.
func manualCodeInteraction(callbacks OAuthLoginCallbacks) AuthInteraction {
	return AuthInteraction{Notify: func(AuthEvent) {}, Prompt: func(ctx context.Context, prompt AuthPrompt) (string, error) {
		if manual, ok := prompt.(AuthManualCodePrompt); ok && callbacks.OnManualCodePromptContext != nil {
			return callbacks.OnManualCodePromptContext(ctx, manual)
		}
		if callbacks.OnManualCodeInputContext != nil {
			return callbacks.OnManualCodeInputContext(ctx)
		}
		if callbacks.OnManualCodeInput == nil {
			<-ctx.Done()
			return "", context.Cause(ctx)
		}
		type manualInput struct {
			value string
			err   error
		}
		input := make(chan manualInput, 1)
		go func() {
			value, err := callbacks.OnManualCodeInput()
			input <- manualInput{value, err}
		}()
		select {
		case result := <-input:
			return result.value, result.err
		case <-ctx.Done():
			return "", context.Cause(ctx)
		}
	}}
}
