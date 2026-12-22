package runtime

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
)

func TestSecretsVaultMigrationFromLegacyBlob(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	root := t.TempDir()
	dataDir := filepath.Join(root, "instance")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatalf("mkdir dataDir: %v", err)
	}

	// Build a legacy Piggy vault.key + secrets.vault inside dataDir.
	legacyKey := make([]byte, vaultKeySize)
	if _, err := io.ReadFull(rand.Reader, legacyKey); err != nil {
		t.Fatalf("generate legacy key: %v", err)
	}
	legacyKeyPath := filepath.Join(dataDir, vaultKeyFileName)
	if err := os.WriteFile(legacyKeyPath, legacyKey, 0o600); err != nil {
		t.Fatalf("write legacy vault.key: %v", err)
	}

	ts := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	payload := vaultPayload{
		Version: 1,
		Secrets: map[string]vaultEntry{
			"ANTHROPIC_API_KEY": {Value: "sk-ant-migrated-secret-1111", UpdatedAt: ts},
			"OPENAI_API_KEY":    {Value: "sk-openai-migrated-secret-2222", UpdatedAt: ts},
		},
	}
	plain, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal legacy payload: %v", err)
	}
	blob, err := encryptAESGCM(legacyKey, plain)
	if err != nil {
		t.Fatalf("encrypt legacy blob: %v", err)
	}
	legacyVaultPath := filepath.Join(dataDir, vaultDataFileName)
	if err := os.WriteFile(legacyVaultPath, blob, 0o600); err != nil {
		t.Fatalf("write legacy secrets.vault: %v", err)
	}

	rt, err := Start(ctx, Options{
		Name:         "migrate-test",
		DataDir:      dataDir,
		DisableChord: true,
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() {
		_ = rt.CloseSecretsVault(context.Background())
		_ = rt.Close(context.Background())
	})

	// First open triggers migration.
	gotAnt, ok, err := rt.ResolveSecret("ANTHROPIC_API_KEY")
	if err != nil || !ok || gotAnt != "sk-ant-migrated-secret-1111" {
		t.Fatalf("ResolveSecret(ANTHROPIC_API_KEY) = (%q, %v, %v)", gotAnt, ok, err)
	}
	gotOAI, ok, err := rt.ResolveSecret("OPENAI_API_KEY")
	if err != nil || !ok || gotOAI != "sk-openai-migrated-secret-2222" {
		t.Fatalf("ResolveSecret(OPENAI_API_KEY) = (%q, %v, %v)", gotOAI, ok, err)
	}

	// Legacy files inside dataDir must be removed after migration.
	if _, err := os.Lstat(legacyKeyPath); !os.IsNotExist(err) {
		t.Fatalf("legacy vault.key should be removed after migration, got err=%v", err)
	}
	if _, err := os.Lstat(legacyVaultPath); !os.IsNotExist(err) {
		t.Fatalf("legacy secrets.vault should be removed after migration, got err=%v", err)
	}

	// New protected key must exist outside dataDir with 0700 dir / 0600 key and P4SK v1 header.
	newKeyPath := secrets.FileVaultKeyPath(dataDir, secrets.DefaultVaultThingID)
	if filepath.Dir(filepath.Dir(newKeyPath)) != root {
		t.Fatalf("expected new key outside dataDir, got %s", newKeyPath)
	}
	keyInfo, err := os.Lstat(newKeyPath)
	if err != nil {
		t.Fatalf("lstat new key: %v", err)
	}
	if runtime.GOOS != "windows" && keyInfo.Mode().Perm() != 0o600 {
		t.Fatalf("new key mode = %o, want 0600", keyInfo.Mode().Perm())
	}
	keyBytes, err := os.ReadFile(newKeyPath)
	if err != nil {
		t.Fatalf("read new key: %v", err)
	}
	if len(keyBytes) != 5+secrets.SecretKeyBytes || !bytes.Equal(keyBytes[:5], []byte{'P', '4', 'S', 'K', 1}) {
		t.Fatalf("unexpected new key header/length: len=%d", len(keyBytes))
	}

	// SQLite store must not contain plaintext secret values.
	dbBytes, err := os.ReadFile(filepath.Join(dataDir, "secrets.sqlite"))
	if err != nil {
		t.Fatalf("read secrets.sqlite: %v", err)
	}
	if bytes.Contains(dbBytes, []byte("sk-ant-migrated-secret-1111")) || bytes.Contains(dbBytes, []byte("sk-openai-migrated-secret-2222")) {
		t.Fatalf("secrets.sqlite contains plaintext secret")
	}

	// ListSecrets returns masked metadata with source "vault".
	list, err := rt.ListSecrets()
	if err != nil {
		t.Fatalf("ListSecrets: %v", err)
	}
	found := 0
	for _, item := range list {
		if strings.Contains(item.MaskedValue, "migrated-secret") {
			t.Fatalf("ListSecrets leaked plaintext: %+v", item)
		}
		if (item.Key == "ANTHROPIC_API_KEY" || item.Key == "OPENAI_API_KEY") && item.Source == "vault" {
			found++
		}
	}
	if found != 2 {
		t.Fatalf("expected 2 migrated vault secrets in ListSecrets, got %d (%+v)", found, list)
	}
}

func TestSecretsVaultConcurrentOpenAndListSecrets(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	dataDir := filepath.Join(t.TempDir(), "instance")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatalf("mkdir dataDir: %v", err)
	}

	rt, err := Start(ctx, Options{
		Name:         "concurrent-secrets-test",
		DataDir:      dataDir,
		DisableChord: true,
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() {
		_ = rt.CloseSecretsVault(context.Background())
		_ = rt.Close(context.Background())
	})

	const workers = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	vaults := make(chan *secrets.NamedVault, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			v, err := rt.openOrGetSecretsVault(ctx)
			if err != nil {
				errs <- err
				return
			}
			vaults <- v
			if _, err := rt.ListSecrets(); err != nil {
				errs <- err
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	close(vaults)

	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent ListSecrets/open error: %v", err)
		}
	}
	var first *secrets.NamedVault
	count := 0
	for v := range vaults {
		count++
		if first == nil {
			first = v
		} else if v != first {
			t.Fatalf("expected single shared vault instance across goroutines, got %p vs %p", v, first)
		}
	}
	if count != workers || first == nil {
		t.Fatalf("expected %d vault results, got %d (first=%v)", workers, count, first)
	}
}
