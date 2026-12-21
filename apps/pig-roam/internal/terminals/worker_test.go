package terminals

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/durable"
)

type terminalInvocation struct {
	durable.ToolExecutionApi
	conversation durable.ConversationId
	task         durable.TaskId
	memos        map[string]durable.JsonValue
}

func (i terminalInvocation) ConversationId() durable.ConversationId { return i.conversation }
func (i terminalInvocation) TaskId() durable.TaskId                 { return i.task }
func (i terminalInvocation) Memo(_ context.Context, key string) (durable.JsonValue, bool, error) {
	value, exists := i.memos[key]
	return value, exists, nil
}
func (i terminalInvocation) MemoCandidate(_ context.Context, key string, candidate durable.JsonValue) (durable.JsonValue, error) {
	if old, ok := i.memos[key]; ok {
		return old, nil
	}
	value, err := durable.ToJsonValue(candidate)
	if err == nil {
		i.memos[key] = value
	}
	return value, err
}

type terminalWorkplaces struct {
	harness.OpenHarness
	places map[harness.ConversationKey]harness.Location
}

func (h terminalWorkplaces) Location(ctx context.Context, key harness.ConversationKey) (*harness.Location, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	loc, ok := h.places[key]
	if !ok {
		return nil, nil
	}
	return &loc, nil
}

type workerWindows struct {
	ToolsClient
	opened   []ToolsOpenArgs
	terminal TerminalId
	offset   int
	sends    []ToolsSendArgs
}

func (w *workerWindows) Open(_ context.Context, args ToolsOpenArgs) (ToolRead, error) {
	w.opened = append(w.opened, args)
	return ToolRead{Window: 1, Terminal: w.terminal, Output: string(args.Location.Folder), Running: true}, nil
}

func (w *workerWindows) Cursor(_ context.Context, target WindowTarget) (TerminalId, int, error) {
	if target.WindowNum == nil || *target.WindowNum != 1 {
		return "", 0, errors.New("missing window")
	}
	return w.terminal, w.offset, nil
}

func (w *workerWindows) Send(_ context.Context, args ToolsSendArgs) (ToolRead, error) {
	w.sends = append(w.sends, args)
	return ToolRead{Window: 1, Terminal: args.Target.Terminal, Running: true, Output: "accepted"}, nil
}

func (w *workerWindows) Capture(_ context.Context, target WindowTarget, _ int) (ToolWindow, string, error) {
	return ToolWindow{Window: *target.WindowNum, Terminal: w.terminal, Running: true}, "screen text", nil
}

