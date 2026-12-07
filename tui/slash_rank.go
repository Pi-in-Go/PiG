package tui

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
)

const (
	skillNamespace = "skill:"
	// DefaultSkillIcon is the leading glyph shown for the collapsed `skill:`
	// namespace row and individual skills in modern autocomplete style when no
	// icon was set on the command.
	DefaultSkillIcon = "✦"
)

type slashRankEntry struct {
	cmd     SlashCommand
	name    string
	label   string
	desc    string
	origIdx int
}

// subsequenceMatch reports whether query is a subsequence of target.
func subsequenceMatch(query, target string) bool {
	if len(query) == 0 {
		return true
	}
	if len(query) > len(target) {
		return false
	}
	qi := 0
	for ti := 0; ti < len(target) && qi < len(query); ti++ {
		if query[qi] == target[ti] {
			qi++
		}
	}
	return qi == len(query)
}

// subsequenceScore computes a ranked-tier subsequence score:
// 100 exact, 80 prefix, 60 substring, max(1, 40 - gaps*5) subsequence, 0 no match.
func subsequenceScore(query, target string) float64 {
	if len(query) == 0 {
		return 1
	}
	if target == query {
		return 100
	}
	if strings.HasPrefix(target, query) {
		return 80
	}
	if strings.Contains(target, query) {
		return 60
	}
	qi := 0
	gaps := 0
	lastMatchIdx := -1
	for ti := 0; ti < len(target) && qi < len(query); ti++ {
		if query[qi] == target[ti] {
			if lastMatchIdx >= 0 && ti-lastMatchIdx > 1 {
				gaps++
			}
			lastMatchIdx = ti
			qi++
		}
	}
	if qi != len(query) {
		return 0
	}
	s := 40 - gaps*5
	if s < 1 {
		return 1
	}
	return float64(s)
}

// scoreCommandTextMatch scores a command name against lowerPrefix:
// 1000 exact, 900 prefix (flat so registration order holds under stable sort),
// otherwise subsequenceScore if subsequenceMatch, else 0.
func scoreCommandTextMatch(lowerPrefix, lowerTarget string) float64 {
	if len(lowerPrefix) == 0 {
		return 1
	}
	if lowerPrefix == lowerTarget {
		return 1000
	}
	if strings.HasPrefix(lowerTarget, lowerPrefix) {
		return 900
	}
	if subsequenceMatch(lowerPrefix, lowerTarget) {
		return subsequenceScore(lowerPrefix, lowerTarget)
	}
	return 0
}

// commandBreakoutTier returns 1000 on exact match, 900 on leading prefix match, else 0.
func commandBreakoutTier(lowerPrefix, lowerTarget string) float64 {
	if lowerPrefix == lowerTarget {
		return 1000
	}
	if strings.HasPrefix(lowerTarget, lowerPrefix) {
		return 900
	}
	return 0
}

// skillBareNameBreakoutTier matches a bare skill name from the start or any
// hyphen-delimited segment. Exact bare-name hit gets 1000; prefix or segment
// prefix gets 900; else 0.
func skillBareNameBreakoutTier(lowerPrefix, lowerBareName string) float64 {
	if len(lowerPrefix) == 0 {
		return 0
	}
	if lowerPrefix == lowerBareName {
		return 1000
	}
	if strings.HasPrefix(lowerBareName, lowerPrefix) {
		return 900
	}
	segmentStart := 0
	for segmentStart < len(lowerBareName) {
		for segmentStart < len(lowerBareName) && lowerBareName[segmentStart] != '-' {
			segmentStart++
		}
		segmentStart++
		if segmentStart >= len(lowerBareName) {
			break
		}
		if strings.HasPrefix(lowerBareName[segmentStart:], lowerPrefix) {
			return 900
		}
	}
	return 0
}

// strongestCommandTier returns the highest exact/prefix tier across all non-skill commands.
func strongestCommandTier(entries []slashRankEntry, lowerPrefix string) float64 {
	var tier float64
	for _, e := range entries {
		if e.name == "" || strings.HasPrefix(e.name, skillNamespace) {
			continue
		}
		if t := commandBreakoutTier(lowerPrefix, strings.ToLower(e.name)); t > tier {
			tier = t
		}
		for _, alias := range e.cmd.Aliases {
			if t := commandBreakoutTier(lowerPrefix, strings.ToLower(alias)); t > tier {
				tier = t
			}
		}
		if tier == 1000 {
			break
		}
	}
	return tier
}

