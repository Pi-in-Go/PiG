package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/fleet"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/server"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/setup"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
)

const (
	startTimeout = 30 * time.Second
	stopTimeout  = 10 * time.Second
	applyTimeout = 5 * time.Minute
)

// Run dispatches pig-roam CLI subcommands. If defaultDesktop is non-nil, bare `pig-roam`
// (or `pig-roam desktop` / `pig-roam --cwd ...`) invokes defaultDesktop; otherwise bare `pig-roam`
// runs `start` (background supervised server) when no server flags are passed or `server`
// in foreground when invoked as `pig-roam server`.
func Run(args []string, defaultDesktop func([]string) int) int {
	setup.UseOwnNode()
	if os.Getenv(runtime.WorkerEnvVar) == "1" {
		return runtime.RunWorkerProcess(args)
	}
	if len(args) == 0 {
		if defaultDesktop != nil {
			return defaultDesktop(nil)
		}
		return RunStart(nil)
	}

	switch args[0] {
	case "_worker":
		return runtime.RunWorkerProcess(args[1:])
	case "_supervisor":
		return runSupervisorSubcommand(args[1:])
	case "desktop", "gui", "app":
		if defaultDesktop != nil {
			return defaultDesktop(args[1:])
		}
		fmt.Fprintln(os.Stderr, "pig-roam: desktop GUI not compiled into this headless binary; use `pig-roam server`")
		return 2
	case "start":
		return RunStart(args[1:])
	case "restart":
		return RunRestart(args[1:])
	case "server", "serve":
		return RunServer(args[1:])
	case "apply":
		return RunApply(args[1:])
	case "status":
		return RunStatus(args[1:])
	case "list", "ls":
		return RunList(args[1:])
	case "stop":
		return RunStop(args[1:])
	case "owner-link":
		return RunOwnerLink(args[1:])
	case "harnesses", "fleet":
		return RunHarnesses()
	case "sessions":
		return RunSessions(args[1:])
	case "setup":
		return RunSetup(args[1:])
	case "update":
		return RunUpdate(args[1:])
	case "eat", "migrate":
		return RunEat(args[1:])
	case "version", "--version", "-v":
		fmt.Printf("pig-roam %s\n", server.Version)
		return 0
	case "help", "--help", "-h":
		PrintUsage(defaultDesktop != nil)
		return 0
	default:
		if strings.HasPrefix(args[0], "-") {
			if defaultDesktop != nil {
				return defaultDesktop(args)
			}
			return RunStart(args)
		}
		fmt.Fprintf(os.Stderr, "pig-roam: unknown subcommand %q\n\n", args[0])
		PrintUsage(defaultDesktop != nil)
		return 2
	}
}

func PrintUsage(hasDesktop bool) {
	if hasDesktop {
		fmt.Println(`pig-roam - PiG Roam Desktop & Web App (Chord + Durable + mygo)

Usage:
  pig-roam [--pi default | --dir PATH] [--cwd .] [--devtools]                 Launch native PiG Roam desktop window
  pig-roam start   [--pi default | --dir PATH] [--isolated-root PATH] [--port N] [--cwd .]  Start supervised background server
  pig-roam server  [--pi default | --dir PATH] [--isolated-root PATH] [--host 127.0.0.1] [--port N] [--cwd .] [--allow-remote] [--allow-remote-terminal]
  pig-roam restart [--pi default | --dir PATH] [--port N] [--wait 10]         Stop then start in background
  pig-roam stop    [--pi default | --dir PATH] [--wait 10]                    Stop supervisor, server, and workers
  pig-roam status  [--pi default | --dir PATH] [--json]                       Show state, port, pid, supervisor, data dir
  pig-roam apply   [--pi default | --dir PATH]                                Build changed plugins and roll out
  pig-roam list                                                               List PiG Roam instances on this machine
  pig-roam eat     <pi-roam|p4|PATH>       [--dry-run] [--yes]                Import portable state from upstream ~/.pi/p4 or a data folder
  pig-roam harnesses                                                          List discovered pig-* harness binaries
  pig-roam sessions [--limit 40]                                              List discovered multi-harness sessions
  pig-roam setup                                                              Fetch what this computer lacks: Node.js, the pig agent
  pig-roam update  [--check]                                                  Replace this PiG Roam with the newest release
  pig-roam --version                                                          Print pig-roam version

Options (legacy aliases --name / --data-dir also accepted):
  --pi <name>             PiG Roam name ([a-z0-9][a-z0-9_-]{0,31}); default "default"
  --dir <path>            Explicit PiG Roam data directory
  --isolated-root <path>  Root every lookup (data, home, sessions, harnesses, agent dir) under PATH (or PIG_ROAM_ISOLATED_ROOT)
  --port <n>              Listen port for this start (0: ephemeral; undeclared starts keep their picked port in port.json)
  --wait <s>              Graceful shutdown deadline in seconds before SIGKILL (min 1, default 10)`)
		return
	}
	fmt.Println(`pig-roam - PiG Roam Self-Hosting Runtime & Web App

Usage:
  pig-roam [start] [--pi default | --dir PATH] [--isolated-root PATH] [--port N] [--cwd .]  Start supervised background server
  pig-roam server  [--pi default | --dir PATH] [--isolated-root PATH] [--host 127.0.0.1] [--port N] [--cwd .] [--allow-remote] [--allow-remote-terminal]
  pig-roam restart [--pi default | --dir PATH] [--port N] [--wait 10]         Stop then start in background
  pig-roam stop    [--pi default | --dir PATH] [--wait 10]                    Stop supervisor, server, and workers
  pig-roam status  [--pi default | --dir PATH] [--json]                       Show state, port, pid, supervisor, data dir
  pig-roam apply   [--pi default | --dir PATH]                                Build changed plugins and roll out
  pig-roam list                                                               List PiG Roam instances on this machine
  pig-roam eat     <pi-roam|p4|PATH>       [--dry-run] [--yes]                Import portable state from upstream ~/.pi/p4 or a data folder
  pig-roam harnesses                                                          List discovered pig-* harness binaries
  pig-roam sessions [--limit 40]                                              List discovered multi-harness sessions
  pig-roam setup                                                              Fetch what this computer lacks: Node.js, the pig agent
  pig-roam update  [--check]                                                  Replace this PiG Roam with the newest release
  pig-roam --version                                                          Print pig-roam version

Options (legacy aliases --name / --data-dir also accepted):
  --pi <name>             PiG Roam name ([a-z0-9][a-z0-9_-]{0,31}); default "default"
  --dir <path>            Explicit PiG Roam data directory
  --isolated-root <path>  Root every lookup (data, home, sessions, harnesses, agent dir) under PATH (or PIG_ROAM_ISOLATED_ROOT)
  --port <n>              Listen port for this start (0: ephemeral; undeclared starts keep their picked port in port.json)
  --wait <s>              Graceful shutdown deadline in seconds before SIGKILL (min 1, default 10)`)
}

