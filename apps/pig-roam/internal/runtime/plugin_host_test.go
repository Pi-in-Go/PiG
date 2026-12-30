// SPDX-License-Identifier: MIT

package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord/next/data"
	chordhost "github.com/Pi-in-Go/PiG/chord/next/host"
	chordapp "github.com/Pi-in-Go/PiG/chord/nextnode/app"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
)

type pluginLab struct {
	t  *testing.T
	rt *Runtime
}

const (
	goodPlugin    = `import { defineFacet } from "@pig-roam/app/v1"; export default defineFacet(() => {});`
	exitsLater    = `import { defineFacet } from "@pig-roam/app/v1"; export default defineFacet(() => { setTimeout(() => process.exit(3), 200); });`
	throwsLater   = `import { defineFacet } from "@pig-roam/app/v1"; export default defineFacet(() => { setTimeout(() => { throw new Error("BOOM-LATER"); }, 200); });`
	throwsNow     = `import { defineFacet } from "@pig-roam/app/v1"; export default defineFacet(() => { throw new Error("BOOM-NOW"); });`
	exitsAtOnce   = `process.exit(4);` + goodPlugin
	exitsByName   = `import { exit } from "node:process"; import { defineFacet } from "@pig-roam/app/v1"; export default defineFacet(() => { setTimeout(() => exit(5), 200); });`
	failsAsItEnds = `import { defineFacet } from "@pig-roam/app/v1"; export default defineFacet(() => { process.on("exit", () => { process.exitCode = 9; }); });`
	neverEnds     = `import { defineFacet } from "@pig-roam/app/v1"; export default defineFacet(() => { for (;;) {} });`
)

func startPluginLab(t *testing.T, setup func(plugins string)) *pluginLab {
	t.Helper()
	root := t.TempDir()
	data := filepath.Join(root, "data")
	if setup != nil {
		setup(filepath.Join(data, "plugins"))
	}
	rt, err := Start(context.Background(), Options{Name: "host", DataDir: data, HomeDir: filepath.Join(root, "home"), IsolatedRoot: root, CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = rt.Close(ctx)
	})
	return &pluginLab{t, rt}
}

func writePlugin(t *testing.T, dir, name, server string) {
	t.Helper()
	dir = filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	pkg, _ := json.Marshal(map[string]any{"name": "@t/" + name, "version": "0.1.0", "type": "module", "private": true})
	for file, text := range map[string]string{"package.json": string(pkg), "server.ts": server} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func (l *pluginLab) write(name, server string) { writePlugin(l.t, l.rt.userPluginsDir, name, server) }

func (l *pluginLab) remove(name string) {
	if err := os.RemoveAll(filepath.Join(l.rt.userPluginsDir, name)); err != nil {
		l.t.Fatal(err)
	}
}

func (l *pluginLab) apply() (ApplyResult, error) { return l.rt.Apply(context.Background()) }

func (l *pluginLab) works() ApplyResult {
	l.t.Helper()
	res, err := l.apply()
	if err != nil || !res.OK || len(res.DirtyPlugins) != 0 {
		l.t.Fatalf("apply: %+v (%v)", res, err)
	}
	return res
}

func (l *pluginLab) plugin(name string) (PluginInfo, bool) {
	for _, p := range l.rt.Plugins().Plugins {
		if p.Name == "@t/"+name {
			return p, true
		}
	}
	return PluginInfo{}, false
}

// resumed waits until the plugins run again after bad ended their process, and checks what is said of them.
func (l *pluginLab) resumed(why string, bad ...string) {
	l.t.Helper()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		app, status := l.rt.ChordApp(), l.rt.Plugins()
		told := status.ChordActive && app != nil && strings.Contains(status.LastApplyError, "run again without")
		for _, name := range bad {
			p, _ := l.plugin(name)
			told = told && p.Status == "error"
		}
		if told {
			select {
			case <-app.Node.Exited():
			default:
				last := bad[len(bad)-1]
				if p, _ := l.plugin(last); !strings.Contains(p.Error, why) || !strings.Contains(status.LastApplyError, "@t/"+last) {
					l.t.Fatalf("%q does not say %q; %q", p.Error, why, status.LastApplyError)
				}
				return
			}
		}
		if time.Now().After(end) {
			l.t.Fatalf("the plugins do not run again: %+v", status)
		}
	}
}

