package server

import (
	"bytes"
	"cmp"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/files"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/fleet"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/admission"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/platform"
	kerneltransport "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/transport"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/pluginlib"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Version and Build are stamped into release binaries with Go's -X flag.
var (
	Version = "0.3.0"
	Build   = "dev"
)

//go:embed static/index.html static/classic.css static/classic.js static/terminal-*.js static/logo.png static/fonts
var staticFS embed.FS

// Config configures the PiG Roam HTTP server.
type Config struct {
	Host                   string
	Port                   int
	PublicURL              string
	AllowRemote            bool
	AllowRemoteTerminal    bool
	AllowUserCLIExtensions bool
	CWD                    string
	HomeDir                string
	IsolatedRoot           string
	SSHConfigPath          string
	BinDirs                []string
	Runtime                *runtime.Runtime
	OnStop                 func()
	// Relaunch starts the app again; nil where nothing does that.
	Relaunch func()

	// Roam v2 transport wiring (optional; defaults to transport.LanePersonal + loopback).
	Lane                transport.Lane
	TransportBridge     *transport.LoopbackBridge
	Transport           transport.Backend
	TransportBackends   []transport.Backend
	TransportSpecs      []TransportBackendSpec
	PlatformRelayPolicy platform.RelayPolicy
	DiscoverLANIP       func() (net.IP, error)
}

// Server serves the PiG Roam multi-harness web UI and REST/SSE API.
type Server struct {
	cfg       Config
	runner    *harness.Runner
	terminals *terminalManager
	mux       *http.ServeMux
	routes    []RegisteredRoute
	http      *http.Server

	cwdMu            sync.RWMutex
	activeCWD        string
	proxyMu          sync.Mutex
	proxyURL         string
	chordProxy       *httputil.ReverseProxy
	extrasOnce       sync.Once
	extras           *skinExtrasState
	startedAt        time.Time
	chatLines        chatLines
	batchOnce        sync.Once
	batch            *shellBatchState
	fallbackReqMu    sync.Mutex
	fallbackReq      *runtime.RequestStore
	bgRunsWg         sync.WaitGroup
	convOnce         sync.Once
	convSessions     *conversationSessions
	life             context.Context // done once Shutdown begins
	endLife          context.CancelFunc
	tunnels          portTunnels
	updates          *updates      // nil where newer versions are not looked for
	codeColors       chan struct{} // owner places for coloring code
	codeColorsShared chan struct{} // non-owner place for coloring code
	startMu          sync.Mutex    // orders startRun against Shutdown
	unusedMu         sync.Mutex
	unused           map[net.Conn]struct{} // connected, nothing sent yet
	gzipped          gzipCache
	a2aRuns          a2aDeliveries
	mcpChecks        mcpChecks

	lane               transport.Lane
	transportPolicy    transport.LanePolicy
	transportBridge    *transport.LoopbackBridge
	transportBackends  []transport.Backend
	managedTransports  []*managedTransportBackend
	transportOpMu      sync.Mutex
	transportKernelMu  sync.Mutex
	transportKernel    kerneltransport.State
	platformRegistries *platform.Registries
	v2WebUI            http.Handler
	listenPort         atomic.Int64
}

// ValidateBind checks that non-loopback binds are rejected unless AllowRemote is true.
func ValidateBind(host string, allowRemote bool) error {
	h := strings.TrimSpace(host)
	if h == "" {
		h = "127.0.0.1"
	}
	if allowRemote {
		return nil
	}
	if isLoopbackHost(h) {
		return nil
	}
	return fmt.Errorf("refusing to bind to non-loopback host %q without --allow-remote", host)
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// New constructs a PiG Roam Server.
func New(cfg Config) (*Server, error) {
	if cfg.Host == "" {
		cfg.Host = "127.0.0.1"
	}
	if err := ValidateBind(cfg.Host, cfg.AllowRemote); err != nil {
		return nil, err
	}
	if cfg.IsolatedRoot == "" {
		if cfg.Runtime != nil && cfg.Runtime.IsolatedRoot() != "" {
			cfg.IsolatedRoot = cfg.Runtime.IsolatedRoot()
		} else if env := strings.TrimSpace(os.Getenv("PIG_ROAM_ISOLATED_ROOT")); env != "" {
			cfg.IsolatedRoot = env
		}
	}
	if cfg.IsolatedRoot != "" {
		if abs, err := filepath.Abs(cfg.IsolatedRoot); err == nil {
			cfg.IsolatedRoot = filepath.Clean(abs)
		}
		if cfg.HomeDir == "" {
			cfg.HomeDir = filepath.Join(cfg.IsolatedRoot, "home")
		}
		if len(cfg.BinDirs) == 0 {
			cfg.BinDirs = []string{filepath.Join(cfg.HomeDir, ".local", "bin")}
		}
	} else if cfg.HomeDir == "" && cfg.Runtime != nil && cfg.Runtime.HomeDir() != "" {
		cfg.HomeDir = cfg.Runtime.HomeDir()
	}
	if cfg.CWD == "" {
		if wd, err := os.Getwd(); err == nil {
			cfg.CWD = wd
		}
	} else if abs, err := filepath.Abs(cfg.CWD); err == nil {
		cfg.CWD = abs
	}
	cfg.CWD = resolvedFolder(cfg.CWD)
	s := &Server{
		cfg:              cfg,
		activeCWD:        cfg.CWD,
		runner:           harness.NewRunner(),
		terminals:        newTerminalManager(defaultMaxTerminals),
		mux:              http.NewServeMux(),
		startedAt:        time.Now(),
		codeColors:       make(chan struct{}, 4),
		codeColorsShared: make(chan struct{}, 1),
	}
	if err := s.initV2Transport(cfg); err != nil {
		return nil, err
	}
	if !isLoopbackHost(cfg.Host) {
		bindCfg := transport.BackendConfig{
			Lane:        s.lane,
			BindHost:    cfg.Host,
			TrustedLAN:  true,
			TLSRequired: false,
		}
		if cfg.Runtime != nil {
			if err := s.ValidateTransportBackend(transport.BackendLAN, bindCfg); err != nil {
				return nil, fmt.Errorf("non-loopback bind %q rejected by lane %q: %w", cfg.Host, s.lane, err)
			}
		} else if err := s.transportPolicy.ValidateBackend(transport.BackendLAN, bindCfg); err != nil {
			return nil, fmt.Errorf("non-loopback bind %q rejected by lane %q: %w", cfg.Host, s.lane, err)
		}
	}
	s.updates = newUpdates(cfg)
	s.life, s.endLife = context.WithCancel(context.Background())
	s.cleanAttachmentsAtStart()
	s.registerRoutes()
	s.http = &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ConnState:         s.trackUnused,
	}
	return s, nil
}

// Handler returns the HTTP handler for testing or embedding.
func (s *Server) Handler() http.Handler {
	h := s.wrapAPIHostGuard(s.wrapStaticPerf(s.mux))
	if s.transportBridge != nil {
		h = s.transportBridge.Middleware(h)
	}
	return h
}
func (s *Server) currentCWD() string {
	s.cwdMu.RLock()
	cwd := s.activeCWD
	s.cwdMu.RUnlock()
	if cwd != "" {
		return cwd
	}
	return s.cfg.CWD
}

// resolvedFolder follows symlinks, as the file list and a session's record do: a folder has one name in the sidebar.
func resolvedFolder(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		return real
	}
	return filepath.Clean(dir)
}

// SetCWD validates that dir is an existing directory, updates the server's active CWD,
// and records it in the runtime's MRU recent workspaces list when a runtime is attached.
func (s *Server) SetCWD(dir string) (string, error) {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return "", errors.New("workspace path is required")
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("resolve workspace path: %w", err)
	}
	abs = resolvedFolder(abs)
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("workspace directory unavailable: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("workspace path is not a directory: %s", abs)
	}
	if s.cfg.Runtime != nil {
		if _, err := s.cfg.Runtime.RecordWorkspace(abs); err != nil {
			return "", err
		}
	}
	s.cwdMu.Lock()
	s.activeCWD = abs
	s.cwdMu.Unlock()
	return abs, nil
}

// Listen binds the server socket and returns the listener and resolved http:// URL.
func (s *Server) Listen() (net.Listener, string, error) {
	addr := net.JoinHostPort(s.cfg.Host, fmt.Sprintf("%d", s.cfg.Port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, "", err
	}
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return ln, "http://" + ln.Addr().String(), nil
	}
	s.listenPort.Store(int64(tcpAddr.Port))
	return ln, s.ExternalOrigin(tcpAddr.Port), nil
}

// Serve serves HTTP requests on ln until Shutdown or error.
func (s *Server) Serve(ln net.Listener) error {
	if err := s.prepareServe(s.life, ln); err != nil {
		return err
	}
	return s.serveHTTP(ln)
}

// StartServing takes ownership of ln, synchronously starts managed transports,
// and starts the HTTP serve loop once transport startup succeeds. On startup
// failure or cancellation it rolls back started transports, closes ln, and
// returns a nil channel with the error. On success it returns a buffered
// channel receiving the sole Serve outcome; the caller must call Shutdown and
// join the channel when exiting.
func (s *Server) StartServing(ctx context.Context, ln net.Listener) (<-chan error, error) {
	startCtx, cancel := context.WithCancel(s.life)
	stop := context.AfterFunc(ctx, cancel)
	if ctx.Err() != nil {
		cancel()
	}
	err := s.prepareServe(startCtx, ln)
	stop()
	if err != nil {
		cancel()
		return nil, errors.Join(err, ctx.Err(), s.life.Err())
	}
	// Cancellation can win after the last provider started but before the caller takes ownership.
	if ctx.Err() != nil || s.life.Err() != nil {
		cancel()
		_ = ln.Close()
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopCancel()
		return nil, errors.Join(ctx.Err(), s.life.Err(), s.stopTransportBackends(stopCtx))
	}

	done := make(chan error, 1)
	go func() {
		err := s.serveHTTP(ln)
		cancel()
		done <- err
	}()
	return done, nil
}

