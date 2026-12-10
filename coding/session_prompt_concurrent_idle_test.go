package coding

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Pi-in-Go/PiG/agent"
	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
)

// Ports packages/coding-agent/test/suite/agent-session-prompt.test.ts "concurrent prompts on an idle session" (Pi c0b022eb1, #12186, #12708).
func TestPromptConcurrentOnIdleSessionQueuesSecond(t *testing.T) {
	t.Run("queues prompts released together from async input handlers", func(t *testing.T) {
		var held atomic.Int32
		bothHeld := make(chan struct{})
		releaseInput := make(chan struct{})
		releaseFirstReply := make(chan struct{})
		var releaseOnce sync.Once
		unlockFirstReply := func() { releaseOnce.Do(func() { close(releaseFirstReply) }) }
		t.Cleanup(unlockFirstReply)

		ext := extension.Extension{
			Name: "hold-input",
			Handlers: map[string][]extension.HandlerFn{
				"input": {func(...any) (any, error) {
					if held.Add(1) == 2 {
						close(bothHeld)
					}
					<-releaseInput
					return nil, nil
				}},
			},
		}
		firstReply := fauxReply("one", ai.StopReasonStop, 0)
		gatedFirst := func(msgs []ai.Message) *ai.AssistantMessage {
			<-releaseFirstReply
			return firstReply(msgs)
		}
		h := newRecoveryHarness(t, harnessOptions{extension: ext, compatStream: true},
			gatedFirst,
			fauxReply("two", ai.StopReasonStop, 0),
		)

		var agentStarts atomic.Int32
		unsub := h.session.Subscribe(func(ev agent.AgentEvent) {
			if _, ok := ev.(agent.AgentStartEvent); ok {
				agentStarts.Add(1)
			}
		})
		defer unsub()

		var mu sync.Mutex
		var verdicts []string
		record := func(d PromptDisposition) {
			mu.Lock()
			verdicts = append(verdicts, string(d))
			done := len(verdicts) == 2
			mu.Unlock()
			if done {
				unlockFirstReply()
			}
		}

		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, msg := range []string{"first", "second"} {
			wg.Go(func() {
				errs[i] = h.session.Prompt(context.Background(), msg, &PromptOptions{
					StreamingBehavior: extension.DeliverAsFollowUp,
					PreflightResult:   record,
				})
				unlockFirstReply()
			})
		}
		<-bothHeld
		close(releaseInput)
		wg.Wait()

		for i, err := range errs {
			if err != nil {
				t.Fatalf("prompt[%d] error = %v", i, err)
			}
		}
		slices.Sort(verdicts)
		if !slices.Equal(verdicts, []string{"queued", "started"}) {
			t.Fatalf("verdicts = %v, want [queued started]", verdicts)
		}
		if got := agentStarts.Load(); got != 1 {
			t.Fatalf("agent_start count = %d, want 1", got)
		}
		if got := h.provider.callCount(); got != 2 {
			t.Fatalf("provider calls = %d, want 2", got)
		}
	})

	t.Run("rejects second prompt without streamingBehavior and keeps first run", func(t *testing.T) {
		var held atomic.Int32
		bothHeld := make(chan struct{})
		releaseInput := make(chan struct{})
		releaseFirstReply := make(chan struct{})
		var releaseOnce sync.Once
		unlockFirstReply := func() { releaseOnce.Do(func() { close(releaseFirstReply) }) }
		t.Cleanup(unlockFirstReply)

		ext := extension.Extension{
			Name: "hold-input",
			Handlers: map[string][]extension.HandlerFn{
				"input": {func(...any) (any, error) {
					if held.Add(1) == 2 {
						close(bothHeld)
					}
					<-releaseInput
					return nil, nil
				}},
			},
		}
		firstReply := fauxReply("one", ai.StopReasonStop, 0)
		gatedFirst := func(msgs []ai.Message) *ai.AssistantMessage {
			<-releaseFirstReply
			return firstReply(msgs)
		}
		h := newRecoveryHarness(t, harnessOptions{extension: ext, compatStream: true},
			gatedFirst,
		)

		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, msg := range []string{"first", "second"} {
			wg.Go(func() {
				errs[i] = h.session.Prompt(context.Background(), msg)
				unlockFirstReply()
			})
		}
		<-bothHeld
		close(releaseInput)
		wg.Wait()

		succeeds, rejected := 0, 0
		for _, err := range errs {
			switch {
			case err == nil:
				succeeds++
			case err.Error() == errAgentAlreadyProcessing.Error():
				rejected++
			default:
				t.Fatalf("unexpected error: %v", err)
			}
		}
		if succeeds != 1 || rejected != 1 {
			t.Fatalf("succeeds=%d rejected=%d, want 1 and 1", succeeds, rejected)
		}
		if h.session.IsStreaming() {
			t.Fatal("session still streaming after run finished")
		}
		if got := h.provider.callCount(); got != 1 {
			t.Fatalf("provider calls = %d, want 1", got)
		}
	})
}
