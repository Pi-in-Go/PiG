package testingkit

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/build"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

// Test server, test plugin, and workerScripts helpers
// (apps/p4/src/api/v1/testing/test-server.ts).

const DefaultTestIdleMs int64 = 300

// TestedFacetKind selects server or worker mode for TestPlugin.
type TestedFacetKind string

const (
	TestedServer TestedFacetKind = "server"
	TestedWorker TestedFacetKind = "worker"
)

// TestedFacet configures TestPlugin.
type TestedFacet struct {
	Kind    TestedFacetKind
	Name    string
	Facet   host.Facet
	Session roamapi.SessionID
	IdleMs  int64
	Close   func()
	Stubs   []host.HostFacet
	Server  []host.HostFacet
}

// TestedPluginHost is a running isolated single-facet host returned by TestPlugin.
type TestedPluginHost struct {
	Host    host.Host
	DataDir string
	Home    roamapi.FolderPath
	World   *things.World
	server  host.Host
	ownDir  string
	mu      sync.Mutex
	closed  bool
}

// TestPlugin starts facet in an isolated temporary directory with the base's core
// server or worker facets and optional stand-in server/stubs.
func TestPlugin(facet TestedFacet, ctx context.Context) (*TestedPluginHost, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	own, err := os.MkdirTemp("", "p4-test-plugin-*")
	if err != nil {
		return nil, err
	}
	ownReal, err := model.Realpath(own)
	if err != nil {
		ownReal = own
	}
	dataDir := filepath.Join(ownReal, "data")
	stateDir := filepath.Join(ownReal, "state")
	cacheDir := filepath.Join(ownReal, "cache")
	homeDir := filepath.Join(ownReal, "home")
	for _, d := range []string{dataDir, stateDir, cacheDir, homeDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			_ = os.RemoveAll(ownReal)
			return nil, err
		}
	}

	pluginName := facet.Name
	if pluginName == "" {
		pluginName = "test.plugin"
	}

	if facet.Kind == TestedServer {
		var facets []host.HostFacet
		facets = append(facets, facet.Stubs...)
		if facet.Facet != (host.Facet{}) {
			facets = append(facets, host.HostFacet{Name: pluginName, Facet: facet.Facet})
		}
		// Add ServerRuntime with isolated temp dirs.
		var hRef host.Host
		var th *ThingsHost
		rtFacet := host.HostFacet{
			Name: "pi.server",
			Facet: roamapi.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
				return fh.Serve(base.EraseRegistry(roamapi.ServerRuntimeRegistry), registries.RegistryProvider[any, any]{
					Compose: func(_ registries.RegistryTable[any], _ registries.ComposeContext) (any, error) {
						return &roamapi.ServerRuntime{
							DataDir:      dataDir,
							StateDir:     stateDir,
							CacheDir:     cacheDir,
							Home:         roamapi.FolderPath(homeDir),
							Machine:      roamapi.MachineInfo{User: "ann", Hostname: "test"},
							Host:         hRef,
							WorkerIdleMs: DefaultTestIdleMs,
							WorkerScripts: func(context.Context) ([]plugins.PluginScript, error) {
								return nil, nil
							},
							CurrentWorker: func(roamapi.SessionID) (string, bool) {
								return "", false
							},
							Stop:       func() {},
							Restart:    func() {},
							CloseLinks: func(roamapi.SignInID) {},
						}, nil
					},
				}, host.ServeOptions{})
			}),
		}
		facets = append([]host.HostFacet{rtFacet}, facets...)
		th, err = NewThingsHost(ctx, facets, ThingsHostOptions{})
		if err != nil {
			_ = os.RemoveAll(ownReal)
			return nil, err
		}
		hRef = th.Host
		return &TestedPluginHost{
			Host:    th.Host,
			DataDir: dataDir,
			Home:    roamapi.FolderPath(homeDir),
			World:   th.World,
			ownDir:  ownReal,
		}, nil
	}

	// Worker facet
	sessAddr := roamapi.SessionAddress(facet.Session)
	workerHost, err := host.CreateHost(host.HostOptions{
		Address:      &sessAddr,
		Principal:    roamapi.WorkerPrincipal(facet.Session),
		PrincipalKey: base.PrincipalKeyFunc,
		OnError:      func(host.HostError) {},
	})
	if err != nil {
		_ = os.RemoveAll(ownReal)
		return nil, err
	}

	var standInServer host.Host
	if len(facet.Server) > 0 {
		srvAddr := roamapi.ServerAddress()
		srv, err := host.CreateHost(host.HostOptions{
			Address:      &srvAddr,
			Principal:    base.ServerPrincipalValue,
			PrincipalKey: base.PrincipalKeyFunc,
			OnError:      func(host.HostError) {},
		})
		if err != nil {
			_ = workerHost.Close(context.Background())
			_ = os.RemoveAll(ownReal)
			return nil, err
		}
		up, down := link.MemoryLinkPair()
		if err := workerHost.Connect(up, host.LinkOptions{Principal: base.ServerPrincipalValue, Trusted: true}, ctx); err != nil {
			_ = srv.Close(context.Background())
			_ = workerHost.Close(context.Background())
			_ = os.RemoveAll(ownReal)
			return nil, err
		}
		if err := srv.Connect(down, host.LinkOptions{Principal: roamapi.WorkerPrincipal(facet.Session), Trusted: true}, ctx); err != nil {
			_ = srv.Close(context.Background())
			_ = workerHost.Close(context.Background())
			_ = os.RemoveAll(ownReal)
			return nil, err
		}
		if _, err := srv.Load(facet.Server, ctx); err != nil {
			_ = srv.Close(context.Background())
			_ = workerHost.Close(context.Background())
			_ = os.RemoveAll(ownReal)
			return nil, err
		}
		standInServer = srv
	}

	idleMs := facet.IdleMs
	if idleMs <= 0 {
		idleMs = DefaultTestIdleMs
	}
	closeFn := facet.Close
	if closeFn == nil {
		closeFn = func() {}
	}
	rt := &roamapi.WorkerRuntime{
		Session: facet.Session,
		Host:    workerHost,
		Dir:     dataDir,
		IdleMs:  idleMs,
		Close:   closeFn,
		End:     func() {},
		AtEnd:   func(func(context.Context) error) func() { return func() {} },
		Ending:  func() bool { return false },
	}
	var workerFacets []host.HostFacet
	workerFacets = append(workerFacets, host.HostFacet{
		Name: "pi.worker",
		Facet: roamapi.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
			return fh.Serve(base.EraseRegistry(roamapi.WorkerRuntimeRegistry), registries.RegistryProvider[any, any]{
				Compose: func(_ registries.RegistryTable[any], _ registries.ComposeContext) (any, error) {
					return rt, nil
				},
			}, host.ServeOptions{})
		}),
	})
	workerFacets = append(workerFacets, facet.Stubs...)
	if facet.Facet != (host.Facet{}) {
		workerFacets = append(workerFacets, host.HostFacet{Name: pluginName, Facet: facet.Facet})
	}
	report, err := workerHost.Load(workerFacets, ctx)
	if err != nil || len(report.Failed) > 0 {
		if standInServer != nil {
			_ = standInServer.Close(context.Background())
		}
		_ = workerHost.Close(context.Background())
		_ = os.RemoveAll(ownReal)
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("testPlugin: worker load failed: %s: %v", report.Failed[0].Plugin, report.Failed[0].Error)
	}

	return &TestedPluginHost{
		Host:    workerHost,
		DataDir: dataDir,
		Home:    roamapi.FolderPath(homeDir),
		server:  standInServer,
		ownDir:  ownReal,
	}, nil
}

