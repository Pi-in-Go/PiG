// SPDX-License-Identifier: MIT

package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	chordhost "github.com/Pi-in-Go/PiG/chord/next/host"
)

// GoPluginManifestFile is the optional JSON manifest inside a pure-Go Roam plugin directory.
const GoPluginManifestFile = "pig-roam-plugin.json"

// GoPluginManifest describes a native polyglot Roam plugin declared in pig-roam-plugin.json.
// Supported runtimes include "go", "blood", "rust", "python", and "lisp", communicating
// with PiG Roam over chord/next/link protocol v6 with zero Node.js dependency.
type GoPluginManifest struct {
	Name        string   `json:"name"`
	Version     string   `json:"version,omitempty"`
	Description string   `json:"description,omitempty"`
	Runtime     string   `json:"runtime"`
	Binary      string   `json:"binary,omitempty"`
	Command     string   `json:"command,omitempty"`
	Args        []string `json:"args,omitempty"`
}

// DiscoveredGoPlugin describes one native polyglot plugin discovered on disk.
type DiscoveredGoPlugin struct {
	Name        string
	Dir         string
	Path        string
	Runtime     string
	Version     string
	Description string
	BinaryPath  string
	Args        []string
	// NeedsBuild is true when the plugin is a source plugin (Go: plugin.go + go.mod,
	// Blood: package.blood) that must be compiled into the cache dir before launch.
	NeedsBuild bool
	Error      string
}

// GoPluginStatus reports the live runtime state of one managed pure-Go plugin.
type GoPluginStatus struct {
	Name    string
	Dir     string
	Path    string
	Running bool
	PID     int
	Error   string
}

// GoApplyResult summarizes one GoPluginHost.Apply run.
type GoApplyResult struct {
	Discovered int
	Started    []string
	Stopped    []string
	Failed     map[string]string
}

type managedGoPlugin struct {
	spec   DiscoveredGoPlugin
	digest string
	remote *RemotePlugin
	stderr *syncStderrBuffer
}

type syncStderrBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncStderrBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	// Cap captured stderr tail at 16 KiB per plugin.
	if b.buf.Len() > 16*1024 {
		b.buf.Reset()
	}
	return b.buf.Write(p)
}

func (b *syncStderrBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(b.buf.String())
}

// GoPluginHost discovers, compiles (when source-only), launches, routes, and
// supervises standalone pure-Go PiG Roam plugins over chord/next/link protocol v6
// with zero Node.js dependency.
type GoPluginHost struct {
	userPluginsDir string
	cacheDir       string
	disabled       map[string]bool

	mu        sync.Mutex
	host      chordhost.Host
	route     chordhost.RouteHandle
	plugins   map[string]*managedGoPlugin // keyed by plugin Name
	byDir     map[string]string           // dir name -> plugin Name
	failed    map[string]string           // plugin Name -> error message
	closed    bool
	extraEnv  []string
	hostKind  *contracts.HostKind
	hostReady bool
}

// NewGoPluginHost creates a new GoPluginHost scanning userPluginsDir and caching
// any compiled source plugins under cacheDir.
func NewGoPluginHost(userPluginsDir, cacheDir string) *GoPluginHost {
	return &GoPluginHost{
		userPluginsDir: userPluginsDir,
		cacheDir:       cacheDir,
		plugins:        map[string]*managedGoPlugin{},
		byDir:          map[string]string{},
		failed:         map[string]string{},
	}
}

