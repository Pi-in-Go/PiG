// SPDX-License-Identifier: MIT
package llama

// pi: packages/coding-agent/src/extensions/llama/model-kind.ts

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/internal/sortx"
)

func llamaRouterArgs(options ...string) []string {
	return append([]string{"llama", "serve", "--host", "127.0.0.1", "--port", "0"}, options...)
}

// Ports packages/coding-agent/test/fixtures/llama-router-catalog.ts.
func routerCatalogFixture() []LlamaModelInfo {
	return []LlamaModelInfo{
		{
			ID:     "qwen3.8-27b",
			Source: "preset",
			Status: LlamaModelInfoStatus{
				Value: LlamaModelStatusUnloaded,
				Args: llamaRouterArgs(
					"--hf-repo-draft", "z-lab/Qwen3.8-27B-DFlash2-GGUF",
					"--model-draft", "Qwen3.8-27B-DFlash2-Q4_K_M.gguf",
					"--alias", "qwen3.8-27b",
					"--hf-repo", "unsloth/Qwen3.8-27B-GGUF",
					"--hf-file", "Qwen3.8-27B-UD-Q4_K_M.gguf",
				),
			},
		},
		{
			ID:     "gemma-3-12b",
			Source: "preset",
			Status: LlamaModelInfoStatus{
				Value: LlamaModelStatusLoaded,
				Args:  llamaRouterArgs("--alias", "gemma-3-12b", "--hf-repo", "ggml-org/gemma-3-12b-it-GGUF"),
			},
		},
		{
			ID:     "my-finetune",
			Source: "models_dir",
			Status: LlamaModelInfoStatus{
				Value: LlamaModelStatusUnloaded,
				Args:  llamaRouterArgs("--model", "my-finetune.gguf"),
			},
		},
		{ID: "unsloth/Qwen3.8-27B-GGUF:Q4_K_M", Source: "cache", Status: LlamaModelInfoStatus{Value: LlamaModelStatusUnloaded}},
		{ID: "z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M", Source: "cache", Status: LlamaModelInfoStatus{Value: LlamaModelStatusUnloaded}},
		{ID: "ggml-org/gemma-3-12b-it-GGUF:Q4_K_M", Source: "cache", Status: LlamaModelInfoStatus{Value: LlamaModelStatusUnloaded}},
		{ID: "ggml-org/gemma-3-12b-it-GGUF:Q8_0", Source: "cache", Status: LlamaModelInfoStatus{Value: LlamaModelStatusUnloaded}},
		{ID: "bartowski/Llama-3.2-3B-Instruct-GGUF:Q4_K_M", Source: "cache", Status: LlamaModelInfoStatus{Value: LlamaModelStatusLoaded}},
	}
}

type rankedModelRow struct {
	ID    string
	Rank  int
	Label string
}