// targetFlags parses --pi/--name and --dir/--data-dir consistently across subcommands.
type targetFlags struct {
	pi      string
	name    string
	dir     string
	dataDir string
}

func bindTargetFlags(fs *flag.FlagSet, t *targetFlags) {
	fs.StringVar(&t.pi, "pi", "", "PiG Roam instance name ([a-z0-9][a-z0-9_-]{0,31})")
	fs.StringVar(&t.name, "name", "", "legacy alias for --pi")
	fs.StringVar(&t.dir, "dir", "", "explicit PiG Roam data directory")
	fs.StringVar(&t.dataDir, "data-dir", "", "legacy alias for --dir")
}

// resolveTarget resolves (piName, dataDir, useP4Layout, err).
// Returns exit code 2 error when flags conflict or --pi is invalid.
func (t *targetFlags) resolve() (piName, dataDir string, err error) {
	pi := strings.TrimSpace(t.pi)
	if pi == "" {
		pi = strings.TrimSpace(t.name)
	}
	dir := strings.TrimSpace(t.dir)
	if dir == "" {
		dir = strings.TrimSpace(t.dataDir)
	}
	if pi != "" && dir != "" {
		return "", "", errors.New("cannot specify both --pi and --dir")
	}
	if pi != "" && !base.IsPiName(pi) {
		return "", "", fmt.Errorf("invalid PiG Roam name %q (expected [a-z0-9][a-z0-9_-]{0,31})", pi)
	}
	if dir != "" {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return "", "", err
		}
		return runtime.NormalizeName(filepath.Base(abs)), abs, nil
	}
	if pi == "" {
		pi = base.DefaultPi
	}
	d, err := base.DataDirOf(base.PiChoice{Pi: pi})
	if err != nil {
		return "", "", err
	}
	return pi, d, nil
}

func parsePortFlag(raw string) (port int, set bool, err error) {
	if raw == "" {
		return 0, false, nil
	}
	p, err := strconv.Atoi(raw)
	if err != nil || p < 0 || p > 65535 {
		return 0, false, fmt.Errorf("invalid --port %q (expected 0..65535)", raw)
	}
	return p, true, nil
}

func parseWaitFlag(raw string) (time.Duration, error) {
	if raw == "" {
		return stopTimeout, nil
	}
	secs, err := strconv.ParseFloat(raw, 64)
	if err != nil || secs < 1 || secs > 9999 {
		return 0, fmt.Errorf("invalid --wait %q (expected >= 1 second)", raw)
	}
	return time.Duration(secs * float64(time.Second)), nil
}

func runSupervisorSubcommand(args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "pig-roam _supervisor: usage: _supervisor <dataDir> <server args...>")
		return 2
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam _supervisor: %v\n", err)
		return 1
	}
	return base.RunSupervisor(context.Background(), base.SupervisorOptions{
		DataDir:    args[0],
		Executable: exe,
		Args:       args[1:],
	})
}

type serverCLIConfig struct {
	PiName       string
	RawDataDir   string
	IsolatedRoot string
	CWD          string
	Overrides    base.StartupConfigOverrides
}

func parseServerCLIConfig(args []string) (serverCLIConfig, error) {
	fs := flag.NewFlagSet("server", flag.ContinueOnError)
	var target targetFlags
	bindTargetFlags(fs, &target)
	host := fs.String("host", base.DefaultHost, "bind host (loopback-only unless --allow-remote)")
	portStr := fs.String("port", "", "bind port for this start (0 for ephemeral; defaults to pi.json, port.json, or 8799 for default PiG Roam)")
	cwd := fs.String("cwd", ".", "workspace directory")
	isolatedRootFlag := fs.String("isolated-root", "", "root every lookup (sessions, harnesses, agent dir, data) under PATH (env: PIG_ROAM_ISOLATED_ROOT)")
	allowRemote := fs.Bool("allow-remote", false, "allow binding to non-loopback addresses")
	allowRemoteTerminal := fs.Bool("allow-remote-terminal", false, "allow non-loopback clients to open integrated PTY terminals (default off; bypasses harness approvals)")
	laneFlag := fs.String("lane", "", "deployment lane: personal, enterprise, sandbox, or sovereign (env: PIG_ROAM_LANE)")
	if err := fs.Parse(args); err != nil {
		return serverCLIConfig{}, err
	}
	if fs.NArg() > 0 {
		return serverCLIConfig{}, fmt.Errorf("unexpected arguments: %v", fs.Args())
	}

	var hostSet, allowRemoteSet, allowRemoteTerminalSet, laneSet bool
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "host":
			hostSet = true
		case "allow-remote":
			allowRemoteSet = true
		case "allow-remote-terminal":
			allowRemoteTerminalSet = true
		case "lane":
			laneSet = true
		}
	})
	var parsedLane transport.Lane
	if laneSet {
		var err error
		parsedLane, err = transport.ParseLane(*laneFlag)
		if err != nil {
			return serverCLIConfig{}, err
		}
	}

	isolatedRoot := strings.TrimSpace(*isolatedRootFlag)
	if isolatedRoot == "" {
		isolatedRoot = strings.TrimSpace(os.Getenv("PIG_ROAM_ISOLATED_ROOT"))
	}
	if isolatedRoot != "" {
		if abs, err := filepath.Abs(isolatedRoot); err == nil {
			isolatedRoot = filepath.Clean(abs)
		}
	}
	piName, rawDataDir, err := target.resolve()
	if err != nil {
		return serverCLIConfig{}, err
	}
	if isolatedRoot != "" && strings.TrimSpace(target.dir) == "" && strings.TrimSpace(target.dataDir) == "" {
		rawDataDir = filepath.Join(isolatedRoot, "data", piName)
	}
	explicitPort, hasPort, err := parsePortFlag(*portStr)
	if err != nil {
		return serverCLIConfig{}, err
	}

	return serverCLIConfig{
		PiName:       piName,
		RawDataDir:   rawDataDir,
		IsolatedRoot: isolatedRoot,
		CWD:          *cwd,
		Overrides: base.StartupConfigOverrides{
			Host:                   strings.TrimSpace(*host),
			HostSet:                hostSet,
			Port:                   explicitPort,
			PortSet:                hasPort,
			AllowRemote:            *allowRemote,
			AllowRemoteSet:         allowRemoteSet,
			AllowRemoteTerminal:    *allowRemoteTerminal,
			AllowRemoteTerminalSet: allowRemoteTerminalSet,
			Lane:                   parsedLane,
			LaneSet:                laneSet,
		},
	}, nil
}

