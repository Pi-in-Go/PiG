package environments

import (
	"context"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/durable/env"
)

func TestResolveLocalMode(t *testing.T) {
	const daemon = "/opt/pi-env/pi-env"

	t.Run("node without daemon, listing with daemon when flag unset", func(t *testing.T) {
		t.Setenv("P4_LOCAL_PI_ENV", "")
		m, err := LocalModeOf("")
		if err != nil {
			t.Fatalf("LocalModeOf(''): %v", err)
		}
		if m != (LocalMode{Kind: LocalModeNode}) {
			t.Fatalf("got %+v, want node", m)
		}

		m, err = LocalModeOf(daemon)
		if err != nil {
			t.Fatalf("LocalModeOf(daemon): %v", err)
		}
		if m != (LocalMode{Kind: LocalModeListing, Daemon: daemon}) {
			t.Fatalf("got %+v, want listing", m)
		}
	})

	t.Run("pi-env under P4_LOCAL_PI_ENV=1 and only for 1", func(t *testing.T) {
		t.Setenv("P4_LOCAL_PI_ENV", "1")
		m, err := LocalModeOf(daemon)
		if err != nil {
			t.Fatalf("LocalModeOf(daemon) with =1: %v", err)
		}
		if m != (LocalMode{Kind: LocalModePiEnv, Daemon: daemon}) {
			t.Fatalf("got %+v, want pi-env", m)
		}

		t.Setenv("P4_LOCAL_PI_ENV", "true")
		m, err = LocalModeOf(daemon)
		if err != nil {
			t.Fatalf("LocalModeOf(daemon) with =true: %v", err)
		}
		if m != (LocalMode{Kind: LocalModeListing, Daemon: daemon}) {
			t.Fatalf("got %+v, want listing", m)
		}
	})

	t.Run("error under flag without daemon explains how to get one", func(t *testing.T) {
		t.Setenv("P4_LOCAL_PI_ENV", "1")
		_, err := LocalModeOf("")
		if err == nil {
			t.Fatal("expected error under P4_LOCAL_PI_ENV=1 without daemon")
		}
		msg := err.Error()
		if !strings.Contains(msg, "P4_PI_ENV_DAEMONS") || !strings.Contains(msg, "npm run build:daemon") {
			t.Fatalf("error = %q, want mention of P4_PI_ENV_DAEMONS and npm run build:daemon", msg)
		}
	})
}

