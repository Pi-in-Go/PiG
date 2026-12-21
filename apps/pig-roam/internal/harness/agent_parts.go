package harness

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/env"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// PartsMap is the composed ThingHarnessParts table by kind name.
type PartsMap = map[string]registries.TableItem[ThingHarness]

// InterfacePartsMap is the composed InterfaceHarnessParts table by interface name.
type InterfacePartsMap = map[string][]registries.TableItem[InterfaceHarness]

// PluginsMap is the composed HarnessPlugins table by extension name.
type PluginsMap = map[string]registries.TableItem[HarnessPluginExtension]

type partReadiness struct {
	done     *Completion
	cancel   context.CancelFunc
	settings any
}

type partEffect struct {
	part   uintptr
	ran    bool
	done   *Completion
	cancel context.CancelFunc
}

type givenPart struct {
	things    []HeldThing
	part      KindPart
	partKey   uintptr
	result    HarnessPart
	extension *durable.Extension
	full      *durable.Extension
	stop      func()
	readiness *partReadiness
}

type partInputs struct {
	holding    *Holding
	parts      PartsMap
	interfaces InterfacePartsMap
}

type wantedPart struct {
	part   KindPart
	things []HeldThing
}

type providerEntry struct {
	kind      string
	providers []*ai.ModelsProvider
}

// AgentParts manages ThingHarnessParts & InterfaceHarnessParts over HeldThings,
// composes Models providers (first-wins), selects Env(), and tracks readiness/effects/again
// (apps/p4/plugins/harness/agent-parts.ts:94).
type AgentParts struct {
	mu               sync.Mutex
	installs         *Installs
	session          HarnessSession
	effects          HarnessEffects
	ctx              context.Context
	models           durable.Models
	composed         func()
	onReport         func(key, why string, err error)
	given            map[string]*givenPart
	givenOrder       []string
	plugins          PluginsMap
	installedPlugins map[*durable.Extension]*durable.Extension
	inputs           *partInputs
	applied          *partInputs
	stale            map[string]*givenPart
	applying         bool
	closed           bool
	generation       uint64
	running          map[string]*partEffect
	starting         []*givenPart
	providers        []providerEntry
	reported         map[string]bool
}

// NewAgentParts constructs an AgentParts manager and installs own.Before, plugins, and own.After
// (apps/p4/plugins/harness/agent-parts.ts:135).
func NewAgentParts(
	registry durableharness.Registry,
	session HarnessSession,
	own OwnExtensions,
	plugins PluginsMap,
	effects HarnessEffects,
	composed func(),
	ctx context.Context,
	onReport func(key, why string, err error),
) *AgentParts {
	ap := &AgentParts{
		session:          session,
		effects:          effects,
		ctx:              ctx,
		models:           ai.CreateModels(),
		composed:         composed,
		onReport:         onReport,
		given:            make(map[string]*givenPart),
		plugins:          make(PluginsMap),
		installedPlugins: make(map[*durable.Extension]*durable.Extension),
		stale:            make(map[string]*givenPart),
		running:          make(map[string]*partEffect),
		reported:         make(map[string]bool),
	}
	ap.installs = NewInstalls(registry, own, func(source InstallSource, name string, why string, err error) {
		key := name
		if source != SourceKind {
			key = string(source) + " " + name
		}
		ap.reportLocked(key, why, err)
	})
	beforeChanges := make([]InstallChange, 0, len(own.Before))
	for _, ext := range own.Before {
		if ext != nil {
			beforeChanges = append(beforeChanges, InstallChange{Name: ext.Name, Extension: ext})
		}
	}
	ap.installs.Change(SourceOwn, beforeChanges)
	ap.Plugins(plugins)
	afterChanges := make([]InstallChange, 0, len(own.After))
	for _, ext := range own.After {
		if ext != nil {
			afterChanges = append(afterChanges, InstallChange{Name: ext.Name, Extension: ext})
		}
	}
	ap.installs.Change(SourceOwn, afterChanges)
	return ap
}

// Generation counts each new set of gives and each effect started (apps/p4/plugins/harness/agent-parts.ts:160).
func (ap *AgentParts) Generation() uint64 {
	ap.mu.Lock()
	g := ap.generation
	ap.mu.Unlock()
	return g
}

// Models returns the current composed Models (apps/p4/plugins/harness/agent-parts.ts:165).
func (ap *AgentParts) Models() durable.Models {
	ap.mu.Lock()
	m := ap.models
	ap.mu.Unlock()
	return m
}

