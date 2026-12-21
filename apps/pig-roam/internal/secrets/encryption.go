package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"regexp"

	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// MaxSecretValueBytes is the largest plaintext secret value accepted by the
// shared Secrets API (64 KiB).
// Upstream: apps/p4/plugins/secrets/contract.server.ts:8.
const MaxSecretValueBytes = 64 * 1024

const (
	nonceBytes      = 12
	tagBytes        = 16
	maxEncodedValue = 4 * ((MaxSecretValueBytes + 2) / 3)
)

// canonicalBase64 matches upstream's strict canonical base64 regex:
// apps/p4/plugins/secrets/secret-encryption.ts:21.
var canonicalBase64 = regexp.MustCompile(`^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/][AQgw]==|[A-Za-z0-9+/]{2}[AEIMQUYcgkosw048]=)?$`)

// ValueBinding is the row identity and key version authenticated with every
// encrypted secret value.
// Upstream: apps/p4/plugins/secrets/secret-encryption.ts:9-16.
type ValueBinding struct {
	TokenHash    string  `json:"tokenHash"`
	Reference    string  `json:"reference"`
	Thing        ThingID `json:"thing"`
	Vault        ThingID `json:"vault"`
	KeyReference string  `json:"keyReference"`
	Revision     string  `json:"revision"`
}

// EncryptedParts holds the base64-encoded AES-256-GCM components of a row.
type EncryptedParts struct {
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
	Tag        string `json:"tag"`
}

// EncryptedRow combines a ValueBinding with its EncryptedParts.
type EncryptedRow struct {
	ValueBinding
	EncryptedParts
}

// Encrypt encrypts value under key with a fresh 12-byte random nonce and
// AES-256-GCM authenticated with AssociatedData(binding). The caller is
// responsible for zeroing value and key.
// Upstream: apps/p4/plugins/secrets/secret-encryption.ts:24-34.
func Encrypt(binding ValueBinding, value, key []byte) (EncryptedParts, error) {
	if len(key) != SecretKeyBytes {
		return EncryptedParts{}, SecretError(ErrVaultFailed)
	}
	nonce := make([]byte, nonceBytes)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return EncryptedParts{}, SecretError(ErrVaultFailed)
	}
	return encryptWithNonce(binding, value, key, nonce)
}

func encryptWithNonce(binding ValueBinding, value, key, nonce []byte) (EncryptedParts, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return EncryptedParts{}, SecretError(ErrVaultFailed)
	}
	gcm, err := cipher.NewGCMWithTagSize(block, tagBytes)
	if err != nil {
		return EncryptedParts{}, SecretError(ErrVaultFailed)
	}
	aad, err := AssociatedData(binding)
	if err != nil {
		return EncryptedParts{}, SecretError(ErrVaultFailed)
	}
	sealed := gcm.Seal(nil, nonce, value, aad)
	ctLen := len(sealed) - tagBytes
	ct := sealed[:ctLen]
	tag := sealed[ctLen:]
	return EncryptedParts{
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(ct),
		Tag:        base64.StdEncoding.EncodeToString(tag),
	}, nil
}

// Decrypt authenticates and decrypts row under key, rejecting non-canonical
// base64, wrong lengths, oversized ciphertexts, and authentication failures
// with `p4.secrets.access-denied`. Provisional plaintext buffers are zeroed on
// failure.
// Upstream: apps/p4/plugins/secrets/secret-encryption.ts:37-75.
func Decrypt(row EncryptedRow, key []byte) ([]byte, error) {
	if len(row.Nonce) != 16 ||
		len(row.Tag) != 24 ||
		len(row.Ciphertext) > maxEncodedValue ||
		len(row.Ciphertext)%4 != 0 ||
		!canonicalBase64.MatchString(row.Nonce) ||
		!canonicalBase64.MatchString(row.Tag) ||
		!canonicalBase64.MatchString(row.Ciphertext) {
		return nil, SecretError(ErrAccessDenied)
	}
	nonce, err := base64.StdEncoding.DecodeString(row.Nonce)
	if err != nil || len(nonce) != nonceBytes {
		return nil, SecretError(ErrAccessDenied)
	}
	tag, err := base64.StdEncoding.DecodeString(row.Tag)
	if err != nil || len(tag) != tagBytes {
		return nil, SecretError(ErrAccessDenied)
	}
	ct, err := base64.StdEncoding.DecodeString(row.Ciphertext)
	if err != nil || len(ct) > MaxSecretValueBytes {
		return nil, SecretError(ErrAccessDenied)
	}
	if len(key) != SecretKeyBytes {
		return nil, SecretError(ErrAccessDenied)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, SecretError(ErrAccessDenied)
	}
	gcm, err := cipher.NewGCMWithTagSize(block, tagBytes)
	if err != nil {
		return nil, SecretError(ErrAccessDenied)
	}
	aad, err := AssociatedData(row.ValueBinding)
	if err != nil {
		return nil, SecretError(ErrAccessDenied)
	}
	combined := make([]byte, len(ct)+len(tag))
	copy(combined, ct)
	copy(combined[len(ct):], tag)
	plaintext, err := gcm.Open(nil, nonce, combined, aad)
	if err != nil {
		ZeroBytes(plaintext)
		return nil, SecretError(ErrAccessDenied)
	}
	if plaintext == nil {
		plaintext = []byte{}
	}
	return plaintext, nil
}

// AssociatedData returns the UTF-8 JSON-encoded AAD tuple:
// `["p4.secrets.v2", tokenHash, reference, thing, vault, keyReference, revision]`.
// The order and UTF-8 JSON encoding are part of the at-rest format.
// Upstream: apps/p4/plugins/secrets/secret-encryption.ts:78-83.
func AssociatedData(b ValueBinding) ([]byte, error) {
	tuple := [7]string{
		"p4.secrets.v2",
		b.TokenHash,
		b.Reference,
		b.Thing,
		b.Vault,
		b.KeyReference,
		b.Revision,
	}
	// Go's json.Marshal escapes '<', '>', '&' by default, whereas JS JSON.stringify
	// does not. Use an Encoder with SetEscapeHTML(false) so the bytes match
	// upstream JSON.stringify(...) identically for all UTF-8 strings.
	var buf jsonBuffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(tuple); err != nil {
		return nil, err
	}
	out := buf.b
	if len(out) > 0 && out[len(out)-1] == '\n' {
		out = out[:len(out)-1]
	}
	return out, nil
}

type jsonBuffer struct {
	b []byte
}

func (jb *jsonBuffer) Write(p []byte) (int, error) {
	jb.b = append(jb.b, p...)
	return len(p), nil
}

// ensure *data.PluginError is used as the error type.
var _ error = (*data.PluginError)(nil)
