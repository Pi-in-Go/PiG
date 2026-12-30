package environments

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

const testBoxHome base.FolderPath = "/home/box"

type madeConn struct {
	connector *MachineConnector
	host      *MachineHost
	closes    atomic.Int32
}

type boxConnects struct {
	mu          sync.Mutex
	connects    int
	made        []*madeConn
	failing     bool
	throwing    bool
	gate        chan struct{}
	atConnect   func()
	contributed state.Writable[any]
	kind        base.KindName
}

func newBoxConnects(kind base.KindName) *boxConnects {
	return &boxConnects{kind: kind}
}

func (b *boxConnects) hold() func() {
	b.mu.Lock()
	ch := make(chan struct{})
	b.gate = ch
	b.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() { close(ch) })
	}
}

func (b *boxConnects) connector() *MachineConnector {
	var conn *MachineConnector
	conn = &MachineConnector{
		Kind: b.kind,
		Connect: func(_ context.Context, machine MachineId) (*MachineConnection, error) {
			b.mu.Lock()
			b.connects++
			throwing := b.throwing
			failing := b.failing
			gate := b.gate
			atConnect := b.atConnect
			b.atConnect = nil
			b.mu.Unlock()

			if atConnect != nil {
				atConnect()
			}
			if throwing {
				panic("box not configured")
			}
			if gate != nil {
				<-gate
			}
			if failing {
				return nil, errors.New("the box can't be reached")
			}

			mc := &madeConn{
				connector: conn,
				host: &MachineHost{
					Home:     testBoxHome,
					Hidden:   []string{},
					Platform: PlatformPOSIX,
				},
			}
			b.mu.Lock()
			b.made = append(b.made, mc)
			b.mu.Unlock()

			return &MachineConnection{
				Host: mc.host,
				Close: func() {
					mc.closes.Add(1)
				},
			}, nil
		},
	}
	return conn
}

func (b *boxConnects) connectCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.connects
}

func (b *boxConnects) madeAt(i int) *madeConn {
	b.mu.Lock()
	defer b.mu.Unlock()
	if i >= len(b.made) {
		return nil
	}
	return b.made[i]
}

func (b *boxConnects) madeBy(c *MachineConnector) *madeConn {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, mc := range b.made {
		if mc.connector == c {
			return mc
		}
	}
	return nil
}

func waitUntil(t *testing.T, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

type keeperHarness struct {
	t          *testing.T
	ctx        context.Context
	world      *things.World
	host       host.Host
	boxes      *boxConnects
	boxKind    *things.ThingKind
	boxID      MachineId
	pi         base.WorkspaceId
	envFacet   host.Facet
	boxFacet   host.Facet
	otherFacet host.Facet
	errors     []host.HostError
	errorsMu   sync.Mutex
	closed     bool
}

func newKeeperHarness(t *testing.T, extra ...host.HostFacet) *keeperHarness {
	t.Helper()
	ctx := context.Background()
	world := openTestWorld(t)

	emptyObj := contracts.Obj()
	boxKind, err := things.DefineThing("test.box", things.ThingDeclaration{
		Implements: MachineV1,
		Version:    1,
		Input:      &emptyObj,
		Ticks:      map[string]things.TickDeclaration{},
	})
	if err != nil {
		t.Fatalf("DefineThing(test.box): %v", err)
	}
	world.RegisterKind(boxKind)

	kh := &keeperHarness{
		t:       t,
		ctx:     ctx,
		world:   world,
		boxes:   newBoxConnects(base.KindName(boxKind.Name)),
		boxKind: boxKind,
		pi:      base.WorkspaceId(world.Pi()),
	}

	h, err := host.CreateHost(host.HostOptions{
		OnError: func(e host.HostError) {
			kh.errorsMu.Lock()
			kh.errors = append(kh.errors, e)
			kh.errorsMu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("CreateHost: %v", err)
	}
	kh.host = h
	t.Cleanup(func() { kh.close() })

	root := t.TempDir()
	kh.envFacet = kh.makeEnvFacet(root)
	kh.boxFacet = kh.makeBoxFacet()
	kh.otherFacet = kh.makeOtherFacet()

	facets := []host.HostFacet{
		{Name: PluginName, Facet: kh.envFacet},
		{Name: "test-boxes", Facet: kh.boxFacet},
		{Name: "test-other-hosts", Facet: kh.otherFacet},
	}
	facets = append(facets, extra...)

	if _, err := h.Load(facets, ctx); err != nil {
		t.Fatalf("Load: %v", err)
	}

	kh.boxID = kh.makeBox("Build box")
	return kh
}

func (kh *keeperHarness) makeEnvFacet(root string) host.Facet {
	return host.DefineFacet(func(fh host.FacetHost, self host.FacetSelf) error {
		if err := ServeHosts(fh); err != nil {
			return err
		}
		if err := ServeKeeper(fh, kh.world); err != nil {
			return err
		}
		conn := ThisDeviceConnector(
			LocalMode{Kind: LocalModeNode},
			func() DevicePaths {
				return DevicePaths{DataDir: root, StateDir: root, Home: base.FolderPath(root)}
			},
			EnvClasses{},
		)
		return self.Contribute(base.EraseRegistry(MachineHosts), conn)
	})
}

func (kh *keeperHarness) makeBoxFacet() host.Facet {
	return host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		c, err := contracts.Local("test.boxes.contrib", contracts.LocalDeclaration{
			Version: 1,
			Params:  contracts.Params{},
			Members: []contracts.LocalEntry{},
		})
		if err != nil {
			return err
		}
		return fh.Serve(c, func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			w := self.Writable(kh.boxes.connector())
			kh.boxes.mu.Lock()
			kh.boxes.contributed = w
			kh.boxes.mu.Unlock()
			self.Contribute(base.EraseRegistry(MachineHosts), w)
			return contracts.MembersImplementation{}, nil
		}, host.ServeOptions{})
	})
}

