package codingagent

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/coding/piglogin"
	"github.com/Pi-in-Go/PiG/tui"
	"github.com/Pi-in-Go/PiG/tui/widthx"
)

func TestSettingsManagerStartupSplash(t *testing.T) {
	projectDir, agentDir := t.TempDir(), t.TempDir()
	manager := NewSettingsManagerWithProjectTrust(projectDir, agentDir, true)
	if !manager.GetStartupSplash() {
		t.Fatal("GetStartupSplash() = false before set, want default true")
	}
	if err := manager.SetStartupSplash(false); err != nil {
		t.Fatalf("SetStartupSplash(false): %v", err)
	}
	if manager.GetStartupSplash() {
		t.Fatal("GetStartupSplash() = true after SetStartupSplash(false), want false")
	}
	var file map[string]any
	data, err := os.ReadFile(manager.GlobalPath())
	if err != nil {
		t.Fatalf("read global settings: %v", err)
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatalf("unmarshal global settings: %v", err)
	}
	expectSetting(t, "startupSplash", file["startupSplash"], false)
	if NewSettingsManagerWithProjectTrust(projectDir, agentDir, true).GetStartupSplash() {
		t.Fatal("reloaded GetStartupSplash() = true, want false")
	}
	if err := manager.SetStartupSplash(true); err != nil {
		t.Fatalf("SetStartupSplash(true): %v", err)
	}
	if !NewSettingsManagerWithProjectTrust(projectDir, agentDir, true).GetStartupSplash() {
		t.Fatal("reloaded GetStartupSplash() = false after SetStartupSplash(true), want true")
	}
}

func TestStartupSplashTriggerMatrix(t *testing.T) {
	t.Setenv("PIG_NO_SPLASH", "")
	t.Setenv("PIG_TEST_FAUX", "")
	pinHeaderTerminal(t, tui.TerminalColorModeTrueColor)

	newManager := func(t *testing.T, startupSplash *bool, quiet QuietStartup, introShown bool) *SettingsManager {
		t.Helper()
		sm := NewSettingsManagerWithProjectTrust(t.TempDir(), t.TempDir(), true)
		if startupSplash != nil {
			if err := sm.SetStartupSplash(*startupSplash); err != nil {
				t.Fatalf("SetStartupSplash: %v", err)
			}
		}
		if quiet != QuietStartupFalse {
			if err := sm.SetQuietStartup(quiet); err != nil {
				t.Fatalf("SetQuietStartup: %v", err)
			}
		}
		if introShown {
			if err := sm.SetRadiusIntroShown(); err != nil {
				t.Fatalf("SetRadiusIntroShown: %v", err)
			}
		}
		return sm
	}

	t.Run("plays once in fullscreen and marks shown", func(t *testing.T) {
		m, alt := newLogoClickMode(t, 100, 30)
		sm := newManager(t, nil, QuietStartupFalse, false)
		m.opts.SettingsManager = sm

		if !m.maybePlayStartupSplash() {
			t.Fatal("maybePlayStartupSplash() = false, want true")
		}
		if !sm.GetRadiusIntroShown() {
			t.Fatal("GetRadiusIntroShown() = false after splash played, want true")
		}
		runOwnerTasks(t, m, func() bool { return m.logoAnimation != nil })
		a := m.logoAnimation
		if !alt.HasOverlay() || !a.options.skipOnAnyKey || a.options.autoCloseAfter <= 0 || a.model.puzzleMoves != nil || a.model.origin {
			t.Fatalf("unexpected startup splash state: hasOverlay=%v options=%+v model=%+v", alt.HasOverlay(), a.options, a.model)
		}
		// Skip with Esc and confirm screen restores cleanly.
		a.HandleInput("\x1b")
		if m.logoAnimationPlaying || alt.HasOverlay() {
			t.Fatal("startup splash did not close on Esc")
		}
		m.disposeLogoAnimation()

		// Second startup does not replay because radiusIntroShown is now persisted.
		if m.maybePlayStartupSplash() {
			t.Fatal("second maybePlayStartupSplash() = true, want false")
		}
		if m.logoAnimationPlaying || alt.HasOverlay() {
			t.Fatal("second maybePlayStartupSplash() opened an overlay")
		}
	})

	falseVal := false
	skippedCases := []struct {
		name          string
		fullscreen    bool
		startupSplash *bool
		quiet         QuietStartup
		introShown    bool
	}{
		{name: "startupSplash false", fullscreen: true, startupSplash: &falseVal, quiet: QuietStartupFalse, introShown: false},
		{name: "quietStartup true", fullscreen: true, startupSplash: nil, quiet: QuietStartupTrue, introShown: false},
		{name: "quietStartup header", fullscreen: true, startupSplash: nil, quiet: QuietStartupHeader, introShown: false},
		{name: "radiusIntroShown true", fullscreen: true, startupSplash: nil, quiet: QuietStartupFalse, introShown: true},
		{name: "non-fullscreen regular mode", fullscreen: false, startupSplash: nil, quiet: QuietStartupFalse, introShown: false},
	}

	for _, tc := range skippedCases {
		t.Run("skipped when "+tc.name, func(t *testing.T) {
			sm := newManager(t, tc.startupSplash, tc.quiet, tc.introShown)
			var m *InteractiveMode
			if tc.fullscreen {
				m, _ = newLogoClickMode(t, 100, 30)
			} else {
				m = newPendingDisplayHarness(t)
			}
			m.opts.SettingsManager = sm
			if m.maybePlayStartupSplash() {
				t.Fatalf("%s: maybePlayStartupSplash() = true, want false", tc.name)
			}
			if m.logoAnimationPlaying {
				t.Fatalf("%s: logoAnimationPlaying = true, want false", tc.name)
			}
			if !tc.introShown && sm.GetRadiusIntroShown() {
				t.Fatalf("%s: GetRadiusIntroShown() became true even though splash was skipped", tc.name)
			}
		})
	}
}

