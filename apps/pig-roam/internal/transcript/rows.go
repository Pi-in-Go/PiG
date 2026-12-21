package transcript

// The transcript's rows (pure; apps/p4/plugins/transcript/rows.ts): the committed part from the entries the page holds,
// recomputed only when they change, never per token; and the live tail (the run's line before its first step, the
// streaming answer, queued inputs, a compaction running, a failed run) from the live slices.

import (
	"fmt"
	"strings"
)

// CallRef is a tool call as rows carry it: its tool call id, name and arguments, the answer that made it, and its
// result once there. Kind is "call" (from the assistant message) or "result" (orphan result above loaded entries).
type CallRef struct {
	Kind     string // "call" | "result"
	ToolCall string
	Name     string
	Args     JSONObject
	Entry    *EntryRecord
	Result   *EntryRecord
	Turn     *InputAuthor
}

// Step kinds in a run.
const (
	StepCall    = "call"
	StepThought = "thought"
	StepNote    = "note"
)

// Step is one step of a run: a tool call, an answer's thinking, or (at detail 1) an answer's text that calls follow.
type Step struct {
	Kind  string // "call" | "thought" | "note"
	Call  *CallRef
	Entry *EntryRecord
}

// StepID returns a step's id in its run: a call's toolCall id, a thought's `t:<time>`, or a note's `w:<time>`.
func StepID(step Step) string {
	switch step.Kind {
	case StepCall:
		if step.Call != nil {
			return step.Call.ToolCall
		}
		return ""
	case StepThought:
		return ThoughtID(EntryTime(step.Entry))
	case StepNote:
		return fmt.Sprintf("w:%g", EntryTime(step.Entry))
	default:
		return ""
	}
}

// ThoughtID returns the id of the thought of the answer written at `at`.
func ThoughtID(at float64) string {
	return fmt.Sprintf("t:%g", at)
}

// ResultPlacement decides where a call's result for the reader shows: "after", "inline", or "" (none).
type ResultPlacement func(call *CallRef) string

// MarkerKind identifies what a marker row marks.
type MarkerKind string

const (
	MarkerCompacted MarkerKind = "compacted"
	MarkerHandoff   MarkerKind = "handoff"
	MarkerReset     MarkerKind = "reset"
	MarkerStopped   MarkerKind = "stopped"
)

// RunState describes where a run's line stands.
type RunState string

const (
	RunSettled  RunState = "settled"
	RunGoing    RunState = "going"
	RunAnswered RunState = "answered"
)

// Row kinds.
const (
	RowEdge     = "edge"
	RowGap      = "gap"
	RowUser     = "user"
	RowAnswer   = "answer"
	RowActivity = "activity"
	RowCall     = "call"
	RowStep     = "step"
	RowThought  = "thought"
	RowResults  = "results"
	RowNested   = "nested"
	RowEntry    = "entry"
	RowMarker   = "marker"
	RowFailed   = "failed"
)

// Row is one committed row. Callers preserve pointer identity via RowCache[*Row].
type Row struct {
	Kind       string
	Key        string
	More       bool            // edge
	Gap        *TranscriptItem // gap
	Entry      *EntryRecord    // user, answer, thought, entry, marker, failed
	Final      bool            // answer
	Alone      string          // answer ("", when none)
	Steps      []Step          // activity
	AnsweredAt OptEpoch        // activity, thought
	State      RunState        // activity
	Call       *CallRef        // call, step, nested
	Open       bool            // thought
	Calls      []*CallRef      // results
	Placed     string          // results ("after" | "inline")
	ToolCall   string          // nested
	Marks      MarkerKind      // marker
}

// Tail row kinds.
const (
	TailWorking    = "working"
	TailStreaming  = "streaming"
	TailQueued     = "queued"
	TailCompacting = "compacting"
	TailRunFailed  = "run-failed"
	TailLiveNested = "live-nested"
)

