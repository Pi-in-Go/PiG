//go:build !ios && !android

package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/cli"
	pigroamrt "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/server"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
	"github.com/egoist/mygo"
	"image/color"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// logo.png is the size the windows and the tray use at most; icon.png, which mygo.json names, is the package's and the
// Dock's.
//
//go:embed logo.png
var appIconPNG []byte

//go:embed icon.png
var dockIconPNG []byte

const windowTitle = "PiG Roam"

type desktopConfig struct {
	Name                   string
	DataDir                string
	ExplicitDataDir        bool
	HomeDir                string
	IsolatedRoot           string
	BinDirs                []string
	CWD                    string
	DevTools               bool
	Host                   string
	HostSet                bool
	Port                   int
	PortSet                bool
	AllowRemote            bool
	AllowRemoteSet         bool
	AllowRemoteTerminal    bool
	AllowRemoteTerminalSet bool
	Lane                   transport.Lane
	LaneSet                bool
}

func shouldRequestSingleInstanceLock(cfg desktopConfig) bool {
	return cfg.IsolatedRoot == "" && !cfg.ExplicitDataDir && (cfg.Name == "" || cfg.Name == pigroamrt.DefaultInstanceName)
}

// isBenignLoadError reports whether a WebView load error code represents a
// benign cancelled or interrupted navigation (such as a client-side redirect)
// rather than a real load failure that should display the error cover.
func isBenignLoadError(goos string, code int) bool {
	if code == -999 {
		// macOS WKWebView NSURLErrorCancelled.
		return true
	}
	if goos == "windows" && (code == 0 || code == 14) {
		// WebView2 COREWEBVIEW2_WEB_ERROR_STATUS_UNKNOWN (0, emitted when a
		// client-side window.location.replace interrupts an in-flight load)
		// and COREWEBVIEW2_WEB_ERROR_STATUS_OPERATION_CANCELED (14).
		return true
	}
	return false
}

func parseDesktopConfig(args []string) (desktopConfig, error) {
	fs := flag.NewFlagSet("pig-roam", flag.ContinueOnError)
	pi := fs.String("pi", "", "PiG Roam instance name ([a-z0-9][a-z0-9_-]{0,31})")
	name := fs.String("name", "", "PiG Roam instance name (legacy alias for --pi)")
	dir := fs.String("dir", "", "explicit PiG Roam data directory")
	dataDir := fs.String("data-dir", "", "explicit data directory override (legacy alias for --dir)")
	isolatedRootFlag := fs.String("isolated-root", "", "root every lookup under PATH (env: PIG_ROAM_ISOLATED_ROOT)")
	cwd := fs.String("cwd", ".", "workspace directory")
	devTools := fs.Bool("devtools", false, "enable browser DevTools in desktop WebView")
	host := fs.String("host", "127.0.0.1", "HTTP listen host")
	port := fs.Int("port", 0, "HTTP listen port (0 = ephemeral)")
	allowRemote := fs.Bool("allow-remote", false, "allow binding and advertising on non-loopback network addresses")
	allowRemoteTerminal := fs.Bool("allow-remote-terminal", false, "allow remote peers to open terminals")
	lane := fs.String("lane", string(transport.LanePersonal), "deployment lane (personal, enterprise, sandbox, sovereign; env: PIG_ROAM_LANE)")
	if err := fs.Parse(args); err != nil {
		return desktopConfig{}, err
	}
	if fs.NArg() > 0 {
		return desktopConfig{}, fmt.Errorf("unexpected arguments: %v", fs.Args())
	}

	var hostSet, portSet, allowRemoteSet, allowRemoteTerminalSet, laneSet bool
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "host":
			hostSet = true
		case "port":
			portSet = true
		case "allow-remote":
			allowRemoteSet = true
		case "allow-remote-terminal":
			allowRemoteTerminalSet = true
		case "lane":
			laneSet = true
		}
	})
	if portSet && (*port < 0 || *port > 65535) {
		return desktopConfig{}, fmt.Errorf("invalid --port %d (expected 0-65535)", *port)
	}
	var parsedLane transport.Lane
	if laneSet {
		var err error
		parsedLane, err = transport.ParseLane(*lane)
		if err != nil {
			return desktopConfig{}, err
		}
	}

	explicitName := strings.TrimSpace(*pi)
	if explicitName == "" {
		explicitName = strings.TrimSpace(*name)
	}
	effectiveDataDir := strings.TrimSpace(*dir)
	if effectiveDataDir == "" {
		effectiveDataDir = strings.TrimSpace(*dataDir)
	}
	if explicitName != "" && effectiveDataDir != "" {
		return desktopConfig{}, errors.New("cannot specify both --pi and --dir")
	}
	if explicitName != "" && !base.IsPiName(explicitName) {
		return desktopConfig{}, fmt.Errorf("invalid PiG Roam name %q (expected [a-z0-9][a-z0-9_-]{0,31})", explicitName)
	}

	explicitDir := effectiveDataDir != ""
	effectiveName := explicitName
	if effectiveName == "" {
		if explicitDir {
			if abs, err := filepath.Abs(effectiveDataDir); err == nil {
				effectiveDataDir = abs
				effectiveName = pigroamrt.NormalizeName(filepath.Base(abs))
			} else {
				effectiveName = pigroamrt.DefaultInstanceName
			}
		} else {
			effectiveName = pigroamrt.DefaultInstanceName
		}
	}
	if explicitName == "" && !explicitDir && !base.IsPiName(effectiveName) {
		return desktopConfig{}, fmt.Errorf("invalid PiG Roam name %q (expected [a-z0-9][a-z0-9_-]{0,31})", effectiveName)
	}

	isolatedRoot := strings.TrimSpace(*isolatedRootFlag)
	if isolatedRoot == "" {
		isolatedRoot = strings.TrimSpace(os.Getenv("PIG_ROAM_ISOLATED_ROOT"))
	}
	var homeDirOverride string
	var binDirsOverride []string
	if isolatedRoot != "" {
		if abs, err := filepath.Abs(isolatedRoot); err == nil {
			isolatedRoot = filepath.Clean(abs)
		}
		if effectiveDataDir == "" {
			effectiveDataDir = filepath.Join(isolatedRoot, "data", effectiveName)
		}
		homeDirOverride = filepath.Join(isolatedRoot, "home")
		binDirsOverride = []string{filepath.Join(homeDirOverride, ".local", "bin")}
	}

	return desktopConfig{
		Name:                   effectiveName,
		DataDir:                effectiveDataDir,
		ExplicitDataDir:        explicitDir,
		HomeDir:                homeDirOverride,
		IsolatedRoot:           isolatedRoot,
		BinDirs:                binDirsOverride,
		CWD:                    *cwd,
		DevTools:               *devTools,
		Host:                   strings.TrimSpace(*host),
		HostSet:                hostSet,
		Port:                   *port,
		PortSet:                portSet,
		AllowRemote:            *allowRemote,
		AllowRemoteSet:         allowRemoteSet,
		AllowRemoteTerminal:    *allowRemoteTerminal,
		AllowRemoteTerminalSet: allowRemoteTerminalSet,
		Lane:                   parsedLane,
		LaneSet:                laneSet,
	}, nil
}

