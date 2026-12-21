package prompt

import (
	"context"
	"slices"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness/environments"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/env"
)

// Ported from apps/p4/plugins/prompt/loads.ts.

// AgentsLoadsHarness supplies conversation locations and per-location environments to AgentsLoads.
type AgentsLoadsHarness interface {
	Location(ctx context.Context, conversation harness.ConversationKey) (*harness.Location, error)
	Env(ctx context.Context, location harness.Location) (env.ExecutionEnv, error)
}

type watchingState struct {
	mu       sync.Mutex
	watchers []env.FileWatcher
	failed   bool
}

func (w *watchingState) add(watcher env.FileWatcher) {
	w.mu.Lock()
	w.watchers = append(w.watchers, watcher)
	w.mu.Unlock()
}

func (w *watchingState) markFailed() {
	w.mu.Lock()
	w.failed = true
	w.mu.Unlock()
}

func (w *watchingState) isFailed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.failed
}

func (w *watchingState) stopAll() {
	w.mu.Lock()
	ws := w.watchers
	w.watchers = nil
	w.mu.Unlock()
	bg := context.Background()
	for _, watcher := range ws {
		if watcher != nil {
			_ = watcher.Stop(bg)
		}
	}
}

type sharedBoolCall struct {
	done chan struct{}
	val  bool
	err  error
}

type loadRead struct {
	switches AgentsFilesSwitches
	files    []ContextFile
}

type sharedReadCall struct {
	done chan struct{}
	read loadRead
	err  error
}

type loadBinding struct {
	env      env.ExecutionEnv
	into     *watchingState
	watching *sharedBoolCall
}

// AgentsLoads caches and watches AGENTS.md files per conversation location across a session worker
// (loads.ts:45-248).
type AgentsLoads struct {
	server env.ExecutionEnv

	mu             sync.Mutex
	loads          map[string]*locationLoad
	harness        AgentsLoadsHarness
	held           harness.NativeWatchable[*harness.Holding]
	outside        []string
	outsideWarm    *sharedVoidCall
	keys           []string
	nextListenerID int
	keysChanged    map[int]func()
	syncedOnce     sync.Once
	synced         chan struct{}
	serverWatch    *sharedBoolCall
	serverWatching *watchingState
	ownCtx         context.Context
	ownCancel      context.CancelFunc
	closed         bool
}

type sharedVoidCall struct {
	done chan struct{}
}

// NewAgentsLoads constructs an AgentsLoads backed by server for the server's global AGENTS.md file.
func NewAgentsLoads(server env.ExecutionEnv) *AgentsLoads {
	ownCtx, ownCancel := context.WithCancel(context.Background())
	return &AgentsLoads{
		server:         server,
		loads:          make(map[string]*locationLoad),
		keysChanged:    make(map[int]func()),
		synced:         make(chan struct{}),
		serverWatching: &watchingState{},
		ownCtx:         ownCtx,
		ownCancel:      ownCancel,
	}
}

// Attach connects or replaces the harness used for conversation locations and environments (loads.ts:72-74).
func (a *AgentsLoads) Attach(h AgentsLoadsHarness) {
	a.mu.Lock()
	a.harness = h
	a.mu.Unlock()
}

// AttachHolding supplies the agent's live Holding for resolving remote machine names (loads.ts:77-79).
func (a *AgentsLoads) AttachHolding(held harness.NativeWatchable[*harness.Holding]) {
	a.mu.Lock()
	a.held = held
	a.mu.Unlock()
}

// Sync opens a load for each location in locations without one and closes loads no longer in use
// (loads.ts:82-94).
func (a *AgentsLoads) Sync(locations map[harness.ConversationKey]harness.Location) {
	wanted := make(map[string]harness.Location, len(locations))
	for _, loc := range locations {
		wanted[LocationKey(loc)] = loc
	}

	var toClose []*locationLoad
	var toWarm []*locationLoad

	a.mu.Lock()
	if !a.closed {
		for key, load := range a.loads {
			if _, ok := wanted[key]; ok {
				continue
			}
			delete(a.loads, key)
			toClose = append(toClose, load)
		}
		for key, loc := range wanted {
			if _, exists := a.loads[key]; !exists {
				load := a.newLoadLocked(loc)
				a.loads[key] = load
				toWarm = append(toWarm, load)
			}
		}
	}
	a.mu.Unlock()

	for _, load := range toClose {
		go load.close()
	}
	for _, load := range toWarm {
		load.warm()
	}
	a.learn()
	a.syncedOnce.Do(func() { close(a.synced) })
}

