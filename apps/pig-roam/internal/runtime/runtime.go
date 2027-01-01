package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/backup"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/fleet"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness/control"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness/environments"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/notes"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/pluginlib"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runner"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/sessions"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	chordhost "github.com/Pi-in-Go/PiG/chord/next/host"
	nextsurfaces "github.com/Pi-in-Go/PiG/chord/next/surfaces"
	chordapp "github.com/Pi-in-Go/PiG/chord/nextnode/app"
	chordhttp "github.com/Pi-in-Go/PiG/chord/nextnode/http"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
	nodesurfaces "github.com/Pi-in-Go/PiG/chord/nextnode/surfaces"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
	durablesqlite "github.com/Pi-in-Go/PiG/durable/storage/sqlite"
	durablenode "github.com/Pi-in-Go/PiG/durable/storage/sqlite/node"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultInstanceName is the default pig-roam instance name under ~/.pig-roam/<name>/.
	DefaultInstanceName = "default"
	// DefaultPluginDir is the seeded built-in plugin directory name.
	DefaultPluginDir = "pig-roam-core"
	// DefaultPluginName is the package name of the seeded built-in plugin.
	DefaultPluginName = "@pig-roam/core"
)

const roamAPIv1MJS = `// PiG Roam Chord App API v1.
export * from "@earendil-works/chord";
import { local, str, unknown } from "@earendil-works/chord";
import { writeSync } from "node:fs";
import { syncBuiltinESMExports } from "node:module";

// A plugin that ends the process ends the others too: say which one it was (exitMark in plugin_host.go).
if (!process[Symbol.for("pig-roam.exit")]) {
	const exit = process.exit;
	process[Symbol.for("pig-roam.exit")] = true;
	process.exit = function (code) {
		const at = {};
		Error.captureStackTrace(at, process.exit);
		const stack = String(at.stack).split("\n").slice(1);
		// The host itself exits when it is told to close.
		if (!/[\\/]host\.mjs/.test(stack[0] ?? "")) {
			try { writeSync(2, "[pig-roam] a plugin called process.exit(" + (code ?? "") + ")\n" + stack.join("\n") + "\n"); } catch {}
		}
		return exit.call(process, code);
	};
	syncBuiltinESMExports();
}

export const AppInfo = local("chord.app.info", {
	version: 2,
	params: {},
	members: { dataDir: str(), name: str(), version: str(), owner: unknown() },
});
`

const defaultRoamCorePackageJSON = `{
  "name": "@pig-roam/core",
  "version": "0.1.0",
  "private": true,
  "type": "module",
  "description": "Default PiG Roam self-hosting Chord plugin"
}
`

const defaultRoamCoreServerTS = `import { constant, defineFacet, local, str } from "@pig-roam/app/v1";

export const RoamStatus = local("pig-roam.core.status", {
	version: 1,
	params: {},
	members: {
		greeting: str(),
		version: str(),
	},
});

export default defineFacet((host) => {
	host.serve(RoamStatus, () => ({
		greeting: constant("PiG Roam Chord runtime active"),
		version: constant("0.1.0"),
	}));
});
`

// Options configures a PiG Roam self-hosting runtime instance.
type Options struct {
	Name         string // Instance name; defaults to "default".
	DataDir      string // Explicit data directory override; otherwise <PIG_ROAM_HOME|~/.pig-roam>/<name>.
	HomeDir      string // Override user home directory (for tests or isolated runs).
	IsolatedRoot string // When non-empty (or PIG_ROAM_ISOLATED_ROOT), roots every lookup under this directory.
	CWD          string // Workspace working directory recorded in instance.json.
	URL          string // Public HTTP URL of the PiG Roam server (can be set later via SetURL).
	// DisableChord skips starting chord/nextnode/app (useful for unit tests that only need durable/instance state).
	DisableChord bool
	// Minimal skips seeding additive PiG Roam extras plugins (also enabled via PIG_ROAM_MINIMAL=1|true).
	Minimal bool
	// Harness supplies model, tool registry, and environment collaborators for native work.
	Harness durableharness.HarnessOptions
	// ExtraFacets are additional Go Chord facets loaded on the server host (wired by plugin owners).
	ExtraFacets []chordhost.HostFacet
	// SessionAccess optionally supplies a live session access check for worker route authorization.
	SessionAccess SessionAccessChecker
	// Version is reported over server.sock status.
	Version string
	// OnStop is invoked when the `stop` server command arrives over server.sock.
	OnStop func()
	// basesWithin shortens the wait for the pages, for tests. Zero waits as long as a start may take.
	basesWithin time.Duration
}

// InstanceMetadata is persisted atomically to <dataDir>/instance.json while running.
type InstanceMetadata struct {
	Name           string     `json:"name"`
	PID            int        `json:"pid"`
	URL            string     `json:"url"`
	ChordURL       string     `json:"chordUrl,omitempty"`
	OwnerLink      string     `json:"ownerLink,omitempty"`
	DataDir        string     `json:"dataDir"`
	PluginsDir     string     `json:"pluginsDir"`
	CWD            string     `json:"cwd"`
	StartedAt      time.Time  `json:"startedAt"`
	ApplyCount     int        `json:"applyCount"`
	LastApplyAt    *time.Time `json:"lastApplyAt,omitempty"`
	LastApplyError string     `json:"lastApplyError,omitempty"`
}

// PluginInfo describes one discovered built-in or user plugin.
type PluginInfo struct {
	Name         string             `json:"name"`
	Dir          string             `json:"dir"`
	Path         string             `json:"path"`
	Source       string             `json:"source"`            // "builtin" | "user"
	Runtime      string             `json:"runtime,omitempty"` // "go" for pure-Go plugins
	Dirty        bool               `json:"dirty"`
	Status       string             `json:"status"` // "clean" | "dirty" | "error"
	Harness      *fleet.HarnessDecl `json:"harness,omitempty"`
	HarnessError string             `json:"harnessError,omitempty"`
	Error        string             `json:"error,omitempty"`
}

// WebScriptEntry describes one compiled browser plugin script/stylesheet.
type WebScriptEntry struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
	URL    string `json:"url"`
	CSS    string `json:"css,omitempty"`
}

// WebScriptsSnapshot is the live published web script set from Chord's WebScripts contract.
type WebScriptsSnapshot struct {
	Base     string           `json:"base"`
	Combined string           `json:"combined"`
	Plugins  []WebScriptEntry `json:"plugins"`
}

// RuntimeStatus is the JSON response for GET /api/runtime.
type RuntimeStatus struct {
	Name              string              `json:"name"`
	PID               int                 `json:"pid"`
	URL               string              `json:"url"`
	CWD               string              `json:"cwd,omitempty"`
	DataDir           string              `json:"dataDir"`
	PluginsDir        string              `json:"pluginsDir"`
	BuiltinPluginsDir string              `json:"builtinPluginsDir"`
	ChordActive       bool                `json:"chordActive"`
	ChordURL          string              `json:"chordUrl"`
	OwnerLink         string              `json:"ownerLink"`
	ChordError        string              `json:"chordError"`
	WebBase           string              `json:"webBase,omitempty"`
	WebScripts        *WebScriptsSnapshot `json:"webScripts,omitempty"`
	Workers           *WorkerStatus       `json:"workers,omitempty"`
	DurableActive     bool                `json:"durableActive"`
	DurablePath       string              `json:"durablePath"`
	DurableSessions   int                 `json:"durableSessions"`
	DurableError      string              `json:"durableError"`
	Plugins           []PluginInfo        `json:"plugins"`
	DirtyPlugins      []string            `json:"dirtyPlugins"`
	ApplyCount        int                 `json:"applyCount"`
	LastApplyAt       *time.Time          `json:"lastApplyAt"`
	LastApplyError    string              `json:"lastApplyError"`
	StartedAt         time.Time           `json:"startedAt"`
}

// PluginsStatus is the JSON response for GET /api/plugins.
type PluginsStatus struct {
	PluginsDir        string       `json:"pluginsDir"`
	BuiltinPluginsDir string       `json:"builtinPluginsDir"`
	ChordActive       bool         `json:"chordActive"`
	Plugins           []PluginInfo `json:"plugins"`
	DirtyPlugins      []string     `json:"dirtyPlugins"`
	ApplyCount        int          `json:"applyCount"`
	LastApplyAt       *time.Time   `json:"lastApplyAt"`
	LastApplyError    string       `json:"lastApplyError"`
}

// ApplyResult is the JSON response for POST /api/plugins/apply.
type ApplyResult struct {
	OK              bool                `json:"ok"`
	ApplyCount      int                 `json:"applyCount"`
	AppliedAt       time.Time           `json:"appliedAt"`
	DurationMs      int64               `json:"durationMs"`
	ChordActive     bool                `json:"chordActive"`
	ReloadedPlugins []string            `json:"reloadedPlugins"`
	DirtyPlugins    []string            `json:"dirtyPlugins"`
	Steps           []string            `json:"steps"`
	RolledBack      bool                `json:"rolledBack"`
	WebScripts      *WebScriptsSnapshot `json:"webScripts,omitempty"`
	Error           string              `json:"error"`
	Errors          []string            `json:"errors"`
}

// Runtime manages a live PiG Roam self-hosting instance: Chord plugin runtime,
// Durable SQLite session storage, hot plugin apply/rollback, and instance.json lifecycle.
type Runtime struct {
	mu sync.Mutex

	name              string
	pid               int
	url               string
	cwd               string
	homeDir           string
	isolatedRoot      string
	dataDir           string
	chordDir          string
	builtinPluginsDir string
	userPluginsDir    string
	durablePath       string
	instanceFile      string
	startedAt         time.Time
	chordApp          *chordapp.App
	cancelChord       context.CancelCauseFunc
	chordNode         *plugins.NodeHost // the plugins' process of chordApp, which an apply may take out of it
	goPlugins         *GoPluginHost
	disabledPlugins   map[string]bool
	chordActive       bool
	chordURL          string
	ownerLink         string
	chordError        string
	chordErrors       []string
	startPlugins      func(context.Context) // starts chordApp; nil when plugins are off
	pluginHostError   string                // why the plugins' process ended by itself
	leftOut           map[string]string     // the plugins that ended their process, and why; the plugin app runs without them
	resuming          sync.WaitGroup        // the starts of the plugins without one that ended their process

	durableStorage  *durablesqlite.SqliteStorage
	durableSession  durableharness.Harness
	durableRegistry durableharness.RegistryReader
	factsMu         sync.Mutex
	facts           map[durable.ConversationId]conversationFacts
	durableActive   bool
	durableError    string

	applyCount     int
	lastApplyAt    *time.Time
	lastApplyError string
	failedPlugins  map[string]string

	applyRecords     *base.ApplyRecords
	pluginFailures   *base.PluginFailures
	signInLinks      *base.SignInLinks
	currentWorkers   *base.CurrentWorkers
	serverRuntime    *base.ServerRuntime
	serverSocket     base.HeldSocket
	thingsWorld      *things.World
	thingsRunner     *things.JobRunner
	requestStore     *RequestStore
	localRunner      *runner.LocalRunner
	signInProviders  *signin.ProviderRegistry
	signInOwnerLink  *signin.OwnerLink
	signInCtrl       *signin.SignInsController
	signInsClient    *signin.SignInsClient
	signInApp        func(ctx context.Context) (string, error)
	notesService     *notes.Service
	notesStoreRef    *chordhost.Reference
	backupTargets    *backup.TargetRegistry
	backupService    *backup.Service
	backupStoreRef   *chordhost.Reference
	backupCatchUpRef *chordhost.Reference
	extraFacets      []chordhost.HostFacet
	sessionAccess    SessionAccessChecker
	version          string
	onStop           func()
	listening        chordhttp.ListenAddress
	pluginDigests    map[string]string
	applyMu          sync.Mutex
	projectMu        sync.Mutex
	defaultsMu       sync.Mutex

	minimal bool
	// basesWithin is Options.basesWithin.
	basesWithin time.Duration
	closed      bool
}

