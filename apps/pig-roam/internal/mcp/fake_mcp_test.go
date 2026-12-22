package mcp

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if slices.Contains(os.Args[1:], "--pig-roam-test-mcp-stdio") {
		os.Exit(runFakeStdioMcpServer(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fakeStdioCommand(t *testing.T, extraArgs ...string) (string, []string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	args := append([]string{"--pig-roam-test-mcp-stdio"}, extraArgs...)
	return exe, args
}

// runFakeStdioMcpServer implements a cross-platform newline-delimited JSON-RPC MCP server
// matching upstream apps/p4/plugins/mcp/test/stdio-server.ts and fake-tools.ts.
func runFakeStdioMcpServer(args []string) int {
	var (
		pidFile     string
		pidsFile    string
		failMsg     string
		holdMs      int
		promptsOnly bool
		failExit    bool
		linger      bool
		grown       atomic.Bool
	)
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--pig-roam-test-mcp-stdio":
		case "--fail":
			failExit = true
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
				i++
				failMsg = args[i]
			}
		case "--prompts-only":
			promptsOnly = true
		case "--linger":
			linger = true
		case "--hold":
			holdMs = 30000
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
				if v, err := strconv.Atoi(args[i+1]); err == nil {
					i++
					holdMs = v
				}
			}
		case "--pid":
			if i+1 < len(args) {
				i++
				pidFile = args[i]
			}
		case "--pids":
			if i+1 < len(args) {
				i++
				pidsFile = args[i]
			}
		}
	}

	if pidFile != "" {
		_ = os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600)
	}
	if pidsFile != "" {
		f, err := os.OpenFile(pidsFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
			_ = f.Close()
		}
	}

	if failExit {
		if failMsg == "" {
			failMsg = "bad configuration\n"
		}
		_, _ = io.WriteString(os.Stderr, failMsg)
		return 1
	}

	var writeMu sync.Mutex
	sendJSON := func(v any) {
		b, err := json.Marshal(v)
		if err != nil {
			return
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		_, _ = os.Stdout.Write(append(b, '\n'))
	}

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id,omitempty"`
			Method  string          `json:"method"`
			Params  json.RawMessage `json:"params,omitempty"`
		}
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			continue
		}
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}

		switch req.Method {
		case "initialize":
			if holdMs > 0 {
				time.Sleep(time.Duration(holdMs) * time.Millisecond)
			}
			caps := map[string]any{}
			if promptsOnly {
				caps["prompts"] = map[string]any{}
			} else {
				caps["tools"] = map[string]any{"listChanged": true}
			}
			sendJSON(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"protocolVersion": "2025-03-26",
					"capabilities":    caps,
					"serverInfo":      map[string]any{"name": "fake-stdio-mcp", "version": "1.0.0"},
					"instructions":    "Fake stdio server instructions.",
				},
			})

		case "ping":
			sendJSON(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  map[string]any{},
			})

		case "prompts/list":
			sendJSON(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"prompts": []map[string]any{
						{"name": "greet", "description": "Greeting prompt"},
					},
				},
			})

		case "tools/list":
			tools := fakeToolDefinitions(grown.Load())
			sendJSON(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  map[string]any{"tools": tools},
			})

		case "tools/call":
			var callParams struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			_ = json.Unmarshal(req.Params, &callParams)
			if callParams.Name == "quit" {
				return 0
			}
			if callParams.Name == "grow" {
				grown.Store(true)
				sendJSON(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result": map[string]any{
						"content": []map[string]any{{"type": "text", "text": "grew"}},
					},
				})
				sendJSON(map[string]any{
					"jsonrpc": "2.0",
					"method":  "notifications/tools/list_changed",
				})
				continue
			}
			res := executeFakeTool(callParams.Name, callParams.Arguments)
			sendJSON(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  res,
			})

		default:
			sendJSON(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"error":   map[string]any{"code": -32601, "message": "method not found"},
			})
		}
	}
	if linger {
		time.Sleep(150 * time.Millisecond)
	}
	return 0
}

func fakeToolDefinitions(withExtra bool) []map[string]any {
	tools := []map[string]any{
		{
			"name":        "echo",
			"description": "Echo input text back",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"text": map[string]any{"type": "string"},
				},
				"required": []string{"text"},
			},
			"outputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"echoed": map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "where",
			"description": "Return current working directory",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			"name":        "variable",
			"description": "Read an environment variable",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": map[string]any{"type": "string"},
				},
				"required": []string{"name"},
			},
		},
		{
			"name":        "quit",
			"description": "Exit the stdio server immediately",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			"name":        "grow",
			"description": "Add extra tool and notify list changed",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
	}
	if withExtra {
		tools = append(tools, map[string]any{
			"name":        "extra",
			"description": "Dynamically added tool",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		})
	}
	return tools
}

