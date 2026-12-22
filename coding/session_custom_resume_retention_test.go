package coding

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/agent"
	"github.com/Pi-in-Go/PiG/ai"
)

func TestNewSessionResumeCustomCacheRetention(t *testing.T) {
	root := t.TempDir()
	services, err := CreateAgentSessionServices(CreateAgentSessionServicesOptions{
		CWD:             root,
		AgentDir:        filepath.Join(root, "agent"),
		SettingsManager: NewInMemorySettingsManager(Settings{}),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer services.Close()
	provider := ai.NewFauxProvider(ai.FauxConfig{}).Provider()
	if err := services.ModelRuntime().RegisterNativeProvider(provider); err != nil {
		t.Fatal(err)
	}
	models, err := provider.GetModels()
	if err != nil || len(models) == 0 {
		t.Fatal("fixture has no model", err)
	}
	opts := SessionOptions{
		Model:            models[0],
		SessionDir:       filepath.Join(root, "sessions"),
		ResourceLoader:   NoResources,
		SkipBuiltinTools: true,
	}
	initial, err := NewSession(services, opts)
	if err != nil {
		t.Fatal(err)
	}
	const customCount = 40
	const payloadBytes = 250 << 10
	payload := strings.Repeat("a", payloadBytes)
	totalCustom := int64(customCount * payloadBytes)
	for i := range customCount {
		if _, err := initial.SessionManager().AppendMessage(agent.AgentMessage{
			User: &agent.UserMessage{Role: "user", Content: ai.UserText(fmt.Sprintf("user %d", i)), Timestamp: int64(i * 2)},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := initial.SessionManager().AppendMessage(agent.AgentMessage{
			Assistant: &agent.AssistantMessage{Role: "assistant", Content: []ai.AssistantContentBlock{ai.TextContent{Text: fmt.Sprintf("assistant %d", i)}}, Timestamp: int64(i*2 + 1), StopReason: ai.StopReasonStop},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := initial.SessionManager().AppendCustomEntry("synthetic.snapshot", map[string]any{
			"version": 1,
			"seq":     i,
			"blob":    payload,
		}); err != nil {
			t.Fatal(err)
		}
	}
	path := initial.SessionManager().GetSessionFile()
	if path == nil {
		t.Fatal("missing persisted path")
	}
	opts.ResumePath = *path
	if err := initial.Close(); err != nil {
		t.Fatal(err)
	}

	runtime.GC()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	resumed, err := NewSession(services, opts)
	if err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&after)
	retained := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	totalAlloc := after.TotalAlloc - before.TotalAlloc
	entryReads := resumed.SessionManager().EntryReads()
	if len(resumed.Messages()) != customCount*2 {
		t.Fatalf("resumed messages = %d, want %d", len(resumed.Messages()), customCount*2)
	}
	runtime.KeepAlive(resumed)
	_ = resumed.Close()

	ratio := float64(retained) / float64(totalCustom)
	t.Logf("NewSession resume (40 turns + 40x250KiB custom = %d B): retained=%d B (%.2fx), totalAlloc=%d B (%.2fx), entryReads=%d",
		totalCustom, retained, ratio, totalAlloc, float64(totalAlloc)/float64(totalCustom), entryReads)
	if ratio > 0.25 {
		t.Fatalf("NewSession resume retained %d B (%.2fx of custom payload), want <= 0.25x", retained, ratio)
	}
	// Only the 80 message entries in the active tail should be read; none of the 40 custom entries should be decoded.
	if entryReads != customCount*2 {
		t.Fatalf("NewSession resume read %d entries, want %d (messages only, 0 custom reads)", entryReads, customCount*2)
	}
}
