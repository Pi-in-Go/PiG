package roamproviders

import (
	"context"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
)

// ModelPickerToken is the web facet's component token (`pi.providers.model-picker`).
// Upstream: apps/p4/plugins/providers/contract.web.ts:75.
var ModelPickerToken = PluginID("model-picker")

// ModelPickerVariant controls the model picker's visual presentation.
// Upstream: apps/p4/plugins/providers/contract.web.ts:28.
type ModelPickerVariant string

const (
	PickerVariantField ModelPickerVariant = "field"
	PickerVariantGhost ModelPickerVariant = "ghost"
	PickerVariantRows  ModelPickerVariant = "rows"
)

// ModelPickerProps describes the inputs accepted by ModelPicker.
// Upstream: apps/p4/plugins/providers/contract.web.ts:34-62.
type ModelPickerProps struct {
	Models         []ProviderRows
	ModelsLoaded   bool
	Value          *ModelChoice
	OnChange       func(choice ModelChoice)
	OnNone         func()
	ReturnFocus    func()
	Variant        ModelPickerVariant
	AddProvidersAt base.WorkspaceId
}

// ModelPickerHandle represents the imperative handle exposed by ModelPicker.
// Upstream: apps/p4/plugins/providers/contract.web.ts:65-68.
type ModelPickerHandle struct {
	Open func()
}

// UseModelNotice returns the notice shown above a composer field when `choice`
// cannot answer among `models` (`noProviders` when none offered, `modelGone`
// when chosen model is no longer offered), or ("", false) when loading or valid.
// Upstream: apps/p4/plugins/providers/contract.web.ts:82-90.
func UseModelNotice(models []ProviderRows, modelsLoaded bool, choice *ModelChoice, choiceLoaded bool) (string, bool) {
	if !modelsLoaded || !choiceLoaded {
		return "", false
	}
	if choice == nil {
		if CheckModelOffer(models, nil) == OfferNone {
			noProviders, _ := Messages.T("noProviders")
			notice, err := Messages.T("noModelsNotice", noProviders)
			if err != nil {
				return noProviders + ". Messages get no answer until one does.", true
			}
			return notice, true
		}
		return "", false
	}
	if CheckModelOffer(models, choice) == OfferGone {
		notice, err := Messages.T("modelGone", string(choice.Model))
		if err != nil {
			return string(choice.Model) + " isn't offered here any more: messages get no answer until another model is chosen.", true
		}
		return notice, true
	}
	return "", false
}

// WatchableProviderModels represents one provider's ModelProviderModels handle
// watched on the page.
type WatchableProviderModels interface {
	WatchProviderName(ctx context.Context, onValue func(string)) (stop func())
	WatchModels(ctx context.Context, onValue func([]ModelInfo)) (stop func())
}

type followedState struct {
	name      string
	hasName   bool
	models    []ModelInfo
	hasModels bool
}

type watchEntry struct {
	cancel context.CancelFunc
}

// ModelFollowManager implements the page's watch-lifecycle rules (`useFollowed`
// and `useRows` in contract.web.ts:114-202):
//   - A reference that stays keeps its watches across renders.
//   - A reference that leaves has its watches stopped and its entry dropped.
//   - Unmounting stops every active watch.
//   - Rows are assembled only once `complete == true` and all current refs have
//     delivered both `providerName` and `models`, using `names[provider]` with
//     fallback to `providerName`.
type ModelFollowManager struct {
	mu       sync.Mutex
	watches  map[WatchableProviderModels]*watchEntry
	followed map[WatchableProviderModels]followedState
	closed   bool
}

// NewModelFollowManager constructs an empty ModelFollowManager.
func NewModelFollowManager() *ModelFollowManager {
	return &ModelFollowManager{
		watches:  make(map[WatchableProviderModels]*watchEntry),
		followed: make(map[WatchableProviderModels]followedState),
	}
}

