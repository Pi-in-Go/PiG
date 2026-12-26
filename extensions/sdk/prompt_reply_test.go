package sdk

import (
	"testing"

	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

// Pi hands every before_agent_start handler one options object, so nothing travels back when a handler leaves it alone. Here the reply names the options only when the handler left them different: an edit whose prompt was already rendered, or one made before a panic, is still an edit.
func TestBeforeAgentStartReplyCarriesOnlyEditedOptions(t *testing.T) {
	edit := func(data map[string]any) {
		data["systemPromptOptions"].(map[string]any)["appendSystemPrompt"] = "EDITED"
	}
	for _, tc := range []struct {
		name    string
		handler func(Context, map[string]any) (any, error)
		edited  bool
	}{
		{"untouched", func(ctx Context, _ map[string]any) (any, error) {
			_, err := ctx.GetSystemPrompt()
			return map[string]any{"systemPrompt": "MINE"}, err
		}, false},
		{"edited and rendered", func(ctx Context, data map[string]any) (any, error) {
			edit(data)
			_, err := ctx.GetSystemPrompt()
			return map[string]any{"systemPrompt": "MINE"}, err
		}, true},
		{"edited and restored", func(_ Context, data map[string]any) (any, error) {
			edit(data)
			delete(data["systemPromptOptions"].(map[string]any), "appendSystemPrompt")
			return map[string]any{"systemPrompt": "MINE"}, nil
		}, false},
		{"section edited, then a panic", func(_ Context, data map[string]any) (any, error) {
			data["systemPromptOptions"].(map[string]any)["sections"].(*SystemPromptSections).Set("mine", "x")
			panic("after the edit")
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ext := New("prompt-reply")
			ext.OnEvent(EventBeforeAgentStart, tc.handler)
			host, reg, done := surfaceHost(t, ext, nil)
			defer surfaceShutdown(t, host, done)
			args := json.RawMessage(`{"prompt":"hi","systemPrompt":"RECEIVED","systemPromptOptions":{"customPrompt":"BASE","sections":{}}}`)
			_, resp := runSurfaceRequest(t, host, "bas-1", &requestMsg{Method: "event", Event: EventBeforeAgentStart, HandlerID: reg.Handlers[0].HandlerID, Args: args}, func(*callMsg) *callResultMsg {
				return &callResultMsg{Result: json.RawMessage(`{"prompt":"RENDERED"}`)}
			})
			var reply map[string]json.RawMessage
			if err := json.Unmarshal(resp.Result, &reply); err != nil {
				t.Fatal(err)
			}
			for _, member := range []string{"_pigPromptOptions", "_pigPromptSections", "_pigPromptSelectedTools"} {
				if _, ok := reply[member]; ok != tc.edited {
					t.Errorf("%s in the reply = %v, want %v: %s", member, ok, tc.edited, resp.Result)
				}
			}
			if _, ok := reply["_pigPromptResult"]; !ok {
				t.Errorf("reply without the handler's result: %s", resp.Result)
			}
		})
	}
}
