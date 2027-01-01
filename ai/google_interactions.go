// SPDX-License-Identifier: MIT

package ai

// Ports packages/ai/src/api/google-interactions.ts.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"
	"time"
)

const googleInteractionsSkipThoughtSignature = "skip_thought_signature_validator"

// GoogleInteractionsOptions configures a Google Interactions API stream request.
//
// Ports packages/ai/src/api/google-interactions.ts (GoogleInteractionsOptions).
type GoogleInteractionsOptions struct {
	StreamOptions
	// ToolChoice selects "auto", "none", or "any" for generation_config.tool_choice.
	ToolChoice string `json:"toolChoice,omitempty"`
	// ThinkingLevel is sent as generation_config.thinking_level; empty means the model default.
	ThinkingLevel ResolvedGoogleThinkingLevel `json:"thinkingLevel,omitempty"`
}

// ToStreamOptions converts GoogleInteractionsOptions into StreamOptions for Provider.Stream / StreamGoogleInteractions.
func (o GoogleInteractionsOptions) ToStreamOptions() StreamOptions {
	opts := o.StreamOptions
	if o.ToolChoice != "" {
		opts.ToolChoice = o.ToolChoice
	}
	if o.ThinkingLevel != "" {
		opts.GoogleThinking = &GoogleThinkingOptions{Enabled: true, Level: GoogleThinkingLevel(o.ThinkingLevel)}
	}
	return opts
}

// GoogleInteractionsConfig configures the Google Interactions API provider.
type GoogleInteractionsConfig struct {
	Model         string
	ProviderID    string
	BaseURL       string
	ExtraHeaders  map[string]string
	ModelMetadata *Model
}

type googleInteractionsProvider struct {
	cfg    GoogleInteractionsConfig
	client *http.Client
}

// NewGoogleInteractionsProvider creates a Provider backed by the Google Interactions API.
func NewGoogleInteractionsProvider(cfg GoogleInteractionsConfig) Provider {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://generativelanguage.googleapis.com/v1beta"
	}
	if cfg.ProviderID == "" {
		cfg.ProviderID = string(KnownProviderGoogleAIUltra)
	}
	return &googleInteractionsProvider{cfg: cfg, client: streamingHTTPClient()}
}

func (p *googleInteractionsProvider) ID() string { return p.cfg.ProviderID }
func (p *googleInteractionsProvider) Close() error {
	return nil
}

// googleInteractionsResponseError is an HTTP failure that RetryProviderRequest may retry,
// deciding by status and headers. Final failures are returned as plain errors.
type googleInteractionsResponseError struct {
	status  int
	headers http.Header
	message string
}

func (e *googleInteractionsResponseError) Error() string                { return e.message }
func (e *googleInteractionsResponseError) ProviderStatus() *int         { return &e.status }
func (e *googleInteractionsResponseError) ProviderHeaders() http.Header { return e.headers }

type googleInteractionsGenerationConfig struct {
	ThinkingLevel     ResolvedGoogleThinkingLevel `json:"thinking_level,omitempty"`
	ThinkingSummaries string                      `json:"thinking_summaries,omitempty"`
	MaxOutputTokens   int                         `json:"max_output_tokens,omitempty"`
	ToolChoice        string                      `json:"tool_choice,omitempty"`
}

