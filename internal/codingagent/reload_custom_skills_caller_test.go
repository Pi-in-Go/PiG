package codingagent_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/MichaelKinsy/PiG/ai"
	"github.com/MichaelKinsy/PiG/coding"
	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/coding/extension/host/inproc"
	icodingagent "github.com/MichaelKinsy/PiG/internal/codingagent"
	"github.com/MichaelKinsy/PiG/tui/widthx"
)

func TestSlashReloadAndRebindUseCustomLoadSkills(t *testing.T) {
	cwd, agentDir := t.TempDir(), t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	var failErr error
	loader := func(paths []string) ([]*icodingagent.SkillDef, []extension.ResourceDiagnostic, error) {
		if failErr != nil {
			return nil, nil, failErr
		}
		return []*icodingagent.SkillDef{
			{Name: "piglet-inline", Description: "Inline", Body: "body"},
			{Name: "piglet-file", Description: "File", FilePath: "/skills/piglet-file/SKILL.md"},
		}, nil, nil
	}

	h := reloadCallerPair(t, cwd, agentDir, "", nil, func(opts *icodingagent.InteractiveModeOptions) {
		opts.NoSkills = false
		opts.ReloadResourceProvider = func() icodingagent.ReloadResourceSnapshot {
			return icodingagent.ReloadResourceSnapshot{SkillPaths: nil}
		}
		opts.LoadSkills = loader
	})

	h.Do(func() { h.Enter("/reload") })
	listing := widthx.StripAnsi(h.LoadedResources())
	if !strings.Contains(listing, "[Skills]") || !strings.Contains(listing, "piglet-file, piglet-inline") {
		t.Fatalf("loaded resources after /reload missing custom skills:\n%s", listing)
	}

	// A LoadSkills error surfaces as Reload failed and leaves the loaded listing unchanged.
	failErr = errors.New("missing piglet skill")
	h.Do(func() { h.Enter("/reload") })
	if chat := h.Chat(); !strings.Contains(chat, "Reload failed: missing piglet skill") {
		t.Fatalf("chat missing reload error:\n%s", chat)
	}

	// Session replacement carries LoadSkills forward so subsequent /reload still uses it.
	failErr = nil
	services, err := coding.CreateAgentSessionServices(coding.CreateAgentSessionServicesOptions{CWD: cwd, AgentDir: agentDir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(services.Close)
	runner := inproc.NewRunner(nil, services.CWD())
	manager, err := coding.NewInMemorySessionManager(services.CWD())
	if err != nil {
		t.Fatal(err)
	}
	session, err := coding.NewSession(services, coding.SessionOptions{
		Model: &ai.Model{ID: "faux-1", Provider: &scriptedProvider{}}, Runner: runner, SessionManager: manager, SkipBuiltinTools: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	replacement := icodingagent.InteractiveReplacement{
		CWD:               services.CWD(),
		Settings:          services.SettingsManager().Get(),
		SettingsManager:   services.SettingsManager(),
		ModelRegistry:     services.Registry().ModelRegistry,
		ExtensionRunner:   runner,
		SessionStartEvent: extension.SessionStartEvent{Type: "session_start", Reason: "new"},
		ReloadResources:   func() icodingagent.ReloadResourceSnapshot { return icodingagent.ReloadResourceSnapshot{} },
		LoadSkills: func([]string) ([]*icodingagent.SkillDef, []extension.ResourceDiagnostic, error) {
			return []*icodingagent.SkillDef{{Name: "replaced-skill", Description: "After rebind"}}, nil, nil
		},
	}
	if err := h.RebindToReplacement(t.Context(), session, replacement); err != nil {
		t.Fatal(err)
	}
	h.Do(func() { h.Enter("/reload") })
	listing = widthx.StripAnsi(h.LoadedResources())
	if !strings.Contains(listing, "[Skills]") || !strings.Contains(listing, "replaced-skill") {
		t.Fatalf("loaded resources after rebind + /reload missing replacement skills:\n%s", listing)
	}
}
