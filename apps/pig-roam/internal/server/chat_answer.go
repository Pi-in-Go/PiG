// SPDX-License-Identifier: MIT

package server

import (
	"cmp"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/fleet"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

// turnAnswer gathers what a run streams into the answer that is saved when it ends.
type turnAnswer struct {
	harness fleet.Harness
	failed  func(raw string)

	mu             sync.Mutex
	text, thinking strings.Builder
	err            string
	stopped        bool
	tools          []*runtime.DurableToolCallView
	last, spent    *ai.Usage
	parts          []*answerPart
	ended          bool // the next text is a stretch of its own
}

// answerPart is one stretch of an answer, in the order it happened.
type answerPart struct {
	kind string
	text strings.Builder
	tool int
}

func newTurnAnswer(h fleet.Harness, failed func(raw string)) *turnAnswer {
	return &turnAnswer{harness: h, failed: failed}
}

func (a *turnAnswer) tool(id string) *runtime.DurableToolCallView {
	for _, tc := range a.tools {
		if tc.ID == id {
			return tc
		}
	}
	return nil
}

// write adds text to the stretch being written, or begins one.
func (a *turnAnswer) write(kind, text string) {
	if text == "" {
		return
	}
	if a.ended || len(a.parts) == 0 || a.parts[len(a.parts)-1].kind != kind {
		a.parts = append(a.parts, &answerPart{kind: kind})
	}
	a.ended = false
	a.parts[len(a.parts)-1].text.WriteString(text)
}

// order returns the stretches when they did not happen in the one order a turn without them is shown in.
func (a *turnAnswer) order() []runtime.DurableAnswerPart {
	var out []runtime.DurableAnswerPart
	rank := map[string]int{"thinking": 0, "tool": 1, "text": 2, "failed": 3}
	mixed, at := false, -1
	for _, part := range a.parts {
		text := strings.TrimSpace(part.text.String())
		if text == "" && (part.kind == "text" || part.kind == "thinking") {
			continue
		}
		saved := runtime.DurableAnswerPart{Kind: part.kind, Text: text}
		if part.kind == "tool" {
			saved.Tool = &part.tool
		}
		out = append(out, saved)
		now := rank[part.kind]
		mixed = mixed || now < at || now == at && part.kind != "tool" || part.kind == "failed"
		at = now
	}
	if !mixed {
		return nil
	}
	return out
}

func (a *turnAnswer) addTool(id, name string) *runtime.DurableToolCallView {
	tc := &runtime.DurableToolCallView{ID: cmp.Or(id, fmt.Sprintf("tool-%d", len(a.tools)+1)), Name: name}
	a.parts = append(a.parts, &answerPart{kind: "tool", tool: len(a.tools)})
	a.tools = append(a.tools, tc)
	return tc
}

// take adds one event and returns it as pages get it.
func (a *turnAnswer) take(ev harness.StreamEvent) harness.StreamEvent {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch ev.Type {
	case "text_delta":
		a.text.WriteString(ev.Text)
		a.write("text", ev.Text)
	case "thinking_delta":
		a.thinking.WriteString(ev.Text)
		a.write("thinking", ev.Text)
	case "tool_start":
		a.startTool(ev)
	case "tool_end":
		a.endTool(ev)
	case "message_end":
		a.ended = true
		a.measure(ev)
	case "retry":
		if ev.Retry != nil {
			failed := &answerPart{kind: "failed"}
			failed.text.WriteString(ev.Retry.Message)
			a.parts = append(a.parts, failed)
		}
	case "error":
		raw := cmp.Or(ev.Error, ev.Text)
		if raw == "" {
			break
		}
		a.err = raw
		notice := providers.RewriteAuthProviderError(cmp.Or(a.harness.Name, a.harness.ID), raw)
		if notice.Category != providers.AuthErrorUnknown {
			a.err = notice.Message + " " + notice.Action
			if ev.Error != "" {
				ev.Error = a.err
			} else {
				ev.Text = a.err
			}
		}
		a.failed(raw)
	case "done":
		if ev.Error == "cancelled" {
			a.stopped = true
		}
	}
	return ev
}

func (a *turnAnswer) startTool(ev harness.StreamEvent) {
	id := strings.TrimSpace(ev.ToolID)
	tc := a.tool(id)
	if id == "" || tc == nil {
		tc = a.addTool(id, ev.ToolName)
		tc.Status = "running"
	}
	tc.Name = cmp.Or(ev.ToolName, tc.Name)
	tc.Args = cmp.Or(ev.Args, tc.Args)
	tc.StartedAt = cmp.Or(tc.StartedAt, ev.StartedAt)
}

func (a *turnAnswer) endTool(ev harness.StreamEvent) {
	id := strings.TrimSpace(ev.ToolID)
	if id == "" && len(a.tools) > 0 {
		id = a.tools[len(a.tools)-1].ID
	}
	tc := a.tool(id)
	if tc == nil {
		tc = a.addTool(id, ev.ToolName)
	}
	tc.Name = cmp.Or(tc.Name, ev.ToolName)
	tc.Result = cmp.Or(ev.Result, tc.Result)
	tc.Details = ev.Details
	tc.Status = "ok"
	if ev.IsError || ev.Error != "" {
		tc.Status = "err"
	}
	tc.EndedAt = cmp.Or(ev.EndedAt, tc.EndedAt)
	if ev.DurationMs != nil {
		took := *ev.DurationMs
		tc.DurationMs = &took
	}
	if tc.DurationMs != nil {
		return
	}
	began, err1 := time.Parse(time.RFC3339Nano, tc.StartedAt)
	ended, err2 := time.Parse(time.RFC3339Nano, tc.EndedAt)
	if err1 == nil && err2 == nil {
		took := max(0, ended.Sub(began).Milliseconds())
		tc.DurationMs = &took
	}
}

func (a *turnAnswer) measure(ev harness.StreamEvent) {
	t := ev.Tokens
	if t == nil {
		return
	}
	usage := ai.Usage{Input: t.Input, Output: t.Output, CacheRead: t.CacheRead, CacheWrite: t.CacheWrite}
	usage.TotalTokens = t.Input + t.Output + t.CacheRead + t.CacheWrite
	if c := t.Cost; c != nil {
		usage.Cost = ai.UsageCost{Input: c.Input, Output: c.Output, CacheRead: c.CacheRead, CacheWrite: c.CacheWrite, Total: c.Total}
	}
	if ev.Cost != nil {
		usage.Cost.Total = *ev.Cost
	}
	if a.last != nil {
		if a.spent == nil {
			first := *a.last
			a.spent = &first
		}
		a.spent.Input += usage.Input
		a.spent.Output += usage.Output
		a.spent.CacheRead += usage.CacheRead
		a.spent.CacheWrite += usage.CacheWrite
		a.spent.TotalTokens += usage.TotalTokens
		a.spent.Cost.Input += usage.Cost.Input
		a.spent.Cost.Output += usage.Cost.Output
		a.spent.Cost.CacheRead += usage.Cost.CacheRead
		a.spent.Cost.CacheWrite += usage.Cost.CacheWrite
		a.spent.Cost.Total += usage.Cost.Total
	}
	a.last = &usage
}

// turn returns the answer to save, and whether there is one.
func (a *turnAnswer) turn() (runtime.DurableAssistantTurn, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	turn := runtime.DurableAssistantTurn{
		Text:     strings.TrimSpace(a.text.String()),
		Thinking: strings.TrimSpace(a.thinking.String()),
		Parts:    a.order(),
		Error:    a.err,
		Stopped:  a.stopped,
		Harness:  a.harness.ID,
		Usage:    a.last,
		Spent:    a.spent,
	}
	for _, tc := range a.tools {
		if tc.Status == "running" {
			// The run ended, or its result was too large to read: nothing says the tool succeeded.
			tc.Status = "err"
			tc.Result = cmp.Or(tc.Result, "No result was received.")
		}
		turn.Tools = append(turn.Tools, *tc)
	}
	return turn, turn.Text != "" || turn.Thinking != "" || len(turn.Tools) > 0 || len(turn.Parts) > 0 || turn.Error != "" || turn.Stopped
}
