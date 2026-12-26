package sdk

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

// Start real logical connections. Answer an ordinary request on each before offering a segment, so its eligibility does not depend on when its goroutine applies ready.
func segmentPair(t *testing.T, first, second *Extension) net.Conn {
	t.Helper()
	path, accepted := listenForReport(t)
	// A loaded machine must not end the segments of a test that is not about time.
	clock, now := segmentClock, time.Now()
	segmentClock = func() time.Time { return now }
	var host net.Conn
	var done []chan error
	t.Cleanup(func() {
		if host != nil {
			_ = host.Close()
		}
		for _, stopped := range done {
			if err := <-stopped; err != nil {
				t.Errorf("serve: %v", err)
			}
		}
		segmentClock = clock
	})
	for i, e := range []*Extension{first, second} {
		route := uint32(i + 1)
		e.OnEvent("probe", func(ctx Context, _ map[string]any) (any, error) { return ctx.Cwd(), nil })
		stopped := make(chan error, 1)
		done = append(done, stopped)
		go func() { stopped <- e.RunWithSocket(fmt.Sprintf("pig-cell:%d:1:%s", route, path)) }()
		if i == 0 {
			host = <-accepted
		}
		id, reg := readPackedFrame(t, host)
		if id != route || reg.Register == nil {
			t.Fatalf("register %d: %+v", id, reg)
		}
		writePackedFrame(t, host, route, fmt.Sprintf(`{"type":"ready","ready":{"mode":"rpc","cwd":%q}}`, e.Name()))
		writePackedFrame(t, host, route, fmt.Sprintf(`{"type":"request","id":"probe","request":{"method":"event","event":"probe","handler_id":%d}}`, e.eventNextID))
		for {
			id, env := readPackedFrame(t, host)
			if env.Type == msgRequestState {
				continue
			}
			if id != route || env.Response == nil || string(env.Response.Result) != fmt.Sprintf("%q", e.Name()) {
				t.Fatalf("probe %d: %+v", id, env)
			}
			break
		}
	}
	return host
}

type segmentResult struct {
	Taken  int
	Result map[string]any
	Prefix *segmentTransform
}

