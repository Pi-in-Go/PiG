package subagents

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// Upstream apps/p4/plugins/subagents/outcome.ts: what a message to a subagent
// came to, from its settled submission, read in a commit.

// OutcomeState classifies how a message to a subagent ended.
type OutcomeState string

const (
	OutcomeAnswered OutcomeState = "answered"
	OutcomeFailed   OutcomeState = "failed"
	OutcomeStopped  OutcomeState = "stopped"
)

// Outcome describes how a subagent run settled.
type Outcome struct {
	State    OutcomeState      `json:"state"`
	Text     string            `json:"text"`
	Reply    durable.JsonValue `json:"reply,omitempty"`
	HasReply bool              `json:"-"`
}

// MarshalJSON omits reply unless HasReply is true, matching JS `{ state, text, ...(reply === undefined ? {} : { reply }) }`.
func (o Outcome) MarshalJSON() ([]byte, error) {
	if o.HasReply {
		return json.Marshal(struct {
			State OutcomeState      `json:"state"`
			Text  string            `json:"text"`
			Reply durable.JsonValue `json:"reply"`
		}{
			State: o.State,
			Text:  o.Text,
			Reply: o.Reply,
		})
	}
	return json.Marshal(struct {
		State OutcomeState `json:"state"`
		Text  string       `json:"text"`
	}{
		State: o.State,
		Text:  o.Text,
	})
}

// UnmarshalJSON decodes Outcome and preserves HasReply when the "reply" key was present.
func (o *Outcome) UnmarshalJSON(raw []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	var base struct {
		State OutcomeState      `json:"state"`
		Text  string            `json:"text"`
		Reply durable.JsonValue `json:"reply"`
	}
	if err := json.Unmarshal(raw, &base); err != nil {
		return err
	}
	o.State = base.State
	o.Text = base.Text
	if replyRaw, ok := fields["reply"]; ok && len(replyRaw) > 0 {
		val, err := durable.ToJsonValue(base.Reply)
		if err != nil {
			return err
		}
		o.Reply = val
		o.HasReply = true
	} else {
		o.Reply = nil
		o.HasReply = false
	}
	return nil
}

const (
	// NoClosing is reported when a run answered with no words.
	NoClosing = "It left no closing message."

	// StoppedText is reported when a person's Stop ended the run.
	StoppedText = "The user stopped this subagent."
)

// OutcomeOf determines what settled (an input to conversation) came to, read in tx.
func OutcomeOf(tx durable.Tx, conversation durable.ConversationId, settled durable.SettledSubmissionRecord) (Outcome, error) {
	if settled.Type != durable.SubmissionTypeInput {
		return Outcome{}, fmt.Errorf("subagents: a %s settled where an input was submitted", settled.Type)
	}
	if settled.Status == durable.SubmissionDone {
		if settled.Answer == nil {
			return Outcome{State: OutcomeAnswered, Text: NoClosing}, nil
		}
		return AnsweredAt(tx, conversation, *settled.Answer)
	}
	reason := ""
	if settled.Reason != nil {
		reason = *settled.Reason
	}
	var detail *string
	if reason == "no_model" {
		failure, err := runFailureOf(tx, conversation, settled)
		if err != nil {
			return Outcome{}, err
		}
		if failure != nil {
			detail = failure.Detail
		}
	} else if settled.Detail != nil {
		if s, ok := settled.Detail.(string); ok {
			detail = &s
		} else {
			b, err := json.Marshal(settled.Detail)
			if err != nil {
				return Outcome{}, err
			}
			s := string(b)
			detail = &s
		}
	}
	return Ended(reason, detail), nil
}

// AnsweredAt reads a run of conversation that answered at entry answer: its words
// verbatim, and any one-shot reply value.
func AnsweredAt(tx durable.Tx, conversation durable.ConversationId, answer durable.EntryId) (Outcome, error) {
	entry, err := durable.TxEntry(tx, durable.AssistantEntry, answer)
	if err != nil {
		return Outcome{}, err
	}
	var msg ai.Message
	if entry != nil && len(entry.Model) > 0 {
		msg = entry.Model[0]
	}
	reply, hasReply, err := replyOf(tx, conversation, answer, msg)
	if err != nil {
		return Outcome{}, err
	}
	text := textOf(msg)
	if strings.TrimSpace(text) == "" {
		text = NoClosing
	}
	return Outcome{
		State:    OutcomeAnswered,
		Text:     text,
		Reply:    reply,
		HasReply: hasReply,
	}, nil
}

