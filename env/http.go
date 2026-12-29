package env

// Ports packages/env/src/http.ts

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/Pi-in-Go/PiG/internal/jsstring"
)

const (
	// httpMaxRedirects is the number of redirects Fetch follows before it fails, as Node's `fetch`.
	httpMaxRedirects = 20
	// httpMaxBody is the largest request body: a request body comes whole in one frame (16 MiB) beside its JSON.
	httpMaxBody = 16*1024*1024 - 64*1024
	// httpWindow is the bytes the program may send at the start of a body, as its `credit.rs` says.
	httpWindow = 1024 * 1024
	// httpGrantStep is how many taken bytes this side gathers before it grants them back.
	httpGrantStep = httpWindow / 4
)

// HttpRedirect controls how MachineHttp.Fetch handles HTTP redirect responses.
type HttpRedirect string

const (
	HttpRedirectFollow HttpRedirect = "follow"
	HttpRedirectManual HttpRedirect = "manual"
	HttpRedirectError  HttpRedirect = "error"
)

// OpenHttpOptions configure OpenHttp and NewConnectionFetch.
type OpenHttpOptions struct {
	// Env is added to the mode's environment (it inherits the machine's).
	Env map[string]string
}

// HttpFetchOptions configure one MachineHttp.Fetch or ConnectionFetch.Fetch call.
type HttpFetchOptions struct {
	// Method is the HTTP method; defaults to "GET".
	Method string
	// Headers are the request headers.
	Headers http.Header
	// Body is the optional request body; read whole before sending (at most httpMaxBody bytes).
	Body io.Reader
	// Redirect controls redirect handling: HttpRedirectFollow (default), HttpRedirectManual, or HttpRedirectError.
	Redirect HttpRedirect
}

// HttpResponse is the response of MachineHttp.Fetch or ConnectionFetch.Fetch.
type HttpResponse struct {
	Status     int
	Headers    http.Header
	Body       io.ReadCloser
	URL        string
	Redirected bool
}

// MachineHttp runs HTTP requests from a machine through `pi-env http`.
type MachineHttp struct {
	http  *Connection
	over  atomic.Bool
	ended chan struct{}
}

// Fetch sends an HTTP request from the machine; ctx cancels; init.Redirect follow (default) / manual / error is handled
// here.
func (m *MachineHttp) Fetch(ctx context.Context, rawURL string, init *HttpFetchOptions) (*HttpResponse, error) {
	if m.over.Load() {
		return nil, programEnded()
	}
	return fetchThrough(ctx, m.http, rawURL, init)
}

// Close ends the program; requests in flight fail.
func (m *MachineHttp) Close() {
	m.over.Store(true)
	//portlint:allow golifetime ends once the nested connection closes
	go m.http.Close()
}

// Ended returns a channel that is closed once the program has ended (closed, or the connection lost).
func (m *MachineHttp) Ended() <-chan struct{} {
	return m.ended
}

// ConnectionFetch is a fetch from the connection's machine, as a client normally uses it: it opens `pi-env http`
// (OpenHttp) at the first request, and opens it again for the next request after the program ended or a request failed
// as lost (the connection itself starts its daemon again as it does for every request). A request that failed is never
// sent again: its outcome is the caller's to judge. Close ends the program.
type ConnectionFetch struct {
	connection *Connection
	options    OpenHttpOptions

	mu      sync.Mutex
	current *openingHttp
	closed  bool
}

type openingHttp struct {
	done chan struct{}
	http *MachineHttp
	err  error
}

// NewConnectionFetch returns a ConnectionFetch for connection.
func NewConnectionFetch(connection *Connection, options ...OpenHttpOptions) *ConnectionFetch {
	var opts OpenHttpOptions
	if len(options) > 0 {
		opts = options[0]
	}
	return &ConnectionFetch{connection: connection, options: opts}
}

func (f *ConnectionFetch) forget(opening *openingHttp) {
	f.mu.Lock()
	if f.current == opening {
		f.current = nil
	}
	f.mu.Unlock()
	//portlint:allow golifetime ends once opening finishes and closes the forgotten program
	go func() {
		<-opening.done
		if opening.http != nil {
			opening.http.Close()
		}
	}()
}

