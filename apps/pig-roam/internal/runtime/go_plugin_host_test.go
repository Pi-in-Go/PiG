// SPDX-License-Identifier: MIT

package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	chordhost "github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/sdk"
)

func testGoPluginContract(t testing.TB) *contracts.Contract {
	t.Helper()
	c, err := contracts.Remote("roam.runtime.test.echo", contracts.RemoteDeclaration{
		Version: 1,
		Params:  contracts.Params{contracts.Prop("plugin", contracts.Str())},
		HostAddress: func(params *delta.JsonObject) (contracts.Address, error) {
			name, _ := params.Value("plugin").(string)
			return sdk.GoPluginAddress(name), nil
		},
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("status", contracts.Str()),
		},
		Methods: []contracts.RemoteMethodEntry{
			contracts.Meth("echo", contracts.NewMethod(
				contracts.Obj(contracts.Prop("text", contracts.Str())),
				contracts.Obj(contracts.Prop("reply", contracts.Str())),
			)),
		},
	})
	if err != nil {
		t.Fatalf("declare echo contract: %v", err)
	}
	return c
}

// TestHelperRuntimeGoPlugin serves as a compiled standalone Go Roam plugin
// subprocess when invoked with PIG_ROAM_GO_PLUGIN_HELPER=1.
func TestHelperRuntimeGoPlugin(t *testing.T) {
	if os.Getenv("PIG_ROAM_GO_PLUGIN_HELPER") != "1" {
		return
	}
	pluginName := os.Getenv("PIG_ROAM_GO_PLUGIN_NAME")
	if pluginName == "" {
		pluginName = "go-echo"
	}

	echoContract := testGoPluginContract(t)
	facet := sdk.DefineFacet(func(h sdk.FacetHost, _ sdk.FacetSelf) error {
		return h.Serve(echoContract, func(_ *delta.JsonObject, _ data.Principal, _ sdk.Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"status": sdk.Constant("ready-without-node"),
				},
				Methods: map[string]contracts.MethodFunction{
					"echo": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						text := ""
						if obj, ok := args.(*delta.JsonObject); ok {
							text, _ = obj.Value("text").(string)
						}
						out := delta.NewJsonObject(1)
						out.Set("reply", "go-plugin:"+text)
						return out, nil
					},
				},
			}, nil
		}, sdk.ServeOptions{})
	})

	webFS := fstest.MapFS{
		"index.html": {Data: []byte("<html><body><h1>Go Echo Plugin UI</h1></body></html>")},
		"app.js":     {Data: []byte("window.__goEcho = true;")},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := sdk.RunStdio(ctx, sdk.Plugin{
		Manifest: sdk.Manifest{
			Name:        pluginName,
			Version:     "0.2.0",
			Description: "Zero-Node test Go plugin",
			WebFS:       webFS,
		},
		Facet: facet,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "helper RunStdio: %v\n", err)
		os.Exit(1)
	}
	os.Exit(0)
}

