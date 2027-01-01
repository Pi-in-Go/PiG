package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	"github.com/Pi-in-Go/PiG/chord/nextnode/app"
	"github.com/Pi-in-Go/PiG/chord/sqlite/node"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

func TestSecretsVaultRoundTripAndPermissions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	dataDir := filepath.Join(t.TempDir(), "instance")
	rt, err := Start(ctx, Options{
		Name:         "vault-test",
		DataDir:      dataDir,
		DisableChord: true,
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() {
		_ = rt.Close(context.Background())
		_ = rt.CloseSecretsVault(context.Background())
	})

	const secretKey = "CUSTOM_TEST_KEY"
	const secretVal = "sk-ant-super-secret-value-9876"

	// SetSecret
	meta, err := rt.SetSecret(secretKey, secretVal)
	if err != nil {
		t.Fatalf("SetSecret: %v", err)
	}
	if meta.Key != secretKey || meta.Source != "vault" {
		t.Fatalf("unexpected SecretMeta: %+v", meta)
	}
	if strings.Contains(meta.MaskedValue, secretVal) || !strings.HasSuffix(meta.MaskedValue, "9876") {
		t.Fatalf("expected masked value hiding plaintext, got %q", meta.MaskedValue)
	}

	// Verify protected key lives OUTSIDE dataDir with 0700 dir / 0600 key and
	// secrets.sqlite contains NO plaintext secret value.
	keyPath := secrets.FileVaultKeyPath(dataDir, secrets.DefaultVaultThingID)
	dbPath := filepath.Join(dataDir, "secrets.sqlite")

	keyDirInfo, err := os.Lstat(filepath.Dir(keyPath))
	if err != nil {
		t.Fatalf("lstat key dir: %v", err)
	}
	if runtime.GOOS != "windows" {
		if mode := keyDirInfo.Mode().Perm(); mode != 0o700 {
			t.Fatalf("expected key dir mode 0700, got %o", mode)
		}
	}

	keyInfo, err := os.Lstat(keyPath)
	if err != nil {
		t.Fatalf("lstat protected key: %v", err)
	}
	if runtime.GOOS != "windows" {
		if mode := keyInfo.Mode().Perm(); mode != 0o600 {
			t.Fatalf("expected protected key mode 0600, got %o", mode)
		}
	}
	if filepath.Dir(filepath.Dir(keyPath)) == dataDir {
		t.Fatalf("protected key must live outside dataDir, got %s", keyPath)
	}

	dbBytes, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read secrets.sqlite: %v", err)
	}
	if bytes.Contains(dbBytes, []byte(secretVal)) {
		t.Fatalf("secrets.sqlite must not contain plaintext secret")
	}

	// Verify env var detection & masking in ListSecrets
	const envSecretVal = "sk-openrouter-env-secret-4321"
	t.Setenv("OPENROUTER_API_KEY", envSecretVal)

	list, err := rt.ListSecrets()
	if err != nil {
		t.Fatalf("ListSecrets: %v", err)
	}
	foundVault := false
	foundEnv := false
	for _, item := range list {
		if strings.Contains(item.MaskedValue, secretVal) || strings.Contains(item.MaskedValue, envSecretVal) {
			t.Fatalf("ListSecrets leaked plaintext in %+v", item)
		}
		if item.Key == secretKey && item.Source == "vault" {
			foundVault = true
		}
		if item.Key == "OPENROUTER_API_KEY" && item.Source == "env" {
			foundEnv = true
		}
	}
	if !foundVault || !foundEnv {
		t.Fatalf("expected both vault and env secrets in list, got %+v", list)
	}

	// ResolveSecret returns raw plaintext server-side.
	got, ok, err := rt.ResolveSecret(secretKey)
	if err != nil || !ok || got != secretVal {
		t.Fatalf("ResolveSecret = (%q, %v, %v), want (%q, true, nil)", got, ok, err, secretVal)
	}

	// DeleteSecret removes key.
	if err := rt.DeleteSecret(secretKey); err != nil {
		t.Fatalf("DeleteSecret: %v", err)
	}
	_, ok, err = rt.ResolveSecret(secretKey)
	if err != nil || ok {
		t.Fatalf("expected deleted secret absent, got ok=%v err=%v", ok, err)
	}

	// Invalid key rejected.
	if _, err := rt.SetSecret("bad key/with spaces", "val"); err == nil {
		t.Fatalf("expected error for invalid secret key")
	}
}

func TestProvidersConfigPersistenceAcrossRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	dataDir := filepath.Join(t.TempDir(), "instance")
	rt1, err := Start(ctx, Options{
		Name:         "providers-test",
		DataDir:      dataDir,
		DisableChord: true,
	})
	if err != nil {
		t.Fatalf("runtime.Start (1): %v", err)
	}
	t.Cleanup(func() {
		_ = rt1.Close(context.Background())
	})

	want := ProvidersConfig{
		DefaultModel:    "claude-sonnet-4-5",
		DefaultHarness:  "pi",
		DefaultThinking: "high",
		Slots: []ProviderSlot{
			{Role: "coding", Provider: "anthropic", Model: "claude-sonnet-4-5", Thinking: "high"},
			{Role: "planning", Provider: "anthropic", Model: "claude-opus-4-5", Thinking: "xhigh"},
			{Role: "review", Provider: "openai", Model: "gpt-5.2", Thinking: "medium"},
			{Role: "fast", Provider: "google", Model: "gemini-2.5-flash", Thinking: "minimal"},
		},
	}

	updated, err := rt1.UpdateProvidersConfig(want)
	if err != nil {
		t.Fatalf("UpdateProvidersConfig: %v", err)
	}
	if updated.DefaultModel != want.DefaultModel || updated.DefaultThinking != "high" || len(updated.Slots) != 4 {
		t.Fatalf("unexpected updated ProvidersConfig: %+v", updated)
	}

	cfgPath := filepath.Join(dataDir, providersConfigFileName)
	info, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatalf("stat providers.json: %v", err)
	}
	if runtime.GOOS != "windows" {
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("expected providers.json mode 0600, got %o", mode)
		}
	}

	if err := rt1.Close(ctx); err != nil {
		t.Fatalf("rt1.Close: %v", err)
	}

	// Restart runtime on same dataDir and verify persistence.
	rt2, err := Start(ctx, Options{
		Name:         "providers-test",
		DataDir:      dataDir,
		DisableChord: true,
	})
	if err != nil {
		t.Fatalf("runtime.Start (2): %v", err)
	}
	t.Cleanup(func() {
		_ = rt2.Close(context.Background())
	})

	loaded := rt2.GetProvidersConfig()
	if loaded.DefaultModel != want.DefaultModel || loaded.DefaultHarness != want.DefaultHarness || loaded.DefaultThinking != want.DefaultThinking {
		t.Fatalf("reloaded ProvidersConfig mismatch: got %+v, want %+v", loaded, want)
	}
	if len(loaded.Slots) != 4 || loaded.Slots[1].Model != "claude-opus-4-5" || loaded.Slots[3].Thinking != "minimal" {
		t.Fatalf("reloaded slots mismatch: %+v", loaded.Slots)
	}

	// Invalid thinking level rejected.
	if _, err := rt2.UpdateProvidersConfig(ProvidersConfig{DefaultThinking: "ludicrous"}); err == nil {
		t.Fatalf("expected error for invalid thinking level")
	}
}

