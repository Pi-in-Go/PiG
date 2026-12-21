// Package control ports upstream apps/p4/plugins/control/ (backend):
// ControlPlugins remote contract (p4.control.plugins), failingPlugins/pluginState
// helpers, applyAnswer formatting, ServerCommands contributions ('stop' & 'apply'),
// and servePluginsObject (owner-only admission, lazy RecordBases, zero-copy following).
package control

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// PluginNamespace is the maker of the control plugin's names (apps/p4/plugins/control/plugin.ts).
var PluginNamespace = mustPluginNamespace("p4.control")

func mustPluginNamespace(name string) base.PluginNamespace {
	ns, err := base.NewPluginNamespace(name)
	if err != nil {
		panic(err)
	}
	return ns
}

func mustPluginID(ns base.PluginNamespace, short string) string {
	id, err := ns.ID(short)
	if err != nil {
		panic(err)
	}
	return id
}

// ControlPluginsContract is the remote contract p4.control.plugins v1 (apps/p4/plugins/control/contract.ts:128).
var ControlPluginsContract = mustControlPluginsContract()

func mustControlPluginsContract() *contracts.Contract {
	failedPluginSchema := contracts.Obj(
		contracts.Prop("plugin", contracts.Str()),
		contracts.Prop("lines", contracts.Arr(contracts.Str())),
	)
	appliedHostSchema := contracts.Union([]contracts.Schema{
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("reloaded")),
			contracts.Prop("host", contracts.Str()),
			contracts.Prop("failed", contracts.Arr(failedPluginSchema)),
		),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("stopped")),
			contracts.Prop("host", contracts.Str()),
		),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("failed")),
			contracts.Prop("host", contracts.Str()),
			contracts.Prop("lines", contracts.Arr(contracts.Str())),
		),
	})
	serverBaseSchema := contracts.OneOf("web", "server", "worker")
	baseComparisonSchema := contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("compared"))),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("not_compared")),
			contracts.Prop("failed", contracts.Arr(contracts.Obj(
				contracts.Prop("base", serverBaseSchema),
				contracts.Prop("error", contracts.Str()),
			))),
		),
	})
	applyRecordSchema := contracts.Obj(
		contracts.Prop("seq", contracts.Int()),
		contracts.Prop("appliedAt", contracts.Int()),
		contracts.Prop("steps", contracts.Arr(contracts.Obj(
			contracts.Prop("name", contracts.Str()),
			contracts.Prop("hosts", contracts.Arr(appliedHostSchema)),
		))),
		contracts.Prop("stopped", contracts.Union([]contracts.Schema{
			contracts.Nul(),
			contracts.Obj(
				contracts.Prop("step", contracts.Str()),
				contracts.Prop("lines", contracts.Arr(contracts.Str())),
			),
		})),
		contracts.Prop("restartNeeded", contracts.Arr(contracts.Str())),
		contracts.Prop("comparison", baseComparisonSchema),
	)
	runningHostSchema := contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("server"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("web"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("session")), contracts.Prop("session", contracts.Str())),
	})
	hostFailuresSchema := contracts.Obj(
		contracts.Prop("host", runningHostSchema),
		contracts.Prop("failed", contracts.Arr(failedPluginSchema)),
	)
	pluginRowSchema := contracts.Obj(
		contracts.Prop("plugin", contracts.Str()),
		contracts.Prop("root", contracts.Str()),
		contracts.Prop("facets", contracts.Arr(contracts.Str())),
	)
	problemRowSchema := contracts.Obj(
		contracts.Prop("path", contracts.Str()),
		contracts.Prop("root", contracts.Str()),
		contracts.Prop("error", contracts.Str()),
	)
	pluginMarksSchema := contracts.Obj(
		contracts.Prop("dirty", contracts.Arr(contracts.Str())),
		contracts.Prop("install", contracts.Arr(contracts.Str())),
		contracts.Prop("set", contracts.Bool()),
		contracts.Prop("base", contracts.Arr(contracts.Str())),
	)

	c, err := contracts.Remote(mustPluginID(PluginNamespace, "plugins"), contracts.RemoteDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
			return base.ServerAddress(), nil
		},
		Admission: new(contracts.Obj()),
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("plugins", contracts.Arr(pluginRowSchema)),
			contracts.StateEntry("problems", contracts.Arr(problemRowSchema)),
			contracts.StateEntry("marks", pluginMarksSchema),
			contracts.StateEntry("failures", contracts.Arr(hostFailuresSchema)),
			contracts.StateEntry("lastApply", contracts.Union([]contracts.Schema{contracts.Nul(), applyRecordSchema})),
		},
		Methods: []contracts.RemoteMethodEntry{
			contracts.Meth("apply", contracts.NewMethod(
				contracts.Obj(),
				contracts.Obj(contracts.Prop("seq", contracts.Int())),
			)),
		},
	})
	if err != nil {
		panic(fmt.Sprintf("p4 control: define ControlPluginsContract: %v", err))
	}
	return c
}

