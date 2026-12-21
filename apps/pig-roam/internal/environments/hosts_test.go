package environments

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/durable/env"
)

func openTestWorld(t *testing.T) *things.World {
	t.Helper()
	w, err := things.OpenWorld(filepath.Join(t.TempDir(), "things.db"))
	if err != nil {
		t.Fatalf("things.OpenWorld: %v", err)
	}
	t.Cleanup(func() { _ = w.Close() })
	w.RegisterInterfaceOwner(MachineV1)
	w.RegisterKind(ThisDevice)
	things.NewOneSeeding(w, nil).All()
	return w
}

func TestHostsThisDeviceAndNonMachines(t *testing.T) {
	ctx := context.Background()
	world := openTestWorld(t)

	// Register a non-machine kind (notes) to test ReachMachine returning nil for non-machines.
	emptyObj := contracts.Obj()
	notesKind, err := things.DefineThing("test.notes", things.ThingDeclaration{
		Version: 1,
		Input:   &emptyObj,
		Ticks:   map[string]things.TickDeclaration{},
	})
	if err != nil {
		t.Fatalf("DefineThing(test.notes): %v", err)
	}
	world.RegisterKind(notesKind)

	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	stateDir := filepath.Join(root, "state")
	homeDir := filepath.Join(root, "home")
	for _, d := range []string{dataDir, stateDir, homeDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("MkdirAll(%s): %v", d, err)
		}
	}

	h, err := host.CreateHost(host.HostOptions{})
	if err != nil {
		t.Fatalf("CreateHost: %v", err)
	}
	defer func() { _ = h.Close(ctx) }()

	// Second connector for ThisDevice sorting after pi.environments must never be called.
	laterConnector := &MachineConnector{
		Kind: base.KindName(ThisDevice.Name),
		Connect: func(_ context.Context, _ MachineId) (*MachineConnection, error) {
			return nil, errors.New("never asked: the first by plugin name keeps the kind")
		},
	}

	envFacet := host.DefineFacet(func(fh host.FacetHost, self host.FacetSelf) error {
		if err := ServeHosts(fh); err != nil {
			return err
		}
		if err := ServeKeeper(fh, world); err != nil {
			return err
		}
		conn := ThisDeviceConnector(
			LocalMode{Kind: LocalModeNode},
			func() DevicePaths {
				return DevicePaths{
					DataDir:  dataDir,
					StateDir: stateDir,
					Home:     base.FolderPath(homeDir),
				}
			},
			EnvClasses{},
		)
		return self.Contribute(base.EraseRegistry(MachineHosts), conn)
	})

	laterFacet := host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		return self.Contribute(base.EraseRegistry(MachineHosts), laterConnector)
	})

	if _, err := h.Load([]host.HostFacet{
		{Name: PluginName, Facet: envFacet},
		{Name: "zz-hosts", Facet: laterFacet},
	}, ctx); err != nil {
		t.Fatalf("Load: %v", err)
	}

	reg, err := h.Registry(ctx, base.EraseRegistry(MachineConnections), host.GetOptions{})
	if err != nil {
		t.Fatalf("Registry(MachineConnections): %v", err)
	}
	keep := reg.Value().(MachineKeep)

	pi := base.WorkspaceId(world.Pi())
	deviceID := MachineId(world.OneThingID(ThisDevice.Name))
	if deviceID == "" {
		t.Fatal("expected ThisDevice singleton thing in Pi")
	}

	mh, err := ReachMachine(ctx, world, keep, pi, deviceID)
	if err != nil {
		t.Fatalf("ReachMachine(ThisDevice): %v", err)
	}
	if mh == nil {
		t.Fatal("expected non-nil MachineHost for ThisDevice")
	}
	if !slices.Equal(mh.Hidden, []string{dataDir, stateDir}) {
		t.Fatalf("Hidden = %v, want [%s %s]", mh.Hidden, dataDir, stateDir)
	}
	if mh.Home != base.FolderPath(homeDir) {
		t.Fatalf("Home = %q, want %q", mh.Home, homeDir)
	}
	info, err := mh.Env.FileInfo(ctx, dataDir)
	if err != nil {
		t.Fatalf("Env.FileInfo(dataDir): %v", err)
	}
	if info.Kind != env.FileKindDirectory {
		t.Fatalf("FileInfo(dataDir).Kind = %q, want directory", info.Kind)
	}

	// A non-machine thing and a nonexistent thing both return (nil, nil).
	notebookID, err := world.MakeThing(things.ServerCaller(), string(pi), notesKind.Name, "Notes", map[string]any{}, things.Without{}, false)
	if err != nil {
		t.Fatalf("MakeThing(notes): %v", err)
	}
	got, err := ReachMachine(ctx, world, keep, pi, MachineId(notebookID))
	if err != nil || got != nil {
		t.Fatalf("ReachMachine(notes) = (%+v, %v), want (nil, nil)", got, err)
	}
	got, err = ReachMachine(ctx, world, keep, pi, MachineId("no-such-thing"))
	if err != nil || got != nil {
		t.Fatalf("ReachMachine(no-such-thing) = (%+v, %v), want (nil, nil)", got, err)
	}
}
