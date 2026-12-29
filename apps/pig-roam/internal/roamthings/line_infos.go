package roamthings

import (
	"slices"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// Workspaces' lines as Workspace.info shows them, followed per workspace by holders.
// Upstream: apps/p4/src/things/line-infos.ts.

// LineInfo is a workspace's line projected for Workspace.info.
type LineInfo struct {
	Name        string           `json:"name"`
	Kind        string           `json:"kind"`
	Parent      *string          `json:"parent"` // nil for Pi
	OpensWith   *OpensWith       `json:"opensWith"`
	ShowsThings bool             `json:"showsThings"`
	Private     bool             `json:"private"`
	TouchedAt   int64            `json:"touchedAt"`
	Attention   things.Attention `json:"attention"`
	Summary     any              `json:"summary"`
}

// WorkspaceLineChange is a before/after pair emitted on a commit.
type WorkspaceLineChange struct {
	Before *WorkspaceLine
	After  *WorkspaceLine
}

// LineObserver receives updates and close notifications from LineInfos.
type LineObserver struct {
	OnValue func(info *LineInfo)
	OnEnd   func(err error)
}

// LineAttachment holds an active subscription to one workspace's LineInfo.
type LineAttachment struct {
	Value  *LineInfo
	Detach func()
}

type lineWatcher struct {
	observer LineObserver
	last     *LineInfo
}

// SummaryReader projects a workspace line's summary in its kind's summary in use.
type SummaryReader interface {
	SummaryOf(line *WorkspaceLine) any
}

// SummaryReaderFunc adapts a function to SummaryReader.
type SummaryReaderFunc func(line *WorkspaceLine) any

func (f SummaryReaderFunc) SummaryOf(line *WorkspaceLine) any { return f(line) }

// LineInfos manages live LineInfo watchers per workspace over Caches.
type LineInfos struct {
	mu        sync.Mutex
	c         *Caches
	summaries SummaryReader
	watchers  map[string]map[*lineWatcher]struct{}
}

// NewLineInfos creates a LineInfos tracker over c and summaries.
func NewLineInfos(c *Caches, summaries SummaryReader) *LineInfos {
	return &LineInfos{
		c:         c,
		summaries: summaries,
		watchers:  make(map[string]map[*lineWatcher]struct{}),
	}
}

// Attach subscribes observer to workspace's LineInfo, returning its current value
// (nil if no live workspace) and a detach function.
func (li *LineInfos) Attach(workspace string, observer LineObserver) LineAttachment {
	li.mu.Lock()
	defer li.mu.Unlock()
	w := &lineWatcher{observer: observer, last: li.infoOfLocked(workspace)}
	AddTo(li.watchers, workspace, w)
	return LineAttachment{
		Value: w.last,
		Detach: func() {
			li.mu.Lock()
			defer li.mu.Unlock()
			RemoveFrom(li.watchers, workspace, w)
		},
	}
}

// Apply notifies watchers of each workspace whose visible LineInfo fields changed.
func (li *LineInfos) Apply(changes []WorkspaceLineChange) {
	li.mu.Lock()
	if len(li.watchers) == 0 {
		li.mu.Unlock()
		return
	}
	var notify []string
	for _, ch := range changes {
		if ch.Before != nil && ch.After != nil && sameLineInfoFields(ch.Before, ch.After) {
			continue
		}
		ws := ""
		if ch.After != nil {
			ws = ch.After.Workspace
		} else if ch.Before != nil {
			ws = ch.Before.Workspace
		}
		if ws != "" {
			notify = append(notify, ws)
		}
	}
	li.mu.Unlock()
	for _, ws := range notify {
		li.tell(ws)
	}
}

// Resummarized notifies watchers of watched workspaces whose kind is in kinds.
func (li *LineInfos) Resummarized(kinds []string) {
	if len(kinds) == 0 {
		return
	}
	li.mu.Lock()
	var notify []string
	for ws := range li.watchers {
		if line, ok := li.c.Workspaces[ws]; ok && slices.Contains(kinds, line.Kind) {
			notify = append(notify, ws)
		}
	}
	li.mu.Unlock()
	for _, ws := range notify {
		li.tell(ws)
	}
}

// Close ends every watcher with err and clears all subscriptions.
func (li *LineInfos) Close(err error) {
	li.mu.Lock()
	var all []*lineWatcher
	for _, set := range li.watchers {
		for w := range set {
			all = append(all, w)
		}
	}
	clear(li.watchers)
	li.mu.Unlock()
	for _, w := range all {
		if w.observer.OnEnd != nil {
			w.observer.OnEnd(err)
		}
	}
}

func (li *LineInfos) tell(workspace string) {
	li.mu.Lock()
	set, ok := li.watchers[workspace]
	if !ok || len(set) == 0 {
		li.mu.Unlock()
		return
	}
	info := li.infoOfLocked(workspace)
	targets := make([]*lineWatcher, 0, len(set))
	for w := range set {
		w.last = info
		targets = append(targets, w)
	}
	li.mu.Unlock()
	for _, w := range targets {
		if w.observer.OnValue != nil {
			w.observer.OnValue(info)
		}
	}
}

func (li *LineInfos) infoOfLocked(workspace string) *LineInfo {
	line, ok := li.c.Workspaces[workspace]
	if !ok {
		return nil
	}
	var parent *string
	if line.Parent != NoParent {
		p := line.Parent
		parent = &p
	}
	var summary any
	if li.summaries != nil {
		summary = li.summaries.SummaryOf(line)
	} else {
		summary = line.Summary
	}
	return &LineInfo{
		Name:        line.Name,
		Kind:        line.Kind,
		Parent:      parent,
		OpensWith:   OpensWithOf(line.View, line.OpensApp),
		ShowsThings: line.ShowsThings,
		Private:     line.Private,
		TouchedAt:   line.TouchedAt,
		Attention:   line.Attention,
		Summary:     summary,
	}
}

func sameLineInfoFields(a, b *WorkspaceLine) bool {
	return a.Name == b.Name &&
		a.Kind == b.Kind &&
		a.Parent == b.Parent &&
		a.View == b.View &&
		a.OpensApp == b.OpensApp &&
		a.ShowsThings == b.ShowsThings &&
		a.Private == b.Private &&
		a.TouchedAt == b.TouchedAt &&
		a.Attention == b.Attention &&
		a.SummaryVersion == b.SummaryVersion &&
		reflectEqualSummary(a.Summary, b.Summary)
}

func reflectEqualSummary(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	// Shallow pointer/value equality matching JS === on cached summary values.
	switch xa := a.(type) {
	case string:
		xb, ok := b.(string)
		return ok && xa == xb
	case int:
		xb, ok := b.(int)
		return ok && xa == xb
	case int64:
		xb, ok := b.(int64)
		return ok && xa == xb
	case float64:
		xb, ok := b.(float64)
		return ok && xa == xb
	case bool:
		xb, ok := b.(bool)
		return ok && xa == xb
	default:
		return false
	}
}