type resolvedServerStartup struct {
	Config         base.ResolvedStartupConfig
	TransportSpecs []server.TransportBackendSpec
	KeepPicked     bool
}

func resolveServerStartup(cfg serverCLIConfig, dataDir string) (resolvedServerStartup, error) {
	piCfg, err := base.ReadConfig(dataDir)
	if err != nil {
		return resolvedServerStartup{}, err
	}
	var defaultPort int
	var keepPicked bool
	if !cfg.Overrides.PortSet && (piCfg == nil || piCfg.Port == nil) {
		port, picked, err := base.UndeclaredPort(dataDir)
		if err != nil {
			return resolvedServerStartup{}, err
		}
		defaultPort = port
		keepPicked = !picked
	}
	resolved, err := base.ResolveStartupConfig(base.StartupConfigInput{
		DefaultPort: defaultPort,
		PiConfig:    piCfg,
		EnvLane:     os.Getenv("PIG_ROAM_LANE"),
		Overrides:   cfg.Overrides,
	})
	if err != nil {
		return resolvedServerStartup{}, err
	}
	if err := server.ValidateBind(resolved.Host, resolved.AllowRemote); err != nil {
		return resolvedServerStartup{}, err
	}
	transportSpecs, err := server.ResolveTransportSpecs(resolved)
	if err != nil {
		return resolvedServerStartup{}, err
	}
	return resolvedServerStartup{
		Config:         resolved,
		TransportSpecs: transportSpecs,
		KeepPicked:     keepPicked,
	}, nil
}

