package codingagent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/MichaelKinsy/PiG/coding/source"
	"github.com/MichaelKinsy/PiG/internal/jsstring"
	"github.com/MichaelKinsy/PiG/internal/lazyregexp"
	"github.com/MichaelKinsy/PiG/internal/text"
	"github.com/MichaelKinsy/PiG/tui"
)

// changelogVersionRE is /##\s+\[?(\d+\.\d+\.\d+)\]?/ (interactive-mode.ts:858), unanchored.
var changelogVersionRE = lazyregexp.New(`##[` + jsSpace + `]+\[?(\d+\.\d+\.\d+)\]?`)

// extensionChangelogUpdate is upstream's ExtensionChangelogUpdate: one package's changelog entries newer than the last version seen, headed by the package name.
type extensionChangelogUpdate struct {
	Name     string
	Version  string
	Markdown string
}

// extensionChangelogHeadingRE is /^##\s+/, the heading prefix getExtensionChangelogUpdates replaces with one that names the package.
var extensionChangelogHeadingRE = lazyregexp.New(`^##[` + jsSpace + `]+`)

// getExtensionChangelogUpdates is interactive-mode.ts getExtensionChangelogUpdates over the loaded extensions' source infos: nothing for a session that already has messages;
// for each package that loads an extension and names a changelog, once, the entries newer than the version recorded for it. A package seen for the first time records its
// version and shows nothing; one with new entries records its version and yields an update named after package.json's name, else its source.
func getExtensionChangelogUpdates(sm *SettingsManager, sourceInfos []PiSourceInfo, hasMessages bool) []extensionChangelogUpdate {
	if hasMessages {
		return nil
	}
	seenKeys := make(map[string]struct{})
	var updates []extensionChangelogUpdate
	for _, sourceInfo := range sourceInfos {
		if sourceInfo.Origin != "package" || sourceInfo.BaseDir == "" || sourceInfo.ChangelogPath == "" {
			continue
		}
		key := source.GetSourcePackageKey(sourceInfo.Source, sourceInfo.Scope)
		if _, seen := seenKeys[key]; seen {
			continue
		}
		seenKeys[key] = struct{}{}
		pkgName, pkgVersion := readPackageJson(sourceInfo.BaseDir)
		if pkgVersion == "" {
			continue
		}
		lastVersion, _ := sm.GetExtensionChangelogVersion(key)
		if lastVersion == "" {
			// Fresh install: record the version, show nothing.
			_ = sm.SetExtensionChangelogVersion(key, pkgVersion)
			continue
		}
		newEntries, ok := GetNewEntries(parseChangelogFile(sourceInfo.ChangelogPath), lastVersion)
		if !ok {
			_ = sm.SetExtensionChangelogVersion(key, pkgVersion)
			continue
		}
		if len(newEntries) == 0 {
			continue
		}
		_ = sm.SetExtensionChangelogVersion(key, pkgVersion)
		name := pkgName
		if name == "" {
			name = sourceInfo.Source
		}
		// Prefix each "## [x.y.z]" heading with the package name so entries render like Pi's own.
		parts := make([]string, len(newEntries))
		for i, entry := range newEntries {
			parts[i] = extensionChangelogHeadingRE.ReplaceAllLiteralString(entry.Content, "## "+name+" ")
		}
		updates = append(updates, extensionChangelogUpdate{Name: name, Version: pkgVersion, Markdown: jsstring.Trim(strings.Join(parts, "\n\n"))})
	}
	return updates
}

// parseChangelogFile is parseChangelog(changelogPath) (utils/changelog.ts): the entries of the file, none when it cannot be read, and nothing printed: the caller draws the TUI, where a direct write lands over the screen (Pi ac78a6068b38, #11264).
func parseChangelogFile(path string) []ChangelogEntry {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return ParseChangelog(string(content))
}

// readPackageJson is interactive-mode.ts readPackageJson: the string name and version of packageRoot/package.json, with a byte order mark stripped. A field that is missing or not a
// string reads as empty, and an unreadable or malformed file as both empty.
func readPackageJson(packageRoot string) (name, version string) {
	content, err := os.ReadFile(filepath.Join(packageRoot, "package.json"))
	if err != nil {
		return "", ""
	}
	var pkg struct {
		Name    any `json:"name"`
		Version any `json:"version"`
	}
	if err := json.Unmarshal(text.StripBomBytes(content), &pkg); err != nil {
		return "", ""
	}
	name, _ = pkg.Name.(string)
	version, _ = pkg.Version.(string)
	return name, version
}