func (s *Server) prepareServe(ctx context.Context, ln net.Listener) error {
	if ln == nil {
		return errors.New("listener is required")
	}
	if err := ctx.Err(); err != nil {
		_ = ln.Close()
		return err
	}
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok && tcpAddr.Port > 0 {
		s.listenPort.Store(int64(tcpAddr.Port))
	}
	if err := s.startTransportBackends(ctx); err != nil {
		_ = ln.Close()
		return err
	}
	return nil
}

func (s *Server) serveHTTP(ln net.Listener) error {
	s.openSavedForwards(ln.Addr().String())
	s.resumeA2ADeliveries()
	err := s.http.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
	stopErr := s.stopTransportBackends(stopCtx)
	stopCancel()
	if stopErr != nil {
		return errors.Join(err, stopErr)
	}
	return err
}

// startRun counts a run for Shutdown to wait for, or refuses it once Shutdown began.
func (s *Server) startRun() bool {
	s.startMu.Lock()
	defer s.startMu.Unlock()
	if s.life.Err() != nil {
		return false
	}
	s.bgRunsWg.Add(1)
	return true
}

// untilShutdown returns r's context, also cancelled when Shutdown begins: for responses that otherwise end only when
// the browser leaves, which http.Server.Shutdown would wait for until its deadline.
func (s *Server) untilShutdown(r *http.Request) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(r.Context())
	stop := context.AfterFunc(s.life, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

// untilSignedOut returns r's context, cancelled like untilShutdown's and also when the sign-in r came with ends: for
// what stays open and tells its reader more.
func (s *Server) untilSignedOut(r *http.Request) (context.Context, context.CancelFunc) {
	ctx, cancel := s.untilShutdown(r)
	return s.whileSignedIn(r, ctx, cancel)
}

// whileSignedIn cancels ctx also when the sign-in r came with ends.
func (s *Server) whileSignedIn(r *http.Request, ctx context.Context, cancel context.CancelFunc) (context.Context, context.CancelFunc) {
	principal := s.principalOf(r)
	if principal == nil && !trustedCaller(r) { // ended since the route let r in
		cancel()
	}
	if principal == nil || principal.SignIn == "" {
		return ctx, cancel
	}
	drop := s.cfg.Runtime.SignInLinks().Record(principal.SignIn, cancel)
	if !s.cfg.Runtime.SignInController().IsSignInActive(ctx, principal.SignIn) { // ended before Record
		cancel()
	}
	return ctx, func() {
		drop()
		cancel()
	}
}

// trackUnused keeps the connections a browser opened ahead of need, for Shutdown to close.
func (s *Server) trackUnused(conn net.Conn, state http.ConnState) {
	s.unusedMu.Lock()
	defer s.unusedMu.Unlock()
	if state != http.StateNew {
		delete(s.unused, conn)
		return
	}
	if s.life.Err() != nil {
		_ = conn.Close()
		return
	}
	if s.unused == nil {
		s.unused = make(map[net.Conn]struct{})
	}
	s.unused[conn] = struct{}{}
}

// closeUnused closes them: http.Server.Shutdown would give each five seconds to send a request.
func (s *Server) closeUnused() {
	s.unusedMu.Lock()
	defer s.unusedMu.Unlock()
	for conn := range s.unused {
		_ = conn.Close()
	}
}

// Shutdown ends open streams, terminals and harness runs, refuses new ones, and gracefully shuts down the HTTP server.
func (s *Server) Shutdown(ctx context.Context) error {
	s.startMu.Lock()
	s.endLife()
	s.startMu.Unlock()
	s.cancelAllRuns()
	s.closeOAuthManager()
	s.runner.Stop("")
	s.terminals.closeAll()
	s.tunnels.closeAll()
	s.closeUnused()
	httpErr := s.http.Shutdown(ctx)
	transportErr := s.stopTransportBackends(ctx)
	waitDone := make(chan struct{})
	go func() {
		s.bgRunsWg.Wait()
		close(waitDone)
	}()
	select {
	case <-waitDone:
	case <-ctx.Done():
	}
	return errors.Join(httpErr, transportErr)
}
func (s *Server) registerRoute(pattern string, audience RouteAudience, handler http.HandlerFunc) {
	s.routes = append(s.routes, RegisteredRoute{Pattern: pattern, Audience: audience})
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		if !s.requireAudience(w, r, audience) {
			return
		}
		handler(w, r)
	})
}

// RegisteredRoutes returns a copy of every route pattern and audience registered on the server mux.
func (s *Server) RegisteredRoutes() []RegisteredRoute {
	out := make([]RegisteredRoute, len(s.routes))
	copy(out, s.routes)
	return out
}

