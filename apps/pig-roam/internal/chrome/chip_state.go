package chrome

// What the owner's Plugins chip says (target §21, "Plugins"), the first that
// applies: "Apply failed" (a plugin failing now on a running host, by the
// control plugin's own rule, `failingPlugins` over `failures`), "Restart
// needed" (base files changed: only a restart loads them, and it rebuilds every
// changed plugin too), "n plugins changed" (changed or needing install, each
// once), else no chip.
//
// Upstream: apps/p4/plugins/chrome/chip-state.ts.

// ChipKind is what the chip says.
type ChipKind string

// The chip's kinds: a failure, a restart needed, how many plugins changed, or nothing.
const (
	ChipFailed  ChipKind = "failed"
	ChipRestart ChipKind = "restart"
	ChipChanged ChipKind = "changed"
	ChipNone    ChipKind = "none"
)

// ChipState is the chip's state; Count is set only for ChipChanged.
type ChipState struct {
	Kind  ChipKind
	Count int
}

// PluginMarks are the plugins' marks: changed (Dirty), needing install, and the
// base files changed since the server started.
type PluginMarks struct {
	Dirty   []string
	Install []string
	Set     bool
	Base    []string
}

// HostRef names a host that runs plugins (`server`, `web`, ...).
type HostRef struct {
	Kind string
}

// PluginFailure is one plugin failing on a host, with the lines saying why.
type PluginFailure struct {
	Plugin string
	Lines  []string
}

// HostFailures is what fails on one running host now.
type HostFailures struct {
	Host   HostRef
	Failed []PluginFailure
}

// FailingPlugins is the plugins failing now on some host that runs (the control
// plugin's `failingPlugins`); the last apply is not read.
func FailingPlugins(failures []HostFailures) map[string]struct{} {
	failing := map[string]struct{}{}
	for _, host := range failures {
		for _, failed := range host.Failed {
			failing[failed.Plugin] = struct{}{}
		}
	}
	return failing
}

// ChipStateOf is the chip's state over the plugins' marks and each running
// host's failures now (see the file's head).
func ChipStateOf(marks PluginMarks, failures []HostFailures) ChipState {
	if len(FailingPlugins(failures)) > 0 {
		return ChipState{Kind: ChipFailed}
	}
	if len(marks.Base) > 0 {
		return ChipState{Kind: ChipRestart}
	}
	changed := map[string]struct{}{}
	for _, plugin := range marks.Dirty {
		changed[plugin] = struct{}{}
	}
	for _, plugin := range marks.Install {
		changed[plugin] = struct{}{}
	}
	if len(changed) > 0 {
		return ChipState{Kind: ChipChanged, Count: len(changed)}
	}
	return ChipState{Kind: ChipNone}
}
