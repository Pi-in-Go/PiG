package subagents

import (
	"context"
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/durable"
)

// Upstream apps/p4/plugins/subagents/legacy.ts: migration and legacy phase
// handlers for v1 and v2 Carrier tasks (`pi.subagents.reporter`).

// LegacyOnce is a v1 one-shot carrier's configuration.
type LegacyOnce struct {
	Reply bool `json:"reply"`
}

// LegacyTarget is where v1 reported: the main conversation then, and its
// report's request id run key.
type LegacyTarget struct {
	Main harness.ConversationKey `json:"main"`
	Run  string                  `json:"run"`
}

// AwaitedSignal is v1's "a script waits for this answer": `{ waiter }`.
var AwaitedSignal = durable.DefineSignal(durable.SignalDefinition[map[string]any]{
	Name:    PluginID("awaited"),
	Version: 1,
	Schema: map[string]any{
		"type":       "object",
		"properties": map[string]any{"waiter": map[string]any{"type": "number"}},
		"required":   []string{"waiter"},
	},
})

// MigrateCarrier migrates a v1 or v2 Carrier input and checkpoint into v3
// (`Durable`'s `Migrate` callback).
func MigrateCarrier(rawInput durable.JsonValue, rawCheckpoint durable.JsonValue, fromVersion int) (CarrierInput, CarrierState, error) {
	type v1InputWire struct {
		To     durable.ConversationId  `json:"to"`
		Name   string                  `json:"name"`
		Text   string                  `json:"text"`
		Author InputAuthor             `json:"author"`
		First  bool                    `json:"first"`
		Once   *LegacyOnce             `json:"once,omitempty"`
		From   *durable.ConversationId `json:"from,omitempty"`
	}
	in, err := durable.FromJsonValue[v1InputWire](rawInput)
	if err != nil {
		return CarrierInput{}, CarrierState{}, err
	}
	kept := CarrierInput{
		To:     in.To,
		Name:   in.Name,
		Text:   in.Text,
		Author: in.Author,
		First:  in.First,
		From:   in.From,
	}

	cp, err := durable.FromJsonValue[CarrierState](rawCheckpoint)
	if err != nil {
		return CarrierInput{}, CarrierState{}, err
	}

	if fromVersion == 2 {
		kept.PlainRequest = true
		if cp.Phase == "settled" {
			return kept, CarrierState{Phase: "settled", Attempt: 1}, nil
		}
		return kept, cp, nil
	}

	switch cp.Phase {
	case "setup", "deliver":
		if in.Once == nil {
			return kept, CarrierState{Phase: cp.Phase}, nil
		}
		return kept, CarrierState{Phase: "v1deliver", Once: in.Once}, nil
	case "settled":
		return kept, CarrierState{
			Phase:   "v1settled",
			Attempt: cp.Attempt,
			Once:    in.Once,
			Joined:  cp.Joined,
		}, nil
	case "ask":
		once := in.Once
		if once == nil {
			once = &LegacyOnce{Reply: true}
		}
		return kept, CarrierState{Phase: "v1ask", Once: once}, nil
	case "report":
		return kept, CarrierState{
			Phase:   "v1report",
			Outcome: cp.Outcome,
			Target:  cp.Target,
			Once:    in.Once,
		}, nil
	default:
		return kept, CarrierState{
			Phase:   "v1handed",
			Outcome: cp.Outcome,
			Target:  cp.Target,
			Waiter:  cp.Waiter,
			Once:    in.Once,
		}, nil
	}
}