// BaseDir resolves the base pig-roam instances directory: $PIG_ROAM_HOME or ~/.pig-roam.
func BaseDir(homeOverride string) (string, error) {
	if home := strings.TrimSpace(homeOverride); home != "" {
		return filepath.Join(home, ".pig-roam"), nil
	}
	return base.PisRoot()
}

// InstanceDir resolves <dataDir> for instance name.
func InstanceDir(name, dataDirOverride, homeOverride string) (string, error) {
	if d := strings.TrimSpace(dataDirOverride); d != "" {
		return filepath.Abs(d)
	}
	name = NormalizeName(name)
	base, err := BaseDir(homeOverride)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, name), nil
}

// NormalizeName returns a safe instance name, defaulting to DefaultInstanceName.
func NormalizeName(name string) string {
	n := strings.TrimSpace(name)
	if n == "" {
		return DefaultInstanceName
	}
	return n
}

// Start opens the instance, starts its plugins and publishes instance.json. A failed start closes the resources it acquired without removing a previous instance's metadata.
func Start(ctx context.Context, opts Options) (*Runtime, error) {
	name := NormalizeName(opts.Name)
	isolatedRoot := strings.TrimSpace(opts.IsolatedRoot)
	if isolatedRoot == "" {
		isolatedRoot = strings.TrimSpace(os.Getenv("PIG_ROAM_ISOLATED_ROOT"))
	}
	if isolatedRoot != "" {
		if abs, err := filepath.Abs(isolatedRoot); err == nil {
			isolatedRoot = filepath.Clean(abs)
		}
		if opts.HomeDir == "" {
			opts.HomeDir = filepath.Join(isolatedRoot, "home")
		}
		if opts.DataDir == "" {
			opts.DataDir = filepath.Join(isolatedRoot, "data", name)
		}
	}
	dataDir, err := InstanceDir(name, opts.DataDir, opts.HomeDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	if realDir, err := filepath.EvalSymlinks(dataDir); err == nil {
		dataDir = realDir
	}
	if err := base.CheckSocketPaths(dataDir); err != nil {
		return nil, err
	}

	cwd := strings.TrimSpace(opts.CWD)
	if cwd == "" {
		if wd, err := os.Getwd(); err == nil {
			cwd = wd
		}
	} else if abs, err := filepath.Abs(cwd); err == nil {
		cwd = abs
	}

	chordDir := filepath.Join(dataDir, "chord")
	builtinDir := filepath.Join(dataDir, "builtin-plugins")
	userPluginsDir := filepath.Join(dataDir, "plugins")
	apiDir := filepath.Join(dataDir, "api")
	durablePath := filepath.Join(dataDir, "durable.sqlite")
	instanceFile := filepath.Join(dataDir, "instance.json")

	for _, dir := range []string{chordDir, builtinDir, userPluginsDir, apiDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create runtime directory %s: %w", dir, err)
		}
	}

	// Ensure Chord's own user plugins path points cleanly to <dataDir>/plugins so
	// users edit ~/.pig-roam/<name>/plugins/ and chord/nextnode/app watches it live.
	chordPluginsLink := filepath.Join(chordDir, "plugins")
	if err := ensureUserPluginsBinding(chordPluginsLink, userPluginsDir); err != nil {
		return nil, fmt.Errorf("bind user plugins dir: %w", err)
	}

	// Seed default built-in @pig-roam/core + all 19 upstream apps/p4 plugins (8 core +
	// 4 platform + 4 workspace + 3 ops) without overwriting existing user edits.
	if err := seedBuiltinPluginIfEmpty(builtinDir); err != nil {
		return nil, fmt.Errorf("seed builtin plugin: %w", err)
	}
	if err := SeedCoreP4Plugins(builtinDir); err != nil {
		return nil, fmt.Errorf("seed core p4 plugins: %w", err)
	}
	if err := SeedPlatformP4Plugins(builtinDir); err != nil {
		return nil, fmt.Errorf("seed platform p4 plugins: %w", err)
	}
	if err := SeedWorkspaceP4Plugins(builtinDir); err != nil {
		return nil, fmt.Errorf("seed workspace p4 plugins: %w", err)
	}
	if err := SeedOpsP4Plugins(builtinDir); err != nil {
		return nil, fmt.Errorf("seed ops p4 plugins: %w", err)
	}
	if err := SeedP4GUIPlugins(builtinDir); err != nil {
		return nil, fmt.Errorf("seed p4 gui plugins: %w", err)
	}
	minimal := opts.Minimal
	if !minimal {
		if v := strings.TrimSpace(os.Getenv("PIG_ROAM_MINIMAL")); v == "1" || strings.EqualFold(v, "true") {
			minimal = true
		}
	}
	if minimal {
		for _, spec := range ExtrasPlugins() {
			_ = os.RemoveAll(filepath.Join(builtinDir, spec.ID))
		}
	} else {
		if err := SeedExtrasPlugins(builtinDir); err != nil {
			return nil, fmt.Errorf("seed extras plugins: %w", err)
		}
	}

	apiModulePath := filepath.Join(apiDir, "v1.mjs")
	if err := os.WriteFile(apiModulePath, []byte(roamAPIv1MJS), 0o644); err != nil {
		return nil, fmt.Errorf("write pig-roam api module: %w", err)
	}

	webFiles, err := ensureWebBaseFiles(dataDir)
	if err != nil {
		return nil, fmt.Errorf("prepare web-base files: %w", err)
	}

	applyRecs, _ := base.OpenApplyRecords(dataDir, nil)
	failures := base.NewPluginFailures()
	signInLinks := base.NewSignInLinks()
	currentWorkers := base.NewCurrentWorkers()

	ver := opts.Version
	if ver == "" {
		ver = "0.3.0"
	}

	rt := &Runtime{
		name:              name,
		pid:               os.Getpid(),
		url:               opts.URL,
		cwd:               cwd,
		homeDir:           strings.TrimSpace(opts.HomeDir),
		isolatedRoot:      isolatedRoot,
		dataDir:           dataDir,
		chordDir:          chordDir,
		builtinPluginsDir: builtinDir,
		userPluginsDir:    userPluginsDir,
		durablePath:       durablePath,
		startedAt:         time.Now().UTC(),
		failedPlugins:     map[string]string{},
		applyRecords:      applyRecs,
		pluginFailures:    failures,
		signInLinks:       signInLinks,
		currentWorkers:    currentWorkers,
		extraFacets:       opts.ExtraFacets,
		sessionAccess:     opts.SessionAccess,
		version:           ver,
		onStop:            opts.OnStop,
		minimal:           minimal,
		basesWithin:       opts.basesWithin,
	}

	rt.initServerRuntime()
	taken, err := base.TakeSocket(base.ServerSocketPath(dataDir), ctx, rt.handleServerSocketRequest)
	if err != nil {
		return nil, fmt.Errorf("take server socket: %w", err)
	}
	if taken.Kind == base.TakeHeld {
		return nil, fmt.Errorf("pig-roam: another server runs on %s", dataDir)
	}
	rt.serverSocket = taken.Socket

	rollback := func(cause error) (*Runtime, error) {
		return nil, errors.Join(cause, rt.Close(context.WithoutCancel(ctx)))
	}
	if err := rt.initThingsWorld(); err != nil {
		return rollback(err)
	}
	// One Harness owns the SQLite session line and recovers persisted work before serving.
	storage, err := durablenode.OpenNodeSqliteStorage(durablePath, durablenode.NodeSqliteStorageOptions{})
	if err != nil {
		return rollback(fmt.Errorf("open durable storage: %w", err))
	}
	rt.durableStorage = storage
	harnessOptions := opts.Harness
	if harnessOptions.Models == nil && harnessOptions.ModelsFunc == nil {
		harnessOptions.Models = ai.CreateModels()
	}
	if harnessOptions.Registry == nil {
		harnessOptions.Registry = durableharness.CreateRegistry()
	}
	h, err := durableharness.OpenHarness(ctx, storage, harnessOptions)
	if err != nil {
		return rollback(fmt.Errorf("open durable harness: %w", err))
	}
	rt.durableSession = h
	rt.durableRegistry = harnessOptions.Registry
	rt.durableActive = true
	h.Resume()

	// 2a. Start pure-Go plugins unconditionally (works even when Node.js is absent or Chord is disabled).
	rt.goPlugins = NewGoPluginHost(userPluginsDir, filepath.Join(dataDir, "go-plugins-cache"))
	if _, err := rt.readPluginSwitches(); err != nil {
		return rollback(err)
	}
	_ = rt.goPlugins.StartAll(ctx)

	// 2b. Boot real chord/nextnode/app server on 127.0.0.1:0.
	if !opts.DisableChord {
		rt.startPlugins = func(ctx context.Context) { rt.startChord(ctx, apiModulePath, webFiles) }
		rt.applyMu.Lock() // a plugin may end the process before the start is over
		rt.startPlugins(ctx)
		rt.applyMu.Unlock()
	} else {
		rt.chordError = "chord disabled by configuration"
	}

	// The socket may already be answering status requests. Publish ownership only after the rename succeeds.
	rt.mu.Lock()
	rt.instanceFile = instanceFile
	err = rt.writeInstanceFileLocked()
	if err != nil {
		rt.instanceFile = ""
	}
	rt.mu.Unlock()
	if err != nil {
		return rollback(fmt.Errorf("write instance.json: %w", err))
	}

	return rt, nil
}

func seedBuiltinPluginIfEmpty(builtinDir string) error {
	entries, err := os.ReadDir(builtinDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			return nil
		}
	}
	pluginDir := filepath.Join(builtinDir, DefaultPluginDir)
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "package.json"), []byte(defaultRoamCorePackageJSON), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "server.ts"), []byte(defaultRoamCoreServerTS), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "web.ts"), []byte(defaultRoamCoreWebTS), 0o644); err != nil {
		return err
	}
	return nil
}