type resolvedDesktopStartup struct {
	Config         base.ResolvedStartupConfig
	TransportSpecs []server.TransportBackendSpec
}

// resolveDesktopStartup merges pi.json, PIG_ROAM_LANE, and explicit CLI flags
// through the shared startup config, bind validation, and transport spec resolvers.
func resolveDesktopStartup(cfg desktopConfig, piCfg *base.PiConfig) (resolvedDesktopStartup, error) {
	resolved, err := base.ResolveStartupConfig(base.StartupConfigInput{
		DefaultPort: 0,
		PiConfig:    piCfg,
		EnvLane:     os.Getenv("PIG_ROAM_LANE"),
		Overrides: base.StartupConfigOverrides{
			Host:                   cfg.Host,
			HostSet:                cfg.HostSet,
			Port:                   cfg.Port,
			PortSet:                cfg.PortSet,
			AllowRemote:            cfg.AllowRemote,
			AllowRemoteSet:         cfg.AllowRemoteSet,
			AllowRemoteTerminal:    cfg.AllowRemoteTerminal,
			AllowRemoteTerminalSet: cfg.AllowRemoteTerminalSet,
			Lane:                   cfg.Lane,
			LaneSet:                cfg.LaneSet,
		},
	})
	if err != nil {
		return resolvedDesktopStartup{}, err
	}
	if err := server.ValidateBind(resolved.Host, resolved.AllowRemote); err != nil {
		return resolvedDesktopStartup{}, err
	}
	transportSpecs, err := server.ResolveTransportSpecs(resolved)
	if err != nil {
		return resolvedDesktopStartup{}, err
	}
	return resolvedDesktopStartup{
		Config:         resolved,
		TransportSpecs: transportSpecs,
	}, nil
}