// Env returns the execution environment for location from the first installed kind that provides one
// (apps/p4/plugins/harness/agent-parts.ts:175).
func (ap *AgentParts) Env(ctx context.Context, location Location) (env.ExecutionEnv, error) {
	ap.mu.Lock()
	order := slices.Clone(ap.givenOrder)
	snapshot := make(map[string]*givenPart, len(ap.given))
	for k, v := range ap.given {
		snapshot[k] = v
	}
	ap.mu.Unlock()

	for _, kind := range order {
		given := snapshot[kind]
		if given == nil || given.result.Env == nil {
			continue
		}
		ap.mu.Lock()
		isCurrent := ap.given[kind] == given && ap.installs.Installed(SourceKind, kind) != nil
		ap.mu.Unlock()
		if !isCurrent {
			continue
		}
		e, err := given.result.Env(ctx, location)
		if err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			ap.mu.Lock()
			if ap.given[kind] == given {
				ap.reportLocked(kind, "env", err)
			}
			ap.mu.Unlock()
			continue
		}
		if e != nil {
			ap.mu.Lock()
			stillCurrent := ap.given[kind] == given
			ap.mu.Unlock()
			if stillCurrent {
				return e, nil
			}
		}
	}
	return nil, nil
}

// Plugins updates HarnessPlugins extensions in the registry (apps/p4/plugins/harness/agent-parts.ts:196).
func (ap *AgentParts) Plugins(plugins PluginsMap) {
	ap.mu.Lock()
	defer ap.mu.Unlock()
	var changes []InstallChange
	for name := range ap.plugins {
		if _, ok := plugins[name]; !ok {
			changes = append(changes, InstallChange{Name: name, Extension: nil})
		}
	}
	names := make([]string, 0, len(plugins))
	for name := range plugins {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		changes = append(changes, InstallChange{Name: name, Extension: ap.installedPluginLocked(plugins[name].Value)})
	}
	ap.plugins = plugins
	ap.installs.Change(SourcePlugin, changes)
	ap.installedLocked()
}

func (ap *AgentParts) installedPluginLocked(ext HarnessPluginExtension) *durable.Extension {
	if ext.Extension == nil {
		return nil
	}
	if cached, ok := ap.installedPlugins[ext.Extension]; ok {
		return cached
	}
	cp := *ext.Extension
	if len(ext.Tools) > 0 {
		tools := make([]*durable.ToolRegistration, 0, len(ext.Tools))
		for _, t := range ext.Tools {
			if wrapped := InstalledTool(t); wrapped != nil {
				tools = append(tools, wrapped)
			}
		}
		cp.Tools = tools
	} else if len(ext.Extension.Tools) > 0 {
		tools := make([]*durable.ToolRegistration, 0, len(ext.Extension.Tools))
		for _, t := range ext.Extension.Tools {
			if wrapped := InstalledTool(HarnessTool{ToolRegistration: t}); wrapped != nil {
				tools = append(tools, wrapped)
			}
		}
		cp.Tools = tools
	}
	ap.installedPlugins[ext.Extension] = &cp
	return &cp
}

// Apply applies holding with parts and interfaces synchronously (apps/p4/plugins/harness/agent-parts.ts:221).
func (ap *AgentParts) Apply(holding *Holding, parts PartsMap, interfaces InterfacePartsMap) {
	ap.mu.Lock()
	defer ap.mu.Unlock()
	ap.inputs = &partInputs{
		holding:    holding,
		parts:      parts,
		interfaces: interfaces,
	}
	ap.settleLocked()
}

// Withdraw clears all held parts when HeldThings is withdrawn (apps/p4/plugins/harness/agent-parts.ts:229).
func (ap *AgentParts) Withdraw() {
	ap.mu.Lock()
	defer ap.mu.Unlock()
	ap.inputs = nil
	ap.settleLocked()
}

// Ready waits until every active part's Ready callback and running Effect have completed
// for the current generation and settings value (apps/p4/plugins/harness/agent-parts.ts:244).
func (ap *AgentParts) Ready(ctx context.Context, settings func() any) error {
	for {
		ap.mu.Lock()
		gen := ap.generation
		chosen := settings()
		var waits []*Completion
		for _, kind := range ap.givenOrder {
			given := ap.given[kind]
			if given != nil && given.result.Ready != nil {
				waits = append(waits, ap.readinessLocked(kind, given, chosen))
			}
		}
		for _, eff := range ap.running {
			if !eff.ran {
				waits = append(waits, eff.done)
			}
		}
		ap.mu.Unlock()

		for _, c := range waits {
			if err := c.Wait(ctx); err != nil {
				return err
			}
		}

		ap.mu.Lock()
		sameGen := ap.generation == gen
		ap.mu.Unlock()
		if sameGen && settings() == chosen {
			return nil
		}
	}
}