// Close shuts down the test host, any stand-in server, and removes the temp directory.
func (t *TestedPluginHost) Close(ctx context.Context) error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.closed = true
	t.mu.Unlock()

	var errs []error
	if t.Host != nil {
		if err := t.Host.Close(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if t.server != nil {
		if err := t.server.Close(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if t.ownDir != "" {
		if err := os.RemoveAll(t.ownDir); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// WorkerScripts builds the worker facets of all plugins discovered under root.
func WorkerScripts(root string, api *model.AppApi, ctx context.Context) ([]plugins.PluginScript, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	disc, err := model.DiscoverPlugins(
		[]model.PluginRoot{{Path: root, Required: true}},
		model.DiscoveryOptions{Kinds: []string{"server", "worker", "web"}},
		ctx,
	)
	if err != nil {
		return nil, err
	}
	if len(disc.Problems) > 0 {
		return nil, fmt.Errorf("workerScripts: %s: %s", disc.Problems[0].Path, disc.Problems[0].Error)
	}
	out := make([]plugins.PluginScript, 0, len(disc.Plugins))
	for _, p := range disc.Plugins {
		built, err := build.BuildFacet(p, "worker", model.BuildOptions{
			Platform: model.PlatformNode,
			Plugins:  disc.Plugins,
			Api:      api,
		}, ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, plugins.PluginScript{
			Plugin: p,
			Built:  built,
		})
	}
	return out, nil
}

// TestServerOptions configures NewTestServer.
type TestServerOptions struct {
	Facets  []host.HostFacet
	DataDir string
	IdleMs  int64
}

// TestServer is an in-process test server with isolated temp dataDir/home,
// Things world, and TestSignIns token/client management.
type TestServer struct {
	DataDir     string
	Home        string
	UserRoot    string
	Host        host.Host
	World       *things.World
	Things      *TestThings
	IdleMs      int64
	Errors      []host.HostError
	SignIns     *TestSignIns
	things      *ThingsHost
	clients     []host.Host
	rootDir     string
	cleanupDirs []string
	opts        TestServerOptions
	mu          sync.Mutex
	stopped     bool
	handed      bool
}

// NewTestServer starts an isolated test server on a fresh temporary root (or opts.DataDir).
func NewTestServer(opts TestServerOptions, ctx context.Context) (*TestServer, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	rootDir, err := os.MkdirTemp("", "p4-test-*")
	if err != nil {
		return nil, err
	}
	rootReal, err := model.Realpath(rootDir)
	if err != nil {
		rootReal = rootDir
	}
	dataDir := opts.DataDir
	if dataDir == "" {
		dataDir = filepath.Join(rootReal, "data")
	}
	homeDir := filepath.Join(rootReal, "home")
	userRoot := filepath.Join(dataDir, "plugins")
	for _, d := range []string{dataDir, homeDir, userRoot} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			_ = os.RemoveAll(rootReal)
			return nil, err
		}
	}
	idleMs := opts.IdleMs
	if idleMs <= 0 {
		idleMs = DefaultTestIdleMs
	}
	signIns := NewTestSignIns()
	facets := []host.HostFacet{
		{Name: "pi.test-sign-in", Facet: signIns.Facet},
	}
	facets = append(facets, opts.Facets...)

	th, err := NewThingsHost(ctx, facets, ThingsHostOptions{
		At:   filepath.Join(dataDir, "store.sqlite"),
		HTTP: true,
	})
	if err != nil {
		signIns.Close()
		_ = os.RemoveAll(rootReal)
		return nil, err
	}
	tt, err := NewThingsStore(th.Host, th.World)
	if err != nil {
		signIns.Close()
		_ = th.Close(context.Background())
		_ = os.RemoveAll(rootReal)
		return nil, err
	}

	return &TestServer{
		DataDir:     dataDir,
		Home:        homeDir,
		UserRoot:    userRoot,
		Host:        th.Host,
		World:       th.World,
		Things:      tt,
		IdleMs:      idleMs,
		SignIns:     signIns,
		things:      th,
		rootDir:     rootReal,
		cleanupDirs: []string{rootReal},
		opts:        opts,
	}, nil
}

// Client connects an in-memory client host to ts authenticated as principal.
func (ts *TestServer) Client(principal roamapi.P4Principal, ctx context.Context) (host.Host, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	c, err := host.CreateHost(host.HostOptions{
		PrincipalKey: base.PrincipalKeyFunc,
		OnError:      func(host.HostError) {},
	})
	if err != nil {
		return nil, err
	}
	up, down := link.MemoryLinkPair()
	if err := ts.Host.Accept(down, host.LinkOptions{Principal: principalToChord(principal)}, ctx); err != nil {
		_ = c.Close(context.Background())
		return nil, err
	}
	if err := c.Connect(up, host.LinkOptions{Principal: base.ServerPrincipalValue}, ctx); err != nil {
		_ = c.Close(context.Background())
		return nil, err
	}
	if _, err := c.Load(nil, ctx); err != nil {
		_ = c.Close(context.Background())
		return nil, err
	}
	ts.mu.Lock()
	ts.clients = append(ts.clients, c)
	ts.mu.Unlock()
	return c, nil
}

// Token issues a bearer token authenticating as principal for the server's lifetime.
func (ts *TestServer) Token(principal roamapi.P4Principal) (string, error) {
	return ts.SignIns.Issue(principal)
}

// Stop closes clients and the server while keeping DataDir intact.
func (ts *TestServer) Stop(ctx context.Context) error {
	ts.mu.Lock()
	if ts.stopped {
		ts.mu.Unlock()
		return nil
	}
	ts.stopped = true
	clients := ts.clients
	ts.clients = nil
	ts.mu.Unlock()

	var errs []error
	for _, c := range clients {
		if err := c.Close(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	ts.SignIns.Close()
	if ts.things != nil {
		if err := ts.things.Stop(ctx); err != nil {
			errs = append(errs, err)
		}
		ts.Errors = append([]host.HostError(nil), ts.things.Errors...)
	}
	return errors.Join(errs...)
}

// Restart stops ts and starts a fresh TestServer on the same DataDir.
func (ts *TestServer) Restart(ctx context.Context) (*TestServer, error) {
	if err := ts.Stop(ctx); err != nil {
		return nil, err
	}
	nextOpts := ts.opts
	nextOpts.DataDir = ts.DataDir
	next, err := NewTestServer(nextOpts, ctx)
	if err != nil {
		return nil, err
	}
	ts.mu.Lock()
	ts.handed = true
	inherited := append([]string(nil), ts.cleanupDirs...)
	ts.mu.Unlock()
	next.mu.Lock()
	next.cleanupDirs = append(inherited, next.cleanupDirs...)
	next.mu.Unlock()
	return next, nil
}

// Close stops ts and removes DataDir/rootDir unless Restart handed ownership away.
func (ts *TestServer) Close(ctx context.Context) error {
	stopErr := ts.Stop(ctx)
	ts.mu.Lock()
	handed := ts.handed
	dirs := append([]string(nil), ts.cleanupDirs...)
	ts.mu.Unlock()
	if handed {
		return stopErr
	}
	var rmErr error
	if ts.things != nil {
		rmErr = ts.things.Close(ctx)
	}
	errs := []error{stopErr, rmErr}
	for _, d := range dirs {
		if d != "" {
			errs = append(errs, os.RemoveAll(d))
		}
	}
	return errors.Join(errs...)
}