// TailRow is one row of the live tail.
type TailRow struct {
	Kind     string
	Key      string
	After    bool     // working
	State    RunState // working ("going" | "answered")
	Alone    string   // streaming ("" when none)
	Item     int64    // queued
	Parent   string   // live-nested
	ToolCall string   // live-nested
}

// QueuedInput is a queued input of pi.inbox as the transcript shows it (live-store.ts).
type QueuedInput struct {
	ID      int64
	Mode    string // "steer" | "followUp" | "write"
	Content any
	Entry   *EntryRecord
}

// Compaction is a running compaction task entry from LiveState.
type Compaction struct {
	TaskID int64
}

// RunFailure is a failed run notice from LiveState.
type RunFailure struct {
	TaskID int64
	Reason string
}

// LiveSlices holds the live slices consumed by tailRows and streamingSteps (live-store.ts).
type LiveSlices struct {
	Answer      *AssistantMessage
	Busy        bool
	Failure     *RunFailure
	Compactions []Compaction
	Queued      []QueuedInput
	Nested      map[string][]LiveNestedSlot
}

// NestedKey returns a script's call's row key, the same live and settled.
func NestedKey(toolCall string) string {
	return "n:" + toolCall
}

// AnswerKey returns the response key of an answer: its start time, the same while it streams and once committed.
func AnswerKey(timestamp float64) string {
	return fmt.Sprintf("a:%g", timestamp)
}

// AfterKey returns the key of a run's activity ("act") or compaction marker ("cmp") after row key `before`.
func AfterKey(prefix, before string) string {
	return prefix + ":" + before
}

// CommittedRows computes the committed rows of `items`, each row from `cache` (rows.ts committedRows).
func CommittedRows(
	items []TranscriptItem,
	cache *RowCache[*Row],
	calls *CallCache,
	standalone map[string]bool,
	placement ResultPlacement,
	detail Detail,
) []*Row {
	results := make(map[string]*EntryRecord)
	called := make(map[string]bool)
	for _, item := range items {
		if item.Kind != ItemEntry || item.Entry == nil {
			continue
		}
		switch item.Entry.Kind {
		case KindAssistant:
			if msg := AssistantOf(item.Entry); msg != nil {
				for _, part := range msg.Content {
					if part.Type == "toolCall" {
						called[part.ID] = true
					}
				}
			}
		case KindToolResult:
			if first := item.Entry.First(); first != nil {
				if id, ok := first["toolCallId"].(string); ok {
					results[id] = item.Entry
				}
			}
		}
	}

	var rows []*Row
	act := &activityBuilder{
		rows:       &rows,
		cache:      cache,
		standalone: standalone,
		placement:  placement,
		detail:     detail,
	}
	more := len(items) > 0 && items[0].Kind == ItemEarlier
	turns := &turnsTracker{atEdge: !more}
	rows = append(rows, cache.Row("edge", []any{more}, func() *Row {
		return &Row{Kind: RowEdge, Key: "edge", More: more}
	}))

	for i := range items {
		item := &items[i]
		if item.Kind == ItemEarlier {
			continue
		}
		if item.Kind == ItemGap {
			act.flush()
			turns.unknown()
			key := fmt.Sprintf("gap:%d", item.After)
			gapItem := item
			rows = append(rows, cache.Row(key, []any{gapItem}, func() *Row {
				return &Row{Kind: RowGap, Key: key, Gap: gapItem}
			}))
			continue
		}
		entry := item.Entry
		if entry == nil {
			continue
		}
		switch entry.Kind {
		case KindToolResult:
			if first := entry.First(); first != nil {
				if id, ok := first["toolCallId"].(string); ok && !called[id] {
					act.call(calls.OfResult(entry, id, turns.author))
				}
			}
		case KindSystem:
			// omitted
		case KindAssistant:
			assistantRows(entry, results, act, &rows, cache, calls, turns)
		case InputEntryKind, KindUser:
			act.flush()
			turns.input(entry)
			key := fmt.Sprintf("e:%d", entry.ID)
			rows = append(rows, cache.Row(key, []any{entry}, func() *Row {
				return &Row{Kind: RowUser, Key: key, Entry: entry}
			}))
		case KindCompaction:
			act.flush()
			key := AfterKey("cmp", rows[len(rows)-1].Key)
			rows = append(rows, cache.Row(key, []any{entry}, func() *Row {
				return &Row{Kind: RowMarker, Key: key, Entry: entry, Marks: MarkerCompacted}
			}))
		case KindReset:
			act.flush()
			marks := MarkerHandoff
			if entry.Model == nil {
				marks = MarkerReset
			}
			key := fmt.Sprintf("m:%d", entry.ID)
			rows = append(rows, cache.Row(key, []any{entry}, func() *Row {
				return &Row{Kind: RowMarker, Key: key, Entry: entry, Marks: marks}
			}))
		default:
			act.flush()
			key := fmt.Sprintf("e:%d", entry.ID)
			rows = append(rows, cache.Row(key, []any{entry}, func() *Row {
				return &Row{Kind: RowEntry, Key: key, Entry: entry}
			}))
		}
	}
	act.flush()
	cache.Sweep()
	return rows
}

