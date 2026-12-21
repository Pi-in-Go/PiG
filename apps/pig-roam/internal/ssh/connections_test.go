package ssh

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type stubConnection struct {
	info   ConnectionInfo
	err    error
	closes int
}

func (c *stubConnection) Info(_ context.Context) (ConnectionInfo, error) {
	return c.info, c.err
}

func (c *stubConnection) Close() error {
	c.closes++
	return nil
}

type stubEnv struct {
	id  string
	cwd string
}

func (e *stubEnv) ID() string  { return e.id }
func (e *stubEnv) Cwd() string { return e.cwd }
func (e *stubEnv) Exists(_ context.Context, _ string) (bool, error) {
	return true, nil
}

type stubProcess struct{}

func (p *stubProcess) Wait() error { return nil }
func (p *stubProcess) Kill() error { return nil }

func TestConnectToAndDaemonResolution(t *testing.T) {
	target := SSHTarget{
		Host:           "box",
		User:           "anna",
		Port:           2222,
		KnownHostsFile: "/k",
		HostKeyAlias:   "p4-ssh-b",
		Revision:       1,
	}
	linux := RemotePlatform{Platform: "linux", Arch: "x64", Home: "/home/anna"}

	var given SSHConnectOptions
	ConnectTo(target, SSHConnecting{
		SSHConnection: func(opts SSHConnectOptions) SSHConnectionResult {
			given = opts
			return SSHConnectionResult{Connection: &stubConnection{}}
		},
		PiEnvDaemons: func() PiEnvDaemons {
			return DaemonsFunc{Lookup: func(RemotePlatform) (string, bool) {
				return "/daemons/pi-env-linux-x64/pi-env", true
			}}
		},
	})
	if given.PiEnvTarget != target.PiEnvTarget() {
		t.Fatalf("PiEnvTarget = %+v, want %+v", given.PiEnvTarget, target.PiEnvTarget())
	}
	bin, err := given.Binary(linux)
	if err != nil || bin != "/daemons/pi-env-linux-x64/pi-env" {
		t.Fatalf("Binary(linux) = (%q, %v)", bin, err)
	}

	// Missing daemon fails naming `<platform>-<arch>`.
	ConnectTo(target, SSHConnecting{
		SSHConnection: func(opts SSHConnectOptions) SSHConnectionResult {
			given = opts
			return SSHConnectionResult{Connection: &stubConnection{}}
		},
		PiEnvDaemons: func() PiEnvDaemons {
			return DaemonsFunc{Lookup: func(RemotePlatform) (string, bool) { return "", false }}
		},
	})
	if _, err := given.Binary(linux); err == nil || !strings.Contains(err.Error(), "no pi-env daemon for linux-x64") {
		t.Fatalf("expected missing daemon error, got %v", err)
	}

	if got := FilesOf("box1"); got != "pi.ssh:box1" {
		t.Fatalf("FilesOf = %q, want pi.ssh:box1", got)
	}
}

func TestHostConnectionsLifecycleAndLatch(t *testing.T) {
	ctx := context.Background()
	box := SSHHostID("box")
	ws := WorkspaceID("w1")
	loc := HarnessLocation{Machine: box, Folder: "/home/anna"}
	curTarget := SSHTarget{Host: "box", KnownHostsFile: "/k", HostKeyAlias: "p4-ssh-box", Revision: 1}

	var made []*stubConnection
	var started []struct {
		conn Connection
		cwd  string
	}

	wf := NewWorkerFacet(HostConnecting{
		SSHConnecting: SSHConnecting{
			SSHConnection: func(SSHConnectOptions) SSHConnectionResult {
				c := &stubConnection{}
				made = append(made, c)
				return SSHConnectionResult{Connection: c}
			},
			PiEnvDaemons: func() PiEnvDaemons { return DaemonsFunc{} },
		},
		Lookup: func(context.Context, SSHHostID, WorkspaceID) (SSHTarget, error) {
			return curTarget, nil
		},
		RemoteExecutionEnv: func(_ Connection, id, cwd string) ExecutionEnv {
			return &stubEnv{id: id, cwd: cwd}
		},
		OpenProcess: func(_ context.Context, conn Connection, opts MachineProcessOptions) (MachineProcess, error) {
			started = append(started, struct {
				conn Connection
				cwd  string
			}{conn: conn, cwd: opts.Cwd})
			return &stubProcess{}, nil
		},
	})
	defer wf.Close()

	if wf.Entry.Kind != HostKindName {
		t.Fatalf("Entry.Kind = %q, want %q", wf.Entry.Kind, HostKindName)
	}

	env1, err := wf.Entry.Env(ctx, box, ws, loc)
	if err != nil {
		t.Fatalf("Env 1: %v", err)
	}
	if env1.ID() != "pi.ssh:box" || env1.Cwd() != "/home/anna" {
		t.Fatalf("unexpected env: id=%q cwd=%q", env1.ID(), env1.Cwd())
	}
	if _, err := wf.Entry.Env(ctx, box, ws, loc); err != nil {
		t.Fatalf("Env 2: %v", err)
	}
	if len(made) != 1 {
		t.Fatalf("expected 1 connection reused, got %d", len(made))
	}

	// Process starts on kept connection in location.Folder.
	if _, err := wf.Entry.Process(ctx, box, ws, loc, MachineProcessOptions{Argv: []string{"true"}}); err != nil {
		t.Fatalf("Process: %v", err)
	}
	if len(started) != 1 || started[0].conn != made[0] || started[0].cwd != "/home/anna" {
		t.Fatalf("unexpected process start: %+v", started)
	}

	// Revision bump replaces connection and closes old one.
	curTarget.Revision = 2
	if _, err := wf.Entry.Env(ctx, box, ws, loc); err != nil {
		t.Fatalf("Env after rev bump: %v", err)
	}
	if len(made) != 2 || made[0].closes != 1 || made[1].closes != 0 {
		t.Fatalf("expected old connection closed and new opened: made=%d closes=[%d,%d]", len(made), made[0].closes, made[1].closes)
	}

	// Close latches first: lookup resolving after Close opens no connection.
	unblock := make(chan struct{})
	inLookup := make(chan struct{})
	var postCloseMade int
	hc2 := NewHostConnections(HostConnecting{
		SSHConnecting: SSHConnecting{
			SSHConnection: func(SSHConnectOptions) SSHConnectionResult {
				postCloseMade++
				return SSHConnectionResult{Connection: &stubConnection{}}
			},
		},
		Lookup: func(context.Context, SSHHostID, WorkspaceID) (SSHTarget, error) {
			close(inLookup)
			<-unblock
			return curTarget, nil
		},
		RemoteExecutionEnv: func(_ Connection, id, cwd string) ExecutionEnv { return &stubEnv{id: id, cwd: cwd} },
	})
	errCh := make(chan error, 1)
	go func() {
		_, err := hc2.Env(ctx, box, ws, loc)
		errCh <- err
	}()
	<-inLookup
	hc2.Close()
	close(unblock)
	if err := <-errCh; !errors.Is(err, ErrConnectionsClosed) {
		t.Fatalf("expected ErrConnectionsClosed, got %v", err)
	}
	if postCloseMade != 0 {
		t.Fatalf("expected 0 connections opened after close, got %d", postCloseMade)
	}
}
