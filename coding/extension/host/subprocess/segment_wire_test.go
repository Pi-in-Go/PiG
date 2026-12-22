package subprocess

import (
	"bytes"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension/internal/eventsegment"
	"github.com/Pi-in-Go/PiG/internal/jsonopts"
)

func TestSegmentWireKeepsRepeatedOwnersAndSurrogates(t *testing.T) {
	steps := segmentDispatch{
		{Route: &eventsegment.Route{Stream: 4, HandlerID: 0}},
		{Route: &eventsegment.Route{Stream: 4, HandlerID: 9}},
		{Route: &eventsegment.Route{Stream: 6, HandlerID: 1}},
	}
	for _, args := range []string{`{"text":"hello"}`, `{"text":"\ud800"}`} {
		frame, err := encodeFrame(&Envelope{Type: MsgRequest, ID: "r1", Request: &RequestPayload{Method: "event", Event: "input", Args: []byte(args), Segment: &steps}})
		if err != nil {
			t.Fatal(err)
		}
		var observed Envelope
		err = json.Unmarshal(frame.payload(), &observed)
		if err != nil || observed.Request == nil || !bytes.Equal(observed.Request.Args, []byte(args)) || !bytes.Contains(frame.payload(), []byte(`"segment":[[4,0],[4,9],[6,1]]`)) {
			t.Fatalf("observed %q: %v", frame.payload(), err)
		}
		frame.release()
	}
	var got segmentReply
	body := []byte(`{"result":{"text":"\ud800"},"extra":[1,{}],"prefix":{"text":"prefix"},"taken":3}`)
	if err := jsonv2.Unmarshal(body, &got, jsonopts.Parse); err != nil {
		t.Fatal(err)
	}
	clear(body)
	if got.Taken != 3 || string(got.Result) != `{"text":"\ud800"}` || string(got.Prefix) != `{"text":"prefix"}` {
		t.Fatalf("lost reply: %+v", got)
	}
	for _, invalid := range []string{`null`, `{"taken":1.5}`, `{"taken":"1"}`, `{"taken":0}`, `{"taken":-1}`, `{"taken":9223372036854775808}`} {
		if err := jsonv2.Unmarshal([]byte(invalid), new(segmentReply), jsonopts.Parse); err == nil {
			t.Errorf("accepted invalid consumed count: %s", invalid)
		}
	}
}

func TestSegmentMemberPromotionIsScopedAndCannotResurrect(t *testing.T) {
	var registry segmentRegistry
	first, second := NewConn("one", nil), NewConn("two", nil)
	stream := &cellStream{id: 2, owner: second}
	env := &Envelope{ID: "r7", Request: &RequestPayload{Method: "event", Event: "input", Segment: &segmentDispatch{
		{Route: &eventsegment.Route{Stream: 1, Connection: first}},
		{Route: &eventsegment.Route{Stream: 2, Connection: second}},
	}}}
	flight := registry.begin(&cellStream{id: 1, owner: first}, t.Context(), env, make(chan *Envelope, 1))
	if err := registry.promote(stream, "s1:r7:1"); err == nil {
		t.Fatal("accepted sibling ID")
	}
	if err := registry.promote(stream, "s1:r7:2"); err != nil {
		t.Fatal(err)
	}
	if event, ok := second.requestEvent("s1:r7:2"); !ok || event != "input" {
		t.Fatalf("promoted event: %q, %v", event, ok)
	}
	if err := registry.promote(stream, "s1:r7:2"); err == nil {
		t.Fatal("duplicate member promotion")
	}
	registry.finish(flight, false)
	if err := registry.promote(stream, "s1:r7:2"); err != nil {
		t.Fatal(err)
	}
	if _, ok := second.requestEvent("s1:r7:2"); ok {
		t.Fatal("cancelled request resurrected")
	}
}
