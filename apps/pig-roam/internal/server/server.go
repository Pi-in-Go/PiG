package server

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/fleet"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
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
	Version = "0.2.0"
	Build   = "dev"
)

//go:embed static/index.html static/classic.css static/classic.js static/terminal-*.js static/logo.png
var staticFS embed.FS

// Config configures the PiG Roam HTTP server.
type Config struct {
	Host                string
	Port                int
	AllowRemote         bool
	AllowRemoteTerminal bool
	CWD                 string
	HomeDir             string
	IsolatedRoot        string
	SSHConfigPath       string
	BinDirs             []string
	Runtime             *runtime.Runtime
	OnStop              func()
}

// Server serves the PiG Roam multi-harness web UI and REST/SSE API.
type Server struct {
	cfg       Config
	runner    *harness.Runner
	terminals *terminalManager
	mux       *http.ServeMux
	routes    []RegisteredRoute
	http      *http.Server

	cwdMu         sync.RWMutex
	activeCWD     string
	proxyMu       sync.Mutex
	proxyURL      string
	chordProxy    *httputil.ReverseProxy
	extrasOnce    sync.Once
	extras        *skinExtrasState
	startedAt     time.Time
	batchOnce     sync.Once
	batch         *shellBatchState
	fallbackReqMu sync.Mutex
	fallbackReq   *runtime.RequestStore
	bgRunsWg      sync.WaitGroup
	life          context.Context // done once Shutdown begins
	endLife       context.CancelFunc
	startMu       sync.Mutex // orders startRun against Shutdown
	unusedMu      sync.Mutex
	unused        map[net.Conn]struct{} // connected, nothing sent yet
	gzipped       gzipCache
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
		} else if env := strings.TrimSpace(os.Getenv("PIGGY_ISOLATED_ROOT")); env != "" {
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
	s := &Server{
		cfg:       cfg,
		activeCWD: cfg.CWD,
		runner:    harness.NewRunner(),
		terminals: newTerminalManager(defaultMaxTerminals),
		mux:       http.NewServeMux(),
		startedAt: time.Now(),
	}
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
	return s.wrapAPIHostGuard(s.wrapStaticPerf(s.mux))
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
	abs = filepath.Clean(abs)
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
	displayHost := s.cfg.Host
	if displayHost == "" || displayHost == "0.0.0.0" {
		displayHost = "127.0.0.1"
	}
	return ln, fmt.Sprintf("http://%s:%d", displayHost, tcpAddr.Port), nil
}

