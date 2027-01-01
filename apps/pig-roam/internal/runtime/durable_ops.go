package runtime

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/subagents"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
	durablesqlite "github.com/Pi-in-Go/PiG/durable/storage/sqlite"
)

const (
	defaultDurableTitle      = "Durable conversation"
	durableMetaEntryKind     = "pig-roam.meta"
	durableMessageEntryKind  = "message"
	maxDurableTitleRunes     = 80
	defaultDurableEntryLimit = 500
)

// DurableConversationSummary is the JSON summary of one Durable conversation in durable.sqlite.
type DurableConversationSummary struct {
	ID          string `json:"id"`
	ParentID    string `json:"parentId,omitempty"`
	ForkEntryID string `json:"forkEntryId,omitempty"`
	CWD         string `json:"cwd,omitempty"`
	Scratch     bool   `json:"scratch,omitempty"` // CWD is an empty folder made for this chat, not a project
	Project     string `json:"project,omitempty"` // the folder of the project it belongs to, when it works in another one
	Title       string `json:"title"`
	Model       string `json:"model,omitempty"` // the one its turns run on, by its id in /api/models
	EntryCount  int    `json:"entryCount"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
	Active      bool   `json:"active"`
	Archived    bool   `json:"archived,omitempty"`
	Pinned      bool   `json:"pinned,omitempty"`
}

// DurableToolCallView is one persisted tool call on a Durable assistant entry.
type DurableToolCallView struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Args       string `json:"args,omitempty"`
	Result     string `json:"result,omitempty"`
	Status     string `json:"status,omitempty"` // ok, err, running
	DurationMs *int64 `json:"durationMs,omitempty"`
	StartedAt  string `json:"startedAt,omitempty"`
	EndedAt    string `json:"endedAt,omitempty"`
	// Details is what the tool tells the page beside its result.
	Details *harness.ToolDetails `json:"details,omitempty"`
}

// DurableAssistantTurn carries the full structured payload of an assistant turn for durable storage.
type DurableAssistantTurn struct {
	// Parts are the turn's stretches in the order they happened. Without them it thought, ran its tools and wrote.
	Parts    []DurableAnswerPart   `json:"parts,omitempty"`
	Text     string                `json:"text"`
	Thinking string                `json:"thinking,omitempty"`
	Tools    []DurableToolCallView `json:"tools,omitempty"`
	Error    string                `json:"error,omitempty"`
	Stopped  bool                  `json:"stopped,omitempty"`
	Harness  string                `json:"harness,omitempty"`
	// Usage is what the turn's last request measured, which is the context's size after it.
	Usage *ai.Usage `json:"usage,omitempty"`
	// Spent sums the turn's requests, when it made more than one.
	Spent *ai.Usage `json:"spent,omitempty"`
}

// DurableAnswerPart is one stretch of an answer: "text", "thinking", "tool" or "failed", an attempt that was tried again.
type DurableAnswerPart struct {
	Kind string `json:"kind"`
	Text string `json:"text,omitempty"`
	// Tool is the call's place in the turn's Tools.
	Tool *int `json:"tool,omitempty"`
}

// DurableEntryView is the JSON view of one Durable transcript entry.
type DurableEntryView struct {
	ID        string                `json:"id"`
	Kind      string                `json:"kind"`
	Role      string                `json:"role,omitempty"`
	Text      string                `json:"text"`
	Thinking  string                `json:"thinking,omitempty"`
	Tools     []DurableToolCallView `json:"tools,omitempty"`
	Parts     []DurableAnswerPart   `json:"parts,omitempty"`
	Error     string                `json:"error,omitempty"`
	Stopped   bool                  `json:"stopped,omitempty"`
	Harness   string                `json:"harness,omitempty"`
	Timestamp int64                 `json:"timestamp"`
	ParentID  string                `json:"parentId,omitempty"`
	Usage     *ai.Usage             `json:"usage,omitempty"`
	Spent     *ai.Usage             `json:"spent,omitempty"`
	Sender    *DurableSender        `json:"sender,omitempty"` // who else wrote a user entry; none: an owner
}

// DurableSender is who else than the reader wrote a user entry: a person, or the session whose agent sent a message to
// another session's.
type DurableSender struct {
	Session string `json:"session,omitempty"`
	Person  string `json:"person,omitempty"`
	Name    string `json:"name"`
}

// Tagged gives text as the receiving agent reads it: under the block that says which agent wrote it.
func (d *DurableSender) Tagged(text string) string {
	if d == nil || d.Person != "" {
		return text
	}
	return harness.SenderText(harness.InputAuthor{Kind: harness.InputAuthorAgent, Session: base.SessionId(d.Session), Name: d.Name}) + "\n" + text
}

var (
	// ErrDurableSessionUnavailable reports that the current runtime has no active Durable session.
	ErrDurableSessionUnavailable = errors.New("durable session unavailable")
	// ErrDurableConversationNotFound reports that a requested Durable conversation ID does not exist.
	ErrDurableConversationNotFound = errors.New("durable conversation not found")
	// ErrInvalidDurableConversationID reports that a supplied Durable conversation ID is malformed.
	ErrInvalidDurableConversationID = errors.New("invalid durable conversation id")
)

// DurableTaskCallerView summarizes one Durable conversation that owns or invokes tasks.
type DurableTaskCallerView struct {
	ConversationID      string `json:"conversationId"`
	TopLevel            bool   `json:"topLevel"`
	OwnerTaskID         string `json:"ownerTaskId,omitempty"`
	OwnerConversationID string `json:"ownerConversationId,omitempty"`
	ParentID            string `json:"parentId,omitempty"`
	TaskCount           int    `json:"taskCount"`
	LiveTaskCount       int    `json:"liveTaskCount"`
	SubagentTaskCount   int    `json:"subagentTaskCount"`
}

// DurableTaskView is a read-only view of one persisted Durable task record and its caller metadata.
type DurableTaskView struct {
	ID                   string   `json:"id"`
	Kind                 string   `json:"kind"`
	Version              int      `json:"version"`
	ConversationID       string   `json:"conversationId"`
	CallerTopLevel       bool     `json:"callerTopLevel"`
	OwnerTaskID          string   `json:"ownerTaskId,omitempty"`
	OwnedConversations   []string `json:"ownedConversations,omitempty"`
	Background           bool     `json:"background,omitempty"`
	AbortRequested       bool     `json:"abortRequested,omitempty"`
	Status               string   `json:"status"`
	SchedulerState       string   `json:"schedulerState,omitempty"`
	BlockedReason        string   `json:"blockedReason,omitempty"`
	Phase                string   `json:"phase,omitempty"`
	Outcome              string   `json:"outcome,omitempty"`
	Subagent             bool     `json:"subagent,omitempty"`
	AgentName            string   `json:"agentName,omitempty"`
	TargetConversationID string   `json:"targetConversationId,omitempty"`
	FromConversationID   string   `json:"fromConversationId,omitempty"`
	AuthorKind           string   `json:"authorKind,omitempty"`
	AuthorConversationID string   `json:"authorConversationId,omitempty"`
	AuthorName           string   `json:"authorName,omitempty"`
	First                bool     `json:"first,omitempty"`
}

// DurableSubagentTasksSnapshot aggregates read-only Durable task and caller views from the active session.
type DurableSubagentTasksSnapshot struct {
	Scheduling         string                  `json:"scheduling"`
	SelectedCaller     *DurableTaskCallerView  `json:"selectedCaller,omitempty"`
	Callers            []DurableTaskCallerView `json:"callers"`
	Tasks              []DurableTaskView       `json:"tasks"`
	TaskCount          int                     `json:"taskCount"`
	LiveTaskCount      int                     `json:"liveTaskCount"`
	SubagentTaskCount  int                     `json:"subagentTaskCount"`
	LiveSubagentCount  int                     `json:"liveSubagentCount"`
	NamedSubagentCount int                     `json:"namedSubagentCount"`
	UnsettledSubmits   int                     `json:"unsettledSubmissions"`
}

func (r *Runtime) durableHandles() (durableharness.Harness, *durablesqlite.SqliteStorage, error) {
	if r == nil {
		return nil, nil, fmt.Errorf("%w: durable runtime not initialized", ErrDurableSessionUnavailable)
	}
	r.mu.Lock()
	h := r.durableSession
	storage := r.durableStorage
	active := r.durableActive
	r.mu.Unlock()
	if !active || h == nil || storage == nil {
		return nil, nil, fmt.Errorf("%w: durable runtime is not active", ErrDurableSessionUnavailable)
	}
	return h, storage, nil
}

func durableTaskCallerViewFromRecord(rec durable.ConversationRecord) DurableTaskCallerView {
	view := DurableTaskCallerView{
		ConversationID: strconv.FormatInt(int64(rec.Id), 10),
		TopLevel:       rec.Owner == nil,
	}
	if rec.Owner != nil {
		view.OwnerTaskID = strconv.FormatInt(int64(rec.Owner.TaskId), 10)
		view.OwnerConversationID = strconv.FormatInt(int64(rec.Owner.ConversationId), 10)
	}
	if rec.Parent != nil {
		view.ParentID = strconv.FormatInt(int64(rec.Parent.ConversationId), 10)
	}
	return view
}

// SnapshotDurableSubagentTasks reads Durable tasks and their caller conversations from the
// active Durable session using independent read queries (harness inspection, conversation reads,
// and task scans) without cross-query transaction isolation. When callerConversationID is
// non-empty, queries are scoped to that caller conversation and SelectedCaller is populated.
func (r *Runtime) SnapshotDurableSubagentTasks(ctx context.Context, callerConversationID string) (DurableSubagentTasksSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var filterConvID *durable.ConversationId
	if trimmed := strings.TrimSpace(callerConversationID); trimmed != "" {
		parsed, err := parseDurableConversationID(trimmed)
		if err != nil {
			return DurableSubagentTasksSnapshot{}, err
		}
		filterConvID = &parsed
	}

	h, storage, err := r.durableHandles()
	if err != nil {
		return DurableSubagentTasksSnapshot{}, err
	}

	inspection, err := h.Inspect(ctx)
	if err != nil {
		return DurableSubagentTasksSnapshot{}, fmt.Errorf("inspect durable harness: %w", err)
	}
	liveStateByTask := make(map[durable.TaskId]durableharness.TaskInspectionState, len(inspection.Tasks))
	for _, item := range inspection.Tasks {
		if filterConvID != nil && item.Record.ConversationId != *filterConvID {
			continue
		}
		liveStateByTask[item.Record.Id] = item.State
	}

	callers := make([]DurableTaskCallerView, 0)
	callerIndexByID := make(map[durable.ConversationId]int)
	ownedConvsByTask := make(map[durable.TaskId][]string)

	if filterConvID != nil {
		selectedRec, err := storage.Conversation(ctx, *filterConvID)
		if err != nil {
			return DurableSubagentTasksSnapshot{}, fmt.Errorf("get durable conversation %d: %w", *filterConvID, err)
		}
		if selectedRec == nil {
			return DurableSubagentTasksSnapshot{}, fmt.Errorf("%w: %d", ErrDurableConversationNotFound, *filterConvID)
		}
		callerIndexByID[*filterConvID] = 0
		callers = append(callers, durableTaskCallerViewFromRecord(*selectedRec))

		var convCursor durable.Cursor
		for {
			page, err := storage.ScanConversations(ctx, durable.ConversationQuery{
				OwnerConversationId: filterConvID,
			}, 200, convCursor)
			if err != nil {
				return DurableSubagentTasksSnapshot{}, fmt.Errorf("scan durable conversations: %w", err)
			}
			for _, rec := range page.Items {
				if rec.Owner != nil {
					ownedConvsByTask[rec.Owner.TaskId] = append(ownedConvsByTask[rec.Owner.TaskId], strconv.FormatInt(int64(rec.Id), 10))
				}
			}
			if page.Next == nil || len(page.Items) == 0 {
				break
			}
			convCursor = *page.Next
		}
	} else {
		var convCursor durable.Cursor
		for {
			page, err := storage.ScanConversations(ctx, durable.ConversationQuery{}, 200, convCursor)
			if err != nil {
				return DurableSubagentTasksSnapshot{}, fmt.Errorf("scan durable conversations: %w", err)
			}
			for _, rec := range page.Items {
				view := durableTaskCallerViewFromRecord(rec)
				callerIndexByID[rec.Id] = len(callers)
				callers = append(callers, view)
				if rec.Owner != nil {
					ownedConvsByTask[rec.Owner.TaskId] = append(ownedConvsByTask[rec.Owner.TaskId], view.ConversationID)
				}
			}
			if page.Next == nil || len(page.Items) == 0 {
				break
			}
			convCursor = *page.Next
		}
	}

	anchorKind := subagents.Anchor.Definition.Name
	carrierKind := subagents.PluginID("reporter")
	tasks := make([]DurableTaskView, 0)
	named := make(map[string]struct{})
	liveTaskCount := 0
	subagentTaskCount := 0
	liveSubagentCount := 0

	var taskCursor durable.Cursor
	taskQuery := durable.TaskQuery{ConversationId: filterConvID}
	for {
		page, err := storage.ScanTasks(ctx, taskQuery, 200, taskCursor)
		if err != nil {
			return DurableSubagentTasksSnapshot{}, fmt.Errorf("scan durable tasks: %w", err)
		}
		for _, rec := range page.Items {
			isSubagent := rec.Kind == anchorKind || rec.Kind == carrierKind
			isLive := rec.State.Status != durable.TaskTerminal
			callerTopLevel := false
			if idx, ok := callerIndexByID[rec.ConversationId]; ok {
				callers[idx].TaskCount++
				if isLive {
					callers[idx].LiveTaskCount++
				}
				if isSubagent {
					callers[idx].SubagentTaskCount++
				}
				callerTopLevel = callers[idx].TopLevel
			}

			var ci subagents.CarrierInput
			var hasCarrier bool
			if rec.Kind == carrierKind && rec.Input != nil {
				ci, hasCarrier = extractCarrierInput(rec.Input)
			}

			view := DurableTaskView{
				ID:                 strconv.FormatInt(int64(rec.Id), 10),
				Kind:               rec.Kind,
				Version:            rec.Version,
				ConversationID:     strconv.FormatInt(int64(rec.ConversationId), 10),
				CallerTopLevel:     callerTopLevel,
				OwnedConversations: ownedConvsByTask[rec.Id],
				Background:         rec.Background,
				AbortRequested:     rec.AbortRequested,
				Status:             string(rec.State.Status),
				Phase:              extractTaskCheckpointPhase(rec.State.Checkpoint),
				Subagent:           isSubagent,
			}
			if rec.Owner != nil {
				view.OwnerTaskID = strconv.FormatInt(int64(*rec.Owner), 10)
			}
			if rec.State.Outcome != nil {
				view.Outcome = string(rec.State.Outcome.Status)
			}
			if st, ok := liveStateByTask[rec.Id]; ok {
				view.SchedulerState = string(st.Kind)
				view.BlockedReason = st.Reason
			}
			if hasCarrier {
				view.AgentName = strings.TrimSpace(ci.Name)
				if ci.To > 0 {
					view.TargetConversationID = strconv.FormatInt(int64(ci.To), 10)
				}
				if ci.From != nil && *ci.From > 0 {
					view.FromConversationID = strconv.FormatInt(int64(*ci.From), 10)
				}
				view.AuthorKind = ci.Author.Kind
				view.AuthorConversationID = string(ci.Author.Conversation)
				view.AuthorName = ci.Author.Name
				view.First = ci.First
				if view.AgentName != "" {
					named[view.AgentName] = struct{}{}
				}
			}

			tasks = append(tasks, view)
			if isLive {
				liveTaskCount++
			}
			if isSubagent {
				subagentTaskCount++
				if isLive {
					liveSubagentCount++
				}
			}
		}
		if page.Next == nil || len(page.Items) == 0 {
			break
		}
		taskCursor = *page.Next
	}

	var selectedCaller *DurableTaskCallerView
	if filterConvID != nil {
		copied := callers[0]
		selectedCaller = &copied
	}

	unsettled := 0
	if filterConvID == nil {
		unsettled = len(inspection.Submissions)
	} else {
		for _, sub := range inspection.Submissions {
			if sub.ConversationId == *filterConvID {
				unsettled++
			}
		}
	}

	return DurableSubagentTasksSnapshot{
		Scheduling:         inspection.Scheduling,
		SelectedCaller:     selectedCaller,
		Callers:            callers,
		Tasks:              tasks,
		TaskCount:          len(tasks),
		LiveTaskCount:      liveTaskCount,
		SubagentTaskCount:  subagentTaskCount,
		LiveSubagentCount:  liveSubagentCount,
		NamedSubagentCount: len(named),
		UnsettledSubmits:   unsettled,
	}, nil
}

func extractTaskCheckpointPhase(cp *durable.JsonValue) string {
	if cp == nil || *cp == nil {
		return ""
	}
	raw, err := json.Marshal(*cp)
	if err != nil {
		return ""
	}
	var obj struct {
		Phase string `json:"phase"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return ""
	}
	return strings.TrimSpace(obj.Phase)
}