func v1Deliver(ctx context.Context, sources SubagentSources, rt CarrierRuntime, input CarrierInput, once LegacyOnce) error {
	key := harness.ConversationKeyOf(input.To)
	if _, err := WaitUntil(ctx, sources.Settings, func(now *SettingsState) bool {
		if now == nil || !now.Known {
			return false
		}
		own, ok := now.Conversations[key]
		return ok && own.Name == input.Name
	}); err != nil {
		return err
	}
	open := sources.Harness.Value()
	if open == nil {
		return fmt.Errorf("subagents: harness unavailable in v1deliver")
	}
	if err := open.Ready(ctx); err != nil {
		return err
	}
	target, err := rt.Conversation(ctx, input.To)
	if err != nil {
		return err
	}
	if target == nil {
		return fmt.Errorf("subagents: conversation %d not found", input.To)
	}
	taskID := rt.TaskId()
	return rt.Commit(ctx, func(tx durable.Tx, _ durable.RunningTask[CarrierInput, CarrierState, *Outcome]) (*durable.NextTaskState[CarrierState, *Outcome], error) {
		draft := MessageDraft(input.Text, input.Author, RequestOf(taskID, input.PlainRequest, 1), &taskID, 1)
		if _, err := target.Admit(tx, draft); err != nil {
			return nil, err
		}
		return sleepOnState(1, CarrierState{Phase: "v1settled", Attempt: 1, Once: &once}), nil
	})
}

func v1Settled(
	ctx context.Context,
	sources SubagentSources,
	rt CarrierRuntime,
	input CarrierInput,
	attempt int,
	once *LegacyOnce,
	joined *durable.SubmissionId,
) error {
	settled, err := Settlement(ctx, rt, attempt)
	if err != nil {
		return err
	}
	settings, err := KnownSettings(ctx, sources)
	if err != nil {
		return err
	}
	return rt.Commit(ctx, func(tx durable.Tx, _ durable.RunningTask[CarrierInput, CarrierState, *Outcome]) (*durable.NextTaskState[CarrierState, *Outcome], error) {
		outcome, err := OutcomeOf(tx, input.To, settled)
		if err != nil {
			return nil, err
		}
		if once != nil && once.Reply && attempt == 1 && outcome.State == OutcomeAnswered && !outcome.HasReply {
			next := CarrierState{Phase: "v1ask", Once: once}
			return &durable.NextTaskState[CarrierState, *Outcome]{
				Status:     durable.TaskRunning,
				Checkpoint: &next,
			}, nil
		}
		if joined != nil {
			same, err := sameRun(tx, settled, *joined)
			if err != nil {
				return nil, err
			}
			if same {
				return doneState(nil), nil
			}
		}
		target := &LegacyTarget{
			Main: settings.Main,
			Run:  v1RunKey(settled),
		}
		next := CarrierState{
			Phase:   "v1report",
			Outcome: &outcome,
			Target:  target,
			Once:    once,
		}
		return &durable.NextTaskState[CarrierState, *Outcome]{
			Status:     durable.TaskRunning,
			Checkpoint: &next,
		}, nil
	})
}

func v1Ask(ctx context.Context, rt CarrierRuntime, input CarrierInput, once LegacyOnce) error {
	target, err := rt.Conversation(ctx, input.To)
	if err != nil {
		return err
	}
	if target == nil {
		return fmt.Errorf("subagents: conversation %d not found", input.To)
	}
	taskID := rt.TaskId()
	return rt.Commit(ctx, func(tx durable.Tx, _ durable.RunningTask[CarrierInput, CarrierState, *Outcome]) (*durable.NextTaskState[CarrierState, *Outcome], error) {
		draft := MessageDraft(AskReply, input.Author, RequestOf(taskID, input.PlainRequest, 2), &taskID, 2)
		if _, err := target.Admit(tx, draft); err != nil {
			return nil, err
		}
		return sleepOnState(2, CarrierState{Phase: "v1settled", Attempt: 2, Once: &once}), nil
	})
}

