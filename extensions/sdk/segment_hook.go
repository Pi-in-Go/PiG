package sdk

import (
	"bytes"
	"maps"
	"slices"

	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

// invokeHook runs one handler of a hook event. A handler that returned nothing, edited nothing and did not fail leaves no trace. The reply of any other one joins the replies before it, and the segment goes on when the next handler can receive what it left (foldHook).
func (s *eventSegment) invokeHook(ctx Context, handler EventFunc, data map[string]any, order *json.ObjectOrder) (bool, error) {
	hook, err := openHook(&ctx, s.event, s.args, data)
	if err != nil {
		return false, err
	}
	prior, folded := s.reply.Result.(map[string]json.RawMessage)
	if folded && hook.prompt != nil {
		// The host rendered the event's prompt for the options before the earlier handlers' edits.
		hook.prompt.key = nil
	}
	ctx.ext.passStart(ctx.requestID, "event", ctx.place)
	result, err := callSegmentHandler(handler, ctx, s.event, data)
	value, edited := hook.reply(result, err)
	if result == nil && !edited && err == nil {
		return true, nil
	}
	raw, encodeErr := encodeResult(handedBack(s.event, value, order))
	if encodeErr != nil {
		return false, encodeErr
	}
	s.encoded = len(raw)
	var reply map[string]json.RawMessage
	if encodeErr := json.Unmarshal(raw, &reply); encodeErr != nil {
		return false, encodeErr
	}
	more := err == nil && s.foldHook(hook, reply)
	s.reply.Result = mergeHookReplies(prior, reply)
	return more, err
}

// foldHook carries what a hook's handler left of the event to the next handler of the segment, as Pi's one event object does (runner.ts emitToolCall, emitBeforeAgentStart, emitBoundary), and reports whether it could. A returned value ends the segment: the runner reads each handler's own. So does every trace a turn_end handler leaves, because the host projects a new context from its entries and applies its message edits.
func (s *eventSegment) foldHook(hook *eventHook, reply map[string]json.RawMessage) bool {
	switch s.event {
	case "tool_call":
		input, ok := reply["_pigToolCallInput"]
		if _, assigned := reply["_pigToolCallEventInput"]; assigned || !ok || !jsonNull(reply["_pigToolCallResult"]) {
			return false
		}
		return s.replaceArg("input", input)
	case EventBeforeAgentStart:
		if !jsonNull(reply["_pigPromptResult"]) || !hook.prompt.foldable() {
			return false
		}
		var source struct {
			Options json.RawMessage `json:"systemPromptOptions"`
		}
		_ = unmarshalFrameMember(s.args, &source)
		options, err := marshalInSourceOrder(hook.prompt.options, source.Options)
		return err == nil && s.replaceArg("systemPromptOptions", options)
	}
	return false
}

// mergeHookReplies is the reply that stands for every handler so far, as if one had made all the edits.
func mergeHookReplies(prior, reply map[string]json.RawMessage) map[string]json.RawMessage {
	if prior == nil {
		return reply
	}
	merged := maps.Clone(prior)
	maps.Copy(merged, reply)
	return merged
}

func jsonNull(raw json.RawMessage) bool { return len(raw) == 0 || string(raw) == "null" }

// replaceArg makes value the member name of the event the next handlers receive.
func (s *eventSegment) replaceArg(name string, value json.RawMessage) bool {
	var members map[string]json.RawMessage
	if json.Unmarshal(s.args, &members) != nil || members == nil {
		return false
	}
	names := objectKeyOrder(s.args)
	if _, ok := members[name]; !ok {
		names = append(names, name)
	}
	members[name] = value
	args := bytes.NewBufferString("{")
	for i, member := range names {
		if i > 0 {
			args.WriteByte(',')
		}
		key, _ := json.MarshalJS(member)
		args.Write(key)
		args.WriteByte(':')
		args.Write(members[member])
	}
	args.WriteByte('}')
	master, order, err := unmarshalFrameObject(args.Bytes())
	if err != nil {
		return false
	}
	s.args, s.payload.master, s.payload.order = args.Bytes(), master, order
	return true
}

// foldedOptions are the options an edit of which the host stores as it stands, with the kind of value it stores. An edit of any other option, or to another kind of value, goes to the host before the next handler runs: the host checks it and names the handler that made it.
var foldedOptions = map[string]func(any) bool{
	"customPrompt":       isJSONString,
	"forceSystemPrompt":  isJSONString,
	"appendSystemPrompt": isJSONString,
	"selectedTools":      isStringList,
	"toolSnippets":       isMapOf(isJSONString),
	"toolGuidelines":     isMapOf(isStringList),
	"promptGuidelines":   isStringList,
}

func isJSONString(value any) bool {
	_, ok := value.(string)
	return ok
}

func isStringList(value any) bool {
	list, ok := value.([]any)
	return ok && !slices.ContainsFunc(list, func(item any) bool { return !isJSONString(item) })
}

func isMapOf(check func(any) bool) func(any) bool {
	return func(value any) bool {
		members, ok := value.(map[string]any)
		for _, member := range members {
			ok = ok && check(member)
		}
		return ok
	}
}

// foldable reports whether every option the handler left different is one that foldedOptions names.
func (p *SystemPrompt) foldable() bool {
	left, err := json.Marshal(p.options)
	if err != nil {
		return false
	}
	var received, options map[string]json.RawMessage
	if json.Unmarshal(p.received, &received) != nil || json.Unmarshal(left, &options) != nil {
		return false
	}
	for name := range received {
		if _, ok := options[name]; !ok {
			return false
		}
	}
	for name, raw := range options {
		if bytes.Equal(raw, received[name]) {
			continue
		}
		var value any
		check := foldedOptions[name]
		if check == nil || json.Unmarshal(raw, &value) != nil || !check(value) {
			return false
		}
	}
	return true
}
