package mcp

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/durable/env"
	pigmcp "github.com/Pi-in-Go/PiG/mcp"
)

// FileSource identifies which `mcp.json` file was read at a location.
// Upstream: apps/p4/plugins/mcp/file-servers.ts:43.
type FileSource string

const (
	FileSourceMachine FileSource = "machine"
	FileSourceProject FileSource = "project"
)

// FileRead describes one `mcp.json` file inspected at a location.
// Upstream: apps/p4/plugins/mcp/file-servers.ts:50-56.
type FileRead struct {
	Source   FileSource    `json:"source"`
	Path     string        `json:"path"`
	Found    bool          `json:"found"`
	Off      bool          `json:"off"`
	Problems []FileProblem `json:"problems"`
}

// PlaceState describes what a location currently shows.
// Upstream: apps/p4/plugins/mcp/file-servers.ts:62-66.
type PlaceState struct {
	Kind  string     `json:"kind"` // "reading" | "off" | "noMachine" | "read"
	Files []FileRead `json:"files,omitempty"`
}

// PlacedRun pairs a FileServerRun with its Location.
// Upstream: apps/p4/plugins/mcp/file-servers.ts:69.
type PlacedRun struct {
	Location harness.Location
	Run      *FileServerRun
}

// PlaceView snapshots one location's state and active runs.
// Upstream: apps/p4/plugins/mcp/file-servers.ts:72-76.
type PlaceView struct {
	Location harness.Location
	State    PlaceState
	Runs     []*FileServerRun
}

// FileServersHarness is the subset of the session's open harness used by FileServers.
type FileServersHarness interface {
	Location(ctx context.Context, conversation harness.ConversationKey) (*harness.Location, error)
	Env(ctx context.Context, location harness.Location) (env.ExecutionEnv, error)
}

const (
	connectWaitMs    = 1_000 * time.Millisecond
	machineFileAlias = "~/.pig-roam/mcp.json"
	maxFileBytes     = 256 * 1024
)

var refusingStarter = MachineProcessStarterFunc(func(_ context.Context, _ env.ExecutionEnv, _ MachineProgram) (pigmcp.McpPipe, error) {
	return nil, errors.New("mcp: no program starts while the machine part is not here")
})

// FileServers manages `mcp.json` stdio server runs per conversation location on a session worker.
// Upstream: apps/p4/plugins/mcp/file-servers.ts:90-266.
type FileServers struct {
	mu            sync.Mutex
	harness       FileServersHarness
	starter       func() MachineProcessStarter
	hasSwitches   bool
	switches      McpFilesSwitches
	places        map[string]*filePlace
	placeOrder    []string
	closing       map[string]chan struct{}
	toolsChanged  map[int]func()
	statusChanged map[int]func()
	nextLisID     int

	synced    bool
	syncedCh  chan struct{}
	wanted    bool
	wantedCh  chan struct{}
	ownCtx    context.Context
	ownCancel context.CancelFunc
	closed    bool
	known     bool
	onError   func(label string, err error)
}

// NewFileServers constructs a FileServers coordinator.
func NewFileServers(onError ...func(label string, err error)) *FileServers {
	ownCtx, ownCancel := context.WithCancel(context.Background())
	errFn := func(string, error) {}
	if len(onError) > 0 && onError[0] != nil {
		errFn = onError[0]
	}
	return &FileServers{
		starter:       func() MachineProcessStarter { return refusingStarter },
		places:        make(map[string]*filePlace),
		closing:       make(map[string]chan struct{}),
		toolsChanged:  make(map[int]func()),
		statusChanged: make(map[int]func()),
		syncedCh:      make(chan struct{}),
		wantedCh:      make(chan struct{}),
		ownCtx:        ownCtx,
		ownCancel:     ownCancel,
		onError:       errFn,
	}
}

