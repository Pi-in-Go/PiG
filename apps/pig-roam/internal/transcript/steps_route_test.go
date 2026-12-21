package transcript

import (
	"reflect"
	"strings"
	"testing"
)

func TestStepsRouteParseAndFormat(t *testing.T) {
	for _, segments := range [][]string{
		{"3", "call-1"},
		{"3", "call-1", "t:1700"},
	} {
		parsed, ok := StepsRoute.Parse(segments)
		if !ok {
			t.Fatalf("expected parse of %v to succeed", segments)
		}
		if len(parsed.Inner) != 0 {
			t.Fatalf("parsed.Inner = %v, want empty", parsed.Inner)
		}
		if got := StepsRoute.Format(parsed.Value); !reflect.DeepEqual(got, segments) {
			t.Fatalf("Format(Parse(%v)) = %v, want %v", segments, got, segments)
		}
	}

	parsed, ok := StepsRoute.Parse([]string{"3", "call-1", "call-2"})
	if !ok {
		t.Fatalf("expected parse to succeed")
	}
	want := &StepsSpot{Conversation: "3", Run: "call-1", Step: "call-2"}
	if !reflect.DeepEqual(parsed.Value, want) {
		t.Fatalf("parsed.Value = %#v, want %#v", parsed.Value, want)
	}
}

func TestStepsRouteEmptySegments(t *testing.T) {
	parsed, ok := StepsRoute.Parse([]string{})
	if !ok {
		t.Fatalf("expected empty segments to parse")
	}
	if parsed.Value != nil || len(parsed.Inner) != 0 {
		t.Fatalf("parsed = %#v, want nil value and empty inner", parsed)
	}
	if got := StepsRoute.Format(nil); len(got) != 0 {
		t.Fatalf("Format(nil) = %v, want empty", got)
	}
}

func TestStepsRouteRefusesInvalid(t *testing.T) {
	invalid := [][]string{
		{"x", "call-1"},
		{"0", "call-1"},
		{"123456789012345678901", "call-1"},
		{"3"},
		{"3", ""},
		{"3", "call-1", ""},
		{"3", "a", "b", "c"},
	}
	for _, segments := range invalid {
		if parsed, ok := StepsRoute.Parse(segments); ok {
			t.Fatalf("expected %q to be refused, got %#v", strings.Join(segments, "/"), parsed)
		}
	}
}