func readSegmentResult(t *testing.T, host net.Conn, wantErr string) segmentResult {
	t.Helper()
	for {
		id, env := readPackedFrame(t, host)
		if env.Type == msgRequestState {
			continue
		}
		if id != 1 || env.Response == nil {
			t.Fatalf("unexpected response on %d: %+v", id, env)
		}
		if failure := env.Response.Error; (failure == nil) != (wantErr == "") || failure != nil && !strings.Contains(failure.Message, wantErr) {
			t.Fatalf("failure %+v, want %q", failure, wantErr)
		}
		var result segmentResult
		if err := json.Unmarshal(env.Response.Result, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
}

func TestSegmentTransformsKeepImagesAndStopAtHandled(t *testing.T) {
	first, second := New("first"), New("second")
	first.OnEvent("input", func(_ Context, data map[string]any) (any, error) {
		data["extra"] = true
		return map[string]any{"action": "transform", "text": "new", "images": []any{map[string]any{"data": "image", "mimeType": "image/png", "private": true}}}, nil
	})
	second.OnEvent("input", func(ctx Context, data map[string]any) (any, error) {
		image := data["images"].([]any)[0].(map[string]any)
		if ctx.Cwd() != "second" || ctx.SessionName() != "updated" || data["extra"] != nil || data["text"] != "new" || data["streamingBehavior"] != "steer" || !slices.Equal(ctx.ObjectKeys(image), []string{"type", "data", "mimeType"}) {
			return nil, fmt.Errorf("wrong member state or transform: %s %s %v", ctx.Cwd(), ctx.SessionName(), data)
		}
		image["data"] = "private"
		return map[string]string{"action": "transform", "text": "next"}, nil
	})
	second.OnEvent("input", func(_ Context, data map[string]any) (any, error) {
		if data["text"] != "next" || data["images"].([]any)[0].(map[string]any)["data"] != "image" {
			return nil, fmt.Errorf("leaked image edit: %v", data)
		}
		return map[string]any{"action": "transform", "text": "last", "images": []ImageContent{}}, nil
	})
	first.OnEvent("input", func(_ Context, data map[string]any) (any, error) {
		if _, present := data["images"]; present || data["text"] != "last" {
			return nil, fmt.Errorf("empty images did not clear: %v", data)
		}
		return map[string]string{"action": "handled"}, nil
	})
	host := segmentPair(t, first, second)
	writePackedFrame(t, host, 2, `{"type":"notify","notify":{"method":"state_update","args":{"state":{"session":{"sessionName":"updated"}}}}}`)
	writePackedFrame(t, host, 1, `{"type":"request","id":"r1","request":{"method":"event","event":"input","handler_id":1,"args":{"type":"input","text":"original","source":"interactive","streamingBehavior":"steer"},"segment":[[2,1],[2,2],[1,2],[2,1]]}}`)
	if got := readSegmentResult(t, host, ""); got.Taken != 4 || got.Result["action"] != "handled" {
		t.Fatalf("handled: %+v", got)
	}
}

func TestSegmentFailureRetainsTransformAndDoesNotReplay(t *testing.T) {
	first, second := New("first"), New("second")
	first.OnEvent("input", func(_ Context, _ map[string]any) (any, error) {
		return map[string]any{"action": "transform", "text": "changed", "images": []ImageContent{}}, nil
	})
	second.OnEvent("input", func(_ Context, _ map[string]any) (any, error) { panic("bad input") })
	second.OnEvent("input", func(_ Context, _ map[string]any) (any, error) { return nil, errors.New("rejected") })
	second.OnEvent("input", func(_ Context, _ map[string]any) (any, error) { return map[string]int{"action": 3}, nil })
	second.OnEvent("input", func(_ Context, _ map[string]any) (any, error) { return make(chan int), nil })
	host := segmentPair(t, first, second)
	for i, failure := range []string{"handler panicked: bad input", "rejected", "", "unsupported type"} {
		writePackedFrame(t, host, 1, fmt.Sprintf(`{"type":"request","id":"r%d","request":{"method":"event","event":"input","handler_id":1,"args":{"type":"input","text":"test"},"segment":[[2,%d],[1,1]]}}`, i, i+1))
		got := readSegmentResult(t, host, failure)
		if got.Taken != 2 || got.Prefix == nil || got.Prefix.Text != "changed" || got.Prefix.Images == nil || len(*got.Prefix.Images) != 0 {
			t.Fatalf("lost consumed prefix on %q: %+v", failure, got)
		}
		if failure == "" && got.Result["action"] != float64(3) {
			t.Fatalf("malformed result not handed to host: %+v", got)
		}
	}
}

func TestSegmentStreamIsolationAndFailureEdits(t *testing.T) {
	first, second := New("first"), New("second")
	first.OnEvent("message_update", func(_ Context, data map[string]any) (any, error) {
		data["nested"].(map[string]any)["text"] = "private"
		return nil, nil
	})
	second.OnEvent("message_update", func(_ Context, data map[string]any) (any, error) {
		switch text := data["nested"].(map[string]any)["text"]; text {
		case "a":
			return nil, nil
		case "ab":
			data["published"] = text
			panic("after edit")
		default:
			return nil, fmt.Errorf("leaked payload: %v", data)
		}
	})
	host := segmentPair(t, first, second)
	writePackedFrame(t, host, 1, `{"type":"request","id":"r1","request":{"method":"event","event":"message_update","handler_id":1,"args":{"nested":{"text":"a"}},"stream":{"seq":1},"segment":[[2,1],[1,1]]}}`)
	if got := readSegmentResult(t, host, ""); got.Taken != 3 || got.Result != nil {
		t.Fatalf("keyframe: %+v", got)
	}
	writePackedFrame(t, host, 1, `{"type":"request","id":"r2","request":{"method":"event","event":"message_update","handler_id":1,"stream":{"seq":2,"base":1,"ops":[{"op":"append","path":["nested","text"],"value":"b"}]},"segment":[[2,1],[1,1]]}}`)
	got := readSegmentResult(t, host, "after edit")
	edits, _ := got.Result["_pigEventEdits"].([]any)
	if got.Taken != 2 || len(edits) != 1 || edits[0].(map[string]any)["member"] != "published" || edits[0].(map[string]any)["value"] != "ab" {
		t.Fatalf("lost failure edits: %+v", got)
	}
}

func TestSegmentNotificationReturnsUnusualResultToHostBeforeContinuing(t *testing.T) {
	first, second := New("first"), New("second")
	first.OnEvent("turn_start", func(_ Context, _ map[string]any) (any, error) {
		return json.RawMessage(`{"\u005fpigEventEdits":[{"member":"turnIndex","value":7}]}`), nil
	})
	second.OnEvent("turn_start", func(_ Context, _ map[string]any) (any, error) {
		return nil, errors.New("continued without applying the reply")
	})
	host := segmentPair(t, first, second)
	writePackedFrame(t, host, 1, `{"type":"request","id":"r1","request":{"method":"event","event":"turn_start","handler_id":1,"args":{"turnIndex":1},"segment":[[2,1]]}}`)
	got := readSegmentResult(t, host, "")
	if got.Taken != 1 || got.Result["_pigEventEdits"] == nil {
		t.Fatalf("lost notification result: %+v", got)
	}
}

func TestSegmentCallPublishesStateBeforeResumeAndDetachesRetainedContext(t *testing.T) {
	first, second := New("first"), New("second")
	retained := make(chan Context, 1)
	first.OnEvent("input", func(_ Context, _ map[string]any) (any, error) {
		return map[string]string{"action": "continue"}, nil
	})
	second.OnEvent("input", func(ctx Context, _ map[string]any) (any, error) {
		ctx.Notify("active", "info") // In RPC mode a synchronous UI effect has no preceding blocked report.
		retained <- ctx
		return map[string]string{"action": "transform", "text": ctx.SessionName()}, nil
	})
	host := segmentPair(t, first, second)
	writePackedFrame(t, host, 1, `{"type":"request","id":"r1","request":{"method":"event","event":"input","handler_id":1,"args":{"text":"start"},"segment":[[2,1],[1,1]]}}`)
	var states []string
	for {
		id, env := readPackedFrame(t, host)
		if state := env.RequestState; state != nil {
			states = append(states, fmt.Sprintf("%d:%s:%s", id, state.RequestID, state.State))
			continue
		}
		if id != 2 || env.Call == nil || env.Call.ParentRequestID != "s1:r1:1" || env.Call.Method != "ui.notify" {
			t.Fatalf("expected call under promoted member, got %d: %+v", id, env)
		}
		writePackedFrame(t, host, 2, `{"type":"notify","notify":{"method":"state_update","args":{"state":{"session":{"sessionName":"after call"}}}}}`)
		writePackedFrame(t, host, 2, fmt.Sprintf(`{"type":"call_result","id":%q,"call_result":{"result":null}}`, env.ID))
		break
	}
	if !slices.Equal(states, []string{"1:r1:started", "2:s1:r1:1:started"}) {
		t.Fatalf("call lifetime at issuance: %v", states)
	}
	for _, want := range []string{"2:s1:r1:1:completed", "1:r1:completed"} {
		id, env := readPackedFrame(t, host)
		if state := env.RequestState; state == nil || fmt.Sprintf("%d:%s:%s", id, state.RequestID, state.State) != want {
			t.Fatalf("expected %q before reply, got %d: %+v", want, id, env)
		}
	}
	if got := readSegmentResult(t, host, ""); got.Taken != 2 || got.Result["text"] != "after call" {
		t.Fatalf("effect did not end the prefix with refreshed state: %+v", got)
	}
	ctx := <-retained
	done := make(chan struct{})
	go func() {
		defer close(done)
		ctx.Notify("later", "info")
	}()
	id, env := readPackedFrame(t, host)
	if id != 2 || env.Call == nil || env.Call.ParentRequestID != "" || !env.Call.Timer {
		t.Fatalf("retained context revived a settled parent on %d: %+v", id, env)
	}
	writePackedFrame(t, host, 2, fmt.Sprintf(`{"type":"call_result","id":%q,"call_result":{"result":null}}`, env.ID))
	<-done
}

func TestSegmentPromotesAndCancelsOnlyActiveMember(t *testing.T) {
	first, second := New("first"), New("second")
	lead := make(chan Context, 1)
	first.OnEvent("input", func(ctx Context, _ map[string]any) (any, error) {
		lead <- ctx
		return nil, nil
	})
	second.OnEvent("input", func(ctx Context, _ map[string]any) (any, error) {
		_, _, err := ctx.Input("title", "placeholder")
		if err == nil || ctx.Err() == nil || ctx.CancellationReason() != "cancelled by host" {
			return nil, fmt.Errorf("missing cancellation: %w %w %q", err, ctx.Err(), ctx.CancellationReason())
		}
		return nil, errors.New("cancel observed")
	})
	host := segmentPair(t, first, second)
	writePackedFrame(t, host, 1, `{"type":"request","id":"r1","request":{"method":"event","event":"input","handler_id":1,"args":{"text":"start"},"segment":[[2,1],[1,1]]}}`)
	promoted := false
	for {
		id, env := readPackedFrame(t, host)
		if state := env.RequestState; state != nil {
			if id == 2 && !promoted {
				if state.State != "started" || state.Reason != "segment" || state.RequestID != "s1:r1:1" {
					t.Fatalf("unowned report: %+v", state)
				}
				promoted = true
			}
			continue
		}
		if !promoted || id != 2 || env.Call == nil || env.Call.ParentRequestID != "s1:r1:1" || env.Call.Method != "ui.input" {
			t.Fatalf("unowned call on %d: %+v", id, env)
		}
		break
	}
	writePackedFrame(t, host, 1, `{"type":"cancel","id":"r1","cancel":{"reason":"cancelled by host"}}`)
	if got := readSegmentResult(t, host, "cancel observed"); got.Taken != 2 {
		t.Fatalf("cancel consumed %+v", got)
	}
	if retained := <-lead; retained.Err() != nil || retained.CancellationReason() != "" {
		t.Fatalf("cancelled a retired context: %v %q", retained.Err(), retained.CancellationReason())
	}
}

// Pi awaits every tool_call handler through the run's abort (agent-loop.ts prepareToolCall), which fires the handler's signal and nothing else. A signal-only cancel of the lead's request therefore reaches the member that runs and every later one, fails no host call and skips no handler.
func TestSegmentSignalOnlyCancelReachesActiveAndLaterMembers(t *testing.T) {
	first, second := New("first"), New("second")
	lead := make(chan Context, 1)
	seen := make(chan string, 2)
	observe := func(ctx Context) {
		select {
		case <-ctx.Done():
			seen <- fmt.Sprintf("%v %s", ctx.Err(), ctx.CancellationReason())
		default:
			seen <- "not aborted"
		}
	}
	first.OnEvent("tool_call", func(ctx Context, _ map[string]any) (any, error) {
		lead <- ctx
		return nil, nil
	})
	second.OnEvent("tool_call", func(ctx Context, data map[string]any) (any, error) {
		text, err := ctx.GetEditorText()
		observe(ctx)
		data["input"].(map[string]any)["text"] = text
		return nil, err
	})
	second.OnEvent("tool_call", func(ctx Context, _ map[string]any) (any, error) {
		observe(ctx)
		return nil, nil
	})
	second.OnEvent("tool_call", func(ctx Context, _ map[string]any) (any, error) {
		<-ctx.Done()
		observe(ctx)
		return nil, nil
	})
	host := segmentPair(t, first, second)
	request := func(id string, tail string) {
		writePackedFrame(t, host, 1, fmt.Sprintf(`{"type":"request","id":%q,"request":{"method":"event","event":"tool_call","handler_id":1,"args":{"type":"tool_call","input":{"text":""}},"segment":%s}}`, id, tail))
	}
	cancel := func(id string) {
		writePackedFrame(t, host, 1, fmt.Sprintf(`{"type":"cancel","id":%q,"cancel":{"reason":"run aborted","signal_only":true}}`, id))
	}
	const aborted = "context canceled run aborted"

	request("call", "[[2,1],[2,2]]")
	var call envelope
	for call.Call == nil {
		_, call = readPackedFrame(t, host)
	}
	cancel("call")
	writePackedFrame(t, host, 2, fmt.Sprintf(`{"type":"call_result","id":%q,"call_result":{"result":{"text":"answered"}}}`, call.ID))
	// The host call ends the prefix there, with the ordinary reply.
	got := readSegmentResult(t, host, "")
	if input, _ := got.Result["_pigToolCallInput"].(map[string]any); got.Taken != 2 || input["text"] != "answered" {
		t.Fatalf("host call through the abort: %+v", got)
	}
	if reason := <-seen; reason != aborted {
		t.Fatalf("signal of the member that called the host: %s", reason)
	}
	if retained := <-lead; retained.Err() != nil || retained.CancellationReason() != "" {
		t.Fatalf("aborted a retired context: %v %q", retained.Err(), retained.CancellationReason())
	}

	request("wait", "[[2,3],[2,2]]")
	<-lead
	cancel("wait")
	if got := readSegmentResult(t, host, ""); got.Taken != 3 || got.Result != nil {
		t.Fatalf("the abort ended the segment: %+v", got)
	}
	for _, member := range []string{"running", "later"} {
		if reason := <-seen; reason != aborted {
			t.Fatalf("signal of the %s member: %s", member, reason)
		}
	}
}

// Pi accumulates the entries and the continue of every turn_end handler, also past one that fails (runner.ts emitBoundary). The runner does that, so a returned continue ends the segment.
func TestSegmentBoundaryEndsAtAContinue(t *testing.T) {
	first, second := New("first"), New("second")
	first.OnEvent("turn_end", func(_ Context, _ map[string]any) (any, error) {
		return map[string]any{"continue": true}, nil
	})
	second.OnEvent("turn_end", func(_ Context, _ map[string]any) (any, error) {
		return nil, errors.New("ran before the runner read the continue")
	})
	host := segmentPair(t, first, second)
	writePackedFrame(t, host, 1, `{"type":"request","id":"r1","request":{"method":"event","event":"turn_end","handler_id":1,"args":{"message":{},"toolResults":[],"entries":[],"continue":false},"segment":[[2,1],[1,1]]}}`)
	got := readSegmentResult(t, host, "")
	result, _ := got.Result["_pigBoundaryResult"].(map[string]any)
	if got.Taken != 1 || result["continue"] != true {
		t.Fatalf("got %+v", got)
	}
}

// The next member of a before_agent_start segment reads the options an earlier one left, and its prompt is rendered for them.
func TestSegmentPromptIsRenderedForFoldedOptions(t *testing.T) {
	first, second := New("first"), New("second")
	first.OnEvent(EventBeforeAgentStart, func(_ Context, data map[string]any) (any, error) {
		data["systemPromptOptions"].(map[string]any)["appendSystemPrompt"] = "edited"
		return nil, nil
	})
	second.OnEvent(EventBeforeAgentStart, func(_ Context, data map[string]any) (any, error) {
		prompt, err := data["systemPrompt"].(*SystemPrompt).Get()
		return map[string]any{"systemPrompt": prompt}, err
	})
	host := segmentPair(t, first, second)
	writePackedFrame(t, host, 1, `{"type":"request","id":"r1","request":{"method":"event","event":"before_agent_start","handler_id":1,"args":{"prompt":"hi","systemPrompt":"stale","systemPromptOptions":{"sections":{}}},"segment":[[2,1],[1,1]]}}`)
	var call envelope
	for call.Call == nil {
		if _, call = readPackedFrame(t, host); call.Response != nil {
			t.Fatalf("answered without rendering: %s", call.Response.Result)
		}
	}
	var args struct{ Options map[string]any }
	if err := json.Unmarshal(call.Call.Args, &args); err != nil || call.Call.Method != "renderSystemPrompt" || args.Options["appendSystemPrompt"] != "edited" {
		t.Fatalf("call %+v: %v", call.Call, err)
	}
	writePackedFrame(t, host, 2, fmt.Sprintf(`{"type":"call_result","id":%q,"call_result":{"result":{"prompt":"fresh"}}}`, call.ID))
	got := readSegmentResult(t, host, "")
	options, _ := got.Result["_pigPromptOptions"].(map[string]any)
	result, _ := got.Result["_pigPromptResult"].(map[string]any)
	if got.Taken != 2 || options["appendSystemPrompt"] != "edited" || result["systemPrompt"] != "fresh" {
		t.Fatalf("got %+v", got)
	}
}

// segmentEvents is one event of each kind of segment, with the payload of a request for it.
var segmentEvents = map[string]string{
	"input":          `{"type":"input","text":"start","source":"interactive"}`,
	"message_update": `{"message":{}}`,
	"tool_call":      `{"type":"tool_call","input":{"text":""}}`,
}

// The host refreshes a member's state before each ordinary request, so a frame of any member of the cell that can change it ends the segment, whichever handler was running. A frame sent before the segment began does not.
func TestSegmentEndsAfterACallOfAnyMember(t *testing.T) {
	for event, args := range segmentEvents {
		for _, frame := range []string{"call", "notify", "widget"} {
			t.Run(event+"/"+frame, func(t *testing.T) {
				first, second := New("first"), New("second")
				quiet := func(Context, map[string]any) (any, error) { return nil, nil }
				first.OnEvent(event, quiet)
				second.OnEvent(event, func(Context, map[string]any) (any, error) {
					sent := make(chan struct{})
					go func() {
						defer close(sent)
						switch frame {
						case "call":
							_, _ = first.conn.beginCallFor("", "setThinkingLevel", nil)
						case "notify":
							_ = first.conn.notify("probe", nil)
						case "widget":
							_ = first.conn.pushWidget("probe", nil)
						}
					}()
					<-sent
					return nil, nil
				})
				second.OnEvent(event, quiet)
				host := segmentPair(t, first, second)
				request := func(id, tail string) segmentResult {
					writePackedFrame(t, host, 1, fmt.Sprintf(`{"type":"request","id":%q,"request":{"method":"event","event":%q,"handler_id":1,"args":%s,"segment":%s}}`, id, event, args, tail))
					for {
						route, env := readPackedFrame(t, host)
						if env.Response == nil {
							continue
						}
						var result segmentResult
						if err := json.Unmarshal(env.Response.Result, &result); err != nil || route != 1 || env.Response.Error != nil {
							t.Fatalf("response on %d: %+v %v", route, env.Response, err)
						}
						return result
					}
				}
				if got := request("r1", "[[2,1],[2,2]]"); got.Taken != 2 {
					t.Fatalf("the next handler ran on the state before the frame: %+v", got)
				}
				if got := request("r2", "[[2,2],[1,1]]"); got.Taken != 3 {
					t.Fatalf("an earlier frame ended the segment: %+v", got)
				}
			})
		}
	}
}

func TestSegmentEndsAfterALongHandler(t *testing.T) {
	for event, args := range segmentEvents {
		t.Run(event, func(t *testing.T) {
			first, second := New("first"), New("second")
			first.OnEvent(event, func(Context, map[string]any) (any, error) {
				time.Sleep(40 * time.Millisecond)
				return nil, nil
			})
			second.OnEvent(event, func(Context, map[string]any) (any, error) { return nil, nil })
			host := segmentPair(t, first, second)
			segmentClock = time.Now
			writePackedFrame(t, host, 1, fmt.Sprintf(`{"type":"request","id":"r1","request":{"method":"event","event":%q,"handler_id":1,"args":%s,"segment":[[2,1]]}}`, event, args))
			if got := readSegmentResult(t, host, ""); got.Taken != 1 {
				t.Fatalf("the next handler ran on the state before the wait: %+v", got)
			}
		})
	}
}

func editInput(text string) EventFunc {
	return func(_ Context, data map[string]any) (any, error) {
		data["input"].(map[string]any)["text"] = text
		return nil, nil
	}
}

func transformInput(text string) EventFunc {
	return func(Context, map[string]any) (any, error) {
		return map[string]string{"action": "transform", "text": text}, nil
	}
}

func TestSegmentLargeReplyLeavesAlone(t *testing.T) {
	for event, reply := range map[string]func(string) EventFunc{"tool_call": editInput, "input": transformInput} {
		t.Run(event, func(t *testing.T) {
			first, second := New("first"), New("second")
			first.OnEvent(event, reply(strings.Repeat("x", 1<<20+1)))
			first.OnEvent(event, reply(strings.Repeat("x", 1<<19)))
			second.OnEvent(event, func(Context, map[string]any) (any, error) { return nil, nil })
			host := segmentPair(t, first, second)
			for lead, taken := range []int{1, 2} {
				writePackedFrame(t, host, 1, fmt.Sprintf(`{"type":"request","id":"r","request":{"method":"event","event":%q,"handler_id":%d,"args":%s,"segment":[[2,1]]}}`, event, lead+1, segmentEvents[event]))
				if got := readSegmentResult(t, host, ""); got.Taken != taken || got.Result == nil {
					t.Fatalf("handler %d: %d taken, want %d", lead+1, got.Taken, taken)
				}
			}
		})
	}
}

// A reply that cannot be framed fails its own handler, as an ordinary request reports it, and keeps what the handlers before it left.
func TestSegmentReplyAboveTheFrameLimitFailsItsHandler(t *testing.T) {
	limit := segmentFrameLimit
	t.Cleanup(func() { segmentFrameLimit = limit })
	segmentFrameLimit = 4096
	long := strings.Repeat("x", segmentFrameLimit)
	first, second := New("first"), New("second")
	first.OnEvent("tool_call", editInput("kept"))
	first.OnEvent("input", transformInput("kept"))
	first.OnEvent("turn_start", func(Context, map[string]any) (any, error) { return nil, nil })
	second.OnEvent("tool_call", editInput(long))
	second.OnEvent("tool_call", func(Context, map[string]any) (any, error) { return map[string]string{"reason": long}, nil })
	second.OnEvent("tool_call", func(Context, map[string]any) (any, error) { return nil, errors.New(long) })
	second.OnEvent("input", transformInput(long))
	second.OnEvent("turn_start", func(_ Context, data map[string]any) (any, error) {
		data["added"] = long
		return nil, errors.New("after edit")
	})
	host := segmentPair(t, first, second)
	request := func(event string, lead, tail int) segmentResult {
		writePackedFrame(t, host, 1, fmt.Sprintf(`{"type":"request","id":"r","request":{"method":"event","event":%q,"handler_id":%d,"args":%s,"segment":[[2,%d]]}}`, event, lead, cmp.Or(segmentEvents[event], `{"turnIndex":1}`), tail))
		return readSegmentResult(t, host, "frame too large: ")
	}
	for tail := 1; tail <= 3; tail++ {
		got := request("tool_call", 1, tail)
		if input, _ := got.Result["_pigToolCallInput"].(map[string]any); got.Taken != 2 || input["text"] != "kept" {
			t.Errorf("tool_call %d: %+v", tail, got)
		}
	}
	if got := request("input", 2, 4); got.Taken != 2 || got.Result != nil || got.Prefix == nil || got.Prefix.Text != "kept" {
		t.Errorf("input: %+v", got)
	}
	if got := request("turn_start", 3, 5); got.Taken != 2 || got.Result != nil {
		t.Errorf("turn_start: %+v", got)
	}
}