func executeFakeTool(name string, args map[string]any) map[string]any {
	switch name {
	case "echo":
		text, _ := args["text"].(string)
		return map[string]any{
			"content":           []map[string]any{{"type": "text", "text": text}},
			"structuredContent": map[string]any{"echoed": text},
		}
	case "where":
		wd, _ := os.Getwd()
		if resolved, err := filepath.EvalSymlinks(wd); err == nil {
			wd = resolved
		}
		return map[string]any{
			"content":           []map[string]any{{"type": "text", "text": wd}},
			"structuredContent": map[string]any{"cwd": wd},
		}
	case "variable":
		vname, _ := args["name"].(string)
		val := os.Getenv(vname)
		return map[string]any{
			"content":           []map[string]any{{"type": "text", "text": val}},
			"structuredContent": map[string]any{"value": val},
		}
	case "extra":
		return map[string]any{
			"content": []map[string]any{{"type": "text", "text": "extra-ok"}},
		}
	default:
		return map[string]any{
			"isError": true,
			"content": []map[string]any{{"type": "text", "text": "unknown tool: " + name}},
		}
	}
}

// fakeFetchRouter implements pigmcp.McpFetch completely in-process (zero TCP sockets)
// so HTTP MCP + OAuth + SSE tests run deterministically inside network-isolated sandboxes.
type fakeFetchRouter struct {
	mu       sync.RWMutex
	seq      atomic.Int64
	handlers map[string]http.Handler
}

func newFakeFetchRouter() *fakeFetchRouter {
	return &fakeFetchRouter{
		handlers: make(map[string]http.Handler),
	}
}

func (r *fakeFetchRouter) Mount(scheme, hostPrefix string, h http.Handler) string {
	id := r.seq.Add(1)
	host := fmt.Sprintf("%s-%d.test", hostPrefix, id)
	origin := scheme + "://" + host
	r.mu.Lock()
	r.handlers[host] = h
	r.mu.Unlock()
	return origin
}

func (r *fakeFetchRouter) Do(req *http.Request) (*http.Response, error) {
	if req == nil || req.URL == nil {
		return nil, errors.New("nil request")
	}
	r.mu.RLock()
	h := r.handlers[req.URL.Host]
	r.mu.RUnlock()
	if h == nil {
		return nil, &url.Error{
			Op:  req.Method,
			URL: req.URL.String(),
			Err: syscall.ECONNREFUSED,
		}
	}

	reqCtx, cancel := context.WithCancel(req.Context())
	reqCopy := req.Clone(reqCtx)
	if reqCopy.Body == nil {
		reqCopy.Body = http.NoBody
	}

	pr, pw := io.Pipe()
	pwWriter := &inProcessPipeResponseWriter{
		header: make(http.Header),
		pw:     pw,
		headCh: make(chan struct{}),
		ctx:    reqCtx,
	}

	go func() {
		defer pw.Close()
		defer pwWriter.sendHeader(http.StatusOK)
		h.ServeHTTP(pwWriter, reqCopy)
	}()

	select {
	case <-pwWriter.headCh:
	case <-reqCtx.Done():
		cancel()
		_ = pr.Close()
		return nil, reqCtx.Err()
	}

	return &http.Response{
		StatusCode: pwWriter.status,
		Status:     fmt.Sprintf("%d %s", pwWriter.status, http.StatusText(pwWriter.status)),
		Header:     pwWriter.clonedHeader,
		Body:       &cancelOnCloseReadCloser{ReadCloser: pr, cancel: cancel},
		Request:    req,
	}, nil
}

type cancelOnCloseReadCloser struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c *cancelOnCloseReadCloser) Close() error {
	c.cancel()
	return c.ReadCloser.Close()
}

type inProcessPipeResponseWriter struct {
	mu           sync.Mutex
	header       http.Header
	clonedHeader http.Header
	status       int
	wroteHeader  bool
	headOnce     sync.Once
	headCh       chan struct{}
	pw           *io.PipeWriter
	ctx          context.Context
}

func (w *inProcessPipeResponseWriter) Header() http.Header {
	return w.header
}

func (w *inProcessPipeResponseWriter) WriteHeader(code int) {
	w.sendHeader(code)
}

func (w *inProcessPipeResponseWriter) sendHeader(code int) {
	w.headOnce.Do(func() {
		w.mu.Lock()
		w.status = code
		w.wroteHeader = true
		w.clonedHeader = w.header.Clone()
		w.mu.Unlock()
		close(w.headCh)
	})
}

