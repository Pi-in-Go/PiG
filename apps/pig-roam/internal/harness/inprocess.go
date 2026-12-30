// SPDX-License-Identifier: MIT

package harness

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/loginimport"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
)

const oauthRefreshWindowMs = 60_000

func oauthCredVaultKey(providerID string) string {
	upper := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(providerID), "-", "_"))
	return "OAUTH_CRED_" + upper
}

// runInProcess executes a single chat turn directly via PiG's ai package using
// vault credentials from req.ResolveSecret (and env fallbacks), with zero
// external CLI binary dependency and zero auth.json reads or writes.
func (r *Runner) runInProcess(ctx context.Context, req RunRequest, emit func(StreamEvent)) error {
	if strings.TrimSpace(req.Prompt) == "" {
		return errors.New("prompt is required")
	}

	runID := req.RunID
	if runID == "" {
		runID = r.NextRunID()
	}

	harnessID := strings.TrimSpace(req.HarnessID)
	if harnessID == "" {
		harnessID = "pig"
	}

	runCtx, cancel := context.WithCancel(ctx)

	var emitMu sync.Mutex
	safeEmit := func(ev StreamEvent) {
		ev.RunID = runID
		ev.Harness = harnessID
		if emit == nil {
			return
		}
		emitMu.Lock()
		emit(ev)
		emitMu.Unlock()
	}

	ar := &activeRun{
		info: RunInfo{
			ID:             runID,
			ConversationID: req.ConversationID,
			Label:          harnessID,
			Kind:           "agent",
			Harness:        harnessID,
			CWD:            req.CWD,
			Status:         "running",
			StartedAt:      time.Now().UTC().Format(time.RFC3339),
		},
		cancel:  cancel,
		pending: make(map[string]PendingRequest),
		emit:    safeEmit,
	}

	r.mu.Lock()
	if p, ok := r.pending[runID]; ok {
		if p.backgrounded {
			ar.backgrounded.Store(true)
			ar.info.Backgrounded = true
		}
		delete(r.pending, runID)
	}
	r.active[runID] = ar
	r.mu.Unlock()

	finalStatus := "done"
	defer func() {
		r.finishRun(runID, finalStatus)
		cancel()
	}()

	failRun := func(err error) error {
		if runCtx.Err() != nil {
			finalStatus = "cancelled"
			safeEmit(StreamEvent{Type: "done", Error: "cancelled", TimestampMs: time.Now().UnixMilli()})
			return runCtx.Err()
		}
		scrubbed := providers.ScrubPublicAuthError(err.Error())
		if scrubbed == "" {
			scrubbed = "provider request failed"
		}
		finalStatus = "failed"
		nowMs := time.Now().UnixMilli()
		safeEmit(StreamEvent{Type: "error", Error: scrubbed, TimestampMs: nowMs})
		safeEmit(StreamEvent{Type: "done", Error: "failed", TimestampMs: nowMs})
		return errors.New(scrubbed)
	}

	model, providerID, apiKey, err := resolveInProcessModelAndKey(runCtx, req)
	if err != nil {
		return failRun(err)
	}

	aiCtx, err := buildInProcessContext(req)
	if err != nil {
		return failRun(err)
	}

	modelSpec := model.ID
	if providerID != "" {
		modelSpec = providerID + "/" + model.ID
	}

	turnStart := time.Now()
	var firstOutputAt time.Time
	safeEmit(StreamEvent{
		Type:        "start",
		TimestampMs: turnStart.UnixMilli(),
		Metadata:    map[string]any{"model": modelSpec},
	})

	opts := ai.StreamOptions{
		APIKey:      apiKey,
		IsReasoning: model.ProviderMeta.Reasoning,
		ModelCost: ai.ModelCost{
			Input:      model.Capabilities.InputCostPer1M,
			Output:     model.Capabilities.OutputCostPer1M,
			CacheRead:  model.Capabilities.CacheReadCostPer1M,
			CacheWrite: model.Capabilities.CacheWriteCostPer1M,
		},
	}
	if lvl := parseInProcessThinkingLevel(req.ThinkingLevel); lvl != "" {
		opts.Thinking = lvl
	}

	stream, err := ai.Stream(runCtx, model, aiCtx, opts)
	if err != nil {
		return failRun(err)
	}

	var finalMsg *ai.AssistantMessage
	var errMsg *ai.AssistantMessage

	emitDelta := func(kind, delta string, now time.Time) {
		if delta != "" && firstOutputAt.IsZero() {
			firstOutputAt = now
		}
		safeEmit(StreamEvent{
			Type:        kind,
			Text:        delta,
			TimestampMs: now.UnixMilli(),
		})
	}

	for ev := range stream.Events(runCtx) {
		now := time.Now()
		switch e := ev.(type) {
		case ai.TextDeltaEvent:
			emitDelta("text_delta", e.Delta, now)
		case *ai.TextDeltaEvent:
			if e != nil {
				emitDelta("text_delta", e.Delta, now)
			}
		case ai.ThinkingDeltaEvent:
			emitDelta("thinking_delta", e.Delta, now)
		case *ai.ThinkingDeltaEvent:
			if e != nil {
				emitDelta("thinking_delta", e.Delta, now)
			}
		case ai.DoneEvent:
			finalMsg = e.Message
		case *ai.DoneEvent:
			if e != nil {
				finalMsg = e.Message
			}
		case ai.ErrorEvent:
			errMsg = e.Error
		case *ai.ErrorEvent:
			if e != nil {
				errMsg = e.Error
			}
		}
	}

	if runCtx.Err() != nil {
		finalStatus = "cancelled"
		safeEmit(StreamEvent{Type: "done", Error: "cancelled", TimestampMs: time.Now().UnixMilli()})
		return runCtx.Err()
	}

	if errMsg != nil {
		msg := strings.TrimSpace(errMsg.ErrorMessage)
		if msg == "" {
			msg = "provider returned an error"
		}
		return failRun(errors.New(msg))
	}

	if finalMsg == nil {
		if settled, ok := stream.SettledResult(); ok {
			finalMsg = settled
		}
	}

	if finalMsg != nil && strings.TrimSpace(finalMsg.ErrorMessage) != "" {
		return failRun(errors.New(strings.TrimSpace(finalMsg.ErrorMessage)))
	}

	now := time.Now()
	endEv := StreamEvent{
		Type:        "message_end",
		TimestampMs: now.UnixMilli(),
	}
	dur := max(int64(0), now.Sub(turnStart).Milliseconds())
	endEv.DurationMs = &dur
	if !firstOutputAt.IsZero() {
		dm := max(int64(0), now.Sub(firstOutputAt).Milliseconds())
		endEv.DecodeMs = &dm
	}
	if finalMsg != nil {
		u := finalMsg.Usage
		if u.Input > 0 || u.Output > 0 || u.CacheRead > 0 || u.CacheWrite > 0 || u.Cost.Total > 0 {
			endEv.Tokens = &TokenUsage{
				Input:      u.Input,
				Output:     u.Output,
				CacheRead:  u.CacheRead,
				CacheWrite: u.CacheWrite,
				Cost: &TokenCost{
					Input:      u.Cost.Input,
					Output:     u.Cost.Output,
					CacheRead:  u.Cost.CacheRead,
					CacheWrite: u.Cost.CacheWrite,
					Total:      u.Cost.Total,
				},
			}
			if u.Cost.Total > 0 {
				total := u.Cost.Total
				endEv.Cost = &total
			}
			if u.Output > 0 && endEv.DecodeMs != nil && *endEv.DecodeMs > 0 {
				tps := float64(u.Output) / (float64(*endEv.DecodeMs) / 1000.0)
				endEv.TPS = &tps
			}
		}
	}
	safeEmit(endEv)
	safeEmit(StreamEvent{Type: "done", TimestampMs: time.Now().UnixMilli()})
	return nil
}

