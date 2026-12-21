package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// ModelChoice identifies one chosen model on a model provider.
type ModelChoice struct {
	Provider ProviderID
	Model    ModelID
}

// WorkerSessionSettings is the subset of SessionSettings read by ModelsInUse.
// Upstream: apps/p4/plugins/providers/models-in-use.ts:452-459.
type WorkerSessionSettings struct {
	Model         *ModelChoice
	Conversations map[string]*ModelChoice
}

// InterfaceHeld represents a model provider thing held on a session worker.
// Upstream: apps/p4/plugins/providers/held-provider.ts:30.
type InterfaceHeld struct {
	Thing        ProviderID
	Kind         string
	ProviderName string
	Granted      map[string]bool
	Authorize    func(ctx context.Context) (*ai.AuthResult, error)
}

// ProviderSource supplies a held provider's live model definitions and lazy request code.
// Upstream: apps/p4/plugins/providers/held-provider.ts:22-27.
type ProviderSource struct {
	Models func(provider ProviderID) []*ai.Model
	Code   func(kind string) (*ai.ModelsProvider, error)
}

// HeldProvider adapts a held ModelProviderV1 thing into an ai.ModelsProvider
// keyed by the thing's ID, loading request code lazily on first request,
// restoring pi-ai's provider id while keeping the auth-resolved BaseURL, and
// refusing any model no longer held.
// Upstream: apps/p4/plugins/providers/held-provider.ts:30-75.
func HeldProvider(held *InterfaceHeld, source ProviderSource) *ai.ModelsProvider {
	thing := held.Thing
	kind := held.Kind
	name := held.ProviderName

	later := func(
		ctx context.Context,
		model *ai.Model,
		run func(provider *ai.ModelsProvider, restored *ai.Model) (*ai.AssistantMessageEventStream, error),
	) (*ai.AssistantMessageEventStream, error) {
		return ai.LazyStream(ctx, model, func(_ context.Context) (*ai.AssistantMessageEventStream, error) {
			p, err := source.Code(kind)
			if err != nil {
				return nil, err
			}
			var now *ai.Model
			for _, m := range source.Models(thing) {
				if m.ID == model.ID {
					now = m
					break
				}
			}
			if now == nil {
				return nil, NotOfferedError(thing, ModelID(model.ID))
			}
			// Clone and restore pi-ai's provider ID while keeping the request's BaseURL
			// (which pi-ai's auth resolution may have laid over the model, e.g. Copilot proxy).
			restored := *now
			restored.ProviderMeta.ProviderID = p.ID
			restored.ProviderMeta.BaseURL = model.ProviderMeta.BaseURL
			return run(p, &restored)
		}), nil
	}

	return &ai.ModelsProvider{
		ID:   string(thing),
		Name: name,
		Auth: ai.ProviderAuth{
			APIKey: &ai.APIKeyAuth{
				Name: name,
				Resolve: func(ctx context.Context, _ ai.APIKeyAuthInput) (*ai.AuthResult, error) {
					if held.Authorize == nil {
						return nil, nil
					}
					return held.Authorize(ctx)
				},
			},
		},
		GetModels: func() ([]*ai.Model, error) {
			return source.Models(thing), nil
		},
		Stream: func(ctx context.Context, model *ai.Model, tc ai.TranscriptContext, opts ai.StreamOptions) (*ai.AssistantMessageEventStream, error) {
			return later(ctx, model, func(p *ai.ModelsProvider, restored *ai.Model) (*ai.AssistantMessageEventStream, error) {
				if p.Stream == nil {
					return nil, fmt.Errorf("providers: %s has no stream implementation", p.ID)
				}
				return p.Stream(ctx, restored, tc, opts)
			})
		},
		StreamSimple: func(ctx context.Context, model *ai.Model, tc ai.TranscriptContext, opts ai.StreamOptions) (*ai.AssistantMessageEventStream, error) {
			return later(ctx, model, func(p *ai.ModelsProvider, restored *ai.Model) (*ai.AssistantMessageEventStream, error) {
				if p.StreamSimple == nil {
					return nil, fmt.Errorf("providers: %s has no streamSimple implementation", p.ID)
				}
				return p.StreamSimple(ctx, restored, tc, opts)
			})
		},
	}
}

