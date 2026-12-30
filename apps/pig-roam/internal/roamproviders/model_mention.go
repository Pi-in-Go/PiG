package roamproviders

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// ModelSubject is what a model mention names: a model provider Thing ID and a model ID there.
// Upstream: apps/p4/plugins/providers/model-mention.ts:17-23.
type ModelSubject struct {
	Provider ProviderID `json:"provider"`
	Model    ModelID    `json:"model"`
}

// ModelSubjectSchema validates ModelSubject on the wire and in stored drafts.
// Upstream: apps/p4/plugins/providers/model-mention.ts:17-20.
var ModelSubjectSchema = contracts.Obj(
	contracts.Prop("provider", contracts.Str(contracts.Min(1), contracts.Max(200))),
	contracts.Prop("model", contracts.Str(contracts.Min(1), contracts.Max(200))),
)

// ModelMention is the `@` mention type for models (`pi.providers.model`).
// Upstream: apps/p4/plugins/providers/model-mention.ts:26.
var ModelMention = mentions.DefineMentionType(PluginID("model"), ModelSubjectSchema)

// ThinkingSubject is what a thinking-level mention names.
// Upstream: apps/p4/plugins/providers/model-mention.ts:29-32.
type ThinkingSubject struct {
	Level harness.ThinkingLevel `json:"level"`
}

// ThinkingSubjectSchema validates ThinkingSubject against Durable's 7 thinking levels.
// Upstream: apps/p4/plugins/providers/model-mention.ts:29.
var ThinkingSubjectSchema = contracts.Obj(
	contracts.Prop("level", contracts.OneOf("off", "minimal", "low", "medium", "high", "xhigh", "max")),
)

// ThinkingMention is the `@` mention type for thinking levels (`pi.providers.thinking`).
// Upstream: apps/p4/plugins/providers/model-mention.ts:35.
var ThinkingMention = mentions.DefineMentionType(PluginID("thinking"), ThinkingSubjectSchema)
