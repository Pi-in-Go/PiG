package environments

import (
	"context"
	"fmt"
	"maps"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord"
	chordctx "github.com/Pi-in-Go/PiG/chord/context"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// ServeKeeper serves MachineConnections and MachineKeeper on h, and registers a host-lifetime
// holder (`pi.environments.keeper-held`) so the keeper stays live for the plugin's life.
// Upstream: apps/p4/plugins/environments/keeper.ts (`serveKeeper`).
func ServeKeeper(h host.FacetHost, world *things.World) error {
	if err := h.Serve(
		base.EraseRegistry(MachineConnections),
		registries.RegistryProvider[MachineKeep, MachineKeep]{
			Compose: ComposeMachineConnections,
		}.Erase(),
		host.ServeOptions{},
	); err != nil {
		return err
	}

	if err := h.Serve(
		MachineKeeper,
		func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			connectors := self.Registry(base.EraseRegistry(MachineHosts))
			keeper := NewKeeper(connectors, self.Writable)
			self.Open(
				func(_ context.Context) (any, error) {
					if err := keeper.Follow(chordctx.Background()); err != nil {
						return nil, err
					}
					return keeper, nil
				},
				func(value any, _ host.NativeCloseReason, _ context.Context) error {
					if opened, ok := value.(*Keeper); ok && opened != nil {
						opened.Close()
					}
					return nil
				},
			)
			self.Contribute(base.EraseRegistry(MachineConnections), keeper.Published())

			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"forget": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						machine, _ := obj.Value("machine").(string)
						keeper.Forget(MachineId(machine))
						return nil, nil
					},
					"reconnect": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						machine, _ := obj.Value("machine").(string)
						keeper.Drop(MachineId(machine))
						return nil, nil
					},
					"home": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						ws, _ := obj.Value("workspace").(string)
						machine, _ := obj.Value("machine").(string)
						keep := keeper.Current()
						h, err := ReachMachine(ctx, world, keep, base.WorkspaceId(ws), MachineId(machine))
						if err != nil {
							return nil, err
						}
						if h == nil {
							return nil, nil
						}
						return string(h.Home), nil
					},
				},
			}, nil
		},
		host.ServeOptions{},
	); err != nil {
		return err
	}

	holderContract, err := contracts.Local(PluginID("keeper-held"), contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{},
	})
	if err != nil {
		return err
	}
	return h.Serve(holderContract, func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
		self.Get(MachineKeeper, delta.NewJsonObject(0))
		return contracts.MembersImplementation{}, nil
	}, host.ServeOptions{})
}

// ComposeMachineConnections composes MachineConnections: returns the first contribution or NoKeeper
// while the keeper is not live, reporting a conflict when more than one plugin contributes.
// Upstream: apps/p4/plugins/environments/keeper.ts (`theKeeper`).
func ComposeMachineConnections(
	table registries.RegistryTable[MachineKeep],
	ctx registries.ComposeContext,
) (MachineKeep, error) {
	if len(table) > 1 && ctx.Report != nil {
		plugins := make([]string, len(table))
		for i, item := range table {
			plugins[i] = item.Plugin
		}
		ctx.Report(registries.RegistryConflict{
			Message: "only the environments plugin's keeper gives this",
			Plugins: plugins,
		})
	}
	if len(table) == 0 || table[0].Value == nil {
		return NoKeeper, nil
	}
	return table[0].Value, nil
}

// NoKeeper is the MachineKeep value used while the keeper is not live (e.g. during reload):
// Reach rejects so callers retry; Status reads ready.
// Upstream: apps/p4/plugins/environments/keeper.ts (`NO_KEEPER`).
var NoKeeper MachineKeep = noKeeper{}

type noKeeper struct{}

func (noKeeper) Reach(_ context.Context, machine MachineId, _ base.KindName) (*MachineHost, error) {
	return nil, notLiveError(machine)
}

func (noKeeper) Status(_ MachineId) MachineStatus {
	return MachineStatusReady
}

func notLiveError(machine MachineId) error {
	return fmt.Errorf("environments: machine %s can't be reached while its keeper restarts", machine)
}

func droppedError(machine MachineId) error {
	return fmt.Errorf("environments: machine %s's connection was closed while it was made", machine)
}

