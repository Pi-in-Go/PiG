// SPDX-License-Identifier: MIT

package subprocess

import (
	"encoding/json"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
)

func TestCounterexampleRegisterPayloadRejectsTrailingTokens(t *testing.T) {
	control := []byte("{\"name\":\"ext\"}\n")
	secondRequest := []byte("{\"name\":\"ext\"}\n{\"name\":\"ext2\"}\n")
	minimalShrunk := []byte("{\"name\":\"ext\"}\n0\n")
	oneByteDeletion := []byte("{\"name\":\"ext\"}\n\n")
	trailingSyntax := []byte("{\"name\":\"ext\"}\n}\n")

	t.Run("valid control", func(t *testing.T) {
		var got RegisterPayload
		if err := got.UnmarshalJSON(control); err != nil {
			t.Fatalf("control failed: %v", err)
		}
		if got.Name != "ext" {
			t.Fatalf("got Name=%q, want %q", got.Name, "ext")
		}
	})

	t.Run("appended second valid request rejected", func(t *testing.T) {
		var got RegisterPayload
		if err := got.UnmarshalJSON(secondRequest); err == nil {
			t.Fatalf("expected error for trailing second request, got nil with Name=%q", got.Name)
		}
		if got.Name != "" {
			t.Fatalf("expected zero RegisterPayload on error, got Name=%q", got.Name)
		}
	})

	t.Run("minimal shrunk counterexample rejected", func(t *testing.T) {
		var got RegisterPayload
		if err := got.UnmarshalJSON(minimalShrunk); err == nil {
			t.Fatalf("expected error for minimal shrunk trailing token, got nil with Name=%q", got.Name)
		}
		if got.Name != "" {
			t.Fatalf("expected zero RegisterPayload on error, got Name=%q", got.Name)
		}
	})

	t.Run("trailing syntax garbage rejected", func(t *testing.T) {
		var got RegisterPayload
		if err := got.UnmarshalJSON(trailingSyntax); err == nil {
			t.Fatalf("expected error for trailing syntax garbage, got nil with Name=%q", got.Name)
		}
		if got.Name != "" {
			t.Fatalf("expected zero RegisterPayload on error, got Name=%q", got.Name)
		}
	})

	t.Run("1-byte deletion boundary accepted", func(t *testing.T) {
		var got RegisterPayload
		if err := got.UnmarshalJSON(oneByteDeletion); err != nil {
			t.Fatalf("1-byte deletion (trailing newline whitespace) failed: %v", err)
		}
		if got.Name != "ext" {
			t.Fatalf("got Name=%q, want %q", got.Name, "ext")
		}
	})
}