func extractCarrierInput(input durable.JsonValue) (subagents.CarrierInput, bool) {
	if input == nil {
		return subagents.CarrierInput{}, false
	}
	ci, err := durable.FromJsonValue[subagents.CarrierInput](input)
	if err != nil {
		return subagents.CarrierInput{}, false
	}
	return ci, true
}

// ListDurableConversations scans all Durable conversations in durable.sqlite,
// returning summaries with fork ancestry, title, entry count, and timestamps sorted newest-first.
func (r *Runtime) ListDurableConversations(ctx context.Context) ([]DurableConversationSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, storage, err := r.durableHandles()
	if err != nil {
		return nil, err
	}

	records := []durable.ConversationRecord{}
	var cursor durable.Cursor
	for {
		page, err := storage.ScanConversations(ctx, durable.ConversationQuery{}, 200, cursor)
		if err != nil {
			return nil, fmt.Errorf("scan durable conversations: %w", err)
		}
		records = append(records, page.Items...)
		if page.Next == nil || len(page.Items) == 0 {
			break
		}
		cursor = *page.Next
	}

	out := make([]DurableConversationSummary, 0, len(records))
	for _, rec := range records {
		summary, deleted, err := r.buildDurableConversationSummary(ctx, h, rec)
		if err != nil {
			return nil, err
		}
		if deleted {
			continue
		}
		out = append(out, summary)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt > out[j].CreatedAt
		}
		idI, _ := strconv.ParseInt(out[i].ID, 10, 64)
		idJ, _ := strconv.ParseInt(out[j].ID, 10, 64)
		return idI > idJ
	})

	return out, nil
}

