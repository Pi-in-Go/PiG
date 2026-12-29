package env

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	durableenv "github.com/Pi-in-Go/PiG/durable/env"
)

func TestDaemonCommandsExecutionEnvRunsCommandsInDaemonAndFilesLocally(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	conn := NewConnection(ConnectionOptions{Command: []string{daemonBinary(t)}})
	t.Cleanup(conn.Close)

	env := NewDaemonCommandsExecutionEnv(LocalExecutionEnvOptions{
		Cwd:        dir,
		ShellEnv:   map[string]string{"PI_TEST_SHELL_ENV": "from-shell-env"},
		Connection: conn,
	})
	t.Cleanup(func() { _ = env.Cleanup(context.Background()) })

	// Local file write + read.
	if err := env.WriteFile(context.Background(), "hello.txt", "world"); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	text, err := env.ReadTextFile(context.Background(), "hello.txt")
	if err != nil || text != "world" {
		t.Fatalf("ReadTextFile = %q, %v; want %q, nil", text, err, "world")
	}

	// Command runs in daemon, sees cwd, file, and ShellEnv.
	var out strings.Builder
	res, err := env.Exec(context.Background(), "cat hello.txt && echo :$PI_TEST_SHELL_ENV", &durableenv.ShellExecOptions{
		OnOutput: func(_ context.Context, chunk string, _ durableenv.ShellOutputInfo) {
			out.WriteString(chunk)
		},
	})
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0", res.ExitCode)
	}
	if got := strings.TrimSpace(out.String()); got != "world:from-shell-env" {
		t.Fatalf("output = %q, want %q", got, "world:from-shell-env")
	}

	// Relative cwd option resolves against env.Cwd().
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	pwdCmd := "pwd"
	if runtime.GOOS == "windows" {
		pwdCmd = "pwd -W"
	}
	res, err = env.Exec(context.Background(), pwdCmd, &durableenv.ShellExecOptions{
		Cwd: "sub",
		OnOutput: func(_ context.Context, chunk string, _ durableenv.ShellOutputInfo) {
			out.WriteString(chunk)
		},
	})
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("Exec sub = %+v, %v", res, err)
	}
	wantSub, _ := filepath.EvalSymlinks(sub)
	rawOut := strings.TrimSpace(out.String())
	if runtime.GOOS == "windows" {
		rawOut = filepath.FromSlash(rawOut)
	}
	gotSub, _ := filepath.EvalSymlinks(rawOut)
	if !strings.EqualFold(gotSub, wantSub) {
		t.Fatalf("pwd in sub = %q (raw %q), want %q", gotSub, rawOut, wantSub)
	}
}

func TestDaemonCommandsExecTimeoutPopulatesExited(t *testing.T) {
	t.Parallel()
	conn := newScriptedTransportConnection(t, func(op string, id uint32, body Json, _ []byte, send func(kind byte, id uint32, value Json, payload []byte)) {
		switch op {
		case "hello":
			send(frameResult, id, Json{
				"protocol": 1, "version": "test", "os": "linux", "arch": "x86_64",
				"home": "/", "tmpdir": "/tmp", "separator": "/", "cwd": "/", "pid": 1,
			}, nil)
		case "exec":
			send(frameError, id, Json{
				"code":          "timeout",
				"message":       "timed out",
				"exitCode":      7,
				"exitedAfterMs": 42.5,
				"spillPath":     "/tmp/spill.log",
			}, nil)
		}
	})
	cmds := NewDaemonCommands(conn, DaemonCommandsOptions{})
	timeout := 0.5
	_, err := cmds.Exec(context.Background(), "sleep 10", &durableenv.ShellExecOptions{Timeout: &timeout}, func(context.Context) (string, error) {
		return "/", nil
	})
	execErr, ok := errors.AsType[*durableenv.ExecutionError](err)
	if !ok {
		t.Fatalf("err = %T %v, want *ExecutionError", err, err)
	}
	if execErr.Code != durableenv.ExecutionErrorTimeout {
		t.Fatalf("Code = %q, want timeout", execErr.Code)
	}
	if execErr.SpillPath != "/tmp/spill.log" {
		t.Fatalf("SpillPath = %q, want /tmp/spill.log", execErr.SpillPath)
	}
	if execErr.Exited == nil || execErr.Exited.ExitCode != 7 || execErr.Exited.AfterMs != 42.5 {
		t.Fatalf("Exited = %+v, want {ExitCode:7 AfterMs:42.5}", execErr.Exited)
	}
}