// Sync updates the active watches to match `refs`. Staying refs keep their
// watches; departed refs are stopped and pruned.
// Upstream: apps/p4/plugins/providers/contract.web.ts:147-177.
func (m *ModelFollowManager) Sync(refs []WatchableProviderModels) {
	type pendingStart struct {
		ref    WatchableProviderModels
		entry  *watchEntry
		ctx    context.Context
		cancel context.CancelFunc
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}

	current := make(map[WatchableProviderModels]bool, len(refs))
	for _, r := range refs {
		if r != nil {
			current[r] = true
		}
	}

	var toCancel []*watchEntry
	for r, w := range m.watches {
		if current[r] {
			continue
		}
		toCancel = append(toCancel, w)
		delete(m.watches, r)
		delete(m.followed, r)
	}
	for r := range m.followed {
		if !current[r] {
			delete(m.followed, r)
		}
	}

	var toStart []pendingStart
	for _, r := range refs {
		if r == nil {
			continue
		}
		if _, ok := m.watches[r]; ok {
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		entry := &watchEntry{cancel: cancel}
		m.watches[r] = entry
		toStart = append(toStart, pendingStart{ref: r, entry: entry, ctx: ctx, cancel: cancel})
	}
	m.mu.Unlock()

	for _, w := range toCancel {
		w.cancel()
	}

	for _, s := range toStart {
		r, entry, ctx, baseCancel := s.ref, s.entry, s.ctx, s.cancel
		stopName := r.WatchProviderName(ctx, func(name string) {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.closed || m.watches[r] != entry {
				return
			}
			st := m.followed[r]
			st.name = name
			st.hasName = true
			m.followed[r] = st
		})
		stopModels := r.WatchModels(ctx, func(models []ModelInfo) {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.closed || m.watches[r] != entry {
				return
			}
			st := m.followed[r]
			copied := make([]ModelInfo, len(models))
			copy(copied, models)
			st.models = copied
			st.hasModels = true
			m.followed[r] = st
		})
		fullStop := func() {
			baseCancel()
			if stopName != nil {
				stopName()
			}
			if stopModels != nil {
				stopModels()
			}
		}
		m.mu.Lock()
		stillActive := !m.closed && m.watches[r] == entry
		if stillActive {
			entry.cancel = fullStop
		}
		m.mu.Unlock()
		if !stillActive {
			fullStop()
		}
	}
}

// TrackedCount returns the number of currently followed provider references.
func (m *ModelFollowManager) TrackedCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.watches)
}

// Rows builds ProviderRows from `providers`, `names`, `complete`, and `refs` once
// `complete` is true and every ref has reported both `providerName` and `models`.
// Upstream: apps/p4/plugins/providers/contract.web.ts:114-134.
func (m *ModelFollowManager) Rows(
	complete bool,
	names map[ProviderID]string,
	providersList []ProviderID,
	refs []WatchableProviderModels,
) ([]ProviderRows, bool) {
	if !complete || names == nil || len(refs) < len(providersList) {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	rows := make([]ProviderRows, 0, len(providersList))
	for i, pid := range providersList {
		ref := refs[i]
		if ref == nil {
			return nil, false
		}
		st, ok := m.followed[ref]
		if !ok || !st.hasName || !st.hasModels {
			return nil, false
		}
		displayName := st.name
		if n, has := names[pid]; has && n != "" {
			displayName = n
		}
		models := make([]ModelInfo, len(st.models))
		copy(models, st.models)
		rows = append(rows, ProviderRows{
			Provider:     pid,
			Name:         displayName,
			ProviderName: st.name,
			Models:       models,
		})
	}
	return rows, true
}

// Close stops every active watch (mirroring component unmount).
// Upstream: apps/p4/plugins/providers/contract.web.ts:179-185.
func (m *ModelFollowManager) Close() {
	m.mu.Lock()
	m.closed = true
	toCancel := make([]*watchEntry, 0, len(m.watches))
	for r, w := range m.watches {
		toCancel = append(toCancel, w)
		delete(m.watches, r)
	}
	clear(m.followed)
	m.mu.Unlock()
	for _, w := range toCancel {
		w.cancel()
	}
}

// ensure mentions import stays used even if refactored; no-op type check.
var _ = mentions.SourceMax
