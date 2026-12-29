package roamproviders

import (
	"context"
	"slices"
	"strings"
	"unicode"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

const (
	// MentionMatchMin is the lowest rankLabel score a typed query lists (substring=50).
	// Upstream: apps/p4/plugins/providers/model-mention-web.ts:56.
	MentionMatchMin = 50

	// MentionItemsMax is the maximum items a mention source reports (mentions topItems bound).
	// Upstream: apps/p4/plugins/providers/model-mention-web.ts:59.
	MentionItemsMax = 20

	thinkingLabel = "thinking"
)

// ProviderOpenFace describes the Settings face opened when clicking a model mention chip.
type ProviderOpenFace struct {
	Kind string `json:"kind"` // "settings"
}

// ProviderOpenAt describes where clicking a model mention chip navigates,
// extending mentions.OpenAt with the Settings face.
// Upstream: apps/p4/plugins/providers/model-mention-web.ts:47-53.
type ProviderOpenAt struct {
	mentions.OpenAt
	Face ProviderOpenFace `json:"face"`
}

// OpenProvider returns the navigation target for a model mention chip:
// its provider Thing's Settings face seen from `where.Workspace`.
// Upstream: apps/p4/plugins/providers/model-mention-web.ts:47-53.
func OpenProvider(subject ModelSubject, _ string, where mentions.MentionWhere) ProviderOpenAt {
	return ProviderOpenAt{
		OpenAt: mentions.OpenAt{
			Kind: "target",
			Target: &mentions.Target{
				Kind:      "thing",
				Workspace: where.Workspace,
				Thing:     base.ThingId(subject.Provider),
			},
		},
		Face: ProviderOpenFace{Kind: "settings"},
	}
}

func modelMentionKey(subject ModelSubject) string {
	return string(subject.Provider) + ":" + string(subject.Model)
}

func modelSubjectJSON(subject ModelSubject) *delta.JsonObject {
	return delta.JsonObjectOf(
		"provider", string(subject.Provider),
		"model", string(subject.Model),
	)
}

func thinkingSubjectJSON(subject ThinkingSubject) *delta.JsonObject {
	return delta.JsonObjectOf("level", string(subject.Level))
}

// MatchingModels returns up to 20 candidate model mention items for `query` from `rows`
// (which arrive nearest-last). Blank queries list every model in picker order
// (nearest provider first, models by name); typed queries match by model name,
// model id, or provider name + model name with score >= 50, newest first among ties.
// Upstream: apps/p4/plugins/providers/model-mention-web.ts:97-144.
func MatchingModels(rows []ProviderRows, query string) []mentions.SourceItem {
	if strings.TrimSpace(query) == "" {
		return everyMentionModel(rows)
	}
	return rankedMentionModels(rows, query)
}

func everyMentionModel(rows []ProviderRows) []mentions.SourceItem {
	listed := ListedProviders(rows)
	var items []mentions.SourceItem
	for i := len(listed) - 1; i >= 0; i-- {
		group := listed[i]
		for _, m := range group.Models {
			if len(items) == MentionItemsMax {
				return items
			}
			score := 1.0 - float64(len(items))/1000.0
			items = append(items, modelSourceItem(group.Provider, group.ProviderLabel, m.Info, score))
		}
	}
	return items
}

func rankedMentionModels(rows []ProviderRows, query string) []mentions.SourceItem {
	var items []mentions.SourceItem
	for _, row := range rows {
		for _, info := range row.Models {
			s1 := mentions.RankLabel(query, info.Name)
			s2 := mentions.RankLabel(query, string(info.Model))
			s3 := mentions.RankLabel(query, row.Name+" "+info.Name)
			s4 := mentions.RankLabel(query, row.ProviderName+" "+info.Name)
			score := max(s1, max(s2, max(s3, s4)))
			if score >= MentionMatchMin {
				items = append(items, modelSourceItem(row.Provider, row.Name, info, float64(score)))
			}
		}
	}
	slices.SortStableFunc(items, func(a, b mentions.SourceItem) int {
		if b.Score != a.Score {
			if b.Score > a.Score {
				return 1
			}
			return -1
		}
		return compareNumericCaseInsensitive(b.Label, a.Label)
	})
	if len(items) > MentionItemsMax {
		items = items[:MentionItemsMax]
	}
	for i := range items {
		items[i].Score -= float64(i) / 1000.0
	}
	return items
}

func modelSourceItem(provider ProviderID, providerLabel string, info ModelInfo, score float64) mentions.SourceItem {
	subj := ModelSubject{Provider: provider, Model: info.Model}
	return mentions.SourceItem{
		Key:     modelMentionKey(subj),
		Subject: modelSubjectJSON(subj),
		Label:   info.Name,
		Hint:    providerLabel,
		Score:   score,
	}
}

// compareNumericCaseInsensitive mirrors JS Intl.Collator(undefined, { numeric: true, sensitivity: "base" }).
func compareNumericCaseInsensitive(a, b string) int {
	ra := []rune(a)
	rb := []rune(b)
	ia, ib := 0, 0
	for ia < len(ra) && ib < len(rb) {
		da := unicode.IsDigit(ra[ia])
		db := unicode.IsDigit(rb[ib])
		if da && db {
			// Compare numeric chunks by value (ignoring leading zeros unless values equal).
			sa, sb := ia, ib
			for ia < len(ra) && unicode.IsDigit(ra[ia]) {
				ia++
			}
			for ib < len(rb) && unicode.IsDigit(rb[ib]) {
				ib++
			}
			na := trimLeadingZeros(ra[sa:ia])
			nb := trimLeadingZeros(rb[sb:ib])
			if len(na) != len(nb) {
				if len(na) < len(nb) {
					return -1
				}
				return 1
			}
			for k := range na {
				if na[k] != nb[k] {
					if na[k] < nb[k] {
						return -1
					}
					return 1
				}
			}
			// Equal numeric value: shorter raw digit run first, then continue.
			if (ia - sa) != (ib - sb) {
				if (ia - sa) < (ib - sb) {
					return -1
				}
				return 1
			}
			continue
		}
		la := unicode.ToLower(ra[ia])
		lb := unicode.ToLower(rb[ib])
		if la != lb {
			if la < lb {
				return -1
			}
			return 1
		}
		ia++
		ib++
	}
	if ia < len(ra) {
		return 1
	}
	if ib < len(rb) {
		return -1
	}
	return 0
}

func trimLeadingZeros(runes []rune) []rune {
	i := 0
	for i < len(runes) && runes[i] == '0' {
		i++
	}
	return runes[i:]
}

// MatchingLevels returns thinking level mention items matching `query` (`thinking <level>`),
// preserving Durable's order among equal matches. Blank queries list every level.
// Upstream: apps/p4/plugins/providers/model-mention-web.ts:164-175.
func MatchingLevels(query string) []mentions.SourceItem {
	blank := strings.TrimSpace(query) == ""
	var items []mentions.SourceItem
	for at, level := range harness.THINKING_LEVELS {
		label := thinkingLabel + " " + string(level)
		score := mentions.RankLabel(query, label)
		if score >= MentionMatchMin || blank {
			items = append(items, mentions.SourceItem{
				Key:     string(level),
				Subject: thinkingSubjectJSON(ThinkingSubject{Level: level}),
				Label:   label,
				Score:   float64(score) - float64(at)/100.0,
			})
		}
	}
	return items
}

// ModelSourceFn builds a mentions.SourceFunc for ModelMention using `getRows`
// to fetch the workspace's model rows for `"own"` or `"new"` agents.
// Upstream: apps/p4/plugins/providers/model-mention-web.ts:68-90.
func ModelSourceFn(
	getRows func(ctx context.Context, workspace base.WorkspaceId, agents AgentsScope) ([]ProviderRows, bool, error),
) mentions.SourceFunc {
	return func(ctx context.Context, query string, where mentions.MentionWhere, scope mentions.MentionScope, _ bool, purpose mentions.SourcePurpose) (mentions.Found, error) {
		if purpose != mentions.PurposeInsert {
			return mentions.Found{Query: query, Items: []mentions.SourceItem{}, Done: true}, nil
		}
		agents := AgentsNew
		if where.Session != "" && string(scope.Workspace) == string(where.Session) {
			agents = AgentsOwn
		}
		rows, loaded, err := getRows(ctx, scope.Workspace, agents)
		if err != nil {
			return mentions.Found{Query: query, Items: []mentions.SourceItem{}, Done: true, Error: err.Error()}, err
		}
		if !loaded {
			return mentions.Found{Query: query, Items: []mentions.SourceItem{}, Done: false}, nil
		}
		return mentions.Found{Query: query, Items: MatchingModels(rows, query), Done: true}, nil
	}
}

// ThinkingSourceFn returns the mentions.SourceFunc for ThinkingMention
// (listed only for insert purpose in the composer's own base place).
// Upstream: apps/p4/plugins/providers/model-mention-web.ts:156-161.
func ThinkingSourceFn() mentions.SourceFunc {
	return func(_ context.Context, query string, _ mentions.MentionWhere, _ mentions.MentionScope, basePlace bool, purpose mentions.SourcePurpose) (mentions.Found, error) {
		if purpose == mentions.PurposeOpen || !basePlace {
			return mentions.Found{Query: query, Items: []mentions.SourceItem{}, Done: true}, nil
		}
		return mentions.Found{Query: query, Items: MatchingLevels(query), Done: true}, nil
	}
}

// ModelMentionPageEntries returns the MentionTypePage entries for ModelMention
// and ThinkingMention.
// Upstream: apps/p4/plugins/providers/model-mention-web.ts:30-44.
func ModelMentionPageEntries(
	getRows func(ctx context.Context, workspace base.WorkspaceId, agents AgentsScope) ([]ProviderRows, bool, error),
) []mentions.MentionTypeEntry {
	return []mentions.MentionTypeEntry{
		{
			Plugin: PluginName,
			Type:   ModelMention,
			Group:  mentions.GroupOwn,
			Page: mentions.MentionTypePage{
				Title:  Message("modelsTitle"),
				Icon:   "auto-awesome",
				Search: ModelSourceFn(getRows),
				Open: func(subject delta.JsonValue, label string, where mentions.MentionWhere) *mentions.OpenAt {
					obj, ok := subject.(*delta.JsonObject)
					if !ok {
						return nil
					}
					p, _ := obj.Value("provider").(string)
					m, _ := obj.Value("model").(string)
					res := OpenProvider(ModelSubject{Provider: ProviderID(p), Model: ModelID(m)}, label, where)
					return &res.OpenAt
				},
				Describe: func(_ delta.JsonValue) contracts.MessageData {
					return Message("modelMention")
				},
			},
		},
		{
			Plugin: PluginName,
			Type:   ThinkingMention,
			Group:  mentions.GroupOwn,
			Page: mentions.MentionTypePage{
				Title:  Message("thinkingTitle"),
				Icon:   "steps",
				Search: ThinkingSourceFn(),
				Describe: func(_ delta.JsonValue) contracts.MessageData {
					return Message("thinkingMention")
				},
			},
		},
	}
}
