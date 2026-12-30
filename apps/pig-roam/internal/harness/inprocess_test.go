// SPDX-License-Identifier: MIT

package harness

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/loginimport"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
)

func pickTestCatalogModel(t *testing.T, providerID string) ai.GeneratedModel {
	t.Helper()
	models := ai.ListModels(providerID)
	if len(models) == 0 {
		t.Fatalf("expected catalog models for provider %q", providerID)
	}
	return models[0]
}

func overrideAPIProvider(t *testing.T, api ai.API, fn ai.StreamFunction) {
	t.Helper()
	ai.RegisterBuiltInAPIProviders()
	prev := ai.GetAPIProvider(api)
	ai.RegisterAPIProvider(ai.APIProvider{
		API:          api,
		Stream:       fn,
		StreamSimple: fn,
	}, "inprocess-test")
	t.Cleanup(func() {
		ai.UnregisterAPIProviders("inprocess-test")
		if prev != nil {
			ai.RegisterAPIProvider(*prev)
		}
	})
}

func clearProviderEnv(t *testing.T, providerID string) {
	t.Helper()
	t.Setenv(providers.KeyVariable(providerID), "")
	for _, v := range loginimport.APIKeyVariables(providerID) {
		t.Setenv(v, "")
	}
}

func TestRunInProcessMissingCredentials(t *testing.T) {
	gm := pickTestCatalogModel(t, "openai")
	clearProviderEnv(t, gm.Provider)

	r := NewRunner()
	var events []StreamEvent
	err := r.Run(context.Background(), RunRequest{
		HarnessID:  "pig",
		BinaryPath: "", // triggers in-process dispatch without requiring pig binary
		Prompt:     "hello",
		Model:      gm.Provider + "/" + gm.ID,
		ResolveSecret: func(string) (string, bool, error) {
			return "", false, nil
		},
	}, func(ev StreamEvent) {
		events = append(events, ev)
	})
	if err == nil {
		t.Fatal("expected error when credentials are missing")
	}
	if r.ActiveCount() != 0 {
		t.Fatalf("ActiveCount() = %d, want 0", r.ActiveCount())
	}

	var sawError, sawDone bool
	for _, ev := range events {
		switch ev.Type {
		case "error":
			sawError = true
			if strings.TrimSpace(ev.Error) == "" {
				t.Error("error event missing Error message")
			}
		case "done":
			sawDone = true
			if ev.Error != "failed" {
				t.Errorf("done event Error = %q, want %q", ev.Error, "failed")
			}
		}
	}
	if !sawError {
		t.Fatalf("expected error event, got %+v", events)
	}
	if !sawDone {
		t.Fatalf("expected done event, got %+v", events)
	}
}

func TestRunInProcessStopCancelsActiveRun(t *testing.T) {
	gm := pickTestCatalogModel(t, "openai")
	clearProviderEnv(t, gm.Provider)

	started := make(chan struct{})
	overrideAPIProvider(t, gm.API, func(ctx context.Context, model *ai.Model, _ ai.TranscriptContext, _ ai.StreamOptions) (*ai.AssistantMessageEventStream, error) {
		s := ai.NewAssistantMessageEventStream()
		go func() {
			close(started)
			<-ctx.Done()
			s.End(&ai.AssistantMessage{
				API:          model.ProviderMeta.API,
				Provider:     model.ProviderMeta.ProviderID,
				Model:        model.ID,
				StopReason:   ai.StopReason("aborted"),
				ErrorMessage: "cancelled",
				Timestamp:    time.Now().UnixMilli(),
			})
		}()
		return s, nil
	})

	r := NewRunner()
	runID := r.NextRunID()
	var mu sync.Mutex
	var events []StreamEvent

	doneCh := make(chan error, 1)
	go func() {
		doneCh <- r.Run(context.Background(), RunRequest{
			RunID:     runID,
			HarnessID: "pig",
			InProcess: true,
			Prompt:    "long running prompt",
			Model:     gm.Provider + "/" + gm.ID,
			ResolveSecret: func(key string) (string, bool, error) {
				if key == "OPENAI_API_KEY" {
					return "sk-test-cancel", true, nil
				}
				return "", false, nil
			},
		}, func(ev StreamEvent) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		})
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for in-process stream to start")
	}

	if got := r.ActiveCount(); got != 1 {
		t.Fatalf("ActiveCount() = %d, want 1", got)
	}
	if stopped := r.Stop(runID); stopped != 1 {
		t.Fatalf("Stop(%q) = %d, want 1", runID, stopped)
	}

	select {
	case err := <-doneCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run error = %v, want context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for cancelled Run to return")
	}

	if got := r.ActiveCount(); got != 0 {
		t.Fatalf("ActiveCount() after cancel = %d, want 0", got)
	}

	mu.Lock()
	defer mu.Unlock()
	var sawCancelledDone bool
	for _, ev := range events {
		if ev.Type == "done" && ev.Error == "cancelled" {
			sawCancelledDone = true
		}
	}
	if !sawCancelledDone {
		t.Fatalf("expected done event with Error=cancelled, got %+v", events)
	}
}

