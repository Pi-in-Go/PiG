package coding

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/MichaelKinsy/PiG/ai"
	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/coding/extension/host/subprocess"
)

func TestSessionQueueRemoveAndClearViaExtensionBridge(t *testing.T) {
	waiting := createQueueWaitingHarness(t, extension.Extension{})
	h := waiting.h
	waiting.setResponses(fauxToolCall("wait"), fauxReply("done", ai.StopReasonStop, 0))
	<-waiting.waitForToolStart
	defer func() {
		waiting.releaseToolExecution()
		waiting.join()
	}()
	bridge := subprocess.NewUIBridge(func() {})
	BindSessionExtensionActions(nil, bridge, func() *Session { return h.session }, extension.ContextActions{}, nil)

	h.session.QueueSteer("s0", nil)
	h.session.QueueSteer("s1", nil)
	h.session.QueueFollowUp("f0", nil)
	h.session.QueueFollowUp("f1", nil)

	readQueue := func(method string) []string {
		res, err := bridge.HandleCall("ext", &subprocess.CallPayload{Method: method})
		if err != nil || res.Error != nil {
			t.Fatalf("%s: %v / %+v", method, err, res)
		}
		var out struct {
			Messages []string `json:"messages"`
		}
		if err := json.Unmarshal(res.Result, &out); err != nil {
			t.Fatal(err)
		}
		return out.Messages
	}
	if got := readQueue("getSteeringMessages"); !slices.Equal(got, []string{"s0", "s1"}) {
		t.Fatalf("steering = %v, want [s0 s1]", got)
	}
	if got := readQueue("getFollowUpMessages"); !slices.Equal(got, []string{"f0", "f1"}) {
		t.Fatalf("followUp = %v, want [f0 f1]", got)
	}

	res, err := bridge.HandleCall("ext", &subprocess.CallPayload{Method: "removeSteeringMessage", Args: json.RawMessage(`{"index":0}`)})
	if err != nil || res.Error != nil {
		t.Fatalf("removeSteeringMessage: %v / %+v", err, res)
	}
	if got := readQueue("getSteeringMessages"); !slices.Equal(got, []string{"s1"}) {
		t.Fatalf("steering after remove = %v, want [s1]", got)
	}
	res, err = bridge.HandleCall("ext", &subprocess.CallPayload{Method: "removeFollowUpMessage", Args: json.RawMessage(`{"index":1}`)})
	if err != nil || res.Error != nil {
		t.Fatalf("removeFollowUpMessage: %v / %+v", err, res)
	}
	if got := readQueue("getFollowUpMessages"); !slices.Equal(got, []string{"f0"}) {
		t.Fatalf("followUp after remove = %v, want [f0]", got)
	}

	if _, err := bridge.HandleCall("ext", &subprocess.CallPayload{Method: "clearSteeringQueue"}); err != nil {
		t.Fatal(err)
	}
	if got := readQueue("getSteeringMessages"); len(got) != 0 {
		t.Fatalf("steering after clear = %v, want empty", got)
	}
	if got := readQueue("getFollowUpMessages"); !slices.Equal(got, []string{"f0"}) {
		t.Fatalf("followUp after clearSteeringQueue = %v, want [f0]", got)
	}
	if _, err := bridge.HandleCall("ext", &subprocess.CallPayload{Method: "clearFollowUpQueue"}); err != nil {
		t.Fatal(err)
	}
	if got := readQueue("getFollowUpMessages"); len(got) != 0 {
		t.Fatalf("followUp after clear = %v, want empty", got)
	}

	// ServiceTier & RunMaxTurns via BindSessionExtensionActions.
	if _, err := bridge.HandleCall("ext", &subprocess.CallPayload{Method: "setServiceTier", Args: json.RawMessage(`{"serviceTier":"flex"}`)}); err != nil {
		t.Fatal(err)
	}
	if got := h.session.ServiceTier(); got != "flex" {
		t.Fatalf("session.ServiceTier = %q, want flex", got)
	}
	if _, err := bridge.HandleCall("ext", &subprocess.CallPayload{Method: "setRunMaxTurns", Args: json.RawMessage(`{"maxTurns":4}`)}); err != nil {
		t.Fatal(err)
	}
	if got := h.session.RunMaxTurns(); got != 4 {
		t.Fatalf("session.RunMaxTurns = %d, want 4", got)
	}
}