// ensureHostLocked initializes the pure-Go Chord host and its "go-plugin" route once.
// Caller must NOT hold g.mu because host.Load runs on the host's section loop.
func (g *GoPluginHost) ensureHost(ctx context.Context) (chordhost.Host, error) {
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return nil, errors.New("go plugin host is closed")
	}
	if g.hostReady && g.host != nil {
		h := g.host
		g.mu.Unlock()
		return h, nil
	}
	g.mu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}

	serverKind, err := contracts.NewHostKind("roam-go-host")
	if err != nil {
		return nil, fmt.Errorf("declare go-plugin host kind: %w", err)
	}
	serverAddr := serverKind.Address(nil)

	var created chordhost.Host
	var route chordhost.RouteHandle
	var createErr error
	runUnlocked(func() {
		h, err := chordhost.CreateHost(chordhost.HostOptions{
			Address:   &serverAddr,
			Principal: GoPluginHostPrincipal(),
			OnError:   func(chordhost.HostError) {},
		})
		if err != nil {
			createErr = err
			return
		}
		rh, err := h.Route(GoPluginHostKind(), chordhost.RouteOptions{
			Authorize: func(data.Principal, contracts.Address) (bool, error) {
				return true, nil
			},
			Resolve: func(addr contracts.Address, _ context.Context) (chordhost.ResolvedLink, error) {
				name, _ := addr.Params.Value("name").(string)
				g.mu.Lock()
				mp := g.plugins[name]
				g.mu.Unlock()
				if mp == nil || mp.remote == nil {
					return chordhost.ResolvedLink{}, fmt.Errorf("native plugin %q is not running", name)
				}
				return mp.remote.ResolvedLink(GoPluginPrincipal(name)), nil
			},
		}, context.Background())
		if err != nil {
			_ = h.Close(context.Background())
			createErr = err
			return
		}
		if _, err := h.Load(nil, ctx); err != nil {
			_ = h.Close(context.Background())
			createErr = err
			return
		}
		created = h
		route = rh
	})
	if createErr != nil {
		return nil, createErr
	}

	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		runUnlocked(func() {
			closeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = created.Close(closeCtx)
		})
		return nil, errors.New("go plugin host is closed")
	}
	if g.hostReady && g.host != nil {
		existing := g.host
		g.mu.Unlock()
		runUnlocked(func() {
			closeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = created.Close(closeCtx)
		})
		return existing, nil
	}
	g.host = created
	g.route = route
	g.hostKind = serverKind
	g.hostReady = true
	g.mu.Unlock()
	return created, nil
}

// Host returns the pure-Go Chord host routed to all running Go plugins (may be nil before StartAll/Apply).
func (g *GoPluginHost) Host() chordhost.Host {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.host
}

// Plugin returns the live RemotePlugin for name (matching manifest Name or directory name).
func (g *GoPluginHost) Plugin(name string) (*RemotePlugin, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if mp, ok := g.plugins[name]; ok && mp.remote != nil {
		return mp.remote, true
	}
	if canonical, ok := g.byDir[name]; ok {
		if mp, ok := g.plugins[canonical]; ok && mp.remote != nil {
			return mp.remote, true
		}
	}
	return nil, false
}

// Status returns a snapshot of all managed or failed Go plugins keyed by plugin name.
func (g *GoPluginHost) Status() map[string]GoPluginStatus {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make(map[string]GoPluginStatus, len(g.plugins)+len(g.failed))
	for name, mp := range g.plugins {
		running := false
		pid := 0
		if mp.remote != nil {
			select {
			case <-mp.remote.Exited():
				running = false
			default:
				running = true
				pid = mp.remote.PID()
			}
		}
		st := GoPluginStatus{
			Name:    name,
			Dir:     mp.spec.Dir,
			Path:    mp.spec.Path,
			Running: running,
			PID:     pid,
			Error:   g.failed[name],
		}
		if !running && st.Error == "" && mp.remote != nil {
			if err := mp.remote.ExitErr(); err != nil {
				st.Error = fmt.Sprintf("plugin exited: %v", err)
			}
		}
		out[name] = st
	}
	for name, msg := range g.failed {
		if _, exists := out[name]; !exists {
			out[name] = GoPluginStatus{
				Name:  name,
				Error: msg,
			}
		}
	}
	return out
}

// StartAll discovers and starts all pure-Go plugins in userPluginsDir.
func (g *GoPluginHost) StartAll(ctx context.Context) error {
	res, err := g.Apply(ctx)
	if err != nil {
		return err
	}
	if len(res.Failed) > 0 {
		var msgs []string
		for name, msg := range res.Failed {
			msgs = append(msgs, fmt.Sprintf("%s: %s", name, msg))
		}
		sort.Strings(msgs)
		return errors.New(strings.Join(msgs, "; "))
	}
	return nil
}

