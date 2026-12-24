package runtime

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/durable"
)

// ControlPluginsSnapshot is the REST projection of upstream ControlPlugins
// (apps/p4/plugins/control/contract.ts:61-145).
type ControlPluginsSnapshot struct {
	Owner     bool                `json:"owner"`
	Plugins   []PluginInfo        `json:"plugins"`
	Marks     ControlPluginsMarks `json:"marks"`
	Failures  []base.HostFailures `json:"failures"`
	Problems  []base.ProblemRow   `json:"problems"`
	LastApply *base.ApplyRecord   `json:"lastApply"`
}

// ControlPluginsMarks holds dirty, install-needed, and base-changed file lists.
// Upstream: apps/p4/plugins/control/contract.ts:109-113.
type ControlPluginsMarks struct {
	Dirty   []string `json:"dirty"`
	Install []string `json:"install"`
	Base    []string `json:"base"`
}

// ControlPluginsSnapshot builds the live owner ControlPlugins view from
// Chord marks, PluginFailures, ApplyRecords, and discovery problems.
// Upstream: apps/p4/plugins/control/contract.ts:116-145.
func (r *Runtime) ControlPluginsSnapshot() ControlPluginsSnapshot {
	st := r.Status()
	marks := ControlPluginsMarks{
		Dirty:   append([]string(nil), st.DirtyPlugins...),
		Install: []string{},
		Base:    []string{},
	}
	if marks.Dirty == nil {
		marks.Dirty = []string{}
	}
	if r != nil {
		if sr := r.BaseRuntime(); sr != nil && sr.Plugins.Marks != nil {
			m := sr.Plugins.Marks.Value()
			if len(m.Install) > 0 {
				marks.Install = make([]string, len(m.Install))
				for i, p := range m.Install {
					marks.Install[i] = string(p)
				}
			}
			if len(m.Base) > 0 {
				marks.Base = append([]string(nil), m.Base...)
			}
		}
	}
	failures := []base.HostFailures{}
	if r != nil && r.PluginFailures() != nil {
		if f := r.PluginFailures().Followed.Value(); len(f) > 0 {
			failures = f
		}
	}
	// The server builds every part and runs the server parts, so it is the host of what it knows to have failed.
	failed := []base.FailedPlugin{}
	for _, p := range st.Plugins {
		if p.Status == "error" && p.Error != "" {
			failed = append(failed, base.FailedPlugin{Plugin: base.PluginPath(p.Name), Lines: strings.Split(p.Error, "\n")})
		}
	}
	if len(failed) > 0 {
		failures = append([]base.HostFailures{{Host: base.RunningHost{Kind: "server"}, Failed: failed}}, failures...)
	}
	problems := []base.ProblemRow{}
	if r != nil {
		if sr := r.BaseRuntime(); sr != nil && sr.Plugins.Discovery != nil {
			d := sr.Plugins.Discovery.Value()
			if len(d.Problems) > 0 {
				problems = append([]base.ProblemRow(nil), d.Problems...)
			}
		}
	}
	var lastApply *base.ApplyRecord
	if r != nil && r.ApplyRecords() != nil {
		lastApply = r.ApplyRecords().Followed.Value()
	}
	return ControlPluginsSnapshot{
		Owner:     true,
		Plugins:   st.Plugins,
		Marks:     marks,
		Failures:  failures,
		Problems:  problems,
		LastApply: lastApply,
	}
}

// ManagedThingRow is one row of ManagedThingsList with provenance and hide status.
// Upstream: apps/p4/plugins/things/lists.ts, what-is-here.tsx:37-140.
type ManagedThingRow struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Route       string `json:"route"`
	Description string `json:"description"`
	Here        bool   `json:"here"`
	From        string `json:"from,omitempty"` // "" when set here; ancestor workspace name when from above
	LetIn       bool   `json:"letIn"`
	Hidden      bool   `json:"hidden"`
	Fixed       bool   `json:"fixed,omitempty"`
	OnlyHere    bool   `json:"onlyHere"`
	Pinned      bool   `json:"pinned"`
	App         bool   `json:"app,omitempty"` // stands for an app's page; Home's floor and the sidebar list apps apart
}

// ManagedThingsSnapshot is the workspace-scoped managed things listing.
// Upstream: apps/p4/plugins/things/what-is-here.tsx:37, settings-view.tsx:76.
type ManagedThingsSnapshot struct {
	Workspace   string            `json:"workspace"`
	Name        string            `json:"name"`
	Parent      string            `json:"parent,omitempty"`
	ParentName  string            `json:"parentName,omitempty"`
	ShowsThings bool              `json:"showsThings"`
	CanHide     bool              `json:"canHide"`
	CanManage   bool              `json:"canManage"`
	CanAdd      bool              `json:"canAdd"`
	Here        []ManagedThingRow `json:"here"`
	Above       []ManagedThingRow `json:"above"`
}