func (s *Server) registerRoutes() {
	// Public shell, static bundle/asset, health, and sign-in/sign-out routes.
	s.registerRoute("/", AudiencePublic, s.handleIndex)
	s.registerRoute("/classic", AudiencePublic, s.handleClassicIndex)
	s.registerRoute("/classic.css", AudiencePublic, s.handleClassicCSS)
	for _, script := range []string{"/classic.js", "/terminal-input.js", "/terminal-screen.js", "/terminal-pane.js"} {
		s.registerRoute(script, AudiencePublic, s.handleClassicJS)
	}
	s.registerRoute("/p4", AudiencePublic, s.handleChordWeb)
	s.registerRoute("/p4/", AudiencePublic, s.handleChordWeb)
	s.registerRoute("/w/", AudiencePublic, s.handleChordWeb)
	s.registerRoute("/_chord/web/", AudiencePublic, s.handleChordWebBundle)
	s.registerRoute("/tokens.css", AudiencePublic, s.handleThemeCSS)
	s.registerRoute("/fonts/inter/", AudiencePublic, s.handleChordWebAsset)
	s.registerRoute("/logo.png", AudiencePublic, s.handleLogo)
	s.registerRoute("/fonts/", AudiencePublic, s.handleFont)
	s.registerRoute("/plugins/", AudiencePublic, s.handlePluginAsset)
	s.registerRoute("/api/health", AudiencePublic, s.handleHealth)
	s.registerRoute("/api/signin", AudiencePublic, s.handleSignIn)
	s.registerRoute("/_pig-roam/signed-in", AudiencePublic, s.handleSignedInProbe)
	s.registerRoute("/_pig-roam/sign-in/", AudiencePublic, s.handleP4SignIn)
	s.registerRoute("/_pig-roam/sign-out", AudiencePublic, s.handleP4SignOut)
	s.registerRoute("/_pig-roam/invite/", AudiencePublic, s.handleP4SignIn)
	s.registerRoute("/_pi-roam/signed-in", AudiencePublic, s.handleSignedInProbe)
	s.registerRoute("/_pi-roam/sign-in/", AudiencePublic, s.handleP4SignIn)
	s.registerRoute("/_pi-roam/sign-out", AudiencePublic, s.handleP4SignOut)
	s.registerRoute("/_pi-roam/invite/", AudiencePublic, s.handleP4SignIn)
	s.registerRoute("/_p4/plugin-library/", AudiencePublic, s.handlePluginLibrary)
	s.registerRoute("/_p4/signed-in", AudiencePublic, s.handleSignedInProbe)
	s.registerRoute("/_p4/sign-in/", AudiencePublic, s.handleP4SignIn)
	s.registerRoute("/_p4/sign-out", AudiencePublic, s.handleP4SignOut)
	s.registerRoute("/_p4/invite/", AudiencePublic, s.handleP4SignIn)
	s.registerRoute("/_v2/", AudiencePublic, s.handleV2WebUI)

	// Signed-in person routes (each handler enforces its own per-principal World checks).
	s.registerRoute("/api/me/sign-ins", AudienceSignedIn, s.guardMutation(s.handleMeSignIns))
	s.registerRoute("/api/me/sign-ins/", AudienceSignedIn, s.guardMutation(s.handleMeSignIns))
	s.registerRoute("/api/things/locate", AudienceSignedIn, s.handleThingsLocate)
	s.registerRoute("/api/things/who-may", AudienceSignedIn, s.guardMutation(s.handleThingsWhoMay))
	s.registerRoute("/api/things/people", AudienceSignedIn, s.guardMutation(s.handleThingsPeople))
	s.registerRoute("/api/things/persons/", AudienceSignedIn, s.guardMutation(s.handleThingsPersonItem))
	s.registerRoute("/api/things/groups", AudienceSignedIn, s.guardMutation(s.handleThingsGroups))
	s.registerRoute("/api/things/groups/", AudienceSignedIn, s.guardMutation(s.handleThingsGroups))
	s.registerRoute("/api/things/invites", AudienceSignedIn, s.guardMutation(s.handleThingsInvites))
	s.registerRoute("/api/things/invites/", AudienceSignedIn, s.guardMutation(s.handleThingsInvites))
	s.registerRoute("/api/things/picker", AudienceSignedIn, s.handleThingsPicker)
	s.registerRoute("/api/things/workspaces", AudienceSignedIn, s.guardMutation(s.handleThingsWorkspaces))
	s.registerRoute("/api/things/workspaces/", AudienceSignedIn, s.guardMutation(s.handleThingsWorkspaces))
	s.registerRoute("/api/things/workspaces/follow-folder", AudienceSignedIn, s.guardMutation(s.handleWorkspacesFollowFolder))
	s.registerRoute("/api/things/managed", AudienceSignedIn, s.guardMutation(s.handleThingsManaged))
	s.registerRoute("/api/sessions/defaults", AudienceSignedIn, s.guardMutation(s.handleSessionsDefaults))
	s.registerRoute("/api/notes/notebooks", AudienceSignedIn, s.guardMutation(s.handleNotesNotebooks))
	s.registerRoute("/api/notes", AudienceSignedIn, s.guardMutation(s.handleNotesItems))
	s.registerRoute("/api/notes/order", AudienceSignedIn, s.guardMutation(s.handleNotesOrder))
	s.registerRoute("/api/backup/settings", AudienceSignedIn, s.guardMutation(s.handleBackupSettings))
	s.registerRoute("/api/backup/sessions", AudienceSignedIn, s.handleBackupSessions)
	s.registerRoute("/api/v2/transport/status", AudienceSignedIn, s.handleV2TransportStatus)

	// Owner-only routes (default audience).
	s.registerRoute("/_chord/", AudienceOwner, s.handleChordProxy)
	s.registerRoute("/chord", AudienceOwner, s.handleChordLink)
	s.registerRoute("/api/runtime", AudienceOwner, s.handleRuntime)
	s.registerRoute("/api/runtime/stop", AudienceOwner, s.guardMutation(s.handleRuntimeStop))
	s.registerRoute("/api/v2/transport/pair", AudienceOwner, s.guardMutation(s.handleV2TransportPair))
	s.registerRoute("/_v2/api/platform/registries", AudienceOwner, s.handleV2PlatformRegistries)
	s.registerRoute("/api/update", AudienceOwner, s.guardMutation(s.handleUpdate))
	s.registerRoute("/api/update/restart", AudienceOwner, s.guardMutation(s.handleUpdateRestart))
	s.registerRoute("/api/plugins", AudienceOwner, s.handlePlugins)
	s.registerRoute("/api/plugins/apply", AudienceOwner, s.guardMutation(s.handlePluginsApply))
	s.registerRoute("/api/go-plugins/", AudienceOwner, s.handleGoPlugins)
	s.registerRoute("/api/fleet", AudienceOwner, s.handleFleet)
	s.registerRoute("/api/sessions", AudienceOwner, s.handleSessions)
	s.registerRoute("/api/sessions/messages", AudienceOwner, s.handleSessionMessages)
	s.registerRoute("/api/models", AudienceOwner, s.handleModels)
	s.registerRoute("/api/workspace/files", AudienceOwner, s.handleWorkspaceFiles)
	s.registerRoute("/api/workspace/file", AudienceOwner, s.handleWorkspaceFile)
	s.registerRoute("/api/workspace/file/download", AudienceOwner, s.handleWorkspaceFileDownload)
	s.registerRoute("/api/workspace/file/create", AudienceOwner, s.guardMutation(s.handleWorkspaceFileCreate))
	s.registerRoute("/api/workspace/file/rename", AudienceOwner, s.guardMutation(s.handleWorkspaceFileRename))
	s.registerRoute("/api/workspace/file/delete", AudienceOwner, s.guardMutation(s.handleWorkspaceFileDelete))
	s.registerRoute("/api/workspace/worktrees", AudienceOwner, s.guardMutation(s.handleWorkspaceWorktrees))
	s.registerRoute("/api/attachments", AudienceChat, s.guardMutation(s.handleAttachments))
	s.registerRoute("/api/chat/shell", AudienceOwner, s.guardMutation(s.handleChatShell))
	if s.cfg.Runtime == nil || !s.cfg.Runtime.Minimal() {
		s.registerRoute("/api/workspace/diff", AudienceOwner, s.handleWorkspaceDiff)
		s.registerRoute("/api/workspace/status", AudienceOwner, s.handleWorkspaceStatus)
		s.registerRoute("/api/workspace/search", AudienceOwner, s.handleWorkspaceSearch)
		s.registerRoute("/api/workspace/recent", AudienceOwner, s.guardMutation(s.handleWorkspaceRecent))
		s.registerRoute("/api/workspace/select", AudienceOwner, s.guardMutation(s.handleWorkspaceSelect))
		s.registerRoute("/api/workspace/git/stage", AudienceOwner, s.guardMutation(s.handleWorkspaceGitStage))
		s.registerRoute("/api/workspace/git/unstage", AudienceOwner, s.guardMutation(s.handleWorkspaceGitUnstage))
		s.registerRoute("/api/workspace/git/commit", AudienceOwner, s.guardMutation(s.handleWorkspaceGitCommit))
		s.registerRoute("/api/workspace/git/discard", AudienceOwner, s.guardMutation(s.handleWorkspaceGitDiscard))
		s.registerRoute("/api/workspace/git/log", AudienceOwner, s.handleWorkspaceGitLog)
		s.registerRoute("/api/workspace/git/stack", AudienceOwner, s.handleWorkspaceGitStack)
		s.registerRoute("/api/workspace/git/stamp", AudienceOwner, s.handleWorkspaceGitStamp)
		s.registerRoute("/api/workspace/git/files", AudienceOwner, s.handleWorkspaceGitFiles)
		s.registerRoute("/api/workspace/git/patch", AudienceOwner, s.handleWorkspaceGitPatch)
	}
	s.registerRoute("/api/chat/stream", AudienceChat, s.guardMutation(s.handleChatStream))
	s.registerRoute("/api/chat/stop", AudienceChat, s.guardMutation(s.handleChatStop))
	s.registerRoute("/api/chat/queue", AudienceChat, s.guardMutation(s.handleChatQueue))
	s.registerRoute("/api/chat/background", AudienceOwner, s.guardMutation(s.handleChatBackground))
	s.registerRoute("/api/chat/pending", AudienceChat, s.handleChatPending)
	s.registerRoute("/api/chat/respond", AudienceChat, s.guardMutation(s.handleChatRespond))
	s.registerRoute("/api/chat/steer", AudienceChat, s.guardMutation(s.handleChatSteer))
	s.registerRoute("/api/runs", AudienceOwner, s.handleRuns)
	s.registerRoute("/api/mcp/servers", AudienceOwner, s.guardMutation(s.handleMCPServers))
	s.registerRoute("/api/mcp/servers/", AudienceOwner, s.guardMutation(s.handleMCPServers))
	s.registerRoute("/api/mcp/config", AudienceOwner, s.handleMCPConfig)
	s.registerRoute("/api/ssh/config-hosts", AudienceOwner, s.handleSSHConfigHosts)
	s.registerRoute("/api/ssh/hosts", AudienceOwner, s.guardMutation(s.handleSSHHosts))
	s.registerRoute("/api/ssh/hosts/", AudienceOwner, s.guardMutation(s.handleSSHHosts))
	s.registerRoute("/api/ssh/test", AudienceOwner, s.guardMutation(s.handleSSHTest))
	s.registerRoute("/api/ports/forwards", AudienceOwner, s.guardMutation(s.handlePortsForwards))
	s.registerRoute("/api/ports/forwards/", AudienceOwner, s.guardMutation(s.handlePortsForwards))
	s.registerRoute("/api/skills", AudienceOwner, s.handleSkills)
	s.registerRoute("/api/logs", AudienceOwner, s.handleLogs)
	s.registerRoute("/api/logs/stream", AudienceOwner, s.handleLogsStream)
	s.registerRoute("/api/prefs", AudienceOwner, s.guardMutation(s.handlePrefs))
	s.registerRoute("/api/preferences", AudienceSignedIn, s.guardMutation(s.handlePreferences))
	s.registerRoute("/api/preferences/views", AudienceSignedIn, s.handlePreferencesViews)
	s.registerRoute("/api/i18n/de", AudienceSignedIn, s.handleI18nDE)
	s.registerRoute("/api/i18n/languages", AudienceSignedIn, s.handleI18nLanguages)
	s.registerRoute("/api/i18n/resolve", AudienceSignedIn, s.handleI18nResolve)
	s.registerRoute("/api/i18n/page", AudienceSignedIn, s.handleI18nPage)
	for _, loc := range []string{"ja", "zh-Hans", "zh-Hant", "ko", "es", "fr", "zh-CN", "zh-TW", "zh-HK", "zh-SG"} {
		s.registerRoute("/api/i18n/"+loc, AudienceSignedIn, s.handleI18nLocale)
	}
	s.registerRoute("/api/session/permissions", AudienceSignedIn, s.handleSessionPermissions)
	s.registerRoute("/api/workspace/prompt-sources", AudienceOwner, s.handleWorkspacePromptSources)
	s.registerRoute("/api/code/colors", AudienceSignedIn, s.guardMutation(s.handleCodeColors))
	s.registerRoute("/api/files/index", AudienceOwner, s.handleFilesIndex)
	s.registerRoute("/api/files/top", AudienceOwner, s.handleFilesTop)
	s.registerRoute("/api/files/entries", AudienceOwner, s.handleFilesEntries)
	s.registerRoute("/api/files/info", AudienceOwner, s.handleFilesInfo)
	s.registerRoute("/api/files/page", AudienceOwner, s.handleFilesPage)
	s.registerRoute("/api/files/complete", AudienceOwner, s.handleFilesComplete)
	s.registerRoute("/api/files/viewer-pick", AudienceOwner, s.handleFilesViewerPick)
	s.registerRoute("/api/mentions/complete", AudienceOwner, s.guardMutation(s.handleMentionsComplete))
	s.registerRoute("/api/mentions/expand", AudienceOwner, s.guardMutation(s.handleMentionsExpand))
	s.registerRoute("/api/login-import/sources", AudienceOwner, s.handleLoginImportSources)
	s.registerRoute("/api/shell-env/status", AudienceOwner, s.handleShellEnvStatus)
	s.registerRoute("/api/feedback", AudienceOwner, s.guardMutation(s.handleFeedback))
	s.registerRoute("/api/schedules", AudienceOwner, s.guardMutation(s.handleSchedules))
	s.registerRoute("/api/schedules/", AudienceOwner, s.guardMutation(s.handleSchedules))
	s.registerRoute("/api/system/resources", AudienceOwner, s.handleSystemResources)
	s.registerRoute("/api/config", AudienceOwner, s.guardMutation(s.handleConfig))
	s.registerRoute("/api/config/open", AudienceOwner, s.guardMutation(s.handleConfig))
	s.registerRoute("/api/terminals", AudienceOwner, s.handleTerminals)
	s.registerRoute("/api/terminals/", AudienceOwner, s.handleTerminalSubroute)
	s.registerRoute("/api/durable/conversations", AudienceShared, s.guardMutation(s.handleDurableConversations))
	s.registerRoute("/api/durable/conversations/{id}/entries", AudienceShared, s.guardMutation(s.handleDurableConversationEntries))
	s.registerRoute("/api/durable/conversations/{id}/live", AudienceShared, s.guardMutation(s.handleChatLive))
	s.registerRoute("/api/durable/conversations/", AudienceOwner, s.guardMutation(s.handleDurableConversationSubroute))
	s.registerRoute("/api/workers", AudienceOwner, s.handleWorkers)
	s.registerRoute("/api/secrets", AudienceOwner, s.guardMutation(s.handleSecrets))
	s.registerRoute("/api/providers", AudienceOwner, s.guardMutation(s.handleProviders))
	s.registerRoute("/api/providers/detected", AudienceOwner, s.handleProvidersDetected)
	s.registerRoute("/api/providers/setup", AudienceOwner, s.handleProviderSetup)
	s.registerRoute("/api/providers/setup/", AudienceOwner, s.guardMutation(s.handleProviderSetupChange))
	s.registerRoute("/api/providers/oauth/flows", AudienceOwner, s.handleProviderOAuthFlows)
	s.registerRoute("/api/providers/oauth/start", AudienceOwner, s.guardMutation(s.handleProviderOAuthStart))
	s.registerRoute("/api/providers/oauth/attempts/", AudienceOwner, s.guardMutation(s.handleProviderOAuthAttempt))
	s.registerRoute("/api/things", AudienceOwner, s.guardMutation(s.handleThings))
	s.registerRoute("/api/things/", AudienceOwner, s.guardMutation(s.handleThings))
	s.registerRoute("/api/workspace/folders", AudienceOwner, s.guardMutation(s.handleWorkspaceFolders))
	s.registerRoute("/api/coding/projects", AudienceShared, s.guardMutation(s.handleCodingProjects))
	s.registerRoute("/api/coding/projects/", AudienceShared, s.guardMutation(s.handleCodingProjectItem))
	s.registerRoute("/api/control/plugins", AudienceOwner, s.handleControlPlugins)
	s.registerRoute("/api/coding/active-sessions", AudienceOwner, s.handleCodingActiveSessions)
	s.registerRoute("/api/coding/read-at", AudienceOwner, s.guardMutation(s.handleCodingReadAt))
	s.registerRoute("/api/tools", AudienceOwner, s.guardMutation(s.handleTools))
	s.registerRoute("/api/backup/export", AudienceOwner, s.handleBackupExport)
	s.registerRoute("/api/backup/import", AudienceOwner, s.guardMutation(s.handleBackupImport))
	s.registerRoute("/api/p4/mcp/status", AudienceOwner, s.handleP4MCPStatus)
	s.registerRoute("/api/p4/mcp/command-line", AudienceOwner, s.guardMutation(s.handleP4MCPCommandLine))
	s.registerRoute("/api/p4/ssh/targets", AudienceOwner, s.handleP4SSHTargets)
	s.registerRoute("/api/p4/ssh/parse-config", AudienceOwner, s.guardMutation(s.handleP4SSHParseConfig))
	s.registerRoute("/api/p4/prompt/context", AudienceOwner, s.handleP4PromptContext)
	s.registerRoute("/api/p4/prompt/template-fill", AudienceOwner, s.guardMutation(s.handleP4PromptTemplateFill))
	s.registerRoute("/api/p4/terminals/state", AudienceOwner, s.handleP4TerminalsState)
	s.registerRoute("/api/p4/terminals/keys", AudienceOwner, s.guardMutation(s.handleP4TerminalsKeys))
	s.registerAgentToAgentRoutes()
	s.registerRoute("/api/p4/coding/layout", AudienceOwner, s.handleP4CodingLayout)
	s.registerRoute("/api/p4/coding/session-settings", AudienceOwner, s.handleP4CodingSessionSettings)
	s.registerRoute("/api/p4/requests/outcome", AudienceOwner, s.handleP4RequestsOutcome)
	s.registerRoute("/api/p4/requests/inbox-revision", AudienceOwner, s.handleP4RequestsInboxRevision)
	s.registerRoute("/api/p4/requests/raise", AudienceOwner, s.guardMutation(s.handleP4RequestsRaise))
	s.registerRoute("/api/p4/requests/settle", AudienceOwner, s.guardMutation(s.handleP4RequestsSettle))
	s.registerRoute("/api/p4/requests/wakes", AudienceOwner, s.handleP4RequestsWakes)
	s.registerRoute("/api/p4/requests/wakes/ack", AudienceOwner, s.guardMutation(s.handleP4RequestsWakeAck))
	s.registerRoute("/api/p4/control/tools", AudienceOwner, s.handleP4ControlTools)
	s.registerRoute("/api/p4/chrome/state", AudienceSignedIn, s.handleP4ChromeState)
	s.registerRoute("/api/p4/auth/texts", AudienceSignedIn, s.handleP4AuthTexts)
	s.registerRoute("/api/p4/transcript/summary", AudienceOwner, s.handleP4TranscriptSummary)
	s.registerRoute("/api/p4/things/summary", AudienceSignedIn, s.handleP4ThingsSummary)
	s.registerRoute("/api/p4/api-v1/info", AudienceSignedIn, s.handleP4APIV1Info)
	s.registerRoute("/api/p4/core/daemons", AudienceOwner, s.handleP4CoreDaemons)
	s.registerRoute("/api/p4/harness/tools", AudienceOwner, s.handleP4HarnessTools)
	s.registerRoute("/api/p4/sessions/naming", AudienceOwner, s.guardMutation(s.handleP4SessionsNaming))
	s.registerRoute("/api/p4/providers/offers", AudienceOwner, s.handleP4ProvidersOffers)
	s.registerRoute("/api/p4/secrets/vault-selection", AudienceOwner, s.handleP4SecretsVaultSelection)
	s.registerRoute("/api/p4/host-bridge/spec", AudienceSignedIn, s.handleP4HostBridgeSpec)
	s.registerRoute("/api/p4/environments/local", AudienceOwner, s.handleP4EnvironmentsLocal)
	s.registerRoute("/api/p4/backup/commands", AudienceOwner, s.handleP4BackupCommands)
	s.registerRoute("/api/p4/subagents/tasks", AudienceOwner, s.handleP4SubagentsTasks)
	s.registerRoute("/api/p4/sign-in/summary", AudienceSignedIn, s.handleP4SignInSummary)
	s.registerRoute("/api/roam/prompt/settings", AudienceOwner, s.guardMutation(s.handleRoamPromptSettings))
	s.registerRoute("/api/roam/people/end-sign-ins", AudienceOwner, s.guardMutation(s.handleRoamEndPersonSignIns))
}