// webHostPackages are the names a plugin's page part imports from the page: PiG Roam's own API, and the names the page
// library answers for Pi Roam's plugins. A page takes both by name, so the file only satisfies the option.
func webHostPackages(apiPath string) plugins.HostPackages {
	packages := plugins.HostPackages{"@pig-roam/app/v1": apiPath, "@pig-roam/app/v1/web": apiPath}
	for _, name := range pluginlib.Imports() {
		packages[name] = apiPath
	}
	return packages
}

// runUnlocked runs fn on a fresh unlocked goroutine so Go coroutines inside
// chord/next/host never run on an OS-thread-locked goroutine (e.g. desktop main thread).
func runUnlocked(fn func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	<-done
}

func (r *Runtime) startChord(ctx context.Context, apiModulePath string, webFiles webBaseFiles) {
	runUnlocked(func() {
		r.startChordUnlocked(ctx, apiModulePath, webFiles)
	})
}

// chordErrorText is one line for a report of the plugin app. A host's report sets only the fields of its kind: printing it
// whole would call the methods of errors that are not there, and the fault that causes, although fmt recovers it, can end a
// Go program on Windows (go.dev/issue/81238).
func chordErrorText(report chordapp.AppError) string {
	parts := []string{string(report.Kind)}
	switch err := report.Error.(type) {
	case chordhost.HostError:
		for _, part := range []string{string(err.Kind), err.Object, err.Member, err.WaitingFor} {
			if part != "" {
				parts = append(parts, part)
			}
		}
		if err.Error != nil {
			parts = append(parts, err.Error.Error())
		} else if err.Failure.Error != nil {
			parts = append(parts, err.Failure.Error.Error())
		}
	case *chordhost.HostError:
		if err != nil {
			for _, part := range []string{string(err.Kind), err.Object, err.Member, err.WaitingFor} {
				if part != "" {
					parts = append(parts, part)
				}
			}
			if err.Error != nil {
				parts = append(parts, err.Error.Error())
			} else if err.Failure.Error != nil {
				parts = append(parts, err.Failure.Error.Error())
			}
		}
	case *data.ChordError:
		if err != nil {
			parts = append(parts, err.Error())
		}
	default:
		parts = append(parts, fmt.Sprint(err))
	}
	return strings.Join(parts, ": ")
}

// noteChordError keeps the newest of the plugin host's reports.
func (r *Runtime) noteChordError(msg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.chordErrors = append(r.chordErrors, msg)
	if len(r.chordErrors) > 32 {
		r.chordErrors = r.chordErrors[len(r.chordErrors)-32:]
	}
}

// startLimit is how long the plugins' app may take to start with its pages, and then to serve what PiG Roam binds to it.
const startLimit = 30 * time.Second

func (r *Runtime) startChordUnlocked(ctx context.Context, apiModulePath string, webFiles webBaseFiles) {
	if ctx == nil {
		ctx = context.Background()
	}
	for _, problem := range adoptPiRoamPlugins(r.userPluginsDir) {
		r.noteChordError("plugins: " + problem)
	}
	root, err := r.selectedRoot(r.builtinPluginsDir, "builtin")
	if err == nil {
		err = r.bindPlugins()
	}
	if err != nil {
		r.mu.Lock()
		r.chordError = "select plugins: " + err.Error()
		r.mu.Unlock()
		return
	}
	appOpts := chordapp.AppOptions{
		Name:    "pig-roam-" + r.name,
		DataDir: r.chordDir,
		Root:    root,
		// Built-in plugins are app-shipped (D26/D210); skip recursive fsnotify watches to avoid Windows startup deadlock while user plugins stay watched.
		RootInstalled: true,
		Listen:        &chordhttp.ListenAddress{Host: "127.0.0.1", Port: 0},
		API: chordapp.AppAPI{
			Name:     "@pig-roam/app",
			Versions: []string{"v1"},
			Modules: plugins.HostPackages{
				"@pig-roam/app/v1":     apiModulePath,
				"@pig-roam/app/v1/web": webFiles.APIPath,
			},
		},
		Kinds: []chordapp.AppKindEntry{
			{Name: "server", Kind: chordapp.AppKind{Platform: model.PlatformNode}},
			{Name: "worker", Kind: chordapp.AppKind{Platform: model.PlatformNode}},
			{Name: "web", Kind: chordapp.AppKind{
				Platform: model.PlatformBrowser,
				Packages: webHostPackages(webFiles.APIPath),
			}},
		},
		Facets:  r.buildCoreFacets(),
		Workers: buildWorkerKinds(apiModulePath, webFiles.APIPath, r.sessionAccess),
		Web: &chordapp.AppWeb{
			Entry:  webFiles.EntryPath,
			Paths:  []string{"/", "/*"},
			Public: true,
			Page: func(req chordhttp.HttpRequest, assets nodesurfaces.PageAssets) (string, error) {
				return renderRoamWebPage(req.Nonce(), assets), nil
			},
		},
		Principal: chordapp.AppPrincipals{
			Server: base.ServerPrincipalValue,
			Owner:  delta.JsonObjectOf("kind", "owner"),
			Worker: func(address contracts.Address) data.Principal {
				sess, _ := address.Params.Value("session").(string)
				return base.WorkerPrincipal(base.SessionId(sess))
			},
		},
		OnError: func(appErr chordapp.AppError) {
			r.noteChordError(chordErrorText(appErr))
		},
	}
	startCtx, cancel := context.WithTimeout(ctx, startLimit)
	defer cancel()

	// Chord binds worker routes to the context it receives. Forward startup cancellation only until the app has started; Close or replacement then owns cancellation.
	life, endLife := context.WithCancelCause(context.WithoutCancel(ctx))
	stopStartup := context.AfterFunc(startCtx, func() { endLife(context.Cause(startCtx)) })
	app, err := chordapp.StartServer(appOpts, life)
	for err != nil {
		name, why := r.endedBy(err)
		if name == "" || startCtx.Err() != nil || !r.leaveOut(name, why) {
			break
		}
		app, err = chordapp.StartServer(appOpts, life)
	}
	if err != nil {
		if staleSock := extractStaleChordLockPath(err.Error()); staleSock != "" {
			if rmErr := os.Remove(staleSock); rmErr == nil {
				app, err = chordapp.StartServer(appOpts, life)
			}
		}
	}
	stopStartup()
	if err == nil && startCtx.Err() != nil {
		err = errors.Join(context.Cause(startCtx), closePluginApp(context.WithoutCancel(ctx), app))
	}
	if err != nil {
		endLife(err)
		r.mu.Lock()
		r.chordActive = false
		r.chordError = err.Error()
		r.mu.Unlock()
		return
	}
	// Wait for bases to finish building (or bounded timeout / cancellation).
	basesCtx, waited := startCtx, context.CancelFunc(func() {})
	if r.basesWithin > 0 {
		basesCtx, waited = context.WithTimeout(startCtx, r.basesWithin)
	}
	defer waited()
	select {
	case <-app.BasesBuilt():
	case <-basesCtx.Done():
	}
	// What follows has time of its own: pages a slow computer builds longer than that must not leave out the sign-in, without
	// which nobody gets in until the next start.
	bindCtx, bound := context.WithTimeout(ctx, startLimit)
	defer bound()

	digests := snapshotPluginDiskDigests(r.builtinPluginsDir, r.userPluginsDir)
	r.mu.Lock()
	r.chordApp, r.chordNode = app, app.Node
	r.cancelChord = endLife
	r.chordActive = true
	r.ownerLink = app.OwnerLink()
	r.chordURL = originFromLink(r.ownerLink)
	r.chordError = ""
	r.pluginHostError = ""
	if len(r.leftOut) > 0 {
		r.lastApplyError = r.leftOutText()
	}
	r.pluginDigests = digests
	r.mu.Unlock()
	go r.watchPluginHost(app, app.Node)
	r.noteBrokenPlugins(bindCtx, app)
	if r.thingsWorld != nil && app.Host != nil {
		sessions.BindWorldHooks(r.thingsWorld, app.Host)
		r.bindNotesStore(bindCtx, app.Host)
		r.bindBackupService(bindCtx, app.Host)
		things.NewOneSeeding(r.thingsWorld, nil).All()
		if r.thingsRunner != nil {
			_ = r.thingsRunner.RunPending(bindCtx)
		}
		if r.signInProviders != nil && r.signInOwnerLink != nil {
			if flowRef, err := app.Host.Get(bindCtx, signin.SignInFlow, delta.NewJsonObject(0), chordhost.GetOptions{}); err != nil {
				r.noteChordError("sign-in: " + err.Error())
			} else {
				flowClient := signin.NewFlowClient(flowRef)
				ownerFn := func(_ context.Context) (string, string, error) {
					id := r.thingsWorld.MachineOwner()
					if id == "" {
						return "", "", errors.New("machine owner unavailable")
					}
					info, err := r.thingsWorld.Me(things.PersonCaller(id))
					if err != nil || info == nil {
						return id, "Owner", nil
					}
					return info.Person, info.Name, nil
				}
				var signedIn signin.SignedInName
				if signInsRef, err := app.Host.Get(bindCtx, signin.SignIns, delta.NewJsonObject(0), chordhost.GetOptions{}); err != nil {
					r.noteChordError("sign-in: " + err.Error())
				} else {
					signInsClient := signin.NewSignInsClient(signInsRef)
					r.mu.Lock()
					r.signInsClient = signInsClient
					r.signInApp = func(ctx context.Context) (string, error) {
						return signInApp(ctx, ownerFn, flowClient, signInsClient)
					}
					r.mu.Unlock()
					authResolver := func(ctx context.Context, req chordhttp.HttpRequest) (*base.P4Principal, error) {
						tok := signin.ExtractRequestToken(req.Headers())
						if tok == "" {
							return nil, nil
						}
						return signInsClient.Verify(ctx, tok)
					}
					signedIn = signin.WorldSignedInName(r.thingsWorld, authResolver)

					r.setSignInProvider(signin.NewInviteProvider(
						signin.WorldInviteAdapter{World: r.thingsWorld},
						flowClient,
						signInsClient,
						authResolver,
						signedIn,
					))
				}
				r.setSignInProvider(signin.NewOwnerProvider(r.signInOwnerLink, ownerFn, flowClient, signedIn))
			}
		}
	}

	if r.chordURL != "" {
		waitChordHTTPReady(bindCtx, r.chordURL)
	}
}

