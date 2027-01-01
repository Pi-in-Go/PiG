package durable_test

import (
	"context"
	"testing"

	"github.com/Pi-in-Go/PiG/durable"
)

func TestSessionIDContext(t *testing.T) {
	var nilCtx context.Context
	if id, ok := durable.SessionIDFromContext(nilCtx); ok || id != "" {
		t.Fatalf("nil context = %q, %v; want empty, false", id, ok)
	}
	if id, ok := durable.SessionIDFromContext(context.Background()); ok || id != "" {
		t.Fatalf("background = %q, %v; want empty, false", id, ok)
	}
	if id, ok := durable.SessionIDFromContext(durable.WithSessionID(context.Background(), "")); ok || id != "" {
		t.Fatalf("empty session id = %q, %v; want empty, false", id, ok)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	bound := durable.WithSessionID(canceled, "s2")
	if id, ok := durable.SessionIDFromContext(bound); !ok || id != "s2" {
		t.Fatalf("bound canceled context = %q, %v; want s2, true", id, ok)
	}
	if bound.Err() != context.Canceled {
		t.Fatalf("bound canceled context Err = %v, want context.Canceled", bound.Err())
	}
}
