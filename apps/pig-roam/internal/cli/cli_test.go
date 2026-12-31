package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
	// Simulate a distinct Windows profile without consulting the real one.
	t.Setenv("USERPROFILE", t.TempDir())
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
	if err := base.KeepPort(dataDir, 18799); err != nil {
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
	if err := base.KeepPort(customData, 19876); err != nil {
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

func TestServerCLIStartupConfigParity(t *testing.T) {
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

	assertStatus := func(t *testing.T, cfg base.ResolvedStartupConfig, wantLane transport.Lane, wantLocked bool) {
		t.Helper()
		srv, err := server.New(server.Config{
			Host:                   cfg.Host,
			Port:                   cfg.Port,
			AllowRemote:            cfg.AllowRemote,
			AllowRemoteTerminal:    cfg.AllowRemoteTerminal,
			AllowUserCLIExtensions: cfg.AllowUserCLIExtensions,
			Lane:                   cfg.Lane,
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
		got, wasKept, err := resolveServerStartupConfig(cfg, defaultDir)
		if err != nil {
			t.Fatal(err)
		}
		if wasKept || got.Host != base.DefaultHost || got.Port != base.DefaultPort ||
			got.AllowRemote || got.AllowRemoteTerminal || got.AllowUserCLIExtensions ||
			got.Lane != transport.LanePersonal {
			t.Fatalf("unexpected default config: %+v (wasKept=%v)", got, wasKept)
		}

		namedDir := newDir(t, "work", "")
		namedCfg, _ := parseServerCLIConfig([]string{"--pi", "work"})
		namedGot, namedKept, err := resolveServerStartupConfig(namedCfg, namedDir)
		if err != nil || namedKept || namedGot.Port != 0 || namedGot.Host != base.DefaultHost {
			t.Fatalf("unexpected named config: (%+v, kept=%v, err=%v)", namedGot, namedKept, err)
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
		got, wasKept, err := resolveServerStartupConfig(cfg, dir)
		if err != nil || !wasKept || got.Host != "0.0.0.0" || got.Port != 9123 ||
			!got.AllowRemote || !got.AllowRemoteTerminal || !got.AllowUserCLIExtensions ||
			got.Lane != transport.LaneSandbox {
			t.Fatalf("unexpected file config: (%+v, kept=%v, err=%v)", got, wasKept, err)
		}

		lbDir := newDir(t, "from-file-lb", `{"host":"127.0.0.1","port":9124,"allowRemote":true,"allowRemoteTerminal":false,"lane":"enterprise"}`)
		lbCfg, _ := parseServerCLIConfig([]string{"--dir", lbDir})
		lbGot, _, err := resolveServerStartupConfig(lbCfg, lbDir)
		if err != nil {
			t.Fatal(err)
		}
		assertStatus(t, lbGot, transport.LaneEnterprise, false)
	})

	t.Run("explicit override and false", func(t *testing.T) {
		dir := newDir(t, "override", `{"host":"0.0.0.0","port":9125,"allowRemote":true,"allowRemoteTerminal":true,"lane":"sandbox"}`)
		t.Setenv("PIG_ROAM_LANE", "enterprise")

		envCfg, _ := parseServerCLIConfig([]string{"--dir", dir})
		if envGot, _, err := resolveServerStartupConfig(envCfg, dir); err != nil || envGot.Lane != transport.LaneEnterprise {
			t.Fatalf("env lane = (%+v, %v), want enterprise", envGot, err)
		}

		cfg, err := parseServerCLIConfig([]string{
			"--dir", dir, "--host", "127.0.0.1", "--port", "0",
			"--allow-remote=false", "--allow-remote-terminal=false", "--lane", "personal",
		})
		if err != nil {
			t.Fatal(err)
		}
		got, _, err := resolveServerStartupConfig(cfg, dir)
		if err != nil || got.Host != "127.0.0.1" || got.Port != 0 ||
			got.AllowRemote || got.AllowRemoteTerminal || got.Lane != transport.LanePersonal {
			t.Fatalf("unexpected overridden config: (%+v, %v)", got, err)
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
		got, _, err := resolveServerStartupConfig(cfg, sovDir)
		if err != nil || got.Lane != transport.LaneSovereign || got.Host != base.DefaultHost {
			t.Fatalf("unexpected sovereign config: (%+v, %v)", got, err)
		}
		assertStatus(t, got, transport.LaneSovereign, true)
	})
}