// resolveDesktopURLs derives the local WebView URL from the actual bound TCP
// listener address (always http:// on the listener's real port; loopback for
// wildcard binds, preserving IPv4/IPv6 and address-specific binds) and obtains
// the externally advertised origin from srv.ExternalOrigin(actualPort).
func resolveDesktopURLs(addr *net.TCPAddr, srv *server.Server) (webviewURL, advertisedURL string, err error) {
	if addr == nil || addr.Port <= 0 || addr.Port > 65535 {
		return "", "", fmt.Errorf("invalid TCP listener address: %v", addr)
	}
	var host string
	switch ip := addr.IP; {
	case len(ip) == 0:
		host = "127.0.0.1"
	case ip.IsUnspecified():
		if ip.To4() != nil {
			host = "127.0.0.1"
		} else {
			host = "::1"
		}
	case ip.To4() != nil:
		host = ip.To4().String()
	default:
		host = ip.String()
		if addr.Zone != "" {
			host += "%" + addr.Zone
		}
	}
	webviewURL = (&url.URL{
		Scheme: "http",
		Host:   net.JoinHostPort(host, strconv.Itoa(addr.Port)),
	}).String()
	return webviewURL, srv.ExternalOrigin(addr.Port), nil
}

func main() {
	os.Exit(cli.Run(os.Args[1:], runDesktop))
}

