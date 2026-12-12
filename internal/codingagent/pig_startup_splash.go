package codingagent

import (
	"os"
	"time"

	"github.com/Pi-in-Go/PiG/coding/piglogin"
)

// pigStartupSplashHoldSeconds is the showcase duration in seconds before the one-time startup splash begins its smooth reverse exit.
// pig divergence (D87): PiG replaces Pi's Radius startup promotional animation with a one-time fullscreen 3D pig sprite splash that auto-closes and skips cleanly on any keypress.
const pigStartupSplashHoldSeconds = 2.8

// pigStartupSplashModel is the fullscreen startup splash 3D object: the active pig sprite's head growing out of the center and spinning without puzzle shuffles.
// pig divergence (D87): uses PiG's active pig sprite in place of Pi's Radius promo animation.
func pigStartupSplashModel(variant piglogin.Variant) egg3dModel {
	model := pig3dModel(variant)
	model.puzzleMoves = nil
	return model
}

// newPigStartupSplashAnimation constructs the fullscreen 3D pig sprite startup splash overlay.
func newPigStartupSplashAnimation(rows func() int, screen []string, variant piglogin.Variant, foreground, background logoRgb, now func() time.Time, onDone func()) *pigLogoAnimation {
	return newEgg3dAnimation(
		rows,
		pigLogoAnimationOptions{
			screen:         screen,
			autoCloseAfter: pigStartupSplashHoldSeconds,
			skipOnAnyKey:   true,
		},
		variant,
		pigStartupSplashModel(variant),
		foreground,
		background,
		now,
		onDone,
	)
}

// playStartupSplash plays the fullscreen 3D pig sprite startup splash. It reports false outside fullscreen mode (or frontend sessions without fullscreen overlay support).
func (m *InteractiveMode) playStartupSplash() bool {
	return m.playEgg3d(func(rows func() int, screen []string, variant piglogin.Variant, foreground, background logoRgb, onDone func()) *pigLogoAnimation {
		return newPigStartupSplashAnimation(rows, screen, variant, foreground, background, time.Now, onDone)
	})
}

// shouldPlayStartupSplash reports whether the one-time fullscreen startup splash should play for this interactive session.
func envFlagEnabled(key string) bool {
	//perf:ok cold interactive startup splash check (once per session)
	v := os.Getenv(key)
	return v != "" && v != "0"
}

func (m *InteractiveMode) shouldPlayStartupSplash() bool {
	if envFlagEnabled("PIG_NO_SPLASH") || envFlagEnabled("PIG_TEST_FAUX") {
		return false
	}
	sm := m.opts.SettingsManager
	if sm == nil {
		return false
	}
	if m.altScreen == nil && m.eggSurface() == nil {
		return false
	}
	if !sm.GetStartupSplash() {
		return false
	}
	if sm.GetQuietStartup() != QuietStartupFalse {
		return false
	}
	if sm.GetRadiusIntroShown() {
		return false
	}
	return true
}

// maybePlayStartupSplash plays the one-time fullscreen startup splash and records that it has been shown.
func (m *InteractiveMode) maybePlayStartupSplash() bool {
	if !m.shouldPlayStartupSplash() {
		return false
	}
	if m.tuiInst == nil || m.tuiInst.HasOverlay() || m.logoAnimationPlaying {
		return false
	}
	if !m.playStartupSplash() {
		return false
	}
	_ = m.opts.SettingsManager.SetRadiusIntroShown()
	return true
}

// handleStartupSplash handles the /splash command, replaying the pig sprite splash on demand in fullscreen mode.
func (m *InteractiveMode) handleStartupSplash() {
	if m.playStartupSplash() {
		return
	}
	m.showStatus("Startup splash is only available in fullscreen mode")
}
