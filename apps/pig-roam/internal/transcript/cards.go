package transcript

// A tool call as its card sees it (apps/p4/plugins/transcript/cards.ts): the call's fields from Durable's live slot
// while it runs (pending, running, sleeping and waiting as parked, done) with its running output and details(), then
// from its result entry (its text without the diagnostics Durable appends to it, details, images, diagnostics, the
// time it ran; code mode's nested calls from its details.calls, their arguments parsed whole where code mode kept
// them whole); what it gave back as shown (ShownOutput: a failure without output by its error's words); how it ended
// from the result's last diagnostic (interrupted: a restart cut it, counted as an error; aborted and abandoned:
// cancelled). And a call's words (CallLabel, CardWords, GenericWords) and a run's summary (ActivityWords).

import (
	"encoding/json"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf16"
	"weak"
)

// CodemodeTool is code mode's tool name (Durable's CODEMODE_TOOL_NAME).
const CodemodeTool = "codemode"

// cardsShortArgMax is the maximum UTF-16 length of a short string argument used by GenericWords.
const cardsShortArgMax = 120

// MessageData is a message as data: its namespace, key, and parameters (Chord MessageData).
type MessageData struct {
	Namespace string
	Key       string
	Params    []any
}

// RegistryConflict describes a conflict reported while composing a registry table.
type RegistryConflict struct {
	Message string
	Plugins []string
}

// TableItem is one entry in a composed registry map, tagged with the plugin that contributed it.
type TableItem[T any] struct {
	Value  T
	Plugin string
	Type   string
}

// RegistryContribution is one plugin's entry in a RegistryTable input.
type RegistryContribution[T any] struct {
	Plugin  string
	Version int
	Type    string
	Value   T
}

// CallStatus is a tool call's state: live from Durable's slots, then from its result entry.
type CallStatus string

// CallStatus values.
const (
	CallStatusPending     CallStatus = "pending"
	CallStatusRunning     CallStatus = "running"
	CallStatusParked      CallStatus = "parked"
	CallStatusDone        CallStatus = "done"
	CallStatusError       CallStatus = "error"
	CallStatusInterrupted CallStatus = "interrupted"
	CallStatusCancelled   CallStatus = "cancelled"
)

// CardArgsKind values.
const (
	CardArgsObject = "object"
	CardArgsCut    = "cut"
)

// CardArgs represents a call's arguments: either whole ("object") or truncated text ("cut").
type CardArgs struct {
	Kind  string // "object" | "cut"
	Value JSONObject
	Text  string
}

// CardCall is what a card's Describe, Running, and Failure hooks receive, for a call or nested call.
type CardCall struct {
	Name    string
	Args    CardArgs
	Status  CallStatus
	Session string
	Turn    *InputAuthor
}

// CardImageRef identifies where an image's bytes live: an entry message part or a queued input part.
type CardImageRef struct {
	Kind    string // "entry" | "queued"
	Entry   int64
	Message int
	Item    int64
	Part    int
}

// ShownImage is an image part from a tool result, with optional pixel dimensions.
type ShownImage struct {
	Type     string // "image"
	MimeType string
	Ref      CardImageRef
	Width    *int
	Height   *int
}

// ToolDiagnostic is a diagnostic recorded by a tool or harness.
type ToolDiagnostic struct {
	Severity string // "info" | "warn" | "error"
	Message  string
	Code     string
}

// NestedToolSummary is how a nested call ended in a live slot.
type NestedToolSummary struct {
	IsError    bool
	DurationMs *float64
	Error      *string
}

// LiveSlot is a running top-level tool slot as pi.live publishes it (fields read by cards/arrivals).
type LiveSlot struct {
	CallID      string
	Name        string
	Status      string // "pending" | "running" | "sleeping" | "waiting" | "done"
	Output      string
	Details     any
	Diagnostics []ToolDiagnostic
}

