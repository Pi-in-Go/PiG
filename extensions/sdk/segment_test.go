package sdk

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

// Start real logical connections. Answer an ordinary request on each before offering a segment, so its eligibility does not depend on when its goroutine applies ready.
func segmentPair(t *testing.T, first, second *Extension) net.Conn {
	t.Helper()
	path, accepted := listenForReport(t)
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
