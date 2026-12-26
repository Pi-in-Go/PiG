package prompt

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness/environments"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/env"
	envnode "github.com/Pi-in-Go/PiG/durable/env/node"
)

// countingEnv wraps an ExecutionEnv with a distinct namespace ID, read counter, optional watch hook,
// and optional blocking gate on ReadTextFile.
type countingEnv struct {
	env.ExecutionEnv
	id           string
	reads        atomic.Int64
	noWatch      bool
	mu           sync.Mutex
	watchOnFire  []func(env.FileChange)
	watchStarts  int
	watchStops   int
	readStarted  chan struct{}
	readRelease  chan struct{}
	readOnceFlag atomic.Bool
}

func (c *countingEnv) Id() string {
	if c.id != "" {
		return c.id
	}
	return c.ExecutionEnv.Id()
}

func (c *countingEnv) ReadTextFile(ctx context.Context, p string) (string, error) {
	c.reads.Add(1)
	if c.readRelease != nil && c.readOnceFlag.CompareAndSwap(false, true) {
		if c.readStarted != nil {
			close(c.readStarted)
		}
		select {
		case <-c.readRelease:
		case <-ctx.Done():
			return "", env.NewFileError(env.FileErrorAborted, "aborted", p, ctx.Err())
		}
	}
	return c.ExecutionEnv.ReadTextFile(ctx, p)
}

func (c *countingEnv) Watch(_ context.Context, _ []env.WatchTarget, onChange func(env.FileChange)) (env.FileWatcher, error) {
	if c.noWatch {
		return nil, env.NewFileError(env.FileErrorNotSupported, "watch not supported", "", nil)
	}
	c.mu.Lock()
	c.watchStarts++
	c.watchOnFire = append(c.watchOnFire, onChange)
	c.mu.Unlock()
	return &fakeWatcher{
		onStop: func() {
			c.mu.Lock()
			c.watchStops++
			c.mu.Unlock()
		},
	}, nil
}

func (c *countingEnv) fireWatch(change env.FileChange) {
	c.mu.Lock()
	cbs := append([]func(env.FileChange){}, c.watchOnFire...)
	c.mu.Unlock()
	for _, cb := range cbs {
		cb(change)
	}
}

func (c *countingEnv) watchStats() (starts, stops int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.watchStarts, c.watchStops
}

type fakeWatcher struct {
	once   sync.Once
	onStop func()
}

func (f *fakeWatcher) Mode() env.WatchMode { return env.WatchNative }
func (f *fakeWatcher) Stop(_ context.Context) error {
	f.once.Do(func() {
		if f.onStop != nil {
			f.onStop()
		}
	})
	return nil
}

type stubLoadsHarness struct {
	mu   sync.Mutex
	locs map[harness.ConversationKey]harness.Location
	envs map[string]env.ExecutionEnv
}

func (s *stubLoadsHarness) Location(_ context.Context, conv harness.ConversationKey) (*harness.Location, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if loc, ok := s.locs[conv]; ok {
		cp := loc
		return &cp, nil
	}
	return nil, nil
}

func (s *stubLoadsHarness) Env(_ context.Context, loc harness.Location) (env.ExecutionEnv, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.envs[LocationKey(loc)], nil
}

type stubMachineRef struct {
	name string
}

func (r stubMachineRef) State() harness.NativeWatchable[harness.RefState] {
	return NewSimpleWatchable(harness.RefState{Kind: harness.RefStateLive})
}
func (r stubMachineRef) Granted() map[string]bool { return map[string]bool{"work": true} }
func (r stubMachineRef) Name() string             { return r.name }
func (r stubMachineRef) Release()                 {}

