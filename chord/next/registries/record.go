package registries

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// Ports packages/chord/src/registries/record.ts (a registry on a host, slice 8 §1: its provider (replaced or removed by a reload, slice 7b §3), its
// contributions in table order, the table and its lazy composition, the reports of conflicts and failures, and the
// values its readers follow by version), in its dependency-model final state.

// RegistryErrorKind tags a RegistryError.
type RegistryErrorKind string

const (
	// ErrorRegistryConflict: `compose` reported a conflict it resolved.
	ErrorRegistryConflict RegistryErrorKind = "registry_conflict"
	// ErrorRegistryFailed: `compose` (or an older version's `value` adapter) failed: the last good composition stays.
	ErrorRegistryFailed RegistryErrorKind = "registry_failed"
	// ErrorContributionFailed: a watchable contribution failed or ended, or its `contribution` adapter failed: it is left
	// out until it heals.
	ErrorContributionFailed RegistryErrorKind = "contribution_failed"
	// ErrorContributionRefused: a contribution of a version the provider does not accept (newer, or older without an
	// adapter) is left out.
	ErrorContributionRefused RegistryErrorKind = "contribution_refused"
	// ErrorRegistryUndeclared: at a publication, or when a host-lifetime object's contributions enter, the registry has
	// contributions and no plugin here serves it (`unavailable/undeclared` for its readers): its contributing plugins in
	// table order; again only once they change.
	ErrorRegistryUndeclared RegistryErrorKind = "registry_undeclared"
)

// UnboundClock is the host's clock of unbound waits (the `unbound_long` report): a value of a registry waited for
// while it has none is on it. request tells waits apart and must be comparable (a pointer).
type UnboundClock interface {
	// Start puts request on the clock waiting for waitingFor with err (once; a second start keeps the first).
	Start(request any, waitingFor string, err *data.ChordError)
	// Failed gives request's wait a new error: the report names the latest.
	Failed(request any, err *data.ChordError)
	// Stop takes request off the clock.
	Stop(request any)
}

// RegistryError is what a registry reports to its host's `onError`, by Kind; each once per episode. Upstream's tagged
// union is one struct tagged by Kind: every kind has Registry; registry_conflict also Message and Plugins;
// registry_failed also Error; contribution_failed also Plugin, Type (empty for a facet) and Error;
// contribution_refused also Plugin, Type and Version. The other fields are zero.
type RegistryError struct {
	Kind     RegistryErrorKind
	Registry string
	Message  string
	Plugins  []string
	Plugin   string
	Type     string
	Version  int
	Error    error
}

// provided is the provider as served: the defining plugin's version, `compose` and adapters.
type provided struct {
	version  int
	provider RegistryProvider[any, any]
}

// Built is a table as built: its entries and its inputs: the provider it was built for, the contributions of its
// entries, and the inputs of the other registries' tables its registry-value entries were read from. Whatever is
// derived from it (its composition, a mapping, another registry's entry) is retired when one of its inputs leaves;
// flat, so one test answers at every depth.
type Built struct {
	Table  []*RegistryEntry[any]
	inputs map[any]struct{}
}

// Retired reports whether something derived from a table used an input that left.
type Retired func(built *Built) bool

// goodComposition is a good composition: its value and the table it was composed from.
type goodComposition struct {
	value any
	table *Built
}

type compositionFailure struct{ err error }

// conflictSet is the conflicts of one composition by key, in the order they were first reported.
type conflictSet struct {
	keys  []string
	items map[string]RegistryConflict
}

func (set *conflictSet) put(key string, conflict RegistryConflict) {
	if _, ok := set.items[key]; !ok {
		set.keys = append(set.keys, key)
	}
	set.items[key] = conflict
}