// Attach sets the current open harness (or nil when closed/detached).
// Upstream: apps/p4/plugins/mcp/file-servers.ts:109.
func (f *FileServers) Attach(h FileServersHarness) {
	f.mu.Lock()
	f.harness = h
	f.mu.Unlock()
}

// Harness returns the current attached harness, or nil.
func (f *FileServers) Harness() FileServersHarness {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.harness
}

// AttachStarter sets the machine process starter provider (nil reverts to refusing).
// Upstream: apps/p4/plugins/mcp/file-servers.ts:114.
func (f *FileServers) AttachStarter(starter func() MachineProcessStarter) {
	f.mu.Lock()
	if starter == nil {
		f.starter = func() MachineProcessStarter { return refusingStarter }
	} else {
		f.starter = starter
	}
	f.mu.Unlock()
}

// Want updates the active McpFilesSwitches (nil means no McpFilesKind held -> none run).
// Upstream: apps/p4/plugins/mcp/file-servers.ts:119.
func (f *FileServers) Want(switches *McpFilesSwitches) {
	f.mu.Lock()
	same := false
	if switches == nil && !f.hasSwitches {
		same = true
	} else if switches != nil && f.hasSwitches &&
		switches.MachineFile == f.switches.MachineFile &&
		switches.ProjectFile == f.switches.ProjectFile {
		same = true
	}
	if switches == nil {
		f.hasSwitches = false
		f.switches = McpFilesSwitches{}
	} else {
		f.hasSwitches = true
		f.switches = *switches
	}
	if !f.wanted {
		f.wanted = true
		close(f.wantedCh)
	}
	var places []*filePlace
	if !same {
		places = make([]*filePlace, 0, len(f.placeOrder))
		for _, k := range f.placeOrder {
			if p := f.places[k]; p != nil {
				places = append(places, p)
			}
		}
	}
	f.mu.Unlock()

	for _, p := range places {
		p.refresh()
	}
}

// Switches returns the current switches (or nil if none are held).
func (f *FileServers) Switches() *McpFilesSwitches {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.hasSwitches {
		return nil
	}
	cp := f.switches
	return &cp
}

// Refresh forces every active place to re-read and reconcile.
// Upstream: apps/p4/plugins/mcp/file-servers.ts:128.
func (f *FileServers) Refresh() {
	f.mu.Lock()
	places := make([]*filePlace, 0, len(f.placeOrder))
	for _, k := range f.placeOrder {
		if p := f.places[k]; p != nil {
			places = append(places, p)
		}
	}
	f.mu.Unlock()
	for _, p := range places {
		p.refresh()
	}
}

// Sync reconciles active places against locations.
// Upstream: apps/p4/plugins/mcp/file-servers.ts:133.
func (f *FileServers) Sync(locations map[harness.ConversationKey]harness.Location) {
	wanted := make(map[string]harness.Location)
	wantedOrder := make([]string, 0, len(locations))
	for _, loc := range locations {
		k := locationKey(loc)
		if _, exists := wanted[k]; !exists {
			wanted[k] = loc
			wantedOrder = append(wantedOrder, k)
		}
	}

	f.mu.Lock()
	var toClose []*filePlace
	var toCloseKeys []string
	keptOrder := make([]string, 0, len(f.placeOrder))
	for _, k := range f.placeOrder {
		p := f.places[k]
		if _, ok := wanted[k]; ok {
			keptOrder = append(keptOrder, k)
			continue
		}
		delete(f.places, k)
		if p != nil {
			toClose = append(toClose, p)
			toCloseKeys = append(toCloseKeys, k)
		}
	}
	f.placeOrder = keptOrder

	for i, p := range toClose {
		f.closePlaceLaterLocked(toCloseKeys[i], p)
	}

	var toOpen []*filePlace
	if !f.closed {
		for _, k := range wantedOrder {
			if _, exists := f.places[k]; !exists {
				p := f.openPlaceLocked(k, wanted[k])
				toOpen = append(toOpen, p)
			}
		}
	}
	f.known = true
	if !f.synced {
		f.synced = true
		close(f.syncedCh)
	}
	f.mu.Unlock()

	for _, p := range toOpen {
		p.refresh()
	}
	f.tellStatus()
}

