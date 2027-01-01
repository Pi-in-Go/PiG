package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	pigroamrt "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/server"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
)

func captureOutput(t *testing.T, fn func() int) (code int, out string) {
	t.Helper()
	origOut := os.Stdout
	origErr := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	os.Stderr = w
	done := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, r)
		done <- buf.String()
	}()
	code = fn()
	_ = w.Close()
	os.Stdout = origOut
	os.Stderr = origErr
	out = <-done
	_ = r.Close()
	return code, out
}

func shortHome(t *testing.T) string {
	t.Helper()
	baseDir := os.TempDir()
	if runtime.GOOS != "windows" {
		if _, err := os.Stat("/tmp"); err == nil {
			baseDir = "/tmp"
		}
	}
	dir, err := os.MkdirTemp(baseDir, "p4-cli-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	realDir, err := filepath.EvalSymlinks(dir)
	if err == nil {
		dir = realDir
	}
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("PIG_ROAM_HOME", "")
	return dir
}

// Ports apps/p4/test/command.test.ts:190 (CLI flag validation & exit codes)
func TestCLIFlagValidation(t *testing.T) {
	shortHome(t)

	cases := []struct {
		name string
		args []string
		want int
	}{
		{"unknown subcommand", []string{"bogus"}, 2},
		{"invalid --pi name", []string{"start", "--pi", "Not A Name"}, 2},
		{"status rejects --port", []string{"status", "--port", "1"}, 2},
		{"status rejects --wait", []string{"status", "--wait", "1"}, 2},
		{"stop rejects --wait 0", []string{"stop", "--wait", "0"}, 2},
		{"stop rejects --wait 0.5", []string{"stop", "--wait", "0.5"}, 2},
		{"both --pi and --dir refused", []string{"status", "--pi", "work", "--dir", "/tmp/x"}, 2},
		{"--version exits 0", []string{"--version"}, 0},
		{"--help exits 0", []string{"--help"}, 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, out := captureOutput(t, func() int { return Run(tc.args, nil) })
			if code != tc.want {
				t.Fatalf("Run(%v) = %d, want %d; output:\n%s", tc.args, code, tc.want, out)
			}
		})
	}
}

