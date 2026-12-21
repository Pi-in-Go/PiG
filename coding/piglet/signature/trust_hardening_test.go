package signature

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrustKeysRejectsRevokedBundleAtomically(t *testing.T) {
	dir := t.TempDir()

	validPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	revokedPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	revokedPEM, err := MarshalPublicKey(revokedPub)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := TrustKeys(dir, revokedPEM)
	if err != nil {
		t.Fatal(err)
	}
	if err := RevokeKey(dir, ids[0]); err != nil {
		t.Fatal(err)
	}

	validPEM, err := MarshalPublicKey(validPub)
	if err != nil {
		t.Fatal(err)
	}
	bundle := append(append([]byte{}, validPEM...), revokedPEM...)
	if _, err := TrustKeys(dir, bundle); err == nil || !strings.Contains(err.Error(), "revoked") {
		t.Fatalf("TrustKeys(bundle) error = %v, want revoked error", err)
	}

	validPath := keyPath(dir, KeyID(validPub))
	if _, err := os.Stat(validPath); !os.IsNotExist(err) {
		t.Fatalf("valid key file %s should not have been written when bundle contains a revoked key (err=%v)", validPath, err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "keys"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected no trusted key files written, found %d", len(entries))
	}
}
