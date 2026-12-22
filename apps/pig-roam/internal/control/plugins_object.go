package control

import (
	"context"
	"fmt"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// NoSupervisorOwner is what a restart on a server no supervisor runs says to
// the owner (`<plugin>.plugins`) (upstream plugins-object.ts).
const NoSupervisorOwner = "control: no supervisor would start the server again"

// ApplyHostOutcome is one host's rollout outcome inside an ApplyStepOutcome,
// carrying the host's reloaded plugin changes for agent-plugins `pluginsOf`.
type ApplyHostOutcome struct {
	Kind    string
	Host    string
	Plugins host.PluginChanges
	Failed  []base.FailedPlugin
	Lines   []string
}

// ApplyStepOutcome is one step's rollout outcome in ApplyOutcome.
type ApplyStepOutcome struct {
	Name  string
	Hosts []ApplyHostOutcome
}

// ApplyOutcome is the full apply result needed by both `<plugin>.plugins`
// (Record.Seq) and `<plugin>.agent-plugins` (Steps for pluginsOf + Record).
type ApplyOutcome struct {
	Steps         []ApplyStepOutcome
	RestartNeeded []string
	Comparison    base.BaseComparison
	Record        base.ApplyRecord
}

// ServerControl is the typed server-runtime surface required by the control
// plugin's server facet (upstream `ServerRuntime` extended with `supervised`
// and `restart()`).
type ServerControl interface {
	RestartRuntime
	Stop()
	Apply(ctx context.Context) (ApplyOutcome, error)
	Plugins() base.PluginsView
}

// BaseServerControl adapts an existing *base.ServerRuntime plus supervised /
// restart hooks to ServerControl without modifying internal/base.
func BaseServerControl(runtime func() *base.ServerRuntime, supervised func() bool, restart func()) ServerControl {
	return &baseServerControl{runtime: runtime, supervised: supervised, restart: restart}
}

type baseServerControl struct {
	runtime    func() *base.ServerRuntime
	supervised func() bool
	restart    func()
}

func (b *baseServerControl) IsSupervised() bool {
	if b.supervised != nil {
		return b.supervised()
	}
	return base.IsSupervised()
}

func (b *baseServerControl) Restart() {
	if b.restart != nil {
		b.restart()
	}
}

func (b *baseServerControl) Stop() {
	if rt := b.runtime(); rt != nil && rt.Stop != nil {
		rt.Stop()
	}
}

func (b *baseServerControl) Apply(ctx context.Context) (ApplyOutcome, error) {
	rt := b.runtime()
	if rt == nil || rt.Apply == nil {
		return ApplyOutcome{}, fmt.Errorf("control: apply unavailable")
	}
	res, err := rt.Apply(ctx)
	if err != nil {
		return ApplyOutcome{}, err
	}
	return ApplyOutcome{
		RestartNeeded: res.RestartNeeded,
		Comparison:    res.Comparison,
		Record:        res.Record,
	}, nil
}

func (b *baseServerControl) Plugins() base.PluginsView {
	if rt := b.runtime(); rt != nil {
		return rt.Plugins
	}
	return base.PluginsView{}
}

// OwnerGate checks whether a principal is the machine owner (things plugin's
// `admitOwner`).
type OwnerGate interface {
	IsOwner(personID string) bool
}

// ThingsOwnerGate adapts *things.World to OwnerGate.
func ThingsOwnerGate(world func() *things.World) OwnerGate {
	return thingsOwnerGate{world: world}
}

type thingsOwnerGate struct {
	world func() *things.World
}

func (g thingsOwnerGate) IsOwner(personID string) bool {
	if g.world == nil {
		return false
	}
	w := g.world()
	return w != nil && w.IsOwner(personID)
}

// PluginsObject serves `<plugin>.plugins` (upstream plugins-object.ts):
// owner-only admission, version 1 and 2 compatibility, lazy RecordBases on
// activation, zero-copy live following of ServerRuntime.Plugins while held,
// and clean detachment of every observer when the last holder releases.
type PluginsObject struct {
	control func() ServerControl
	owner   OwnerGate

	mu             sync.Mutex
	holders        int
	detaches       []func()
	discovery      *base.FollowedValue[base.DiscoveryRows]
	marks          *base.FollowedValue[base.PluginMarks]
	failures       *base.FollowedValue[[]base.HostFailures]
	lastApply      *base.FollowedValue[*base.ApplyRecord]
	pluginsWatch   *base.FollowedValue[[]base.PluginRow]
	problemsWatch  *base.FollowedValue[[]base.ProblemRow]
	discoveryValue base.DiscoveryRows
}

// NewPluginsObject constructs a PluginsObject over control and owner gate.
func NewPluginsObject(control func() ServerControl, owner OwnerGate) *PluginsObject {
	return &PluginsObject{
		control:       control,
		owner:         owner,
		discovery:     base.NewFollowedValue(base.DiscoveryRows{}),
		marks:         base.NewFollowedValue(base.PluginMarks{}),
		failures:      base.NewFollowedValue([]base.HostFailures(nil)),
		lastApply:     base.NewFollowedValue[*base.ApplyRecord](nil),
		pluginsWatch:  base.NewFollowedValue([]base.PluginRow(nil)),
		problemsWatch: base.NewFollowedValue([]base.ProblemRow(nil)),
	}
}

// Admit checks that principal is the Pi owner (`admitOwner`).
func (p *PluginsObject) Admit(principal base.P4Principal) error {
	if principal.Kind != "person" || p.owner == nil || !p.owner.IsOwner(string(principal.Person)) {
		return data.Forbidden("control: owner only")
	}
	return nil
}

// AdmitResult returns a Chord admission decision (`Allow({})` or `Deny`).
func (p *PluginsObject) AdmitResult(principal base.P4Principal) delta.JsonValue {
	if err := p.Admit(principal); err != nil {
		return host.Deny("control: owner only")
	}
	return host.Allow(delta.NewJsonObject(0))
}

// Accepts returns the older contract versions served by this object (version 1).
func (p *PluginsObject) Accepts() contracts.AcceptsTable {
	return ControlPluginsAccepts
}

// OnLive triggers base recording so "restart needed" detects base edits before
// any apply (upstream plugins-object.ts: `self.onLive(() => view().recordBases())`).
func (p *PluginsObject) OnLive() {
	if c := p.currentControl(); c != nil {
		if view := c.Plugins(); view.RecordBases != nil {
			view.RecordBases()
		}
	}
}

// Open admits principal for contract version (1 or 2), activates live
// following on first holder, and returns a PluginsHolder that detaches when
// the last holder releases.
func (p *PluginsObject) Open(principal base.P4Principal, version int) (*PluginsHolder, error) {
	if err := p.Admit(principal); err != nil {
		return nil, err
	}
	if version != 1 && version != 2 {
		return nil, data.NewChordError(data.ChordErrorInit{
			Code:    data.CodeContractMismatch,
			Message: fmt.Sprintf("control: unsupported %s version %d", PluginID(ShortPlugins), version),
		}, nil)
	}
	p.acquire()
	return &PluginsHolder{obj: p, version: version}, nil
}

func (p *PluginsObject) acquire() {
	p.mu.Lock()
	first := p.holders == 0
	p.holders++
	if !first {
		p.mu.Unlock()
		return
	}
	var view base.PluginsView
	if c := p.currentControl(); c != nil {
		view = c.Plugins()
	}
	var detaches []func()
	if view.Discovery != nil {
		cur, detach := view.Discovery.Attach(func(rows base.DiscoveryRows) {
			p.mu.Lock()
			p.discoveryValue = rows
			p.mu.Unlock()
			p.discovery.Set(rows)
			p.pluginsWatch.Set(rows.Plugins)
			p.problemsWatch.Set(rows.Problems)
		})
		p.discoveryValue = cur
		p.discovery.Set(cur)
		p.pluginsWatch.Set(cur.Plugins)
		p.problemsWatch.Set(cur.Problems)
		detaches = append(detaches, detach)
	}
	if view.Marks != nil {
		cur, detach := view.Marks.Attach(func(m base.PluginMarks) { p.marks.Set(m) })
		p.marks.Set(cur)
		detaches = append(detaches, detach)
	}
	if view.Failures != nil {
		cur, detach := view.Failures.Attach(func(f []base.HostFailures) { p.failures.Set(f) })
		p.failures.Set(cur)
		detaches = append(detaches, detach)
	}
	if view.LastApply != nil {
		cur, detach := view.LastApply.Attach(func(r *base.ApplyRecord) { p.lastApply.Set(r) })
		p.lastApply.Set(cur)
		detaches = append(detaches, detach)
	}
	p.detaches = detaches
	p.mu.Unlock()

	if view.RecordBases != nil {
		view.RecordBases()
	}
}

func (p *PluginsObject) releaseHolder() {
	p.mu.Lock()
	if p.holders <= 0 {
		p.mu.Unlock()
		return
	}
	p.holders--
	if p.holders > 0 {
		p.mu.Unlock()
		return
	}
	detaches := p.detaches
	p.detaches = nil
	p.mu.Unlock()
	for _, detach := range detaches {
		if detach != nil {
			detach()
		}
	}
}

func (p *PluginsObject) currentControl() ServerControl {
	if p.control == nil {
		return nil
	}
	return p.control()
}

// Snapshot returns the current live plugin state directly from ServerControl.
func (p *PluginsObject) Snapshot() (
	plugins []base.PluginRow,
	problems []base.ProblemRow,
	marks base.PluginMarks,
	failures []base.HostFailures,
	lastApply *base.ApplyRecord,
) {
	c := p.currentControl()
	if c == nil {
		return nil, nil, base.PluginMarks{}, nil, nil
	}
	view := c.Plugins()
	if view.Discovery != nil {
		disc := view.Discovery.Value()
		plugins = disc.Plugins
		problems = disc.Problems
	}
	if view.Marks != nil {
		marks = view.Marks.Value()
	}
	if view.Failures != nil {
		failures = view.Failures.Value()
	}
	if view.LastApply != nil {
		lastApply = view.LastApply.Value()
	}
	return plugins, problems, marks, failures, lastApply
}

// Supervised reports whether the server runs under a supervisor.
func (p *PluginsObject) Supervised() bool {
	if c := p.currentControl(); c != nil {
		return c.IsSupervised()
	}
	return false
}

// Apply runs the base apply path and returns the settled record's seq.
func (p *PluginsObject) Apply(ctx context.Context) (int, error) {
	c := p.currentControl()
	if c == nil {
		return 0, fmt.Errorf("control: apply unavailable")
	}
	res, err := c.Apply(ctx)
	if err != nil {
		return 0, err
	}
	return res.Record.Seq, nil
}

// Restart restarts a supervised server after returning, or refuses
// `unavailable` with NoSupervisorOwner.
func (p *PluginsObject) Restart() error {
	return RestartSupervised(p.currentControl(), NoSupervisorOwner)
}

// PluginsHolder is an admitted owner's handle on `<plugin>.plugins` (v1 or v2).
// Calling Release detaches observers when the last holder closes.
type PluginsHolder struct {
	obj      *PluginsObject
	version  int
	mu       sync.Mutex
	released bool
}

// Version returns the contract version bound by this holder (1 or 2).
func (h *PluginsHolder) Version() int { return h.version }

// Plugins returns the followed plugin rows (`whileFollowed`).
func (h *PluginsHolder) Plugins() *base.FollowedValue[[]base.PluginRow] {
	return h.obj.pluginsWatch
}

// Problems returns the followed problem rows (`whileFollowed`).
func (h *PluginsHolder) Problems() *base.FollowedValue[[]base.ProblemRow] {
	return h.obj.problemsWatch
}

// Marks returns the followed plugin marks.
func (h *PluginsHolder) Marks() *base.FollowedValue[base.PluginMarks] {
	return h.obj.marks
}

// Failures returns the followed per-host current failures.
func (h *PluginsHolder) Failures() *base.FollowedValue[[]base.HostFailures] {
	return h.obj.failures
}

// LastApply returns the followed last apply record.
func (h *PluginsHolder) LastApply() *base.FollowedValue[*base.ApplyRecord] {
	return h.obj.lastApply
}

// Supervised reports whether the server is supervised (version 2 only).
func (h *PluginsHolder) Supervised() (bool, error) {
	if h.version < 2 {
		return false, data.NewChordError(data.ChordErrorInit{
			Code:    data.CodeContractMismatch,
			Message: "control: supervised requires version 2",
		}, nil)
	}
	return h.obj.Supervised(), nil
}

// Apply runs apply through the base's one apply path and returns `{ seq }`.
func (h *PluginsHolder) Apply(ctx context.Context) (int, error) {
	h.mu.Lock()
	released := h.released
	h.mu.Unlock()
	if released {
		return 0, data.NewChordError(data.ChordErrorInit{Code: data.CodeReleased, Message: "control: holder released"}, nil)
	}
	return h.obj.Apply(ctx)
}

// Restart restarts a supervised server (version 2 only).
func (h *PluginsHolder) Restart() error {
	h.mu.Lock()
	released := h.released
	h.mu.Unlock()
	if released {
		return data.NewChordError(data.ChordErrorInit{Code: data.CodeReleased, Message: "control: holder released"}, nil)
	}
	if h.version < 2 {
		return data.NewChordError(data.ChordErrorInit{
			Code:    data.CodeContractMismatch,
			Message: "control: restart requires version 2",
		}, nil)
	}
	return h.obj.Restart()
}

// Release releases this holder, detaching base observers when the last holder
// releases. Idempotent.
func (h *PluginsHolder) Release() {
	h.mu.Lock()
	if h.released {
		h.mu.Unlock()
		return
	}
	h.released = true
	h.mu.Unlock()
	h.obj.releaseHolder()
}