func assistantRows(
	entry *EntryRecord,
	results map[string]*EntryRecord,
	act *activityBuilder,
	rows *[]*Row,
	cache *RowCache[*Row],
	calls *CallCache,
	turns *turnsTracker,
) {
	msg := AssistantOf(entry)
	if msg == nil {
		return
	}
	var hasText, hasThinking bool
	var calledIndices []int
	for i, part := range msg.Content {
		switch part.Type {
		case "text":
			if jsTrim(part.Text) != "" {
				hasText = true
			}
		case "thinking":
			if jsTrim(part.Thinking) != "" {
				hasThinking = true
			}
		case "toolCall":
			calledIndices = append(calledIndices, i)
		}
	}
	onlyThinking := hasThinking && !hasText && len(calledIndices) == 0
	if hasThinking {
		var answeredAt OptEpoch
		if onlyThinking {
			answeredAt = OptEpoch{At: msg.Timestamp, Ok: true}
		}
		act.thought(entry, answeredAt)
	}
	if hasText && act.notes() && len(calledIndices) > 0 {
		act.note(entry)
	} else if hasText {
		act.flush()
		key := AnswerKey(msg.Timestamp)
		final := len(calledIndices) == 0
		alone := inPlaceOf((*rows)[len(*rows)-1])
		*rows = append(*rows, cache.Row(key, []any{entry, alone}, func() *Row {
			return &Row{Kind: RowAnswer, Key: key, Entry: entry, Final: final, Alone: alone}
		}))
	}
	for _, idx := range calledIndices {
		part := msg.Content[idx]
		act.call(calls.Of(part, idx, entry, results[part.ID], turns.author))
	}
	ended := len(calledIndices) == 0 || msg.StopReason == "aborted" || msg.StopReason == "error"
	if ended {
		turns.end()
	}
	switch msg.StopReason {
	case "aborted":
		act.flush()
		key := fmt.Sprintf("stop:%d", entry.ID)
		*rows = append(*rows, cache.Row(key, []any{entry}, func() *Row {
			return &Row{Kind: RowMarker, Key: key, Entry: entry, Marks: MarkerStopped}
		}))
	case "error":
		act.flush()
		key := fmt.Sprintf("fail:%d", entry.ID)
		*rows = append(*rows, cache.Row(key, []any{entry}, func() *Row {
			return &Row{Kind: RowFailed, Key: key, Entry: entry}
		}))
	}
	if ended {
		act.endTurn()
	}
}

type turnsTracker struct {
	author *InputAuthor
	atEdge bool
}

func (t *turnsTracker) input(entry *EntryRecord) {
	if !t.atEdge {
		return
	}
	t.author = InputAuthorOf(entry.Kind, entry.Data)
	t.atEdge = false
}

