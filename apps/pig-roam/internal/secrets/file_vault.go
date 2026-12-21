package secrets

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
)

const keyFileName = "key"

// keyFileHeader is the 5-byte magic+version prefix (`P4SK` + version 1).
// Upstream: apps/p4/plugins/secrets/file-vault.ts:62.
var keyFileHeader = [5]byte{0x50, 0x34, 0x53, 0x4b, 1}

const keyFileBytes = len(keyFileHeader) + SecretKeyBytes

// KeyCustodian supplies encryption keys for a vault without ever receiving
// secret plaintext or tokens.
type KeyCustodian interface {
	ActiveKey(ctx context.Context, vault ThingID) (keyReference string, key []byte, err error)
	KeyByReference(ctx context.Context, vault ThingID, keyReference string) ([]byte, error)
}

// FileVaultCustodian is the built-in file key custodian, which returns fresh
// key buffers and keeps no in-memory cache.
// Upstream: apps/p4/plugins/secrets/file-vault.ts:13-40.
type FileVaultCustodian struct {
	dataDir func() string
}

// NewFileVaultCustodian constructs a FileVaultCustodian resolving the current
// dataDir via fn on each call.
func NewFileVaultCustodian(dataDir func() string) *FileVaultCustodian {
	return &FileVaultCustodian{dataDir: dataDir}
}

// ActiveKey supplies the fixed vault's active key and immutable SHA-256
// reference for a new encrypted value.
// Upstream: apps/p4/plugins/secrets/file-vault.ts:21-23.
func (c *FileVaultCustodian) ActiveKey(_ context.Context, vault ThingID) (string, []byte, error) {
	ref, key, err := c.loadKey(vault)
	if err != nil {
		return "", nil, err
	}
	return ref, key, nil
}

// KeyByReference supplies the retained key only when its immutable reference
// matches the fixed vault's key.
// Upstream: apps/p4/plugins/secrets/file-vault.ts:26-31.
func (c *FileVaultCustodian) KeyByReference(_ context.Context, vault ThingID, keyReference string) ([]byte, error) {
	ref, key, err := c.loadKey(vault)
	if err != nil {
		return nil, err
	}
	if ref == keyReference {
		return key, nil
	}
	ZeroBytes(key)
	return nil, SecretError(ErrKeyMissing)
}

func (c *FileVaultCustodian) loadKey(vault ThingID) (string, []byte, error) {
	ref, key, err := readKeyFile(FileVaultKeyPath(c.dataDir(), vault))
	if err != nil {
		return "", nil, SanitizeVaultError(err)
	}
	return ref, key, nil
}

// FileVaultKeyPath returns the path to the file vault's protected key file
// beside the data directory and outside its backups:
// `<dirname(dataDir)>/.<basename(dataDir)>.secrets-key-<sha256(vault)>/key`.
// Upstream: apps/p4/plugins/secrets/file-vault.ts:57-60.
func FileVaultKeyPath(dataDir string, vault ThingID) string {
	clean := filepath.Clean(dataDir)
	sum := sha256.Sum256([]byte(vault))
	scope := hex.EncodeToString(sum[:])
	return filepath.Join(filepath.Dir(clean), "."+filepath.Base(clean)+".secrets-key-"+scope, keyFileName)
}

// ProvisionFileVaultKey ensures a new file vault's key is durably stored before
// the vault thing is committed, to avoid races.
// Upstream: apps/p4/plugins/secrets/file-vault.ts:43-52.
func ProvisionFileVaultKey(dataDir string, vault ThingID) error {
	clean := filepath.Clean(dataDir)
	path := FileVaultKeyPath(clean, vault)
	if err := createKey(path, nil); err != nil {
		return SanitizeVaultError(err)
	}
	_, key, err := readKeyFile(path)
	if err != nil {
		return SanitizeVaultError(err)
	}
	ZeroBytes(key)
	if err := syncDirectory(filepath.Dir(clean)); err != nil {
		return SanitizeVaultError(err)
	}
	return nil
}

// ProvisionFileVaultKeyWithMaterial is like ProvisionFileVaultKey, except when
// creating a brand-new key file it writes the provided 32-byte key material
// (used when migrating a legacy vault.key into the protected location).
// If the key directory already exists, it preserves the existing key and
// validates it, matching ProvisionFileVaultKey's idempotent semantics.
func ProvisionFileVaultKeyWithMaterial(dataDir string, vault ThingID, material []byte) error {
	if len(material) != SecretKeyBytes {
		return SecretError(ErrVaultFailed)
	}
	clean := filepath.Clean(dataDir)
	path := FileVaultKeyPath(clean, vault)
	if err := createKey(path, material); err != nil {
		return SanitizeVaultError(err)
	}
	_, key, err := readKeyFile(path)
	if err != nil {
		return SanitizeVaultError(err)
	}
	ZeroBytes(key)
	if err := syncDirectory(filepath.Dir(clean)); err != nil {
		return SanitizeVaultError(err)
	}
	return nil
}

func fillKeyFileBuffer(keyBuf, material []byte) error {
	copy(keyBuf[:len(keyFileHeader)], keyFileHeader[:])
	if len(material) == SecretKeyBytes {
		copy(keyBuf[len(keyFileHeader):], material)
		return nil
	}
	_, err := io.ReadFull(rand.Reader, keyBuf[len(keyFileHeader):])
	return err
}

func lstatExists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}