// RunServer runs the Pi server in the foreground (apps/p4/src/bin.ts:144).
func RunServer(args []string) int {
	cfg, err := parseServerCLIConfig(args)
	if err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintf(os.Stderr, "pig-roam server: %v\n", err)
		}
		return 2
	}

	dataDir, err := base.OpenDataDir(cfg.RawDataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam server: %v\n", err)
		return 1
	}

	startup, err := resolveServerStartup(cfg, dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam server: %v\n", err)
		return 1
	}
	startupCfg := startup.Config
	keepPicked := startup.KeepPicked
	transportSpecs := startup.TransportSpecs

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var homeDirOverride string
	var binDirsOverride []string
	if cfg.IsolatedRoot != "" {
		homeDirOverride = filepath.Join(cfg.IsolatedRoot, "home")
		binDirsOverride = []string{filepath.Join(homeDirOverride, ".local", "bin")}
		_ = os.MkdirAll(homeDirOverride, 0o700)
		agentDir := filepath.Join(homeDirOverride, ".pig", "agent")
		_ = os.MkdirAll(agentDir, 0o700)
		_ = os.Setenv("PIG_CODING_AGENT_DIR", agentDir)
		_ = os.Setenv("PI_CODING_AGENT_DIR", agentDir)
	}
	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         cfg.PiName,
		DataDir:      dataDir,
		HomeDir:      homeDirOverride,
		IsolatedRoot: cfg.IsolatedRoot,
		CWD:          cfg.CWD,
		Version:      server.Version,
		OnStop:       stop,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam: failed to start runtime: %v\n", err)
		return 1
	}
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = rt.Close(shutCtx)
	}()

	srv, err := server.New(server.Config{
		Host:                   startupCfg.Host,
		Port:                   startupCfg.Port,
		AllowRemote:            startupCfg.AllowRemote,
		AllowRemoteTerminal:    startupCfg.AllowRemoteTerminal,
		AllowUserCLIExtensions: startupCfg.AllowUserCLIExtensions,
		Lane:                   startupCfg.Lane,
		TransportSpecs:         transportSpecs,
		CWD:                    cfg.CWD,
		HomeDir:                homeDirOverride,
		IsolatedRoot:           cfg.IsolatedRoot,
		BinDirs:                binDirsOverride,
		Runtime:                rt,
		OnStop:                 stop,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam: %v\n", err)
		return 1
	}
	ln, _, err := srv.Listen()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam: listen failed: %v\n", err)
		return 1
	}

	addr := ln.Addr().(*net.TCPAddr)
	actualPort := addr.Port
	serveErrCh, err := srv.StartServing(ctx, ln)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam: start failed: %v\n", err)
		return 1
	}

	shutdownServer := func(joinServe bool) error {
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		shutErr := srv.Shutdown(shutCtx)
		var serveErr error
		if joinServe {
			serveErr = <-serveErrCh
		}
		return errors.Join(serveErr, shutErr)
	}

	// Persist actual listener port in port.json when unconfigured and not already picked,
	// only after StartServing succeeds and before advertising readiness, notifying the
	// supervisor, or printing ready.
	if keepPicked {
		if err := base.KeepPickedPort(dataDir, actualPort); err != nil {
			if shutErr := shutdownServer(true); shutErr != nil {
				err = errors.Join(err, shutErr)
			}
			fmt.Fprintf(os.Stderr, "pig-roam: failed to keep picked port: %v\n", err)
			return 1
		}
	}

	serverURL := srv.ExternalOrigin(actualPort)
	if err := rt.SetListening(addr, serverURL); err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam: warning: could not update instance.json: %v\n", err)
	}

	// Notify supervisor if launched under one.
	supervised := base.IsSupervised()
	if supervised {
		base.NotifySupervisorListening()
	}

	st := rt.Status()
	harnesses := fleet.DiscoverHarnesses(binDirsOverride...)
	if !supervised {
		ownerSuffix := ""
		if link, err := rt.NewOwnerLink(); err == nil {
			ownerSuffix = ". Open " + link
		}
		fmt.Printf("pig-roam on %s, port %d%s\n", dataDir, actualPort, ownerSuffix)
	}
	fmt.Printf("PiG Roam [%s] listening at %s\n", st.Name, serverURL)
	fmt.Printf("  Data dir:    %s\n", st.DataDir)
	fmt.Printf("  Plugins dir: %s\n", st.PluginsDir)
	if st.ChordActive {
		fmt.Printf("  Chord:       active (%s, %d plugins)\n", st.ChordURL, len(st.Plugins))
	} else {
		fmt.Printf("  Chord:       inactive (%s)\n", st.ChordError)
	}
	if rt.NeedsNode() {
		fmt.Println("  Nobody can sign in until PiG Roam has Node.js: run `pig-roam setup`, then start it again.")
	}
	if st.DurableActive {
		fmt.Printf("  Durable:     active (%s, %d conversations)\n", st.DurablePath, st.DurableSessions)
	} else {
		fmt.Printf("  Durable:     inactive (%s)\n", st.DurableError)
	}
	fmt.Printf("  Harnesses:   %d discovered\n", len(harnesses))

	var runErr error
	select {
	case <-ctx.Done():
		runErr = shutdownServer(true)
	case serveErr := <-serveErrCh:
		runErr = errors.Join(serveErr, shutdownServer(false))
	}
	if runErr != nil {
		fmt.Fprintf(os.Stderr, "pig-roam: server error: %v\n", runErr)
		return 1
	}
	return 0
}

// RunStart starts the Pi server in the background under a detached supervisor unless
// already running, and prints its port and owner link (apps/p4/src/bin.ts:189).
func RunStart(args []string) int {
	fs := flag.NewFlagSet("start", flag.ContinueOnError)
	var target targetFlags
	bindTargetFlags(fs, &target)
	portStr := fs.String("port", "", "listen port on 127.0.0.1 (0: ephemeral)")
	cwd := fs.String("cwd", ".", "workspace directory")
	isolatedRootFlag := fs.String("isolated-root", "", "root every lookup under PATH (env: PIG_ROAM_ISOLATED_ROOT)")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "pig-roam start: unexpected arguments: %v\n", fs.Args())
		return 2
	}
	isolatedRoot := strings.TrimSpace(*isolatedRootFlag)
	if isolatedRoot == "" {
		isolatedRoot = strings.TrimSpace(os.Getenv("PIG_ROAM_ISOLATED_ROOT"))
	}
	if isolatedRoot != "" {
		if abs, err := filepath.Abs(isolatedRoot); err == nil {
			isolatedRoot = filepath.Clean(abs)
		}
	}
	piName, rawDataDir, err := target.resolve()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam start: %v\n", err)
		return 2
	}
	if isolatedRoot != "" && strings.TrimSpace(target.dir) == "" && strings.TrimSpace(target.dataDir) == "" {
		rawDataDir = filepath.Join(isolatedRoot, "data", piName)
	}
	explicitPort, hasPort, err := parsePortFlag(*portStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam start: %v\n", err)
		return 2
	}
	dataDir, err := base.OpenDataDir(rawDataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam start: %v\n", err)
		return 1
	}

	srvReply, err := askServerStatus(dataDir, base.AskTimeout)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam start: %v\n", err)
		return 1
	}
	if srvReply.Kind == base.ReplySilent {
		fmt.Fprintf(os.Stderr, "pig-roam: the server on %s does not answer\n", dataDir)
		return 1
	}

	var spawned *exec.Cmd
	if srvReply.Kind == base.ReplyNone {
		supReply, err := askSupervisorStatus(dataDir, base.AskTimeout)
		if err != nil {
			fmt.Fprintf(os.Stderr, "pig-roam start: %v\n", err)
			return 1
		}
		if supReply.Kind == base.ReplyNone {
			exe, err := os.Executable()
			if err != nil {
				fmt.Fprintf(os.Stderr, "pig-roam start: %v\n", err)
				return 1
			}
			childArgs := []string{"_supervisor", dataDir, "server", "--dir", dataDir}
			if isolatedRoot != "" {
				childArgs = append(childArgs, "--isolated-root", isolatedRoot)
			}
			if *cwd != "" && *cwd != "." {
				childArgs = append(childArgs, "--cwd", *cwd)
			}
			if hasPort {
				childArgs = append(childArgs, "--port", strconv.Itoa(explicitPort))
			}
			cmd := exec.Command(exe, childArgs...)
			base.ConfigureDetachedSupervisor(cmd)
			if err := cmd.Start(); err != nil {
				fmt.Fprintf(os.Stderr, "pig-roam start: spawn supervisor: %v\n", err)
				return 1
			}
			spawned = cmd
		}
	}

	running, err := waitUntilRunning(dataDir, spawned)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}

	openingSuffix := fetchOpeningLink(dataDir)
	fmt.Printf("pig-roam on %s, port %d%s\n", dataDir, running.Port, openingSuffix)
	return 0
}

