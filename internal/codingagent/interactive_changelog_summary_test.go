package codingagent

import (
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/MichaelKinsy/PiG/tui"
)

func TestFormatStartupChangelogSummaryMatchesOmp(t *testing.T) {
	fixture := strings.Join([]string{
		"## [19.4.7]",
		"",
		"### Added",
		"- a1",
		"- a2",
		"- a3",
		"- a4",
		"- a5",
		"- a6",
		"- a7",
		"  - nested sub-item should not be counted",
		"",
		"### Changed",
		"- c1",
		"- c2",
		"",
		"### Fixed",
		strings.TrimSuffix(strings.Repeat("- f\n", 30), "\n"),
		"",
		"```markdown",
		"- bullet inside code fence must be ignored",
		"```",
	}, "\n")

	entries := ParseChangelog(fixture)
	sel := BuildStartupChangelogSelection(entries, "19.4.7")
	got := FormatStartupChangelogSummary(sel)
	want := "Updated to v19.4.7 · 39 changes in 1 release\n7 added · 2 changed · 30 fixed · Use /changelog for details."
	if got != want {
		t.Fatalf("FormatStartupChangelogSummary mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatStartupChangelogSummaryMultiReleaseAndTruncation(t *testing.T) {
	fixture := strings.Join([]string{
		"## [2.0.0]",
		"- uncategorized bullet",
		"### Breaking Changes",
		"- one breaking",
		"### Added",
		"- new thing",
		"",
		"## [1.9.0]",
		"### Fixed",
		"- fix 1",
		"",
		"## [1.8.0]",
		"### Security",
		"- sec 1",
		"",
		"## [1.7.0]",
		"### Fixed",
		"- older fix beyond limit",
	}, "\n")

	entries := ParseChangelog(fixture)
	sel := BuildStartupChangelogSelection(entries, "2.0.0")
	got := FormatStartupChangelogSummary(sel)
	want := "Updated to v2.0.0 · 5 changes across 3 releases\n1 breaking change · 1 added · 1 fixed · 1 security · 1 other · +1 earlier release · Use /changelog full for history."
	if got != want {
		t.Fatalf("multi-release summary mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestPigletChangelogLifecycleAndSlashCommand(t *testing.T) {
	t.Cleanup(func() { SetActivePigletChangelog("", "", "") })

	changelog := strings.Join([]string{
		"# Changelog",
		"",
		"## [0.1.0]",
		"",
		"### Added",
		"- Feature A",
		"- Feature B",
		"",
		"### Fixed",
		"- Bug 1",
	}, "\n")
	SetActivePigletChangelog("oh-my-pig", "0.1.0", changelog)

	// First run: shows nothing and records the Piglet's version.
	sm := NewInMemorySettingsManager(Settings{
		StartupNoticeStyle:   "framed",
		StartupChangelogMode: "summary",
	})
	mode := &InteractiveMode{
		chatContainer: tui.NewContainer(),
		tuiInst:       tui.NewWithOutput(io.Discard, 80, 24),
		opts: InteractiveModeOptions{
			SettingsManager: sm,
			Settings:        sm.Get(),
			AppVersion:      "0.9.0",
		},
	}
	if got := mode.getChangelogForDisplay(); len(got) != 0 {
		t.Fatalf("first run returned entries %+v, want nil", got)
	}
	if v, ok := sm.GetPigletChangelogVersion("oh-my-pig"); !ok || v != "0.1.0" {
		t.Fatalf("first run recorded version = (%q, %v), want (0.1.0, true)", v, ok)
	}
	// PiG's own lastChangelogVersion must remain untouched.
	if got := sm.GetLastChangelogVersion(); got != "" {
		t.Fatalf("PiG lastChangelogVersion mutated to %q", got)
	}

	// Older recorded version: shows the block once and advances the marker.
	smOlder := NewInMemorySettingsManager(Settings{
		StartupNoticeStyle:      "framed",
		StartupChangelogMode:    "summary",
		PigletChangelogVersions: map[string]string{"oh-my-pig": "0.0.9"},
	})
	modeOlder := &InteractiveMode{
		chatContainer: tui.NewContainer(),
		tuiInst:       tui.NewWithOutput(io.Discard, 80, 24),
		opts: InteractiveModeOptions{
			SettingsManager: smOlder,
			Settings:        smOlder.Get(),
			AppVersion:      "0.9.0",
		},
	}
	entries := modeOlder.getChangelogForDisplay()
	if len(entries) != 1 || entries[0].Version() != "0.1.0" {
		t.Fatalf("upgrade run entries = %+v, want [0.1.0]", entries)
	}
	if v, ok := smOlder.GetPigletChangelogVersion("oh-my-pig"); !ok || v != "0.1.0" {
		t.Fatalf("upgrade run recorded version = (%q, %v), want (0.1.0, true)", v, ok)
	}
	// Subsequent run with current version shows nothing.
	if again := modeOlder.getChangelogForDisplay(); len(again) != 0 {
		t.Fatalf("repeat run returned entries %+v, want nil", again)
	}

	// Render summary block and verify exact omp framing and rows.
	modeOlder.showStartupChangelog(entries, nil)
	lines := modeOlder.chatContainer.Render(80)
	var plain []string
	for _, line := range lines {
		plain = append(plain, strings.TrimRight(stripANSI(line), " "))
	}
	border := strings.Repeat("─", 80)
	want := []string{
		border,
		" What's New",
		"",
		" Updated to v0.1.0 · 3 changes in 1 release",
		" 2 added · 1 fixed · Use /changelog for details.",
		"",
		border,
	}
	if !slices.Equal(plain, want) {
		t.Fatalf("summary What's New layout\ngot:  %q\nwant: %q", plain, want)
	}

	// Border uses borderMuted token when startupNoticeStyle == framed.
	wantBorder := tui.NewDynamicBorderToken("borderMuted").Render(80)[0]
	if lines[0] != wantBorder || lines[len(lines)-1] != wantBorder {
		t.Fatalf("framed summary border SGR mismatch:\ngot top:    %q\nwant top:   %q\ngot bottom: %q", lines[0], wantBorder, lines[len(lines)-1])
	}

	// /changelog shows the Piglet's entries, not PiG's bundled changelog.
	modeOlder.chatContainer.Clear()
	modeOlder.handleChangelogCommand()
	cmdOut := stripANSI(strings.Join(modeOlder.chatContainer.Render(80), "\n"))
	if !strings.Contains(cmdOut, "Feature A") || !strings.Contains(cmdOut, "Bug 1") {
		t.Fatalf("/changelog did not render Piglet changelog entries:\n%s", cmdOut)
	}
}

func TestDefaultSettingsStartupChangelogUnchanged(t *testing.T) {
	t.Cleanup(func() { SetActivePigletChangelog("", "", "") })
	SetActivePigletChangelog("", "", "")

	entries := ParseChangelog("## [0.3.0]\n### Added\n- Item one\n")
	sm := NewInMemorySettingsManager(Settings{CollapseChangelog: true})
	mode := &InteractiveMode{
		chatContainer: tui.NewContainer(),
		tuiInst:       tui.NewWithOutput(io.Discard, 80, 24),
		opts: InteractiveModeOptions{
			SettingsManager: sm,
			Settings:        sm.Get(),
			AppVersion:      "0.3.0",
		},
	}
	mode.showStartupChangelog(entries, nil)
	lines := mode.chatContainer.Render(80)
	var plain []string
	for _, line := range lines {
		plain = append(plain, strings.TrimRight(stripANSI(line), " "))
	}
	border := strings.Repeat("─", 80)
	want := []string{
		border,
		" Updated to v0.3.0. Use /changelog to view full changelog.",
		border,
	}
	if !slices.Equal(plain, want) {
		t.Fatalf("default collapsed startup changelog changed:\ngot:  %q\nwant: %q", plain, want)
	}
	// Border remains default NewDynamicBorder() when startupNoticeStyle is not framed.
	wantBorder := tui.NewDynamicBorder().Render(80)[0]
	if lines[0] != wantBorder {
		t.Fatalf("default border SGR changed:\ngot:  %q\nwant: %q", lines[0], wantBorder)
	}
}