func (s *Server) getChordProxy() (*httputil.ReverseProxy, string) {
	if s.cfg.Runtime == nil {
		return nil, ""
	}
	st := s.cfg.Runtime.Liveness()
	if !st.ChordActive || strings.TrimSpace(st.ChordURL) == "" {
		return nil, ""
	}
	targetStr := strings.TrimSpace(st.ChordURL)
	s.proxyMu.Lock()
	defer s.proxyMu.Unlock()
	if s.chordProxy != nil && s.proxyURL == targetStr {
		return s.chordProxy, targetStr
	}
	target, err := url.Parse(targetStr)
	if err != nil || target.Scheme == "" || target.Host == "" {
		return nil, ""
	}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = target.Host
			// Strip proxy forwarding headers so Chord's loopback-only HTTP guard sees a direct 127.0.0.1 request.
			pr.Out.Header.Del("X-Forwarded-For")
			pr.Out.Header.Del("X-Forwarded-Host")
			pr.Out.Header.Del("X-Forwarded-Proto")
			pr.Out.Header.Del("Forwarded")
			// Only rewrite Origin after wrapAPIHostGuard has verified it matches the request origin (same-origin);
			// Chord rejects any Origin that differs from its own internal loopback listen address.
			if orig := strings.TrimSpace(pr.In.Header.Get("Origin")); orig != "" && sameRequestOrigin(pr.In, orig) {
				pr.Out.Header.Set("Origin", targetStr)
			} else {
				pr.Out.Header.Del("Origin")
			}
		},
	}
	proxy.ModifyResponse = func(resp *http.Response) error {
		// Rewrite Chord's CSP script-src origin from the internal Chord port to the unified PiG Roam origin ('self')
		// and strip the internal ws://127.0.0.1:<port> from connect-src so browsers use 'self' cleanly.
		if csp := resp.Header.Get("Content-Security-Policy"); csp != "" {
			resp.Header.Set("Content-Security-Policy", rewriteChordProxyCSP(csp, targetStr))
		}
		// A browser closes a socket that accepts none of the protocols it offered. Upstream's WebSocket server accepts the
		// first offered; the plugin host names none. Only the link's own name is ever repeated: the other one is a sign-in.
		const accepted = "Sec-WebSocket-Protocol"
		if resp.StatusCode == http.StatusSwitchingProtocols && resp.Header.Get(accepted) == "" && resp.Request != nil {
			if first, _, _ := strings.Cut(resp.Request.Header.Get(accepted), ","); strings.TrimSpace(first) == base.LinkProtocol {
				resp.Header.Set(accepted, base.LinkProtocol)
			}
		}
		return nil
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		if r.Context().Err() != nil {
			return // The browser left, or the server is stopping.
		}
		s.recordLog("error", "chord", fmt.Sprintf("proxy %s: %v", r.URL.Path, err))
		http.Error(w, "chord runtime is not answering", http.StatusBadGateway)
	}
	s.proxyURL = targetStr
	s.chordProxy = proxy
	return proxy, targetStr
}

func rewriteChordProxyCSP(csp, targetStr string) string {
	csp = strings.ReplaceAll(csp, targetStr+"/_chord/web/", "'self'")
	wsTarget := strings.Replace(targetStr, "http", "ws", 1)
	csp = strings.ReplaceAll(csp, " "+wsTarget, "")
	csp = strings.ReplaceAll(csp, wsTarget, "")
	return csp
}

func (s *Server) serveProxy(proxy *httputil.ReverseProxy, w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.untilShutdown(r)
	defer cancel()
	proxy.ServeHTTP(w, r.WithContext(ctx))
}

func (s *Server) handleChordProxy(w http.ResponseWriter, r *http.Request) {
	proxy, _ := s.getChordProxy()
	if proxy == nil {
		http.Error(w, "chord runtime not active", http.StatusServiceUnavailable)
		return
	}
	s.serveProxy(proxy, w, r)
}

// handleChordLink serves a page's live link, which ends when the sign-in that opened it does.
func (s *Server) handleChordLink(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if p := s.principalOf(r); p != nil && p.SignIn != "" {
		if links := s.cfg.Runtime.SignInLinks(); links != nil {
			defer links.Record(p.SignIn, cancel)()
			// Asked again once recorded: a sign-out in between found no link to close.
			if !s.cfg.Runtime.SignInController().IsSignInActive(ctx, p.SignIn) {
				writeJSONError(w, http.StatusUnauthorized, signInFirstMsg)
				return
			}
		}
	}
	s.handleChordProxy(w, r.WithContext(ctx))
}

