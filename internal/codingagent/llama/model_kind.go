// SPDX-License-Identifier: MIT
package llama

// Kinds of llama.cpp router models (preset, models directory, Hugging Face cache) and the order and labels Pi lists them with.
// Ports packages/coding-agent/src/extensions/llama/model-kind.ts.

import (
	"cmp"
	"strings"

	"github.com/Pi-in-Go/PiG/internal/jsstring"
)

// LlamaModelKindType discriminates where a llama.cpp router model comes from.
type LlamaModelKindType string

const (
	LlamaModelKindPreset      LlamaModelKindType = "preset"
	LlamaModelKindModelsDir   LlamaModelKindType = "models-dir"
	LlamaModelKindCache       LlamaModelKindType = "cache"
	LlamaModelKindPresetRepo  LlamaModelKindType = "preset-repo"
	LlamaModelKindPresetDraft LlamaModelKindType = "preset-draft"
	// LlamaModelKindUnknown is a server that reports no known source, such as a single-model llama-server.
	LlamaModelKindUnknown LlamaModelKindType = "unknown"
)

// LlamaModelKind describes where a router model comes from. A cache entry from a repository a preset loads is a second
// entry for the preset's files: the same model without the preset's settings, or its draft model.
type LlamaModelKind struct {
	Type   LlamaModelKindType
	Preset string
}

// LlamaCatalogEntry pairs a catalog model with its classified kind.
type LlamaCatalogEntry struct {
	Model LlamaModelInfo
	Kind  LlamaModelKind
}

// ClassifyLlamaModels returns each catalog entry with its kind, in catalog order.
func ClassifyLlamaModels(catalog []LlamaModelInfo) []LlamaCatalogEntry {
	repos := presetRepos(catalog, "--hf-repo")
	drafts := presetRepos(catalog, "--hf-repo-draft")
	entries := make([]LlamaCatalogEntry, len(catalog))
	for i, model := range catalog {
		entries[i] = LlamaCatalogEntry{Model: model, Kind: kindOf(model, repos, drafts)}
	}
	return entries
}

type presetRepo struct {
	preset string
	// Lowercase `owner/name` or `owner/name:tag`, as the preset names it.
	repo string
}

// The router renders each preset option under its long flag name (`--hf-repo`, `--hf-repo-draft`).
func presetRepos(catalog []LlamaModelInfo, flag string) []presetRepo {
	var repos []presetRepo
	for _, model := range catalog {
		if model.Source != "preset" {
			continue
		}
		args := model.Status.Args
		for index := 0; index < len(args)-1; index++ {
			if args[index] == flag {
				repos = append(repos, presetRepo{preset: model.ID, repo: jsstring.ToLower(args[index+1])})
			}
		}
	}
	return repos
}

func kindOf(model LlamaModelInfo, repos, drafts []presetRepo) LlamaModelKind {
	switch model.Source {
	case "preset":
		return LlamaModelKind{Type: LlamaModelKindPreset}
	case "models_dir":
		return LlamaModelKind{Type: LlamaModelKindModelsDir}
	case "cache":
		for _, entry := range repos {
			if cacheEntryOf(model.ID, entry.repo) {
				return LlamaModelKind{Type: LlamaModelKindPresetRepo, Preset: entry.preset}
			}
		}
		for _, entry := range drafts {
			if cacheEntryOf(model.ID, entry.repo) {
				return LlamaModelKind{Type: LlamaModelKindPresetDraft, Preset: entry.preset}
			}
		}
		return LlamaModelKind{Type: LlamaModelKindCache}
	default:
		return LlamaModelKind{Type: LlamaModelKindUnknown}
	}
}

// Cache IDs are `owner/name:tag`. A preset naming no tag lets llama.cpp pick the quantization,
// so every cached tag of that repository counts: Pi cannot tell which one the router picked.
func cacheEntryOf(id, repo string) bool {
	lower := jsstring.ToLower(id)
	if strings.Contains(repo, ":") {
		return lower == repo
	}
	return strings.HasPrefix(lower, repo+":")
}

// LlamaModelRank returns Model.rank: presets and own model files first, then cache entries, then the preset's second entries.
func LlamaModelRank(kind LlamaModelKind) int {
	switch kind.Type {
	case LlamaModelKindPreset, LlamaModelKindModelsDir, LlamaModelKindUnknown:
		return 0
	case LlamaModelKindCache:
		return 1
	case LlamaModelKindPresetRepo:
		return 2
	case LlamaModelKindPresetDraft:
		return 3
	default:
		return 0
	}
}

// LlamaModelLabel returns Model.label: the kind in a few words, naming the preset for its second entries.
func LlamaModelLabel(kind LlamaModelKind) string {
	switch kind.Type {
	case LlamaModelKindPreset:
		return "preset"
	case LlamaModelKindModelsDir:
		return "models-dir"
	case LlamaModelKindCache:
		return "hf cache"
	case LlamaModelKindPresetRepo:
		return "hf cache · same repo as " + kind.Preset
	case LlamaModelKindPresetDraft:
		return "hf cache · draft for " + kind.Preset
	default:
		return ""
	}
}

// CompareLlamaEntries orders /model and /llama entries: loaded models first, then by rank, then by ID.
func CompareLlamaEntries(left, right LlamaCatalogEntry) int {
	leftLoaded := LlamaModelIsLoaded(left.Model)
	rightLoaded := LlamaModelIsLoaded(right.Model)
	if leftLoaded != rightLoaded {
		if leftLoaded {
			return -1
		}
		return 1
	}
	if c := cmp.Compare(LlamaModelRank(left.Kind), LlamaModelRank(right.Kind)); c != 0 {
		return c
	}
	return localeCompare(left.Model.ID, right.Model.ID)
}

// LlamaModelIsLoaded reports whether model is loaded or sleeping (llama.cpp's idle state, which the next request wakes from).
func LlamaModelIsLoaded(model LlamaModelInfo) bool {
	return model.Status.Value == LlamaModelStatusLoaded || model.Status.Value == LlamaModelStatusSleeping
}
