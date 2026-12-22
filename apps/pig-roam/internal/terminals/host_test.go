package terminals

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness/environments"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/sessions"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/durable"
)

// --- Synthetic in-memory machine & world test fixture ---

type fakeKeptProcess struct {
	mu      sync.Mutex
	id      string
	tag     any
	scope   string
	started base.EpochMs
	exit    *int
	cols    int
	rows    int
	buf     []byte
	onData  func([]byte, int)
	exited  chan TerminalExit
	fg      *ForegroundJob
	written []string
}

type fakeKeptRemote struct {
	proc   *fakeKeptProcess
	exited chan TerminalExit
	once   sync.Once
}

func (r *fakeKeptRemote) KeptID() string { return r.proc.id }
func (r *fakeKeptRemote) Write(data []byte) {
	r.proc.mu.Lock()
	r.proc.written = append(r.proc.written, string(data))
	r.proc.mu.Unlock()
}
func (r *fakeKeptRemote) Resize(cols, rows int) {
	r.proc.mu.Lock()
	r.proc.cols = cols
	r.proc.rows = rows
	r.proc.mu.Unlock()
}
func (r *fakeKeptRemote) Detach() {
	r.proc.mu.Lock()
	r.proc.onData = nil
	r.proc.mu.Unlock()
}
func (r *fakeKeptRemote) Foreground(_ context.Context) (*ForegroundJob, error) {
	r.proc.mu.Lock()
	defer r.proc.mu.Unlock()
	return r.proc.fg, nil
}
func (r *fakeKeptRemote) Exited() <-chan TerminalExit { return r.exited }

type fakeKeptDaemon struct {
	mu      sync.Mutex
	seq     int
	procs   map[string]*fakeKeptProcess
	offline bool
}

func newFakeKeptDaemon() *fakeKeptDaemon {
	return &fakeKeptDaemon{procs: make(map[string]*fakeKeptProcess)}
}

func (d *fakeKeptDaemon) emitOutput(id string, chunk []byte) {
	d.mu.Lock()
	p := d.procs[id]
	d.mu.Unlock()
	if p == nil {
		return
	}
	p.mu.Lock()
	off := len(p.buf)
	p.buf = append(p.buf, chunk...)
	cb := p.onData
	p.mu.Unlock()
	if cb != nil {
		cb(chunk, off)
	}
}

func (d *fakeKeptDaemon) endProc(id string, code int) {
	d.mu.Lock()
	p := d.procs[id]
	d.mu.Unlock()
	if p == nil {
		return
	}
	p.mu.Lock()
	p.exit = &code
	ch := p.exited
	p.mu.Unlock()
	if ch != nil {
		select {
		case ch <- TerminalExit{ExitCode: &code}:
		default:
		}
	}
}

func (d *fakeKeptDaemon) Open(_ context.Context, req KeptOpenRequest) (RemoteTerminal, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.offline {
		return nil, &RemoteError{Code: "ECONNREFUSED", Message: "offline"}
	}
	d.seq++
	id := "kept-" + string(rune('0'+d.seq))
	if d.seq >= 10 {
		id = "kept-" + string(rune('a'+d.seq-10))
	}
	ex := make(chan TerminalExit, 1)
	p := &fakeKeptProcess{
		id:      id,
		tag:     req.Tag,
		scope:   req.Scope,
		started: 1000,
		cols:    req.Cols,
		rows:    req.Rows,
		onData:  req.OnData,
		exited:  ex,
	}
	d.procs[id] = p
	return &fakeKeptRemote{proc: p, exited: ex}, nil
}

func (d *fakeKeptDaemon) Attach(_ context.Context, req KeptAttachRequest) (KeptAttachResult, error) {
	d.mu.Lock()
	if d.offline {
		d.mu.Unlock()
		return KeptAttachResult{}, &RemoteError{Code: "ECONNREFUSED", Message: "offline"}
	}
	p := d.procs[req.ID]
	d.mu.Unlock()
	if p == nil {
		return KeptAttachResult{}, &RemoteError{Code: "ENOENT", Message: "not found"}
	}
	p.mu.Lock()
	from := req.From
	if from > len(p.buf) {
		from = len(p.buf)
	}
	replay := append([]byte(nil), p.buf[from:]...)
	end := len(p.buf)
	cols, rows := p.cols, p.rows
	exit := p.exit
	ex := make(chan TerminalExit, 1)
	if exit != nil {
		ex <- TerminalExit{ExitCode: exit}
	} else {
		p.exited = ex
		p.onData = req.OnData
	}
	p.mu.Unlock()
	if len(replay) > 0 && req.OnData != nil {
		req.OnData(replay, from)
	}
	return KeptAttachResult{
		Remote: &fakeKeptRemote{proc: p, exited: ex},
		From:   from,
		End:    end,
		Cols:   cols,
		Rows:   rows,
	}, nil
}