type googleInteractionsTool struct {
	Type        string `json:"type"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Parameters  any    `json:"parameters,omitempty"`
}

type googleInteractionsRequest struct {
	Model             string                              `json:"model"`
	Store             bool                                `json:"store"`
	Stream            bool                                `json:"stream"`
	SystemInstruction string                              `json:"system_instruction,omitempty"`
	Tools             []googleInteractionsTool            `json:"tools,omitempty"` //portlint:allow emptydrop Google Interactions omits tools when empty
	GenerationConfig  *googleInteractionsGenerationConfig `json:"generation_config,omitempty"`
	Input             []map[string]any                    `json:"input"`
}

type googleInteractionsSSEEvent struct {
	EventType   string                   `json:"event_type"`
	Index       int                      `json:"index"`
	Step        *googleInteractionsStep  `json:"step,omitempty"`
	Delta       *googleInteractionsDelta `json:"delta,omitempty"`
	Interaction *struct {
		ID     string                   `json:"id"`
		Status string                   `json:"status"`
		Usage  *googleInteractionsUsage `json:"usage,omitempty"`
	} `json:"interaction,omitempty"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type googleInteractionsStep struct {
	Type      string `json:"type"`
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	Signature string `json:"signature,omitempty"`
}

type googleInteractionsDelta struct {
	Type      string `json:"type"`
	Text      string `json:"text,omitempty"`
	Signature string `json:"signature,omitempty"`
	Arguments string `json:"arguments,omitempty"`
	Content   *struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content,omitempty"`
}

type googleInteractionsUsage struct {
	TotalTokens        int `json:"total_tokens"`
	TotalInputTokens   int `json:"total_input_tokens"`
	TotalCachedTokens  int `json:"total_cached_tokens"`
	TotalOutputTokens  int `json:"total_output_tokens"`
	TotalThoughtTokens int `json:"total_thought_tokens"`
}

// StreamGoogleInteractions streams a Google Interactions request.
func StreamGoogleInteractions(ctx context.Context, model *Model, transcript TranscriptContext, options StreamOptions) (*AssistantMessageEventStream, error) {
	if model == nil {
		return nil, fmt.Errorf("model is nil")
	}
	provider := NewGoogleInteractionsProvider(GoogleInteractionsConfig{
		Model:         model.ID,
		ProviderID:    model.ProviderMeta.ProviderID,
		BaseURL:       model.ProviderMeta.BaseURL,
		ExtraHeaders:  model.ProviderMeta.Headers,
		ModelMetadata: model,
	})
	options.ModelCost = model.CostRates()
	return provider.Stream(ctx, transcript, options)
}

// StreamSimpleGoogleInteractions streams a Google Interactions request with simple reasoning options.
func StreamSimpleGoogleInteractions(ctx context.Context, model *Model, transcript TranscriptContext, options StreamOptions) (*AssistantMessageEventStream, error) {
	if model == nil {
		return nil, fmt.Errorf("model is nil")
	}
	base := BuildBaseOptions(model, transcript, options, "")
	base.ToolChoice = options.ToolChoice
	base.GoogleThinking = nil
	giOpts := GoogleInteractionsOptions{StreamOptions: base}
	if tc, ok := options.ToolChoice.(string); ok {
		giOpts.ToolChoice = tc
	}
	requested := ModelThinkingLevel(options.Thinking)
	if requested == "" {
		requested = ThinkingOff
	}
	level := ClampThinkingLevel(model, requested)
	if level != ThinkingOff {
		resolved, err := resolveGoogleThinkingLevel(model, level)
		if err != nil {
			return nil, err
		}
		giOpts.ThinkingLevel = resolved
	}
	return StreamGoogleInteractions(ctx, model, transcript, giOpts.ToStreamOptions())
}

func (p *googleInteractionsProvider) Stream(ctx context.Context, transcript TranscriptContext, opts StreamOptions) (*AssistantMessageEventStream, error) {
	model := p.cfg.ModelMetadata
	if model == nil {
		model = &Model{
			ID: p.cfg.Model,
			ProviderMeta: ProviderMetadata{
				API:        APIGoogleInteractions,
				ProviderID: p.cfg.ProviderID,
				BaseURL:    p.cfg.BaseURL,
				Headers:    p.cfg.ExtraHeaders,
			},
		}
	}
	eventStream := NewAssistantMessageEventStream()
	output := AssistantMessage{
		Content:    []AssistantContentBlock{},
		API:        model.ProviderMeta.API,
		Provider:   model.ProviderMeta.ProviderID,
		Model:      model.ID,
		StopReason: StopReasonPending,
		//portlint:allow clock upstream google-interactions.ts stamps output.timestamp with Date.now()
		Timestamp: time.Now().UnixMilli(),
	}

	go func() {
		defer eventStream.End()
		err := p.runStream(ctx, model, transcript, opts, &output, eventStream)
		if err != nil {
			if ctx.Err() != nil {
				output.StopReason = StopReasonAborted
			} else {
				output.StopReason = StopReasonError
			}
			output.ErrorMessage = FormatProviderError(NormalizeProviderError(err))
			_ = eventStream.Push(ErrorEvent{
				Reason: output.StopReason,
				Error:  &output,
			})
			return
		}
		_ = eventStream.Push(DoneEvent{
			Reason:  output.StopReason,
			Message: &output,
		})
	}()

	return eventStream, nil
}

func (p *googleInteractionsProvider) runStream(
	ctx context.Context,
	model *Model,
	transcript TranscriptContext,
	opts StreamOptions,
	output *AssistantMessage,
	eventStream *AssistantMessageEventStream,
) error {
	hasAuthorization := false
	for name, value := range opts.Headers {
		if strings.EqualFold(name, "authorization") && value != nil {
			hasAuthorization = true
			break
		}
	}
	if !hasAuthorization {
		return fmt.Errorf("No credentials for provider: %s", model.ProviderMeta.ProviderID)
	}

	endpoint := strings.TrimRight(model.ProviderMeta.BaseURL, "/") + "/interactions:createPerUserQuota"
	reqPayload, err := buildGoogleInteractionsRequest(model, transcript, opts)
	if err != nil {
		return err
	}
	var payload any = reqPayload
	if opts.OnPayload != nil {
		nextPayload, payloadErr := opts.OnPayload(payload, model)
		if payloadErr != nil {
			return payloadErr
		}
		if nextPayload != nil {
			payload = nextPayload
		}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	client := p.client
	if opts.Fetch != nil {
		client = opts.Fetch
	}

	mergedHeaders := providerHeadersToRecord(
		ProviderHeadersFromStrings(GetIdentityHeaders(ClientIdentityTarget{
			Provider: model.ProviderMeta.ProviderID,
			BaseURL:  model.ProviderMeta.BaseURL,
		}, opts.Identity)),
		ProviderHeaders{
			"accept":       new("text/event-stream"),
			"content-type": new("application/json"),
		},
		opts.Headers,
	)

	type responseHandle struct {
		resp   *http.Response
		cancel context.CancelCauseFunc
	}

	handle, err := RetryProviderRequest(ctx, func() (responseHandle, error) {
		reqCtx, cancelReq := context.WithCancelCause(ctx)
		var timer *time.Timer
		if opts.TimeoutMs != nil && *opts.TimeoutMs > 0 {
			ms := *opts.TimeoutMs
			timer = time.AfterFunc(time.Duration(ms)*time.Millisecond, func() {
				cancelReq(fmt.Errorf("Google response headers timed out after %dms", ms))
			})
		}

		req, reqErr := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(encoded))
		if reqErr != nil {
			if timer != nil {
				timer.Stop()
			}
			cancelReq(nil)
			return responseHandle{}, reqErr
		}
		for k, v := range mergedHeaders {
			req.Header.Set(k, v)
		}

		resp, doErr := client.Do(req)
		if timer != nil {
			timer.Stop()
		}
		if doErr != nil {
			cause := context.Cause(reqCtx)
			cancelReq(nil)
			if cause != nil && ctx.Err() == nil {
				return responseHandle{}, cause
			}
			return responseHandle{}, doErr
		}
		if opts.OnResponse != nil {
			if cbErr := opts.OnResponse(ctx, ProviderResponse{Status: resp.StatusCode, Headers: headersToRecord(resp.Header)}, model); cbErr != nil {
				_ = resp.Body.Close()
				cancelReq(nil)
				return responseHandle{}, cbErr
			}
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			rawBody, _ := io.ReadAll(bodyReadGuard{body: resp.Body})
			_ = resp.Body.Close()
			cancelReq(nil)
			classified := ClassifyGoogleInteractionsError(GoogleInteractionsErrorInput{
				Status:  resp.StatusCode,
				Headers: resp.Header,
				Body:    string(rawBody),
				ModelID: model.ID,
			})
			if classified.Final {
				return responseHandle{}, errors.New(classified.Message)
			}
			return responseHandle{}, &googleInteractionsResponseError{
				status:  resp.StatusCode,
				headers: resp.Header,
				message: classified.Message,
			}
		}
		return responseHandle{resp: resp, cancel: cancelReq}, nil
	}, ProviderRetryOptions{
		MaxRetries:      opts.MaxRetries,
		MaxRetryDelayMs: opts.MaxRetryDelayMs,
	})
	if err != nil {
		return err
	}
	defer func() {
		_ = handle.resp.Body.Close()
		handle.cancel(nil)
	}()

	if handle.resp.Body == nil {
		return fmt.Errorf("%s response has no body", model.ProviderMeta.ProviderID)
	}

	_ = eventStream.Push(StartEvent{Partial: output})
	converter := newGoogleInteractionsStepConverter(model, output, func(ev AssistantMessageEvent) {
		_ = eventStream.Push(ev)
	})

	sse := NewSseDecoder()
	buf := make([]byte, 32*1024)
	for {
		n, readErr := readBody(handle.resp.Body, buf)
		var events []ServerSentEvent
		if n > 0 {
			events = sse.Push(buf[:n])
		}
		for _, frame := range events {
			if err := handleGoogleInteractionsFrame(ctx, frame.Data, model, opts, converter); err != nil {
				return err
			}
			if converter.hasStatus {
				goto doneReading
			}
		}
		if errors.Is(readErr, io.EOF) {
			for _, frame := range sse.End() {
				if err := handleGoogleInteractionsFrame(ctx, frame.Data, model, opts, converter); err != nil {
					return err
				}
				if converter.hasStatus {
					goto doneReading
				}
			}
			break
		}
		if readErr != nil {
			return readErr
		}
	}

doneReading:
	if ctx.Err() != nil {
		return errors.New("Request was aborted")
	}
	if !converter.hasStatus {
		return errors.New("Google stream ended before interaction.completed")
	}
	output.RawStopReason = converter.status
	reason := mapGoogleInteractionsStatus(converter.status)
	if reason == StopReasonError {
		return fmt.Errorf("Interaction ended with status %s", converter.status)
	}
	output.StopReason = reason
	return nil
}

func handleGoogleInteractionsFrame(
	ctx context.Context,
	data string,
	model *Model,
	opts StreamOptions,
	converter *googleInteractionsStepConverter,
) error {
	if data == "" || data == "[DONE]" {
		return nil
	}
	var ev googleInteractionsSSEEvent
	if err := json.Unmarshal([]byte(data), &ev); err != nil {
		return err
	}
	if opts.OnProviderStreamEvent != nil && (opts.ProviderStreamEventWanted == nil || opts.ProviderStreamEventWanted()) {
		if err := opts.OnProviderStreamEvent(ctx, json.RawMessage(data), model); err != nil {
			return err
		}
	}
	return converter.handle(ev)
}

func buildGoogleInteractionsRequest(model *Model, transcript TranscriptContext, opts StreamOptions) (googleInteractionsRequest, error) {
	normalized := CollapseSystemMessages(transcript)
	msgs := normalized.Messages()
	sysMsg := GetInitialSystemMessage(msgs)
	systemInstruction := ""
	if sysMsg != nil {
		systemInstruction = GetSystemMessageText(*sysMsg)
	}
	tools := GetCurrentTools(msgs)

	var genCfg *googleInteractionsGenerationConfig
	ensureGenCfg := func() *googleInteractionsGenerationConfig {
		if genCfg == nil {
			genCfg = &googleInteractionsGenerationConfig{}
		}
		return genCfg
	}
	if opts.GoogleThinking != nil && opts.GoogleThinking.Level != "" {
		cfg := ensureGenCfg()
		cfg.ThinkingLevel = ResolvedGoogleThinkingLevel(opts.GoogleThinking.Level)
		cfg.ThinkingSummaries = "auto"
	}
	if opts.MaxTokens > 0 {
		ensureGenCfg().MaxOutputTokens = opts.MaxTokens
	}
	if len(tools) > 0 {
		if choice, ok := toolChoiceName(opts.ToolChoice); ok && choice != "" {
			ensureGenCfg().ToolChoice = choice
		}
	}

	req := googleInteractionsRequest{
		Model:            model.ID,
		Store:            false,
		Stream:           true,
		GenerationConfig: genCfg,
		Input:            convertGoogleInteractionsMessages(model, normalized),
	}
	if systemInstruction != "" {
		req.SystemInstruction = SanitizeSurrogates(systemInstruction)
	}
	if len(tools) > 0 {
		req.Tools = make([]googleInteractionsTool, 0, len(tools))
		for _, tool := range tools {
			params, err := GetJSONSchemaToolParameters(tool, new(false))
			if err != nil {
				return googleInteractionsRequest{}, err
			}
			req.Tools = append(req.Tools, googleInteractionsTool{
				Type:        "function",
				Name:        tool.Name,
				Description: tool.Description,
				Parameters:  params,
			})
		}
	}
	return req, nil
}

func convertGoogleInteractionsMessages(model *Model, transcript TranscriptContext) []map[string]any {
	messages := TransformMessages(withoutInitialSystemMessage(transcript.Messages()), model, nil)
	steps := make([]map[string]any, 0, len(messages))

	for _, message := range messages {
		switch m := message.(type) {
		case UserMessage:
			var content []map[string]any
			switch c := m.Content.(type) {
			case UserText:
				content = []map[string]any{{"type": "text", "text": SanitizeSurrogates(string(c))}}
			case UserContentBlocks:
				content = make([]map[string]any, 0, len(c))
				for _, block := range c {
					if converted := convertGoogleInteractionsUserBlock(block); converted != nil {
						content = append(content, converted)
					}
				}
			}
			if len(content) > 0 {
				steps = append(steps, map[string]any{"type": "user_input", "content": content})
			}
		case AssistantMessage:
			signed := false
			for _, block := range m.Content {
				switch b := block.(type) {
				case ThinkingContent:
					if b.ThinkingSignature != "" {
						signed = true
					}
					step := map[string]any{"type": "thought"}
					if b.ThinkingSignature != "" {
						step["signature"] = b.ThinkingSignature
					}
					if strings.TrimSpace(b.Thinking) != "" {
						step["summary"] = []map[string]any{{"type": "text", "text": SanitizeSurrogates(b.Thinking)}}
					}
					steps = append(steps, step)
				case TextContent:
					if b.Text == "" {
						continue
					}
					textObj := map[string]any{"type": "text", "text": SanitizeSurrogates(b.Text)}
					if len(steps) > 0 && steps[len(steps)-1]["type"] == "model_output" {
						prevContent, _ := steps[len(steps)-1]["content"].([]map[string]any)
						steps[len(steps)-1]["content"] = append(prevContent, textObj)
					} else {
						steps = append(steps, map[string]any{"type": "model_output", "content": []map[string]any{textObj}})
					}
				case ToolCall:
					if !signed {
						steps = append(steps, map[string]any{"type": "thought", "signature": googleInteractionsSkipThoughtSignature})
						signed = true
					}
					args := maps.Clone(b.Arguments)
					if args == nil {
						args = map[string]any{}
					}
					steps = append(steps, map[string]any{
						"type":      "function_call",
						"id":        b.ID,
						"name":      b.Name,
						"arguments": args,
					})
				}
			}
		case ToolResultMessage:
			var images []map[string]any
			var texts []string
			for _, block := range m.Content {
				switch b := block.(type) {
				case TextContent:
					texts = append(texts, b.Text)
				case ImageContent:
					images = append(images, map[string]any{"type": "image", "mime_type": b.MimeType, "data": b.Data})
				}
			}
			joined := strings.Join(texts, "\n")
			step := map[string]any{
				"type":    "function_result",
				"call_id": m.ToolCallID,
				"name":    m.ToolName,
			}
			if len(images) > 0 {
				var resultBlocks []map[string]any
				if joined != "" {
					resultBlocks = append(resultBlocks, map[string]any{"type": "text", "text": SanitizeSurrogates(joined)})
				}
				resultBlocks = append(resultBlocks, images...)
				step["result"] = resultBlocks
			} else {
				step["result"] = SanitizeSurrogates(joined)
			}
			if m.IsError {
				step["is_error"] = true
			}
			steps = append(steps, step)
		}
	}
	return steps
}

func convertGoogleInteractionsUserBlock(block UserContentBlock) map[string]any {
	switch b := block.(type) {
	case TextContent:
		return map[string]any{"type": "text", "text": SanitizeSurrogates(b.Text)}
	case ImageContent:
		return map[string]any{"type": "image", "mime_type": b.MimeType, "data": b.Data}
	default:
		return nil
	}
}

type googleInteractionsStepConverter struct {
	model         *Model
	output        *AssistantMessage
	emit          func(AssistantMessageEvent)
	blocks        map[int]int
	toolArguments map[int]*ToolCallArgumentsStream
	hasStatus     bool
	status        string
}

func newGoogleInteractionsStepConverter(model *Model, output *AssistantMessage, emit func(AssistantMessageEvent)) *googleInteractionsStepConverter {
	return &googleInteractionsStepConverter{
		model:         model,
		output:        output,
		emit:          emit,
		blocks:        map[int]int{},
		toolArguments: map[int]*ToolCallArgumentsStream{},
	}
}

func (c *googleInteractionsStepConverter) handle(ev googleInteractionsSSEEvent) error {
	switch ev.EventType {
	case "step.start":
		if ev.Step != nil {
			c.start(ev.Index, *ev.Step)
		}
	case "step.delta":
		if ev.Delta != nil {
			c.delta(ev.Index, *ev.Delta)
		}
	case "step.stop":
		c.stop(ev.Index)
	case "interaction.completed":
		if ev.Interaction != nil {
			if c.output.ResponseID == "" {
				c.output.ResponseID = ev.Interaction.ID
			}
			if ev.Interaction.Usage != nil {
				c.setUsage(*ev.Interaction.Usage)
			}
			c.status = ev.Interaction.Status
			c.hasStatus = true
		}
	case "error":
		msg := "Google stream error"
		if ev.Error != nil && ev.Error.Message != "" {
			msg = ev.Error.Message
		}
		return errors.New(msg)
	}
	return nil
}

func (c *googleInteractionsStepConverter) start(index int, step googleInteractionsStep) {
	switch step.Type {
	case "thought":
		c.output.Content = append(c.output.Content, ThinkingContent{Thinking: "", ThinkingSignature: step.Signature})
		ci := len(c.output.Content) - 1
		c.blocks[index] = ci
		c.emit(ThinkingStartEvent{ContentIndex: ci, Partial: c.output})
	case "model_output":
		c.output.Content = append(c.output.Content, TextContent{Text: ""})
		ci := len(c.output.Content) - 1
		c.blocks[index] = ci
		c.emit(TextStartEvent{ContentIndex: ci, Partial: c.output})
	case "function_call":
		c.output.Content = append(c.output.Content, ToolCall{ID: step.ID, Name: step.Name, Arguments: map[string]any{}})
		ci := len(c.output.Content) - 1
		c.blocks[index] = ci
		c.toolArguments[index] = &ToolCallArgumentsStream{}
		c.emit(ToolCallStartEvent{ContentIndex: ci, Partial: c.output})
	}
}

func (c *googleInteractionsStepConverter) delta(index int, delta googleInteractionsDelta) {
	ci, ok := c.blocks[index]
	if !ok {
		return
	}
	switch delta.Type {
	case "text":
		if block, ok := c.output.Content[ci].(TextContent); ok {
			block.Text += delta.Text
			c.output.Content[ci] = block
			c.emit(TextDeltaEvent{ContentIndex: ci, Delta: delta.Text, Partial: c.output})
		}
	case "thought_summary":
		if block, ok := c.output.Content[ci].(ThinkingContent); ok {
			text := ""
			if delta.Content != nil && delta.Content.Type == "text" {
				text = delta.Content.Text
			}
			if text == "" {
				return
			}
			block.Thinking += text
			c.output.Content[ci] = block
			c.emit(ThinkingDeltaEvent{ContentIndex: ci, Delta: text, Partial: c.output})
		}
	case "thought_signature":
		if block, ok := c.output.Content[ci].(ThinkingContent); ok {
			block.ThinkingSignature += delta.Signature
			c.output.Content[ci] = block
		}
	case "arguments_delta":
		if block, ok := c.output.Content[ci].(ToolCall); ok {
			args := c.toolArguments[index]
			if args == nil || delta.Arguments == "" {
				return
			}
			block.Arguments, block.argumentOrder = args.Append(delta.Arguments)
			c.output.Content[ci] = block
			c.emit(ToolCallDeltaEvent{ContentIndex: ci, Delta: delta.Arguments, Partial: c.output})
		}
	}
}

func (c *googleInteractionsStepConverter) stop(index int) {
	ci, ok := c.blocks[index]
	if !ok {
		return
	}
	delete(c.blocks, index)
	switch block := c.output.Content[ci].(type) {
	case TextContent:
		c.emit(TextEndEvent{ContentIndex: ci, Content: block.Text, Partial: c.output})
	case ThinkingContent:
		c.emit(ThinkingEndEvent{ContentIndex: ci, Content: block.Thinking, Partial: c.output})
	case ToolCall:
		args := c.toolArguments[index]
		delete(c.toolArguments, index)
		raw := ""
		if args != nil {
			raw = args.Text()
		}
		parsed := ParseToolCallArguments(raw)
		block.Arguments = parsed.Arguments
		block.argumentOrder = parsed.argumentOrder
		block.nonObjectArguments = parsed.nonObjectArguments
		block.ArgumentsError = parsed.ArgumentsError
		c.output.Content[ci] = block
		c.emit(ToolCallEndEvent{ContentIndex: ci, ToolCall: block, Partial: c.output})
	}
}

func (c *googleInteractionsStepConverter) setUsage(usage googleInteractionsUsage) {
	cached := usage.TotalCachedTokens
	thought := usage.TotalThoughtTokens
	c.output.Usage = Usage{
		Input:       usage.TotalInputTokens - cached,
		Output:      usage.TotalOutputTokens + thought,
		CacheRead:   cached,
		CacheWrite:  0,
		Reasoning:   new(thought),
		TotalTokens: usage.TotalTokens,
	}
	CalculateCost(c.model, &c.output.Usage)
}

func mapGoogleInteractionsStatus(status string) StopReason {
	switch status {
	case "completed":
		return StopReasonStop
	case "requires_action":
		return StopReasonToolUse
	case "incomplete":
		return StopReasonLength
	default:
		return StopReasonError
	}
}
