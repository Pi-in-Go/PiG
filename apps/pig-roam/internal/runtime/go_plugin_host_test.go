// SPDX-License-Identifier: MIT

package runtime

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"syscall"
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

// TestHelperNativePluginLifecycle is a deterministic cross-platform subprocess
// helper used to test RemotePlugin process-tree ownership and bounded shutdown.
func TestHelperNativePluginLifecycle(t *testing.T) {
	mode := os.Getenv("PIG_ROAM_NATIVE_LIFECYCLE_HELPER")
	if mode == "" {
		return
	}
	safety := time.AfterFunc(30*time.Second, func() { os.Exit(2) })
	defer safety.Stop()

	switch mode {
	case "grandchild":
		signal.Ignore(syscall.SIGTERM)
		readyConn := connectLifecycleHelper(os.Getenv("PIG_ROAM_NATIVE_LIFECYCLE_READY_ADDR"))
		defer func() { _ = readyConn.Close() }()
		if ackAddr := os.Getenv("PIG_ROAM_NATIVE_LIFECYCLE_ACK"); ackAddr != "" {
			if ackConn, err := net.DialTimeout("tcp", ackAddr, 5*time.Second); err == nil {
				_, _ = ackConn.Write([]byte("1\n"))
				_ = ackConn.Close()
			}
		}
		select {}
	case "ignore-eof-with-grandchild":
		signal.Ignore(syscall.SIGTERM)
		child := exec.Command(os.Args[0], "-test.run=^TestHelperNativePluginLifecycle$")
		child.Env = replaceEnvVar(os.Environ(), "PIG_ROAM_NATIVE_LIFECYCLE_HELPER", "grandchild")
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		if err := child.Start(); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "SPAWN_ERR:%v\n", err)
			os.Exit(1)
		}
		select {}
	case "exit-leaving-grandchild":
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "LISTEN_ERR:%v\n", err)
			os.Exit(1)
		}
		child := exec.Command(os.Args[0], "-test.run=^TestHelperNativePluginLifecycle$")
		env := replaceEnvVar(os.Environ(), "PIG_ROAM_NATIVE_LIFECYCLE_HELPER", "grandchild")
		env = replaceEnvVar(env, "PIG_ROAM_NATIVE_LIFECYCLE_ACK", ln.Addr().String())
		child.Env = env
		if os.Getenv("PIG_ROAM_NATIVE_LIFECYCLE_INHERIT_PIPES") == "1" {
			child.Stdout = os.Stdout
			child.Stderr = os.Stderr
		}
		if err := child.Start(); err != nil {
			_ = ln.Close()
			_, _ = fmt.Fprintf(os.Stderr, "SPAWN_ERR:%v\n", err)
			os.Exit(1)
		}
		if conn, err := ln.Accept(); err == nil {
			var ack [1]byte
			_, _ = conn.Read(ack[:])
			_ = conn.Close()
		}
		_ = ln.Close()
		exitCode, _ := strconv.Atoi(os.Getenv("PIG_ROAM_NATIVE_LIFECYCLE_EXIT_CODE"))
		os.Exit(exitCode)
	case "clean-exit":
		readyConn := connectLifecycleHelper(os.Getenv("PIG_ROAM_NATIVE_LIFECYCLE_READY_ADDR"))
		_, _ = io.Copy(io.Discard, os.Stdin)
		_ = readyConn.Close()
		os.Exit(0)
	default:
		os.Exit(3)
	}
}

// connectLifecycleHelper sends this helper's PID to the test harness, blocks
// for a 1-byte positive acknowledgment, and returns the open connection so the
// test receives an OS-driven EOF as soon as this process terminates.
func connectLifecycleHelper(addr string) net.Conn {
	if addr == "" {
		os.Exit(4)
	}
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		os.Exit(4)
	}
	if _, err := fmt.Fprintf(conn, "%d\n", os.Getpid()); err != nil {
		_ = conn.Close()
		os.Exit(4)
	}
	var ack [1]byte
	if _, err := io.ReadFull(conn, ack[:]); err != nil {
		_ = conn.Close()
		os.Exit(4)
	}
	return conn
}

