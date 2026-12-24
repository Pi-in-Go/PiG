package subagents

import (
	"context"
	"fmt"
	"strconv"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// Upstream apps/p4/plugins/subagents/tasks.ts: the subagents' Durable tasks
// (Anchor and Carrier), signals (Quiet), and documents (DeliveredDoc, plus
// StopsDoc from sessions/stop.ts).

// InputAuthor represents who sent an input in subagent/conversation messaging,
// supporting both `harness.InputAuthor` variants and `"conversation"` (`main?: true`).
type InputAuthor struct {
	Kind         string                  `json:"kind"`
	Person       base.PersonId           `json:"person,omitempty"`
	Session      base.SessionId          `json:"session,omitempty"`
	Conversation harness.ConversationKey `json:"conversation,omitempty"`
	Name         string                  `json:"name"`
	Outcome      string                  `json:"outcome,omitempty"`
	Main         bool                    `json:"main,omitempty"`
}

// SenderText renders the leading <sender .../> block for author.
func (a InputAuthor) SenderText() string {
	switch a.Kind {
	case string(harness.InputAuthorPerson):
		return harness.SenderText(harness.InputAuthor{
			Kind:   harness.InputAuthorPerson,
			Person: a.Person,
			Name:   a.Name,
		})
	case string(harness.InputAuthorAgent):
		return harness.SenderText(harness.InputAuthor{
			Kind:    harness.InputAuthorAgent,
			Session: a.Session,
			Name:    a.Name,
		})
	case string(harness.InputAuthorSubagent):
		return harness.SenderText(harness.InputAuthor{
			Kind:         harness.InputAuthorSubagent,
			Conversation: a.Conversation,
			Name:         a.Name,
			Outcome:      harness.SubagentOutcome(a.Outcome),
		})
	default:
		return senderBlock([][2]string{
			{"kind", a.Kind},
			{"conversation", string(a.Conversation)},
			{"name", a.Name},
		})
	}
}

func senderBlock(attrs [][2]string) string {
	out := "<sender "
	for i, kv := range attrs {
		if i > 0 {
			out += " "
		}
		out += kv[0] + `="` + escapeXMLAttr(kv[1]) + `"`
	}
	return out + "/>"
}

func escapeXMLAttr(value string) string {
	var b []byte
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '&':
			b = append(b, "&amp;"...)
		case '"':
			b = append(b, "&quot;"...)
		case '<':
			b = append(b, "&lt;"...)
		case '>':
			b = append(b, "&gt;"...)
		default:
			b = append(b, value[i])
		}
	}
	return string(b)
}

func (a InputAuthor) toJSONMap() map[string]any {
	switch a.Kind {
	case string(harness.InputAuthorPerson):
		return map[string]any{"kind": a.Kind, "person": string(a.Person), "name": a.Name}
	case string(harness.InputAuthorAgent):
		return map[string]any{"kind": a.Kind, "session": string(a.Session), "name": a.Name}
	case string(harness.InputAuthorSubagent):
		return map[string]any{
			"kind":         a.Kind,
			"conversation": string(a.Conversation),
			"name":         a.Name,
			"outcome":      a.Outcome,
		}
	default:
		m := map[string]any{
			"kind":         a.Kind,
			"conversation": string(a.Conversation),
			"name":         a.Name,
		}
		if a.Main {
			m["main"] = true
		}
		return m
	}
}

func inputDraftOf(author InputAuthor, text string) durable.SubmissionDraft {
	return durable.SubmissionDraft{
		Type: durable.SubmissionTypeInput,
		Content: ai.UserContentBlocks{
			ai.TextContent{Text: author.SenderText()},
			ai.TextContent{Text: text},
		},
		InputEntry: &durable.InputEntry{
			Kind: harness.INPUT_ENTRY,
			Data: map[string]any{"author": author.toJSONMap()},
		},
	}
}

// AnchorState is the durable checkpoint of an Anchor task.
type AnchorState struct {
	Phase string `json:"phase"`
}