// sessionHasMessages is Pi's `this.session.state.messages.length > 0`: the Session this mode binds already holds conversation messages.
func (m *InteractiveMode) sessionHasMessages() bool {
	return m.opts.SessionHandle != nil && len(m.opts.SessionHandle.Agent().Messages()) > 0
}

// getChangelogForDisplay is interactive-mode.ts getChangelogForDisplay: the What's New entries of a Session without messages, recording the version
// and sending the install-telemetry ping on a first start and on an update with new entries (startupChangelog).
// When an active Piglet ships its own changelog, its version is tracked per Piglet name and its entries are returned instead of PiG's.
func (m *InteractiveMode) getChangelogForDisplay() []ChangelogEntry {
	if m.opts.SettingsManager == nil || m.sessionHasMessages() {
		return nil
	}
	if pigletName, pigletVersion, pigletContent := getActivePigletChangelog(); pigletName != "" && pigletVersion != "" && pigletContent != "" {
		return recordPigletChangelogVersion(m.opts.SettingsManager, pigletName, pigletVersion, pigletContent)
	}
	if m.opts.AppVersion == "" {
		return nil
	}
	return startupChangelog(m.opts.SettingsManager, m.opts.AppVersion)
}

// getExtensionChangelogUpdates is the update list for this run: the source infos of every loaded extension, and no updates for a Session with messages.
func (m *InteractiveMode) getExtensionChangelogUpdates() []extensionChangelogUpdate {
	if m.opts.SettingsManager == nil || m.opts.ExtensionRunner == nil {
		return nil
	}
	sources := m.opts.ExtensionRunner.ExtensionSources()
	infos := make([]PiSourceInfo, len(sources))
	for i, extensionSource := range sources {
		infos[i] = extensionSource.SourceInfo
	}
	return getExtensionChangelogUpdates(m.opts.SettingsManager, infos, m.sessionHasMessages())
}

var summaryChangelogCmdRE = lazyregexp.New(`/changelog(?: full)?`)

func (m *InteractiveMode) startupChangelogMode() string {
	if m.opts.SettingsManager != nil {
		if mode := m.opts.SettingsManager.GetStartupChangelogMode(); mode != "" {
			return mode
		}
	}
	return m.opts.Settings.StartupChangelogMode
}

func (m *InteractiveMode) startupNoticeFramed() bool {
	if m.opts.SettingsManager != nil {
		if style := m.opts.SettingsManager.Get().StartupNoticeStyle; style != "" {
			return style == "framed"
		}
	}
	return m.opts.Settings.StartupNoticeStyle == "framed"
}

func (m *InteractiveMode) changelogBorder() tui.Component {
	if m.startupNoticeFramed() {
		return tui.NewDynamicBorderToken("borderMuted")
	}
	return tui.NewDynamicBorder()
}