// Ended formats an outcome that ended without an answer for reason and optional detail.
func Ended(reason string, detail *string) Outcome {
	if reason == "aborted" {
		return Outcome{State: OutcomeStopped, Text: StoppedText}
	}
	if detail == nil {
		return Outcome{State: OutcomeFailed, Text: fmt.Sprintf("Failed: %s.", reason)}
	}
	return Outcome{State: OutcomeFailed, Text: fmt.Sprintf("Failed: %s. %s", reason, *detail)}
}

func replyOf(tx durable.Tx, conversation durable.ConversationId, answer durable.EntryId, msg ai.Message) (durable.JsonValue, bool, error) {
	assistant := assistantMessageOf(msg)
	if assistant == nil {
		return nil, false, nil
	}
	callCount := 0
	hasReplyCall := false
	for _, part := range assistant.Content {
		if tc := toolCallOf(part); tc != nil {
			callCount++
			if tc.Name == ReplyTool {
				hasReplyCall = true
			}
		}
	}
	if !hasReplyCall {
		return nil, false, nil
	}
	asc := durable.ScanAscending
	page, err := tx.ScanEntries(durable.EntryQuery{
		ConversationId: conversation,
		MinEntryId:     &answer,
		Order:          &asc,
	}, callCount+1, nil)
	if err != nil {
		return nil, false, err
	}
	for _, entry := range page.Items {
		if len(entry.Model) == 0 {
			continue
		}
		res := toolResultMessageOf(entry.Model[0])
		if res == nil || res.ToolName != ReplyTool || res.IsError {
			continue
		}
		if replyVal, ok := extractReplyDetail(res.Details); ok {
			return replyVal, true, nil
		}
	}
	return nil, false, nil
}

func extractReplyDetail(details any) (durable.JsonValue, bool) {
	if details == nil {
		return nil, false
	}
	switch d := details.(type) {
	case *delta.JsonObject:
		if d == nil {
			return nil, false
		}
		return d.Get("reply")
	case map[string]any:
		v, ok := d["reply"]
		return v, ok
	default:
		raw, err := json.Marshal(details)
		if err != nil {
			return nil, false
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, false
		}
		v, ok := m["reply"]
		return v, ok
	}
}

func textOf(msg ai.Message) string {
	assistant := assistantMessageOf(msg)
	if assistant == nil {
		return ""
	}
	var b strings.Builder
	for _, part := range assistant.Content {
		switch p := part.(type) {
		case ai.TextContent:
			b.WriteString(p.Text)
		case *ai.TextContent:
			if p != nil {
				b.WriteString(p.Text)
			}
		}
	}
	return b.String()
}

func assistantMessageOf(msg ai.Message) *ai.AssistantMessage {
	switch m := msg.(type) {
	case ai.AssistantMessage:
		return &m
	case *ai.AssistantMessage:
		return m
	default:
		return nil
	}
}

func toolCallOf(part ai.AssistantContentBlock) *ai.ToolCall {
	switch p := part.(type) {
	case ai.ToolCall:
		return &p
	case *ai.ToolCall:
		return p
	default:
		return nil
	}
}

func toolResultMessageOf(msg ai.Message) *ai.ToolResultMessage {
	switch m := msg.(type) {
	case ai.ToolResultMessage:
		return &m
	case *ai.ToolResultMessage:
		return m
	default:
		return nil
	}
}

// ReportAuthor builds the InputAuthor for a report from subagent conversation
// `conversation` (`name`) with `outcome`.
func ReportAuthor(conversation durable.ConversationId, name string, outcome Outcome) harness.InputAuthor {
	return harness.InputAuthor{
		Kind:         harness.InputAuthorSubagent,
		Conversation: harness.ConversationKeyOf(conversation),
		Name:         name,
		Outcome:      harness.SubagentOutcome(outcome.State),
	}
}

func runFailureOf(tx durable.Tx, conversation durable.ConversationId, settled durable.SettledSubmissionRecord) (*durableharness.RunFailure, error) {
	draft, err := durable.TxDoc(tx, durableharness.LiveDoc, conversation)
	if err != nil {
		return nil, err
	}
	live, err := durable.DecodeDoc[durableharness.LiveState](draft.Snapshot())
	if err != nil {
		return nil, err
	}
	if live.RunFailure == nil {
		return nil, nil
	}
	if slices.Contains(live.RunFailure.Inputs, settled.Id) {
		return live.RunFailure, nil
	}
	return nil, nil
}