// CreateDurableConversation creates a new ownerless Durable conversation in durable.sqlite
// and records optional title/cwd metadata.
func (r *Runtime) CreateDurableConversation(ctx context.Context, title, cwd string) (DurableConversationSummary, error) {
	return r.CreateDurableConversationIn(ctx, title, cwd, "")
}

// CreateDurableConversationIn is CreateDurableConversation for a session of the project at folder project, which may work in
// another folder cwd.
func (r *Runtime) CreateDurableConversationIn(ctx context.Context, title, cwd, project string) (DurableConversationSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, _, err := r.durableHandles()
	if err != nil {
		return DurableConversationSummary{}, err
	}

	title = strings.TrimSpace(title)
	cwd = strings.TrimSpace(cwd)
	nowMs := time.Now().UnixMilli()

	opts := durableharness.ConversationCreateOptions{
		Ownership: durable.ConversationOwnership{Kind: durable.ConversationOwnerless},
	}
	if title != "" || cwd != "" {
		meta := map[string]any{"createdAt": nowMs}
		if title != "" {
			meta["title"] = title
		}
		if cwd != "" {
			meta["cwd"] = cwd
		}
		if project != "" && project != cwd {
			meta["project"] = project
		}
		opts.Init = func(tx durable.Tx, convID durable.ConversationId) error {
			_, err := tx.AppendEntry(convID, durable.EntryDraft{
				Kind: durableMetaEntryKind,
				Data: meta,
			})
			return err
		}
	}

	conv, err := h.CreateConversation(ctx, opts)
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("create durable conversation: %w", err)
	}

	rec := durable.ConversationRecord{Id: conv.Id()}
	summary, _, err := r.buildDurableConversationSummary(ctx, h, rec)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	if summary.CreatedAt == 0 {
		summary.CreatedAt = nowMs
	}
	if summary.UpdatedAt == 0 {
		summary.UpdatedAt = summary.CreatedAt
	}
	if title != "" && summary.Title == defaultDurableTitle {
		summary.Title = truncateDurableTitle(title)
	}
	return summary, nil
}