// WorkerSessionHost is the minimal session-worker host interface used by ModelsInUse.
type WorkerSessionHost interface {
	SessionID() base.SessionId
	Hold(ctx context.Context, typ *contracts.Contract, params *delta.JsonObject) (*host.Reference, error)
}

type attachedSession struct {
	ref       *host.Reference
	ctx       context.Context
	session   WorkerSessionHost
	providers []ProviderID
	hasProvs  bool
	complete  bool
}

type fetchedDef struct {
	model *ai.Model
	rows  int
}

type workerProviderState struct {
	offered     map[ModelID]bool
	hasOffered  bool
	seen        []ModelInfo
	hasSeen     bool
	rows        int
	stop        context.CancelFunc
	definitions map[ModelID]fetchedDef
	fetching    map[ModelID]int
	refused     map[ModelID]int
	list        []*ai.Model
}

type cachedHeldProvider struct {
	held     *InterfaceHeld
	provider *ai.ModelsProvider
}

type loadedCodeSlot struct {
	done chan struct{}
	val  *ai.ModelsProvider
	err  error
}

// ModelsInUse reconciles the session's named models against SessionModels and
// ModelProviderModels on a session worker, fencing fetches by hold/state/rows,
// dropping revoked models immediately, and exposing a ready barrier.
// Upstream: apps/p4/plugins/providers/models-in-use.ts:82-429.
type ModelsInUse struct {
	settings func() *WorkerSessionSettings
	code     func(kind string) (*ModelProviderRequests, bool)
	onError  func(label string, err error)

	mu        sync.Mutex
	held      *attachedSession
	named     map[ProviderID]map[ModelID]bool
	states    map[ProviderID]*workerProviderState
	loaded    map[*ModelProviderRequests]*loadedCodeSlot
	providers map[ProviderID]cachedHeldProvider
	listeners map[int]func()
	nextLisID int
	waiters   map[chan struct{}]struct{}
}

// NewModelsInUse creates a ModelsInUse reconciler.
func NewModelsInUse(
	settings func() *WorkerSessionSettings,
	code func(kind string) (*ModelProviderRequests, bool),
	onError ...func(label string, err error),
) *ModelsInUse {
	errFn := func(string, error) {}
	if len(onError) > 0 && onError[0] != nil {
		errFn = onError[0]
	}
	return &ModelsInUse{
		settings:  settings,
		code:      code,
		onError:   errFn,
		named:     make(map[ProviderID]map[ModelID]bool),
		states:    make(map[ProviderID]*workerProviderState),
		loaded:    make(map[*ModelProviderRequests]*loadedCodeSlot),
		providers: make(map[ProviderID]cachedHeldProvider),
		listeners: make(map[int]func()),
		waiters:   make(map[chan struct{}]struct{}),
	}
}

