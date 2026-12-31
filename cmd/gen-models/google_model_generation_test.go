package main

import (
	"maps"
	"path/filepath"
	"testing"
)

// packages/ai/test/google-model-generation.test.ts:62-88. The rolling alias has fewer levels than the versioned Flash model in the same input.
func TestGoogleModelGeneration(t *testing.T) {
	isolateGeneratorEnvironment(t)
	model := func(id string, efforts ...string) map[string]any {
		m := sourceModel(id, map[string]any{})
		reasoning := map[string]any{"supported": true}
		if efforts != nil {
			reasoning["effort"] = efforts
		}
		m["capabilities"] = map[string]any{"tools": map[string]any{"supported": true}, "reasoning": reasoning}
		return m
	}
	helium := model("gemini-helium", "minimal", "low", "medium", "high", "xhigh")
	source := providerCatalog("google", helium, model("gemini-3.5-flash", "minimal", "low", "medium", "high"),
		model("gemini-flash-latest", "low", "medium", "high"), model("gemini-2.5-flash"), model("gemma-4-31b-it"))
	maps.Copy(source, providerCatalog("google-vertex", helium, model("gemini-2.5-pro")))
	root := t.TempDir()
	out := filepath.Join(root, "catalog")
	status, stdout, stderr := runGeneratorSubprocess(t, root, source, "--json-only", "--json-output", out)
	if status != 0 || stderr != "" {
		t.Fatalf("generator status %d\n%s\n%s", status, stdout, stderr)
	}
	google := decodeJSONObject(t, filepath.Join(out, "providers", "google.json"))
	vertex := decodeJSONObject(t, filepath.Join(out, "providers", "google-vertex.json"))
	const level = `{"thinkingConfig":"level","requiresToolCallId":true,"supportsStrictMode":true}`
	const budget = `{"thinkingConfig":"budget","requiresToolCallId":false,"supportsStrictMode":false}`
	assertGeneratedJSON(t, generatedModelField(t, google["gemini-helium"], "compat"), level)
	alias := google["gemini-flash-latest"]
	assertGeneratedJSON(t, generatedModelField(t, alias, "compat"), level)
	assertGeneratedJSON(t, generatedModelField(t, generatedModelField(t, alias, "thinkingLevelMap"), "minimal"), `null`)
	assertGeneratedJSON(t, generatedModelField(t, google["gemini-2.5-flash"], "compat"), budget)
	assertGeneratedJSON(t, generatedModelField(t, google["gemma-4-31b-it"], "compat"), `{"thinkingConfig":"level","requiresToolCallId":false,"supportsStrictMode":false}`)
	assertGeneratedJSON(t, generatedModelField(t, vertex["gemini-helium"], "compat"), level)
	assertGeneratedJSON(t, generatedModelField(t, vertex["gemini-2.5-pro"], "compat"), budget)
}
