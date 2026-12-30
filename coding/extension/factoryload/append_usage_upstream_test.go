package factoryload_test

import (
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/factoryload"
)

// TestExtensionAPIAppendUsageForwardsRecord ports upstream pi.appendUsage(record)
// (packages/coding-agent/src/core/extensions/loader.ts:420,
// packages/coding-agent/src/core/extensions/types.ts:1839):
// before runtime binding it panics as not initialized; once bound it forwards
// the UsageRecord to runtime.AppendUsage.
func TestExtensionAPIAppendUsageForwardsRecord(t *testing.T) {
	runtime := extension.CreateExtensionRuntime()
	bus := extension.CreateEventBus()
	var captured extension.API
	if _, err := factoryload.LoadExtensionFromFactory(func(pi extension.API) error {
		captured = pi
		return nil
	}, ".", bus, runtime, "<append-usage>"); err != nil {
		t.Fatal(err)
	}

	record := extension.UsageRecord{
		Kind:     "subagent",
		Provider: "anthropic",
		Model:    "claude-sonnet-4-5",
		Usage:    ai.Usage{Input: 100, Output: 50, TotalTokens: 150},
		Note:     "worker-1",
	}

	if msg := panicMessage(func() { captured.AppendUsage(record) }); msg == "" {
		t.Fatal("AppendUsage before runtime binding did not panic")
	}

	var got []extension.UsageRecord
	runtime.AppendUsage = func(r extension.UsageRecord) error {
		got = append(got, r)
		return nil
	}

	captured.AppendUsage(record)
	if len(got) != 1 {
		t.Fatalf("AppendUsage calls = %d, want 1", len(got))
	}
	if got[0].Kind != record.Kind || got[0].Provider != record.Provider || got[0].Model != record.Model || got[0].Note != record.Note || got[0].Usage.TotalTokens != record.Usage.TotalTokens {
		t.Fatalf("AppendUsage received %+v, want %+v", got[0], record)
	}
}