// RunRestart stops the Pi (respecting --wait) then starts it in the background (apps/p4/src/bin.ts:126).
func RunRestart(args []string) int {
	fs := flag.NewFlagSet("restart", flag.ContinueOnError)
	var target targetFlags
	bindTargetFlags(fs, &target)
	portStr := fs.String("port", "", "listen port on 127.0.0.1 (0: ephemeral)")
	waitStr := fs.String("wait", "", "graceful stop deadline in seconds (min 1, default 10)")
	cwd := fs.String("cwd", ".", "workspace directory")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "pig-roam restart: unexpected arguments: %v\n", fs.Args())
		return 2
	}
	if _, _, err := target.resolve(); err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam restart: %v\n", err)
		return 2
	}
	if _, _, err := parsePortFlag(*portStr); err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam restart: %v\n", err)
		return 2
	}
	if _, err := parseWaitFlag(*waitStr); err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam restart: %v\n", err)
		return 2
	}

	stopArgs := targetArgs(target)
	if *waitStr != "" {
		stopArgs = append(stopArgs, "--wait", *waitStr)
	}
	if code := RunStop(stopArgs); code != 0 {
		return code
	}

	startArgs := targetArgs(target)
	if *portStr != "" {
		startArgs = append(startArgs, "--port", *portStr)
	}
	if *cwd != "" && *cwd != "." {
		startArgs = append(startArgs, "--cwd", *cwd)
	}
	return RunStart(startArgs)
}

func targetArgs(t targetFlags) []string {
	var out []string
	if t.pi != "" {
		out = append(out, "--pi", t.pi)
	} else if t.name != "" {
		out = append(out, "--pi", t.name)
	}
	if t.dir != "" {
		out = append(out, "--dir", t.dir)
	} else if t.dataDir != "" {
		out = append(out, "--dir", t.dataDir)
	}
	return out
}

// RunApply dispatches the `apply` command over server.sock (falling back to HTTP
// /api/plugins/apply if the instance is a legacy PiG Roam instance without server.sock)
// (apps/p4/src/bin.ts:335).
func RunApply(args []string) int {
	fs := flag.NewFlagSet("apply", flag.ContinueOnError)
	var target targetFlags
	bindTargetFlags(fs, &target)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "pig-roam apply: unexpected arguments: %v\n", fs.Args())
		return 2
	}
	piName, rawDataDir, err := target.resolve()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam apply: %v\n", err)
		return 2
	}

	dataDir, err := base.ExistingDataDir(rawDataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if dataDir != "" {
		reply, err := base.AskServer(dataDir, base.ServerRequest{Kind: "command", Name: "apply"}, applyTimeout)
		if err != nil {
			fmt.Fprintf(os.Stderr, "pig-roam: no apply on %s: %v\n", dataDir, err)
			return 1
		}
		if reply.Kind == base.ReplyAnswered && reply.Answer.Kind == "answer" {
			raw, _ := json.Marshal(reply.Answer.Value)
			var applied base.ApplyAnswer
			if json.Unmarshal(raw, &applied) == nil {
				for _, line := range applied.Lines {
					fmt.Println(line)
				}
				if applied.Stopped != nil {
					fmt.Fprintf(os.Stderr, "pig-roam: the apply stopped at its %s step\n", applied.Stopped.Step)
					return 1
				}
				fmt.Println("applied")
				return 0
			}
		}
		if reply.Kind != base.ReplyNone {
			fmt.Fprintf(os.Stderr, "pig-roam: no apply on %s: %s\n", dataDir, describeServerReply(reply))
			return 1
		}
	}

	// Legacy HTTP fallback via instance.json.
	meta, err := runtime.ReadInstance(piName, rawDataDir, "")
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam: no apply on %s: nobody holds its socket\n", rawDataDir)
		return 1
	}
	if meta.URL == "" {
		fmt.Fprintf(os.Stderr, "pig-roam apply: instance %q has no URL recorded\n", meta.Name)
		return 1
	}

	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Post(strings.TrimRight(meta.URL, "/")+"/api/plugins/apply", "application/json", nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam apply: failed to reach %s: %v\n", meta.URL, err)
		return 1
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	var result runtime.ApplyResult
	if err := json.Unmarshal(body, &result); err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam apply: unexpected response (HTTP %d): %s\n", resp.StatusCode, strings.TrimSpace(string(body)))
		return 1
	}
	if result.OK {
		fmt.Println("applied")
		return 0
	}
	fmt.Fprintf(os.Stderr, "pig-roam apply [%s]: FAILED (%s)\n", meta.Name, result.Error)
	return 1
}

