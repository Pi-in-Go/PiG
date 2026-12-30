package subprocess

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
	"unsafe"

	"github.com/Pi-in-Go/PiG/agent"
	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/internal/boundarywire"
)

// A streamed assistant message reaches an extension process as one message_update per delta, and each carries the whole partial message twice (message and assistantMessageEvent.partial). Pi hands an in-process handler those objects by reference. Over the wire the host sends the first message_update of a connection whole (a keyframe) and every later one as the operations that turn the payload the extension last received into the new one; the runtime applies them to its copy and hands the handler a fresh full object, so a handler sees the same event it saw before. A streamed message of n deltas then costs O(n) bytes on the wire, not O(n^2).

// appendOpFraming is the text of an append operation around its value, for a path as deep as a tool call's argument.
const appendOpFraming = `{"op":"append","path":["message","content",0,"arguments","content"],"value":""}`

// bigStringBytes is the length from which a string is compared by value and sent as an append: a string shorter than the operation around its append is cheaper to send whole, as the JSON token the encoder wrote.
const bigStringBytes = len(appendOpFraming)

const (
	bigOpen  = "\x00pig-big:"
	bigClose = "\x00"
)

// bigTokenPrefix and bigTokenSuffix frame the JSON token a marked string encodes to.
var (
	bigTokenPrefix  = []byte(`"\u0000pig-big:`)
	bigTokenSuffix  = []byte(`\u0000"`)
	bigPlaceholders [32]string
)

func init() {
	for i := range bigPlaceholders {
		bigPlaceholders[i] = bigOpen + strconv.Itoa(i) + bigClose
	}
}

func bigPlaceholder(index int) string {
	if uint(index) < uint(len(bigPlaceholders)) {
		return bigPlaceholders[index]
	}
	return bigOpen + strconv.Itoa(index) + bigClose
}

type deltaKind uint8

const (
	deltaScalar deltaKind = iota // a number, boolean, null, or a short string, as the JSON token
	deltaBig                     // a long string, by value
	deltaObject
	deltaArray
)

// The sparse JSON and its parsed nodes are immutable. Consecutive updates
// often differ only in the strings referenced by their slots.
type deltaNode struct {
	kind    deltaKind
	dynamic bool // this subtree references the string table
	slot    int
	raw     []byte
	keys    [][]byte
	items   []*deltaNode
}

type deltaValue struct {
	*deltaNode
	table []string
}

func (v deltaValue) child(i int) deltaValue {
	return deltaValue{v.items[i], v.table}
}

type deltaTree struct {
	deltaValue
	encoded []byte
	shape   *extension.MessageUpdateEvent // owned, with variable strings replaced by slots
}

func parseDelta(encoded []byte, table []string, base *deltaTree) (*deltaTree, error) {
	if base != nil && len(table) == len(base.table) && bytes.Equal(encoded, base.encoded) {
		// Same tokens, including every verified placeholder exactly once.
		return &deltaTree{deltaValue: deltaValue{base.deltaNode, table}, encoded: base.encoded}, nil
	}
	parser := deltaParser{data: encoded, table: table, used: make([]bool, len(table))}
	root, err := parser.parse()
	if err != nil {
		return nil, err
	}
	return &deltaTree{deltaValue: deltaValue{root, table}, encoded: encoded}, nil
}

func (next *deltaTree) patch(base *deltaTree) []byte {
	// Start with room for the message, partial and event field operations.
	ops := make([]byte, 1, 3*len(appendOpFraming)+2)
	ops[0] = '['
	var pathBuf [diffPathCap]byte
	ops = diffDelta(ops, pathBuf[:0], base.deltaValue, next.deltaValue)
	return append(ops, ']')
}

var errDeltaUnsupported = errors.New("message_update delta: unsupported payload")

// sparse swaps the long strings of the snapshots it was handed for placeholders, so the event encodes to JSON whose size does not depend on them.
type sparse struct {
	table []string
	ok    bool
	// validated is the previous payload's string table. New strings that
	// pass validation are already recorded in table.
	validated []string
	// strict has a short string checked for UTF-8 as a long one is: a payload whose encoder the keyframe does not share (a tool's partial result) must not write a lone unit differently from it.
	strict bool
}

func (s *sparse) str(value string) string {
	if len(value) < bigStringBytes {
		if strings.Contains(value, bigOpen) || (s.strict && !utf8.ValidString(value)) {
			s.ok = false
		}
		return value
	}
	return s.variable(value)
}

// A delta changes on every update, even when too short to merit an append.
// Keeping it in the table makes the parsed shape independent of its text.
func (s *sparse) variable(value string) string {
	// A string the encoders may write differently from one another (an unmatched UTF-16 unit) is sent whole by a keyframe.
	if !s.validUTF8(value) {
		s.ok = false
		return value
	}
	s.table = append(s.table, value)
	return bigPlaceholder(len(s.table) - 1)
}

// validUTF8 is utf8.ValidString(value) at the cost of the bytes no validated string covers. A streamed text grows in a buffer whose written bytes never change, so the text of a delta begins with the bytes of the previous delta's text: a validated string whose bytes start value's is a prefix of it, valid and ending on a code point boundary, and only the rest needs checking.
func (s *sparse) validUTF8(value string) bool {
	data := unsafe.StringData(value) //nolint:gosec // G103: compares string data addresses for identity; the pointers are never dereferenced
	covered := 0
	for _, table := range [2][]string{s.validated, s.table} {
		for _, known := range table {
			if len(known) > covered && len(known) <= len(value) && unsafe.StringData(known) == data { //nolint:gosec // G103: compares string data addresses for identity; the pointers are never dereferenced
				covered = len(known)
				if covered == len(value) {
					return true
				}
			}
		}
	}
	return utf8.ValidString(value[covered:])
}

