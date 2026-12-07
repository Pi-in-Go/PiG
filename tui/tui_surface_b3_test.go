package tui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/MichaelKinsy/PiG/extensions/sdk/frontend"
)

func TestTuiSurfaceEditorPastesExposedOnFrame(t *testing.T) {
	editor := NewEditor()
	large := strings.Repeat("line\n", 12)
	editor.HandleInput("\x1b[200~" + large + "\x1b[201~")

	surface, session := startedSurface(t, nil, NewContainer(editor))
	surface.SetHooks(SurfaceHooks{
		Editor: func() *Editor { return editor },
	})
	surface.RepaintAll()

	var ed frontend.Editor
	found := false
	for _, entry := range session.tree[frontend.RegionDock] {
		if entry.id == "editor" {
			ed, found = entry.node.(frontend.Editor)
		}
	}
	if !found {
		t.Fatalf("editor node not found in dock: %+v", session.tree[frontend.RegionDock])
	}
	if len(ed.Pastes) != 1 || ed.Pastes[1] != large {
		t.Fatalf("editor.Pastes = %#v, want map[1:%q]", ed.Pastes, large)
	}
	// Mutating the frame's map must not affect the editor's internal store.
	ed.Pastes[1] = "mutated"
	if got := editor.Pastes()[1]; got != large {
		t.Fatalf("editor.Pastes() mutated through frame copy: %q", got)
	}
	// Clearing pastes emits an update with nil Pastes.
	editor.ClearPastes()
	frames := len(session.frames)
	surface.Render()
	if len(session.frames) == frames {
		t.Fatal("clearing pastes did not emit an editor update")
	}
	for _, entry := range session.tree[frontend.RegionDock] {
		if entry.id == "editor" {
			ed = entry.node.(frontend.Editor)
		}
	}
	if ed.Pastes != nil {
		t.Fatalf("after ClearPastes editor.Pastes = %#v, want nil", ed.Pastes)
	}
}

func TestTuiSurfaceSelectorBackdropForwardedAndCompared(t *testing.T) {
	sel := NewExtensionSelectorComponent("Approve", []string{"Allow", "Deny"}, nil, nil, ExtensionSelectorOptions{
		Backdrop: string(frontend.OverlayBackdropDim),
	})
	surface, session := startedSurface(t, nil, NewContainer(sel))
	surface.Render()

	var got frontend.Selector
	found := false
	for _, entry := range session.tree[frontend.RegionDock] {
		if s, ok := entry.node.(frontend.Selector); ok {
			got, found = s, true
		}
	}
	if !found {
		t.Fatalf("selector node not found in dock: %+v", session.tree[frontend.RegionDock])
	}
	if got.Backdrop != frontend.OverlayBackdropDim {
		t.Fatalf("selector.Backdrop = %q, want %q", got.Backdrop, frontend.OverlayBackdropDim)
	}
	other := got
	other.Backdrop = frontend.OverlayBackdropOpaque
	if nodesEqual(got, other) {
		t.Fatal("selectorsEqual missed Backdrop change")
	}
}

func TestTuiSurfaceToolCardCarriesToolCallIDAndPermissionWaiting(t *testing.T) {
	card := NewToolExecutionComponent("bash", "call_42", json.RawMessage(`{"command":"rm -rf /tmp/x"}`), ToolExecutionOptions{}, nil, nil, "")
	surface, session := startedSurface(t, NewContainer(card), nil)

	got := session.mainNodes()[0].(frontend.ToolCard)
	if got.ToolCallID != "call_42" || got.WaitingForPermission || got.PermissionRequestID != "" {
		t.Fatalf("initial ToolCard = %+v", got)
	}

	card.SetWaitingForPermission(true, "perm_7")
	surface.Render()
	got = session.mainNodes()[0].(frontend.ToolCard)
	if !got.WaitingForPermission || got.PermissionRequestID != "perm_7" {
		t.Fatalf("waiting ToolCard = %+v, want WaitingForPermission=true PermissionRequestID=perm_7", got)
	}

	card.SetWaitingForPermission(false, "")
	surface.Render()
	got = session.mainNodes()[0].(frontend.ToolCard)
	if got.WaitingForPermission || got.PermissionRequestID != "" {
		t.Fatalf("cleared ToolCard = %+v", got)
	}
}