// RunStatus reports whether the Pi server is running, starting, not answering, or stopped
// by querying server.sock and supervisor.sock (apps/p4/src/bin.ts:312).
func RunStatus(args []string) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	var target targetFlags
	bindTargetFlags(fs, &target)
	asJSON := fs.Bool("json", false, "output raw JSON status")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "pig-roam status: unexpected arguments: %v\n", fs.Args())
		return 2
	}
	_, rawDataDir, err := target.resolve()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam status: %v\n", err)
		return 2
	}

	dataDir, err := base.ExistingDataDir(rawDataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	shownDir := dataDir
	if shownDir == "" {
		shownDir = rawDataDir
	}

	var srvReply base.Reply[base.ServerAnswer]
	if dataDir != "" {
		srvReply, err = askServerStatus(dataDir, base.AskTimeout)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
	} else {
		srvReply = base.Reply[base.ServerAnswer]{Kind: base.ReplyNone}
	}

	if srvReply.Kind != base.ReplyAnswered || srvReply.Answer.Kind != "running" {
		state := stateOf(dataDir, srvReply)
		if *asJSON {
			b, _ := json.Marshal(map[string]any{"state": state, "dataDir": shownDir})
			fmt.Println(string(b))
			return 1
		}
		label := state
		if label == "stopped" {
			label = "not running"
		}
		fmt.Printf("%s\n  data directory  %s\n", label, shownDir)
		return 1
	}

	supReply, _ := askSupervisorStatus(dataDir, base.AskTimeout)
	if *asJSON {
		out := map[string]any{
			"state":     "running",
			"dataDir":   shownDir,
			"port":      srvReply.Answer.Port,
			"pid":       srvReply.Answer.PID,
			"workers":   srvReply.Answer.Workers,
			"version":   srvReply.Answer.Version,
			"startedAt": srvReply.Answer.StartedAt,
		}
		if supReply.Kind == base.ReplyAnswered && supReply.Answer.Kind == "supervising" {
			out["supervisor"] = supReply.Answer.PID
		}
		b, _ := json.Marshal(out)
		fmt.Println(string(b))
		return 0
	}

	workersText := "none"
	if len(srvReply.Answer.Workers) > 0 {
		parts := make([]string, len(srvReply.Answer.Workers))
		for i, w := range srvReply.Answer.Workers {
			parts[i] = strconv.Itoa(w)
		}
		workersText = strings.Join(parts, " ")
	}
	startedISO := time.UnixMilli(int64(srvReply.Answer.StartedAt)).UTC().Format(time.RFC3339Nano)

	fmt.Println("running")
	fmt.Printf("  %-16s%s\n", "data directory", shownDir)
	fmt.Printf("  %-16s%d\n", "port", srvReply.Answer.Port)
	fmt.Printf("  %-16s%d\n", "pid", srvReply.Answer.PID)
	if supReply.Kind == base.ReplyAnswered && supReply.Answer.Kind == "supervising" {
		fmt.Printf("  %-16s%d\n", "supervisor", supReply.Answer.PID)
	}
	fmt.Printf("  %-16s%s\n", "workers", workersText)
	fmt.Printf("  %-16s%s\n", "version", srvReply.Answer.Version)
	fmt.Printf("  %-16s%s\n", "started", startedISO)
	return 0
}

// RunList lists all named Pis under PisRoot ($PIG_ROAM_HOME or ~/.pig-roam/) that have started at least once
// (apps/p4/src/bin.ts:349).
func RunList(args []string) int {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "pig-roam list: unexpected arguments: %v\n", fs.Args())
		return 2
	}

	entries, err := base.Pis()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam list: %v\n", err)
		return 1
	}

	var rows [][4]string
	for _, pi := range entries {
		row, ok := listRowOf(pi.Name, pi.DataDir)
		if ok {
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		fmt.Printf("no PiG Roam yet: `pig-roam` starts the default one (%s)\n", base.DefaultPi)
		return 0
	}

	var w0, w1, w2 int
	for _, r := range rows {
		if len(r[0]) > w0 {
			w0 = len(r[0])
		}
		if len(r[1]) > w1 {
			w1 = len(r[1])
		}
		if len(r[2]) > w2 {
			w2 = len(r[2])
		}
	}
	for _, r := range rows {
		fmt.Printf("%-*s  %-*s  %-*s  %s\n", w0, r[0], w1, r[1], w2, r[2], r[3])
	}
	return 0
}

func hasStartedMarker(dataDir string) bool {
	for _, dir := range []string{"chord", "server"} {
		if info, err := os.Stat(filepath.Join(dataDir, dir)); err == nil && info.IsDir() {
			return true
		}
	}
	return false
}

func listRowOf(name, path string) ([4]string, bool) {
	dataDir, err := base.ExistingDataDir(path)
	if err != nil {
		return [4]string{name, "unknown", "-", err.Error()}, true
	}
	if dataDir == "" {
		return [4]string{}, false
	}
	srvReply, err := askServerStatus(dataDir, base.AskTimeout)
	if err != nil {
		return [4]string{name, "unknown", "-", err.Error()}, true
	}
	state := stateOf(dataDir, srvReply)
	if srvReply.Kind == base.ReplyAnswered && srvReply.Answer.Kind == "running" {
		return [4]string{name, state, strconv.Itoa(srvReply.Answer.Port), dataDir}, true
	}

	if state == "stopped" && !hasStartedMarker(dataDir) {
		if _, err := os.Stat(filepath.Join(dataDir, "port.json")); errors.Is(err, os.ErrNotExist) {
			return [4]string{}, false
		} else if err != nil {
			return [4]string{name, "unknown", "-", err.Error()}, true
		}
	}

	cfg, err := base.ReadConfig(dataDir)
	if err != nil {
		return [4]string{name, "unknown", "-", err.Error()}, true
	}
	if cfg != nil && cfg.Port != nil {
		return [4]string{name, state, strconv.Itoa(*cfg.Port), dataDir}, true
	}
	undeclaredPort, _, err := base.UndeclaredPort(dataDir)
	if err != nil {
		return [4]string{name, "unknown", "-", err.Error()}, true
	}
	portText := "-"
	if undeclaredPort > 0 {
		portText = strconv.Itoa(undeclaredPort)
	}
	return [4]string{name, state, portText, dataDir}, true
}