// RegistryRecord is one registry of a host.
type RegistryRecord struct {
	Name     string
	batch    *state.Batch
	report   func(RegistryError)
	provider *provided
	// contributions are those of live contributors, sorted by plugin, then type (a facet's first); replaced whole on
	// every change, so a composition keeps the list it was built from.
	contributions []*RegistryContribution
	// table is the last table composed, kept so an unchanged table composes nothing; nil once an entry of it left, and
	// then the record is dirty.
	table *Built
	dirty bool
	// good is the last good composition, kept while `compose` throws until a contribution it was built from leaves or the
	// provider changes.
	good *goodComposition
	// failure is the failure of composing table (an inert copy): dropped with the table.
	failure *compositionFailure
	// failing is whether a failure episode is open (reported once): kept apart from failure, which goes with its inputs.
	failing bool
	// composing is set while its table is built and composed: a read then is a cycle of registries.
	composing bool
	// conflicts are the keys of the conflicts the last good composition reported: a conflict is reported once per
	// episode.
	conflicts map[string]struct{}
	// values are the values readers follow, by version, in the order their versions were first read.
	values        map[int]*RegistryValueSource
	valueVersions []int
	// clock is the host's clock of unbound waits.
	clock UnboundClock
	// undeclared is the contributing plugins `registry_undeclared` named last (joined); "" since a provider served it.
	undeclared string
}

// NewRegistryRecord makes the record of registry name on the host whose batch is batch; report receives its
// RegistryErrors and clock the waits of its values.
func NewRegistryRecord(name string, batch *state.Batch, report func(RegistryError), clock UnboundClock) *RegistryRecord {
	return &RegistryRecord{
		clock:  clock,
		Name:   name,
		batch:  batch,
		report: report,
		dirty:  true,
		values: map[int]*RegistryValueSource{},
	}
}

// NewestContribution is the newest registry version its contributions were built against; false without contributions.
func (r *RegistryRecord) NewestContribution() (int, bool) {
	if len(r.contributions) == 0 {
		return 0, false
	}
	newest := r.contributions[0].Version
	for _, contribution := range r.contributions[1:] {
		newest = max(newest, contribution.Version)
	}
	return newest, true
}

// ReportUndeclared is, after a publication's batch or a batch where an object's contributions entered: with
// contributions and no provider, `registry_undeclared` naming the contributing plugins, unless the same ones were
// reported since a provider last served it.
func (r *RegistryRecord) ReportUndeclared() {
	if r.provider != nil {
		r.undeclared = ""
		return
	}
	if len(r.contributions) == 0 {
		return
	}
	var plugins []string
	for _, contribution := range r.contributions {
		if !slices.Contains(plugins, contribution.Contributor.Plugin) {
			plugins = append(plugins, contribution.Contributor.Plugin)
		}
	}
	key := strings.Join(plugins, "\x00")
	if key == r.undeclared {
		return
	}
	r.undeclared = key
	r.report(RegistryError{Kind: ErrorRegistryUndeclared, Registry: r.Name, Plugins: plugins})
}

// ProvidedVersion is the provider's version; false while none serves it.
func (r *RegistryRecord) ProvidedVersion() (int, bool) {
	if r.provider == nil {
		return 0, false
	}
	return r.provider.version, true
}

// ComposedTable is the table the good composition was composed from: what a value read from it was derived from.
func (r *RegistryRecord) ComposedTable() *Built {
	if r.good == nil {
		return nil
	}
	return r.good.table
}

// Value is the value readers of version follow; made by the first reader of a version.
func (r *RegistryRecord) Value(version int) *RegistryValueSource {
	value, ok := r.values[version]
	if !ok {
		value = NewRegistryValueSource(r, version, r.batch)
		r.values[version] = value
		r.valueVersions = append(r.valueVersions, version)
	}
	return value
}

// CheckProvider checks a registry provider as a setup served it (declaration policy: plugin code is bundled without
// type checks): `compose` is a function.
func CheckProvider(name string, provider RegistryProvider[any, any]) error {
	if provider.Compose == nil {
		return fmt.Errorf("registry %s: compose is a function", name)
	}
	return nil
}

// Serve serves the registry with provider at version (the defining plugin's facet, checked by CheckProvider when its
// setup ran), replacing the provider a reload changed, inside a batch: the table composes again (lazily). What the
// provider before computed goes, at any version: its composition (no fallback to it when the new compose throws first),
// its readers' mappings and its adaptations of contributions, and what other registries built from them.
func (r *RegistryRecord) Serve(version int, provider RegistryProvider[any, any]) {
	before := r.provider
	r.provider = &provided{version: version, provider: provider}
	r.providerChanged(before)
}

