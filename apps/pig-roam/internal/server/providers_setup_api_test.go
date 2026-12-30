// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/chord/delta"
)

func TestDiscoverHarnessesAlwaysIncludesBuiltInPiG(t *testing.T) {
	emptyBinDir := t.TempDir()
	t.Setenv("PATH", emptyBinDir)

	root := t.TempDir()
	srv, err := New(Config{
		Host:         "127.0.0.1",
		CWD:          root,
		HomeDir:      t.TempDir(),
		IsolatedRoot: root,
		BinDirs:      []string{emptyBinDir},
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	t.Cleanup(func() {
		_ = srv.Shutdown(context.Background())
	})

	harnesses := srv.discoverHarnesses()
	if len(harnesses) == 0 {
		t.Fatal("discoverHarnesses() returned empty list; expected built-in pig harness")
	}
	got, ok := srv.resolveHarness("pig")
	if !ok {
		t.Fatalf("resolveHarness(\"pig\") = false; harnesses=%+v", harnesses)
	}
	if got.ID != "pig" || got.Name != "PiG (built-in)" || got.BinaryPath != "" {
		t.Fatalf("unexpected built-in pig harness: %+v", got)
	}
	wantLevels := []string{"off", "minimal", "low", "medium", "high", "xhigh"}
	if !slices.Equal(got.ThinkingLevels, wantLevels) {
		t.Fatalf("ThinkingLevels = %v, want %v", got.ThinkingLevels, wantLevels)
	}
}

func TestDiscoverModelsIgnoresAuthJSONAndUsesVaultOnly(t *testing.T) {
	emptyBinDir := t.TempDir()
	t.Setenv("PATH", emptyBinDir)
	for _, envVar := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_OAUTH_TOKEN"} {
		t.Setenv(envVar, "")
	}

	root := t.TempDir()
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "vault-only-models-test",
		IsolatedRoot: root,
		CWD:          root,
		URL:          "http://127.0.0.1:18795",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() {
		_ = rt.Close(context.Background())
	})

	srv, err := New(Config{
		Host:         "127.0.0.1",
		CWD:          root,
		HomeDir:      home,
		IsolatedRoot: root,
		BinDirs:      []string{emptyBinDir},
		Runtime:      rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	t.Cleanup(func() {
		_ = srv.Shutdown(context.Background())
	})

	// Plant a stray auth.json on disk: discoverModels() must ignore it and use only the vault.
	agentDir := srv.agentDir()
	if err := os.MkdirAll(agentDir, 0o700); err != nil {
		t.Fatalf("MkdirAll(%s): %v", agentDir, err)
	}
	authPath := filepath.Join(agentDir, "auth.json")
	strayAuth := `{"anthropic":{"type":"oauth","access":"stray-access","refresh":"stray-refresh","expires":4102444800000}}`
	if err := os.WriteFile(authPath, []byte(strayAuth), 0o600); err != nil {
		t.Fatalf("WriteFile(%s): %v", authPath, err)
	}

	for _, m := range srv.discoverModels() {
		if m.Provider == "anthropic" {
			t.Fatalf("discoverModels() read stray auth.json instead of vault: %+v", m)
		}
	}

	// Persist Anthropic OAuth credential to the encrypted vault -> models appear immediately.
	cred := delta.JsonObjectOf(
		"type", "oauth",
		"access", "vault-access",
		"refresh", "vault-refresh",
		"expires", float64(4102444800000),
	)
	if err := srv.persistProviderCredential("anthropic", cred); err != nil {
		t.Fatalf("persistProviderCredential(anthropic): %v", err)
	}

	foundAnthropic := false
	for _, m := range srv.discoverModels() {
		if m.Provider == "anthropic" {
			foundAnthropic = true
			break
		}
	}
	if !foundAnthropic {
		t.Fatal("expected anthropic models from discoverModels() after vault OAuth login")
	}

	// Verify stray auth.json was untouched (never written to or modified by persistProviderCredential).
	afterRaw, err := os.ReadFile(authPath)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", authPath, err)
	}
	if string(afterRaw) != strayAuth {
		t.Fatalf("auth.json was unexpectedly modified: got %s", string(afterRaw))
	}
}