// RunStop stops the server and its supervisor with a single shared --wait deadline
// (default 10s, min 1s). On timeout, re-queries live PIDs and sends SIGKILL to the
// server PID, each worker process group (-worker), then the supervisor process group
// (-supervisor) (apps/p4/src/bin.ts:238).
func RunStop(args []string) int {
	fs := flag.NewFlagSet("stop", flag.ContinueOnError)
	var target targetFlags
	bindTargetFlags(fs, &target)
	waitStr := fs.String("wait", "", "graceful shutdown deadline in seconds before kill (min 1, default 10)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "pig-roam stop: unexpected arguments: %v\n", fs.Args())
		return 2
	}
	_, rawDataDir, err := target.resolve()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam stop: %v\n", err)
		return 2
	}
	waitDur, err := parseWaitFlag(*waitStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam stop: %v\n", err)
		return 2
	}

	dataDir, err := base.ExistingDataDir(rawDataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if dataDir == "" {
		fmt.Println("not running")
		return 0
	}

	deadline := time.Now().Add(waitDur)
	srvReply, err := askServerStatus(dataDir, untilDeadline(deadline))
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	supReply, err := askSupervisorStatus(dataDir, untilDeadline(deadline))
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if srvReply.Kind == base.ReplyNone && supReply.Kind == base.ReplyNone {
		fmt.Println("not running")
		return 0
	}

	if supReply.Kind == base.ReplyAnswered && supReply.Answer.Kind == "supervising" {
		_, _ = base.AskSupervisor(dataDir, base.SupervisorRequest{Kind: "stop"}, untilDeadline(deadline))
	} else if srvReply.Kind != base.ReplySilent {
		askServerStop(dataDir, deadline)
	}

	if waitUntilGone(dataDir, deadline) {
		fmt.Println("stopped")
		return 0
	}

	if err := killHolders(dataDir); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if !waitUntilGone(dataDir, time.Now().Add(stopTimeout)) {
		fmt.Fprintf(os.Stderr, "pig-roam: the server on %s did not stop\n", dataDir)
		return 1
	}
	fmt.Println("killed")
	return 0
}