// Anchor owns a subagent's conversation: a background task that completes at
// once and stays `completing` while the conversation it owns has work, so the
// conversation outlives the turn that made it.
var Anchor = durable.DefineTask(durable.TaskDefinition[any, AnchorState, any, struct{}]{
	Name:    PluginID("anchor"),
	Version: 1,
	Initial: func(_ any) AnchorState { return AnchorState{Phase: "done"} },
	Phases: map[string]durable.PhaseHandler[any, AnchorState, any, struct{}]{
		"done": func(ctx context.Context, _ durable.RunningTask[any, AnchorState, any], rt durable.TaskRuntime[any, AnchorState, any, struct{}]) error {
			return rt.Commit(ctx, func(_ durable.Tx, _ durable.RunningTask[any, AnchorState, any]) (*durable.NextTaskState[AnchorState, any], error) {
				return &durable.NextTaskState[AnchorState, any]{
					Status:  durable.TaskTerminal,
					Outcome: &durable.TaskOutcome[any]{Status: durable.OutcomeCompleted},
				}, nil
			})
		},
	},
	Abort: func(ctx context.Context, _ durable.RunningTask[any, AnchorState, any], rt durable.TaskRuntime[any, AnchorState, any, struct{}]) error {
		return rt.Commit(ctx, func(_ durable.Tx, _ durable.RunningTask[any, AnchorState, any]) (*durable.NextTaskState[AnchorState, any], error) {
			return &durable.NextTaskState[AnchorState, any]{
				Status:  durable.TaskTerminal,
				Outcome: &durable.TaskOutcome[any]{Status: durable.OutcomeAborted},
			}, nil
		})
	},
})

// Quiet signals that the main agent stopped the run this carrier's message is in.
var Quiet = durable.DefineSignal(durable.SignalDefinition[map[string]any]{
	Name:    PluginID("quiet"),
	Version: 1,
	Schema:  map[string]any{"type": "object"},
})

// QuietKey is a carrier's Quiet signal key.
const QuietKey = "quiet"

// Delivered tracks what of a subagent's conversation reached one sender:
// its newest answer entry ID and the count of its stops (StopsDoc).
type Delivered struct {
	Answer int64 `json:"answer"`
	Stops  int64 `json:"stops"`
}

// DeliveredState is the state of DeliveredDoc.
type DeliveredState struct {
	Senders map[string]Delivered `json:"senders"`
}

// MainSender is the main agent's key in DeliveredDoc.
const MainSender = "main"

// DeliveredDoc records per-sender delivered answer and stop counts on a
// subagent's conversation (`pi.subagents.delivered` v3).
var DeliveredDoc = durable.DefineDoc(durable.DocDefinition[DeliveredState]{
	Kind:              PluginID("delivered"),
	Version:           3,
	DocumentSemantics: durable.NewLatestConversationSemantics(durable.ForkInitial).DocumentSemantics,
	Initial: func() DeliveredState {
		return DeliveredState{Senders: map[string]Delivered{}}
	},
	Migrate: func(value durable.JsonObject, fromVersion int) (DeliveredState, error) {
		var delivered int64
		if v, ok := value.Get("delivered"); ok {
			delivered = toInt64(v)
		}
		var stops int64
		if fromVersion == 2 {
			if v, ok := value.Get("stops"); ok {
				stops = toInt64(v)
			}
		}
		return DeliveredState{
			Senders: map[string]Delivered{
				MainSender: {Answer: delivered, Stops: stops},
			},
		}, nil
	},
	CheckpointWhenRaw: func(_ durable.JsonObject, _ []durable.Op, _ durable.CheckpointInfo) bool {
		return true
	},
})

// StopsState is the state of StopsDoc (`p4.sessions.stops`).
type StopsState struct {
	Count int64 `json:"count"`
}