func replaceEnvVar(env []string, key, val string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			continue
		}
		out = append(out, entry)
	}
	return append(out, prefix+val)
}

func newLifecycleReadyListener(t *testing.T) *net.TCPListener {
	t.Helper()
	ln, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen lifecycle ready socket: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln
}

func acceptLifecycleHelper(t *testing.T, ln *net.TCPListener, label string) (int, net.Conn) {
	t.Helper()
	if err := ln.SetDeadline(time.Now().Add(15 * time.Second)); err != nil {
		t.Fatalf("set accept deadline for %s: %v", label, err)
	}
	conn, err := ln.Accept()
	if err != nil {
		t.Fatalf("timed out waiting for %s positive readiness ack: %v", label, err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatalf("set read deadline for %s pid: %v", label, err)
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		t.Fatalf("read %s pid: %v", label, err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || pid <= 0 {
		t.Fatalf("invalid %s pid %q: %v", label, line, err)
	}
	if err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatalf("set write deadline for %s ack: %v", label, err)
	}
	if _, err := conn.Write([]byte("\n")); err != nil {
		t.Fatalf("send positive ack to %s pid %d: %v", label, pid, err)
	}
	_ = conn.SetDeadline(time.Time{})
	return pid, conn
}

func assertLifecycleConnClosed(t *testing.T, conn net.Conn, pid int, label string, timeout time.Duration) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		t.Fatalf("set exit read deadline for %s pid %d: %v", label, pid, err)
	}
	var buf [1]byte
	_, err := conn.Read(buf[:])
	if err == nil {
		t.Fatalf("unexpected data from %s pid %d instead of exit EOF", label, pid)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		t.Fatalf("%s pid %d remained alive (>%s) after process-tree cleanup", label, pid, timeout)
	}
}

func assertCloseBounded(t *testing.T, rp *RemotePlugin, maxWait time.Duration) (error, time.Duration) {
	t.Helper()
	start := time.Now()
	done := make(chan error, 1)
	go func() { done <- rp.Close() }()
	select {
	case err := <-done:
		return err, time.Since(start)
	case <-time.After(maxWait):
		t.Fatalf("RemotePlugin.Close() exceeded bound %s", maxWait)
		return nil, 0
	}
}

func killPIDForTestCleanup(pid int) {
	if pid <= 0 {
		return
	}
	if proc, err := os.FindProcess(pid); err == nil {
		_ = proc.Kill()
	}
}