// DurableConversationCWD returns the stored working directory for a Durable conversation, if any.
func (r *Runtime) DurableConversationCWD(ctx context.Context, convID string) string {
	if ctx == nil {
		ctx = context.Background()
	}
	h, _, err := r.durableHandles()
	if err != nil {
		return ""
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return ""
	}
	summary, deleted, err := r.buildDurableConversationSummary(ctx, h, durable.ConversationRecord{Id: id})
	if err != nil || deleted {
		return ""
	}
	return strings.TrimSpace(summary.CWD)
}

// DurableConversationDeleted reports whether the conversation was deleted.
func (r *Runtime) DurableConversationDeleted(ctx context.Context, convID string) bool {
	h, _, err := r.durableHandles()
	if err != nil {
		return false
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return false
	}
	_, deleted, err := r.buildDurableConversationSummary(ctx, h, durable.ConversationRecord{Id: id})
	return err == nil && deleted
}

// DurableConversationEntries returns the most recent limit visible entries in chronological order. Metadata does not consume the limit.
func (r *Runtime) DurableConversationEntries(ctx context.Context, convID string, limit int) ([]DurableEntryView, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, _, err := r.durableHandles()
	if err != nil {
		return nil, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return nil, err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return nil, fmt.Errorf("durable conversation %d not found", id)
	}
	if limit <= 0 {
		limit = defaultDurableEntryLimit
	}

	return visibleEntries(ctx, conv, nil, limit)
}

// visibleEntries reads back from an inclusive cutoff. Only an export requests the entire transcript (limit zero).
func visibleEntries(ctx context.Context, conv durableharness.Conversation, at *durable.EntryId, limit int) ([]DurableEntryView, error) {
	var cursor durable.Cursor
	var views []DurableEntryView
	size := defaultDurableEntryLimit
	if limit > 0 {
		size = min(size, limit)
	}
pages:
	for {
		page, err := conv.Entries(ctx, durable.EntryQuery{MaxEntryId: at}, size, cursor)
		if err != nil {
			return nil, fmt.Errorf("read durable entries for conversation %d: %w", conv.Id(), err)
		}
		if views == nil {
			views = make([]DurableEntryView, 0, len(page.Items))
		}
		before := len(views)
		for _, rec := range page.Items {
			if rec.Kind == durableMetaEntryKind {
				continue
			}
			view := entryRecordToView(rec, "")
			if n := len(views); n != 0 {
				views[n-1].ParentID = view.ID
			}
			views = append(views, view)
			if len(views) == limit {
				break pages
			}
		}
		if page.Next == nil || len(page.Items) == 0 {
			break
		}
		// Grow through consecutive metadata-only pages, not when one row is missing from a large page.
		if limit > 0 {
			if len(views) == before {
				size = min(2*size, defaultDurableEntryLimit)
			} else {
				size = min(limit-len(views), defaultDurableEntryLimit)
			}
		}
		cursor = *page.Next
	}
	slices.Reverse(views)
	return views, nil
}

// AppendDurableMessage commits a user or assistant message entry into a Durable conversation.
func (r *Runtime) AppendDurableMessage(ctx context.Context, convID, role, text string) (DurableEntryView, error) {
	return r.appendDurableMessage(ctx, convID, role, text, nil)
}

// AppendDurableAgentMessage commits a message from another session's agent.
func (r *Runtime) AppendDurableAgentMessage(ctx context.Context, convID string, sender DurableSender, text string) (DurableEntryView, error) {
	return r.appendDurableMessage(ctx, convID, "user", text, &sender)
}

// AppendDurablePersonMessage commits a message a person sent, under their name.
func (r *Runtime) AppendDurablePersonMessage(ctx context.Context, convID, person, name, text string) (DurableEntryView, error) {
	return r.appendDurableMessage(ctx, convID, "user", text, &DurableSender{Person: person, Name: name})
}

func (r *Runtime) appendDurableMessage(ctx context.Context, convID, role, text string, sender *DurableSender) (DurableEntryView, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, _, err := r.durableHandles()
	if err != nil {
		return DurableEntryView{}, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableEntryView{}, err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return DurableEntryView{}, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return DurableEntryView{}, fmt.Errorf("durable conversation %d not found", id)
	}

	if r.DurableConversationDeleted(ctx, convID) {
		return DurableEntryView{}, fmt.Errorf("durable conversation %d not found", id)
	}

	role = strings.ToLower(strings.TrimSpace(role))
	if role == "" {
		role = "user"
	}
	nowMs := time.Now().UnixMilli()

	var msg ai.Message
	switch role {
	case "user":
		msg = ai.UserMessage{
			Content:   ai.UserText(sender.Tagged(text)),
			Timestamp: nowMs,
		}
	case "assistant":
		msg = ai.AssistantMessage{
			Content:    []ai.AssistantContentBlock{ai.TextContent{Text: text}},
			StopReason: ai.StopReasonStop,
			Timestamp:  nowMs,
		}
	case "system":
		msg = ai.SystemMessage{
			Content:   ai.SystemText(text),
			Timestamp: nowMs,
		}
	default:
		return DurableEntryView{}, fmt.Errorf("unsupported durable message role %q", role)
	}

	var data any
	if sender != nil {
		from := map[string]any{"name": sender.Name}
		if sender.Person != "" {
			from["person"] = sender.Person
		} else {
			from["session"] = sender.Session
		}
		data = map[string]any{"sender": from}
	}
	rec, err := durable.Commit(ctx, conv, func(tx durable.Tx) (durable.EntryRecord, error) {
		return tx.AppendEntry(conv.Id(), durable.EntryDraft{
			Kind:  durableMessageEntryKind,
			Model: []ai.Message{msg},
			Data:  data,
		})
	})
	if err != nil {
		return DurableEntryView{}, fmt.Errorf("append durable message to conversation %d: %w", id, err)
	}
	return entryRecordToView(rec, ""), nil
}

// AppendDurableShellEntry records a local shell command and its capped output as a dedicated
// non-user `pig-roam.shell` entry (no ai.UserMessage, so shell output is never given user-message authority).
func (r *Runtime) AppendDurableShellEntry(ctx context.Context, convID, command, output string, exitCode int) (DurableEntryView, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, _, err := r.durableHandles()
	if err != nil {
		return DurableEntryView{}, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableEntryView{}, err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return DurableEntryView{}, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return DurableEntryView{}, fmt.Errorf("durable conversation %d not found", id)
	}
	data := map[string]any{
		"command":   command,
		"output":    output,
		"exitCode":  exitCode,
		"timestamp": time.Now().UnixMilli(),
	}
	rec, err := durable.Commit(ctx, conv, func(tx durable.Tx) (durable.EntryRecord, error) {
		return tx.AppendEntry(conv.Id(), durable.EntryDraft{
			Kind: "pig-roam.shell",
			Data: data,
		})
	})
	if err != nil {
		return DurableEntryView{}, fmt.Errorf("append durable shell entry to conversation %d: %w", id, err)
	}
	return entryRecordToView(rec, ""), nil
}