// Attach holds SessionModels for session until ctx is cancelled, following its
// providers and complete state.
// Upstream: apps/p4/plugins/providers/models-in-use.ts:113-133.
func (m *ModelsInUse) Attach(ctx context.Context, session WorkerSessionHost) error {
	ref, err := session.Hold(ctx, SessionModels, delta.JsonObjectOf("session", string(session.SessionID())))
	if err != nil {
		return err
	}
	att := &attachedSession{
		ref:     ref,
		ctx:     ctx,
		session: session,
	}
	m.mu.Lock()
	m.held = att
	for _, st := range m.states {
		m.unfollowLocked(st)
	}
	m.mu.Unlock()

	go func() {
		<-ctx.Done()
		m.mu.Lock()
		if m.held == att {
			m.held = nil
			for _, st := range m.states {
				m.unfollowLocked(st)
			}
		}
		m.mu.Unlock()
		ref.Release()
	}()

	// Read initial values synchronously before returning from Attach. Read `complete`
	// before `providers` (and only trust `complete=true` when it was observed alongside
	// the matching `providers` snapshot) so Ready() cannot observe `complete=true` with
	// an earlier `providers=[]` snapshot.
	if pv, err := ref.Member("providers").Value(); err == nil {
		arr, _ := pv.([]any)
		provs := make([]ProviderID, 0, len(arr))
		for _, item := range arr {
			if s, ok := item.(string); ok {
				provs = append(provs, ProviderID(s))
			}
		}
		m.mu.Lock()
		if m.held == att {
			att.providers = provs
			att.hasProvs = true
		}
		m.mu.Unlock()
	}
	if cv, err := ref.Member("complete").Value(); err == nil {
		c, _ := cv.(bool)
		// Re-read providers after observing complete=true so we never pair a newer
		// complete=true with an older empty providers snapshot.
		if c {
			if pv, perr := ref.Member("providers").Value(); perr == nil {
				arr, _ := pv.([]any)
				provs := make([]ProviderID, 0, len(arr))
				for _, item := range arr {
					if s, ok := item.(string); ok {
						provs = append(provs, ProviderID(s))
					}
				}
				m.mu.Lock()
				if m.held == att {
					att.providers = provs
					att.hasProvs = true
				}
				m.mu.Unlock()
			}
		}
		m.mu.Lock()
		if m.held == att {
			att.complete = c
		}
		m.mu.Unlock()
	}
	m.Sync()

	go m.watchMember(ctx, ref.Member("providers"), func(v delta.JsonValue) {
		arr, _ := v.([]any)
		provs := make([]ProviderID, 0, len(arr))
		for _, item := range arr {
			if s, ok := item.(string); ok {
				provs = append(provs, ProviderID(s))
			}
		}
		m.mu.Lock()
		if m.held == att {
			att.providers = provs
			att.hasProvs = true
		}
		m.mu.Unlock()
		m.Sync()
	})
	go m.watchMember(ctx, ref.Member("complete"), func(v delta.JsonValue) {
		c, _ := v.(bool)
		if c {
			// Refresh providers synchronously when complete flips to true so Ready()
			// never observes complete=true before the providers watcher delivers the
			// updated providers list from the same publish.
			if pv, perr := ref.Member("providers").Value(); perr == nil {
				arr, _ := pv.([]any)
				provs := make([]ProviderID, 0, len(arr))
				for _, item := range arr {
					if s, ok := item.(string); ok {
						provs = append(provs, ProviderID(s))
					}
				}
				m.mu.Lock()
				if m.held == att {
					att.providers = provs
					att.hasProvs = true
				}
				m.mu.Unlock()
			}
		}
		m.mu.Lock()
		if m.held == att {
			att.complete = c
		}
		m.mu.Unlock()
		m.Sync()
	})
	return nil
}

// Sync reconciles held definitions against current settings, SessionModels, and provider rows.
// Upstream: apps/p4/plugins/providers/models-in-use.ts:139-160.
func (m *ModelsInUse) Sync() {
	choices := choicesOfSettings(m.settings())

	m.mu.Lock()
	for _, c := range choices {
		set := m.named[c.Provider]
		if set == nil {
			set = make(map[ModelID]bool)
			m.named[c.Provider] = set
		}
		set[c.Model] = true
	}
	att := m.held
	changed := false
	if att != nil && att.hasProvs {
		listed := make(map[ProviderID]bool, len(att.providers))
		for _, p := range att.providers {
			listed[p] = true
		}
		for prov, st := range m.states {
			if listed[prov] {
				continue
			}
			m.unfollowLocked(st)
			delete(m.states, prov)
			if len(st.definitions) > 0 {
				changed = true
			}
		}
		for prov, models := range m.named {
			if listed[prov] {
				if m.reconcileLocked(att, prov, models) {
					changed = true
				}
			}
		}
	}
	var listeners []func()
	if changed {
		listeners = make([]func(), 0, len(m.listeners))
		for _, fn := range m.listeners {
			listeners = append(listeners, fn)
		}
	}
	waiters := m.drainWaitersLocked()
	m.mu.Unlock()

	for _, fn := range listeners {
		fn()
	}
	for _, ch := range waiters {
		close(ch)
	}
}