// Known reports whether Sync has been called at least once.
func (f *FileServers) Known() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.known
}

// Ready waits until Sync and Want have both run once, every place finished its
// first reconcile, and each server's first attempt settled or connectWaitMs elapsed.
// Upstream: apps/p4/plugins/mcp/file-servers.ts:161-176.
func (f *FileServers) Ready(ctx context.Context) error {
	select {
	case <-f.syncedCh:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-f.wantedCh:
	case <-ctx.Done():
		return ctx.Err()
	}

	f.mu.Lock()
	places := make([]*filePlace, 0, len(f.placeOrder))
	for _, k := range f.placeOrder {
		if p := f.places[k]; p != nil {
			places = append(places, p)
		}
	}
	f.mu.Unlock()

	for _, p := range places {
		select {
		case <-p.reconciledCh:
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	boundedCtx, cancel := context.WithTimeout(ctx, connectWaitMs)
	defer cancel()

	for _, p := range places {
		for _, run := range p.runsList() {
			if err := run.Settled(boundedCtx); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return nil
			}
		}
	}
	return nil
}

// Runs returns all currently active FileServerRuns with their locations.
// Upstream: apps/p4/plugins/mcp/file-servers.ts:179.
func (f *FileServers) Runs() []PlacedRun {
	f.mu.Lock()
	places := make([]*filePlace, 0, len(f.placeOrder))
	for _, k := range f.placeOrder {
		if p := f.places[k]; p != nil {
			places = append(places, p)
		}
	}
	f.mu.Unlock()

	var out []PlacedRun
	for _, p := range places {
		for _, run := range p.runsList() {
			out = append(out, PlacedRun{Location: p.location, Run: run})
		}
	}
	return out
}

// RunsAt returns the FileServerRuns active at location.
// Upstream: apps/p4/plugins/mcp/file-servers.ts:186.
func (f *FileServers) RunsAt(location harness.Location) []*FileServerRun {
	f.mu.Lock()
	p := f.places[locationKey(location)]
	f.mu.Unlock()
	if p == nil {
		return nil
	}
	return p.runsList()
}

// Places snapshots all open places.
// Upstream: apps/p4/plugins/mcp/file-servers.ts:191.
func (f *FileServers) Places() []PlaceView {
	f.mu.Lock()
	places := make([]*filePlace, 0, len(f.placeOrder))
	for _, k := range f.placeOrder {
		if p := f.places[k]; p != nil {
			places = append(places, p)
		}
	}
	f.mu.Unlock()

	out := make([]PlaceView, 0, len(places))
	for _, p := range places {
		out = append(out, p.view())
	}
	return out
}

// OnTools registers a listener called whenever file servers' tools change.
func (f *FileServers) OnTools(changed func()) func() {
	f.mu.Lock()
	id := f.nextLisID
	f.nextLisID++
	f.toolsChanged[id] = changed
	f.mu.Unlock()
	return func() {
		f.mu.Lock()
		delete(f.toolsChanged, id)
		f.mu.Unlock()
	}
}

// OnStatus registers a listener called whenever places' status or servers' status changes.
func (f *FileServers) OnStatus(changed func()) func() {
	f.mu.Lock()
	id := f.nextLisID
	f.nextLisID++
	f.statusChanged[id] = changed
	f.mu.Unlock()
	return func() {
		f.mu.Lock()
		delete(f.statusChanged, id)
		f.mu.Unlock()
	}
}

// Listening returns the total active tool + status listener count.
func (f *FileServers) Listening() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.toolsChanged) + len(f.statusChanged)
}