// extractStaleChordLockPath parses the socket path from Chord's stale-lock error:
// "lock: <path>/chord-lock-<hex>.sock is a stale lock file (no process holds it); ..."
func extractStaleChordLockPath(errMsg string) string {
	const marker = " is a stale lock file (no process holds it)"
	idx := strings.Index(errMsg, marker)
	if idx <= 0 {
		return ""
	}
	prefix := strings.TrimSpace(errMsg[:idx])
	if colon := strings.LastIndex(prefix, "lock:"); colon >= 0 {
		prefix = strings.TrimSpace(prefix[colon+len("lock:"):])
	}
	if strings.Contains(filepath.Base(prefix), "chord-lock-") && strings.HasSuffix(prefix, ".sock") {
		return prefix
	}
	return ""
}

func waitChordHTTPReady(ctx context.Context, chordURL string) {
	client := &http.Client{Timeout: 500 * time.Millisecond}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, chordURL+"/_chord/web/base", nil)
		if err != nil {
			return
		}
		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusServiceUnavailable {
				return
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func originFromLink(link string) string {
	u, err := url.Parse(link)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// SetListening publishes the bound address to the supervisor and the advertised URL to browsers. A proxy can use a different port or omit it entirely.
func (r *Runtime) SetListening(addr *net.TCPAddr, advertisedURL string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.url = advertisedURL
	r.listening = chordhttp.ListenAddress{Host: addr.IP.String(), Port: addr.Port}
	if r.closed {
		return nil
	}
	return r.writeInstanceFileLocked()
}

// SetOnStop registers the stop callback invoked by server.sock `stop` commands.
func (r *Runtime) SetOnStop(fn func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onStop = fn
}

// HomeDir returns the effective home directory override if configured.
func (r *Runtime) HomeDir() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.homeDir
}

// IsolatedRoot returns the isolation root directory if configured.
func (r *Runtime) IsolatedRoot() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.isolatedRoot
}

// PluginAssetPath resolves a static asset inside a discovered plugin's assets/ directory.
// pluginID matches either the plugin's package.json name or its directory name.
// Returns an error if the plugin is unknown or the path escapes assets/.
func (r *Runtime) PluginAssetPath(pluginID, relAssetPath string) (string, error) {
	pluginID = strings.TrimSpace(pluginID)
	if pluginID == "" {
		return "", errors.New("plugin name is required")
	}
	rel := strings.TrimLeft(strings.ReplaceAll(strings.TrimSpace(relAssetPath), "\\", "/"), "/")
	if rel == "" || strings.ContainsRune(rel, 0) {
		return "", errors.New("asset path is required")
	}
	r.mu.Lock()
	builtinDir := r.builtinPluginsDir
	userDir := r.userPluginsDir
	r.mu.Unlock()

	findInRoot := func(root string) string {
		if strings.TrimSpace(root) == "" {
			return ""
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			return ""
		}
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			dir := filepath.Join(root, e.Name())
			pkgName := readPluginPackageName(dir, e.Name())
			if pkgName == pluginID || e.Name() == pluginID {
				return dir
			}
		}
		return ""
	}
	// User plugins override built-in plugins with the same name.
	pluginDir := findInRoot(userDir)
	if pluginDir == "" {
		pluginDir = findInRoot(builtinDir)
	}
	if pluginDir == "" {
		return "", os.ErrNotExist
	}
	assetsRoot := filepath.Join(pluginDir, "assets")
	absRoot, err := filepath.Abs(assetsRoot)
	if err != nil {
		return "", err
	}
	resolvedRoot := absRoot
	if rr, err := filepath.EvalSymlinks(absRoot); err == nil {
		resolvedRoot = rr
	}
	candidate := filepath.Clean(filepath.Join(absRoot, filepath.FromSlash(rel)))
	resolvedCand, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", err
	}
	relCheck, err := filepath.Rel(resolvedRoot, resolvedCand)
	if err != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", errors.New("asset path escapes plugin assets directory")
	}
	info, err := os.Stat(resolvedCand)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", errors.New("asset path is a directory")
	}
	return resolvedCand, nil
}

// BaseRuntime returns the p4 ServerRuntime struct served via p4.server-runtime.
func (r *Runtime) BaseRuntime() *base.ServerRuntime {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.serverRuntime
}

// ApplyRecords returns the persisted ApplyRecords store for this instance.
func (r *Runtime) ApplyRecords() *base.ApplyRecords {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.applyRecords
}

// PluginFailures returns the per-host PluginFailures tracker for this instance.
func (r *Runtime) PluginFailures() *base.PluginFailures {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pluginFailures
}

// SignInProviders returns the registered sign-in providers registry for /_p4/sign-in/*.
func (r *Runtime) SignInProviders() *signin.ProviderRegistry {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.signInProviders == nil {
		r.signInProviders = signin.NewProviderRegistry()
	}
	return r.signInProviders
}

// SignInController returns the SignInsController serving p4.sign-in.sign-ins (nil if Chord disabled).
func (r *Runtime) SignInController() *signin.SignInsController {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.signInCtrl
}

// SignInsClient returns the local SignInsClient for p4.sign-in.sign-ins (nil if Chord disabled).
func (r *Runtime) SignInsClient() *signin.SignInsClient {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.signInsClient
}

// SignInLinks returns the per-SignInId link/resource revocation registry.
func (r *Runtime) SignInLinks() *base.SignInLinks {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.signInLinks
}

// SignInOwnerLink returns the OwnerLink manager for /_p4/sign-in/owner.
func (r *Runtime) SignInOwnerLink() *signin.OwnerLink {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.signInOwnerLink == nil {
		r.signInOwnerLink = signin.NewOwnerLink(nil)
	}
	return r.signInOwnerLink
}

// machineUser returns the account the server runs as, without the domain Windows puts before it.
func machineUser() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	return accountName(u.Username)
}

