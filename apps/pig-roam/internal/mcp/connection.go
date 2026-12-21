package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
	pigmcp "github.com/Pi-in-Go/PiG/mcp"
	"github.com/Pi-in-Go/PiG/mcp/oauth"
)

const stdioMaxStderrBytes = 4_096

// Challenge is an MCP server's last OAuth WWW-Authenticate challenge.
// Upstream: apps/p4/plugins/mcp/connection.ts:74-77.
type Challenge struct {
	ResourceMetadataURL string `json:"resourceMetadataUrl,omitempty"`
	Scope               string `json:"scope,omitempty"`
	Error               string `json:"error,omitempty"`
}

// ChallengeSchema is the Chord schema for Challenge.
var ChallengeSchema = contracts.Obj(
	optProp("resourceMetadataUrl", contracts.Str()),
	optProp("scope", contracts.Str()),
	optProp("error", contracts.Str()),
)

// McpConnection is the local contract `pi.mcp.connection` v2 shared by all
// holders of an MCP server thing.
// Upstream: apps/p4/plugins/mcp/connection.ts:80-99.
var McpConnection = mustDefineLocalContract(PluginID("connection"), contracts.LocalDeclaration{
	Version: 2,
	Params:  contracts.Params{contracts.Prop("server", McpServerIDSchema)},
	Members: []contracts.LocalEntry{
		contracts.Mem("status", McpStatusSchema),
		contracts.Mem("tools", contracts.Arr(McpToolSchema)),
		contracts.Mem("inputSchemas", contracts.Map(contracts.Unknown())),
		contracts.Mem("outputSchemas", contracts.Map(contracts.Unknown())),
		contracts.Mem("instructions", contracts.Str()),
		contracts.Mem("reconnect", contracts.NewMethod(contracts.Schema{}, contracts.Nul())),
		contracts.Mem("call", contracts.NewMethod(McpToolCallSchema, contracts.Unknown())),
		contracts.Mem("challenge", contracts.NewMethod(contracts.Schema{}, ChallengeSchema)),
	},
})

var (
	firstConnectStatus = McpStatus{Kind: "connecting", Problem: nil}
	connectedStatus    = McpStatus{Kind: "connected"}
)

type openedTransport struct {
	transport pigmcp.Transport
	stderr    func() string
	settled   func(ctx context.Context)
}

type liveConnection struct {
	client *pigmcp.Client
	check  func()
}

type connectionParts struct {
	server       McpServerID
	secrets      *secrets.SecretsClient
	sources      func() map[string]McpSignInSource
	follow       func(ctx context.Context) error
	status       state.Writable[any]
	tools        state.Writable[any]
	instructions state.Writable[any]
	home         func() string
	httpFetch    pigmcp.McpFetch
}

// ConnectionOptions configures ServeConnection.
type ConnectionOptions struct {
	// Home optionally supplies the default cwd for stdio servers when ServerRuntime is absent.
	Home func() string
	// HTTPFetch optionally overrides the HTTP client used by StreamableHTTPTransport and OAuth refresh.
	HTTPFetch pigmcp.McpFetch
}

