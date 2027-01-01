package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
)

func TestLazyServerConcurrentFirstRolloutsOwnOneProcess(t *testing.T) {
	var mu sync.Mutex
	var starts []*plugins.NodeHost
	s := startTestApp(t, nil, func(o *AppOptions) {
		o.LazyNode = true
		o.OnNodeStarted = func(n *plugins.NodeHost) { mu.Lock(); defer mu.Unlock(); starts = append(starts, n) }
	})
	writePlugin(t, s.root, "echo", "@test/echo", map[string]string{"server.ts": echoServer})
	component := s.app.Plugins.Component
	built, err := component.Build([]string{"@test/echo"}, background)
	if err != nil {
		t.Fatal(err)
	}
	step, err := s.app.ServerStep()
	if err != nil {
		t.Fatal(err)
	}
	ready, done := make(chan struct{}), make(chan error, 2)
	for range 2 {
		go func() {
			<-ready
			res, err := component.Rollout([]plugins.RolloutStep{step}, built, background)
			if res.Stopped != nil {
				err = res.Stopped.Error
			}
			done <- err
		}()
	}
	close(ready)
	for range 2 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	closeAndWait(t, s.app)
	for _, n := range starts {
		select {
		case <-n.Exited():
		default:
			t.Error("process survived app.Close")
			_ = n.Close(background)
		}
	}
	if len(starts) != 1 {
		t.Fatalf("concurrent first rollouts started %d processes", len(starts))
	}
}

func TestLazyServerDrainsLastCallBeforeStop(t *testing.T) {
	entered := make(chan struct{})
	var once sync.Once
	s := startTestApp(t, map[string]map[string]string{"delayed": {"server.ts": `import {defineFacet,remote,hostKind,method,str} from "@test/app/v1";
 const Server=hostKind("server");const Echo=remote("test.delayed",{version:1,params:{},hostAddress:()=>Server(),methods:{echo:method(str(),str())}});
 export default defineFacet(host=>host.serve(Echo,()=>({echo:async arg=>{console.error("entered-call");await new Promise(resolve=>setTimeout(resolve,500));return arg}})));`}}, func(o *AppOptions) {
		o.LazyNode = true
		o.Node.OnOutput = func(_ plugins.NodeStream, b []byte) {
			if strings.Contains(string(b), "entered-call") {
				once.Do(func() { close(entered) })
			}
		}
	})
	typ := mustRemote("test.delayed", contracts.RemoteDeclaration{Version: 1, Params: contracts.Params{}, HostAddress: func(*delta.JsonObject) (contracts.Address, error) { return Server.Address(nil), nil }, Methods: []contracts.RemoteMethodEntry{contracts.Meth("echo", contracts.NewMethod(contracts.Str(), contracts.Str()))}})
	ctx, cancel := context.WithTimeout(background, 10*time.Second)
	defer cancel()
	ref, err := s.app.Host.Get(ctx, typ, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer ref.Release()
	done := make(chan error, 1)
	go func() {
		got, err := ref.Call("echo", "delivered", ctx)
		if err == nil && got != "delivered" {
			err = errors.New("wrong reply")
		}
		done <- err
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("plugin never entered call")
	}
	if err := os.RemoveAll(filepath.Join(s.root, "delayed")); err != nil {
		t.Fatal(err)
	}
	built, err := s.app.Plugins.Component.Build([]string{"@test/delayed"}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	step, err := s.app.ServerStep()
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.app.Plugins.Component.Rollout([]plugins.RolloutStep{step}, built, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Stopped != nil {
		t.Fatal(res.Stopped.Error)
	}
	if s.app.currentNode() != nil {
		t.Fatal("host did not stop")
	}
	if err := <-done; err != nil {
		t.Fatalf("lost running call: %v", err)
	}
}

func TestLazyServerCloseDuringFirstLoad(t *testing.T) {
	entered := make(chan struct{})
	var once sync.Once
	s := startTestApp(t, nil, func(o *AppOptions) {
		o.LazyNode = true
		o.Node.OnOutput = func(_ plugins.NodeStream, b []byte) {
			if strings.Contains(string(b), "entered-load") {
				once.Do(func() { close(entered) })
			}
		}
	})
	writePlugin(t, s.root, "echo", "@test/echo", map[string]string{"server.ts": `console.error("entered-load");Atomics.wait(new Int32Array(new SharedArrayBuffer(4)),0,0,500);` + echoServer})
	c := s.app.Plugins.Component
	built, err := c.Build([]string{"@test/echo"}, background)
	if err != nil {
		t.Fatal(err)
	}
	step, err := s.app.ServerStep()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); _, _ = c.Rollout([]plugins.RolloutStep{step}, built, background) }()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("plugin never entered load")
	}
	closeAndWait(t, s.app)
	<-done
	if n := s.app.currentNode(); n != nil {
		select {
		case <-n.Exited():
		default:
			_ = n.Close(background)
			t.Fatal("late load survived Close")
		}
	}
}
func TestLazyServerCannotSkipRequiredFailures(t *testing.T) {
	for _, files := range []map[string]string{{"server.ts": "export default ("}, {"package.json": "{"}} {
		opts, _ := testOptions(t, func(o *AppOptions) { o.LazyNode = true })
		writePlugin(t, opts.Root, "broken", "@test/broken", files)
		app, err := StartServer(opts, background)
		if app != nil {
			closeAndWait(t, app)
		}
		if _, ok := errors.AsType[*plugins.PluginError](err); !ok {
			t.Errorf("required failure %v: %v", files, err)
		}
	}
}