// LiveNestedSlot is a running nested tool slot (a script's call) as pi.live publishes it.
type LiveNestedSlot struct {
	CallID       string
	ParentCallID string
	Name         string
	Status       string // "pending" | "running" | "sleeping" | "waiting" | "done"
	Arguments    JSONObject
	Output       *string
	Details      any
	Diagnostics  []ToolDiagnostic
	Summary      *NestedToolSummary
}

// NestedCall is a script's nested call as its card sees it.
type NestedCall struct {
	CardCall
	ToolCall   string
	Depth      int
	Output     *string
	Details    any
	Error      *string
	DurationMs *float64
}

// ToolCall is a model's tool call as its card sees it.
type ToolCall struct {
	CardCall
	ToolCall    string
	Parked      bool
	Output      string
	Details     any
	Images      []ShownImage
	Diagnostics []ToolDiagnostic
	Calls       []*NestedCall
	DurationMs  *float64
}

// Label is a card's words for a call.
type Label struct {
	Kind   string // "command" | "search" | "read" | "edit" | "script" | "agent" | "file" | "tool"
	Verb   MessageData
	Object string
	Extra  *MessageData
}

// StepCode is code shown in a step's detail.
type StepCode struct {
	Code     string
	Language string
}

// ToolCardSummary is the summary returned by ToolCard.Summary.
type ToolCardSummary struct {
	Message MessageData
	Count   int
}

// ArrivedCall is a tool call that ended without error while its transcript was watched.
type ArrivedCall struct {
	Name    string
	Session string
	Args    JSONObject
	Details any
	Turn    *InputAuthor
}

// ToolCard holds the non-UI hooks and metadata of a tool's card in the transcript.
type ToolCard struct {
	Describe    func(call CardCall) *Label
	Running     func(call CardCall) *Label
	Description func(call ToolCall) (any, bool)
	Failure     func(call ToolCall) *MessageData
	Summary     func(count int) ToolCardSummary
	HasResult   func(call ToolCall) string // "" (false) | "after" | "inline"
	HasRenderer bool                       // non-UI analogue of ToolCard.Result being defined
	Input       func(call ToolCall) *StepCode
	Output      func(call ToolCall) *StepCode
	Standalone  bool
	Arrived     func(call ArrivedCall)
}

// ToolCardEntry is one tool's card as ToolCards keeps it.
type ToolCardEntry struct {
	Tool string
	Card ToolCard
}

// CardWords returns a card's line for call: its label's verb and object (text formats the verb), else GenericWords.
func CardWords(label *Label, call CardCall, text func(MessageData) string) string {
	if label == nil {
		return GenericWords(call)
	}
	verb := text(label.Verb)
	if verb != "" && label.Object != "" {
		return verb + " " + label.Object
	}
	if verb != "" {
		return verb
	}
	return label.Object
}

// CallLabel returns call's label from card: Running while pending or running (falling back to Describe), else Describe.
func CallLabel(card *ToolCard, call CardCall) *Label {
	if card == nil {
		return nil
	}
	running := call.Status == CallStatusRunning || call.Status == CallStatusPending
	if running && card.Running != nil {
		if label := card.Running(call); label != nil {
			return label
		}
	}
	if card.Describe != nil {
		return card.Describe(call)
	}
	return nil
}

// GenericWords returns the generic card's words: the tool's name and its first short string argument.
func GenericWords(call CardCall) string {
	if arg, ok := ShortArgument(call); ok {
		return call.Name + " " + arg
	}
	return call.Name
}

// ShortArgument returns call's first non-blank string argument whose UTF-16 length is at most 120.
// Keys are inspected in sorted order for determinism when multiple arguments exist; cut arguments return none.
func ShortArgument(call CardCall) (string, bool) {
	if call.Args.Kind == CardArgsCut || len(call.Args.Value) == 0 {
		return "", false
	}
	keys := make([]string, 0, len(call.Args.Value))
	for k := range call.Args.Value {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		s, ok := call.Args.Value[k].(string)
		if !ok {
			continue
		}
		if strings.TrimSpace(s) != "" && cardsUTF16Len(s) <= cardsShortArgMax {
			return s, true
		}
	}
	return "", false
}