// AppendDurableAssistantTurn commits an assistant turn with optional thinking, tool calls, and error into a Durable conversation.
func (r *Runtime) AppendDurableAssistantTurn(ctx context.Context, convID string, turn DurableAssistantTurn) (DurableEntryView, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, _, err := r.durableHandles()
	if err != nil {
		return DurableEntryView{}, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableEntryView{}, err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return DurableEntryView{}, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return DurableEntryView{}, fmt.Errorf("durable conversation %d not found", id)
	}
	nowMs := time.Now().UnixMilli()
	blocks := []ai.AssistantContentBlock{}
	if turn.Thinking != "" {
		blocks = append(blocks, ai.ThinkingContent{Thinking: turn.Thinking})
	}
	if turn.Text != "" {
		blocks = append(blocks, ai.TextContent{Text: turn.Text})
	}
	stopReason := ai.StopReasonStop
	if turn.Stopped {
		stopReason = ai.StopReasonAborted
	} else if turn.Error != "" {
		stopReason = ai.StopReasonError
	}
	msg := ai.AssistantMessage{
		Content:      blocks,
		StopReason:   stopReason,
		ErrorMessage: turn.Error,
		Timestamp:    nowMs,
	}
	if turn.Usage != nil {
		msg.Usage = *turn.Usage
	}
	var data map[string]any
	if turn.Spent != nil || turn.Thinking != "" || len(turn.Tools) > 0 || len(turn.Parts) > 0 || turn.Error != "" || turn.Stopped || turn.Harness != "" {
		data = map[string]any{}
		if turn.Thinking != "" {
			data["thinking"] = turn.Thinking
		}
		if len(turn.Tools) > 0 {
			rawTools := make([]any, 0, len(turn.Tools))
			for _, tc := range turn.Tools {
				m := map[string]any{
					"id":     tc.ID,
					"name":   tc.Name,
					"args":   tc.Args,
					"result": tc.Result,
					"status": tc.Status,
				}
				if tc.DurationMs != nil {
					m["durationMs"] = *tc.DurationMs
				}
				if tc.StartedAt != "" {
					m["startedAt"] = tc.StartedAt
				}
				if tc.EndedAt != "" {
					m["endedAt"] = tc.EndedAt
				}
				if tc.Details != nil {
					m["details"] = map[string]any{"diff": tc.Details.Diff}
				}
				rawTools = append(rawTools, m)
			}
			data["tools"] = rawTools
		}
		if len(turn.Parts) > 0 {
			rawParts := make([]any, 0, len(turn.Parts))
			for _, part := range turn.Parts {
				m := map[string]any{"kind": part.Kind}
				if part.Tool != nil {
					m["tool"] = *part.Tool
				} else {
					m["text"] = part.Text
				}
				rawParts = append(rawParts, m)
			}
			data["parts"] = rawParts
		}
		if turn.Error != "" {
			data["error"] = turn.Error
		}
		if turn.Stopped {
			data["stopped"] = true
		}
		if turn.Harness != "" {
			data["harness"] = turn.Harness
		}
		if spent := turn.Spent; spent != nil {
			data["spent"] = map[string]any{
				"input": spent.Input, "output": spent.Output, "cacheRead": spent.CacheRead, "cacheWrite": spent.CacheWrite,
				"totalTokens": spent.TotalTokens,
				"cost": map[string]any{
					"input": spent.Cost.Input, "output": spent.Cost.Output, "cacheRead": spent.Cost.CacheRead, "cacheWrite": spent.Cost.CacheWrite,
					"total": spent.Cost.Total,
				},
			}
		}
	}
	rec, err := durable.Commit(ctx, conv, func(tx durable.Tx) (durable.EntryRecord, error) {
		return tx.AppendEntry(conv.Id(), durable.EntryDraft{
			Kind:  durableMessageEntryKind,
			Model: []ai.Message{msg},
			Data:  data,
		})
	})
	if err != nil {
		return DurableEntryView{}, fmt.Errorf("append durable assistant turn to conversation %d: %w", id, err)
	}
	return entryRecordToView(rec, ""), nil
}

// ForkDurableConversation forks an existing Durable conversation at entryID,
// returning the newly created branched conversation summary.
func (r *Runtime) ForkDurableConversation(ctx context.Context, convID, entryID string) (DurableConversationSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, _, err := r.durableHandles()
	if err != nil {
		return DurableConversationSummary{}, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	at, err := parseDurableEntryID(entryID)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}

	branch, err := conv.Fork(ctx, at, durableharness.ConversationCreateOptions{
		Ownership: durable.ConversationOwnership{Kind: durable.ConversationOwnerless},
	})
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("fork durable conversation %d at entry %d: %w", id, at, err)
	}

	rec := durable.ConversationRecord{
		Id: branch.Id(),
		Parent: &durable.ConversationParent{
			ConversationId: id,
			At:             at,
		},
	}
	summary, _, err := r.buildDurableConversationSummary(ctx, h, rec)
	return summary, err
}

// RewindDurableConversation rewinds a Durable conversation to just before entryID (forking from its
// parent entry, or starting a clean conversation with the same title/cwd when entryID is the first entry)
// and optionally appends the replacement user prompt text.
func (r *Runtime) RewindDurableConversation(ctx context.Context, convID, entryID, newText string) (DurableConversationSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, storage, err := r.durableHandles()
	if err != nil {
		return DurableConversationSummary{}, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	at, err := parseDurableEntryID(entryID)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}
	rec := r.findDurableConversationRecord(ctx, storage, id)
	origSummary, deleted, err := r.buildDurableConversationSummary(ctx, h, rec)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	if deleted {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}

	// The target's predecessor can be outside the window shown by the client.
	entries, err := visibleEntries(ctx, conv, &at, 2)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	if len(entries) == 0 || entries[len(entries)-1].ID != strings.TrimSpace(entryID) {
		return DurableConversationSummary{}, fmt.Errorf("entry %s not found in durable conversation %d", entryID, id)
	}

	var rewound DurableConversationSummary
	if len(entries) == 2 {
		rewound, err = r.ForkDurableConversation(ctx, convID, entries[0].ID)
		if err != nil {
			return DurableConversationSummary{}, err
		}
	} else {
		rewound, err = r.CreateDurableConversationIn(ctx, origSummary.Title, origSummary.CWD, origSummary.Project)
		if err != nil {
			return DurableConversationSummary{}, err
		}
		rewound, err = r.SetDurableConversationModel(ctx, rewound.ID, origSummary.Model)
		if err != nil {
			return DurableConversationSummary{}, err
		}
	}
	if strings.TrimSpace(newText) != "" {
		if _, err := r.AppendDurableMessage(ctx, rewound.ID, "user", newText); err != nil {
			return DurableConversationSummary{}, err
		}
		newID, _ := parseDurableConversationID(rewound.ID)
		newRec := r.findDurableConversationRecord(ctx, storage, newID)
		if updated, _, err := r.buildDurableConversationSummary(ctx, h, newRec); err == nil {
			rewound = updated
		}
	}
	return rewound, nil
}