// Close closes every open place, stops all programs and watchers, and waits for completion.
// Upstream: apps/p4/plugins/mcp/file-servers.ts:222-228.
func (f *FileServers) Close() {
	f.mu.Lock()
	f.closed = true
	f.harness = nil
	f.mu.Unlock()

	f.Sync(map[harness.ConversationKey]harness.Location{})

	for {
		f.mu.Lock()
		var chans []chan struct{}
		for _, ch := range f.closing {
			chans = append(chans, ch)
		}
		f.mu.Unlock()
		if len(chans) == 0 {
			break
		}
		for _, ch := range chans {
			<-ch
		}
	}
	f.ownCancel()
}

func (f *FileServers) openPlaceLocked(key string, location harness.Location) *filePlace {
	after := f.closing[key]
	p := newFilePlace(location, after, f)
	f.places[key] = p
	f.placeOrder = append(f.placeOrder, key)
	return p
}

func (f *FileServers) closePlaceLaterLocked(key string, p *filePlace) {
	done := make(chan struct{})
	f.closing[key] = done
	go func() {
		defer close(done)
		p.close()
		f.mu.Lock()
		if f.closing[key] == done {
			delete(f.closing, key)
		}
		f.mu.Unlock()
		f.tellStatus()
	}()
}

func (f *FileServers) tellTools() {
	f.tellListeners(&f.toolsChanged)
}

func (f *FileServers) tellStatus() {
	f.tellListeners(&f.statusChanged)
}

func (f *FileServers) tellListeners(m *map[int]func()) {
	f.mu.Lock()
	list := make([]func(), 0, len(*m))
	for _, fn := range *m {
		list = append(list, fn)
	}
	f.mu.Unlock()
	for _, fn := range list {
		fn()
	}
}

func locationKey(loc harness.Location) string {
	return string(loc.Machine) + "\n" + string(loc.Folder)
}

type placeBinding struct {
	env         env.ExecutionEnv
	machinePath string
	projectPath string
	watcher     env.FileWatcher
	failed      bool
}

type parsedFileResult[C any] struct {
	read   *FileRead
	config *C
}

type filePlace struct {
	location     harness.Location
	after        chan struct{}
	servers      *FileServers
	scopeCtx     context.Context
	scopeCancel  context.CancelFunc
	reconciledCh chan struct{}
	reconcile1   sync.Once

	mu          sync.Mutex
	runs        map[string]*FileServerRun
	runOrder    []string
	binding     *placeBinding
	readMachine *parsedFileResult[FileConfig]
	readProject *parsedFileResult[ProjectConfig]
	state       PlaceState
	reconciling bool
	again       bool
	rewatch     bool
	closed      bool
	reconcileWg sync.WaitGroup
}

func newFilePlace(location harness.Location, after chan struct{}, servers *FileServers) *filePlace {
	scopeCtx, scopeCancel := context.WithCancel(servers.ownCtx)
	return &filePlace{
		location:     location,
		after:        after,
		servers:      servers,
		scopeCtx:     scopeCtx,
		scopeCancel:  scopeCancel,
		reconciledCh: make(chan struct{}),
		runs:         make(map[string]*FileServerRun),
		state:        PlaceState{Kind: "reading"},
	}
}

func (p *filePlace) runsList() []*FileServerRun {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]*FileServerRun, 0, len(p.runOrder))
	for _, name := range p.runOrder {
		if r := p.runs[name]; r != nil {
			out = append(out, r)
		}
	}
	return out
}

func (p *filePlace) view() PlaceView {
	p.mu.Lock()
	state := p.state
	runs := make([]*FileServerRun, 0, len(p.runOrder))
	for _, name := range p.runOrder {
		if r := p.runs[name]; r != nil {
			runs = append(runs, r)
		}
	}
	p.mu.Unlock()
	return PlaceView{
		Location: p.location,
		State:    state,
		Runs:     runs,
	}
}

