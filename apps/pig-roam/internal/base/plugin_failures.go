package base

import (
	"fmt"
	"strings"
	"sync"

	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// BaseHost identifies a base host ("server" or "web") in PluginFailures.
type BaseHost string

const (
	BaseHostServer BaseHost = "server"
	BaseHostWeb    BaseHost = "web"
)

// LinesOf splits an error's message into lines (apps/p4/src/failure-lines.ts:8).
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

// FailedPluginsFrom converts Chord PluginFailures into []FailedPlugin
// (apps/p4/src/failure-lines.ts:13).
func FailedPluginsFrom(failed []host.PluginFailure) []FailedPlugin {
	out := make([]FailedPlugin, len(failed))
	for i, f := range failed {
		out[i] = FailedPlugin{
			Plugin: PluginPath(f.Plugin),
			Lines:  LinesOf(f.Error),
		}
	}
	return out
}

type sessionFailureEntry struct {
	session     SessionId
	incarnation WorkerIncarnation
	shown       HostFailures
}

// PluginFailures tracks the live complete plugin failure list per running host
// (server, web, and each session worker ordered by start and fenced by monotonic
// WorkerIncarnation) (apps/p4/src/plugin-failures.ts:35).
type PluginFailures struct {
	mu       sync.Mutex
	base     map[BaseHost]*HostFailures
	sessions []*sessionFailureEntry // preserves insertion/start order
	Followed *FollowedValue[[]HostFailures]
}

// NewPluginFailures creates an empty PluginFailures tracker.
func NewPluginFailures() *PluginFailures {
	return &PluginFailures{
		base:     make(map[BaseHost]*HostFailures),
		Followed: NewFollowedValue([]HostFailures{}),
	}
}

// ServerStarted records the server's initial load report.
func (p *PluginFailures) ServerStarted(report host.LoadReport) {
	p.BaseReported(BaseHostServer, FailedPluginsFrom(report.Failed))
}

// WebStarted records the page's first web script build report; later calls are ignored
// (subsequent updates come from apply steps via BaseReported).
func (p *PluginFailures) WebStarted(failed []FailedPlugin) {
	p.mu.Lock()
	_, exists := p.base[BaseHostWeb]
	p.mu.Unlock()
	if exists {
		return
	}
	p.BaseReported(BaseHostWeb, failed)
}

// BaseReported updates the complete failure list for a base host if it changed.
func (p *PluginFailures) BaseReported(bh BaseHost, failed []FailedPlugin) {
	p.mu.Lock()
	if failed == nil {
		failed = []FailedPlugin{}
	}
	if cur, ok := p.base[bh]; ok && sameFailures(cur.Failed, failed) {
		p.mu.Unlock()
		return
	}
	p.base[bh] = &HostFailures{
		Host:   RunningHost{Kind: string(bh)},
		Failed: cloneFailures(failed),
	}
	snapshot := p.snapshotLocked()
	p.mu.Unlock()
	p.Followed.Set(snapshot)
}

// Worker processes a runner's report for a session worker, fenced by WorkerIncarnation.
func (p *PluginFailures) Worker(session SessionId, report WorkerPluginsReport) {
	p.mu.Lock()
	idx := p.findSessionLocked(session)
	var cur *sessionFailureEntry
	if idx >= 0 {
		cur = p.sessions[idx]
	}

	switch report.Kind {
	case "ready":
		if cur != nil && report.Incarnation < cur.incarnation {
			p.mu.Unlock()
			return
		}
		failed := FailedPluginsFrom(report.Failed)
		// If entry is already last and has identical failures, only raise incarnation without republishing.
		if cur != nil && sameFailures(cur.shown.Failed, failed) && idx == len(p.sessions)-1 {
			cur.incarnation = report.Incarnation
			p.mu.Unlock()
			return
		}
		if idx >= 0 {
			p.sessions = append(p.sessions[:idx], p.sessions[idx+1:]...)
		}
		p.sessions = append(p.sessions, &sessionFailureEntry{
			session:     session,
			incarnation: report.Incarnation,
			shown: HostFailures{
				Host:   RunningHost{Kind: "session", Session: session},
				Failed: failed,
			},
		})
	case "reloaded", "runs":
		if cur == nil || cur.incarnation != report.Incarnation {
			p.mu.Unlock()
			return
		}
		var failed []FailedPlugin
		if report.Kind == "runs" {
			failed = []FailedPlugin{}
		} else {
			failed = FailedPluginsFrom(report.Failed)
		}
		if sameFailures(cur.shown.Failed, failed) {
			p.mu.Unlock()
			return
		}
		cur.shown = HostFailures{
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

func (p *PluginFailures) findSessionLocked(session SessionId) int {
	for i, e := range p.sessions {
		if e.session == session {
			return i
		}
	}
	return -1
}

func (p *PluginFailures) snapshotLocked() []HostFailures {
	out := make([]HostFailures, 0, len(p.base)+len(p.sessions))
	for _, bh := range []BaseHost{BaseHostServer, BaseHostWeb} {
		if entry, ok := p.base[bh]; ok {
			out = append(out, HostFailures{
				Host:   entry.Host,
				Failed: cloneFailures(entry.Failed),
			})
		}
	}
	for _, s := range p.sessions {
		out = append(out, HostFailures{
			Host:   s.shown.Host,
			Failed: cloneFailures(s.shown.Failed),
		})
	}
	return out
}

func sameFailures(a, b []FailedPlugin) bool {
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

func cloneFailures(in []FailedPlugin) []FailedPlugin {
	if len(in) == 0 {
		return []FailedPlugin{}
	}
	out := make([]FailedPlugin, len(in))
	for i, f := range in {
		lines := make([]string, len(f.Lines))
		copy(lines, f.Lines)
		out[i] = FailedPlugin{Plugin: f.Plugin, Lines: lines}
	}
	return out
}
