package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
	"github.com/Pi-in-Go/PiG/durable/env"
	envnode "github.com/Pi-in-Go/PiG/durable/env/node"
	pigmcp "github.com/Pi-in-Go/PiG/mcp"
)

// sandboxedHomeEnv embeds NodeExecutionEnv and maps "~/" strictly to a synthetic t.TempDir()
// so tests never inspect the real $HOME or ~/.pi.
type sandboxedHomeEnv struct {
	*envnode.NodeExecutionEnv
	homeDir string
	id      string
}

func newSandboxedHomeEnv(t *testing.T, homeDir, cwd, id string) *sandboxedHomeEnv {
	t.Helper()
	if err := os.MkdirAll(homeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	baseEnv := envnode.NewNodeExecutionEnv(envnode.NodeExecutionEnvOptions{Cwd: cwd})
	e := &sandboxedHomeEnv{
		NodeExecutionEnv: baseEnv,
		homeDir:          homeDir,
		id:               id,
	}
	baseEnv.Self = e
	return e
}

func (e *sandboxedHomeEnv) Id() string {
	return e.id
}

func (e *sandboxedHomeEnv) AbsolutePath(ctx context.Context, path string) (string, error) {
	if path == "~" {
		return e.homeDir, nil
	}
	if strings.HasPrefix(path, "~/") {
		return filepath.Join(e.homeDir, filepath.FromSlash(strings.TrimPrefix(path, "~/"))), nil
	}
	return e.NodeExecutionEnv.AbsolutePath(ctx, path)
}

// execPipe adapts an os/exec process into pigmcp.McpPipe for tests.
type execPipe struct {
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	writeMu  sync.Mutex
	closed   atomic.Bool
	done     chan struct{}
	exitCode int
	exitErr  error
}

func startExecPipe(ctx context.Context, execEnv env.ExecutionEnv, program MachineProgram) (pigmcp.McpPipe, error) {
	if len(program.Argv) == 0 {
		return nil, errors.New("empty argv")
	}
	cwd := ""
	if sEnv, ok := execEnv.(*sandboxedHomeEnv); ok {
		cwd = sEnv.Cwd()
	} else if nEnv, ok := execEnv.(*envnode.NodeExecutionEnv); ok {
		cwd = nEnv.Cwd()
	}

	cmd := exec.Command(program.Argv[0], program.Argv[1:]...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	if len(program.Env) > 0 {
		merged := os.Environ()
		for k, v := range program.Env {
			merged = append(merged, k+"="+v)
		}
		cmd.Env = merged
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	p := &execPipe{
		cmd:   cmd,
		stdin: stdin,
		done:  make(chan struct{}),
	}

	var ioWg sync.WaitGroup
	ioWg.Add(2)
	go func() {
		defer ioWg.Done()
		reader := bufio.NewReader(stdout)
		for {
			line, err := reader.ReadBytes('\n')
			if len(line) > 0 && program.OnStdout != nil {
				program.OnStdout(line)
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		defer ioWg.Done()
		buf := make([]byte, 4096)
		for {
			n, err := stderr.Read(buf)
			if n > 0 && program.OnStderr != nil {
				chunk := append([]byte(nil), buf[:n]...)
				program.OnStderr(chunk)
			}
			if err != nil {
				return
			}
		}
	}()

	go func() {
		ioWg.Wait()
		err := cmd.Wait()
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				p.exitCode = exitErr.ExitCode()
			} else {
				p.exitCode = -1
			}
			if !p.closed.Load() {
				p.exitErr = err
			}
		}
		close(p.done)
	}()

	_ = ctx
	return p, nil
}

func (p *execPipe) Write(data any) {
	if p.closed.Load() {
		return
	}
	var raw []byte
	switch v := data.(type) {
	case string:
		raw = []byte(v)
	case []byte:
		raw = v
	default:
		return
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	_, _ = p.stdin.Write(raw)
}

func (p *execPipe) CloseStdin() {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	_ = p.stdin.Close()
}

func (p *execPipe) Close() {
	if p.closed.Swap(true) {
		return
	}
	p.CloseStdin()
	select {
	case <-p.done:
		return
	case <-time.After(400 * time.Millisecond):
	}
	if p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
	<-p.done
}

func (p *execPipe) Exited() (int, error) {
	<-p.done
	return p.exitCode, p.exitErr
}

type fakeFileHarness struct {
	mu   sync.Mutex
	locs map[harness.ConversationKey]*harness.Location
	envs map[harness.MachineId]env.ExecutionEnv
}

func newFakeFileHarness() *fakeFileHarness {
	return &fakeFileHarness{
		locs: make(map[harness.ConversationKey]*harness.Location),
		envs: make(map[harness.MachineId]env.ExecutionEnv),
	}
}

func (h *fakeFileHarness) Location(_ context.Context, conv harness.ConversationKey) (*harness.Location, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.locs[conv], nil
}

func (h *fakeFileHarness) Env(_ context.Context, loc harness.Location) (env.ExecutionEnv, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.envs[loc.Machine], nil
}

func writeJSONFile(t *testing.T, path string, content any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := json.MarshalIndent(content, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out after %v: %s", timeout, msg)
}

// Ports apps/p4/plugins/mcp/test/file-servers.test.ts.
func TestFileServersLifecycleOverridesAndErrors(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	homeDir := filepath.Join(tmp, "home")
	projA := filepath.Join(tmp, "projA")
	projB := filepath.Join(tmp, "projB")
	pidA := filepath.Join(tmp, "a.pid")
	pidB := filepath.Join(tmp, "b.pid")
	pidsFile := filepath.Join(tmp, "pids.log")

	envA := newSandboxedHomeEnv(t, homeDir, projA, "env-A")
	fh := newFakeFileHarness()
	fh.envs["m1"] = envA

	exe, baseArgs := fakeStdioCommand(t)
	machineFilePath := filepath.Join(homeDir, ".pig-roam", "mcp.json")
	projectAFilePath := filepath.Join(projA, ".pi", "mcp.json")
	projectBFilePath := filepath.Join(projB, ".pi", "mcp.json")

	writeJSONFile(t, machineFilePath, map[string]any{
		"mcpServers": map[string]any{
			"shared": map[string]any{
				"command": exe,
				"args":    append(append([]string(nil), baseArgs...), "--pid", pidA),
			},
			"disabledByProj": map[string]any{
				"command": exe,
				"args":    append(append([]string(nil), baseArgs...), "--pid", pidB),
			},
		},
	})
	writeJSONFile(t, projectAFilePath, map[string]any{
		"mcpServers": map[string]any{
			"disabledByProj": map[string]any{"enabled": false},
			"local": map[string]any{
				"command": exe,
				"args":    append(append([]string(nil), baseArgs...), "--pids", pidsFile),
			},
		},
	})

	fs := NewFileServers(func(label string, err error) {
		t.Logf("FileServers error %s: %v", label, err)
	})
	defer fs.Close()
	fs.Attach(fh)
	fs.AttachStarter(func() MachineProcessStarter {
		return MachineProcessStarterFunc(startExecPipe)
	})
	fs.Want(&McpFilesSwitches{MachineFile: true, ProjectFile: true})

	locA := harness.Location{Machine: "m1", Folder: base.FolderPath(projA)}
	fs.Sync(map[harness.ConversationKey]harness.Location{"c1": locA})

	if err := fs.Ready(ctx); err != nil {
		t.Fatalf("Ready: %v", err)
	}

	var localRun *FileServerRun
	waitUntil(t, 5*time.Second, func() bool {
		runs := fs.RunsAt(locA)
		for _, r := range runs {
			if r.Server.Name == "local" && r.Status().Kind == "connected" {
				localRun = r
				return true
			}
		}
		return false
	}, "expected local server at locA to connect")

	// disabledByProj must not run.
	for _, r := range fs.RunsAt(locA) {
		if r.Server.Name == "disabledByProj" {
			t.Fatalf("disabledByProj should have been disabled by project override")
		}
	}

	// Call `echo` and `where` tools on localRun.
	ans, err := localRun.Call(ctx, "echo", map[string]any{"text": "hello-file"})
	if err != nil {
		t.Fatalf("Call echo: %v", err)
	}
	if !strings.Contains(mustMarshalJSON(ans), "hello-file") {
		t.Fatalf("echo output = %v, want hello-file", ans)
	}

	// Record first PID of `local`, rewrite machine file untouched for `shared`, change `local` args -> `local` restarts.
	firstPidsRaw, err := os.ReadFile(pidsFile)
	if err != nil {
		t.Fatalf("read pidsFile: %v", err)
	}
	firstPidA, _ := os.ReadFile(pidA)

	writeJSONFile(t, projectAFilePath, map[string]any{
		"mcpServers": map[string]any{
			"disabledByProj": map[string]any{"enabled": false},
			"local": map[string]any{
				"command": exe,
				"args":    append(append([]string(nil), baseArgs...), "--pids", pidsFile, "--linger"),
			},
		},
	})
	fs.Refresh()

	waitUntil(t, 5*time.Second, func() bool {
		data, _ := os.ReadFile(pidsFile)
		lines := strings.Fields(strings.TrimSpace(string(data)))
		return len(lines) >= 2
	}, "expected modified local server to restart with a second PID")
	secondPidA, _ := os.ReadFile(pidA)
	if strings.TrimSpace(string(firstPidA)) == "" || strings.TrimSpace(string(firstPidA)) != strings.TrimSpace(string(secondPidA)) {
		t.Fatalf("untouched shared server PID changed: %q vs %q", string(firstPidA), string(secondPidA))
	}
	_ = firstPidsRaw

	// Test Ready 1s bound with a slow `--hold 5000` server.
	writeJSONFile(t, projectBFilePath, map[string]any{
		"mcpServers": map[string]any{
			"slow": map[string]any{
				"command": exe,
				"args":    append(append([]string(nil), baseArgs...), "--hold", "5000"),
			},
		},
	})
	locB := harness.Location{Machine: "m1", Folder: base.FolderPath(projB)}
	fh.mu.Lock()
	fh.envs["m1"] = newSandboxedHomeEnv(t, homeDir, projB, "env-A")
	fh.mu.Unlock()
	fs.Sync(map[harness.ConversationKey]harness.Location{"c1": locA, "c2": locB})
	startReady := time.Now()
	_ = fs.Ready(ctx)
	if elapsed := time.Since(startReady); elapsed > 2*time.Second {
		t.Fatalf("Ready took %v, expected bounded ~1s wait on slow server", elapsed)
	}

	// Test turning off project files stops `slow` and sets Off flag on project FileRead.
	fs.Want(&McpFilesSwitches{MachineFile: true, ProjectFile: false})
	waitUntil(t, 3*time.Second, func() bool {
		for _, p := range fs.Places() {
			if p.Location == locA {
				for _, f := range p.State.Files {
					if f.Source == FileSourceProject && f.Off {
						return true
					}
				}
			}
		}
		return false
	}, "expected project file to show Off: true when switch disabled")

	// Crash backoff + stderr problem reporting (`--fail "bad config\n"`).
	writeJSONFile(t, machineFilePath, map[string]any{
		"mcpServers": map[string]any{
			"broken": map[string]any{
				"command": exe,
				"args":    append(append([]string(nil), baseArgs...), "--fail", "bad-stderr-msg\n"),
			},
		},
	})
	fs.Refresh()
	waitUntil(t, 5*time.Second, func() bool {
		for _, r := range fs.RunsAt(locA) {
			st := r.Status()
			if r.Server.Name == "broken" && st.Kind == "failed" && st.Problem != nil && strings.Contains(st.Problem.Details, "bad-stderr-msg") {
				return true
			}
		}
		return false
	}, "expected broken server failed problem with stderr detail")

	// Starter error and recovery on Refresh().
	fs.AttachStarter(func() MachineProcessStarter {
		return MachineProcessStarterFunc(func(context.Context, env.ExecutionEnv, MachineProgram) (pigmcp.McpPipe, error) {
			return nil, errors.New("temporary starter failure")
		})
	})
	writeJSONFile(t, machineFilePath, map[string]any{
		"mcpServers": map[string]any{
			"recover": map[string]any{
				"command": exe,
				"args":    baseArgs,
			},
		},
	})
	fs.Refresh()
	waitUntil(t, 3*time.Second, func() bool {
		for _, r := range fs.RunsAt(locA) {
			if r.Server.Name == "recover" && r.Status().Kind == "failed" {
				return true
			}
		}
		return false
	}, "expected starter error failed status")

	fs.AttachStarter(func() MachineProcessStarter {
		return MachineProcessStarterFunc(startExecPipe)
	})
	fs.Refresh()
	waitUntil(t, 5*time.Second, func() bool {
		for _, r := range fs.RunsAt(locA) {
			if r.Server.Name == "recover" && r.Status().Kind == "connected" {
				return true
			}
		}
		return false
	}, "expected recover server to connect after starter fixed + Refresh")

	// Location with no Machine env -> PlaceState Kind "noMachine".
	locMissing := harness.Location{Machine: "missing-machine", Folder: base.FolderPath(projB)}
	fs.Sync(map[harness.ConversationKey]harness.Location{"c3": locMissing})
	waitUntil(t, 3*time.Second, func() bool {
		for _, p := range fs.Places() {
			if p.Location == locMissing && p.State.Kind == "noMachine" {
				return true
			}
		}
		return false
	}, "expected PlaceState noMachine for unattached machine")

	// StatusOfFiles when no McpFilesKind held -> Thing == nil.
	stNoThing := StatusOfFiles(fs, nil)
	if stNoThing.Kind != "known" || stNoThing.Thing != nil {
		t.Fatalf("StatusOfFiles(nil) = %+v, want known with nil Thing", stNoThing)
	}
}

// Ports apps/p4/plugins/mcp/file-status-object.ts:
// verifies FollowedFileStatus + McpFileStatus session admission via base.SessionAccess.
func TestFollowedFileStatusAndSessionAccess(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbSrv, err := chordsqlitenode.OpenNodeSqliteDatabase(filepath.Join(tmp, "srv.sqlite"), chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	csSrv, err := store.OpenStore(store.SqliteBackend(dbSrv), ctx, store.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = csSrv.Close(ctx) }()

	allowedPrincipal := base.PersonPrincipal("p-allowed", "Allowed", "s-1")
	deniedPrincipal := base.PersonPrincipal("p-denied", "Denied", "s-2")

	srvAddr := base.ServerAddress()
	srvHost, err := host.CreateHost(host.HostOptions{
		Address:      &srvAddr,
		Principal:    base.ServerPrincipalValue,
		PrincipalKey: base.PrincipalKeyFunc,
		Store:        csSrv,
		OnError:      func(e host.HostError) { t.Errorf("srv host error: %s %+v", e.Kind, e.Failure) },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srvHost.Close(ctx) }()

	srvInfraFacet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return fh.Serve(
			base.SessionAccess,
			host.RemoteFactory(func(params *delta.JsonObject, _ data.Principal, self host.Self) (contracts.MembersImplementation, error) {
				allowed := jsonStringValue(params, "callerKey") == string(base.CallerKeyOf(allowedPrincipal))
				var ans delta.JsonValue
				if allowed {
					ans = base.EncodeSessionAccessAnswer(&base.SessionAccessAnswer{AgentThing: "agent-1", Ticks: []string{"read", "use"}})
				}
				return contracts.MembersImplementation{
					State: map[string]chord.Watchable[delta.JsonValue]{
						"answer": self.Derive([]any{self.Writable(ans)}, func(vals []any) (delta.JsonValue, error) {
							if len(vals) == 0 {
								return nil, nil
							}
							v, _ := vals[0].(delta.JsonValue)
							return v, nil
						}),
					},
				}, nil
			}),
			host.ServeOptions{},
		)
	})
	srvReport, err := srvHost.Load([]host.HostFacet{{Name: "test.srv", Facet: srvInfraFacet}}, ctx)
	if err != nil || len(srvReport.Failed) > 0 {
		t.Fatalf("srv Load: err=%v failed=%v", err, srvReport.Failed)
	}

	wAddr := base.SessionAddress("s-1")
	workerHost, err := host.CreateHost(host.HostOptions{
		Address:      &wAddr,
		Principal:    base.WorkerPrincipal("s-1"),
		PrincipalKey: base.PrincipalKeyFunc,
		OnError:      func(e host.HostError) { t.Errorf("worker host error: %s %+v", e.Kind, e.Failure) },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = workerHost.Close(ctx) }()

	wEnd, sEnd := link.MemoryLinkPair()
	if err := srvHost.Accept(sEnd, host.LinkOptions{Principal: base.WorkerPrincipal("s-1")}, ctx); err != nil {
		t.Fatalf("srvHost.Accept: %v", err)
	}
	if err := workerHost.Connect(wEnd, host.LinkOptions{}, ctx); err != nil {
		t.Fatalf("workerHost.Connect: %v", err)
	}

	fs := NewFileServers()
	defer fs.Close()

	holding := &harness.Holding{
		Things: map[string][]harness.HeldThing{
			McpFilesKind.Name: {{Thing: "files-nearest", Kind: base.KindName(McpFilesKind.Name)}},
		},
	}

	workerInfraFacet := host.DefineFacet(func(fh host.FacetHost, self host.FacetSelf) error {
		if err := fh.Serve(
			base.EraseRegistry(harness.HeldThingsRegistry),
			registries.RegistryProvider[any, any]{
				Compose: func(entries registries.RegistryTable[any], _ registries.ComposeContext) (any, error) {
					if len(entries) > 0 {
						if hVal, ok := entries[0].Value.(*harness.Holding); ok {
							return harness.HeldThingsState{Ready: true, Value: hVal}, nil
						}
					}
					return harness.HeldThingsState{Ready: true, Value: holding}, nil
				},
			},
			host.ServeOptions{},
		); err != nil {
			return err
		}
		return self.Contribute(base.EraseRegistry(harness.HeldThingsRegistry), holding)
	})
	statusFacet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return ServeFileStatus(fh, fs)
	})
	report, err := workerHost.Load([]host.HostFacet{
		{Name: "p4.worker", Facet: base.WorkerCoreFacet(&base.WorkerRuntime{Session: "s-1", Host: workerHost})},
		{Name: "test.infra", Facet: workerInfraFacet},
		{Name: PluginName, Facet: statusFacet},
	}, ctx)
	if err != nil || len(report.Failed) > 0 {
		t.Fatalf("Load: err=%v failed=%v", err, report.Failed)
	}

	// Mark FileServers known (Want + Sync) so FollowedFileStatus publishes StatusOfFiles.
	fs.Want(&McpFilesSwitches{MachineFile: true, ProjectFile: true})
	fs.Sync(map[harness.ConversationKey]harness.Location{})

	shortTimeout := 3 * time.Second
	// Allowed caller gets status containing nearest held McpFilesKind thing ID.
	if _, err := workerHost.Root(func(rc host.Ctx) (any, error) {
		ref, err := rc.Get(McpFileStatus, delta.JsonObjectOf("session", "s-1"), host.GetOptions{
			ReadyTimeout: &shortTimeout,
		})
		if err != nil {
			return nil, fmt.Errorf("Get McpFileStatus (allowed): %w", err)
		}
		defer ref.Release()
		var lastV any
		var lastErr error
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			v, err := ref.Member("status").Value()
			lastV, lastErr = v, err
			if err == nil {
				if obj, _ := v.(*delta.JsonObject); jsonStringValue(obj, "kind") == "known" && jsonStringValue(obj, "thing") == "files-nearest" {
					return nil, nil
				}
			}
			time.Sleep(15 * time.Millisecond)
		}
		return nil, fmt.Errorf("timed out waiting for FollowedFileStatus known + files-nearest (lastV=%#v lastErr=%v)", lastV, lastErr)
	}, ctx, host.RootOptions{Principal: allowedPrincipal}); err != nil {
		t.Fatal(err)
	}

	// Disallowed principal is denied admission by base.AdmitBySessionAccess.
	if _, err := workerHost.Root(func(rc host.Ctx) (any, error) {
		refDenied, deniedErr := rc.Get(McpFileStatus, delta.JsonObjectOf("session", "s-1"), host.GetOptions{
			ReadyTimeout: &shortTimeout,
		})
		if deniedErr == nil {
			refDenied.Release()
			return nil, errors.New("expected denied caller to fail admission on McpFileStatus")
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: deniedPrincipal}); err != nil {
		t.Fatal(err)
	}
}

func mustMarshalJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
