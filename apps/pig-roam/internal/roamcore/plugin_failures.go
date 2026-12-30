// This file ports upstream apps/p4/src/plugin-failures.ts (and its failure-line
// helper apps/p4/src/failure-lines.ts plus runsAll from api/v1/server.ts):
// per-host live plugin failure tracking with monotonic worker incarnation
// fencing and change-deduplicated publication.
package roamcore

import (
	"fmt"
	"strings"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

// BaseHost identifies a base host ("server" or "web").
type BaseHost string

const (
	BaseHostServer BaseHost = "server"
	BaseHostWeb    BaseHost = "web"
)

// PluginFailureInput represents a single plugin failure from a load or reload report.
type PluginFailureInput struct {
	Plugin string
	Error  any
}

// LoadReport carries the failed plugins reported when a host loads plugins.
type LoadReport struct {
	Failed []PluginFailureInput
}

// ReloadReport carries the outcome of reloading plugins on a host.
type ReloadReport struct {
	Added   []string
	Changed []string
	Removed []string
	Failed  []PluginFailureInput
}

// BuiltScript describes the build outcome of one plugin facet script.
type BuiltScript struct {
	Kind   string   // "script" | "failed"
	Digest string   // populated when Kind == "script"
	Errors []string // populated when Kind == "failed"
}

// PluginScriptInfo identifies a plugin and its built script outcome.
type PluginScriptInfo struct {
	PluginName string
	PluginDir  string
	Built      BuiltScript
}

// LoadedScript records the digest and directory of a script running on a worker.
type LoadedScript struct {
	Digest string
	Dir    string
}

// WorkerPluginsReport is a runner's status report for one session worker incarnation.
type WorkerPluginsReport struct {
	Kind        string // "ready" | "reloaded" | "runs" | "exited"
	Incarnation base.WorkerIncarnation
	Failed      []PluginFailureInput
}

// LinesOf splits err's message into lines (upstream failure-lines.ts linesOf).
func LinesOf(err any) []string {
	if err == nil {
		return []string{""}
	}
	var text string
	if e, ok := err.(error); ok {
		text = e.Error()
	} else {
		text = fmt.Sprint(err)
	}
	return strings.Split(text, "\n")
}

// FailedPluginsFrom converts raw plugin failures into []base.FailedPlugin
// (upstream failure-lines.ts failedPlugins).
func FailedPluginsFrom(failed []PluginFailureInput) []base.FailedPlugin {
	out := make([]base.FailedPlugin, len(failed))
	for i, f := range failed {
		out[i] = base.FailedPlugin{
			Plugin: base.PluginPath(f.Plugin),
			Lines:  LinesOf(f.Error),
		}
	}
	return out
}

// RunsAll reports whether a worker running `runs` already runs every plugin in
// `scripts` at its exact digest and directory. Returns false whenever any
// script in `scripts` failed to build, is missing from `runs`, or differs in
// digest or directory (upstream api/v1/server.ts runsAll).
func RunsAll(runs map[string]LoadedScript, scripts []PluginScriptInfo) bool {
	if len(runs) != len(scripts) {
		return false
	}
	for _, s := range scripts {
		if s.Built.Kind != "script" {
			return false
		}
		got, ok := runs[s.PluginName]
		if !ok || got.Digest != s.Built.Digest || got.Dir != s.PluginDir {
			return false
		}
	}
	return true
}

type sessionFailureEntry struct {
	session     base.SessionId
	incarnation base.WorkerIncarnation
	shown       *base.HostFailures
}

// PluginFailures tracks each running host's current complete failure list
// (upstream apps/p4/src/plugin-failures.ts:35): server, web, then each session
// worker in start order, fenced by monotonic WorkerIncarnation. Unchanged
// entries keep their *base.HostFailures pointer identity across updates, and
// no-op updates publish nothing.
type PluginFailures struct {
	mu       sync.Mutex
	base     map[BaseHost]*base.HostFailures
	sessions []*sessionFailureEntry
	Followed *base.FollowedValue[[]*base.HostFailures]
}

// NewPluginFailures creates an empty PluginFailures tracker.
func NewPluginFailures() *PluginFailures {
	return &PluginFailures{
		base:     make(map[BaseHost]*base.HostFailures),
		Followed: base.NewFollowedValue([]*base.HostFailures{}),
	}
}

// ServerStarted records the server's initial load report.
func (p *PluginFailures) ServerStarted(report LoadReport) {
	p.BaseReported(BaseHostServer, FailedPluginsFrom(report.Failed))
}

// WebStarted records the page's first web script build report; subsequent calls
// are ignored (later web updates arrive via apply steps calling BaseReported).
func (p *PluginFailures) WebStarted(failed []base.FailedPlugin) {
	p.mu.Lock()
	if _, exists := p.base[BaseHostWeb]; exists {
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	p.BaseReported(BaseHostWeb, failed)
}

// BaseReported sets host's complete failure list, publishing only if it changed.
func (p *PluginFailures) BaseReported(host BaseHost, failed []base.FailedPlugin) {
	p.mu.Lock()
	if failed == nil {
		failed = []base.FailedPlugin{}
	}
	if cur, ok := p.base[host]; ok && sameFailures(cur.Failed, failed) {
		p.mu.Unlock()
		return
	}
	p.base[host] = &base.HostFailures{
		Host:   base.RunningHost{Kind: string(host)},
		Failed: cloneFailedPlugins(failed),
	}
	snapshot := p.snapshotLocked()
	p.mu.Unlock()
	p.Followed.Set(snapshot)
}

// Worker processes a runner's report for session's worker incarnation.
func (p *PluginFailures) Worker(session base.SessionId, report WorkerPluginsReport) {
	p.mu.Lock()
	idx := p.findSessionLocked(session)
	var cur *sessionFailureEntry
	if idx >= 0 {
		cur = p.sessions[idx]
	}

	switch report.Kind {
	case "ready":
		// Older than the current worker: a late ready of one replaced.
		if cur != nil && report.Incarnation < cur.incarnation {
			p.mu.Unlock()
			return
		}
		failed := FailedPluginsFrom(report.Failed)
		// If the session's entry is still shown, already last, and has the exact
		// same failures, only raise the incarnation without republishing.
		if cur != nil && sameFailures(cur.shown.Failed, failed) && idx == len(p.sessions)-1 {
			cur.incarnation = report.Incarnation
			p.mu.Unlock()
			return
		}
		// New worker entry goes last.
		if idx >= 0 {
			p.sessions = append(p.sessions[:idx], p.sessions[idx+1:]...)
		}
		p.sessions = append(p.sessions, &sessionFailureEntry{
			session:     session,
			incarnation: report.Incarnation,
			shown: &base.HostFailures{
				Host:   base.RunningHost{Kind: "session", Session: session},
				Failed: failed,
			},
		})
	case "reloaded", "runs":
		if cur == nil || cur.incarnation != report.Incarnation {
			p.mu.Unlock()
			return
		}
		var failed []base.FailedPlugin
		if report.Kind == "runs" {
			failed = []base.FailedPlugin{}
		} else {
			failed = FailedPluginsFrom(report.Failed)
		}
		if sameFailures(cur.shown.Failed, failed) {
			p.mu.Unlock()
			return
		}
		cur.shown = &base.HostFailures{
			Host:   cur.shown.Host,
			Failed: failed,
		}
	case "exited":
		if cur == nil || cur.incarnation != report.Incarnation {
			p.mu.Unlock()
			return
		}
		p.sessions = append(p.sessions[:idx], p.sessions[idx+1:]...)
	default:
		p.mu.Unlock()
		return
	}

	snapshot := p.snapshotLocked()
	p.mu.Unlock()
	p.Followed.Set(snapshot)
}

func (p *PluginFailures) findSessionLocked(session base.SessionId) int {
	for i, e := range p.sessions {
		if e.session == session {
			return i
		}
	}
	return -1
}

func (p *PluginFailures) snapshotLocked() []*base.HostFailures {
	out := make([]*base.HostFailures, 0, len(p.base)+len(p.sessions))
	for _, host := range []BaseHost{BaseHostServer, BaseHostWeb} {
		if entry, ok := p.base[host]; ok {
			out = append(out, entry)
		}
	}
	for _, s := range p.sessions {
		out = append(out, s.shown)
	}
	return out
}

func sameFailures(a, b []base.FailedPlugin) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Plugin != b[i].Plugin || len(a[i].Lines) != len(b[i].Lines) {
			return false
		}
		for j := range a[i].Lines {
			if a[i].Lines[j] != b[i].Lines[j] {
				return false
			}
		}
	}
	return true
}

func cloneFailedPlugins(in []base.FailedPlugin) []base.FailedPlugin {
	if len(in) == 0 {
		return []base.FailedPlugin{}
	}
	out := make([]base.FailedPlugin, len(in))
	for i, f := range in {
		lines := make([]string, len(f.Lines))
		copy(lines, f.Lines)
		out[i] = base.FailedPlugin{Plugin: f.Plugin, Lines: lines}
	}
	return out
}