func TestStartupSplashSkipOnKeypressAndAutoClose(t *testing.T) {
	pinHeaderTerminal(t, tui.TerminalColorModeTrueColor)

	t.Run("skips cleanly on Esc Enter Ctrl+C and ignores key release", func(t *testing.T) {
		for _, key := range []struct {
			name string
			seq  string
		}{
			{"Esc", "\x1b"},
			{"Enter", "\r"},
			{"Ctrl+C", "\x03"},
			{"Space", " "},
		} {
			t.Run(key.name, func(t *testing.T) {
				clock := &logoTestClock{}
				clock.at(0)
				done := false
				a := newPigStartupSplashAnimation(func() int { return 24 }, logoTestScreen(), piglogin.Default(), logoRgb{220, 220, 220}, logoRgb{12, 14, 18}, func() time.Time { return clock.now }, func() { done = true })
				// Kitty key release is filtered by tui.ShouldDeliverKey before HandleInput.
				if tui.ShouldDeliverKey(a, "\x1b[97;1:3u") {
					t.Fatal("key release should not be delivered to startup splash")
				}
				a.HandleInput(key.seq)
				if !done || a.running {
					t.Fatalf("%s did not dismiss the startup splash", key.name)
				}
			})
		}
	})

	t.Run("renders bounded frames and auto-closes cleanly", func(t *testing.T) {
		const width, height = 60, 20
		clock := &logoTestClock{}
		clock.at(0)
		done := false
		a := newPigStartupSplashAnimation(func() int { return height }, logoTestScreen(), piglogin.Default(), logoRgb{220, 220, 220}, logoRgb{12, 14, 18}, func() time.Time { return clock.now }, func() { done = true })

		for _, at := range []float64{0.2, 1.0, 2.0} {
			clock.at(at * 1000)
			lines := a.Render(width)
			if len(lines) == 0 || len(lines) > height {
				t.Fatalf("frame at %.1fs has %d lines, want 1..%d", at, len(lines), height)
			}
			for i, line := range lines {
				if w := widthx.VisibleWidth(line); w > width {
					t.Fatalf("frame at %.1fs line %d width %d > %d", at, i, w, width)
				}
			}
		}

		// Reach hold duration: tick begins smooth reverse exit.
		clock.at(pigStartupSplashHoldSeconds * 1000)
		a.lastRender = clock.now
		a.tick(func() {})
		if a.exit == nil || done {
			t.Fatalf("at hold duration: exit=%v done=%v, want exit started and not done yet", a.exit != nil, done)
		}

		// After exit duration completes: tick finishes and invokes onDone.
		clock.at((pigStartupSplashHoldSeconds + logoExitDuration + 0.05) * 1000)
		a.lastRender = clock.now
		a.tick(func() {})
		if !done || a.running {
			t.Fatalf("after exit duration: done=%v running=%v, want done=true running=false", done, a.running)
		}
	})
}

func TestSplashCommandReplaysOnDemand(t *testing.T) {
	t.Setenv("PIG_NO_SPLASH", "")
	t.Setenv("PIG_TEST_FAUX", "")
	pinHeaderTerminal(t, tui.TerminalColorModeTrueColor)

	t.Run("fullscreen /splash replays even when startupSplash is false and radiusIntroShown is true", func(t *testing.T) {
		m, alt := newLogoClickMode(t, 100, 30)
		sm := NewSettingsManagerWithProjectTrust(t.TempDir(), t.TempDir(), true)
		if err := sm.SetStartupSplash(false); err != nil {
			t.Fatal(err)
		}
		if err := sm.SetRadiusIntroShown(); err != nil {
			t.Fatal(err)
		}
		m.opts.SettingsManager = sm
		m.editor = NewEditorWithOptions(CustomEditorOptions{UI: m.tuiInst})
		m.setupEditorSubmitHandler(t.Context())

		m.editor.SetText("/splash")
		m.editor.OnSubmit("/splash")
		if got := m.editor.Text(); got != "" {
			t.Fatalf("editor text after /splash = %q, want empty", got)
		}
		runOwnerTasks(t, m, func() bool { return m.logoAnimation != nil })
		if !alt.HasOverlay() || m.logoAnimation == nil || !m.logoAnimation.options.skipOnAnyKey {
			t.Fatal("/splash in fullscreen did not launch the startup splash overlay")
		}
		m.logoAnimation.HandleInput("\r")
		if m.logoAnimationPlaying || alt.HasOverlay() {
			t.Fatal("/splash overlay did not close on Enter")
		}
		m.disposeLogoAnimation()
	})

	t.Run("non-fullscreen /splash shows status message", func(t *testing.T) {
		m := newPendingDisplayHarness(t)
		m.chatContainer = tui.NewContainer()
		m.editor = NewEditorWithOptions(CustomEditorOptions{UI: m.tuiInst})
		m.setupEditorSubmitHandler(t.Context())

		m.editor.SetText("/splash")
		m.editor.OnSubmit("/splash")
		if m.logoAnimationPlaying {
			t.Fatal("non-fullscreen /splash started an animation")
		}
		if !strings.Contains(strings.ToLower(m.lastStatusMessage), "fullscreen") {
			t.Fatalf("non-fullscreen /splash status = %q, want fullscreen hint", m.lastStatusMessage)
		}
	})
}