func (t *turnsTracker) end() { t.atEdge = true }
func (t *turnsTracker) unknown() {
	t.author = nil
	t.atEdge = false
}

type activityBuilder struct {
	rows       *[]*Row
	cache      *RowCache[*Row]
	standalone map[string]bool
	placement  ResultPlacement
	detail     Detail
	steps      []Step
	after      []*CallRef
	inputs     []any
	answeredAt OptEpoch
}

func (a *activityBuilder) notes() bool { return a.detail == DetailSummary }

func (a *activityBuilder) call(call *CallRef) {
	if call.Kind == "call" && a.standalone[call.Name] {
		a.flush()
		key := "c:" + call.ToolCall
		*a.rows = append(*a.rows, a.cache.Row(key, []any{call}, func() *Row {
			return &Row{Kind: RowCall, Key: key, Call: call}
		}))
		return
	}
	if a.detail == DetailFull {
		key := "s:" + call.ToolCall
		*a.rows = append(*a.rows, a.cache.Row(key, []any{call}, func() *Row {
			return &Row{Kind: RowStep, Key: key, Call: call}
		}))
	} else {
		a.steps = append(a.steps, Step{Kind: StepCall, Call: call})
		a.inputs = append(a.inputs, call)
	}
	var placed string
	if call.Kind == "call" && a.placement != nil {
		placed = a.placement(call)
	}
	if placed == "after" || (placed == "inline" && a.detail == DetailSummary) {
		a.after = append(a.after, call)
	} else if placed == "inline" {
		a.flush()
		a.pushResults("r:"+call.ToolCall, []*CallRef{call}, "inline")
	}
	shown := a.shownCalls(call)
	if len(shown) == 0 {
		return
	}
	a.flush()
	for _, toolCall := range shown {
		key := NestedKey(toolCall)
		tc := toolCall
		*a.rows = append(*a.rows, a.cache.Row(key, []any{call}, func() *Row {
			return &Row{Kind: RowNested, Key: key, Call: call, ToolCall: tc}
		}))
	}
}

func (a *activityBuilder) shownCalls(call *CallRef) []string {
	if call.Name != CodemodeTool || call.Result == nil || len(a.standalone) == 0 {
		return nil
	}
	first := call.Result.First()
	if first == nil {
		return nil
	}
	details, ok := first["details"].(map[string]any)
	if !ok {
		return nil
	}
	var out []string
	switch calls := details["calls"].(type) {
	case []any:
		for _, raw := range calls {
			if m, ok := raw.(map[string]any); ok {
				if name := Str(m["name"]); a.standalone[name] {
					out = append(out, fmt.Sprintf("%s/c%d", call.ToolCall, int64(Num(m["id"]))))
				}
			}
		}
	case []map[string]any:
		for _, m := range calls {
			if name := Str(m["name"]); a.standalone[name] {
				out = append(out, fmt.Sprintf("%s/c%d", call.ToolCall, int64(Num(m["id"]))))
			}
		}
	}
	return out
}

func (a *activityBuilder) thought(entry *EntryRecord, answeredAt OptEpoch) {
	if a.detail <= DetailDefault {
		a.steps = append(a.steps, Step{Kind: StepThought, Entry: entry})
		a.inputs = append(a.inputs, entry)
		a.answeredAt = answeredAt
		return
	}
	a.flush()
	key := fmt.Sprintf("th:%d", entry.ID)
	open := a.detail == DetailFull
	*a.rows = append(*a.rows, a.cache.Row(key, []any{entry, open, answeredAt}, func() *Row {
		return &Row{Kind: RowThought, Key: key, Entry: entry, Open: open, AnsweredAt: answeredAt}
	}))
}

func (a *activityBuilder) note(entry *EntryRecord) {
	a.steps = append(a.steps, Step{Kind: StepNote, Entry: entry})
	a.inputs = append(a.inputs, entry)
}

