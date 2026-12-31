// SPDX-License-Identifier: MIT

package runtime

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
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
	"github.com/Pi-in-Go/PiG/chord/next/link"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

func testGoPluginContract(t testing.TB) *contracts.Contract {
	t.Helper()
	c, err := contracts.Remote("roam.runtime.test.echo", contracts.RemoteDeclaration{
		Version: 1,
		Params:  contracts.Params{contracts.Prop("plugin", contracts.Str())},
		HostAddress: func(params *delta.JsonObject) (contracts.Address, error) {
			name, _ := params.Value("plugin").(string)
			return GoPluginAddress(name), nil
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
	facet := chordhost.DefineFacet(func(h chordhost.FacetHost, _ chordhost.FacetSelf) error {
		return h.Serve(echoContract, func(_ *delta.JsonObject, _ data.Principal, _ chordhost.Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"status": chordhost.Expose(state.NewConstant(delta.JsonValue("ready-without-node"))),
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
		}, chordhost.ServeOptions{})
	})

	webFS := fstest.MapFS{
		"index.html": {Data: []byte("<html><body><h1>Go Echo Plugin UI</h1></body></html>")},
		"app.js":     {Data: []byte("window.__goEcho = true;")},
	}
	assetsFacet := chordhost.DefineFacet(func(h chordhost.FacetHost, _ chordhost.FacetSelf) error {
		return h.Serve(GoPluginWebAssetsContract(), func(_ *delta.JsonObject, _ data.Principal, _ chordhost.Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"name":    chordhost.Expose(state.NewConstant(delta.JsonValue(pluginName))),
					"version": chordhost.Expose(state.NewConstant(delta.JsonValue("0.2.0"))),
				},
				Methods: map[string]contracts.MethodFunction{
					"readFile": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						out := delta.NewJsonObject(3)
						out.Set("found", false)
						out.Set("contentType", "")
						out.Set("bodyBase64", "")
						argObj, ok := args.(*delta.JsonObject)
						if !ok {
							return out, nil
						}
						reqPath, _ := argObj.Value("path").(string)
						rel, valid := cleanPluginAssetPath(reqPath)
						if !valid {
							return out, nil
						}
						raw, ct, found := readPluginAssetFromFS(webFS, rel)
						if !found {
							return out, nil
						}
						out.Set("found", true)
						out.Set("contentType", ct)
						out.Set("bodyBase64", base64.StdEncoding.EncodeToString(raw))
						return out, nil
					},
				},
			}, nil
		}, chordhost.ServeOptions{})
	})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	addr := GoPluginAddress(pluginName)
	h, err := chordhost.CreateHost(chordhost.HostOptions{
		Address:   &addr,
		Principal: GoPluginPrincipal(pluginName),
		OnError:   func(chordhost.HostError) {},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "helper CreateHost: %v\n", err)
		os.Exit(1)
	}
	if _, err := h.Load([]chordhost.HostFacet{
		{Name: pluginName, Facet: facet},
		{Name: pluginName + ".assets", Facet: assetsFacet},
	}, ctx); err != nil {
		fmt.Fprintf(os.Stderr, "helper Load: %v\n", err)
		os.Exit(1)
	}
	sl := newPluginStreamLink(os.Stdin, os.Stdout)
	if err := h.Connect(sl, chordhost.LinkOptions{
		Principal: GoPluginHostPrincipal(),
		Trusted:   true,
		Codec:     link.BinaryCodec,
	}, ctx); err != nil {
		fmt.Fprintf(os.Stderr, "helper Connect: %v\n", err)
		os.Exit(1)
	}
	select {
	case <-ctx.Done():
		sl.Close()
	case <-sl.Done():
	}
	closeCtx, closeCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer closeCancel()
	_ = h.Close(closeCtx)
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

func TestDiscoverPolyglotNativePlugins(t *testing.T) {
	t.Parallel()

	root := t.TempDir()

	// 1. Blood source plugin (manifest + package.blood).
	bloodDir := filepath.Join(root, "blood-src")
	if err := os.MkdirAll(bloodDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bloodDir, "package.blood"), []byte("Package { name: \"b\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bloodManifest, _ := json.Marshal(GoPluginManifest{
		Name:    "blood-hello",
		Version: "0.1.0",
		Runtime: "blood",
	})
	if err := os.WriteFile(filepath.Join(bloodDir, GoPluginManifestFile), bloodManifest, 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Rust prebuilt binary plugin.
	rustDir := filepath.Join(root, "rust-bin")
	if err := os.MkdirAll(rustDir, 0o755); err != nil {
		t.Fatal(err)
	}
	rustBin := filepath.Join(rustDir, "roam-rust")
	if err := os.WriteFile(rustBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	rustManifest, _ := json.Marshal(GoPluginManifest{
		Name:    "rust-plugin",
		Runtime: "rust",
		Binary:  "roam-rust",
	})
	if err := os.WriteFile(filepath.Join(rustDir, GoPluginManifestFile), rustManifest, 0o644); err != nil {
		t.Fatal(err)
	}

	// 3. Python command plugin.
	pyDir := filepath.Join(root, "py-cmd")
	if err := os.MkdirAll(pyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pyRunner := filepath.Join(pyDir, "run.sh")
	if err := os.WriteFile(pyRunner, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	pyManifest, _ := json.Marshal(GoPluginManifest{
		Name:    "python-plugin",
		Runtime: "python",
		Command: "./run.sh",
		Args:    []string{"--stdio"},
	})
	if err := os.WriteFile(filepath.Join(pyDir, GoPluginManifestFile), pyManifest, 0o644); err != nil {
		t.Fatal(err)
	}

	// 4. Lisp command plugin.
	lispDir := filepath.Join(root, "lisp-cmd")
	if err := os.MkdirAll(lispDir, 0o755); err != nil {
		t.Fatal(err)
	}
	lispRunner := filepath.Join(lispDir, "lisp-run")
	if err := os.WriteFile(lispRunner, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	lispManifest, _ := json.Marshal(GoPluginManifest{
		Name:    "lisp-plugin",
		Runtime: "lisp",
		Command: "lisp-run",
	})
	if err := os.WriteFile(filepath.Join(lispDir, GoPluginManifestFile), lispManifest, 0o644); err != nil {
		t.Fatal(err)
	}

	found := discoverGoPluginsOnDisk(root)
	if len(found) != 4 {
		t.Fatalf("discovered %d polyglot plugins, want 4: %+v", len(found), found)
	}
	byName := map[string]DiscoveredGoPlugin{}
	for _, p := range found {
		byName[p.Name] = p
	}
	if b := byName["blood-hello"]; b.Runtime != "blood" || !b.NeedsBuild || b.Error != "" {
		t.Fatalf("blood-hello = %+v", b)
	}
	if r := byName["rust-plugin"]; r.Runtime != "rust" || r.BinaryPath != rustBin || r.Error != "" {
		t.Fatalf("rust-plugin = %+v", r)
	}
	if p := byName["python-plugin"]; p.Runtime != "python" || p.BinaryPath != pyRunner || len(p.Args) != 1 || p.Error != "" {
		t.Fatalf("python-plugin = %+v", p)
	}
	if l := byName["lisp-plugin"]; l.Runtime != "lisp" || l.BinaryPath != lispRunner || l.Error != "" {
		t.Fatalf("lisp-plugin = %+v", l)
	}
}

func testBloodPluginContract(t testing.TB) *contracts.Contract {
	t.Helper()
	c, err := contracts.Remote("roam.blood.plugin", contracts.RemoteDeclaration{
		Version: 1,
		Params:  contracts.Params{contracts.Prop("plugin", contracts.Str())},
		HostAddress: func(params *delta.JsonObject) (contracts.Address, error) {
			name, _ := params.Value("plugin").(string)
			return GoPluginAddress(name), nil
		},
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("status", contracts.Str()),
		},
		Methods: []contracts.RemoteMethodEntry{
			contracts.Meth("ping", contracts.NewMethod(
				contracts.Obj(contracts.Prop("text", contracts.Str())),
				contracts.Obj(
					contracts.Prop("reply", contracts.Str()),
					contracts.Prop("runtime", contracts.Str()),
					contracts.Prop("protocol", contracts.Int()),
				),
			)),
			contracts.Meth("info", contracts.NewMethod(
				contracts.Obj(),
				contracts.Obj(
					contracts.Prop("name", contracts.Str()),
					contracts.Prop("version", contracts.Str()),
					contracts.Prop("runtime", contracts.Str()),
					contracts.Prop("protocol", contracts.Int()),
				),
			)),
		},
		Events: []contracts.RemoteEventEntry{
			contracts.EventEntry("heartbeat", contracts.Str()),
		},
	})
	if err != nil {
		t.Fatalf("declare blood plugin contract: %v", err)
	}
	return c
}

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(dst), err)
	}
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read %s: %v", src, err)
	}
	if err := os.WriteFile(dst, raw, 0o644); err != nil {
		t.Fatalf("write %s: %v", dst, err)
	}
}

func TestBloodRoamPluginRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("blood"); err != nil {
		t.Skip("blood compiler not on PATH")
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	sdkSrcDir := filepath.Join(repoRoot, "chord", "sdk-blood")
	exampleDir := filepath.Join(repoRoot, "examples", "roam-blood-plugin")
	if _, err := os.Stat(filepath.Join(exampleDir, "package.blood")); err != nil {
		t.Fatalf("examples/roam-blood-plugin not found at %s: %v", exampleDir, err)
	}

	tmp := t.TempDir()
	// Stage chord/sdk-blood and examples/roam-blood-plugin in an isolated Blood workspace
	// so GoPluginHost discovers, compiles via `blood build`, and runs the real example plugin.
	dstSDK := filepath.Join(tmp, "chord", "sdk-blood")
	copyFile(t, filepath.Join(sdkSrcDir, "package.blood"), filepath.Join(dstSDK, "package.blood"))
	sdkEntries, err := os.ReadDir(filepath.Join(sdkSrcDir, "src"))
	if err != nil {
		t.Fatalf("read sdk-blood/src: %v", err)
	}
	for _, e := range sdkEntries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".blood") || strings.HasSuffix(e.Name(), "_tests.blood") {
			continue
		}
		copyFile(t, filepath.Join(sdkSrcDir, "src", e.Name()), filepath.Join(dstSDK, "src", e.Name()))
	}

	dataDir := filepath.Join(tmp, "instance")
	userPluginsDir := filepath.Join(dataDir, "plugins")
	pluginDir := filepath.Join(userPluginsDir, "roam-blood-plugin")
	copyFile(t, filepath.Join(exampleDir, "pig-roam-plugin.json"), filepath.Join(pluginDir, "pig-roam-plugin.json"))
	copyFile(t, filepath.Join(exampleDir, "src", "main.blood"), filepath.Join(pluginDir, "src", "main.blood"))

	pkgRaw, err := os.ReadFile(filepath.Join(exampleDir, "package.blood"))
	if err != nil {
		t.Fatalf("read example package.blood: %v", err)
	}
	pkgUpdated := strings.ReplaceAll(string(pkgRaw), "../../chord/sdk-blood", "../../../chord/sdk-blood")
	if err := os.WriteFile(filepath.Join(pluginDir, "package.blood"), []byte(pkgUpdated), 0o644); err != nil {
		t.Fatalf("write staged package.blood: %v", err)
	}

	wsContent := "Workspace {\n    members: [\n        \"chord/sdk-blood\",\n        \"instance/plugins/roam-blood-plugin\",\n    ]\n}\n"
	if err := os.WriteFile(filepath.Join(tmp, "workspace.blood"), []byte(wsContent), 0o644); err != nil {
		t.Fatalf("write workspace.blood: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := Start(ctx, Options{
		Name:         "blood-plugin-zero-node",
		DataDir:      dataDir,
		HomeDir:      tmp,
		DisableChord: true, // Zero Node.js!
		Minimal:      true,
	})
	if err != nil {
		t.Fatalf("Runtime.Start: %v", err)
	}

	// 1. Verify ListPlugins reports roam-blood-plugin with Runtime: "blood" and Status: "clean".
	plugins := rt.ListPlugins()
	var found *PluginInfo
	for i := range plugins {
		if plugins[i].Name == "roam-blood-plugin" {
			found = &plugins[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("roam-blood-plugin not found in ListPlugins(): %+v", plugins)
	}
	if found.Runtime != "blood" {
		t.Fatalf("roam-blood-plugin Runtime = %q, want %q", found.Runtime, "blood")
	}
	if found.Status != "clean" {
		t.Fatalf("roam-blood-plugin Status = %q (error=%q), want clean", found.Status, found.Error)
	}

	// 2. Verify live Blood plugin process, protocol v6 handshake, state read, and ping/info RPC.
	gpHost := rt.GoPluginHost()
	if gpHost == nil {
		t.Fatal("GoPluginHost() is nil")
	}
	remote, ok := gpHost.Plugin("roam-blood-plugin")
	if !ok || remote == nil {
		t.Fatal("expected running RemotePlugin for roam-blood-plugin")
	}

	bloodContract := testBloodPluginContract(t)
	params := delta.NewJsonObject(1)
	params.Set("plugin", "roam-blood-plugin")
	ref, err := gpHost.Host().Get(ctx, bloodContract, params, chordhost.GetOptions{})
	if err != nil {
		t.Fatalf("Host.Get blood contract: %v", err)
	}
	defer ref.Release()

	statusVal, err := ref.Member("status").Value()
	if err != nil {
		t.Fatalf("read status state: %v", err)
	}
	if statusVal != "ready-blood-v6" {
		t.Fatalf("status = %v, want %q", statusVal, "ready-blood-v6")
	}

	pingArgs := delta.NewJsonObject(1)
	pingArgs.Set("text", "zero-node-v6")
	reply, err := ref.Call("ping", pingArgs, ctx)
	if err != nil {
		t.Fatalf("Call ping: %v", err)
	}
	replyObj, ok := reply.(*delta.JsonObject)
	if !ok {
		t.Fatalf("ping reply is not JsonObject: %T (%v)", reply, reply)
	}
	if replyObj.Value("reply") != "pong:zero-node-v6" {
		t.Fatalf("ping reply = %v, want pong:zero-node-v6", replyObj.Value("reply"))
	}
	if replyObj.Value("runtime") != "blood" {
		t.Fatalf("ping runtime = %v, want blood", replyObj.Value("runtime"))
	}

	infoReply, err := ref.Call("info", delta.NewJsonObject(0), ctx)
	if err != nil {
		t.Fatalf("Call info: %v", err)
	}
	infoObj, ok := infoReply.(*delta.JsonObject)
	if !ok || infoObj.Value("name") != "roam-blood-plugin" || infoObj.Value("runtime") != "blood" {
		t.Fatalf("info reply = %v", infoReply)
	}

	// 3. Verify clean shutdown stops the Blood plugin subprocess.
	if err := rt.Close(ctx); err != nil {
		t.Fatalf("Runtime.Close: %v", err)
	}
	select {
	case <-remote.Exited():
	case <-time.After(5 * time.Second):
		t.Fatalf("Blood plugin process did not exit after Runtime.Close() on %s", goruntime.GOOS)
	}
}

func TestApplyReportsNativePluginBuildFailureWhenChordIsActive(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	tmp := t.TempDir()
	dataDir := filepath.Join(tmp, "instance")
	userPluginsDir := filepath.Join(dataDir, "plugins")
	brokenDir := filepath.Join(userPluginsDir, "broken-go-plugin")
	if err := os.MkdirAll(brokenDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brokenDir, "go.mod"), []byte("module example.com/brokengoplugin\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brokenDir, "plugin.go"), []byte("package main\nfunc main( {\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	rt, err := Start(ctx, Options{
		Name:         "native-fail-active-chord",
		DataDir:      dataDir,
		HomeDir:      tmp,
		DisableChord: false,
		Minimal:      true,
	})
	if err != nil {
		t.Fatalf("Runtime.Start: %v", err)
	}
	defer func() { _ = rt.Close(context.Background()) }()

	if !rt.Liveness().ChordActive {
		t.Skipf("Chord not active in this environment (chordError=%q)", rt.Liveness().ChordError)
	}

	res, applyErr := rt.Apply(ctx)
	if applyErr == nil {
		t.Fatalf("expected Apply error for broken Go source plugin while Chord is active, got nil (res=%+v)", res)
	}
	if res.OK {
		t.Fatalf("expected res.OK=false, got true (res=%+v)", res)
	}
	if !strings.Contains(res.Error, "broken-go-plugin") {
		t.Fatalf("expected res.Error to mention broken-go-plugin, got %q", res.Error)
	}
	if len(res.Errors) == 0 {
		t.Fatalf("expected non-empty res.Errors, got %+v", res.Errors)
	}
	rt.mu.Lock()
	lastErr := rt.lastApplyError
	failedMsg := rt.failedPlugins["broken-go-plugin"]
	rt.mu.Unlock()
	if !strings.Contains(lastErr, "broken-go-plugin") {
		t.Fatalf("expected recorded lastApplyError to mention broken-go-plugin, got %q", lastErr)
	}
	if failedMsg == "" {
		t.Fatalf("expected recorded failedPlugins[broken-go-plugin] to be non-empty")
	}
}