func runDesktop(args []string) int {
	cfg, err := parseDesktopConfig(args)
	if err != nil {
		return 2
	}
	mygo.App.SetName("PiG Roam")
	if shouldRequestSingleInstanceLock(cfg) && !mygo.App.RequestSingleInstanceLock() {
		return 0
	}
	if cfg.IsolatedRoot != "" {
		_ = os.MkdirAll(cfg.HomeDir, 0o700)
		agentDir := filepath.Join(cfg.HomeDir, ".pig", "agent")
		_ = os.MkdirAll(agentDir, 0o700)
		_ = os.Setenv("PIG_CODING_AGENT_DIR", agentDir)
		_ = os.Setenv("PI_CODING_AGENT_DIR", agentDir)
	}

	rt, err := pigroamrt.Start(context.Background(), pigroamrt.Options{
		Version:      server.Version,
		Name:         cfg.Name,
		DataDir:      cfg.DataDir,
		HomeDir:      cfg.HomeDir,
		IsolatedRoot: cfg.IsolatedRoot,
		CWD:          cfg.CWD,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam: runtime start failed: %v\n", err)
		return 1
	}

	piCfg, err := base.ReadConfig(rt.DataDir())
	if err != nil {
		_ = rt.Close(context.Background())
		fmt.Fprintf(os.Stderr, "pig-roam: read pi.json failed: %v\n", err)
		return 1
	}
	startup, err := resolveDesktopStartup(cfg, piCfg)
	if err != nil {
		_ = rt.Close(context.Background())
		fmt.Fprintf(os.Stderr, "pig-roam: %v\n", err)
		return 1
	}
	netCfg := startup.Config
	transportSpecs := startup.TransportSpecs

	srv, err := server.New(server.Config{
		Lane:                   netCfg.Lane,
		Host:                   netCfg.Host,
		Port:                   netCfg.Port,
		AllowRemote:            netCfg.AllowRemote,
		AllowRemoteTerminal:    netCfg.AllowRemoteTerminal,
		AllowUserCLIExtensions: netCfg.AllowUserCLIExtensions,
		TransportSpecs:         transportSpecs,
		CWD:                    cfg.CWD,
		HomeDir:                cfg.HomeDir,
		IsolatedRoot:           cfg.IsolatedRoot,
		BinDirs:                cfg.BinDirs,
		Runtime:                rt,
		OnStop: func() {
			mygo.App.Quit()
		},
		Relaunch: func() { mygo.App.Relaunch() },
	})
	if err != nil {
		_ = rt.Close(context.Background())
		fmt.Fprintf(os.Stderr, "pig-roam: %v\n", err)
		return 1
	}

	ln, _, err := srv.Listen()
	if err != nil {
		_ = rt.Close(context.Background())
		fmt.Fprintf(os.Stderr, "pig-roam: listen failed: %v\n", err)
		return 1
	}
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		_ = ln.Close()
		_ = rt.Close(context.Background())
		fmt.Fprintf(os.Stderr, "pig-roam: unexpected listener address %T\n", ln.Addr())
		return 1
	}
	startCtx, stopStart := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	serveErrCh, err := srv.StartServing(startCtx, ln)
	stopStart()
	if err != nil {
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = rt.Close(shutCtx)
		cancel()
		fmt.Fprintf(os.Stderr, "pig-roam: start failed: %v\n", err)
		return 1
	}

	var shutdownOnce sync.Once
	shutdownAll := func() {
		shutdownOnce.Do(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := srv.Shutdown(ctx); err != nil {
				fmt.Fprintf(os.Stderr, "pig-roam: shutdown failed: %v\n", err)
			}
			if err := <-serveErrCh; err != nil {
				fmt.Fprintf(os.Stderr, "pig-roam: serve failed: %v\n", err)
			}
			if err := rt.Close(ctx); err != nil {
				fmt.Fprintf(os.Stderr, "pig-roam: runtime close failed: %v\n", err)
			}
		})
	}
	defer shutdownAll()

	baseURL, advertisedURL, err := resolveDesktopURLs(tcpAddr, srv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam: %v\n", err)
		return 1
	}
	if err := rt.SetListening(tcpAddr, advertisedURL); err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam: warning: could not update instance.json: %v\n", err)
	}

	allowedOrigin := originOf(baseURL)
	var appToken atomic.Pointer[string] // the app's sign-in, for its own requests; signing out ends it
	signInApp := func(ctx context.Context) (string, error) {
		token, err := rt.SignInApp(ctx)
		if err == nil {
			appToken.Store(&token)
		}
		return token, err
	}
	if _, err := signInApp(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam: %v\n", err) // the page says so too
	}
	dt := mygo.DevToolsDisabled
	if cfg.DevTools || mygo.IsDev() {
		dt = mygo.DevToolsEnabled
	}
	var pageSession *mygo.Session
	if trimmedName := strings.TrimSpace(cfg.Name); trimmedName != "" && trimmedName != pigroamrt.DefaultInstanceName {
		pageSession = mygo.NewSession("pig-roam-" + trimmedName)
	}

	if runtime.GOOS == "darwin" {
		mygo.App.OnWindowAllClosed(func() {})
	}
	mygo.App.OnQuit(shutdownAll)

	var (
		mu             sync.Mutex
		appReady       bool
		pageReady      = map[*mygo.Window]bool{}
		pendingScripts = map[*mygo.Window][]string{}
		bridgeSessions = map[*mygo.Window]*hostBridgeSession{}
		recoveryStates = map[*mygo.Window]*desktopRecoveryState{}
		pendingLinks   []string
		lastLinkRaw    string
		lastLinkAt     time.Time
	)

	bridgeForWindow := func(win *mygo.Window) *hostBridgeSession {
		mu.Lock()
		defer mu.Unlock()
		sess := bridgeSessions[win]
		if sess == nil {
			sess = newHostBridgeSession(42, []string{"pointer", "route"})
			bridgeSessions[win] = sess
		}
		return sess
	}

	recoveryForWindow := func(win *mygo.Window) *desktopRecoveryState {
		mu.Lock()
		defer mu.Unlock()
		rec := recoveryStates[win]
		if rec == nil {
			rec = &desktopRecoveryState{}
			recoveryStates[win] = rec
		}
		return rec
	}

	syncWindowTheme := func(win *mygo.Window, sess *hostBridgeSession) {
		if win == nil || win.IsDestroyed() || sess == nil {
			return
		}
		src := themeSourceForAppearance(sess.currentAppearance())
		setThemeSource(mygo.Theme, src)
		if src == mygo.ThemeSystem {
			if c, ok := win.Page().ThemeColor(); ok {
				win.SetWindowButtonsTheme(themeSourceForColor(c, true))
				return
			}
		}
		win.SetWindowButtonsTheme(src)
	}

	mygo.BindAs(hostBridgeHandler, &piHostService{
		onSignIn: signInApp,
		onMessage: func(win *mygo.Window, raw any) {
			if win == nil || win.IsDestroyed() {
				return
			}
			sess := bridgeForWindow(win)
			reply, becameReady, reading := sess.handleRaw(raw)
			if reading.Kind == readingReport {
				fmt.Fprintf(os.Stderr, "pig-roam: host-bridge malformed page message: %s\n", reading.Why)
				return
			}
			if reading.Kind == readingTake && (reading.Message.Kind == "hello" || reading.Message.Kind == "appearance") {
				syncWindowTheme(win, sess)
			}
			if reading.Kind == readingTake && reading.Message.Kind == "signedOut" {
				appToken.Store(nil)
			}
			if reply != nil {
				_ = piHostBridgeEvent.Emit(win, reply)
			}
			if becameReady {
				recoveryForWindow(win).onReady()
				mu.Lock()
				pageReady[win] = true
				queued := pendingScripts[win]
				delete(pendingScripts, win)
				mu.Unlock()
				if len(queued) > 0 {
					go func(p *mygo.Page, scripts []string) {
						for _, s := range scripts {
							_, _ = p.Eval(s)
						}
					}(win.Page(), queued)
				}
			}
		},
		onTitleBar: func(win *mygo.Window, tb titleBarPayload) {
			if win == nil || win.IsDestroyed() {
				return
			}
			if tb.ViewportWidth <= 0 {
				cw, ch := win.ContentSize()
				tb.ViewportWidth = float64(cw)
				tb.ViewportHeight = float64(ch)
			}
			msg := bridgeForWindow(win).updateTitleBarValues(win.IsFullScreen(), tb)
			_ = piHostBridgeEvent.Emit(win, msg)
		},
		onDoubleClick: func(win *mygo.Window) {
			if win == nil || win.IsDestroyed() || win.IsFullScreen() || !win.IsMaximizable() {
				return
			}
			sess := bridgeForWindow(win)
			if sess.hasLastPointer() && !sess.canDragFromLastPointer() {
				return
			}
			win.ToggleMaximize()
		},
	})

	evalScript := func(win *mygo.Window, script string) {
		if win == nil || win.IsDestroyed() {
			return
		}
		mu.Lock()
		ready := pageReady[win]
		if !ready {
			pendingScripts[win] = append(pendingScripts[win], script)
			mu.Unlock()
			return
		}
		mu.Unlock()
		go func(p *mygo.Page, code string) {
			_, _ = p.Eval(code)
		}(win.Page(), script)
	}

	dispatchCustomEvent := func(win *mygo.Window, eventName string, detail any) {
		if win == nil {
			return
		}
		nameJSON, err := json.Marshal(eventName)
		if err != nil {
			return
		}
		var script string
		if detail == nil {
			script = fmt.Sprintf("window.dispatchEvent(new CustomEvent(%s));", nameJSON)
		} else {
			detailJSON, err := json.Marshal(detail)
			if err != nil {
				return
			}
			script = fmt.Sprintf("window.dispatchEvent(new CustomEvent(%s, { detail: %s }));", nameJSON, detailJSON)
		}
		evalScript(win, script)
	}

	openMainWindow := func() *mygo.Window {
		var trafficLightPosition *mygo.Point
		if runtime.GOOS == "darwin" {
			trafficLightPosition = &mygo.Point{X: 14, Y: 14}
		}
		w := mygo.NewWindow(mygo.WindowOptions{
			Title:  windowTitle,
			URL:    baseURL,
			Width:  1360,
			Height: 860,
			// As upstream's window (p4-mac PiWindow.swift): below 768 the page takes its phone layout.
			MinWidth:             480,
			MinHeight:            360,
			StateKey:             "pig-roam-main-window",
			BackgroundColor:      "light-dark(#f8f8f8, #101c1a)",
			TitleBarStyle:        mygo.TitleBarHiddenInset,
			TitleBarHeight:       42,
			TrafficLightPosition: trafficLightPosition,
			Page: mygo.PageOptions{
				TrustedOrigins: []string{allowedOrigin},
				PreloadScript:  dynamicSignInScript(allowedOrigin, &appToken) + hostBridgePreloadScript(allowedOrigin),
				DevTools:       dt,
				Session:        pageSession,
			},
		})
		page := w.Page()
		sess := bridgeForWindow(w)
		rec := recoveryForWindow(w)
		page.OnPageTitleUpdated(func(e *mygo.TitleEvent) { e.PreventDefault() })
		page.OnWillNavigate(func(e *mygo.NavigateEvent) {
			if e.URL == "about:blank" || originOf(e.URL) == allowedOrigin {
				if originOf(e.URL) == allowedOrigin {
					rec.startMainLoad()
				}
				return
			}
			e.PreventDefault()
			if e.UserInitiated && isSafeExternalURL(e.URL) {
				_ = mygo.Shell.OpenExternal(e.URL)
			}
		})
		page.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
			if req.UserInitiated && isSafeExternalURL(req.URL) {
				_ = mygo.Shell.OpenExternal(req.URL)
			}
			return nil
		})
		page.OnDidFinishLoad(func() {
			mu.Lock()
			pageReady[w] = true
			queued := pendingScripts[w]
			delete(pendingScripts, w)
			mu.Unlock()
			if len(queued) > 0 {
				go func(p *mygo.Page, scripts []string) {
					for _, s := range scripts {
						_, _ = p.Eval(s)
					}
				}(page, queued)
			}
		})
		page.OnDidFailLoad(func(loadErr *mygo.LoadError) {
			if loadErr == nil || isBenignLoadError(runtime.GOOS, loadErr.Code) {
				return
			}
			fmt.Fprintf(os.Stderr, "pig-roam: load failed (%d) for %s: %s\n", loadErr.Code, loadErr.URL, loadErr.Description)
			mu.Lock()
			pageReady[w] = false
			mu.Unlock()
			sess.setCovered(true)
			rec.onLoadFailed()
			detail := loadErr.Description
			if detail == "" {
				detail = fmt.Sprintf("Failed to load %s (code %d).", loadErr.URL, loadErr.Code)
			}
			page.LoadHTML(buildDesktopCoverHTML("load-failed", "Could not load PiG Roam", detail, baseURL), baseURL)
		})
		page.OnRenderProcessGone(func(reason string) {
			fmt.Fprintf(os.Stderr, "pig-roam: render process gone (%s)\n", reason)
			mu.Lock()
			pageReady[w] = false
			mu.Unlock()
			sess.setCovered(true)
			if rec.onCrash() {
				if err := page.LoadURL(baseURL); err != nil {
					page.Reload()
				}
				return
			}
			detail := "The renderer process stopped unexpectedly twice. Reload to resume."
			if reason != "" {
				detail = fmt.Sprintf("The renderer process stopped unexpectedly (%s). Reload to resume.", reason)
			}
			page.LoadHTML(buildDesktopCoverHTML("crash", "PiG Roam paused to recover", detail, baseURL), baseURL)
		})
		page.OnThemeColorChanged(func(c color.NRGBA, ok bool) {
			if sess.currentAppearance() == "system" {
				w.SetWindowButtonsTheme(themeSourceForColor(c, ok))
			}
		})
		pushViewportValues := func() {
			cw, _ := w.ContentSize()
			_ = piHostBridgeEvent.Emit(w, sess.resizeAndSnapshot(w.IsFullScreen(), float64(cw)))
		}
		w.OnResize(pushViewportValues)
		w.OnEnterFullScreen(pushViewportValues)
		w.OnLeaveFullScreen(pushViewportValues)
		offTheme := mygo.Theme.OnUpdated(func() {
			if sess.currentAppearance() == "system" {
				syncWindowTheme(w, sess)
			}
			dispatchCustomEvent(w, "pig-roam:host-appearance", map[string]any{
				"isDark": mygo.Theme.IsDark(),
				"source": string(mygo.Theme.Source()),
			})
		})
		w.OnClosed(func() {
			offTheme()
			mu.Lock()
			delete(pageReady, w)
			delete(pendingScripts, w)
			delete(bridgeSessions, w)
			delete(recoveryStates, w)
			mu.Unlock()
		})
		_ = w.SetIcon(appIconPNG)
		w.Show()
		return w
	}

	ensureMainWindow := func(preferred *mygo.Window) *mygo.Window {
		if preferred != nil && !preferred.IsDestroyed() {
			if preferred.IsMinimized() {
				preferred.Restore()
			}
			preferred.Show()
			preferred.Focus()
			return preferred
		}
		if focused := mygo.FocusedWindow(); focused != nil && !focused.IsDestroyed() {
			if focused.IsMinimized() {
				focused.Restore()
			}
			focused.Show()
			focused.Focus()
			return focused
		}
		for _, w := range mygo.Windows() {
			if w != nil && !w.IsDestroyed() {
				if w.IsMinimized() {
					w.Restore()
				}
				w.Show()
				w.Focus()
				return w
			}
		}
		return openMainWindow()
	}

	openWorkspaceDialog := func(preferred *mygo.Window) {
		target := ensureMainWindow(preferred)
		go func() {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent:    target,
				Title:     "Open Workspace Folder",
				Directory: true,
			})
			if err != nil || len(paths) == 0 {
				return
			}
			chosen := strings.TrimSpace(paths[0])
			if chosen == "" {
				return
			}
			detail, ok := selectDesktopWorkspace(baseURL, &appToken, chosen)
			if !ok {
				return
			}
			mygo.RunOnMain(func() {
				dispatchCustomEvent(ensureMainWindow(target), "pig-roam:workspace-changed", detail)
			})
		}()
	}

	handleDeepLink := func(rawURL string) {
		link, ok := parsePigDeepLink(rawURL)
		if !ok {
			return
		}
		mu.Lock()
		now := time.Now()
		if link.Raw == lastLinkRaw && now.Sub(lastLinkAt) < 250*time.Millisecond {
			mu.Unlock()
			return
		}
		lastLinkRaw = link.Raw
		lastLinkAt = now
		if !appReady {
			pendingLinks = append(pendingLinks, link.Raw)
			mu.Unlock()
			return
		}
		mu.Unlock()

		win := ensureMainWindow(nil)
		dispatchCustomEvent(win, "pig-roam:deeplink", link)
	}

	for _, scheme := range deepLinkSchemes {
		_ = mygo.App.RegisterURLScheme(scheme)
	}
	mygo.App.OnOpenURL(func(rawURL string) {
		handleDeepLink(rawURL)
	})
	mygo.App.OnSecondInstance(func(secondArgs []string, workingDir string) {
		ensureMainWindow(nil)
		for _, rawURL := range extractPigDeepLinks(secondArgs) {
			handleDeepLink(rawURL)
		}
	})

	var settingUp atomic.Bool
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows && !settingUp.Load() {
			openMainWindow()
		}
	})
	mygo.App.WhenReady(func() {
		_ = mygo.App.Dock.SetIcon(dockIconPNG)

		hasWorkspacesPlugin := false
		for _, p := range rt.Plugins().Plugins {
			if p.Name == "@pig-roam/workspaces" {
				hasWorkspacesPlugin = true
				break
			}
		}

		fileSubmenu := []*mygo.MenuItem{
			{
				Label:       "New Session",
				Accelerator: "CmdOrCtrl+N",
				Click: func(_ *mygo.MenuItem, win *mygo.Window) {
					dispatchCustomEvent(ensureMainWindow(win), "pig-roam:new-session", nil)
				},
			},
			{
				Label:       "New Durable Session",
				Accelerator: "CmdOrCtrl+Shift+N",
				Click: func(_ *mygo.MenuItem, win *mygo.Window) {
					dispatchCustomEvent(ensureMainWindow(win), "pig-roam:new-durable", nil)
				},
			},
		}
		if hasWorkspacesPlugin {
			fileSubmenu = append(fileSubmenu, &mygo.MenuItem{
				Label:       "Open Workspace...",
				Accelerator: "CmdOrCtrl+O",
				Click: func(_ *mygo.MenuItem, win *mygo.Window) {
					openWorkspaceDialog(win)
				},
			})
		}
		fileSubmenu = append(fileSubmenu,
			&mygo.MenuItem{
				Label:       "Open Home",
				Accelerator: "CmdOrCtrl+1",
				Click: func(_ *mygo.MenuItem, win *mygo.Window) {
					dispatchCustomEvent(ensureMainWindow(win), "pig-roam:navigate", map[string]string{"route": "home"})
				},
			},
			&mygo.MenuItem{
				Label:       "Open Coding",
				Accelerator: "CmdOrCtrl+2",
				Click: func(_ *mygo.MenuItem, win *mygo.Window) {
					dispatchCustomEvent(ensureMainWindow(win), "pig-roam:navigate", map[string]string{"route": "coding"})
				},
			},
			&mygo.MenuItem{
				Label:       "Open Admin",
				Accelerator: "CmdOrCtrl+3",
				Click: func(_ *mygo.MenuItem, win *mygo.Window) {
					dispatchCustomEvent(ensureMainWindow(win), "pig-roam:navigate", map[string]string{"route": "admin"})
				},
			},
			mygo.Separator(),
			&mygo.MenuItem{Role: mygo.RoleClose},
		)

		appMenu := mygo.NewMenu([]*mygo.MenuItem{
			{Role: mygo.RoleAppMenu},
			{
				Label:   "File",
				Submenu: fileSubmenu,
			},
			{Role: mygo.RoleEditMenu},
			{
				Label: "View",
				Submenu: []*mygo.MenuItem{
					{
						Label:       "Reload",
						Accelerator: "CmdOrCtrl+R",
						Click: func(_ *mygo.MenuItem, win *mygo.Window) {
							target := ensureMainWindow(win)
							rec := recoveryForWindow(target)
							if rec.isShowingCover() {
								rec.startMainLoad()
								if err := target.Page().LoadURL(baseURL); err != nil {
									target.Page().Reload()
								}
								return
							}
							target.Page().Reload()
						},
					},
					{
						Label:       "Toggle Inspector",
						Accelerator: "CmdOrCtrl+I",
						Click: func(_ *mygo.MenuItem, win *mygo.Window) {
							dispatchCustomEvent(ensureMainWindow(win), "pig-roam:toggle-inspector", nil)
						},
					},
					{
						Label:       "Toggle Theme",
						Accelerator: "CmdOrCtrl+Shift+T",
						Click: func(_ *mygo.MenuItem, win *mygo.Window) {
							dispatchCustomEvent(ensureMainWindow(win), "pig-roam:toggle-theme", nil)
						},
					},
				},
			},
			{Role: mygo.RoleWindowMenu},
		})
		mygo.App.SetMenu(appMenu)

		trayItems := []*mygo.MenuItem{
			{
				Label: "Show PiG Roam",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					ensureMainWindow(nil)
				},
			},
		}
		if hasWorkspacesPlugin {
			trayItems = append(trayItems, &mygo.MenuItem{
				Label: "Open Workspace...",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					openWorkspaceDialog(nil)
				},
			})
		}
		trayItems = append(trayItems,
			&mygo.MenuItem{
				Label: "Home",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					dispatchCustomEvent(ensureMainWindow(nil), "pig-roam:navigate", map[string]string{"route": "home"})
				},
			},
			&mygo.MenuItem{
				Label: "Coding",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					dispatchCustomEvent(ensureMainWindow(nil), "pig-roam:navigate", map[string]string{"route": "coding"})
				},
			},
			&mygo.MenuItem{
				Label: "Admin",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					dispatchCustomEvent(ensureMainWindow(nil), "pig-roam:navigate", map[string]string{"route": "admin"})
				},
			},
			mygo.Separator(),
			&mygo.MenuItem{
				Label: "Quit PiG Roam",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					mygo.App.Quit()
				},
			},
		)
		trayMenu := mygo.NewMenu(trayItems)
		if tray, err := mygo.NewTray(mygo.TrayOptions{
			ID:      "pig-roam.tray",
			Icon:    appIconPNG,
			ToolTip: "PiG Roam — Pi-in-Go Desktop",
			Menu:    trayMenu,
		}); err == nil && tray != nil {
			mygo.App.OnQuit(func() { tray.Destroy() })
		}

		// A PiG Roam rooted elsewhere, as a trial is, leaves this computer as it is.
		if missing := missingParts(rt.NeedsNode(), false); len(missing) > 0 && cfg.IsolatedRoot == "" {
			settingUp.Store(true)
			go offerSetup(missing, func() {
				settingUp.Store(false)
				openMainWindow()
			})
		} else {
			openMainWindow()
		}

		mu.Lock()
		appReady = true
		queuedLinks := pendingLinks
		pendingLinks = nil
		mu.Unlock()
		for _, rawURL := range queuedLinks {
			if link, ok := parsePigDeepLink(rawURL); ok {
				dispatchCustomEvent(ensureMainWindow(nil), "pig-roam:deeplink", link)
			}
		}
	})
	if err := mygo.App.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam: %v\n", err)
		return 1
	}
	return 0
}