// handleChordWebBundle serves public GET/HEAD /_chord/web/* static bundles only,
// strictly refusing any path that does not resolve strictly inside /_chord/web/.
func (s *Server) handleChordWebBundle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	cleaned := path.Clean(r.URL.Path)
	if !strings.HasPrefix(cleaned, "/_chord/web/") || cleaned != r.URL.Path {
		writeJSONError(w, http.StatusForbidden, "invalid bundle path")
		return
	}
	s.handleChordProxy(w, r)
}

// handleThemeCSS serves the page's theme to the sign-in pages, which have no bundle.
func (s *Server) handleThemeCSS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "", time.Time{}, strings.NewReader(runtime.ThemeCSS()))
}

// handleChordWebAsset serves public GET/HEAD /fonts/inter/* via Chord.
func (s *Server) handleChordWebAsset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	cleaned := path.Clean(r.URL.Path)
	if cleaned != r.URL.Path || !strings.HasPrefix(cleaned, "/fonts/inter/") {
		writeJSONError(w, http.StatusForbidden, "invalid asset path")
		return
	}
	s.handleChordProxy(w, r)
}
func (s *Server) handleChordWeb(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	proxy, _ := s.getChordProxy()
	if proxy == nil {
		s.serveStaticIndex(w, r)
		return
	}
	s.serveProxy(proxy, w, r)
}

func (s *Server) handleClassicIndex(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.serveStaticIndex(w, r)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" && r.URL.Path != "/index.html" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Query().Get("classic") != "1" && r.URL.Query().Get("legacy") != "1" {
		if proxy, _ := s.getChordProxy(); proxy != nil {
			s.serveProxy(proxy, w, r)
			return
		}
	}
	s.serveStaticIndex(w, r)
}

func (s *Server) serveStaticIndex(w http.ResponseWriter, r *http.Request) {
	data, err := staticFS.ReadFile("static/index.html")
	if err != nil {
		http.Error(w, "embedded ui missing", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy",
		"default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; connect-src 'self'; img-src 'self' data:; media-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	_, _ = w.Write(data)
}

func (s *Server) handleClassicCSS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	data, err := staticFS.ReadFile("static/classic.css")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

func (s *Server) handleClassicJS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	data, err := staticFS.ReadFile("static" + r.URL.Path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

// handleFont serves the page's typeface: the sign-in page needs it before anyone is signed in.
func (s *Server) handleFont(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	name := path.Base(r.URL.Path)
	data, err := staticFS.ReadFile("static/fonts/" + name)
	kind := map[string]string{".woff2": "font/woff2", ".css": "text/css; charset=utf-8", ".txt": "text/plain; charset=utf-8"}[path.Ext(name)]
	if err != nil || kind == "" || r.URL.Path != "/fonts/"+name {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}

// handlePluginLibrary serves the code Pi Roam's own plugins draw with. It holds no data, so it needs no sign-in.
func (s *Server) handlePluginLibrary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if r.URL.Path != "/_p4/plugin-library/"+path.Base(r.URL.Path) {
		http.NotFound(w, r)
		return
	}
	pluginlib.Serve(w, r)
}

func builtInPiGHarness() fleet.Harness {
	return fleet.Harness{
		ID:             "pig",
		Name:           "PiG (built-in)",
		BinaryPath:     "",
		Description:    "Built-in in-process PiG coding agent",
		Capabilities:   []string{"in-process", "json-stream", "tools"},
		ThinkingLevels: []string{"off", "minimal", "low", "medium", "high", "xhigh"},
		Accent:         "#6366f1",
		Source:         "built-in",
	}
}

func (s *Server) discoverHarnesses() []fleet.Harness {
	var decls []fleet.HarnessDecl
	if s.cfg.Runtime != nil {
		decls = s.cfg.Runtime.PluginHarnesses()
	}
	harnesses := fleet.DiscoverHarnessesWithDecls(decls, s.cfg.BinDirs...)
	for _, h := range harnesses {
		if h.ID == "pig" {
			return harnesses
		}
	}
	return append([]fleet.Harness{builtInPiGHarness()}, harnesses...)
}

func (s *Server) resolveHarness(id string) (fleet.Harness, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return fleet.Harness{}, false
	}
	for _, h := range s.discoverHarnesses() {
		if h.ID == id {
			return h, true
		}
	}
	if id == "pig" {
		return builtInPiGHarness(), true
	}
	return fleet.Harness{}, false
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.isOwner(r) {
		// Anyone may ask whether PiG Roam is there; what it holds, and where, is the owner's.
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	harnesses := s.discoverHarnesses()
	resp := map[string]any{
		"ok":           true,
		"service":      "pig-roam",
		"version":      Version,
		"build":        Build,
		"cwd":          s.currentCWD(),
		"harnessCount": len(harnesses),
		"activeRuns":   s.runner.ActiveCount(),
	}
	if s.cfg.Runtime != nil {
		st := s.cfg.Runtime.Liveness()
		resp["instance"] = st.Name
		resp["chordActive"] = st.ChordActive
		resp["durableActive"] = st.DurableActive
		resp["applyCount"] = st.ApplyCount
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleRuntime(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.cfg.Runtime == nil {
		writeJSON(w, http.StatusOK, runtime.RuntimeStatus{
			Name:         runtime.DefaultInstanceName,
			PID:          os.Getpid(),
			CWD:          s.currentCWD(),
			ChordError:   "runtime not attached",
			DurableError: "runtime not attached",
			Plugins:      []runtime.PluginInfo{},
			DirtyPlugins: []string{},
		})
		return
	}
	st := s.cfg.Runtime.Status()
	st.CWD = s.currentCWD()
	if !admission.Decide(admission.Input{
		Origin:        s.requestOrigin(r),
		Action:        admission.ActionRevealOwnerLink,
		Auth:          s.requestAuthLevel(r),
		TrustedCaller: trustedCaller(r),
	}).Allowed {
		// Match /api/signin?reveal=1: never return Chord's one-time ownerLink to non-loopback peers.
		st.OwnerLink = ""
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handlePlugins(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.cfg.Runtime == nil {
		writeJSON(w, http.StatusOK, runtime.PluginsStatus{
			Plugins:      []runtime.PluginInfo{},
			DirtyPlugins: []string{},
		})
		return
	}
	writeJSON(w, http.StatusOK, s.cfg.Runtime.Plugins())
}

func (s *Server) handleGoPlugins(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.cfg.Runtime == nil {
		http.NotFound(w, r)
		return
	}
	s.cfg.Runtime.GoPluginHandler().ServeHTTP(w, r)
}

func (s *Server) handlePluginsApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.cfg.Runtime == nil {
		writeJSON(w, http.StatusServiceUnavailable, runtime.ApplyResult{
			OK:              false,
			AppliedAt:       time.Now().UTC(),
			ReloadedPlugins: []string{},
			DirtyPlugins:    []string{},
			Steps:           []string{},
			Error:           "runtime not attached",
			Errors:          []string{"runtime not attached"},
		})
		return
	}
	res, err := s.cfg.Runtime.Apply(r.Context())
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, res)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRuntimeStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"stopping": true,
	})
	if s.cfg.OnStop != nil {
		go func() {
			time.Sleep(50 * time.Millisecond)
			s.cfg.OnStop()
		}()
	} else {
		go func() {
			time.Sleep(50 * time.Millisecond)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = s.Shutdown(ctx)
		}()
	}
}

func (s *Server) cliExtensionDiagnostics() harness.CLIExtensionDiagnostics {
	return harness.InspectUserCLIExtensions(s.agentDir(), s.cfg.AllowUserCLIExtensions)
}

func (s *Server) handleFleet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	harnesses := s.discoverHarnesses()
	writeJSON(w, http.StatusOK, map[string]any{
		"harnesses":     harnesses,
		"count":         len(harnesses),
		"cliExtensions": s.cliExtensionDiagnostics(),
	})
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sessions := fleet.DiscoverSessions(fleet.DiscoverOptions{
		HomeDir: s.cfg.HomeDir,
	})
	groups := fleet.GroupSessionsByProject(sessions)
	writeJSON(w, http.StatusOK, map[string]any{
		"cwd":      s.currentCWD(),
		"sessions": sessions,
		"groups":   groups,
		"count":    len(sessions),
	})
}

func (s *Server) handleSessionMessages(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sessionPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if sessionPath == "" {
		writeJSONError(w, http.StatusBadRequest, "missing path query parameter")
		return
	}
	maxMessages := fleet.DefaultMaxSessionMessages
	if rawMax := strings.TrimSpace(r.URL.Query().Get("max")); rawMax != "" {
		if n, err := strconv.Atoi(rawMax); err == nil && n > 0 {
			if n > 2000 {
				n = 2000
			}
			maxMessages = n
		}
	}
	messages, err := fleet.ReadSessionMessagesInHome(sessionPath, s.cfg.HomeDir, maxMessages)
	if err != nil {
		switch {
		case errors.Is(err, fleet.ErrPathOutsideSessionRoots):
			writeJSONError(w, http.StatusForbidden, err.Error())
		case os.IsNotExist(err):
			writeJSONError(w, http.StatusNotFound, "session file not found")
		default:
			writeJSONError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":     sessionPath,
		"messages": messages,
		"count":    len(messages),
		"live":     s.chatStateOf(sessionKey(sessionPath)),
	})
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	models := s.discoverModels()
	defaultModel := s.defaultModelOf(r, models)
	writeJSON(w, http.StatusOK, map[string]any{
		"models":       models,
		"count":        len(models),
		"defaultModel": defaultModel,
	})
}

// defaultModelOf returns the model a new session starts with: the one its project (?project=,
// a folder) was made with, else the one Session defaults choose while it is offered, then the one pig itself starts with, else the first one offered
// (upstream useDefaultsModel, which has no second program with a default of its own).
func (s *Server) defaultModelOf(r *http.Request, models []fleet.ModelOption) string {
	caller, _, _ := s.callerForRequest(r)
	return s.defaultModelFor(r.Context(), caller, r.URL.Query().Get("project"), models)
}

func (s *Server) defaultModelFor(ctx context.Context, caller things.Caller, project string, models []fleet.ModelOption) string {
	if len(models) == 0 {
		return ""
	}
	if project, ok := s.cfg.Runtime.CodingProjectAt(project); ok {
		for _, m := range models {
			if m.ID == project.Model {
				return m.ID
			}
		}
	}
	if caller.Kind != "" {
		snap, err := s.cfg.Runtime.SessionDefaultsAt(ctx, caller, "")
		if err == nil && snap.Defaults.Model != nil {
			for _, m := range models {
				if m.Provider == string(snap.Defaults.Model.Provider) && m.Model == string(snap.Defaults.Model.Model) {
					return m.ID
				}
			}
		}
	}
	if ad := s.agentDir(); ad != "" {
		var pig struct {
			Provider string `json:"defaultProvider"`
			Model    string `json:"defaultModel"`
		}
		if raw, err := os.ReadFile(filepath.Join(ad, "settings.json")); err == nil && json.Unmarshal(raw, &pig) == nil {
			for _, m := range models {
				if m.Provider == pig.Provider && m.Model == pig.Model {
					return m.ID
				}
			}
		}
	}
	return models[0].ID
}

// resolveRequestCWD confines requested working directories on read/git endpoints to the
// current workspace root or one of the user's opened recent workspaces (or a subdirectory
// inside them). Any path outside those roots falls back to the active workspace root.
func (s *Server) resolveRequestCWD(raw string) string {
	fallback := s.currentCWD()
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return fallback
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return fallback
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return fallback
	}
	if s.cfg.Runtime.InScratch(resolved) {
		return resolved
	}
	allowedRoots := []string{fallback}
	for _, rec := range s.listRecentWorkspaces(fallback) {
		if rec.Path != "" {
			allowedRoots = append(allowedRoots, rec.Path)
		}
	}
	for _, root := range allowedRoots {
		if root == "" {
			continue
		}
		rAbs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		if rEval, err := filepath.EvalSymlinks(rAbs); err == nil {
			rAbs = rEval
		}
		if pathWithinDir(resolved, rAbs) {
			return filepath.Clean(resolved)
		}
	}
	return fallback
}

// resolveStrictRequestCWD resolves raw against the current workspace root and recent workspaces,
// returning ("", false) instead of falling back when raw is inaccessible or outside opened workspaces.
func (s *Server) resolveStrictRequestCWD(raw string) (string, bool) {
	fallback := s.currentCWD()
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, true
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", false
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", false
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", false
	}
	if s.cfg.Runtime.InScratch(resolved) {
		return resolved, true
	}
	allowedRoots := []string{fallback}
	for _, rec := range s.listRecentWorkspaces(fallback) {
		if rec.Path != "" {
			allowedRoots = append(allowedRoots, rec.Path)
		}
	}
	for _, root := range allowedRoots {
		if root == "" {
			continue
		}
		rAbs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		if rEval, err := filepath.EvalSymlinks(rAbs); err == nil {
			rAbs = rEval
		}
		if pathWithinDir(resolved, rAbs) {
			return filepath.Clean(resolved), true
		}
	}
	return "", false
}

