package ssh

import (
	"crypto/sha256"
	"encoding/base64"
	"strings"
)

// KeyFingerprint is a public key's type (`ssh-ed25519`, ...) and OpenSSH SHA-256 fingerprint (`SHA256:...`).
// Upstream: apps/p4/plugins/ssh/fingerprint.ts (`KeyFingerprint`).
type KeyFingerprint = KeyFacts

// FingerprintOf computes the type and unpadded base64 SHA-256 fingerprint of a public key
// line (`<type> <base64> [comment]`), matching `ssh-keygen -l` without spawning ssh-keygen.
// Upstream: apps/p4/plugins/ssh/fingerprint.ts:10-14 (`fingerprintOf`).
func FingerprintOf(key string) KeyFingerprint {
	fields := strings.Fields(strings.TrimSpace(key))
	var keyType, blob string
	if len(fields) >= 1 {
		keyType = fields[0]
	}
	if len(fields) >= 2 {
		blob = fields[1]
	}
	raw, err := decodeBase64Lenient(blob)
	if err != nil {
		raw = nil
	}
	sum := sha256.Sum256(raw)
	digest := base64.RawStdEncoding.EncodeToString(sum[:])
	return KeyFingerprint{
		Type:        keyType,
		Fingerprint: "SHA256:" + digest,
	}
}

func decodeBase64Lenient(s string) ([]byte, error) {
	if s == "" {
		return nil, nil
	}
	if raw, err := base64.StdEncoding.DecodeString(s); err == nil {
		return raw, nil
	}
	return base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
}