// ConnectorsSource is the subset of *registries.RegistryValueSource that Keeper reads and observes.
type ConnectorsSource interface {
	Value() any
	Observe(observer state.NativeObserver[any], ctx context.Context) (state.NativeObservation[any], error)
}

type keeperResult struct {
	host *MachineHost
	err  error
}

type keeperWaiter struct {
	ch chan keeperResult
}

type keeperEntry struct {
	connector *MachineConnector
	host      *MachineHost
	conn      *MachineConnection
	settled   bool
	dropped   bool
	closed    bool
	waiters   map[*keeperWaiter]struct{}
}

type keeperObserver struct {
	keeper *Keeper
}

func (o *keeperObserver) Advance(call chord.NativeWatchCall[any], _ context.Context) {
	if call.Kind == chord.WatchCallValue {
		o.keeper.ConnectorsChanged(asConnectorsMap(call.Value))
	}
}

func (o *keeperObserver) End(_ chord.WatchEnd) {}

// Keeper maintains one kept connection per machine on the server, shared by all callers,
// tracking each machine's last connect outcome (`ready` or `unavailable`).
// Upstream: apps/p4/plugins/environments/keeper.ts (`Keeper`).
type Keeper struct {
	mu           sync.Mutex
	connectors   ConnectorsSource
	entries      map[MachineId]*keeperEntry
	statuses     map[MachineId]MachineStatus
	detach       func()
	closed       bool
	published    state.Writable[any]
	current      MachineKeep
	onCloseError func(err error)
}

// NewKeeper creates a Keeper over connectors. If makeWritable is non-nil (e.g. self.Writable),
// a Chord Writable is created and updated on every status change.
func NewKeeper(connectors ConnectorsSource, makeWritable func(initial any) state.Writable[any]) *Keeper {
	k := &Keeper{
		connectors: connectors,
		entries:    make(map[MachineId]*keeperEntry),
		statuses:   make(map[MachineId]MachineStatus),
	}
	initial := k.keepSnapshotLocked()
	k.current = initial
	if makeWritable != nil {
		k.published = makeWritable(initial)
	}
	return k
}

// SetCloseErrorHandler installs a callback invoked if a dropped connection's Close panics.
func (k *Keeper) SetCloseErrorHandler(fn func(err error)) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.onCloseError = fn
}

// Published returns the Chord Writable contributed to MachineConnections (nil if created without makeWritable).
func (k *Keeper) Published() state.Writable[any] {
	return k.published
}

// Current returns the latest published MachineKeep snapshot.
func (k *Keeper) Current() MachineKeep {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.current
}

// Follow observes the connectors source synchronously inside each batch so replaced connectors
// immediately drop connections they made.
// Upstream: apps/p4/plugins/environments/keeper.ts (`Keeper.follow`).
func (k *Keeper) Follow(ctx context.Context) error {
	if k.connectors == nil {
		return nil
	}
	obs, err := k.connectors.Observe(&keeperObserver{keeper: k}, ctx)
	if err != nil {
		return err
	}
	k.mu.Lock()
	if k.closed {
		k.mu.Unlock()
		if obs.Detach != nil {
			obs.Detach()
		}
		return nil
	}
	k.detach = obs.Detach
	k.mu.Unlock()
	return nil
}

// Reach returns machine's kept host, connecting through kind's connector on first reach.
// Returns (nil, nil) if kind has no connector. Cancelling ctx cancels only this caller's wait.
// Upstream: apps/p4/plugins/environments/keeper.ts (`Keeper.reach`).
func (k *Keeper) Reach(ctx context.Context, machine MachineId, kind base.KindName) (*MachineHost, error) {
	if ctx == nil {
		ctx = chordctx.Background()
	}

	k.mu.Lock()
	if k.closed {
		k.mu.Unlock()
		return nil, notLiveError(machine)
	}
	connectors := k.connectorsValueLocked()
	connector := connectors[kind]
	if connector == nil {
		k.mu.Unlock()
		return nil, nil
	}

	if entry := k.entries[machine]; entry != nil {
		if entry.host != nil {
			h := entry.host
			k.mu.Unlock()
			return h, nil
		}
		if ctx.Err() != nil {
			k.mu.Unlock()
			return nil, contextCause(ctx)
		}
		w := &keeperWaiter{ch: make(chan keeperResult, 1)}
		entry.waiters[w] = struct{}{}
		k.mu.Unlock()
		return k.waitFor(ctx, entry, w)
	}

	// New connection: keep entry in the map before starting Connect so synchronous connector
	// replacement inside Connect finds and drops this entry.
	entry := &keeperEntry{
		connector: connector,
		waiters:   make(map[*keeperWaiter]struct{}),
	}
	k.entries[machine] = entry

	if ctx.Err() != nil {
		k.mu.Unlock()
		go k.runConnect(machine, entry)
		return nil, contextCause(ctx)
	}

	w := &keeperWaiter{ch: make(chan keeperResult, 1)}
	entry.waiters[w] = struct{}{}
	k.mu.Unlock()

	go k.runConnect(machine, entry)
	return k.waitFor(ctx, entry, w)
}