// CallStatusOf returns call's status: from its result entry, else its live slot, else pending while busy or interrupted.
func CallStatusOf(call *CallRef, slot *LiveSlot, busy bool) CallStatus {
	if call != nil && call.Result != nil {
		return cardsResultStatus(call.Result)
	}
	if slot != nil {
		switch slot.Status {
		case "pending":
			return CallStatusPending
		case "running":
			return CallStatusRunning
		case "sleeping", "waiting":
			return CallStatusParked
		case "done":
			return CallStatusDone
		}
	}
	if busy {
		return CallStatusPending
	}
	return CallStatusInterrupted
}

// CardCallOf builds the CardCall view of call for a card's Describe, Running, and Failure hooks.
func CardCallOf(call *CallRef, status CallStatus, session string) CardCall {
	args := call.Args
	if args == nil {
		args = JSONObject{}
	}
	return CardCall{
		Name:    call.Name,
		Args:    CardArgs{Kind: CardArgsObject, Value: args},
		Status:  status,
		Session: session,
		Turn:    call.Turn,
	}
}

// ToolCallOf builds the full ToolCall view of call: live fields from slot and nested slots, then settled fields from its result.
func ToolCallOf(call *CallRef, slot *LiveSlot, nested []*LiveNestedSlot, status CallStatus, session string) ToolCall {
	card := CardCallOf(call, status, session)
	result := call.Result
	if result == nil {
		out := ""
		var details any
		diags := []ToolDiagnostic{}
		if slot != nil {
			out = slot.Output
			details = slot.Details
			if slot.Diagnostics != nil {
				diags = slot.Diagnostics
			}
		}
		var calls []*NestedCall
		if nested != nil {
			calls = make([]*NestedCall, len(nested))
			for i, each := range nested {
				calls[i] = cardsKeptNested(each, card.Session, card.Turn)
			}
		}
		return ToolCall{
			CardCall:    card,
			ToolCall:    call.ToolCall,
			Parked:      status == CallStatusParked,
			Output:      out,
			Details:     details,
			Images:      []ShownImage{},
			Diagnostics: diags,
			Calls:       calls,
		}
	}

	msg := result.First()
	diags := cardsDiagnosticsOf(result)
	content := cardsContentSlice(msg)
	// Durable appends the diagnostics, rendered for the model, as the content's last text: not the tool's output.
	if len(diags) > 0 && len(content) > 0 {
		content = content[:len(content)-1]
	}

	var texts []string
	images := []ShownImage{}
	for _, part := range content {
		switch Str(part["type"]) {
		case "text":
			texts = append(texts, Str(part["text"]))
		case "image":
			images = append(images, cardsParseImage(part))
		}
	}

	var details any
	var durationMs *float64
	if msg != nil {
		details = msg["details"]
		if IsNumber(msg["durationMs"]) {
			d := Num(msg["durationMs"])
			durationMs = &d
		}
	}

	// Only code mode's result lists a script's calls in details.calls; another tool's details are its own.
	var calls []*NestedCall
	if call.Name == CodemodeTool {
		if listed, ok := cardsListedCalls(details); ok {
			calls = make([]*NestedCall, len(listed))
			for i, each := range listed {
				calls[i] = cardsSettledNested(each, call.ToolCall, card.Session, card.Turn)
			}
		}
	}

	return ToolCall{
		CardCall:    card,
		ToolCall:    call.ToolCall,
		Output:      strings.Join(texts, "\n"),
		Details:     details,
		Images:      images,
		Diagnostics: diags,
		Calls:       calls,
		DurationMs:  durationMs,
	}
}