func (a *activityBuilder) endTurn() {
	a.flush()
	calls := a.after
	a.after = nil
	if len(calls) > 0 {
		a.pushResults("r:"+(*a.rows)[len(*a.rows)-1].Key, calls, "after")
	}
}

func (a *activityBuilder) pushResults(key string, calls []*CallRef, placed string) {
	inputs := make([]any, len(calls))
	for i, c := range calls {
		inputs[i] = c
	}
	*a.rows = append(*a.rows, a.cache.Row(key, inputs, func() *Row {
		return &Row{Kind: RowResults, Key: key, Calls: calls, Placed: placed}
	}))
}

func (a *activityBuilder) flush() {
	steps := a.steps
	inputs := a.inputs
	answeredAt := a.answeredAt
	a.steps = nil
	a.inputs = nil
	a.answeredAt = OptEpoch{}
	if len(steps) == 0 {
		return
	}
	key := AfterKey("act", (*a.rows)[len(*a.rows)-1].Key)
	cacheInputs := make([]any, 0, 1+len(inputs))
	cacheInputs = append(cacheInputs, answeredAt)
	cacheInputs = append(cacheInputs, inputs...)
	*a.rows = append(*a.rows, a.cache.Row(key, cacheInputs, func() *Row {
		return &Row{
			Kind:       RowActivity,
			Key:        key,
			Steps:      steps,
			AnsweredAt: answeredAt,
			State:      RunSettled,
		}
	}))
}

type callCacheKey struct {
	entry *EntryRecord
	index int
}

// CallCache keeps each call's *CallRef while its result and its turn's author stay the same.
type CallCache struct {
	calls   map[callCacheKey]*CallRef
	results map[*EntryRecord]*CallRef
}

// NewCallCache creates an empty CallCache.
func NewCallCache() *CallCache {
	return &CallCache{
		calls:   make(map[callCacheKey]*CallRef),
		results: make(map[*EntryRecord]*CallRef),
	}
}

// Of returns the CallRef for tool-call part `part` at index `partIndex` of `entry`, with `result` and `turn`.
func (c *CallCache) Of(part Part, partIndex int, entry, result *EntryRecord, turn *InputAuthor) *CallRef {
	k := callCacheKey{entry: entry, index: partIndex}
	if kept, ok := c.calls[k]; ok && kept.Result == result && kept.Turn == turn {
		return kept
	}
	args := part.Arguments
	if args == nil {
		args = JSONObject{}
	}
	ref := &CallRef{
		Kind:     "call",
		ToolCall: part.ID,
		Name:     part.Name,
		Args:     args,
		Entry:    entry,
		Result:   result,
		Turn:     turn,
	}
	c.calls[k] = ref
	return ref
}

// OfResult returns the CallRef for an orphan result entry whose call isn't loaded.
func (c *CallCache) OfResult(result *EntryRecord, toolCall string, turn *InputAuthor) *CallRef {
	if kept, ok := c.results[result]; ok && kept.Turn == turn {
		return kept
	}
	name := ""
	if first := result.First(); first != nil {
		name = Str(first["toolName"])
	}
	ref := &CallRef{
		Kind:     "result",
		ToolCall: toolCall,
		Name:     name,
		Args:     JSONObject{},
		Entry:    result,
		Result:   result,
		Turn:     turn,
	}
	c.results[result] = ref
	return ref
}

// StreamingParts describes the streaming answer's shape: whether it has words, thinking, and how many calls.
type StreamingParts struct {
	Text     bool
	Thinking bool
	Calls    int
}

// StreamingPartsOf inspects a streaming answer's parts (rows.ts streamingParts).
func StreamingPartsOf(answer *AssistantMessage) StreamingParts {
	if answer == nil {
		return StreamingParts{}
	}
	var out StreamingParts
	for _, part := range answer.Content {
		switch part.Type {
		case "text":
			if jsTrim(part.Text) != "" {
				out.Text = true
			}
		case "thinking":
			if jsTrim(part.Thinking) != "" {
				out.Thinking = true
			}
		case "toolCall":
			out.Calls++
		}
	}
	return out
}