// Unserve is a reload removing the defining plugin, inside a batch: no provider serves it; its readers' values fail
// `unavailable/undeclared` (a reader parked on it waits `not_served`), its contributions stay in the table; what the
// provider computed goes as with Serve.
func (r *RegistryRecord) Unserve() {
	before := r.provider
	r.provider = nil
	r.providerChanged(before)
}

// ComposeServed is the first composition of a served registry, at `load`'s publication or a reload's commit, inside
// its batch.
func (r *RegistryRecord) ComposeServed() error {
	if r.provider == nil {
		return nil
	}
	_, err := r.Start()
	return err
}

// Add adds a live contributor's contribution, inside a batch: the table changes.
func (r *RegistryRecord) Add(contribution *RegistryContribution) {
	at := slices.IndexFunc(r.contributions, func(other *RegistryContribution) bool {
		return compareContributors(contribution, other) < 0
	})
	if at < 0 {
		at = len(r.contributions)
	}
	// A new list per change (contributors come and go rarely): a composition keeps the one it was built from.
	r.contributions = slices.Insert(slices.Clone(r.contributions), at, contribution)
	contribution.Follow()
	r.invalidate()
}

// Remove removes an ending contributor's contribution, inside a batch: the table changes, and everything derived from a
// table it was an input of goes now, here and in the registries it reached (Retire).
func (r *RegistryRecord) Remove(contribution *RegistryContribution) {
	at := slices.Index(r.contributions, contribution)
	if at < 0 {
		return
	}
	r.contributions = slices.Concat(r.contributions[:at], r.contributions[at+1:])
	contribution.Unfollow()
	r.Retire(func(built *Built) bool { _, ok := built.inputs[contribution]; return ok }, map[*RegistryRecord]struct{}{})
	r.invalidate()
}

// Retire is an input leaving, inside a batch: what this registry keeps derived from a table that used it (retired) goes:
// the table with the failure composed from it, the good composition, its values' mappings and mapping failures, and the
// entries other registries made of its values, whose registries are walked on. Each registry is walked once (visited),
// so a ring ends; one that dropped something is marked, composing again when read or followed.
func (r *RegistryRecord) Retire(retired Retired, visited map[*RegistryRecord]struct{}) {
	if _, seen := visited[r]; seen {
		return
	}
	visited[r] = struct{}{}
	dropped := false
	if r.table != nil && retired(r.table) {
		r.table = nil
		r.failure = nil
		dropped = true
	}
	if r.good != nil && retired(r.good.table) {
		r.good = nil
		dropped = true
	}
	for _, version := range r.valueVersions {
		if r.values[version].Retire(retired, visited) {
			dropped = true
		}
	}
	if dropped {
		r.invalidate()
	}
}

// ContributionChanged is a followed contribution changing, inside a batch: the table is marked, composed when read or
// followed.
func (r *RegistryRecord) ContributionChanged() { r.invalidate() }

// Start is the current composition, composed now when the table changed: the value, or `compose`'s failure with the
// last good one; `unavailable/undeclared` while no provider serves it. A read while it composes is a cycle: the error
// is returned (upstream throws it).
func (r *RegistryRecord) Start() (state.NativeStart[any], error) {
	if r.composing {
		return state.NativeStart[any]{}, data.Invalid(data.ReasonCycle, fmt.Sprintf("registry %s is read while it composes", r.Name))
	}
	if r.provider == nil {
		err := data.NewChordError(data.ChordErrorInit{
			Code:    data.CodeUnavailable,
			Reason:  data.ReasonUndeclared,
			Message: fmt.Sprintf("registry %s: no plugin serves it here", r.Name),
		}, nil)
		return state.NativeStart[any]{Kind: state.StartFailed, Error: err}, nil
	}
	if r.dirty {
		r.recompose(r.provider)
	}
	if r.failure != nil {
		start := state.NativeStart[any]{Kind: state.StartFailed, Error: r.failure.err}
		if r.good != nil {
			start.HasLast, start.Last = true, r.good.value
		}
		return start, nil
	}
	if r.good == nil {
		// Closed before its first composition or after retirement.
		err := data.Stackless(data.ChordErrorInit{
			Code:    data.CodeReleased,
			Reason:  data.ReasonClosed,
			Message: fmt.Sprintf("registry %s: closed", r.Name),
		}, nil)
		return state.NativeStart[any]{Kind: state.StartFailed, Error: err}, nil
	}
	// A composed table without a failure has a good value (a dropped one leaves the record dirty).
	return state.NativeStart[any]{Kind: state.StartValue, Value: r.good.value}, nil
}