// Status returns machine's current status (`unavailable` after a failed connect until one succeeds, else `ready`).
func (k *Keeper) Status(machine MachineId) MachineStatus {
	k.mu.Lock()
	defer k.mu.Unlock()
	if st, ok := k.statuses[machine]; ok {
		return st
	}
	return MachineStatusReady
}

// Drop drops machine's kept connection: refuses waiting callers, closes the connection once connected,
// and keeps its status unchanged.
// Upstream: apps/p4/plugins/environments/keeper.ts (`Keeper.drop`).
func (k *Keeper) Drop(machine MachineId) {
	k.mu.Lock()
	toClose := k.dropLocked(machine)
	k.mu.Unlock()
	if toClose != nil {
		k.closeConnection(toClose)
	}
}

// Forget drops machine's connection and forgets its status (e.g. when the machine is deleted).
// Upstream: apps/p4/plugins/environments/keeper.ts (`Keeper.forget`).
func (k *Keeper) Forget(machine MachineId) {
	k.mu.Lock()
	toClose := k.dropLocked(machine)
	var publishVal MachineKeep
	if _, exists := k.statuses[machine]; exists {
		next := maps.Clone(k.statuses)
		delete(next, machine)
		k.statuses = next
		if !k.closed {
			publishVal = k.keepSnapshotLocked()
			k.current = publishVal
		}
	}
	k.mu.Unlock()

	if toClose != nil {
		k.closeConnection(toClose)
	}
	if publishVal != nil {
		k.publish(publishVal)
	}
}

// ConnectorsChanged drops every connection whose kind's connector in connectors is no longer
// the exact connector pointer that created it.
// Upstream: apps/p4/plugins/environments/keeper.ts (`Keeper.#connectorsChanged`).
func (k *Keeper) ConnectorsChanged(connectors map[base.KindName]*MachineConnector) {
	k.mu.Lock()
	var toClose []*MachineConnection
	for machine, entry := range k.entries {
		if connectors[entry.connector.Kind] != entry.connector {
			if conn := k.dropLocked(machine); conn != nil {
				toClose = append(toClose, conn)
			}
		}
	}
	k.mu.Unlock()

	for _, conn := range toClose {
		k.closeConnection(conn)
	}
}

// Close ends the keeper: detaches its connectors observer and drops and closes every connection.
// Nothing is kept or published after Close.
// Upstream: apps/p4/plugins/environments/keeper.ts (`Keeper.close`).
func (k *Keeper) Close() {
	k.mu.Lock()
	k.closed = true
	detach := k.detach
	k.detach = nil
	var toClose []*MachineConnection
	for machine := range k.entries {
		if conn := k.dropLocked(machine); conn != nil {
			toClose = append(toClose, conn)
		}
	}
	k.mu.Unlock()

	if detach != nil {
		detach()
	}
	for _, conn := range toClose {
		k.closeConnection(conn)
	}
}

