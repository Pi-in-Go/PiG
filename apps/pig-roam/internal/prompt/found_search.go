package prompt

import (
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
)

// Ported from apps/p4/plugins/prompt/found-search.ts.

const (
	// DescriptionMin is the lowest rankLabel score a description match counts with:
	// substring (50), word-prefix (60), prefix (80), exact (100); never in-order letters (found-search.ts:52).
	DescriptionMin = 50
	// ItemsMax is the maximum number of completion items returned per source (found-search.ts:55).
	ItemsMax = 20
)

// SkillSourceItem is one `@` completion item for a matched skill (found-search.ts:24-31).
type SkillSourceItem struct {
	Key     string       `json:"key"`
	Label   string       `json:"label"`
	Score   float64      `json:"score"`
	Subject SkillSubject `json:"subject"`
	Hint    string       `json:"hint"`
}

// TemplateTextItem is one `/` completion item for a matched prompt template (found-search.ts:38-45).
type TemplateTextItem struct {
	Key    string  `json:"key"`
	Label  string  `json:"label"`
	Score  float64 `json:"score"`
	Insert string  `json:"insert"`
	Hint   string  `json:"hint"`
}

// MatchingSkills returns up to ItemsMax offered skills from found matching query, best first (found-search.ts:20-32).
func MatchingSkills(found FoundSkillsResult, switches Switches, query string) []SkillSourceItem {
	entries := Offered(found.Skills, switches).Offered
	return matchOffered(entries, query, func(s Skill) (string, string) {
		return s.Name, s.Description
	}, func(s Skill, score float64) SkillSourceItem {
		return SkillSourceItem{
			Key:     s.Name,
			Label:   s.Name,
			Score:   score,
			Subject: SkillSubject{Name: s.Name},
			Hint:    s.Description,
		}
	}, func(it SkillSourceItem) float64 {
		return it.Score
	})
}

// MatchingTemplates returns up to ItemsMax offered prompt templates from found matching query,
// each inserting "/<name> " and showing "<argumentHint> · <description>" when hinted (found-search.ts:38-46).
func MatchingTemplates(found FoundTemplatesResult, switches Switches, query string) []TemplateTextItem {
	entries := Offered(found.Templates, switches).Offered
	return matchOffered(entries, query, func(t Template) (string, string) {
		return t.Name, t.Description
	}, func(t Template, score float64) TemplateTextItem {
		hint := t.Description
		if t.ArgumentHint != "" {
			hint = t.ArgumentHint + " · " + t.Description
		}
		return TemplateTextItem{
			Key:    t.Name,
			Label:  t.Name,
			Score:  score,
			Insert: "/" + t.Name + " ",
			Hint:   hint,
		}
	}, func(it TemplateTextItem) float64 {
		return it.Score
	})
}

func matchOffered[T any, I any](
	entries []T,
	query string,
	nameDesc func(T) (string, string),
	makeItem func(T, float64) I,
	scoreOf func(I) float64,
) []I {
	items := make([]I, 0, len(entries))
	for at, entry := range entries {
		name, desc := nameDesc(entry)
		byName := mentions.RankLabel(query, name)
		byDesc := mentions.RankLabel(query, desc)
		if byDesc < DescriptionMin {
			byDesc = 0
		}
		best := byName
		if byDesc > best {
			best = byDesc
		}
		if best > 0 {
			score := float64(best) - float64(at)/1000.0
			items = append(items, makeItem(entry, score))
		}
	}
	slices.SortStableFunc(items, func(a, b I) int {
		sa, sb := scoreOf(a), scoreOf(b)
		if sa > sb {
			return -1
		}
		if sa < sb {
			return 1
		}
		return 0
	})
	if len(items) > ItemsMax {
		items = items[:ItemsMax]
	}
	return items
}