func (kh *keeperHarness) makeOtherFacet() host.Facet {
	return host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		return self.Contribute(base.EraseRegistry(MachineHosts), &MachineConnector{
			Kind: base.KindName("test.other"),
			Connect: func(_ context.Context, _ MachineId) (*MachineConnection, error) {
				return nil, errors.New("never asked: no thing of this kind")
			},
		})
	})
}

func (kh *keeperHarness) close() {
	if kh.closed {
		return
	}
	kh.closed = true
	_ = kh.host.Close(kh.ctx)
}

func (kh *keeperHarness) makeBox(name string) MachineId {
	kh.t.Helper()
	id, err := kh.world.MakeThing(things.ServerCaller(), string(kh.pi), kh.boxKind.Name, name, map[string]any{}, things.Without{}, false)
	if err != nil {
		kh.t.Fatalf("MakeThing(%s): %v", name, err)
	}
	return MachineId(id)
}

func (kh *keeperHarness) keep() MachineKeep {
	kh.t.Helper()
	reg, err := kh.host.Registry(kh.ctx, base.EraseRegistry(MachineConnections), host.GetOptions{})
	if err != nil {
		kh.t.Fatalf("Registry(MachineConnections): %v", err)
	}
	return reg.Value().(MachineKeep)
}

func (kh *keeperHarness) reachIn(ctx context.Context, machine MachineId) (*MachineHost, error) {
	return ReachMachine(ctx, kh.world, kh.keep(), kh.pi, machine)
}

func (kh *keeperHarness) reachBox(ctx context.Context) (*MachineHost, error) {
	return kh.reachIn(ctx, kh.boxID)
}

func (kh *keeperHarness) asServer(fn func(ctx host.Ctx) error) error {
	_, err := kh.host.Root(func(c host.Ctx) (any, error) {
		return nil, fn(c)
	}, kh.ctx, host.RootOptions{})
	return err
}

