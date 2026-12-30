package testingkit

import (
	"context"
	"regexp"
	"strings"
	"testing"
)

// Contract test kit for a machine kind's connector
// (apps/p4/src/api/v1/testing/machine-kit.ts).

// MachineFileInfo describes a file or directory on a machine.
type MachineFileInfo struct {
	Kind string // "directory" | "file" | ...
}

// MachineExecResult describes the exit result of running a command on a machine.
type MachineExecResult struct {
	ExitCode int
}

// MachineExecOptions configures MachineEnv.Exec.
type MachineExecOptions struct {
	Cwd      string
	OnOutput func(text string)
}

// MachineEnv abstracts the filesystem and command execution environment of a machine.
type MachineEnv interface {
	FileInfo(path string, ctx context.Context) (MachineFileInfo, error)
	Exec(cmd []string, opts MachineExecOptions, ctx context.Context) (MachineExecResult, error)
	CreateTempDir(prefix string, ctx context.Context) (string, error)
	JoinPath(parts []string, ctx context.Context) (string, error)
	WriteFile(path, content string, ctx context.Context) error
	ReadTextFile(path string, ctx context.Context) (string, error)
	Remove(path string, recursive, force bool, ctx context.Context) error
}

// MachineHost represents a connected machine host.
type MachineHost struct {
	Platform string // "darwin" | "linux" | "windows"
	Home     string
	Hidden   []string
	Env      MachineEnv
}

// MachineConnection is an active connection to a machine host.
type MachineConnection interface {
	Host() MachineHost
	Close()
}

// MachineConnector opens connections to machines of its kind.
type MachineConnector interface {
	Connect(machineID string, ctx context.Context) (MachineConnection, error)
}

// MachineUnderTest pairs a MachineConnector with a target machine ID.
type MachineUnderTest struct {
	Connector MachineConnector
	Machine   string
}

var windowsFullPathRegex = regexp.MustCompile(`^[A-Za-z]:[\\/]`)

func isFullMachinePath(host MachineHost, path string) bool {
	if host.Platform == "windows" {
		return windowsFullPathRegex.MatchString(path)
	}
	return strings.HasPrefix(path, "/")
}

// MachineConnectorCases runs the full MachineConnector contract test suite against setup.
func MachineConnectorCases(t *testing.T, name string, setup func(t *testing.T) MachineUnderTest) {
	t.Helper()
	ctx := context.Background()

	connected := func(t *testing.T, under MachineUnderTest) MachineHost {
		t.Helper()
		conn, err := under.Connector.Connect(under.Machine, ctx)
		if err != nil {
			t.Fatalf("connect(%s): %v", under.Machine, err)
		}
		t.Cleanup(conn.Close)
		return conn.Host()
	}

	t.Run(name+": MachineConnector's contract", func(t *testing.T) {
		t.Run("connects to a host whose home is a full path to a folder on the machine", func(t *testing.T) {
			host := connected(t, setup(t))
			if !isFullMachinePath(host, host.Home) {
				t.Fatalf("home %q is not a full path for platform %q", host.Home, host.Platform)
			}
			info, err := host.Env.FileInfo(host.Home, ctx)
			if err != nil || info.Kind != "directory" {
				t.Fatalf("expected home directory %q, got info=%+v err=%v", host.Home, info, err)
			}
		})

		t.Run("runs a command in its home, its output and exit code as the machine gave them", func(t *testing.T) {
			host := connected(t, setup(t))
			var out strings.Builder
			cmd := []string{"sh", "-c", "echo pi; exit 3"}
			wantCode := 3
			if host.Platform == "windows" {
				cmd = []string{"cmd", "/c", "echo pi"}
				wantCode = 0
			}
			res, err := host.Env.Exec(cmd, MachineExecOptions{
				Cwd: host.Home,
				OnOutput: func(text string) {
					out.WriteString(text)
				},
			}, ctx)
			if err != nil {
				t.Fatalf("exec failed: %v", err)
			}
			if res.ExitCode != wantCode {
				t.Fatalf("exitCode = %d, want %d", res.ExitCode, wantCode)
			}
			if strings.TrimSpace(out.String()) != "pi" {
				t.Fatalf("output = %q, want %q", strings.TrimSpace(out.String()), "pi")
			}
		})

		t.Run("writes a file and reads it back through its environment", func(t *testing.T) {
			host := connected(t, setup(t))
			dir, err := host.Env.CreateTempDir("p4-machine-kit-", ctx)
			if err != nil {
				t.Fatalf("create temp dir: %v", err)
			}
			file, err := host.Env.JoinPath([]string{dir, "note.txt"}, ctx)
			if err != nil {
				t.Fatalf("join path: %v", err)
			}
			const body = "π on a machine\n"
			if err := host.Env.WriteFile(file, body, ctx); err != nil {
				t.Fatalf("write file: %v", err)
			}
			got, err := host.Env.ReadTextFile(file, ctx)
			if err != nil || got != body {
				t.Fatalf("read text = %q (err=%v), want %q", got, err, body)
			}
			if err := host.Env.Remove(dir, true, true, ctx); err != nil {
				t.Fatalf("remove temp dir: %v", err)
			}
		})

		t.Run("names its hidden paths as full paths", func(t *testing.T) {
			host := connected(t, setup(t))
			for _, p := range host.Hidden {
				if !isFullMachinePath(host, p) {
					t.Fatalf("hidden path %q is not a full path", p)
				}
			}
		})

		t.Run("ends only the connection it closes: the next connect answers a working host", func(t *testing.T) {
			under := setup(t)
			first, err := under.Connector.Connect(under.Machine, ctx)
			if err != nil {
				t.Fatalf("first connect: %v", err)
			}
			first.Close()
			host := connected(t, under)
			if _, err := host.Env.FileInfo(host.Home, ctx); err != nil {
				t.Fatalf("second connect home info failed: %v", err)
			}
		})
	})
}
