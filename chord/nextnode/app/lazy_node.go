package app

import (
	"context"
	"errors"
	"maps"
	"os"
	"slices"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
	"github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

func hasRunnableScripts(scripts []plugins.PluginScript) bool {
	return slices.ContainsFunc(scripts, func(s plugins.PluginScript) bool {
		return s.Built.Kind == model.BuiltFacetScript
	})
}

// loadLazyServer preserves the required-root contract even when there is nothing
// to evaluate or only optional plugins need an unavailable Node executable.
func (a *App) loadLazyServer(scripts []plugins.PluginScript, ctx context.Context) (*plugins.NodeHost, host.LoadReport, error) {
	var err error
	if hasRunnableScripts(scripts) {
		if err = PrivateStore(a.pluginsStorePath); err != nil {
			return nil, host.LoadReport{}, err
		}
		var node *plugins.NodeHost
		var report host.LoadReport
		node, report, err = a.Plugins.Component.Load(a.serverLoad, ctx)
		if node != nil || err == nil {
			return node, report, err
		}
	}
	report, err := plugins.UnloadedReport(scripts, a.Plugins.Component.Discovery().Problems, err)
	return nil, report, err
}

// currentNode returns the currently running server NodeHost, if any.
func (a *App) currentNode() *plugins.NodeHost {
	a.nodeMu.Lock()
	defer a.nodeMu.Unlock()
	return a.Node
}

// setNode publishes a newly started server NodeHost.
func (a *App) setNode(n *plugins.NodeHost) {
	a.nodeMu.Lock()
	a.Node = n
	a.nodeHost.Store(n)
	a.nodeMu.Unlock()
}

// InitialServerFailures returns any server-part plugin failures recorded during StartServer
// (for example, an external plugin that needs Node.js when Node.js is not installed).
func (a *App) InitialServerFailures() map[string]string {
	a.nodeMu.Lock()
	defer a.nodeMu.Unlock()
	if len(a.nodeFailedPlugins) == 0 {
		return nil
	}
	return maps.Clone(a.nodeFailedPlugins)
}

func (a *App) stopServerNode(ctx context.Context) error {
	a.nodeMu.Lock()
	n := a.Node
	a.Node = nil
	a.nodeHost.Store(nil)
	a.nodeMu.Unlock()
	if n == nil {
		return nil
	}
	if a.options.OnNodeStopped != nil {
		a.options.OnNodeStopped(n)
	}
	return n.Close(ctx)
}

// ServerStep returns the rollout step for the server's plugins. With AppOptions.LazyNode,
// it starts the Node subprocess on demand when a plugin with a server facet is enabled,
// reloads it while server facets remain, and stops it when the last server facet is removed.
func (a *App) ServerStep() (plugins.RolloutStep, error) {
	if !a.options.LazyNode {
		return a.Plugins.Component.Step("server", a.currentNode())
	}
	return plugins.RolloutStep{
		Name:   "server",
		Kinds:  []string{"server"},
		Reload: a.reloadServerStep,
	}, nil
}

func (a *App) reloadServerStep(built *plugins.Built, applied map[string][]plugins.PluginScript, ctx context.Context) (plugins.StepResult, error) {
	a.nodeTransition.Lock()
	defer a.nodeTransition.Unlock()
	if a.closing.Load() {
		return plugins.StepResult{}, errors.New("app: closed")
	}
	scripts := applied["server"]
	if cur := a.currentNode(); cur != nil {
		var report host.ReloadReport
		var err error
		if len(scripts) == 0 {
			report = cur.DrainForStop(ctx, a.serverLoad.ReloadDrainTimeout)
			a.delegateRoute.Suspend(Server.Address(nil))
			err = a.stopServerNode(ctx)
		} else {
			report, err = a.Plugins.Component.Reload(cur, built, ctx)
		}
		if err != nil {
			return plugins.StepResult{}, err
		}
		return plugins.StepResult{Hosts: []plugins.RolloutHost{{Kind: plugins.RolloutReloaded, Host: "server", Report: report}}}, nil
	}
	loadCtx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(a.ownCtx, cancel)
	defer cancel()
	defer stop()
	started, loadReport, err := a.loadLazyServer(scripts, loadCtx)
	if err != nil {
		if _, ok := errors.AsType[*plugins.PluginError](err); !ok {
			return plugins.StepResult{}, err
		}
	}
	if started != nil {
		a.setNode(started)
		if a.delegateRoute.Retry != nil {
			a.delegateRoute.Retry(Server.Address(nil))
		}
		if a.options.OnNodeStarted != nil {
			a.options.OnNodeStarted(started)
		}
	}
	failedSet := map[string]bool{}
	for _, f := range loadReport.Failed {
		failedSet[f.Plugin] = true
	}
	var added []string
	for _, s := range scripts {
		if s.Built.Kind == model.BuiltFacetScript && !failedSet[s.Plugin.Name] {
			added = append(added, s.Plugin.Name)
		}
	}
	slices.Sort(added)
	return plugins.StepResult{
		Hosts: []plugins.RolloutHost{{
			Kind: plugins.RolloutReloaded,
			Host: "server",
			Report: host.ReloadReport{
				Plugins: host.PluginChanges{Added: added},
				Failed:  loadReport.Failed,
			},
		}},
	}, nil
}

// lazyNodeData implements nodeHostData by delegating to the running NodeHost when present,
// and operating directly on server/plugins.sqlite in Go when no NodeHost is running.
type lazyNodeData struct {
	app *App
}

func (d *lazyNodeData) ExportHostData(address contracts.Address, path string, ctx context.Context) error {
	d.app.nodeTransition.RLock()
	defer d.app.nodeTransition.RUnlock()
	if cur := d.app.currentNode(); cur != nil {
		return cur.ExportHostData(address, path, ctx)
	}
	dbPath := d.app.pluginsStorePath
	if !Exists(dbPath) {
		dbPath = ":memory:"
	}
	return d.withDirectHost(dbPath, ctx, func(h host.Host) error {
		exported, err := h.ExportHostData(address, ctx)
		if err != nil {
			return err
		}
		return writeParts(ctx, exported, path)
	})
}

func (d *lazyNodeData) ImportHostData(address contracts.Address, path, existing string, ctx context.Context) error {
	d.app.nodeTransition.RLock()
	defer d.app.nodeTransition.RUnlock()
	if cur := d.app.currentNode(); cur != nil {
		return cur.ImportHostData(address, path, existing, ctx)
	}
	held, err := holdsRecords(path, ctx)
	if err != nil {
		return err
	}
	if !held && !Exists(d.app.pluginsStorePath) {
		return nil
	}
	if err := PrivateStore(d.app.pluginsStorePath); err != nil {
		return err
	}
	return d.withDirectHost(d.app.pluginsStorePath, ctx, func(h host.Host) error {
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()
		_, err = h.ImportHostData(store.DecodeJsonl(&fileBytes{file: file}), ctx, store.HostImportOptions{Address: &address, Existing: existing})
		return err
	})
}

func (d *lazyNodeData) DeleteHostData(address contracts.Address, ctx context.Context) error {
	d.app.nodeTransition.RLock()
	defer d.app.nodeTransition.RUnlock()
	if cur := d.app.currentNode(); cur != nil {
		return cur.DeleteHostData(address, ctx)
	}
	if !Exists(d.app.pluginsStorePath) {
		return nil
	}
	return d.withDirectHost(d.app.pluginsStorePath, ctx, func(h host.Host) error {
		_, err := h.DeleteHostData(address, ctx, host.HostDeleteOptions{})
		return err
	})
}

func (d *lazyNodeData) withDirectHost(dbPath string, ctx context.Context, fn func(host.Host) error) error {
	database, err := node.OpenNodeSqliteDatabase(dbPath, node.NodeSqliteDatabaseOptions{})
	if err != nil {
		return err
	}
	opened, err := store.OpenStore(store.SqliteBackend(database), ctx, store.StoreOptions{})
	if err != nil {
		_ = database.Close()
		return err
	}
	server := Server.Address(nil)
	h, err := host.CreateHost(host.HostOptions{
		Address:   &server,
		Principal: d.app.options.Principal.Server,
		Store:     opened,
	})
	if err != nil {
		_ = opened.Close(ctx)
		return err
	}
	if _, err := h.Load(nil, ctx); err != nil {
		return errors.Join(err, h.Close(ctx), opened.Close(ctx))
	}
	runErr := fn(h)
	return errors.Join(runErr, h.Close(ctx), opened.Close(ctx))
}