// Close stops all part watches and running effects (apps/p4/plugins/harness/agent-parts.ts:262).
func (ap *AgentParts) Close() {
	ap.mu.Lock()
	ap.closed = true
	for kind, given := range ap.given {
		ap.leaveLocked(kind, given)
	}
	for kind := range ap.running {
		ap.endEffectLocked(kind)
	}
	ap.mu.Unlock()
}

func (ap *AgentParts) settleLocked() {
	if ap.applying || ap.closed {
		return
	}
	ap.applying = true
	defer func() { ap.applying = false }()
	for ap.inputs != ap.applied || len(ap.stale) > 0 {
		ap.applyOnceLocked()
	}
}

func (ap *AgentParts) applyOnceLocked() {
	inputs := ap.inputs
	stale := ap.stale
	ap.applied = inputs
	ap.stale = make(map[string]*givenPart)

	before := ap.given
	beforeOrder := ap.givenOrder
	next := make(map[string]*givenPart)
	var nextOrder []string

	wanted, wantedOrder := wantedOf(inputs)
	seen := make(map[string]bool)

	for _, kind := range append(slices.Clone(beforeOrder), wantedOrder...) {
		if seen[kind] {
			continue
		}
		seen[kind] = true
		entry, ok := wanted[kind]
		if !ok {
			continue
		}
		old := before[kind]
		same := old != nil && sameHeldSlice(old.things, entry.things) && sameFunc(old.part, entry.part) && stale[kind] != old
		if same {
			next[kind] = old
		} else {
			next[kind] = ap.giveLocked(kind, entry.things, entry.part, old)
		}
		nextOrder = append(nextOrder, kind)
	}

	var changes []InstallChange
	for _, kind := range beforeOrder {
		given := before[kind]
		if next[kind] == given {
			continue
		}
		ap.leaveLocked(kind, given)
		ap.removeStartingLocked(given)
		if _, stays := next[kind]; stays {
			continue
		}
		changes = append(changes, InstallChange{Name: kind, Extension: nil})
		ap.endEffectLocked(kind)
	}
	for _, kind := range nextOrder {
		given := next[kind]
		if before[kind] == given {
			continue
		}
		changes = append(changes, InstallChange{Name: kind, Extension: given.extension})
		if eff := ap.running[kind]; eff != nil && eff.part != given.partKey {
			ap.endEffectLocked(kind)
		}
	}

	if len(changes) > 0 {
		ap.generation++
	}
	ap.given = next
	ap.givenOrder = nextOrder
	ap.installs.Change(SourceKind, changes)
	ap.installedLocked()
}

func (ap *AgentParts) giveLocked(kind string, heldThings []HeldThing, part KindPart, old *givenPart) *givenPart {
	given := &givenPart{
		things:  heldThings,
		part:    part,
		partKey: funcPtr(part),
	}
	res, err := callPartSafe(part, heldThings, ap.session)
	if err != nil {
		ap.reportLocked(kind, "part", err)
		return given
	}
	if res.Again != nil {
		stop, againErr := callAgainSafe(res.Again, func() {
			ap.refresh(kind, given)
		})
		if againErr != nil {
			ap.reportLocked(kind, "part", againErr)
			return given
		}
		given.stop = stop
	}
	given.result = res

	eff := ap.running[kind]
	waits := res.Effect != nil && (eff == nil || eff.part != given.partKey || !eff.ran)

	var tasks []durable.AnyTask
	if waits {
		installedTaskNames := map[string]bool{}
		if inst := ap.installs.Installed(SourceKind, kind); inst != nil {
			for _, t := range inst.Tasks {
				installedTaskNames[t.AnyDefinition().Name] = true
			}
		}
		for _, t := range res.Tasks {
			if installedTaskNames[t.AnyDefinition().Name] {
				tasks = append(tasks, t)
			}
		}
	} else {
		tasks = res.Tasks
	}

	// Hooks apply only while at least one thing of the kind is held (apps/p4/plugins/harness/agent-parts.ts:349).
	var hooks []durable.HookRegistration
	if len(heldThings) > 0 {
		hooks = res.Hooks
	}

	given.extension = ExtensionOf(kind, res, tasks, hooks)
	if waits && len(tasks) != len(res.Tasks) {
		given.full = ExtensionOf(kind, res, res.Tasks, hooks)
	}
	if waits && (eff == nil || eff.part != given.partKey) {
		ap.starting = append(ap.starting, given)
	}
	return given
}

