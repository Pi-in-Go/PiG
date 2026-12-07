package cli

import (
	"os"
	"slices"

	"github.com/MichaelKinsy/PiG/coding/piglet"
	"github.com/MichaelKinsy/PiG/internal/codingagent"
	"github.com/MichaelKinsy/PiG/tui"
)

func activePigletName(p *piglet.Piglet) string {
	if p == nil {
		return ""
	}
	return p.Name
}

func pigletBaseSettingsDefaults(p *piglet.Piglet) *codingagent.Settings {
	publishActivePigletChangelog(p)
	if p == nil || p.Settings == nil {
		return nil
	}
	sd := p.Settings
	var out codingagent.Settings
	changed := false
	if sd.QuietStartup != nil {
		switch v := sd.QuietStartup.(type) {
		case bool:
			if v {
				out.QuietStartup = codingagent.QuietStartupTrue
			} else {
				out.QuietStartup = codingagent.QuietStartupFalse
			}
			changed = true
		case string:
			if v == "header" {
				out.QuietStartup = codingagent.QuietStartupHeader
				changed = true
			}
		}
	}
	if sd.TuiMode != "" {
		out.TuiMode = sd.TuiMode
		changed = true
	}
	if sd.Theme != "" {
		out.Theme = sd.Theme
		changed = true
	}
	if sd.StartupNoticeStyle != "" {
		out.StartupNoticeStyle = sd.StartupNoticeStyle
		changed = true
	}
	if sd.StartupChangelogMode != "" {
		out.StartupChangelogMode = sd.StartupChangelogMode
		changed = true
	}
	if sd.AutocompleteStyle != "" {
		out.AutocompleteStyle = sd.AutocompleteStyle
		changed = true
	}
	if sd.AutocompleteMaxVisible != nil {
		maxVisible := *sd.AutocompleteMaxVisible
		out.AutocompleteMaxVisible = &maxVisible
		changed = true
	}
	if sd.ClearOnStart != nil {
		clearOnStart := *sd.ClearOnStart
		out.ClearOnStart = &clearOnStart
		changed = true
	}
	if sd.ShowHardwareCursor != nil {
		showHardwareCursor := *sd.ShowHardwareCursor
		out.ShowHardwareCursor = &showHardwareCursor
		changed = true
	}
	if sd.Markdown != nil && sd.Markdown.CodeBlockIndent != nil {
		indent := *sd.Markdown.CodeBlockIndent
		out.Markdown = &codingagent.MarkdownSettings{CodeBlockIndent: &indent}
		changed = true
	}
	if !changed {
		return nil
	}
	return &out
}

func pigletBundledThemes(p *piglet.Piglet) []tui.BundledTheme {
	if p == nil || len(p.Themes) == 0 {
		return nil
	}
	resolved, _ := piglet.ResolveThemes(p)
	byName := make(map[string]string, len(resolved))
	for _, r := range resolved {
		byName[r.Entry.Name] = r.Path
	}
	var out []tui.BundledTheme
	for _, th := range p.Themes {
		if th.Content != "" {
			out = append(out, tui.BundledTheme{Name: th.Name, JSON: []byte(th.Content)})
			continue
		}
		if path := byName[th.Name]; path != "" {
			if data, err := os.ReadFile(path); err == nil {
				out = append(out, tui.BundledTheme{Name: th.Name, JSON: data, Path: path})
			}
		}
	}
	return out
}

func pigletKeybindingDefaults(p *piglet.Piglet) map[string][]codingagent.KeyID {
	if p == nil || len(p.Keybindings) == 0 {
		return nil
	}
	out := make(map[string][]codingagent.KeyID, len(p.Keybindings))
	for action, keys := range p.Keybindings {
		out[action] = slices.Clone(keys)
	}
	return out
}

// publishActivePigletChangelog registers the running Piglet's name, version, and
// changelog content in codingagent so startup What's New and /changelog report
// the Piglet's own release notes instead of PiG's bundled changelog.
func publishActivePigletChangelog(p *piglet.Piglet) {
	if p == nil {
		codingagent.SetActivePigletChangelog("", "", "")
		return
	}
	version := PigletBinaryVersion
	var content string
	if p.Release != nil {
		if version == "" {
			version = p.Release.Version
		}
		if p.Release.ChangelogContent != "" {
			content = p.Release.ChangelogContent
		} else if p.Release.Changelog != "" {
			if data, err := os.ReadFile(p.Release.Changelog); err == nil {
				content = string(data)
			}
		}
	}
	codingagent.SetActivePigletChangelog(p.Name, version, content)
}
