// SPDX-License-Identifier: MIT

package coding

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/agent"
	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	ic "github.com/Pi-in-Go/PiG/internal/codingagent"
)

func TestCustomSnapshotsThroughContinuationAndCompaction(t *testing.T) {
	for _, mode := range []string{"manual", "auto"} {
		for _, kind := range []string{"no-hook", "legacy-hook", "cancel"} {
			if mode == "auto" && kind == "cancel" {
				continue
			}
			t.Run(mode+"/"+kind, func(t *testing.T) {
				dir := t.TempDir()
				auto := mode == "auto"
				window, reserve := 128000, 16384.
				if auto {
					window, reserve = 8192, 4096
				}
				sv, err := CreateAgentSessionServices(CreateAgentSessionServicesOptions{CWD: dir, AgentDir: filepath.Join(dir, "agent"), SettingsManager: NewInMemorySettingsManager(Settings{Compaction: &ic.CompactionSettingsJSON{Enabled: &auto, KeepRecentTokens: new(100.), ReserveTokens: &reserve}})})
				if err != nil {
					t.Fatal(err)
				}
				defer sv.Close()
				faux := ai.NewFauxProvider(ai.FauxConfig{Models: []ai.FauxModelDefinition{{ID: "custom-cache", ContextWindow: window, MaxTokens: 512}}})
				if err := sv.ModelRuntime().RegisterNativeProvider(faux.Provider()); err != nil {
					t.Fatal(err)
				}
				faux.SetResponses([]ai.FauxResponseStep{
					ai.FauxStaticStep(ai.FauxResponse{Content: []ai.FauxContentBlock{ai.FauxText("continued")}}),
					ai.FauxStaticStep(ai.FauxResponse{Content: []ai.FauxContentBlock{ai.FauxText("summary")}}),
				})
				opts := SessionOptions{Model: faux.GetModel(), SessionDir: filepath.Join(dir, "sessions"), ResourceLoader: NoResources, SkipBuiltinTools: true}
				first, err := NewSession(sv, opts)
				if err != nil {
					t.Fatal(err)
				}
				m := first.SessionManager()
				payload := strings.Repeat("x", 256<<10)
				var expectedIDs []string
				for i := range 12 {
					if _, err := m.AppendMessage(agent.AgentMessage{User: &agent.UserMessage{Role: "user", Content: ai.UserText(strings.Repeat("old text ", 222)), Timestamp: int64(i + 1)}}); err != nil {
						t.Fatal(err)
					}
					id, err := m.AppendCustomEntry("synthetic.snapshot", payload)
					if err != nil {
						t.Fatal(err)
					}
					expectedIDs = append(expectedIDs, id)
				}
				if _, err := m.AppendCustomMessageEntry("visible", "custom message", true, nil); err != nil {
					t.Fatal(err)
				}
				path := *m.GetSessionFile()
				if err := first.Close(); err != nil {
					t.Fatal(err)
				}
				m, err = SessionManagerFor(sv, SessionStartOptions{ResumePath: path, SessionDir: opts.SessionDir})
				if err != nil {
					t.Fatal(err)
				}
				opts.SessionManager = m
				resumed, err := NewSession(sv, opts)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = resumed.Close() }()
				if !slices.ContainsFunc(resumed.Messages(), func(message agent.AgentMessage) bool { return message.Role() == agent.RoleCustom }) {
					t.Fatal("lost custom_message")
				}
				_ = resumed.ContextUsage()
				var hookCalls int
				if kind != "no-hook" {
					resumed.ReplaceRunner(inproc.NewRunner([]extension.Extension{{Path: "hook", Handlers: map[string][]extension.HandlerFn{"session_before_compact": {func(args ...any) (any, error) {
						hookCalls++
						e := args[0].(extension.SessionBeforeCompactEvent)
						var ids []string
						for _, ent := range e.BranchEntries {
							if ent.Base().Type != "custom" {
								continue
							}
							v, ok := ent.(extension.CustomEntry)
							if !ok || v.Data != payload {
								return nil, fmt.Errorf("missing or changed custom payload at %s", ent.Base().ID)
							}
							ids = append(ids, ent.Base().ID)
						}
						if !slices.Equal(ids, expectedIDs) {
							return nil, fmt.Errorf("unexpected hook order %v", ids)
						}
						if kind == "cancel" {
							return extension.SessionBeforeCompactResult{Cancel: true}, nil
						}
						return nil, nil
					}}}}}, dir))
				}
				before := m.EntryReads()
				turn, err := resumed.Send(t.Context(), strings.Repeat("follow-up message ", 120))
				if err != nil {
					t.Fatal(err)
				}
				last := turn[len(turn)-1].Assistant
				if last == nil || !slices.Contains(last.Content, ai.AssistantContentBlock(ai.TextContent{Text: "continued"})) {
					t.Fatal("failed to continue")
				}
				if !auto {
					if n := m.EntryReads() - before; n != 0 {
						t.Fatalf("continuation re-read %d records", n)
					}
					result, err := resumed.Compact(t.Context(), "")
					if kind == "cancel" {
						if err == nil || !strings.Contains(err.Error(), "Compaction cancelled") {
							t.Fatalf("expected cancellation, got %v", err)
						}
					} else if err != nil || result.Summary != "summary" {
						t.Fatalf("compaction: %v %v", result, err)
					}
				}
				wantHook, wantRecords := 0, int64(0)
				if kind != "no-hook" {
					wantHook, wantRecords = 1, int64(len(expectedIDs))
				}
				if hookCalls != wantHook || m.EntryReads()-before != wantRecords {
					t.Fatalf("hook calls=%d records=%d; want %d %d", hookCalls, m.EntryReads()-before, wantHook, wantRecords)
				}
				expectCompaction := kind != "cancel"
				if slices.ContainsFunc(m.BranchRefs(), func(ref BranchRef) bool { return ref.Type == "compaction" }) != expectCompaction {
					t.Fatal("unexpected compaction persisted state")
				}
			})
		}
	}
}
