package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	pigroamrt "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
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
	t.Setenv("PIGGY_HOME", "")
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
