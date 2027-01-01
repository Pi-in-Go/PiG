package modelgen

// Ports packages/ai/catalog/families/google.ts: Google Gemini and Gemma models.

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	gemma4       = regexp.MustCompile(`gemma-?4`)
	geminiMajor  = regexp.MustCompile(`gemini(?:-live)?-(\d+)`)
	gemini3Level = regexp.MustCompile(`gemini-3(?:\.\d+)?-(?:pro|flash)`)
)

// The generator runs without a built AI package. Match packages/ai/src/api/google-model-id.ts on versioned names and use the source's effort levels for unversioned aliases.
func applyGoogleFamilyRules(model ChatModel) {
	if api := model.Str("api"); api != "google-generative-ai" && api != "google-vertex" {
		return
	}
	id := strings.ToLower(model.Str("id"))
	var major float64
	if match := geminiMajor.FindStringSubmatch(id); match != nil {
		major, _ = strconv.ParseFloat(match[1], 64)
	}
	hasLevels := model.Has("thinkingLevelMap")
	gemini3OrLater := major >= 3 || hasLevels && strings.Contains(id, "gemini")
	thinking := "budget"
	if hasLevels || major >= 4 || gemini3Level.MatchString(id) || id == "gemini-flash-latest" || id == "gemini-flash-lite-latest" || gemma4.MatchString(id) {
		thinking = "level"
	}
	flags := O("thinkingConfig", thinking, "requiresToolCallId", gemini3OrLater, "supportsStrictMode", gemini3OrLater)
	model.Set("compat", Spread(flags, model.Object("compat")))
}

// GoogleThinkingLevels returns Gemini effort levels from models.dev, with a Gemma 4 fallback; nil when neither applies.
func GoogleThinkingLevels(modelID string, reasoningOptions []ModelsDevReasoningOption) *Obj {
	if effortMap := GetEffortThinkingLevelMap(reasoningOptions); effortMap != nil {
		return effortMap
	}
	if gemma4.MatchString(strings.ToLower(modelID)) {
		return O("off", nil, "minimal", "MINIMAL", "low", nil, "medium", nil, "high", "HIGH")
	}
	return nil
}
