package ai

// Ports packages/ai/test/anthropic-claude-code-tool-names.test.ts (Pi 4377bdf8c / #13015).

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func claudeCodeToolNamesTestModel() *Model {
	return &Model{
		ID:          "claude-haiku-4-5",
		DisplayName: "Test Claude",
		ProviderMeta: ProviderMetadata{
			API:        APIAnthropicMessages,
			ProviderID: "anthropic",
			BaseURL:    "https://anthropic.example",
			Reasoning:  false,
		},
		Capabilities: ModelCapabilities{
			ContextWindow:   200000,
			MaxOutputTokens: 100,
		},
	}
}

// A transcript where the model already called `read` once, so the request carries the tool and a past call.
func claudeCodeToolNamesTranscript() TranscriptContext {
	return NormalizeContext(Context{
		Tools: []ToolSchema{{
			Name:        "read",
			Description: "Read a file",
			Parameters: map[string]any{
				"type":       "object",
				"properties": map[string]any{"path": map[string]any{"type": "string"}},
				"required":   []string{"path"},
			},
		}},
		Messages: []Message{
			UserMessage{Content: UserText("Read a.txt"), Timestamp: 1},
			AssistantMessage{
				Content: []AssistantContentBlock{
					ToolCall{ID: "toolu_1", Name: "read", Arguments: JsonObject{"path": "a.txt"}},
				},
				API:        APIAnthropicMessages,
				Provider:   "anthropic",
				Model:      "claude-haiku-4-5",
				StopReason: StopReasonToolUse,
				Timestamp:  2,
			},
			ToolResultMessage{
				ToolCallID: "toolu_1",
				ToolName:   "read",
				Content:    []ToolResultMessageContent{TextContent{Text: "hello"}},
				IsError:    false,
				Timestamp:  3,
			},
		},
	})
}