func (k *Keeper) runConnect(machine MachineId, entry *keeperEntry) {
	conn, err := safeConnect(entry.connector, machine, chordctx.Background())

	k.mu.Lock()
	entry.settled = true
	entry.conn = conn

	if err == nil && conn == nil {
		err = fmt.Errorf("environments: connector for %q returned nil connection", entry.connector.Kind)
	}

	if k.entries[machine] != entry {
		closeConn := err == nil && !entry.closed
		if closeConn {
			entry.closed = true
		}
		k.mu.Unlock()
		if closeConn {
			k.closeConnection(conn)
		}
		return
	}

	status := MachineStatusReady
	if err != nil {
		delete(k.entries, machine)
		status = MachineStatusUnavailable
	} else {
		entry.host = conn.Host
	}
	if snap := k.setStatusLocked(machine, status); snap != nil {
		// Reach callers read the registry as soon as they wake. Publish first,
		// outside mu because synchronous observers can drop the connection.
		k.mu.Unlock()
		k.publish(snap)
		k.mu.Lock()
	}
	settleWaitersLocked(entry, keeperResult{host: entry.host, err: err})
	k.mu.Unlock()
}

func (k *Keeper) waitFor(ctx context.Context, entry *keeperEntry, w *keeperWaiter) (*MachineHost, error) {
	chordctx.Suspend(ctx)
	select {
	case res := <-w.ch:
		return res.host, res.err
	case <-ctx.Done():
		k.mu.Lock()
		delete(entry.waiters, w)
		k.mu.Unlock()
		return nil, contextCause(ctx)
	}
}

func (k *Keeper) dropLocked(machine MachineId) *MachineConnection {
	entry, ok := k.entries[machine]
	if !ok {
		return nil
	}
	delete(k.entries, machine)
	entry.dropped = true
	settleWaitersLocked(entry, keeperResult{err: droppedError(machine)})
	if entry.settled && entry.conn != nil && !entry.closed {
		entry.closed = true
		return entry.conn
	}
	return nil
}

func (k *Keeper) setStatusLocked(machine MachineId, status MachineStatus) MachineKeep {
	if k.closed {
		return nil
	}
	current := MachineStatusReady
	if st, ok := k.statuses[machine]; ok {
		current = st
	}
	if current == status {
		return nil
	}
	next := maps.Clone(k.statuses)
	if status == MachineStatusReady {
		delete(next, machine)
	} else {
		next[machine] = status
	}
	k.statuses = next
	snap := k.keepSnapshotLocked()
	k.current = snap
	return snap
}

func (k *Keeper) keepSnapshotLocked() MachineKeep {
	statuses := k.statuses
	return &keeperSnapshot{
		keeper:   k,
		statuses: statuses,
	}
}

func (k *Keeper) publish(snap MachineKeep) {
	if k.published != nil {
		_ = k.published.Set(snap)
	}
}

func (k *Keeper) connectorsValueLocked() map[base.KindName]*MachineConnector {
	if k.connectors == nil {
		return nil
	}
	return asConnectorsMap(k.connectors.Value())
}

func (k *Keeper) closeConnection(conn *MachineConnection) {
	if conn == nil || conn.Close == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			k.mu.Lock()
			handler := k.onCloseError
			k.mu.Unlock()
			if handler != nil {
				handler(fmt.Errorf("environments: closing a machine's connection: %v", r))
			}
		}
	}()
	conn.Close()
}

type keeperSnapshot struct {
	keeper   *Keeper
	statuses map[MachineId]MachineStatus
}

func (s *keeperSnapshot) Reach(ctx context.Context, machine MachineId, kind base.KindName) (*MachineHost, error) {
	return s.keeper.Reach(ctx, machine, kind)
}

func (s *keeperSnapshot) Status(machine MachineId) MachineStatus {
	if st, ok := s.statuses[machine]; ok {
		return st
	}
	return MachineStatusReady
}

func settleWaitersLocked(entry *keeperEntry, res keeperResult) {
	for w := range entry.waiters {
		w.ch <- res
		delete(entry.waiters, w)
	}
}

func safeConnect(connector *MachineConnector, machine MachineId, ctx context.Context) (conn *MachineConnection, err error) {
	if connector == nil || connector.Connect == nil {
		return nil, fmt.Errorf("environments: connector has no Connect function")
	}
	defer func() {
		if r := recover(); r != nil {
			conn = nil
			if e, ok := r.(error); ok {
				err = e
			} else {
				err = fmt.Errorf("%v", r)
			}
		}
	}()
	return connector.Connect(ctx, machine)
}

func asConnectorsMap(v any) map[base.KindName]*MachineConnector {
	if m, ok := v.(map[base.KindName]*MachineConnector); ok {
		return m
	}
	return nil
}

func contextCause(ctx context.Context) error {
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return ctx.Err()
}