func (f *ConnectionFetch) program() *openingHttp {
	f.mu.Lock()
	if f.current != nil {
		opening := f.current
		f.mu.Unlock()
		return opening
	}
	opening := &openingHttp{done: make(chan struct{})}
	f.current = opening
	f.mu.Unlock()

	//portlint:allow golifetime ends once OpenHttp settles and, if started, once the program ends
	go func() {
		//portlint:allow ctxbackground shared OpenHttp outlives any single caller's cancellation (http.ts:program)
		httpClient, err := OpenHttp(context.Background(), f.connection, f.options)
		opening.http, opening.err = httpClient, err
		close(opening.done)
		if err != nil {
			f.forget(opening)
			return
		}
		f.mu.Lock()
		closed := f.closed
		f.mu.Unlock()
		if closed {
			httpClient.Close()
			return
		}
		<-httpClient.Ended()
		f.forget(opening)
	}()
	return opening
}

// Fetch sends an HTTP request from the connection's machine, as MachineHttp.Fetch.
func (f *ConnectionFetch) Fetch(ctx context.Context, rawURL string, init *HttpFetchOptions) (*HttpResponse, error) {
	f.mu.Lock()
	closed := f.closed
	f.mu.Unlock()
	if closed {
		return nil, NewRemoteError(Json{"code": "unknown", "message": "Closed"})
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	opening := f.program()
	select {
	case <-opening.done:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if opening.err != nil {
		return nil, opening.err
	}
	resp, err := opening.http.Fetch(ctx, rawURL, init)
	if err != nil {
		if IsConnectionLost(err) {
			f.forget(opening)
		}
		return nil, err
	}
	return resp, nil
}

// Close ends the program; requests in flight fail, later ones too.
func (f *ConnectionFetch) Close() {
	f.mu.Lock()
	f.closed = true
	opening := f.current
	f.current = nil
	f.mu.Unlock()
	if opening != nil {
		//portlint:allow golifetime ends once opening finishes and closes the program
		go func() {
			<-opening.done
			if opening.http != nil {
				opening.http.Close()
			}
		}()
	}
}

// OpenHttp starts `pi-env http` on the connection's machine (the binary `hello` names as `exe`) through OpenProcess,
// as a nested Connection over its stdio.
//
// Requests leave from that machine (docs/http.md), so servers only it reaches (its `localhost`, a VPN it is in) answer.
// Once the program ended, requests fail as on a lost connection (IsConnectionLost): open it again, as NewConnectionFetch
// does. A daemon without `exe` in `hello`, or without the `process` feature, fails with code `not_supported`.
func OpenHttp(ctx context.Context, connection *Connection, options ...OpenHttpOptions) (*MachineHttp, error) {
	var opts OpenHttpOptions
	if len(options) > 0 {
		opts = options[0]
	}
	info, err := connection.Info(ctx)
	if err != nil {
		return nil, err
	}
	if info.Exe == "" || !slices.Contains(info.Features, "process") {
		return nil, NewRemoteError(Json{
			"code":    "not_supported",
			"message": "The pi-env daemon cannot start pi-env http; update it",
		})
	}
	m := &MachineHttp{ended: make(chan struct{})}
	var (
		mu      sync.Mutex
		program *RemoteProcess
		endOnce sync.Once
	)
	resolveEnded := func() {
		endOnce.Do(func() { close(m.ended) })
	}
	m.http = NewConnection(ConnectionOptions{
		Transport: func(transportCtx context.Context, token string, events TransportEvents) (Transport, error) {
			mu.Lock()
			already := program != nil || m.over.Load()
			mu.Unlock()
			if already {
				return nil, programEnded()
			}
			var decoder utf8Stream
			inherit := true
			started, err := OpenProcess(transportCtx, connection, ProcessOptions{
				Cwd:        info.Cwd,
				Argv:       []string{info.Exe, "http", "--token", token},
				Env:        opts.Env,
				InheritEnv: &inherit,
				OnStdout:   func(chunk []byte) { events.Data(chunk) },
				OnStderr: func(chunk []byte) {
					if text := decoder.write(chunk); text != "" {
						events.Log(text)
					}
				},
			})
			if err != nil {
				return nil, err
			}
			mu.Lock()
			program = started
			mu.Unlock()
			//portlint:allow golifetime ends when the remote process exits
			go func() {
				_, _ = started.Exited()
				if text := decoder.end(); text != "" {
					events.Log(text)
				}
				m.over.Store(true)
				events.End(errors.New("pi-env http ended"))
				resolveEnded()
			}()
			return &processTransport{process: started}, nil
		},
	})
	if _, err := m.http.Info(ctx); err != nil {
		m.Close()
		return nil, err
	}
	return m, nil
}

type processTransport struct {
	process *RemoteProcess
}

func (t *processTransport) Write(data []byte) {
	t.process.Write(data)
}

func (t *processTransport) Close() {
	t.process.Close()
	_, _ = t.process.Exited()
}

// programEnded is the error of a request after the program ended: like a lost connection, so callers open it again.
func programEnded() *RemoteError {
	return NewRemoteError(Json{"code": "unknown", "message": "pi-env http ended", "lost": true})
}

func isRedirectStatus(status int) bool {
	switch status {
	case 301, 302, 303, 307, 308:
		return true
	}
	return false
}

func isNullBodyStatus(status int) bool {
	return status == 204 || status == 205 || status == 304
}

func isFramingHeader(name string) bool {
	lower := jsstring.ToLower(name)
	return lower == "content-length" || lower == "transfer-encoding"
}

var (
	// httpBodyHeaders are request headers that describe the body, dropped when a redirect turns the request into a GET.
	httpBodyHeaders = []string{"Content-Type", "Content-Length", "Content-Encoding", "Content-Language", "Content-Location"}
	// httpCredentialHeaders are request headers dropped on a redirect to another origin, as Node's `fetch` drops them.
	httpCredentialHeaders = []string{"Authorization", "Proxy-Authorization", "Cookie", "Host"}
)

type httpExchange struct {
	method     string
	url        *url.URL
	headers    http.Header
	body       []byte
	redirected bool
}

func fetchThrough(ctx context.Context, httpConn *Connection, rawURL string, init *HttpFetchOptions) (*HttpResponse, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme == "" {
		return nil, fmt.Errorf("invalid URL %q", rawURL)
	}
	method := http.MethodGet
	redirectMode := HttpRedirectFollow
	headers := make(http.Header)
	var bodyReader io.Reader
	if init != nil {
		if init.Method != "" {
			method = jsstring.ToUpper(init.Method)
		}
		if init.Redirect != "" {
			redirectMode = init.Redirect
		}
		for k, vals := range init.Headers {
			headers[http.CanonicalHeaderKey(k)] = slices.Clone(vals)
		}
		bodyReader = init.Body
	}
	var body []byte
	if bodyReader != nil {
		body, err = readBodyWithContext(ctx, bodyReader)
		if err != nil {
			return nil, err
		}
		if len(body) > httpMaxBody {
			return nil, NewRemoteError(Json{"code": "EINVAL", "message": fmt.Sprintf("Request bodies are at most %d bytes", httpMaxBody)})
		}
	}
	currentURL := parsed
	for redirects := 0; ; redirects++ {
		resp, err := sendHttp(ctx, httpConn, httpExchange{
			method:     method,
			url:        currentURL,
			headers:    headers,
			body:       body,
			redirected: redirects > 0,
		})
		if err != nil {
			return nil, err
		}
		location := resp.Headers.Get("Location")
		if !isRedirectStatus(resp.Status) || location == "" || redirectMode == HttpRedirectManual {
			return resp, nil
		}
		_ = resp.Body.Close()
		ref, err := url.Parse(location)
		if err != nil {
			return nil, fmt.Errorf("fetch failed: invalid redirect location %q: %w", location, err)
		}
		next := currentURL.ResolveReference(ref)
		scheme := jsstring.ToLower(next.Scheme)
		if redirectMode == HttpRedirectError || redirects >= httpMaxRedirects || (scheme != "http" && scheme != "https") {
			return nil, fmt.Errorf("fetch failed: Redirect to %s not followed", next.String())
		}
		status := resp.Status
		if ((status == 301 || status == 302) && method == http.MethodPost) || (status == 303 && method != http.MethodHead) {
			if method != http.MethodHead {
				method = http.MethodGet
			}
			body = nil
			for _, name := range httpBodyHeaders {
				headers.Del(name)
			}
		}
		if urlOrigin(next) != urlOrigin(currentURL) {
			for _, name := range httpCredentialHeaders {
				headers.Del(name)
			}
		}
		currentURL = next
	}
}

func urlOrigin(u *url.URL) string {
	scheme := jsstring.ToLower(u.Scheme)
	host := jsstring.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		return scheme + "://" + host + ":" + port
	}
	return scheme + "://" + host
}

func readBodyWithContext(ctx context.Context, r io.Reader) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	type result struct {
		data []byte
		err  error
	}
	ch := make(chan result, 1)
	//portlint:allow golifetime ends when r returns EOF or error
	go func() {
		data, err := io.ReadAll(r)
		ch <- result{data, err}
	}()
	select {
	case res := <-ch:
		return res.data, res.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func sendHttp(ctx context.Context, httpConn *Connection, exchange httpExchange) (*HttpResponse, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var pairs [][2]string
	for name, values := range exchange.headers {
		if isFramingHeader(name) {
			continue
		}
		for _, value := range values {
			pairs = append(pairs, [2]string{jsstring.ToLower(name), value})
		}
	}
	if pairs == nil {
		pairs = [][2]string{}
	}

	//portlint:allow ctxmapping request lifetime is governed by abort (cancelled by ctx or Body.Close)
	reqCtx, abort := context.WithCancel(context.Background())

	type headOutcome struct {
		resp *HttpResponse
		err  error
	}
	headCh := make(chan headOutcome, 1)
	var headOnce sync.Once
	resolveHead := func(resp *HttpResponse, err error) {
		headOnce.Do(func() {
			headCh <- headOutcome{resp: resp, err: err}
		})
	}

	var (
		mu      sync.Mutex
		body    *httpBody
		reqID   uint32
		session int
		hasReq  bool
	)

	stopAbort := context.AfterFunc(ctx, func() {
		abort()
		reason := ctx.Err()
		resolveHead(nil, reason)
		mu.Lock()
		b := body
		mu.Unlock()
		if b != nil {
			b.fail(reason)
		}
	})

	grant := func(bytes int) {
		mu.Lock()
		ok := hasReq
		id, sess := reqID, session
		mu.Unlock()
		if !ok {
			return
		}
		//portlint:allow golifetime ends when httpCredit settles
		go func() {
			//portlint:allow ctxbackground credit grant is fire-and-forget on the session
			_, _ = httpConn.Request(context.Background(), "httpCredit", Json{"target": id, "bytes": bytes}, RequestOptions{Session: sess})
		}()
	}

	onEvent := func(event Json, payload []byte) {
		kind, _ := event["kind"].(string)
		if kind == "body" {
			mu.Lock()
			b := body
			mu.Unlock()
			if b != nil {
				b.push(payload)
			}
			return
		}
		if kind != "head" {
			return
		}
		statusFloat, _ := event["status"].(float64)
		//portlint:allow numbers HTTP status code is an integer 200-599
		status := int(statusFloat)
		if status < 200 || status > 599 {
			abort()
			resolveHead(nil, NewRemoteError(Json{"code": "EPROTO", "message": fmt.Sprintf("The server answered with status %d", status)}))
			return
		}
		empty := isNullBodyStatus(status) || exchange.method == http.MethodHead
		var respBody io.ReadCloser = http.NoBody
		if !empty {
			b := newHttpBody(grant, abort)
			mu.Lock()
			body = b
			mu.Unlock()
			respBody = b
		}
		resp := buildHttpResponse(respBody, status, event["headers"], exchange)
		resolveHead(resp, nil)
	}

	call := httpConn.Start(reqCtx, "http", Json{
		"method":  exchange.method,
		"url":     exchange.url.String(),
		"headers": pairs,
	}, RequestOptions{
		Payload: exchange.body,
		OnEvent: onEvent,
		OnStart: func(id uint32, sess int) {
			mu.Lock()
			reqID, session, hasReq = id, sess, true
			mu.Unlock()
		},
	})

	//portlint:allow golifetime ends when the http request settles
	go func() {
		defer stopAbort()
		_, err := call.Wait()
		mu.Lock()
		b := body
		mu.Unlock()
		if err == nil {
			if b != nil {
				b.end()
			}
			return
		}
		reason := err
		if ctx.Err() != nil {
			reason = ctx.Err()
		}
		resolveHead(nil, reason)
		if b != nil {
			b.fail(reason)
		}
	}()

	outcome := <-headCh
	return outcome.resp, outcome.err
}

func buildHttpResponse(body io.ReadCloser, status int, rawPairs any, exchange httpExchange) *HttpResponse {
	headers := make(http.Header)
	if list, ok := rawPairs.([]any); ok {
		for _, item := range list {
			pair, ok := item.([]any)
			if !ok || len(pair) < 2 {
				continue
			}
			name, ok1 := pair[0].(string)
			value, ok2 := pair[1].(string)
			if ok1 && ok2 {
				headers.Add(name, value)
			}
		}
	}
	return &HttpResponse{
		Status:     status,
		Headers:    headers,
		Body:       body,
		URL:        exchange.url.String(),
		Redirected: exchange.redirected,
	}
}

// httpBody is a streaming response body whose chunks arrive from body events. Taken bytes are granted back to the
// program in steps of httpGrantStep, so at most httpWindow bytes wait here.
type httpBody struct {
	mu     sync.Mutex
	cond   *sync.Cond
	queue  [][]byte
	ended  bool
	err    error
	closed bool
	owed   int
	grant  func(bytes int)
	cancel func()
}

func newHttpBody(grant func(bytes int), cancel func()) *httpBody {
	b := &httpBody{grant: grant, cancel: cancel}
	b.cond = sync.NewCond(&b.mu)
	return b
}

func (b *httpBody) push(chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	copied := slices.Clone(chunk)
	b.mu.Lock()
	if !b.ended && !b.closed {
		b.queue = append(b.queue, copied)
		b.cond.Signal()
	}
	b.mu.Unlock()
}

func (b *httpBody) end() {
	b.mu.Lock()
	if !b.ended {
		b.ended = true
		b.cond.Broadcast()
	}
	b.mu.Unlock()
}

// fail fails the reader at once, also with bytes still queued.
func (b *httpBody) fail(err error) {
	b.mu.Lock()
	if b.ended && b.err == nil && len(b.queue) == 0 {
		b.mu.Unlock()
		return
	}
	b.ended = true
	b.err = err
	b.queue = nil
	b.cond.Broadcast()
	b.mu.Unlock()
}

func (b *httpBody) Read(p []byte) (int, error) {
	b.mu.Lock()
	for len(b.queue) == 0 && !b.ended && !b.closed {
		b.cond.Wait()
	}
	if b.err != nil {
		err := b.err
		b.mu.Unlock()
		return 0, err
	}
	if len(b.queue) == 0 {
		b.mu.Unlock()
		return 0, io.EOF
	}
	n := copy(p, b.queue[0])
	if n == len(b.queue[0]) {
		b.queue = b.queue[1:]
	} else {
		b.queue[0] = b.queue[0][n:]
	}
	var toGrant int
	b.owed += n
	if b.owed >= httpGrantStep {
		toGrant = b.owed
		b.owed = 0
	}
	b.mu.Unlock()
	if toGrant > 0 {
		b.grant(toGrant)
	}
	return n, nil
}

func (b *httpBody) Close() error {
	b.mu.Lock()
	already := b.closed
	b.closed = true
	b.queue = nil
	b.cond.Broadcast()
	b.mu.Unlock()
	if !already && b.cancel != nil {
		b.cancel()
	}
	return nil
}