// valueAdapter is the adapter mapping the composed value back for readers of version (nil when there is none), with the
// provider it belongs to: Pi compares the adapter objects of a provider, and a provider made apart brings its own.
func (r *RegistryRecord) valueAdapter(version int) (func(current any) (any, error), *provided) {
	if r.provider == nil {
		return nil, nil
	}
	return r.provider.provider.Accepts[version].Value, r.provider
}

// Adapt runs an adapter of the provider as a pure compute, counted; a panic in it is its error.
func (r *RegistryRecord) Adapt(adapter func() (any, error)) (any, error) {
	r.batch.Count(state.CounterRegistryAdapts)
	var value any
	err := r.batch.Compute(func() error {
		var err error
		value, err = try(adapter)
		return err
	})
	return value, err
}

// ReportContribution reports a contribution left out (`contribution_failed`, `contribution_refused`; the caller keeps
// the episode).
func (r *RegistryRecord) ReportContribution(err RegistryError) { r.report(err) }

// Failed reports a failure of `compose` or of a value adapter (`registry_failed`; the caller keeps the episode).
func (r *RegistryRecord) Failed(err error) {
	r.report(RegistryError{Kind: ErrorRegistryFailed, Registry: r.Name, Error: err})
}

// Close is the host closing: the contributions stop following their sources, the values end (a value kept by a reader
// still reads the last composition, or `released/closed` when it was retired and nothing composes any more).
func (r *RegistryRecord) Close() {
	for _, contribution := range r.contributions {
		contribution.Unfollow()
	}
	r.contributions = nil
	if r.good == nil && r.failure == nil {
		r.failure = &compositionFailure{err: data.Stackless(data.ChordErrorInit{
			Code:    data.CodeReleased,
			Reason:  data.ReasonClosed,
			Message: fmt.Sprintf("registry %s: closed", r.Name),
		}, nil)}
	}
	r.table = nil
	r.dirty = false
	values := r.valueVersions
	for _, version := range values {
		r.values[version].Close()
	}
	r.values = map[int]*RegistryValueSource{}
	r.valueVersions = nil
}

// providerChanged is a provider coming, going or being replaced, inside a batch: what the one before computed goes (the
// table, whose entries it may have adapted, the composition and its failure, the contributions' adaptations, the
// readers' mappings and what other registries built from them), and every version's value is marked.
func (r *RegistryRecord) providerChanged(before *provided) {
	r.dirty = true
	r.table = nil
	r.good = nil
	r.failure = nil
	r.failing = false
	for _, contribution := range r.contributions {
		contribution.ProviderChanged()
	}
	for _, version := range r.valueVersions {
		r.values[version].ProviderChanged()
	}
	if before != nil {
		r.Retire(func(built *Built) bool { _, ok := built.inputs[before]; return ok }, map[*RegistryRecord]struct{}{})
	}
}

// invalidate is the table changing: every version's value is marked and listed (each lists itself once per batch); while
// it is not composed since an earlier change, only listed (its dependents are marked already).
func (r *RegistryRecord) invalidate() {
	if r.dirty {
		for _, version := range r.valueVersions {
			r.values[version].Relisted()
		}
		return
	}
	r.dirty = true
	for _, version := range r.valueVersions {
		r.values[version].Recomposed()
	}
}