// dynamicSignInScript builds the window preload sign-in script from the current active app token.
func dynamicSignInScript(allowedOrigin string, appToken *atomic.Pointer[string]) string {
	if appToken == nil {
		return ""
	}
	tok := appToken.Load()
	if tok == nil || strings.TrimSpace(*tok) == "" {
		return ""
	}
	return signInScript(allowedOrigin, *tok)
}

// selectDesktopWorkspace posts /api/workspace/select using the active app token,
// returning the validated event detail only when the server accepts the selection.
func selectDesktopWorkspace(baseURL string, appToken *atomic.Pointer[string], chosen string) (map[string]any, bool) {
	if appToken == nil {
		return nil, false
	}
	tok := appToken.Load()
	if tok == nil || strings.TrimSpace(*tok) == "" {
		return nil, false
	}
	payload, err := json.Marshal(map[string]string{"path": chosen})
	if err != nil {
		return nil, false
	}
	resp, err := postAsApp(baseURL+"/api/workspace/select", tok, payload)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		appToken.CompareAndSwap(tok, nil)
		return nil, false
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, false
	}
	detail := map[string]any{"cwd": chosen}
	if body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20)); err == nil {
		var parsed map[string]any
		if json.Unmarshal(body, &parsed) == nil {
			if c, ok := parsed["cwd"].(string); ok && strings.TrimSpace(c) != "" {
				detail["cwd"] = c
			}
			if recent, ok := parsed["recent"]; ok {
				detail["recent"] = recent
			}
		}
	}
	return detail, true
}