func TestRemotePluginCloseBoundedAndKillsGrandchild(t *testing.T) {
	t.Run("ignores_eof_and_sigterm_with_grandchild", func(t *testing.T) {
		ln := newLifecycleReadyListener(t)
		env := replaceEnvVar(os.Environ(), "PIG_ROAM_NATIVE_LIFECYCLE_HELPER", "ignore-eof-with-grandchild")
		env = replaceEnvVar(env, "PIG_ROAM_NATIVE_LIFECYCLE_READY_ADDR", ln.Addr().String())

		const killTimeout = 150 * time.Millisecond
		rp, err := dialPluginProcess(context.Background(), os.Args[0], []string{"-test.run=^TestHelperNativePluginLifecycle$"}, dialPluginOptions{
			Env:         env,
			KillTimeout: killTimeout,
		})
		if err != nil {
			t.Fatalf("dialPluginProcess: %v", err)
		}
		grandchildPID, grandchildConn := acceptLifecycleHelper(t, ln, "grandchild")
		defer killPIDForTestCleanup(grandchildPID)

		closeErr, elapsed := assertCloseBounded(t, rp, 5*time.Second)
		if closeErr == nil {
			t.Fatalf("expected non-nil kill error from Close(), got nil (elapsed=%s)", elapsed)
		}
		assertLifecycleConnClosed(t, grandchildConn, grandchildPID, "grandchild", 5*time.Second)

		// Second Close() must be idempotent and return immediately with the same error.
		secondErr, secondElapsed := assertCloseBounded(t, rp, 500*time.Millisecond)
		if secondErr == nil || secondErr.Error() != closeErr.Error() {
			t.Fatalf("second Close() = %v (elapsed=%s), want %v", secondErr, secondElapsed, closeErr)
		}
	})

	parentExitCases := []struct {
		name         string
		exitCode     int
		inheritPipes bool
	}{
		{name: "direct_child_clean_exit_with_grandchild_holding_pipes", exitCode: 0, inheritPipes: true},
		{name: "direct_child_nonzero_exit_with_grandchild_holding_pipes", exitCode: 7, inheritPipes: true},
		{name: "direct_child_clean_exit_with_grandchild_without_pipes", exitCode: 0, inheritPipes: false},
		{name: "direct_child_nonzero_exit_with_grandchild_without_pipes", exitCode: 7, inheritPipes: false},
	}

	for _, tc := range parentExitCases {
		t.Run(tc.name, func(t *testing.T) {
			ln := newLifecycleReadyListener(t)
			env := replaceEnvVar(os.Environ(), "PIG_ROAM_NATIVE_LIFECYCLE_HELPER", "exit-leaving-grandchild")
			env = replaceEnvVar(env, "PIG_ROAM_NATIVE_LIFECYCLE_READY_ADDR", ln.Addr().String())
			env = replaceEnvVar(env, "PIG_ROAM_NATIVE_LIFECYCLE_EXIT_CODE", strconv.Itoa(tc.exitCode))
			if tc.inheritPipes {
				env = replaceEnvVar(env, "PIG_ROAM_NATIVE_LIFECYCLE_INHERIT_PIPES", "1")
			} else {
				env = replaceEnvVar(env, "PIG_ROAM_NATIVE_LIFECYCLE_INHERIT_PIPES", "0")
			}

			rp, err := dialPluginProcess(context.Background(), os.Args[0], []string{"-test.run=^TestHelperNativePluginLifecycle$"}, dialPluginOptions{
				Env:         env,
				KillTimeout: 150 * time.Millisecond,
			})
			if err != nil {
				t.Fatalf("dialPluginProcess: %v", err)
			}
			grandchildPID, grandchildConn := acceptLifecycleHelper(t, ln, "grandchild")
			defer killPIDForTestCleanup(grandchildPID)

			select {
			case <-rp.Exited():
			case <-time.After(5 * time.Second):
				t.Fatalf("RemotePlugin.Exited() hung >5s after direct child exited (code=%d inheritPipes=%v grandchild=%d)", tc.exitCode, tc.inheritPipes, grandchildPID)
			}

			exitErr := rp.ExitErr()
			if tc.exitCode != 0 {
				var ee *exec.ExitError
				if !errors.As(exitErr, &ee) || ee.ExitCode() != tc.exitCode {
					t.Fatalf("RemotePlugin.ExitErr() = %v, want *exec.ExitError with code %d", exitErr, tc.exitCode)
				}
			} else if exitErr != nil && !(goruntime.GOOS == "windows" && tc.inheritPipes && errors.Is(exitErr, exec.ErrWaitDelay)) {
				t.Fatalf("RemotePlugin.ExitErr() = %v, want nil", exitErr)
			}

			assertLifecycleConnClosed(t, grandchildConn, grandchildPID, "grandchild", 5*time.Second)

			closeErr, closeElapsed := assertCloseBounded(t, rp, 500*time.Millisecond)
			if closeErr != nil {
				t.Fatalf("RemotePlugin.Close() after Exited() = %v (elapsed=%s), want nil", closeErr, closeElapsed)
			}
			secondErr, secondElapsed := assertCloseBounded(t, rp, 500*time.Millisecond)
			if secondErr != nil {
				t.Fatalf("second RemotePlugin.Close() = %v (elapsed=%s), want nil", secondErr, secondElapsed)
			}
		})
	}

	t.Run("clean_exit_and_idempotent_close", func(t *testing.T) {
		ln := newLifecycleReadyListener(t)
		env := replaceEnvVar(os.Environ(), "PIG_ROAM_NATIVE_LIFECYCLE_HELPER", "clean-exit")
		env = replaceEnvVar(env, "PIG_ROAM_NATIVE_LIFECYCLE_READY_ADDR", ln.Addr().String())

		// Allow headroom for child -race detector teardown so a clean exit
		// does not spuriously hit the force-kill timer, while still bounding
		// actual Close() latency below the timeout.
		const killTimeout = 5 * time.Second
		rp, err := dialPluginProcess(context.Background(), os.Args[0], []string{"-test.run=^TestHelperNativePluginLifecycle$"}, dialPluginOptions{
			Env:         env,
			KillTimeout: killTimeout,
		})
		if err != nil {
			t.Fatalf("dialPluginProcess: %v", err)
		}
		childPID, childConn := acceptLifecycleHelper(t, ln, "clean-exit helper")
		defer killPIDForTestCleanup(childPID)

		closeErr, elapsed := assertCloseBounded(t, rp, killTimeout)
		if closeErr != nil {
			t.Fatalf("RemotePlugin.Close() on clean-exit helper = %v (elapsed=%s), want nil", closeErr, elapsed)
		}
		if exitErr := rp.ExitErr(); exitErr != nil {
			t.Fatalf("RemotePlugin.ExitErr() on clean-exit helper = %v, want nil", exitErr)
		}
		assertLifecycleConnClosed(t, childConn, childPID, "clean-exit helper", 5*time.Second)

		secondErr, secondElapsed := assertCloseBounded(t, rp, 500*time.Millisecond)
		if secondErr != nil {
			t.Fatalf("second RemotePlugin.Close() = %v (elapsed=%s), want nil", secondErr, secondElapsed)
		}
	})

	t.Run("cancelled_context_rejected_without_spawn", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		rp, err := dialPluginProcess(ctx, os.Args[0], []string{"-test.run=^TestHelperNativePluginLifecycle$"}, dialPluginOptions{
			Env: replaceEnvVar(os.Environ(), "PIG_ROAM_NATIVE_LIFECYCLE_HELPER", "clean-exit"),
		})
		if !errors.Is(err, context.Canceled) {
			if rp != nil {
				_ = rp.Close()
			}
			t.Fatalf("dialPluginProcess(canceled) = (%v, %v), want context.Canceled", rp, err)
		}
	})
}

