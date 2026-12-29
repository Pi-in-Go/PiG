package roamproviders

import (
	"context"
	"sync/atomic"
	"testing"
)

type fakeWatchableProvider struct {
	name   string
	models []ModelInfo
	stops  *atomic.Int32
}

func (f *fakeWatchableProvider) WatchProviderName(_ context.Context, onValue func(string)) func() {
	onValue(f.name)
	return func() { f.stops.Add(1) }
}

func (f *fakeWatchableProvider) WatchModels(_ context.Context, onValue func([]ModelInfo)) func() {
	onValue(f.models)
	return func() { f.stops.Add(1) }
}

// Ports apps/p4/plugins/providers/test/contract.web.test.ts.
func TestModelFollowManager(t *testing.T) {
	t.Run("keeps only current references when switching providers", func(t *testing.T) {
		var stops atomic.Int32
		mgr := NewModelFollowManager()
		defer mgr.Close()
		var last WatchableProviderModels
		for i := range 5 {
			r := &fakeWatchableProvider{
				name:   "p" + string(rune('0'+i)),
				models: []ModelInfo{{Model: ModelID("m"), Name: "M"}},
				stops:  &stops,
			}
			last = r
			mgr.Sync([]WatchableProviderModels{r})
		}
		if mgr.TrackedCount() != 1 {
			t.Fatalf("TrackedCount() = %d, want 1", mgr.TrackedCount())
		}
		if stops.Load() != 8 { // 4 replaced refs * 2 watches each
			t.Fatalf("stops = %d, want 8", stops.Load())
		}
		rows, ok := mgr.Rows(true, map[ProviderID]string{"p4": "Custom P4"}, []ProviderID{"p4"}, []WatchableProviderModels{last})
		if !ok || len(rows) != 1 || rows[0].Name != "Custom P4" || rows[0].ProviderName != "p4" {
			t.Fatalf("Rows = (%+v, %v)", rows, ok)
		}
	})

	t.Run("keeps staying reference watches and ends every watch on close", func(t *testing.T) {
		var stops atomic.Int32
		mgr := NewModelFollowManager()
		one := &fakeWatchableProvider{name: "One", models: []ModelInfo{{Model: "m1", Name: "M1"}}, stops: &stops}
		two := &fakeWatchableProvider{name: "Two", models: []ModelInfo{{Model: "m2", Name: "M2"}}, stops: &stops}

		mgr.Sync([]WatchableProviderModels{one})
		mgr.Sync([]WatchableProviderModels{one, two})
		if stops.Load() != 0 {
			t.Fatalf("staying reference watches stopped prematurely: %d", stops.Load())
		}
		if mgr.TrackedCount() != 2 {
			t.Fatalf("TrackedCount() = %d, want 2", mgr.TrackedCount())
		}
		// Incomplete returns false.
		if _, ok := mgr.Rows(false, map[ProviderID]string{}, []ProviderID{"p1", "p2"}, []WatchableProviderModels{one, two}); ok {
			t.Fatalf("expected Rows(complete=false) to return false")
		}
		// Fallback to providerName when names map omits the provider.
		rows, ok := mgr.Rows(true, map[ProviderID]string{"p1": "My One"}, []ProviderID{"p1", "p2"}, []WatchableProviderModels{one, two})
		if !ok || len(rows) != 2 || rows[0].Name != "My One" || rows[1].Name != "Two" {
			t.Fatalf("Rows = (%+v, %v)", rows, ok)
		}

		mgr.Close()
		if stops.Load() != 4 {
			t.Fatalf("stops after Close = %d, want 4", stops.Load())
		}
	})
}

func TestUseModelNotice(t *testing.T) {
	if _, show := UseModelNotice(nil, false, nil, true); show {
		t.Fatalf("loading models should suppress notice")
	}
	if _, show := UseModelNotice([]ProviderRows{}, true, nil, false); show {
		t.Fatalf("loading choice should suppress notice")
	}
	notice, show := UseModelNotice([]ProviderRows{}, true, nil, true)
	if !show || notice == "" {
		t.Fatalf("expected noModelsNotice when no providers offer models")
	}
	rows := []ProviderRows{{
		Provider:     "p1",
		Name:         "Anthropic",
		ProviderName: "Anthropic",
		Models:       []ModelInfo{{Model: "opus", Name: "Opus"}},
	}}
	if _, show := UseModelNotice(rows, true, nil, true); show {
		t.Fatalf("expected no notice when models are offered and choice is nil")
	}
	if _, show := UseModelNotice(rows, true, &ModelChoice{Provider: "p1", Model: "opus"}, true); show {
		t.Fatalf("expected no notice when choice is offered")
	}
	goneNotice, show := UseModelNotice(rows, true, &ModelChoice{Provider: "p1", Model: "sonnet"}, true)
	if !show || goneNotice == "" {
		t.Fatalf("expected modelGone notice when chosen model is gone")
	}
}