func v1Report(
	ctx context.Context,
	rt CarrierRuntime,
	input CarrierInput,
	outcome Outcome,
	target LegacyTarget,
	once *LegacyOnce,
) error {
	quietSig, err := durable.ReadSignal(ctx, rt, Quiet, QuietKey)
	if err != nil {
		return err
	}
	if quietSig != nil {
		return rt.Commit(ctx, func(_ durable.Tx, _ durable.RunningTask[CarrierInput, CarrierState, *Outcome]) (*durable.NextTaskState[CarrierState, *Outcome], error) {
			return v1End(outcome, once), nil
		})
	}
	awaitedSig, err := durable.ReadSignal(ctx, rt, AwaitedSignal, "awaited")
	if err != nil {
		return err
	}
	if awaitedSig != nil && awaitedSig.Kind == durable.SignalStateValue && (once == nil || !once.Reply) {
		waiter := toInt64(awaitedSig.Value["waiter"])
		return rt.Commit(ctx, func(_ durable.Tx, _ durable.RunningTask[CarrierInput, CarrierState, *Outcome]) (*durable.NextTaskState[CarrierState, *Outcome], error) {
			next := CarrierState{
				Phase:   "v1handed",
				Outcome: &outcome,
				Target:  &target,
				Waiter:  waiter,
				Once:    once,
			}
			return &durable.NextTaskState[CarrierState, *Outcome]{
				Status:     durable.TaskWaiting,
				On:         []durable.TaskId{durable.TaskId(waiter)},
				Policy:     durable.JoinAllSettled,
				Checkpoint: &next,
			}, nil
		})
	}
	return v1ReportTo(ctx, rt, input, outcome, target, once)
}

func v1Handed(
	ctx context.Context,
	rt CarrierRuntime,
	input CarrierInput,
	outcome Outcome,
	target LegacyTarget,
	waiter int64,
	once *LegacyOnce,
) error {
	outcomes, err := rt.Outcomes(ctx, []durable.TaskId{durable.TaskId(waiter)})
	if err != nil {
		return err
	}
	if len(outcomes) == 0 || outcomes[0].Status != durable.OutcomeCompleted {
		return v1ReportTo(ctx, rt, input, outcome, target, once)
	}
	return rt.Commit(ctx, func(_ durable.Tx, _ durable.RunningTask[CarrierInput, CarrierState, *Outcome]) (*durable.NextTaskState[CarrierState, *Outcome], error) {
		return v1End(outcome, once), nil
	})
}

func v1ReportTo(
	ctx context.Context,
	rt CarrierRuntime,
	input CarrierInput,
	outcome Outcome,
	target LegacyTarget,
	once *LegacyOnce,
) error {
	mainID, err := harness.ConversationIDOf(target.Main)
	if err != nil {
		return err
	}
	conv, err := rt.Conversation(ctx, mainID)
	if err != nil {
		return err
	}
	if conv == nil {
		return fmt.Errorf("subagents: main conversation %s not found", target.Main)
	}
	return rt.Commit(ctx, func(tx durable.Tx, _ durable.RunningTask[CarrierInput, CarrierState, *Outcome]) (*durable.NextTaskState[CarrierState, *Outcome], error) {
		draft := ReportDraft(input.To, input.Name, outcome)
		req := fmt.Sprintf("report:%d:%s", input.To, target.Run)
		draft.RequestId = &req
		if _, err := conv.Admit(tx, draft); err != nil {
			return nil, err
		}
		return v1End(outcome, once), nil
	})
}

func v1End(outcome Outcome, once *LegacyOnce) *durable.NextTaskState[CarrierState, *Outcome] {
	if once == nil {
		return doneState(nil)
	}
	next := CarrierState{Phase: "archive", Outcome: &outcome}
	return &durable.NextTaskState[CarrierState, *Outcome]{
		Status:     durable.TaskRunning,
		Checkpoint: &next,
	}
}

func sameRun(tx durable.Tx, mine durable.SettledSubmissionRecord, joined durable.SubmissionId) (bool, error) {
	if mine.Status != durable.SubmissionDone || mine.Answer == nil {
		return false, nil
	}
	first, err := tx.Submission(joined)
	if err != nil {
		return false, err
	}
	return first != nil && first.Status == durable.SubmissionDone && first.Answer != nil && *first.Answer == *mine.Answer, nil
}

func v1RunKey(settled durable.SettledSubmissionRecord) string {
	if settled.Status == durable.SubmissionDone && settled.Answer != nil {
		return fmt.Sprintf("a%d", *settled.Answer)
	}
	return fmt.Sprintf("s%d", settled.Id)
}