func TestAPluginThatEndsTheProcessDoesNotBlockTheOthers(t *testing.T) {
	for name, c := range map[string]struct{ server, why string }{
		"exits": {exitsLater, "process.exit(3)"}, "exits by name": {exitsByName, "process.exit(5)"}, "throws": {throwsLater, "BOOM-LATER"},
	} {
		t.Run(name, func(t *testing.T) {
			l := startPluginLab(t, nil)
			l.write("good", goodPlugin)
			l.works()
			l.write("bad", c.server)
			_, _ = l.apply() // it may end before the answer
			l.resumed(c.why, "bad")
			if p, _ := l.plugin("good"); p.Status != "clean" {
				t.Fatalf("the other plugin: %+v", p)
			}

			l.remove("bad")
			l.write("good", goodPlugin+"\n// edited")
			if res := l.works(); len(res.Steps) == 0 || res.Steps[0] != "restart" {
				t.Fatalf("steps %v", res.Steps)
			}
			if got := l.rt.Plugins().LastApplyError; got != "" {
				t.Fatalf("still says %q", got)
			}
			// What uses the plugin app is connected to the new one.
			if l.rt.notesService == nil || l.rt.backupSvc() == nil || l.rt.SignInsClient() == nil {
				t.Fatal("a service was not connected again")
			}
			if snapshot := l.rt.SignInProviders().Snapshot(); len(snapshot) < 2 {
				t.Fatalf("sign-in providers %v", snapshot)
			}
			if res := l.works(); len(res.Steps) > 0 && res.Steps[0] == "restart" {
				t.Fatal("started again for nothing")
			}
		})
	}
}

// Each plugin that ends the process is left out once, so that the starts come to an end; Apply tries them all again. It is
// the same when the server starts with them.
func TestPluginsThatEndTheProcessAreLeftOutOneByOne(t *testing.T) {
	l := startPluginLab(t, func(dir string) {
		writePlugin(t, dir, "good", goodPlugin)
		writePlugin(t, dir, "atonce", exitsAtOnce)
		writePlugin(t, dir, "later", exitsLater)
	})
	l.resumed("process.exit(3)", "atonce", "later")
	if p, _ := l.plugin("atonce"); !strings.Contains(p.Error, "process.exit(4)") {
		t.Fatalf("%+v", p)
	}
	if p, _ := l.plugin("good"); p.Status != "clean" {
		t.Fatalf("the other plugin: %+v", p)
	}
	// The Plugins page counts and lists these.
	fails := l.rt.ControlPluginsSnapshot().Failures
	if len(fails) != 1 || len(fails[0].Failed) != 2 || fails[0].Failed[0].Plugin != "@t/atonce" ||
		!strings.Contains(strings.Join(fails[0].Failed[1].Lines, " "), "process.exit(3)") {
		t.Fatalf("on the Plugins page: %+v", fails)
	}
	app := l.rt.ChordApp()
	select {
	case <-app.Node.Exited():
		t.Fatal("the process ended again")
	case <-time.After(time.Second):
	}
	if l.rt.ChordApp() != app {
		t.Fatal("started again for nothing")
	}

	l.write("later", goodPlugin)
	_, _ = l.apply() // the other one is tried again, and ends the process
	l.resumed("process.exit(4)", "atonce")
	if p, _ := l.plugin("later"); p.Status != "clean" {
		t.Fatalf("mended: %+v", p)
	}
	l.write("atonce", goodPlugin)
	l.works()
	for _, name := range []string{"good", "later", "atonce"} {
		if p, _ := l.plugin(name); p.Status != "clean" {
			t.Fatalf("mended: %+v", p)
		}
	}
	if fails := l.rt.ControlPluginsSnapshot().Failures; len(fails) != 0 {
		t.Fatalf("mended, on the Plugins page: %+v", fails)
	}
	chordPlugins := filepath.Join(l.rt.chordDir, "plugins")
	if runtime.GOOS == "windows" {
		info, err := os.Lstat(chordPlugins)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			t.Fatalf("the plugins folder on Windows should be a real mirrored dir, got %v (%v)", info, err)
		}
		for _, name := range []string{"good", "later", "atonce"} {
			if _, err := os.Stat(filepath.Join(chordPlugins, name, "package.json")); err != nil {
				t.Fatalf("mirrored plugin %q missing on Windows: %v", name, err)
			}
		}
	} else if link, err := os.Readlink(chordPlugins); err != nil || link != l.rt.userPluginsDir {
		t.Fatalf("the plugins folder is %q (%v)", link, err)
	}
}

