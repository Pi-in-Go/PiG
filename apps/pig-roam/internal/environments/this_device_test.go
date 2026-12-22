package environments

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/durable/env"
	envnode "github.com/Pi-in-Go/PiG/durable/env/node"
)

type stubEnv struct {
	env.ExecutionEnv
	kind string
	id   string
	cwd  string
}

func TestThisDeviceConnectorModesAndStatus(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	stateDir := filepath.Join(root, "state")
	homeDir := filepath.Join(root, "home")
	for _, d := range []string{dataDir, stateDir, homeDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
	}
	paths := func() DevicePaths {
		return DevicePaths{DataDir: dataDir, StateDir: stateDir, Home: base.FolderPath(homeDir)}
	}

	t.Run("node mode has no kept terminals and hides dataDir and stateDir", func(t *testing.T) {
		connector := ThisDeviceConnector(LocalMode{Kind: LocalModeNode}, paths, EnvClasses{})
		mc, err := connector.Connect(ctx, MachineId("this-device"))
		if err != nil {
			t.Fatalf("Connect: %v", err)
		}
		defer mc.Close()
		if mc.Host.Terminals != nil {
			t.Fatal("expected nil Terminals in node mode")
		}
		if !slices.Equal(mc.Host.Hidden, []string{dataDir, stateDir}) {
			t.Fatalf("Hidden = %v, want [%s %s]", mc.Host.Hidden, dataDir, stateDir)
		}
		if mc.Host.Home != base.FolderPath(homeDir) {
			t.Fatalf("Home = %q, want %q", mc.Host.Home, homeDir)
		}
		if mc.Host.Platform != ThisDevicePlatform() {
			t.Fatalf("Platform = %q, want %q", mc.Host.Platform, ThisDevicePlatform())
		}
		if _, ok := mc.Host.Env.(*envnode.NodeExecutionEnv); !ok {
			t.Fatalf("expected *envnode.NodeExecutionEnv, got %T", mc.Host.Env)
		}
	})

	t.Run("listing mode attaches kept terminals and uses LocalExecutionEnv", func(t *testing.T) {
		fakeConn := &fakeEnvConnection{}
		connector := ThisDeviceConnector(LocalMode{Kind: LocalModeListing, Daemon: "/bin/pi-env"}, paths, EnvClasses{
			NewConnection: func(_ []string) EnvConnection { return fakeConn },
			NewLocalExecutionEnv: func(cwd string, _ EnvConnection) env.ExecutionEnv {
				return &stubEnv{kind: "local", cwd: cwd}
			},
		})
		mc, err := connector.Connect(ctx, MachineId("this-device"))
		if err != nil {
			t.Fatalf("Connect: %v", err)
		}
		if mc.Host.Terminals == nil {
			t.Fatal("expected non-nil Terminals in listing mode")
		}
		se, ok := mc.Host.Env.(*stubEnv)
		if !ok || se.kind != "local" || se.cwd != ThisDeviceRoot {
			t.Fatalf("unexpected Env: %#v", mc.Host.Env)
		}
		if fakeConn.infoCalls != 0 {
			t.Fatalf("infoCalls = %d, want 0 in listing mode", fakeConn.infoCalls)
		}
		mc.Close()
		if fakeConn.closeCalls != 1 {
			t.Fatalf("closeCalls = %d, want 1", fakeConn.closeCalls)
		}
	})

	t.Run("pi-env mode awaits Info, closes on failed hello, and updates keeper status", func(t *testing.T) {
		world := openTestWorld(t)
		pi := base.WorkspaceId(world.Pi())
		deviceID := MachineId(world.OneThingID(ThisDevice.Name))

		var mu sync.Mutex
		failHello := true
		var conns []*fakeEnvConnection

		classes := EnvClasses{
			NewConnection: func(_ []string) EnvConnection {
				mu.Lock()
				defer mu.Unlock()
				fc := &fakeEnvConnection{}
				if failHello {
					fc.infoErr = errors.New("exited with code 3 before it was ready")
				}
				conns = append(conns, fc)
				return fc
			},
			NewRemoteExecutionEnv: func(_ EnvConnection, id, cwd string) env.ExecutionEnv {
				return &stubEnv{kind: "remote", id: id, cwd: cwd}
			},
		}

		h, err := host.CreateHost(host.HostOptions{})
		if err != nil {
			t.Fatalf("CreateHost: %v", err)
		}
		defer func() { _ = h.Close(ctx) }()

		facet := host.DefineFacet(func(fh host.FacetHost, self host.FacetSelf) error {
			if err := ServeHosts(fh); err != nil {
				return err
			}
			if err := ServeKeeper(fh, world); err != nil {
				return err
			}
			conn := ThisDeviceConnector(LocalMode{Kind: LocalModePiEnv, Daemon: "/bin/pi-env"}, paths, classes)
			return self.Contribute(base.EraseRegistry(MachineHosts), conn)
		})
		if _, err := h.Load([]host.HostFacet{{Name: PluginName, Facet: facet}}, ctx); err != nil {
			t.Fatalf("Load: %v", err)
		}

		keepReg, err := h.Registry(ctx, base.EraseRegistry(MachineConnections), host.GetOptions{})
		if err != nil {
			t.Fatalf("Registry: %v", err)
		}
		keep := keepReg.Value().(MachineKeep)
		if st := keep.Status(deviceID); st != MachineStatusReady {
			t.Fatalf("initial status = %q, want ready", st)
		}

		// Failed daemon hello -> error returned, connection closed, status unavailable.
		_, err = ReachMachine(ctx, world, keep, pi, deviceID)
		if err == nil || !strings.Contains(err.Error(), "exited with code 3 before it was ready") {
			t.Fatalf("expected failed hello error, got %v", err)
		}
		if conns[0].closeCalls != 1 {
			t.Fatalf("failed connection closeCalls = %d, want 1", conns[0].closeCalls)
		}
		if st := keepReg.Value().(MachineKeep).Status(deviceID); st != MachineStatusUnavailable {
			t.Fatalf("status after failed hello = %q, want unavailable", st)
		}

		// Working daemon on next reach -> RemoteExecutionEnv with node:local, status ready again.
		mu.Lock()
		failHello = false
		mu.Unlock()
		mh, err := ReachMachine(ctx, world, keepReg.Value().(MachineKeep), pi, deviceID)
		if err != nil {
			t.Fatalf("second reach: %v", err)
		}
		se, ok := mh.Env.(*stubEnv)
		if !ok || se.kind != "remote" || se.id != ThisDeviceFilesID || se.cwd != ThisDeviceRoot {
			t.Fatalf("unexpected remote Env: %#v", mh.Env)
		}
		if mh.Terminals == nil {
			t.Fatal("expected non-nil Terminals in pi-env mode")
		}
		if st := keepReg.Value().(MachineKeep).Status(deviceID); st != MachineStatusReady {
			t.Fatalf("status after recovery = %q, want ready", st)
		}
	})
}

