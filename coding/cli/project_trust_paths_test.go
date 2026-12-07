package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/MichaelKinsy/PiG/coding"
	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/coding/extension/host/subprocess"
	"github.com/MichaelKinsy/PiG/internal/codingagent"
)

type stubTrustSelectUI struct {
	extension.UIContext
	prompted bool
	choice   string
}

func (u *stubTrustSelectUI) Select(_ context.Context, _ string, _ []string, _ extension.ExtensionUIDialogOptions) (string, error) {
	u.prompted = true
	return u.choice, nil
}

// pig additive (D668): a project with only a declared projectTrust.paths entry
// (in cwd or an ancestor up to .git) needs a trust decision: no-UI treats it as
// untrusted until answered; interactive prompts and persists the answer.
func TestResolveProjectTrustedWithDeclaredPaths(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "opencode.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	store := codingagent.NewProjectTrustStore(t.TempDir())
	paths := []string{"opencode.json"}

	// No-UI (print/JSON/RPC): undecided project with declared path in ancestor is untrusted.
	trusted, err := resolveProjectTrusted(context.Background(), projectTrustResolutionOptions{
		CWD: sub, Store: store, Default: "ask", UI: extension.NoopUIContext, ProjectTrustPaths: paths,
	})
	if err != nil {
		t.Fatal(err)
	}
	if trusted {
		t.Fatal("no-UI trusted an undecided project with a declared trust path in its repo root")
	}

	// Interactive UI: prompts and persists "Trust".
	ui := &stubTrustSelectUI{UIContext: extension.NoopUIContext, choice: "Trust"}
	trusted, err = resolveProjectTrusted(context.Background(), projectTrustResolutionOptions{
		CWD: sub, Store: store, Default: "ask", UI: ui, Mode: appModeInteractive, HasUI: true, ProjectTrustPaths: paths,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !ui.prompted {
		t.Fatal("interactive mode did not prompt for project with declared trust path")
	}
	if !trusted {
		t.Fatal("selecting Trust did not trust the project")
	}
	saved, err := store.Get(sub)
	if err != nil || saved == nil || !*saved {
		t.Fatalf("stored decision = %v (err %v), want true", saved, err)
	}

	// Subsequent no-UI run honors the stored decision.
	trusted, err = resolveProjectTrusted(context.Background(), projectTrustResolutionOptions{
		CWD: sub, Store: store, Default: "ask", UI: extension.NoopUIContext, ProjectTrustPaths: paths,
	})
	if err != nil || !trusted {
		t.Fatalf("stored true decision under no-UI = %v (err %v), want true", trusted, err)
	}
}

// pig additive (D668): projectTrustState host call reports all three states.
func TestProjectTrustStateHostAction(t *testing.T) {
	ask := func(bridge *subprocess.UIBridge) string {
		t.Helper()
		res, err := bridge.HandleCall("probe", &subprocess.CallPayload{Method: "projectTrustState"})
		if err != nil {
			t.Fatal(err)
		}
		var out struct {
			State string `json:"state"`
		}
		if err := json.Unmarshal(res.Result, &out); err != nil {
			t.Fatal(err)
		}
		return out.State
	}

	// Without a session or mode callback, defaults to "undecided".
	bridge := subprocess.NewUIBridge(func() {})
	coding.BindSessionExtensionActions(nil, bridge, func() *coding.Session { return nil }, extension.ContextActions{}, nil)
	if got := ask(bridge); got != "undecided" {
		t.Fatalf("unbound state = %q, want undecided", got)
	}

	for _, state := range []string{"trusted", "refused", "undecided"} {
		bridge := subprocess.NewUIBridge(func() {})
		coding.BindSessionExtensionActions(nil, bridge, func() *coding.Session { return nil }, extension.ContextActions{
			ProjectTrustState: func() string { return state },
		}, nil)
		if got := ask(bridge); got != state {
			t.Fatalf("mode state %q returned %q", state, got)
		}
	}
}