// StopsDoc counts how many times p4 stopped a conversation (upstream
// `apps/p4/plugins/sessions/stop.ts`, `p4.sessions.stops` v1).
var StopsDoc = durable.DefineDoc(durable.DocDefinition[StopsState]{
	Kind:              "p4.sessions.stops",
	Version:           1,
	DocumentSemantics: durable.NewLatestConversationSemantics(durable.ForkInitial).DocumentSemantics,
	Initial:           func() StopsState { return StopsState{Count: 0} },
	CheckpointWhenRaw: func(_ durable.JsonObject, _ []durable.Op, _ durable.CheckpointInfo) bool {
		return true
	},
})

// CarrierWaits configures a script's waiting call carrier.
type CarrierWaits struct {
	Reply   bool `json:"reply"`
	Archive bool `json:"archive"`
}

// CarrierInput is the input to a Carrier task.
type CarrierInput struct {
	To           durable.ConversationId  `json:"to"`
	Name         string                  `json:"name"`
	Text         string                  `json:"text"`
	Author       InputAuthor             `json:"author"`
	First        bool                    `json:"first"`
	Waits        *CarrierWaits           `json:"waits,omitempty"`
	PlainRequest bool                    `json:"plainRequest,omitempty"`
	From         *durable.ConversationId `json:"from,omitempty"`
}

// CarrierState is the checkpoint of a Carrier task (current and legacy v1 phases).
type CarrierState struct {
	Phase   string                `json:"phase"`
	Attempt int                   `json:"attempt,omitempty"`
	Outcome *Outcome              `json:"outcome,omitempty"`
	Once    *LegacyOnce           `json:"once,omitempty"`
	Joined  *durable.SubmissionId `json:"joined,omitempty"`
	Target  *LegacyTarget         `json:"target,omitempty"`
	Waiter  int64                 `json:"waiter,omitempty"`
}

// CarrierRuntime is the TaskRuntime type for Carrier.
type CarrierRuntime = durable.TaskRuntime[CarrierInput, CarrierState, *Outcome, struct{}]

// CarrierTask is the typed Carrier task definition.
type CarrierTask = durable.Task[CarrierInput, CarrierState, *Outcome, struct{}]

// AskReply is what a one-shot subagent is asked once when its run ended without `reply`.
const AskReply = "Call the reply tool with your result; your answer must be its arguments."