func workerTool(t *testing.T, ext *durable.Extension, name string) *durable.ToolRegistration {
	t.Helper()
	for _, tool := range ext.Tools {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("missing tool %s", name)
	return nil
}

func TestTerminalWorkerOpensAtCurrentConversation(t *testing.T) {
	client := &workerWindows{terminal: "initial"}
	var open harness.OpenHarness
	ext := WorkerExtension(client, func() harness.OpenHarness { return open })
	tool := workerTool(t, ext, OpenTool)
	if tool.CallableBy(durable.CallerModel) || !tool.CallableBy(durable.CallerTools) {
		t.Fatal("terminal controls must be behind code mode")
	}
	args := delta.JsonObjectOf("cwd", "../src", "command", "run", "wait", "none")
	api := terminalInvocation{conversation: 17, task: 108}
	if _, err := tool.Execute(t.Context(), args, api); err == nil || !strings.Contains(err.Error(), "nowhere") {
		t.Fatalf("closed harness: %v", err)
	}
	open = terminalWorkplaces{places: map[harness.ConversationKey]harness.Location{
		"1":  {Machine: "other", Folder: "/unused"},
		"17": {Machine: "work", Folder: "/project/sub"},
	}}
	answer, err := tool.Execute(t.Context(), args, api)
	if err != nil {
		t.Fatal(err)
	}
	if len(client.opened) != 1 || client.opened[0].Location != (harness.Location{Machine: "work", Folder: "/project/src"}) || client.opened[0].Key != "108" || client.opened[0].Wait != nil {
		t.Fatalf("wrong workspace or write identity: %+v", client.opened)
	}
	if !answer.HasDetails || !answer.HasStructuredOutput || !strings.Contains(answer.Output[0].(ai.TextContent).Text, "/project/src") {
		t.Fatalf("missing call output: %+v", answer)
	}
	open = terminalWorkplaces{places: map[harness.ConversationKey]harness.Location{
		"17": {Machine: "next", Folder: "/next/sub"},
	}}
	api.task++
	if _, err := tool.Execute(t.Context(), args, api); err != nil {
		t.Fatal(err)
	}
	if len(client.opened) != 2 || client.opened[1].Location != (harness.Location{Machine: "next", Folder: "/next/src"}) {
		t.Fatalf("stale harness location: %+v", client.opened)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := tool.Execute(ctx, args, api); !errors.Is(err, context.Canceled) || len(client.opened) != 2 {
		t.Fatalf("canceled location lookup opened a terminal: %v", err)
	}
}

func TestTerminalWorkerReplayKeepsOriginalWindow(t *testing.T) {
	client := &workerWindows{terminal: "before", offset: 123}
	api := terminalInvocation{conversation: 1, task: 19, memos: make(map[string]durable.JsonValue)}
	args := delta.JsonObjectOf("window", 1, "keys", []any{"status", "Enter"})
	// Rebuild the worker after a restart and reuse the window number. A replay
	// must not type into the replacement terminal or skip earlier output.
	for range 2 {
		ext := WorkerExtension(client, func() harness.OpenHarness { return nil })
		answer, err := workerTool(t, ext, SendTool).Execute(t.Context(), args, api)
		if err != nil {
			t.Fatal(err)
		}
		read, err := durable.FromJsonValue[ToolRead](answer.StructuredOutput)
		if err != nil || read.Terminal != "before" || read.Output != "accepted" {
			t.Fatalf("replayed read: %+v, %v", read, err)
		}
		client.terminal, client.offset = "replacement", 999
	}
	for _, send := range client.sends {
		if send.Target.Terminal != "before" || send.From == nil || *send.From != 123 || send.Key != "19" {
			t.Fatalf("replay changed target or write key: %+v", send)
		}
	}
}

type competingInvocation struct{ terminalInvocation }

func (i competingInvocation) MemoCandidate(ctx context.Context, key string, candidate durable.JsonValue) (durable.JsonValue, error) {
	// The first run committed between this run's memo lookup and proposal.
	i.memos[key] = delta.JsonObjectOf("terminal", "original", "offset", 37)
	return i.terminalInvocation.MemoCandidate(ctx, key, candidate)
}

func TestTerminalWorkerSendUsesWinningCursor(t *testing.T) {
	client := &workerWindows{terminal: "replacement", offset: 900}
	ext := WorkerExtension(client, func() harness.OpenHarness { return nil })
	api := competingInvocation{terminalInvocation{conversation: 1, task: 19, memos: make(map[string]durable.JsonValue)}}
	args := delta.JsonObjectOf("window", 1, "keys", []any{"status", "Enter"})
	if _, err := workerTool(t, ext, SendTool).Execute(t.Context(), args, api); err != nil {
		t.Fatal(err)
	}
	if len(client.sends) != 1 {
		t.Fatalf("got %d sends, want one", len(client.sends))
	}
	send := client.sends[0]
	if send.Target.Terminal != "original" || send.From == nil || *send.From != 37 {
		t.Fatalf("sent using losing cursor: %+v", send)
	}
}

func TestTerminalWorkerCaptureOmitsUnknownExit(t *testing.T) {
	ext := WorkerExtension(&workerWindows{terminal: "active"}, func() harness.OpenHarness { return nil })
	tool := workerTool(t, ext, CaptureTool)
	result, err := tool.Execute(t.Context(), map[string]any{"window": 1}, terminalInvocation{conversation: 1, task: 2})
	if err != nil {
		t.Fatal(err)
	}
	capture, err := durable.FromJsonValue[map[string]any](result.StructuredOutput)
	if err != nil {
		t.Fatal(err)
	}
	_, exit := capture["exitCode"]
	_, foreground := capture["foreground"]
	if exit || foreground || capture["output"] != "screen text" || capture["terminal"] != "active" {
		t.Fatalf("invalid capture answer: %+v", capture)
	}
}
