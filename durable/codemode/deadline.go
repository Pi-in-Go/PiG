// Ports packages/durable/src/codemode/deadline.ts.
//
// The deadline of a parked script (timeout_ms): a task the code mode call owns that sleeps until the script's original
// absolute deadline, so a script waiting on parked nested calls still ends at its deadline.

package codemode

import (
	"context"

	"github.com/Pi-in-Go/PiG/durable"
)

// DeadlineKey is the key a code mode call creates its deadline task under, beside its nested calls' c<id> keys.
const DeadlineKey = "deadline"

// deadlineDisarmSignal ends the deadline task before its time: the call has its outcome. Private to code mode.
var deadlineDisarmSignal = durable.DefineSignal[any](durable.SignalDefinition[any]{
	Name:    "pi.codemode.deadline-disarm",
	Version: 1,
	Schema:  map[string]any{"type": "null"},
})

// DeadlineInput is the input of CodemodeDeadlineTask: the absolute deadline on the Harness clock.
type DeadlineInput struct {
	Until float64 `json:"until"`
}

type deadlineCheckpoint struct {
	Phase string `json:"phase"`
}

// CodemodeDeadlineTask sleeps until Until or the disarm signal, whichever comes first, then completes. Its ending is
// all it tells: the woken call compares the clock with the deadline itself.
var CodemodeDeadlineTask = durable.DefineTask(durable.TaskDefinition[DeadlineInput, deadlineCheckpoint, any, any]{
	Name:    "pi.codemode.deadline",
	Version: 1,
	Initial: func(DeadlineInput) deadlineCheckpoint { return deadlineCheckpoint{Phase: "arm"} },
	Phases: map[string]durable.PhaseHandler[DeadlineInput, deadlineCheckpoint, any, any]{
		// An early disarm, delivered before this sleep, wakes it at once.
		"arm": func(ctx context.Context, task durable.RunningTask[DeadlineInput, deadlineCheckpoint, any], runtime durable.TaskRuntime[DeadlineInput, deadlineCheckpoint, any, any]) error {
			return runtime.Commit(ctx, func(durable.Tx, durable.RunningTask[DeadlineInput, deadlineCheckpoint, any]) (*durable.NextTaskState[deadlineCheckpoint, any], error) {
				until := task.Input.Until
				return &durable.NextTaskState[deadlineCheckpoint, any]{
					Status:     durable.TaskSleeping,
					Until:      &until,
					Signals:    []durable.SignalKey{deadlineDisarmSignal.Key("disarm")},
					Checkpoint: &deadlineCheckpoint{Phase: "end"},
				}, nil
			})
		},
		"end": func(ctx context.Context, _ durable.RunningTask[DeadlineInput, deadlineCheckpoint, any], runtime durable.TaskRuntime[DeadlineInput, deadlineCheckpoint, any, any]) error {
			return runtime.Commit(ctx, func(durable.Tx, durable.RunningTask[DeadlineInput, deadlineCheckpoint, any]) (*durable.NextTaskState[deadlineCheckpoint, any], error) {
				var result any
				return &durable.NextTaskState[deadlineCheckpoint, any]{
					Status:  durable.TaskTerminal,
					Outcome: &durable.TaskOutcome[any]{Status: durable.OutcomeCompleted, Result: &result},
				}, nil
			})
		},
	},
	Abort: func(ctx context.Context, _ durable.RunningTask[DeadlineInput, deadlineCheckpoint, any], runtime durable.TaskRuntime[DeadlineInput, deadlineCheckpoint, any, any]) error {
		return runtime.Commit(ctx, func(durable.Tx, durable.RunningTask[DeadlineInput, deadlineCheckpoint, any]) (*durable.NextTaskState[deadlineCheckpoint, any], error) {
			return &durable.NextTaskState[deadlineCheckpoint, any]{
				Status:  durable.TaskTerminal,
				Outcome: &durable.TaskOutcome[any]{Status: durable.OutcomeAborted},
			}, nil
		})
	},
})

// disarmDeadline disarms task in the caller's commit; before the commit's first table write. Idempotent: a second
// disarm, or one for a task that ended, changes nothing.
func disarmDeadline(tx durable.Tx, task durable.TaskId) error {
	_, err := tx.SignalErased(task, deadlineDisarmSignal, "disarm", nil)
	return err
}