func TestDiscoverGoPluginsOnDisk(t *testing.T) {
	t.Parallel()

	root := t.TempDir()

	// 1. Manifest layout (pig-roam-plugin.json with runtime=go + binary).
	manifestDir := filepath.Join(root, "alpha-dir")
	if err := os.MkdirAll(manifestDir, 0o755); err != nil {
		t.Fatal(err)
	}
	binFile := filepath.Join(manifestDir, "my-bin")
	if err := os.WriteFile(binFile, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifestJSON, _ := json.Marshal(GoPluginManifest{
		Name:    "alpha-go",
		Version: "1.2.3",
		Runtime: "go",
		Binary:  "my-bin",
		Args:    []string{"--flag"},
	})
	if err := os.WriteFile(filepath.Join(manifestDir, GoPluginManifestFile), manifestJSON, 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Executable pig-roam-plugin / pig-roam-plugin.exe layout.
	execDir := filepath.Join(root, "beta-exec")
	if err := os.MkdirAll(execDir, 0o755); err != nil {
		t.Fatal(err)
	}
	defaultBin := filepath.Join(execDir, goPluginDefaultBinaryName)
	if err := os.WriteFile(defaultBin, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 3. Source layout (plugin.go + go.mod).
	srcDir := filepath.Join(root, "gamma-src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "plugin.go"), []byte("package main\nfunc main(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "go.mod"), []byte("module example.com/gamma\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 4. Non-Go (JS) plugin should NOT be classified as Go.
	jsDir := filepath.Join(root, "delta-js")
	if err := os.MkdirAll(jsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jsDir, "package.json"), []byte(`{"name":"@user/delta-js"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	found := discoverGoPluginsOnDisk(root)
	if len(found) != 3 {
		t.Fatalf("discovered %d Go plugins, want 3: %+v", len(found), found)
	}

	byName := map[string]DiscoveredGoPlugin{}
	for _, p := range found {
		byName[p.Name] = p
	}
	if a, ok := byName["alpha-go"]; !ok || a.BinaryPath != binFile || len(a.Args) != 1 || a.Args[0] != "--flag" || a.Error != "" {
		t.Fatalf("alpha-go = %+v", a)
	}
	if b, ok := byName["beta-exec"]; !ok || b.BinaryPath != defaultBin || b.NeedsBuild || b.Error != "" {
		t.Fatalf("beta-exec = %+v", b)
	}
	if g, ok := byName["gamma-src"]; !ok || !g.NeedsBuild || g.Error != "" {
		t.Fatalf("gamma-src = %+v", g)
	}

	// Verify discoverPluginsOnDisk marks Go plugins with Runtime: "go" and leaves JS plugins without it.
	all := discoverPluginsOnDisk(t.TempDir(), root, nil, nil)
	runtimes := map[string]string{}
	for _, p := range all {
		runtimes[p.Name] = p.Runtime
	}
	if runtimes["alpha-go"] != "go" || runtimes["beta-exec"] != "go" || runtimes["gamma-src"] != "go" {
		t.Fatalf("expected Runtime=go for Go plugins, got %+v", runtimes)
	}
	if runtimes["@user/delta-js"] != "" {
		t.Fatalf("expected empty Runtime for JS plugin, got %q", runtimes["@user/delta-js"])
	}
}

func TestGoPluginLifecycleZeroNode(t *testing.T) {
	// Ensure zero Node.js is needed by running with DisableChord: true (no Node runtime)
	// and a real compiled Go plugin subprocess (using os.Args[0] test helper).
	t.Setenv("PIG_ROAM_GO_PLUGIN_HELPER", "1")
	t.Setenv("PIG_ROAM_GO_PLUGIN_NAME", "go-echo")

	tmp := t.TempDir()
	dataDir := filepath.Join(tmp, "instance")
	userPluginsDir := filepath.Join(dataDir, "plugins")
	pluginDir := filepath.Join(userPluginsDir, "go-echo-dir")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Point manifest binary at os.Args[0] with -test.run=^TestHelperRuntimeGoPlugin$.
	manifest := GoPluginManifest{
		Name:        "go-echo",
		Version:     "0.2.0",
		Description: "Zero-Node pure Go plugin",
		Runtime:     "go",
		Binary:      os.Args[0],
		Args:        []string{"-test.run=^TestHelperRuntimeGoPlugin$"},
	}
	rawManifest, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, GoPluginManifestFile), rawManifest, 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	rt, err := Start(ctx, Options{
		Name:         "go-plugin-zero-node",
		DataDir:      dataDir,
		HomeDir:      tmp,
		DisableChord: true, // Zero Node.js!
		Minimal:      true,
	})
	if err != nil {
		t.Fatalf("Runtime.Start: %v", err)
	}

	// 1. Verify ListPlugins() reports go-echo with Runtime: "go" and Status: "clean".
	plugins := rt.ListPlugins()
	var found *PluginInfo
	for i := range plugins {
		if plugins[i].Name == "go-echo" {
			found = &plugins[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("go-echo not found in ListPlugins(): %+v", plugins)
	}
	if found.Runtime != "go" {
		t.Fatalf("go-echo Runtime = %q, want %q", found.Runtime, "go")
	}
	if found.Status != "clean" {
		t.Fatalf("go-echo Status = %q (error=%q), want clean", found.Status, found.Error)
	}

	// 2. Verify live RemotePlugin process and Chord protocol v6 RPC + state read.
	gpHost := rt.GoPluginHost()
	if gpHost == nil {
		t.Fatal("GoPluginHost() is nil")
	}
	remote, ok := gpHost.Plugin("go-echo")
	if !ok || remote == nil {
		t.Fatal("expected running RemotePlugin for go-echo")
	}

	echoContract := testGoPluginContract(t)
	params := delta.NewJsonObject(1)
	params.Set("plugin", "go-echo")
	ref, err := gpHost.Host().Get(ctx, echoContract, params, chordhost.GetOptions{})
	if err != nil {
		t.Fatalf("Host.Get echo contract: %v", err)
	}
	defer ref.Release()

	statusVal, err := ref.Member("status").Value()
	if err != nil {
		t.Fatalf("read status state: %v", err)
	}
	if statusVal != "ready-without-node" {
		t.Fatalf("status = %v, want %q", statusVal, "ready-without-node")
	}

	callArgs := delta.NewJsonObject(1)
	callArgs.Set("text", "hello-v6")
	reply, err := ref.Call("echo", callArgs, ctx)
	if err != nil {
		t.Fatalf("Call echo: %v", err)
	}
	replyObj, ok := reply.(*delta.JsonObject)
	if !ok || replyObj.Value("reply") != "go-plugin:hello-v6" {
		t.Fatalf("echo reply = %v, want go-plugin:hello-v6", reply)
	}

	// 3. Verify static embedded WebFS asset serving under /api/go-plugins/<name>/.
	handler := rt.GoPluginHandler()

	recIndex := httptest.NewRecorder()
	handler.ServeHTTP(recIndex, httptest.NewRequest(http.MethodGet, "/api/go-plugins/go-echo/", nil))
	if recIndex.Code != http.StatusOK {
		t.Fatalf("GET /api/go-plugins/go-echo/ = %d, want 200 (body=%q)", recIndex.Code, recIndex.Body.String())
	}
	if !strings.Contains(recIndex.Body.String(), "Go Echo Plugin UI") {
		t.Fatalf("index body = %q, want Go Echo Plugin UI", recIndex.Body.String())
	}

	recJS := httptest.NewRecorder()
	handler.ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "/api/go-plugins/go-echo/app.js", nil))
	if recJS.Code != http.StatusOK || !strings.Contains(recJS.Body.String(), "__goEcho") {
		t.Fatalf("GET /api/go-plugins/go-echo/app.js = %d %q", recJS.Code, recJS.Body.String())
	}

	// Also verify directory-name alias works.
	recByDir := httptest.NewRecorder()
	handler.ServeHTTP(recByDir, httptest.NewRequest(http.MethodGet, "/api/go-plugins/go-echo-dir/app.js", nil))
	if recByDir.Code != http.StatusOK {
		t.Fatalf("GET /api/go-plugins/go-echo-dir/app.js = %d, want 200", recByDir.Code)
	}

	// 4. Verify Runtime.Apply succeeds with zero Node.js when Go plugins exist.
	applyRes, applyErr := rt.Apply(ctx)
	if applyErr != nil || !applyRes.OK {
		t.Fatalf("Runtime.Apply (zero-node Go plugins): err=%v res=%+v", applyErr, applyRes)
	}

	// 5. Verify clean shutdown on Runtime.Close() stops the Go plugin subprocess.
	if err := rt.Close(ctx); err != nil {
		t.Fatalf("Runtime.Close: %v", err)
	}
	select {
	case <-remote.Exited():
	case <-time.After(5 * time.Second):
		t.Fatalf("Go plugin process did not exit after Runtime.Close() on %s", goruntime.GOOS)
	}
}