// ShownOutput returns what a call gave back as shown: its own output trimmed at the end; for a failed call without any
// output, its error diagnostics' messages joined by newlines.
func ShownOutput(call ToolCall) string {
	own := strings.TrimRightFunc(call.Output, unicode.IsSpace)
	if own != "" || !CallFailed(call.Status) {
		return own
	}
	var errs []string
	for _, each := range call.Diagnostics {
		if each.Severity == "error" {
			errs = append(errs, each.Message)
		}
	}
	return strings.Join(errs, "\n")
}

// CallFailed reports whether status represents a failed call (error or interrupted).
func CallFailed(status CallStatus) bool {
	return status == CallStatusError || status == CallStatusInterrupted
}

// ActivityWords returns a run's summary of calls in the order the tools were first called: each carded tool's summary,
// and generic words for uncarded tools or calls known only by their result.
func ActivityWords(
	calls []*CallRef,
	cards map[string]TableItem[ToolCardEntry],
	text func(MessageData) string,
	generic func(tool string, count int) string,
	join func(parts []string) string,
) string {
	carded := make(map[string]int)
	uncarded := make(map[string]int)
	var order []string
	for _, call := range calls {
		if call == nil {
			continue
		}
		_, inCarded := carded[call.Name]
		_, inUncarded := uncarded[call.Name]
		if !inCarded && !inUncarded {
			order = append(order, call.Name)
		}
		item, hasCard := cards[call.Name]
		if call.Kind == "call" && hasCard && item.Value.Card.Summary != nil {
			carded[call.Name]++
		} else {
			uncarded[call.Name]++
		}
	}
	var parts []string
	for _, tool := range order {
		if count, ok := carded[tool]; ok {
			if item, hasCard := cards[tool]; hasCard && item.Value.Card.Summary != nil {
				summary := item.Value.Card.Summary(count)
				msg := summary.Message
				if len(msg.Params) == 0 {
					msg.Params = []any{summary.Count}
				}
				parts = append(parts, text(msg))
			}
		}
		if bare, ok := uncarded[tool]; ok {
			parts = append(parts, generic(tool, bare))
		}
	}
	return join(parts)
}

// LiveNested converts a running script's nested slot into a NestedCall in the script's session and turn.
func LiveNested(slot *LiveNestedSlot, session string, turn *InputAuthor) *NestedCall {
	var status CallStatus
	if slot.Summary != nil {
		if slot.Summary.IsError {
			status = CallStatusError
		} else {
			status = CallStatusDone
		}
	} else if slot.Status == "sleeping" || slot.Status == "waiting" {
		status = CallStatusParked
	} else {
		status = CallStatus(slot.Status)
	}
	args := slot.Arguments
	if args == nil {
		args = JSONObject{}
	}
	out := &NestedCall{
		CardCall: CardCall{
			Name:    slot.Name,
			Args:    CardArgs{Kind: CardArgsObject, Value: args},
			Status:  status,
			Session: session,
			Turn:    turn,
		},
		ToolCall: slot.CallID,
		Depth:    strings.Count(slot.CallID, "/"),
		Output:   slot.Output,
		Details:  slot.Details,
	}
	if slot.Summary != nil {
		out.Error = slot.Summary.Error
		out.DurationMs = slot.Summary.DurationMs
	}
	return out
}

// NestedToolCall adapts a NestedCall into a ToolCall for card functions that read a ToolCall:
// its error as output when failed, else its live output, with no images or diagnostics, and Parked when parked.
func NestedToolCall(nested *NestedCall) ToolCall {
	out := ""
	if nested.Error != nil {
		out = *nested.Error
	} else if nested.Output != nil {
		out = *nested.Output
	}
	return ToolCall{
		CardCall:    nested.CardCall,
		ToolCall:    nested.ToolCall,
		Parked:      nested.Status == CallStatusParked,
		Output:      out,
		Details:     nested.Details,
		Images:      []ShownImage{},
		Diagnostics: []ToolDiagnostic{},
		DurationMs:  nested.DurationMs,
	}
}