func TestKeeperOneConnectionPerMachine(t *testing.T) {
	t.Run("serves concurrent and sequential callers from one connect", func(t *testing.T) {
		kh := newKeeperHarness(t)
		var wg sync.WaitGroup
		var h1, h2 *MachineHost
		var e1, e2 error
		wg.Add(2)
		go func() { defer wg.Done(); h1, e1 = kh.reachBox(kh.ctx) }()
		go func() { defer wg.Done(); h2, e2 = kh.reachBox(kh.ctx) }()
		wg.Wait()
		if e1 != nil || e2 != nil {
			t.Fatalf("concurrent reach errors: %v, %v", e1, e2)
		}
		h3, err := kh.reachBox(kh.ctx)
		if err != nil {
			t.Fatalf("third reach: %v", err)
		}
		if kh.boxes.connectCount() != 1 {
			t.Fatalf("connects = %d, want 1", kh.boxes.connectCount())
		}
		if h1 == nil || h1 != h2 || h2 != h3 {
			t.Fatalf("expected identical host pointer for all callers: %p %p %p", h1, h2, h3)
		}
	})

	t.Run("reaches each machine through its own kind connector", func(t *testing.T) {
		kh := newKeeperHarness(t)
		deviceID := MachineId(kh.world.OneThingID(ThisDevice.Name))
		devHost, err := kh.reachIn(kh.ctx, deviceID)
		if err != nil || devHost == nil {
			t.Fatalf("reachIn(ThisDevice) = (%v, %v)", devHost, err)
		}
		boxHost, err := kh.reachBox(kh.ctx)
		if err != nil || boxHost == nil {
			t.Fatalf("reachBox = (%v, %v)", boxHost, err)
		}
		if devHost == boxHost {
			t.Fatal("expected distinct hosts for ThisDevice and test.box")
		}
		if kh.boxes.connectCount() != 1 {
			t.Fatalf("boxes connects = %d, want 1", kh.boxes.connectCount())
		}
	})

	t.Run("caller cancel ends only its own wait and connect stays kept", func(t *testing.T) {
		kh := newKeeperHarness(t)
		release := kh.boxes.hold()

		type res struct {
			h   *MachineHost
			err error
		}
		otherCh := make(chan res, 1)
		go func() {
			h, err := kh.reachBox(kh.ctx)
			otherCh <- res{h, err}
		}()
		waitUntil(t, "connects == 1", func() bool { return kh.boxes.connectCount() == 1 })

		cancelCtx, cancel := context.WithCancel(kh.ctx)
		waiterCh := make(chan error, 1)
		go func() {
			_, err := kh.keep().Reach(cancelCtx, kh.boxID, base.KindName(kh.boxKind.Name))
			waiterCh <- err
		}()
		time.Sleep(15 * time.Millisecond)
		cancel()

		if err := <-waiterCh; !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled caller err = %v, want context.Canceled", err)
		}

		release()
		got := <-otherCh
		if got.err != nil || got.h == nil {
			t.Fatalf("other caller = (%v, %v)", got.h, got.err)
		}
		if kh.boxes.connectCount() != 1 {
			t.Fatalf("connects = %d, want 1", kh.boxes.connectCount())
		}
		if mc := kh.boxes.madeAt(0); mc == nil || mc.closes.Load() != 0 {
			t.Fatalf("connection should not be closed by caller cancel")
		}
		again, err := kh.reachBox(kh.ctx)
		if err != nil || again != got.h {
			t.Fatalf("subsequent reach = (%p, %v), want %p", again, err, got.h)
		}
	})

	t.Run("failed connect is retried on next reach and status transitions unavailable -> ready", func(t *testing.T) {
		kh := newKeeperHarness(t)
		kh.boxes.mu.Lock()
		kh.boxes.failing = true
		kh.boxes.mu.Unlock()

		_, err := kh.reachBox(kh.ctx)
		if err == nil || !strings.Contains(err.Error(), "can't be reached") {
			t.Fatalf("expected failed reach error, got %v", err)
		}
		if st := kh.keep().Status(kh.boxID); st != MachineStatusUnavailable {
			t.Fatalf("status after failure = %q, want unavailable", st)
		}

		kh.boxes.mu.Lock()
		kh.boxes.failing = false
		kh.boxes.mu.Unlock()

		h, err := kh.reachBox(kh.ctx)
		if err != nil || h == nil {
			t.Fatalf("reach after recovery = (%v, %v)", h, err)
		}
		if kh.boxes.connectCount() != 2 {
			t.Fatalf("connects = %d, want 2", kh.boxes.connectCount())
		}
		if st := kh.keep().Status(kh.boxID); st != MachineStatusReady {
			t.Fatalf("status after recovery = %q, want ready", st)
		}
	})

	t.Run("connector that panics fails cleanly as unavailable and next reach retries", func(t *testing.T) {
		kh := newKeeperHarness(t)
		kh.boxes.mu.Lock()
		kh.boxes.throwing = true
		kh.boxes.mu.Unlock()

		_, err := kh.reachBox(kh.ctx)
		if err == nil || !strings.Contains(err.Error(), "not configured") {
			t.Fatalf("expected panic error, got %v", err)
		}
		if st := kh.keep().Status(kh.boxID); st != MachineStatusUnavailable {
			t.Fatalf("status after panic = %q, want unavailable", st)
		}

		kh.boxes.mu.Lock()
		kh.boxes.throwing = false
		kh.boxes.mu.Unlock()

		h, err := kh.reachBox(kh.ctx)
		if err != nil || h == nil {
			t.Fatalf("reach after panic cleared = (%v, %v)", h, err)
		}
		if st := kh.keep().Status(kh.boxID); st != MachineStatusReady {
			t.Fatalf("status after retry = %q, want ready", st)
		}
	})
}