func (s *Server) listRecentWorkspaces(current string) []runtime.RecentWorkspace {
	if s.cfg.Runtime != nil {
		return s.cfg.Runtime.ListRecentWorkspaces(current)
	}
	if current == "" {
		return []runtime.RecentWorkspace{}
	}
	base := filepath.Base(current)
	if base == "" || base == "." || base == string(filepath.Separator) {
		base = current
	}
	return []runtime.RecentWorkspace{{
		Path:     current,
		Name:     base,
		LastUsed: time.Now().UTC().Format(time.RFC3339),
	}}
}

func (s *Server) handleWorkspaceRecent(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cwd := s.currentCWD()
		writeJSON(w, http.StatusOK, map[string]any{
			"cwd":    cwd,
			"recent": s.listRecentWorkspaces(cwd),
		})
	case http.MethodDelete:
		target := strings.TrimSpace(r.URL.Query().Get("path"))
		if target == "" {
			writeJSONError(w, http.StatusBadRequest, "missing path query parameter")
			return
		}
		var recent []runtime.RecentWorkspace
		if s.cfg.Runtime != nil {
			list, err := s.cfg.Runtime.RemoveRecentWorkspace(target)
			if err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
			recent = list
		} else {
			recent = []runtime.RecentWorkspace{}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"cwd":    s.currentCWD(),
			"recent": recent,
		})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleWorkspaceSelect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	if !decodeJSON(w, r, 1<<20, &req) {
		return
	}
	// Non-loopback callers may only switch to an already-known recent workspace or
	// subdirectory of the current workspace unless --allow-remote-terminal is enabled.
	if !admission.Decide(admission.Input{
		Origin:              s.requestOrigin(r),
		Action:              admission.ActionWorkspaceFolder,
		AllowRemoteTerminal: s.cfg.AllowRemoteTerminal,
	}).Allowed {
		abs, err := filepath.Abs(strings.TrimSpace(req.Path))
		if err != nil {
			writeJSONError(w, http.StatusForbidden, "remote workspace selection refused")
			return
		}
		if eval, err := filepath.EvalSymlinks(abs); err == nil {
			abs = eval
		}
		if !s.mayUseFolder(r, abs) {
			writeJSONError(w, http.StatusForbidden, "remote workspace selection outside opened workspaces requires --allow-remote-terminal")
			return
		}
	}
	cwd, err := s.SetCWD(req.Path)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cwd":    cwd,
		"recent": s.listRecentWorkspaces(cwd),
	})
}

func (s *Server) handleWorkspaceFiles(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	root := s.resolveRequestCWD(r.URL.Query().Get("cwd"))
	files, err := fleet.ListFiles(r.Context(), root, 400)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cwd":   root,
		"files": files,
		"count": len(files),
	})
}

func (s *Server) handleWorkspaceFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	relPath := r.URL.Query().Get("path")
	if relPath == "" {
		writeJSONError(w, http.StatusBadRequest, "missing path query parameter")
		return
	}
	root := s.resolveRequestCWD(r.URL.Query().Get("cwd"))
	preview, err := fleet.ReadFilePreview(root, relPath, files.FilesTextMax)
	if err != nil {
		switch {
		case errors.Is(err, fleet.ErrPathOutsideWorkspace):
			writeJSONError(w, http.StatusForbidden, err.Error())
		case os.IsNotExist(err):
			writeJSONError(w, http.StatusNotFound, "file not found")
		default:
			writeJSONError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) handleWorkspaceDiff(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	root := s.resolveRequestCWD(r.URL.Query().Get("cwd"))
	file := strings.TrimSpace(r.URL.Query().Get("file"))
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	res := fleet.GitDiffFile(ctx, root, file)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleWorkspaceStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	root := s.resolveRequestCWD(r.URL.Query().Get("cwd"))
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	res := fleet.GitStatus(ctx, root)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleWorkspaceSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	root := s.resolveRequestCWD(r.URL.Query().Get("cwd"))
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	limit := fleet.DefaultMaxSearchMatches
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	matches, err := fleet.SearchFiles(r.Context(), root, query, limit)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cwd":     root,
		"query":   query,
		"matches": matches,
	})
}

func (s *Server) handleWorkers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.cfg.Runtime == nil {
		writeJSON(w, http.StatusOK, runtime.WorkerStatus{
			Enabled:       false,
			Kinds:         []string{},
			ActiveWorkers: 0,
			IdleMs:        runtime.DefaultWorkerIdleTimeout.Milliseconds(),
		})
		return
	}
	writeJSON(w, http.StatusOK, s.cfg.Runtime.WorkerStatus())
}

func (s *Server) handleDurableConversations(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "durable runtime not attached")
		return
	}
	switch r.Method {
	case http.MethodGet:
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		reader, all, ok := s.readerOf(w, r)
		if !ok {
			return
		}
		var conversations []runtime.DurableConversationSummary
		var err error
		if all {
			conversations, err = s.cfg.Runtime.ListDurableConversations(ctx)
		} else {
			conversations, err = s.cfg.Runtime.SharedConversations(ctx, reader)
		}
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"conversations": conversations,
			"count":         len(conversations),
		})
	case http.MethodPost:
		var req struct {
			Title string `json:"title"`
			Model string `json:"model"`
			CWD   string `json:"cwd"`
			// Scratch asks for an empty folder of its own: a chat without a project.
			Scratch bool `json:"scratch"`
			// Project is the folder of the project the session belongs to when it works in another one.
			Project string `json:"project"`
		}
		if r.Body != nil {
			if !decodeOptional(w, r, 64*1024, &req) {
				return
			}
		}
		cwd := s.currentCWD()
		if explicit := strings.TrimSpace(req.CWD); explicit != "" {
			resolved, ok := s.resolveStrictRequestCWD(explicit)
			if !ok {
				writeJSONError(w, http.StatusForbidden, "folder is not accessible inside opened workspaces")
				return
			}
			cwd = resolved
		} else if req.Scratch {
			folder, err := s.cfg.Runtime.NewScratchFolder()
			if err != nil {
				s.writeError(w, http.StatusInternalServerError, err)
				return
			}
			cwd = folder
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		project := strings.TrimSpace(req.Project)
		if project != "" {
			if _, ok := s.cfg.Runtime.CodingProjectAt(project); !ok {
				writeJSONError(w, http.StatusNotFound, "that project isn't here")
				return
			}
		}
		// A session is made with a model: what Session defaults say later is for later ones.
		model := strings.TrimSpace(req.Model)
		if model == "" {
			caller, _, _ := s.callerForRequest(r)
			model = s.defaultModelFor(ctx, caller, cmp.Or(project, cwd), s.modelsInTime(ctx))
		}
		conv, err := s.cfg.Runtime.CreateDurableConversationIn(ctx, req.Title, cwd, project)
		if err == nil {
			conv, err = s.cfg.Runtime.SetDurableConversationModel(ctx, conv.ID, model)
		}
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"conversation": conv,
		})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleDurableConversationSubroute(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "durable runtime not attached")
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/durable/conversations/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
		writeJSONError(w, http.StatusNotFound, "not found")
		return
	}
	convID := strings.TrimSpace(parts[0])

	if len(parts) == 1 {
		s.handleDurableConversationItem(w, r, convID)
		return
	}
	if len(parts) != 2 {
		writeJSONError(w, http.StatusNotFound, "not found")
		return
	}
	action := parts[1]

	switch action {
	case "fork":
		s.handleDurableConversationFork(w, r, convID)
	case "rewind":
		s.handleDurableConversationRewind(w, r, convID)
	case "archive":
		s.handleDurableConversationArchive(w, r, convID)
	case "pin":
		s.handleDurableConversationPin(w, r, convID)
	case "compact":
		s.handleDurableConversationCompact(w, r, convID)
	case "export":
		if s.cfg.Runtime.Minimal() {
			writeJSONError(w, http.StatusNotFound, "not found")
			return
		}
		s.handleDurableConversationExport(w, r, convID)
	default:
		writeJSONError(w, http.StatusNotFound, "not found")
	}
}

