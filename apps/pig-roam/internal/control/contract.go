package control

import (
	"fmt"
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Shared Chord schemas for the control contracts (upstream contract.ts).
var (
	FailedPluginSchema = contracts.Obj(
		contracts.Prop("plugin", contracts.Str()),
		contracts.Prop("lines", contracts.Arr(contracts.Str())),
	)
	AppliedHostSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("reloaded")),
			contracts.Prop("host", contracts.Str()),
			contracts.Prop("failed", contracts.Arr(FailedPluginSchema)),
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
	ServerBaseSchema     = contracts.OneOf("web", "server", "worker")
	BaseComparisonSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("compared"))),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("not_compared")),
			contracts.Prop("failed", contracts.Arr(contracts.Obj(
				contracts.Prop("base", ServerBaseSchema),
				contracts.Prop("error", contracts.Str()),
			))),
		),
	})
	ApplyRecordSchema = contracts.Obj(
		contracts.Prop("seq", contracts.Int()),
		contracts.Prop("appliedAt", contracts.Int()),
		contracts.Prop("steps", contracts.Arr(contracts.Obj(
			contracts.Prop("name", contracts.Str()),
			contracts.Prop("hosts", contracts.Arr(AppliedHostSchema)),
		))),
		contracts.Prop("stopped", contracts.Union([]contracts.Schema{
			contracts.Nul(),
			contracts.Obj(
				contracts.Prop("step", contracts.Str()),
				contracts.Prop("lines", contracts.Arr(contracts.Str())),
			),
		})),
		contracts.Prop("restartNeeded", contracts.Arr(contracts.Str())),
		contracts.Prop("comparison", BaseComparisonSchema),
	)
	RunningHostSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("server"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("web"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("session")), contracts.Prop("session", contracts.Str())),
	})
	HostFailuresSchema = contracts.Obj(
		contracts.Prop("host", RunningHostSchema),
		contracts.Prop("failed", contracts.Arr(FailedPluginSchema)),
	)
	PluginRowSchema = contracts.Obj(
		contracts.Prop("plugin", contracts.Str()),
		contracts.Prop("root", contracts.Str()),
		contracts.Prop("facets", contracts.Arr(contracts.Str())),
	)
	ProblemRowSchema = contracts.Obj(
		contracts.Prop("path", contracts.Str()),
		contracts.Prop("root", contracts.Str()),
		contracts.Prop("error", contracts.Str()),
	)
	PluginMarksSchema = contracts.Obj(
		contracts.Prop("dirty", contracts.Arr(contracts.Str())),
		contracts.Prop("install", contracts.Arr(contracts.Str())),
		contracts.Prop("set", contracts.Bool()),
		contracts.Prop("base", contracts.Arr(contracts.Str())),
	)
)

// ControlPluginsV1 is `<plugin>.plugins` version 1: the live view and `apply()`,
// before Restart (see ControlPlugins); what a page from before a restart holds.
var ControlPluginsV1 = mustControlPluginsV1()

// ControlPlugins is the owner's live view of plugins (version 2), adding
// `supervised` and `restart()`. Version 1 is still served via ControlPluginsAccepts.
var ControlPlugins = mustControlPluginsV2()

// ControlPluginsAccepts accepts version 1 holders (pages still open from before
// a restart), which have the same members except `supervised` and `restart`.
var ControlPluginsAccepts = contracts.AcceptsTable{
	contracts.Entry[contracts.VersionMappings]{
		Name:  "1",
		Value: contracts.VersionMappings{},
	},
}

func mustControlPluginsV1() *contracts.Contract {
	admission := contracts.Obj()
	c, err := contracts.Remote(PluginID(ShortPlugins), contracts.RemoteDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
			return base.ServerAddress(), nil
		},
		Admission: &admission,
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("plugins", contracts.WhileFollowed(contracts.Arr(PluginRowSchema))),
			contracts.StateEntry("problems", contracts.WhileFollowed(contracts.Arr(ProblemRowSchema))),
			contracts.StateEntry("marks", PluginMarksSchema),
			contracts.StateEntry("failures", contracts.Arr(HostFailuresSchema)),
			contracts.StateEntry("lastApply", contracts.Union([]contracts.Schema{contracts.Nul(), ApplyRecordSchema})),
		},
		Methods: []contracts.RemoteMethodEntry{
			contracts.Meth("apply", contracts.NewMethod(
				contracts.Obj(),
				contracts.Obj(contracts.Prop("seq", contracts.Int())),
			)),
		},
	})
	if err != nil {
		panic(fmt.Sprintf("p4 control: define ControlPluginsV1: %v", err))
	}
	return c
}

func mustControlPluginsV2() *contracts.Contract {
	c, err := contracts.Evolve(ControlPluginsV1, func(e *contracts.RemoteEditor) *contracts.RemoteEditor {
		return e.AddState("supervised", contracts.Bool()).
			AddMethod("restart", contracts.Obj(), contracts.Obj())
	})
	if err != nil {
		panic(fmt.Sprintf("p4 control: evolve ControlPlugins: %v", err))
	}
	return c
}

// FailingPlugins returns the plugins failing now on some host that runs
// (`<plugin>.plugins`' `failures`); the last apply is not read.
func FailingPlugins(failures []base.HostFailures) map[base.PluginPath]bool {
	failing := make(map[base.PluginPath]bool)
	for _, hf := range failures {
		for _, f := range hf.Failed {
			failing[f.Plugin] = true
		}
	}
	return failing
}

// PluginStateKind discriminates PluginState on the owner's Plugins tab.
type PluginStateKind string

const (
	PluginStateNeedsInstall PluginStateKind = "needs_install"
	PluginStateFailed       PluginStateKind = "failed"
	PluginStateChanged      PluginStateKind = "changed"
	PluginStateLoaded       PluginStateKind = "loaded"
)

// PluginState is a plugin's computed state on the owner's Plugins tab
// (upstream contract.ts).
type PluginState struct {
	Kind         PluginStateKind `json:"kind"`
	ChangedSince bool            `json:"changedSince,omitempty"`
}

// ComputePluginState returns plugin's state, the first rule that applies:
// needs install (`marks.Install`); failed (`failing`), with ChangedSince when
// also dirty (a failed build Chord keeps dirty is never shown as merely
// changed); changed (`marks.Dirty`); loaded.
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