func (p *filePlace) refresh() {
	p.mu.Lock()
	p.readMachine = nil
	p.readProject = nil
	p.rewatch = true
	p.scheduleLocked()
	p.mu.Unlock()
}

func (p *filePlace) filesChanged(b *placeBinding, change env.FileChange) {
	p.mu.Lock()
	if p.binding != b {
		p.mu.Unlock()
		return
	}
	if _, failed := change.(env.FileChangeFailed); failed {
		b.failed = true
	}
	p.readMachine = nil
	p.readProject = nil
	p.scheduleLocked()
	p.mu.Unlock()
}

func (p *filePlace) scheduleLocked() {
	if p.closed {
		return
	}
	if p.reconciling {
		p.again = true
		return
	}
	p.reconciling = true
	p.reconcileWg.Add(1)
	go func() {
		defer p.reconcileWg.Done()
		for {
			if err := p.reconcile(); err != nil {
				p.mu.Lock()
				closed := p.closed
				p.mu.Unlock()
				if !closed && p.servers.onError != nil {
					p.servers.onError("mcp: the mcp.json servers could not reconcile", err)
				}
			}
			p.mu.Lock()
			p.reconcile1.Do(func() { close(p.reconciledCh) })
			if !p.again || p.closed {
				p.reconciling = false
				p.again = false
				p.mu.Unlock()
				return
			}
			p.again = false
			p.mu.Unlock()
		}
	}()
}

func (p *filePlace) close() {
	p.mu.Lock()
	p.closed = true
	p.again = false
	curState := p.state
	p.mu.Unlock()

	p.scopeCancel()
	p.reconcileWg.Wait()
	p.idle(curState)
	p.mu.Lock()
	p.reconcile1.Do(func() { close(p.reconciledCh) })
	p.mu.Unlock()
}

func (p *filePlace) reconcile() error {
	if p.after != nil {
		select {
		case <-p.after:
		case <-p.scopeCtx.Done():
			return nil
		}
	}
	switches := p.servers.Switches()
	if switches == nil {
		p.idle(PlaceState{Kind: "off"})
		return nil
	}
	h := p.servers.Harness()
	var execEnv env.ExecutionEnv
	var err error
	if h != nil {
		execEnv, err = h.Env(p.scopeCtx, p.location)
		if err != nil {
			execEnv = nil
		}
	}
	p.mu.Lock()
	closed := p.closed
	p.mu.Unlock()
	if closed {
		return nil
	}
	if execEnv == nil {
		p.idle(PlaceState{Kind: "noMachine"})
		return nil
	}

	b := p.bound(execEnv)
	p.mu.Lock()
	closed = p.closed
	rm := p.readMachine
	rp := p.readProject
	p.mu.Unlock()
	if closed {
		return nil
	}

	if rm == nil || rp == nil {
		var m parsedFileResult[FileConfig]
		if switches.MachineFile {
			m = readMachineFile(p.scopeCtx, b.env, b.machinePath)
		} else {
			m = notReadFile[FileConfig](p.scopeCtx, b.env, FileSourceMachine, b.machinePath)
		}
		var machineServers []FileServer
		if m.config != nil {
			machineServers = m.config.Servers
		}
		var proj parsedFileResult[ProjectConfig]
		if switches.ProjectFile {
			proj = readProjectFile(p.scopeCtx, b.env, b.projectPath, machineServers)
		} else {
			proj = notReadFile[ProjectConfig](p.scopeCtx, b.env, FileSourceProject, b.projectPath)
		}
		p.mu.Lock()
		p.readMachine = &m
		p.readProject = &proj
		rm = &m
		rp = &proj
		p.mu.Unlock()
	}

	p.mu.Lock()
	closed = p.closed
	p.mu.Unlock()
	if closed {
		return nil
	}

	locCfg := LocationConfigOf(rm.config, rp.config)
	byName := make(map[string]FileServer, len(locCfg.Servers))
	for _, srv := range locCfg.Servers {
		byName[srv.Name] = srv
	}

	p.mu.Lock()
	var stopping []*FileServerRun
	keptOrder := make([]string, 0, len(p.runOrder))
	for _, name := range p.runOrder {
		run := p.runs[name]
		srv, wanted := byName[name]
		if !wanted || !SameServer(srv, run.Server) {
			delete(p.runs, name)
			stopping = append(stopping, run)
			continue
		}
		keptOrder = append(keptOrder, name)
	}
	p.runOrder = keptOrder
	p.mu.Unlock()

	var wg sync.WaitGroup
	for _, run := range stopping {
		wg.Add(1)
		go func(r *FileServerRun) {
			defer wg.Done()
			r.Stop()
		}(run)
	}
	wg.Wait()

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	var toStart []*FileServerRun
	for _, srv := range locCfg.Servers {
		if _, exists := p.runs[srv.Name]; exists {
			continue
		}
		run := NewFileServerRun(
			srv,
			p.location,
			FileServerSources{
				Harness: p.servers.Harness,
				Starter: func() MachineProcessStarter {
					p.servers.mu.Lock()
					st := p.servers.starter
					p.servers.mu.Unlock()
					return st()
				},
			},
			FileServerEvents{
				Tools:  p.servers.tellTools,
				Status: p.servers.tellStatus,
			},
		)
		p.runs[srv.Name] = run
		p.runOrder = append(p.runOrder, srv.Name)
		toStart = append(toStart, run)
	}
	files := make([]FileRead, 0, 2)
	if rm.read != nil {
		files = append(files, *rm.read)
	}
	if rp.read != nil {
		files = append(files, *rp.read)
	}
	p.state = PlaceState{Kind: "read", Files: files}
	p.mu.Unlock()

	for _, run := range toStart {
		run.Start(p.scopeCtx)
	}
	p.servers.tellStatus()
	return nil
}