// Apply reconciles running Go plugins with what is currently on disk in userPluginsDir:
// compiles source-only plugins, starts newly discovered or modified plugins, and stops removed ones.
func (g *GoPluginHost) Apply(ctx context.Context) (GoApplyResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	res := GoApplyResult{
		Started: []string{},
		Stopped: []string{},
		Failed:  map[string]string{},
	}

	discovered := discoverGoPluginsOnDisk(g.userPluginsDir)
	g.mu.Lock()
	disabled := g.disabled
	g.mu.Unlock()
	if len(disabled) != 0 {
		discovered = slices.DeleteFunc(discovered, func(p DiscoveredGoPlugin) bool { return disabled[p.Name] })
	}
	res.Discovered = len(discovered)

	if len(discovered) > 0 {
		if _, err := g.ensureHost(ctx); err != nil {
			return res, err
		}
	}

	desired := make(map[string]DiscoveredGoPlugin, len(discovered))
	for _, spec := range discovered {
		desired[spec.Name] = spec
	}

	// Stop plugins that were removed from disk.
	var toStop []*managedGoPlugin
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return res, errors.New("go plugin host is closed")
	}
	for name, mp := range g.plugins {
		if _, stillPresent := desired[name]; !stillPresent {
			toStop = append(toStop, mp)
			delete(g.plugins, name)
			delete(g.byDir, mp.spec.Dir)
			delete(g.failed, name)
			res.Stopped = append(res.Stopped, name)
		}
	}
	for name := range g.failed {
		if _, stillPresent := desired[name]; !stillPresent {
			delete(g.failed, name)
		}
	}
	g.mu.Unlock()

	for _, mp := range toStop {
		if mp.remote != nil {
			_ = mp.remote.Close()
		}
	}

	// Start or restart each desired Go plugin.
	for _, spec := range discovered {
		if spec.Error != "" {
			g.setFailed(spec.Name, spec.Error)
			res.Failed[spec.Name] = spec.Error
			continue
		}

		digest := hashPluginDir(spec.Path)
		g.mu.Lock()
		existing := g.plugins[spec.Name]
		g.mu.Unlock()

		// Reuse already-running plugin when its directory digest is unchanged and process is alive.
		if existing != nil && existing.digest == digest && existing.remote != nil {
			select {
			case <-existing.remote.Exited():
				// Process exited; restart below.
			default:
				g.clearFailed(spec.Name)
				continue
			}
		}

		// Close old instance if restarting.
		if existing != nil && existing.remote != nil {
			_ = existing.remote.Close()
		}

		binPath := spec.BinaryPath
		if spec.NeedsBuild {
			built, err := g.compileSourcePlugin(ctx, spec)
			if err != nil {
				msg := err.Error()
				g.setFailed(spec.Name, msg)
				res.Failed[spec.Name] = msg
				continue
			}
			binPath = built
		}

		stderr := &syncStderrBuffer{}
		var env []string
		g.mu.Lock()
		if len(g.extraEnv) > 0 {
			env = append(os.Environ(), g.extraEnv...)
		}
		g.mu.Unlock()

		remote, err := dialPluginProcess(ctx, binPath, spec.Args, dialPluginOptions{
			Dir:       spec.Path,
			Env:       env,
			Stderr:    stderr,
			Principal: GoPluginPrincipal(spec.Name),
		})
		if err != nil {
			msg := fmt.Sprintf("start %s: %v", spec.Name, err)
			if s := stderr.String(); s != "" {
				msg += " (" + s + ")"
			}
			g.setFailed(spec.Name, msg)
			res.Failed[spec.Name] = msg
			continue
		}

		mp := &managedGoPlugin{
			spec:   spec,
			digest: digest,
			remote: remote,
			stderr: stderr,
		}

		g.mu.Lock()
		if g.closed {
			g.mu.Unlock()
			_ = remote.Close()
			return res, errors.New("go plugin host is closed")
		}
		g.plugins[spec.Name] = mp
		g.byDir[spec.Dir] = spec.Name
		delete(g.failed, spec.Name)
		route := g.route
		g.mu.Unlock()

		// Watch for unexpected child exit and record error.
		go func(name string, p *managedGoPlugin) {
			<-p.remote.Exited()
			exitErr := p.remote.ExitErr()
			if exitErr == nil {
				return
			}
			g.mu.Lock()
			defer g.mu.Unlock()
			if g.closed || g.plugins[name] != p {
				return
			}
			msg := fmt.Sprintf("exited: %v", exitErr)
			if s := p.stderr.String(); s != "" {
				msg += " (" + s + ")"
			}
			g.failed[name] = msg
		}(spec.Name, mp)

		// Trigger route retry in case a previous hold failed before this plugin started.
		if route.Retry != nil {
			addr := GoPluginAddress(spec.Name)
			runUnlocked(func() {
				route.Retry(addr)
			})
		}

		res.Started = append(res.Started, spec.Name)
	}

	sort.Strings(res.Started)
	sort.Strings(res.Stopped)
	return res, nil
}