// showStartupChangelog is showStartupNoticesIfNeeded's changelog block (interactive-mode.ts) for the entries newer than the last version seen, in file order with their links
// normalized (getChangelogForDisplay), and the extension updates: a spacer when the chat is not empty, a border, Pi's own changelog as one condensed line (collapseChangelog) or the
// title and padded Markdown (or omp's compact summary when startupChangelogMode is "summary"), a spacer and the extension updates the same two ways when both are shown, and a closing border.
func (m *InteractiveMode) showStartupChangelog(newEntries []ChangelogEntry, extensionUpdates []extensionChangelogUpdate) {
	if len(newEntries) == 0 && len(extensionUpdates) == 0 {
		return
	}
	mode := m.startupChangelogMode()
	if mode == "hidden" {
		if len(extensionUpdates) == 0 {
			return
		}
		newEntries = nil
	}
	collapse := m.opts.SettingsManager != nil && m.opts.SettingsManager.GetCollapseChangelog()
	if len(m.chatContainer.Children()) > 0 {
		m.chatContainer.Add(tui.NewSpacer(1))
	}
	m.chatContainer.Add(m.changelogBorder())
	if len(newEntries) > 0 {
		if mode == "summary" {
			fallbackVersion := m.opts.AppVersion
			if _, pigletVersion, pigletContent := getActivePigletChangelog(); pigletVersion != "" && pigletContent != "" {
				fallbackVersion = pigletVersion
			}
			selection := BuildStartupChangelogSelection(newEntries, fallbackVersion)
			summaryText := summaryChangelogCmdRE.ReplaceAllStringFunc(FormatStartupChangelogSummary(selection), func(cmd string) string {
				return tui.ChalkBold(cmd)
			})
			m.chatContainer.Add(tui.NewThemedText(func() string {
				return tui.ChalkBold(tui.ActiveTheme().Fg("accent", "What's New"))
			}, 1, 0))
			m.chatContainer.Add(tui.NewSpacer(1))
			m.chatContainer.Add(tui.NewPaddedText(summaryText, 1, 0, nil))
			m.chatContainer.Add(tui.NewSpacer(1))
		} else {
			parts := make([]string, len(newEntries))
			for i, entry := range newEntries {
				parts[i] = NormalizeChangelogLinks(entry.Content, entry.Version())
			}
			changelog := strings.Join(parts, "\n\n")
			if collapse {
				latestVersion := m.opts.AppVersion
				if match := changelogVersionRE.FindStringSubmatch(changelog); match != nil {
					latestVersion = match[1]
				}
				m.chatContainer.Add(tui.NewPaddedText("Updated to v"+latestVersion+". Use "+tui.ChalkBold("/changelog")+" to view full changelog.", 1, 0, nil))
			} else {
				m.chatContainer.Add(tui.NewThemedText(func() string {
					return tui.ChalkBold(tui.ActiveTheme().Fg("accent", "What's New"))
				}, 1, 0))
				m.chatContainer.Add(tui.NewSpacer(1))
				m.chatContainer.Add(m.newChangelogMarkdown(jsstring.Trim(changelog), 1, 0, nil))
				m.chatContainer.Add(tui.NewSpacer(1))
			}
		}
	}
	if len(extensionUpdates) > 0 {
		if len(newEntries) > 0 {
			m.chatContainer.Add(tui.NewSpacer(1))
		}
		if collapse {
			lines := make([]string, len(extensionUpdates))
			for i, update := range extensionUpdates {
				lines[i] = "Updated " + update.Name + " to v" + update.Version + "."
			}
			m.chatContainer.Add(tui.NewPaddedText(strings.Join(lines, "\n"), 1, 0, nil))
		} else {
			m.chatContainer.Add(tui.NewThemedText(func() string {
				return tui.ChalkBold(tui.ActiveTheme().Fg("accent", "Extension Updates"))
			}, 1, 0))
			m.chatContainer.Add(tui.NewSpacer(1))
			markdowns := make([]string, len(extensionUpdates))
			for i, update := range extensionUpdates {
				markdowns[i] = update.Markdown
			}
			m.chatContainer.Add(m.newChangelogMarkdown(strings.Join(markdowns, "\n\n"), 1, 0, nil))
			m.chatContainer.Add(tui.NewSpacer(1))
		}
	}
	m.chatContainer.Add(m.changelogBorder())
}

// Ports packages/coding-agent/src/modes/interactive/interactive-mode.ts (handleChangelogCommand).
// handleChangelogCommand appends every released entry oldest-first, with a separate title and borders. CollapseChangelog controls startup notices only.
func (m *InteractiveMode) handleChangelogCommand() {
	raw := bundledChangelog()
	if _, _, pigletContent := getActivePigletChangelog(); pigletContent != "" {
		raw = pigletContent
	}
	body := tui.NewPaddedBox(1, 1, nil)
	changelogBody := m.newChangelogMarkdown(changelogMarkdown(ParseChangelog(raw)), 0, 0, nil)
	changelogBody.FinishStreaming()
	body.AddChild(changelogBody)
	m.chatContainer.Add(tui.NewSpacer(1))
	m.chatContainer.Add(m.changelogBorder())
	m.chatContainer.Add(tui.NewThemedText(func() string {
		return tui.ChalkBold(tui.ActiveTheme().Fg("accent", "What's New"))
	}, 1, 0))
	m.chatContainer.Add(tui.NewSpacer(1))
	m.chatContainer.Add(body)
	m.chatContainer.Add(m.changelogBorder())
	m.requestRender()
}

// recordChangelogVersion updates the recorded changelog version on a fresh install
// and on a version bump that has new changelog entries to show.
func recordChangelogVersion(sm *SettingsManager, appVersion string, allEntries []ChangelogEntry) []ChangelogEntry {
	lastSeen := sm.GetLastChangelogVersion()
	if lastSeen == "" {
		_ = sm.SetLastChangelogVersion(appVersion)
		return nil
	}
	if lastSeen == appVersion {
		return nil
	}
	newEntries, ok := GetNewEntries(allEntries, lastSeen)
	if !ok {
		_ = sm.SetLastChangelogVersion(appVersion)
		return nil
	}
	if len(newEntries) == 0 {
		return nil
	}
	_ = sm.SetLastChangelogVersion(appVersion)
	return newEntries
}