func (ap *AgentParts) installedLocked() {
	var remaining []*givenPart
	for _, given := range ap.starting {
		if given.extension == nil || ap.installs.Installed(SourceKind, given.extension.Name) != given.extension {
			remaining = append(remaining, given)
			continue
		}
		ap.runEffectLocked(given.extension.Name, given.partKey, given.result.Effect)
	}
	ap.starting = remaining

	var composed []providerEntry
	for _, kind := range ap.givenOrder {
		given := ap.given[kind]
		if given != nil && len(given.result.Providers) > 0 && ap.installs.Installed(SourceKind, kind) != nil {
			composed = append(composed, providerEntry{kind: kind, providers: given.result.Providers})
		}
	}
	if !sameProviderComposition(ap.providers, composed) {
		ap.composeModelsLocked(composed)
	}
}

func (ap *AgentParts) runEffectLocked(kind string, partKey uintptr, run func(context.Context, HarnessEffects) error) {
	ap.endEffectLocked(kind)
	ap.generation++
	ctx, cancel := context.WithCancel(ap.ctx)
	eff := &partEffect{
		part:   partKey,
		done:   NewCompletion(),
		cancel: cancel,
	}
	ap.running[kind] = eff

	go func() {
		defer eff.done.Complete()
		err := runEffectSafe(ctx, ap.effects, run)
		ap.mu.Lock()
		defer ap.mu.Unlock()
		if ap.running[kind] != eff {
			return
		}
		if err != nil {
			delete(ap.running, kind)
			ap.reportLocked(kind, "effect", err)
			return
		}
		eff.ran = true
		live := ap.given[kind]
		if live == nil || live.full == nil {
			return
		}
		live.extension = live.full
		live.full = nil
		ap.installs.Change(SourceKind, []InstallChange{{Name: kind, Extension: live.extension}})
		ap.installedLocked()
	}()
}

func (ap *AgentParts) endEffectLocked(kind string) {
	eff, ok := ap.running[kind]
	if !ok {
		return
	}
	delete(ap.running, kind)
	eff.cancel()
	eff.done.Complete()
}

func (ap *AgentParts) refresh(kind string, given *givenPart) {
	ap.mu.Lock()
	defer ap.mu.Unlock()
	if ap.closed {
		return
	}
	ap.stale[kind] = given
	ap.settleLocked()
}

func (ap *AgentParts) readinessLocked(kind string, given *givenPart, settings any) *Completion {
	if given.readiness != nil && given.readiness.settings == settings {
		return given.readiness.done
	}
	if given.readiness != nil {
		given.readiness.cancel()
		given.readiness.done.Complete()
		ap.generation++
	}
	ctx, cancel := context.WithCancel(ap.ctx)
	done := NewCompletion()
	given.readiness = &partReadiness{done: done, cancel: cancel, settings: settings}
	readyFn := given.result.Ready
	go func() {
		defer done.Complete()
		err := runReadySafe(ctx, readyFn)
		if err != nil && ctx.Err() == nil {
			ap.mu.Lock()
			ap.reportLocked(kind, "ready", err)
			ap.mu.Unlock()
		}
	}()
	return done
}

func (ap *AgentParts) leaveLocked(kind string, given *givenPart) {
	if given.stop != nil {
		if err := callStopSafe(given.stop); err != nil {
			ap.reportLocked(kind, "stop", err)
		}
	}
	if given.readiness != nil {
		given.readiness.cancel()
		given.readiness.done.Complete()
	}
}

func (ap *AgentParts) composeModelsLocked(composed []providerEntry) {
	models := ai.CreateModels()
	taken := make(map[string]string)
	for _, entry := range composed {
		for _, provider := range entry.providers {
			if provider == nil {
				continue
			}
			id := provider.ID
			if first, exists := taken[id]; exists {
				ap.reportLocked(entry.kind, "provider:"+id, fmt.Errorf("provider %s is %s's already", id, first))
				continue
			}
			taken[id] = entry.kind
			models.SetProvider(provider)
		}
	}
	ap.providers = composed
	ap.models = models
	if ap.composed != nil {
		ap.composed()
	}
}