// ListManagedThings returns the here/above split and hide state for workspace (defaulting to Pi).
// Upstream: apps/p4/plugins/things/what-is-here.tsx:37-140.
func (r *Runtime) ListManagedThings(caller things.Caller, workspaceID string) (ManagedThingsSnapshot, error) {
	if r == nil {
		return ManagedThingsSnapshot{}, errors.New("runtime not initialized")
	}
	w := r.ThingsWorld()
	if w == nil {
		return ManagedThingsSnapshot{}, errors.New("things world not initialized")
	}
	if caller.Kind == "" {
		return ManagedThingsSnapshot{}, things.Denied("things: caller required", things.Message(things.MsgNotGiven))
	}
	wsID := strings.TrimSpace(workspaceID)
	if wsID == "" {
		wsID = w.Pi()
	}
	wsInfo, err := w.WorkspaceInfo(caller, wsID)
	if err != nil || wsInfo == nil || !wsInfo.Present {
		return ManagedThingsSnapshot{}, ErrCodingProjectNotFound
	}
	managed, err := w.ManagedThingsList(caller, wsID)
	if err != nil {
		return ManagedThingsSnapshot{}, ErrCodingProjectNotFound
	}
	canHide := false
	canManage := false
	canAdd := false
	if ans := w.Answers(wsID, caller)[wsID]; ans != nil {
		for _, t := range ans.Ticks {
			if t == things.TickHide {
				canHide = true
			}
			if t == things.TickManageTicks {
				canManage = true
			}
			if t == things.TickLink {
				canAdd = true
			}
		}
		if len(ans.Makes) > 0 {
			canAdd = true
		}
	}
	// Enrich with ThingsList metadata (view, hidden, summary, pinned).
	liveRows, _ := w.ThingsList(caller, wsID, things.NoKind, "")
	liveByID := make(map[string]things.ThingListRow, len(liveRows))
	for _, lr := range liveRows {
		liveByID[lr.Thing] = lr
	}
	here := []ManagedThingRow{}
	above := []ManagedThingRow{}
	for _, m := range managed {
		lr, hasLive := liveByID[m.Thing]
		wt := WorkspaceThing{ID: m.Thing, Name: m.Name, Kind: m.Kind, Route: "home"}
		if hasLive {
			wt = r.workspaceThingFromRow(w, caller, lr)
		}
		row := ManagedThingRow{
			ID:          m.Thing,
			Name:        m.Name,
			Kind:        m.Kind,
			Route:       wt.Route,
			Description: wt.Description,
			Here:        m.Here,
			LetIn:       m.LetIn,
			Hidden:      hasLive && lr.Hidden,
			OnlyHere:    m.OnlyHere,
			Pinned:      wt.Pinned,
			App:         isAppSurfaceKind(m.Kind),
		}
		if !m.Here {
			row.From = "PiG Roam"
			above = append(above, row)
		} else {
			here = append(here, row)
		}
	}
	parentName := ""
	if wsInfo.Parent != "" {
		if pInfo, err := w.WorkspaceInfo(caller, wsInfo.Parent); err == nil && pInfo != nil {
			parentName = pInfo.Name
		}
	}
	return ManagedThingsSnapshot{
		Workspace:   wsID,
		Name:        wsInfo.Name,
		Parent:      wsInfo.Parent,
		ParentName:  parentName,
		ShowsThings: wsInfo.ShowsThings,
		CanHide:     canHide,
		CanManage:   canManage,
		CanAdd:      canAdd,
		Here:        here,
		Above:       above,
	}, nil
}

// SetWorkspaceShowsThings toggles Workspace.showsThings (upstream what-is-here.tsx:46-55).
func (r *Runtime) SetWorkspaceShowsThings(caller things.Caller, workspaceID string, shows bool) error {
	if r == nil {
		return errors.New("runtime not initialized")
	}
	w := r.ThingsWorld()
	if w == nil {
		return errors.New("things world not initialized")
	}
	if caller.Kind == "" {
		return things.Denied("things: caller required", things.Message(things.MsgNotGiven))
	}
	wsID := strings.TrimSpace(workspaceID)
	if wsID == "" {
		wsID = w.Pi()
	}
	return w.SetShowsThings(caller, wsID, shows)
}

// SetThingHidden toggles Workspace.hideThing for a thing in workspace (upstream what-is-here.tsx:160).
func (r *Runtime) SetThingHidden(caller things.Caller, workspaceID, thingID string, shown bool) error {
	if r == nil {
		return errors.New("runtime not initialized")
	}
	w := r.ThingsWorld()
	if w == nil {
		return errors.New("things world not initialized")
	}
	if caller.Kind == "" {
		return things.Denied("things: caller required", things.Message(things.MsgNotGiven))
	}
	wsID := strings.TrimSpace(workspaceID)
	if wsID == "" {
		wsID = w.Pi()
	}
	thingID = strings.TrimSpace(thingID)
	if thingID == "" {
		return errors.New("thing id is required")
	}
	return w.HideThing(caller, wsID, thingID, shown)
}

// ActiveSessionRow is one working/failed/unread session below Coding.
// Upstream: apps/p4/plugins/coding/views.ts:16-21, rail-active.tsx:24-77.
type ActiveSessionRow struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Status     string `json:"status"` // "working" | "failed" | "unread"
	TouchedAt  int64  `json:"touchedAt"`
	AnsweredAt int64  `json:"answeredAt,omitempty"`
}