// key accepts an object key that encodes as itself: a long key would be compared as a short string.
func (s *sparse) key(key string) {
	if len(key) >= bigStringBytes || strings.Contains(key, bigOpen) {
		s.ok = false
	}
}

func (s *sparse) value(value any) any {
	switch typed := value.(type) {
	case nil, bool, float64, float32, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return value
	case string:
		return s.str(typed)
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, member := range typed {
			s.key(key)
			out[key] = s.value(member)
		}
		return out
	case ai.JsonObject:
		return s.object(typed)
	case json.RawMessage, *ai.Usage:
		// Encoded as they are held: a raw value is not searched for long strings, so it is sent whole when it changes.
		return value
	case extension.WireMembers:
		names, members := typed.WireMembers()
		out := orderedWire{names: names, values: make([]any, len(members))}
		for index, member := range members {
			s.key(names[index])
			out.values[index] = s.value(member)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for index, member := range typed {
			out[index] = s.value(member)
		}
		return out
	default:
		s.ok = false
		return value
	}
}

func (s *sparse) object(object ai.JsonObject) ai.JsonObject {
	if object == nil {
		return nil
	}
	out := make(ai.JsonObject, len(object))
	for key, member := range object {
		s.key(key)
		out[key] = s.value(member)
	}
	return out
}

// Observe owns the slice. Replacing its boxed values leaves the provider's blocks untouched.
func (s *sparse) content(blocks []ai.AssistantContentBlock) {
	for index, block := range blocks {
		blocks[index] = s.block(block)
	}
}

func (s *sparse) block(block ai.AssistantContentBlock) ai.AssistantContentBlock {
	switch typed := block.(type) {
	case ai.TextContent:
		typed.Text = s.str(typed.Text)
		typed.TextSignature = s.str(typed.TextSignature)
		return typed
	case ai.ThinkingContent:
		typed.Thinking = s.str(typed.Thinking)
		typed.ThinkingSignature = s.str(typed.ThinkingSignature)
		return typed
	case ai.ToolCall:
		typed.Arguments = s.object(typed.Arguments)
		typed.ThoughtSignature = s.str(typed.ThoughtSignature)
		return typed
	default:
		s.ok = false
		return block
	}
}

func (s *sparse) aiMessage(message *ai.AssistantMessage) *ai.AssistantMessage {
	owned := message.Observe()
	if owned != nil {
		s.content(owned.Content)
		owned.ErrorMessage = s.str(owned.ErrorMessage)
	}
	return owned
}

// Observe the event's partial and replace the variable strings in both the partial and the event itself.
func (s *sparse) assistantEvent(event any) (any, bool) {
	switch typed := event.(type) {
	case ai.StartEvent:
		typed.Partial = s.aiMessage(typed.Partial)
		return typed, true
	case ai.TextStartEvent:
		typed.Partial = s.aiMessage(typed.Partial)
		return typed, true
	case ai.TextDeltaEvent:
		typed.Partial = s.aiMessage(typed.Partial)
		typed.Delta = s.variable(typed.Delta)
		return typed, true
	case ai.TextEndEvent:
		typed.Partial = s.aiMessage(typed.Partial)
		typed.Content = s.str(typed.Content)
		return typed, true
	case ai.ThinkingStartEvent:
		typed.Partial = s.aiMessage(typed.Partial)
		return typed, true
	case ai.ThinkingDeltaEvent:
		typed.Partial = s.aiMessage(typed.Partial)
		typed.Delta = s.variable(typed.Delta)
		return typed, true
	case ai.ThinkingEndEvent:
		typed.Partial = s.aiMessage(typed.Partial)
		typed.Content = s.str(typed.Content)
		return typed, true
	case ai.ToolCallStartEvent:
		typed.Partial = s.aiMessage(typed.Partial)
		return typed, true
	case ai.ToolCallDeltaEvent:
		typed.Partial = s.aiMessage(typed.Partial)
		typed.Delta = s.variable(typed.Delta)
		return typed, true
	case ai.ToolCallEndEvent:
		typed.Partial = s.aiMessage(typed.Partial)
		typed.ToolCall = s.block(typed.ToolCall).(ai.ToolCall)
		return typed, true
	case ai.DoneEvent:
		typed.Message = s.aiMessage(typed.Message)
		return typed, true
	case ai.ErrorEvent:
		typed.Error = s.aiMessage(typed.Error)
		return typed, true
	default:
		return nil, false
	}
}

// Only retain shapes whose encoding is determined by owned values. In
// particular a tool's argument order, arbitrary diagnostics and deferred
// data must still go through their encoders.
func reusableMessageShape(event *extension.MessageUpdateEvent) bool {
	switch event.AssistantMessageEvent.(type) {
	case ai.TextDeltaEvent, ai.ThinkingDeltaEvent:
	default:
		return false
	}
	m := event.Message.Assistant
	p, _ := comparableEventPartial(event.AssistantMessageEvent)
	if p == nil || m.Deferred != nil || p.Deferred != nil || len(m.Diagnostics) != 0 || len(p.Diagnostics) != 0 ||
		m.FailureResponse != nil || p.FailureResponse != nil {
		return false
	}
	for _, blocks := range [2][]ai.AssistantContentBlock{m.Content, p.Content} {
		for _, block := range blocks {
			switch block.(type) {
			case ai.TextContent, ai.ThinkingContent:
			default:
				return false
			}
		}
	}
	return true
}

func equalPtr[T comparable](a, b *T) bool {
	if a == b {
		return true
	}
	return a != nil && b != nil && *a == *b
}

func equalUsage(a, b ai.Usage) bool {
	if !equalPtr(a.CacheWrite1h, b.CacheWrite1h) ||
		!equalPtr(a.Reasoning, b.Reasoning) ||
		!equalPtr(a.ImageOutput, b.ImageOutput) ||
		!equalPtr(a.Cost.TotalFromProvider, b.Cost.TotalFromProvider) {
		return false
	}
	a.CacheWrite1h, b.CacheWrite1h = nil, nil
	a.Reasoning, b.Reasoning = nil, nil
	a.ImageOutput, b.ImageOutput = nil, nil
	a.Cost.TotalFromProvider, b.Cost.TotalFromProvider = nil, nil
	return a == b
}

func equalUsagePtr(a, b *ai.Usage) bool {
	if a == b {
		return true
	}
	return a != nil && b != nil && equalUsage(*a, *b)
}

func (s *sparse) matchStr(value, want string) bool {
	if len(value) < bigStringBytes {
		return !strings.Contains(value, bigOpen) && value == want
	}
	return s.matchVariable(value, want)
}

func (s *sparse) matchVariable(value, want string) bool {
	if !s.validUTF8(value) {
		return false
	}
	s.table = append(s.table, value)
	return bigPlaceholder(len(s.table)-1) == want
}

func (s *sparse) matchContent(blocks, want []ai.AssistantContentBlock) bool {
	if len(blocks) != len(want) || (blocks == nil) != (want == nil) {
		return false
	}
	for i := range blocks {
		switch b := blocks[i].(type) {
		case ai.TextContent:
			wb, ok := want[i].(ai.TextContent)
			if !ok || !s.matchStr(b.Text, wb.Text) || !s.matchStr(b.TextSignature, wb.TextSignature) {
				return false
			}
		case ai.ThinkingContent:
			wb, ok := want[i].(ai.ThinkingContent)
			if !ok || !s.matchStr(b.Thinking, wb.Thinking) || !s.matchStr(b.ThinkingSignature, wb.ThinkingSignature) {
				return false
			}
			b.Thinking, b.ThinkingSignature = wb.Thinking, wb.ThinkingSignature
			if b != wb {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (s *sparse) matchAIMessage(m, want *ai.AssistantMessage) bool {
	if m == nil || want == nil {
		return m == want
	}
	if m.API != want.API ||
		m.Provider != want.Provider ||
		m.Model != want.Model ||
		m.ResponseModel != want.ResponseModel ||
		m.ResponseID != want.ResponseID ||
		m.ProviderThinkingLevel != want.ProviderThinkingLevel ||
		m.StopReason != want.StopReason ||
		m.RawStopReason != want.RawStopReason ||
		m.Timestamp != want.Timestamp ||
		m.ErrorBeforeTimestamp != want.ErrorBeforeTimestamp ||
		m.ThinkingLevel != want.ThinkingLevel ||
		m.Deferred != nil || m.FailureResponse != nil || len(m.Diagnostics) != 0 ||
		!equalPtr(m.EndTurn, want.EndTurn) ||
		!equalPtr(m.DurationMs, want.DurationMs) ||
		!equalUsage(m.Usage, want.Usage) {
		return false
	}
	if !s.matchContent(m.Content, want.Content) {
		return false
	}
	return s.matchStr(m.ErrorMessage, want.ErrorMessage)
}

func (s *sparse) matchAgentMessage(m, want *agent.AssistantMessage) bool {
	if m == nil || want == nil {
		return m == want
	}
	if m.Role != want.Role ||
		m.Timestamp != want.Timestamp ||
		m.API != want.API ||
		m.Provider != want.Provider ||
		m.ModelID != want.ModelID ||
		m.ResponseModel != want.ResponseModel ||
		m.ResponseID != want.ResponseID ||
		m.ProviderThinkingLevel != want.ProviderThinkingLevel ||
		m.ThinkingLevel != want.ThinkingLevel ||
		m.StopReason != want.StopReason ||
		m.ErrorBeforeTimestamp != want.ErrorBeforeTimestamp ||
		m.RawStopReason != want.RawStopReason ||
		m.Deferred != nil || m.FailureResponse != nil || len(m.Diagnostics) != 0 ||
		!equalPtr(m.EndTurn, want.EndTurn) ||
		!equalPtr(m.DurationMs, want.DurationMs) ||
		!equalUsagePtr(m.Usage, want.Usage) {
		return false
	}
	if !s.matchContent(m.Content, want.Content) {
		return false
	}
	return s.matchStr(m.ErrorMessage, want.ErrorMessage)
}

// matchReusableShape matches event directly against base.shape without cloning
// non-live messages, re-boxing content blocks, or using reflect.DeepEqual.
// Slots are recorded in the exact same traversal order as sparseMessageUpdate.
func matchReusableShape(event extension.MessageUpdateEvent, validated []string, base *deltaTree) (*deltaTree, bool) {
	if base == nil || base.shape == nil || base.shape.Type != event.Type {
		return nil, false
	}
	var partial, wantPartial *ai.AssistantMessage
	var delta, wantDelta string
	switch cur := event.AssistantMessageEvent.(type) {
	case ai.TextDeltaEvent:
		want, ok := base.shape.AssistantMessageEvent.(ai.TextDeltaEvent)
		if !ok || cur.ContentIndex != want.ContentIndex {
			return nil, false
		}
		partial, wantPartial = cur.Partial, want.Partial
		delta, wantDelta = cur.Delta, want.Delta
	case ai.ThinkingDeltaEvent:
		want, ok := base.shape.AssistantMessageEvent.(ai.ThinkingDeltaEvent)
		if !ok || cur.ContentIndex != want.ContentIndex {
			return nil, false
		}
		partial, wantPartial = cur.Partial, want.Partial
		delta, wantDelta = cur.Delta, want.Delta
	default:
		return nil, false
	}
	if partial != nil {
		if cell, _ := partial.Publication(); cell != 0 {
			partial = partial.Observe()
		}
	}
	message := event.Message.Assistant
	if cell, _ := message.Publication(); cell != 0 {
		message = message.Observe()
	}
	s := sparse{ok: true, validated: validated, table: make([]string, 0, len(base.table))}
	if !s.matchAIMessage(partial, wantPartial) ||
		!s.matchVariable(delta, wantDelta) ||
		!s.matchAgentMessage(message, base.shape.Message.Assistant) ||
		len(s.table) != len(base.table) {
		return nil, false
	}
	next := *base
	next.table = s.table
	return &next, true
}

// Observe both messages once. The verified tree and its string table are the frozen payload for both keyframes and patches.
func sparseMessageUpdate(event extension.MessageUpdateEvent, validated []string, base *deltaTree) (*deltaTree, error) {
	if event.Message.Assistant == nil {
		return nil, errDeltaUnsupported
	}
	if matched, ok := matchReusableShape(event, validated, base); ok {
		return matched, nil
	}
	s := sparse{ok: true, validated: validated, table: make([]string, 0, min(len(validated), 8))}
	frozen, ok := s.assistantEvent(event.AssistantMessageEvent)
	if !ok {
		return nil, errDeltaUnsupported
	}
	message := event.Message.Assistant.Observe()
	s.content(message.Content)
	message.ErrorMessage = s.str(message.ErrorMessage)
	// These non-wire conveniences duplicate values already in Content.
	message.Thinking, message.ThinkingSignature = "", ""
	event.Message = agent.AgentMessage{Assistant: message}
	event.AssistantMessageEvent = frozen
	if !s.ok {
		return nil, errDeltaUnsupported
	}
	encoded, err := json.Marshal(event)
	if err != nil {
		return nil, err
	}
	root, err := parseDelta(encoded, s.table, base)
	if err != nil {
		return nil, err
	}
	if reusableMessageShape(&event) {
		// Observe owns the usage records but not the optional billing
		// flags they reference. Detach those before retaining the shape.
		partial, _ := comparableEventPartial(event.AssistantMessageEvent)
		for _, usage := range [2]*ai.Usage{event.Message.Assistant.Usage, &partial.Usage} {
			if usage != nil && usage.Cost.TotalFromProvider != nil {
				usage.Cost.TotalFromProvider = new(*usage.Cost.TotalFromProvider)
			}
		}
		root.shape = new(event)
	}
	return root, nil
}

type deltaParser struct {
	data  []byte
	pos   int
	table []string
	used  []bool
	// nodes, items and keys are slabs the tree's nodes and their member lists are cut from, so a payload of many small nodes costs a few allocations.
	nodes []deltaNode
	items []*deltaNode
	keys  [][]byte
}

// Sizes of the slabs a parse cuts from, and of the member list a node starts with.
const (
	parseNodeSlab  = 32
	parseListSlab  = 64
	parseListStart = 4
)

func (p *deltaParser) newNode(kind deltaKind) *deltaNode {
	if len(p.nodes) == 0 {
		p.nodes = make([]deltaNode, parseNodeSlab)
	}
	node := &p.nodes[0]
	p.nodes = p.nodes[1:]
	node.kind = kind
	return node
}

// itemList returns an empty member list with room for parseListStart members; one that outgrows it moves to an array of its own.
func (p *deltaParser) itemList() []*deltaNode {
	if len(p.items) < parseListStart {
		p.items = make([]*deltaNode, parseListSlab)
	}
	list := p.items[:0:parseListStart]
	p.items = p.items[parseListStart:]
	return list
}

func (p *deltaParser) keyList() [][]byte {
	if len(p.keys) < parseListStart {
		p.keys = make([][]byte, parseListSlab)
	}
	list := p.keys[:0:parseListStart]
	p.keys = p.keys[parseListStart:]
	return list
}

func (p *deltaParser) parse() (*deltaNode, error) {
	node, err := p.value()
	if err != nil {
		return nil, err
	}
	p.space()
	if p.pos != len(p.data) {
		return nil, errDeltaUnsupported
	}
	// Every long string appears once: a placeholder the encoder dropped would leave its text out of the payload.
	for _, used := range p.used {
		if !used {
			return nil, errDeltaUnsupported
		}
	}
	return node, nil
}

func (p *deltaParser) space() {
	for p.pos < len(p.data) {
		switch p.data[p.pos] {
		case ' ', '\n', '\r', '\t':
			p.pos++
		default:
			return
		}
	}
}

func (p *deltaParser) value() (*deltaNode, error) {
	p.space()
	if p.pos >= len(p.data) {
		return nil, errDeltaUnsupported
	}
	switch p.data[p.pos] {
	case '{':
		p.pos++
		node := p.newNode(deltaObject)
		p.space()
		if p.pos < len(p.data) && p.data[p.pos] == '}' {
			p.pos++
			return node, nil
		}
		node.keys, node.items = p.keyList(), p.itemList()
		for {
			p.space()
			key, err := p.token()
			if err != nil || len(key) == 0 || key[0] != '"' {
				return nil, errDeltaUnsupported
			}
			p.space()
			if p.pos >= len(p.data) || p.data[p.pos] != ':' {
				return nil, errDeltaUnsupported
			}
			p.pos++
			member, err := p.value()
			if err != nil {
				return nil, err
			}
			node.keys = append(node.keys, key)
			node.items = append(node.items, member)
			node.dynamic = node.dynamic || member.dynamic
			p.space()
			if p.pos >= len(p.data) {
				return nil, errDeltaUnsupported
			}
			switch p.data[p.pos] {
			case ',':
				p.pos++
			case '}':
				p.pos++
				return node, nil
			default:
				return nil, errDeltaUnsupported
			}
		}
	case '[':
		p.pos++
		node := p.newNode(deltaArray)
		p.space()
		if p.pos < len(p.data) && p.data[p.pos] == ']' {
			p.pos++
			return node, nil
		}
		node.items = p.itemList()
		for {
			member, err := p.value()
			if err != nil {
				return nil, err
			}
			node.items = append(node.items, member)
			node.dynamic = node.dynamic || member.dynamic
			p.space()
			if p.pos >= len(p.data) {
				return nil, errDeltaUnsupported
			}
			switch p.data[p.pos] {
			case ',':
				p.pos++
			case ']':
				p.pos++
				return node, nil
			default:
				return nil, errDeltaUnsupported
			}
		}
	default:
		raw, err := p.token()
		if err != nil {
			return nil, err
		}
		if raw[0] == '"' && bytes.HasPrefix(raw, bigTokenPrefix) {
			index, ok := p.bigIndex(raw)
			if !ok {
				return nil, errDeltaUnsupported
			}
			node := p.newNode(deltaBig)
			node.slot, node.dynamic = index, true
			return node, nil
		}
		if raw[0] == '"' && bytes.Contains(raw, []byte("pig-big")) {
			return nil, errDeltaUnsupported
		}
		node := p.newNode(deltaScalar)
		node.raw = raw
		return node, nil
	}
}

// bigIndex reads the table index a placeholder token names, once.
func (p *deltaParser) bigIndex(raw []byte) (int, bool) {
	if !bytes.HasSuffix(raw, bigTokenSuffix) || len(raw) < len(bigTokenPrefix)+len(bigTokenSuffix)+1 {
		return 0, false
	}
	digits := raw[len(bigTokenPrefix) : len(raw)-len(bigTokenSuffix)]
	index, err := strconv.Atoi(string(digits))
	if err != nil || index < 0 || index >= len(p.table) || p.used[index] {
		return 0, false
	}
	p.used[index] = true
	return index, true
}

// token reads a string or a bare scalar and returns its JSON text.
func (p *deltaParser) token() ([]byte, error) {
	p.space()
	start := p.pos
	if p.pos >= len(p.data) {
		return nil, errDeltaUnsupported
	}
	if p.data[p.pos] == '"' {
		p.pos++
		for p.pos < len(p.data) {
			switch p.data[p.pos] {
			case '\\':
				p.pos += 2
				continue
			case '"':
				p.pos++
				return p.data[start:p.pos], nil
			}
			p.pos++
		}
		return nil, errDeltaUnsupported
	}
	for p.pos < len(p.data) {
		switch p.data[p.pos] {
		case ',', '}', ']', ' ', '\n', '\r', '\t', ':':
			if p.pos == start {
				return nil, errDeltaUnsupported
			}
			return p.data[start:p.pos], nil
		}
		p.pos++
	}
	if p.pos == start {
		return nil, errDeltaUnsupported
	}
	return p.data[start:p.pos], nil
}

// encode writes the JSON the node holds.
func (n deltaValue) encode(out []byte) []byte {
	switch n.kind {
	case deltaScalar:
		return append(out, n.raw...)
	case deltaBig:
		return appendJSONString(out, n.table[n.slot])
	case deltaObject:
		out = append(out, '{')
		for index, key := range n.keys {
			if index > 0 {
				out = append(out, ',')
			}
			out = append(out, key...)
			out = append(out, ':')
			out = n.child(index).encode(out)
		}
		return append(out, '}')
	default:
		out = append(out, '[')
		for index := range n.items {
			if index > 0 {
				out = append(out, ',')
			}
			out = n.child(index).encode(out)
		}
		return append(out, ']')
	}
}

// appendJSONString writes value as a JSON string. A string reaching here is valid UTF-8.
func appendJSONString(out []byte, value string) []byte {
	// Match encoding/json's HTML and JavaScript escaping on the wire.
	if !strings.ContainsAny(value, "<>&\u2028\u2029") {
		quoted, err := jsontext.AppendQuote(out, value)
		if err != nil {
			return appendMarshaledString(out, value)
		}
		return quoted
	}
	return appendMarshaledString(out, value)
}

// appendMarshaledString takes the general encoder, which also accepts invalid UTF-8.
func appendMarshaledString(out []byte, value string) []byte {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return append(out, encoded...)
}

// diffPathCap is the room a diff's path buffer starts with: a payload's paths are a few elements deep.
//
// pig additive (D112): Pi loads extensions in process and has no delta frames; the cap only sizes a host-side path buffer.
const diffPathCap = 128

// diffDelta appends the operations that turn old into new. path is the path of old, in a buffer with room for the paths below it. A path element is a quoted key or an array index.
func diffDelta(ops []byte, path []byte, old, next deltaValue) []byte {
	if old.deltaNode == next.deltaNode && !next.dynamic {
		return ops
	}
	if old.kind != next.kind {
		return appendSetOp(ops, path, next)
	}
	switch next.kind {
	case deltaScalar:
		if bytes.Equal(old.raw, next.raw) {
			return ops
		}
		return appendSetOp(ops, path, next)
	case deltaBig:
		before, after := old.table[old.slot], next.table[next.slot]
		if before == after {
			return ops
		}
		// Every long string passed the UTF-8 check (sparse.str), so an append never splits a code point and the runtime's string, extended by the tail, is the full payload's.
		if len(after) > len(before) && extends(after, before) {
			ops = appendOpPrefix(ops, "append", path)
			return append(appendJSONString(ops, after[len(before):]), '}')
		}
		return appendSetOp(ops, path, next)
	case deltaObject:
		if len(next.keys) < len(old.keys) {
			return appendSetOp(ops, path, next)
		}
		if old.deltaNode != next.deltaNode {
			for index, key := range old.keys {
				if !bytes.Equal(key, next.keys[index]) {
					return appendSetOp(ops, path, next)
				}
			}
		}
		for index := range next.keys {
			if old.deltaNode == next.deltaNode && !next.items[index].dynamic {
				continue
			}
			member := pushMemberPath(path, next.keys[index])
			if index < len(old.keys) {
				ops = diffDelta(ops, member, old.child(index), next.child(index))
			} else {
				ops = appendSetOp(ops, member, next.child(index))
			}
			popMemberPath(path)
		}
		return ops
	default:
		if len(next.items) < len(old.items) {
			return appendSetOp(ops, path, next)
		}
		var digits [20]byte
		for index := range next.items {
			if old.deltaNode == next.deltaNode && !next.items[index].dynamic {
				continue
			}
			member := pushMemberPath(path, strconv.AppendInt(digits[:0], int64(index), 10))
			if index < len(old.items) {
				ops = diffDelta(ops, member, old.child(index), next.child(index))
			} else {
				ops = appendSetOp(ops, member, next.child(index))
			}
			popMemberPath(path)
		}
		return ops
	}
}

// extends reports whether next begins with old. A streamed text that grew in place shares old's bytes, which no string's owner changes, so the comparison costs nothing; any other string is compared.
func extends(next, old string) bool {
	if unsafe.StringData(next) == unsafe.StringData(old) { //nolint:gosec // G103: compares string data addresses for identity; the pointers are never dereferenced
		return true
	}
	return strings.HasPrefix(next, old)
}

// pushMemberPath returns the path of the member element of the value at path, a JSON array of its elements, in path's own array when it has room. The caller pops the member once it is done with it (popMemberPath), before it pushes the next sibling, and never keeps path or the member beyond that: diffDelta copies a path into the operation it writes.
func pushMemberPath(path []byte, element []byte) []byte {
	if len(path) == 0 {
		path = append(path, '[')
	} else {
		path = append(path[:len(path)-1], ',')
	}
	path = append(path, element...)
	return append(path, ']')
}

// popMemberPath restores the closing bracket pushMemberPath of a member overwrote in path's array.
func popMemberPath(path []byte) {
	if len(path) > 0 {
		path[len(path)-1] = ']'
	}
}

func appendSetOp(ops []byte, path []byte, value deltaValue) []byte {
	return append(value.encode(appendOpPrefix(ops, "set", path)), '}')
}

func appendOp(ops []byte, name string, path []byte, value []byte) []byte {
	ops = append(appendOpPrefix(ops, name, path), value...)
	return append(ops, '}')
}

func appendOpPrefix(ops []byte, name string, path []byte) []byte {
	// A child-session diff starts empty; a stream patch starts with '['.
	if len(ops) > 1 {
		ops = append(ops, ',')
	}
	ops = append(ops, `{"op":"`...)
	ops = append(ops, name...)
	ops = append(ops, `","path":`...)
	if len(path) == 0 {
		ops = append(ops, "[]"...)
	} else {
		ops = append(ops, path...)
	}
	return append(ops, `,"value":`...)
}

// messageUpdateStream is the payload an extension connection last received for message_update, which the next delta applies to. One mutex orders the frames of the connection: a patch is computed against the state the previous frame left and queued before the next one is computed.
type messageUpdateStream struct {
	mu   sync.Mutex
	conn *Conn
	seq  uint64
	base *deltaTree
	// validated holds the long strings of the last payload prepared, all valid UTF-8; the next payload's texts extend them.
	validated []string
}

// prepared is a message_update payload ready to queue.
type preparedMessageUpdate struct {
	args   json.RawMessage
	stream *EventStream
	next   *deltaTree
	seq    uint64
}

// prepare is prepareShared for a stream that shares no payload with other extensions.
func (m *messageUpdateStream) prepare(conn *Conn, event extension.MessageUpdateEvent) (prepared preparedMessageUpdate, ok bool, err error) {
	return m.prepareShared(nil, conn, event)
}

// prepareShared encodes the event for conn as a keyframe or a patch, reusing what share holds for the same event at the same publication. The caller holds the stream's mutex until the frame is queued and then calls sent. A false ok means the event is sent whole and outside the stream.
func (m *messageUpdateStream) prepareShared(share *messageUpdateShare, conn *Conn, event extension.MessageUpdateEvent) (prepared preparedMessageUpdate, ok bool, err error) {
	base := m.base
	if m.conn != conn {
		base = nil
	}
	frame, err := share.frame(event, m.validated, base)
	if err != nil || frame.next == nil {
		return preparedMessageUpdate{}, false, err
	}
	m.validated = frame.next.table
	seq := m.seq + 1
	if base == nil {
		return preparedMessageUpdate{args: frame.args, stream: &EventStream{Seq: seq}, next: frame.next, seq: seq}, true, nil
	}
	return preparedMessageUpdate{stream: &EventStream{Seq: seq, Base: m.seq, Ops: frame.ops}, next: frame.next, seq: seq}, true, nil
}

// messageUpdateShare is the message_update payload a host prepared last. The host hands every extension subscribed to message_update the same event. While neither of its messages has published since (ai.AssistantMessage.Publication), the frozen event, its sparse payload and its keyframe are the same for each extension, and so is the patch against the same base, so they are prepared once per publication rather than once per extension. An event whose messages are not live views, or that holds a mutable value (toolcall_end's tool call), is prepared for each extension.
type messageUpdateShare struct {
	mu      sync.Mutex
	key     messageUpdateKey
	payload *messageUpdatePayload
	// prepared counts the payloads prepared.
	prepared uint64
}

// messageUpdateKey is an event and the publications its two messages observed.
type messageUpdateKey struct {
	kind        string
	message     *agent.AssistantMessage
	event       any
	messageCell uintptr
	messageSeq  uint64
	partialCell uintptr
	partialSeq  uint64
}

// messageUpdateKeyOf returns the key of event at this call. ok is false when the event's frozen payload is not a function of its key: a message that is not a live view, or an event the key cannot compare.
func messageUpdateKeyOf(event extension.MessageUpdateEvent) (messageUpdateKey, bool) {
	partial, ok := comparableEventPartial(event.AssistantMessageEvent)
	if !ok || event.Message.Assistant == nil {
		return messageUpdateKey{}, false
	}
	key := messageUpdateKey{kind: event.Type, message: event.Message.Assistant, event: event.AssistantMessageEvent}
	key.messageCell, key.messageSeq = event.Message.Assistant.Publication()
	key.partialCell, key.partialSeq = partial.Publication()
	return key, key.messageCell != 0 && key.partialCell != 0
}

// comparableEventPartial returns the message of an assistant event whose other fields are immutable values that == compares.
func comparableEventPartial(event any) (*ai.AssistantMessage, bool) {
	switch typed := event.(type) {
	case ai.StartEvent:
		return typed.Partial, true
	case ai.TextStartEvent:
		return typed.Partial, true
	case ai.TextDeltaEvent:
		return typed.Partial, true
	case ai.TextEndEvent:
		return typed.Partial, true
	case ai.ThinkingStartEvent:
		return typed.Partial, true
	case ai.ThinkingDeltaEvent:
		return typed.Partial, true
	case ai.ThinkingEndEvent:
		return typed.Partial, true
	case ai.ToolCallStartEvent:
		return typed.Partial, true
	case ai.ToolCallDeltaEvent:
		return typed.Partial, true
	case ai.DoneEvent:
		return typed.Message, true
	case ai.ErrorEvent:
		return typed.Error, true
	default:
		return nil, false
	}
}

// messageUpdatePayload is an event frozen and encoded for the delta, with the frames made from it so far.
type messageUpdatePayload struct {
	next      *deltaTree // nil for an event sent whole, outside the stream
	args      json.RawMessage
	patchBase *deltaTree
	patch     []byte
}

// messageUpdateFrame is the keyframe (args) or the patch (ops) of a payload for one extension.
type messageUpdateFrame struct {
	args json.RawMessage
	ops  []byte
	next *deltaTree
}

// prepareMessageUpdatePayload freezes and encodes event. validated holds long strings already known to be valid UTF-8.
func prepareMessageUpdatePayload(event extension.MessageUpdateEvent, validated []string, base *deltaTree) (*messageUpdatePayload, error) {
	next, err := sparseMessageUpdate(event, validated, base)
	if err != nil {
		if !errors.Is(err, errDeltaUnsupported) {
			return nil, err
		}
		// The payload cannot be a delta: send it whole, outside the stream, and keep the runtime's copy.
		return &messageUpdatePayload{}, nil
	}
	return &messageUpdatePayload{next: next}, nil
}

// frame returns the keyframe of event when base is nil and otherwise the patch from base. A nil share prepares the payload for this call alone. An empty frame means to send the event whole, outside the stream.
func (share *messageUpdateShare) frame(event extension.MessageUpdateEvent, validated []string, base *deltaTree) (messageUpdateFrame, error) {
	if share == nil {
		next, err := sparseMessageUpdate(event, validated, base)
		if err != nil {
			if !errors.Is(err, errDeltaUnsupported) {
				return messageUpdateFrame{}, err
			}
			return messageUpdateFrame{}, nil
		}
		payload := messageUpdatePayload{next: next}
		return payload.frame(base), nil
	}
	share.mu.Lock()
	defer share.mu.Unlock()
	key, shareable := messageUpdateKeyOf(event)
	payload := share.payload
	if !shareable || payload == nil || share.key != key {
		var err error
		if payload, err = prepareMessageUpdatePayload(event, validated, base); err != nil {
			return messageUpdateFrame{}, err
		}
		share.prepared++
		share.key, share.payload = messageUpdateKey{}, nil
		// A publication while the messages were observed leaves a snapshot of no single state: it is not shared.
		if after, _ := messageUpdateKeyOf(event); shareable && after == key {
			share.key, share.payload = key, payload
		}
	}
	return payload.frame(base), nil
}

func (payload *messageUpdatePayload) frame(base *deltaTree) messageUpdateFrame {
	next := payload.next
	if next == nil {
		return messageUpdateFrame{}
	}
	frame := messageUpdateFrame{next: next}
	if base == nil {
		if payload.args == nil {
			payload.args = next.encoded
			if len(next.table) != 0 {
				payload.args = next.encode(make([]byte, 0, len(next.encoded)))
			}
		}
		frame.args = payload.args
		return frame
	}
	if payload.patch == nil || payload.patchBase != base {
		payload.patchBase, payload.patch = base, payload.next.patch(base)
	}
	frame.ops = payload.patch
	return frame
}

// sent records the outcome of queueing the frame. A frame that may not have reached the runtime leaves no baseline, so the next one is a keyframe.
func (m *messageUpdateStream) sent(conn *Conn, prepared preparedMessageUpdate, err error) {
	if err != nil {
		m.conn, m.base, m.seq = nil, nil, prepared.seq
		return
	}
	m.conn, m.base, m.seq = conn, prepared.next, prepared.seq
}

// streamedMessageUpdate returns the event when it travels as a delta: an assistant message_update with no boundary wire.
func streamedMessageUpdate(name string, event any, boundary *boundarywire.Cache) *extension.MessageUpdateEvent {
	if name != "message_update" || boundary != nil {
		return nil
	}
	switch typed := event.(type) {
	case extension.MessageUpdateEvent:
		return &typed
	case *extension.MessageUpdateEvent:
		if typed != nil {
			return typed
		}
	}
	return nil
}

// initOrder populates order to fill request with the keyframe or patch for update, sharing the payload through share with the host's other extensions, without heap-allocating closures or an EventStream.
func (m *messageUpdateStream) initOrder(order *sendOrder, share *messageUpdateShare, conn *Conn, update extension.MessageUpdateEvent, request *RequestPayload, original any, boundary *boundarywire.Cache) {
	*order = sendOrder{
		msgStream:   m,
		msgShare:    share,
		msgConn:     conn,
		msgUpdate:   update,
		msgRequest:  request,
		msgOriginal: original,
		msgBoundary: boundary,
	}
}

func (o *sendOrder) prepareMessageUpdate() error {
	m := o.msgStream
	base := m.base
	if m.conn != o.msgConn {
		base = nil
	}
	frame, err := o.msgShare.frame(o.msgUpdate, m.validated, base)
	if err != nil {
		return fmt.Errorf("marshal event args: %w", err)
	}
	if frame.next == nil {
		o.msgPrepared = preparedMessageUpdate{}
		o.msgRequest.Stream = nil
		o.msgRequest.Args, err = json.Marshal(boundaryEventWire(wireEventPayload(o.msgOriginal), o.msgBoundary))
		if err != nil {
			return fmt.Errorf("marshal event args: %w", err)
		}
		return nil
	}
	m.validated = frame.next.table
	seq := m.seq + 1
	if base == nil {
		o.msgEventStream = EventStream{Seq: seq}
		o.msgPrepared = preparedMessageUpdate{args: frame.args, stream: &o.msgEventStream, next: frame.next, seq: seq}
		o.msgRequest.Args, o.msgRequest.Stream = frame.args, &o.msgEventStream
		return nil
	}
	o.msgEventStream = EventStream{Seq: seq, Base: m.seq, Ops: frame.ops}
	o.msgPrepared = preparedMessageUpdate{stream: &o.msgEventStream, next: frame.next, seq: seq}
	o.msgRequest.Args, o.msgRequest.Stream = nil, &o.msgEventStream
	return nil
}

func (o *sendOrder) sentMessageUpdate(err error) {
	if o.msgPrepared.stream != nil {
		o.msgStream.sent(o.msgConn, o.msgPrepared, err)
	}
}

// invalidate forgets the extension's copy, so the next payload is a keyframe.
func (m *messageUpdateStream) invalidate() {
	m.mu.Lock()
	m.conn, m.base = nil, nil
	m.mu.Unlock()
}