func (g *GoPluginHost) setFailed(name, msg string) {
	g.mu.Lock()
	g.failed[name] = msg
	g.mu.Unlock()
}

func (g *GoPluginHost) clearFailed(name string) {
	g.mu.Lock()
	delete(g.failed, name)
	g.mu.Unlock()
}

func (g *GoPluginHost) compileSourcePlugin(ctx context.Context, spec DiscoveredGoPlugin) (string, error) {
	if g.cacheDir == "" {
		return "", errors.New("plugin cache dir is not configured")
	}
	outDir := filepath.Join(g.cacheDir, spec.Dir)
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return "", fmt.Errorf("create plugin cache dir: %w", err)
	}
	outBin := filepath.Join(outDir, goPluginDefaultBinaryName)

	var cmd *exec.Cmd
	buildLabel := "go build"
	switch strings.ToLower(strings.TrimSpace(spec.Runtime)) {
	case "blood":
		buildLabel = "blood build"
		cmd = exec.CommandContext(ctx, "blood", "build", "-o", outBin)
	default:
		cmd = exec.CommandContext(ctx, "go", "build", "-o", outBin, ".")
	}
	configureGoPluginBuildCmd(cmd)
	cmd.Dir = spec.Path
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(out.String())
		if detail != "" {
			return "", fmt.Errorf("%s %s failed: %w: %s", buildLabel, spec.Name, err, detail)
		}
		return "", fmt.Errorf("%s %s failed: %w", buildLabel, spec.Name, err)
	}
	return outBin, nil
}

// Handler returns an http.Handler that serves embedded WebFS assets of running
// Go plugins under /api/go-plugins/<name>/... over chord/next/link protocol v6.
func (g *GoPluginHost) Handler() http.Handler {
	return http.HandlerFunc(g.ServeHTTP)
}

// ServeHTTP handles requests under /api/go-plugins/<name>/<assetPath>.
func (g *GoPluginHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	const prefix = "/api/go-plugins/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		http.NotFound(w, r)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, prefix)
	if rest == "" {
		http.NotFound(w, r)
		return
	}

	name, assetPath, hasSlash := strings.Cut(rest, "/")
	if name == "" {
		http.NotFound(w, r)
		return
	}
	if !hasSlash {
		// Redirect /api/go-plugins/<name> -> /api/go-plugins/<name>/ so relative asset URLs resolve.
		http.Redirect(w, r, r.URL.Path+"/", http.StatusMovedPermanently)
		return
	}

	g.mu.Lock()
	canonical := name
	mp := g.plugins[name]
	if mp == nil {
		if mapped, ok := g.byDir[name]; ok {
			canonical = mapped
			mp = g.plugins[mapped]
		}
	}
	h := g.host
	g.mu.Unlock()

	if mp == nil || h == nil {
		http.NotFound(w, r)
		return
	}

	reqCopy := r.Clone(r.Context())
	reqCopy.URL.Path = "/" + assetPath
	remotePluginAssetsHandler(h, canonical).ServeHTTP(w, reqCopy)
}

