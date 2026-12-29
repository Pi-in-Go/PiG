// SPDX-License-Identifier: MIT

package runtime

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	chordapp "github.com/Pi-in-Go/PiG/chord/nextnode/app"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
)

// The server parts of all plugins run in one process. Upstream runs them in the server itself, so one that exits ends it,
// and its supervisor starts the same server again. Here it ends that process alone. The plugin app cannot start another, so
// the whole app starts again, without the plugin that ended it: each such start leaves out one more, so they come to an end.
// The next Apply takes back the ones left out. When no plugin is named the plugins stay stopped until then.

// exitMark begins what the API module (roamAPIv1MJS) writes to stderr when a plugin calls process.exit, before the stack.
const exitMark = "[pig-roam] a plugin called "

// applyLimit is how long the plugins may take to load. One that never returns would hold every later Apply.
var applyLimit = 60 * time.Second

// watchPluginHost says that the plugins' process ended, and starts the plugins again without the one that ended it.
func (r *Runtime) watchPluginHost(app *chordapp.App, node *plugins.NodeHost) {
	if node == nil {
		return
	}
	<-node.Exited()
	err := node.Err()
	r.mu.Lock()
	defer r.mu.Unlock()
	if err == nil || r.closed || r.chordApp != app || r.pluginHostError != "" {
		return
	}
	r.pluginHostError = "The plugins' process stopped: " + err.Error()
	r.lastApplyError = r.pluginHostError + "\nApply starts it again."
	name, why := r.endedBy(err)
	if name == "" {
		return
	}
	r.failedPlugins[name] = why
	r.resuming.Go(func() { r.resumeWithout(app, name, why) })
}

// resumeWithout starts the plugins again after the plugin called name ended their process.
func (r *Runtime) resumeWithout(app *chordapp.App, name, why string) {
	r.applyMu.Lock()
	defer r.applyMu.Unlock()
	r.mu.Lock()
	ours := r.chordApp == app && !r.closed // else an apply came first
	r.mu.Unlock()
	if ours && r.leaveOut(name, why) {
		r.restartPluginHost(context.Background(), false)
	}
}

// leftOutText says which plugins were left out. The caller holds mu.
func (r *Runtime) leftOutText() string {
	var lines []string
	for _, name := range slices.Sorted(maps.Keys(r.leftOut)) {
		why, _, _ := strings.Cut(r.leftOut[name], "\n")
		lines = append(lines, name+" stopped the plugins' process: "+why)
	}
	it := "it"
	if len(lines) > 1 {
		it = "them"
	}
	return strings.Join(lines, "\n") + fmt.Sprintf("\nThe other plugins run again without %s. Apply tries %[1]s again.", it)
}

// leaveOut takes a plugin of the user's out of the folder the plugin app reads. It fails when that is not possible or was
// done before, so that no plugin starts the app twice. The caller holds applyMu or starts the runtime.
func (r *Runtime) leaveOut(name, why string) bool {
	if !slices.ContainsFunc(discoverPluginsOnDisk("", r.userPluginsDir, nil, nil), func(p PluginInfo) bool { return p.Name == name }) {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, again := r.leftOut[name]; again {
		return false
	}
	if r.leftOut == nil {
		r.leftOut = map[string]string{}
	}
	r.leftOut[name] = why
	r.failedPlugins[name] = why
	if err := r.bindPlugins(); err != nil {
		delete(r.leftOut, name)
		return false
	}
	return true
}

// takeBack gives the plugin app all plugins again. It tells whether any was left out.
func (r *Runtime) takeBack() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.leftOut) == 0 {
		return false
	}
	r.leftOut = nil
	if err := r.bindPlugins(); err != nil {
		r.chordErrors = append(r.chordErrors, err.Error())
	}
	return true
}