// rankModernSlashCommands orders and filters slash commands for the modern
// autocomplete style, including prefix strength, subsequence scoring, alias
// matching, live descriptions, icons, and `skill:` collapsing into one
// `skill:` row with a count.
func rankModernSlashCommands(cmds []SlashCommand, prefix string) []AutocompleteItem {
	lowerPrefix := strings.ToLower(prefix)

	entries := make([]slashRankEntry, 0, len(cmds))
	for i, c := range cmds {
		name := c.commandName()
		if name == "" {
			continue
		}
		label := c.Label
		if label == "" {
			label = name
		}
		desc := c.Description
		if c.LiveDescription != nil {
			if live := c.LiveDescription(); live != "" {
				desc = live
			}
		}
		entries = append(entries, slashRankEntry{
			cmd:     c,
			name:    name,
			label:   label,
			desc:    desc,
			origIdx: i,
		})
	}

	type rankedItem struct {
		item  AutocompleteItem
		score float64
	}

	var ranked []rankedItem
	collapseSkills := !strings.HasPrefix(lowerPrefix, skillNamespace)
	approachesNamespace := strings.HasPrefix(skillNamespace, lowerPrefix)
	var commandTier float64
	if collapseSkills && !approachesNamespace {
		commandTier = strongestCommandTier(entries, lowerPrefix)
	}

	skillCount := 0
	var skillIcon string

	addRanked := func(e slashRankEntry, nameScore float64) {
		score := nameScore
		value := e.name
		label := e.label
		if lowerPrefix != "" {
			for _, alias := range e.cmd.Aliases {
				if alias == e.name {
					continue
				}
				aliasScore := scoreCommandTextMatch(lowerPrefix, strings.ToLower(alias))
				if aliasScore == 0 || aliasScore <= score {
					continue
				}
				score = aliasScore
				value = alias
				label = alias
			}
		}
		if score == 0 {
			return
		}
		ranked = append(ranked, rankedItem{
			score: score,
			item: AutocompleteItem{
				Value:       value,
				Label:       label,
				Description: e.desc,
				Icon:        e.cmd.Icon,
			},
		})
	}

	for _, e := range entries {
		var skillTier float64
		if strings.HasPrefix(e.name, skillNamespace) {
			if collapseSkills && approachesNamespace {
				skillCount++
				if skillIcon == "" {
					skillIcon = e.cmd.Icon
				}
				continue
			}
			if lowerPrefix != "" {
				skillTier = skillBareNameBreakoutTier(lowerPrefix, strings.ToLower(strings.TrimPrefix(e.name, skillNamespace)))
			} else {
				skillTier = 950
			}
			if collapseSkills && skillTier <= commandTier {
				continue
			}
		}
		nameScore := scoreCommandTextMatch(lowerPrefix, strings.ToLower(e.name))
		if skillTier > nameScore {
			nameScore = skillTier
		}
		addRanked(e, nameScore)
	}

	if skillCount > 0 {
		plural := "s"
		if skillCount == 1 {
			plural = ""
		}
		if skillIcon == "" {
			skillIcon = DefaultSkillIcon
		}
		group := slashRankEntry{
			name:  skillNamespace,
			label: skillNamespace,
			desc:  fmt.Sprintf("%d skill%s", skillCount, plural),
			cmd:   SlashCommand{Name: skillNamespace, Icon: skillIcon},
		}
		var groupScore float64 = 950
		if lowerPrefix != "" {
			groupScore = scoreCommandTextMatch(lowerPrefix, skillNamespace)
		}
		addRanked(group, groupScore)
	}

	sort.SliceStable(ranked, func(i, j int) bool {
		return ranked[i].score > ranked[j].score
	})

	out := make([]AutocompleteItem, len(ranked))
	for i, r := range ranked {
		out[i] = r.item
	}
	return out
}

// isSkillNamespaceCompletion reports whether item is the collapsed `skill:`
// namespace row being completed from a leading slash-command prefix.
func isSkillNamespaceCompletion(item AutocompleteItem, prefix string) bool {
	return item.Value == skillNamespace && strings.HasPrefix(strings.TrimLeftFunc(prefix, unicode.IsSpace), "/")
}
