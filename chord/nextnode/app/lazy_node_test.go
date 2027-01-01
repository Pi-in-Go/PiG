package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

func TestLazyNodeStartsWithoutNodeAndSupportsBackupDataOps(t *testing.T) {
	t.Setenv("PIG_NODE", filepath.Join(t.TempDir(), "no-node"))
	t.Setenv("PATH", "/usr/bin:/bin")

	root := t.TempDir()
	dataDir := t.TempDir()
	workerKind, err := contracts.NewHostKind("session", contracts.Prop("session", contracts.Str()))
	if err != nil {
		t.Fatal(err)
	}
	app, err := StartServer(AppOptions{
		Name:     "lazy-test",
		DataDir:  dataDir,
		Root:     root,
		LazyNode: true,
		API:      AppAPI{Name: "@test/app", Versions: []string{"v1"}},
		Kinds: []AppKindEntry{
			{Name: "server", Kind: AppKind{Platform: model.PlatformNode}},
			{Name: "worker", Kind: AppKind{Platform: model.PlatformNode}},
		},
		Principal: AppPrincipals{
			Server: delta.JsonObjectOf("kind", "server"),
			Owner:  delta.JsonObjectOf("kind", "owner"),
			Worker: func(a contracts.Address) data.Principal { return delta.JsonObjectOf("kind", "worker", "key", a.Key) },
		},
		Workers: []AppWorkerKind{{
			Kind:      workerKind,
			Entry:     os.Args[0],
			Facet:     "worker",
			Start:     func(a contracts.Address, _ context.Context) (delta.JsonValue, error) { return delta.JsonObjectOf("key", a.Key), nil },
			Authorize: func(data.Principal, contracts.Address) bool { return true },
		}},
	}, context.Background())
	if err != nil {
		t.Fatalf("StartServer with LazyNode and no Node: %v", err)
	}
	t.Cleanup(func() {
		_ = app.Close(context.Background())
		_ = app.Wait(context.Background())
	})
	if app.Node != nil {
		t.Fatal("expected app.Node == nil with no server plugins")
	}

	// ExportData, ImportData, DeleteData must work cleanly without Node.
	addr := workerKind.Address(delta.JsonObjectOf("session", "s1"))
	wdir := WorkerDirectory(app.DataDir, addr)
	if err := os.MkdirAll(filepath.Join(wdir, "files"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wdir, "files", "hello.txt"), []byte("no-node-backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "s1.tar")
	if err := app.ExportData(addr, archive, context.Background()); err != nil {
		t.Fatalf("ExportData without Node: %v", err)
	}
	addr2 := workerKind.Address(delta.JsonObjectOf("session", "s2"))
	if err := app.ImportData(archive, addr2, context.Background()); err != nil {
		t.Fatalf("ImportData without Node: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(WorkerDirectory(app.DataDir, addr2), "files", "hello.txt"))
	if err != nil || string(got) != "no-node-backup" {
		t.Fatalf("imported file = %q, %v; want no-node-backup", string(got), err)
	}
	if err := app.DeleteData(addr2, context.Background()); err != nil {
		t.Fatalf("DeleteData without Node: %v", err)
	}
	if Exists(WorkerDirectory(app.DataDir, addr2)) {
		t.Fatal("expected DeleteData to remove s2 worker directory")
	}
}

// TestLazyNodeLatePluginSeesExactSameHostContractsAsStartup verifies that a JS server plugin
// enabled late via ApplyChanges (0->1 Node start) observes the exact same App.Host Go facets,
// Bridged facets, NodeCore facets, and API modules as one enabled at startup, and that
// OnNodeStarted / OnNodeStopped fire symmetrically.
func TestLazyNodeLatePluginSeesExactSameHostContractsAsStartup(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not on PATH")
	}
	hostContract, err := contracts.Remote("test.lazy.host-contract", contracts.RemoteDeclaration{
		Version:     1,
		Params:      contracts.Params{},
		HostAddress: func(*delta.JsonObject) (contracts.Address, error) { return Server.Address(nil), nil },
		State:       []contracts.RemoteStateEntry{contracts.StateEntry("tag", contracts.Str())},
	})
	if err != nil {
		t.Fatal(err)
	}
	probeReport, err := contracts.Remote("test.lazy.probe-report", contracts.RemoteDeclaration{
		Version:     1,
		Params:      contracts.Params{},
		HostAddress: func(*delta.JsonObject) (contracts.Address, error) { return Server.Address(nil), nil },
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("appName", contracts.Str()),
			contracts.StateEntry("hostTag", contracts.Str()),
			contracts.StateEntry("nodeCoreTag", contracts.Str()),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	tmp := t.TempDir()
	apiPath := filepath.Join(tmp, "v1.mjs")
	apiSrc := `export * from "@earendil-works/chord";
import { hostKind, local, remote, str, unknown } from "@earendil-works/chord";
export const Server = hostKind("server");
export const AppInfo = local("chord.app.info", { version: 2, params: {}, members: { dataDir: str(), name: str(), version: str(), owner: unknown() } });
export const HostContract = remote("test.lazy.host-contract", { version: 1, params: {}, hostAddress: () => Server(), state: { tag: str() } });
export const NodeBridge = local("test.lazy.node-bridge", { version: 1, params: {}, members: { bridge: str() } });
export const ProbeReport = remote("test.lazy.probe-report", { version: 1, params: {}, hostAddress: () => Server(), state: { appName: str(), hostTag: str(), nodeCoreTag: str() } });
`
	if err := os.WriteFile(apiPath, []byte(apiSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	nodeCorePath := filepath.Join(tmp, "node-core.mjs")
	nodeCoreSrc := `import { constant, defineFacet, local, str } from "@earendil-works/chord";
const NodeBridge = local("test.lazy.node-bridge", { version: 1, params: {}, members: { bridge: str() } });
export default defineFacet((host) => {
	host.serve(NodeBridge, () => ({ bridge: constant("bridge-v1") }));
});
`
	if err := os.WriteFile(nodeCorePath, []byte(nodeCoreSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	pluginServerSrc := `import { defineFacet, AppInfo, HostContract, NodeBridge, ProbeReport } from "@test/app/v1";
export default defineFacet((host) => {
	host.serve(ProbeReport, (_params, _principal, self) => {
		const info = self.get(AppInfo, {});
		const hc = self.get(HostContract, {});
		const nb = self.get(NodeBridge, {});
		return {
			appName: info.name,
			hostTag: hc.tag,
			nodeCoreTag: nb.bridge,
		};
	});
});
`
	writeProbePlugin := func(dir string) {
		pdir := filepath.Join(dir, "probe")
		if err := os.MkdirAll(pdir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(pdir, "package.json"), []byte(`{"name":"@test/probe","version":"0.1.0","type":"module"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(pdir, "server.ts"), []byte(pluginServerSrc), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	readProbe := func(a *App) (string, string, string) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		ref, err := a.Host.Get(ctx, probeReport, delta.NewJsonObject(0), host.GetOptions{})
		if err != nil {
			t.Fatalf("Host.Get(ProbeReport): %v", err)
		}
		defer ref.Release()
		v1, err := ref.Member("appName").Value()
		if err != nil {
			t.Fatalf("appName: %v", err)
		}
		v2, err := ref.Member("hostTag").Value()
		if err != nil {
			t.Fatalf("hostTag: %v", err)
		}
		v3, err := ref.Member("nodeCoreTag").Value()
		if err != nil {
			t.Fatalf("nodeCoreTag: %v", err)
		}
		return v1.(string), v2.(string), v3.(string)
	}
	hostFacet := host.HostFacet{
		Name: "test.lazy.host-facet",
		Facet: host.DefineFacet(func(h host.FacetHost, _ host.FacetSelf) error {
			return h.Serve(hostContract, func(_ *delta.JsonObject, _ data.Principal, self host.Self) (contracts.MembersImplementation, error) {
				return contracts.MembersImplementation{
					State: map[string]chord.Watchable[delta.JsonValue]{"tag": constantMember(self, "go-host-v1")},
				}, nil
			}, host.ServeOptions{})
		}),
	}
	makeOpts := func(root, dataDir, pluginsDir string, started, stopped *atomic.Int32) AppOptions {
		return AppOptions{
			Name:          "bridge-parity",
			DataDir:       dataDir,
			Root:          root,
			RootInstalled: true,
			PluginsDir:    pluginsDir,
			LazyNode:      true,
			NodeCore:      []plugins.CoreFacet{{Name: "test.lazy.node-bridge", Module: nodeCorePath}},
			Facets:        []host.HostFacet{hostFacet},
			OnNodeStarted: func(*plugins.NodeHost) { started.Add(1) },
			OnNodeStopped: func(*plugins.NodeHost) { stopped.Add(1) },
			API: AppAPI{
				Name:     "@test/app",
				Versions: []string{"v1"},
				Modules:  plugins.HostPackages{"@test/app/v1": apiPath},
			},
			Kinds: []AppKindEntry{{Name: "server", Kind: AppKind{Platform: model.PlatformNode}}},
			Principal: AppPrincipals{
				Server: delta.JsonObjectOf("kind", "server"),
				Owner:  delta.JsonObjectOf("kind", "owner"),
			},
		}
	}

	// 1. Plugin enabled at startup.
	var s1, e1 atomic.Int32
	pluginsDir1 := t.TempDir()
	writeProbePlugin(pluginsDir1)
	app1, err := StartServer(makeOpts(t.TempDir(), t.TempDir(), pluginsDir1, &s1, &e1), context.Background())
	if err != nil {
		t.Fatalf("StartServer (startup plugin): %v", err)
	}
	t.Cleanup(func() { _ = app1.Close(context.Background()); _ = app1.Wait(context.Background()) })
	wantApp, wantHost, wantCore := readProbe(app1)
	if wantApp != "bridge-parity" || wantHost != "go-host-v1" || wantCore != "bridge-v1" {
		t.Fatalf("startup probe = (%q, %q, %q), want (bridge-parity, go-host-v1, bridge-v1)", wantApp, wantHost, wantCore)
	}

	// 2. Plugin enabled late via Apply (0->1 Node start), then removed (1->0 Node stop).
	var s2, e2 atomic.Int32
	pluginsDir2 := t.TempDir()
	app2, err := StartServer(makeOpts(t.TempDir(), t.TempDir(), pluginsDir2, &s2, &e2), context.Background())
	if err != nil {
		t.Fatalf("StartServer (empty): %v", err)
	}
	t.Cleanup(func() { _ = app2.Close(context.Background()); _ = app2.Wait(context.Background()) })
	if app2.Node != nil || s2.Load() != 0 {
		t.Fatalf("expected no Node at startup, got node=%v started=%d", app2.Node, s2.Load())
	}

	writeProbePlugin(pluginsDir2)
	step, err := app2.ServerStep()
	if err != nil {
		t.Fatal(err)
	}
	built, err := app2.Plugins.Component.Build([]string{"@test/probe"}, context.Background())
	if err != nil {
		t.Fatalf("Build late plugin: %v", err)
	}
	if _, err := app2.Plugins.Component.Rollout([]plugins.RolloutStep{step}, built, context.Background()); err != nil {
		t.Fatalf("Rollout late plugin: %v", err)
	}
	if app2.Node == nil || s2.Load() != 1 {
		t.Fatalf("expected OnNodeStarted=1 and Node!=nil, got node=%v started=%d", app2.Node, s2.Load())
	}
	gotApp, gotHost, gotCore := readProbe(app2)
	if gotApp != wantApp || gotHost != wantHost || gotCore != wantCore {
		t.Fatalf("late probe = (%q, %q, %q), want startup (%q, %q, %q)", gotApp, gotHost, gotCore, wantApp, wantHost, wantCore)
	}

	// Remove plugin -> Node stops and OnNodeStopped fires.
	if err := os.RemoveAll(filepath.Join(pluginsDir2, "probe")); err != nil {
		t.Fatal(err)
	}
	built2, err := app2.Plugins.Component.Build([]string{"@test/probe"}, context.Background())
	if err != nil {
		t.Fatalf("Build removal: %v", err)
	}
	if _, err := app2.Plugins.Component.Rollout([]plugins.RolloutStep{step}, built2, context.Background()); err != nil {
		t.Fatalf("Rollout removal: %v", err)
	}
	if app2.Node != nil || e2.Load() != 1 {
		t.Fatalf("expected OnNodeStopped=1 and Node==nil, got node=%v stopped=%d", app2.Node, e2.Load())
	}
}