func TestRuntimeApplyNativeOnlyPreservesAdoptAndNativeFailuresAndClearsOnRetry(t *testing.T) {
	t.Setenv("PIG_ROAM_GO_PLUGIN_HELPER", "1")
	t.Setenv("PIG_ROAM_GO_PLUGIN_NAME", "good-native")

	tmp := t.TempDir()
	dataDir := filepath.Join(tmp, "instance")
	userPluginsDir := filepath.Join(dataDir, "plugins")

	// 1. Healthy native plugin (using compiled test binary helper).
	goodDir := filepath.Join(userPluginsDir, "good-native")
	if err := os.MkdirAll(goodDir, 0o700); err != nil {
		t.Fatal(err)
	}
	goodManifest, err := json.Marshal(GoPluginManifest{
		Name:    "good-native",
		Version: "0.1.0",
		Runtime: "go",
		Binary:  os.Args[0],
		Args:    []string{"-test.run=^TestHelperRuntimeGoPlugin$"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goodDir, GoPluginManifestFile), goodManifest, 0o600); err != nil {
		t.Fatal(err)
	}

	// 2. Broken adopt plugin (invalid plugin.json name).
	badAdoptDir := filepath.Join(userPluginsDir, "bad-adopt")
	if err := os.MkdirAll(badAdoptDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badAdoptDir, "plugin.json"), []byte(`{"name":"INVALID_NAME"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// 3. Broken native plugin manifest (missing binary).
	badNativeDir := filepath.Join(userPluginsDir, "bad-native")
	if err := os.MkdirAll(badNativeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	badNativeManifest, err := json.Marshal(GoPluginManifest{
		Name:    "bad-native",
		Runtime: "go",
		Binary:  "does-not-exist",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badNativeDir, GoPluginManifestFile), badNativeManifest, 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	rt, err := Start(ctx, Options{
		Name:         "native-only-apply-errors",
		DataDir:      dataDir,
		HomeDir:      tmp,
		DisableChord: true,
		Minimal:      true,
	})
	if err != nil {
		t.Fatalf("Runtime.Start: %v", err)
	}
	defer func() { _ = rt.Close(context.Background()) }()

	// First Apply: must surface BOTH adopt and native failures, report OK=false, and persist failed state.
	res, applyErr := rt.Apply(ctx)
	if applyErr == nil || res.OK {
		t.Fatalf("Apply() reported OK=%v err=%v despite adopt+native failures (res.Errors=%v)", res.OK, applyErr, res.Errors)
	}
	joined := strings.Join(res.Errors, "\n")
	if !strings.Contains(joined, "bad-adopt") || !strings.Contains(joined, "INVALID_NAME") {
		t.Fatalf("Apply() res.Errors missing adopt failure: %v", res.Errors)
	}
	if !strings.Contains(joined, "bad-native") {
		t.Fatalf("Apply() res.Errors missing native failure: %v", res.Errors)
	}
	if !strings.Contains(rt.Liveness().LastApplyError, "bad-adopt") || !strings.Contains(rt.Liveness().LastApplyError, "bad-native") {
		t.Fatalf("Liveness().LastApplyError = %q, want both bad-adopt and bad-native", rt.Liveness().LastApplyError)
	}
	meta, err := ReadInstance("native-only-apply-errors", dataDir, tmp)
	if err != nil {
		t.Fatalf("ReadInstance after failed apply: %v", err)
	}
	if !strings.Contains(meta.LastApplyError, "bad-adopt") || !strings.Contains(meta.LastApplyError, "bad-native") {
		t.Fatalf("persisted instance.json LastApplyError = %q, want both bad-adopt and bad-native", meta.LastApplyError)
	}

	statuses := map[string]PluginInfo{}
	for _, p := range rt.Status().Plugins {
		statuses[p.Name] = p
	}
	if st, ok := statuses["bad-adopt"]; !ok || st.Status != "error" || st.Error == "" {
		t.Fatalf("Status().Plugins[bad-adopt] = %+v, want error status", st)
	}
	if st, ok := statuses["bad-native"]; !ok || st.Status != "error" || st.Error == "" {
		t.Fatalf("Status().Plugins[bad-native] = %+v, want error status", st)
	}

	// Second Apply with ONLY adopt failure (remove bad-native, keep bad-adopt): must STILL fail.
	if err := os.RemoveAll(badNativeDir); err != nil {
		t.Fatal(err)
	}
	resAdoptOnly, errAdoptOnly := rt.Apply(ctx)
	if errAdoptOnly == nil || resAdoptOnly.OK {
		t.Fatalf("Apply() with adopt-only failure reported OK=%v err=%v (res.Errors=%v)", resAdoptOnly.OK, errAdoptOnly, resAdoptOnly.Errors)
	}
	if !strings.Contains(resAdoptOnly.Error, "bad-adopt") {
		t.Fatalf("Apply() adopt-only error = %q, want bad-adopt", resAdoptOnly.Error)
	}

	// Third Apply after fixing/removing bad-adopt: must succeed and clear persisted failed state.
	if err := os.RemoveAll(badAdoptDir); err != nil {
		t.Fatal(err)
	}
	resOK, errOK := rt.Apply(ctx)
	if errOK != nil || !resOK.OK || len(resOK.Errors) != 0 || resOK.Error != "" {
		t.Fatalf("retry Apply() after cleanup failed: err=%v res=%+v", errOK, resOK)
	}
	if got := rt.Liveness().LastApplyError; got != "" {
		t.Fatalf("Liveness().LastApplyError after successful retry = %q, want empty", got)
	}
	metaAfter, err := ReadInstance("native-only-apply-errors", dataDir, tmp)
	if err != nil {
		t.Fatalf("ReadInstance after successful retry: %v", err)
	}
	if metaAfter.LastApplyError != "" {
		t.Fatalf("persisted instance.json LastApplyError after successful retry = %q, want empty", metaAfter.LastApplyError)
	}
	for _, p := range rt.Status().Plugins {
		if p.Status == "error" || p.Error != "" {
			t.Fatalf("unexpected failed plugin after successful retry: %+v", p)
		}
	}
}