// NewCarrierTask constructs the Carrier task definition over sources and host.
// Its stored task name is `pi.subagents.reporter` for compatibility with v1/v2 tasks.
func NewCarrierTask(sources SubagentSources, host Runner) CarrierTask {
	return durable.DefineTask(durable.TaskDefinition[CarrierInput, CarrierState, *Outcome, struct{}]{
		Name:    PluginID("reporter"),
		Version: 3,
		Initial: func(input CarrierInput) CarrierState {
			if input.First {
				return CarrierState{Phase: "setup"}
			}
			return CarrierState{Phase: "deliver"}
		},
		Migrate: MigrateCarrier,
		Phases: map[string]durable.PhaseHandler[CarrierInput, CarrierState, *Outcome, struct{}]{
			"setup": func(ctx context.Context, task durable.RunningTask[CarrierInput, CarrierState, *Outcome], rt CarrierRuntime) error {
				to := task.Input.To
				name := task.Input.Name
				key := harness.ConversationKeyOf(to)
				settings, err := awaitRegistration(ctx, sources, key, name)
				if err != nil {
					return err
				}
				open := sources.Harness.Value()
				if open == nil {
					return fmt.Errorf("subagents: harness unavailable in carrier setup")
				}
				if err := open.Ready(ctx); err != nil {
					return err
				}
				own := settings.Conversations[key]
				if own.Model != nil && rt.Models() != nil {
					if rt.Models().GetModel(string(own.Model.Provider), string(own.Model.Model)) == nil {
						return endUnsent(ctx, sources, host, rt, task.Input, notSentOutcome(*own.Model))
					}
				}
				return rt.Commit(ctx, func(_ durable.Tx, _ durable.RunningTask[CarrierInput, CarrierState, *Outcome]) (*durable.NextTaskState[CarrierState, *Outcome], error) {
					next := CarrierState{Phase: "deliver"}
					return &durable.NextTaskState[CarrierState, *Outcome]{
						Status:     durable.TaskRunning,
						Checkpoint: &next,
					}, nil
				})
			},
			"deliver": func(ctx context.Context, task durable.RunningTask[CarrierInput, CarrierState, *Outcome], rt CarrierRuntime) error {
				target, err := rt.Conversation(ctx, task.Input.To)
				if err != nil {
					return err
				}
				if target == nil {
					return fmt.Errorf("subagents: conversation %d not found", task.Input.To)
				}
				taskID := rt.TaskId()
				return rt.Commit(ctx, func(tx durable.Tx, _ durable.RunningTask[CarrierInput, CarrierState, *Outcome]) (*durable.NextTaskState[CarrierState, *Outcome], error) {
					draft := MessageDraft(task.Input.Text, task.Input.Author, RequestOf(taskID, task.Input.PlainRequest, 1), &taskID, 1)
					if _, err := target.Admit(tx, draft); err != nil {
						return nil, err
					}
					return sleepOnState(1, CarrierState{Phase: "settled", Attempt: 1}), nil
				})
			},
			"settled": func(ctx context.Context, task durable.RunningTask[CarrierInput, CarrierState, *Outcome], rt CarrierRuntime) error {
				attempt := task.State.Checkpoint.Attempt
				settled, err := Settlement(ctx, rt, attempt)
				if err != nil {
					return err
				}
				to := task.Input.To
				waits := task.Input.Waits
				if waits != nil {
					return rt.Commit(ctx, func(tx durable.Tx, _ durable.RunningTask[CarrierInput, CarrierState, *Outcome]) (*durable.NextTaskState[CarrierState, *Outcome], error) {
						outcome, err := OutcomeOf(tx, to, settled)
						if err != nil {
							return nil, err
						}
						if settled.Type == durable.SubmissionTypeInput && settled.Status == durable.SubmissionDone && settled.Answer != nil {
							if err := markDelivered(tx, to, senderKey(task.Input), *settled.Answer); err != nil {
								return nil, err
							}
						}
						if waits.Reply && attempt == 1 && outcome.State == OutcomeAnswered && !outcome.HasReply {
							next := CarrierState{Phase: "ask"}
							return &durable.NextTaskState[CarrierState, *Outcome]{
								Status:     durable.TaskRunning,
								Checkpoint: &next,
							}, nil
						}
						if waits.Archive {
							next := CarrierState{Phase: "archive", Outcome: &outcome}
							return &durable.NextTaskState[CarrierState, *Outcome]{
								Status:     durable.TaskRunning,
								Checkpoint: &next,
							}, nil
						}
						return doneState(&outcome), nil
					})
				}
				quietSig, err := durable.ReadSignal(ctx, rt, Quiet, QuietKey)
				if err != nil {
					return err
				}
				quiet := quietSig != nil
				back, err := senderTarget(ctx, sources, task.Input)
				if err != nil {
					return err
				}
				conv, err := rt.Conversation(ctx, back.id)
				if err != nil {
					return err
				}
				if conv == nil {
					return fmt.Errorf("subagents: sender conversation %d not found", back.id)
				}
				return rt.Commit(ctx, func(tx durable.Tx, _ durable.RunningTask[CarrierInput, CarrierState, *Outcome]) (*durable.NextTaskState[CarrierState, *Outcome], error) {
					stopped := settled.Status == durable.SubmissionUnanswered && settled.Reason != nil && *settled.Reason == "aborted"
					var outcome *Outcome
					if !(quiet && stopped) {
						outcome, err = news(tx, to, senderKey(task.Input), settled)
						if err != nil {
							return nil, err
						}
					}
					if outcome != nil {
						draft := deliveredReport(ReportDraft(to, task.Input.Name, *outcome), back.archived, int64(rt.Now()))
						if _, err := conv.Admit(tx, draft); err != nil {
							return nil, err
						}
					}
					return doneState(nil), nil
				})
			},
			"ask": func(ctx context.Context, task durable.RunningTask[CarrierInput, CarrierState, *Outcome], rt CarrierRuntime) error {
				target, err := rt.Conversation(ctx, task.Input.To)
				if err != nil {
					return err
				}
				if target == nil {
					return fmt.Errorf("subagents: conversation %d not found", task.Input.To)
				}
				taskID := rt.TaskId()
				return rt.Commit(ctx, func(tx durable.Tx, _ durable.RunningTask[CarrierInput, CarrierState, *Outcome]) (*durable.NextTaskState[CarrierState, *Outcome], error) {
					draft := MessageDraft(AskReply, task.Input.Author, RequestOf(taskID, task.Input.PlainRequest, 2), &taskID, 2)
					if _, err := target.Admit(tx, draft); err != nil {
						return nil, err
					}
					return sleepOnState(2, CarrierState{Phase: "settled", Attempt: 2}), nil
				})
			},
			"archive": func(ctx context.Context, task durable.RunningTask[CarrierInput, CarrierState, *Outcome], rt CarrierRuntime) error {
				if err := archiveOneShot(ctx, sources, host, task.Input.To); err != nil {
					return err
				}
				return rt.Commit(ctx, func(_ durable.Tx, current durable.RunningTask[CarrierInput, CarrierState, *Outcome]) (*durable.NextTaskState[CarrierState, *Outcome], error) {
					return doneState(current.State.Checkpoint.Outcome), nil
				})
			},
			"v1deliver": func(ctx context.Context, task durable.RunningTask[CarrierInput, CarrierState, *Outcome], rt CarrierRuntime) error {
				return v1Deliver(ctx, sources, rt, task.Input, *task.State.Checkpoint.Once)
			},
			"v1settled": func(ctx context.Context, task durable.RunningTask[CarrierInput, CarrierState, *Outcome], rt CarrierRuntime) error {
				cp := task.State.Checkpoint
				return v1Settled(ctx, sources, rt, task.Input, cp.Attempt, cp.Once, cp.Joined)
			},
			"v1ask": func(ctx context.Context, task durable.RunningTask[CarrierInput, CarrierState, *Outcome], rt CarrierRuntime) error {
				return v1Ask(ctx, rt, task.Input, *task.State.Checkpoint.Once)
			},
			"v1report": func(ctx context.Context, task durable.RunningTask[CarrierInput, CarrierState, *Outcome], rt CarrierRuntime) error {
				cp := task.State.Checkpoint
				return v1Report(ctx, rt, task.Input, *cp.Outcome, *cp.Target, cp.Once)
			},
			"v1handed": func(ctx context.Context, task durable.RunningTask[CarrierInput, CarrierState, *Outcome], rt CarrierRuntime) error {
				cp := task.State.Checkpoint
				return v1Handed(ctx, rt, task.Input, *cp.Outcome, *cp.Target, cp.Waiter, cp.Once)
			},
		},
		Abort: func(ctx context.Context, _ durable.RunningTask[CarrierInput, CarrierState, *Outcome], rt CarrierRuntime) error {
			return rt.Commit(ctx, func(_ durable.Tx, _ durable.RunningTask[CarrierInput, CarrierState, *Outcome]) (*durable.NextTaskState[CarrierState, *Outcome], error) {
				return &durable.NextTaskState[CarrierState, *Outcome]{
					Status:  durable.TaskTerminal,
					Outcome: &durable.TaskOutcome[*Outcome]{Status: durable.OutcomeAborted},
				}, nil
			})
		},
	})
}