// Close stops all running Go plugin processes cleanly and closes the Go Chord host.
func (g *GoPluginHost) Close(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return nil
	}
	g.closed = true
	running := make([]*managedGoPlugin, 0, len(g.plugins))
	for _, mp := range g.plugins {
		running = append(running, mp)
	}
	g.plugins = map[string]*managedGoPlugin{}
	g.byDir = map[string]string{}
	h := g.host
	g.host = nil
	g.hostReady = false
	g.mu.Unlock()

	var errs []error
	for _, mp := range running {
		if mp.remote != nil {
			if err := mp.remote.Close(); err != nil {
				errs = append(errs, fmt.Errorf("stop go plugin %s: %w", mp.spec.Name, err))
			}
		}
	}
	if h != nil {
		runUnlocked(func() {
			closeCtx := ctx
			if closeCtx.Err() != nil {
				var cancel context.CancelFunc
				closeCtx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
			}
			if err := h.Close(closeCtx); err != nil {
				errs = append(errs, fmt.Errorf("close go plugin chord host: %w", err))
			}
		})
	}
	return errors.Join(errs...)
}

// discoverGoPluginsOnDisk scans userPluginsDir for pure-Go PiG Roam plugins.
//
// A plugin folder is recognized as a Go plugin when it contains any of:
//  1. pig-roam-plugin.json with "runtime": "go" (and optional "binary" / "args")
//  2. an executable pig-roam-plugin (or pig-roam-plugin.exe on Windows)
//  3. both plugin.go and go.mod (source Go plugin compiled into cacheDir on apply)
func discoverGoPluginsOnDisk(userPluginsDir string) []DiscoveredGoPlugin {
	entries, err := os.ReadDir(userPluginsDir)
	if err != nil {
		return nil
	}
	var out []DiscoveredGoPlugin
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		pluginDir := filepath.Join(userPluginsDir, entry.Name())
		if spec, ok := inspectGoPluginDir(pluginDir, entry.Name()); ok {
			out = append(out, spec)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out
}

func isNativePluginRuntime(rt string) bool {
	switch rt {
	case "go", "blood", "rust", "python", "lisp":
		return true
	default:
		return false
	}
}

// inspectGoPluginDir checks whether pluginDir is a native polyglot plugin directory
// ("go", "blood", "rust", "python", "lisp", or manifest with explicit "command").
func inspectGoPluginDir(pluginDir, dirName string) (DiscoveredGoPlugin, bool) {
	manifestPath := filepath.Join(pluginDir, GoPluginManifestFile)
	if raw, err := os.ReadFile(manifestPath); err == nil {
		var m GoPluginManifest
		if parseErr := json.Unmarshal(raw, &m); parseErr != nil {
			return DiscoveredGoPlugin{
				Name:    dirName,
				Dir:     dirName,
				Path:    pluginDir,
				Runtime: "go",
				Error:   fmt.Sprintf("invalid %s: %v", GoPluginManifestFile, parseErr),
			}, true
		}
		rt := strings.ToLower(strings.TrimSpace(m.Runtime))
		cmdStr := strings.TrimSpace(m.Command)
		if isNativePluginRuntime(rt) || (cmdStr != "" && rt != "node" && rt != "js" && rt != "javascript") {
			if rt == "" {
				rt = "native"
			}
			name := strings.TrimSpace(m.Name)
			if name == "" {
				name = dirName
			}
			spec := DiscoveredGoPlugin{
				Name:        name,
				Dir:         dirName,
				Path:        pluginDir,
				Runtime:     rt,
				Version:     strings.TrimSpace(m.Version),
				Description: strings.TrimSpace(m.Description),
				Args:        m.Args,
			}
			if bin := strings.TrimSpace(m.Binary); bin != "" {
				resolved, err := resolvePluginBinary(pluginDir, bin)
				if err != nil {
					spec.Error = err.Error()
				} else {
					spec.BinaryPath = resolved
				}
				return spec, true
			}
			if cmdStr != "" {
				resolved, err := resolvePluginCommand(pluginDir, cmdStr)
				if err != nil {
					spec.Error = err.Error()
				} else {
					spec.BinaryPath = resolved
				}
				return spec, true
			}
			if bin, ok := findDefaultGoPluginBinary(pluginDir); ok {
				spec.BinaryPath = bin
				return spec, true
			}
			if rt == "go" && hasGoPluginSource(pluginDir) {
				spec.NeedsBuild = true
				return spec, true
			}
			if rt == "blood" && hasBloodPluginSource(pluginDir) {
				spec.NeedsBuild = true
				return spec, true
			}
			switch rt {
			case "go":
				spec.Error = fmt.Sprintf("%s declares runtime=go but no binary or plugin.go+go.mod found", GoPluginManifestFile)
			case "blood":
				spec.Error = fmt.Sprintf("%s declares runtime=blood but no binary or package.blood found", GoPluginManifestFile)
			default:
				spec.Error = fmt.Sprintf("%s declares runtime=%s but no binary or command found", GoPluginManifestFile, rt)
			}
			return spec, true
		}
	}

	// Layout 2: executable pig-roam-plugin / pig-roam-plugin.exe without manifest.
	if bin, ok := findDefaultGoPluginBinary(pluginDir); ok {
		return DiscoveredGoPlugin{
			Name:       dirName,
			Dir:        dirName,
			Path:       pluginDir,
			Runtime:    "go",
			BinaryPath: bin,
		}, true
	}

	// Layout 3: source Go plugin (plugin.go + go.mod).
	if hasGoPluginSource(pluginDir) {
		return DiscoveredGoPlugin{
			Name:       dirName,
			Dir:        dirName,
			Path:       pluginDir,
			Runtime:    "go",
			NeedsBuild: true,
		}, true
	}

	// Layout 4: source Blood plugin (package.blood).
	if hasBloodPluginSource(pluginDir) {
		return DiscoveredGoPlugin{
			Name:       dirName,
			Dir:        dirName,
			Path:       pluginDir,
			Runtime:    "blood",
			NeedsBuild: true,
		}, true
	}

	return DiscoveredGoPlugin{}, false
}

func resolvePluginBinary(pluginDir, binary string) (string, error) {
	if filepath.IsAbs(binary) {
		info, err := os.Stat(binary)
		if err != nil || info.IsDir() {
			return "", fmt.Errorf("go plugin binary %q not found", binary)
		}
		return binary, nil
	}
	clean := filepath.Clean(binary)
	if strings.HasPrefix(clean, "..") {
		return "", fmt.Errorf("go plugin binary %q escapes plugin directory", binary)
	}
	full := filepath.Join(pluginDir, clean)
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		return "", fmt.Errorf("go plugin binary %q not found in %s", binary, pluginDir)
	}
	return full, nil
}