// GoingIndex returns the index of the committed row that is the run's line while the agent works (rows.ts goingIndex).
func GoingIndex(rows []*Row) int {
	last := len(rows) - 1
	if last >= 1 && runningInPlace(rows[last]) && rows[last-1].Kind == RowActivity {
		return last - 1
	}
	return last
}

func runningInPlace(row *Row) bool {
	return row != nil && row.Kind == RowResults && row.Placed == "inline" && (len(row.Calls) == 0 || row.Calls[0].Result == nil)
}

// GoingRow returns `row` updated with the live run state while the agent works, or `row` unchanged if idle/settled.
func GoingRow(row *Row, busy, answering bool) *Row {
	if row == nil || row.Kind != RowActivity || !busy || row.AnsweredAt.Ok {
		return row
	}
	next := *row
	if answering {
		next.State = RunAnswered
	} else {
		next.State = RunGoing
	}
	return &next
}

// TailRows builds the live tail's rows from `slices`, keeping `previous` if every row draws the same (rows.ts tailRows).
func TailRows(
	slices LiveSlices,
	committed map[string]bool,
	last *Row,
	standalone map[string]bool,
	detail Detail,
	previous []TailRow,
) []TailRow {
	var rows []TailRow
	if len(standalone) > 0 && len(slices.Nested) > 0 {
		for parent, group := range slices.Nested {
			for _, slot := range group {
				key := NestedKey(slot.CallID)
				if standalone[slot.Name] && !committed[key] {
					rows = append(rows, TailRow{
						Kind:     TailLiveNested,
						Key:      key,
						Parent:   parent,
						ToolCall: slot.CallID,
					})
				}
			}
		}
	}
	for index, compaction := range slices.Compactions {
		if index == 0 && last != nil && last.Kind == RowMarker && last.Marks == MarkerCompacted {
			continue
		}
		key := fmt.Sprintf("cmp:task:%d", compaction.TaskID)
		if index == 0 && last != nil {
			key = AfterKey("cmp", last.Key)
		}
		rows = append(rows, TailRow{Kind: TailCompacting, Key: key})
	}
	answer := slices.Answer
	respTime, hasResp := responseOf(last)
	fresh := answer != nil && (!hasResp || respTime != answer.Timestamp)
	var parts *StreamingParts
	if answer != nil && fresh {
		p := StreamingPartsOf(answer)
		parts = &p
	}
	shown := answer != nil && showsWords(answer, previous)
	lastKey := ""
	if last != nil {
		lastKey = last.Key
	}
	line := AfterKey("act", lastKey)
	waited := slices.Busy && goesOn(last, fresh)
	words := detail != DetailSummary && parts != nil && shown
	alone := waited && words && !parts.Thinking
	if waited && !alone {
		state := RunGoing
		if words {
			state = RunAnswered
		}
		rows = append(rows, TailRow{Kind: TailWorking, Key: line, After: false, State: state})
	}
	if detail != DetailSummary && answer != nil && !committed[AnswerKey(answer.Timestamp)] && shown {
		aloneKey := ""
		if alone {
			aloneKey = line
		}
		rows = append(rows, TailRow{Kind: TailStreaming, Key: AnswerKey(answer.Timestamp), Alone: aloneKey})
	}
	if answer != nil {
		after := AfterKey("act", AnswerKey(answer.Timestamp))
		if slices.Busy && words && parts != nil && parts.Calls > 0 && !committed[after] {
			rows = append(rows, TailRow{Kind: TailWorking, Key: after, After: true, State: RunGoing})
		}
	}
	for _, input := range slices.Queued {
		if input.Mode != "write" {
			rows = append(rows, TailRow{Kind: TailQueued, Key: fmt.Sprintf("q:%d", input.ID), Item: input.ID})
		}
	}
	if slices.Failure != nil && slices.Failure.Reason != "aborted" && !slices.Busy {
		rows = append(rows, TailRow{Kind: TailRunFailed, Key: fmt.Sprintf("rf:%d", slices.Failure.TaskID)})
	}
	if len(rows) == len(previous) {
		same := true
		for i := range rows {
			if !sameTail(rows[i], previous[i]) {
				same = false
				break
			}
		}
		if same {
			return previous
		}
	}
	return rows
}