func TestNewThisDeviceEnvsModes(t *testing.T) {
	ctx := context.Background()

	t.Run("node mode has nil connection and Ready succeeds", func(t *testing.T) {
		var gotCwd string
		envs := NewThisDeviceEnvs(LocalMode{Kind: LocalModeNode}, EnvClasses{
			NewNodeExecutionEnv: func(cwd string) env.ExecutionEnv {
				gotCwd = cwd
				return nil
			},
		})
		defer envs.Close()
		if envs.Connection() != nil {
			t.Fatal("expected nil connection in node mode")
		}
		if err := envs.Ready(ctx); err != nil {
			t.Fatalf("Ready: %v", err)
		}
		_ = envs.At("/work")
		if gotCwd != "/work" {
			t.Fatalf("At cwd = %q, want /work", gotCwd)
		}
	})

	t.Run("listing mode creates connection, skips hello in Ready, closes on Close", func(t *testing.T) {
		fake := &fakeEnvConnection{}
		var gotCmd []string
		var localCwd string
		envs := NewThisDeviceEnvs(LocalMode{Kind: LocalModeListing, Daemon: "/bin/pi-env"}, EnvClasses{
			NewConnection: func(cmd []string) EnvConnection {
				gotCmd = cmd
				return fake
			},
			NewLocalExecutionEnv: func(cwd string, conn EnvConnection) env.ExecutionEnv {
				localCwd = cwd
				if conn != fake {
					t.Error("expected fake connection")
				}
				return nil
			},
		})
		if len(gotCmd) != 1 || gotCmd[0] != "/bin/pi-env" {
			t.Fatalf("NewConnection cmd = %v, want [/bin/pi-env]", gotCmd)
		}
		if envs.Connection() != fake {
			t.Fatal("expected Connection() to return fake")
		}
		if err := envs.Ready(ctx); err != nil {
			t.Fatalf("Ready: %v", err)
		}
		if fake.infoCalls != 0 {
			t.Fatalf("infoCalls = %d, want 0 in listing mode", fake.infoCalls)
		}
		_ = envs.At("/tmp")
		if localCwd != "/tmp" {
			t.Fatalf("localCwd = %q, want /tmp", localCwd)
		}
		envs.Close()
		if fake.closeCalls != 1 {
			t.Fatalf("closeCalls = %d, want 1", fake.closeCalls)
		}
	})

	t.Run("pi-env mode awaits Info in Ready and passes ThisDeviceFilesID to RemoteExecutionEnv", func(t *testing.T) {
		fake := &fakeEnvConnection{}
		var gotID, gotCwd string
		envs := NewThisDeviceEnvs(LocalMode{Kind: LocalModePiEnv, Daemon: "/bin/pi-env"}, EnvClasses{
			NewConnection: func(_ []string) EnvConnection { return fake },
			NewRemoteExecutionEnv: func(conn EnvConnection, id, cwd string) env.ExecutionEnv {
				gotID = id
				gotCwd = cwd
				if conn != fake {
					t.Error("expected fake connection")
				}
				return nil
			},
		})
		if err := envs.Ready(ctx); err != nil {
			t.Fatalf("Ready: %v", err)
		}
		if fake.infoCalls != 1 {
			t.Fatalf("infoCalls = %d, want 1 in pi-env mode", fake.infoCalls)
		}
		_ = envs.At("/")
		if gotID != ThisDeviceFilesID || gotCwd != "/" {
			t.Fatalf("RemoteExecutionEnv(%q, %q), want (%q, /)", gotID, gotCwd, ThisDeviceFilesID)
		}
		envs.Close()
		if fake.closeCalls != 1 {
			t.Fatalf("closeCalls = %d, want 1", fake.closeCalls)
		}
	})
}

type fakeEnvConnection struct {
	infoCalls  int
	infoErr    error
	infoResult DaemonInfo
	closeCalls int

	openFn   func(ctx context.Context, options TerminalOptions) (RemoteTerminal, error)
	attachFn func(ctx context.Context, options AttachTerminalOptions) (RemoteTerminal, error)
	listFn   func(ctx context.Context, scope string) ([]KeptTerminal, error)
	closeFn  func(ctx context.Context, scope, id string) error
}

func (f *fakeEnvConnection) Info(_ context.Context) (DaemonInfo, error) {
	f.infoCalls++
	if f.infoErr != nil {
		return DaemonInfo{}, f.infoErr
	}
	return f.infoResult, nil
}

func (f *fakeEnvConnection) Close() {
	f.closeCalls++
}

func (f *fakeEnvConnection) OpenTerminal(ctx context.Context, options TerminalOptions) (RemoteTerminal, error) {
	if f.openFn != nil {
		return f.openFn(ctx, options)
	}
	return nil, nil
}

func (f *fakeEnvConnection) AttachTerminal(ctx context.Context, options AttachTerminalOptions) (RemoteTerminal, error) {
	if f.attachFn != nil {
		return f.attachFn(ctx, options)
	}
	return nil, nil
}

func (f *fakeEnvConnection) ListTerminals(ctx context.Context, scope string) ([]KeptTerminal, error) {
	if f.listFn != nil {
		return f.listFn(ctx, scope)
	}
	return nil, nil
}

func (f *fakeEnvConnection) CloseTerminal(ctx context.Context, scope, id string) error {
	if f.closeFn != nil {
		return f.closeFn(ctx, scope, id)
	}
	return nil
}
