package testingkit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
)

// Contract test kit for a VaultV1 key custody backend
// (apps/p4/src/api/v1/testing/vault-kit.ts).

const (
	// SecretKeyBytes is the 32-byte length of a vault encryption key.
	SecretKeyBytes = 32
	// ErrKeyMissingCode is the plugin error code returned when a key or fingerprint is absent.
	ErrKeyMissingCode = "pi.secrets.key-missing"
)

// VaultBackend is the custody interface implemented by VaultV1 backends.
type VaultBackend interface {
	ProvisionKey(vault roamapi.ThingID, ctx context.Context) (string, error)
	LoadKey(vault roamapi.ThingID, fingerprint string, ctx context.Context) ([]byte, error)
}

// VaultUnderTest pairs a VaultBackend with two unprovisioned vault IDs.
type VaultUnderTest struct {
	Backend VaultBackend
	Vaults  [2]roamapi.ThingID
}

var sha256HexRegex = regexp.MustCompile(`^[0-9a-f]{64}$`)

func assertKeyMissing(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected %s error, got nil", ErrKeyMissingCode)
	}
	var se *roamapi.SafeError
	if errors.As(err, &se) && se.Code == ErrKeyMissingCode {
		return
	}
	if !strings.Contains(err.Error(), ErrKeyMissingCode) {
		t.Fatalf("expected %s error, got: %v", ErrKeyMissingCode, err)
	}
}

// VaultBackendCases runs the full VaultBackend contract test suite against setup.
func VaultBackendCases(t *testing.T, name string, setup func(t *testing.T) VaultUnderTest) {
	t.Helper()
	ctx := context.Background()

	t.Run(name+": VaultBackend's contract", func(t *testing.T) {
		t.Run("provisions a key and answers its SHA-256 fingerprint in lowercase hex", func(t *testing.T) {
			u := setup(t)
			fp, err := u.Backend.ProvisionKey(u.Vaults[0], ctx)
			if err != nil {
				t.Fatalf("provisionKey: %v", err)
			}
			if !sha256HexRegex.MatchString(fp) {
				t.Fatalf("fingerprint %q does not match lowercase 64-hex SHA-256", fp)
			}
		})

		t.Run("never replaces a provisioned key: a second provision answers the same fingerprint", func(t *testing.T) {
			u := setup(t)
			first, err := u.Backend.ProvisionKey(u.Vaults[0], ctx)
			if err != nil {
				t.Fatalf("first provisionKey: %v", err)
			}
			second, err := u.Backend.ProvisionKey(u.Vaults[0], ctx)
			if err != nil {
				t.Fatalf("second provisionKey: %v", err)
			}
			if second != first {
				t.Fatalf("second fingerprint = %q, want %q", second, first)
			}
		})

		t.Run("loads exactly the key of the fingerprint, as a fresh buffer each time", func(t *testing.T) {
			u := setup(t)
			fp, err := u.Backend.ProvisionKey(u.Vaults[0], ctx)
			if err != nil {
				t.Fatalf("provisionKey: %v", err)
			}
			key, err := u.Backend.LoadKey(u.Vaults[0], fp, ctx)
			if err != nil {
				t.Fatalf("loadKey: %v", err)
			}
			if len(key) != SecretKeyBytes {
				t.Fatalf("key length = %d, want %d", len(key), SecretKeyBytes)
			}
			sum := sha256.Sum256(key)
			if got := hex.EncodeToString(sum[:]); got != fp {
				t.Fatalf("key sha256 = %q, want %q", got, fp)
			}
			// Zero the returned slice and confirm next LoadKey returns a fresh copy.
			for i := range key {
				key[i] = 0
			}
			again, err := u.Backend.LoadKey(u.Vaults[0], fp, ctx)
			if err != nil {
				t.Fatalf("second loadKey: %v", err)
			}
			sumAgain := sha256.Sum256(again)
			if got := hex.EncodeToString(sumAgain[:]); got != fp {
				t.Fatalf("second key sha256 = %q, want %q", got, fp)
			}
			if bytes.Equal(key, again) {
				t.Fatalf("expected fresh key buffer, not mutated slice")
			}
		})

		t.Run("reports a vault never provisioned as key-missing, and a load provisions nothing", func(t *testing.T) {
			u := setup(t)
			missing := strings.Repeat("0", 64)
			_, err := u.Backend.LoadKey(u.Vaults[1], missing, ctx)
			assertKeyMissing(t, err)
			_, err = u.Backend.LoadKey(u.Vaults[1], missing, ctx)
			assertKeyMissing(t, err)
		})

		t.Run("reports another fingerprint than the vault's key as key-missing", func(t *testing.T) {
			u := setup(t)
			if _, err := u.Backend.ProvisionKey(u.Vaults[0], ctx); err != nil {
				t.Fatalf("provisionKey: %v", err)
			}
			_, err := u.Backend.LoadKey(u.Vaults[0], strings.Repeat("f", 64), ctx)
			assertKeyMissing(t, err)
		})

		t.Run("keeps vaults apart: each its own key, one's fingerprint loads nothing of the other", func(t *testing.T) {
			u := setup(t)
			first, err := u.Backend.ProvisionKey(u.Vaults[0], ctx)
			if err != nil {
				t.Fatalf("provisionKey[0]: %v", err)
			}
			second, err := u.Backend.ProvisionKey(u.Vaults[1], ctx)
			if err != nil {
				t.Fatalf("provisionKey[1]: %v", err)
			}
			if first == second {
				t.Fatalf("expected distinct fingerprints for distinct vaults, both %q", first)
			}
			_, err = u.Backend.LoadKey(u.Vaults[1], first, ctx)
			assertKeyMissing(t, err)
		})
	})
}
