package ai

import (
	"strconv"
	"testing"
)

// Pi 842c7317 (packages/ai/src/api/constrained-sampling.ts): the helpers the Anthropic Messages and Bedrock fallbacks share.
func TestPrefersJSONSchemaStrictSampling(t *testing.T) {
	for _, tc := range []struct {
		name string
		tool ToolSchema
		want bool
	}{
		{"no constrained sampling", ToolSchema{Name: "plain"}, false},
		{"json_schema prefer", ToolSchema{ConstrainedSampling: &ConstrainedSamplingConfig{Type: ConstrainedSamplingJSONSchema, Strict: ConstrainedSamplingStrictPrefer}}, true},
		{"json_schema require", ToolSchema{ConstrainedSampling: &ConstrainedSamplingConfig{Type: ConstrainedSamplingJSONSchema, Strict: ConstrainedSamplingStrictRequire}}, false},
		{"json_schema without strict", ToolSchema{ConstrainedSampling: &ConstrainedSamplingConfig{Type: ConstrainedSamplingJSONSchema}}, false},
		{"grammar", ToolSchema{ConstrainedSampling: &ConstrainedSamplingConfig{Type: ConstrainedSamplingGrammar, Strict: ConstrainedSamplingStrictPrefer}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := prefersJSONSchemaStrictSampling(tc.tool); got != tc.want {
				t.Fatalf("prefersJSONSchemaStrictSampling = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestDetectStrictToolRejectionReason(t *testing.T) {
	for _, tc := range []struct {
		message    string
		wantReason StrictToolRejectionReason
		wantOK     bool
	}{
		{"The compiled grammar is too large, which would cause performance issues.", StrictToolRejectionLimitsExceeded, true},
		{"Too many strict tools (21). The maximum number of strict tools is 20.", StrictToolRejectionLimitsExceeded, true},
		{"The model returned the following errors: Schemas contains too many parameters with union types (20 parameters with type arrays or anyOf).", StrictToolRejectionLimitsExceeded, true},
		{"tools.create_ticket.input_schema: property 'x-order' at '#/properties/title' is not supported, because it is not a JSON Schema keyword. Remove it.", StrictToolRejectionSchemaUnsupported, true},
		{"messages: field required", "", false},
		{"Too many strict tools", "", false},
		{"", "", false},
	} {
		got, ok := DetectStrictToolRejectionReason(tc.message)
		if ok != tc.wantOK || got != tc.wantReason {
			t.Errorf("DetectStrictToolRejectionReason(%q) = (%q, %t), want (%q, %t)", tc.message, got, ok, tc.wantReason, tc.wantOK)
		}
	}
}

// Pi 45344bd3a (packages/ai/test/strict-tool-limits.test.ts).
func TestStrictToolRejectionSessionsRememberedUntilCleanup(t *testing.T) {
	t.Cleanup(func() { _ = CleanupSessionResources("") })
	MarkStrictToolsRejected("a")
	MarkStrictToolsRejected("b")
	MarkStrictToolsRejected("")
	if !HaveStrictToolsBeenRejected("a") || HaveStrictToolsBeenRejected("c") || HaveStrictToolsBeenRejected("") {
		t.Fatal("marked sessions are not remembered exactly")
	}
	if err := CleanupSessionResources("a"); err != nil {
		t.Fatal(err)
	}
	if HaveStrictToolsBeenRejected("a") || !HaveStrictToolsBeenRejected("b") {
		t.Fatal("cleaning up one session must forget only that session")
	}
	if err := CleanupSessionResources(""); err != nil {
		t.Fatal(err)
	}
	if HaveStrictToolsBeenRejected("b") {
		t.Fatal("cleaning up every session must forget all")
	}
}

func TestStrictToolRejectionSessionsDropOldestBeyondCap(t *testing.T) {
	t.Cleanup(func() { _ = CleanupSessionResources("") })
	for index := 0; index <= 10_000; index++ {
		MarkStrictToolsRejected("session-" + strconv.Itoa(index))
	}
	if HaveStrictToolsBeenRejected("session-0") || !HaveStrictToolsBeenRejected("session-1") || !HaveStrictToolsBeenRejected("session-10000") {
		t.Fatal("the oldest session beyond 10,000 must be the one dropped")
	}
}