func lazyProject(t *testing.T) func(*AppOptions) {
	return func(o *AppOptions) {
		projectOptions(t)(o)
		o.LazyNode = true
		o.Workers[0].Env["CHORD_TEST_LAZY_WORKER"] = "1"
	}
}

func TestLazyWorkerProtectsAndExportsPluginStore(t *testing.T) {
	s := startTestApp(t, map[string]map[string]string{"notes": notesPlugin}, lazyProject(t))
	p := holdNotes(t, s, "p1")
	defer p.Release()
	write(t, p, "kept")
	addr := project.Address(delta.JsonObjectOf("id", "p1"))
	file := filepath.Join(WorkerDirectory(s.dataDir, addr), archiveStore)
	if info, err := os.Stat(file); err != nil {
		t.Fatal(err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Errorf("worker plugin store mode %o", info.Mode().Perm())
	}
	_, err := s.app.Host.Root(func(ctx host.Ctx) (any, error) {
		return ctx.Get(HostData, delta.JsonObjectOf("address", AddressParam(addr)), host.GetOptions{})
	}, background, host.RootOptions{Principal: testOwner})
	if ce, ok := errors.AsType[*data.ChordError](err); !ok || ce.Code != data.CodeForbidden {
		t.Fatalf("owner access: %v", err)
	}
	archive := filepath.Join(t.TempDir(), "copy.tar")
	if err := s.app.ExportData(addr, archive, background); err != nil {
		t.Fatal(err)
	}
	if err := s.app.ImportData(archive, project.Address(delta.JsonObjectOf("id", "p2")), background); err != nil {
		t.Fatal(err)
	}
	p2 := holdNotes(t, s, "p2")
	defer p2.Release()
	if got := member(t, p2, "text"); got != "kept" {
		t.Fatalf("copied text %v", got)
	}
}

func TestLazyWorkerWithoutNodeKeepsKitAvailable(t *testing.T) {
	s := startTestApp(t, nil, func(o *AppOptions) {
		lazyProject(t)(o)
		o.Workers[0].Env["PIG_NODE"] = filepath.Join(t.TempDir(), "missing")
		o.Workers[0].IdleMs = func() time.Duration { return 200 * time.Millisecond }
	})
	writePlugin(t, s.app.pluginsDir, "notes", "@test/notes", notesPlugin)
	component := s.app.Plugins.Component
	built, err := component.Build([]string{"@test/notes"}, background)
	if err != nil {
		t.Fatal(err)
	}
	workers := s.app.Workers["project"]
	if _, err := component.Rollout([]plugins.RolloutStep{workers.Step("project")}, built, background); err != nil {
		t.Fatal(err)
	}
	addr := project.Address(delta.JsonObjectOf("id", "missing"))
	ctx, cancel := context.WithTimeout(background, 10*time.Second)
	defer cancel()
	ref, err := s.app.Host.Get(ctx, HostData, delta.JsonObjectOf("address", AddressParam(addr)), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.app.ExportData(addr, filepath.Join(t.TempDir(), "data.tar"), ctx); err != nil {
		t.Fatal(err)
	}
	ref.Release()
	awaitStatus(t, workers, addr.Key, func(status string) bool { return status == "" })
}