// RenameDurableConversation updates the title of an existing Durable conversation
// by appending a durable metadata entry, and returns the updated summary.
func (r *Runtime) RenameDurableConversation(ctx context.Context, convID, title string) (DurableConversationSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, storage, err := r.durableHandles()
	if err != nil {
		return DurableConversationSummary{}, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return DurableConversationSummary{}, errors.New("title is required")
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}

	rec := r.findDurableConversationRecord(ctx, storage, id)
	if _, deleted, err := r.buildDurableConversationSummary(ctx, h, rec); err == nil && deleted {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}

	nowMs := time.Now().UnixMilli()
	_, err = durable.Commit(ctx, conv, func(tx durable.Tx) (durable.EntryRecord, error) {
		return tx.AppendEntry(conv.Id(), durable.EntryDraft{
			Kind: durableMetaEntryKind,
			Data: map[string]any{
				"title":     title,
				"updatedAt": nowMs,
			},
		})
	})
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("rename durable conversation %d: %w", id, err)
	}

	summary, _, err := r.buildDurableConversationSummary(ctx, h, rec)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	return summary, nil
}

// SetDurableConversationModel gives a conversation the model its turns run on. An empty model, or the one it has, changes
// nothing. The change is no activity: the conversation keeps its place among the others.
func (r *Runtime) SetDurableConversationModel(ctx context.Context, convID, model string) (DurableConversationSummary, error) {
	h, storage, err := r.durableHandles()
	if err != nil {
		return DurableConversationSummary{}, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}
	rec := r.findDurableConversationRecord(ctx, storage, id)
	summary, deleted, err := r.buildDurableConversationSummary(ctx, h, rec)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	if deleted {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}
	model = strings.TrimSpace(model)
	if model == "" || model == summary.Model {
		return summary, nil
	}
	if _, err := durable.Commit(ctx, conv, func(tx durable.Tx) (durable.EntryRecord, error) {
		return tx.AppendEntry(conv.Id(), durable.EntryDraft{Kind: durableMetaEntryKind, Data: map[string]any{"model": model}})
	}); err != nil {
		return DurableConversationSummary{}, fmt.Errorf("set the model of durable conversation %d: %w", id, err)
	}
	summary.Model = model
	return summary, nil
}

// ArchiveDurableConversation sets or clears the archived flag on an existing Durable conversation.
func (r *Runtime) ArchiveDurableConversation(ctx context.Context, convID string, archived bool) (DurableConversationSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, storage, err := r.durableHandles()
	if err != nil {
		return DurableConversationSummary{}, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}
	rec := r.findDurableConversationRecord(ctx, storage, id)
	if _, deleted, err := r.buildDurableConversationSummary(ctx, h, rec); err == nil && deleted {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}
	nowMs := time.Now().UnixMilli()
	_, err = durable.Commit(ctx, conv, func(tx durable.Tx) (durable.EntryRecord, error) {
		return tx.AppendEntry(conv.Id(), durable.EntryDraft{
			Kind: durableMetaEntryKind,
			Data: map[string]any{
				"archived":  archived,
				"updatedAt": nowMs,
			},
		})
	})
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("archive durable conversation %d: %w", id, err)
	}
	summary, _, err := r.buildDurableConversationSummary(ctx, h, rec)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	return summary, nil
}

// PinDurableConversation sets or clears the pinned flag on an existing Durable conversation.
func (r *Runtime) PinDurableConversation(ctx context.Context, convID string, pinned bool) (DurableConversationSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, storage, err := r.durableHandles()
	if err != nil {
		return DurableConversationSummary{}, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}
	rec := r.findDurableConversationRecord(ctx, storage, id)
	if _, deleted, err := r.buildDurableConversationSummary(ctx, h, rec); err == nil && deleted {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}
	nowMs := time.Now().UnixMilli()
	_, err = durable.Commit(ctx, conv, func(tx durable.Tx) (durable.EntryRecord, error) {
		return tx.AppendEntry(conv.Id(), durable.EntryDraft{
			Kind: durableMetaEntryKind,
			Data: map[string]any{
				"pinned":    pinned,
				"updatedAt": nowMs,
			},
		})
	})
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("pin durable conversation %d: %w", id, err)
	}
	summary, _, err := r.buildDurableConversationSummary(ctx, h, rec)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	return summary, nil
}

// CompactDurableConversation appends a compaction summary entry to a Durable conversation.
func (r *Runtime) CompactDurableConversation(ctx context.Context, convID, summaryText string) (DurableEntryView, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, storage, err := r.durableHandles()
	if err != nil {
		return DurableEntryView{}, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableEntryView{}, err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return DurableEntryView{}, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return DurableEntryView{}, fmt.Errorf("durable conversation %d not found", id)
	}
	rec := r.findDurableConversationRecord(ctx, storage, id)
	summary, deleted, err := r.buildDurableConversationSummary(ctx, h, rec)
	if err != nil {
		return DurableEntryView{}, err
	}
	if deleted {
		return DurableEntryView{}, fmt.Errorf("durable conversation %d not found", id)
	}
	text := strings.TrimSpace(summaryText)
	if text == "" {
		text = fmt.Sprintf("Compacted %d conversation entries.", summary.EntryCount)
	}
	nowMs := time.Now().UnixMilli()
	entryRec, err := durable.Commit(ctx, conv, func(tx durable.Tx) (durable.EntryRecord, error) {
		return tx.AppendEntry(conv.Id(), durable.EntryDraft{
			Kind: "compaction",
			Model: []ai.Message{ai.SystemMessage{
				Content:   ai.SystemText(text),
				Timestamp: nowMs,
			}},
			Data: map[string]any{
				"summary":   text,
				"timestamp": nowMs,
			},
		})
	})
	if err != nil {
		return DurableEntryView{}, fmt.Errorf("compact durable conversation %d: %w", id, err)
	}
	return entryRecordToView(entryRec, ""), nil
}

// DeleteDurableConversation marks a Durable conversation as deleted so it is excluded from active listings.
func (r *Runtime) DeleteDurableConversation(ctx context.Context, convID string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	h, storage, err := r.durableHandles()
	if err != nil {
		return err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return fmt.Errorf("durable conversation %d not found", id)
	}

	rec := r.findDurableConversationRecord(ctx, storage, id)
	if _, deleted, err := r.buildDurableConversationSummary(ctx, h, rec); err == nil && deleted {
		return fmt.Errorf("durable conversation %d not found", id)
	}

	nowMs := time.Now().UnixMilli()
	_, err = durable.Commit(ctx, conv, func(tx durable.Tx) (durable.EntryRecord, error) {
		return tx.AppendEntry(conv.Id(), durable.EntryDraft{
			Kind: durableMetaEntryKind,
			Data: map[string]any{
				"deleted":   true,
				"deletedAt": nowMs,
			},
		})
	})
	if err != nil {
		return fmt.Errorf("delete durable conversation %d: %w", id, err)
	}
	return nil
}