func TestCounterexampleResponsePayloadsRejectTrailingTokens(t *testing.T) {
	t.Run("ToolCallResponsePayload", func(t *testing.T) {
		control := []byte("{\"_pigToolCallResult\":{\"block\":true}}\n")
		second := []byte("{\"_pigToolCallResult\":{\"block\":true}}\n{\"_pigToolCallResult\":{\"block\":false}}\n")
		shrunk := []byte("{\"_pigToolCallResult\":{\"block\":true}}\n0\n")
		boundary := []byte("{\"_pigToolCallResult\":{\"block\":true}}\n\n")

		var ok ToolCallResponsePayload
		if err := ok.UnmarshalJSON(control); err != nil {
			t.Fatalf("control failed: %v", err)
		}
		if string(ok.Result) != `{"block":true}` {
			t.Fatalf("control Result=%s", ok.Result)
		}
		for _, tc := range []struct {
			name string
			in   []byte
		}{
			{"second request", second},
			{"minimal shrunk", shrunk},
		} {
			var got ToolCallResponsePayload
			if err := got.UnmarshalJSON(tc.in); err == nil {
				t.Fatalf("%s: expected error, got nil with Result=%s", tc.name, got.Result)
			}
			if len(got.Result) != 0 {
				t.Fatalf("%s: expected zero Result on error, got %s", tc.name, got.Result)
			}
		}
		var b ToolCallResponsePayload
		if err := b.UnmarshalJSON(boundary); err != nil {
			t.Fatalf("boundary failed: %v", err)
		}
	})

	t.Run("EventResponsePayload", func(t *testing.T) {
		control := []byte("{\"_pigEventResult\":{\"ok\":true}}\n")
		second := []byte("{\"_pigEventResult\":{\"ok\":true}}\n{\"_pigEventResult\":{\"ok\":false}}\n")
		shrunk := []byte("{\"_pigEventResult\":{\"ok\":true}}\n0\n")
		boundary := []byte("{\"_pigEventResult\":{\"ok\":true}}\n\n")

		var ok EventResponsePayload
		if err := ok.UnmarshalJSON(control); err != nil {
			t.Fatalf("control failed: %v", err)
		}
		for _, tc := range []struct {
			name string
			in   []byte
		}{
			{"second request", second},
			{"minimal shrunk", shrunk},
		} {
			var got EventResponsePayload
			if err := got.UnmarshalJSON(tc.in); err == nil {
				t.Fatalf("%s: expected error, got nil with Result=%s", tc.name, got.Result)
			}
			if len(got.Result) != 0 {
				t.Fatalf("%s: expected zero Result on error, got %s", tc.name, got.Result)
			}
		}
		var b EventResponsePayload
		if err := b.UnmarshalJSON(boundary); err != nil {
			t.Fatalf("boundary failed: %v", err)
		}
	})

	t.Run("ToolResultResponsePayload", func(t *testing.T) {
		control := []byte("{\"_pigToolResultResult\":{\"content\":[]}}\n")
		second := []byte("{\"_pigToolResultResult\":{\"content\":[]}}\n{\"_pigToolResultResult\":{\"content\":[]}}\n")
		shrunk := []byte("{\"_pigToolResultResult\":{\"content\":[]}}\n0\n")
		boundary := []byte("{\"_pigToolResultResult\":{\"content\":[]}}\n\n")

		var ok ToolResultResponsePayload
		if err := ok.UnmarshalJSON(control); err != nil {
			t.Fatalf("control failed: %v", err)
		}
		for _, tc := range []struct {
			name string
			in   []byte
		}{
			{"second request", second},
			{"minimal shrunk", shrunk},
		} {
			var got ToolResultResponsePayload
			if err := got.UnmarshalJSON(tc.in); err == nil {
				t.Fatalf("%s: expected error, got nil with Result=%s", tc.name, got.Result)
			}
			if len(got.Result) != 0 {
				t.Fatalf("%s: expected zero Result on error, got %s", tc.name, got.Result)
			}
		}
		var b ToolResultResponsePayload
		if err := b.UnmarshalJSON(boundary); err != nil {
			t.Fatalf("boundary failed: %v", err)
		}
	})
}

func TestCounterexampleEventPayloadDecodersRejectTrailingTokens(t *testing.T) {
	t.Run("decodeBoundaryEditsStrictly", func(t *testing.T) {
		control := json.RawMessage("{\"_pigBoundaryResult\":{\"ok\":true}}\n")
		second := json.RawMessage("{\"_pigBoundaryResult\":{\"ok\":true}}\n{\"_pigBoundaryResult\":{\"ok\":false}}\n")
		shrunk := json.RawMessage("{\"_pigBoundaryResult\":{\"ok\":true}}\n0\n")
		boundary := json.RawMessage("{\"_pigBoundaryResult\":{\"ok\":true}}\n\n")

		if err := decodeBoundaryEditsStrictly(control); err != nil {
			t.Fatalf("control failed: %v", err)
		}
		if err := decodeBoundaryEditsStrictly(second); err == nil {
			t.Fatalf("second request: expected error, got nil")
		}
		if err := decodeBoundaryEditsStrictly(shrunk); err == nil {
			t.Fatalf("minimal shrunk: expected error, got nil")
		}
		if err := decodeBoundaryEditsStrictly(boundary); err != nil {
			t.Fatalf("boundary failed: %v", err)
		}
	})

	t.Run("applyEventMembers", func(t *testing.T) {
		members := []extension.EventMember{{Name: "note", Value: json.RawMessage(`"hi"`)}}
		control := json.RawMessage("{\"type\":\"agent_start\"}\n")
		second := json.RawMessage("{\"type\":\"agent_start\"}\n{\"type\":\"agent_end\"}\n")
		shrunk := json.RawMessage("{\"type\":\"agent_start\"}\n0\n")
		boundary := json.RawMessage("{\"type\":\"agent_start\"}\n\n")
		want := `{"type":"agent_start","note":"hi"}`

		got, err := applyEventMembers(control, members)
		if err != nil {
			t.Fatalf("control failed: %v", err)
		}
		if string(got) != want {
			t.Fatalf("control got %s, want %s", got, want)
		}
		if got, err := applyEventMembers(second, members); err == nil {
			t.Fatalf("second request: expected error, got nil with %s", got)
		}
		if got, err := applyEventMembers(shrunk, members); err == nil {
			t.Fatalf("minimal shrunk: expected error, got nil with %s", got)
		}
		got, err = applyEventMembers(boundary, members)
		if err != nil {
			t.Fatalf("boundary failed: %v", err)
		}
		if string(got) != want {
			t.Fatalf("boundary got %s, want %s", got, want)
		}
	})
}