func TestBundledThemePrimaryAndExtraTokensAndStrictDiskValidation(t *testing.T) {
	restoreBakedThemeState(t)
	SetTerminalColors(TerminalColors{})

	// Build a complete theme with optional "primary" and Piglet extra tokens.
	raw := completeThemeJSON(t, "omp-like", `"primary":"#ff5500","pythonMode":"#3572a5","btwMode":"#a855f7","statusLineBg":"#1e1e2e"`)

	// Plain PiG disk validator still rejects unknown tokens (upstream parity).
	if err := ValidateThemeJSON("omp-like", []byte(raw)); err == nil {
		t.Fatal("ValidateThemeJSON accepted unknown tokens, want rejection for upstream parity")
	}

	// Bundled theme loader accepts them and validates them as colors.
	theme, err := LoadThemeFromBytes([]byte(raw), "omp-like", TerminalColorModeTrueColor)
	if err != nil {
		t.Fatalf("LoadThemeFromBytes: %v", err)
	}
	primary, ok := theme.PrimaryColor()
	if !ok || ColorToHex(primary) != "#ff5500" {
		t.Fatalf("PrimaryColor = (%v, %v), want #ff5500", primary, ok)
	}
	extra := theme.ExtraColors()
	for token, want := range map[string]string{
		"primary":      "#ff5500",
		"pythonMode":   "#3572a5",
		"btwMode":      "#a855f7",
		"statusLineBg": "#1e1e2e",
	} {
		c, exists := extra[token]
		if !exists || ColorToHex(c) != want {
			t.Fatalf("ExtraColors[%q] = (%v, %v), want %s", token, c, exists, want)
		}
	}

	// Surface palette exposes primary in Colors and extra tokens in ExtraColors.
	activeTheme.Store(theme)
	_, session := startedSurface(t, NewContainer(NewText("hi")), nil)
	pal := session.frames[0].Theme
	if pal == nil {
		t.Fatal("first frame missing Theme")
	}
	if pal.Colors["primary"] != "#ff5500" {
		t.Fatalf("frontend.Theme.Colors[primary] = %q, want #ff5500", pal.Colors["primary"])
	}
	if pal.Colors["primary"] == pal.Colors["accent"] {
		t.Fatalf("expected primary (%q) distinct from accent (%q)", pal.Colors["primary"], pal.Colors["accent"])
	}
	if pal.ExtraColors["pythonMode"] != "#3572a5" || pal.ExtraColors["statusLineBg"] != "#1e1e2e" {
		t.Fatalf("frontend.Theme.ExtraColors = %#v", pal.ExtraColors)
	}

	// When "primary" is omitted, frontend.Theme.Colors["primary"] equals "accent".
	noPrimary := completeThemeJSON(t, "no-primary", `"accent":"#112233","pythonMode":"#3572a5"`)
	theme2, err := LoadThemeFromBytes([]byte(noPrimary), "no-primary", TerminalColorModeTrueColor)
	if err != nil {
		t.Fatalf("LoadThemeFromBytes(no-primary): %v", err)
	}
	pal2 := surfacePalette(theme2)
	if pal2.Colors["primary"] != "#112233" || pal2.Colors["primary"] != pal2.Colors["accent"] {
		t.Fatalf("omitted primary = %q, accent = %q, want #112233", pal2.Colors["primary"], pal2.Colors["accent"])
	}

	// Invalid color values in extra tokens are still rejected.
	badExtra := completeThemeJSON(t, "bad-extra", `"pythonMode":true`)
	if _, err := LoadThemeFromBytes([]byte(badExtra), "bad-extra", TerminalColorModeTrueColor); err == nil {
		t.Fatal("LoadThemeFromBytes accepted non-color extra token value")
	}
	badHex := completeThemeJSON(t, "bad-hex", `"pythonMode":"#not-a-color"`)
	if _, err := LoadThemeFromBytes([]byte(badHex), "bad-hex", TerminalColorModeTrueColor); err == nil {
		t.Fatal("LoadThemeFromBytes accepted invalid hex extra token value")
	}
}

// TestTuiSurfaceEmitsWorkingWhenInlineDialogReplacesEditor verifies that a
// non-overlay inline dialog holding the editor's place mid-turn still emits the
// "working" dock entry when the Working hook reports one.
func TestTuiSurfaceEmitsWorkingWhenInlineDialogReplacesEditor(t *testing.T) {
	inlineDialog := NewText("confirm action?")
	surface, session := startedSurface(t, nil, NewContainer(inlineDialog))
	wantWorking := frontend.Working{Kind: frontend.WorkingAgent, Message: "Running tool..."}
	surface.SetHooks(SurfaceHooks{
		Working: func() (frontend.Working, bool) { return wantWorking, true },
	})
	surface.RepaintAll()

	var gotDock, gotWorking bool
	var actualWorking frontend.Working
	for _, entry := range session.tree[frontend.RegionDock] {
		switch entry.id {
		case "dock":
			gotDock = true
		case "working":
			gotWorking = true
			actualWorking, _ = entry.node.(frontend.Working)
		}
	}
	if !gotDock {
		t.Fatalf("missing dock node: %+v", session.tree[frontend.RegionDock])
	}
	if !gotWorking || actualWorking.Message != wantWorking.Message {
		t.Fatalf("working node = (%v, %+v), want %+v", gotWorking, actualWorking, wantWorking)
	}
}