func (w *inProcessPipeResponseWriter) Write(p []byte) (int, error) {
	w.sendHeader(http.StatusOK)
	return w.pw.Write(p)
}

func (w *inProcessPipeResponseWriter) Flush() {
	w.sendHeader(http.StatusOK)
}

// fakeHTTPMCPServer serves MCP Streamable HTTP cleanly over fakeFetchRouter.
type fakeHTTPMCPServer struct {
	Origin string
	Router *fakeFetchRouter

	mu            sync.Mutex
	refuseStatus  int
	expectedToken string
	authHeaders   []string
	wwwAuth       string
	promptsOnly   bool
	instructions  string
	grown         bool
	stallListing  bool
	stallCh       chan struct{}
	toolsOverride []map[string]any
	sseChans      map[chan []byte]struct{}
	sessionSeq    atomic.Int64
	callCount     atomic.Int64
}

type fakeHTTPMCPOpts struct {
	Router        *fakeFetchRouter
	Scheme        string
	ExpectedToken string
	WWWAuth       string
	RefuseStatus  int
	PromptsOnly   bool
	Instructions  string
	Tools         []map[string]any
}

func newFakeHTTPMCPServer(t *testing.T, opts fakeHTTPMCPOpts) *fakeHTTPMCPServer {
	t.Helper()
	router := opts.Router
	if router == nil {
		router = newFakeFetchRouter()
	}
	scheme := opts.Scheme
	if scheme == "" {
		scheme = "https"
	}
	f := &fakeHTTPMCPServer{
		Router:        router,
		expectedToken: opts.ExpectedToken,
		wwwAuth:       opts.WWWAuth,
		refuseStatus:  opts.RefuseStatus,
		promptsOnly:   opts.PromptsOnly,
		instructions:  opts.Instructions,
		toolsOverride: opts.Tools,
		sseChans:      make(map[chan []byte]struct{}),
	}
	f.Origin = router.Mount(scheme, "mcp", http.HandlerFunc(f.serveHTTP))
	return f
}

func (f *fakeHTTPMCPServer) URL() string {
	return f.Origin + "/mcp"
}

func (f *fakeHTTPMCPServer) SetExpectedToken(tok string) {
	f.mu.Lock()
	f.expectedToken = tok
	f.mu.Unlock()
}

func (f *fakeHTTPMCPServer) SetWWWAuth(h string) {
	f.mu.Lock()
	f.wwwAuth = h
	f.mu.Unlock()
}

func (f *fakeHTTPMCPServer) SetRefuseStatus(code int) {
	f.mu.Lock()
	f.refuseStatus = code
	f.mu.Unlock()
}

func (f *fakeHTTPMCPServer) SetTools(tools []map[string]any) {
	f.mu.Lock()
	f.toolsOverride = tools
	f.mu.Unlock()
}

func (f *fakeHTTPMCPServer) SetGrown(grown bool) {
	f.mu.Lock()
	f.grown = grown
	f.mu.Unlock()
}

func (f *fakeHTTPMCPServer) AuthHeaders() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.authHeaders...)
}

func (f *fakeHTTPMCPServer) NotifyToolsChanged() {
	msg, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/tools/list_changed",
	})
	f.mu.Lock()
	for ch := range f.sseChans {
		select {
		case ch <- msg:
		default:
		}
	}
	f.mu.Unlock()
}