// FailingPlugins returns the set of plugins failing now on any running host
// (apps/p4/plugins/control/contract.ts:151).
func FailingPlugins(failures []base.HostFailures) map[base.PluginPath]bool {
	out := make(map[base.PluginPath]bool)
	for _, hf := range failures {
		for _, f := range hf.Failed {
			out[f.Plugin] = true
		}
	}
	return out
}

// PluginStateKind discriminates PluginState.
type PluginStateKind string

const (
	PluginStateNeedsInstall PluginStateKind = "needs_install"
	PluginStateFailed       PluginStateKind = "failed"
	PluginStateChanged      PluginStateKind = "changed"
	PluginStateLoaded       PluginStateKind = "loaded"
)

// PluginState is a plugin's computed state on the Plugins tab (apps/p4/plugins/control/contract.ts:158).
type PluginState struct {
	Kind         PluginStateKind `json:"kind"`
	ChangedSince bool            `json:"changedSince,omitempty"`
}

// ComputePluginState applies the upstream precedence rule:
// needs_install > failed[+changedSince] > changed > loaded (apps/p4/plugins/control/contract.ts:169).
func ComputePluginState(plugin base.PluginPath, marks base.PluginMarks, failing map[base.PluginPath]bool) PluginState {
	if slices.Contains(marks.Install, plugin) {
		return PluginState{Kind: PluginStateNeedsInstall}
	}
	dirty := slices.Contains(marks.Dirty, plugin)
	if failing[plugin] {
		return PluginState{Kind: PluginStateFailed, ChangedSince: dirty}
	}
	if dirty {
		return PluginState{Kind: PluginStateChanged}
	}
	return PluginState{Kind: PluginStateLoaded}
}

// ApplyAnswer formats an ApplyRecord into an ApplyAnswer with the exact CLI lines
// (apps/p4/plugins/control/answer.ts:11).
func ApplyAnswer(record base.ApplyRecord) base.ApplyAnswer {
	var lines []string
	for _, step := range record.Steps {
		for _, h := range step.Hosts {
			lines = append(lines, hostLines(step.Name, h)...)
		}
	}
	if record.Stopped != nil {
		lines = append(lines, fmt.Sprintf("stopped at its %s step", record.Stopped.Step))
		lines = append(lines, indented(record.Stopped.Lines)...)
	}
	if len(record.RestartNeeded) > 0 {
		lines = append(lines, fmt.Sprintf("restart needed: %s (pig-roam restart applies it)", strings.Join(record.RestartNeeded, ", ")))
	}
	if record.Comparison.Kind == "not_compared" {
		for _, f := range record.Comparison.Failed {
			lines = append(lines, fmt.Sprintf("base not compared: %s: %s", f.Base, f.Error))
		}
	}
	if lines == nil {
		lines = []string{}
	}
	return base.ApplyAnswer{
		ApplyRecord: record,
		Lines:       lines,
	}
}

func hostLines(step string, h base.AppliedHost) []string {
	first := fmt.Sprintf("%s  %s", step, h.Host)
	switch h.Kind {
	case "reloaded":
		if len(h.Failed) == 0 {
			return []string{first + "  reloaded"}
		}
		names := make([]string, len(h.Failed))
		for i, f := range h.Failed {
			names[i] = string(f.Plugin)
		}
		out := []string{fmt.Sprintf("%s  failed: %s", first, strings.Join(names, ", "))}
		for _, f := range h.Failed {
			out = append(out, indented(f.Lines)...)
		}
		return out
	case "stopped":
		return []string{first + "  stopped"}
	case "failed":
		out := []string{first + "  failed"}
		out = append(out, indented(h.Lines)...)
		return out
	default:
		return []string{first + "  " + h.Kind}
	}
}

func indented(lines []string) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = "    " + line
	}
	return out
}