// Mirrors apps/p4/plugins/prompt/test/project-context.test.ts.
func TestProjectContextFiles(t *testing.T) {
	ctx := context.Background()

	t.Run("global before working folder, root-down order, priority names, empty override, BOM, dir skip", func(t *testing.T) {
		root := realTempDir(t)
		home := filepath.Join(root, "home")
		top := filepath.Join(root, "top")
		mid := filepath.Join(top, "mid")
		leaf := filepath.Join(mid, "leaf")

		gPath := writeFixtureFile(t, root, "home/.pig-roam/AGENTS.md", "\uFEFFGlobal rule.")
		topPath := writeFixtureFile(t, root, "top/CLAUDE.md", "Top rule.")
		// Directory named AGENTS.override.md in mid must be skipped so mid/AGENTS.md is read.
		if err := os.MkdirAll(filepath.Join(mid, "AGENTS.override.md"), 0o755); err != nil {
			t.Fatal(err)
		}
		midPath := writeFixtureFile(t, root, "top/mid/AGENTS.md", "Mid rule.")
		writeFixtureFile(t, root, "top/mid/CLAUDE.md", "Mid claude ignored.")
		// Empty AGENTS.override.md in leaf silences leaf/AGENTS.md.
		writeFixtureFile(t, root, "top/mid/leaf/AGENTS.override.md", "")
		writeFixtureFile(t, root, "top/mid/leaf/AGENTS.md", "Silenced leaf rule.")

		fs := newSyntheticEnv(t, root, home, leaf)
		files, err := ProjectContextFiles(ctx, DefaultAgentsFilesSwitches(), fs, fs, "")
		if err != nil {
			t.Fatalf("ProjectContextFiles: %v", err)
		}
		wantKeys := []string{gPath, topPath, midPath}
		gotKeys := make([]string, len(files))
		for i, f := range files {
			gotKeys[i] = f.Key
		}
		if !reflect.DeepEqual(gotKeys, wantKeys) {
			t.Fatalf("keys = %v, want %v", gotKeys, wantKeys)
		}
		if !strings.Contains(files[0].Tagged, "\nGlobal rule.\n") || strings.Contains(files[0].Tagged, "\uFEFF") {
			t.Fatalf("expected BOM stripped in %q", files[0].Tagged)
		}
	})

	t.Run("two machines: separate globals, machine prefix keys, and switch toggles", func(t *testing.T) {
		root := realTempDir(t)
		srvHome := filepath.Join(root, "srv-home")
		remHome := filepath.Join(root, "rem-home")
		remWork := filepath.Join(root, "rem-work")

		srvGlobal := writeFixtureFile(t, root, "srv-home/.pig-roam/AGENTS.md", "Server global.")
		remGlobal := writeFixtureFile(t, root, "rem-home/.pig-roam/AGENTS.md", "Remote global.")
		remWorkFile := writeFixtureFile(t, root, "rem-work/AGENTS.md", "Remote work.")

		srvEnv := &countingEnv{ExecutionEnv: newSyntheticEnv(t, root, srvHome, srvHome), id: "server:local"}
		remEnv := &countingEnv{ExecutionEnv: newSyntheticEnv(t, root, remHome, remWork), id: "remote:gpu"}

		all, err := ProjectContextFiles(ctx, DefaultAgentsFilesSwitches(), srvEnv, remEnv, "gpu")
		if err != nil {
			t.Fatal(err)
		}
		wantKeys := []string{srvGlobal, "gpu:" + remGlobal, "gpu:" + remWorkFile}
		gotKeys := []string{all[0].Key, all[1].Key, all[2].Key}
		if !reflect.DeepEqual(gotKeys, wantKeys) {
			t.Fatalf("keys = %v, want %v", gotKeys, wantKeys)
		}

		noSrv, err := ProjectContextFiles(ctx, AgentsFilesSwitches{ServerGlobal: false, MachineGlobal: true, WorkingFolder: true}, srvEnv, remEnv, "gpu")
		if err != nil || len(noSrv) != 2 || noSrv[0].Key != "gpu:"+remGlobal {
			t.Fatalf("noSrv = %+v err=%v", noSrv, err)
		}

		noMach, err := ProjectContextFiles(ctx, AgentsFilesSwitches{ServerGlobal: true, MachineGlobal: false, WorkingFolder: true}, srvEnv, remEnv, "gpu")
		if err != nil || len(noMach) != 2 || noMach[0].Key != srvGlobal || noMach[1].Key != "gpu:"+remWorkFile {
			t.Fatalf("noMach = %+v err=%v", noMach, err)
		}

		noEnv, err := ProjectContextFiles(ctx, DefaultAgentsFilesSwitches(), srvEnv, nil, "")
		if err != nil || len(noEnv) != 1 || noEnv[0].Key != srvGlobal {
			t.Fatalf("noEnv = %+v err=%v", noEnv, err)
		}
	})

	t.Run("deduplicates global folder reached by walk or symlink and respects cancelled context", func(t *testing.T) {
		root := realTempDir(t)
		home := filepath.Join(root, "home")
		gDir := filepath.Join(home, ".pig-roam")
		gPath := writeFixtureFile(t, root, "home/.pig-roam/AGENTS.md", "Only once.")

		fs := newSyntheticEnv(t, root, home, gDir)
		files, err := ProjectContextFiles(ctx, DefaultAgentsFilesSwitches(), fs, fs, "")
		if err != nil || len(files) != 1 || files[0].Key != gPath {
			t.Fatalf("in global dir got %+v err=%v", files, err)
		}

		if runtime.GOOS != "windows" {
			linkDir := filepath.Join(root, "link-to-global")
			if err := os.Symlink(gDir, linkDir); err != nil {
				t.Fatal(err)
			}
			linkFS := newSyntheticEnv(t, root, home, linkDir)
			files, err = ProjectContextFiles(ctx, DefaultAgentsFilesSwitches(), linkFS, linkFS, "")
			if err != nil || len(files) != 1 || files[0].Key != gPath {
				t.Fatalf("via symlink got %+v err=%v", files, err)
			}
		}

		cancelCtx, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := ProjectContextFiles(cancelCtx, DefaultAgentsFilesSwitches(), fs, fs, ""); !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	})

	t.Run("stops at .git and rejects escaping symlinks even on raw NodeExecutionEnv", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlinks require privileges on Windows")
		}
		root := realTempDir(t)
		parent := filepath.Join(root, "parent")
		repo := filepath.Join(parent, "repo")
		sub := filepath.Join(repo, "sub")
		outside := filepath.Join(root, "outside")
		writeFixtureFile(t, root, "parent/AGENTS.override.md", "POISON-ABOVE-GIT")
		if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		repoAgents := writeFixtureFile(t, root, "parent/repo/AGENTS.md", "REPO-OK")
		secret := writeFixtureFile(t, root, "outside/secret.md", "POISON-SYMLINK")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(secret, filepath.Join(sub, "AGENTS.override.md")); err != nil {
			t.Fatal(err)
		}
		_ = outside
		rawEnv := envnode.NewNodeExecutionEnv(envnode.NodeExecutionEnvOptions{Cwd: sub})
		files, err := ProjectContextFiles(ctx, AgentsFilesSwitches{WorkingFolder: true}, nil, rawEnv, "")
		if err != nil {
			t.Fatalf("ProjectContextFiles: %v", err)
		}
		if len(files) != 1 || !strings.Contains(files[0].Tagged, "REPO-OK") || !strings.Contains(files[0].Key, repoAgents) {
			t.Fatalf("expected only %s, got %+v", repoAgents, files)
		}
	})
}