func (d *fakeKeptDaemon) List(_ context.Context, scope string) ([]KeptTerminalInfo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []KeptTerminalInfo
	for _, p := range d.procs {
		if p.scope != scope {
			continue
		}
		p.mu.Lock()
		out = append(out, KeptTerminalInfo{
			ID:        p.id,
			Tag:       p.tag,
			StartedAt: p.started,
			ExitCode:  p.exit,
		})
		p.mu.Unlock()
	}
	return out, nil
}

func (d *fakeKeptDaemon) Close(_ context.Context, _ string, id string) error {
	d.mu.Lock()
	p, ok := d.procs[id]
	delete(d.procs, id)
	d.mu.Unlock()
	if !ok {
		return &RemoteError{Code: "ENOENT", Message: "not found"}
	}
	p.mu.Lock()
	ch := p.exited
	p.mu.Unlock()
	if ch != nil {
		select {
		case ch <- TerminalExit{}:
		default:
		}
	}
	return nil
}

type fakeReach struct {
	mu        sync.Mutex
	endpoints map[harness.MachineId]*MachineEndpoint
}

func (r *fakeReach) Reach(_ context.Context, _ base.SessionId, machine harness.MachineId) (*MachineEndpoint, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ep := r.endpoints[machine]
	if ep == nil {
		return nil, errors.New("unreachable")
	}
	return ep, nil
}

type fakeLocations struct {
	locs SessionLocations
}

func (f fakeLocations) SessionLocations(_ context.Context, _ base.SessionId, _ data.Principal) (SessionLocations, error) {
	return f.locs, nil
}

type fakeWatcher struct {
	mu   sync.Mutex
	gone map[base.SessionId]bool
	chs  map[base.SessionId]chan struct{}
}

func newFakeWatcher() *fakeWatcher {
	return &fakeWatcher{
		gone: make(map[base.SessionId]bool),
		chs:  make(map[base.SessionId]chan struct{}),
	}
}

func (w *fakeWatcher) markGone(s base.SessionId) {
	w.mu.Lock()
	w.gone[s] = true
	ch := w.chs[s]
	delete(w.chs, s)
	w.mu.Unlock()
	if ch != nil {
		close(ch)
	}
}

func (w *fakeWatcher) IsGone(_ context.Context, s base.SessionId) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.gone[s], nil
}

func (w *fakeWatcher) WatchGone(_ context.Context, s base.SessionId) <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	ch := make(chan struct{})
	if w.gone[s] {
		close(ch)
		return ch
	}
	w.chs[s] = ch
	return ch
}

type fakeTokenIssuer struct {
	lastSignIn base.SignInId
	lastPath   string
}

func (f *fakeTokenIssuer) URLToken(_ context.Context, signIn base.SignInId, p string) (string, error) {
	f.lastSignIn = signIn
	f.lastPath = p
	return p + "?tok=1", nil
}

func setupWorldWithMachine(t *testing.T) (*things.World, base.SessionId, harness.MachineId, base.PersonId) {
	t.Helper()
	w, err := things.OpenWorld(filepath.Join(t.TempDir(), "world.sqlite"))
	if err != nil {
		t.Fatalf("OpenWorld: %v", err)
	}
	t.Cleanup(func() { _ = w.Close() })

	if err := environments.RegisterServer(w); err != nil {
		t.Fatalf("RegisterServer: %v", err)
	}
	w.RegisterWorkspaceKind(sessions.SessionWorkspace)

	ownerID := w.MachineOwner()
	ownerCaller := things.PersonCaller(ownerID)
	pi := w.Pi()
	sessID, err := w.MakeWorkspace(ownerCaller, pi, sessions.SessionWorkspace.Name, "Deploy fix", nil, things.Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace: %v", err)
	}
	machID, err := w.MakeThing(things.ServerCaller(), sessID, environments.ThisDevice.Name, "This device", nil, things.Without{}, true)
	if err != nil {
		t.Fatalf("MakeThing machine: %v", err)
	}
	return w, base.SessionId(sessID), harness.MachineId(machID), base.PersonId(ownerID)
}