func (ap *AgentParts) reportLocked(key, why string, err error) {
	rk := key + ":" + why
	if ap.reported[rk] {
		return
	}
	ap.reported[rk] = true
	if ap.onReport != nil {
		ap.onReport(key, why, err)
	}
}

func (ap *AgentParts) removeStartingLocked(target *givenPart) {
	if idx := slices.Index(ap.starting, target); idx >= 0 {
		ap.starting = slices.Delete(ap.starting, idx, idx+1)
	}
}

// ExtensionOf builds the Durable Extension for a kind's HarnessPart (apps/p4/plugins/harness/agent-parts.ts:534).
func ExtensionOf(kind string, result HarnessPart, tasks []durable.AnyTask, hooks []durable.HookRegistration) *durable.Extension {
	var tools []*durable.ToolRegistration
	if len(result.Tools) > 0 {
		tools = make([]*durable.ToolRegistration, 0, len(result.Tools))
		for _, t := range result.Tools {
			if wrapped := InstalledTool(t); wrapped != nil {
				tools = append(tools, wrapped)
			}
		}
	}
	return &durable.Extension{
		Name:      kind,
		Namespace: result.Namespace,
		Tools:     tools,
		Sections:  result.Prompt,
		Hooks:     hooks,
		Tasks:     tasks,
	}
}

func wantedOf(inputs *partInputs) (map[string]wantedPart, []string) {
	wanted := make(map[string]wantedPart)
	var order []string
	if inputs == nil || inputs.holding == nil {
		return wanted, order
	}
	partNames := make([]string, 0, len(inputs.parts))
	for name := range inputs.parts {
		partNames = append(partNames, name)
	}
	slices.Sort(partNames)
	for _, kind := range partNames {
		item := inputs.parts[kind]
		if item.Value.Part == nil {
			continue
		}
		wanted[kind] = wantedPart{
			part:   item.Value.Part,
			things: inputs.holding.Things[kind],
		}
		order = append(order, kind)
	}
	ifaceNames := make([]string, 0, len(inputs.interfaces))
	for name := range inputs.interfaces {
		ifaceNames = append(ifaceNames, name)
	}
	slices.Sort(ifaceNames)
	for _, name := range ifaceNames {
		for _, item := range inputs.interfaces[name] {
			if item.Value.Part == nil {
				continue
			}
			slot := InterfaceSlot(name, item.Plugin)
			wanted[slot] = wantedPart{
				part:   item.Value.Part,
				things: inputs.holding.Things[slot],
			}
			order = append(order, slot)
		}
	}
	return wanted, order
}

func sameHeldSlice(a, b []HeldThing) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Thing != b[i].Thing || a[i].Workspace != b[i].Workspace || a[i].Depth != b[i].Depth ||
			a[i].Kind != b[i].Kind || a[i].Implements != b[i].Implements || a[i].Ref != b[i].Ref {
			return false
		}
		if len(a[i].Granted) != len(b[i].Granted) {
			return false
		}
		for k, v := range a[i].Granted {
			if b[i].Granted[k] != v {
				return false
			}
		}
	}
	return true
}

func sameProviderComposition(a, b []providerEntry) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].kind != b[i].kind || len(a[i].providers) != len(b[i].providers) {
			return false
		}
		for j := range a[i].providers {
			if a[i].providers[j] != b[i].providers[j] {
				return false
			}
		}
	}
	return true
}

func funcPtr(fn KindPart) uintptr {
	if fn == nil {
		return 0
	}
	return 1 // Go closures can't safely be compared by raw pointer; identity tracked via KindPart replacement
}

func sameFunc(a, b KindPart) bool {
	return (a == nil) == (b == nil)
}

func callPartSafe(part KindPart, heldThings []HeldThing, session HarnessSession) (res HarnessPart, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return part(heldThings, session), nil
}

func callAgainSafe(again func(func()) func(), refresh func()) (stop func(), err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return again(refresh), nil
}

func callStopSafe(stop func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	stop()
	return nil
}

func runEffectSafe(ctx context.Context, effects HarnessEffects, run func(context.Context, HarnessEffects) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return run(ctx, effects)
}

func runReadySafe(ctx context.Context, ready func(context.Context) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return ready(ctx)
}