func resolveInProcessModelAndKey(ctx context.Context, req RunRequest) (*ai.Model, string, string, error) {
	spec := strings.TrimSpace(req.Model)
	if spec != "" {
		gm, ok := lookupCatalogModel(spec)
		if !ok {
			return nil, "", "", fmt.Errorf("unknown model %q", spec)
		}
		apiKey, err := resolveInProcessCredential(ctx, req, gm.Provider)
		if err != nil {
			return nil, "", "", err
		}
		return gm.ToModel(), gm.Provider, apiKey, nil
	}

	for _, providerID := range ai.ListProviders() {
		models := ai.ListModels(providerID)
		if len(models) == 0 {
			continue
		}
		apiKey, err := resolveInProcessCredential(ctx, req, providerID)
		if err != nil || apiKey == "" {
			continue
		}
		return models[0].ToModel(), providerID, apiKey, nil
	}

	return nil, "", "", errors.New("no configured provider credentials found")
}

func lookupCatalogModel(spec string) (*ai.GeneratedModel, bool) {
	if providerID, modelID, hasSlash := strings.Cut(spec, "/"); hasSlash {
		providerID = strings.TrimSpace(providerID)
		modelID = strings.TrimSpace(modelID)
		if providerID != "" && modelID != "" {
			if gm, ok := ai.LookupModelExact(providerID + "/" + modelID); ok {
				return gm, true
			}
		}
	}
	return ai.LookupModel(spec)
}