type terminalsEnv struct {
	store   *StoreClient
	daemon  *fakeKeptDaemon
	reach   *fakeReach
	watcher *fakeWatcher
	host    *TerminalHost
	world   *things.World
	session base.SessionId
	machine harness.MachineId
	owner   base.PersonId
}

func newTerminalsEnv(t *testing.T) *terminalsEnv {
	t.Helper()
	ctx := context.Background()
	sc, storeCleanup := openTestStore(t, func() base.EpochMs { return 1000 })

	world, session, machine, owner := setupWorldWithMachine(t)

	daemon := newFakeKeptDaemon()
	reach := &fakeReach{
		endpoints: map[harness.MachineId]*MachineEndpoint{
			machine: {Home: "/home/owner", Terminals: daemon},
		},
	}
	watcher := newFakeWatcher()
	h := NewTerminalHost(HostOptions{
		PiID:    "pi-1",
		Store:   sc,
		Reach:   reach,
		Watcher: watcher,
	})
	if err := h.Start(ctx); err != nil {
		storeCleanup()
		t.Fatalf("host.Start: %v", err)
	}
	t.Cleanup(func() {
		h.Stop()
		storeCleanup()
	})
	return &terminalsEnv{
		store:   sc,
		daemon:  daemon,
		reach:   reach,
		watcher: watcher,
		host:    h,
		world:   world,
		session: session,
		machine: machine,
		owner:   owner,
	}
}