// Provider returns the cached ai.ModelsProvider for held.
func (m *ModelsInUse) Provider(held *InterfaceHeld) *ai.ModelsProvider {
	m.mu.Lock()
	defer m.mu.Unlock()
	if known, ok := m.providers[held.Thing]; ok && known.held == held {
		return known.provider
	}
	p := HeldProvider(held, ProviderSource{
		Models: m.Models,
		Code:   m.loadCode,
	})
	m.providers[held.Thing] = cachedHeldProvider{held: held, provider: p}
	return p
}

// Keep drops cached providers not present in usable.
func (m *ModelsInUse) Keep(usable []*InterfaceHeld) {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := make(map[ProviderID]cachedHeldProvider, len(usable))
	for _, h := range usable {
		if known, ok := m.providers[h.Thing]; ok {
			kept[h.Thing] = known
		}
	}
	m.providers = kept
}

// Models returns the fetched model definitions for provider (cached slice until changed).
func (m *ModelsInUse) Models(provider ProviderID) []*ai.Model {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.states[provider]
	if st == nil {
		return nil
	}
	if st.list == nil {
		st.list = make([]*ai.Model, 0, len(st.definitions))
		for _, d := range st.definitions {
			st.list = append(st.list, d.model)
		}
	}
	return st.list
}

// SessionModelsRef returns the currently held SessionModels reference, or nil.
func (m *ModelsInUse) SessionModelsRef() *host.Reference {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.held == nil {
		return nil
	}
	return m.held.ref
}

// Listen registers a callback invoked whenever definitions change; returns an unsubscribe func.
func (m *ModelsInUse) Listen(refresh func()) func() {
	m.mu.Lock()
	id := m.nextLisID
	m.nextLisID++
	m.listeners[id] = refresh
	m.mu.Unlock()
	return func() {
		m.mu.Lock()
		delete(m.listeners, id)
		m.mu.Unlock()
	}
}

// Ready blocks until SessionModels is complete and every named model of a listed
// provider is defined, refused, or not offered; on ctx cancellation returns
// p4.providers.loading naming the still-loading providers among usable.
// Upstream: apps/p4/plugins/providers/models-in-use.ts:205-222.
func (m *ModelsInUse) Ready(ctx context.Context, usable []*InterfaceHeld) error {
	m.Sync()
	for {
		m.mu.Lock()
		if m.isReadyLocked() {
			m.mu.Unlock()
			return nil
		}
		ch := make(chan struct{})
		m.waiters[ch] = struct{}{}
		m.mu.Unlock()

		select {
		case <-ch:
		case <-ctx.Done():
			m.mu.Lock()
			delete(m.waiters, ch)
			var loading []ProviderID
			for _, h := range usable {
				if m.isLoadingLocked(h.Thing) {
					loading = append(loading, h.Thing)
				}
			}
			m.mu.Unlock()
			names := make([]string, len(loading))
			for i, id := range loading {
				names[i] = string(id)
			}
			return LoadingError(
				fmt.Sprintf("providers: the models of %s are still loading", strings.Join(names, ", ")),
				loading,
			)
		}
	}
}

func (m *ModelsInUse) reconcileLocked(att *attachedSession, provider ProviderID, models map[ModelID]bool) bool {
	st := m.states[provider]
	if st == nil {
		st = &workerProviderState{
			definitions: make(map[ModelID]fetchedDef),
			fetching:    make(map[ModelID]int),
			refused:     make(map[ModelID]int),
		}
		m.states[provider] = st
	}
	if st.stop == nil {
		m.followProviderLocked(att, provider, st)
	}
	if !st.hasOffered {
		return false
	}
	changed := false
	for model := range models {
		if !st.offered[model] {
			if _, ok := st.definitions[model]; ok {
				delete(st.definitions, model)
				changed = true
			}
			continue
		}
		if d, ok := st.definitions[model]; ok && d.rows == st.rows {
			continue
		}
		if r, ok := st.fetching[model]; ok && r == st.rows {
			continue
		}
		if r, ok := st.refused[model]; ok && r == st.rows {
			continue
		}
		m.fetchLocked(att, provider, st, model)
	}
	if changed {
		st.list = nil
	}
	return changed
}