func resolveInProcessCredential(ctx context.Context, req RunRequest, providerID string) (string, error) {
	providerID = strings.TrimSpace(providerID)
	if providerID == "" {
		return "", errors.New("provider is required")
	}

	// 1. Check encrypted vault OAuth credential JSON (OAUTH_CRED_<UPPER_PROVIDER>).
	if req.ResolveSecret != nil {
		vaultKey := oauthCredVaultKey(providerID)
		raw, ok, err := req.ResolveSecret(vaultKey)
		if err != nil {
			return "", fmt.Errorf("resolve secret %s: %w", vaultKey, err)
		}
		if ok && strings.TrimSpace(raw) != "" {
			var cred ai.Credential
			if err := json.Unmarshal([]byte(raw), &cred); err == nil {
				switch cred.Type {
				case ai.CredentialOAuth:
					key, err := resolveOAuthCredential(ctx, req, providerID, vaultKey, cred)
					if err != nil {
						return "", err
					}
					if key != "" {
						return key, nil
					}
				case ai.CredentialAPIKey:
					if key := strings.TrimSpace(cred.Key); key != "" {
						return key, nil
					}
				}
			}
		}
	}

	// 2. Check provider API key variables via ResolveSecret, then req.Env, then os.Getenv.
	varNames := providerSecretVarNames(providerID)
	if req.ResolveSecret != nil {
		for _, name := range varNames {
			val, ok, err := req.ResolveSecret(name)
			if err != nil {
				return "", fmt.Errorf("resolve secret %s: %w", name, err)
			}
			if ok && strings.TrimSpace(val) != "" {
				return strings.TrimSpace(val), nil
			}
		}
	}

	envMap := parseEnvSlice(req.Env)
	for _, name := range varNames {
		if val := strings.TrimSpace(envMap[name]); val != "" {
			return val, nil
		}
		if val := strings.TrimSpace(os.Getenv(name)); val != "" {
			return val, nil
		}
	}

	return "", fmt.Errorf("no credentials configured for provider %q", providerID)
}