func showsWords(answer *AssistantMessage, previous []TailRow) bool {
	if !StreamingPartsOf(answer).Text {
		return false
	}
	key := AnswerKey(answer.Timestamp)
	for _, row := range previous {
		if row.Key == key {
			return true
		}
	}
	text, _ := AnswerOf(answer)
	return jsTrim(repairOpenEnd(text)) != ""
}

// repairOpenEnd holds back an incomplete trailing fence opener or table header line while streaming
// (matching @earendil-works/elanor-markdown's repairOpenEnd behavior used by rows.ts:showsWords).
func repairOpenEnd(text string) string {
	lines := strings.Split(text, "\n")
	// Check open fenced blocks across lines.
	openFence := ""
	openAt := -1
	for i, line := range lines {
		if m := quoteFenceRE.FindStringSubmatch(line); m != nil {
			marker := m[1]
			if openFence == "" {
				openFence = marker
				openAt = i
			} else if fenceCloses(marker, openFence, line) {
				openFence = ""
				openAt = -1
			}
		}
	}
	if openFence != "" {
		// If no non-empty line exists inside the open fence yet, hold back the opening fence line.
		hasBody := false
		for i := openAt + 1; i < len(lines); i++ {
			if jsTrim(lines[i]) != "" {
				hasBody = true
				break
			}
		}
		if !hasBody {
			return strings.Join(lines[:openAt], "\n")
		}
		return text + "\n" + strings.Repeat(string(openFence[0]), len(openFence))
	}
	// Hold back a trailing single-line table header without a separator row yet.
	if len(lines) > 0 {
		last := jsTrim(lines[len(lines)-1])
		if strings.HasPrefix(last, "|") && strings.Contains(last[1:], "|") {
			hasSeparator := false
			if len(lines) >= 2 {
				prev := jsTrim(lines[len(lines)-2])
				if strings.HasPrefix(prev, "|") && strings.Contains(prev, "-") {
					hasSeparator = true
				}
			}
			if !hasSeparator {
				return strings.Join(lines[:len(lines)-1], "\n")
			}
		}
	}
	return text
}

func sameTail(row, other TailRow) bool {
	if row.Key != other.Key {
		return false
	}
	switch row.Kind {
	case TailWorking:
		return other.Kind == TailWorking && row.State == other.State
	case TailStreaming:
		return other.Kind == TailStreaming && row.Alone == other.Alone
	default:
		return true
	}
}

func inPlaceOf(previous *Row) string {
	if previous == nil || previous.Kind == RowEdge || previous.Kind == RowGap || !goesOn(previous, true) {
		return ""
	}
	return AfterKey("act", previous.Key)
}

func goesOn(last *Row, fresh bool) bool {
	if last == nil {
		return true
	}
	switch last.Kind {
	case RowActivity:
		return false
	case RowAnswer:
		return !last.Final
	case RowMarker:
		return last.Marks != MarkerStopped
	case RowFailed:
		return fresh
	case RowResults:
		return !runningInPlace(last)
	default:
		return true
	}
}

func responseOf(row *Row) (float64, bool) {
	if row == nil {
		return 0, false
	}
	if row.Kind != RowAnswer && row.Kind != RowFailed && !(row.Kind == RowMarker && row.Marks == MarkerStopped) {
		return 0, false
	}
	return EntryTime(row.Entry), true
}
