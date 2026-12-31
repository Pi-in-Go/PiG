package runtime

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
)

const (
	vaultKeyFileName   = "vault.key"
	vaultDataFileName  = "secrets.vault"
	vaultBackendAESGCM = "aes-256-gcm"
	vaultKeySize       = 32
)

var (
	secretKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

	detectedSecretEnvVars = []string{
		"ANTHROPIC_API_KEY",
		"OPENAI_API_KEY",
		"GEMINI_API_KEY",
		"GITHUB_TOKEN",
		"DEEPSEEK_API_KEY",
		"OPENROUTER_API_KEY",
	}

	// runtimeVaultSlots maps each active *Runtime to a serialized lazy-open slot
	// for its Chord-backed secrets.NamedVault, avoiding edits to Runtime's struct in runtime.go.
	runtimeVaultsMu   sync.Mutex
	runtimeVaultSlots = map[*Runtime]*runtimeVaultSlot{}
)

type runtimeVaultSlot struct {
	mu    sync.Mutex
	vault *secrets.NamedVault
}

// SecretMeta is the non-secret metadata returned by ListSecrets and SetSecret.
// It never contains plaintext secret values.
type SecretMeta struct {
	Key         string    `json:"key"`
	MaskedValue string    `json:"maskedValue"`
	UpdatedAt   time.Time `json:"updatedAt,omitempty"`
	Source      string    `json:"source"`
}

