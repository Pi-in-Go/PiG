package inproc

import (
	"context"
	"reflect"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
)

func TestNestedNotificationKeepsOuterSubscriptions(t *testing.T) {
	var ext extension.Extension
	var runner *Runner
	var calls []string
	event := extension.AgentStartEvent{Type: "agent_start"}
	record := func(name string) extension.HandlerFn {
		return func(...any) (any, error) {
			calls = append(calls, name)
			return nil, nil
		}
	}
	ext.AddEventHandler(event.Type, 1, func(...any) (any, error) {
		ext.RemoveEventHandler(event.Type, 1)
		ext.RemoveEventHandler(event.Type, 2)
		ext.AddEventHandler(event.Type, 3, record("nested"))
		return runner.Emit(t.Context(), event)
	})
	ext.AddEventHandler(event.Type, 2, record("outer"))
	runner = NewRunner([]extension.Extension{ext}, t.TempDir())
	if _, err := runner.Emit(t.Context(), event); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, []string{"nested", "outer"}) {
		t.Fatalf("nested notification changed the outer snapshot: %v", calls)
	}
}

func TestEventSubscriptionChangesApplyToNextDispatchSnapshot(t *testing.T) {
	var calls []string
	ext := extension.Extension{
		Name:     "dynamic-events",
		Handlers: map[string][]extension.HandlerFn{},
	}
	ext.InitializeEventHandlers()

	var removeSecond func()
	first := func(...any) (any, error) {
		calls = append(calls, "first")
		removeSecond()
		ext.AddEventHandler("session_start", 3, func(...any) (any, error) {
			calls = append(calls, "third")
			return nil, nil
		})
		return nil, nil
	}
	second := func(...any) (any, error) {
		calls = append(calls, "second")
		return nil, nil
	}
	ext.AddEventHandler("session_start", 1, first)
	ext.AddEventHandler("session_start", 2, second)
	removeSecond = func() { ext.RemoveEventHandler("session_start", 2) }

	runner := NewRunner([]extension.Extension{ext}, t.TempDir())
	event := extension.SessionStartEvent{Type: "session_start"}
	if _, err := runner.Emit(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, []string{"first", "second"}) {
		t.Fatalf("first dispatch calls = %v", calls)
	}

	calls = nil
	if _, err := runner.Emit(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, []string{"first", "third"}) {
		t.Fatalf("second dispatch calls = %v", calls)
	}

	ext.RemoveEventHandler("session_start", 2)
	ext.RemoveEventHandler("session_start", 2)
}