func TestRunInProcessOAuthCredentialFromResolveSecret(t *testing.T) {
	gm := pickTestCatalogModel(t, "anthropic")
	clearProviderEnv(t, gm.Provider)

	var gotAPIKey string
	overrideAPIProvider(t, gm.API, func(_ context.Context, model *ai.Model, _ ai.TranscriptContext, opts ai.StreamOptions) (*ai.AssistantMessageEventStream, error) {
		gotAPIKey = opts.APIKey
		s := ai.NewAssistantMessageEventStream()
		go func() {
			final := &ai.AssistantMessage{
				API:        model.ProviderMeta.API,
				Provider:   model.ProviderMeta.ProviderID,
				Model:      model.ID,
				StopReason: ai.StopReason("stop"),
				Usage: ai.Usage{
					Input:      12,
					Output:     8,
					CacheRead:  4,
					CacheWrite: 2,
					Cost: ai.UsageCost{
						Input:  0.001,
						Output: 0.002,
						Total:  0.003,
					},
				},
				Timestamp: time.Now().UnixMilli(),
			}
			_ = s.Push(ai.ThinkingDeltaEvent{Delta: "thinking...", Partial: final})
			_ = s.Push(ai.TextDeltaEvent{Delta: "hello ", Partial: final})
			_ = s.Push(ai.TextDeltaEvent{Delta: "world", Partial: final})
			_ = s.Push(ai.DoneEvent{Reason: ai.StopReason("stop"), Message: final})
		}()
		return s, nil
	})

	cred := ai.Credential{
		Type:    ai.CredentialOAuth,
		Access:  "oauth-access-token-vault-only",
		Refresh: "oauth-refresh-token",
		Expires: time.Now().Add(time.Hour).UnixMilli(),
	}
	credJSON, err := json.Marshal(cred)
	if err != nil {
		t.Fatalf("marshal credential: %v", err)
	}

	agentDir := t.TempDir()
	r := NewRunner()
	var events []StreamEvent
	err = r.Run(context.Background(), RunRequest{
		HarnessID: "pig",
		InProcess: true,
		AgentDir:  agentDir,
		Prompt:    "say hello",
		Model:     gm.Provider + "/" + gm.ID,
		ResolveSecret: func(key string) (string, bool, error) {
			if key == "OAUTH_CRED_ANTHROPIC" {
				return string(credJSON), true, nil
			}
			return "", false, nil
		},
	}, func(ev StreamEvent) {
		events = append(events, ev)
	})
	if err != nil {
		t.Fatalf("Run returned unexpected error: %v", err)
	}
	if gotAPIKey != "oauth-access-token-vault-only" {
		t.Fatalf("stream APIKey = %q, want %q", gotAPIKey, "oauth-access-token-vault-only")
	}

	// Verify no auth.json was created on disk.
	if _, statErr := os.Stat(filepath.Join(agentDir, "auth.json")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected no auth.json on disk, stat err = %v", statErr)
	}

	var sawStart, sawThinking, sawUsage, sawDone bool
	var text strings.Builder
	for _, ev := range events {
		switch ev.Type {
		case "start":
			sawStart = true
		case "thinking_delta":
			if ev.Text == "thinking..." {
				sawThinking = true
			}
		case "text_delta":
			text.WriteString(ev.Text)
		case "message_end":
			if ev.Tokens != nil && ev.Tokens.Input == 12 && ev.Tokens.Output == 8 && ev.Cost != nil && *ev.Cost == 0.003 {
				sawUsage = true
			}
		case "done":
			if ev.Error == "" {
				sawDone = true
			}
		}
	}
	if !sawStart || !sawThinking || text.String() != "hello world" || !sawUsage || !sawDone {
		t.Fatalf("unexpected events: start=%v thinking=%v text=%q usage=%v done=%v events=%+v",
			sawStart, sawThinking, text.String(), sawUsage, sawDone, events)
	}
}

func TestRunInProcessImageFileArgs(t *testing.T) {
	gm := pickTestCatalogModel(t, "openai")
	clearProviderEnv(t, gm.Provider)

	// Minimal 1x1 PNG header bytes.
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x00, 0x00, 0x0d}
	imgPath := filepath.Join(t.TempDir(), "pixel.png")
	if err := os.WriteFile(imgPath, pngBytes, 0o600); err != nil {
		t.Fatalf("write png: %v", err)
	}

	var gotImage ai.ImageContent
	var gotText string
	overrideAPIProvider(t, gm.API, func(_ context.Context, model *ai.Model, tc ai.TranscriptContext, _ ai.StreamOptions) (*ai.AssistantMessageEventStream, error) {
		for _, m := range tc.Messages() {
			if um, ok := m.(ai.UserMessage); ok {
				if blocks, ok := um.Content.(ai.UserContentBlocks); ok {
					for _, b := range blocks {
						switch blk := b.(type) {
						case ai.ImageContent:
							gotImage = blk
						case ai.TextContent:
							gotText = blk.Text
						}
					}
				}
			}
		}
		s := ai.NewAssistantMessageEventStream()
		go func() {
			_ = s.Push(ai.DoneEvent{
				Reason: ai.StopReason("stop"),
				Message: &ai.AssistantMessage{
					API:        model.ProviderMeta.API,
					Provider:   model.ProviderMeta.ProviderID,
					Model:      model.ID,
					StopReason: ai.StopReason("stop"),
					Timestamp:  time.Now().UnixMilli(),
				},
			})
		}()
		return s, nil
	})

	r := NewRunner()
	err := r.Run(context.Background(), RunRequest{
		HarnessID: "pig",
		InProcess: true,
		Prompt:    "describe this",
		Model:     gm.Provider + "/" + gm.ID,
		FileArgs:  []string{imgPath},
		ResolveSecret: func(key string) (string, bool, error) {
			if key == "OPENAI_API_KEY" {
				return "sk-test-img", true, nil
			}
			return "", false, nil
		},
	}, func(StreamEvent) {})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}

	wantData := base64.StdEncoding.EncodeToString(pngBytes)
	if gotImage.MimeType != "image/png" || gotImage.Data != wantData {
		t.Fatalf("got image = (%q, %q), want (image/png, %q)", gotImage.MimeType, gotImage.Data, wantData)
	}
	if gotText != "describe this" {
		t.Fatalf("got text = %q, want %q", gotText, "describe this")
	}
}