// bindPlugins points the plugin app's folder at the user's plugins, or, with some left out, at a folder of links to the
// others. The caller holds mu.
func (r *Runtime) bindPlugins() error {
	link := filepath.Join(r.chordDir, "plugins")
	if len(r.leftOut) == 0 {
		return ensureUserPluginsBinding(link, r.userPluginsDir)
	}
	if info, err := os.Lstat(link); err != nil || !isPluginsBindingLink(link, info) {
		return fmt.Errorf("%s is no link", link) // a system without links
	}
	others := filepath.Join(r.chordDir, "plugins-running")
	if err := os.RemoveAll(others); err != nil {
		return err
	}
	if err := os.Mkdir(others, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(r.userPluginsDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		dir := filepath.Join(r.userPluginsDir, entry.Name())
		if _, out := r.leftOut[readPluginPackageName(dir, entry.Name())]; out {
			continue
		}
		if err := createPluginsDirBinding(filepath.Join(others, entry.Name()), dir); err != nil {
			return err
		}
	}
	return ensureUserPluginsBinding(link, others)
}

// endedBy finds the user's plugin that ended the plugins' process, and says how it did.
func (r *Runtime) endedBy(err error) (name, why string) {
	var exit *plugins.NodeExit
	if !errors.As(err, &exit) {
		return "", ""
	}
	if exit.Fatal != nil {
		return r.pluginOf(exit.Fatal.Stack), err.Error()
	}
	at := strings.LastIndex(exit.Stderr, exitMark)
	if at < 0 {
		return "", ""
	}
	stack := exit.Stderr[at+len(exitMark):]
	return r.pluginOf(stack), "It called " + strings.TrimSpace(stack)
}

// pluginOf finds the user's plugin whose file a stack names first, ignoring line 1 error text.
func (r *Runtime) pluginOf(stack string) string {
	if _, frames, hasNL := strings.Cut(stack, "\n"); hasNL {
		stack = frames
	} else if !strings.HasPrefix(strings.TrimSpace(stack), "at ") {
		return ""
	}
	scan := func(builtinDir, userDir string) string {
		found, at := "", -1
		for _, p := range discoverPluginsOnDisk(builtinDir, userDir, nil, nil) {
			for _, name := range []string{p.Name, p.Dir} {
				if name == "" {
					continue
				}
				for _, before := range []string{" ", "(", "/"} {
					if i := strings.Index(stack, before+name+"/"); i >= 0 && (at < 0 || i < at) {
						found, at = p.Name, i
					}
				}
			}
		}
		return found
	}
	if found := scan("", r.userPluginsDir); found != "" {
		return found
	}
	return scan(r.builtinPluginsDir, "")
}

// restartPluginHost starts the plugin app again when its process ended or it never started, or when it must. The caller
// holds applyMu.
func (r *Runtime) restartPluginHost(ctx context.Context, must bool) bool {
	r.mu.Lock()
	app, start, closed := r.chordApp, r.startPlugins, r.closed
	r.mu.Unlock()
	if start == nil || closed {
		return false
	}
	if app != nil {
		if app.Node == nil {
			return false
		}
		select {
		case <-app.Node.Exited():
		default:
			if !must {
				return false
			}
		}
		r.mu.Lock()
		r.chordActive = false
		r.chordApp = nil
		r.mu.Unlock()
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		_ = endPlugins(closeCtx, app.Node, app)
		dropEndedNode(app)
		_ = closePluginApp(closeCtx, app)
		cancel()
	}
	r.mu.Lock()
	r.failedPlugins = map[string]string{}
	maps.Copy(r.failedPlugins, r.leftOut)
	r.mu.Unlock()
	start(ctx)
	r.mu.Lock()
	app, closed = r.chordApp, r.closed
	r.mu.Unlock()
	if closed && app != nil { // the server stopped meanwhile
		_ = endPlugins(context.WithoutCancel(ctx), app.Node, app)
		dropEndedNode(app)
		_ = closePluginApp(context.WithoutCancel(ctx), app)
	}
	return app != nil
}

// rolloutWithin runs a rollout and ends the plugins' process when it takes too long. It goes on when the page that asked is
// gone.
func (r *Runtime) rolloutWithin(ctx context.Context, app *chordapp.App, run func(context.Context) (plugins.RolloutResult, error)) (plugins.RolloutResult, error) {
	type outcome struct {
		res plugins.RolloutResult
		err error
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), applyLimit)
	defer cancel()
	done := make(chan outcome, 1)
	go func() {
		res, err := run(ctx)
		done <- outcome{res, err}
	}()
	drained := false
	select {
	case o := <-done:
		if ctx.Err() == nil {
			return o.res, o.err
		}
		drained = true
	case <-ctx.Done():
	}
	why := fmt.Errorf("a plugin did not finish loading within %s; the plugins' process was stopped. Remove or fix it and apply again", applyLimit)
	r.mu.Lock()
	r.pluginHostError = why.Error()
	r.mu.Unlock()
	killCtx, kill := context.WithCancel(context.Background())
	kill()
	if app != nil && app.Node != nil {
		_ = app.Node.Close(killCtx)
	}
	if !drained {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
	return plugins.RolloutResult{}, why
}

// dropEndedNode takes a plugins' process that is gone out of the app, whose own close would end there, before the stores and
// the lock of the data folder. The caller holds applyMu, as an apply reads the process.
func dropEndedNode(app *chordapp.App) {
	if app.Node != nil {
		select {
		case <-app.Node.Exited():
			app.Node = nil
		default:
		}
	}
}

// endPlugins closes what serves pages, then the workers, then the plugins' process: the app's own order, whose close ends at
// the first error, before the stores and the lock of the data folder. So the process has ended before that close begins, and
// one that ended with an error can be taken out first. It gives the error of a process that failed as it closed.
func endPlugins(ctx context.Context, node *plugins.NodeHost, app *chordapp.App) error {
	if node == nil {
		return nil
	}
	select {
	case <-node.Exited():
		return nil
	default:
	}
	var err error
	runUnlocked(func() {
		if app.HTTP != nil {
			app.HTTP.Close(ctx)
		}
		for _, workers := range app.Workers {
			_ = workers.Close(ctx) // the app's close gives this error again
		}
		if err = node.Close(ctx); err != nil {
			err = fmt.Errorf("close the plugins' process: %w", err)
		}
	})
	return err
}

// dropEndedNodeAtClose waits for an apply that still reads the process, which ends soon when the process has. A process that
// ended as asked stays: the app's close passes it.
func (r *Runtime) dropEndedNodeAtClose(ctx context.Context, node *plugins.NodeHost, app *chordapp.App) {
	if node == nil || node.Err() == nil {
		return
	}
	for !r.applyMu.TryLock() {
		select {
		case <-ctx.Done():
			// Give a winding-down Apply a brief grace window to release applyMu so
			// dropEndedNode still clears app.Node and closePluginApp releases stores and locks.
			grace := time.NewTimer(2 * time.Second)
			defer grace.Stop()
			for !r.applyMu.TryLock() {
				select {
				case <-grace.C:
					return
				case <-time.After(20 * time.Millisecond):
				}
			}
			defer r.applyMu.Unlock()
			dropEndedNode(app)
			return
		case <-time.After(20 * time.Millisecond):
		}
	}
	defer r.applyMu.Unlock()
	dropEndedNode(app)
}

// closePluginApp closes the whole app.
func closePluginApp(ctx context.Context, app *chordapp.App) error {
	var errs []error
	runUnlocked(func() {
		if err := app.Close(ctx); err != nil {
			errs = append(errs, fmt.Errorf("close chord app: %w", err))
		}
		waitCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if err := app.Wait(waitCtx); err != nil {
			errs = append(errs, fmt.Errorf("wait chord app: %w", err))
		}
	})
	return errors.Join(errs...)
}

// setSignInProvider replaces the provider of the plugin app that ran before.
func (r *Runtime) setSignInProvider(p signin.SignInProvider) {
	r.signInProviders.Replace(signin.PluginName, p)
}

// keepFailures adds to failed what an apply did not touch: a plugin that did not load is not well because another one did.
func (r *Runtime) keepFailures(failed map[string]string, reloaded map[string]bool, changed []string, app *chordapp.App) {
	present := map[string]bool{}
	for _, p := range discoverPluginsOnDisk(r.builtinPluginsDir, r.userPluginsDir, nil, nil) {
		present[p.Name] = true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for name, msg := range r.failedPlugins {
		if _, known := failed[name]; !known && present[name] && !reloaded[name] && !slices.Contains(changed, name) {
			failed[name] = msg
		}
	}
	if app != nil && app.Node != nil {
		select {
		case <-app.Node.Exited():
			if err := app.Node.Err(); err != nil {
				if name, why := r.endedBy(err); name != "" {
					failed[name] = why
				}
			}
		default:
		}
	}
}

// notBuilt finds the page and worker parts that did not build, and why. A worker part is built when the first worker
// starts, whose failure nobody would see here, so it is built now.
func notBuilt(ctx context.Context, app *chordapp.App) map[string]string {
	broken := map[string]string{}
	for _, kind := range []string{"web", SessionHostFacet} {
		parts, _ := app.Plugins.Component.Current(kind)
		if kind == SessionHostFacet {
			parts, _ = app.Plugins.Component.Scripts(kind, ctx)
		}
		for _, part := range parts {
			if part.Built.Kind != model.BuiltFacetScript && len(part.Built.Errors) > 0 {
				broken[part.Plugin.Name] = part.Plugin.Name + ": " + strings.Join(part.Built.Errors, "\n")
			}
		}
	}
	return broken
}

// noteBrokenPlugins records the plugins that did not load at the start, which the start itself does not name. A page or a
// worker part says so in its build. For the server parts a reload of the same set does, and leaves those that run alone.
func (r *Runtime) noteBrokenPlugins(ctx context.Context, app *chordapp.App) {
	if app.Plugins.Component == nil {
		return
	}
	broken := notBuilt(ctx, app)
	if app.Node != nil {
		if built, err := app.Plugins.Component.Build([]string{}, ctx); err == nil {
			if report, err := app.Plugins.Component.Reload(app.Node, built, ctx); err == nil {
				for _, f := range report.Failed {
					broken[f.Plugin] = fmt.Sprintf("%s: %v", f.Plugin, f.Error)
				}
			}
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	failed := maps.Clone(r.failedPlugins)
	maps.Copy(failed, broken)
	r.failedPlugins = failed
}

// pluginErrorText adds to a plugin's error what to do about it when the plugin was written against upstream's modules,
// which this app does not have.
func pluginErrorText(msg string) string {
	if strings.Contains(msg, `"@earendil-works/`) && strings.Contains(msg, "neither a host package") {
		return msg + "\nPlugins here import from \"@pig-roam/app/v1\" and \"@pig-roam/app/v1/web\"; one written for other modules does not run."
	}
	return msg
}