// StopCommand returns the 'stop' ServerCommand contribution (apps/p4/plugins/control/server.ts:15).
func StopCommand(runtime func() *base.ServerRuntime) base.ServerCommand {
	return base.ServerCommand{
		Name: "stop",
		Run: func(_ context.Context) (delta.JsonValue, error) {
			if rt := runtime(); rt != nil && rt.Stop != nil {
				rt.Stop()
			}
			return "stopping", nil
		},
	}
}

// ApplyCommand returns the 'apply' ServerCommand contribution (apps/p4/plugins/control/server.ts:27).
func ApplyCommand(runtime func() *base.ServerRuntime) base.ServerCommand {
	return base.ServerCommand{
		Name: "apply",
		Run: func(ctx context.Context) (delta.JsonValue, error) {
			rt := runtime()
			if rt == nil || rt.Apply == nil {
				return nil, fmt.Errorf("control: apply unavailable")
			}
			res, err := rt.Apply(ctx)
			if err != nil {
				return nil, err
			}
			ans := ApplyAnswer(res.Record)
			raw, err := json.Marshal(ans)
			if err != nil {
				return nil, err
			}
			var val delta.JsonValue
			if err := json.Unmarshal(raw, &val); err != nil {
				return nil, err
			}
			return val, nil
		},
	}
}

// PluginsObject is the server-side handler for p4.control.plugins (apps/p4/plugins/control/plugins-object.ts:11).
// It enforces owner-only admission, triggers RecordBases() on live activation, and follows ServerRuntime.Plugins
// without copying per holder.
type PluginsObject struct {
	runtime func() *base.ServerRuntime
	world   func() *things.World
}

// NewPluginsObject constructs a PluginsObject over runtime and Things world.
func NewPluginsObject(runtime func() *base.ServerRuntime, world func() *things.World) *PluginsObject {
	return &PluginsObject{runtime: runtime, world: world}
}

// Admit checks that principal is the Pi owner (admitOwner) (apps/p4/plugins/control/plugins-object.ts:28).
func (p *PluginsObject) Admit(principal base.P4Principal) error {
	if principal.Kind != "person" {
		return data.Forbidden("control: owner only")
	}
	if p.world == nil {
		return data.Forbidden("control: owner only")
	}
	w := p.world()
	if w == nil || !w.IsOwner(string(principal.Person)) {
		return data.Forbidden("control: owner only")
	}
	return nil
}

// OnLive triggers lazy base recording so "restart needed" detects edits before the first apply
// (apps/p4/plugins/control/plugins-object.ts:18).
func (p *PluginsObject) OnLive() {
	rt := p.runtime()
	if rt != nil && rt.Plugins.RecordBases != nil {
		rt.Plugins.RecordBases()
	}
}

// Snapshot returns the current live plugin state for an admitted owner.
func (p *PluginsObject) Snapshot() (
	plugins []base.PluginRow,
	problems []base.ProblemRow,
	marks base.PluginMarks,
	failures []base.HostFailures,
	lastApply *base.ApplyRecord,
) {
	rt := p.runtime()
	if rt == nil {
		return nil, nil, base.PluginMarks{}, nil, nil
	}
	if rt.Plugins.Discovery != nil {
		disc := rt.Plugins.Discovery.Value()
		plugins = disc.Plugins
		problems = disc.Problems
	}
	if rt.Plugins.Marks != nil {
		marks = rt.Plugins.Marks.Value()
	}
	if rt.Plugins.Failures != nil {
		failures = rt.Plugins.Failures.Value()
	}
	if rt.Plugins.LastApply != nil {
		lastApply = rt.Plugins.LastApply.Value()
	}
	return plugins, problems, marks, failures, lastApply
}

// Apply runs ServerRuntime.Apply and returns the settled record's seq (apps/p4/plugins/control/plugins-object.ts:25).
func (p *PluginsObject) Apply(ctx context.Context) (int, error) {
	rt := p.runtime()
	if rt == nil || rt.Apply == nil {
		return 0, fmt.Errorf("control: apply unavailable")
	}
	res, err := rt.Apply(ctx)
	if err != nil {
		return 0, err
	}
	return res.Record.Seq, nil
}

// ServerFacet returns the p4.control server Chord facet contributing the 'stop' and 'apply' ServerCommands
// (apps/p4/plugins/control/server.ts:13).
func ServerFacet(runtime func() *base.ServerRuntime) host.Facet {
	return host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		if err := self.Contribute(base.EraseRegistry(base.ServerCommandsRegistry), StopCommand(runtime)); err != nil {
			return err
		}
		return self.Contribute(base.EraseRegistry(base.ServerCommandsRegistry), ApplyCommand(runtime))
	})
}