func TestAPluginThatNeverLoadsIsStopped(t *testing.T) {
	was := applyLimit
	applyLimit = 8 * time.Second
	t.Cleanup(func() { applyLimit = was })
	l := startPluginLab(t, nil)
	l.write("loop", neverEnds)
	res, err := l.apply()
	if err == nil || !strings.Contains(res.Error, "did not finish loading") {
		t.Fatalf("%+v (%v)", res, err)
	}
	l.remove("loop")
	l.write("good", goodPlugin)
	l.works()
}

// A plugin that does not load at the start is said to be broken, also after another one was applied.
func TestAPluginBrokenAtTheStartIsShown(t *testing.T) {
	l := startPluginLab(t, func(dir string) { writePlugin(t, dir, "bad", throwsNow) })
	broken := func() {
		t.Helper()
		if p, ok := l.plugin("bad"); !ok || p.Status != "error" || !strings.Contains(p.Error, "BOOM-NOW") {
			t.Fatalf("%+v; errors %q", p, l.rt.chordErrors)
		}
	}
	broken()
	l.write("good", goodPlugin)
	_, _ = l.apply()
	broken()
	l.write("bad", goodPlugin)
	l.works()
	if p, _ := l.plugin("bad"); p.Status != "clean" {
		t.Fatalf("%+v", p)
	}
}

// A page part that does not build at the start is said to be broken, and why, without an apply. A server
// part that imports the modules of @earendil-works is told which modules this app has.
func TestAPagePluginBrokenAtTheStartIsShown(t *testing.T) {
	page := func(dir, name, file, source string) {
		writePlugin(t, dir, name, goodPlugin)
		if err := os.Rename(filepath.Join(dir, name, "server.ts"), filepath.Join(dir, name, file)); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name, file), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	good := strings.Replace(goodPlugin, "/v1", "/v1/web", 1)
	l := startPluginLab(t, func(dir string) {
		page(dir, "good", "web.ts", good)
		page(dir, "typo", "web.ts", "export default defineFacet((;")
		page(dir, "other", "web.tsx", `import { defineFacet } from "@earendil-works/pi-roam/v1"; import { useEffect } from "react"; export default defineFacet(() => { useEffect(() => {}); });`)
		writePlugin(t, dir, "otherserver", `import { defineFacet } from "@earendil-works/p4/v1"; export default defineFacet(() => {});`)
	})
	const has = `Plugins here import from "@pig-roam/app/v1"`
	if p, _ := l.plugin("good"); p.Status != "clean" || p.Error != "" {
		t.Fatalf("%+v", p)
	}
	if p, _ := l.plugin("typo"); p.Status != "error" || !strings.Contains(p.Error, "web.ts:1:") || strings.Contains(p.Error, has) {
		t.Fatalf("%+v", p)
	}
	if p, _ := l.plugin("other"); p.Status != "clean" || p.Error != "" {
		t.Fatalf("a page part written for upstream runs: %+v", p)
	}
	if p, _ := l.plugin("otherserver"); p.Status != "error" || !strings.Contains(p.Error, `"@earendil-works/`) || !strings.Contains(p.Error, has) {
		t.Fatalf("%+v", p)
	}
	_, _ = l.apply()
	if p, _ := l.plugin("otherserver"); p.Status != "error" || strings.Count(p.Error, has) != 1 {
		t.Fatalf("after an apply: %+v", p)
	}
	page(l.rt.userPluginsDir, "other", "web.tsx", good)
	page(l.rt.userPluginsDir, "typo", "web.ts", good)
	l.write("otherserver", goodPlugin)
	l.works()
	if p, _ := l.plugin("other"); p.Status != "clean" || p.Error != "" {
		t.Fatalf("mended: %+v", p)
	}
}

