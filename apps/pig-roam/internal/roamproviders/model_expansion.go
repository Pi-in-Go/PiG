package roamproviders

import (
	"context"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

const (
	// NotOfferedReason is the fixed reason returned when a mentioned model is not offered
	// to the session's agents (names no provider or model).
	// Upstream: apps/p4/plugins/providers/model-expansion.ts:38-39.
	NotOfferedReason = "not offered to this session's agents: no model provider they may use here offers it; a person can give them one that does"

	// DefaultMentionCheckTimeout is how long the composer's availability check waits
	// before marking a model mention unavailable (`CHECK_MS = 5000`).
	// Upstream: apps/p4/plugins/providers/model-expansion.ts:100.
	DefaultMentionCheckTimeout = 5 * time.Second

	// MentionNameMax is the longest model/provider name written into an expanded mention block.
	// Upstream: apps/p4/plugins/providers/model-expansion.ts:132.
	MentionNameMax = 200
)

// ExpansionScope abstracts the worker-side SessionModels + ModelProviderModels
// lookups needed by ModelExpander, so it works identically against real Chord
// references and deterministic test stubs.
type ExpansionScope interface {
	WaitComplete(ctx context.Context, workspace base.WorkspaceId) (SessionModelsAccess, error)
	ProviderName(ctx context.Context, provider ProviderID) (string, error)
}

// SessionModelsAccess represents a complete SessionModels handle with worker tick.
type SessionModelsAccess interface {
	HasWorkerTick() bool
	Providers() []ProviderID
	DefinitionName(ctx context.Context, provider ProviderID, model ModelID) (string, error)
}

// ModelExpander implements mentions.MentionTypeWorker for ModelMention.
// Upstream: apps/p4/plugins/providers/model-expansion.ts:51-94.
type ModelExpander struct {
	Scope        ExpansionScope
	CheckTimeout time.Duration
}

// Available checks whether the mentioned model is offered to the session's agents,
// bounded by CheckTimeout (default DefaultMentionCheckTimeout).
func (e *ModelExpander) Available(ctx context.Context, rawSubject delta.JsonValue, at mentions.ExpandAt) (mentions.Availability, error) {
	timeout := e.CheckTimeout
	if timeout <= 0 {
		timeout = DefaultMentionCheckTimeout
	}
	checkCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	type checkResult struct {
		offered bool
		err     error
	}
	ch := make(chan checkResult, 1)
	go func() {
		found, err := e.offered(checkCtx, rawSubject, at)
		ch <- checkResult{offered: found != nil, err: err}
	}()

	select {
	case <-checkCtx.Done():
		return mentions.Availability{Kind: mentions.AvailabilityUnavailable}, nil
	case res := <-ch:
		if res.err != nil {
			if checkCtx.Err() != nil {
				return mentions.Availability{Kind: mentions.AvailabilityUnavailable}, nil
			}
			return mentions.Availability{}, res.err
		}
		if res.offered {
			return mentions.Availability{Kind: mentions.AvailabilityReadable}, nil
		}
		return mentions.Availability{Kind: mentions.AvailabilityUnavailable}, nil
	}
}

// Expand expands a readable model mention into attributes `[provider, model, name, providerName]`
// with empty content, or returns unavailable with NotOfferedReason.
// Re-checks `listed.Providers()` after reading `providerName` to guard against concurrent revocation.
// Upstream: apps/p4/plugins/providers/model-expansion.ts:74-93.
func (e *ModelExpander) Expand(ctx context.Context, rawSubject delta.JsonValue, at mentions.ExpandAt, _ mentions.Budget) (mentions.Expanded, error) {
	subj, ok := parseModelSubject(rawSubject)
	if !ok {
		return mentions.Expanded{Kind: mentions.ExpandedUnavailable, Reason: NotOfferedReason}, nil
	}
	found, err := e.offered(ctx, rawSubject, at)
	if err != nil {
		return mentions.Expanded{}, err
	}
	if found == nil {
		return mentions.Expanded{Kind: mentions.ExpandedUnavailable, Reason: NotOfferedReason}, nil
	}
	providerName, err := e.Scope.ProviderName(ctx, subj.Provider)
	if err != nil {
		return mentions.Expanded{}, err
	}
	// Re-check after reading providerName so a concurrent revoke never leaks an ID.
	if !slices.Contains(found.access.Providers(), subj.Provider) {
		return mentions.Expanded{Kind: mentions.ExpandedUnavailable, Reason: NotOfferedReason}, nil
	}
	return mentions.Expanded{
		Kind: mentions.ExpandedOK,
		Attributes: []mentions.Attribute{
			{Name: "provider", Value: string(subj.Provider)},
			{Name: "model", Value: string(subj.Model)},
			{Name: "name", Value: BoundedMentionName(found.modelName)},
			{Name: "providerName", Value: BoundedMentionName(providerName)},
		},
		Content: []mentions.ContentBlock{},
	}, nil
}

type offeredInfo struct {
	modelName string
	access    SessionModelsAccess
}

func (e *ModelExpander) offered(ctx context.Context, rawSubject delta.JsonValue, at mentions.ExpandAt) (*offeredInfo, error) {
	if e.Scope == nil || at.Objects == nil {
		return nil, nil
	}
	subj, ok := parseModelSubject(rawSubject)
	if !ok {
		return nil, nil
	}
	access, err := e.Scope.WaitComplete(ctx, at.Objects.SessionWorkspace())
	if err != nil {
		return nil, err
	}
	if access == nil || !access.HasWorkerTick() {
		return nil, nil
	}
	name, err := access.DefinitionName(ctx, subj.Provider, subj.Model)
	if err != nil {
		if isNotOfferedError(err) {
			return nil, nil
		}
		return nil, err
	}
	return &offeredInfo{modelName: name, access: access}, nil
}

func isNotOfferedError(err error) bool {
	if pe, ok := err.(*data.PluginError); ok {
		return pe.Code == NotOfferedCode || pe.Code == providersNotOfferedCodeCompat
	}
	return false
}

const providersNotOfferedCodeCompat = "p4.providers.not-offered"

func parseModelSubject(raw delta.JsonValue) (ModelSubject, bool) {
	obj, ok := raw.(*delta.JsonObject)
	if !ok || obj == nil {
		return ModelSubject{}, false
	}
	p, _ := obj.Value("provider").(string)
	m, _ := obj.Value("model").(string)
	if p == "" || m == "" {
		return ModelSubject{}, false
	}
	return ModelSubject{Provider: ProviderID(p), Model: ModelID(m)}, true
}

// BoundedMentionName cuts `name` to MentionNameMax runes plus an ellipsis when longer.
// Upstream: apps/p4/plugins/providers/model-expansion.ts:135-137.
func BoundedMentionName(name string) string {
	if utf8.RuneCountInString(name) <= MentionNameMax {
		return name
	}
	runes := []rune(name)
	return string(runes[:MentionNameMax]) + "…"
}

// ThinkingExpander implements mentions.MentionTypeWorker for ThinkingMention.
// Always readable; expands to `[level]`.
// Upstream: apps/p4/plugins/providers/model-expansion.ts:140-143.
type ThinkingExpander struct{}

// Available always returns readable for a thinking level mention.
func (ThinkingExpander) Available(_ context.Context, _ delta.JsonValue, _ mentions.ExpandAt) (mentions.Availability, error) {
	return mentions.Availability{Kind: mentions.AvailabilityReadable}, nil
}

// Expand returns an expanded block with attribute `level`.
func (ThinkingExpander) Expand(_ context.Context, rawSubject delta.JsonValue, _ mentions.ExpandAt, _ mentions.Budget) (mentions.Expanded, error) {
	obj, _ := rawSubject.(*delta.JsonObject)
	level, _ := obj.Value("level").(string)
	return mentions.Expanded{
		Kind:       mentions.ExpandedOK,
		Attributes: []mentions.Attribute{{Name: "level", Value: level}},
		Content:    []mentions.ContentBlock{},
	}, nil
}

// RegisterModelMentionWorker registers ModelMention and ThinkingMention expanders
// on `reg`.
// Upstream: apps/p4/plugins/providers/model-expansion.ts:45-48.
func RegisterModelMentionWorker(reg *mentions.MentionExpanderRegistry, scope ExpansionScope, checkTimeout ...time.Duration) {
	if reg == nil {
		return
	}
	timeout := DefaultMentionCheckTimeout
	if len(checkTimeout) > 0 && checkTimeout[0] > 0 {
		timeout = checkTimeout[0]
	}
	reg.Register(PluginName, ModelMention, &ModelExpander{Scope: scope, CheckTimeout: timeout})
	reg.Register(PluginName, ThinkingMention, ThinkingExpander{})
}
