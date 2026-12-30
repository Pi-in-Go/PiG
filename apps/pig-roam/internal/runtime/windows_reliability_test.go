package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsReliability_WebEntryCaptionSafeArea(t *testing.T) {
	t.Parallel()

	for _, want := range []string{
		"body.is-desktop-windows",
		`:root[data-host-shell="windows"]`,
		"--pi-window-controls-right: 140px;",
		"env(titlebar-area-width, 100vw)",
		"var(--pi-window-controls-right, 140px)",
	} {
		if !strings.Contains(roamWebTokensCSS, want) {
			t.Errorf("roamWebTokensCSS missing Windows caption safe-area rule %q", want)
		}
	}

	for _, want := range []string{
		"syncWindowsDesktopClass",
		`document.body.classList.toggle("is-desktop-windows", isWindowsDesktop)`,
		`hostShell === "windows"`,
	} {
		if !strings.Contains(roamWebEntryTS, want) {
			t.Errorf("roamWebEntryTS missing Windows desktop class detection %q", want)
		}
	}
}

func TestWindowsReliability_WebEntryBoundedModelLoading(t *testing.T) {
	t.Parallel()

	for _, want := range []string{
		"DEFAULT_LOADING_TIMEOUT_MS = 8000",
		"readonly offline?: boolean;",
		"readonly loadingTimeoutMs?: number;",
		`"No models (sign in)"`,
		`"Offline"`,
		"clearLoadingTimer()",
	} {
		if !strings.Contains(roamWebAPITS, want) {
			t.Errorf("roamWebAPITS missing bounded model loading safeguard %q", want)
		}
	}

	for _, want := range []string{
		"const fetchBounded =",
		"new AbortController()",
		`fetchBounded<any>("/api/models")`,
		`fetchBounded<any>("/api/fleet")`,
	} {
		if !strings.Contains(roamWebEntryTS, want) {
			t.Errorf("roamWebEntryTS missing bounded refresh fetch safeguard %q", want)
		}
	}
}

func TestWindowsReliability_WebEntryLogoSpinAnimation(t *testing.T) {
	t.Parallel()

	for _, want := range []string{
		"@keyframes pg-logo-spin",
		".pig-roam-brand-mark img.is-spinning",
		"prefers-reduced-motion: reduce",
	} {
		if !strings.Contains(roamWebTokensCSS, want) {
			t.Errorf("roamWebTokensCSS missing logo spin rule %q", want)
		}
	}

	for _, want := range []string{
		"function triggerLogoSpin(logo: HTMLElement)",
		`logo.classList.remove("is-spinning")`,
		`logo.style.transform = ""`,
		"void logo.offsetWidth;",
		`logo.addEventListener("animationend", finish, { once: true })`,
		"setTimeout(finish, 650)",
		"triggerLogoSpin(logo);",
	} {
		if !strings.Contains(roamWebEntryTS, want) {
			t.Errorf("roamWebEntryTS missing non-freezing logo spin logic %q", want)
		}
	}
}

func TestWindowsReliability_StaticClassicShellFixes(t *testing.T) {
	t.Parallel()

	cssBytes, err := os.ReadFile(filepath.Join("..", "server", "static", "classic.css"))
	if err != nil {
		t.Fatalf("read static classic.css: %v", err)
	}
	css := string(cssBytes)
	for _, want := range []string{
		"body.is-desktop-windows",
		"--pi-window-controls-right: 140px;",
		"env(titlebar-area-width, 100vw)",
		"@keyframes empty-logo-spin",
		".empty-logo.is-spinning",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("static classic.css missing Windows reliability rule %q", want)
		}
	}

	jsBytes, err := os.ReadFile(filepath.Join("..", "server", "static", "classic.js"))
	if err != nil {
		t.Fatalf("read static classic.js: %v", err)
	}
	js := string(jsBytes)
	for _, want := range []string{
		"is-desktop-windows",
		"const fetchWithTimeout =",
		"new AbortController()",
		"function triggerLogoSpin(logo)",
		"void logo.offsetWidth;",
		"logo.addEventListener('animationend', finish, { once: true })",
		"fetchWithTimeout('/api/fleet', {}, 8000)",
		"'No models (sign in)'",
		"'Offline'",
		"Promise.allSettled([loadFleet(), loadSessions(), loadFiles(), loadRuntime()])",
	} {
		if !strings.Contains(js, want) {
			t.Errorf("static classic.js missing Windows reliability fix %q", want)
		}
	}
}