// accountName is the user's own name, without the domain Windows puts before it.
func accountName(username string) string {
	return username[strings.LastIndex(username, `\`)+1:]
}

func (r *Runtime) initServerRuntime() {
	username := machineUser()
	hostName, _ := os.Hostname()
	home := strings.TrimSpace(r.homeDir)
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	workRoot := filepath.Join(home, "p4-work")
	marks := base.NewFollowedValue(base.PluginMarks{
		Dirty:   []base.PluginPath{},
		Install: []base.PluginPath{},
		Base:    []string{},
	})
	discovery := base.NewFollowedValue(base.DiscoveryRows{
		Plugins:  []base.PluginRow{},
		Problems: []base.ProblemRow{},
	})
	var lastApply *base.FollowedValue[*base.ApplyRecord]
	if r.applyRecords != nil {
		lastApply = r.applyRecords.Followed
	} else {
		lastApply = base.NewFollowedValue[*base.ApplyRecord](nil)
	}

	exe, _ := os.Executable()
	r.serverRuntime = &base.ServerRuntime{
		DataDir:  r.dataDir,
		WorkRoot: workRoot,
		Machine:  base.MachineInfo{User: username, Hostname: hostName},
		Worker: base.WorkerLaunchConfig{
			Entry:    exe,
			ExecArgv: []string{"_worker"},
		},
		WorkerIdleMs: DefaultWorkerIdleTimeout.Milliseconds(),
		Listening: func() *chordhttp.ListenAddress {
			r.mu.Lock()
			addr := r.listening
			r.mu.Unlock()
			if addr.Port <= 0 {
				return nil
			}
			return &addr
		},
		Apply: func(ctx context.Context) (base.ApplyResult, error) {
			_, err := r.Apply(ctx)
			var rec base.ApplyRecord
			if r.applyRecords != nil {
				if cur := r.applyRecords.Followed.Value(); cur != nil {
					rec = *cur
				}
			}
			return base.ApplyResult{
				RestartNeeded: rec.RestartNeeded,
				Comparison:    rec.Comparison,
				Record:        rec,
			}, err
		},
		Plugins: base.PluginsView{
			Marks:       marks,
			Discovery:   discovery,
			Failures:    r.pluginFailures.Followed,
			LastApply:   lastApply,
			RecordBases: func() {},
		},
		WorkerReported: func(session base.SessionId, report base.WorkerPluginsReport) {
			r.pluginFailures.Worker(session, report)
		},
		CurrentWorker: func(session base.SessionId) (string, bool) {
			return r.currentWorkers.Of(session)
		},
		Stop: func() {
			r.mu.Lock()
			fn := r.onStop
			r.mu.Unlock()
			if fn != nil {
				fn()
			}
		},
		CloseLinks: func(signIn base.SignInId) {
			r.signInLinks.Close(signIn)
		},
	}
}

func (r *Runtime) buildCoreFacets() []chordhost.HostFacet {
	r.mu.Lock()
	if r.localRunner == nil {
		r.localRunner = runner.NewLocalRunner(func() runner.RunnerRuntime {
			rt := r.serverRuntime
			if rt == nil {
				return runner.RunnerRuntime{DataDir: r.dataDir, WorkerIdleMs: DefaultWorkerIdleTimeout.Milliseconds()}
			}
			return runner.RunnerRuntime{
				DataDir:        rt.DataDir,
				Worker:         rt.Worker,
				WorkerIdleMs:   rt.WorkerIdleMs,
				WorkerReported: rt.WorkerReported,
			}
		})
	}
	r.mu.Unlock()
	facets := []chordhost.HostFacet{
		{Name: "p4.server", Facet: base.ServerCoreFacet(r.serverRuntime, nil)},
		{Name: "p4.signed-in", Facet: base.SignedInFacet()},
		{Name: "p4.control.stop", Facet: chordhost.DefineFacet(func(_ chordhost.FacetHost, self chordhost.FacetSelf) error {
			return self.Contribute(base.EraseRegistry(base.ServerCommandsRegistry), control.StopCommand(func() *base.ServerRuntime { return r.serverRuntime }))
		})},
		{Name: "p4.control.apply", Facet: chordhost.DefineFacet(func(_ chordhost.FacetHost, self chordhost.FacetSelf) error {
			return self.Contribute(base.EraseRegistry(base.ServerCommandsRegistry), control.ApplyCommand(func() *base.ServerRuntime { return r.serverRuntime }))
		})},
		{Name: "p4.environments", Facet: environments.ServerFacet(func() string { return r.dataDir })},
		{Name: "p4.runner", Facet: runner.ServerFacet(r.localRunner)},
	}
	if r.thingsWorld != nil {
		facets = append(facets, chordhost.HostFacet{
			Name:  "p4.things",
			Facet: things.ServerFacet(r.thingsWorld, r.thingsRunner),
		})
		facets = append(facets, chordhost.HostFacet{
			Name: "p4.secrets",
			Facet: chordhost.DefineFacet(func(h chordhost.FacetHost, _ chordhost.FacetSelf) error {
				return secrets.ServeServerFacet(h, secrets.ServerFacetOptions{
					DataDir: func() string { return r.dataDir },
					FileVaultID: func() secrets.ThingID {
						return secrets.ThingID(r.thingsWorld.OneThingID("p4.secrets.file-vault"))
					},
				})
			}),
		})
		facets = append(facets, chordhost.HostFacet{
			Name: "p4.providers",
			Facet: chordhost.DefineFacet(func(h chordhost.FacetHost, self chordhost.FacetSelf) error {
				return providers.ServeServerFacet(h, self, providers.ServerFacetOptions{
					World: r.thingsWorld,
				})
			}),
		})
		sessFacets, sessAccess := sessions.ServerSetup(sessions.ServerOptions{
			World: r.thingsWorld,
		})
		if r.sessionAccess == nil {
			r.sessionAccess = sessAccess
		}
		facets = append(facets, sessFacets...)
		backupTargets := backup.NewTargetRegistry()
		localMachineHost := backup.LocalMachineHost(r.dataDir, r.isolatedRoot)
		backupTargets.Register(backup.PluginName, backup.NewFolderTargetType(
			func(_ context.Context, machine string) (*backup.MachineHost, error) {
				if r.thingsWorld != nil {
					if td := r.thingsWorld.OneThingID(sessions.ThisDeviceKindName); td != "" && machine == td {
						return localMachineHost, nil
					}
				}
				return nil, nil
			},
			func(_ context.Context) (backup.DeviceID, error) {
				return backup.ReadOrCreateDeviceID(r.dataDir)
			},
		))
		r.mu.Lock()
		r.backupTargets = backupTargets
		r.mu.Unlock()
		facets = append(facets, chordhost.HostFacet{
			Name: "p4.backup",
			Facet: chordhost.DefineFacet(func(h chordhost.FacetHost, _ chordhost.FacetSelf) error {
				if err := backup.ServeDevice(h, r.dataDir); err != nil {
					return err
				}
				if err := backup.ServeBackupStore(h, backup.StoreOptions{Targets: backupTargets}); err != nil {
					return err
				}
				return backup.ServeCatchUp(h, nil, nil)
			}),
		})
		facets = append(facets, chordhost.HostFacet{
			Name:  "p4.notes",
			Facet: notes.ServerFacet(),
		})
		if r.signInOwnerLink == nil {
			r.signInOwnerLink = signin.NewOwnerLink(nil)
		}
		if r.signInProviders == nil {
			r.signInProviders = signin.NewProviderRegistry()
		}
		facets = append(facets, chordhost.HostFacet{
			Name: "p4.sign-in",
			Facet: chordhost.DefineFacet(func(h chordhost.FacetHost, self chordhost.FacetSelf) error {
				ctrl, err := signin.ServeSignIns(h, signin.SignInsOptions{
					Links: r.signInLinks,
				})
				if err != nil {
					return err
				}
				r.mu.Lock()
				r.signInCtrl = ctrl
				r.mu.Unlock()
				if err := signin.ContributeAuthenticator(self, ctrl); err != nil {
					return err
				}
				if err := signin.ServeFlow(h, signin.WorldFlowStore{World: r.thingsWorld}); err != nil {
					return err
				}
				if err := signin.ServeProvidersRegistry(h); err != nil {
					return err
				}
				return self.Contribute(base.EraseRegistry(base.ServerCommandsRegistry), signin.OwnerServerCommandWithOrigin(r.signInOwnerLink, r.listeningOrigin))
			}),
		})
	}
	facets = append(facets, r.extraFacets...)
	return facets
}

func (r *Runtime) handleServerSocketRequest(req any) (any, error) {
	m, _ := req.(map[string]any)
	kind, _ := m["kind"].(string)
	statusFn := func() map[string]any {
		r.mu.Lock()
		p := r.listening.Port
		ver := r.version
		startedAt := base.EpochMs(r.startedAt.UnixMilli())
		r.mu.Unlock()
		workers := r.workerPIDs()
		if p <= 0 {
			return map[string]any{
				"kind":    "starting",
				"pid":     os.Getpid(),
				"workers": workers,
			}
		}
		return map[string]any{
			"kind":      "running",
			"pid":       os.Getpid(),
			"workers":   workers,
			"port":      p,
			"version":   ver,
			"startedAt": startedAt,
		}
	}
	switch kind {
	case "status":
		return statusFn(), nil
	case "command":
		name, _ := m["name"].(string)
		if name == "" {
			return map[string]any{"kind": "invalid"}, nil
		}
		r.mu.Lock()
		app, starting := r.chordApp, r.instanceFile == ""
		r.mu.Unlock()
		if starting {
			return statusFn(), nil
		}
		if app != nil && app.Host != nil {
			var (
				cmd   base.ServerCommand
				found bool
			)
			runUnlocked(func() {
				regCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				regVal, err := app.Host.Registry(regCtx, base.EraseRegistry(base.ServerCommandsRegistry), chordhost.GetOptions{})
				if err == nil && regVal != nil {
					if cmds, ok := regVal.Value().(map[string]base.ServerCommand); ok {
						cmd, found = cmds[name]
					}
				}
			})
			if found && cmd.Run != nil {
				val, err := cmd.Run(context.Background())
				if err != nil {
					return map[string]any{"kind": "failed", "error": err.Error()}, nil
				}
				return map[string]any{"kind": "answer", "value": val}, nil
			}
		}
		// Built-in base fallback commands when control/sign-in plugins haven't contributed them yet.
		switch name {
		case "stop":
			go func() {
				time.Sleep(10 * time.Millisecond)
				r.mu.Lock()
				fn := r.onStop
				r.mu.Unlock()
				if fn != nil {
					fn()
				}
			}()
			return map[string]any{"kind": "answer", "value": "stopping"}, nil
		case "apply":
			res, _ := r.Apply(context.Background())
			var rec base.ApplyRecord
			if r.applyRecords != nil {
				if cur := r.applyRecords.Followed.Value(); cur != nil {
					rec = *cur
				}
			}
			lines := []string{}
			if len(res.ReloadedPlugins) > 0 {
				lines = append(lines, "reloaded: "+strings.Join(res.ReloadedPlugins, ", "))
			}
			for _, e := range res.Errors {
				lines = append(lines, "error: "+e)
			}
			ans := base.ApplyAnswer{ApplyRecord: rec, Lines: lines}
			return map[string]any{"kind": "answer", "value": ans}, nil
		case "owner-link":
			r.mu.Lock()
			link := r.ownerLink
			r.mu.Unlock()
			if link == "" {
				return map[string]any{"kind": "unknown", "name": name}, nil
			}
			return map[string]any{"kind": "answer", "value": link}, nil
		default:
			return map[string]any{"kind": "unknown", "name": name}, nil
		}
	default:
		return map[string]any{"kind": "invalid"}, nil
	}
}

// Name returns the instance name.
func (r *Runtime) Name() string { return r.name }

// DataDir returns the instance data directory.
func (r *Runtime) DataDir() string { return r.dataDir }

// PluginsDir returns the user plugins directory (<dataDir>/plugins).
func (r *Runtime) PluginsDir() string { return r.userPluginsDir }

// BuiltinPluginsDir returns the built-in plugins directory (<dataDir>/builtin-plugins).
func (r *Runtime) BuiltinPluginsDir() string { return r.builtinPluginsDir }

// Minimal reports whether this runtime was started in upstream-only minimal mode.
func (r *Runtime) Minimal() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.minimal
}

// DurableSession returns the underlying Durable session kernel (nil if Durable failed to open).
func (r *Runtime) DurableSession() durable.Session {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.durableSession
}

// DurableHarness returns the native conversation and task engine.
func (r *Runtime) DurableHarness() durableharness.Harness {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.durableSession
}

// DurableRegistry returns the live Durable extension registry backing DurableHarness.
func (r *Runtime) DurableRegistry() durableharness.RegistryReader {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.durableRegistry
}

// ChordApp returns the underlying Chord App (nil if Chord is inactive).
func (r *Runtime) ChordApp() *chordapp.App {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.chordApp
}

// GoPluginHost returns the pure-Go plugin host managing standalone Go Roam plugins.
func (r *Runtime) GoPluginHost() *GoPluginHost {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.goPlugins
}

// GoPluginHandler returns an http.Handler serving embedded web assets for running
// Go plugins under /api/go-plugins/<name>/.
func (r *Runtime) GoPluginHandler() http.Handler {
	gp := r.GoPluginHost()
	if gp == nil {
		return http.NotFoundHandler()
	}
	return gp.Handler()
}

// ListPlugins returns all discovered built-in, Node, and pure-Go plugins with live status.
func (r *Runtime) ListPlugins() []PluginInfo {
	return r.Status().Plugins
}

// Liveness returns the fields of Status held in memory. Status also scans the plugin folders and counts the stored
// conversations, too much for a call made on every proxied request.
func (r *Runtime) Liveness() RuntimeStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	return RuntimeStatus{
		Name:              r.name,
		PID:               r.pid,
		URL:               r.url,
		CWD:               r.cwd,
		DataDir:           r.dataDir,
		PluginsDir:        r.userPluginsDir,
		BuiltinPluginsDir: r.builtinPluginsDir,
		ChordActive:       r.chordActive,
		ChordURL:          r.chordURL,
		OwnerLink:         r.ownerLink,
		ChordError:        r.chordError,
		DurableActive:     r.durableActive,
		DurablePath:       r.durablePath,
		DurableError:      r.durableError,
		ApplyCount:        r.applyCount,
		LastApplyAt:       cloneTimePtr(r.lastApplyAt),
		LastApplyError:    r.lastApplyError,
		StartedAt:         r.startedAt,
	}
}

// Status returns a snapshot of the runtime's current Chord, Durable, and plugin status.
func (r *Runtime) Status() RuntimeStatus {
	st := r.Liveness()
	r.mu.Lock()
	chordApp := r.chordApp
	durableStorage := r.durableStorage
	failedCopy := maps.Clone(r.failedPlugins)
	r.mu.Unlock()
	dirtySet := map[string]bool{}
	dirtyList := []string{}
	if st.ChordActive && chordApp != nil && chordApp.Plugins.Component != nil {
		marks := chordApp.Plugins.Component.Marks()
		for _, name := range marks.Dirty {
			dirtySet[name] = true
			dirtyList = append(dirtyList, name)
		}
		sort.Strings(dirtyList)
		if chordApp.Web != nil {
			st.WebBase = chordApp.Web.Base()
		}
		st.WebScripts = readWebScriptsSnapshot(chordApp)
	}
	r.mu.Lock()
	goPlugins := r.goPlugins
	r.mu.Unlock()
	if goPlugins != nil {
		if failedCopy == nil {
			failedCopy = map[string]string{}
		}
		for name, gpStatus := range goPlugins.Status() {
			if gpStatus.Error != "" {
				failedCopy[name] = gpStatus.Error
			}
		}
	}
	workerStatus := r.WorkerStatus()
	st.Workers = &workerStatus
	st.DirtyPlugins = dirtyList
	st.Plugins = discoverPluginsOnDisk(r.builtinPluginsDir, r.userPluginsDir, dirtySet, failedCopy)

	if st.DurableActive && durableStorage != nil {
		st.DurableSessions = countDurableConversations(durableStorage)
	}
	return st
}

// Plugins returns the plugin-focused status payload for GET /api/plugins.
func (r *Runtime) Plugins() PluginsStatus {
	st := r.Status()
	return PluginsStatus{
		PluginsDir:        st.PluginsDir,
		BuiltinPluginsDir: st.BuiltinPluginsDir,
		ChordActive:       st.ChordActive,
		Plugins:           st.Plugins,
		DirtyPlugins:      st.DirtyPlugins,
		ApplyCount:        st.ApplyCount,
		LastApplyAt:       st.LastApplyAt,
		LastApplyError:    st.LastApplyError,
	}
}

// PluginHarnesses returns all valid harness declarations discovered from built-in and user plugin manifests.
func (r *Runtime) PluginHarnesses() []fleet.HarnessDecl {
	return discoverPluginHarnesses(r.builtinPluginsDir, r.userPluginsDir)
}

// Apply runs a live Chord hot plugin build + rollout (with automatic per-plugin rollback on failure),
// updates apply metrics, and refreshes instance.json without dropping the HTTP server or active sessions.
func (r *Runtime) Apply(ctx context.Context) (ApplyResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	start := time.Now()

	// Serialize Apply calls so on-disk digest snapshots and rollout updates do not race.
	r.applyMu.Lock()
	defer r.applyMu.Unlock()
	adoptDirErrors := adoptPiRoamPlugins(r.userPluginsDir)
	adoptProblems := append([]string(nil), adoptDirErrors...)
	// A page that goes away does not leave the plugins half started.
	changed, switchErr := r.readPluginSwitches()
	if switchErr != nil {
		return ApplyResult{Error: switchErr.Error()}, switchErr
	}
	restarted := r.restartPluginHost(context.WithoutCancel(ctx), r.takeBack() || changed)
	if !restarted {
		if err := r.bindPlugins(); err != nil {
			return ApplyResult{Error: err.Error()}, err
		}
	}

	r.mu.Lock()
	chordApp := r.chordApp
	goPlugins := r.goPlugins
	chordActive := r.chordActive && !r.closed
	r.mu.Unlock()

	var goRes GoApplyResult
	var goErr error
	if goPlugins != nil {
		goRes, goErr = goPlugins.Apply(ctx)
	}

	res := ApplyResult{
		AppliedAt:       time.Now().UTC(),
		ChordActive:     chordActive,
		ReloadedPlugins: []string{},
		DirtyPlugins:    []string{},
		Steps:           []string{},
		Errors:          append([]string{}, adoptProblems...),
	}

	if !chordActive || chordApp == nil {
		if goRes.Discovered > 0 || len(goRes.Started) > 0 || len(goRes.Stopped) > 0 || len(goRes.Failed) > 0 || goErr != nil {
			res.DurationMs = time.Since(start).Milliseconds()
			res.Steps = append(res.Steps, "go-plugins")
			res.ReloadedPlugins = append(res.ReloadedPlugins, goRes.Started...)
			res.ReloadedPlugins = append(res.ReloadedPlugins, goRes.Stopped...)
			sort.Strings(res.ReloadedPlugins)
			failedMap := make(map[string]string, len(goRes.Failed)+len(adoptDirErrors))
			addAdoptFailures(failedMap, adoptDirErrors)
			var errMsgs []string
			if goErr != nil {
				errMsgs = append(errMsgs, goErr.Error())
			}
			for name, msg := range goRes.Failed {
				formatted := fmt.Sprintf("%s: %s", name, msg)
				failedMap[name] = formatted
				errMsgs = append(errMsgs, formatted)
			}
			sort.Strings(errMsgs)
			res.Errors = append(adoptProblems, errMsgs...)
			r.recordNativeApplyRecord(adoptProblems, goRes, goErr)
			if len(res.Errors) > 0 {
				res.OK = false
				res.Error = strings.Join(res.Errors, "; ")
				returnErr := errors.New(res.Error)
				r.recordApplyOutcomeWithFailures(res, failedMap, returnErr)
				r.mu.Lock()
				res.ApplyCount = r.applyCount
				r.mu.Unlock()
				return res, returnErr
			}
			res.OK = true
			r.recordApplyOutcomeWithFailures(res, failedMap, nil)
			r.mu.Lock()
			res.ApplyCount = r.applyCount
			r.mu.Unlock()
			return res, nil
		}
		res.DurationMs = time.Since(start).Milliseconds()
		inactiveErr := "chord plugin runtime is not active"
		r.mu.Lock()
		if r.chordError != "" {
			inactiveErr += ": " + r.chordError
		}
		r.mu.Unlock()
		failedMap := make(map[string]string, len(adoptDirErrors))
		addAdoptFailures(failedMap, adoptDirErrors)
		res.Errors = append(adoptProblems, inactiveErr)
		res.Error = strings.Join(res.Errors, "; ")
		returnErr := errors.New(res.Error)
		r.recordApplyOutcomeWithFailures(res, failedMap, returnErr)
		r.mu.Lock()
		res.ApplyCount = r.applyCount
		r.mu.Unlock()
		return res, returnErr
	}
	if len(goRes.Started) > 0 || len(goRes.Stopped) > 0 || len(goRes.Failed) > 0 || goErr != nil {
		res.Steps = append(res.Steps, "go-plugins")
	}
	if restarted {
		res.Steps = append(res.Steps, "restart")
	}

	// Scan plugins on disk against the last loaded snapshot so additions, edits, and removals
	// on disk are never silently skipped if the OS filesystem watcher has not delivered events yet.
	curDigests := snapshotPluginDiskDigests(r.builtinPluginsDir, r.userPluginsDir)
	r.mu.Lock()
	prevDigests := r.pluginDigests
	r.mu.Unlock()
	changedOnDisk := diffPluginDigests(prevDigests, curDigests)

	var rollout plugins.RolloutResult
	var err error
	rollout, err = r.rolloutWithin(ctx, chordApp, func(ctx context.Context) (plugins.RolloutResult, error) {
		if len(changedOnDisk) > 0 && chordApp.Plugins.Component != nil {
			marks := chordApp.Plugins.Component.Marks()
			dirtySet := make(map[string]bool, len(marks.Dirty)+len(changedOnDisk))
			for _, name := range marks.Dirty {
				dirtySet[name] = true
			}
			allDirty := append([]string(nil), marks.Dirty...)
			for _, name := range changedOnDisk {
				if !dirtySet[name] {
					dirtySet[name] = true
					allDirty = append(allDirty, name)
				}
			}
			if len(allDirty) > len(marks.Dirty) {
				return applyExplicitPlugins(ctx, chordApp, allDirty)
			}
		}
		applied, err := chordApp.ApplyChanges(ctx)
		return applied.RolloutResult, err
	})
	res.DurationMs = time.Since(start).Milliseconds()
	failedMap := make(map[string]string, len(goRes.Failed)+len(adoptDirErrors))
	addAdoptFailures(failedMap, adoptDirErrors)
	reloadedSet := map[string]bool{}
	var errMsgs []string

	for _, p := range goRes.Started {
		reloadedSet[p] = true
	}
	for _, p := range goRes.Stopped {
		reloadedSet[p] = true
	}
	if goErr != nil {
		errMsgs = append(errMsgs, goErr.Error())
	}
	if len(goRes.Failed) > 0 {
		goFailedNames := make([]string, 0, len(goRes.Failed))
		for name := range goRes.Failed {
			goFailedNames = append(goFailedNames, name)
		}
		sort.Strings(goFailedNames)
		for _, name := range goFailedNames {
			msg := fmt.Sprintf("%s: %s", name, goRes.Failed[name])
			failedMap[name] = msg
			errMsgs = append(errMsgs, msg)
		}
	}

	for _, step := range rollout.Steps {
		res.Steps = append(res.Steps, step.Name)
		for _, h := range step.Hosts {
			switch h.Kind {
			case plugins.RolloutReloaded:
				for _, p := range h.Report.Plugins.Added {
					reloadedSet[p] = true
				}
				for _, p := range h.Report.Plugins.Changed {
					reloadedSet[p] = true
				}
				for _, p := range h.Report.Plugins.Removed {
					reloadedSet[p] = true
				}
				for _, f := range h.Report.Failed {
					msg := fmt.Sprintf("%s: %v", f.Plugin, f.Error)
					failedMap[f.Plugin] = msg
					errMsgs = append(errMsgs, msg)
				}
			case plugins.RolloutFailed:
				if h.Error != nil {
					errMsgs = append(errMsgs, fmt.Sprintf("%s (%s): %v", step.Name, h.Host, h.Error))
				}
			}
		}
	}

	// No host says so of a part it does not load, as when no worker runs.
	if chordApp.Plugins.Component != nil {
		runUnlocked(func() {
			broken := notBuilt(ctx, chordApp)
			for _, name := range changedOnDisk {
				if msg, bad := broken[name]; bad && failedMap[name] == "" {
					failedMap[name] = msg
					errMsgs = append(errMsgs, msg)
				}
			}
		})
	}

	if rollout.Stopped != nil {
		res.RolledBack = true
		msg := fmt.Sprintf("rollout stopped at %s: %v", rollout.Stopped.Step, rollout.Stopped.Error)
		errMsgs = append(errMsgs, msg)
	}
	if err != nil {
		res.RolledBack = true
		errMsgs = append(errMsgs, err.Error())
	}
	if len(failedMap) > 0 {
		res.RolledBack = true
	}
	r.mu.Lock()
	if len(r.leftOut) > 0 { // one ended the process while it started
		errMsgs = append(errMsgs, r.leftOutText())
	}
	r.mu.Unlock()

	for p := range reloadedSet {
		res.ReloadedPlugins = append(res.ReloadedPlugins, p)
	}
	sort.Strings(res.ReloadedPlugins)

	var marks plugins.PluginsState
	runUnlocked(func() {
		if chordApp.Plugins.Component != nil {
			marks = chordApp.Plugins.Component.Marks()
		}
	})
	if len(marks.Dirty) > 0 {
		res.DirtyPlugins = append(res.DirtyPlugins, marks.Dirty...)
		sort.Strings(res.DirtyPlugins)
	}
	res.WebScripts = readWebScriptsSnapshot(chordApp)
	res.Errors = append(adoptProblems, errMsgs...)
	if len(res.Errors) > 0 {
		res.OK = false
		res.Error = strings.Join(res.Errors, "; ")
	} else {
		res.OK = true
	}

	var returnErr error
	if !res.OK {
		returnErr = errors.New(res.Error)
	}
	if r.applyRecords != nil {
		steps := make([]base.ApplyStepRecord, 0, len(rollout.Steps)+1)
		if len(goRes.Started) > 0 || len(goRes.Stopped) > 0 || len(goRes.Failed) > 0 || goErr != nil {
			goHosts := make([]base.AppliedHost, 0, 1)
			if goErr != nil {
				goHosts = append(goHosts, base.AppliedHost{
					Kind:  "failed",
					Host:  "native",
					Lines: base.LinesOf(goErr),
				})
			} else {
				var nativeFailed []base.FailedPlugin
				if len(goRes.Failed) > 0 {
					goFailedNames := make([]string, 0, len(goRes.Failed))
					for name := range goRes.Failed {
						goFailedNames = append(goFailedNames, name)
					}
					sort.Strings(goFailedNames)
					for _, name := range goFailedNames {
						nativeFailed = append(nativeFailed, base.FailedPlugin{
							Plugin: base.PluginPath(name),
							Lines:  base.LinesOf(errors.New(goRes.Failed[name])),
						})
					}
				}
				goHosts = append(goHosts, base.AppliedHost{
					Kind:   "reloaded",
					Host:   "native",
					Failed: nativeFailed,
				})
			}
			steps = append(steps, base.ApplyStepRecord{Name: "go-plugins", Hosts: goHosts})
		}
		for _, step := range rollout.Steps {
			hosts := make([]base.AppliedHost, 0, len(step.Hosts))
			for _, h := range step.Hosts {
				switch h.Kind {
				case plugins.RolloutReloaded:
					hosts = append(hosts, base.AppliedHost{
						Kind:   "reloaded",
						Host:   h.Host,
						Failed: base.FailedPluginsFrom(h.Report.Failed),
					})
				case plugins.RolloutStopped:
					hosts = append(hosts, base.AppliedHost{Kind: "stopped", Host: h.Host})
				case plugins.RolloutFailed:
					hosts = append(hosts, base.AppliedHost{
						Kind:  "failed",
						Host:  h.Host,
						Lines: base.LinesOf(h.Error),
					})
				}
			}
			steps = append(steps, base.ApplyStepRecord{Name: step.Name, Hosts: hosts})
		}
		var stopped *base.ApplyStopped
		if rollout.Stopped != nil {
			stopped = &base.ApplyStopped{
				Step:  rollout.Stopped.Step,
				Lines: base.LinesOf(rollout.Stopped.Error),
			}
		}
		r.applyRecords.Record(base.ApplyRecord{
			Seq:           r.applyRecords.Next(),
			AppliedAt:     base.EpochNow(),
			Steps:         steps,
			Stopped:       stopped,
			RestartNeeded: []string{},
			Comparison:    base.BaseComparison{Kind: "compared"},
		})
	}
	r.keepFailures(failedMap, reloadedSet, changedOnDisk, chordApp)
	r.recordApplyOutcomeWithFailures(res, failedMap, returnErr)
	if returnErr == nil {
		r.mu.Lock()
		r.pluginDigests = curDigests
		r.mu.Unlock()
	}
	r.mu.Lock()
	res.ApplyCount = r.applyCount
	r.mu.Unlock()

	return res, returnErr
}

func addAdoptFailures(failed map[string]string, adoptDirErrors []string) {
	for _, problem := range adoptDirErrors {
		dirName, _, ok := strings.Cut(problem, ": ")
		if ok && dirName != "" && failed[dirName] == "" {
			failed[dirName] = problem
		}
	}
}

func (r *Runtime) recordNativeApplyRecord(adoptProblems []string, goRes GoApplyResult, goErr error) {
	if r.applyRecords == nil {
		return
	}
	steps := make([]base.ApplyStepRecord, 0, 2)
	if len(adoptProblems) > 0 {
		lines := make([]string, 0, len(adoptProblems))
		lines = append(lines, adoptProblems...)
		steps = append(steps, base.ApplyStepRecord{
			Name: "adopt",
			Hosts: []base.AppliedHost{{
				Kind:  "failed",
				Host:  "native",
				Lines: lines,
			}},
		})
	}
	goHosts := make([]base.AppliedHost, 0, 1)
	if goErr != nil {
		goHosts = append(goHosts, base.AppliedHost{
			Kind:  "failed",
			Host:  "native",
			Lines: base.LinesOf(goErr),
		})
	} else {
		var nativeFailed []base.FailedPlugin
		if len(goRes.Failed) > 0 {
			goFailedNames := make([]string, 0, len(goRes.Failed))
			for name := range goRes.Failed {
				goFailedNames = append(goFailedNames, name)
			}
			sort.Strings(goFailedNames)
			for _, name := range goFailedNames {
				nativeFailed = append(nativeFailed, base.FailedPlugin{
					Plugin: base.PluginPath(name),
					Lines:  base.LinesOf(errors.New(goRes.Failed[name])),
				})
			}
		}
		goHosts = append(goHosts, base.AppliedHost{
			Kind:   "reloaded",
			Host:   "native",
			Failed: nativeFailed,
		})
	}
	steps = append(steps, base.ApplyStepRecord{Name: "go-plugins", Hosts: goHosts})
	r.applyRecords.Record(base.ApplyRecord{
		Seq:           r.applyRecords.Next(),
		AppliedAt:     base.EpochNow(),
		Steps:         steps,
		RestartNeeded: []string{},
		Comparison:    base.BaseComparison{Kind: "compared"},
	})
}

func (r *Runtime) recordApplyOutcome(res ApplyResult, err error) {
	r.recordApplyOutcomeWithFailures(res, nil, err)
}

func (r *Runtime) recordApplyOutcomeWithFailures(res ApplyResult, failed map[string]string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.applyCount++
	now := res.AppliedAt
	r.lastApplyAt = &now
	if err != nil {
		r.lastApplyError = err.Error()
	} else {
		r.lastApplyError = ""
	}
	if failed != nil {
		r.failedPlugins = failed
	} else if err == nil {
		r.failedPlugins = map[string]string{}
	}
	if !r.closed {
		_ = r.writeInstanceFileLocked()
	}
}

// Close shuts down Chord, Durable session/storage, and removes instance.json cleanly.
func (r *Runtime) Close(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	chordApp, chordNode, cancelChord := r.chordApp, r.chordNode, r.cancelChord
	goPlugins := r.goPlugins
	r.goPlugins = nil
	notesRef := r.notesStoreRef
	r.notesStoreRef = nil
	bStoreRef := r.backupStoreRef
	r.backupStoreRef = nil
	bCURef := r.backupCatchUpRef
	r.backupCatchUpRef = nil
	durSess := r.durableSession
	durStore := r.durableStorage
	thingsW := r.thingsWorld
	localRun := r.localRunner
	instanceFile := r.instanceFile
	applyRecs := r.applyRecords
	serverSock := r.serverSocket
	r.mu.Unlock()
	var errs []error
	if cancelChord != nil {
		cancelChord(context.Canceled)
	}

	if notesRef != nil || bStoreRef != nil || bCURef != nil {
		runUnlocked(func() {
			if notesRef != nil {
				notesRef.Release()
			}
			if bStoreRef != nil {
				bStoreRef.Release()
			}
			if bCURef != nil {
				bCURef.Release()
			}
		})
	}
	if goPlugins != nil {
		if err := goPlugins.Close(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if chordApp != nil {
		if err := endPlugins(ctx, chordNode, chordApp); err != nil {
			errs = append(errs, err)
		}
		r.dropEndedNodeAtClose(ctx, chordNode, chordApp)
		appCloseCtx := ctx
		if appCloseCtx.Err() != nil {
			var cancel context.CancelFunc
			appCloseCtx, cancel = context.WithTimeout(context.WithoutCancel(appCloseCtx), 5*time.Second)
			defer cancel()
		}
		if err := closePluginApp(appCloseCtx, chordApp); err != nil {
			errs = append(errs, err)
		}
	}
	// A start of the plugins that is under way closes what it started.
	resumed := make(chan struct{})
	go func() {
		r.resuming.Wait()
		close(resumed)
	}()
	select {
	case <-resumed:
	case <-ctx.Done():
	}

	// The conversations are closed properly even when the plugins used up the time.
	if ctx.Err() != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
	}
	if durSess != nil {
		if err := durSess.Close(ctx); err != nil {
			errs = append(errs, fmt.Errorf("close durable session: %w", err))
		}
	}
	if durStore != nil {
		if err := durStore.Close(ctx); err != nil {
			errs = append(errs, fmt.Errorf("close durable storage: %w", err))
		}
	}

	if localRun != nil {
		localRun.Close()
	}
	if thingsW != nil {
		if err := thingsW.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close things world: %w", err))
		}
	}
	if err := r.CloseSecretsVault(ctx); err != nil {
		errs = append(errs, fmt.Errorf("close secrets vault: %w", err))
	}
	if applyRecs != nil {
		applyRecs.Close()
	}

	if instanceFile != "" {
		if err := os.Remove(instanceFile); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, fmt.Errorf("remove instance.json: %w", err))
		}
	}

	// Release server.sock last, after stores and apply records have settled (apps/p4/src/server.ts:6).
	if serverSock != nil {
		if err := serverSock.Release(); err != nil {
			errs = append(errs, fmt.Errorf("release server.sock: %w", err))
		}
	}

	return errors.Join(errs...)
}

func (r *Runtime) writeInstanceFileLocked() error {
	if r.instanceFile == "" {
		return nil
	}
	meta := InstanceMetadata{
		Name:           r.name,
		PID:            r.pid,
		URL:            r.url,
		ChordURL:       r.chordURL,
		OwnerLink:      r.ownerLink,
		DataDir:        r.dataDir,
		PluginsDir:     r.userPluginsDir,
		CWD:            r.cwd,
		StartedAt:      r.startedAt,
		ApplyCount:     r.applyCount,
		LastApplyAt:    cloneTimePtr(r.lastApplyAt),
		LastApplyError: r.lastApplyError,
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := r.instanceFile + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, r.instanceFile)
}

// ReadInstance reads instance.json for a named instance.
func ReadInstance(name, dataDirOverride, homeOverride string) (InstanceMetadata, error) {
	dir, err := InstanceDir(name, dataDirOverride, homeOverride)
	if err != nil {
		return InstanceMetadata{}, err
	}
	return readInstanceFile(filepath.Join(dir, "instance.json"))
}

func readInstanceFile(path string) (InstanceMetadata, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return InstanceMetadata{}, err
	}
	var meta InstanceMetadata
	if err := json.Unmarshal(raw, &meta); err != nil {
		return InstanceMetadata{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return meta, nil
}

// InstanceSummary combines persisted InstanceMetadata with live process liveness.
type InstanceSummary struct {
	InstanceMetadata
	Alive bool `json:"alive"`
}

// ListInstances lists all instances found under ~/.pig-roam/*/instance.json.
func ListInstances(homeOverride string) ([]InstanceSummary, error) {
	base, err := BaseDir(homeOverride)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []InstanceSummary{}, nil
		}
		return nil, err
	}
	out := make([]InstanceSummary, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		meta, err := readInstanceFile(filepath.Join(base, entry.Name(), "instance.json"))
		if err != nil {
			continue
		}
		out = append(out, InstanceSummary{
			InstanceMetadata: meta,
			Alive:            IsProcessAlive(meta.PID),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func discoverPluginsOnDisk(builtinDir, userDir string, dirtySet map[string]bool, failed map[string]string) []PluginInfo {
	out := []PluginInfo{}
	scan := func(root, source string) {
		entries, err := os.ReadDir(root)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			pluginPath := filepath.Join(root, entry.Name())
			name := readPluginPackageName(pluginPath, entry.Name())
			runtimeKind := ""
			goErr := ""
			if source == "user" {
				if goSpec, isGo := inspectGoPluginDir(pluginPath, entry.Name()); isGo {
					runtimeKind = goSpec.Runtime
					if runtimeKind == "" {
						runtimeKind = "go"
					}
					name = goSpec.Name
					goErr = goSpec.Error
				}
			}
			decl, hErr := readPluginHarnessManifest(pluginPath, name)
			isDirty := dirtySet[name]
			errText := failed[name]
			if errText == "" && goErr != "" {
				errText = goErr
			}
			status := "clean"
			if errText != "" {
				status = "error"
			} else if hErr != nil {
				status = "error"
			} else if isDirty {
				status = "dirty"
			}
			info := PluginInfo{
				Name:    name,
				Dir:     entry.Name(),
				Path:    pluginPath,
				Source:  source,
				Runtime: runtimeKind,
				Dirty:   isDirty,
				Status:  status,
				Harness: decl,
				Error:   pluginErrorText(errText),
			}
			if hErr != nil {
				info.HarnessError = hErr.Error()
			}
			out = append(out, info)
		}
	}
	scan(builtinDir, "builtin")
	scan(userDir, "user")
	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func readPluginPackageName(pluginDir, fallback string) string {
	raw, err := os.ReadFile(filepath.Join(pluginDir, "package.json"))
	if err != nil {
		return fallback
	}
	var pkg struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &pkg); err != nil || strings.TrimSpace(pkg.Name) == "" {
		return fallback
	}
	return strings.TrimSpace(pkg.Name)
}

// HarnessManifestFile is the optional harness declaration file inside a plugin directory.
const HarnessManifestFile = "harness.json"

func readPluginHarnessManifest(pluginDir, pluginName string) (*fleet.HarnessDecl, error) {
	manifestPath := filepath.Join(pluginDir, HarnessManifestFile)
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read %s: %w", HarnessManifestFile, err)
	}
	var decl fleet.HarnessDecl
	if err := json.Unmarshal(raw, &decl); err != nil {
		return nil, fmt.Errorf("invalid %s: %w", HarnessManifestFile, err)
	}
	decl.PluginName = pluginName
	if err := decl.Validate(); err != nil {
		return nil, err
	}
	return &decl, nil
}

func discoverPluginHarnesses(builtinDir, userDir string) []fleet.HarnessDecl {
	var out []fleet.HarnessDecl
	scan := func(root string) {
		if strings.TrimSpace(root) == "" {
			return
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			pluginPath := filepath.Join(root, entry.Name())
			name := readPluginPackageName(pluginPath, entry.Name())
			decl, err := readPluginHarnessManifest(pluginPath, name)
			if err == nil && decl != nil {
				out = append(out, *decl)
			}
		}
	}
	scan(builtinDir)
	scan(userDir)
	return out
}

func countDurableConversations(storage *durablesqlite.SqliteStorage) int {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	total := 0
	var cursor durable.Cursor
	for {
		page, err := storage.ScanConversations(ctx, durable.ConversationQuery{}, 200, cursor)
		if err != nil {
			return total
		}
		total += len(page.Items)
		if page.Next == nil || len(page.Items) == 0 {
			break
		}
		cursor = *page.Next
	}
	return total
}

func cloneTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	c := *t
	return &c
}

func readWebScriptsSnapshot(chordApp *chordapp.App) *WebScriptsSnapshot {
	if chordApp == nil || chordApp.Host == nil {
		return nil
	}
	var val delta.JsonValue
	runUnlocked(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		ref, err := chordApp.Host.Get(ctx, nextsurfaces.WebScripts, delta.NewJsonObject(0), chordhost.GetOptions{})
		if err != nil {
			return
		}
		defer ref.Release()
		mem := ref.Member("scripts")
		if mem == nil {
			return
		}
		v, err := mem.Value()
		if err != nil {
			return
		}
		val = v
	})
	if obj, ok := val.(*delta.JsonObject); !ok || obj == nil {
		return nil
	}
	st := nextsurfaces.ScriptsStateOf(val)
	if st.Kind != nextsurfaces.ScriptsStateBuilt {
		return nil
	}
	set := st.Set
	snap := &WebScriptsSnapshot{
		Base:     set.Base,
		Combined: set.Combined,
		Plugins:  make([]WebScriptEntry, 0, len(set.Plugins)),
	}
	for _, entry := range set.Plugins {
		item := WebScriptEntry{
			Name:   entry.Name,
			Digest: entry.Digest,
			URL:    entry.URL,
		}
		if entry.CSS != nil {
			item.CSS = *entry.CSS
		}
		snap.Plugins = append(snap.Plugins, item)
	}
	return snap
}

// applyExplicitPlugins builds and rolls out an explicit list of changed plugin names
// when on-disk additions, edits, or removals have not yet been delivered by the OS filesystem watcher.
// It ships the server, worker, and web kinds into Plugins.current, then runs app.ApplyChanges so
// AppWeb's internal PublishedScripts publishes and serves the updated web bundle and WebScripts set.
func applyExplicitPlugins(ctx context.Context, app *chordapp.App, names []string) (plugins.RolloutResult, error) {
	server, err := app.Plugins.Component.Step("server", app.Node)
	if err != nil {
		return plugins.RolloutResult{}, err
	}
	steps := []plugins.RolloutStep{server}
	if w, ok := app.Workers[SessionHostKind.Kind]; ok && w != nil {
		steps = append(steps, w.Step(SessionHostKind.Kind))
	}
	if app.Web != nil {
		// Include a "web" step so Plugins.Rollout calls ship(sets["web"], "web", built),
		// updating Plugins.current["web"] with the newly built/added/removed web facets.
		// The follow-up app.ApplyChanges(ctx) then invokes AppWeb's internal WebSurface.Step,
		// which publishes and serves that updated Plugins.current["web"] set over HTTP and WebScripts.
		steps = append(steps, plugins.RolloutStep{
			Name:  "web",
			Kinds: []string{"web"},
			Reload: func(_ *plugins.Built, _ map[string][]plugins.PluginScript, _ context.Context) (plugins.StepResult, error) {
				return plugins.StepResult{}, nil
			},
		})
	}
	res, err := app.Plugins.Component.ApplyWith(
		steps,
		ctx,
		func(watcherDirty []string, bctx context.Context) (*plugins.Built, error) {
			seen := make(map[string]bool, len(watcherDirty)+len(names))
			merged := make([]string, 0, len(watcherDirty)+len(names))
			for _, n := range watcherDirty {
				if !seen[n] {
					seen[n] = true
					merged = append(merged, n)
				}
			}
			for _, n := range names {
				if !seen[n] {
					seen[n] = true
					merged = append(merged, n)
				}
			}
			return app.Plugins.Component.Build(merged, bctx)
		},
		nil,
	)
	if err != nil || res.Stopped != nil {
		return res.RolloutResult, err
	}
	if app.Web != nil {
		surfRollout, serr := app.ApplyChanges(ctx)
		if serr != nil {
			return res.RolloutResult, serr
		}
		res.RolloutResult = mergeRolloutSteps(res.RolloutResult, surfRollout.RolloutResult)
	}
	return res.RolloutResult, nil
}

// The publishing pass can revisit the same hosts without changing any plugins. Its empty reports must not erase an earlier change or failure.
func mergeRolloutSteps(a, b plugins.RolloutResult) plugins.RolloutResult {
	a.Stopped = b.Stopped
	for _, step := range b.Steps {
		i := slices.IndexFunc(a.Steps, func(first plugins.RolloutStepResult) bool { return first.Name == step.Name })
		if i == -1 {
			a.Steps = append(a.Steps, step)
			continue
		}
		for _, next := range step.Hosts {
			hosts := a.Steps[i].Hosts
			j := slices.IndexFunc(hosts, func(first plugins.RolloutHost) bool { return first.Host == next.Host })
			if j == -1 || next.Kind != plugins.RolloutReloaded || hosts[j].Kind != plugins.RolloutReloaded {
				a.Steps[i].Hosts = append(hosts, next)
				continue
			}
			report := &hosts[j].Report
			report.Plugins.Added = append(report.Plugins.Added, next.Report.Plugins.Added...)
			report.Plugins.Changed = append(report.Plugins.Changed, next.Report.Plugins.Changed...)
			report.Plugins.Removed = append(report.Plugins.Removed, next.Report.Plugins.Removed...)
			report.Failed = append(report.Failed, next.Report.Failed...)
			report.Objects = append(report.Objects, next.Report.Objects...)
		}
	}
	return a
}

// snapshotPluginDiskDigests computes a deterministic content digest per plugin package
// across builtinDir and userDir so Apply() can detect on-disk edits without waiting on fsnotify.
func snapshotPluginDiskDigests(builtinDir, userDir string) map[string]string {
	out := map[string]string{}
	scanRoot := func(root string) {
		if strings.TrimSpace(root) == "" {
			return
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			return
		}
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" {
				continue
			}
			dir := filepath.Join(root, name)
			info, err := os.Stat(dir)
			if err != nil || !info.IsDir() {
				continue
			}
			pkgPath := filepath.Join(dir, "package.json")
			if _, err := os.Stat(pkgPath); err != nil {
				continue
			}
			pkgName := readPluginPackageName(dir, name)
			out[pkgName] = hashPluginDir(dir)
		}
	}
	scanRoot(builtinDir)
	scanRoot(userDir)
	return out
}

func hashPluginDir(dir string) string {
	var files []string
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			baseName := d.Name()
			if baseName == "node_modules" || baseName == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, rerr := filepath.Rel(dir, path)
		if rerr == nil {
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(files)
	h := sha256.New()
	for _, rel := range files {
		_, _ = h.Write([]byte(rel))
		_, _ = h.Write([]byte{0})
		if raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel))); err == nil {
			_, _ = h.Write(raw)
		}
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func diffPluginDigests(prev, cur map[string]string) []string {
	var changed []string
	for name, digest := range cur {
		if prev == nil || prev[name] != digest {
			changed = append(changed, name)
		}
	}
	for name := range prev {
		if _, ok := cur[name]; !ok {
			changed = append(changed, name)
		}
	}
	sort.Strings(changed)
	return changed
}