// KnownSettings waits for settings or returns an error if the session ended.
func KnownSettings(ctx context.Context, sources SubagentSources) (*SettingsState, error) {
	return awaitSettings(ctx, sources, func(*SettingsState) bool { return true })
}

func awaitRegistration(ctx context.Context, sources SubagentSources, key harness.ConversationKey, name string) (*SettingsState, error) {
	return awaitSettings(ctx, sources, func(now *SettingsState) bool {
		own, ok := now.Conversations[key]
		return ok && own.Name == name
	})
}

type senderInfo struct {
	id       durable.ConversationId
	archived bool
}

func senderTarget(ctx context.Context, sources SubagentSources, input CarrierInput) (senderInfo, error) {
	settings, err := KnownSettings(ctx, sources)
	if err != nil {
		return senderInfo{}, err
	}
	if input.From == nil {
		mainID, err := harness.ConversationIDOf(settings.Main)
		if err != nil {
			return senderInfo{}, err
		}
		return senderInfo{id: mainID, archived: false}, nil
	}
	key := harness.ConversationKeyOf(*input.From)
	return senderInfo{
		id:       *input.From,
		archived: settings.Conversations[key].Archived,
	}, nil
}

func deliveredReport(draft durable.SubmissionDraft, archived bool, now int64) durable.SubmissionDraft {
	if !archived {
		return draft
	}
	var entryKind string
	var entryData durable.JsonValue
	if draft.InputEntry != nil {
		entryKind = draft.InputEntry.Kind
		entryData = draft.InputEntry.Data
	}
	msg := ai.UserMessage{
		Content:   draft.Content,
		Timestamp: now,
	}
	return durable.SubmissionDraft{
		Type:      durable.SubmissionTypeWrite,
		RequestId: draft.RequestId,
		Entry: &durable.EntryDraft{
			Kind:  entryKind,
			Data:  entryData,
			Model: []ai.Message{msg},
		},
	}
}

