package providers

import (
	"testing"

	. "github.com/Pi-in-Go/PiG/internal/modelgen"
)

// Ports Pi 1685f685f (#13023 / #12996): Qwen Token Plan models with effort levels and a thinking
// toggle allow `off` (no off:null in thinkingLevelMap), models without a toggle keep off:null, and
// toggle-only models with a budget range set compat.thinkingTokenBudgetField = "thinking_budget".
func TestQwenTokenPlanThinkingOffAndBudgetCap(t *testing.T) {
	specs := []provBSpec{
		{
			ID:        "qwen3.8-max",
			Name:      "Qwen 3.8 Max",
			Reasoning: `"supported":true,"toggle":true,"effort":["low","medium","xhigh"],"budget":{"min":0,"max":32768}`,
		},
		{
			ID:        "glm-5.3",
			Name:      "GLM 5.3",
			Reasoning: `"supported":true,"effort":["low","high","max"]`,
		},
		{
			ID:        "qwen3.7-max",
			Name:      "Qwen 3.7 Max",
			Reasoning: `"supported":true,"toggle":true,"budget":{"min":0,"max":32768}`,
		},
		{
			ID:        "kimi-k2.5",
			Name:      "Kimi K2.5",
			Reasoning: `"supported":true,"toggle":true,"budget":{}`,
		},
	}
	sources := &CatalogSources{ModelsDev: provBModelsDev(t, map[string][]provBSpec{"alibaba-token-plan": specs})}

	catalog, err := provBBuild(t, "qwen-token-plan", sources, false)
	if err != nil {
		t.Fatal(err)
	}
	models := provBModelsOf(catalog)

	// qwen3.8-max has effort + toggle: off must be omitted (not null), and no thinkingTokenBudgetField.
	qwen38 := models["qwen3.8-max"]
	if qwen38 == nil {
		t.Fatal("missing qwen3.8-max")
	}
	if lm := qwen38.Object("thinkingLevelMap"); lm == nil {
		t.Fatal("qwen3.8-max missing thinkingLevelMap")
	} else if lm.Has("off") {
		t.Errorf("qwen3.8-max thinkingLevelMap should omit off, got %s", provBField(qwen38, "thinkingLevelMap"))
	}
	if compat := qwen38.Object("compat"); compat.Has("thinkingTokenBudgetField") {
		t.Errorf("qwen3.8-max should not set thinkingTokenBudgetField, got %s", provBField(qwen38, "compat"))
	}

	// glm-5.3 has effort without toggle: off stays null.
	glm53 := models["glm-5.3"]
	if glm53 == nil {
		t.Fatal("missing glm-5.3")
	}
	if lm := glm53.Object("thinkingLevelMap"); lm == nil {
		t.Fatal("glm-5.3 missing thinkingLevelMap")
	} else if v, ok := lm.Get("off"); !ok || v != nil {
		t.Errorf("glm-5.3 thinkingLevelMap.off = (%v, %v), want (nil, true)", v, ok)
	}

	// qwen3.7-max is toggle-only with a budget range: gets thinkingTokenBudgetField = "thinking_budget".
	qwen37 := models["qwen3.7-max"]
	if qwen37 == nil {
		t.Fatal("missing qwen3.7-max")
	}
	if compat := qwen37.Object("compat"); compat.Str("thinkingTokenBudgetField") != "thinking_budget" || compat.Bool("supportsReasoningEffort") {
		t.Errorf("qwen3.7-max compat = %s, want supportsReasoningEffort:false and thinkingTokenBudgetField:thinking_budget", provBField(qwen37, "compat"))
	}

	// kimi-k2.5 has budget without a max: stays uncapped.
	kimi := models["kimi-k2.5"]
	if kimi == nil {
		t.Fatal("missing kimi-k2.5")
	}
	if compat := kimi.Object("compat"); compat.Has("thinkingTokenBudgetField") {
		t.Errorf("kimi-k2.5 should not set thinkingTokenBudgetField, got %s", provBField(kimi, "compat"))
	}
}