// Mirrors test/host.test.ts.
func TestTerminalHost(t *testing.T) {
	ctx := context.Background()

	t.Run("opens kept terminal, restarts host preserving program, marks ended and archived", func(t *testing.T) {
		env := newTerminalsEnv(t)
		loc := harness.Location{Machine: env.machine, Folder: "/work"}
		opened, err := env.host.Open(Opening{
			Session:  env.session,
			Location: loc,
			Name:     "dev",
			Opener:   things.PersonCaller(string(env.owner)),
			Cols:     80,
			Rows:     24,
			Scheme:   ColorSchemeDark,
		})
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		termID := opened.Row().Terminal
		keptID := opened.Row().Kept
		if keptID == "" || opened.Row().Number != 1 {
			t.Fatalf("unexpected row: %+v", opened.Row())
		}
		env.daemon.emitOutput(keptID, []byte("hello-host\r\n"))

		// Simulate server/plugin restart with a fresh TerminalHost over the same Store + KeptDaemon.
		env.host.Stop()
		restarted := NewTerminalHost(HostOptions{
			PiID:    "pi-1",
			Store:   env.store,
			Reach:   env.reach,
			Watcher: env.watcher,
		})
		if err := restarted.Start(ctx); err != nil {
			t.Fatalf("restarted.Start: %v", err)
		}
		defer restarted.Stop()

		// Wait briefly for background reattach to replay output.
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if r := restarted.Find(env.session, termID); r != nil && r.Reachable() {
				if CaptureScreen(r.VT(), 0) == "hello-host" {
					break
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		r := restarted.Find(env.session, termID)
		if r == nil || CaptureScreen(r.VT(), 0) != "hello-host" {
			t.Fatalf("reattach did not restore screen: %v", r)
		}

		// Archive session -> kills kept terminal and clears rows.
		env.watcher.markGone(env.session)
		deadline = time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			list, _ := env.daemon.List(ctx, restarted.Scope())
			rows, _, _ := env.store.StoredOfSession(ctx, env.session, 10, "")
			if len(list) == 0 && len(rows) == 0 {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("expected archived session to kill kept terminal and delete rows")
	})

	t.Run("marks gone kept terminal as ended with nil exit code on restart", func(t *testing.T) {
		env := newTerminalsEnv(t)
		loc := harness.Location{Machine: env.machine, Folder: "/work"}
		opened, err := env.host.Open(Opening{
			Session: env.session, Location: loc, Opener: things.PersonCaller(string(env.owner)), Cols: 80, Rows: 24,
		})
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		keptID := opened.Row().Kept
		env.host.Stop()
		_ = env.daemon.Close(ctx, "pi.terminals.kept:pi-1", keptID)

		restarted := NewTerminalHost(HostOptions{PiID: "pi-1", Store: env.store, Reach: env.reach})
		if err := restarted.Start(ctx); err != nil {
			t.Fatalf("Start: %v", err)
		}
		defer restarted.Stop()

		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			rows, _, _ := env.store.StoredOfSession(ctx, env.session, 10, "")
			if len(rows) == 1 && rows[0].Run.Kind == "ended" && rows[0].Run.ExitCode == nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("expected ended row with nil exit code")
	})
}

func isChordCode(err error, code data.ChordErrorCode) bool {
	_, ok := data.IsChordErrorCode(err, code)
	return ok
}

// Mirrors test/terminals-object.test.ts and attach.ts.
func TestTerminalsObjectAndAttach(t *testing.T) {
	ctx := context.Background()
	env := newTerminalsEnv(t)

	outsider := base.PersonPrincipal("outsider", "Mia", "s-out")
	if _, err := NewTerminalsService(env.session, outsider, env.world, env.host.Published(), nil, nil, env.store); !isChordCode(err, data.CodeForbidden) {
		t.Fatalf("expected forbidden for outsider, got %v", err)
	}

	ownerPrin := base.PersonPrincipal(env.owner, "Owner", "signin-1")
	tokens := &fakeTokenIssuer{}
	locs := fakeLocations{locs: SessionLocations{
		Session: &harness.Location{Machine: env.machine, Folder: "/work"},
	}}
	svc, err := NewTerminalsService(env.session, ownerPrin, env.world, env.host.Published(), locs, tokens, env.store)
	if err != nil {
		t.Fatalf("NewTerminalsService: %v", err)
	}

	// Open at conversation location, and open at machine's home when folder omitted.
	t1, err := svc.Open(ctx, TerminalsOpenArgs{Size: TerminalSize{Cols: 80, Rows: 24}})
	if err != nil {
		t.Fatalf("Open 1: %v", err)
	}
	t2, err := svc.Open(ctx, TerminalsOpenArgs{At: &TerminalPlace{Machine: env.machine}, Size: TerminalSize{Cols: 80, Rows: 24}})
	if err != nil {
		t.Fatalf("Open 2: %v", err)
	}
	rows, err := svc.Terminals(ctx)
	if err != nil || len(rows) != 2 || rows[0].Location.Folder != "/work" || rows[1].Location.Folder != "/home/owner" {
		t.Fatalf("rows = %+v err=%v", rows, err)
	}

	// Attach URL token.
	u, err := svc.Attach(ctx, t1)
	if err != nil || tokens.lastSignIn != "signin-1" || u == "" {
		t.Fatalf("Attach = %q err=%v", u, err)
	}

	// AttachConnection checks live host and machine use.
	sock := newFakeSocket()
	viewer := AttachConnection(sock, AttachRequest{Session: string(env.session), Terminal: string(t1), Principal: ownerPrin}, env.host.Published().Value(), env.world)
	if viewer == nil {
		t.Fatal("expected viewer attached")
	}
	viewer.Stop()

	// Missing terminal -> CloseGone.
	missingSock := newFakeSocket()
	if v := AttachConnection(missingSock, AttachRequest{Session: string(env.session), Terminal: "missing", Principal: ownerPrin}, env.host.Published().Value(), env.world); v != nil || missingSock.closed == nil || *missingSock.closed != CloseGone {
		t.Fatalf("expected CloseGone, got %v closed=%v", v, missingSock.closed)
	}

	// Busy foreground blocks non-forced close, force closes it.
	kept1 := env.host.Find(env.session, t1).Row().Kept
	env.daemon.procs[kept1].mu.Lock()
	env.daemon.procs[kept1].fg = &ForegroundJob{PID: 42, Name: "sleep"}
	env.daemon.procs[kept1].mu.Unlock()

	closed, err := svc.Close(ctx, t1, false)
	if err != nil || closed.Kind != "busy" || closed.Program != "sleep" {
		t.Fatalf("busy close = %+v err=%v", closed, err)
	}
	closed, err = svc.Close(ctx, t1, true)
	if err != nil || closed.Kind != "closed" {
		t.Fatalf("forced close = %+v err=%v", closed, err)
	}

	// Rename shows up in list.
	if err := svc.Rename(ctx, t2, "server"); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	rows, _ = svc.Terminals(ctx)
	if len(rows) != 1 || rows[0].Name != "server" {
		t.Fatalf("after rename = %+v", rows)
	}
}

// Mirrors test/tools-object.test.ts and test/tools.test.ts.
func TestTerminalToolsObjectAndWorker(t *testing.T) {
	ctx := context.Background()
	env := newTerminalsEnv(t)

	otherWorker := base.WorkerPrincipal("other")
	if _, err := NewTerminalToolsService(env.session, otherWorker, env.world, env.host.Published(), nil); !isChordCode(err, data.CodeForbidden) {
		t.Fatalf("expected forbidden for other worker, got %v", err)
	}

	workerPrin := base.WorkerPrincipal(env.session)
	loc := harness.Location{Machine: env.machine, Folder: "/work"}
	locs := fakeLocations{locs: SessionLocations{Session: &loc}}
	toolsSvc, err := NewTerminalToolsService(env.session, workerPrin, env.world, env.host.Published(), locs)
	if err != nil {
		t.Fatalf("NewTerminalToolsService: %v", err)
	}

	// Not worked on machine refused.
	if _, err := toolsSvc.Open(ctx, ToolsOpenArgs{Key: "bad", Location: harness.Location{Machine: "elsewhere", Folder: "/w"}}); !isChordCode(err, data.CodeInvalid) {
		t.Fatalf("expected invalid notWorkedOn, got %v", err)
	}

	// Open with command + once-per-key idempotency.
	cmd := "echo ready"
	r1, err := toolsSvc.Open(ctx, ToolsOpenArgs{Key: "open-1", Location: loc, Command: &cmd})
	if err != nil || r1.Window != 1 || !r1.Running {
		t.Fatalf("open-1 = %+v err=%v", r1, err)
	}
	r1Again, err := toolsSvc.Open(ctx, ToolsOpenArgs{Key: "open-1", Location: loc, Command: &cmd})
	if err != nil || r1Again.Terminal != r1.Terminal {
		t.Fatalf("replay open-1 = %+v err=%v", r1Again, err)
	}

	// Send with tmux keys & unknown key refusal.
	w1 := 1
	kept1 := env.host.Find(env.session, r1.Terminal).Row().Kept
	env.daemon.emitOutput(kept1, []byte("once-7\r\n"))
	sr, err := toolsSvc.Send(ctx, ToolsSendArgs{
		Key:    "send-1",
		Target: WindowTarget{Kind: "window", WindowNum: &w1},
		Keys:   []string{"C-c", "Enter"},
	})
	if err != nil || sr.Output == "" {
		t.Fatalf("send-1 = %+v err=%v", sr, err)
	}
	if _, err := toolsSvc.Send(ctx, ToolsSendArgs{
		Key:    "send-bad",
		Target: WindowTarget{Kind: "window", WindowNum: &w1},
		Keys:   []string{"C-\u0001"},
	}); !isChordCode(err, data.CodeInvalid) {
		t.Fatalf("expected unknownKey invalid error, got %v", err)
	}

	// WaitFor match case-insensitive.
	env.daemon.emitOutput(kept1, []byte("LOUD OUTPUT\r\n"))
	rr, err := toolsSvc.Read(ctx, WindowTarget{Kind: "terminal", Terminal: r1.Terminal}, nil, &TerminalWait{
		Until:      "match",
		Pattern:    "^loud",
		IgnoreCase: true,
		TimeoutMs:  1000,
	})
	if err != nil || rr.Waited != WaitedMatch {
		t.Fatalf("read match = %+v err=%v", rr, err)
	}

	// MaxAgentTerminals bound (8).
	for i := 2; i <= MaxAgentTerminals; i++ {
		if _, err := toolsSvc.Open(ctx, ToolsOpenArgs{Key: "open-k-" + string(rune('0'+i)), Location: loc}); err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
	}
	if _, err := toolsSvc.Open(ctx, ToolsOpenArgs{Key: "open-9", Location: loc}); !isChordCode(err, data.CodeInvalid) {
		t.Fatalf("expected tooManyTerminals error, got %v", err)
	}

	// BuildWorkerTools + MemoStore cursor stability across simulated restart.
	mem := terminalInvocation{memos: make(map[string]durable.JsonValue)}
	part := BuildWorkerTools(func(_ context.Context, _ durable.ConversationId) (*harness.Location, error) {
		return &loc, nil
	}, toolsSvc)
	if part.NamespaceName != TerminalToolsNamespace || len(part.Tools) != 6 {
		t.Fatalf("unexpected part: %s len=%d", part.NamespaceName, len(part.Tools))
	}
	var readTool WorkerTool
	for _, tl := range part.Tools {
		if tl.Name == ReadTool {
			readTool = tl
		}
	}
	env.daemon.emitOutput(kept1, []byte("memo-output\r\n"))
	res, err := readTool.Execute(ctx, map[string]any{"window": 1}, WorkerToolAPI{ConversationID: 1, TaskID: "t-read", Memo: mem})
	if err != nil || !reflect.DeepEqual(res.Details, &UsedTerminal{Terminal: r1.Terminal, Window: 1}) {
		t.Fatalf("worker read = %+v err=%v", res, err)
	}
	// Re-execute with same memo -> reads from same memoized start offset!
	res2, err := readTool.Execute(ctx, map[string]any{"window": 1}, WorkerToolAPI{ConversationID: 1, TaskID: "t-read", Memo: mem})
	if err != nil || res2.Text != res.Text {
		t.Fatalf("worker rerun mismatch: %q vs %q err=%v", res2.Text, res.Text, err)
	}

	// StartAt checks.
	rel := "sub/dir"
	stLoc, err := StartAt(&loc, &rel)
	if err != nil || stLoc.Folder != "/work/sub/dir" {
		t.Fatalf("StartAt = %+v err=%v", stLoc, err)
	}
	tilde := "~/foo"
	if _, err := StartAt(&loc, &tilde); !isChordCode(err, data.CodeInvalid) {
		t.Fatalf("expected invalid for ~ cwd, got %v", err)
	}
}

// Mirrors test/machine-terminals.test.ts.
func TestMachineTerminals(t *testing.T) {
	ctx := context.Background()
	env := newTerminalsEnv(t)

	workerPrin := base.WorkerPrincipal(env.session)
	if _, err := NewMachineListing(base.WorkspaceId(env.session), env.machine, workerPrin, env.world, env.reach, env.host.Published()); !isChordCode(err, data.CodeForbidden) {
		t.Fatalf("expected forbidden for non-person, got %v", err)
	}

	ownerPrin := base.PersonPrincipal(env.owner, "Owner", "s-1")
	opened, err := env.host.Open(Opening{
		Session: env.session, Location: harness.Location{Machine: env.machine, Folder: "/work"},
		Name: "server", Opener: things.PersonCaller(string(env.owner)), Cols: 80, Rows: 24,
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	// Also add an orphaned kept terminal on daemon.
	env.daemon.mu.Lock()
	env.daemon.procs["orphan-1"] = &fakeKeptProcess{
		id:      "orphan-1",
		scope:   env.host.Scope(),
		started: 500,
		tag: map[string]any{
			"owner":    map[string]any{"kind": "session", "session": "gone-sess"},
			"terminal": "orphan",
			"number":   3,
			"name":     "old",
			"folder":   "/old",
		},
	}
	env.daemon.mu.Unlock()

	listing, err := NewMachineListing(base.WorkspaceId(env.session), env.machine, ownerPrin, env.world, env.reach, env.host.Published())
	if err != nil {
		t.Fatalf("NewMachineListing: %v", err)
	}
	if err := listing.Start(ctx); err != nil {
		t.Fatalf("listing.Start: %v", err)
	}
	defer listing.Stop()

	rows := listing.Rows().Value()
	if len(rows) != 2 {
		t.Fatalf("expected 2 machine rows, got %+v", rows)
	}

	// Kill orphan -> gone from daemon.
	if err := listing.Kill(ctx, "orphan-1"); err != nil {
		t.Fatalf("Kill orphan: %v", err)
	}
	// Kill live session terminal -> closes host row too.
	if err := listing.Kill(ctx, opened.Row().Kept); err != nil {
		t.Fatalf("Kill live: %v", err)
	}
	if env.host.Find(env.session, opened.Row().Terminal) != nil {
		t.Fatal("expected live terminal removed after MachineListing.Kill")
	}
}