type syntheticTerminal struct {
	id     string
	scope  string
	tag    any
	mu     sync.Mutex
	buf    []byte
	closed bool
	onData func(bytes []byte, offset int)
}

func (s *syntheticTerminal) Kept() string { return s.id }

func (s *syntheticTerminal) Write(data []byte) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errors.New("terminal closed")
	}
	offset := len(s.buf)
	s.buf = append(s.buf, data...)
	cb := s.onData
	s.mu.Unlock()
	if cb != nil {
		cb(data, offset)
	}
	return nil
}

func (s *syntheticTerminal) Resize(_, _ int) error { return nil }
func (s *syntheticTerminal) Close() error          { return nil }

func TestKeptTerminalsAcrossReconnect(t *testing.T) {
	ctx := context.Background()
	// Synthetic daemon backing store outlives individual connections.
	var mu sync.Mutex
	keptByScope := make(map[string][]*syntheticTerminal)
	nextID := 0

	newFakeConn := func() EnvConnection {
		return &fakeEnvConnection{
			openFn: func(_ context.Context, opts TerminalOptions) (RemoteTerminal, error) {
				mu.Lock()
				defer mu.Unlock()
				nextID++
				st := &syntheticTerminal{
					id:     fmt.Sprintf("kept-%d", nextID),
					scope:  opts.Keep.Scope,
					tag:    opts.Keep.Tag,
					onData: opts.OnData,
				}
				keptByScope[opts.Keep.Scope] = append(keptByScope[opts.Keep.Scope], st)
				return st, nil
			},
			listFn: func(_ context.Context, scope string) ([]KeptTerminal, error) {
				mu.Lock()
				defer mu.Unlock()
				list := keptByScope[scope]
				out := make([]KeptTerminal, len(list))
				for i, st := range list {
					out[i] = KeptTerminal{ID: st.id, Tag: st.tag}
				}
				return out, nil
			},
			attachFn: func(_ context.Context, opts AttachTerminalOptions) (RemoteTerminal, error) {
				mu.Lock()
				defer mu.Unlock()
				for _, st := range keptByScope[opts.Scope] {
					if st.id == opts.ID {
						st.mu.Lock()
						st.onData = opts.OnData
						existing := slices.Clone(st.buf)
						st.mu.Unlock()
						if opts.OnData != nil && opts.From < len(existing) {
							opts.OnData(existing[opts.From:], opts.From)
						}
						return st, nil
					}
				}
				return nil, errors.New("ENOENT")
			},
			closeFn: func(_ context.Context, scope, id string) error {
				mu.Lock()
				defer mu.Unlock()
				list := keptByScope[scope]
				for i, st := range list {
					if st.id == id {
						st.mu.Lock()
						st.closed = true
						st.mu.Unlock()
						keptByScope[scope] = append(list[:i], list[i+1:]...)
						return nil
					}
				}
				return errors.New("ENOENT")
			},
		}
	}

	world := openTestWorld(t)
	pi := base.WorkspaceId(world.Pi())
	deviceID := MachineId(world.OneThingID(ThisDevice.Name))
	root := t.TempDir()

	h, err := host.CreateHost(host.HostOptions{})
	if err != nil {
		t.Fatalf("CreateHost: %v", err)
	}
	defer func() { _ = h.Close(ctx) }()

	facet := host.DefineFacet(func(fh host.FacetHost, self host.FacetSelf) error {
		if err := ServeHosts(fh); err != nil {
			return err
		}
		if err := ServeKeeper(fh, world); err != nil {
			return err
		}
		conn := ThisDeviceConnector(
			LocalMode{Kind: LocalModeListing, Daemon: "/bin/pi-env"},
			func() DevicePaths {
				return DevicePaths{DataDir: root, StateDir: root, Home: base.FolderPath(root)}
			},
			EnvClasses{NewConnection: func(_ []string) EnvConnection { return newFakeConn() }},
		)
		return self.Contribute(base.EraseRegistry(MachineHosts), conn)
	})
	if _, err := h.Load([]host.HostFacet{{Name: PluginName, Facet: facet}}, ctx); err != nil {
		t.Fatalf("Load: %v", err)
	}

	keepReg, err := h.Registry(ctx, base.EraseRegistry(MachineConnections), host.GetOptions{})
	if err != nil {
		t.Fatalf("Registry: %v", err)
	}
	keep := keepReg.Value().(MachineKeep)

	firstHost, err := ReachMachine(ctx, world, keep, pi, deviceID)
	if err != nil || firstHost.Terminals == nil {
		t.Fatalf("first reach = (%v, %v)", firstHost, err)
	}

	scope := "test:" + string(pi)
	opened, err := firstHost.Terminals.Open(ctx, TerminalOptions{
		Cwd:  root,
		Argv: []string{"/bin/sh"},
		Cols: 80,
		Rows: 24,
		Keep: &KeepTerminalConfig{Scope: scope, Tag: map[string]any{"case": 1}},
	})
	if err != nil {
		t.Fatalf("Terminals.Open: %v", err)
	}
	keptID := opened.Kept()
	if err := opened.Write([]byte("MARK=kept-21\n")); err != nil {
		t.Fatalf("opened.Write: %v", err)
	}

	// Reconnect drops the first connection; the kept terminal survives on the daemon.
	if _, err := h.Root(func(c host.Ctx) (any, error) {
		return nil, ReconnectMachine(c, deviceID)
	}, ctx, host.RootOptions{}); err != nil {
		t.Fatalf("ReconnectMachine: %v", err)
	}

	secondHost, err := ReachMachine(ctx, world, keep, pi, deviceID)
	if err != nil || secondHost.Terminals == nil {
		t.Fatalf("second reach = (%v, %v)", secondHost, err)
	}
	if secondHost.Terminals == firstHost.Terminals {
		t.Fatal("expected new KeptTerminals bound to new connection")
	}

	listed, err := secondHost.Terminals.List(ctx, scope)
	if err != nil || len(listed) != 1 || listed[0].ID != keptID {
		t.Fatalf("List = (%+v, %v), want [%s]", listed, err, keptID)
	}

	var output strings.Builder
	attached, err := secondHost.Terminals.Attach(ctx, AttachTerminalOptions{
		Scope: scope,
		ID:    keptID,
		From:  0,
		OnData: func(bytes []byte, _ int) {
			output.Write(bytes)
		},
	})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if err := attached.Write([]byte("still-kept-21\n")); err != nil {
		t.Fatalf("attached.Write: %v", err)
	}
	if !strings.Contains(output.String(), "MARK=kept-21") || !strings.Contains(output.String(), "still-kept-21") {
		t.Fatalf("attached output = %q", output.String())
	}

	if err := secondHost.Terminals.Close(ctx, scope, keptID); err != nil {
		t.Fatalf("Close: %v", err)
	}
	afterClose, err := secondHost.Terminals.List(ctx, scope)
	if err != nil || len(afterClose) != 0 {
		t.Fatalf("List after close = (%+v, %v), want empty", afterClose, err)
	}
}