// So is a worker part, though no worker runs yet to load it.
func TestAWorkerPluginBrokenAtTheStartIsShown(t *testing.T) {
	worker := func(dir, name, source string) {
		writePlugin(t, dir, name, source)
		if err := os.Rename(filepath.Join(dir, name, "server.ts"), filepath.Join(dir, name, "worker.ts")); err != nil {
			t.Fatal(err)
		}
	}
	const typo = "export default defineFacet((;"
	l := startPluginLab(t, func(dir string) {
		worker(dir, "good", goodPlugin)
		worker(dir, "typo", typo)
	})
	want := func(when, name, status, text string) {
		t.Helper()
		if p, _ := l.plugin(name); p.Status != status || !strings.Contains(p.Error, text) || (text == "" && p.Error != "") {
			t.Fatalf("%s: %+v", when, p)
		}
	}
	want("at the start", "good", "clean", "")
	want("at the start", "typo", "error", "worker.ts:1:")
	worker(l.rt.userPluginsDir, "typo", goodPlugin)
	l.works()
	want("mended", "typo", "clean", "")
	worker(l.rt.userPluginsDir, "typo", typo)
	res, err := l.apply()
	if err == nil || res.OK || !strings.Contains(res.Error, "worker.ts:1:") {
		t.Fatalf("an apply of a broken worker part: %+v (%v)", res, err)
	}
	want("broken by an apply", "typo", "error", "worker.ts:1:")
}

// Closing does not wait for an apply, and an apply after it, or during it, fails instead of using what is closed.
func TestApplyAndCloseAtOnce(t *testing.T) {
	for _, wait := range []time.Duration{0, 200 * time.Millisecond, 400 * time.Millisecond} {
		t.Run(wait.String(), func(t *testing.T) {
			t.Parallel()
			l := startPluginLab(t, nil)
			l.write("bad", exitsLater)
			done := make(chan struct{})
			go func() {
				defer close(done)
				_, _ = l.apply()
			}()
			time.Sleep(wait)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			_ = l.rt.Close(ctx) // it may say that the plugins' process ended with an error
			<-done
			if res, err := l.apply(); err == nil || res.OK {
				t.Fatalf("an apply after the close: %+v", res)
			}
			if _, err := os.Stat(l.rt.instanceFile); err == nil {
				t.Fatal("the instance file is still there")
			}
		})
	}
}

