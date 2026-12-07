package codingagent

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHasDeclaredProjectTrustPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	// Put a declared path in HOME to verify strict-ancestor home is excluded.
	if err := os.WriteFile(filepath.Join(home, ".mcp.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Non-git project under home: only cwd is checked, home's .mcp.json does not trigger.
	plain := filepath.Join(home, "plain")
	if err := os.MkdirAll(plain, 0o755); err != nil {
		t.Fatal(err)
	}
	if HasDeclaredProjectTrustPaths(plain, []string{".mcp.json"}) {
		t.Fatal("non-git cwd matched .mcp.json in ancestor HOME")
	}

	// File directly in cwd matches.
	if err := os.WriteFile(filepath.Join(plain, "opencode.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !HasDeclaredProjectTrustPaths(plain, []string{"opencode.json"}) {
		t.Fatal("cwd file opencode.json did not match")
	}

	// Git repo: ancestor up to .git matches, above .git does not.
	outer := t.TempDir()
	if err := os.WriteFile(filepath.Join(outer, "above-repo.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(outer, "repo")
	sub := filepath.Join(repo, "packages", "app")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if HasDeclaredProjectTrustPaths(sub, []string{"above-repo.json"}) {
		t.Fatal("walk crossed .git boundary to outer directory")
	}
	if err := os.MkdirAll(filepath.Join(repo, ".omp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !HasDeclaredProjectTrustPaths(sub, []string{".omp"}) {
		t.Fatal("ancestor directory .omp at git root did not match from subdirectory")
	}
}

func TestSettingsManagerProjectTrustState(t *testing.T) {
	agentDir := t.TempDir()
	cwd := t.TempDir()
	store := NewProjectTrustStore(agentDir)

	// No stored decision, default "ask", projectTrusted=true (auto-trusted): undecided.
	sm := NewSettingsManagerWithProjectTrust(cwd, agentDir, true)
	if got := sm.ProjectTrustState(); got != ProjectTrustStateUndecided {
		t.Fatalf("undecided project = %q, want %q", got, ProjectTrustStateUndecided)
	}

	// No stored decision, runtime false (e.g. --no-approve or no-UI untrusted): refused.
	smFalse := NewSettingsManagerWithProjectTrust(cwd, agentDir, false)
	if got := smFalse.ProjectTrustState(); got != ProjectTrustStateRefused {
		t.Fatalf("untrusted runtime = %q, want %q", got, ProjectTrustStateRefused)
	}

	// Stored true: trusted when runtime is trusted, refused if runtime explicitly false.
	if err := store.Set(cwd, new(true)); err != nil {
		t.Fatal(err)
	}
	if got := sm.ProjectTrustState(); got != ProjectTrustStateTrusted {
		t.Fatalf("stored true = %q, want %q", got, ProjectTrustStateTrusted)
	}
	if got := smFalse.ProjectTrustState(); got != ProjectTrustStateRefused {
		t.Fatalf("stored true with runtime false = %q, want %q", got, ProjectTrustStateRefused)
	}

	// Stored false: refused.
	if err := store.Set(cwd, new(false)); err != nil {
		t.Fatal(err)
	}
	if got := sm.ProjectTrustState(); got != ProjectTrustStateRefused {
		t.Fatalf("stored false = %q, want %q", got, ProjectTrustStateRefused)
	}

	// Clear stored decision; global defaultProjectTrust: "always" -> trusted.
	if err := store.Set(cwd, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "settings.json"), []byte(`{"defaultProjectTrust":"always"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	smAlways := NewSettingsManagerWithProjectTrust(cwd, agentDir, true)
	if got := smAlways.ProjectTrustState(); got != ProjectTrustStateTrusted {
		t.Fatalf("defaultProjectTrust always = %q, want %q", got, ProjectTrustStateTrusted)
	}
}
