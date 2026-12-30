package roamcore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

func failingInputs(names ...string) []PluginFailureInput {
	out := make([]PluginFailureInput, len(names))
	for i, n := range names {
		out[i] = PluginFailureInput{Plugin: n, Error: errors.New(n + ": broken")}
	}
	return out
}

func shownFailureSummary(pf *PluginFailures) [][2]any {
	vals := pf.Followed.Value()
	out := make([][2]any, len(vals))
	for i, e := range vals {
		hostName := e.Host.Kind
		if e.Host.Kind == "session" {
			hostName = "session " + string(e.Host.Session)
		}
		plugins := make([]string, len(e.Failed))
		for j, f := range e.Failed {
			plugins[j] = string(f.Plugin)
		}
		out[i] = [2]any{hostName, plugins}
	}
	return out
}

func assertFailureSummary(t *testing.T, pf *PluginFailures, want [][2]any) {
	t.Helper()
	got := shownFailureSummary(pf)
	if len(got) != len(want) {
		t.Fatalf("failures len = %d (%v), want %d (%v)", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i][0] != want[i][0] || !slices.Equal(got[i][1].([]string), want[i][1].([]string)) {
			t.Fatalf("failures[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestPluginFailures(t *testing.T) {
	t.Run("base_hosts_latest_complete_reports", func(t *testing.T) {
		pf := NewPluginFailures()
		pf.ServerStarted(LoadReport{Failed: failingInputs("a", "b")})
		pf.WebStarted([]base.FailedPlugin{{Plugin: "c", Lines: []string{"c.tsx:1:1: x"}}})
		pf.WebStarted([]base.FailedPlugin{}) // ignored after first webStarted
		assertFailureSummary(t, pf, [][2]any{
			{"server", []string{"a", "b"}},
			{"web", []string{"c"}},
		})
		pf.BaseReported(BaseHostServer, FailedPluginsFrom(failingInputs("b", "d")))
		pf.BaseReported(BaseHostWeb, []base.FailedPlugin{})
		assertFailureSummary(t, pf, [][2]any{
			{"server", []string{"b", "d"}},
			{"web", []string{}},
		})
	})

	t.Run("worker_incarnations_and_fencing", func(t *testing.T) {
		pf := NewPluginFailures()
		pf.Worker("s1", WorkerPluginsReport{Kind: "ready", Incarnation: 1, Failed: failingInputs("a", "b")})
		pf.Worker("s2", WorkerPluginsReport{Kind: "ready", Incarnation: 2})
		pf.Worker("s1", WorkerPluginsReport{Kind: "reloaded", Incarnation: 1, Failed: failingInputs("b")})
		pf.Worker("s2", WorkerPluginsReport{Kind: "reloaded", Incarnation: 2, Failed: failingInputs("e")})
		assertFailureSummary(t, pf, [][2]any{
			{"session s1", []string{"b"}},
			{"session s2", []string{"e"}},
		})
		pf.Worker("s2", WorkerPluginsReport{Kind: "runs", Incarnation: 2})
		pf.Worker("s1", WorkerPluginsReport{Kind: "exited", Incarnation: 1})
		assertFailureSummary(t, pf, [][2]any{{"session s2", []string{}}})
	})

	t.Run("drop_lower_worker_incarnation_and_separate_server_session", func(t *testing.T) {
		pf := NewPluginFailures()
		pf.Worker("s1", WorkerPluginsReport{Kind: "ready", Incarnation: 1})
		pf.Worker("s1", WorkerPluginsReport{Kind: "ready", Incarnation: 2, Failed: failingInputs("fresh")})
		pf.Worker("s1", WorkerPluginsReport{Kind: "runs", Incarnation: 1})
		pf.Worker("s1", WorkerPluginsReport{Kind: "reloaded", Incarnation: 1})
		pf.Worker("s1", WorkerPluginsReport{Kind: "exited", Incarnation: 1})
		pf.Worker("s9", WorkerPluginsReport{Kind: "runs", Incarnation: 1})
		assertFailureSummary(t, pf, [][2]any{{"session s1", []string{"fresh"}}})

		pf2 := NewPluginFailures()
		pf2.ServerStarted(LoadReport{Failed: failingInputs("base-broken")})
		pf2.Worker("server", WorkerPluginsReport{Kind: "ready", Incarnation: 1, Failed: failingInputs("worker-broken")})
		pf2.Worker("server", WorkerPluginsReport{Kind: "runs", Incarnation: 1})
		pf2.Worker("web", WorkerPluginsReport{Kind: "ready", Incarnation: 2, Failed: failingInputs("w")})
		assertFailureSummary(t, pf2, [][2]any{
			{"server", []string{"base-broken"}},
			{"session server", []string{}},
			{"session web", []string{"w"}},
		})
	})

	t.Run("unchanged_entry_identity_and_deduplicated_publication", func(t *testing.T) {
		pf := NewPluginFailures()
		var sends int
		_, detach := pf.Followed.Attach(func([]*base.HostFailures) { sends++ })
		defer detach()

		pf.ServerStarted(LoadReport{Failed: failingInputs("a", "b")})
		pf.WebStarted([]base.FailedPlugin{{Plugin: "c", Lines: []string{"c.tsx:1:1: x"}}})
		pf.Worker("s1", WorkerPluginsReport{Kind: "ready", Incarnation: 1, Failed: failingInputs("d")})
		before := pf.Followed.Value()
		beforeSends := sends

		// Identical reports publish nothing and keep entry pointer identity.
		pf.BaseReported(BaseHostServer, FailedPluginsFrom(failingInputs("a", "b")))
		pf.BaseReported(BaseHostWeb, []base.FailedPlugin{{Plugin: "c", Lines: []string{"c.tsx:1:1: x"}}})
		pf.Worker("s1", WorkerPluginsReport{Kind: "reloaded", Incarnation: 1, Failed: failingInputs("d")})
		if sends != beforeSends {
			t.Fatalf("expected no publishes for identical reports, got %d extra", sends-beforeSends)
		}
		serverPtr := before[0]

		// Five distinct changes publish five times.
		pf.BaseReported(BaseHostWeb, []base.FailedPlugin{{Plugin: "c", Lines: []string{"c.tsx:1:2: x"}}})
		pf.BaseReported(BaseHostWeb, []base.FailedPlugin{{Plugin: "c", Lines: []string{"c.tsx:1:2: x", "c.tsx:2:1: y"}}})
		pf.BaseReported(BaseHostWeb, []base.FailedPlugin{{Plugin: "e", Lines: []string{"c.tsx:1:2: x", "c.tsx:2:1: y"}}})
		pf.BaseReported(BaseHostServer, FailedPluginsFrom(failingInputs("b", "a")))
		pf.BaseReported(BaseHostServer, FailedPluginsFrom(failingInputs("b")))
		if sends != beforeSends+5 {
			t.Fatalf("expected 5 publishes, got %d", sends-beforeSends)
		}
		// Unchanged server entry keeps its pointer when a new worker arrives.
		serverAfter := pf.Followed.Value()[0]
		if serverAfter == serverPtr {
			t.Fatalf("server entry should have changed after server reports")
		}
		pf.Worker("s2", WorkerPluginsReport{Kind: "ready", Incarnation: 2})
		if pf.Followed.Value()[0] != serverAfter {
			t.Fatalf("unchanged server entry should keep identical pointer")
		}
	})

	t.Run("out_of_order_worker_reports", func(t *testing.T) {
		pf := NewPluginFailures()
		pf.Worker("s1", WorkerPluginsReport{Kind: "ready", Incarnation: 2, Failed: failingInputs("refused by 2")})
		pf.Worker("s1", WorkerPluginsReport{Kind: "ready", Incarnation: 1, Failed: failingInputs("refused by 1")})
		pf.Worker("s1", WorkerPluginsReport{Kind: "reloaded", Incarnation: 1, Failed: failingInputs("refused by 1")})
		pf.Worker("s1", WorkerPluginsReport{Kind: "exited", Incarnation: 1})
		assertFailureSummary(t, pf, [][2]any{{"session s1", []string{"refused by 2"}}})

		// Late reports of worker 1 after worker 2 exited leave nothing behind once 1 exits.
		pf.Worker("s1", WorkerPluginsReport{Kind: "exited", Incarnation: 2})
		pf.Worker("s1", WorkerPluginsReport{Kind: "ready", Incarnation: 1, Failed: failingInputs("refused by 1")})
		assertFailureSummary(t, pf, [][2]any{{"session s1", []string{"refused by 1"}}})
		pf.Worker("s1", WorkerPluginsReport{Kind: "exited", Incarnation: 1})
		assertFailureSummary(t, pf, nil)

		// Next worker with identical failures when already last raises incarnation without publishing.
		pf2 := NewPluginFailures()
		pf2.Worker("s1", WorkerPluginsReport{Kind: "ready", Incarnation: 1})
		var publishes int
		_, detach := pf2.Followed.Attach(func([]*base.HostFailures) { publishes++ })
		defer detach()
		pf2.Worker("s1", WorkerPluginsReport{Kind: "ready", Incarnation: 2})
		pf2.Worker("s1", WorkerPluginsReport{Kind: "exited", Incarnation: 1})
		if publishes != 0 {
			t.Fatalf("expected 0 publishes when last entry incarnation raised, got %d", publishes)
		}
		pf2.Worker("s1", WorkerPluginsReport{Kind: "exited", Incarnation: 2})
		if publishes != 1 || len(pf2.Followed.Value()) != 0 {
			t.Fatalf("exit of incarnation 2 must remove entry and publish once")
		}

		// Next worker that moves behind s2 publishes.
		pf3 := NewPluginFailures()
		pf3.Worker("s1", WorkerPluginsReport{Kind: "ready", Incarnation: 1})
		pf3.Worker("s2", WorkerPluginsReport{Kind: "ready", Incarnation: 2})
		var pub3 int
		_, detach3 := pf3.Followed.Attach(func([]*base.HostFailures) { pub3++ })
		defer detach3()
		pf3.Worker("s1", WorkerPluginsReport{Kind: "ready", Incarnation: 3})
		pf3.Worker("s1", WorkerPluginsReport{Kind: "ready", Incarnation: 4, Failed: failingInputs("x")})
		if pub3 != 2 {
			t.Fatalf("expected 2 publishes, got %d", pub3)
		}
		assertFailureSummary(t, pf3, [][2]any{
			{"session s2", []string{}},
			{"session s1", []string{"x"}},
		})
	})

	t.Run("runsAll", func(t *testing.T) {
		p := LoadedScript{Digest: "1", Dir: "/plugins/p"}
		q := LoadedScript{Digest: "1", Dir: "/plugins/q"}
		okSet := []PluginScriptInfo{
			{PluginName: "p", PluginDir: "/plugins/p", Built: BuiltScript{Kind: "script", Digest: "1"}},
			{PluginName: "q", PluginDir: "/plugins/q", Built: BuiltScript{Kind: "script", Digest: "1"}},
		}
		failedSet := []PluginScriptInfo{
			{PluginName: "p", PluginDir: "/plugins/p", Built: BuiltScript{Kind: "script", Digest: "1"}},
			{PluginName: "q", PluginDir: "/plugins/q", Built: BuiltScript{Kind: "failed", Errors: []string{"x"}}},
		}
		if !RunsAll(map[string]LoadedScript{"p": p, "q": q}, okSet) {
			t.Fatalf("expected RunsAll=true")
		}
		if RunsAll(map[string]LoadedScript{"p": p, "q": q}, failedSet) {
			t.Fatalf("expected RunsAll=false when a build failed")
		}
		if RunsAll(map[string]LoadedScript{"p": p}, failedSet) {
			t.Fatalf("expected RunsAll=false when missing plugin")
		}
		if RunsAll(map[string]LoadedScript{"p": p, "q": {Digest: "1", Dir: "/other/q"}}, okSet) {
			t.Fatalf("expected RunsAll=false when dir differs")
		}
	})
}

func TestIdlePluginsView(t *testing.T) {
	ctx := context.Background()
	pf := NewPluginFailures()
	view := IdlePluginsView(pf)

	marks, d1, err := view.Marks(ctx, nil)
	if err != nil || marks.Set || len(marks.Dirty) != 0 || len(marks.Install) != 0 || len(marks.Base) != 0 {
		t.Fatalf("unexpected idle marks: (%+v, %v)", marks, err)
	}
	d1()

	disc, d2, err := view.Discovery(ctx, nil)
	if err != nil || len(disc.Plugins) != 0 || len(disc.Problems) != 0 {
		t.Fatalf("unexpected idle discovery: (%+v, %v)", disc, err)
	}
	d2()

	last, d3, err := view.LastApply(ctx, nil)
	if err != nil || last != nil {
		t.Fatalf("unexpected idle lastApply: (%+v, %v)", last, err)
	}
	d3()

	view.RecordBases() // no-op

	var seen [][]*base.HostFailures
	_, d4, err := view.Failures(ctx, func(v []*base.HostFailures) {
		seen = append(seen, v)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer d4()

	pf.Worker("s1", WorkerPluginsReport{Kind: "ready", Incarnation: 1})
	if len(seen) != 1 || len(seen[0]) != 1 || seen[0][0].Host.Kind != "session" || seen[0][0].Host.Session != "s1" {
		t.Fatalf("unexpected failures update: %+v", seen)
	}
}

// fakeMarksWatchable implements MarksWatchable for ObservedPlugins tests.
type fakeMarksWatchable struct {
	mu      sync.Mutex
	current PluginMarks
	subs    map[uint64]func(PluginMarks)
	nextID  uint64
}

func newFakeMarksWatchable() *fakeMarksWatchable {
	return &fakeMarksWatchable{
		current: PluginMarks{Dirty: []base.PluginPath{}, Install: []base.PluginPath{}, Base: []string{}},
		subs:    make(map[uint64]func(PluginMarks)),
	}
}

func (f *fakeMarksWatchable) Value() PluginMarks {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.current
}

func (f *fakeMarksWatchable) Set(next PluginMarks) {
	f.mu.Lock()
	f.current = next
	cbs := make([]func(PluginMarks), 0, len(f.subs))
	for _, cb := range f.subs {
		cbs = append(cbs, cb)
	}
	f.mu.Unlock()
	for _, cb := range cbs {
		cb(next)
	}
}

func (f *fakeMarksWatchable) Watch(context.Context) (MarksWatchHandle, error) {
	return &fakeMarksHandle{parent: f}, nil
}

type fakeMarksHandle struct {
	parent *fakeMarksWatchable
	mu     sync.Mutex
	id     uint64
	active bool
}

func (h *fakeMarksHandle) Value() PluginMarks { return h.parent.Value() }

func (h *fakeMarksHandle) Start(onValue func(PluginMarks)) {
	h.parent.mu.Lock()
	h.parent.nextID++
	id := h.parent.nextID
	h.parent.subs[id] = onValue
	h.parent.mu.Unlock()
	h.mu.Lock()
	h.id = id
	h.active = true
	h.mu.Unlock()
}

func (h *fakeMarksHandle) Stop() {
	h.mu.Lock()
	id := h.id
	active := h.active
	h.active = false
	h.mu.Unlock()
	if active {
		h.parent.mu.Lock()
		delete(h.parent.subs, id)
		h.parent.mu.Unlock()
	}
}

// fakePluginsBackend implements PluginsBackend for ObservedPlugins tests.
type fakePluginsBackend struct {
	mu          sync.Mutex
	state       *fakeMarksWatchable
	disc        *DiscoverySnapshot
	nextDisc    *DiscoverySnapshot
	webScripts  []PluginScriptInfo
	baseWatched map[string]string // realPath -> bytesHash
	closed      bool
}

func newFakePluginsBackend() *fakePluginsBackend {
	return &fakePluginsBackend{
		state:       newFakeMarksWatchable(),
		disc:        &DiscoverySnapshot{Version: 1},
		baseWatched: make(map[string]string),
	}
}

func (b *fakePluginsBackend) State() MarksWatchable { return b.state }

func (b *fakePluginsBackend) Discovery() *DiscoverySnapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.disc
}

func (b *fakePluginsBackend) advanceDiscovery() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.nextDisc != nil {
		b.disc = b.nextDisc
		b.nextDisc = nil
	}
}

func (b *fakePluginsBackend) Build(context.Context, []string) (BuiltPlugins, error) {
	b.advanceDiscovery()
	return BuiltPlugins{}, nil
}

func (b *fakePluginsBackend) Scripts(_ context.Context, kind string) ([]PluginScriptInfo, error) {
	b.advanceDiscovery()
	b.mu.Lock()
	defer b.mu.Unlock()
	if kind == "web" {
		return slices.Clone(b.webScripts), nil
	}
	return nil, nil
}

func (b *fakePluginsBackend) Current(string) ([]PluginScriptInfo, bool) { return nil, false }

func (b *fakePluginsBackend) Load(context.Context, string) (LoadReport, error) {
	b.advanceDiscovery()
	return LoadReport{}, nil
}

func (b *fakePluginsBackend) Reload(context.Context, BuiltPlugins) (ReloadReport, error) {
	b.advanceDiscovery()
	return ReloadReport{}, nil
}

func (b *fakePluginsBackend) Step(name string) RolloutStep { return RolloutStep{Name: name} }

func (b *fakePluginsBackend) Rollout(context.Context, []RolloutStep, BuiltPlugins) (RolloutResult, error) {
	b.advanceDiscovery()
	return RolloutResult{}, nil
}

func (b *fakePluginsBackend) Apply(ctx context.Context, _ []RolloutStep) (AppliedChanges, error) {
	b.advanceDiscovery()
	changed, _ := b.ChangedBase(ctx)
	return AppliedChanges{RestartNeeded: changed}, nil
}

func (b *fakePluginsBackend) InstallDependencies(context.Context, string) error {
	b.advanceDiscovery()
	return nil
}

func (b *fakePluginsBackend) WatchBase(_ context.Context, inputs map[string]string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for p, h := range inputs {
		real, err := filepath.EvalSymlinks(p)
		if err != nil {
			real = p
		}
		b.baseWatched[real] = h
	}
	return nil
}

func (b *fakePluginsBackend) ChangedBase(context.Context) ([]string, error) {
	b.mu.Lock()
	watched := make(map[string]string, len(b.baseWatched))
	for k, v := range b.baseWatched {
		watched[k] = v
	}
	b.mu.Unlock()
	var changed []string
	for p, h := range watched {
		data, err := os.ReadFile(p)
		if err != nil || BytesHash(data) != h {
			changed = append(changed, p)
		}
	}
	cur := b.state.Value()
	cur.Base = changed
	b.state.Set(cur)
	return changed, nil
}

func (b *fakePluginsBackend) InstallPlugin(context.Context, string, string) ([]string, error) {
	b.advanceDiscovery()
	return nil, nil
}

func (b *fakePluginsBackend) Close() {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
}

func TestObservedPlugins(t *testing.T) {
	ctx := context.Background()

	t.Run("discovery_rows_web_started_and_marks", func(t *testing.T) {
		backend := newFakePluginsBackend()
		pf := NewPluginFailures()
		obs := NewObservedPlugins(backend, pf, nil)
		defer obs.Close()

		var discUpdates []DiscoveryRows
		cur, detach := obs.DiscoveryRows.Attach(func(r DiscoveryRows) { discUpdates = append(discUpdates, r) })
		defer detach()
		if len(cur.Plugins) != 0 || len(cur.Problems) != 0 {
			t.Fatalf("expected empty initial discovery: %+v", cur)
		}

		backend.nextDisc = &DiscoverySnapshot{
			Version: 2,
			Plugins: []DiscoveredPlugin{
				{Name: "alpha", Root: "/r", Facets: map[string]string{"worker": "w.ts", "server": "s.ts"}},
				{Name: "beta", Root: "/r", Facets: map[string]string{"web": "web.tsx"}},
			},
		}
		if _, err := obs.Scripts(ctx, "server"); err != nil {
			t.Fatal(err)
		}
		if len(discUpdates) != 1 || len(discUpdates[0].Plugins) != 2 ||
			!slices.Equal(discUpdates[0].Plugins[0].Facets, []string{"server", "worker"}) {
			t.Fatalf("expected sorted facets in discovery rows, got %+v", discUpdates)
		}

		// Same rows with a new snapshot version publishes nothing.
		backend.nextDisc = &DiscoverySnapshot{
			Version: 3,
			Plugins: []DiscoveredPlugin{
				{Name: "alpha", Root: "/r", Facets: map[string]string{"server": "s.ts", "worker": "w.ts"}},
				{Name: "beta", Root: "/r", Facets: map[string]string{"web": "web.tsx"}},
			},
		}
		if _, err := obs.Build(ctx, nil); err != nil {
			t.Fatal(err)
		}
		if len(discUpdates) != 1 {
			t.Fatalf("unchanged discovery must publish nothing, got %d updates", len(discUpdates))
		}

		// First web scripts call reports failed builds once.
		backend.webScripts = []PluginScriptInfo{
			{PluginName: "broken", Built: BuiltScript{Kind: "failed", Errors: []string{"broken.web.tsx:1:22: syntax"}}},
		}
		if _, err := obs.Scripts(ctx, "web"); err != nil {
			t.Fatal(err)
		}
		firstVal := pf.Followed.Value()
		if len(firstVal) != 1 || firstVal[0].Host.Kind != "web" || firstVal[0].Failed[0].Plugin != "broken" {
			t.Fatalf("expected web failure recorded, got %+v", firstVal)
		}
		backend.webScripts = nil
		if _, err := obs.Scripts(ctx, "web"); err != nil {
			t.Fatal(err)
		}
		if len(pf.Followed.Value()[0].Failed) != 1 {
			t.Fatalf("second web scripts call must not overwrite first webStarted")
		}

		// Marks watch forwards dirty updates.
		var marksMu sync.Mutex
		var marksSeen []PluginMarks
		mCur, mDetach, err := obs.Marks(ctx, func(m PluginMarks) {
			marksMu.Lock()
			marksSeen = append(marksSeen, m)
			marksMu.Unlock()
		})
		if err != nil || len(mCur.Dirty) != 0 {
			t.Fatalf("Marks = (%+v, %v)", mCur, err)
		}
		defer mDetach()
		backend.state.Set(PluginMarks{Dirty: []base.PluginPath{"alpha"}, Install: []base.PluginPath{}, Base: []string{}})
		marksMu.Lock()
		gotDirty := marksSeen[len(marksSeen)-1].Dirty
		marksMu.Unlock()
		if !slices.Equal(gotDirty, []base.PluginPath{"alpha"}) {
			t.Fatalf("expected alpha dirty, got %v", gotDirty)
		}
	})

	t.Run("base_code_filtering_in_marks_apply_and_changedBase", func(t *testing.T) {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "code.ts")
		initial := "import { helper } from \"./helper.ts\";\n// Doubles.\nexport function double(value: number): number {\n\treturn helper(value) * 2;\n}\n"
		if err := os.WriteFile(file, []byte(initial), 0o644); err != nil {
			t.Fatal(err)
		}

		backend := newFakePluginsBackend()
		code := NewBaseCodeChanges()
		obs := NewObservedPlugins(backend, NewPluginFailures(), code)
		defer obs.Close()

		if err := obs.WatchBase(ctx, map[string]string{file: BytesHash([]byte(initial))}); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(2 * time.Second)
		for code.Records() == 0 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if code.Records() == 0 {
			t.Fatalf("expected code record to finish")
		}

		var marksMu sync.Mutex
		var lastMarks PluginMarks
		_, mDetach, err := obs.Marks(ctx, func(m PluginMarks) {
			marksMu.Lock()
			lastMarks = m
			marksMu.Unlock()
		})
		if err != nil {
			t.Fatal(err)
		}
		defer mDetach()

		// Comment + type edit: Chord reports bytes changed, ObservedPlugins filters it out.
		commentEdit := "import { helper } from \"./helper.ts\";\n/** Twice. */\nexport function double(value: unknown): number {\n\treturn helper(value)  *  2;\n}\n"
		if err := os.WriteFile(file, []byte(commentEdit), 0o644); err != nil {
			t.Fatal(err)
		}
		if ch, err := obs.ChangedBase(ctx); err != nil || len(ch) != 0 {
			t.Fatalf("comment/type edit must not appear in ChangedBase: (%v, %v)", ch, err)
		}
		if !slices.Equal(backend.State().Value().Base, []string{file}) {
			t.Fatalf("raw backend state should still name file")
		}
		marksMu.Lock()
		filteredBase := lastMarks.Base
		marksMu.Unlock()
		if len(filteredBase) != 0 {
			t.Fatalf("filtered marks.base must be empty for comment/type edit, got %v", filteredBase)
		}

		// Code edit: appears in ChangedBase, Apply.RestartNeeded, and Marks.Base.
		if err := os.WriteFile(file, []byte("import { helper } from \"./helper.ts\";\nexport const double = (v: number) => helper(v) * 3;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if ch, err := obs.ChangedBase(ctx); err != nil || !slices.Equal(ch, []string{file}) {
			t.Fatalf("code edit must appear in ChangedBase: (%v, %v)", ch, err)
		}
		if applied, err := obs.Apply(ctx, nil); err != nil || !slices.Equal(applied.RestartNeeded, []string{file}) {
			t.Fatalf("code edit must appear in Apply.RestartNeeded: (%+v, %v)", applied, err)
		}
		marksMu.Lock()
		filteredBase = lastMarks.Base
		marksMu.Unlock()
		if !slices.Equal(filteredBase, []string{file}) {
			t.Fatalf("code edit must appear in marks.base, got %v", filteredBase)
		}

		// Removed file counts as changed.
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		if ch, err := obs.ChangedBase(ctx); err != nil || !slices.Equal(ch, []string{file}) {
			t.Fatalf("removed file must count as changed: (%v, %v)", ch, err)
		}
	})

	t.Run("apply_answers_while_record_hashing_then_marks_clear", func(t *testing.T) {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "code.ts")
		initial := "export const x = 1;\n"
		if err := os.WriteFile(file, []byte(initial), 0o644); err != nil {
			t.Fatal(err)
		}
		// WatchBase may reach the first hash before Marks attaches. Keep
		// that signal latched, including across later rehashes.
		asked := make(chan struct{})
		notify := sync.OnceFunc(func() { close(asked) })
		release := make(chan struct{})
		resume := sync.OnceFunc(func() { close(release) })
		defer resume()
		code := NewBaseCodeChanges(BaseCodeChangesOptions{
			CodeOf: func(c context.Context, p string, b []byte) (string, error) {
				notify()
				<-release
				return CodeOf(c, p, b)
			},
		})
		backend := newFakePluginsBackend()
		obs := NewObservedPlugins(backend, NewPluginFailures(), code)
		defer obs.Close()

		if err := obs.WatchBase(ctx, map[string]string{file: BytesHash([]byte(initial))}); err != nil {
			t.Fatal(err)
		}
		var marksMu sync.Mutex
		var latest PluginMarks
		marksUpdated := make(chan struct{}, 4)
		_, mDetach, err := obs.Marks(ctx, func(m PluginMarks) {
			marksMu.Lock()
			latest = m
			marksMu.Unlock()
			select {
			case marksUpdated <- struct{}{}:
			default:
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		defer mDetach()

		select {
		case <-asked:
		case <-time.After(2 * time.Second):
			t.Fatal("base hash did not start")
		}
		if err := os.WriteFile(file, []byte("// comment only\n"+initial), 0o644); err != nil {
			t.Fatal(err)
		}
		// While record is held, Apply answers immediately with file in RestartNeeded.
		applied, err := obs.Apply(ctx, nil)
		if err != nil || !slices.Equal(applied.RestartNeeded, []string{file}) {
			t.Fatalf("expected file in RestartNeeded while hashing: (%+v, %v)", applied, err)
		}
		marksMu.Lock()
		pending := latest.Base
		marksMu.Unlock()
		if !slices.Equal(pending, []string{file}) {
			t.Fatalf("expected pending marks.base while hashing, got %v", pending)
		}
		resume()
		deadline := time.After(2 * time.Second)
		for {
			select {
			case <-marksUpdated:
				marksMu.Lock()
				cleared := len(latest.Base) == 0 && code.Records() > 0
				marksMu.Unlock()
				if cleared {
					return
				}
			case <-deadline:
				t.Fatal("marks.base not cleared after recording")
			}
		}
	})
}