func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func isSafeExternalURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.Host != ""
	case "mailto":
		return u.Opaque != "" || u.Path != ""
	default:
		return false
	}
}

type pigDeepLink struct {
	Raw   string `json:"url"`
	Route string `json:"route"`
	Tab   string `json:"tab,omitempty"`
	ID    string `json:"id,omitempty"`
}

// deepLinkSchemes open the app. mygo.json declares the first; the other is the one older versions registered.
var deepLinkSchemes = []string{"pig-roam", "pig"}

func parsePigDeepLink(raw string) (pigDeepLink, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return pigDeepLink{}, false
	}
	u, err := url.Parse(trimmed)
	if err != nil || !slices.Contains(deepLinkSchemes, u.Scheme) {
		return pigDeepLink{}, false
	}
	base := u.Scheme + "://"
	route := strings.ToLower(strings.TrimSpace(u.Host))
	if route == "" {
		return pigDeepLink{}, false
	}
	cleanPath := strings.Trim(u.Path, "/")
	var parts []string
	if cleanPath != "" {
		parts = strings.Split(cleanPath, "/")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
			if parts[i] == "" {
				return pigDeepLink{}, false
			}
		}
	}

	switch route {
	case "home", "coding":
		if len(parts) > 0 {
			return pigDeepLink{}, false
		}
		return pigDeepLink{
			Raw:   base + route,
			Route: route,
		}, true
	case "admin":
		if len(parts) > 1 {
			return pigDeepLink{}, false
		}
		link := pigDeepLink{
			Raw:   base + "admin",
			Route: "admin",
		}
		if len(parts) == 1 {
			link.Tab = parts[0]
			link.Raw = base + "admin/" + parts[0]
		}
		return link, true
	case "session", "durable":
		if len(parts) != 1 {
			return pigDeepLink{}, false
		}
		return pigDeepLink{
			Raw:   base + route + "/" + parts[0],
			Route: route,
			ID:    parts[0],
		}, true
	default:
		return pigDeepLink{}, false
	}
}

func extractPigDeepLinks(args []string) []string {
	var out []string
	for _, arg := range args {
		if link, ok := parsePigDeepLink(arg); ok {
			out = append(out, link.Raw)
		}
	}
	return out
}