// ExportDurableConversation exports a Durable conversation transcript as Markdown ("md") or JSON ("json").
// It returns the formatted payload bytes and the corresponding HTTP Content-Type.
func (r *Runtime) ExportDurableConversation(ctx context.Context, convID, format string) ([]byte, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, storage, err := r.durableHandles()
	if err != nil {
		return nil, "", err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return nil, "", err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return nil, "", fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return nil, "", fmt.Errorf("durable conversation %d not found", id)
	}

	rec := r.findDurableConversationRecord(ctx, storage, id)
	summary, deleted, err := r.buildDurableConversationSummary(ctx, h, rec)
	if err != nil {
		return nil, "", err
	}
	if deleted {
		return nil, "", fmt.Errorf("durable conversation %d not found", id)
	}

	entries, err := visibleEntries(ctx, conv, nil, 0)
	if err != nil {
		return nil, "", err
	}

	fmtNorm := strings.ToLower(strings.TrimSpace(format))
	if fmtNorm == "" {
		fmtNorm = "md"
	}
	switch fmtNorm {
	case "json":
		payload := struct {
			Conversation DurableConversationSummary `json:"conversation"`
			Entries      []DurableEntryView         `json:"entries"`
			ExportedAt   int64                      `json:"exportedAt"`
		}{
			Conversation: summary,
			Entries:      entries,
			ExportedAt:   time.Now().UnixMilli(),
		}
		raw, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return nil, "", fmt.Errorf("encode durable export json: %w", err)
		}
		return append(raw, '\n'), "application/json; charset=utf-8", nil
	case "md", "markdown":
		var b strings.Builder
		fmt.Fprintf(&b, "# %s\n\n", summary.Title)
		fmt.Fprintf(&b, "- Conversation ID: `%s`\n", summary.ID)
		if summary.ParentID != "" {
			fmt.Fprintf(&b, "- Forked from: `%s` (entry `%s`)\n", summary.ParentID, summary.ForkEntryID)
		}
		fmt.Fprintf(&b, "- Entries: %d\n\n", len(entries))
		for _, e := range entries {
			role := strings.TrimSpace(e.Role)
			if role == "" {
				role = e.Kind
			}
			if role == "" {
				role = "entry"
			}
			header := strings.ToUpper(role[:1]) + role[1:]
			if e.Timestamp > 0 {
				ts := time.UnixMilli(e.Timestamp).UTC().Format(time.RFC3339)
				fmt.Fprintf(&b, "## %s (%s)\n\n%s\n\n", header, ts, e.Text)
			} else {
				fmt.Fprintf(&b, "## %s\n\n%s\n\n", header, e.Text)
			}
		}
		return []byte(b.String()), "text/markdown; charset=utf-8", nil
	default:
		return nil, "", fmt.Errorf("invalid export format %q: must be md or json", format)
	}
}

func (r *Runtime) findDurableConversationRecord(ctx context.Context, storage *durablesqlite.SqliteStorage, id durable.ConversationId) durable.ConversationRecord {
	var cursor durable.Cursor
	for {
		page, err := storage.ScanConversations(ctx, durable.ConversationQuery{}, 200, cursor)
		if err != nil {
			break
		}
		for _, rec := range page.Items {
			if rec.Id == id {
				return rec
			}
		}
		if page.Next == nil || len(page.Items) == 0 {
			break
		}
		cursor = *page.Next
	}
	return durable.ConversationRecord{Id: id}
}

func (r *Runtime) buildDurableConversationSummary(ctx context.Context, h durableharness.Harness, rec durable.ConversationRecord) (DurableConversationSummary, bool, error) {
	summary := DurableConversationSummary{
		ID:     strconv.FormatInt(int64(rec.Id), 10),
		Title:  defaultDurableTitle,
		Active: true,
	}
	if rec.Parent != nil {
		summary.ParentID = strconv.FormatInt(int64(rec.Parent.ConversationId), 10)
		summary.ForkEntryID = strconv.FormatInt(int64(rec.Parent.At), 10)
	}

	conv, err := h.Conversation(ctx, rec.Id)
	if err != nil || conv == nil {
		return summary, false, nil
	}

	facts, err := r.conversationFacts(ctx, conv)
	if err != nil {
		return summary, false, nil
	}

	summary.EntryCount = facts.count
	summary.CreatedAt = facts.createdAt
	summary.UpdatedAt = facts.updatedAt
	summary.Archived = facts.archived
	summary.Pinned = facts.pinned
	summary.CWD = facts.cwd
	summary.Model = facts.model
	summary.Project = facts.project
	summary.Scratch = r.InScratch(facts.cwd)
	switch {
	case facts.title != "":
		summary.Title = truncateDurableTitle(facts.title)
	case facts.firstUserText != "":
		summary.Title = truncateDurableTitle(facts.firstUserText)
	case rec.Parent != nil:
		summary.Title = fmt.Sprintf("Fork of #%d", rec.Parent.ConversationId)
	}
	return summary, facts.deleted, nil
}

// conversationFacts is what a summary takes from a conversation's entries. The latest title, folder, model and marks win, and
// they may be as old as the conversation.
type conversationFacts struct {
	last                             durable.EntryId // the newest entry read
	count                            int
	title, cwd, model, firstUserText string
	project                          string
	createdAt, updatedAt             int64
	deleted, archived, pinned        bool
}

func (f *conversationFacts) add(entry durable.EntryRecord) {
	f.last = entry.Id
	if entry.Kind == durableMetaEntryKind {
		meta := extractDurableMeta(entry.Data)
		f.title = cmp.Or(meta.Title, f.title)
		f.cwd = cmp.Or(meta.CWD, f.cwd)
		f.model = cmp.Or(meta.Model, f.model)
		f.project = cmp.Or(meta.Project, f.project)
		for value, mark := range map[*bool]*bool{meta.Deleted: &f.deleted, meta.Archived: &f.archived, meta.Pinned: &f.pinned} {
			if value != nil {
				*mark = *value
			}
		}
		f.seen(meta.CreatedAt)
		f.updatedAt = max(f.updatedAt, meta.UpdatedAt)
		return
	}
	f.count++
	role, text, ts := extractEntryContent(entry)
	f.seen(ts)
	if f.firstUserText == "" && role == "user" {
		f.firstUserText = strings.TrimSpace(text)
	}
}

func (f *conversationFacts) seen(ts int64) {
	if ts <= 0 {
		return
	}
	if f.createdAt == 0 || ts < f.createdAt {
		f.createdAt = ts
	}
	f.updatedAt = max(f.updatedAt, ts)
}

// conversationFacts reads the entries added since the last call: entries are only ever added.
func (r *Runtime) conversationFacts(ctx context.Context, conv durableharness.Conversation) (conversationFacts, error) {
	r.factsMu.Lock()
	facts := r.facts[conv.Id()]
	r.factsMu.Unlock()
	order := durable.ScanAscending
	from := facts.last + 1
	var cursor durable.Cursor
	for {
		page, err := conv.Entries(ctx, durable.EntryQuery{Order: &order, MinEntryId: &from}, defaultDurableEntryLimit, cursor)
		if err != nil {
			return conversationFacts{}, err
		}
		for _, entry := range page.Items {
			facts.add(entry)
		}
		if page.Next == nil || len(page.Items) == 0 {
			break
		}
		cursor = *page.Next
	}
	r.factsMu.Lock()
	defer r.factsMu.Unlock()
	if r.facts == nil {
		r.facts = map[durable.ConversationId]conversationFacts{}
	}
	if facts.last > r.facts[conv.Id()].last {
		r.facts[conv.Id()] = facts
	}
	return facts, nil
}