func TestExportImportBackupWithRealChordRuntime(t *testing.T) {
	homeDir := t.TempDir()
	workDir := t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	rt, err := Start(ctx, Options{
		Name:    "backup-chord",
		HomeDir: homeDir,
		CWD:     workDir,
		URL:     "http://127.0.0.1:18911",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer closeCancel()
		if err := rt.Close(closeCtx); err != nil {
			t.Errorf("runtime.Close: %v", err)
		}
	}()

	st := rt.Status()
	if !st.ChordActive {
		t.Fatalf("expected ChordActive=true, err=%q", st.ChordError)
	}

	// Store a secret and verify it NEVER appears in the exported backup.
	const secretVal = "sk-never-export-this-secret-5555"
	if _, err := rt.SetSecret("BACKUP_GUARD_SECRET", secretVal); err != nil {
		t.Fatalf("SetSecret: %v", err)
	}

	// Create a Durable conversation so Durable metadata count > 0.
	if _, err := rt.CreateDurableConversation(ctx, "Backup Thread", workDir); err != nil {
		t.Fatalf("CreateDurableConversation: %v", err)
	}

	// Save providers config.
	if _, err := rt.UpdateProvidersConfig(ProvidersConfig{
		DefaultModel:    "claude-sonnet-4-5",
		DefaultHarness:  "pi",
		DefaultThinking: "high",
	}); err != nil {
		t.Fatalf("UpdateProvidersConfig: %v", err)
	}

	// Initialize a real Chord session worker store directory so ExportBackup exercises chordApp.ExportData
	// and ImportBackup exercises chordApp.ImportData end-to-end.
	chordApp := rt.ChordApp()
	if chordApp == nil {
		t.Fatalf("expected non-nil ChordApp")
	}
	sessionAddr := SessionHostKind.Address(delta.JsonObjectOf("id", "backup-sess"))
	workerDir := app.WorkerDirectory(chordApp.DataDir, sessionAddr)
	if err := os.MkdirAll(workerDir, 0o700); err != nil {
		t.Fatalf("mkdir worker dir: %v", err)
	}
	db, err := node.OpenNodeSqliteDatabase(filepath.Join(workerDir, "store.sqlite"), node.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
	openedStore, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		_ = db.Close()
		t.Fatalf("OpenStore: %v", err)
	}
	if err := openedStore.Close(ctx); err != nil {
		t.Fatalf("Close worker store: %v", err)
	}

	// Export backup with real Chord runtime.
	exported, err := rt.ExportBackup(ctx)
	if err != nil {
		t.Fatalf("ExportBackup: %v", err)
	}
	if bytes.Contains(exported, []byte(secretVal)) {
		t.Fatalf("exported backup must never contain plaintext secrets")
	}

	var bundle BackupBundle
	if err := json.Unmarshal(exported, &bundle); err != nil {
		t.Fatalf("unmarshal backup bundle: %v", err)
	}
	if bundle.Format != backupBundleFormat || !bundle.ChordActive {
		t.Fatalf("unexpected bundle metadata: %+v", bundle)
	}
	if !bundle.Durable.Active || bundle.Durable.ConversationCount < 1 {
		t.Fatalf("expected durable conversation count >= 1, got %+v", bundle.Durable)
	}
	if len(bundle.ChordArchives) != 1 || bundle.ChordArchives[0].Kind != SessionHostKind.Kind || bundle.ChordArchives[0].Key != sessionAddr.Key {
		t.Fatalf("expected 1 Chord archive for %+v, got %+v", sessionAddr, bundle.ChordArchives)
	}

	// Mutate providers config, then ImportBackup and verify restoration + Chord ImportData success.
	if _, err := rt.UpdateProvidersConfig(ProvidersConfig{
		DefaultModel:    "temporary-model",
		DefaultHarness:  "codex",
		DefaultThinking: "low",
	}); err != nil {
		t.Fatalf("UpdateProvidersConfig mutate: %v", err)
	}

	importRes, err := rt.ImportBackup(ctx, exported)
	if err != nil {
		t.Fatalf("ImportBackup: %v", err)
	}
	if !importRes.OK || len(importRes.ImportedKeys) < 2 {
		t.Fatalf("expected providers + chord keys imported, got %+v", importRes)
	}

	restored := rt.GetProvidersConfig()
	if restored.DefaultModel != "claude-sonnet-4-5" || restored.DefaultHarness != "pi" || restored.DefaultThinking != "high" {
		t.Fatalf("expected providers config restored from backup, got %+v", restored)
	}

	// A new computer need not use the original instance name.
	other, err := Start(ctx, Options{Name: "replacement", IsolatedRoot: t.TempDir(), CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close(context.Background())
	if _, err := other.ImportBackup(ctx, exported); err != nil {
		t.Fatalf("move to new instance: %v", err)
	}
	if _, err := os.Stat(filepath.Join(app.WorkerDirectory(other.ChordApp().DataDir, sessionAddr), "store.sqlite")); err != nil {
		t.Fatalf("moved worker: %v", err)
	}
}

func TestStartAndCloseOnLockedOSThread(t *testing.T) {
	// Reproduce cmd/pig-roam-desktop where mygo locks goroutine 1 to an OS thread before
	// cli.Run -> runtime.Start -> startChord -> BindWorldHooks/OneSeeding runs.
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		homeDir := t.TempDir()
		workDir := t.TempDir()
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()

		rt, err := Start(ctx, Options{
			Name:    "locked-thread",
			HomeDir: homeDir,
			CWD:     workDir,
		})
		if err != nil {
			t.Errorf("runtime.Start on locked OS thread: %v", err)
			return
		}
		st := rt.Status()
		if !st.ChordActive {
			t.Errorf("expected ChordActive=true on locked OS thread, err=%q", st.ChordError)
		}
		if rt.thingsWorld != nil {
			wsID, werr := rt.thingsWorld.MakeWorkspace(things.ServerCaller(), rt.thingsWorld.Pi(), things.WorkspaceKindPlain, "LockedWS", nil, things.Without{})
			if werr != nil {
				t.Errorf("MakeWorkspace on locked OS thread: %v", werr)
			} else if _, err := rt.thingsWorld.MakeThing(things.ServerCaller(), wsID, "p4.sessions.defaults", "Locked Defaults", nil, things.Without{}, false); err != nil {
				t.Errorf("MakeThing SessionDefaultsKind on locked OS thread: %v", err)
			}
		}
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer closeCancel()
		if err := rt.Close(closeCtx); err != nil {
			t.Errorf("runtime.Close on locked OS thread: %v", err)
		}
	}()
	<-done
}
