package subprocess

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/agent"
	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

func newBenchUIBridge() *UIBridge {
	b := NewUIBridge(func() {})
	settings := json.RawMessage(`{"defaultProvider":"anthropic","defaultModel":"claude-sonnet","quietStartup":true,"theme":"dark"}`)
	commands := []CommandInfo{{Name: "help", Description: "Show help"}, {Name: "compact", Description: "Compact context"}}
	modelInfo := json.RawMessage(`{"provider":"anthropic","id":"claude-sonnet","name":"Claude Sonnet"}`)
	statuses := map[string]string{"tokens": "1.2k/s", "branch": "main"}
	sessionInfo := json.RawMessage(`{"id":"sess-bench","cwd":"/work"}`)
	b.SetHostAction("getSettingsJSON", func() json.RawMessage { return settings })
	b.SetHostAction("getCommands", func() []CommandInfo { return commands })
	b.SetHostAction("getCommandsVersion", func() uint64 { return 1 })
	b.SetHostAction("getThinkingLevel", func() string { return "medium" })
	b.SetHostAction("getModelInfo", func() json.RawMessage { return modelInfo })
	b.SetHostAction("getModelKey", func() any { return "anthropic/claude-sonnet" })
	b.SetHostAction("getSessionID", func() string { return "sess-bench" })
	b.SetHostAction("getSessionName", func() string { return "bench-session" })
	b.SetHostAction("getSessionFile", func() string { return "" })
	b.SetHostAction("getLeafID", func() string { return "leaf-1" })
	b.SetHostAction("sessionRead", func(op string, _ json.RawMessage) (any, error) {
		if op == "info" {
			return sessionInfo, nil
		}
		return nil, nil
	})
	b.SetHostAction("isIdle", func() bool { return false })
	b.SetHostAction("isProjectTrusted", func() bool { return true })
	b.SetHostAction("getGitBranch", func() string { return "main" })
	b.SetHostAction("getExtensionStatuses", func() map[string]string { return statuses })
	b.SetHostAction("getAvailableProviderCount", func() int { return 3 })
	return b
}

func newBenchMessageUpdateHost(b *testing.B, subscribers int) (*Host, []*managedExt, []extension.HandlerFn) {
	b.Helper()
	host := NewHost(b.TempDir())
	host.SetUIBridge(newBenchUIBridge())
	b.Cleanup(func() { host.Shutdown("bench done") })

	managed := make([]*managedExt, subscribers)
	handlers := make([]extension.HandlerFn, subscribers)
	for i := range subscribers {
		name := fmt.Sprintf("sub-%d", i)
		hostEnd, peerEnd := loopbackPair(b)
		echoPeer(b, peerEnd)
		conn := NewConn(name, hostEnd)
		conn.Start(b.Context())
		b.Cleanup(func() { _ = conn.Close("bench done") })
		me := &managedExt{
			config: ExtConfig{Name: name, Enabled: true},
			host:   host,
		}
		me.conn.Store(conn)
		me.registered.Store(&registeredState{})
		host.mu.Lock()
		host.exts[name] = me
		host.mu.Unlock()
		managed[i] = me
		handlers[i] = me.makeEventHandler("message_update", 0)
	}
	return host, managed, handlers
}

func nextBenchMessageUpdate(buf *strings.Builder, chunk string) extension.MessageUpdateEvent {
	// Reset periodically so the benchmark measures steady-state streamed deltas rather than unbounded memory growth.
	if buf.Len() >= 8192 {
		buf.Reset()
		buf.WriteString(strings.Repeat("lorem ipsum dolor sit amet, ", 4))
	}
	buf.WriteString(chunk)
	text := buf.String()
	partial := &ai.AssistantMessage{
		API:        "anthropic-messages",
		Provider:   "anthropic",
		Model:      "claude-sonnet",
		Content:    []ai.AssistantContentBlock{ai.TextContent{Text: text}},
		StopReason: ai.StopReasonStop,
		Timestamp:  1700000000000,
	}
	msg := &agent.AssistantMessage{
		Role:       "assistant",
		API:        partial.API,
		Provider:   partial.Provider,
		Content:    partial.Content,
		StopReason: partial.StopReason,
		Timestamp:  partial.Timestamp,
	}
	return extension.MessageUpdateEvent{
		Type:                  "message_update",
		Message:               agent.AgentMessage{Assistant: msg},
		AssistantMessageEvent: ai.TextDeltaEvent{ContentIndex: 0, Delta: chunk, Partial: partial},
	}
}

func nextBenchMessageUpdateOptional(buf *strings.Builder, chunk string) extension.MessageUpdateEvent {
	ev := nextBenchMessageUpdate(buf, chunk)
	usage := func() ai.Usage {
		u := ai.Usage{Input: 1200, Output: 85, CacheRead: 400, CacheWrite: 200, TotalTokens: 1885,
			CacheWrite1h: new(0), Reasoning: new(32), ImageOutput: new(0), Cost: ai.UsageCost{TotalFromProvider: new(false)}}
		u.SetSplitsAfterCost(true)
		return u
	}

	partial := ev.AssistantMessageEvent.(ai.TextDeltaEvent).Partial
	partial.Usage = usage()
	partial.DurationMs = new(int64(125))
	partial.EndTurn = new(false)

	msg := ev.Message.Assistant
	msg.Usage = new(usage())
	msg.DurationMs = new(int64(125))
	msg.EndTurn = new(false)
	return ev
}