func (s *Server) handleDurableConversationItem(w http.ResponseWriter, r *http.Request, convID string) {
	switch r.Method {
	case http.MethodPatch:
		var req struct {
			Title string `json:"title"`
			Model string `json:"model"`
		}
		if !decodeJSON(w, r, 64*1024, &req) {
			return
		}
		if strings.TrimSpace(req.Title) == "" && strings.TrimSpace(req.Model) == "" {
			writeJSONError(w, http.StatusBadRequest, "title or model is required")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		conv, err := s.cfg.Runtime.SetDurableConversationModel(ctx, convID, req.Model)
		if err == nil && strings.TrimSpace(req.Title) != "" {
			conv, err = s.cfg.Runtime.RenameDurableConversation(ctx, convID, req.Title)
		}
		if err != nil {
			status := http.StatusInternalServerError
			if strings.Contains(err.Error(), "not found") {
				status = http.StatusNotFound
			} else if strings.Contains(err.Error(), "invalid") || strings.Contains(err.Error(), "required") {
				status = http.StatusBadRequest
			}
			s.writeError(w, status, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"conversation": conv,
		})
	case http.MethodDelete:
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if err := s.cfg.Runtime.DeleteDurableConversation(ctx, convID); err != nil {
			status := http.StatusInternalServerError
			if strings.Contains(err.Error(), "not found") {
				status = http.StatusNotFound
			} else if strings.Contains(err.Error(), "invalid") {
				status = http.StatusBadRequest
			}
			s.writeError(w, status, err)
			return
		}
		if n, err := strconv.ParseUint(convID, 10, 64); err == nil {
			if err := s.removeSession(ctx, strconv.FormatUint(n, 10)); err != nil {
				s.recordLog("error", "chat", fmt.Sprintf("conversation %s: delete its agent session: %v", convID, err))
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true,
			"id": convID,
		})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleDurableConversationExport(w http.ResponseWriter, r *http.Request, convID string) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	format := strings.TrimSpace(r.URL.Query().Get("format"))
	if format == "" {
		format = "md"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	payload, contentType, err := s.cfg.Runtime.ExportDurableConversation(ctx, convID, format)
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
	ext := "md"
	if strings.HasPrefix(contentType, "application/json") {
		ext = "json"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="conversation-%s.%s"`, convID, ext))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
}

func (s *Server) handleDurableConversationEntries(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "durable runtime not attached")
		return
	}
	convID := strings.TrimSpace(r.PathValue("id"))
	switch r.Method {
	case http.MethodGet:
		reader, all, ok := s.readerOf(w, r)
		if !ok {
			return
		}
		limit := 500
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 {
				limit = n
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		// Asked first: a run that ends in between has saved its answer by then.
		live := s.chatStateOf(conversationKey(convID))
		var entries []runtime.DurableEntryView
		var err error
		if all {
			entries, err = s.cfg.Runtime.DurableConversationEntries(ctx, convID, limit)
		} else {
			entries, err = s.cfg.Runtime.SharedConversationEntries(ctx, reader, convID, limit)
		}
		if err != nil {
			status := http.StatusInternalServerError
			if strings.Contains(err.Error(), "not found") {
				status = http.StatusNotFound
			} else if strings.Contains(err.Error(), "invalid conversation id") {
				status = http.StatusBadRequest
			}
			s.writeError(w, status, err)
			return
		}
		s.nameWriters(entries, reader)
		writeJSON(w, http.StatusOK, map[string]any{
			"conversationId": convID, "entries": entries, "count": len(entries), "live": live,
			"canSend": all || s.sharedAccess(ctx, r, convID) >= runtime.MaySend,
		})
	case http.MethodPost:
		var req struct {
			Role string `json:"role"`
			Text string `json:"text"`
		}
		if !decodeJSON(w, r, 1<<20, &req) {
			return
		}
		if strings.TrimSpace(req.Text) == "" {
			writeJSONError(w, http.StatusBadRequest, "text is required")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		entry, err := s.cfg.Runtime.AppendDurableMessage(ctx, convID, req.Role, req.Text)
		if err != nil {
			status := http.StatusInternalServerError
			if strings.Contains(err.Error(), "not found") {
				status = http.StatusNotFound
			} else if strings.Contains(err.Error(), "invalid") || strings.Contains(err.Error(), "unsupported") {
				status = http.StatusBadRequest
			}
			s.writeError(w, status, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"conversationId": convID,
			"entry":          entry,
		})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleDurableConversationFork(w http.ResponseWriter, r *http.Request, convID string) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		EntryID string `json:"entryId"`
	}
	if !decodeJSON(w, r, 64*1024, &req) {
		return
	}
	if strings.TrimSpace(req.EntryID) == "" {
		writeJSONError(w, http.StatusBadRequest, "entryId is required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	conv, err := s.cfg.Runtime.ForkDurableConversation(ctx, convID, req.EntryID)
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
	writeJSON(w, http.StatusCreated, map[string]any{
		"conversation": conv,
		"parentId":     conv.ParentID,
		"forkEntryId":  conv.ForkEntryID,
	})
}

func (s *Server) handleSecrets(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	switch r.Method {
	case http.MethodGet:
		secrets, err := s.cfg.Runtime.ListSecrets()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"secrets": secrets,
			"backend": "aes-256-gcm",
			"count":   len(secrets),
		})
	case http.MethodPost:
		var req struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		}
		if !decodeJSON(w, r, 256*1024, &req) {
			return
		}
		meta, err := s.cfg.Runtime.SetSecret(req.Key, req.Value)
		if err != nil {
			status := http.StatusInternalServerError
			if strings.Contains(err.Error(), "invalid") || strings.Contains(err.Error(), "required") {
				status = http.StatusBadRequest
			}
			s.writeError(w, status, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"key":         meta.Key,
			"maskedValue": meta.MaskedValue,
		})
	case http.MethodDelete:
		key := strings.TrimSpace(r.URL.Query().Get("key"))
		if key == "" {
			writeJSONError(w, http.StatusBadRequest, "key query parameter is required")
			return
		}
		if err := s.cfg.Runtime.DeleteSecret(key); err != nil {
			status := http.StatusInternalServerError
			if strings.Contains(err.Error(), "invalid") {
				status = http.StatusBadRequest
			}
			s.writeError(w, status, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":  true,
			"key": key,
		})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleProviders(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	switch r.Method {
	case http.MethodGet:
		cfg := s.cfg.Runtime.GetProvidersConfig()
		models := s.discoverModels()
		writeJSON(w, http.StatusOK, map[string]any{
			"defaultModel":         cfg.DefaultModel,
			"defaultHarness":       cfg.DefaultHarness,
			"defaultThinking":      cfg.DefaultThinking,
			"slots":                cfg.Slots,
			"availableModelsCount": len(models),
		})
	case http.MethodPut:
		var req struct {
			DefaultModel    *string                `json:"defaultModel"`
			DefaultHarness  *string                `json:"defaultHarness"`
			DefaultThinking *string                `json:"defaultThinking"`
			Slots           []runtime.ProviderSlot `json:"slots"`
		}
		if !decodeJSON(w, r, 256*1024, &req) {
			return
		}
		current := s.cfg.Runtime.GetProvidersConfig()
		if req.DefaultModel != nil {
			current.DefaultModel = *req.DefaultModel
		}
		if req.DefaultHarness != nil {
			current.DefaultHarness = *req.DefaultHarness
		}
		if req.DefaultThinking != nil {
			current.DefaultThinking = *req.DefaultThinking
		}
		if req.Slots != nil {
			current.Slots = req.Slots
		}
		updated, err := s.cfg.Runtime.UpdateProvidersConfig(current)
		if err != nil {
			status := http.StatusInternalServerError
			if strings.Contains(err.Error(), "invalid") || strings.Contains(err.Error(), "required") {
				status = http.StatusBadRequest
			}
			s.writeError(w, status, err)
			return
		}
		models := s.discoverModels()
		writeJSON(w, http.StatusOK, map[string]any{
			"defaultModel":         updated.DefaultModel,
			"defaultHarness":       updated.DefaultHarness,
			"defaultThinking":      updated.DefaultThinking,
			"slots":                updated.Slots,
			"availableModelsCount": len(models),
		})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleThings(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	pathID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/things"), "/")
	queryID := strings.TrimSpace(r.URL.Query().Get("id"))
	idFromRoute := pathID
	if idFromRoute == "" {
		idFromRoute = queryID
	}

	switch r.Method {
	case http.MethodGet:
		things, err := s.cfg.Runtime.ListThings()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"things": things,
		})
	case http.MethodPost:
		var req runtime.WorkspaceThing
		if !decodeJSON(w, r, 64*1024, &req) {
			return
		}
		created, err := s.cfg.Runtime.CreateThing(req)
		if err != nil {
			status := http.StatusInternalServerError
			if strings.Contains(err.Error(), "required") || strings.Contains(err.Error(), "already exists") {
				status = http.StatusBadRequest
			}
			s.writeError(w, status, err)
			return
		}
		things, err := s.cfg.Runtime.ListThings()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"thing":  created,
			"things": things,
		})
	case http.MethodPatch:
		var req struct {
			ID          string  `json:"id"`
			Name        *string `json:"name"`
			Kind        *string `json:"kind"`
			Route       *string `json:"route"`
			Description *string `json:"description"`
			Pinned      *bool   `json:"pinned"`
		}
		if !decodeJSON(w, r, 64*1024, &req) {
			return
		}
		targetID := strings.TrimSpace(idFromRoute)
		if targetID == "" {
			targetID = strings.TrimSpace(req.ID)
		}
		if targetID == "" {
			writeJSONError(w, http.StatusBadRequest, "thing id is required")
			return
		}
		updated, err := s.cfg.Runtime.UpdateThing(targetID, runtime.ThingPatch{
			Name:        req.Name,
			Kind:        req.Kind,
			Route:       req.Route,
			Description: req.Description,
			Pinned:      req.Pinned,
		})
		if err != nil {
			status := http.StatusInternalServerError
			if strings.Contains(err.Error(), "not found") {
				status = http.StatusNotFound
			} else if strings.Contains(err.Error(), "required") || strings.Contains(err.Error(), "cannot be empty") {
				status = http.StatusBadRequest
			}
			s.writeError(w, status, err)
			return
		}
		things, err := s.cfg.Runtime.ListThings()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"thing":  updated,
			"things": things,
		})
	case http.MethodDelete:
		targetID := strings.TrimSpace(idFromRoute)
		if targetID == "" && r.Body != nil {
			var req struct {
				ID string `json:"id"`
			}
			if !decodeOptional(w, r, 16*1024, &req) {
				return
			}
			targetID = strings.TrimSpace(req.ID)
		}
		if targetID == "" {
			writeJSONError(w, http.StatusBadRequest, "thing id is required")
			return
		}
		if err := s.cfg.Runtime.DeleteThing(targetID); err != nil {
			status := http.StatusInternalServerError
			if strings.Contains(err.Error(), "not found") {
				status = http.StatusNotFound
			} else if strings.Contains(err.Error(), "required") {
				status = http.StatusBadRequest
			}
			s.writeError(w, status, err)
			return
		}
		things, err := s.cfg.Runtime.ListThings()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"id":     targetID,
			"things": things,
		})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// toolsOff names the coding tools that are switched off.
func (s *Server) toolsOff() []string {
	if s.cfg.Runtime == nil {
		return nil
	}
	policy := s.cfg.Runtime.GetToolsPolicy()
	var off []string
	for _, tool := range []struct {
		name string
		on   bool
	}{{"read", policy.Read}, {"write", policy.Write}, {"edit", policy.Edit}, {"bash", policy.Bash}, {harness.MCPTools, policy.MCP}} {
		if !tool.on {
			off = append(off, tool.name)
		}
	}
	return off
}

func (s *Server) handleTools(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	switch r.Method {
	case http.MethodGet:
		policy := s.cfg.Runtime.GetToolsPolicy()
		writeJSON(w, http.StatusOK, map[string]any{
			"ticks": policy,
		})
	case http.MethodPut:
		var req struct {
			Ticks *struct {
				Read  *bool `json:"read"`
				Write *bool `json:"write"`
				Edit  *bool `json:"edit"`
				Bash  *bool `json:"bash"`
				MCP   *bool `json:"mcp"`
			} `json:"ticks"`
			Read  *bool `json:"read"`
			Write *bool `json:"write"`
			Edit  *bool `json:"edit"`
			Bash  *bool `json:"bash"`
			MCP   *bool `json:"mcp"`
		}
		if !decodeJSON(w, r, 64*1024, &req) {
			return
		}
		policy := s.cfg.Runtime.GetToolsPolicy()
		apply := func(read, write, edit, bash, mcp *bool) {
			if read != nil {
				policy.Read = *read
			}
			if write != nil {
				policy.Write = *write
			}
			if edit != nil {
				policy.Edit = *edit
			}
			if bash != nil {
				policy.Bash = *bash
			}
			if mcp != nil {
				policy.MCP = *mcp
			}
		}
		apply(req.Read, req.Write, req.Edit, req.Bash, req.MCP)
		if req.Ticks != nil {
			apply(req.Ticks.Read, req.Ticks.Write, req.Ticks.Edit, req.Ticks.Bash, req.Ticks.MCP)
		}
		updated, err := s.cfg.Runtime.UpdateToolsPolicy(policy)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ticks": updated,
		})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// A backup holds every conversation. What this server exports, it must be able to take back.
const (
	maxBackupBytes = 1 << 30
	backupTimeout  = 10 * time.Minute
)

func (s *Server) handleBackupExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), backupTimeout)
	defer cancel()
	bundle, err := s.cfg.Runtime.ExportBackup(ctx)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="pig-roam-backup.json"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(bundle)
}

func (s *Server) handleBackupImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	bodyReader := http.MaxBytesReader(w, r.Body, maxBackupBytes)
	defer bodyReader.Close()
	var raw json.RawMessage
	if err := decodeSingleJSON(json.NewDecoder(bodyReader), &raw, false); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json backup payload")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), backupTimeout)
	defer cancel()
	res, err := s.cfg.Runtime.ImportBackup(ctx, raw)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "invalid") || strings.Contains(err.Error(), "unsupported") || strings.Contains(err.Error(), "empty") || strings.Contains(err.Error(), "missing") {
			status = http.StatusBadRequest
		}
		s.writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSignIn(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	origin := s.requestOrigin(r)
	authMode := "local-owner"
	if !admission.IsLocalOrigin(origin) {
		authMode = "remote-owner"
	}
	signedIn, principal := false, ""
	if p := s.principalOf(r); p != nil {
		signedIn, principal = true, cmp.Or(p.Name, "owner")
	} else if trustedCaller(r) {
		signedIn, principal = true, "owner"
	}
	// An owner link signs in for good, so only the owner at this computer may ask for one.
	mayReveal := s.signInWorks() && admission.Decide(admission.Input{
		Origin:        origin,
		Action:        admission.ActionRevealOwnerLink,
		Auth:          s.requestAuthLevel(r),
		TrustedCaller: trustedCaller(r),
	}).Allowed
	resp := map[string]any{
		"principal":    principal,
		"authMode":     authMode,
		"signedIn":     signedIn,
		"hasOwnerLink": mayReveal,
		"chordActive":  s.cfg.Runtime != nil && s.cfg.Runtime.Liveness().ChordActive,
	}
	if r.URL.Query().Get("reveal") == "1" && mayReveal {
		link, err := s.cfg.Runtime.NewOwnerLink()
		if err != nil {
			s.writeError(w, http.StatusServiceUnavailable, err)
			return
		}
		resp["ownerLink"] = link
	}
	writeJSON(w, http.StatusOK, resp)
}

func rewriteAuthAliasForChord(r *http.Request) *http.Request {
	for _, prefix := range []string{signin.BasePrefix, signin.PiRoamBasePrefix} {
		if strings.HasPrefix(r.URL.Path, prefix) {
			r2 := r.Clone(r.Context())
			u := *r.URL
			u.Path = signin.LegacyBasePrefix + strings.TrimPrefix(r.URL.Path, prefix)
			r2.URL = &u
			return r2
		}
	}
	return r
}

// handleSignedInProbe serves GET /_pig-roam/signed-in (canonical) and /_pi-roam/signed-in, /_p4/signed-in aliases:
// proxies to Chord's p4.signed-in core facet when Chord is active (so invalid/revoked
// tokens receive Chord's 401), or returns 401 when Chord is inactive and no bearer
// token is presented.
func (s *Server) handleSignedInProbe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	r = rewriteAuthAliasForChord(r)
	if principal := s.principalOf(r); principal != nil {
		if !s.isOwnerPrincipal(principal) {
			w.Header().Set("X-Pig-Roam-Access", "shared") // so the page asks for nothing that only an owner gets
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	if proxy, _ := s.getChordProxy(); proxy != nil {
		s.serveProxy(proxy, w, r)
		return
	}
	writeJSONError(w, http.StatusUnauthorized, "not signed in")
}

func isInvitePath(reqPath string) bool {
	for _, base := range []string{signin.BasePrefix, signin.PiRoamBasePrefix, signin.LegacyBasePrefix} {
		if strings.HasPrefix(reqPath, base+signin.InviteProvider+"/") ||
			strings.HasPrefix(reqPath, base+"sign-in/"+signin.InviteProvider+"/") {
			return true
		}
	}
	return false
}

// handleP4SignIn dispatches public GET/POST /_pig-roam/sign-in/<provider>/*, /_pig-roam/invite/*,
// and their /_pi-roam/* and /_p4/* compatibility aliases via the SignIn ProviderRegistry.
func (s *Server) handleP4SignIn(w http.ResponseWriter, r *http.Request) {
	off := !s.signInWorks()
	if !off && signin.IsOwnerPath(r.URL.Path) {
		// The owner's page is there once the sign-in started, so without it the start did not get that far.
		_, there := s.cfg.Runtime.SignInProviders().Get(signin.OwnerProvider)
		off = !there
	}
	if !off && isInvitePath(r.URL.Path) {
		// The invite provider is registered once Chord sign-in started, so without it the start did not get that far.
		_, there := s.cfg.Runtime.SignInProviders().Get(signin.InviteProvider)
		off = !there
	}
	if off {
		http.Error(w, "PiG Roam: "+s.signInOff()+".", http.StatusServiceUnavailable)
		return
	}
	s.cfg.Runtime.SignInProviders().ServeHTTP(w, r)
}

// handleP4SignOut handles authenticated POST /_pig-roam/sign-out (canonical) and /_pi-roam/sign-out, /_p4/sign-out aliases via SignInsController.
func (s *Server) handleP4SignOut(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	ctrl := s.cfg.Runtime.SignInController()
	if ctrl == nil {
		http.Error(w, "not signed in", http.StatusUnauthorized)
		return
	}
	signin.SignOutHTTPHandler(ctrl, nil)(w, r)
}

func isLoopbackRemoteAddr(remoteAddr string) bool {
	host := strings.TrimSpace(remoteAddr)
	if host == "" {
		return false
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return isLoopbackHost(host)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{
		"ok":    false,
		"error": msg,
	})
}
