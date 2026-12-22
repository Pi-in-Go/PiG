package control

import (
	"context"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// Ports apps/p4/plugins/control/test/plugins-object.test.ts.

type fakeBaseRuntime struct {
	marks     *base.FollowedValue[base.PluginMarks]
	discovery *base.FollowedValue[base.DiscoveryRows]
	failures  *base.FollowedValue[[]base.HostFailures]
	lastApply *base.FollowedValue[*base.ApplyRecord]

	supervised  bool
	recordBases atomic.Int64
	applies     atomic.Int64
	restarts    atomic.Int64
	onRestart   func()
}

func newFakeBaseRuntime(supervised bool) *fakeBaseRuntime {
	return &fakeBaseRuntime{
		marks: base.NewFollowedValue(base.PluginMarks{
			Dirty:   []base.PluginPath{},
			Install: []base.PluginPath{},
			Base:    []string{},
		}),
		discovery: base.NewFollowedValue(base.DiscoveryRows{
			Plugins:  []base.PluginRow{{Plugin: "a", Root: "/r", Facets: []string{"web"}}},
			Problems: []base.ProblemRow{},
		}),
		failures: base.NewFollowedValue([]base.HostFailures{
			{Host: base.RunningHost{Kind: "server"}, Failed: []base.FailedPlugin{}},
		}),
		lastApply:  base.NewFollowedValue[*base.ApplyRecord](nil),
		supervised: supervised,
	}
}

func (f *fakeBaseRuntime) IsSupervised() bool { return f.supervised }
func (f *fakeBaseRuntime) Restart() {
	f.restarts.Add(1)
	if f.onRestart != nil {
		f.onRestart()
	}
}
func (f *fakeBaseRuntime) Stop() {}
func (f *fakeBaseRuntime) Apply(_ context.Context) (ApplyOutcome, error) {
	seq := int(f.applies.Add(1))
	rec := base.ApplyRecord{
		Seq:           seq,
		AppliedAt:     base.EpochMs(seq),
		Steps:         []base.ApplyStepRecord{},
		RestartNeeded: []string{},
		Comparison:    base.BaseComparison{Kind: "compared"},
	}
	f.lastApply.Set(&rec)
	return ApplyOutcome{
		Comparison: rec.Comparison,
		Record:     rec,
	}, nil
}
func (f *fakeBaseRuntime) Plugins() base.PluginsView {
	return base.PluginsView{
		Marks:       f.marks,
		Discovery:   f.discovery,
		Failures:    f.failures,
		LastApply:   f.lastApply,
		RecordBases: func() { f.recordBases.Add(1) },
	}
}

func (f *fakeBaseRuntime) observers() map[string]int {
	return map[string]int{
		"marks":     f.marks.Observers(),
		"discovery": f.discovery.Observers(),
		"failures":  f.failures.Observers(),
		"lastApply": f.lastApply.Observers(),
	}
}

func openTempThingsWorld(t *testing.T) *things.World {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "things.db")
	w, err := things.OpenWorld(dbPath, things.StoreConfig{Now: func() int64 { return 1_700_000_000_000 }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

func TestPluginsObject(t *testing.T) {
	t.Run("owner_only_admission", func(t *testing.T) {
		w := openTempThingsWorld(t)
		leoID, err := w.CreatePerson("Leo", things.Source{Kind: "person", Person: w.MachineOwner()}, false)
		if err != nil {
			t.Fatal(err)
		}
		fb := newFakeBaseRuntime(false)
		po := NewPluginsObject(func() ServerControl { return fb }, ThingsOwnerGate(func() *things.World { return w }))

		for _, denied := range []base.P4Principal{
			{Kind: "person", Person: base.PersonId(leoID), Name: "Leo"},
			{Kind: "worker", Session: "s1"},
			{Kind: "server"},
		} {
			if _, err := po.Open(denied, 2); err == nil {
				t.Fatalf("expected principal %+v to be refused", denied)
			} else if ce, ok := data.IsChordError(err); !ok || ce.Code != data.CodeForbidden {
				t.Fatalf("expected forbidden for %+v, got %v", denied, err)
			}
		}

		owner := base.P4Principal{Kind: "person", Person: base.PersonId(w.MachineOwner())}
		h, err := po.Open(owner, 2)
		if err != nil {
			t.Fatalf("owner open failed: %v", err)
		}
		defer h.Release()
		if got := h.Failures().Value(); len(got) != 1 || got[0].Host.Kind != "server" || len(got[0].Failed) != 0 {
			t.Fatalf("Failures = %+v", got)
		}
	})

	t.Run("follows_base_values_live_and_detaches_on_release", func(t *testing.T) {
		w := openTempThingsWorld(t)
		fb := newFakeBaseRuntime(false)
		po := NewPluginsObject(func() ServerControl { return fb }, ThingsOwnerGate(func() *things.World { return w }))
		owner := base.P4Principal{Kind: "person", Person: base.PersonId(w.MachineOwner())}

		h1, err := po.Open(owner, 2)
		if err != nil {
			t.Fatal(err)
		}
		wantObs := map[string]int{"marks": 1, "discovery": 1, "failures": 1, "lastApply": 1}
		if !reflect.DeepEqual(fb.observers(), wantObs) {
			t.Fatalf("observers = %v, want %v", fb.observers(), wantObs)
		}
		if fb.recordBases.Load() != 1 {
			t.Fatalf("recordBases = %d, want 1", fb.recordBases.Load())
		}
		if got := h1.Plugins().Value(); len(got) != 1 || got[0].Plugin != "a" {
			t.Fatalf("Plugins = %+v", got)
		}

		// A second holder reuses the existing single attachment on each FollowedValue.
		h2, err := po.Open(owner, 2)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(fb.observers(), wantObs) {
			t.Fatalf("observers with 2 holders = %v, want %v", fb.observers(), wantObs)
		}

		fb.marks.Set(base.PluginMarks{Dirty: []base.PluginPath{"a"}, Install: []base.PluginPath{}, Base: []string{"/p4/src/app.ts"}})
		if !slices.Contains(h1.Marks().Value().Dirty, "a") || !slices.Equal(h1.Marks().Value().Base, []string{"/p4/src/app.ts"}) {
			t.Fatalf("Marks did not update live: %+v", h1.Marks().Value())
		}

		fb.failures.Set([]base.HostFailures{
			{Host: base.RunningHost{Kind: "server"}, Failed: []base.FailedPlugin{{Plugin: "a", Lines: []string{"a: broken"}}}},
		})
		if got := h1.Failures().Value(); len(got) != 1 || len(got[0].Failed) != 1 {
			t.Fatalf("Failures did not update live: %+v", got)
		}

		// Releasing the first holder keeps observers attached; releasing the last detaches all.
		h1.Release()
		if !reflect.DeepEqual(fb.observers(), wantObs) {
			t.Fatalf("observers after first release = %v, want %v", fb.observers(), wantObs)
		}
		h2.Release()
		zeroObs := map[string]int{"marks": 0, "discovery": 0, "failures": 0, "lastApply": 0}
		if !reflect.DeepEqual(fb.observers(), zeroObs) {
			t.Fatalf("observers after last release = %v, want %v", fb.observers(), zeroObs)
		}
	})

	t.Run("applies_through_base_and_arrives_as_last_apply", func(t *testing.T) {
		w := openTempThingsWorld(t)
		fb := newFakeBaseRuntime(false)
		po := NewPluginsObject(func() ServerControl { return fb }, ThingsOwnerGate(func() *things.World { return w }))
		owner := base.P4Principal{Kind: "person", Person: base.PersonId(w.MachineOwner())}
		h, err := po.Open(owner, 2)
		if err != nil {
			t.Fatal(err)
		}
		defer h.Release()

		seq, err := h.Apply(context.Background())
		if err != nil || seq != 1 {
			t.Fatalf("Apply = (%d, %v), want (1, nil)", seq, err)
		}
		if last := h.LastApply().Value(); last == nil || last.Seq != 1 {
			t.Fatalf("LastApply = %+v, want seq 1", last)
		}
		if fb.applies.Load() != 1 {
			t.Fatalf("applies = %d, want 1", fb.applies.Load())
		}
	})

	t.Run("unsupervised_restart_refused", func(t *testing.T) {
		w := openTempThingsWorld(t)
		fb := newFakeBaseRuntime(false)
		po := NewPluginsObject(func() ServerControl { return fb }, ThingsOwnerGate(func() *things.World { return w }))
		owner := base.P4Principal{Kind: "person", Person: base.PersonId(w.MachineOwner())}
		h, err := po.Open(owner, 2)
		if err != nil {
			t.Fatal(err)
		}
		defer h.Release()

		sup, err := h.Supervised()
		if err != nil || sup {
			t.Fatalf("Supervised = (%v, %v), want (false, nil)", sup, err)
		}
		if err := h.Restart(); err == nil {
			t.Fatal("expected Restart to be refused when unsupervised")
		} else if ce, ok := data.IsChordError(err); !ok || ce.Code != data.CodeUnavailable {
			t.Fatalf("expected unavailable, got %v", err)
		}
		if fb.restarts.Load() != 0 {
			t.Fatalf("restarts = %d, want 0", fb.restarts.Load())
		}
	})

	t.Run("supervised_restart_runs_after_return", func(t *testing.T) {
		w := openTempThingsWorld(t)
		fb := newFakeBaseRuntime(true)
		done := make(chan struct{})
		var once sync.Once
		fb.onRestart = func() { once.Do(func() { close(done) }) }

		po := NewPluginsObject(func() ServerControl { return fb }, ThingsOwnerGate(func() *things.World { return w }))
		owner := base.P4Principal{Kind: "person", Person: base.PersonId(w.MachineOwner())}
		h, err := po.Open(owner, 2)
		if err != nil {
			t.Fatal(err)
		}
		defer h.Release()

		sup, err := h.Supervised()
		if err != nil || !sup {
			t.Fatalf("Supervised = (%v, %v), want (true, nil)", sup, err)
		}
		if err := h.Restart(); err != nil {
			t.Fatalf("Restart failed: %v", err)
		}
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for supervised restart")
		}
		if fb.restarts.Load() != 1 {
			t.Fatalf("restarts = %d, want 1", fb.restarts.Load())
		}
	})

	t.Run("version_1_holder_binds_and_applies", func(t *testing.T) {
		w := openTempThingsWorld(t)
		fb := newFakeBaseRuntime(false)
		po := NewPluginsObject(func() ServerControl { return fb }, ThingsOwnerGate(func() *things.World { return w }))
		owner := base.P4Principal{Kind: "person", Person: base.PersonId(w.MachineOwner())}

		h, err := po.Open(owner, 1)
		if err != nil {
			t.Fatalf("Open v1 failed: %v", err)
		}
		defer h.Release()
		if h.Version() != 1 {
			t.Fatalf("Version = %d, want 1", h.Version())
		}
		if got := h.Failures().Value(); len(got) != 1 || got[0].Host.Kind != "server" {
			t.Fatalf("Failures = %+v", got)
		}
		seq, err := h.Apply(context.Background())
		if err != nil || seq != 1 {
			t.Fatalf("Apply v1 = (%d, %v)", seq, err)
		}
		if _, err := h.Supervised(); err == nil {
			t.Fatal("expected Supervised on v1 holder to fail with contract_mismatch")
		}
		if err := h.Restart(); err == nil {
			t.Fatal("expected Restart on v1 holder to fail with contract_mismatch")
		}
	})
}