// ServeConnection serves McpConnection on h.
// Upstream: apps/p4/plugins/mcp/connection.ts:102-142.
func ServeConnection(h host.FacetHost, opts ...ConnectionOptions) error {
	var opt ConnectionOptions
	if len(opts) > 0 {
		opt = opts[0]
	}

	return h.Serve(
		McpConnection,
		host.LocalFactory(func(params *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			server := jsonStr(params, "server")
			storeRef := self.Get(McpStore, delta.NewJsonObject(0))
			runtimeReg := self.Registry(base.EraseRegistry(base.ServerRuntimeRegistry))
			statusW := self.Writable(firstConnectStatus)
			toolsW := self.Writable([]ListedTool(nil))
			instructionsW := self.Writable("")
			secretsRef := self.Get(secrets.Secrets, delta.NewJsonObject(0))
			secretsClient := secrets.NewSecretsClient(secretsRef)
			sourcesReg := self.Registry(base.EraseRegistry(McpSignInSourcesRegistry))
			signInsRef := self.Get(McpSignIns, delta.NewJsonObject(0))

			homeFn := opt.Home
			if homeFn == nil {
				homeFn = func() string {
					rt, _ := runtimeReg.Value().(*base.ServerRuntime)
					if rt != nil && rt.WorkRoot != "" {
						return rt.WorkRoot
					}
					return "/"
				}
			}

			parts := &connectionParts{
				server:  server,
				secrets: secretsClient,
				sources: func() map[string]McpSignInSource { m, _ := sourcesReg.Value().(map[string]McpSignInSource); return m },
				follow: func(ctx context.Context) error {
					_, err := signInsRef.Call("followSource", delta.JsonObjectOf("server", server), ctx)
					return err
				},
				status:       statusW,
				tools:        toolsW,
				instructions: instructionsW,
				home:         homeFn,
				httpFetch:    opt.HTTPFetch,
			}

			attempts := newConnectionAttempts(parts)

			serverAt, err := storeRef.Keyed("servers").At(server)
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			self.On(serverAt, func(call chord.WatchCall[delta.JsonValue], _ host.Ctx) *host.Handled {
				if call.Kind == chord.WatchCallValue {
					attempts.follow(storedFromJSON(call.Value))
				}
				return nil
			})
			self.OnNative(sourcesReg, func(_ chord.NativeWatchCall[any], _ host.Ctx) *host.Handled {
				attempts.sourcesChanged()
				return nil
			})
			self.OnLive(func(ctx host.Ctx) *host.Handled {
				return host.AwaitingCtx(ctx, func() error {
					attempts.run(ctx)
					return nil
				})
			})

			statusDerived := self.Derive([]any{statusW}, func(vals []any) (delta.JsonValue, error) {
				st, _ := vals[0].(McpStatus)
				if st.Kind == "" {
					st = firstConnectStatus
				}
				return statusToJSON(st), nil
			})
			toolsDerived := self.Derive([]any{toolsW}, func(vals []any) (delta.JsonValue, error) {
				list, _ := vals[0].([]ListedTool)
				out := make([]any, len(list))
				for i, tool := range list {
					out[i] = toolToJSON(tool.McpTool)
				}
				return out, nil
			})
			instructionsDerived := self.Derive([]any{instructionsW}, func(vals []any) (delta.JsonValue, error) {
				s, _ := vals[0].(string)
				return s, nil
			})
			inputSchemasDerived := self.Derive([]any{toolsW}, func(vals []any) (delta.JsonValue, error) {
				list, _ := vals[0].([]ListedTool)
				obj := delta.NewJsonObject(len(list))
				for _, tool := range list {
					obj.Set(tool.Name, goToDelta(tool.InputSchema))
				}
				return obj, nil
			})
			outputSchemasDerived := self.Derive([]any{toolsW}, func(vals []any) (delta.JsonValue, error) {
				list, _ := vals[0].([]ListedTool)
				obj := delta.NewJsonObject(0)
				for _, tool := range list {
					if len(tool.OutputSchema) > 0 && string(tool.OutputSchema) != "null" {
						obj.Set(tool.Name, goToDelta(tool.OutputSchema))
					}
				}
				return obj, nil
			})

			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"status":        statusDerived,
					"tools":         toolsDerived,
					"instructions":  instructionsDerived,
					"inputSchemas":  inputSchemasDerived,
					"outputSchemas": outputSchemasDerived,
				},
				Methods: map[string]contracts.MethodFunction{
					"reconnect": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						attempts.restart()
						return nil, nil
					},
					"call": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						tool := jsonStr(obj, "tool")
						var callArgs map[string]any
						if rawArgs := obj.Value("arguments"); rawArgs != nil {
							if m, ok := deltaToGo(rawArgs).(map[string]any); ok {
								callArgs = m
							}
						}
						return attempts.call(ctx, tool, callArgs)
					},
					"challenge": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						return challengeToJSON(attempts.challenge()), nil
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func challengeToJSON(c Challenge) *delta.JsonObject {
	obj := delta.NewJsonObject(3)
	if c.ResourceMetadataURL != "" {
		obj.Set("resourceMetadataUrl", c.ResourceMetadataURL)
	}
	if c.Scope != "" {
		obj.Set("scope", c.Scope)
	}
	if c.Error != "" {
		obj.Set("error", c.Error)
	}
	return obj
}

type connectionAttempts struct {
	parts *connectionParts

	mu            sync.Mutex
	hasTransport  bool
	transport     *McpTransport
	token         string
	source        string
	credential    *SecretOAuthStore
	attemptCancel context.CancelFunc
	live          *liveConnection
	lastChallenge oauth.OAuthChallenge
}

func newConnectionAttempts(parts *connectionParts) *connectionAttempts {
	return &connectionAttempts{parts: parts}
}

func (a *connectionAttempts) follow(stored StoredServer) {
	a.mu.Lock()
	first := !a.hasTransport
	moved := first || !sameStoredTransport(a.transport, stored.Transport)
	if !moved && stored.Token == a.token && stored.Source == a.source {
		a.mu.Unlock()
		return
	}
	a.hasTransport = true
	a.source = stored.Source
	a.transport = cloneTransport(stored.Transport)
	if stored.Token != a.token {
		a.credential = nil
	}
	a.token = stored.Token
	if moved {
		a.lastChallenge = oauth.OAuthChallenge{}
	}
	cancel := a.attemptCancel
	a.live = nil
	a.mu.Unlock()

	if moved && !first {
		_ = a.parts.tools.Set([]ListedTool(nil))
		_ = a.parts.instructions.Set("")
	}
	if cancel != nil {
		cancel()
	}
}

func (a *connectionAttempts) challenge() Challenge {
	a.mu.Lock()
	ch := a.lastChallenge
	a.mu.Unlock()
	out := Challenge{
		Scope: ch.Scope,
		Error: ch.Error,
	}
	if ch.ResourceMetadataURL != nil {
		out.ResourceMetadataURL = ch.ResourceMetadataURL.Href()
	}
	return out
}

func (a *connectionAttempts) sourcesChanged() {
	a.mu.Lock()
	hasSource := a.source != ""
	a.mu.Unlock()
	if hasSource {
		a.restart()
	}
}

func (a *connectionAttempts) restart() {
	a.mu.Lock()
	a.live = nil
	cancel := a.attemptCancel
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *connectionAttempts) run(ctx context.Context) {
	pause := FirstPauseMs
	for ctx.Err() == nil {
		attemptCtx, cancel := context.WithCancel(ctx)
		a.mu.Lock()
		a.attemptCancel = cancel
		a.mu.Unlock()

		pause = a.attemptOnce(attemptCtx, pause)

		cancel()
		a.mu.Lock()
		a.attemptCancel = nil
		a.mu.Unlock()
	}
}

func (a *connectionAttempts) call(ctx context.Context, tool string, args map[string]any) (delta.JsonValue, error) {
	a.mu.Lock()
	live := a.live
	a.mu.Unlock()
	if live == nil {
		return nil, invalidArgsError(
			fmt.Sprintf("mcp: server %s is not connected", a.parts.server),
			Message("notConnected"),
		)
	}
	res, err := live.client.CallTool(ctx, tool, args, pigmcp.RequestOptions{})
	if err != nil {
		var mcpErr *pigmcp.McpError
		if !errors.As(err, &mcpErr) {
			live.check()
		}
		return nil, err
	}
	if res == nil {
		return nil, nil
	}
	if len(res.Raw) > 0 {
		var rawAny any
		if err := json.Unmarshal(res.Raw, &rawAny); err == nil {
			return goToDelta(rawAny), nil
		}
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return nil, err
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	return goToDelta(parsed), nil
}

func (a *connectionAttempts) attemptOnce(ctx context.Context, pause time.Duration) time.Duration {
	a.mu.Lock()
	transport := cloneTransport(a.transport)
	token := a.token
	sourceName := a.source
	a.mu.Unlock()

	if transport == nil {
		<-ctx.Done()
		return FirstPauseMs
	}
	if a.moved(ctx, transport, sourceName) {
		return FirstPauseMs
	}

	sourceEntry, hasSourceEntry := a.sourceEntry(sourceName)
	var stopSourceWatch func()
	if hasSourceEntry && sourceEntry.Changes != nil {
		initial := sourceEntry.Changes.Value()
		stop, err := sourceEntry.Changes.Watch(ctx, func(val any) {
			if val != initial && ctx.Err() == nil {
				a.restart()
			}
		})
		if err == nil && stop != nil {
			stopSourceWatch = stop
		}
	}
	if stopSourceWatch != nil {
		defer stopSourceWatch()
	}

	curStatus, _ := a.parts.status.Value().(McpStatus)
	if curStatus.Kind == "" {
		curStatus = firstConnectStatus
	}
	_ = a.parts.status.Set(McpStatus{Kind: "connecting", Problem: StatusProblem(curStatus)})

	var opened *openedTransport
	var client *pigmcp.Client
	var lasted time.Duration
	var outcomeErr error

	opened, err := a.openTransport(ctx, *transport, token, sourceName)
	if err != nil {
		outcomeErr = err
	} else {
		client = pigmcp.NewClient(pigmcp.ClientOptions{
			Implementation: pigmcp.Implementation{
				Name:    ClientInfo.Name,
				Title:   ClientInfo.Title,
				Version: ClientInfo.Version,
			},
		})
		if _, err := client.Connect(ctx, opened.transport); err != nil {
			outcomeErr = err
		} else {
			since := time.Now()
			liveClient := client
			outcomeErr = FollowTools(ctx, liveClient, pigmcp.StatelessProtocolVersion, func(listing Listing) {
				a.listed(liveClient, listing)
			})
			lasted = time.Since(since)
		}
	}

	a.mu.Lock()
	a.live = nil
	a.mu.Unlock()
	if client != nil {
		_ = client.Close()
	}
	if opened != nil && opened.settled != nil {
		opened.settled(context.Background())
	}

	if ctx.Err() != nil {
		return FirstPauseMs
	}

	var authReq *pigmcp.McpAuthRequiredError
	if outcomeErr != nil && errors.As(outcomeErr, &authReq) {
		parsed := oauth.ParseWWWAuthenticate(authReq.WWWAuthenticate)
		a.mu.Lock()
		a.lastChallenge = parsed
		a.mu.Unlock()
	}

	if outcomeErr != nil && asksSignIn(outcomeErr) {
		if a.moved(ctx, transport, sourceName) {
			return FirstPauseMs
		}
		var msg contracts.MessageData
		if sourceName != "" {
			if hasSourceEntry {
				msg = sourceEntry.SignedOut
			} else {
				msg = Message("sourceGoneProblem")
			}
		} else if token == "" {
			msg = Message("signInNeeded")
		} else {
			msg = Message("signInAgainNeeded")
		}
		_ = a.parts.status.Set(McpStatus{
			Kind: "signIn",
			Problem: &Problem{
				Message: msg,
				Details: WordsOf(outcomeErr),
			},
		})
		<-ctx.Done()
		return FirstPauseMs
	}

	stderr := ""
	if opened != nil && opened.stderr != nil {
		stderr = opened.stderr()
	}
	var problem Problem
	if outcomeErr != nil {
		problem = ProblemOf(outcomeErr, transport.Kind, stderr)
	} else {
		problem = ClosedProblem(stderr)
	}
	_ = a.parts.status.Set(McpStatus{Kind: "failed", Problem: &problem})
	return PauseAfter(ctx, lasted, pause)
}

func (a *connectionAttempts) listed(client *pigmcp.Client, listing Listing) {
	_ = a.parts.tools.Set(listing.Tools)
	_ = a.parts.instructions.Set(listing.Instructions)
	a.mu.Lock()
	a.live = &liveConnection{client: client, check: listing.Check}
	a.mu.Unlock()
	_ = a.parts.status.Set(connectedStatus)
}

func (a *connectionAttempts) moved(ctx context.Context, transport *McpTransport, sourceName string) bool {
	if transport == nil || transport.Kind != "http" || sourceName == "" {
		return false
	}
	entry, ok := a.sourceEntry(sourceName)
	if !ok || entry.URL == nil {
		return false
	}
	u, hasURL := entry.URL()
	if !hasURL || u == transport.URL {
		return false
	}
	if a.parts.follow != nil {
		_ = a.parts.follow(ctx)
	}
	<-ctx.Done()
	return true
}

func (a *connectionAttempts) sourceEntry(sourceName string) (McpSignInSource, bool) {
	if sourceName == "" || a.parts.sources == nil {
		return McpSignInSource{}, false
	}
	m := a.parts.sources()
	if m == nil {
		return McpSignInSource{}, false
	}
	entry, ok := m[sourceName]
	return entry, ok
}

type sourceAuthProvider struct {
	tokenFn func(ctx context.Context) (string, error)
}

func (p sourceAuthProvider) Token(ctx context.Context) (string, error) {
	return p.tokenFn(ctx)
}

func (a *connectionAttempts) openTransport(ctx context.Context, transport McpTransport, token, sourceName string) (*openedTransport, error) {
	switch transport.Kind {
	case "http":
		rawURL := transport.URL
		if sourceName != "" {
			provider := sourceAuthProvider{
				tokenFn: func(reqCtx context.Context) (string, error) {
					entry, ok := a.sourceEntry(sourceName)
					if !ok || entry.URL == nil || entry.Token == nil {
						return "", nil
					}
					curURL, hasURL := entry.URL()
					if !hasURL || curURL != rawURL {
						return "", nil
					}
					tok, okTok, err := entry.Token(reqCtx)
					if err != nil {
						return "", err
					}
					if !okTok {
						return "", nil
					}
					return tok, nil
				},
			}
			t, err := pigmcp.NewStreamableHTTPTransport(pigmcp.StreamableHTTPTransportOptions{
				URL:          rawURL,
				AuthProvider: provider,
				Fetch:        a.parts.httpFetch,
			})
			if err != nil {
				return nil, err
			}
			return &openedTransport{transport: t}, nil
		}
		if token == "" {
			t, err := pigmcp.NewStreamableHTTPTransport(pigmcp.StreamableHTTPTransportOptions{
				URL:   rawURL,
				Fetch: a.parts.httpFetch,
			})
			if err != nil {
				return nil, err
			}
			return &openedTransport{transport: t}, nil
		}

		a.mu.Lock()
		credStore := a.credential
		if credStore == nil {
			credStore = NewSecretOAuthStore(context.Background(), a.parts.secrets, a.parts.server, token)
			a.credential = credStore
		}
		a.mu.Unlock()

		authProvider := oauth.CreateMcpAuthProvider(oauth.McpAuthProviderOptions{
			ServerURL:               rawURL,
			Store:                   credStore,
			Settings:                func() (oauth.McpOAuthSettings, error) { return oauth.McpOAuthSettings{}, nil },
			ClientName:              PiClientName,
			ClientMetadataDocuments: PiDocuments,
			Fetch:                   a.parts.httpFetch,
			OnChallenge: func(ch oauth.OAuthChallenge) {
				a.mu.Lock()
				a.lastChallenge = ch
				a.mu.Unlock()
			},
		})
		t, err := pigmcp.NewStreamableHTTPTransport(pigmcp.StreamableHTTPTransportOptions{
			URL:          rawURL,
			AuthProvider: authProvider,
			Fetch:        a.parts.httpFetch,
		})
		if err != nil {
			return nil, err
		}
		return &openedTransport{
			transport: t,
			settled:   authProvider.Settled,
		}, nil

	case "stdio":
		cwd := a.parts.home()
		if transport.Folder != nil && *transport.Folder != "" {
			cwd = string(*transport.Folder)
		}
		stdio := pigmcp.NewStdioTransport(pigmcp.StdioTransportOptions{
			Command:        transport.Command,
			Args:           transport.Args,
			Cwd:            cwd,
			MaxStderrBytes: stdioMaxStderrBytes,
		})
		return &openedTransport{
			transport: stdio,
			stderr:    stdio.Stderr,
		}, nil
	default:
		return nil, fmt.Errorf("mcp: unsupported transport kind %q", transport.Kind)
	}
}

func asksSignIn(err error) bool {
	var authReq *pigmcp.McpAuthRequiredError
	if errors.As(err, &authReq) {
		return true
	}
	var oauthReq *oauth.McpOAuthAuthorizationRequiredError
	return errors.As(err, &oauthReq)
}

func sameStoredTransport(a, b *McpTransport) bool {
	if a == nil || b == nil {
		return a == b
	}
	return SameTransport(*a, *b)
}

func cloneTransport(t *McpTransport) *McpTransport {
	if t == nil {
		return nil
	}
	cp := *t
	if t.Args != nil {
		cp.Args = make([]string, len(t.Args))
		copy(cp.Args, t.Args)
	}
	if t.Folder != nil {
		f := *t.Folder
		cp.Folder = &f
	}
	return &cp
}

func isValidHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func statusCodeFromError(err error) int {
	var httpErr *pigmcp.McpHttpError
	if errors.As(err, &httpErr) {
		return httpErr.Status
	}
	return 0
}

var _ http.RoundTripper // keep net/http imported if needed