func (m *ModelsInUse) fetchLocked(att *attachedSession, provider ProviderID, st *workerProviderState, model ModelID) {
	rowsGen := st.rows
	st.fetching[model] = rowsGen
	go func() {
		found, err := att.ref.Call("definition", delta.JsonObjectOf(
			"provider", string(provider),
			"model", string(model),
		), att.ctx)

		m.mu.Lock()
		isCurrent := m.held == att && m.states[provider] == st && st.fetching[model] == rowsGen
		if !isCurrent {
			m.mu.Unlock()
			return
		}
		delete(st.fetching, model)
		if err != nil {
			m.onError(fmt.Sprintf("providers: the definition of %s (%s)", model, provider), err)
			if IsPluginError(err, NotOfferedCode) {
				st.refused[model] = rowsGen
				m.mu.Unlock()
				m.Sync()
				return
			}
			waiters := m.drainWaitersLocked()
			m.mu.Unlock()
			for _, ch := range waiters {
				close(ch)
			}
			return
		}
		if st.rows == rowsGen && st.offered[model] {
			parsed, parseErr := ModelDefinitionFromDelta(found)
			if parseErr == nil && parsed != nil {
				parsed.ProviderMeta.ProviderID = string(provider)
				st.definitions[model] = fetchedDef{model: parsed, rows: rowsGen}
				st.list = nil
				listeners := make([]func(), 0, len(m.listeners))
				for _, fn := range m.listeners {
					listeners = append(listeners, fn)
				}
				waiters := m.drainWaitersLocked()
				m.mu.Unlock()
				for _, fn := range listeners {
					fn()
				}
				for _, ch := range waiters {
					close(ch)
				}
				return
			}
		}
		m.mu.Unlock()
		m.Sync()
	}()
}

func (m *ModelsInUse) followProviderLocked(att *attachedSession, provider ProviderID, st *workerProviderState) {
	fctx, cancel := context.WithCancel(att.ctx)
	st.stop = cancel
	st.hasOffered = false
	st.offered = nil
	go func() {
		ref, err := att.session.Hold(fctx, ModelProviderModels, delta.JsonObjectOf("provider", string(provider)))
		if err != nil {
			return
		}
		defer ref.Release()
		m.watchMember(fctx, ref.Member("models"), func(v delta.JsonValue) {
			arr, _ := v.([]any)
			infos := make([]ModelInfo, 0, len(arr))
			offered := make(map[ModelID]bool, len(arr))
			for _, item := range arr {
				if info, ok := ModelInfoFromJSON(item); ok {
					infos = append(infos, info)
					offered[info.Model] = true
				}
			}
			m.mu.Lock()
			if m.states[provider] == st {
				if !st.hasSeen || !sameModelInfoRows(st.seen, infos) {
					st.seen = infos
					st.hasSeen = true
					st.rows++
				}
				st.offered = offered
				st.hasOffered = true
			}
			m.mu.Unlock()
			m.Sync()
		})
	}()
}

func (m *ModelsInUse) unfollowLocked(st *workerProviderState) {
	if st.stop != nil {
		st.stop()
		st.stop = nil
	}
	st.offered = nil
	st.hasOffered = false
	clear(st.fetching)
}

func (m *ModelsInUse) isReadyLocked() bool {
	att := m.held
	if att == nil || !att.hasProvs || !att.complete {
		return false
	}
	listed := make(map[ProviderID]bool, len(att.providers))
	for _, p := range att.providers {
		listed[p] = true
	}
	for _, c := range choicesOfSettings(m.settings()) {
		if !listed[c.Provider] {
			continue
		}
		st := m.states[c.Provider]
		if st == nil || !st.hasOffered {
			return false
		}
		if !st.offered[c.Model] {
			continue
		}
		if d, ok := st.definitions[c.Model]; ok && d.rows == st.rows {
			continue
		}
		if r, ok := st.refused[c.Model]; ok && r == st.rows {
			continue
		}
		return false
	}
	return true
}

