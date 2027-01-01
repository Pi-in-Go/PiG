package subprocess

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/agent"
	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
)

// sharedDelivery is one message_update frame an extension was sent, with the JSON the whole event encoded to when it was prepared.
type sharedDelivery struct {
	extension int
	prepared  preparedMessageUpdate
	whole     []byte
}

// The host prepares one message_update payload per publication and hands it to every subscribed extension (messageUpdateShare): with three extensions, each delta of a streamed response is prepared once. Each extension still holds the object the whole event encodes to when it receives it. When the partial publishes between two extensions' deliveries, as it does while an extension's handler awaits its process, the later extensions' payload is prepared again and carries the new state, as an unshared payload would.
func TestMessageUpdatePayloadIsSharedPerPublication(t *testing.T) {
	provider := ai.NewFauxProvider(ai.FauxConfig{})
	provider.SetResponses([]ai.FauxResponseStep{ai.FauxStaticStep(ai.FauxResponse{Content: []ai.FauxContentBlock{
		ai.FauxText(strings.Repeat("a response streamed in many chunks, <>&\u2028\u2029\n", 12)),
		ai.FauxToolCall("write", map[string]any{"path": "a.txt", "content": strings.Repeat("content streamed as arguments ", 8)}, nil),
	}})})
	share := &messageUpdateShare{}
	streams := []*messageUpdateStream{{}, {}, {}}
	conns := []*Conn{{}, {}, {}}
	lateConn := &Conn{}
	var deliveries []sharedDelivery
	var failure error
	fail := func(err error) {
		if failure == nil {
			failure = err
		}
	}
	// deliver prepares and sends the event's frame to extension index, recording it with the whole payload at this call.
	deliver := func(index int, event extension.MessageUpdateEvent) {
		prepared, inStream, err := streams[index].prepareShared(share, conns[index], event)
		if err != nil || !inStream {
			fail(fmt.Errorf("message_update was not prepared as a stream frame: %w", err))
			return
		}
		whole, err := json.Marshal(event)
		if err != nil {
			fail(err)
		}
		streams[index].sent(conns[index], prepared, nil)
		deliveries = append(deliveries, sharedDelivery{extension: index, prepared: prepared, whole: whole})
	}
	shared, interleaved := 0, false
	a, err := agent.NewAgent(agent.AgentOptions{
		Model: &ai.Model{ID: "faux-1", Provider: provider, ProviderMeta: ai.ProviderMetadata{API: "faux", ProviderID: "faux"}},
		DefaultStreamFn: func(ctx context.Context, model *ai.Model, transcript ai.TranscriptContext, options ai.StreamOptions) (*ai.AssistantMessageEventStream, error) {
			return model.Provider.Stream(ctx, transcript, options)
		},
		OnEvent: func(ev agent.AgentEvent) {
			update, ok := ev.(agent.MessageUpdateEvent)
			if !ok || failure != nil {
				return
			}
			event := extension.MessageUpdateEvent{Type: "message_update", Message: update.Message, AssistantMessageEvent: update.AssistantMessageEvent}
			if _, shareable := messageUpdateKeyOf(event); !shareable {
				return
			}
			before := share.prepared
			deliver(0, event)
			if _, isDelta := update.AssistantMessageEvent.(ai.TextDeltaEvent); isDelta && !interleaved {
				interleaved = true
				// The first extension's handler awaits its process: the provider runs and publishes before the next extension receives the event.
				_, seq := event.Message.Assistant.Publication()
				_ = agent.EventObservation(ev).AwaitExternal(func() error {
					for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
						if _, now := event.Message.Assistant.Publication(); now != seq {
							return nil
						}
					}
					fail(errors.New("the provider did not publish while the handler awaited"))
					return nil
				})
				deliver(1, event)
				deliver(2, event)
				if share.prepared != before+2 {
					fail(fmt.Errorf("a publication between deliveries: %d payloads prepared, want 2 (before and after it)", share.prepared-before))
				}
				last := len(deliveries) - 1
				if bytes.Equal(deliveries[last-2].whole, deliveries[last].whole) {
					fail(errors.New("the publication did not change the payload"))
				}
				return
			}
			deliver(1, event)
			deliver(2, event)
			if failure != nil {
				return
			}
			// A late subscriber needs a full keyframe even when the first subscribers received patches.
			late, ok, err := new(messageUpdateStream).prepareShared(share, lateConn, event)
			if err != nil || !ok || !bytes.Equal(late.args, deliveries[len(deliveries)-1].whole) {
				fail(fmt.Errorf("late subscriber's keyframe differs from the whole event: %s, %w", late.args, err))
			}
			if share.prepared != before+1 {
				fail(fmt.Errorf("subscribers prepared one publication %d times, want 1", share.prepared-before))
			}
			shared++
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Prompt(t.Context(), "go"); err != nil {
		t.Fatal(err)
	}
	if failure != nil {
		t.Fatal(failure)
	}
	if !interleaved || shared < 10 {
		t.Fatalf("the stream must share deltas and publish between deliveries: %d shared, interleaved %v", shared, interleaved)
	}
	held := make([]any, len(streams))
	heldSeq := make([]uint64, len(streams))
	for step, delivery := range deliveries {
		index, prepared := delivery.extension, delivery.prepared
		if prepared.args != nil {
			held[index] = decodeOrdered(t, prepared.args)
		} else {
			if prepared.stream.Base != heldSeq[index] {
				t.Fatalf("delivery %d: patch applies to %d, extension %d holds %d", step, prepared.stream.Base, index, heldSeq[index])
			}
			held[index] = applyOps(t, held[index], prepared.stream.Ops)
		}
		heldSeq[index] = prepared.stream.Seq
		if want := decodeOrdered(t, delivery.whole); !reflect.DeepEqual(held[index], want) {
			t.Fatalf("delivery %d: extension %d holds\n%s\nwant\n%s", step, index, dumpOrdered(held[index]), dumpOrdered(want))
		}
	}
}

// TestMessageUpdateShareMixedHistoryProperty checks that independently reconstructed per-subscriber frames match direct JSON across mixed live publication-backed streams and unshareable synthetic frozen events, with diverging subscribers, failed sends, connection changes, invalidations, length resets, Unicode, and long strings.
func TestMessageUpdateShareMixedHistoryProperty(t *testing.T) {
	const numSubs = 4
	errSend := errors.New("simulated send failure")
	scripts := streamScripts()
	var synthetic []updateStep
	for _, name := range slices.Sorted(maps.Keys(scripts)) {
		synthetic = append(synthetic, scripts[name]...)
	}

	type subState struct {
		stream       messageUpdateStream
		conn         *Conn
		held         any
		heldSeq      uint64
		needKeyframe bool
	}

	var keyframes, patches, appends, wholeFrames, failedSends, connChanges, invalidations int
	for seed := range uint64(3) {
		rng := rand.New(rand.NewPCG(seed+1, 429))
		share := &messageUpdateShare{}
		subs := make([]subState, numSubs)
		for i := range subs {
			subs[i].conn = &Conn{}
			subs[i].needKeyframe = true
		}

		deliver := func(event extension.MessageUpdateEvent) {
			var targets []int
			switch roll := rng.IntN(10); {
			case roll < 4:
				targets = []int{0, 1, 2, 3}
			case roll < 8:
				for i := range numSubs {
					if rng.IntN(2) == 0 {
						targets = append(targets, i)
					}
				}
			default:
				targets = []int{rng.IntN(numSubs)}
			}
			if len(targets) == 0 {
				targets = []int{rng.IntN(numSubs)}
			}

			for _, i := range targets {
				sub := &subs[i]
				switch rng.IntN(16) {
				case 0:
					sub.stream.invalidate()
					sub.needKeyframe = true
					invalidations++
				case 1:
					sub.conn = &Conn{}
					sub.held, sub.heldSeq, sub.needKeyframe = nil, 0, true
					connChanges++
				}

				whole, err := json.Marshal(event)
				if err != nil {
					t.Fatal(err)
				}
				req := RequestPayload{Method: "event", Event: "message_update"}
				order := sendOrder{
					msgStream:   &sub.stream,
					msgShare:    share,
					msgConn:     sub.conn,
					msgUpdate:   event,
					msgRequest:  &req,
					msgOriginal: event,
				}
				if err := order.prepareMessageUpdate(); err != nil {
					t.Fatal(err)
				}
				if req.Stream == nil {
					if order.msgPrepared.stream != nil || len(req.Args) == 0 {
						t.Fatalf("seed %d ext %d: whole-event fallback returned invalid frame (stream=%v args=%d)", seed, i, order.msgPrepared.stream != nil, len(req.Args))
					}
					if got, want := decodeOrdered(t, req.Args), decodeOrdered(t, whole); !reflect.DeepEqual(got, want) {
						t.Fatalf("seed %d ext %d: whole-event fallback differs from direct JSON\ngot: %s\nwant: %s", seed, i, dumpOrdered(got), dumpOrdered(want))
					}
					wholeFrames++
					continue
				}
				if rng.IntN(10) == 0 {
					sub.stream.sent(sub.conn, order.msgPrepared, errSend)
					sub.needKeyframe = true
					failedSends++
					continue
				}
				sub.stream.sent(sub.conn, order.msgPrepared, nil)
				if sub.needKeyframe && (len(req.Args) == 0 || req.Stream.Base != 0) {
					t.Fatalf("seed %d ext %d: expected keyframe, got args=%v base=%d", seed, i, len(req.Args) != 0, req.Stream.Base)
				}
				if len(req.Args) != 0 {
					if req.Stream.Base != 0 || len(req.Stream.Ops) != 0 {
						t.Fatalf("seed %d ext %d: keyframe has base=%d ops=%d, want 0", seed, i, req.Stream.Base, len(req.Stream.Ops))
					}
					sub.held = decodeOrdered(t, req.Args)
					keyframes++
				} else {
					if req.Stream.Base != sub.heldSeq {
						t.Fatalf("seed %d ext %d: patch base %d, subscriber holds %d", seed, i, req.Stream.Base, sub.heldSeq)
					}
					if bytes.Contains(req.Stream.Ops, []byte(`"op":"append"`)) {
						appends++
					}
					sub.held = applyOps(t, sub.held, req.Stream.Ops)
					patches++
				}
				sub.heldSeq = req.Stream.Seq
				sub.needKeyframe = false
				if want := decodeOrdered(t, whole); !reflect.DeepEqual(sub.held, want) {
					t.Fatalf("seed %d ext %d: reconstructed payload differs from direct JSON\nops: %s\nheld: %s\nwant: %s", seed, i, req.Stream.Ops, dumpOrdered(sub.held), dumpOrdered(want))
				}
			}
		}

		synthIdx := 0
		runTurn := func(blocks []ai.FauxContentBlock) {
			provider := ai.NewFauxProvider(ai.FauxConfig{TokenSize: &ai.FauxTokenSize{Min: new(4), Max: new(4)}})
			provider.SetResponses([]ai.FauxResponseStep{ai.FauxStaticStep(ai.FauxResponse{Content: blocks})})
			a, err := agent.NewAgent(agent.AgentOptions{
				Model: &ai.Model{ID: "faux-1", Provider: provider, ProviderMeta: ai.ProviderMetadata{API: "faux", ProviderID: "faux"}},
				DefaultStreamFn: func(ctx context.Context, model *ai.Model, transcript ai.TranscriptContext, options ai.StreamOptions) (*ai.AssistantMessageEventStream, error) {
					return model.Provider.Stream(ctx, transcript, options)
				},
				OnEvent: func(ev agent.AgentEvent) {
					update, ok := ev.(agent.MessageUpdateEvent)
					if !ok {
						return
					}
					deliver(extension.MessageUpdateEvent{Type: "message_update", Message: update.Message, AssistantMessageEvent: update.AssistantMessageEvent})
					if synthIdx < len(synthetic) && rng.IntN(2) == 0 {
						step := synthetic[synthIdx]
						synthIdx++
						deliver(assistantEvent(step.message, step.event))
					}
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := a.Prompt(t.Context(), "go"); err != nil {
				t.Fatal(err)
			}
		}

		runTurn([]ai.FauxContentBlock{
			ai.FauxThinking(strings.Repeat("thinking 漢字 é <>& ", 6)),
			ai.FauxText(strings.Repeat("streamed response ö✓ 🙂 <>&\u2028\u2029\n", 8)),
			ai.FauxToolCall("write", map[string]any{"path": "a.txt", "content": strings.Repeat("tool-arg-漢字-", 8)}, &ai.FauxToolCallOptions{ID: "call_1"}),
		})
		runTurn([]ai.FauxContentBlock{
			ai.FauxText("short reset é " + strings.Repeat("second turn 🙂 漢字 ", 6)),
		})
		for ; synthIdx < len(synthetic); synthIdx++ {
			step := synthetic[synthIdx]
			deliver(assistantEvent(step.message, step.event))
		}
	}

	if keyframes == 0 || patches == 0 || appends == 0 || wholeFrames == 0 || failedSends == 0 || connChanges == 0 || invalidations == 0 {
		t.Fatalf("property run missed scenarios: keyframes=%d patches=%d appends=%d whole=%d failedSend=%d connChange=%d invalidation=%d",
			keyframes, patches, appends, wholeFrames, failedSends, connChanges, invalidations)
	}
}

// BenchmarkMessageUpdateExtensions prepares the message_update frames of a streamed response for n extensions, with the host's share and without it (each extension preparing its own payload, as before the share). The events are retained live views of a finished stream, so each is prepared at one publication.
//
// The response streams in chunks of four tokens. The faux provider draws the size of each chunk between tokenSize.min and tokenSize.max (3 and 5 unless set), so with the default the number of events, and every count with it, differed from run to run (14,842 to 15,880 allocations for one extension in five runs).
func BenchmarkMessageUpdateExtensions(b *testing.B) {
	provider := ai.NewFauxProvider(ai.FauxConfig{TokenSize: &ai.FauxTokenSize{Min: new(4), Max: new(4)}})
	provider.SetResponses([]ai.FauxResponseStep{ai.FauxStaticStep(ai.FauxResponse{Content: []ai.FauxContentBlock{
		ai.FauxText(strings.Repeat("a response streamed in many chunks, ", 40)),
		ai.FauxToolCall("write", map[string]any{"path": "a.txt", "content": strings.Repeat("content streamed as arguments ", 40)}, nil),
	}})})
	var events []extension.MessageUpdateEvent
	a, err := agent.NewAgent(agent.AgentOptions{
		Model: &ai.Model{ID: "faux-1", Provider: provider, ProviderMeta: ai.ProviderMetadata{API: "faux", ProviderID: "faux"}},
		DefaultStreamFn: func(ctx context.Context, model *ai.Model, transcript ai.TranscriptContext, options ai.StreamOptions) (*ai.AssistantMessageEventStream, error) {
			return model.Provider.Stream(ctx, transcript, options)
		},
		OnEvent: func(ev agent.AgentEvent) {
			if update, ok := ev.(agent.MessageUpdateEvent); ok {
				events = append(events, extension.MessageUpdateEvent{Type: "message_update", Message: update.Message, AssistantMessageEvent: update.AssistantMessageEvent})
			}
		},
	})
	if err != nil {
		b.Fatal(err)
	}
	if err := a.Prompt(b.Context(), "go"); err != nil {
		b.Fatal(err)
	}
	for _, n := range []int{1, 3, 10} {
		for _, shared := range []bool{false, true} {
			b.Run(fmt.Sprintf("extensions=%d/shared=%v", n, shared), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					var share *messageUpdateShare
					if shared {
						share = &messageUpdateShare{}
					}
					streams, conns := make([]messageUpdateStream, n), make([]Conn, n)
					for _, event := range events {
						for index := range n {
							prepared, _, err := streams[index].prepareShared(share, &conns[index], event)
							if err != nil {
								b.Fatal(err)
							}
							streams[index].sent(&conns[index], prepared, nil)
						}
					}
				}
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*len(events)), "ns/delta")
			})
		}
	}
}