// Ready blocks until Sync has been called once and every open load (or outside server read when no
// locations exist) has completed its initial warming read (loads.ts:101-107).
func (a *AgentsLoads) Ready(ctx context.Context) error {
	select {
	case <-a.synced:
	case <-ctx.Done():
		return ctx.Err()
	}

	a.mu.Lock()
	loads := make([]*locationLoad, 0, len(a.loads))
	for _, l := range a.loads {
		loads = append(loads, l)
	}
	a.mu.Unlock()

	if len(loads) == 0 {
		warm := a.warmOutside()
		select {
		case <-warm.done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	for _, l := range loads {
		ch := l.warmedWithEnv()
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// Keys returns the merged list of all AGENTS.md section keys known across all active loads
// and outside reads, in prompt order (loads.ts:110-112).
func (a *AgentsLoads) Keys() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.keys)
}

// OnKeys registers a callback invoked whenever the set of Keys changes and returns an unsubscribe func
// (loads.ts:115-118).
func (a *AgentsLoads) OnKeys(changed func()) func() {
	a.mu.Lock()
	id := a.nextListenerID
	a.nextListenerID++
	a.keysChanged[id] = changed
	a.mu.Unlock()
	return func() {
		a.mu.Lock()
		delete(a.keysChanged, id)
		a.mu.Unlock()
	}
}

// Files returns the AGENTS.md ContextFiles for conversation's request through workEnv with switches
// (loads.ts:124-136).
func (a *AgentsLoads) Files(
	ctx context.Context,
	conversation durable.ConversationId,
	workEnv env.ExecutionEnv,
	switches AgentsFilesSwitches,
) ([]ContextFile, error) {
	a.mu.Lock()
	h := a.harness
	a.mu.Unlock()

	var loc *harness.Location
	if h != nil && conversation != 0 {
		var err error
		loc, err = h.Location(ctx, harness.ConversationKeyOf(conversation))
		if err != nil {
			return nil, err
		}
	}
	return a.filesAt(ctx, loc, workEnv, switches)
}

func (a *AgentsLoads) filesAt(
	ctx context.Context,
	loc *harness.Location,
	workEnv env.ExecutionEnv,
	switches AgentsFilesSwitches,
) ([]ContextFile, error) {
	a.mu.Lock()
	closed := a.closed
	a.mu.Unlock()

	if loc == nil || closed {
		files, err := ProjectContextFiles(ctx, switches, a.server, workEnv, "")
		if err != nil {
			return nil, err
		}
		a.mu.Lock()
		a.outside = knownAfter(a.outside, files, switches)
		a.mu.Unlock()
		a.learn()
		return files, nil
	}

	key := LocationKey(*loc)
	var load *locationLoad
	var openedNow bool
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		files, err := ProjectContextFiles(ctx, switches, a.server, workEnv, "")
		if err != nil {
			return nil, err
		}
		a.mu.Lock()
		a.outside = knownAfter(a.outside, files, switches)
		a.mu.Unlock()
		a.learn()
		return files, nil
	}
	load = a.loads[key]
	if load == nil {
		load = a.newLoadLocked(*loc)
		a.loads[key] = load
		openedNow = true
	}
	a.mu.Unlock()

	if openedNow {
		load.warm()
	}
	return load.files(ctx, switches, workEnv)
}

func (a *AgentsLoads) warmOutside() *sharedVoidCall {
	a.mu.Lock()
	if a.outsideWarm != nil {
		w := a.outsideWarm
		a.mu.Unlock()
		return w
	}
	w := &sharedVoidCall{done: make(chan struct{})}
	a.outsideWarm = w
	ownCtx := a.ownCtx
	a.mu.Unlock()

	go func() {
		defer close(w.done)
		files, err := ProjectContextFiles(ownCtx, allAgentsSwitchesOn, a.server, nil, "")
		if err != nil {
			return
		}
		a.mu.Lock()
		a.outside = knownAfter(a.outside, files, allAgentsSwitchesOn)
		a.mu.Unlock()
		a.learn()
	}()
	return w
}

func (a *AgentsLoads) learn() {
	a.mu.Lock()
	lists := make([][]string, 0, 1+len(a.loads))
	lists = append(lists, a.outside)
	for _, load := range a.loads {
		lists = append(lists, load.knownKeys())
	}
	nextKeys := mergeKeyLists(lists)
	if sameKeySet(nextKeys, a.keys) {
		a.mu.Unlock()
		return
	}
	a.keys = nextKeys
	callbacks := make([]func(), 0, len(a.keysChanged))
	for _, cb := range a.keysChanged {
		callbacks = append(callbacks, cb)
	}
	a.mu.Unlock()

	for _, cb := range callbacks {
		cb()
	}
}

// Close detaches the harness, cancels internal watches/reads, and stops every watcher (loads.ts:183-191).
func (a *AgentsLoads) Close() {
	a.mu.Lock()
	a.harness = nil
	a.closed = true
	loads := make([]*locationLoad, 0, len(a.loads))
	for _, l := range a.loads {
		loads = append(loads, l)
	}
	clear(a.loads)
	a.mu.Unlock()

	a.ownCancel()
	a.serverWatching.stopAll()
	for _, l := range loads {
		l.close()
	}
}

func (a *AgentsLoads) newLoadLocked(loc harness.Location) *locationLoad {
	return &locationLoad{
		server:        a.server,
		ownCtx:        a.ownCtx,
		serverWatched: a.serverWatched,
		envOf: func(ctx context.Context) (env.ExecutionEnv, error) {
			a.mu.Lock()
			h := a.harness
			a.mu.Unlock()
			if h == nil {
				return nil, nil
			}
			return h.Env(ctx, loc)
		},
		machineName: func() string {
			return a.machineName(loc)
		},
		told:  a.learn,
		dirty: true,
	}
}

func (a *AgentsLoads) machineName(loc harness.Location) string {
	a.mu.Lock()
	held := a.held
	a.mu.Unlock()
	if held == nil {
		return ""
	}
	holding := held.Value()
	if holding == nil {
		return ""
	}
	for _, slot := range holding.Things {
		for _, item := range slot {
			if item.Thing == loc.Machine && string(item.Implements) == environments.MachineV1.Name {
				if item.Ref != nil {
					return item.Ref.Name()
				}
			}
		}
	}
	return ""
}

func (a *AgentsLoads) serverWatched(ctx context.Context) (bool, error) {
	a.mu.Lock()
	call := a.serverWatch
	if call == nil {
		call = &sharedBoolCall{done: make(chan struct{})}
		a.serverWatch = call
		ownCtx := a.ownCtx
		a.mu.Unlock()

		go func() {
			defer close(call.done)
			targets, err := ProjectContextWatchTargets(ownCtx, a.server, false)
			if err != nil {
				call.err = err
				return
			}
			ok := startLoadWatch(
				ownCtx,
				a.server,
				targets,
				a.serverWatching,
				func() {
					a.mu.Lock()
					loads := make([]*locationLoad, 0, len(a.loads))
					for _, l := range a.loads {
						loads = append(loads, l)
					}
					a.mu.Unlock()
					for _, l := range loads {
						l.changed()
					}
				},
				func() bool {
					a.mu.Lock()
					defer a.mu.Unlock()
					return !a.closed
				},
			)
			call.val = ok
		}()
	} else {
		a.mu.Unlock()
	}

	select {
	case <-call.done:
		if call.err != nil {
			return false, call.err
		}
		return call.val && !a.serverWatching.isFailed(), nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

type locationLoad struct {
	server        env.ExecutionEnv
	ownCtx        context.Context
	serverWatched func(context.Context) (bool, error)
	envOf         func(context.Context) (env.ExecutionEnv, error)
	machineName   func() string
	told          func()

	mu           sync.Mutex
	binding      *loadBinding
	dirty        bool
	lastRead     *loadRead
	reading      *sharedReadCall
	closed       bool
	known        []string
	refreshing   bool
	refreshAgain bool
	warmed       chan struct{}
}

func (l *locationLoad) knownKeys() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.known)
}

func (l *locationLoad) changed() {
	l.mu.Lock()
	l.dirty = true
	if l.closed {
		l.mu.Unlock()
		return
	}
	if l.refreshing {
		l.refreshAgain = true
		l.mu.Unlock()
		return
	}
	l.refreshing = true
	l.mu.Unlock()

	go l.refreshLoop()
}

func (l *locationLoad) refreshLoop() {
	for {
		_ = l.runWarm()
		l.mu.Lock()
		if !l.refreshAgain || l.closed {
			l.refreshing = false
			l.refreshAgain = false
			l.mu.Unlock()
			return
		}
		l.refreshAgain = false
		l.mu.Unlock()
	}
}

func (l *locationLoad) warmedWithEnv() <-chan struct{} {
	l.mu.Lock()
	needWarm := l.binding == nil && !l.closed
	ch := l.warmed
	l.mu.Unlock()
	if needWarm {
		l.warm()
		l.mu.Lock()
		ch = l.warmed
		l.mu.Unlock()
	}
	if ch == nil {
		closedCh := make(chan struct{})
		close(closedCh)
		return closedCh
	}
	return ch
}

func (l *locationLoad) warm() {
	ch := make(chan struct{})
	l.mu.Lock()
	l.warmed = ch
	l.mu.Unlock()
	go func() {
		defer close(ch)
		_ = l.runWarm()
	}()
}

func (l *locationLoad) runWarm() error {
	workEnv, err := l.envOf(l.ownCtx)
	if err != nil {
		return err
	}
	if workEnv == nil {
		files, err := ProjectContextFiles(l.ownCtx, allAgentsSwitchesOn, l.server, nil, "")
		if err != nil {
			return err
		}
		l.learnFiles(files, allAgentsSwitchesOn)
		return nil
	}
	_, err = l.filesThrough(l.ownCtx, allAgentsSwitchesOn, workEnv)
	return err
}

func (l *locationLoad) files(
	ctx context.Context,
	switches AgentsFilesSwitches,
	workEnv env.ExecutionEnv,
) ([]ContextFile, error) {
	if workEnv != nil {
		return l.filesThrough(ctx, switches, workEnv)
	}
	l.unbind()
	files, err := ProjectContextFiles(ctx, switches, l.server, nil, "")
	if err != nil {
		return nil, err
	}
	l.learnFiles(files, switches)
	return files, nil
}

func (l *locationLoad) learnFiles(files []ContextFile, switches AgentsFilesSwitches) []ContextFile {
	l.mu.Lock()
	l.known = knownAfter(l.known, files, switches)
	l.mu.Unlock()
	l.told()
	return files
}

func (l *locationLoad) close() {
	l.mu.Lock()
	l.closed = true
	b := l.binding
	l.mu.Unlock()
	if b != nil {
		b.into.stopAll()
	}
}

func (l *locationLoad) filesThrough(
	ctx context.Context,
	switches AgentsFilesSwitches,
	workEnv env.ExecutionEnv,
) ([]ContextFile, error) {
	watching, err := l.watched(ctx, workEnv)
	if err != nil {
		return nil, err
	}

	l.mu.Lock()
	inFlight := l.reading
	last := l.lastRead
	l.mu.Unlock()

	if inFlight != nil {
		select {
		case <-inFlight.done:
			if inFlight.err != nil {
				return nil, inFlight.err
			}
			r := inFlight.read
			last = &r
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	l.mu.Lock()
	dirty := l.dirty
	l.mu.Unlock()

	if watching && !dirty && last != nil && last.switches == switches {
		return last.files, nil
	}
	read, err := l.readNow(ctx, switches, workEnv)
	if err != nil {
		return nil, err
	}
	return read.files, nil
}

func (l *locationLoad) watched(ctx context.Context, workEnv env.ExecutionEnv) (bool, error) {
	// Start/await server watch.
	type srvRes struct {
		ok  bool
		err error
	}
	srvCh := make(chan srvRes, 1)
	go func() {
		ok, err := l.serverWatched(ctx)
		srvCh <- srvRes{ok: ok, err: err}
	}()

	l.mu.Lock()
	if l.binding != nil && l.binding.env.Id() != workEnv.Id() {
		l.mu.Unlock()
		l.unbind()
		l.mu.Lock()
	}
	if l.binding == nil {
		into := &watchingState{}
		call := &sharedBoolCall{done: make(chan struct{})}
		b := &loadBinding{env: workEnv, into: into, watching: call}
		l.binding = b
		l.dirty = true
		ownCtx := l.ownCtx
		l.mu.Unlock()

		go func() {
			defer close(call.done)
			targets, err := ProjectContextWatchTargets(ownCtx, workEnv, true)
			if err != nil {
				call.err = err
				return
			}
			call.val = startLoadWatch(
				ownCtx,
				workEnv,
				targets,
				into,
				func() { l.changed() },
				func() bool {
					l.mu.Lock()
					defer l.mu.Unlock()
					return !l.closed && l.binding != nil && l.binding.into == into
				},
			)
		}()
	} else {
		l.mu.Unlock()
	}

	l.mu.Lock()
	b := l.binding
	l.mu.Unlock()

	var locWatching bool
	if b != nil {
		select {
		case <-b.watching.done:
			if b.watching.err != nil {
				return false, b.watching.err
			}
			locWatching = b.watching.val && !b.into.isFailed()
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}

	var srv srvRes
	select {
	case srv = <-srvCh:
	case <-ctx.Done():
		return false, ctx.Err()
	}
	if srv.err != nil {
		return false, srv.err
	}
	return srv.ok && locWatching, nil
}

func (l *locationLoad) unbind() {
	l.mu.Lock()
	b := l.binding
	if b == nil {
		l.mu.Unlock()
		return
	}
	l.binding = nil
	l.lastRead = nil
	l.reading = nil
	l.dirty = true
	l.mu.Unlock()

	b.into.stopAll()
}

func (l *locationLoad) readNow(
	ctx context.Context,
	switches AgentsFilesSwitches,
	workEnv env.ExecutionEnv,
) (loadRead, error) {
	call := &sharedReadCall{done: make(chan struct{})}
	l.mu.Lock()
	l.dirty = false
	l.reading = call
	ownCtx := l.ownCtx
	l.mu.Unlock()

	go func() {
		defer close(call.done)
		files, err := ProjectContextFiles(ownCtx, switches, l.server, workEnv, l.machineName())
		if err != nil {
			call.err = err
			l.mu.Lock()
			if l.reading == call {
				l.reading = nil
			}
			l.dirty = true
			l.mu.Unlock()
			return
		}
		l.learnFiles(files, switches)
		res := loadRead{switches: switches, files: files}
		call.read = res
		l.mu.Lock()
		if l.reading == call {
			l.lastRead = &res
			l.reading = nil
		}
		l.mu.Unlock()
	}()

	select {
	case <-call.done:
		return call.read, call.err
	case <-ctx.Done():
		return loadRead{}, ctx.Err()
	}
}

func startLoadWatch(
	ctx context.Context,
	fs env.ExecutionEnv,
	targets []env.WatchTarget,
	into *watchingState,
	changed func(),
	live func() bool,
) bool {
	if fs == nil || !live() {
		return false
	}
	watcher, err := fs.Watch(ctx, targets, func(change env.FileChange) {
		if _, isFailed := change.(env.FileChangeFailed); isFailed {
			into.markFailed()
		}
		changed()
	})
	if err != nil || watcher == nil {
		return false
	}
	if !live() {
		_ = watcher.Stop(context.Background())
		return false
	}
	into.add(watcher)
	return true
}

var allAgentsSwitchesOn = DefaultAgentsFilesSwitches()

func knownAfter(known []string, files []ContextFile, switches AgentsFilesSwitches) []string {
	read := make([]string, len(files))
	for i, f := range files {
		read[i] = f.Key
	}
	if switches == allAgentsSwitchesOn {
		return read
	}
	return mergeKeyLists([][]string{known, read})
}

// mergeKeyLists merges lists preserving each list's order: a new key is inserted right after
// the preceding key in its list (loads.ts:267-278).
func mergeKeyLists(lists [][]string) []string {
	var keys []string
	for _, list := range lists {
		at := 0
		for _, key := range list {
			found := slices.Index(keys, key)
			if found == -1 {
				keys = slices.Insert(keys, at, key)
				at++
			} else {
				at = found + 1
			}
		}
	}
	return keys
}

func sameKeySet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	inB := make(map[string]struct{}, len(b))
	for _, k := range b {
		inB[k] = struct{}{}
	}
	for _, k := range a {
		if _, ok := inB[k]; !ok {
			return false
		}
	}
	return true
}