func (f *fakeHTTPMCPServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/mcp" {
		http.NotFound(w, r)
		return
	}

	f.mu.Lock()
	refuse := f.refuseStatus
	expected := f.expectedToken
	wwwAuth := f.wwwAuth
	f.mu.Unlock()

	authHdr := r.Header.Get("Authorization")
	if authHdr != "" {
		f.mu.Lock()
		f.authHeaders = append(f.authHeaders, authHdr)
		f.mu.Unlock()
	}

	if refuse > 0 {
		w.WriteHeader(refuse)
		_, _ = io.WriteString(w, "refused")
		return
	}

	if expected != "" && authHdr != "Bearer "+expected {
		if wwwAuth != "" {
			w.Header().Set("WWW-Authenticate", wwwAuth)
		} else {
			w.Header().Set("WWW-Authenticate", `Bearer realm="fake-mcp"`)
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, "unauthorized")
		return
	}

	switch r.Method {
	case http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
		return

	case http.MethodGet:
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		flusher.Flush()

		ch := make(chan []byte, 8)
		f.mu.Lock()
		f.sseChans[ch] = struct{}{}
		f.mu.Unlock()
		defer func() {
			f.mu.Lock()
			delete(f.sseChans, ch)
			f.mu.Unlock()
		}()

		for {
			select {
			case <-r.Context().Done():
				return
			case data := <-ch:
				_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", data)
				flusher.Flush()
			}
		}

	case http.MethodPost:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		var req struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id,omitempty"`
			Method  string          `json:"method"`
			Params  json.RawMessage `json:"params,omitempty"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		if len(req.ID) == 0 || string(req.ID) == "null" {
			w.WriteHeader(http.StatusAccepted)
			return
		}

		writeRPC := func(res any) {
			w.Header().Set("Content-Type", "application/json")
			if req.Method == "initialize" {
				sid := fmt.Sprintf("sess-%d", f.sessionSeq.Add(1))
				w.Header().Set("Mcp-Session-Id", sid)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  res,
			})
		}

		switch req.Method {
		case "initialize":
			f.mu.Lock()
			promptsOnly := f.promptsOnly
			instructions := f.instructions
			f.mu.Unlock()
			if instructions == "" {
				instructions = "Fake HTTP server instructions."
			}
			caps := map[string]any{}
			if promptsOnly {
				caps["prompts"] = map[string]any{}
			} else {
				caps["tools"] = map[string]any{"listChanged": true}
			}
			writeRPC(map[string]any{
				"protocolVersion": "2025-03-26",
				"capabilities":    caps,
				"serverInfo":      map[string]any{"name": "fake-http-mcp", "version": "1.0.0"},
				"instructions":    instructions,
			})

		case "ping":
			writeRPC(map[string]any{})

		case "prompts/list":
			writeRPC(map[string]any{
				"prompts": []map[string]any{
					{"name": "greet", "description": "Greeting prompt"},
				},
			})

		case "tools/list":
			f.mu.Lock()
			stall := f.stallListing
			stallCh := f.stallCh
			grown := f.grown
			override := f.toolsOverride
			f.mu.Unlock()
			if stall && stallCh != nil {
				select {
				case <-stallCh:
				case <-r.Context().Done():
					return
				}
			}
			var tools []map[string]any
			if override != nil {
				tools = override
			} else {
				tools = fakeToolDefinitions(grown)
			}
			writeRPC(map[string]any{"tools": tools})

		case "tools/call":
			f.callCount.Add(1)
			var callParams struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			_ = json.Unmarshal(req.Params, &callParams)
			if callParams.Name == "grow" {
				f.SetGrown(true)
				writeRPC(map[string]any{
					"content": []map[string]any{{"type": "text", "text": "grew"}},
				})
				go f.NotifyToolsChanged()
				return
			}
			writeRPC(executeFakeTool(callParams.Name, callParams.Arguments))

		default:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"error":   map[string]any{"code": -32601, "message": "method not found"},
			})
		}

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// fakeOAuthServer mirrors apps/p4/plugins/mcp/test/oauth-server.ts:
// RFC 9728 protected-resource metadata + RFC 8414 auth server + DCR + PKCE + refresh rotation.
type fakeOAuthServer struct {
	Origin string
	Router *fakeFetchRouter

	mu             sync.Mutex
	resourceURL    string
	clientSeq      int
	clients        map[string][]string // client_id -> redirect_uris
	codes          map[string]fakeOAuthCode
	refreshTokens  map[string]fakeOAuthTokenRecord
	tokenSeq       int
	refuseRefresh  bool
	rotateRefresh  bool
	authorizeCalls []url.Values
}

type fakeOAuthCode struct {
	ClientID      string
	RedirectURI   string
	CodeChallenge string
	Scope         string
}

type fakeOAuthTokenRecord struct {
	ClientID string
	Scope    string
}

func newFakeOAuthServer(t *testing.T, router *fakeFetchRouter, resourceURL string) *fakeOAuthServer {
	t.Helper()
	if router == nil {
		router = newFakeFetchRouter()
	}
	o := &fakeOAuthServer{
		Router:        router,
		resourceURL:   resourceURL,
		clients:       make(map[string][]string),
		codes:         make(map[string]fakeOAuthCode),
		refreshTokens: make(map[string]fakeOAuthTokenRecord),
		rotateRefresh: true,
	}
	o.Origin = router.Mount("https", "oauth", http.HandlerFunc(o.serveHTTP))
	return o
}

func (o *fakeOAuthServer) SetRefuseRefresh(v bool) {
	o.mu.Lock()
	o.refuseRefresh = v
	o.mu.Unlock()
}

func (o *fakeOAuthServer) ResourceMetadataURL() string {
	return o.Origin + "/.well-known/oauth-protected-resource"
}

// IssueRedirectFromAuthorizeURL parses an OAuth authorize URL generated by the client
// and mints an authorization code redirect URL without needing a real browser.
func (o *fakeOAuthServer) IssueRedirectFromAuthorizeURL(rawAuthURL string) (string, error) {
	u, err := url.Parse(rawAuthURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	clientID := q.Get("client_id")
	redirectURI := q.Get("redirect_uri")
	state := q.Get("state")
	challenge := q.Get("code_challenge")
	scope := q.Get("scope")

	o.mu.Lock()
	o.tokenSeq++
	code := fmt.Sprintf("code-%d", o.tokenSeq)
	o.codes[code] = fakeOAuthCode{
		ClientID:      clientID,
		RedirectURI:   redirectURI,
		CodeChallenge: challenge,
		Scope:         scope,
	}
	o.authorizeCalls = append(o.authorizeCalls, q)
	o.mu.Unlock()

	ru, err := url.Parse(redirectURI)
	if err != nil {
		return "", err
	}
	rq := ru.Query()
	rq.Set("code", code)
	if state != "" {
		rq.Set("state", state)
	}
	ru.RawQuery = rq.Encode()
	return ru.String(), nil
}

func (o *fakeOAuthServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/.well-known/oauth-protected-resource":
		o.mu.Lock()
		resURL := o.resourceURL
		o.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"resource":              resURL,
			"authorization_servers": []string{o.Origin},
			"scopes_supported":      []string{"mcp:tools"},
		})

	case "/.well-known/oauth-authorization-server":
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                o.Origin,
			"authorization_endpoint":                o.Origin + "/authorize",
			"token_endpoint":                        o.Origin + "/token",
			"registration_endpoint":                 o.Origin + "/register",
			"response_types_supported":              []string{"code"},
			"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
			"code_challenge_methods_supported":      []string{"S256"},
			"token_endpoint_auth_methods_supported": []string{"none"},
		})

	case "/register":
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			RedirectURIs []string `json:"redirect_uris"`
			ClientName   string   `json:"client_name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad registration", http.StatusBadRequest)
			return
		}
		o.mu.Lock()
		o.clientSeq++
		cid := fmt.Sprintf("client-%d", o.clientSeq)
		o.clients[cid] = req.RedirectURIs
		o.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"client_id":                  cid,
			"redirect_uris":              req.RedirectURIs,
			"token_endpoint_auth_method": "none",
		})

	case "/authorize":
		redir, err := o.IssueRedirectFromAuthorizeURL(r.URL.String())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, redir, http.StatusFound)

	case "/token":
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		grantType := r.FormValue("grant_type")
		w.Header().Set("Content-Type", "application/json")

		switch grantType {
		case "authorization_code":
			code := r.FormValue("code")
			verifier := r.FormValue("code_verifier")
			o.mu.Lock()
			rec, ok := o.codes[code]
			if ok {
				delete(o.codes, code)
			}
			o.mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
				return
			}
			if rec.CodeChallenge != "" {
				sum := sha256.Sum256([]byte(verifier))
				want := base64.RawURLEncoding.EncodeToString(sum[:])
				if want != rec.CodeChallenge {
					w.WriteHeader(http.StatusBadRequest)
					_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
					return
				}
			}
			o.mu.Lock()
			o.tokenSeq++
			access := fmt.Sprintf("access-%d", o.tokenSeq)
			refresh := fmt.Sprintf("refresh-%d", o.tokenSeq)
			o.refreshTokens[refresh] = fakeOAuthTokenRecord{ClientID: rec.ClientID, Scope: rec.Scope}
			o.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  access,
				"token_type":    "Bearer",
				"expires_in":    3600,
				"refresh_token": refresh,
				"scope":         rec.Scope,
			})

		case "refresh_token":
			rt := r.FormValue("refresh_token")
			o.mu.Lock()
			refuse := o.refuseRefresh
			rotate := o.rotateRefresh
			rec, ok := o.refreshTokens[rt]
			if ok && !refuse && rotate {
				delete(o.refreshTokens, rt)
			}
			o.mu.Unlock()
			if refuse || !ok {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
				return
			}
			o.mu.Lock()
			o.tokenSeq++
			access := fmt.Sprintf("access-%d", o.tokenSeq)
			nextRT := rt
			if rotate {
				nextRT = fmt.Sprintf("refresh-%d", o.tokenSeq)
				o.refreshTokens[nextRT] = rec
			}
			o.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  access,
				"token_type":    "Bearer",
				"expires_in":    3600,
				"refresh_token": nextRT,
				"scope":         rec.Scope,
			})

		default:
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "unsupported_grant_type"})
		}

	default:
		http.NotFound(w, r)
	}
}
