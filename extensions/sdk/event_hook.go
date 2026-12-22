package sdk

import "github.com/Pi-in-Go/PiG/extensions/sdk/json"

// eventHook is one handler's view of an event whose reply carries what the handler left of it: before_agent_start, tool_call, turn_end and agent_before_settle. An ordinary request and a member of a packed segment both answer through it.
type eventHook struct {
	event   string
	args    json.RawMessage
	data    map[string]any
	prompt  *SystemPrompt
	call    *toolCallInput
	objects eventObjects
	// entries is the fingerprint of a boundary's entries as the handler received them.
	entries uint64
}

// hookEvent tells whether a packed segment runs the handlers of event through an eventHook. The host sends no segment of agent_before_settle.
func hookEvent(event string) bool {
	return event == EventBeforeAgentStart || event == "tool_call" || event == "turn_end"
}

// openHook prepares data, the handler's own copy of args, for one handler, or returns nil for an event without a hook. The calls that render a before_agent_start prompt belong to ctx's request.
func openHook(ctx *Context, event string, args json.RawMessage, data map[string]any) (*eventHook, error) {
	h := &eventHook{event: event, args: args, data: data}
	switch event {
	case EventBeforeAgentStart:
		options, err := preparePromptOptions(args, data)
		if err != nil {
			return nil, err
		}
		if h.prompt, err = newSystemPrompt(*ctx, options, data["systemPrompt"]); err != nil {
			return nil, err
		}
		ctx.systemPrompt = h.prompt
		data["systemPrompt"] = h.prompt
	case "tool_call":
		var source struct {
			Input json.RawMessage `json:"input"`
		}
		_ = unmarshalFrameMember(args, &source)
		h.call = newToolCallInput(data, source.Input)
	case "turn_end":
		// A turn_end handler also edits the turn's messages in place; the reply names each at its position (event_edits_reply.go).
		h.objects, _ = captureEventObjects(event, data)
		h.entries = valueFingerprint(data["entries"])
	case "agent_before_settle":
		h.entries = valueFingerprint(data["entries"])
	default:
		return nil, nil
	}
	return h, nil
}

// reply is the answer for the handler's result, also beside its error, and whether the handler left the event different from the one it received.
func (h *eventHook) reply(result any, err error) (reply any, edited bool) {
	switch h.event {
	case EventBeforeAgentStart:
		return h.prompt.reply(result)
	case "tool_call":
		// Pi's handler edits event.input in place and the runner reads it back (runner.ts emitToolCall). The host cannot share the map, so the reply carries the input the handler left when it differs from the one it received, with the handler result and error.
		out := map[string]any{"_pigToolCallResult": result}
		if input, ok := h.call.edit(); ok {
			out["_pigToolCallInput"], edited = input, true
		}
		if input, ok := h.call.assigned(); ok {
			out["_pigToolCallEventInput"], edited = input, true
		}
		return out, edited
	}
	// pig additive (D19): return boundary mutations separately from the handler result and error.
	if err != nil {
		result = nil
	}
	var edits []any
	if h.event == "turn_end" {
		edits = h.objects.edits(h.event, h.args)
	}
	edited = edits != nil || valueFingerprint(h.data["entries"]) != h.entries
	return boundaryReply(h.data, result, edits), edited
}
