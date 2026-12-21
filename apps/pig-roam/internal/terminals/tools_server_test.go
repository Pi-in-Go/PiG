package terminals

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"
	"github.com/Pi-in-Go/PiG/durable"
)

func TestTerminalToolsFacet(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	env := newTerminalsEnv(t)
	loc := harness.Location{Machine: env.machine, Folder: "/work"}
	locations := fakeLocations{locs: SessionLocations{Session: &loc}}
	addr := base.ServerAddress()
	server, err := host.CreateHost(host.HostOptions{
		Address: &addr, Principal: base.ServerPrincipalValue, PrincipalKey: base.PrincipalKeyFunc,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close(ctx)
	facet := TerminalToolsFacet(env.world, env.host.Published(), locations)
	report, err := server.Load([]host.HostFacet{{Name: PluginName, Facet: facet}}, ctx)
	if err != nil || len(report.Failed) != 0 {
		t.Fatalf("load terminal tools: %v, failed: %+v", err, report.Failed)
	}
	connect := func(session base.SessionId) host.Host {
		t.Helper()
		addr := base.SessionAddress(session)
		principal := base.WorkerPrincipal(session)
		worker, err := host.CreateHost(host.HostOptions{
			Address: &addr, Principal: principal, PrincipalKey: base.PrincipalKeyFunc,
		})
		if err != nil {
			t.Fatal(err)
		}
		report, err := worker.Load([]host.HostFacet{
			{Name: "p4.worker", Facet: base.WorkerCoreFacet(&base.WorkerRuntime{Host: worker, Session: session})},
			{Name: "p4.harness", Facet: harness.HarnessWorkerFacet()},
			{Name: PluginName, Facet: WorkerFacet()},
		}, ctx)
		if err != nil || len(report.Failed) != 0 {
			t.Fatalf("worker: %v %+v", err, report.Failed)
		}
		up, down := link.MemoryLinkPair()
		if err := worker.Connect(up, host.LinkOptions{Principal: base.ServerPrincipalValue, Trusted: true}, ctx); err != nil {
			t.Fatal(err)
		}
		if err := server.Accept(down, host.LinkOptions{Principal: principal, Trusted: true}, ctx); err != nil {
			t.Fatal(err)
		}
		return worker
	}
	other := workerClient{host: connect("other"), session: env.session}
	defer other.host.Close(ctx)
	if _, err := other.List(ctx); !isChordCode(err, data.CodeForbidden) {
		t.Fatalf("another worker listing the live session: %v", err)
	}
	client := workerClient{host: connect(env.session), session: env.session}
	defer client.host.Close(ctx)
	if _, err := client.Open(ctx, ToolsOpenArgs{Key: "elsewhere", Location: harness.Location{Machine: "other", Folder: "/work"}}); !isChordCode(err, data.CodeInvalid) {
		t.Fatalf("open outside the session's machines: %v", err)
	}
	name := "demo"
	opened, err := client.Open(ctx, ToolsOpenArgs{Key: "open", Location: loc, Name: &name})
	if err != nil || !opened.Running || opened.Window != 1 {
		t.Fatalf("open: %+v, %v", opened, err)
	}
	// Execute through the actual extension composed for this worker; a
	// directly constructed client alone wouldn't catch registry mismatches.
	reg, err := client.host.Registry(ctx, base.EraseRegistry(harness.HarnessPluginsRegistry), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ext := reg.Value().(harness.PluginsMap)[PluginID("agent")].Value.Extension
	if ext == nil {
		t.Fatal("terminal tools unavailable to session agents")
	}
	list, err := workerTool(t, ext, ListTool).Execute(ctx, map[string]any{}, terminalInvocation{conversation: 1, task: 1})
	if err != nil {
		t.Fatal(err)
	}
	result, err := durable.FromJsonValue[struct {
		Windows []ListedWindow `json:"windows"`
	}](list.StructuredOutput)
	windows := result.Windows
	if err != nil || len(windows) != 1 || windows[0].Terminal != opened.Terminal || windows[0].Location != loc || windows[0].Name != name || windows[0].Opener != "agent" {
		t.Fatalf("list: %+v, %v", windows, err)
	}
	byName := WindowTarget{Kind: "window", WindowName: &name}
	byNumber := WindowTarget{Kind: "window", WindowNum: &opened.Window}
	byID := WindowTarget{Kind: "terminal", Terminal: opened.Terminal}
	kept := env.host.Find(env.session, opened.Terminal).Row().Kept
	env.daemon.emitOutput(kept, []byte("ready"))
	send := ToolsSendArgs{Key: "send", Target: byName, Keys: []string{"hello"}}
	for range 2 {
		if sent, err := client.Send(ctx, send); err != nil || sent.Output != "ready" {
			t.Fatalf("send: %+v, %v", sent, err)
		}
	}
	proc := env.daemon.procs[kept]
	proc.mu.Lock()
	written := strings.Join(proc.written, "")
	proc.mu.Unlock()
	if written != "hello" {
		t.Fatalf("replayed input: %q", written)
	}
	id, offset, err := client.Cursor(ctx, byNumber)
	if err != nil || id != opened.Terminal || offset != len("ready") {
		t.Fatalf("cursor: %s at %d, %v", id, offset, err)
	}
	env.daemon.emitOutput(kept, []byte(" done"))
	read, err := client.Read(ctx, byID, &offset, &TerminalWait{Until: "match", Pattern: "done", TimeoutMs: 1000})
	if err != nil || read.Output != " done" || read.Waited != WaitedMatch {
		t.Fatalf("read: %+v, %v", read, err)
	}
	window, output, err := client.Capture(ctx, byName, 0)
	if err != nil || window.Terminal != id || output != "ready done" {
		t.Fatalf("capture: %+v %q, %v", window, output, err)
	}
	// The replay names a permitted location, but the stored result now
	// points to a machine not available to these agents.
	running := env.host.Find(env.session, id)
	original := running.Row()
	unreachable := original
	unreachable.Location.Machine = "other"
	running.SetRow(unreachable)
	if replay, err := client.Open(ctx, ToolsOpenArgs{Key: "open", Location: loc}); !isChordCode(err, data.CodeForbidden) || replay.Output != "" {
		t.Fatalf("unauthorized replay: %+v, %v", replay, err)
	}
	running.SetRow(original)
	if number, closed, err := client.Close(ctx, "close", byID); err != nil || number != opened.Window || closed != id {
		t.Fatalf("close: %d %s, %v", number, closed, err)
	}
	if windows, err := client.List(ctx); err != nil || len(windows) != 0 {
		t.Fatalf("after close: %+v, %v", windows, err)
	}

	// Even a reference admitted before archival must stop serving the worker.
	ref, err := client.host.Get(ctx, TerminalToolsContract, delta.JsonObjectOf("session", string(env.session)), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer ref.Release()
	if _, err := env.world.ArchiveWorkspace(things.ServerCaller(), env.world.Pi(), string(env.session), true); err != nil {
		t.Fatal(err)
	}
	if _, err := ref.Call("list", delta.NewJsonObject(0), ctx); !isChordCode(err, data.CodeForbidden) {
		t.Fatalf("archived session still accessible: %v", err)
	}
}
