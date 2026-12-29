package roamapi

import "github.com/Pi-in-Go/PiG/chord/next/contracts"

// Plugin state shapes and schemas (apps/p4/src/api/v1/shared/plugin-state.ts).

// FailedPlugin is one plugin's failure on one host: lines formatted by Chord.
type FailedPlugin struct {
	Plugin PluginPath `json:"plugin"`
	Lines  []string   `json:"lines"`
}

// AppliedHost is one host's outcome in an apply step:
// kind is "reloaded", "stopped", or "failed".
type AppliedHost struct {
	Kind   string         `json:"kind"`
	Host   string         `json:"host"`
	Failed []FailedPlugin `json:"failed,omitempty"`
	Lines  []string       `json:"lines,omitempty"`
}

// ServerBase names one of p4's base code units: "web", "server", or "worker".
type ServerBase string

const (
	BaseWeb    ServerBase = "web"
	BaseServer ServerBase = "server"
	BaseWorker ServerBase = "worker"
)

// BaseComparisonFailure records a base whose scan failed or timed out.
type BaseComparisonFailure struct {
	Base  ServerBase `json:"base"`
	Error string     `json:"error"`
}

// BaseComparison records whether an apply compared every base:
// kind is "compared" or "not_compared".
type BaseComparison struct {
	Kind   string                  `json:"kind"`
	Failed []BaseComparisonFailure `json:"failed,omitempty"`
}

// ApplyStepRecord is one step's hosts in an ApplyRecord.
type ApplyStepRecord struct {
	Name  string        `json:"name"`
	Hosts []AppliedHost `json:"hosts"`
}

// ApplyStopped describes the step that stopped an apply.
type ApplyStopped struct {
	Step  string   `json:"step"`
	Lines []string `json:"lines"`
}

// ApplyRecord is one settled apply recorded by the base's apply path.
type ApplyRecord struct {
	Seq           int               `json:"seq"`
	AppliedAt     EpochMs           `json:"appliedAt"`
	Steps         []ApplyStepRecord `json:"steps"`
	Stopped       *ApplyStopped     `json:"stopped"`
	RestartNeeded []string          `json:"restartNeeded"`
	Comparison    BaseComparison    `json:"comparison"`
}

// RunningHost identifies a running host ("server", "web", or "session").
type RunningHost struct {
	Kind    string    `json:"kind"`
	Session SessionID `json:"session,omitempty"`
}

// HostFailures lists current failing plugins on a running host.
type HostFailures struct {
	Host   RunningHost    `json:"host"`
	Failed []FailedPlugin `json:"failed"`
}

// PluginRow describes a plugin found during discovery.
type PluginRow struct {
	Plugin PluginPath `json:"plugin"`
	Root   string     `json:"root"`
	Facets []string   `json:"facets"`
}

// ProblemRow describes a path reported by discovery.
type ProblemRow struct {
	Path  string `json:"path"`
	Root  string `json:"root"`
	Error string `json:"error"`
}

// PluginMarks holds the plugins' marks: dirty, install, set, and changed base files.
type PluginMarks struct {
	Dirty   []PluginPath `json:"dirty"`
	Install []PluginPath `json:"install"`
	Set     bool         `json:"set"`
	Base    []string     `json:"base"`
}

// Chord schemas mirroring upstream shared/plugin-state.ts.
var (
	FailedPluginSchema = contracts.Obj(
		contracts.Prop("plugin", PluginPathSchema),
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

	ServerBaseSchema = contracts.OneOf("web", "server", "worker")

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
		contracts.Prop("appliedAt", EpochMsSchema),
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
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("session")),
			contracts.Prop("session", SessionIDSchema),
		),
	})

	HostFailuresSchema = contracts.Obj(
		contracts.Prop("host", RunningHostSchema),
		contracts.Prop("failed", contracts.Arr(FailedPluginSchema)),
	)

	PluginRowSchema = contracts.Obj(
		contracts.Prop("plugin", PluginPathSchema),
		contracts.Prop("root", contracts.Str()),
		contracts.Prop("facets", contracts.Arr(contracts.Str())),
	)

	ProblemRowSchema = contracts.Obj(
		contracts.Prop("path", contracts.Str()),
		contracts.Prop("root", contracts.Str()),
		contracts.Prop("error", contracts.Str()),
	)

	PluginMarksSchema = contracts.Obj(
		contracts.Prop("dirty", contracts.Arr(PluginPathSchema)),
		contracts.Prop("install", contracts.Arr(PluginPathSchema)),
		contracts.Prop("set", contracts.Bool()),
		contracts.Prop("base", contracts.Arr(contracts.Str())),
	)
)