type vaultEntry struct {
	Value     string    `json:"value"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type vaultPayload struct {
	Version int                   `json:"version"`
	Secrets map[string]vaultEntry `json:"secrets"`
}

// MaskSecretValue produces a redacted representation of a secret value.
// It never returns the full plaintext secret.
func MaskSecretValue(value string) string {
	v := strings.TrimSpace(value)
	if v == "" {
		return "••••••••"
	}
	r := []rune(v)
	if len(r) <= 8 {
		return "••••••••"
	}
	prefixLen := 3
	if strings.HasPrefix(v, "sk-") {
		prefixLen = 3
	} else if len(r) < 10 {
		return "••••••••"
	}
	suffixLen := 4
	if prefixLen+suffixLen >= len(r) {
		return "••••••••"
	}
	return string(r[:prefixLen]) + "..." + string(r[len(r)-suffixLen:])
}

func validateSecretKey(key string) (string, error) {
	k := strings.TrimSpace(key)
	if k == "" || !secretKeyPattern.MatchString(k) {
		return "", fmt.Errorf("invalid secret key %q: must match [A-Za-z0-9_.-]+", key)
	}
	return k, nil
}

func (r *Runtime) vaultPaths() (keyPath, vaultPath string, err error) {
	if r == nil || strings.TrimSpace(r.dataDir) == "" {
		return "", "", errors.New("runtime data directory is unavailable")
	}
	return filepath.Join(r.dataDir, vaultKeyFileName), filepath.Join(r.dataDir, vaultDataFileName), nil
}

// encryptAESGCM and decryptAESGCM implement the legacy secrets.vault AES-256-GCM
// format (12-byte random nonce prepended, nil AAD), retained for migrating
// existing secrets.vault blobs on first open.
func encryptAESGCM(key, plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	ciphertext := gcm.Seal(nonce, nonce, plaintext, nil)
	return ciphertext, nil
}

func decryptAESGCM(key, ciphertext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonceSize := gcm.NonceSize()
	if len(ciphertext) < nonceSize {
		return nil, errors.New("vault ciphertext is truncated")
	}
	nonce, body := ciphertext[:nonceSize], ciphertext[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, body, nil)
	if err != nil {
		return nil, fmt.Errorf("decrypt vault: %w", err)
	}
	return plaintext, nil
}

// writeFileAtomic0600 writes data atomically to path with mode 0600 (shared
// helper used by providers_ops.go).
func writeFileAtomic0600(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return err
	}
	return os.Chmod(path, 0o600)
}

// openOrGetSecretsVault opens the Chord-backed secrets.NamedVault for r on
// first use and automatically migrates any legacy `<dataDir>/secrets.vault`
// and `<dataDir>/vault.key` into it.
func (r *Runtime) openOrGetSecretsVault(ctx context.Context) (*secrets.NamedVault, error) {
	if r == nil || strings.TrimSpace(r.dataDir) == "" {
		return nil, errors.New("runtime data directory is unavailable")
	}
	runtimeVaultsMu.Lock()
	slot, ok := runtimeVaultSlots[r]
	if !ok {
		slot = &runtimeVaultSlot{}
		runtimeVaultSlots[r] = slot
	}
	runtimeVaultsMu.Unlock()

	slot.mu.Lock()
	defer slot.mu.Unlock()
	if slot.vault != nil {
		return slot.vault, nil
	}

	if ctx == nil {
		ctx = context.Background()
	}
	v, err := secrets.OpenNamedVault(ctx, r.dataDir)
	if err != nil {
		return nil, err
	}
	if _, err := secrets.MigrateLegacyVault(ctx, r.dataDir, v, decryptAESGCM); err != nil {
		_ = v.Close(ctx)
		return nil, err
	}
	slot.vault = v
	return v, nil
}

// CloseSecretsVault closes and releases the Chord-backed secrets vault owned
// by r, if one was opened. Safe to call multiple times.
func (r *Runtime) CloseSecretsVault(ctx context.Context) error {
	if r == nil {
		return nil
	}
	runtimeVaultsMu.Lock()
	slot, ok := runtimeVaultSlots[r]
	delete(runtimeVaultSlots, r)
	runtimeVaultsMu.Unlock()
	if !ok || slot == nil {
		return nil
	}
	slot.mu.Lock()
	v := slot.vault
	slot.vault = nil
	slot.mu.Unlock()
	if v == nil {
		return nil
	}
	return v.Close(ctx)
}

// SecretsClient returns the underlying Chord SecretsClient for Thing-scoped
// put/get/replace/remove operations.
func (r *Runtime) SecretsClient(ctx context.Context) (*secrets.SecretsClient, error) {
	v, err := r.openOrGetSecretsVault(ctx)
	if err != nil {
		return nil, err
	}
	return v.Secrets(), nil
}

// VaultSelectionStatus describes read-only metadata of an already-open
// runtime secrets vault. It never opens a vault lazily, provisions keys,
// reads key material, or retrieves stored secret values.
type VaultSelectionStatus struct {
	Available  bool
	Vault      string
	KeyPresent bool
}

// An inventory request must not open, provision or migrate a vault.
func (r *Runtime) activeVault() *secrets.NamedVault {
	runtimeVaultsMu.Lock()
	slot := runtimeVaultSlots[r]
	runtimeVaultsMu.Unlock()
	if slot == nil {
		return nil
	}
	slot.mu.Lock()
	defer slot.mu.Unlock()
	return slot.vault
}

// SecretsVaultStatus reports whether a vault is open and its primary metadata.
func (r *Runtime) SecretsVaultStatus() (VaultSelectionStatus, error) {
	v := r.activeVault()
	if v == nil {
		return VaultSelectionStatus{}, nil
	}
	status, err := v.Status()
	if err != nil {
		return VaultSelectionStatus{Available: true}, err
	}
	return VaultSelectionStatus{
		Available:  true,
		Vault:      status.Vault,
		KeyPresent: status.KeyPresent,
	}, nil
}

// OpenVaultSecretKeys returns the key names stored in r's already-open
// NamedVault without lazily opening/provisioning the vault, reading key
// material, or decrypting any secret values.
func (r *Runtime) OpenVaultSecretKeys(ctx context.Context) (map[string]bool, error) {
	v := r.activeVault()
	if v == nil {
		return nil, nil
	}
	return v.ListKeys(ctx)
}

// ListSecrets returns masked metadata for stored vault secrets and detected environment variables.
// Raw plaintext secret values are never returned.
func (r *Runtime) ListSecrets() ([]SecretMeta, error) {
	ctx := context.Background()
	v, err := r.openOrGetSecretsVault(ctx)
	if err != nil {
		return nil, err
	}
	entries, err := v.List(ctx)
	if err != nil {
		return nil, err
	}

	byKey := make(map[string]SecretMeta, len(entries)+len(detectedSecretEnvVars))
	for _, envKey := range detectedSecretEnvVars {
		if val := os.Getenv(envKey); strings.TrimSpace(val) != "" {
			byKey[envKey] = SecretMeta{
				Key:         envKey,
				MaskedValue: MaskSecretValue(val),
				Source:      "env",
			}
		}
	}
	for _, entry := range entries {
		byKey[entry.Key] = SecretMeta{
			Key:         entry.Key,
			MaskedValue: MaskSecretValue(entry.Value),
			UpdatedAt:   entry.UpdatedAt,
			Source:      "vault",
		}
	}

	out := make([]SecretMeta, 0, len(byKey))
	for _, meta := range byKey {
		out = append(out, meta)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Key < out[j].Key
	})
	return out, nil
}

// SetSecret validates key, encrypts value with AES-256-GCM in the Chord-backed
// secrets store, and persists it with the protected file-vault key.
func (r *Runtime) SetSecret(key, value string) (SecretMeta, error) {
	cleanKey, err := validateSecretKey(key)
	if err != nil {
		return SecretMeta{}, err
	}
	if value == "" {
		return SecretMeta{}, errors.New("secret value is required")
	}

	ctx := context.Background()
	v, err := r.openOrGetSecretsVault(ctx)
	if err != nil {
		return SecretMeta{}, err
	}
	now := time.Now().UTC()
	if err := v.Set(ctx, cleanKey, value, now); err != nil {
		return SecretMeta{}, err
	}
	return SecretMeta{
		Key:         cleanKey,
		MaskedValue: MaskSecretValue(value),
		UpdatedAt:   now,
		Source:      "vault",
	}, nil
}

// DeleteSecret removes key from the encrypted vault without requiring the
// vault key to be decrypted.
func (r *Runtime) DeleteSecret(key string) error {
	cleanKey, err := validateSecretKey(key)
	if err != nil {
		return err
	}

	ctx := context.Background()
	v, err := r.openOrGetSecretsVault(ctx)
	if err != nil {
		return err
	}
	return v.Delete(ctx, cleanKey)
}

// ResolveSecret performs an internal server-side lookup for key, checking the encrypted vault
// first and falling back to the process environment. Never expose this over HTTP.
func (r *Runtime) ResolveSecret(key string) (string, bool, error) {
	cleanKey, err := validateSecretKey(key)
	if err != nil {
		return "", false, err
	}

	ctx := context.Background()
	v, err := r.openOrGetSecretsVault(ctx)
	if err != nil {
		return "", false, err
	}
	if val, _, ok, err := v.Get(ctx, cleanKey); err != nil {
		return "", false, err
	} else if ok && val != "" {
		return val, true, nil
	}
	if envVal := os.Getenv(cleanKey); envVal != "" {
		return envVal, true, nil
	}
	return "", false, nil
}