// ListActiveSessions returns active/unread Durable conversations newest-first with pagination.
// Upstream: apps/p4/plugins/coding/views.ts:16-21, rail-active.tsx:24-47.
func (r *Runtime) ListActiveSessions(ctx context.Context, limit, offset int) ([]ActiveSessionRow, bool, error) {
	if r == nil {
		return nil, false, errors.New("runtime not initialized")
	}
	convs, err := r.ListDurableConversations(ctx)
	if err != nil {
		return nil, false, err
	}
	w := r.ThingsWorld()
	var owner things.Caller
	if w != nil {
		owner = things.PersonCaller(w.MachineOwner())
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	rows := []ActiveSessionRow{}
	for _, c := range convs {
		if c.Archived {
			continue
		}
		var readAt int64
		if w != nil {
			if mRow, err := w.DB().Get(
				`SELECT "value" FROM "p4.things.marks" WHERE "person" = ? AND "row" = ? AND "mark" = ? AND "archivedAt" = 0`,
				owner.Person, "durable:"+c.ID, "readAt",
			); err == nil && mRow != nil {
				if raw, ok := mRow["value"].(string); ok {
					if n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil {
						readAt = n
					}
				}
			}
		}
		status := ""
		if c.EntryCount > 0 && c.UpdatedAt > readAt {
			status = "unread"
		}
		if status == "" {
			continue
		}
		rows = append(rows, ActiveSessionRow{
			ID:         c.ID,
			Title:      c.Title,
			Status:     status,
			TouchedAt:  c.UpdatedAt,
			AnsweredAt: c.UpdatedAt,
		})
	}
	if offset >= len(rows) {
		return []ActiveSessionRow{}, false, nil
	}
	end := offset + limit
	moreAfter := false
	if end < len(rows) {
		moreAfter = true
	} else {
		end = len(rows)
	}
	return rows[offset:end], moreAfter, nil
}

// MarkSessionRead writes the monotonic ReadAt mark for an existing durable conversation
// (upstream apps/p4/plugins/coding/mark-read.ts:13-36, transcript/mark-read.ts:9-20,
// things/marks.ts:55-61: refuses non-existent rows, ignores monotonic markBelow, and clamps
// answeredAt to now so a far-future timestamp cannot permanently mark a conversation read).
func (r *Runtime) MarkSessionRead(ctx context.Context, convID string, answeredAt int64) error {
	if r == nil {
		return errors.New("runtime not initialized")
	}
	w := r.ThingsWorld()
	if w == nil {
		return errors.New("things world not initialized")
	}
	convID = strings.TrimSpace(convID)
	if convID == "" || answeredAt <= 0 {
		return errors.New("conversation id and positive answeredAt are required")
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	h, _, err := r.durableHandles()
	if err != nil {
		return err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil || conv == nil {
		return ErrCodingProjectNotFound
	}
	_, deleted, err := r.buildDurableConversationSummary(ctx, h, durable.ConversationRecord{Id: id})
	if err != nil || deleted {
		return ErrCodingProjectNotFound
	}
	nowMs := time.Now().UnixMilli()
	if answeredAt > nowMs {
		answeredAt = nowMs
	}
	owner := things.PersonCaller(w.MachineOwner())
	rowKey := "durable:" + convID
	if mRow, err := w.DB().Get(
		`SELECT "value" FROM "p4.things.marks" WHERE "person" = ? AND "row" = ? AND "mark" = ? AND "archivedAt" = 0`,
		owner.Person, rowKey, "readAt",
	); err == nil && mRow != nil {
		if raw, ok := mRow["value"].(string); ok {
			if prev, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil && answeredAt <= prev {
				// Monotonic markBelow: ignore cleanly.
				return nil
			}
		}
	}
	valStr := strconv.FormatInt(answeredAt, 10)
	return w.DB().Run(
		`INSERT INTO "p4.things.marks" ("person","row","mark","value","archivedAt") VALUES (?,?,?,?,0) `+
			`ON CONFLICT("person","row","mark") DO UPDATE SET "value"=excluded."value", "archivedAt"=0`,
		owner.Person, rowKey, "readAt", valStr,
	)
}

// LocateTarget resolves a workspace, thing, person, or group via *things.World.Locate
// for the given caller (upstream apps/p4/plugins/things/locate.ts, located.ts:42-83, lists-page.ts:209).
// Non-oracle: returns {Kind: "denied"} for any missing, archived, or unauthorized target.
func (r *Runtime) LocateTarget(caller things.Caller, workspace, thingID, personID, groupID, under string) things.LocateAnswer {
	if r == nil {
		return things.LocateAnswer{Kind: "denied"}
	}
	w := r.ThingsWorld()
	if w == nil {
		return things.LocateAnswer{Kind: "denied"}
	}
	if caller.Kind == "" {
		return things.LocateAnswer{Kind: "denied"}
	}
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		ws = w.Pi()
	}
	return w.Locate(caller, ws, strings.TrimSpace(thingID), strings.TrimSpace(personID), strings.TrimSpace(groupID), strings.TrimSpace(under))
}