func askServerStop(dataDir string, deadline time.Time) {
	for {
		reply, err := base.AskServer(dataDir, base.ServerRequest{Kind: "command", Name: "stop"}, untilDeadline(deadline))
		if err != nil {
			return
		}
		if reply.Kind != base.ReplyAnswered || reply.Answer.Kind != "starting" || !time.Now().Before(deadline) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func killHolders(dataDir string) error {
	srvReply, err := askServerStatus(dataDir, base.AskTimeout)
	if err != nil {
		return err
	}
	if srvReply.Kind == base.ReplyAnswered && (srvReply.Answer.Kind == "running" || srvReply.Answer.Kind == "starting") {
		_ = base.SignalKillProcess(srvReply.Answer.PID, false)
		for _, w := range srvReply.Answer.Workers {
			_ = base.SignalKillProcess(w, true)
		}
	}
	supReply, err := askSupervisorStatus(dataDir, base.AskTimeout)
	if err != nil {
		return err
	}
	if supReply.Kind == base.ReplyAnswered && supReply.Answer.Kind == "supervising" {
		_ = base.SignalKillProcess(supReply.Answer.PID, true)
	}
	if supReply.Kind == base.ReplySilent || (srvReply.Kind == base.ReplySilent && supReply.Kind != base.ReplyAnswered) {
		who := "server"
		if supReply.Kind == base.ReplySilent {
			who = "supervisor"
		}
		return fmt.Errorf("pig-roam: the %s on %s does not answer, and nothing names its process; it was not stopped", who, dataDir)
	}
	return nil
}

func waitUntilGone(dataDir string, deadline time.Time) bool {
	for {
		srv, err1 := askServerStatus(dataDir, untilDeadline(deadline))
		if err1 == nil && srv.Kind == base.ReplyNone {
			sup, err2 := askSupervisorStatus(dataDir, untilDeadline(deadline))
			if err2 == nil && sup.Kind == base.ReplyNone {
				return true
			}
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// RunOwnerLink asks the running server over server.sock for a fresh single-use owner link.
func RunOwnerLink(args []string) int {
	fs := flag.NewFlagSet("owner-link", flag.ContinueOnError)
	var target targetFlags
	bindTargetFlags(fs, &target)
	isolatedRootFlag := fs.String("isolated-root", "", "root every lookup under PATH (env: PIG_ROAM_ISOLATED_ROOT)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "pig-roam owner-link: unexpected arguments: %v\n", fs.Args())
		return 2
	}
	isolatedRoot := strings.TrimSpace(*isolatedRootFlag)
	if isolatedRoot == "" {
		isolatedRoot = strings.TrimSpace(os.Getenv("PIG_ROAM_ISOLATED_ROOT"))
	}
	piName, rawDataDir, err := target.resolve()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam owner-link: %v\n", err)
		return 2
	}
	if isolatedRoot != "" && strings.TrimSpace(target.dir) == "" && strings.TrimSpace(target.dataDir) == "" {
		rawDataDir = filepath.Join(isolatedRoot, "data", piName)
	}
	dataDir, err := base.ExistingDataDir(rawDataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam owner-link: %v\n", err)
		return 1
	}
	reply, err := base.AskServer(dataDir, base.ServerRequest{Kind: "command", Name: "owner-link"}, base.AskTimeout)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam owner-link: %v\n", err)
		return 1
	}
	if reply.Kind != base.ReplyAnswered || reply.Answer.Kind != "answer" {
		fmt.Fprintf(os.Stderr, "pig-roam owner-link: %s\n", describeServerReply(reply))
		return 1
	}
	link, _ := reply.Answer.Value.(string)
	if strings.TrimSpace(link) == "" {
		fmt.Fprintln(os.Stderr, "pig-roam owner-link: empty link returned")
		return 1
	}
	fmt.Println(link)
	return 0
}
func waitUntilRunning(dataDir string, spawned *exec.Cmd) (base.ServerAnswer, error) {
	exitedCh := make(chan struct{})
	if spawned != nil {
		go func() {
			_ = spawned.Wait()
			close(exitedCh)
		}()
	} else {
		close(exitedCh)
	}

	deadline := time.Now().Add(startTimeout)
	logPath := filepath.Join(dataDir, "logs", "server.log")
	for {
		srv, err := askServerStatus(dataDir, base.AskTimeout)
		if err != nil {
			return base.ServerAnswer{}, err
		}
		if srv.Kind == base.ReplyAnswered && srv.Answer.Kind == "running" {
			return srv.Answer, nil
		}
		select {
		case <-exitedCh:
			if srv.Kind == base.ReplyNone {
				sup, _ := askSupervisorStatus(dataDir, base.AskTimeout)
				if sup.Kind == base.ReplyNone {
					return base.ServerAnswer{}, fmt.Errorf("pig-roam: the server did not start: it exited; see %s", logPath)
				}
			}
		default:
		}
		if time.Now().After(deadline) {
			return base.ServerAnswer{}, fmt.Errorf("pig-roam: the server did not start within %d s; see %s", int(startTimeout.Seconds()), logPath)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func fetchOpeningLink(dataDir string) string {
	reply, err := base.AskServer(dataDir, base.ServerRequest{Kind: "command", Name: "owner-link"}, base.AskTimeout)
	if err != nil {
		return ""
	}
	if reply.Kind == base.ReplyAnswered && reply.Answer.Kind == "answer" {
		if s, ok := reply.Answer.Value.(string); ok && s != "" {
			return ". Open " + s
		}
	}
	return ""
}

func askServerStatus(dataDir string, timeout time.Duration) (base.Reply[base.ServerAnswer], error) {
	reply, err := base.AskServer(dataDir, base.ServerRequest{Kind: "status"}, timeout)
	if err != nil {
		return base.Reply[base.ServerAnswer]{}, err
	}
	if reply.Kind == base.ReplyUnproven {
		return reply, fmt.Errorf("pig-roam: the server could not prove it owns %s", dataDir)
	}
	if reply.Kind == base.ReplyAnswered && reply.Answer.Kind != "starting" && reply.Answer.Kind != "running" {
		return base.Reply[base.ServerAnswer]{}, fmt.Errorf("pig-roam: the server on %s answered its status with %s", dataDir, describeServerReply(reply))
	}
	return reply, nil
}

func askSupervisorStatus(dataDir string, timeout time.Duration) (base.Reply[base.SupervisorAnswer], error) {
	reply, err := base.AskSupervisor(dataDir, base.SupervisorRequest{Kind: "status"}, timeout)
	if err != nil {
		return base.Reply[base.SupervisorAnswer]{}, err
	}
	if reply.Kind == base.ReplyUnproven {
		return reply, fmt.Errorf("pig-roam: the supervisor could not prove it owns %s", dataDir)
	}
	if reply.Kind == base.ReplyAnswered && reply.Answer.Kind != "supervising" {
		return base.Reply[base.SupervisorAnswer]{}, fmt.Errorf("pig-roam: the supervisor on %s answered its status with %s", dataDir, describeSupervisorReply(reply))
	}
	return reply, nil
}

func stateOf(dataDir string, srv base.Reply[base.ServerAnswer]) string {
	if srv.Kind == base.ReplySilent {
		return "not answering"
	}
	if srv.Kind == base.ReplyAnswered {
		return srv.Answer.Kind
	}
	if dataDir == "" {
		return "stopped"
	}
	sup, err := askSupervisorStatus(dataDir, base.AskTimeout)
	if err != nil {
		return "stopped"
	}
	if sup.Kind == base.ReplySilent {
		return "supervisor not answering"
	}
	if sup.Kind == base.ReplyAnswered && sup.Answer.Kind == "supervising" {
		return "starting"
	}
	return "stopped"
}

func untilDeadline(deadline time.Time) time.Duration {
	rem := time.Until(deadline)
	if rem > base.AskTimeout {
		return base.AskTimeout
	}
	if rem < time.Millisecond {
		return time.Millisecond
	}
	return rem
}

func describeServerReply(r base.Reply[base.ServerAnswer]) string {
	switch r.Kind {
	case base.ReplyNone:
		return "nobody holds its socket"
	case base.ReplySilent:
		return "it does not answer"
	case base.ReplyUnproven:
		return "the pipe holder could not prove it owns this instance"
	default:
		b, _ := json.Marshal(r.Answer)
		if len(b) > 200 {
			return string(b[:200])
		}
		return string(b)
	}
}

func describeSupervisorReply(r base.Reply[base.SupervisorAnswer]) string {
	switch r.Kind {
	case base.ReplyNone:
		return "nobody holds its socket"
	case base.ReplySilent:
		return "it does not answer"
	case base.ReplyUnproven:
		return "the pipe holder could not prove it owns this instance"
	default:
		b, _ := json.Marshal(r.Answer)
		if len(b) > 200 {
			return string(b[:200])
		}
		return string(b)
	}
}

func RunHarnesses() int {
	harnesses := fleet.DiscoverHarnesses()
	if len(harnesses) == 0 {
		fmt.Println("No pig* harnesses discovered in ~/.local/bin")
		return 0
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tSIZE\tCAPABILITIES\tBINARY")
	for _, h := range harnesses {
		fmt.Fprintf(w, "%s\t%s\t%.1f MB\t%s\t%s\n",
			h.ID,
			h.Name,
			float64(h.Size)/(1024*1024),
			strings.Join(h.Capabilities, ","),
			h.BinaryPath,
		)
	}
	_ = w.Flush()
	return 0
}

func RunSessions(args []string) int {
	fs := flag.NewFlagSet("sessions", flag.ContinueOnError)
	limit := fs.Int("limit", 40, "maximum sessions to display")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	sessions := fleet.DiscoverSessions(fleet.DiscoverOptions{Limit: *limit})
	if len(sessions) == 0 {
		fmt.Println("No multi-harness sessions discovered.")
		return 0
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "HARNESS\tUPDATED\tPROJECT\tTITLE")
	for _, s := range sessions {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n",
			s.Harness,
			s.UpdatedAt.Local().Format("2006-01-02 15:04"),
			s.Project,
			s.Title,
		)
	}
	_ = w.Flush()
	return 0
}
