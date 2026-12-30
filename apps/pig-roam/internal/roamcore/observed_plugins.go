// This file ports upstream apps/p4/src/observed-plugins.ts: wrapping the
// plugins component so every call observes discovery changes as sorted rows,
// the first "web" scripts call reports failed web builds once, and base file
// comparisons (marks.base, apply.restartNeeded, changedBase) are filtered
// through BaseCodeChanges.
package roamcore

import (
	"context"
	"slices"
	"sort"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

// DiscoveredPlugin represents one plugin in a discovery snapshot.
type DiscoveredPlugin struct {
	Name   string
	Root   string
	Facets map[string]string // kind -> entry path
}

// DiscoveryProblem represents one discovery problem in a snapshot.
type DiscoveryProblem struct {
	Path  string
	Root  string
	Error string
}

// DiscoverySnapshot is an immutable discovery result replaced by the backend
// whenever a new discovery runs.
type DiscoverySnapshot struct {
	Version  uint64
	Plugins  []DiscoveredPlugin
	Problems []DiscoveryProblem
}

// MarksWatchHandle represents an active subscription to raw plugin marks.
type MarksWatchHandle interface {
	Value() PluginMarks
	Start(onValue func(PluginMarks))
	Stop()
}

// MarksWatchable is the backend's watchable marks source.
type MarksWatchable interface {
	Value() PluginMarks
	Watch(ctx context.Context) (MarksWatchHandle, error)
}

// RolloutStep describes one step in a plugin rollout.
type RolloutStep struct {
	Name   string
	Kinds  []string
	Reload func(ctx context.Context, built BuiltPlugins) (RolloutStepResult, error)
}

// RolloutStepResult is one step's outcome.
type RolloutStepResult struct {
	Hosts []base.AppliedHost
}

// BuiltPlugins is the result of building plugins.
type BuiltPlugins struct {
	Scripts map[string][]PluginScriptInfo
}

// RolloutResult is the result of running rollout steps.
type RolloutResult struct {
	Steps   []base.ApplyStepRecord
	Stopped *base.ApplyStopped
}

// AppliedChanges is the result of applying pending plugin changes.
type AppliedChanges struct {
	RolloutResult
	RestartNeeded []string
}

// PluginsBackend is the plugins component interface wrapped by ObservedPlugins
// (mirroring upstream Chord Plugins).
type PluginsBackend interface {
	State() MarksWatchable
	Discovery() *DiscoverySnapshot
	Build(ctx context.Context, names []string) (BuiltPlugins, error)
	Scripts(ctx context.Context, kind string) ([]PluginScriptInfo, error)
	Current(kind string) ([]PluginScriptInfo, bool)
	Load(ctx context.Context, kind string) (LoadReport, error)
	Reload(ctx context.Context, built BuiltPlugins) (ReloadReport, error)
	Step(name string) RolloutStep
	Rollout(ctx context.Context, steps []RolloutStep, built BuiltPlugins) (RolloutResult, error)
	Apply(ctx context.Context, steps []RolloutStep) (AppliedChanges, error)
	InstallDependencies(ctx context.Context, name string) error
	WatchBase(ctx context.Context, inputs map[string]string) error
	ChangedBase(ctx context.Context) ([]string, error)
	InstallPlugin(ctx context.Context, source string, root string) ([]string, error)
	Close()
}

const webFacetKind = "web"

type marksState struct {
	value *base.FollowedValue[PluginMarks]
	watch MarksWatchHandle
}

type cachedMarksBase struct {
	named   []string
	records int
	changed []string
}

// ObservedPlugins wraps a PluginsBackend, observing discovery changes, first
// web script failures, and code-level base file changes (upstream ObservedPlugins).
type ObservedPlugins struct {
	inner         PluginsBackend
	failures      *PluginFailures
	code          *BaseCodeChanges
	DiscoveryRows *base.FollowedValue[DiscoveryRows]

	mu        sync.Mutex
	seen      *DiscoverySnapshot
	marks     *marksState
	marksBase cachedMarksBase
	marksSeq  uint64
	closed    bool
}

// NewObservedPlugins wraps inner with failures and optional code comparator
// (defaults to NewBaseCodeChanges()).
func NewObservedPlugins(inner PluginsBackend, failures *PluginFailures, code *BaseCodeChanges) *ObservedPlugins {
	if code == nil {
		code = NewBaseCodeChanges()
	}
	initial := inner.Discovery()
	return &ObservedPlugins{
		inner:         inner,
		failures:      failures,
		code:          code,
		seen:          initial,
		DiscoveryRows: base.NewFollowedValue(rowsOfDiscovery(initial)),
	}
}

// State returns the underlying watchable marks.
func (o *ObservedPlugins) State() MarksWatchable {
	return o.inner.State()
}

// Discovery returns the underlying discovery snapshot.
func (o *ObservedPlugins) Discovery() *DiscoverySnapshot {
	return o.inner.Discovery()
}

// Marks attaches an observer to the code-filtered PluginMarks stream, starting
// the single underlying watch on the first follower.
func (o *ObservedPlugins) Marks(ctx context.Context, observer func(PluginMarks)) (PluginMarks, func(), error) {
	if ctx != nil && ctx.Err() != nil {
		return PluginMarks{}, func() {}, ctx.Err()
	}
	ms, err := o.ensureMarksWatch(ctx)
	if err != nil {
		return PluginMarks{}, func() {}, err
	}
	cur, detach := ms.value.Attach(observer)
	return cur, detach, nil
}

func (o *ObservedPlugins) ensureMarksWatch(ctx context.Context) (*marksState, error) {
	o.mu.Lock()
	if o.marks != nil {
		ms := o.marks
		o.mu.Unlock()
		return ms, nil
	}
	o.mu.Unlock()

	watch, err := o.inner.State().Watch(context.Background())
	if err != nil {
		return nil, err
	}
	initial, err := o.withCodeChanges(ctx, watch.Value())
	if err != nil {
		watch.Stop()
		return nil, err
	}
	fv := base.NewFollowedValue(initial)
	ms := &marksState{value: fv, watch: watch}

	o.mu.Lock()
	if o.marks != nil {
		existing := o.marks
		o.mu.Unlock()
		watch.Stop()
		return existing, nil
	}
	if o.closed {
		o.mu.Unlock()
		watch.Stop()
		return ms, nil
	}
	o.marks = ms
	o.mu.Unlock()

	watch.Start(func(next PluginMarks) {
		o.setMarks(context.Background(), fv, next)
	})
	return ms, nil
}

func (o *ObservedPlugins) setMarks(ctx context.Context, fv *base.FollowedValue[PluginMarks], marks PluginMarks) {
	o.mu.Lock()
	o.marksSeq++
	seq := o.marksSeq
	o.mu.Unlock()

	shown, err := o.withCodeChanges(ctx, marks)
	if err != nil {
		return
	}

	o.mu.Lock()
	latest := seq == o.marksSeq
	o.mu.Unlock()
	if latest {
		fv.Set(shown)
	}
}

func (o *ObservedPlugins) withCodeChanges(ctx context.Context, marks PluginMarks) (PluginMarks, error) {
	records := o.code.Records()
	o.mu.Lock()
	last := o.marksBase
	sameEmpty := len(marks.Base) == 0 && len(last.named) == 0 && records == last.records
	sameSlice := len(marks.Base) > 0 && len(marks.Base) == len(last.named) && &marks.Base[0] == &last.named[0] && records == last.records
	o.mu.Unlock()

	var changed []string
	if sameEmpty || sameSlice {
		changed = slices.Clone(last.changed)
	} else {
		var err error
		changed, err = o.code.Changed(ctx, marks.Base)
		if err != nil {
			return PluginMarks{}, err
		}
		o.mu.Lock()
		o.marksBase = cachedMarksBase{
			named:   marks.Base,
			records: records,
			changed: slices.Clone(changed),
		}
		o.mu.Unlock()
	}

	out := marks
	out.Base = changed
	return out, nil
}

// Build forwards to inner.Build and observes discovery afterwards.
func (o *ObservedPlugins) Build(ctx context.Context, names []string) (BuiltPlugins, error) {
	defer o.see()
	return o.inner.Build(ctx, names)
}

// Scripts forwards to inner.Scripts, observes discovery, and reports failed
// builds for the first "web" scripts call.
func (o *ObservedPlugins) Scripts(ctx context.Context, kind string) ([]PluginScriptInfo, error) {
	defer o.see()
	scripts, err := o.inner.Scripts(ctx, kind)
	if err != nil {
		return nil, err
	}
	if kind == webFacetKind && o.failures != nil {
		o.failures.WebStarted(failedScriptBuilds(scripts))
	}
	return scripts, nil
}

// Current forwards to inner.Current.
func (o *ObservedPlugins) Current(kind string) ([]PluginScriptInfo, bool) {
	return o.inner.Current(kind)
}

// Load forwards to inner.Load and observes discovery afterwards.
func (o *ObservedPlugins) Load(ctx context.Context, kind string) (LoadReport, error) {
	defer o.see()
	return o.inner.Load(ctx, kind)
}

// Reload forwards to inner.Reload and observes discovery afterwards.
func (o *ObservedPlugins) Reload(ctx context.Context, built BuiltPlugins) (ReloadReport, error) {
	defer o.see()
	return o.inner.Reload(ctx, built)
}

// Step forwards to inner.Step.
func (o *ObservedPlugins) Step(name string) RolloutStep {
	return o.inner.Step(name)
}

// Rollout forwards to inner.Rollout and observes discovery afterwards.
func (o *ObservedPlugins) Rollout(ctx context.Context, steps []RolloutStep, built BuiltPlugins) (RolloutResult, error) {
	defer o.see()
	return o.inner.Rollout(ctx, steps, built)
}

// Apply forwards to inner.Apply, observes discovery, and filters RestartNeeded
// through BaseCodeChanges.
func (o *ObservedPlugins) Apply(ctx context.Context, steps []RolloutStep) (AppliedChanges, error) {
	defer o.see()
	applied, err := o.inner.Apply(ctx, steps)
	if err != nil {
		return AppliedChanges{}, err
	}
	filtered, err := o.code.Changed(ctx, applied.RestartNeeded)
	if err != nil {
		return AppliedChanges{}, err
	}
	applied.RestartNeeded = filtered
	return applied, nil
}

// InstallDependencies forwards to inner.InstallDependencies and observes discovery.
func (o *ObservedPlugins) InstallDependencies(ctx context.Context, name string) error {
	defer o.see()
	return o.inner.InstallDependencies(ctx, name)
}

// WatchBase launches code hashing asynchronously beside inner.WatchBase (never
// blocking on hashing), recomputing marks once hashing completes.
func (o *ObservedPlugins) WatchBase(ctx context.Context, inputs map[string]string) error {
	copied := make(map[string]string, len(inputs))
	for k, v := range inputs {
		copied[k] = v
	}
	go func() {
		_ = o.code.Record(context.Background(), copied, func() {
			o.mu.Lock()
			ms := o.marks
			o.mu.Unlock()
			if ms != nil {
				o.setMarks(context.Background(), ms.value, ms.watch.Value())
			}
		})
	}()
	return o.inner.WatchBase(ctx, inputs)
}

// ChangedBase filters inner.ChangedBase through BaseCodeChanges.
func (o *ObservedPlugins) ChangedBase(ctx context.Context) ([]string, error) {
	named, err := o.inner.ChangedBase(ctx)
	if err != nil {
		return nil, err
	}
	return o.code.Changed(ctx, named)
}

// InstallPlugin forwards to inner.InstallPlugin and observes discovery.
func (o *ObservedPlugins) InstallPlugin(ctx context.Context, source string, root string) ([]string, error) {
	defer o.see()
	return o.inner.InstallPlugin(ctx, source, root)
}

// Close stops the marks watch if active and closes inner.
func (o *ObservedPlugins) Close() {
	o.mu.Lock()
	o.closed = true
	ms := o.marks
	o.mu.Unlock()
	if ms != nil {
		ms.watch.Stop()
	}
	o.inner.Close()
}

func (o *ObservedPlugins) see() {
	disc := o.inner.Discovery()
	o.mu.Lock()
	if disc == o.seen || (disc != nil && o.seen != nil && disc.Version != 0 && disc.Version == o.seen.Version) {
		o.mu.Unlock()
		return
	}
	o.seen = disc
	o.mu.Unlock()

	rows := rowsOfDiscovery(disc)
	last := o.DiscoveryRows.Value()
	if samePluginRows(rows.Plugins, last.Plugins) && sameProblemRows(rows.Problems, last.Problems) {
		return
	}
	o.DiscoveryRows.Set(rows)
}

func rowsOfDiscovery(disc *DiscoverySnapshot) DiscoveryRows {
	if disc == nil {
		return DiscoveryRows{
			Plugins:  []base.PluginRow{},
			Problems: []base.ProblemRow{},
		}
	}
	plugins := make([]base.PluginRow, len(disc.Plugins))
	for i, p := range disc.Plugins {
		facets := make([]string, 0, len(p.Facets))
		for k := range p.Facets {
			facets = append(facets, k)
		}
		sort.Strings(facets)
		plugins[i] = base.PluginRow{
			Plugin: base.PluginPath(p.Name),
			Root:   p.Root,
			Facets: facets,
		}
	}
	problems := make([]base.ProblemRow, len(disc.Problems))
	for i, pr := range disc.Problems {
		problems[i] = base.ProblemRow{
			Path:  pr.Path,
			Root:  pr.Root,
			Error: pr.Error,
		}
	}
	return DiscoveryRows{Plugins: plugins, Problems: problems}
}

func samePluginRows(a, b []base.PluginRow) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Plugin != b[i].Plugin || a[i].Root != b[i].Root || !slices.Equal(a[i].Facets, b[i].Facets) {
			return false
		}
	}
	return true
}

func sameProblemRows(a, b []base.ProblemRow) bool {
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

func failedScriptBuilds(scripts []PluginScriptInfo) []base.FailedPlugin {
	out := make([]base.FailedPlugin, 0)
	for _, s := range scripts {
		if s.Built.Kind == "failed" {
			out = append(out, base.FailedPlugin{
				Plugin: base.PluginPath(s.PluginName),
				Lines:  slices.Clone(s.Built.Errors),
			})
		}
	}
	return out
}