func (p *filePlace) bound(execEnv env.ExecutionEnv) *placeBinding {
	p.mu.Lock()
	old := p.binding
	rewatch := p.rewatch
	if old != nil && old.env.Id() == execEnv.Id() && !(old.failed && rewatch) {
		p.mu.Unlock()
		return old
	}
	p.rewatch = false
	p.mu.Unlock()

	p.unbind()

	machinePath, err := execEnv.AbsolutePath(p.scopeCtx, machineFileAlias)
	if err != nil || machinePath == "" {
		machinePath = machineFileAlias
	}
	projectPath, err := execEnv.JoinPath(p.scopeCtx, []string{string(p.location.Folder), ".pi", "mcp.json"})
	if err != nil {
		projectPath = ""
	}
	b := &placeBinding{
		env:         execEnv,
		machinePath: machinePath,
		projectPath: projectPath,
	}
	p.mu.Lock()
	p.binding = b
	p.readMachine = nil
	p.readProject = nil
	p.mu.Unlock()

	var targets []env.WatchTarget
	if b.machinePath != "" {
		targets = append(targets, env.WatchTarget{Path: b.machinePath})
	}
	if b.projectPath != "" {
		targets = append(targets, env.WatchTarget{Path: b.projectPath})
	}
	watcher, err := execEnv.Watch(p.scopeCtx, targets, func(change env.FileChange) {
		p.filesChanged(b, change)
	})
	if err != nil {
		b.failed = true
		return b
	}
	p.mu.Lock()
	if p.binding != b {
		p.mu.Unlock()
		_ = watcher.Stop(context.Background())
		return b
	}
	b.watcher = watcher
	p.mu.Unlock()
	return b
}

func (p *filePlace) unbind() {
	p.mu.Lock()
	b := p.binding
	p.binding = nil
	p.readMachine = nil
	p.readProject = nil
	p.mu.Unlock()
	if b != nil && b.watcher != nil {
		_ = b.watcher.Stop(context.Background())
	}
}