// StandaloneTools returns the set of tool names whose cards are marked standalone.
func StandaloneTools(cards map[string]TableItem[ToolCardEntry]) map[string]struct{} {
	out := make(map[string]struct{})
	for _, item := range cards {
		if item.Value.Card.Standalone {
			out[item.Value.Tool] = struct{}{}
		}
	}
	return out
}

// ResultPlacementOf returns a ResultPlacement function deciding where each call's result shows:
// "" without a card or renderer, "after" with a renderer and no HasResult hook, else as HasResult decides.
func ResultPlacementOf(cards map[string]TableItem[ToolCardEntry], session string) ResultPlacement {
	return func(call *CallRef) string {
		if call == nil || cards == nil {
			return ""
		}
		item, ok := cards[call.Name]
		if !ok || !item.Value.Card.HasRenderer {
			return ""
		}
		if item.Value.Card.HasResult == nil {
			return "after"
		}
		status := CallStatusPending
		if call.Result != nil {
			status = cardsResultStatus(call.Result)
		}
		return item.Value.Card.HasResult(ToolCallOf(call, nil, nil, status, session))
	}
}

// cardsLiveNested caches the NestedCall created for each unchanged LiveNestedSlot pointer (mirroring WeakMap).
var (
	cardsLiveNestedMu sync.Mutex
	cardsLiveNested   = map[weak.Pointer[LiveNestedSlot]]*NestedCall{}
)

func cardsKeptNested(slot *LiveNestedSlot, session string, turn *InputAuthor) *NestedCall {
	wp := weak.Make(slot)
	cardsLiveNestedMu.Lock()
	if kept, ok := cardsLiveNested[wp]; ok && kept.Session == session && kept.Turn == turn {
		cardsLiveNestedMu.Unlock()
		return kept
	}
	_, existed := cardsLiveNested[wp]
	made := LiveNested(slot, session, turn)
	cardsLiveNested[wp] = made
	cardsLiveNestedMu.Unlock()
	if !existed {
		runtime.AddCleanup(slot, func(key weak.Pointer[LiveNestedSlot]) {
			cardsLiveNestedMu.Lock()
			delete(cardsLiveNested, key)
			cardsLiveNestedMu.Unlock()
		}, wp)
	}
	return made
}

type cardsListedCall struct {
	id         int64
	name       string
	args       string
	status     string
	durationMs *float64
	errMsg     *string
}

func cardsSettledNested(listed cardsListedCall, parent, session string, turn *InputAuthor) *NestedCall {
	status := CallStatus(listed.status)
	if listed.status == "ok" {
		status = CallStatusDone
	}
	return &NestedCall{
		CardCall: CardCall{
			Name:    listed.name,
			Args:    cardsListedArgs(listed.args),
			Status:  status,
			Session: session,
			Turn:    turn,
		},
		ToolCall:   fmt.Sprintf("%s/c%d", parent, listed.id),
		Depth:      1,
		Error:      listed.errMsg,
		DurationMs: listed.durationMs,
	}
}

// cardsListedArgs parses code mode's compact JSON arguments into an object, or falls back to cut text.
func cardsListedArgs(text string) CardArgs {
	var raw any
	if err := json.Unmarshal([]byte(text), &raw); err == nil {
		if obj, ok := raw.(map[string]any); ok && obj != nil {
			return CardArgs{Kind: CardArgsObject, Value: obj}
		}
	}
	return CardArgs{Kind: CardArgsCut, Text: text}
}

func cardsResultStatus(result *EntryRecord) CallStatus {
	diags := cardsDiagnosticsOf(result)
	if len(diags) > 0 {
		switch diags[len(diags)-1].Code {
		case "interrupted":
			return CallStatusInterrupted
		case "aborted", "abandoned":
			return CallStatusCancelled
		}
	}
	if msg := result.First(); msg != nil {
		if isErr, _ := msg["isError"].(bool); isErr {
			return CallStatusError
		}
	}
	return CallStatusDone
}