// Ports apps/p4/test/command.test.ts:273,319,352 (status, list, stop against live/starting/hung sockets)
func TestCLIStatusListStopAndApplyOverSockets(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX socket permissions")
	}
	home := shortHome(t)
	dataDir, err := base.OpenDataDir(filepath.Join(home, ".pig-roam", "default"))
	if err != nil {
		t.Fatal(err)
	}
	if err := base.KeepPickedPort(dataDir, 18799); err != nil {
		t.Fatal(err)
	}

	// 1. Not running -> status exits 1 ("not running"), stop exits 0 ("not running"), list shows stopped.
	code, out := captureOutput(t, func() int { return Run([]string{"status"}, nil) })
	if code != 1 || !strings.Contains(out, "not running") {
		t.Fatalf("stopped status = (%d, %q)", code, out)
	}
	code, out = captureOutput(t, func() int { return Run([]string{"stop"}, nil) })
	if code != 0 || strings.TrimSpace(out) != "not running" {
		t.Fatalf("stopped stop = (%d, %q)", code, out)
	}
	code, out = captureOutput(t, func() int { return Run([]string{"list"}, nil) })
	if code != 0 || !strings.Contains(out, "default") || !strings.Contains(out, "stopped") || !strings.Contains(out, "18799") {
		t.Fatalf("stopped list = (%d, %q)", code, out)
	}

	// 2. Stand-in running server + supervisor: status reports running/port/pid/supervisor/version; apply dispatches over server.sock.
	srvPID := os.Getpid()
	supTaken, err := base.TakeSocket(base.SupervisorSocketPath(dataDir), context.Background(), func(req any) (any, error) {
		m, _ := req.(map[string]any)
		if m["kind"] == "status" {
			return map[string]any{"kind": "supervising", "pid": srvPID, "server": srvPID}, nil
		}
		return map[string]any{"kind": "invalid"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer supTaken.Socket.Release()

	srvTaken, err := base.TakeSocket(base.ServerSocketPath(dataDir), context.Background(), func(req any) (any, error) {
		m, _ := req.(map[string]any)
		switch m["kind"] {
		case "status":
			return map[string]any{
				"kind":      "running",
				"pid":       srvPID,
				"workers":   []int{},
				"port":      18799,
				"version":   "0.2.0",
				"startedAt": base.EpochNow(),
			}, nil
		case "command":
			if m["name"] == "apply" {
				return map[string]any{
					"kind": "answer",
					"value": base.ApplyAnswer{
						ApplyRecord: base.ApplyRecord{
							Seq:           1,
							AppliedAt:     base.EpochNow(),
							Steps:         []base.ApplyStepRecord{},
							Stopped:       nil,
							RestartNeeded: []string{},
							Comparison:    base.BaseComparison{Kind: "compared"},
						},
						Lines: []string{"reloaded: p4.control"},
					},
				}, nil
			}
			return map[string]any{"kind": "unknown", "name": m["name"]}, nil
		default:
			return map[string]any{"kind": "invalid"}, nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srvTaken.Socket.Release()

	code, out = captureOutput(t, func() int { return Run([]string{"status", "--pi", "default"}, nil) })
	if code != 0 || !strings.Contains(out, "running") || !strings.Contains(out, "18799") || !strings.Contains(out, "supervisor") || !strings.Contains(out, "0.2.0") {
		t.Fatalf("running status = (%d, %q)", code, out)
	}
	code, out = captureOutput(t, func() int { return Run([]string{"apply", "--pi", "default"}, nil) })
	if code != 0 || !strings.Contains(out, "reloaded: p4.control") || !strings.Contains(out, "applied") {
		t.Fatalf("apply = (%d, %q)", code, out)
	}
	_ = srvTaken.Socket.Release()
	_ = supTaken.Socket.Release()

	// 3. Starting foreground server answers stop with status until commands are ready, then stops cleanly.
	var stops atomic.Int32
	var running atomic.Bool
	var startSock base.HeldSocket
	takenStart, err := base.TakeSocket(base.ServerSocketPath(dataDir), context.Background(), func(req any) (any, error) {
		m, _ := req.(map[string]any)
		st := func() map[string]any {
			if running.Load() {
				return map[string]any{"kind": "running", "pid": srvPID, "workers": []int{}, "port": 18799, "version": "test", "startedAt": 0}
			}
			return map[string]any{"kind": "starting", "pid": srvPID, "workers": []int{}}
		}
		if m["kind"] == "status" {
			return st(), nil
		}
		stops.Add(1)
		if !running.Load() {
			ans := st()
			running.Store(true)
			return ans, nil
		}
		go func() {
			time.Sleep(10 * time.Millisecond)
			if startSock != nil {
				_ = startSock.Release()
			}
		}()
		return map[string]any{"kind": "answer", "value": "stopping"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	startSock = takenStart.Socket
	code, out = captureOutput(t, func() int { return Run([]string{"stop", "--wait", "3"}, nil) })
	if code != 0 || strings.TrimSpace(out) != "stopped" || stops.Load() < 2 {
		t.Fatalf("stop during starting = (%d, %q, stops=%d)", code, out, stops.Load())
	}

	// 4. Hung supervisor reports "supervisor not answering" in status and list.
	hungSup, err := base.TakeSocket(base.SupervisorSocketPath(dataDir), context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer hungSup.Socket.Release()
	code, out = captureOutput(t, func() int { return Run([]string{"status"}, nil) })
	if code != 1 || !strings.HasPrefix(out, "supervisor not answering") {
		t.Fatalf("hung supervisor status = (%d, %q)", code, out)
	}
	code, out = captureOutput(t, func() int { return Run([]string{"list"}, nil) })
	if code != 0 || !strings.Contains(out, "supervisor not answering") {
		t.Fatalf("hung supervisor list = (%d, %q)", code, out)
	}
}

func TestCLIRootMatchesRuntimeBaseDirAndHonorsPigRoamHome(t *testing.T) {
	home := shortHome(t)
	rtBase, err := pigroamrt.BaseDir("")
	if err != nil {
		t.Fatal(err)
	}
	cliRoot, err := base.PisRoot()
	if err != nil {
		t.Fatal(err)
	}
	wantDefault := filepath.Join(home, ".pig-roam")
	if rtBase != wantDefault || cliRoot != wantDefault {
		t.Fatalf("default root mismatch: runtime.BaseDir=%q base.PisRoot=%q want=%q", rtBase, cliRoot, wantDefault)
	}
	if _, err := os.Stat(filepath.Join(home, ".pi", "p4")); !os.IsNotExist(err) {
		t.Fatalf("expected ~/.pi/p4 untouched, got stat err=%v", err)
	}

	custom := filepath.Join(home, "custom-home")
	t.Setenv("PIG_ROAM_HOME", custom)
	customData, err := base.OpenDataDir(filepath.Join(custom, "work"))
	if err != nil {
		t.Fatal(err)
	}
	if err := base.KeepPickedPort(customData, 19876); err != nil {
		t.Fatal(err)
	}
	code, out := captureOutput(t, func() int { return Run([]string{"list"}, nil) })
	if code != 0 || !strings.Contains(out, "work") || !strings.Contains(out, "19876") {
		t.Fatalf("PIG_ROAM_HOME list = (%d, %q)", code, out)
	}
	code, out = captureOutput(t, func() int { return Run([]string{"status", "--pi", "work"}, nil) })
	if code != 1 || !strings.Contains(out, "not running") {
		t.Fatalf("PIG_ROAM_HOME status = (%d, %q)", code, out)
	}
}

func TestResolveServerStartup(t *testing.T) {
	home := shortHome(t)
	t.Setenv("PIG_ROAM_LANE", "")
	t.Setenv("PIG_ROAM_ISOLATED_ROOT", "")

	newDir := func(t *testing.T, name, piJSON string) string {
		t.Helper()
		dir, err := base.OpenDataDir(filepath.Join(home, ".pig-roam", name))
		if err != nil {
			t.Fatal(err)
		}
		if piJSON != "" {
			if err := base.WritePrivate(filepath.Join(dir, "pi.json"), piJSON); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}

	assertStatus := func(t *testing.T, startup resolvedServerStartup, wantLane transport.Lane, wantLocked bool) {
		t.Helper()
		cfg := startup.Config
		srv, err := server.New(server.Config{
			Host:                   cfg.Host,
			Port:                   cfg.Port,
			AllowRemote:            cfg.AllowRemote,
			AllowRemoteTerminal:    cfg.AllowRemoteTerminal,
			AllowUserCLIExtensions: cfg.AllowUserCLIExtensions,
			Lane:                   cfg.Lane,
			TransportSpecs:         startup.TransportSpecs,
			CWD:                    t.TempDir(),
		})
		if err != nil {
			t.Fatalf("server.New: %v", err)
		}
		if srv.PlatformRegistries().Relays.PolicyLocked() != wantLocked {
			t.Fatalf("PolicyLocked() = %v, want %v", srv.PlatformRegistries().Relays.PolicyLocked(), wantLocked)
		}
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/api/v2/transport/status", nil)
		req.RemoteAddr = ""
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		var st struct {
			Lane       transport.Lane `json:"lane"`
			LanePolicy struct {
				Locked          bool `json:"locked"`
				AllowPortal     bool `json:"allowPortal"`
				AllowTrustedLAN bool `json:"allowTrustedLAN"`
			} `json:"lanePolicy"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
			t.Fatalf("decode status: %v", err)
		}
		if st.Lane != wantLane || st.LanePolicy.Locked != wantLocked || (wantLocked && (st.LanePolicy.AllowPortal || st.LanePolicy.AllowTrustedLAN)) {
			t.Fatalf("unexpected transport status: %+v", st)
		}
	}

	t.Run("empty", func(t *testing.T) {
		defaultDir := newDir(t, "default", "")
		cfg, err := parseServerCLIConfig(nil)
		if err != nil {
			t.Fatal(err)
		}
		startup, err := resolveServerStartup(cfg, defaultDir)
		if err != nil {
			t.Fatal(err)
		}
		got := startup.Config
		if !startup.KeepPicked || got.Host != base.DefaultHost || got.Port != base.DefaultPort ||
			got.AllowRemote || got.AllowRemoteTerminal || got.AllowUserCLIExtensions ||
			got.Lane != transport.LanePersonal || len(startup.TransportSpecs) != 0 {
			t.Fatalf("unexpected default startup: %+v", startup)
		}

		namedDir := newDir(t, "work", "")
		namedCfg, _ := parseServerCLIConfig([]string{"--pi", "work"})
		namedStartup, err := resolveServerStartup(namedCfg, namedDir)
		if err != nil || !namedStartup.KeepPicked || namedStartup.Config.Port != 0 ||
			namedStartup.Config.Host != base.DefaultHost || len(namedStartup.TransportSpecs) != 0 {
			t.Fatalf("unexpected named startup: (%+v, err=%v)", namedStartup, err)
		}
	})

	t.Run("picked port and precedence", func(t *testing.T) {
		pickedDir := newDir(t, "picked-only", "")
		if err := base.KeepPickedPort(pickedDir, 41234); err != nil {
			t.Fatal(err)
		}
		cfg, err := parseServerCLIConfig([]string{"--dir", pickedDir})
		if err != nil {
			t.Fatal(err)
		}
		startup, err := resolveServerStartup(cfg, pickedDir)
		if err != nil || startup.KeepPicked || startup.Config.Port != 41234 {
			t.Fatalf("picked-only startup = (%+v, %v), want port 41234 KeepPicked=false", startup, err)
		}

		declaredDir := newDir(t, "declared-over-picked", `{"port":9120}`)
		if err := base.KeepPickedPort(declaredDir, 41235); err != nil {
			t.Fatal(err)
		}
		declaredCfg, _ := parseServerCLIConfig([]string{"--dir", declaredDir})
		declaredStartup, err := resolveServerStartup(declaredCfg, declaredDir)
		if err != nil || declaredStartup.KeepPicked || declaredStartup.Config.Port != 9120 {
			t.Fatalf("declared-over-picked startup = (%+v, %v), want port 9120 KeepPicked=false", declaredStartup, err)
		}

		flagCfg, _ := parseServerCLIConfig([]string{"--dir", declaredDir, "--port", "9121"})
		flagStartup, err := resolveServerStartup(flagCfg, declaredDir)
		if err != nil || flagStartup.KeepPicked || flagStartup.Config.Port != 9121 {
			t.Fatalf("flag-over-declared startup = (%+v, %v), want port 9121 KeepPicked=false", flagStartup, err)
		}
	})

	t.Run("file", func(t *testing.T) {
		dir := newDir(t, "from-file", `{
			"host": "0.0.0.0", "port": 9123,
			"allowRemote": true, "allowRemoteTerminal": true,
			"allowUserCliExtensions": true, "lane": "sandbox"
		}`)
		cfg, err := parseServerCLIConfig([]string{"--dir", dir})
		if err != nil {
			t.Fatal(err)
		}
		startup, err := resolveServerStartup(cfg, dir)
		got := startup.Config
		if err != nil || startup.KeepPicked || got.Host != "0.0.0.0" || got.Port != 9123 ||
			!got.AllowRemote || !got.AllowRemoteTerminal || !got.AllowUserCLIExtensions ||
			got.Lane != transport.LaneSandbox || len(startup.TransportSpecs) != 0 {
			t.Fatalf("unexpected file startup: (%+v, err=%v)", startup, err)
		}

		lbDir := newDir(t, "from-file-lb", `{"host":"127.0.0.1","port":9124,"allowRemote":true,"allowRemoteTerminal":false,"lane":"enterprise"}`)
		lbCfg, _ := parseServerCLIConfig([]string{"--dir", lbDir})
		lbStartup, err := resolveServerStartup(lbCfg, lbDir)
		if err != nil {
			t.Fatal(err)
		}
		if len(lbStartup.TransportSpecs) != 0 {
			t.Fatalf("unexpected transport specs for absent profile: %+v", lbStartup.TransportSpecs)
		}
		assertStatus(t, lbStartup, transport.LaneEnterprise, false)
	})

	t.Run("explicit override and false", func(t *testing.T) {
		dir := newDir(t, "override", `{"host":"0.0.0.0","port":9125,"allowRemote":true,"allowRemoteTerminal":true,"lane":"sandbox"}`)
		t.Setenv("PIG_ROAM_LANE", "enterprise")

		envCfg, _ := parseServerCLIConfig([]string{"--dir", dir})
		if envStartup, err := resolveServerStartup(envCfg, dir); err != nil || envStartup.Config.Lane != transport.LaneEnterprise {
			t.Fatalf("env lane = (%+v, %v), want enterprise", envStartup, err)
		}

		cfg, err := parseServerCLIConfig([]string{
			"--dir", dir, "--host", "127.0.0.1", "--port", "0",
			"--allow-remote=false", "--allow-remote-terminal=false", "--lane", "personal",
		})
		if err != nil {
			t.Fatal(err)
		}
		startup, err := resolveServerStartup(cfg, dir)
		got := startup.Config
		if err != nil || got.Host != "127.0.0.1" || got.Port != 0 ||
			got.AllowRemote || got.AllowRemoteTerminal || got.Lane != transport.LanePersonal ||
			len(startup.TransportSpecs) != 0 {
			t.Fatalf("unexpected overridden startup: (%+v, %v)", startup, err)
		}
	})

	t.Run("conflicts and invalid fail before runtime or listeners", func(t *testing.T) {
		cases := []struct {
			name     string
			piJSON   string
			envLane  string
			args     []string
			wantCode int
			wantErr  string
		}{
			{"non-loopback without allowRemote", `{"host":"0.0.0.0"}`, "", nil, 1, "refusing to bind to non-loopback host"},
			{"explicit allow-remote=false conflict", `{"host":"0.0.0.0","allowRemote":true}`, "", []string{"--allow-remote=false"}, 1, "refusing to bind to non-loopback host"},
			{"invalid pi.json lane", `{"lane":"bogus"}`, "", nil, 1, "invalid lane"},
			{"invalid --lane flag", `{}`, "", []string{"--lane", "bogus"}, 2, "invalid lane"},
			{"invalid PIG_ROAM_LANE", `{}`, "bogus", nil, 1, "invalid lane"},
			{"sovereign rejects non-loopback pi.json", `{"host":"0.0.0.0","allowRemote":true,"lane":"sovereign"}`, "", nil, 1, `rejected by lane "sovereign"`},
			{"PIG_ROAM_LANE=sovereign rejects non-loopback", `{"host":"0.0.0.0","allowRemote":true,"lane":"personal"}`, "sovereign", nil, 1, `rejected by lane "sovereign"`},
			{"locked pi.json lane rejects --lane downgrade", `{"lane":"sovereign"}`, "", []string{"--lane", "personal"}, 1, `cannot override locked lane "sovereign" from pi.json`},
			{"locked pi.json lane rejects PIG_ROAM_LANE downgrade", `{"lane":"sovereign"}`, "enterprise", nil, 1, `cannot override locked lane "sovereign" from pi.json`},
		}
		for i, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Setenv("PIG_ROAM_LANE", tc.envLane)
				dir := newDir(t, "bad-"+string(rune('a'+i)), tc.piJSON)
				args := append([]string{"--dir", dir}, tc.args...)
				code, out := captureOutput(t, func() int { return RunServer(args) })
				if code != tc.wantCode || !strings.Contains(out, tc.wantErr) {
					t.Fatalf("RunServer(%v) = (%d, %q), want (%d, %q)", args, code, out, tc.wantCode, tc.wantErr)
				}
			})
		}
	})

	t.Run("locked sovereign loopback", func(t *testing.T) {
		sovDir := newDir(t, "sovereign-lb", `{"lane":"sovereign"}`)
		cfg, _ := parseServerCLIConfig([]string{"--dir", sovDir})
		startup, err := resolveServerStartup(cfg, sovDir)
		if err != nil || startup.Config.Lane != transport.LaneSovereign ||
			startup.Config.Host != base.DefaultHost || len(startup.TransportSpecs) != 0 {
			t.Fatalf("unexpected sovereign startup: (%+v, %v)", startup, err)
		}
		assertStatus(t, startup, transport.LaneSovereign, true)
	})

	t.Run("resolved transport specs from saved active profiles", func(t *testing.T) {
		t.Run("explicit saved LAN active profile", func(t *testing.T) {
			dir := newDir(t, "lan-explicit", `{
				"host": "0.0.0.0", "port": 9130, "allowRemote": true,
				"lane": "personal", "transport": {"active": ["lan"]}
			}`)
			cfg, err := parseServerCLIConfig([]string{"--dir", dir})
			if err != nil {
				t.Fatal(err)
			}
			startup, err := resolveServerStartup(cfg, dir)
			if err != nil {
				t.Fatalf("resolveServerStartup: %v", err)
			}
			want := []server.TransportBackendSpec{{
				Kind: transport.BackendLAN,
				Config: transport.BackendConfig{
					Lane:        transport.LanePersonal,
					BindHost:    "0.0.0.0",
					ListenPort:  9130,
					TrustedLAN:  true,
					TLSRequired: false,
				},
			}}
			if !reflect.DeepEqual(startup.TransportSpecs, want) {
				t.Fatalf("TransportSpecs = %+v, want %+v", startup.TransportSpecs, want)
			}
		})

		t.Run("explicit saved LAN active profile rejects pi.json port 0 and allows --port 0 or undeclared named port", func(t *testing.T) {
			invalidDir := newDir(t, "lan-zero-port-invalid", `{
				"host": "0.0.0.0", "port": 0, "allowRemote": true,
				"transport": {"active": ["lan"]}
			}`)
			invalidCfg, err := parseServerCLIConfig([]string{"--dir", invalidDir})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := resolveServerStartup(invalidCfg, invalidDir); err == nil || !strings.Contains(err.Error(), `"port" must be a port number`) {
				t.Fatalf("expected pi.json port 0 rejected, got %v", err)
			}

			dir := newDir(t, "lan-zero-port", `{
				"host": "0.0.0.0", "allowRemote": true,
				"transport": {"active": ["lan"]}
			}`)
			if err := base.KeepPickedPort(dir, 41321); err != nil {
				t.Fatal(err)
			}
			cfg, err := parseServerCLIConfig([]string{"--dir", dir, "--port", "0"})
			if err != nil {
				t.Fatal(err)
			}
			startup, err := resolveServerStartup(cfg, dir)
			if err != nil {
				t.Fatalf("resolveServerStartup --port 0: %v", err)
			}
			if startup.KeepPicked || startup.Config.Port != 0 {
				t.Fatalf("startup for --port 0 = (%+v), want Port=0 KeepPicked=false", startup)
			}
			want := []server.TransportBackendSpec{{
				Kind: transport.BackendLAN,
				Config: transport.BackendConfig{
					Lane:        transport.LanePersonal,
					BindHost:    "0.0.0.0",
					ListenPort:  0,
					TrustedLAN:  true,
					TLSRequired: false,
				},
			}}
			if !reflect.DeepEqual(startup.TransportSpecs, want) {
				t.Fatalf("TransportSpecs = %+v, want %+v", startup.TransportSpecs, want)
			}
			picked, err := base.PickedPort(dir)
			if err != nil || picked == nil || *picked != 41321 {
				t.Fatalf("PickedPort after --port 0 = (%v, %v), want 41321", picked, err)
			}

			namedDir := newDir(t, "lan-named-zero", `{
				"host": "192.168.1.50", "allowRemote": true,
				"transport": {"active": ["lan"]}
			}`)
			namedCfg, err := parseServerCLIConfig([]string{"--pi", "lan-named-zero"})
			if err != nil {
				t.Fatal(err)
			}
			namedStartup, err := resolveServerStartup(namedCfg, namedDir)
			if err != nil {
				t.Fatalf("resolveServerStartup named zero port: %v", err)
			}
			if !namedStartup.KeepPicked {
				t.Fatalf("named KeepPicked = false, want true")
			}
			wantNamed := []server.TransportBackendSpec{{
				Kind: transport.BackendLAN,
				Config: transport.BackendConfig{
					Lane:        transport.LanePersonal,
					BindHost:    "192.168.1.50",
					ListenPort:  0,
					TrustedLAN:  true,
					TLSRequired: false,
				},
			}}
			if !reflect.DeepEqual(namedStartup.TransportSpecs, wantNamed) {
				t.Fatalf("named TransportSpecs = %+v, want %+v", namedStartup.TransportSpecs, wantNamed)
			}
		})

		t.Run("absent profiles produce no transport specs", func(t *testing.T) {
			cases := []struct {
				name   string
				piJSON string
			}{
				{"missing transport", `{"host":"0.0.0.0","port":9131,"allowRemote":true}`},
				{"empty transport object", `{"host":"0.0.0.0","port":9131,"allowRemote":true,"transport":{}}`},
				{"empty active list", `{"host":"0.0.0.0","port":9131,"allowRemote":true,"transport":{"active":[]}}`},
			}
			for i, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					dir := newDir(t, "absent-"+string(rune('a'+i)), tc.piJSON)
					cfg, err := parseServerCLIConfig([]string{"--dir", dir})
					if err != nil {
						t.Fatal(err)
					}
					startup, err := resolveServerStartup(cfg, dir)
					if err != nil {
						t.Fatalf("resolveServerStartup: %v", err)
					}
					if len(startup.TransportSpecs) != 0 {
						t.Fatalf("TransportSpecs = %+v, want empty", startup.TransportSpecs)
					}
				})
			}
		})

		t.Run("zero host, no allowRemote, and disallowed profiles are rejected", func(t *testing.T) {
			cases := []struct {
				name    string
				piJSON  string
				wantErr string
			}{
				{
					name:    "LAN with zero host defaults to loopback",
					piJSON:  `{"host":"","port":9132,"allowRemote":true,"transport":{"active":["lan"]}}`,
					wantErr: `transport "lan" requires explicit non-loopback host and allowRemote`,
				},
				{
					name:    "LAN with non-loopback host and no allowRemote",
					piJSON:  `{"host":"0.0.0.0","port":9132,"transport":{"active":["lan"]}}`,
					wantErr: "refusing to bind to non-loopback host",
				},
				{
					name:    "LAN with zero host and no allowRemote",
					piJSON:  `{"port":9132,"transport":{"active":["lan"]}}`,
					wantErr: `transport "lan" requires explicit non-loopback host and allowRemote`,
				},
				{
					name:    "disallowed LAN in sovereign lane",
					piJSON:  `{"host":"0.0.0.0","port":9132,"allowRemote":true,"lane":"sovereign","transport":{"active":["lan"]}}`,
					wantErr: `rejected by lane "sovereign"`,
				},
				{
					name:    "disallowed tsnet in sovereign lane",
					piJSON:  `{"lane":"sovereign","transport":{"active":["tsnet"]}}`,
					wantErr: `transport "tsnet" rejected by lane "sovereign"`,
				},
				{
					name:    "disallowed portal profile",
					piJSON:  `{"transport":{"active":["portal"]}}`,
					wantErr: `transport "portal" is unsupported via pi.json transport.active`,
				},
				{
					name:    "disallowed proxy profile",
					piJSON:  `{"transport":{"active":["proxy"]}}`,
					wantErr: `transport "proxy" is unsupported via pi.json transport.active`,
				},
				{
					name:    "unknown profile",
					piJSON:  `{"transport":{"active":["bogus"]}}`,
					wantErr: `unknown transport "bogus"`,
				},
			}
			for i, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					dir := newDir(t, "reject-spec-"+string(rune('a'+i)), tc.piJSON)
					cfg, err := parseServerCLIConfig([]string{"--dir", dir})
					if err != nil {
						t.Fatal(err)
					}
					if _, err := resolveServerStartup(cfg, dir); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
						t.Fatalf("resolveServerStartup err = %v, want substring %q", err, tc.wantErr)
					}
				})
			}
		})
	})
}

func TestListStoppedPriorityAndNeverStarted(t *testing.T) {
	home := shortHome(t)
	root := filepath.Join(home, ".pig-roam")

	// Never-started directories (default, named, and config-only) must not appear in list.
	defaultDir, err := base.OpenDataDir(filepath.Join(root, "default"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := base.OpenDataDir(filepath.Join(root, "never")); err != nil {
		t.Fatal(err)
	}
	configOnlyDir, err := base.OpenDataDir(filepath.Join(root, "config-only"))
	if err != nil {
		t.Fatal(err)
	}
	if err := base.WritePrivate(filepath.Join(configOnlyDir, "pi.json"), `{"port":9149}`); err != nil {
		t.Fatal(err)
	}

	// Stopped Pi with only port.json.
	pickedOnly, err := base.OpenDataDir(filepath.Join(root, "picked"))
	if err != nil {
		t.Fatal(err)
	}
	if err := base.KeepPickedPort(pickedOnly, 41501); err != nil {
		t.Fatal(err)
	}

	// Stopped Pi with declared pi.json port overriding port.json.
	declaredDir, err := base.OpenDataDir(filepath.Join(root, "declared"))
	if err != nil {
		t.Fatal(err)
	}
	if err := base.WritePrivate(filepath.Join(declaredDir, "pi.json"), `{"port":9150}`); err != nil {
		t.Fatal(err)
	}
	if err := base.KeepPickedPort(declaredDir, 41502); err != nil {
		t.Fatal(err)
	}

	// Stopped Pi with pi.json omitting port falls back to port.json.
	fallbackDir, err := base.OpenDataDir(filepath.Join(root, "fallback"))
	if err != nil {
		t.Fatal(err)
	}
	if err := base.WritePrivate(filepath.Join(fallbackDir, "pi.json"), `{}`); err != nil {
		t.Fatal(err)
	}
	if err := base.KeepPickedPort(fallbackDir, 41503); err != nil {
		t.Fatal(err)
	}

	// Malformed port.json must be surfaced as unknown, never silently treated as never-started.
	badPortDir, err := base.OpenDataDir(filepath.Join(root, "bad-port"))
	if err != nil {
		t.Fatal(err)
	}
	if err := base.WritePrivate(filepath.Join(badPortDir, "port.json"), `{"port":0}`); err != nil {
		t.Fatal(err)
	}

	code, out := captureOutput(t, func() int { return Run([]string{"list"}, nil) })
	if code != 0 {
		t.Fatalf("list exit = %d, out:\n%s", code, out)
	}
	for _, absent := range []string{"default", "never", "config-only", "9149"} {
		if strings.Contains(out, absent) {
			t.Fatalf("never-started instance %q should not be listed:\n%s", absent, out)
		}
	}
	for _, want := range []string{"picked", "41501", "declared", "9150", "fallback", "41503", "bad-port", "unknown"} {
		if !strings.Contains(out, want) {
			t.Fatalf("list missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "41502") {
		t.Fatalf("declared pi.json port should take priority over picked port 41502:\n%s", out)
	}
	if err := base.WritePrivate(filepath.Join(declaredDir, "port.json"), `{"port":0}`); err != nil {
		t.Fatal(err)
	}
	if row, ok := listRowOf("declared", declaredDir); !ok || row[1] != "stopped" || row[2] != "9150" {
		t.Fatalf("a shadowed invalid port.json changed the declared port: %v", row)
	}

	// Real runtime start + clean shutdown with neither pi.json nor port.json keeps chord/
	// (while removing instance.json) and remains listed as stopped with default port 8799.
	rt, err := pigroamrt.Start(context.Background(), pigroamrt.Options{
		Name:    base.DefaultPi,
		DataDir: defaultDir,
		HomeDir: home,
		CWD:     home,
		Version: "test",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := rt.Close(shutCtx); err != nil {
		t.Fatalf("runtime.Close: %v", err)
	}
	for _, absentFile := range []string{"pi.json", "port.json", "instance.json"} {
		if _, err := os.Stat(filepath.Join(defaultDir, absentFile)); !os.IsNotExist(err) {
			t.Fatalf("expected %s absent after clean --port 0 style runtime shutdown, stat err=%v", absentFile, err)
		}
	}
	code, out = captureOutput(t, func() int { return Run([]string{"list"}, nil) })
	if code != 0 || !strings.Contains(out, "default") || !strings.Contains(out, "stopped") || !strings.Contains(out, "8799") {
		t.Fatalf("started-then-stopped default list = (%d, %q)", code, out)
	}
}

const runServerHelperEnv = "PIG_ROAM_TEST_RUN_SERVER_HELPER"

func TestRunServerHelperProcess(t *testing.T) {
	if os.Getenv(runServerHelperEnv) != "1" {
		return
	}
	for i, arg := range os.Args {
		if arg == "--" {
			os.Exit(RunServer(os.Args[i+1:]))
		}
	}
	os.Exit(2)
}

func redactSignInLinks(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if idx := strings.Index(line, ". Open "); idx >= 0 {
			lines[i] = line[:idx] + ". Open <redacted>"
		}
	}
	return strings.Join(lines, "\n")
}

func newIsolatedRunServerCmd(t *testing.T, extraEnv ...string) (*exec.Cmd, context.CancelFunc, string) {
	t.Helper()
	root := shortHome(t)
	homeDir, profileDir, tmpDir := filepath.Join(root, "home"), filepath.Join(root, "profile"), filepath.Join(root, "tmp")
	isoRoot, cwdDir := filepath.Join(root, "iso"), filepath.Join(root, "cwd")
	pigHome, piHome, agentDir := filepath.Join(homeDir, ".pig"), filepath.Join(homeDir, ".pi"), filepath.Join(homeDir, ".pig", "agent")
	for _, dir := range []string{homeDir, profileDir, tmpDir, isoRoot, cwdDir, piHome, agentDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	dataDir, err := base.OpenDataDir(filepath.Join(isoRoot, "data", "work"))
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	// The limit only ends a server that hangs. It is the test run's own deadline, because a start under -race on a busy runner has no useful fixed limit.
	ctx, cancel := context.WithCancel(context.Background())
	if deadline, ok := t.Deadline(); ok {
		cancel()
		ctx, cancel = context.WithDeadline(context.Background(), deadline.Add(-10*time.Second))
	}
	cmd := exec.CommandContext(ctx, exe,
		"-test.run=^TestRunServerHelperProcess$", "--",
		"--pi", "work", "--isolated-root", isoRoot, "--cwd", cwdDir,
	)
	cmd.WaitDelay = 3 * time.Second
	cmd.Dir = cwdDir
	cmd.Env = append([]string{
		runServerHelperEnv + "=1",
		"HOME=" + homeDir, "USERPROFILE=" + profileDir,
		"PIG_HOME=" + pigHome, "PI_HOME=" + piHome,
		"PIG_CODING_AGENT_DIR=" + agentDir, "PI_CODING_AGENT_DIR=" + agentDir,
		"TMPDIR=" + tmpDir, "TEMP=" + tmpDir, "TMP=" + tmpDir,
		"PATH=",
	}, extraEnv...)
	if sysRoot := os.Getenv("SystemRoot"); sysRoot != "" {
		cmd.Env = append(cmd.Env, "SystemRoot="+sysRoot)
	}
	return cmd, cancel, dataDir
}

func TestRunServerStartServingReadyAndPortJSON(t *testing.T) {
	for _, origin := range []string{"https://roam.example.com:8443", "https://roam.example.com"} {
		t.Run("ready persists picked port before first readiness "+origin, func(t *testing.T) {
			cmd, cancel, dataDir := newIsolatedRunServerCmd(t, "PIG_ROAM_PUBLIC_URL="+origin)
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				cancel()
				t.Fatalf("StdoutPipe: %v", err)
			}
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			if err := cmd.Start(); err != nil {
				cancel()
				t.Fatalf("start RunServer helper: %v", err)
			}
			waited := false
			defer func() {
				cancel()
				if !waited {
					if cmd.Process != nil {
						_ = cmd.Process.Kill()
					}
					_ = stdout.Close()
					_ = cmd.Wait()
				}
			}()

			readyPrefix := fmt.Sprintf("pig-roam on %s, port ", dataDir)
			var outLines []string
			var firstReady, publicURLSeen bool
			var pickedPort int
			sc := bufio.NewScanner(stdout)
			for sc.Scan() {
				line := sc.Text()
				outLines = append(outLines, line)
				if !firstReady && strings.HasPrefix(line, readyPrefix) {
					firstReady = true
					picked, err := base.PickedPort(dataDir)
					if err != nil || picked == nil || *picked <= 0 || *picked == 8443 {
						t.Errorf("PickedPort at first readiness = (%v, %v), want actual TCP port != 8443", picked, err)
					} else {
						pickedPort = *picked
						wantPrefix := fmt.Sprintf("%s%d", readyPrefix, pickedPort)
						if !strings.HasPrefix(line, wantPrefix) || (len(line) > len(wantPrefix) && line[len(wantPrefix)] != '.') {
							t.Errorf("first readiness line did not match picked port %d: %q", pickedPort, redactSignInLinks(line))
						}
					}
					if _, err := os.Stat(filepath.Join(dataDir, "pi.json")); !os.IsNotExist(err) {
						t.Errorf("expected pi.json absent at readiness, stat err=%v", err)
					}
				}
				if !publicURLSeen && strings.Contains(line, "listening at ") {
					publicURLSeen = true
					if !firstReady {
						t.Errorf("listening line arrived before first readiness: %q", redactSignInLinks(line))
					}
					if !strings.HasSuffix(line, "listening at "+origin) {
						t.Errorf("listening line = %q, want public URL %s", redactSignInLinks(line), origin)
					}
					status, err := askServerStatus(dataDir, base.AskTimeout)
					if err != nil || status.Kind != base.ReplyAnswered || status.Answer.Kind != "running" || status.Answer.Port != pickedPort {
						t.Errorf("control socket returned state %q, port %d, err %v; want running on actual port %d", status.Answer.Kind, status.Answer.Port, err, pickedPort)
					}
					reply, err := base.AskServer(dataDir, base.ServerRequest{Kind: "command", Name: "stop"}, 5*time.Second)
					if err != nil || reply.Kind != base.ReplyAnswered {
						t.Errorf("AskServer stop = (%+v, %v), want answered", reply, err)
					}
				}
			}
			scanErr := sc.Err()
			waited = true
			waitErr := cmd.Wait()
			diag := func() string {
				return fmt.Sprintf("\nstdout:\n%s\nstderr:\n%s",
					redactSignInLinks(strings.Join(outLines, "\n")), redactSignInLinks(stderr.String()))
			}
			if scanErr != nil {
				t.Fatalf("stdout scanner error: %v%s", scanErr, diag())
			}
			if !firstReady || !publicURLSeen {
				t.Fatalf("missing readiness (firstReady=%v publicURLSeen=%v waitErr=%v)%s", firstReady, publicURLSeen, waitErr, diag())
			}
			if waitErr != nil {
				t.Fatalf("RunServer exit error = %v, want nil%s", waitErr, diag())
			}
			if _, err := os.Stat(filepath.Join(dataDir, "pi.json")); !os.IsNotExist(err) {
				t.Fatalf("expected pi.json absent after shutdown, stat err=%v", err)
			}
			if pickedAfter, err := base.PickedPort(dataDir); err != nil || pickedAfter == nil || *pickedAfter != pickedPort {
				t.Fatalf("PickedPort after shutdown = (%v, %v), want %d", pickedAfter, err, pickedPort)
			}
		})
	}

	t.Run("startup error never prints ready", func(t *testing.T) {
		cases := []struct {
			name, piJSON, portJSON, wantErr string
		}{
			{"unsupported transport", `{"transport":{"active":["portal"]}}`, "", `transport "portal" is unsupported via pi.json transport.active`},
			{"invalid persisted port", "", `{"port":0}`, `"port" must be a port number`},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				cmd, cancel, dataDir := newIsolatedRunServerCmd(t)
				defer cancel()
				files := []struct{ name, want string }{
					{"pi.json", tc.piJSON},
					{"port.json", tc.portJSON},
				}
				for _, f := range files {
					if f.want != "" {
						if err := base.WritePrivate(filepath.Join(dataDir, f.name), f.want); err != nil {
							t.Fatal(err)
						}
					}
				}
				outBytes, err := cmd.CombinedOutput()
				out := redactSignInLinks(string(outBytes))
				var exitErr *exec.ExitError
				if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
					t.Fatalf("RunServer exit = %v, want exit code 1\noutput:\n%s", err, out)
				}
				if strings.Contains(out, "pig-roam on ") || strings.Contains(out, "listening at ") {
					t.Fatalf("startup error must never print ready\noutput:\n%s", out)
				}
				if !strings.Contains(out, tc.wantErr) {
					t.Fatalf("output = %q, want substring %q", out, tc.wantErr)
				}
				for _, f := range files {
					p := filepath.Join(dataDir, f.name)
					if f.want != "" {
						if got, err := os.ReadFile(p); err != nil || string(got) != f.want {
							t.Fatalf("%s = (%q, %v), want unchanged %q", f.name, string(got), err, f.want)
						}
					} else if _, err := os.Stat(p); !os.IsNotExist(err) {
						t.Fatalf("expected %s absent, stat err=%v", f.name, err)
					}
				}
			})
		}
	})
}