func (p *filePlace) idle(nextState PlaceState) {
	p.mu.Lock()
	runs := make([]*FileServerRun, 0, len(p.runOrder))
	for _, name := range p.runOrder {
		if r := p.runs[name]; r != nil {
			runs = append(runs, r)
		}
	}
	clear(p.runs)
	p.runOrder = nil
	p.mu.Unlock()

	var wg sync.WaitGroup
	for _, r := range runs {
		wg.Add(1)
		go func(run *FileServerRun) {
			defer wg.Done()
			run.Stop()
		}(r)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		p.unbind()
	}()
	wg.Wait()

	p.mu.Lock()
	p.state = nextState
	p.mu.Unlock()
	p.servers.tellStatus()
}

func notReadFile[C any](ctx context.Context, execEnv env.ExecutionEnv, source FileSource, path string) parsedFileResult[C] {
	if path == "" {
		return parsedFileResult[C]{}
	}
	info, err := execEnv.FileInfo(ctx, path)
	if err != nil || info.Kind == env.FileKindDirectory {
		return parsedFileResult[C]{}
	}
	return parsedFileResult[C]{
		read: &FileRead{
			Source:   source,
			Path:     path,
			Found:    true,
			Off:      true,
			Problems: []FileProblem{},
		},
	}
}

func readMachineFile(ctx context.Context, execEnv env.ExecutionEnv, path string) parsedFileResult[FileConfig] {
	text, found, reason := readBoundedFileText(ctx, execEnv, path)
	if reason != "" || !found {
		return unreadFileResult[FileConfig](FileSourceMachine, path, found, reason)
	}
	cfg := ParseMachineFile(text)
	return parsedFileResult[FileConfig]{
		read: &FileRead{
			Source:   FileSourceMachine,
			Path:     path,
			Found:    true,
			Off:      false,
			Problems: cfg.Problems,
		},
		config: &cfg,
	}
}

func readProjectFile(ctx context.Context, execEnv env.ExecutionEnv, path string, machine []FileServer) parsedFileResult[ProjectConfig] {
	text, found, reason := readBoundedFileText(ctx, execEnv, path)
	if reason != "" || !found {
		return unreadFileResult[ProjectConfig](FileSourceProject, path, found, reason)
	}
	cfg := ParseProjectFile(text, machine)
	return parsedFileResult[ProjectConfig]{
		read: &FileRead{
			Source:   FileSourceProject,
			Path:     path,
			Found:    true,
			Off:      false,
			Problems: cfg.Problems,
		},
		config: &cfg,
	}
}

func unreadFileResult[C any](source FileSource, path string, found bool, reason string) parsedFileResult[C] {
	problems := []FileProblem{}
	if reason != "" {
		problems = append(problems, FileProblem{Reason: reason})
	}
	return parsedFileResult[C]{
		read: &FileRead{
			Source:   source,
			Path:     path,
			Found:    found,
			Off:      false,
			Problems: problems,
		},
	}
}

func readBoundedFileText(ctx context.Context, execEnv env.ExecutionEnv, path string) (text string, found bool, reason string) {
	info, err := execEnv.FileInfo(ctx, path)
	if err != nil {
		if isNotFoundFileError(err) {
			return "", false, ""
		}
		return "", true, err.Error()
	}
	if info.Kind == env.FileKindDirectory {
		return "", true, "a folder, not a file"
	}
	if info.Size > maxFileBytes {
		return "", true, fmt.Sprintf("larger than %d KiB", maxFileBytes/1024)
	}
	content, err := execEnv.ReadTextFile(ctx, path)
	if err != nil {
		if isNotFoundFileError(err) {
			return "", false, ""
		}
		return "", true, err.Error()
	}
	return content, true, ""
}

func isNotFoundFileError(err error) bool {
	var fe *env.FileError
	if errors.As(err, &fe) {
		return fe.Code == env.FileErrorNotFound
	}
	return false
}