func claudeCodeToolNamesSuccessResponse() *http.Response {
	sse := strings.Join([]string{
		`event: message_start`,
		`data: {"type":"message_start","message":{"id":"msg_test","model":"claude-haiku-4-5","usage":{"input_tokens":10,"output_tokens":0}}}`,
		``,
		`event: message_delta`,
		`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
		``,
		`event: message_stop`,
		`data: {"type":"message_stop"}`,
		``,
		``,
	}, "\n")
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(sse)),
	}
}

type capturedAnthropicRequest struct {
	Tools []struct {
		Name string `json:"name"`
	} `json:"tools"`
	System []struct {
		Text string `json:"text"`
	} `json:"system"`
	Messages []struct {
		Content json.RawMessage `json:"content"`
	} `json:"messages"`
}

func oauthRequestCapture() (*[]capturedAnthropicRequest, StreamOptions) {
	var payloads []capturedAnthropicRequest
	retries := 0
	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			var decoded capturedAnthropicRequest
			if err := json.NewDecoder(req.Body).Decode(&decoded); err != nil {
				return nil, err
			}
			payloads = append(payloads, decoded)
			return claudeCodeToolNamesSuccessResponse(), nil
		}),
	}
	return &payloads, StreamOptions{
		APIKey:     "sk-ant-oat-test",
		Fetch:      client,
		MaxRetries: &retries,
	}
}

func sentToolNames(payload capturedAnthropicRequest) (tools, calls []string) {
	for _, tool := range payload.Tools {
		tools = append(tools, tool.Name)
	}
	for _, msg := range payload.Messages {
		var blocks []struct {
			Type string `json:"type"`
			Name string `json:"name"`
		}
		if json.Unmarshal(msg.Content, &blocks) != nil {
			continue
		}
		for _, block := range blocks {
			if block.Type == "tool_use" {
				calls = append(calls, block.Name)
			}
		}
	}
	return tools, calls
}

func TestAnthropicClaudeCodeToolNames(t *testing.T) {
	model := claudeCodeToolNamesTestModel()

	t.Run("sends tools under Claude Code's names by default", func(t *testing.T) {
		payloads, opts := oauthRequestCapture()
		stream, err := AnthropicProvider().StreamSimple(context.Background(), model, claudeCodeToolNamesTranscript(), opts)
		if err != nil {
			t.Fatalf("StreamSimple: %v", err)
		}
		if res := stream.Result(); res.StopReason != StopReasonStop {
			t.Fatalf("result = %#v", res)
		}
		tools, calls := sentToolNames((*payloads)[0])
		if !slices.Equal(tools, []string{"Read"}) || !slices.Equal(calls, []string{"Read"}) {
			t.Fatalf("got tools=%v calls=%v, want [Read] [Read]", tools, calls)
		}
	})

	t.Run("sends tools under their own names from a provider set not to rename them", func(t *testing.T) {
		payloads, opts := oauthRequestCapture()
		stream, err := AnthropicProvider(AnthropicMessagesSettings{ClaudeCodeToolNames: new(false)}).StreamSimple(context.Background(), model, claudeCodeToolNamesTranscript(), opts)
		if err != nil {
			t.Fatalf("StreamSimple: %v", err)
		}
		if res := stream.Result(); res.StopReason != StopReasonStop {
			t.Fatalf("result = %#v", res)
		}
		tools, calls := sentToolNames((*payloads)[0])
		if !slices.Equal(tools, []string{"read"}) || !slices.Equal(calls, []string{"read"}) {
			t.Fatalf("got tools=%v calls=%v, want [read] [read]", tools, calls)
		}
	})

	t.Run("sends tools under their own names when one request asks for it", func(t *testing.T) {
		payloads, opts := oauthRequestCapture()
		opts.ClaudeCodeToolNames = new(false)
		stream, err := StreamSimple(context.Background(), model, claudeCodeToolNamesTranscript(), opts)
		if err != nil {
			t.Fatalf("StreamSimple: %v", err)
		}
		if res := stream.Result(); res.StopReason != StopReasonStop {
			t.Fatalf("result = %#v", res)
		}
		tools, calls := sentToolNames((*payloads)[0])
		if !slices.Equal(tools, []string{"read"}) || !slices.Equal(calls, []string{"read"}) {
			t.Fatalf("got tools=%v calls=%v, want [read] [read]", tools, calls)
		}
	})

	t.Run("keeps the Claude Code identity in the system prompt when tools keep their names", func(t *testing.T) {
		payloads, opts := oauthRequestCapture()
		opts.ClaudeCodeToolNames = new(false)
		stream, err := StreamSimple(context.Background(), model, claudeCodeToolNamesTranscript(), opts)
		if err != nil {
			t.Fatalf("StreamSimple: %v", err)
		}
		if res := stream.Result(); res.StopReason != StopReasonStop {
			t.Fatalf("result = %#v", res)
		}
		if len((*payloads)[0].System) != 1 || (*payloads)[0].System[0].Text != "You are Claude Code, Anthropic's official CLI for Claude." {
			t.Fatalf("system = %+v, want Claude Code identity", (*payloads)[0].System)
		}
	})

	t.Run("request option wins over provider setting", func(t *testing.T) {
		payloads, opts := oauthRequestCapture()
		opts.ClaudeCodeToolNames = new(true)
		stream, err := AnthropicProvider(AnthropicMessagesSettings{ClaudeCodeToolNames: new(false)}).StreamSimple(context.Background(), model, claudeCodeToolNamesTranscript(), opts)
		if err != nil {
			t.Fatalf("StreamSimple: %v", err)
		}
		if res := stream.Result(); res.StopReason != StopReasonStop {
			t.Fatalf("result = %#v", res)
		}
		tools, calls := sentToolNames((*payloads)[0])
		if !slices.Equal(tools, []string{"Read"}) || !slices.Equal(calls, []string{"Read"}) {
			t.Fatalf("got tools=%v calls=%v, want [Read] [Read]", tools, calls)
		}
	})
}