// Mirrors apps/p4/plugins/prompt/test/loads.test.ts.
func TestAgentsLoads(t *testing.T) {
	ctx := context.Background()

	t.Run("caches reads, reloads on watcher report, inserts middle folder key in order, handles close", func(t *testing.T) {
		root := realTempDir(t)
		home := filepath.Join(root, "home")
		top := filepath.Join(root, "a")
		mid := filepath.Join(top, "b")
		leaf := filepath.Join(mid, "c")

		gPath := writeFixtureFile(t, root, "home/.pig-roam/AGENTS.md", "Global.")
		topPath := writeFixtureFile(t, root, "a/AGENTS.md", "Top.")
		leafPath := writeFixtureFile(t, root, "a/b/c/AGENTS.md", "Leaf.")

		srvEnv := &countingEnv{ExecutionEnv: newSyntheticEnv(t, root, home, home), id: "node:local"}
		workEnv := &countingEnv{ExecutionEnv: newSyntheticEnv(t, root, home, leaf), id: "node:local"}

		loc := harness.Location{Machine: "this-device", Folder: base.FolderPath(leaf)}
		h := &stubLoadsHarness{
			locs: map[harness.ConversationKey]harness.Location{"1": loc},
			envs: map[string]env.ExecutionEnv{LocationKey(loc): workEnv},
		}

		loads := NewAgentsLoads(srvEnv)
		defer loads.Close()
		loads.Attach(h)

		var keysChanges atomic.Int64
		unsub := loads.OnKeys(func() { keysChanges.Add(1) })
		defer unsub()

		loads.Sync(map[harness.ConversationKey]harness.Location{"1": loc})
		if err := loads.Ready(ctx); err != nil {
			t.Fatalf("Ready: %v", err)
		}

		wantInitialKeys := []string{gPath, topPath, leafPath}
		if got := loads.Keys(); !reflect.DeepEqual(got, wantInitialKeys) {
			t.Fatalf("initial keys = %v, want %v", got, wantInitialKeys)
		}

		// Two requests with nothing changed read nothing extra.
		readsBefore := workEnv.reads.Load()
		f1, err := loads.Files(ctx, durable.ConversationId(1), workEnv, DefaultAgentsFilesSwitches())
		if err != nil || len(f1) != 3 {
			t.Fatalf("f1 = %+v err=%v", f1, err)
		}
		f2, err := loads.Files(ctx, durable.ConversationId(1), workEnv, DefaultAgentsFilesSwitches())
		if err != nil || len(f2) != 3 {
			t.Fatalf("f2 = %+v err=%v", f2, err)
		}
		if workEnv.reads.Load() != readsBefore {
			t.Fatalf("expected 0 extra reads when clean, got %d", workEnv.reads.Load()-readsBefore)
		}

		// Create a file in the middle folder and fire the watcher: key must land between topPath and leafPath.
		midPath := writeFixtureFile(t, root, "a/b/CLAUDE.md", "Middle.")
		workEnv.fireWatch(env.FileChangePaths{Paths: []string{midPath}})

		deadline := time.Now().Add(2 * time.Second)
		wantWithMid := []string{gPath, topPath, midPath, leafPath}
		for time.Now().Before(deadline) {
			if reflect.DeepEqual(loads.Keys(), wantWithMid) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if got := loads.Keys(); !reflect.DeepEqual(got, wantWithMid) {
			t.Fatalf("keys after middle file = %v, want %v", got, wantWithMid)
		}

		// Remove middle file and fire watcher: key drops out.
		if err := os.Remove(midPath); err != nil {
			t.Fatal(err)
		}
		workEnv.fireWatch(env.FileChangePaths{Paths: []string{midPath}})
		deadline = time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if reflect.DeepEqual(loads.Keys(), wantInitialKeys) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if got := loads.Keys(); !reflect.DeepEqual(got, wantInitialKeys) {
			t.Fatalf("keys after removal = %v, want %v", got, wantInitialKeys)
		}

		// Request with nil env unbinds location and returns server global only.
		onlySrv, err := loads.Files(ctx, durable.ConversationId(1), nil, DefaultAgentsFilesSwitches())
		if err != nil || len(onlySrv) != 1 || onlySrv[0].Key != gPath {
			t.Fatalf("nil env got %+v err=%v", onlySrv, err)
		}

		// Closing stops watchers; late calls still read once without watching.
		loads.Close()
		_, stops := workEnv.watchStats()
		if stops == 0 {
			t.Fatal("expected workEnv watcher to be stopped")
		}
		late, err := loads.Files(ctx, durable.ConversationId(1), workEnv, DefaultAgentsFilesSwitches())
		if err != nil || len(late) != 3 {
			t.Fatalf("late read after close = %+v err=%v", late, err)
		}
	})

	t.Run("reads every request when env cannot watch, and keys remote files by machine name", func(t *testing.T) {
		root := realTempDir(t)
		srvHome := filepath.Join(root, "srv-home")
		remHome := filepath.Join(root, "rem-home")
		remWork := filepath.Join(root, "rem-work")
		writeFixtureFile(t, root, "srv-home/.pig-roam/AGENTS.md", "Srv.")
		remFile := writeFixtureFile(t, root, "rem-work/AGENTS.md", "V1.")

		srvEnv := &countingEnv{ExecutionEnv: newSyntheticEnv(t, root, srvHome, srvHome), id: "srv:1", noWatch: true}
		remEnv := &countingEnv{ExecutionEnv: newSyntheticEnv(t, root, remHome, remWork), id: "rem:1", noWatch: true}

		loc := harness.Location{Machine: "m-gpu", Folder: base.FolderPath(remWork)}
		h := &stubLoadsHarness{
			locs: map[harness.ConversationKey]harness.Location{"1": loc},
			envs: map[string]env.ExecutionEnv{LocationKey(loc): remEnv},
		}
		holding := NewSimpleWatchable(&harness.Holding{
			Workspace: "ws-1",
			Things: map[string][]harness.HeldThing{
				environments.MachineV1.Name: {{
					Thing:      "m-gpu",
					Implements: base.KindName(environments.MachineV1.Name),
					Ref:        stubMachineRef{name: "gpu"},
				}},
			},
		})

		loads := NewAgentsLoads(srvEnv)
		defer loads.Close()
		loads.Attach(h)
		loads.AttachHolding(holding)
		loads.Sync(map[harness.ConversationKey]harness.Location{"1": loc})
		if err := loads.Ready(ctx); err != nil {
			t.Fatal(err)
		}

		f1, err := loads.Files(ctx, durable.ConversationId(1), remEnv, DefaultAgentsFilesSwitches())
		if err != nil {
			t.Fatal(err)
		}
		if f1[len(f1)-1].Key != "gpu:"+remFile {
			t.Fatalf("expected gpu:%s, got %q", remFile, f1[len(f1)-1].Key)
		}
		writeFixtureFile(t, root, "rem-work/AGENTS.md", "V2.")
		f2, err := loads.Files(ctx, durable.ConversationId(1), remEnv, DefaultAgentsFilesSwitches())
		if err != nil || !strings.Contains(f2[len(f2)-1].Tagged, "V2.") {
			t.Fatalf("expected fresh read V2 on unwatched env, got %+v err=%v", f2, err)
		}
	})

	t.Run("shared in-flight read completes for second caller when first caller cancels", func(t *testing.T) {
		root := realTempDir(t)
		home := filepath.Join(root, "home")
		work := filepath.Join(root, "work")
		writeFixtureFile(t, root, "work/AGENTS.md", "Shared.")

		srvEnv := &countingEnv{ExecutionEnv: newSyntheticEnv(t, root, home, home), id: "node:local"}
		workEnv := &countingEnv{
			ExecutionEnv: newSyntheticEnv(t, root, home, work),
			id:           "node:local",
			readStarted:  make(chan struct{}),
			readRelease:  make(chan struct{}),
		}
		loc := harness.Location{Machine: "this-device", Folder: base.FolderPath(work)}
		h := &stubLoadsHarness{
			locs: map[harness.ConversationKey]harness.Location{"1": loc},
			envs: map[string]env.ExecutionEnv{}, // empty during warm so first request triggers read
		}
		loads := NewAgentsLoads(srvEnv)
		defer loads.Close()
		loads.Attach(h)
		loads.Sync(map[harness.ConversationKey]harness.Location{"1": loc})

		c1, cancel1 := context.WithCancel(ctx)
		errCh1 := make(chan error, 1)
		go func() {
			_, err := loads.Files(c1, durable.ConversationId(1), workEnv, DefaultAgentsFilesSwitches())
			errCh1 <- err
		}()
		<-workEnv.readStarted

		resCh2 := make(chan []ContextFile, 1)
		errCh2 := make(chan error, 1)
		go func() {
			files, err := loads.Files(ctx, durable.ConversationId(1), workEnv, DefaultAgentsFilesSwitches())
			resCh2 <- files
			errCh2 <- err
		}()
		time.Sleep(15 * time.Millisecond)
		cancel1()
		if err := <-errCh1; !errors.Is(err, context.Canceled) {
			t.Fatalf("caller 1 expected Canceled, got %v", err)
		}
		close(workEnv.readRelease)
		if err := <-errCh2; err != nil {
			t.Fatalf("caller 2 failed: %v", err)
		}
		files := <-resCh2
		if len(files) != 1 || !strings.Contains(files[0].Tagged, "Shared.") {
			t.Fatalf("caller 2 got %+v", files)
		}
	})
}