// Ports packages/coding-agent/test/llama-model-kind.test.ts.
func TestClassifyLlamaModels(t *testing.T) {
	listed := func(catalog []LlamaModelInfo) []rankedModelRow {
		entries := ClassifyLlamaModels(catalog)
		sortx.Stable(entries, CompareLlamaEntries)
		out := make([]rankedModelRow, len(entries))
		for i, entry := range entries {
			out[i] = rankedModelRow{
				ID:    entry.Model.ID,
				Rank:  LlamaModelRank(entry.Kind),
				Label: LlamaModelLabel(entry.Kind),
			}
		}
		return out
	}

	t.Run("ranks and labels every kind, listing loaded models first, then by rank and ID", func(t *testing.T) {
		want := []rankedModelRow{
			{"gemma-3-12b", 0, "preset"},
			{"bartowski/Llama-3.2-3B-Instruct-GGUF:Q4_K_M", 1, "hf cache"},
			{"my-finetune", 0, "models-dir"},
			{"qwen3.8-27b", 0, "preset"},
			{"ggml-org/gemma-3-12b-it-GGUF:Q4_K_M", 2, "hf cache · same repo as gemma-3-12b"},
			{"ggml-org/gemma-3-12b-it-GGUF:Q8_0", 2, "hf cache · same repo as gemma-3-12b"},
			{"unsloth/Qwen3.8-27B-GGUF:Q4_K_M", 2, "hf cache · same repo as qwen3.8-27b"},
			{"z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M", 3, "hf cache · draft for qwen3.8-27b"},
		}
		if got := listed(routerCatalogFixture()); !reflect.DeepEqual(got, want) {
			t.Errorf("listed = %+v\nwant   = %+v", got, want)
		}
	})

	t.Run("matches only the named tag when a preset pins one, ignoring case", func(t *testing.T) {
		catalog := []LlamaModelInfo{
			{
				ID:     "qwen",
				Source: "preset",
				Status: LlamaModelInfoStatus{Value: LlamaModelStatusUnloaded, Args: []string{"llama", "serve", "--hf-repo", "Owner/Qwen-GGUF:Q4_K_M"}},
			},
			{ID: "owner/qwen-gguf:Q4_K_M", Source: "cache", Status: LlamaModelInfoStatus{Value: LlamaModelStatusUnloaded}},
			{ID: "owner/qwen-gguf:Q8_0", Source: "cache", Status: LlamaModelInfoStatus{Value: LlamaModelStatusUnloaded}},
			// A shared prefix is not the same repository.
			{ID: "owner/qwen-gguf-draft:Q4_K_M", Source: "cache", Status: LlamaModelInfoStatus{Value: LlamaModelStatusUnloaded}},
		}
		got := listed(catalog)
		type idRank struct {
			id   string
			rank int
		}
		gotShort := make([]idRank, len(got))
		for i, row := range got {
			gotShort[i] = idRank{row.ID, row.Rank}
		}
		want := []idRank{
			{"qwen", 0},
			{"owner/qwen-gguf-draft:Q4_K_M", 1},
			{"owner/qwen-gguf:Q8_0", 1},
			{"owner/qwen-gguf:Q4_K_M", 2},
		}
		if !reflect.DeepEqual(gotShort, want) {
			t.Errorf("listed = %+v, want %+v", gotShort, want)
		}
	})

	t.Run("leaves models without a known source unranked and unlabelled", func(t *testing.T) {
		got := listed([]LlamaModelInfo{{ID: "model.gguf", Status: LlamaModelInfoStatus{Value: LlamaModelStatusLoaded}}})
		want := []rankedModelRow{{"model.gguf", 0, ""}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("listed = %+v, want %+v", got, want)
		}
	})
}