func cardsDiagnosticsOf(result *EntryRecord) []ToolDiagnostic {
	if result == nil {
		return []ToolDiagnostic{}
	}
	d, ok := result.Data.(map[string]any)
	if !ok {
		return []ToolDiagnostic{}
	}
	switch raw := d["diagnostics"].(type) {
	case []ToolDiagnostic:
		if raw == nil {
			return []ToolDiagnostic{}
		}
		return raw
	case []JSONObject:
		out := make([]ToolDiagnostic, 0, len(raw))
		for _, m := range raw {
			out = append(out, cardsParseDiagnostic(m))
		}
		return out
	case []any:
		out := make([]ToolDiagnostic, 0, len(raw))
		for _, item := range raw {
			switch v := item.(type) {
			case ToolDiagnostic:
				out = append(out, v)
			case map[string]any:
				out = append(out, cardsParseDiagnostic(v))
			}
		}
		return out
	default:
		return []ToolDiagnostic{}
	}
}

func cardsParseDiagnostic(m JSONObject) ToolDiagnostic {
	return ToolDiagnostic{
		Severity: Str(m["severity"]),
		Message:  Str(m["message"]),
		Code:     Str(m["code"]),
	}
}

func cardsContentSlice(msg JSONObject) []JSONObject {
	if msg == nil {
		return nil
	}
	switch c := msg["content"].(type) {
	case []JSONObject:
		return c
	case []any:
		out := make([]JSONObject, 0, len(c))
		for _, raw := range c {
			if m, ok := raw.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	default:
		return nil
	}
}

func cardsParseImage(part JSONObject) ShownImage {
	img := ShownImage{
		Type:     Str(part["type"]),
		MimeType: Str(part["mimeType"]),
	}
	if refMap, ok := part["ref"].(map[string]any); ok {
		img.Ref = CardImageRef{
			Kind:    Str(refMap["kind"]),
			Entry:   int64(Num(refMap["entry"])),
			Message: int(Num(refMap["message"])),
			Item:    int64(Num(refMap["item"])),
			Part:    int(Num(refMap["part"])),
		}
	}
	if IsNumber(part["width"]) {
		w := int(Num(part["width"]))
		img.Width = &w
	}
	if IsNumber(part["height"]) {
		h := int(Num(part["height"]))
		img.Height = &h
	}
	return img
}

func cardsListedCalls(details any) ([]cardsListedCall, bool) {
	m, ok := details.(map[string]any)
	if !ok {
		return nil, false
	}
	rawCalls, exists := m["calls"]
	if !exists || rawCalls == nil {
		return nil, false
	}
	switch list := rawCalls.(type) {
	case []JSONObject:
		out := make([]cardsListedCall, 0, len(list))
		for _, item := range list {
			out = append(out, cardsParseListedCall(item))
		}
		return out, true
	case []any:
		out := make([]cardsListedCall, 0, len(list))
		for _, raw := range list {
			if item, ok := raw.(map[string]any); ok {
				out = append(out, cardsParseListedCall(item))
			}
		}
		return out, true
	default:
		return nil, false
	}
}

func cardsParseListedCall(m JSONObject) cardsListedCall {
	lc := cardsListedCall{
		id:     int64(Num(m["id"])),
		name:   Str(m["name"]),
		args:   Str(m["args"]),
		status: Str(m["status"]),
	}
	if IsNumber(m["durationMs"]) {
		d := Num(m["durationMs"])
		lc.durationMs = &d
	}
	if s, ok := m["error"].(string); ok {
		lc.errMsg = &s
	}
	return lc
}

func cardsUTF16Len(s string) int {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return len(s)
	}
	return len(utf16.Encode([]rune(s)))
}