func TestKeeperDroppedConnections(t *testing.T) {
	t.Run("ReconnectMachine closes kept connection and next reach connects anew", func(t *testing.T) {
		kh := newKeeperHarness(t)
		h1, err := kh.reachBox(kh.ctx)
		if err != nil {
			t.Fatalf("reachBox: %v", err)
		}
		if err := kh.asServer(func(c host.Ctx) error { return ReconnectMachine(c, kh.boxID) }); err != nil {
			t.Fatalf("ReconnectMachine: %v", err)
		}
		if mc := kh.boxes.madeAt(0); mc == nil || mc.closes.Load() != 1 {
			t.Fatalf("expected first connection closed once")
		}
		h2, err := kh.reachBox(kh.ctx)
		if err != nil {
			t.Fatalf("second reachBox: %v", err)
		}
		if kh.boxes.connectCount() != 2 || h2 == h1 {
			t.Fatalf("expected new connection on second reach (connects=%d, same=%v)", kh.boxes.connectCount(), h2 == h1)
		}
	})

	t.Run("MachineGone from unavailable closes in-flight connect and forgets status", func(t *testing.T) {
		kh := newKeeperHarness(t)
		if _, err := kh.reachBox(kh.ctx); err != nil {
			t.Fatalf("reachBox: %v", err)
		}
		if err := kh.asServer(func(c host.Ctx) error { return ReconnectMachine(c, kh.boxID) }); err != nil {
			t.Fatalf("ReconnectMachine: %v", err)
		}
		kh.boxes.mu.Lock()
		kh.boxes.failing = true
		kh.boxes.mu.Unlock()
		if _, err := kh.reachBox(kh.ctx); err == nil {
			t.Fatal("expected failure")
		}
		if st := kh.keep().Status(kh.boxID); st != MachineStatusUnavailable {
			t.Fatalf("status = %q, want unavailable", st)
		}

		kh.boxes.mu.Lock()
		kh.boxes.failing = false
		kh.boxes.mu.Unlock()
		release := kh.boxes.hold()
		waitCh := make(chan error, 1)
		go func() {
			_, err := kh.reachBox(kh.ctx)
			waitCh <- err
		}()
		waitUntil(t, "connects == 3", func() bool { return kh.boxes.connectCount() == 3 })

		if err := kh.asServer(func(c host.Ctx) error { return MachineGone(c, kh.boxID) }); err != nil {
			t.Fatalf("MachineGone: %v", err)
		}
		if err := <-waitCh; err == nil || !strings.Contains(err.Error(), "closed while it was made") {
			t.Fatalf("waiting caller err = %v, want closed while it was made", err)
		}
		if st := kh.keep().Status(kh.boxID); st != MachineStatusReady {
			t.Fatalf("status after forget = %q, want ready", st)
		}
		release()
		waitUntil(t, "in-flight connection closed", func() bool {
			mc := kh.boxes.madeAt(1)
			return mc != nil && mc.closes.Load() == 1
		})
	})

	t.Run("connect in flight at ReconnectMachine is closed when it resolves", func(t *testing.T) {
		kh := newKeeperHarness(t)
		release := kh.boxes.hold()
		waitCh := make(chan error, 1)
		go func() {
			_, err := kh.reachBox(kh.ctx)
			waitCh <- err
		}()
		waitUntil(t, "connects == 1", func() bool { return kh.boxes.connectCount() == 1 })

		if err := kh.asServer(func(c host.Ctx) error { return ReconnectMachine(c, kh.boxID) }); err != nil {
			t.Fatalf("ReconnectMachine: %v", err)
		}
		release()
		if err := <-waitCh; err == nil || !strings.Contains(err.Error(), "closed while it was made") {
			t.Fatalf("waiting caller err = %v, want closed while it was made", err)
		}
		waitUntil(t, "first connection closed", func() bool {
			mc := kh.boxes.madeAt(0)
			return mc != nil && mc.closes.Load() == 1
		})
		if _, err := kh.reachBox(kh.ctx); err != nil {
			t.Fatalf("next reach: %v", err)
		}
		if kh.boxes.connectCount() != 2 {
			t.Fatalf("connects = %d, want 2", kh.boxes.connectCount())
		}
	})

	t.Run("connector replaced by plugin reload closes old connection and uses new one", func(t *testing.T) {
		kh := newKeeperHarness(t)
		if _, err := kh.reachBox(kh.ctx); err != nil {
			t.Fatalf("reachBox: %v", err)
		}
		kh.boxFacet = kh.makeBoxFacet()
		if _, err := kh.host.Reload([]host.HostFacet{
			{Name: PluginName, Facet: kh.envFacet},
			{Name: "test-boxes", Facet: kh.boxFacet},
			{Name: "test-other-hosts", Facet: kh.otherFacet},
		}, kh.ctx, host.ReloadOptions{}); err != nil {
			t.Fatalf("Reload: %v", err)
		}
		waitUntil(t, "old connection closed", func() bool {
			mc := kh.boxes.madeAt(0)
			return mc != nil && mc.closes.Load() == 1
		})
		if _, err := kh.reachBox(kh.ctx); err != nil {
			t.Fatalf("reach after reload: %v", err)
		}
		if kh.boxes.connectCount() != 2 {
			t.Fatalf("connects = %d, want 2", kh.boxes.connectCount())
		}
	})

	t.Run("connector replaced and put back before anyone looked still closes old connection", func(t *testing.T) {
		kh := newKeeperHarness(t)
		h1, err := kh.reachBox(kh.ctx)
		if err != nil {
			t.Fatalf("reachBox: %v", err)
		}
		kh.boxes.mu.Lock()
		contributed := kh.boxes.contributed
		kh.boxes.mu.Unlock()
		first := contributed.Value()
		if err := contributed.Set(kh.boxes.connector()); err != nil {
			t.Fatalf("Set(second): %v", err)
		}
		if err := contributed.Set(first); err != nil {
			t.Fatalf("Set(first): %v", err)
		}

		h2, err := kh.reachBox(kh.ctx)
		if err != nil {
			t.Fatalf("second reachBox: %v", err)
		}
		if h2 == h1 || kh.boxes.connectCount() != 2 {
			t.Fatalf("expected new connection after replace+restore (connects=%d, same=%v)", kh.boxes.connectCount(), h2 == h1)
		}
		if mc := kh.boxes.madeAt(0); mc == nil || mc.closes.Load() != 1 {
			t.Fatalf("expected first connection closed once")
		}
	})

	t.Run("connector replaced synchronously by its own code before connect answers drops it", func(t *testing.T) {
		kh := newKeeperHarness(t)
		kh.boxes.mu.Lock()
		contributed := kh.boxes.contributed
		kh.boxes.mu.Unlock()
		original, ok := contributed.Value().(*MachineConnector)
		if !ok {
			t.Fatalf("contributed connector = %T, want *MachineConnector", contributed.Value())
		}

		var throughB atomic.Int32
		inner := kh.boxes.connector()
		replacement := &MachineConnector{
			Kind: inner.Kind,
			Connect: func(ctx context.Context, machine MachineId) (*MachineConnection, error) {
				throughB.Add(1)
				return inner.Connect(ctx, machine)
			},
		}
		kh.boxes.mu.Lock()
		kh.boxes.atConnect = func() {
			_ = contributed.Set(replacement)
		}
		kh.boxes.mu.Unlock()

		_, err := kh.reachBox(kh.ctx)
		if err == nil || !strings.Contains(err.Error(), "closed while it was made") {
			t.Fatalf("first reach err = %v, want closed while it was made", err)
		}
		h, err := kh.reachBox(kh.ctx)
		if err != nil {
			t.Fatalf("second reach: %v", err)
		}
		if throughB.Load() != 1 {
			t.Fatalf("throughB = %d, want 1", throughB.Load())
		}
		waitUntil(t, "replaced connection closed", func() bool {
			mc := kh.boxes.madeBy(original)
			return mc != nil && mc.closes.Load() == 1
		})
		if mc := kh.boxes.madeBy(inner); mc == nil || h != mc.host {
			t.Fatalf("expected second host from replacement")
		}
	})

	t.Run("another kind connector changing keeps this kind connection", func(t *testing.T) {
		kh := newKeeperHarness(t)
		h1, err := kh.reachBox(kh.ctx)
		if err != nil {
			t.Fatalf("reachBox: %v", err)
		}
		kh.otherFacet = kh.makeOtherFacet()
		if _, err := kh.host.Reload([]host.HostFacet{
			{Name: PluginName, Facet: kh.envFacet},
			{Name: "test-boxes", Facet: kh.boxFacet},
			{Name: "test-other-hosts", Facet: kh.otherFacet},
		}, kh.ctx, host.ReloadOptions{}); err != nil {
			t.Fatalf("Reload other: %v", err)
		}
		h2, err := kh.reachBox(kh.ctx)
		if err != nil || h2 != h1 {
			t.Fatalf("expected kept host unchanged: %p vs %p (%v)", h2, h1, err)
		}
		if kh.boxes.connectCount() != 1 || kh.boxes.madeAt(0).closes.Load() != 0 {
			t.Fatalf("expected no reconnect or close")
		}
	})

	t.Run("kind uninstalled closes connection and reach returns nil", func(t *testing.T) {
		kh := newKeeperHarness(t)
		if _, err := kh.reachBox(kh.ctx); err != nil {
			t.Fatalf("reachBox: %v", err)
		}
		empty := host.DefineFacet(func(_ host.FacetHost, _ host.FacetSelf) error { return nil })
		if _, err := kh.host.Reload([]host.HostFacet{
			{Name: PluginName, Facet: kh.envFacet},
			{Name: "test-boxes", Facet: empty},
			{Name: "test-other-hosts", Facet: kh.otherFacet},
		}, kh.ctx, host.ReloadOptions{}); err != nil {
			t.Fatalf("Reload empty: %v", err)
		}
		waitUntil(t, "connection closed on uninstall", func() bool {
			mc := kh.boxes.madeAt(0)
			return mc != nil && mc.closes.Load() == 1
		})
		h, err := kh.keep().Reach(kh.ctx, kh.boxID, base.KindName(kh.boxKind.Name))
		if err != nil || h != nil {
			t.Fatalf("Reach after uninstall = (%v, %v), want (nil, nil)", h, err)
		}
	})

	t.Run("keeper reload closes every connection and next reach connects anew", func(t *testing.T) {
		kh := newKeeperHarness(t)
		if _, err := kh.reachBox(kh.ctx); err != nil {
			t.Fatalf("reachBox: %v", err)
		}
		kh.envFacet = kh.makeEnvFacet(t.TempDir())
		if _, err := kh.host.Reload([]host.HostFacet{
			{Name: PluginName, Facet: kh.envFacet},
			{Name: "test-boxes", Facet: kh.boxFacet},
			{Name: "test-other-hosts", Facet: kh.otherFacet},
		}, kh.ctx, host.ReloadOptions{}); err != nil {
			t.Fatalf("Reload env: %v", err)
		}
		waitUntil(t, "connection closed on keeper reload", func() bool {
			mc := kh.boxes.madeAt(0)
			return mc != nil && mc.closes.Load() == 1
		})
		waitUntil(t, "reach succeeds after reload", func() bool {
			h, err := kh.reachBox(kh.ctx)
			return err == nil && h != nil
		})
		if kh.boxes.connectCount() != 2 {
			t.Fatalf("connects = %d, want 2", kh.boxes.connectCount())
		}
	})

	t.Run("server close closes every connection once", func(t *testing.T) {
		kh := newKeeperHarness(t)
		second := kh.makeBox("Test box")
		if _, err := kh.reachBox(kh.ctx); err != nil {
			t.Fatalf("reachBox: %v", err)
		}
		if _, err := kh.reachIn(kh.ctx, second); err != nil {
			t.Fatalf("reachIn(second): %v", err)
		}
		kh.close()
		if kh.boxes.madeAt(0).closes.Load() != 1 || kh.boxes.madeAt(1).closes.Load() != 1 {
			t.Fatalf("closes = [%d, %d], want [1, 1]",
				kh.boxes.madeAt(0).closes.Load(), kh.boxes.madeAt(1).closes.Load())
		}
	})

	t.Run("MachineGone and ReconnectMachine of machine with no connection are no-ops", func(t *testing.T) {
		kh := newKeeperHarness(t)
		if err := kh.asServer(func(c host.Ctx) error { return MachineGone(c, kh.boxID) }); err != nil {
			t.Fatalf("MachineGone: %v", err)
		}
		if err := kh.asServer(func(c host.Ctx) error { return ReconnectMachine(c, kh.boxID) }); err != nil {
			t.Fatalf("ReconnectMachine: %v", err)
		}
		if kh.boxes.connectCount() != 0 {
			t.Fatalf("connects = %d, want 0", kh.boxes.connectCount())
		}
		if st := kh.keep().Status(kh.boxID); st != MachineStatusReady {
			t.Fatalf("status = %q, want ready", st)
		}
	})
}