func (m *ModelsInUse) isLoadingLocked(provider ProviderID) bool {
	if m.held == nil || !slices.Contains(m.held.providers, provider) {
		return true
	}
	st := m.states[provider]
	if st == nil || !st.hasOffered {
		return true
	}
	for _, c := range choicesOfSettings(m.settings()) {
		if c.Provider != provider || !st.offered[c.Model] {
			continue
		}
		if d, ok := st.definitions[c.Model]; ok && d.rows == st.rows {
			continue
		}
		if r, ok := st.refused[c.Model]; ok && r == st.rows {
			continue
		}
		return true
	}
	return false
}

func (m *ModelsInUse) drainWaitersLocked() []chan struct{} {
	if len(m.waiters) == 0 {
		return nil
	}
	out := make([]chan struct{}, 0, len(m.waiters))
	for ch := range m.waiters {
		out = append(out, ch)
	}
	clear(m.waiters)
	return out
}

func (m *ModelsInUse) watchMember(ctx context.Context, member *host.ReferenceMember, onVal func(delta.JsonValue)) {
	w, err := member.Watch(ctx)
	if err != nil {
		return
	}
	defer func() { _, _ = w.Stop() }()
	if ctx.Err() != nil {
		return
	}
	// Deliver initial value BEFORE starting the callback so a later value delivered
	// by w.Start cannot be overwritten by a stale w.Value().
	onVal(w.Value())
	if !chord.StartUnlessEnded(func() {
		w.Start(func(_ context.Context, call chord.WatchCall[delta.JsonValue]) error {
			if call.Kind == chord.WatchCallValue {
				onVal(call.Value)
			}
			return nil
		})
	}) {
		return
	}
	<-ctx.Done()
}

func (m *ModelsInUse) loadCode(kind string) (*ai.ModelsProvider, error) {
	entry, ok := m.code(kind)
	if !ok || entry == nil {
		return nil, NoCodeError(kind)
	}
	m.mu.Lock()
	slot, exists := m.loaded[entry]
	if exists {
		m.mu.Unlock()
		<-slot.done
		return slot.val, slot.err
	}
	slot = &loadedCodeSlot{done: make(chan struct{})}
	m.loaded[entry] = slot
	m.mu.Unlock()

	p, err := entry.Load()
	if err != nil || p == nil {
		if err == nil {
			err = fmt.Errorf("providers: code loader returned nil for %s", kind)
		}
		slot.err = err
		m.mu.Lock()
		if m.loaded[entry] == slot {
			delete(m.loaded, entry)
		}
		m.mu.Unlock()
	} else {
		slot.val = p
	}
	close(slot.done)
	return slot.val, slot.err
}

func sameModelInfoRows(a, b []ModelInfo) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func choicesOfSettings(settings *WorkerSessionSettings) []ModelChoice {
	if settings == nil {
		return nil
	}
	var out []ModelChoice
	if settings.Model != nil {
		out = append(out, *settings.Model)
	}
	for _, c := range settings.Conversations {
		if c != nil {
			out = append(out, *c)
		}
	}
	return out
}

// ModelsListTool describes the worker agent tool `models_list` (namespace `models`, replay: safe).
// Upstream: apps/p4/plugins/providers/tools.ts:12-30.
type ModelsListTool struct {
	Name        string
	Namespace   string
	Description string
	Replay      string
	Parameters  contracts.Schema
	Output      contracts.Schema
	Execute     func(ctx context.Context, query *string) (text string, rows []ProviderRows, err error)
}