func entryRecordToView(rec durable.EntryRecord, parentID string) DurableEntryView {
	role, text, ts := extractEntryContent(rec)
	view := DurableEntryView{
		ID:        strconv.FormatInt(int64(rec.Id), 10),
		Kind:      rec.Kind,
		Role:      role,
		Text:      text,
		Timestamp: ts,
		ParentID:  parentID,
	}
	if role == "user" {
		view.Sender = durableSenderOf(rec)
	}
	if len(rec.Model) > 0 {
		for _, m := range rec.Model {
			if am, ok := m.(ai.AssistantMessage); ok {
				var thoughtParts []string
				for _, blk := range am.Content {
					if tc, ok := blk.(ai.ThinkingContent); ok && tc.Thinking != "" {
						thoughtParts = append(thoughtParts, tc.Thinking)
					}
				}
				if len(thoughtParts) > 0 {
					view.Thinking = strings.Join(thoughtParts, "\n")
				}
				if am.ErrorMessage != "" {
					view.Error = am.ErrorMessage
				}
				if am.StopReason == ai.StopReasonAborted {
					view.Stopped = true
				}
				if am.Usage.TotalTokens > 0 {
					usage := am.Usage
					view.Usage = &usage
				}
			}
		}
	}
	if rec.Data != nil {
		if raw, err := json.Marshal(rec.Data); err == nil {
			var extra DurableAssistantTurn
			if err := json.Unmarshal(raw, &extra); err == nil {
				if view.Thinking == "" && extra.Thinking != "" {
					view.Thinking = extra.Thinking
				}
				if len(extra.Tools) > 0 {
					view.Tools = extra.Tools
				}
				view.Parts = extra.Parts
				if view.Error == "" && extra.Error != "" {
					view.Error = extra.Error
				}
				if extra.Stopped {
					view.Stopped = true
				}
				if extra.Harness != "" {
					view.Harness = extra.Harness
				}
				view.Spent = extra.Spent
			}
		}
	}
	return view
}

// durableSenderOf returns who else sent a message entry, as Data records it; what the text claims does not count.
func durableSenderOf(rec durable.EntryRecord) *DurableSender {
	if rec.Kind != durableMessageEntryKind || rec.Data == nil {
		return nil
	}
	raw, err := json.Marshal(rec.Data)
	if err != nil {
		return nil
	}
	var data struct {
		Sender *DurableSender `json:"sender"`
	}
	_ = json.Unmarshal(raw, &data)
	return data.Sender
}

func extractEntryContent(rec durable.EntryRecord) (role, text string, ts int64) {
	if len(rec.Model) > 0 {
		var parts []string
		for _, m := range rec.Model {
			switch typed := m.(type) {
			case ai.UserMessage:
				if role == "" {
					role = "user"
				}
				if typed.Timestamp > ts {
					ts = typed.Timestamp
				}
				if s := extractUserContentText(typed.Content); s != "" {
					parts = append(parts, s)
				}
			case ai.AssistantMessage:
				if role == "" {
					role = "assistant"
				}
				if typed.Timestamp > ts {
					ts = typed.Timestamp
				}
				if s := extractAssistantContentText(typed.Content); s != "" {
					parts = append(parts, s)
				}
			case ai.SystemMessage:
				if role == "" {
					role = "system"
				}
				if typed.Timestamp > ts {
					ts = typed.Timestamp
				}
				if s := extractSystemContentText(typed.Content); s != "" {
					parts = append(parts, s)
				}
			case ai.ToolResultMessage:
				if role == "" {
					role = "tool"
				}
				if typed.Timestamp > ts {
					ts = typed.Timestamp
				}
				for _, block := range typed.Content {
					if tc, ok := block.(ai.TextContent); ok && tc.Text != "" {
						parts = append(parts, tc.Text)
					}
				}
			default:
				if role == "" && m != nil {
					role = m.MessageRole()
				}
			}
		}
		text = strings.Join(parts, "\n")
	}
	if role == "user" {
		text = strings.TrimPrefix(text, durableSenderOf(rec).Tagged(""))
	}
	// An assistant turn may have no text (stopped, failed, only tools): its data is not something it said.
	if text == "" && rec.Data != nil && role != "assistant" {
		if raw, err := json.Marshal(rec.Data); err == nil {
			text = string(raw)
		}
	}
	return role, text, ts
}

func extractUserContentText(content ai.UserContent) string {
	switch c := content.(type) {
	case ai.UserText:
		return string(c)
	case ai.UserContentBlocks:
		parts := make([]string, 0, len(c))
		for _, block := range c {
			if tc, ok := block.(ai.TextContent); ok && tc.Text != "" {
				parts = append(parts, tc.Text)
			}
		}
		return strings.Join(parts, "\n")
	default:
		return ""
	}
}

func extractAssistantContentText(blocks []ai.AssistantContentBlock) string {
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if tc, ok := block.(ai.TextContent); ok && tc.Text != "" {
			parts = append(parts, tc.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func extractSystemContentText(content ai.SystemContent) string {
	switch c := content.(type) {
	case ai.SystemText:
		return string(c)
	case ai.SystemTextBlocks:
		parts := make([]string, 0, len(c))
		for _, tc := range c {
			if tc.Text != "" {
				parts = append(parts, tc.Text)
			}
		}
		return strings.Join(parts, "\n")
	default:
		return ""
	}
}

type durableMetaPayload struct {
	Title     string `json:"title"`
	CWD       string `json:"cwd"`
	Model     string `json:"model"`
	Project   string `json:"project"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
	Deleted   *bool  `json:"deleted"`
	Archived  *bool  `json:"archived"`
	Pinned    *bool  `json:"pinned"`
	// RestoredFrom is the origin of a conversation that came out of a backup.
	RestoredFrom string `json:"restoredFrom"`
}

func extractDurableMeta(data durable.JsonValue) durableMetaPayload {
	if data == nil {
		return durableMetaPayload{}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return durableMetaPayload{}
	}
	var m durableMetaPayload
	if err := json.Unmarshal(raw, &m); err != nil {
		return durableMetaPayload{}
	}
	m.Title = strings.TrimSpace(m.Title)
	m.CWD = strings.TrimSpace(m.CWD)
	m.Model = strings.TrimSpace(m.Model)
	return m
}

func parseDurableConversationID(raw string) (durable.ConversationId, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("%w: conversation id is required", ErrInvalidDurableConversationID)
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%w: %q", ErrInvalidDurableConversationID, raw)
	}
	return durable.ConversationId(n), nil
}

func parseDurableEntryID(raw string) (durable.EntryId, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, errors.New("entryId is required")
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid entryId %q", raw)
	}
	return durable.EntryId(n), nil
}

func truncateDurableTitle(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " "))
	runes := []rune(s)
	if len(runes) <= maxDurableTitleRunes {
		return s
	}
	return strings.TrimSpace(string(runes[:maxDurableTitleRunes])) + "…"
}
