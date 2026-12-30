package ai

import (
	"slices"
	"strings"
	"testing"
)

func TestSSEDecoderCommentOnlyKeepaliveResetsRaw(t *testing.T) {
	t.Run("keepalive comments before event do not leak into Event.Raw", func(t *testing.T) {
		var sb strings.Builder
		for range 100 {
			sb.WriteString(": keepalive\n\n")
		}
		sb.WriteString("event: ping\ndata: ok\n\n")

		dec := newSSEDecoder(strings.NewReader(sb.String()))
		if !dec.Next() {
			t.Fatalf("expected event, err=%v", dec.Err())
		}
		ev := dec.Event()
		if ev.Event != "ping" || ev.Data != "ok" {
			t.Fatalf("got event=(%q, %q), want (ping, ok)", ev.Event, ev.Data)
		}
		wantRaw := []string{"event: ping", "data: ok"}
		if !slices.Equal(ev.Raw, wantRaw) {
			t.Fatalf("Event.Raw has %d lines (%q), want %q", len(ev.Raw), ev.Raw, wantRaw)
		}
		if dec.Next() {
			t.Fatalf("unexpected second event: %+v", dec.Event())
		}
	})

	t.Run("comment-only stream does not accumulate raw slice", func(t *testing.T) {
		var sb strings.Builder
		for range 500 {
			sb.WriteString(": keepalive\n\n")
		}

		dec := newSSEDecoder(strings.NewReader(sb.String()))
		if dec.Next() {
			t.Fatalf("unexpected event from comment-only stream: %+v", dec.Event())
		}
		if dec.Err() != nil {
			t.Fatalf("unexpected error: %v", dec.Err())
		}
		if len(dec.raw) != 0 {
			t.Fatalf("len(dec.raw) = %d, want 0 after comment-only keepalive blocks", len(dec.raw))
		}
		if cap(dec.raw) > 4 {
			t.Fatalf("cap(dec.raw) = %d, want <= 4 (raw grew across keepalive blocks)", cap(dec.raw))
		}
	})
}
