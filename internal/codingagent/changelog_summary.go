package codingagent

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/MichaelKinsy/PiG/internal/lazyregexp"
)

// RecentChangelogEntryLimit is the maximum number of releases counted and shown
// in omp's startup summary (RECENT_CHANGELOG_ENTRY_LIMIT in omp utils/changelog.ts).
const RecentChangelogEntryLimit = 3

// uncategorizedChangelogCategory is the bucket for release bullets written above
// any `###` category heading, mirroring omp's UNCATEGORIZED_CHANGELOG_CATEGORY.
const uncategorizedChangelogCategory = "Other"

// changelogCategoryOrder matches omp's CHANGELOG_CATEGORY_ORDER.
var changelogCategoryOrder = []string{
	"Breaking Changes",
	"Added",
	"Changed",
	"Deprecated",
	"Removed",
	"Fixed",
	"Security",
}

// StartupChangelogSelection holds the structured summary inputs for omp's
// compact startup What's New block (ported from omp 19.4.7 utils/changelog.ts).
type StartupChangelogSelection struct {
	SelectedEntries    int
	TotalUnseenEntries int
	LatestVersion      string
	ChangeCount        int
	CategoryCounts     map[string]int
}

type activePigletChangelogState struct {
	mu      sync.RWMutex
	name    string
	version string
	content string
}

var activePigletChangelog activePigletChangelogState

// SetActivePigletChangelog records the running Piglet's name, version, and
// changelog Markdown content. When content is non-empty and name/version are
// set, startup What's New and /changelog use the Piglet's changelog instead of
// PiG's bundled changelog.
func SetActivePigletChangelog(name, version, content string) {
	activePigletChangelog.mu.Lock()
	activePigletChangelog.name = name
	activePigletChangelog.version = version
	activePigletChangelog.content = content
	activePigletChangelog.mu.Unlock()
}

func getActivePigletChangelog() (name, version, content string) {
	activePigletChangelog.mu.RLock()
	name = activePigletChangelog.name
	version = activePigletChangelog.version
	content = activePigletChangelog.content
	activePigletChangelog.mu.RUnlock()
	return name, version, content
}

var (
	changelogH3RE       = lazyregexp.New(`^ {0,3}###(?:[ \t]+(.*?))?[ \t]*#*[ \t]*$`)
	changelogFenceRE    = lazyregexp.New("^ {0,3}(`{3,}|~{3,})")
	changelogBulletRE   = lazyregexp.New(`^([-+*]|\d{1,9}[.)])(?:[ \t]+(.*)|[ \t]*$)`)
	changelogTaskItemRE = lazyregexp.New(`^\[[ xX]\](?:[ \t]+|$)`)
)

// SummarizeChangelogEntries counts top-level list items per `###` category
// across entries, matching omp 19.4.7's summarizeChangelogEntries.
func SummarizeChangelogEntries(entries []ChangelogEntry) (changeCount int, categoryCounts map[string]int) {
	categoryCounts = make(map[string]int)
	for _, entry := range entries {
		category := uncategorizedChangelogCategory
		lines := strings.Split(strings.ReplaceAll(entry.Content, "\r\n", "\n"), "\n")
		inFence := false
		var fenceChar byte
		fenceLen := 0
		inList := false
		listIndent := -1

		for _, line := range lines {
			if inFence {
				trimmed := strings.TrimLeft(line, " ")
				leadingSpaces := len(line) - len(trimmed)
				if leadingSpaces <= 3 && len(trimmed) >= fenceLen {
					allSame := true
					count := 0
					for i := range len(trimmed) {
						if trimmed[i] == fenceChar {
							count++
						} else if trimmed[i] == ' ' || trimmed[i] == '\t' {
							if strings.Trim(trimmed[i:], " \t") != "" {
								allSame = false
							}
							break
						} else {
							allSame = false
							break
						}
					}
					if allSame && count >= fenceLen {
						inFence = false
					}
				}
				continue
			}

			if m := changelogFenceRE.FindStringSubmatch(line); m != nil {
				inFence = true
				fenceChar = m[1][0]
				fenceLen = len(m[1])
				inList = false
				listIndent = -1
				continue
			}

			if m := changelogH3RE.FindStringSubmatch(line); m != nil {
				name := strings.TrimSpace(m[1])
				if name == "" {
					category = uncategorizedChangelogCategory
				} else {
					category = name
				}
				inList = false
				listIndent = -1
				continue
			}

			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}

			indent := countLeadingIndent(line)
			if m := changelogBulletRE.FindStringSubmatch(line[indent:]); m != nil {
				// Top-level list item: either starting a new list (indent <= 3)
				// or continuing at the current top-level list's indent (<= listIndent).
				isTopLevel := (!inList && indent <= 3) || (inList && indent <= listIndent)
				if isTopLevel {
					if !inList || indent < listIndent {
						inList = true
						listIndent = indent
					}
					itemText := strings.TrimSpace(m[2])
					isTask := changelogTaskItemRE.MatchString(itemText)
					if !isTask && itemText == "" {
						continue
					}
					categoryCounts[category]++
					changeCount++
				}
				continue
			}

			// Non-list, non-blank line at column 0..3 breaks an active list unless indented.
			if inList && indent <= listIndent {
				inList = false
				listIndent = -1
			}
		}
	}
	return changeCount, categoryCounts
}