func findDefaultGoPluginBinary(pluginDir string) (string, bool) {
	candidates := []string{goPluginDefaultBinaryName}
	if runtime.GOOS == "windows" {
		candidates = append(candidates, "pig-roam-plugin")
	} else {
		candidates = append(candidates, "pig-roam-plugin.exe")
	}
	for _, name := range candidates {
		full := filepath.Join(pluginDir, name)
		info, err := os.Stat(full)
		if err != nil || info.IsDir() {
			continue
		}
		if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
			continue
		}
		return full, true
	}
	return "", false
}

func resolvePluginCommand(pluginDir, command string) (string, error) {
	if filepath.IsAbs(command) || strings.ContainsRune(command, filepath.Separator) || strings.ContainsRune(command, '/') {
		return resolvePluginBinary(pluginDir, command)
	}
	local := filepath.Join(pluginDir, command)
	if info, err := os.Stat(local); err == nil && !info.IsDir() {
		return local, nil
	}
	resolved, err := exec.LookPath(command)
	if err != nil {
		return "", fmt.Errorf("plugin command %q not found on PATH: %w", command, err)
	}
	return resolved, nil
}

func hasGoPluginSource(pluginDir string) bool {
	pInfo, pErr := os.Stat(filepath.Join(pluginDir, "plugin.go"))
	mInfo, mErr := os.Stat(filepath.Join(pluginDir, "go.mod"))
	return pErr == nil && !pInfo.IsDir() && mErr == nil && !mInfo.IsDir()
}

func hasBloodPluginSource(pluginDir string) bool {
	info, err := os.Stat(filepath.Join(pluginDir, "package.blood"))
	return err == nil && !info.IsDir()
}