func resolveOAuthCredential(ctx context.Context, req RunRequest, providerID, vaultKey string, cred ai.Credential) (string, error) {
	needsRefresh := cred.Expires > 0 && time.Now().UnixMilli() >= cred.Expires-oauthRefreshWindowMs
	if needsRefresh && strings.TrimSpace(cred.Refresh) != "" {
		refreshed, err := refreshInProcessOAuth(ctx, providerID, cred)
		if err != nil {
			return "", fmt.Errorf("refresh %s OAuth token: %w", providerID, err)
		}
		cred = refreshed
		if req.SaveSecret != nil {
			if encoded, err := json.Marshal(cred); err == nil {
				_ = req.SaveSecret(vaultKey, string(encoded))
			}
		}
	}

	if provider, ok := ai.GetOAuthProvider(providerID); ok {
		if key := strings.TrimSpace(provider.GetAPIKey(cred.OAuthCredentials())); key != "" {
			return key, nil
		}
	}
	return strings.TrimSpace(cred.Access), nil
}

func refreshInProcessOAuth(ctx context.Context, providerID string, cred ai.Credential) (ai.Credential, error) {
	if oauthAuth, ok := ai.OAuthProviderAuth(providerID); ok {
		return ai.RefreshOAuthDetached(ctx, oauthAuth, cred)
	}
	if provider, ok := ai.GetOAuthProvider(providerID); ok {
		refreshed, err := provider.RefreshToken(cred.OAuthCredentials())
		if err != nil {
			return ai.Credential{}, err
		}
		return ai.CredentialFromOAuth(refreshed)
	}
	return ai.Credential{}, fmt.Errorf("unknown OAuth provider %q", providerID)
}

func providerSecretVarNames(providerID string) []string {
	var names []string
	if kv := providers.KeyVariable(providerID); kv != "" {
		names = append(names, kv)
	}
	for _, v := range loginimport.APIKeyVariables(providerID) {
		if v != "" && !slices.Contains(names, v) {
			names = append(names, v)
		}
	}
	return names
}

func parseEnvSlice(entries []string) map[string]string {
	if len(entries) == 0 {
		return nil
	}
	out := make(map[string]string, len(entries))
	for _, entry := range entries {
		if k, v, ok := strings.Cut(entry, "="); ok && k != "" {
			out[k] = v
		}
	}
	return out
}

func buildInProcessContext(req RunRequest) (ai.Context, error) {
	var blocks ai.UserContentBlocks
	for _, rawPath := range req.FileArgs {
		clean := strings.TrimSpace(rawPath)
		if clean == "" {
			continue
		}
		data, err := os.ReadFile(clean)
		if err != nil {
			return ai.Context{}, fmt.Errorf("read attachment %s: %w", filepath.Base(clean), err)
		}
		mimeType := detectImageMimeType(clean, data)
		if !strings.HasPrefix(mimeType, "image/") {
			continue
		}
		blocks = append(blocks, ai.ImageContent{
			Data:     base64.StdEncoding.EncodeToString(data),
			MimeType: mimeType,
		})
	}

	var content ai.UserContent
	if len(blocks) > 0 {
		blocks = append(blocks, ai.TextContent{Text: req.Prompt})
		content = blocks
	} else {
		content = ai.UserText(req.Prompt)
	}

	return ai.Context{
		Messages: []ai.Message{
			ai.UserMessage{
				Content:   content,
				Timestamp: time.Now().UnixMilli(),
			},
		},
	}, nil
}

func detectImageMimeType(path string, data []byte) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".bmp":
		return "image/bmp"
	case ".svg":
		return "image/svg+xml"
	}
	if len(data) > 0 {
		return http.DetectContentType(data)
	}
	return ""
}

func parseInProcessThinkingLevel(raw string) ai.ThinkingLevel {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "minimal":
		return ai.ThinkingLevelMinimal
	case "low":
		return ai.ThinkingLevelLow
	case "medium":
		return ai.ThinkingLevelMedium
	case "high":
		return ai.ThinkingLevelHigh
	case "xhigh":
		return ai.ThinkingLevelXHigh
	default:
		return ""
	}
}