func countLeadingIndent(line string) int {
	i := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	return i
}

// BuildStartupChangelogSelection constructs a StartupChangelogSelection from
// the unseen entries (newest-first), capping the counted releases at
// RecentChangelogEntryLimit as omp's selectStartupChangelog does.
func BuildStartupChangelogSelection(unseenEntries []ChangelogEntry, fallbackVersion string) StartupChangelogSelection {
	total := len(unseenEntries)
	if total == 0 {
		return StartupChangelogSelection{CategoryCounts: map[string]int{}}
	}
	selected := unseenEntries
	if len(selected) > RecentChangelogEntryLimit {
		selected = selected[:RecentChangelogEntryLimit]
	}
	changeCount, categoryCounts := SummarizeChangelogEntries(selected)
	latestVersion := selected[0].Version()
	if latestVersion == "" || (selected[0].Major == 0 && selected[0].Minor == 0 && selected[0].Patch == 0) {
		latestVersion = fallbackVersion
	}
	return StartupChangelogSelection{
		SelectedEntries:    len(selected),
		TotalUnseenEntries: total,
		LatestVersion:      latestVersion,
		ChangeCount:        changeCount,
		CategoryCounts:     categoryCounts,
	}
}

func changelogCategoryLabel(category string, count int) string {
	if category == "Breaking Changes" {
		if count == 1 {
			return "breaking change"
		}
		return "breaking changes"
	}
	return strings.ToLower(category)
}

// FormatStartupChangelogSummary formats omp 19.4.7's compact deterministic
// startup update notice (ported from formatStartupChangelogSummary in
// packages/coding-agent/src/utils/changelog.ts).
func FormatStartupChangelogSummary(selection StartupChangelogSelection) string {
	latestVersion := selection.LatestVersion
	if latestVersion == "" || selection.SelectedEntries == 0 {
		return "Updated. Use /changelog for recent changes."
	}

	releaseCount := selection.SelectedEntries
	changeCount := selection.ChangeCount
	releaseWord := "releases"
	if releaseCount == 1 {
		releaseWord = "release"
	}
	changeWord := "changes"
	if changeCount == 1 {
		changeWord = "change"
	}
	var firstLine string
	if releaseCount == 1 {
		firstLine = fmt.Sprintf("Updated to v%s · %d %s in 1 release", latestVersion, changeCount, changeWord)
	} else {
		firstLine = fmt.Sprintf("Updated to v%s · %d %s across %d %s", latestVersion, changeCount, changeWord, releaseCount, releaseWord)
	}

	known := make(map[string]bool, len(changelogCategoryOrder))
	orderedCategories := make([]string, 0, len(selection.CategoryCounts))
	for _, cat := range changelogCategoryOrder {
		known[cat] = true
		if selection.CategoryCounts[cat] > 0 {
			orderedCategories = append(orderedCategories, cat)
		}
	}
	var extraCategories []string
	for cat, count := range selection.CategoryCounts {
		if count > 0 && !known[cat] {
			extraCategories = append(extraCategories, cat)
		}
	}
	slices.Sort(extraCategories)
	orderedCategories = append(orderedCategories, extraCategories...)

	breakdownParts := make([]string, 0, len(orderedCategories))
	for _, cat := range orderedCategories {
		count := selection.CategoryCounts[cat]
		breakdownParts = append(breakdownParts, fmt.Sprintf("%d %s", count, changelogCategoryLabel(cat, count)))
	}
	breakdown := strings.Join(breakdownParts, " · ")

	omittedReleases := selection.TotalUnseenEntries - selection.SelectedEntries
	detailHint := "Use /changelog for details."
	if omittedReleases > 0 {
		omittedWord := "releases"
		if omittedReleases == 1 {
			omittedWord = "release"
		}
		detailHint = fmt.Sprintf("+%d earlier %s · Use /changelog full for history.", omittedReleases, omittedWord)
	}

	if breakdown != "" {
		return firstLine + "\n" + breakdown + " · " + detailHint
	}
	return firstLine + "\n" + detailHint
}

// recordPigletChangelogVersion records the running Piglet's changelog version
// per Piglet name and returns entries newer than the previously recorded
// version. First run records the version and returns nil.
func recordPigletChangelogVersion(sm *SettingsManager, pigletName, pigletVersion string, content string) []ChangelogEntry {
	if sm == nil || pigletName == "" || pigletVersion == "" || content == "" {
		return nil
	}
	lastSeen, _ := sm.GetPigletChangelogVersion(pigletName)
	if lastSeen == "" {
		_ = sm.SetPigletChangelogVersion(pigletName, pigletVersion)
		return nil
	}
	if lastSeen == pigletVersion {
		return nil
	}
	last, ok := parseLastSeenVersion(lastSeen)
	if !ok {
		_ = sm.SetPigletChangelogVersion(pigletName, pigletVersion)
		return nil
	}
	newer, err := parseChangelogNewerThan(strings.NewReader(content), last)
	if err != nil || len(newer) == 0 {
		return nil
	}
	_ = sm.SetPigletChangelogVersion(pigletName, pigletVersion)
	return newer
}