func senderKey(input CarrierInput) string {
	if input.From == nil {
		return MainSender
	}
	return strconv.FormatInt(int64(*input.From), 10)
}

func doneState(outcome *Outcome) *durable.NextTaskState[CarrierState, *Outcome] {
	return &durable.NextTaskState[CarrierState, *Outcome]{
		Status:  durable.TaskTerminal,
		Outcome: &durable.TaskOutcome[*Outcome]{Status: durable.OutcomeCompleted, Result: &outcome},
	}
}

func sleepOnState(attempt int, checkpoint CarrierState) *durable.NextTaskState[CarrierState, *Outcome] {
	return &durable.NextTaskState[CarrierState, *Outcome]{
		Status:     durable.TaskSleeping,
		Signals:    []durable.SignalKey{durable.SubmissionSettledSignal.Key(settledKey(attempt))},
		Checkpoint: &checkpoint,
	}
}

func settledKey(attempt int) string {
	return fmt.Sprintf("settled-%d", attempt)
}

// Settlement reads the settled submission signal for attempt (1 or 2).
func Settlement(ctx context.Context, rt CarrierRuntime, attempt int) (durable.SettledSubmissionRecord, error) {
	sig, err := durable.ReadSignal(ctx, rt, durable.SubmissionSettledSignal, settledKey(attempt))
	if err != nil {
		return durable.SettledSubmissionRecord{}, err
	}
	if sig == nil || sig.Kind != durable.SignalStateValue {
		return durable.SettledSubmissionRecord{}, fmt.Errorf("subagents: a carrier woke without its settlement")
	}
	return sig.Value, nil
}

func notSentOutcome(model harness.ModelChoice) Outcome {
	return Outcome{
		State: OutcomeFailed,
		Text:  fmt.Sprintf("Failed: the model %s of provider %s isn't available here; the task was not sent.", model.Model, model.Provider),
	}
}