func TestKeeperMachineHomeAndDuplicateConnections(t *testing.T) {
	t.Run("MachineHome returns host home, false for missing thing, and error on failed connect", func(t *testing.T) {
		kh := newKeeperHarness(t)
		if err := kh.asServer(func(c host.Ctx) error {
			home, ok, err := MachineHome(c, kh.pi, kh.boxID)
			if err != nil {
				return err
			}
			if !ok || home != testBoxHome {
				t.Fatalf("MachineHome(box) = (%q, %v), want (%q, true)", home, ok, testBoxHome)
			}
			home, ok, err = MachineHome(c, kh.pi, MachineId("no-such-thing"))
			if err != nil {
				return err
			}
			if ok || home != "" {
				t.Fatalf("MachineHome(missing) = (%q, %v), want ('', false)", home, ok)
			}
			return nil
		}); err != nil {
			t.Fatalf("asServer: %v", err)
		}
		if kh.boxes.connectCount() != 1 {
			t.Fatalf("connects = %d, want 1", kh.boxes.connectCount())
		}

		if err := kh.asServer(func(c host.Ctx) error { return ReconnectMachine(c, kh.boxID) }); err != nil {
			t.Fatalf("ReconnectMachine: %v", err)
		}
		kh.boxes.mu.Lock()
		kh.boxes.failing = true
		kh.boxes.mu.Unlock()
		err := kh.asServer(func(c host.Ctx) error {
			_, _, e := MachineHome(c, kh.pi, kh.boxID)
			return e
		})
		if err == nil || !strings.Contains(err.Error(), "the box can't be reached") {
			t.Fatalf("MachineHome failing err = %v, want box can't be reached", err)
		}
	})

	t.Run("MachineConnections reports second contribution and keeps environments keeper", func(t *testing.T) {
		secondKeeper := host.HostFacet{
			Name: "zz-second-keeper",
			Facet: host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
				return self.Contribute(base.EraseRegistry(MachineConnections), fakeUnavailKeep{})
			}),
		}
		kh := newKeeperHarness(t, secondKeeper)

		h, err := kh.reachBox(kh.ctx)
		if err != nil || h == nil {
			t.Fatalf("reachBox = (%v, %v), want environments keeper host", h, err)
		}

		kh.errorsMu.Lock()
		errs := append([]host.HostError(nil), kh.errors...)
		kh.errorsMu.Unlock()

		foundConflict := false
		for _, e := range errs {
			if e.Registry != nil && strings.Contains(e.Registry.Message, "only the environments plugin's keeper") {
				foundConflict = true
				break
			}
		}
		if !foundConflict {
			t.Fatalf("expected conflict reporting duplicate MachineConnections, got %+v", errs)
		}
	})

	t.Run("NoKeeper refuses Reach and reports ready status", func(t *testing.T) {
		if st := NoKeeper.Status("m1"); st != MachineStatusReady {
			t.Fatalf("NoKeeper.Status = %q, want ready", st)
		}
		_, err := NoKeeper.Reach(context.Background(), "m1", "pi.environments.this-device")
		if err == nil || !strings.Contains(err.Error(), "while its keeper restarts") {
			t.Fatalf("NoKeeper.Reach err = %v", err)
		}
	})
}

type fakeUnavailKeep struct{}

func (fakeUnavailKeep) Reach(_ context.Context, _ MachineId, _ base.KindName) (*MachineHost, error) {
	return nil, errors.New("not the keeper")
}

func (fakeUnavailKeep) Status(_ MachineId) MachineStatus {
	return MachineStatusUnavailable
}