// BenchmarkMessageUpdateDispatch measures the host-side dispatch cost of a
// streamed message_update event (state sync, delta preparation, envelope
// encoding, and socket round-trip against a zero-allocation echo peer).
func BenchmarkMessageUpdateDispatch(b *testing.B) {
	const chunk = "dolor sit "

	b.Run("OneSubscriber", func(b *testing.B) {
		_, _, handlers := newBenchMessageUpdateHost(b, 1)
		ctx := context.Background()
		var buf strings.Builder
		buf.WriteString(strings.Repeat("lorem ipsum dolor sit amet, ", 4))
		// Warm up initial state push and keyframe.
		for range 2 {
			if _, err := handlers[0](nextBenchMessageUpdate(&buf, chunk), ctx); err != nil {
				b.Fatal(err)
			}
		}
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			if _, err := handlers[0](nextBenchMessageUpdate(&buf, chunk), ctx); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("FourSubscribers", func(b *testing.B) {
		_, _, handlers := newBenchMessageUpdateHost(b, 4)
		ctx := context.Background()
		var buf strings.Builder
		buf.WriteString(strings.Repeat("lorem ipsum dolor sit amet, ", 4))
		for range 2 {
			ev := nextBenchMessageUpdate(&buf, chunk)
			for _, h := range handlers {
				if _, err := h(ev, ctx); err != nil {
					b.Fatal(err)
				}
			}
		}
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			ev := nextBenchMessageUpdate(&buf, chunk)
			for _, h := range handlers {
				if _, err := h(ev, ctx); err != nil {
					b.Fatal(err)
				}
			}
		}
	})

	b.Run("PushStateUnchanged", func(b *testing.B) {
		host, managed, _ := newBenchMessageUpdateHost(b, 1)
		ctx := context.Background()
		me := managed[0]
		conn := me.connection()
		if err := host.pushStateTo(ctx, me, conn); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			if err := host.pushStateTo(ctx, me, conn); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("DeltaPrepare1", func(b *testing.B) {
		stream := &messageUpdateStream{}
		conn := &Conn{}
		var buf strings.Builder
		buf.WriteString(strings.Repeat("lorem ipsum dolor sit amet, ", 4))
		for range 2 {
			prepared, ok, err := stream.prepare(conn, nextBenchMessageUpdate(&buf, chunk))
			if err != nil || !ok {
				b.Fatalf("warmup failed: ok=%v err=%v", ok, err)
			}
			stream.sent(conn, prepared, nil)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			prepared, ok, err := stream.prepare(conn, nextBenchMessageUpdate(&buf, chunk))
			if err != nil || !ok {
				b.Fatalf("prepare failed: ok=%v err=%v", ok, err)
			}
			stream.sent(conn, prepared, nil)
		}
	})

	b.Run("DeltaPrepare4", func(b *testing.B) {
		share := &messageUpdateShare{}
		streams := []*messageUpdateStream{{}, {}, {}, {}}
		conns := []*Conn{{}, {}, {}, {}}
		var buf strings.Builder
		buf.WriteString(strings.Repeat("lorem ipsum dolor sit amet, ", 4))
		for range 2 {
			ev := nextBenchMessageUpdate(&buf, chunk)
			for i := range streams {
				prepared, ok, err := streams[i].prepareShared(share, conns[i], ev)
				if err != nil || !ok {
					b.Fatalf("warmup failed: ok=%v err=%v", ok, err)
				}
				streams[i].sent(conns[i], prepared, nil)
			}
		}
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			ev := nextBenchMessageUpdate(&buf, chunk)
			for i := range streams {
				prepared, ok, err := streams[i].prepareShared(share, conns[i], ev)
				if err != nil || !ok {
					b.Fatalf("prepare failed: ok=%v err=%v", ok, err)
				}
				streams[i].sent(conns[i], prepared, nil)
			}
		}
	})

	b.Run("DeltaPrepare1OptionalMetadata", func(b *testing.B) {
		stream := &messageUpdateStream{}
		conn := &Conn{}
		var buf strings.Builder
		buf.WriteString(strings.Repeat("lorem ipsum dolor sit amet, ", 4))
		for range 2 {
			prepared, ok, err := stream.prepare(conn, nextBenchMessageUpdateOptional(&buf, chunk))
			if err != nil || !ok {
				b.Fatalf("warmup failed: ok=%v err=%v", ok, err)
			}
			stream.sent(conn, prepared, nil)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			prepared, ok, err := stream.prepare(conn, nextBenchMessageUpdateOptional(&buf, chunk))
			if err != nil || !ok {
				b.Fatalf("prepare failed: ok=%v err=%v", ok, err)
			}
			stream.sent(conn, prepared, nil)
		}
	})
}

// BenchmarkMessageUpdateShareDelivery measures a live turn or a single frozen update, excluding the socket. Payload bytes count the keyframe or patch, not the request envelope.
func BenchmarkMessageUpdateShareDelivery(b *testing.B) {
	step := ai.FauxStaticStep(ai.FauxResponse{Content: []ai.FauxContentBlock{
		ai.FauxText(strings.Repeat("lorem ipsum dolor sit amet, ", 24)),
		ai.FauxToolCall("write", map[string]any{"path": "a.txt", "content": strings.Repeat("content streamed as arguments ", 24)}, &ai.FauxToolCallOptions{ID: "bench_call_1"}),
	}})

	deliver := func(b *testing.B, share *messageUpdateShare, streams []messageUpdateStream, conns []Conn, event extension.MessageUpdateEvent) (payloadBytes, frames int) {
		var original any = event
		for i := range streams {
			req := RequestPayload{Method: "event", Event: "message_update"}
			order := sendOrder{
				msgStream:   &streams[i],
				msgShare:    share,
				msgConn:     &conns[i],
				msgUpdate:   event,
				msgRequest:  &req,
				msgOriginal: original,
			}
			if err := order.prepareMessageUpdate(); err != nil {
				b.Fatal(err)
			}
			if req.Stream == nil {
				b.Fatal("expected streamed message_update frame")
			}
			streams[i].sent(&conns[i], order.msgPrepared, nil)
			payloadBytes += len(req.Args) + len(req.Stream.Ops)
			frames++
		}
		return payloadBytes, frames
	}

	for _, consumers := range []int{1, 4} {
		b.Run(fmt.Sprintf("Shareable/Consumers=%d", consumers), func(b *testing.B) {
			provider := ai.NewFauxProvider(ai.FauxConfig{TokenSize: &ai.FauxTokenSize{Min: new(4), Max: new(4)}})
			var share *messageUpdateShare
			var streams []messageUpdateStream
			var conns []Conn
			var deltas, payloadBytes, frames int
			opts := agent.AgentOptions{
				Model: &ai.Model{ID: "faux-1", Provider: provider, ProviderMeta: ai.ProviderMetadata{API: "faux", ProviderID: "faux"}},
				DefaultStreamFn: func(ctx context.Context, model *ai.Model, transcript ai.TranscriptContext, options ai.StreamOptions) (*ai.AssistantMessageEventStream, error) {
					return model.Provider.Stream(ctx, transcript, options)
				},
				OnEvent: func(ev agent.AgentEvent) {
					update, ok := ev.(agent.MessageUpdateEvent)
					if !ok {
						return
					}
					event := extension.MessageUpdateEvent{Type: "message_update", Message: update.Message, AssistantMessageEvent: update.AssistantMessageEvent}
					wb, fr := deliver(b, share, streams, conns, event)
					payloadBytes += wb
					frames += fr
					deltas++
				},
			}
			b.ReportAllocs()
			for b.Loop() {
				share = &messageUpdateShare{}
				streams, conns = make([]messageUpdateStream, consumers), make([]Conn, consumers)
				provider.SetResponses([]ai.FauxResponseStep{step})
				a, err := agent.NewAgent(opts)
				if err != nil {
					b.Fatal(err)
				}
				if err := a.Prompt(b.Context(), "go"); err != nil {
					b.Fatal(err)
				}
			}
			if deltas == 0 || payloadBytes == 0 || frames == 0 {
				b.Fatal("benchmark produced no deliveries")
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(deltas), "ns/delta")
			b.ReportMetric(float64(payloadBytes)/float64(b.N), "payload-B/turn")
			b.ReportMetric(float64(frames)/float64(b.N), "frames/turn")
		})

		b.Run(fmt.Sprintf("Unshareable/Consumers=%d", consumers), func(b *testing.B) {
			const chunk = "dolor sit "
			share := &messageUpdateShare{}
			streams, conns := make([]messageUpdateStream, consumers), make([]Conn, consumers)
			var buf strings.Builder
			buf.WriteString(strings.Repeat("lorem ipsum dolor sit amet, ", 4))
			for range 2 {
				deliver(b, share, streams, conns, nextBenchMessageUpdate(&buf, chunk))
			}
			var deltas, payloadBytes, frames int
			b.ReportAllocs()
			for b.Loop() {
				wb, fr := deliver(b, share, streams, conns, nextBenchMessageUpdate(&buf, chunk))
				payloadBytes += wb
				frames += fr
				deltas++
			}
			if deltas == 0 || payloadBytes == 0 || frames == 0 {
				b.Fatal("benchmark produced no deliveries")
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(deltas), "ns/delta")
			b.ReportMetric(float64(payloadBytes)/float64(deltas), "payload-B/update")
			b.ReportMetric(float64(frames)/float64(deltas), "frames/update")
		})
	}
}