func endUnsent(ctx context.Context, sources SubagentSources, host Runner, rt CarrierRuntime, input CarrierInput, outcome Outcome) error {
	if input.Waits != nil {
		return rt.Commit(ctx, func(_ durable.Tx, _ durable.RunningTask[CarrierInput, CarrierState, *Outcome]) (*durable.NextTaskState[CarrierState, *Outcome], error) {
			if input.Waits.Archive {
				next := CarrierState{Phase: "archive", Outcome: &outcome}
				return &durable.NextTaskState[CarrierState, *Outcome]{
					Status:     durable.TaskRunning,
					Checkpoint: &next,
				}, nil
			}
			return doneState(&outcome), nil
		})
	}
	back, err := senderTarget(ctx, sources, input)
	if err != nil {
		return err
	}
	conv, err := rt.Conversation(ctx, back.id)
	if err != nil {
		return err
	}
	if conv == nil {
		return fmt.Errorf("subagents: sender conversation %d not found", back.id)
	}
	return rt.Commit(ctx, func(tx durable.Tx, _ durable.RunningTask[CarrierInput, CarrierState, *Outcome]) (*durable.NextTaskState[CarrierState, *Outcome], error) {
		draft := deliveredReport(ReportDraft(input.To, input.Name, outcome), back.archived, int64(rt.Now()))
		if _, err := conv.Admit(tx, draft); err != nil {
			return nil, err
		}
		return doneState(nil), nil
	})
}