// Serve serves HTTP requests on ln until Shutdown or error.
func (s *Server) Serve(ln net.Listener) error {
	err := s.http.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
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
	s.closeUnused()
	err := s.http.Shutdown(ctx)
	waitDone := make(chan struct{})
	go func() {
		s.bgRunsWg.Wait()
		close(waitDone)
	}()
	select {
	case <-waitDone:
	case <-ctx.Done():
	}
	return err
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
	s.registerRoute("/tokens.css", AudiencePublic, s.handleChordWebAsset)
	s.registerRoute("/fonts/inter/", AudiencePublic, s.handleChordWebAsset)
	s.registerRoute("/logo.png", AudiencePublic, s.handleLogo)
	s.registerRoute("/plugins/", AudiencePublic, s.handlePluginAsset)
	s.registerRoute("/api/health", AudiencePublic, s.handleHealth)
	s.registerRoute("/api/signin", AudiencePublic, s.handleSignIn)
	s.registerRoute("/_p4/signed-in", AudiencePublic, s.handleSignedInProbe)
	s.registerRoute("/_p4/sign-in/", AudiencePublic, s.handleP4SignIn)
	s.registerRoute("/_p4/sign-out", AudiencePublic, s.handleP4SignOut)
	s.registerRoute("/_pi-roam/signed-in", AudiencePublic, s.handleSignedInProbe)
	s.registerRoute("/_pi-roam/sign-in/", AudiencePublic, s.handleP4SignIn)
	s.registerRoute("/_pi-roam/sign-out", AudiencePublic, s.handleP4SignOut)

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

	// Owner-only routes (default audience).
	s.registerRoute("/_chord/", AudienceOwner, s.handleChordProxy)
	s.registerRoute("/chord", AudienceOwner, s.handleChordProxy)
	s.registerRoute("/api/runtime", AudienceOwner, s.handleRuntime)
	s.registerRoute("/api/runtime/stop", AudienceOwner, s.guardMutation(s.handleRuntimeStop))
	s.registerRoute("/api/plugins", AudienceOwner, s.handlePlugins)
	s.registerRoute("/api/plugins/apply", AudienceOwner, s.guardMutation(s.handlePluginsApply))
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
	s.registerRoute("/api/attachments", AudienceOwner, s.guardMutation(s.handleAttachments))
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
	}
	s.registerRoute("/api/chat/stream", AudienceOwner, s.guardMutation(s.handleChatStream))
	s.registerRoute("/api/chat/stop", AudienceOwner, s.guardMutation(s.handleChatStop))
	s.registerRoute("/api/chat/background", AudienceOwner, s.guardMutation(s.handleChatBackground))
	s.registerRoute("/api/chat/pending", AudienceOwner, s.handleChatPending)
	s.registerRoute("/api/chat/respond", AudienceOwner, s.guardMutation(s.handleChatRespond))
	s.registerRoute("/api/chat/steer", AudienceOwner, s.guardMutation(s.handleChatSteer))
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
	for _, loc := range []string{"ja", "zh-Hans", "zh-Hant", "ko", "es", "fr", "zh-CN", "zh-TW", "zh-HK", "zh-SG"} {
		s.registerRoute("/api/i18n/"+loc, AudienceSignedIn, s.handleI18nLocale)
	}
	s.registerRoute("/api/session/permissions", AudienceSignedIn, s.handleSessionPermissions)
	s.registerRoute("/api/workspace/prompt-sources", AudienceOwner, s.handleWorkspacePromptSources)
	s.registerRoute("/api/files/index", AudienceOwner, s.handleFilesIndex)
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
	s.registerRoute("/api/durable/conversations", AudienceOwner, s.guardMutation(s.handleDurableConversations))
	s.registerRoute("/api/durable/conversations/", AudienceOwner, s.guardMutation(s.handleDurableConversationSubroute))
	s.registerRoute("/api/workers", AudienceOwner, s.handleWorkers)
	s.registerRoute("/api/secrets", AudienceOwner, s.guardMutation(s.handleSecrets))
	s.registerRoute("/api/providers", AudienceOwner, s.guardMutation(s.handleProviders))
	s.registerRoute("/api/providers/detected", AudienceOwner, s.handleProvidersDetected)
	s.registerRoute("/api/providers/oauth/flows", AudienceOwner, s.handleProviderOAuthFlows)
	s.registerRoute("/api/providers/oauth/start", AudienceOwner, s.guardMutation(s.handleProviderOAuthStart))
	s.registerRoute("/api/providers/oauth/attempts/", AudienceOwner, s.guardMutation(s.handleProviderOAuthAttempt))
	s.registerRoute("/api/things", AudienceOwner, s.guardMutation(s.handleThings))
	s.registerRoute("/api/things/", AudienceOwner, s.guardMutation(s.handleThings))
	s.registerRoute("/api/coding/projects", AudienceOwner, s.guardMutation(s.handleCodingProjects))
	s.registerRoute("/api/coding/projects/", AudienceOwner, s.guardMutation(s.handleCodingProjectItem))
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
			// Only rewrite Origin after wrapAPIHostGuard has verified it matches r.Host (same-origin);
			// Chord rejects any Origin that differs from its own internal loopback listen address.
			if orig := strings.TrimSpace(pr.In.Header.Get("Origin")); orig != "" && sameOriginHost(orig, pr.In.Host) {
				pr.Out.Header.Set("Origin", targetStr)
			} else {
				pr.Out.Header.Del("Origin")
			}
		},
	}
	proxy.ModifyResponse = func(resp *http.Response) error {
		// Rewrite Chord's CSP script-src origin from the internal Chord port to the unified PiG Roam origin ('self')
		// so browsers loading /_chord/web/* via the PiG Roam server pass CSP cleanly.
		if csp := resp.Header.Get("Content-Security-Policy"); csp != "" {
			csp = strings.ReplaceAll(csp, targetStr+"/_chord/web/", "'self'")
			resp.Header.Set("Content-Security-Policy", csp)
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

// handleChordWebAsset serves public GET/HEAD /tokens.css and /fonts/inter/* via Chord.
func (s *Server) handleChordWebAsset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	cleaned := path.Clean(r.URL.Path)
	if cleaned != r.URL.Path || (cleaned != "/tokens.css" && !strings.HasPrefix(cleaned, "/fonts/inter/")) {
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
func (s *Server) handleLogo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	data, err := staticFS.ReadFile("static/logo.png")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(data)
}

func (s *Server) discoverHarnesses() []fleet.Harness {
	var decls []fleet.HarnessDecl
	if s.cfg.Runtime != nil {
		decls = s.cfg.Runtime.PluginHarnesses()
	}
	return fleet.DiscoverHarnessesWithDecls(decls, s.cfg.BinDirs...)
}

func (s *Server) resolveHarness(id string) (fleet.Harness, bool) {
	var decls []fleet.HarnessDecl
	if s.cfg.Runtime != nil {
		decls = s.cfg.Runtime.PluginHarnesses()
	}
	return fleet.ResolveHarnessWithDecls(id, decls, s.cfg.BinDirs...)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if r.RemoteAddr != "" && !isLoopbackRemoteAddr(r.RemoteAddr) {
		// Non-loopback peers receive liveness only (never expose local filesystem paths or runtime metadata).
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
	if r.RemoteAddr != "" && !isLoopbackRemoteAddr(r.RemoteAddr) {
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

func (s *Server) handleFleet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	harnesses := s.discoverHarnesses()
	writeJSON(w, http.StatusOK, map[string]any{
		"harnesses": harnesses,
		"count":     len(harnesses),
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
	})
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	models := fleet.DiscoverModels(s.cfg.BinDirs...)
	defaultModel := ""
	if len(models) > 0 {
		defaultModel = models[0].ID
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"models":       models,
		"count":        len(models),
		"defaultModel": defaultModel,
	})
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
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeDecodeError(w, err)
		return
	}
	// Non-loopback callers may only switch to an already-known recent workspace or
	// subdirectory of the current workspace unless --allow-remote-terminal is enabled.
	if r.RemoteAddr != "" && !isLoopbackRemoteAddr(r.RemoteAddr) && !s.cfg.AllowRemoteTerminal {
		abs, err := filepath.Abs(strings.TrimSpace(req.Path))
		if err != nil {
			writeJSONError(w, http.StatusForbidden, "remote workspace selection refused")
			return
		}
		if eval, err := filepath.EvalSymlinks(abs); err == nil {
			abs = eval
		}
		allowed := false
		cur := s.currentCWD()
		candidates := []string{cur}
		for _, rec := range s.listRecentWorkspaces(cur) {
			if rec.Path != "" {
				candidates = append(candidates, rec.Path)
			}
		}
		for _, c := range candidates {
			if c == "" {
				continue
			}
			cAbs, err := filepath.Abs(c)
			if err != nil {
				continue
			}
			if cEval, err := filepath.EvalSymlinks(cAbs); err == nil {
				cAbs = cEval
			}
			if pathWithinDir(abs, cAbs) {
				allowed = true
				break
			}
		}
		if !allowed {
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
	preview, err := fleet.ReadFilePreview(root, relPath, fleet.DefaultMaxPreviewBytes)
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

func (s *Server) handleChatStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if canSend, _, status, msg := s.callerCanSend(r); !canSend {
		writeJSONError(w, status, msg)
		return
	}

	var req struct {
		Harness               string `json:"harness"`
		Prompt                string `json:"prompt"`
		CWD                   string `json:"cwd"`
		SessionPath           string `json:"sessionPath"`
		Model                 string `json:"model"`
		ThinkingLevel         string `json:"thinkingLevel"`
		DurableConversationID string `json:"durableConversationId"`
		Interactive           bool   `json:"interactive"`
		Attachments           []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Path string `json:"path"`
			Mime string `json:"mime"`
		} `json:"attachments"`
		ContextSnippets []struct {
			Path      string `json:"path"`
			StartLine int    `json:"startLine"`
			EndLine   int    `json:"endLine"`
			Text      string `json:"text"`
		} `json:"contextSnippets"`
		Quote *struct {
			MessageID string `json:"messageId"`
			Text      string `json:"text"`
		} `json:"quote"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		writeJSONError(w, http.StatusBadRequest, "prompt is required")
		return
	}
	// Enrich prompt with real uploaded attachment paths, quote, and context snippets.
	var promptBuilder strings.Builder
	if req.Quote != nil && strings.TrimSpace(req.Quote.Text) != "" {
		for _, ql := range strings.Split(strings.TrimSpace(req.Quote.Text), "\n") {
			promptBuilder.WriteString("> ")
			promptBuilder.WriteString(ql)
			promptBuilder.WriteString("\n")
		}
		promptBuilder.WriteString("\n")
	}
	for _, sn := range req.ContextSnippets {
		if strings.TrimSpace(sn.Text) == "" {
			continue
		}
		loc := strings.TrimSpace(sn.Path)
		if sn.StartLine > 0 {
			if sn.EndLine >= sn.StartLine {
				loc = fmt.Sprintf("%s:%d-%d", loc, sn.StartLine, sn.EndLine)
			} else {
				loc = fmt.Sprintf("%s:%d", loc, sn.StartLine)
			}
		}
		promptBuilder.WriteString("Context (" + loc + "):\n```\n")
		promptBuilder.WriteString(sn.Text)
		promptBuilder.WriteString("\n```\n\n")
	}
	if len(req.Attachments) > 0 {
		ex := s.ensureSkinExtras()
		ex.mu.Lock()
		added := false
		for _, att := range req.Attachments {
			if rec, ok := ex.attachments[strings.TrimSpace(att.ID)]; ok && rec.Path != "" {
				promptBuilder.WriteString(fmt.Sprintf("[Attachment: %s (%s)]\n", rec.Name, rec.Path))
				added = true
			}
		}
		ex.mu.Unlock()
		if added {
			promptBuilder.WriteString("\n")
		}
	}
	promptBuilder.WriteString(req.Prompt)
	req.Prompt = promptBuilder.String()

	harnessID := strings.TrimSpace(req.Harness)
	var h fleet.Harness
	var ok bool
	if harnessID == "" {
		all := s.discoverHarnesses()
		if len(all) > 0 {
			h = all[0]
			ok = true
		}
	} else {
		h, ok = s.resolveHarness(harnessID)
	}
	if !ok {
		writeJSONError(w, http.StatusNotFound, fmt.Sprintf("harness %q not found", harnessID))
		return
	}

	var fileArgs []string
	if len(req.Attachments) > 0 && harness.SupportsFileArgs(h.ID, h.BinaryPath) {
		ex := s.ensureSkinExtras()
		ex.mu.Lock()
		for _, att := range req.Attachments {
			if rec, ok := ex.attachments[strings.TrimSpace(att.ID)]; ok && rec.Path != "" {
				if strings.HasPrefix(strings.ToLower(rec.Mime), "image/") {
					fileArgs = append(fileArgs, rec.Path)
				}
			}
		}
		ex.mu.Unlock()
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	// Counted before the prompt is saved, so a stopping server does not keep a prompt it never runs.
	if !s.startRun() {
		writeJSONError(w, http.StatusServiceUnavailable, "server is stopping")
		return
	}
	durableConvID := strings.TrimSpace(req.DurableConversationID)
	if durableConvID != "" && s.cfg.Runtime != nil {
		persistCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		_, persistErr := s.cfg.Runtime.AppendDurableMessage(persistCtx, durableConvID, "user", req.Prompt)
		cancel()
		if persistErr != nil {
			s.bgRunsWg.Done()
			writeJSONError(w, http.StatusConflict, "could not save prompt to conversation")
			return
		}
	} else {
		durableConvID = ""
	}

	runID := s.runner.NextRunID()
	s.recordLog("info", "chat", fmt.Sprintf("start run %s harness=%s", runID, h.ID))
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Pig-Roam-Run-ID", runID)
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	var (
		stateMu           sync.Mutex
		assistantText     strings.Builder
		assistantThinking strings.Builder
		assistantError    string
		assistantStopped  bool
		toolOrder         []string
	)
	toolByID := map[string]*runtime.DurableToolCallView{}
	thinkingLevel := strings.TrimSpace(req.ThinkingLevel)
	if thinkingLevel != "" && len(h.ThinkingLevels) > 0 {
		allowed := false
		for _, lvl := range h.ThinkingLevels {
			if strings.EqualFold(lvl, thinkingLevel) {
				thinkingLevel = lvl
				allowed = true
				break
			}
		}
		if !allowed {
			thinkingLevel = ""
		}
	} else if len(h.ThinkingLevels) == 0 {
		thinkingLevel = ""
	}

	runCtx, cancelRun := context.WithCancel(context.Background())
	s.registerRunCancel(runID, cancelRun)
	var dropSignInLink func()
	if r.RemoteAddr != "" && !isLoopbackRemoteAddr(r.RemoteAddr) && s.cfg.Runtime != nil {
		if ctrl := s.cfg.Runtime.SignInController(); ctrl != nil {
			if _, p, err := ctrl.AuthenticateHTTP(r.Context(), r); err == nil && p != nil && p.SignIn != "" {
				if links := s.cfg.Runtime.SignInLinks(); links != nil {
					dropSignInLink = links.Record(p.SignIn, cancelRun)
					if !ctrl.IsSignInActive(r.Context(), p.SignIn) {
						cancelRun()
					}
				}
			}
		}
	}
	effectiveCWD := strings.TrimSpace(req.CWD)
	if effectiveCWD == "" && durableConvID != "" && s.cfg.Runtime != nil {
		cwdCtx, cwdCancel := context.WithTimeout(r.Context(), 3*time.Second)
		effectiveCWD = s.cfg.Runtime.DurableConversationCWD(cwdCtx, durableConvID)
		cwdCancel()
	}
	resolvedCWD := s.resolveRequestCWD(effectiveCWD)

	var streamClosed atomic.Bool
	var sseMu sync.Mutex
	runDone := make(chan struct{})
	go func() {
		defer s.bgRunsWg.Done()
		defer close(runDone)
		defer s.unregisterRunCancel(runID)
		if dropSignInLink != nil {
			defer dropSignInLink()
		}
		defer cancelRun()

		_ = s.runner.Run(runCtx, harness.RunRequest{
			RunID:          runID,
			ConversationID: durableConvID,
			HarnessID:      h.ID,
			BinaryPath:     h.BinaryPath,
			Prompt:         req.Prompt,
			CWD:            resolvedCWD,
			SessionPath:    strings.TrimSpace(req.SessionPath),
			Model:          strings.TrimSpace(req.Model),
			ThinkingLevel:  thinkingLevel,
			ExtraArgs:      h.Args,
			FileArgs:       fileArgs,
			Interactive:    req.Interactive,
		}, func(ev harness.StreamEvent) {
			stateMu.Lock()
			switch ev.Type {
			case "text_delta":
				if ev.Text != "" {
					assistantText.WriteString(ev.Text)
				}
			case "thinking_delta":
				if ev.Text != "" {
					assistantThinking.WriteString(ev.Text)
				}
			case "tool_start":
				id := strings.TrimSpace(ev.ToolID)
				if id == "" {
					id = fmt.Sprintf("tool-%d", len(toolOrder)+1)
				}
				tc, ok := toolByID[id]
				if !ok {
					tc = &runtime.DurableToolCallView{
						ID:        id,
						Name:      ev.ToolName,
						Args:      ev.Args,
						Status:    "running",
						StartedAt: ev.StartedAt,
					}
					toolByID[id] = tc
					toolOrder = append(toolOrder, id)
				} else {
					if ev.ToolName != "" {
						tc.Name = ev.ToolName
					}
					if ev.Args != "" {
						tc.Args = ev.Args
					}
					if tc.StartedAt == "" && ev.StartedAt != "" {
						tc.StartedAt = ev.StartedAt
					}
				}
			case "tool_end":
				id := strings.TrimSpace(ev.ToolID)
				if id == "" && len(toolOrder) > 0 {
					id = toolOrder[len(toolOrder)-1]
				}
				if id == "" {
					id = fmt.Sprintf("tool-%d", len(toolOrder)+1)
				}
				tc, ok := toolByID[id]
				if !ok {
					tc = &runtime.DurableToolCallView{ID: id, Name: ev.ToolName}
					toolByID[id] = tc
					toolOrder = append(toolOrder, id)
				}
				if ev.ToolName != "" && tc.Name == "" {
					tc.Name = ev.ToolName
				}
				if ev.Result != "" {
					tc.Result = ev.Result
				}
				if ev.IsError || ev.Error != "" {
					tc.Status = "err"
				} else {
					tc.Status = "ok"
				}
				if ev.DurationMs != nil {
					d := *ev.DurationMs
					tc.DurationMs = &d
				}
				if ev.EndedAt != "" {
					tc.EndedAt = ev.EndedAt
				}
				if tc.DurationMs == nil && tc.StartedAt != "" && tc.EndedAt != "" {
					if st, err1 := time.Parse(time.RFC3339Nano, tc.StartedAt); err1 == nil {
						if et, err2 := time.Parse(time.RFC3339Nano, tc.EndedAt); err2 == nil {
							d := et.Sub(st).Milliseconds()
							if d < 0 {
								d = 0
							}
							tc.DurationMs = &d
						}
					}
				}
			case "error":
				rawErr := ev.Error
				if rawErr == "" {
					rawErr = ev.Text
				}
				if rawErr != "" {
					provName := h.Name
					if provName == "" {
						provName = h.ID
					}
					notice := providers.RewriteAuthProviderError(provName, rawErr)
					if notice.Category != providers.AuthErrorUnknown {
						rewritten := notice.Message + " " + notice.Action
						if ev.Error != "" {
							ev.Error = rewritten
						} else {
							ev.Text = rewritten
						}
						assistantError = rewritten
					} else {
						assistantError = rawErr
					}
					s.recordLog("error", "chat", fmt.Sprintf("run %s error: %s", runID, providers.ScrubPublicAuthError(rawErr)))
				}
			case "done":
				if ev.Error == "cancelled" {
					assistantStopped = true
				}
			}
			stateMu.Unlock()

			payload, err := json.Marshal(ev)
			if err != nil {
				return
			}
			sseMu.Lock()
			if !streamClosed.Load() {
				_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, payload)
				flusher.Flush()
			}
			sseMu.Unlock()
		})

		if durableConvID != "" && s.cfg.Runtime != nil {
			stateMu.Lock()
			reply := strings.TrimSpace(assistantText.String())
			thought := strings.TrimSpace(assistantThinking.String())
			tools := make([]runtime.DurableToolCallView, 0, len(toolOrder))
			for _, tid := range toolOrder {
				if tc := toolByID[tid]; tc != nil {
					if tc.Status == "running" {
						tc.Status = "ok"
					}
					tools = append(tools, *tc)
				}
			}
			errText := assistantError
			stopped := assistantStopped
			stateMu.Unlock()
			if reply != "" || thought != "" || len(tools) > 0 || errText != "" || stopped {
				persistCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				_, _ = s.cfg.Runtime.AppendDurableAssistantTurn(persistCtx, durableConvID, runtime.DurableAssistantTurn{
					Text:     reply,
					Thinking: thought,
					Tools:    tools,
					Error:    errText,
					Stopped:  stopped,
					Harness:  h.ID,
				})
				cancel()
			}
		}
	}()

	select {
	case <-runDone:
	case <-r.Context().Done():
		if !s.runner.IsBackgrounded(runID) {
			cancelRun()
			<-runDone
		}
	}
	sseMu.Lock()
	streamClosed.Store(true)
	sseMu.Unlock()
}

func (s *Server) handleChatStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		RunID string `json:"runId"`
	}
	if !decodeOptional(w, r, 64*1024, &req) {
		return
	}
	stopped := s.runner.Stop(strings.TrimSpace(req.RunID))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"stopped": stopped,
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
		conversations, err := s.cfg.Runtime.ListDurableConversations(ctx)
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
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		conv, err := s.cfg.Runtime.CreateDurableConversation(ctx, req.Title, cwd)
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
	case "entries":
		s.handleDurableConversationEntries(w, r, convID)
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
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
			writeDecodeError(w, err)
			return
		}
		if strings.TrimSpace(req.Title) == "" {
			writeJSONError(w, http.StatusBadRequest, "title is required")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		conv, err := s.cfg.Runtime.RenameDurableConversation(ctx, convID, req.Title)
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

func (s *Server) handleDurableConversationEntries(w http.ResponseWriter, r *http.Request, convID string) {
	switch r.Method {
	case http.MethodGet:
		limit := 500
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 {
				limit = n
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		entries, err := s.cfg.Runtime.DurableConversationEntries(ctx, convID, limit)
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
		writeJSON(w, http.StatusOK, map[string]any{
			"conversationId": convID,
			"entries":        entries,
			"count":          len(entries),
		})
	case http.MethodPost:
		var req struct {
			Role string `json:"role"`
			Text string `json:"text"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			writeDecodeError(w, err)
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
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeDecodeError(w, err)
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
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024)).Decode(&req); err != nil {
			writeDecodeError(w, err)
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
		models := fleet.DiscoverModels(s.cfg.BinDirs...)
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
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024)).Decode(&req); err != nil {
			writeDecodeError(w, err)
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
		models := fleet.DiscoverModels(s.cfg.BinDirs...)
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
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
			writeDecodeError(w, err)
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
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
			writeDecodeError(w, err)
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
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
			writeDecodeError(w, err)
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

func (s *Server) handleBackupExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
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
	const maxBackupBytes = 64 << 20
	bodyReader := http.MaxBytesReader(w, r.Body, maxBackupBytes)
	defer bodyReader.Close()
	var raw json.RawMessage
	if err := json.NewDecoder(bodyReader).Decode(&raw); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json backup payload")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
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
	chordActive := false
	ownerLink := ""
	if s.cfg.Runtime != nil {
		st := s.cfg.Runtime.Liveness()
		chordActive = st.ChordActive
		ownerLink = strings.TrimSpace(st.OwnerLink)
	}
	isLoopback := r.RemoteAddr == "" || isLoopbackRemoteAddr(r.RemoteAddr)
	signedIn := isLoopback
	authMode := "local-owner"
	principal := "owner"
	if !isLoopback {
		authMode = "remote-owner"
		principal = ""
		if s.cfg.Runtime != nil {
			if ctrl := s.cfg.Runtime.SignInController(); ctrl != nil {
				if _, p, err := ctrl.AuthenticateHTTP(r.Context(), r); err == nil && p != nil {
					signedIn = true
					principal = p.Name
					if principal == "" {
						principal = "owner"
					}
				}
			}
		}
	}
	resp := map[string]any{
		"principal":    principal,
		"authMode":     authMode,
		"signedIn":     signedIn,
		"hasOwnerLink": isLoopback && ownerLink != "",
		"chordActive":  chordActive,
	}
	if r.URL.Query().Get("reveal") == "1" && ownerLink != "" && isLoopbackRemoteAddr(r.RemoteAddr) {
		resp["ownerLink"] = ownerLink
	}
	writeJSON(w, http.StatusOK, resp)
}

func rewritePiRoamAuthAlias(r *http.Request) *http.Request {
	if !strings.HasPrefix(r.URL.Path, "/_pi-roam/") {
		return r
	}
	r2 := r.Clone(r.Context())
	u := *r.URL
	u.Path = "/_p4/" + strings.TrimPrefix(r.URL.Path, "/_pi-roam/")
	r2.URL = &u
	return r2
}

// handleSignedInProbe serves GET /_p4/signed-in and /_pi-roam/signed-in (apps/p4/src/server.ts:571):
// proxies to Chord's p4.signed-in core facet when Chord is active (so invalid/revoked
// tokens receive Chord's 401), or returns 401 when Chord is inactive and no bearer
// token is presented.
func (s *Server) handleSignedInProbe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	r = rewritePiRoamAuthAlias(r)
	if s.cfg.Runtime != nil {
		if ctrl := s.cfg.Runtime.SignInController(); ctrl != nil {
			if _, principal, err := ctrl.AuthenticateHTTP(r.Context(), r); err == nil && principal != nil {
				w.WriteHeader(http.StatusOK)
				return
			}
		}
	}
	if proxy, _ := s.getChordProxy(); proxy != nil {
		s.serveProxy(proxy, w, r)
		return
	}
	writeJSONError(w, http.StatusUnauthorized, "not signed in")
}

// handleP4SignIn dispatches public GET/POST /_p4/sign-in/<provider>/* and /_pi-roam/sign-in/<provider>/*
// via the SignIn ProviderRegistry.
func (s *Server) handleP4SignIn(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	r = rewritePiRoamAuthAlias(r)
	s.cfg.Runtime.SignInProviders().ServeHTTP(w, r)
}

// handleP4SignOut handles authenticated POST /_p4/sign-out and /_pi-roam/sign-out via SignInsController.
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