// Ports packages/coding-agent/test/llama-extension.test.ts new rank/label cases.
func TestLlamaProviderRanksAndLabelsModels(t *testing.T) {
	t.Run("lists loaded models first, then by rank and ID, with each model's rank and label", func(t *testing.T) {
		controller := CreateLlamaProvider()
		controller.SetCatalog(routerCatalogFixture(), "http://localhost:9931", true)

		want := []rankedModelRow{
			{"gemma-3-12b", 0, "preset"},
			{"bartowski/Llama-3.2-3B-Instruct-GGUF:Q4_K_M", 1, "hf cache"},
			{"my-finetune", 0, "models-dir"},
			{"qwen3.8-27b", 0, "preset"},
			{"ggml-org/gemma-3-12b-it-GGUF:Q4_K_M", 2, "hf cache · same repo as gemma-3-12b"},
			{"ggml-org/gemma-3-12b-it-GGUF:Q8_0", 2, "hf cache · same repo as gemma-3-12b"},
			{"unsloth/Qwen3.8-27B-GGUF:Q4_K_M", 2, "hf cache · same repo as qwen3.8-27b"},
			{"z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M", 3, "hf cache · draft for qwen3.8-27b"},
		}
		var gotChat []rankedModelRow
		for _, m := range controller.Provider.GetModels() {
			gotChat = append(gotChat, rankedModelRow{m.ID, m.Rank, m.Label})
		}
		if !reflect.DeepEqual(gotChat, want) {
			t.Errorf("GetModels = %+v\nwant      = %+v", gotChat, want)
		}

		var gotClassifiers []rankedModelRow
		for _, m := range controller.Provider.GetAllModels() {
			if cls, ok := m.(ClassifierModel); ok {
				gotClassifiers = append(gotClassifiers, rankedModelRow{cls.ID, cls.Rank, cls.Label})
			}
		}
		if !reflect.DeepEqual(gotClassifiers, want) {
			t.Errorf("classifiers = %+v\nwant        = %+v", gotClassifiers, want)
		}

		// Also verify ModelsProvider carries Rank and Label onto ai.Model and ai.ClassifierModel.
		mp := controller.ModelsProvider()
		aiModels, err := mp.GetModels()
		if err != nil {
			t.Fatalf("ModelsProvider.GetModels: %v", err)
		}
		if len(aiModels) != len(want) || aiModels[len(aiModels)-1].Rank != 3 || aiModels[len(aiModels)-1].Label != "hf cache · draft for qwen3.8-27b" {
			t.Errorf("aiModels last = %+v, want rank=3 draft label", aiModels[len(aiModels)-1])
		}
		allAI, err := mp.GetAllModels()
		if err != nil {
			t.Fatalf("ModelsProvider.GetAllModels: %v", err)
		}
		var aiCls *ai.ClassifierModel
		for _, m := range allAI {
			if cls, ok := m.(*ai.ClassifierModel); ok && cls.ID == "z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M" {
				aiCls = cls
			}
		}
		if aiCls == nil || aiCls.Rank != 3 || aiCls.Label != "hf cache · draft for qwen3.8-27b" {
			t.Errorf("aiCls = %+v, want rank=3 draft label", aiCls)
		}
	})

	t.Run("keeps labelling the repos of a preset that is not selectable", func(t *testing.T) {
		controller := CreateLlamaProvider()
		catalog := slices.Clone(routerCatalogFixture())
		for i := range catalog {
			if catalog[i].ID == "z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M" {
				catalog[i].Status = LlamaModelInfoStatus{Value: LlamaModelStatusLoaded}
			}
		}
		controller.SetCatalog(catalog, "http://localhost:9931", false)

		type idLabel struct {
			id    string
			label string
		}
		var got []idLabel
		for _, m := range controller.Provider.GetModels() {
			got = append(got, idLabel{m.ID, m.Label})
		}
		want := []idLabel{
			{"gemma-3-12b", "preset"},
			{"bartowski/Llama-3.2-3B-Instruct-GGUF:Q4_K_M", "hf cache"},
			{"z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M", "hf cache · draft for qwen3.8-27b"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("GetModels = %+v, want %+v", got, want)
		}
	})
}

// Ports packages/coding-agent/test/llama-ui.test.ts: lists loaded models first, then by rank and ID, with each model's kind.
func TestLlamaViewShowModelsOrderAndKinds(t *testing.T) {
	view := NewLlamaView(func() {})
	done := make(chan LlamaManagerAction, 1)
	go func() {
		done <- view.ShowModels("http://127.0.0.1:9931", routerCatalogFixture())
	}()
	waitFor(t, view, "gemma-3-12b", "z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M")

	rowRe := regexp.MustCompile(`^\s*(→ )?\S+\s{2,}\S`)
	prefixRe := regexp.MustCompile(`^\s*(→ )?`)
	gapRe := regexp.MustCompile(`\s{2,}`)

	rendered := ansiPattern.ReplaceAllString(strings.Join(view.Render(140), "\n"), "")
	var rows []string
	for line := range strings.SplitSeq(rendered, "\n") {
		if !rowRe.MatchString(line) || strings.Contains(line, "http://") {
			continue
		}
		row := prefixRe.ReplaceAllString(line, "")
		row = gapRe.ReplaceAllString(row, " | ")
		rows = append(rows, strings.TrimRight(row, " "))
	}

	view.HandleInput(keyEsc)
	result(t, done)

	want := []string{
		"gemma-3-12b | preset · loaded",
		"bartowski/Llama-3.2-3B-Instruct-GGUF:Q4_K_M | hf cache · loaded",
		"my-finetune | models-dir",
		"qwen3.8-27b | preset",
		"ggml-org/gemma-3-12b-it-GGUF:Q4_K_M | hf cache · same repo as gemma-3-12b",
		"ggml-org/gemma-3-12b-it-GGUF:Q8_0 | hf cache · same repo as gemma-3-12b",
		"unsloth/Qwen3.8-27B-GGUF:Q4_K_M | hf cache · same repo as qwen3.8-27b",
		"z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M | hf cache · draft for qwen3.8-27b",
	}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("rows =\n%s\nwant =\n%s", strings.Join(rows, "\n"), strings.Join(want, "\n"))
	}
}