func news(tx durable.Tx, to durable.ConversationId, sender string, settled durable.SettledSubmissionRecord) (*Outcome, error) {
	if settled.Type != durable.SubmissionTypeInput {
		return nil, fmt.Errorf("subagents: a carrier woke on a %s", settled.Type)
	}
	draft, senders, mark, err := markOf(tx, to, sender)
	if err != nil {
		return nil, err
	}
	if settled.Status == durable.SubmissionDone {
		var answerID int64
		if settled.Answer != nil {
			answerID = int64(*settled.Answer)
		}
		if answerID <= mark.Answer {
			return nil, nil
		}
		mark.Answer = answerID
		if err := writeMark(senders, sender, mark); err != nil {
			return nil, err
		}
		out, err := OutcomeOf(tx, to, settled)
		if err != nil {
			return nil, err
		}
		return &out, nil
	}
	if settled.Reason == nil || *settled.Reason != "aborted" {
		out, err := OutcomeOf(tx, to, settled)
		if err != nil {
			return nil, err
		}
		return &out, nil
	}
	// Withdrawn while queued: it never ran.
	if settled.Entry == nil {
		return nil, nil
	}
	stopsDraft, err := durable.TxDoc(tx, StopsDoc, to)
	if err != nil {
		return nil, err
	}
	_ = draft
	stops := toInt64(stopsDraft.Get("count"))
	if stops <= mark.Stops {
		return nil, nil
	}
	mark.Stops = stops
	if err := writeMark(senders, sender, mark); err != nil {
		return nil, err
	}
	out, err := OutcomeOf(tx, to, settled)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func markDelivered(tx durable.Tx, to durable.ConversationId, sender string, answer durable.EntryId) error {
	_, senders, mark, err := markOf(tx, to, sender)
	if err != nil {
		return err
	}
	if int64(answer) > mark.Answer {
		mark.Answer = int64(answer)
		return writeMark(senders, sender, mark)
	}
	return nil
}

func markOf(tx durable.Tx, to durable.ConversationId, sender string) (durable.Draft[DeliveredState], *durable.Draft[DeliveredState], Delivered, error) {
	draft, err := durable.TxDoc(tx, DeliveredDoc, to)
	if err != nil {
		return nil, nil, Delivered{}, err
	}
	sendersObj := draft.Object("senders")
	if sendersObj == nil {
		if err := draft.Set("senders", map[string]any{}); err != nil {
			return nil, nil, Delivered{}, err
		}
		sendersObj = draft.Object("senders")
	}
	var mark Delivered
	if existing := sendersObj.Object(sender); existing != nil {
		mark.Answer = toInt64(existing.Get("answer"))
		mark.Stops = toInt64(existing.Get("stops"))
	} else {
		if err := sendersObj.Set(sender, map[string]any{"answer": int64(0), "stops": int64(0)}); err != nil {
			return nil, nil, Delivered{}, err
		}
	}
	return draft, &sendersObj, mark, nil
}

func writeMark(senders *durable.Draft[DeliveredState], sender string, mark Delivered) error {
	obj := (*senders).Object(sender)
	if obj == nil {
		return (*senders).Set(sender, map[string]any{"answer": mark.Answer, "stops": mark.Stops})
	}
	if err := obj.Set("answer", mark.Answer); err != nil {
		return err
	}
	return obj.Set("stops", mark.Stops)
}

// RequestOf returns the deduplication requestId for a carrier's attempt (1 or 2).
// Version 2's first attempt uses `subagent:<carrier>`; version 1 and current use
// `subagent:<carrier>:<attempt>`.
func RequestOf(carrierID durable.TaskId, plainRequest bool, attempt int) string {
	if attempt == 1 && plainRequest {
		return fmt.Sprintf("subagent:%d", carrierID)
	}
	return fmt.Sprintf("subagent:%d:%d", carrierID, attempt)
}

// MessageDraft builds a steer input SubmissionDraft kept through aborts, with
// optional SubmissionSettled notification back to carrier notifyTaskID.
func MessageDraft(text string, author InputAuthor, requestID string, notifyTaskID *durable.TaskId, attempt int) durable.SubmissionDraft {
	draft := inputDraftOf(author, text)
	draft.WhenBusy = durable.WhenBusySteer
	draft.OnAbort = durable.OnAbortKeep
	req := requestID
	draft.RequestId = &req
	if notifyTaskID != nil {
		draft.Notify = &durable.SubmissionNotify{
			TaskId: *notifyTaskID,
			Key:    settledKey(attempt),
		}
	}
	return draft
}

// ReportDraft builds the report SubmissionDraft of subagent `name` (`to`) with `outcome`.
func ReportDraft(to durable.ConversationId, name string, outcome Outcome) durable.SubmissionDraft {
	author := InputAuthor{
		Kind:         string(harness.InputAuthorSubagent),
		Conversation: harness.ConversationKeyOf(to),
		Name:         name,
		Outcome:      string(outcome.State),
	}
	draft := inputDraftOf(author, outcome.Text)
	draft.WhenBusy = durable.WhenBusySteer
	draft.OnAbort = durable.OnAbortKeep
	return draft
}

func archiveOneShot(ctx context.Context, sources SubagentSources, host Runner, to durable.ConversationId) error {
	open := sources.Harness.Value()
	if open == nil {
		return fmt.Errorf("subagents: harness unavailable for archive")
	}
	if err := open.Ready(ctx); err != nil {
		return err
	}
	if _, err := WaitUntil(ctx, sources.Given, func(_ SessionObjects) bool {
		return open.Objects() != nil
	}); err != nil {
		return err
	}
	objs := open.Objects()
	if objs == nil || objs.Agent() == nil || !objs.Agent().HasTick("archive") {
		err := fmt.Errorf("the session's agents may no longer archive conversation %s", harness.ConversationKeyOf(to))
		if host != nil {
			host.ReportError(ctx, "subagents: a one-shot subagent stays listed", err)
		}
		return nil
	}
	return objs.Agent().ArchiveAgent(ctx, harness.ConversationKeyOf(to), true)
}

// RunCarriers returns the carrier task IDs whose inputs are in conversation's
// currently active run (`pi.live.run.inputs`), read in tx.
func RunCarriers(tx durable.Tx, conversation durable.ConversationId) ([]durable.TaskId, error) {
	draft, err := durable.TxDoc(tx, durableharness.LiveDoc, conversation)
	if err != nil {
		return nil, err
	}
	live, err := durable.DecodeDoc[durableharness.LiveState](draft.Snapshot())
	if err != nil {
		return nil, err
	}
	if live.Run == nil {
		return nil, nil
	}
	var carriers []durable.TaskId
	for _, inputID := range live.Run.Inputs {
		sub, err := tx.Submission(inputID)
		if err != nil {
			return nil, err
		}
		if sub != nil && sub.Notify != nil {
			carriers = append(carriers, sub.Notify.TaskId)
		}
	}
	return carriers, nil
}

func toInt64(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	case int32:
		return int64(n)
	default:
		return 0
	}
}