// NewModelsListTool constructs the `models_list` tool bound to inUse.
// Upstream: apps/p4/plugins/providers/tools.ts:12-30.
func NewModelsListTool(inUse *ModelsInUse) ModelsListTool {
	return ModelsListTool{
		Name:      "models_list",
		Namespace: "models",
		Description: "Lists the models you may use, grouped by model provider: each provider's id (`provider`) and `providerName` and " +
			"its models (`model`, `name`, `reasoning`, `contextWindow`, `cost` per million tokens). `query` filters by provider " +
			"and model name, each word a prefix.",
		Replay:     "safe",
		Parameters: contracts.Obj(contracts.Prop("query", contracts.Opt(contracts.Str(contracts.Max(200))))),
		Output:     contracts.Arr(ProviderRowsSchema),
		Execute: func(ctx context.Context, query *string) (string, []ProviderRows, error) {
			ref := inUse.SessionModelsRef()
			if ref == nil {
				return "", nil, LoadingError("providers: the session's models are still loading", nil)
			}
			args := delta.NewJsonObject(1)
			if query != nil {
				if len(*query) > 200 {
					return "", nil, InvalidArgsError("providers: query exceeds 200 characters")
				}
				args.Set("query", *query)
			}
			raw, err := ref.Call("list", args, ctx)
			if err != nil {
				return "", nil, err
			}
			arr, _ := raw.([]any)
			rows := make([]ProviderRows, 0, len(arr))
			for _, item := range arr {
				if pr, ok := ProviderRowsFromJSON(item); ok {
					rows = append(rows, pr)
				}
			}
			encoded, err := json.Marshal(rows)
			if err != nil {
				return "", nil, err
			}
			return string(encoded), rows, nil
		},
	}
}

// WorkerHarnessPart is the ModelProviderV1 interface part contributed on a session worker.
// Upstream: apps/p4/plugins/providers/worker.ts:38-49.
type WorkerHarnessPart struct {
	NamespaceName        string
	NamespaceDescription string
	Tools                []ModelsListTool
	Providers            []*ai.ModelsProvider
	Again                func(refresh func()) func()
	Effect               func(ctx context.Context, session WorkerSessionHost) error
	Ready                func(ctx context.Context) error
}

// ServeWorkerFacet serves the ModelProviderCode registry on h and contributes
// lazy request-code loaders for all 43 built-in model provider kinds.
// Upstream: apps/p4/plugins/providers/worker.ts:17-58.
func ServeWorkerFacet(h host.FacetHost, self host.FacetSelf) error {
	if err := h.Serve(
		base.EraseRegistry(ModelProviderCode),
		registries.RegistryProvider[[]ModelProviderRequests, *OrderedMap[string, TableItem[ModelProviderRequests]]]{
			Compose: FirstByKey(func(e ModelProviderRequests) string { return e.Kind }),
		}.Erase(),
		host.ServeOptions{},
	); err != nil {
		return err
	}
	entries := make([]ModelProviderRequests, len(BuiltInModelProviders))
	for i, kind := range BuiltInModelProviders {
		ptype := ProviderTypeOf(BuiltInProviders[i])
		entries[i] = ModelProviderRequests{
			Kind: kind.Name,
			Load: BuiltInLoader(ptype),
		}
	}
	return self.Contribute(base.EraseRegistry(ModelProviderCode), entries)
}

// BuildWorkerHarnessPart constructs the ModelProviderV1 interface harness part
// for a set of held model provider things on a session worker.
// Upstream: apps/p4/plugins/providers/worker.ts:38-49.
func BuildWorkerHarnessPart(
	inUse *ModelsInUse,
	code *OrderedMap[string, TableItem[ModelProviderRequests]],
	things []*InterfaceHeld,
) WorkerHarnessPart {
	usable := make([]*InterfaceHeld, 0, len(things))
	for _, held := range things {
		if held != nil && held.Granted["use"] && code.Has(held.Kind) {
			usable = append(usable, held)
		}
	}
	inUse.Keep(usable)
	provs := make([]*ai.ModelsProvider, len(usable))
	for i, held := range usable {
		provs[i] = inUse.Provider(held)
	}
	return WorkerHarnessPart{
		NamespaceName:        "models",
		NamespaceDescription: "The models this session's agents may use.",
		Tools:                []ModelsListTool{NewModelsListTool(inUse)},
		Providers:            provs,
		Again:                inUse.Listen,
		Effect:               inUse.Attach,
		Ready:                func(ctx context.Context) error { return inUse.Ready(ctx, usable) },
	}
}