// recompose builds the table and composes it, unless it is the last one composed, entry for entry (`compose` is pure).
// A failure is an episode: reported once, the last good composition kept while every contribution it was built from is
// still in the table (decision 5: one whose contributor ended may hold a closed native); conflicts are reported once
// per episode, as their message and plugins.
func (r *RegistryRecord) recompose(served *provided) {
	r.dirty = false
	r.composing = true
	defer func() { r.composing = false }()
	built := r.build(served)
	if built == r.table {
		return
	}
	r.table = built
	conflicts := conflictSet{items: map[string]RegistryConflict{}}
	context := ComposeContext{Report: func(conflict RegistryConflict) {
		conflicts.put(conflict.Message+"\x00"+strings.Join(conflict.Plugins, "\x00"), conflict)
	}}
	entries := make(RegistryTable[any], len(built.Table))
	for i, entry := range built.Table {
		entries[i] = *entry
	}
	r.batch.Count(state.CounterRegistryComposes)
	var value any
	err := r.batch.Compute(func() error {
		var err error
		value, err = try(func() (any, error) { return served.provider.Compose(entries, context) })
		return err
	})
	if err != nil {
		// Kept as its failure: an inert copy (a provider's error keeps its code); the report gets the error itself.
		r.failure = &compositionFailure{err: data.KeptError(err)}
		if !r.failing {
			r.Failed(data.HandedOut(err))
		}
		r.failing = true
		return
	}
	r.good = &goodComposition{value: value, table: built}
	r.failure = nil
	r.failing = false
	for _, key := range conflicts.keys {
		if _, seen := r.conflicts[key]; seen {
			continue
		}
		conflict := conflicts.items[key]
		r.report(RegistryError{Kind: ErrorRegistryConflict, Registry: r.Name, Message: conflict.Message, Plugins: conflict.Plugins})
	}
	r.conflicts = make(map[string]struct{}, len(conflicts.keys))
	for _, key := range conflicts.keys {
		r.conflicts[key] = struct{}{}
	}
}

// build is the table of the live contributions now for served; the last one itself when every entry is the same object
// (its inputs are then the same too: a registry-value entry is made once per value it read).
func (r *RegistryRecord) build(served *provided) *Built {
	previous := r.table
	table := make([]*RegistryEntry[any], 0, len(r.contributions))
	from := make([]*RegistryContribution, 0, len(r.contributions))
	same := previous != nil
	for _, contribution := range r.contributions {
		entry := contribution.entryFor(served)
		if entry == nil {
			continue
		}
		if same && (len(table) >= len(previous.Table) || previous.Table[len(table)] != entry) {
			same = false
		}
		table = append(table, entry)
		from = append(from, contribution)
	}
	if same && len(previous.Table) == len(table) {
		return previous
	}
	inputs := make(map[any]struct{}, 1+len(from))
	inputs[served] = struct{}{}
	for _, contribution := range from {
		inputs[contribution] = struct{}{}
		if read := contribution.EntrySource(); read != nil {
			for input := range read.inputs {
				inputs[input] = struct{}{}
			}
		}
	}
	return &Built{Table: table, inputs: inputs}
}

// compareContributors is table order: by plugin name, then type, a facet (no type) first; never load order. Names and
// types are ASCII (`[a-z0-9@/._~-]`), where byte order is upstream's UTF-16 order.
func compareContributors(a, b *RegistryContribution) int {
	left, right := a.Contributor, b.Contributor
	if left.Plugin != right.Plugin {
		return strings.Compare(left.Plugin, right.Plugin)
	}
	return strings.Compare(left.Type, right.Type)
}

// clockStart puts a wait of value on the host's clock, for waitingFor with err.
func (r *RegistryRecord) clockStart(request any, waitingFor string, err *data.ChordError) {
	if r.clock != nil {
		r.clock.Start(request, waitingFor, err)
	}
}

// clockFailed gives a wait of value on the clock its latest error.
func (r *RegistryRecord) clockFailed(request any, err *data.ChordError) {
	if r.clock != nil {
		r.clock.Failed(request, err)
	}
}

// clockStop takes a wait of value off the clock.
func (r *RegistryRecord) clockStop(request any) {
	if r.clock != nil {
		r.clock.Stop(request)
	}
}