// A plugins' process that ends with an error while PiG Roam closes must not keep the rest of the plugin app open: its store
// and the lock of the data folder are free again, for the next start.
func TestAProcessThatFailsAsItClosesLeavesNothingOpen(t *testing.T) {
	l := startPluginLab(t, nil)
	l.write("bad", failsAsItEnds)
	l.works()
	node := l.rt.ChordApp().Node
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := l.rt.Close(ctx)
	if node.Err() == nil {
		t.Fatal("the process ended without an error, so this proves nothing")
	}
	if err == nil {
		t.Fatal("the close does not tell of the error")
	}
	assertNoLeakedChordGoroutines(t)

	again, err := Start(ctx, Options{Name: "host", DataDir: l.rt.dataDir, HomeDir: l.rt.homeDir, IsolatedRoot: filepath.Dir(l.rt.dataDir), CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = again.Close(ctx) }()
	if again.ChordApp() == nil {
		t.Fatalf("the plugins do not start again: %s", again.chordError)
	}
}

// A host's report that sets no failure is told without a fault inside fmt, which would leave "PANIC" in the text.
func TestChordErrorTextNamesWhatTheReportSets(t *testing.T) {
	for want, report := range map[string]any{
		"host: unbound_long: notes: not served here": chordhost.HostError{Kind: chordhost.ErrUnboundLong, WaitingFor: "notes", Error: errors.New("not served here")},
		"host: object_failed: a: broken":             chordhost.HostError{Kind: "object_failed", Object: "a", Failure: data.FailureCause{Error: &data.ChordError{Message: "broken"}}},
		"host: unbound_long: notes":                  chordhost.HostError{Kind: chordhost.ErrUnboundLong, WaitingFor: "notes"},
		"host: plain":                                errors.New("plain"),
	} {
		if got := chordErrorText(chordapp.AppError{Kind: chordapp.AppErrorHost, Error: report}); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestPluginOfIgnoresLine1AndPrioritizesUserPlugins(t *testing.T) {
	builtinDir := t.TempDir()
	userDir := t.TempDir()
	for _, name := range []string{"files", "docs", "git", "auth", "home"} {
		writePlugin(t, builtinDir, name, goodPlugin)
	}
	writePlugin(t, userDir, "custom", goodPlugin)

	rt := &Runtime{
		builtinPluginsDir: builtinDir,
		userPluginsDir:    userDir,
	}

	// Line 1 error message naming built-ins (/files/, /home/, /docs/) must not poison blame.
	stack1 := "Error: ENOENT: no such file /home/alice/files/docs/test.txt\n    at file://" + filepath.ToSlash(filepath.Join(userDir, "custom", "server.ts")) + ":3:9\n"
	if got := rt.pluginOf(stack1); got != "@t/custom" {
		t.Fatalf("pluginOf(stack1) = %q, want @t/custom", got)
	}

	// Even if a user plugin calls into a path mentioning a built-in name earlier in line 2, user plugin wins.
	stack2 := "process.exit(1)\n    at helper (/tmp/docs/helper.js:1:1)\n    at file://" + filepath.ToSlash(filepath.Join(userDir, "custom", "server.ts")) + ":4:1\n"
	if got := rt.pluginOf(stack2); got != "@t/custom" {
		t.Fatalf("pluginOf(stack2) = %q, want @t/custom", got)
	}

	// Single-line error message with no stack frames returns empty string.
	if got := rt.pluginOf("Error: failed reading /files/foo"); got != "" {
		t.Fatalf("pluginOf(single line) = %q, want empty", got)
	}
}

func TestKeepFailuresAndRolloutWithinHandleNilNode(t *testing.T) {
	rt := &Runtime{failedPlugins: map[string]string{}}
	app := &chordapp.App{}
	failed := map[string]string{}
	rt.keepFailures(failed, map[string]bool{}, nil, app)

	// rolloutWithin drains <-done and does not panic when app.Node is nil.
	was := applyLimit
	applyLimit = 20 * time.Millisecond
	defer func() { applyLimit = was }()

	unblock := make(chan struct{})
	defer close(unblock)
	_, err := rt.rolloutWithin(context.Background(), app, func(ctx context.Context) (plugins.RolloutResult, error) {
		<-ctx.Done()
		return plugins.RolloutResult{}, ctx.Err()
	})
	if err == nil || !strings.Contains(err.Error(), "did not finish loading") {
		t.Fatalf("unexpected rolloutWithin err: %v", err)
	}
}
