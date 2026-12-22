package secrets

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

func assertSecretError(t *testing.T, err error, code SecretErrorCode) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error %q, got nil", code)
	}
	pe, ok := err.(*data.PluginError)
	if !ok {
		t.Fatalf("expected *data.PluginError, got %T (%v)", err, err)
	}
	wantCode := PluginID(string(code))
	if pe.Code != wantCode {
		t.Fatalf("error code = %q, want %q", pe.Code, wantCode)
	}
	spec := errorSpecs[code]
	if pe.Message != spec.text {
		t.Fatalf("error message = %q, want %q", pe.Message, spec.text)
	}
	if !pe.HasDetails {
		t.Fatalf("expected error details for %q", code)
	}
	detailsObj, ok := pe.Details.(*delta.JsonObject)
	if !ok {
		t.Fatalf("expected *delta.JsonObject details, got %T", pe.Details)
	}
	msgObj, ok := detailsObj.Value("message").(*delta.JsonObject)
	if !ok {
		t.Fatalf("expected details.message object, got %T", detailsObj.Value("message"))
	}
	wantMsg := ErrorMessageData(code)
	if jsonString(msgObj, "namespace") != wantMsg.Namespace || jsonString(msgObj, "key") != wantMsg.Key {
		t.Fatalf("details.message = %v, want %+v", msgObj, wantMsg)
	}
}

// Ports apps/p4/plugins/secrets/test/messages.test.ts.
func TestMessagesCatalog(t *testing.T) {
	keys := []string{"itemMissing", "keyMissing", "accessDenied", "vaultFailed", "changed"}
	for _, k := range keys {
		text, err := Messages.T(k)
		if err != nil {
			t.Fatalf("Messages.T(%q): %v", k, err)
		}
		if strings.TrimSpace(text) == "" {
			t.Fatalf("Messages.T(%q) returned empty text", k)
		}
		rendered := Messages.Render(Messages.Message(k))
		if rendered != text {
			t.Fatalf("Messages.Render(%q) = %q, want %q", k, rendered, text)
		}
	}
	if len(Messages.Translations) != 1 || Messages.Translations[0].Locale != "en" {
		t.Fatalf("unexpected translations: %+v", Messages.Translations)
	}
}

// Ports apps/p4/plugins/secrets/test/vault-backends.test.ts.
func TestVaultBackendErrorsAndSanitization(t *testing.T) {
	cases := []struct {
		code       SecretErrorCode
		text       string
		messageKey string
		personText string
	}{
		{ErrItemMissing, "Secret value is missing", "itemMissing", "The saved value is no longer available."},
		{ErrKeyMissing, "Secret vault key is missing", "keyMissing", "The saved value can no longer be unlocked."},
		{ErrAccessDenied, "Secret access denied", "accessDenied", "You do not have access to this saved value."},
		{ErrVaultFailed, "Secret vault failed", "vaultFailed", "The saved value could not be accessed. Try again."},
		{ErrChanged, "Secret value changed", "changed", "The saved value changed. Try again."},
	}
	for _, tc := range cases {
		err := SecretError(tc.code)
		assertSecretError(t, err, tc.code)
		if got := Messages.Render(Messages.Message(tc.messageKey)); got != tc.personText {
			t.Fatalf("Messages.Render(%q) = %q, want %q", tc.messageKey, got, tc.personText)
		}
	}

	const diagnostic = "filesystem /private/vault provider=local keyReference=key-7 ciphertext=deadbeef payload=credential internal-store=sqlite"
	for _, failure := range []error{
		errors.New(diagnostic),
		data.NewPluginError("provider.failed", diagnostic, delta.JsonObjectOf("diagnostic", diagnostic)),
		nil,
	} {
		err := SanitizeVaultError(failure)
		assertSecretError(t, err, ErrVaultFailed)
		encoded, _ := json.Marshal(map[string]any{"message": err.Message, "details": err.Details})
		if strings.Contains(string(encoded), diagnostic) {
			t.Fatalf("sanitized error leaked diagnostic: %s", encoded)
		}
	}

	for _, allowed := range []SecretErrorCode{ErrKeyMissing, ErrAccessDenied} {
		diag := "untrusted custodian diagnostic for " + PluginID(string(allowed))
		raw := data.NewPluginError(PluginID(string(allowed)), diag, delta.JsonObjectOf("diagnostic", diag))
		err := SanitizeVaultError(raw)
		assertSecretError(t, err, allowed)
		encoded, _ := json.Marshal(map[string]any{"message": err.Message, "details": err.Details})
		if strings.Contains(string(encoded), diag) {
			t.Fatalf("sanitized error leaked diagnostic: %s", encoded)
		}
	}
}

// Ports apps/p4/plugins/secrets/test/contract.server.test.ts.
type stubSecretGetter struct {
	val []byte
	rev string
}

func (s stubSecretGetter) Get(_ context.Context, _ ThingID, _ string) ([]byte, string, error) {
	return s.val, s.rev, nil
}

func TestWithSecretClearsPlaintext(t *testing.T) {
	t.Run("after callback succeeds", func(t *testing.T) {
		value := []byte{1, 2, 3}
		res, err := WithSecret(context.Background(), stubSecretGetter{val: value, rev: "revision"}, "thing-1", "token", func(given []byte, rev string) (string, error) {
			if &given[0] != &value[0] {
				t.Fatalf("expected same backing slice")
			}
			if rev != "revision" {
				t.Fatalf("rev = %q, want revision", rev)
			}
			return "used", nil
		})
		if err != nil || res != "used" {
			t.Fatalf("WithSecret = (%q, %v), want (used, nil)", res, err)
		}
		for i, b := range value {
			if b != 0 {
				t.Fatalf("value[%d] = %d, want 0", i, b)
			}
		}
	})

	t.Run("after callback returns error", func(t *testing.T) {
		value := []byte{1, 2, 3}
		wantErr := errors.New("use failed")
		_, err := WithSecret(context.Background(), stubSecretGetter{val: value, rev: "revision"}, "thing-1", "token", func(_ []byte, _ string) (string, error) {
			return "", wantErr
		})
		if !errors.Is(err, wantErr) {
			t.Fatalf("err = %v, want %v", err, wantErr)
		}
		for i, b := range value {
			if b != 0 {
				t.Fatalf("value[%d] = %d, want 0", i, b)
			}
		}
	})
}

func testAESKey() []byte {
	key := make([]byte, SecretKeyBytes)
	for i := range key {
		key[i] = byte(i + 1)
	}
	return key
}

func alterBase64(t *testing.T, encoded string) string {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode base64: %v", err)
	}
	b[0] ^= 1
	return base64.StdEncoding.EncodeToString(b)
}

// Ports apps/p4/plugins/secrets/test/secret-encryption.test.ts.
func TestSecretEncryption(t *testing.T) {
	binding := ValueBinding{
		TokenHash:    "token-hash",
		Reference:    "value-reference",
		Thing:        "thing",
		Vault:        "vault",
		KeyReference: "key-reference",
		Revision:     "revision",
	}

	t.Run("round trips with fresh nonce and preserves maximum accepted value", func(t *testing.T) {
		key := testAESKey()
		defer ZeroBytes(key)
		value := []byte{1, 2, 3, 4}
		maximum := bytes.Repeat([]byte{5}, MaxSecretValueBytes)

		p1, err := Encrypt(binding, value, key)
		if err != nil {
			t.Fatalf("Encrypt 1: %v", err)
		}
		p2, err := Encrypt(binding, value, key)
		if err != nil {
			t.Fatalf("Encrypt 2: %v", err)
		}
		if p1.Nonce == p2.Nonce {
			t.Fatalf("two writes reused a nonce")
		}
		if p1.Tag == p2.Tag {
			t.Fatalf("two writes produced the same tag")
		}

		opened, err := Decrypt(EncryptedRow{ValueBinding: binding, EncryptedParts: p1}, key)
		if err != nil {
			t.Fatalf("Decrypt: %v", err)
		}
		if !bytes.Equal(opened, value) {
			t.Fatalf("decrypted = %v, want %v", opened, value)
		}

		maxParts, err := Encrypt(binding, maximum, key)
		if err != nil {
			t.Fatalf("Encrypt max: %v", err)
		}
		openedMax, err := Decrypt(EncryptedRow{ValueBinding: binding, EncryptedParts: maxParts}, key)
		if err != nil {
			t.Fatalf("Decrypt max: %v", err)
		}
		if !bytes.Equal(openedMax, maximum) {
			t.Fatalf("maximum-sized value changed")
		}
	})

	t.Run("authenticates every binding field and refuses exchanged ciphertext", func(t *testing.T) {
		key := testAESKey()
		defer ZeroBytes(key)
		p1, err := Encrypt(binding, []byte{1, 2, 3}, key)
		if err != nil {
			t.Fatalf("Encrypt: %v", err)
		}
		first := EncryptedRow{ValueBinding: binding, EncryptedParts: p1}

		mutations := []EncryptedRow{
			func() EncryptedRow { r := first; r.TokenHash = "another-token-hash"; return r }(),
			func() EncryptedRow { r := first; r.Reference = "another-value-reference"; return r }(),
			func() EncryptedRow { r := first; r.Thing = "another-thing"; return r }(),
			func() EncryptedRow { r := first; r.Vault = "another-vault"; return r }(),
			func() EncryptedRow { r := first; r.KeyReference = "another-key-reference"; return r }(),
			func() EncryptedRow { r := first; r.Revision = "another-revision"; return r }(),
		}
		for _, m := range mutations {
			_, err := Decrypt(m, key)
			assertSecretError(t, err, ErrAccessDenied)
		}

		secondBinding := binding
		secondBinding.TokenHash = "second-token-hash"
		secondBinding.Reference = "second-value-reference"
		secondBinding.Revision = "second-revision"
		p2, err := Encrypt(secondBinding, []byte{4, 5, 6}, key)
		if err != nil {
			t.Fatalf("Encrypt 2: %v", err)
		}
		swapped := first
		swapped.EncryptedParts = p2
		_, err = Decrypt(swapped, key)
		assertSecretError(t, err, ErrAccessDenied)
	})

	t.Run("refuses changed encrypted components and wrong key", func(t *testing.T) {
		key := testAESKey()
		wrongKey := bytes.Repeat([]byte{9}, SecretKeyBytes)
		defer ZeroBytes(key)
		defer ZeroBytes(wrongKey)

		p, err := Encrypt(binding, []byte{1, 2, 3, 4}, key)
		if err != nil {
			t.Fatalf("Encrypt: %v", err)
		}
		row := EncryptedRow{ValueBinding: binding, EncryptedParts: p}

		badNonce := row
		badNonce.Nonce = alterBase64(t, row.Nonce)
		_, err = Decrypt(badNonce, key)
		assertSecretError(t, err, ErrAccessDenied)

		badCT := row
		badCT.Ciphertext = alterBase64(t, row.Ciphertext)
		_, err = Decrypt(badCT, key)
		assertSecretError(t, err, ErrAccessDenied)

		badTag := row
		badTag.Tag = alterBase64(t, row.Tag)
		_, err = Decrypt(badTag, key)
		assertSecretError(t, err, ErrAccessDenied)

		_, err = Decrypt(row, wrongKey)
		assertSecretError(t, err, ErrAccessDenied)
	})

	t.Run("rejects malformed, non-canonical and oversized persisted encodings", func(t *testing.T) {
		key := testAESKey()
		defer ZeroBytes(key)
		p, err := Encrypt(binding, []byte{1, 2, 3, 4}, key)
		if err != nil {
			t.Fatalf("Encrypt: %v", err)
		}
		row := EncryptedRow{ValueBinding: binding, EncryptedParts: p}

		bad := row
		bad.Nonce = "not-base64"
		_, err = Decrypt(bad, key)
		assertSecretError(t, err, ErrAccessDenied)

		// Non-canonical trailing bits in 16-byte base64 tag (21 'A' + 'B' + "==").
		bad = row
		bad.Tag = strings.Repeat("A", 21) + "B=="
		_, err = Decrypt(bad, key)
		assertSecretError(t, err, ErrAccessDenied)

		bad = row
		bad.Ciphertext = "AAA"
		_, err = Decrypt(bad, key)
		assertSecretError(t, err, ErrAccessDenied)

		bad = row
		bad.Ciphertext = strings.Repeat("AAAA", ((MaxSecretValueBytes+2)/3)+1)
		_, err = Decrypt(bad, key)
		assertSecretError(t, err, ErrAccessDenied)

		oversized := bytes.Repeat([]byte{5}, MaxSecretValueBytes+1)
		op, err := Encrypt(binding, oversized, key)
		if err != nil {
			t.Fatalf("Encrypt oversized: %v", err)
		}
		_, err = Decrypt(EncryptedRow{ValueBinding: binding, EncryptedParts: op}, key)
		assertSecretError(t, err, ErrAccessDenied)
	})
}

// Cross-check test: constructs a fixture byte-for-byte from upstream's
// documented layout in apps/p4/plugins/secrets/secret-encryption.ts and
// apps/p4/plugins/secrets/file-vault.ts (P4SK v1 header + 32-byte key,
// SHA-256 hex keyReference, JSON-encoded AAD tuple, AES-256-GCM 12-byte nonce
// and 16-byte tag) and verifies Decrypt and FileVaultCustodian open it.
func TestUpstreamByteLayoutCrossCheck(t *testing.T) {
	// 1. Build an upstream-format key file manually:
	//    [0x50, 0x34, 0x53, 0x4b, 0x01] ("P4SK\x01") + 32-byte raw AES-256 key
	//    stored at <dirname(dataDir)>/.<basename(dataDir)>.secrets-key-<sha256(vault)>/key
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.Mkdir(dataDir, 0o700); err != nil {
		t.Fatalf("mkdir dataDir: %v", err)
	}
	const vaultID = "thing_upstream_vault_01"
	vaultHash := sha256.Sum256([]byte(vaultID))
	expectedKeyDir := filepath.Join(root, ".data.secrets-key-"+hex.EncodeToString(vaultHash[:]))
	rawKey := []byte{
		0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07,
		0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
		0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17,
		0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
	}
	if err := ProvisionFileVaultKeyWithMaterial(dataDir, vaultID, rawKey); err != nil {
		t.Fatalf("ProvisionFileVaultKeyWithMaterial: %v (cause: %v)", err, lastVaultCauseForTest())
	}
	// Verify the exact on-disk path and byte layout match upstream's P4SK v1 format.
	wantKeyFileBytes := append([]byte{'P', '4', 'S', 'K', 1}, rawKey...)
	diskBytes, err := os.ReadFile(filepath.Join(expectedKeyDir, "key"))
	if err != nil {
		t.Fatalf("read key file at expected upstream path: %v", err)
	}
	if !bytes.Equal(diskBytes, wantKeyFileBytes) {
		t.Fatalf("on-disk key bytes mismatch: got %x, want %x", diskBytes, wantKeyFileBytes)
	}

	// Verify FileVaultCustodian reads the exact key and keyReference.
	custodian := NewFileVaultCustodian(func() string { return dataDir })
	keyRef, loadedKey, err := custodian.ActiveKey(context.Background(), vaultID)
	if err != nil {
		t.Fatalf("ActiveKey: %v (cause: %v)", err, lastVaultCauseForTest())
	}
	defer ZeroBytes(loadedKey)
	wantKeyHash := sha256.Sum256(rawKey)
	wantKeyRef := hex.EncodeToString(wantKeyHash[:])
	if keyRef != wantKeyRef {
		t.Fatalf("keyReference = %q, want %q", keyRef, wantKeyRef)
	}
	if !bytes.Equal(loadedKey, rawKey) {
		t.Fatalf("loaded key mismatch")
	}

	// 2. Build an upstream-format encrypted row manually using raw stdlib
	//    AES-256-GCM and the exact upstream AAD JSON string (including '<', '>', '&'
	//    which JS JSON.stringify does NOT HTML-escape).
	const (
		tokenHash = "deadbeef0123456789abcdef"
		reference = "ref-upstream-1"
		thingID   = "thing<owner>&1"
		revision  = "rev-1"
	)
	wantAAD := `["p4.secrets.v2","deadbeef0123456789abcdef","ref-upstream-1","thing<owner>&1","thing_upstream_vault_01","` + wantKeyRef + `","rev-1"]`
	nonce := []byte{0xa1, 0xa2, 0xa3, 0xa4, 0xa5, 0xa6, 0xa7, 0xa8, 0xa9, 0xaa, 0xab, 0xac}
	plaintext := []byte("sk-ant-upstream-interop-secret-value")

	block, err := aes.NewCipher(rawKey)
	if err != nil {
		t.Fatalf("aes.NewCipher: %v", err)
	}
	gcm, err := cipher.NewGCMWithTagSize(block, 16)
	if err != nil {
		t.Fatalf("cipher.NewGCMWithTagSize: %v", err)
	}
	sealed := gcm.Seal(nil, nonce, plaintext, []byte(wantAAD))
	ct := sealed[:len(sealed)-16]
	tag := sealed[len(sealed)-16:]

	row := EncryptedRow{
		ValueBinding: ValueBinding{
			TokenHash:    tokenHash,
			Reference:    reference,
			Thing:        thingID,
			Vault:        vaultID,
			KeyReference: wantKeyRef,
			Revision:     revision,
		},
		EncryptedParts: EncryptedParts{
			Nonce:      base64.StdEncoding.EncodeToString(nonce),
			Ciphertext: base64.StdEncoding.EncodeToString(ct),
			Tag:        base64.StdEncoding.EncodeToString(tag),
		},
	}

	// Verify AssociatedData matches exact JS JSON.stringify output.
	gotAAD, err := AssociatedData(row.ValueBinding)
	if err != nil {
		t.Fatalf("AssociatedData: %v", err)
	}
	if string(gotAAD) != wantAAD {
		t.Fatalf("AssociatedData = %s, want %s", gotAAD, wantAAD)
	}

	// Verify Decrypt opens the manually constructed upstream fixture.
	gotPlain, err := Decrypt(row, loadedKey)
	if err != nil {
		t.Fatalf("Decrypt upstream fixture: %v", err)
	}
	defer ZeroBytes(gotPlain)
	if !bytes.Equal(gotPlain, plaintext) {
		t.Fatalf("Decrypt = %q, want %q", gotPlain, plaintext)
	}
}

// Ports apps/p4/plugins/secrets/test/file-vault.test.ts.
func TestFileVaultCustodian(t *testing.T) {
	ctx := context.Background()
	const vault ThingID = "test-vault"

	setup := func(t *testing.T) (root, dataDir, path string, custodian *FileVaultCustodian) {
		t.Helper()
		root = t.TempDir()
		dataDir = filepath.Join(root, "data")
		if err := os.Mkdir(dataDir, 0o700); err != nil {
			t.Fatalf("mkdir dataDir: %v", err)
		}
		path = FileVaultKeyPath(dataDir, vault)
		custodian = NewFileVaultCustodian(func() string { return dataDir })
		return root, dataDir, path, custodian
	}

	t.Run("provisions one private key and returns fresh buffers for its exact reference", func(t *testing.T) {
		_, dataDir, path, custodian := setup(t)

		// Reading never provisions a missing key.
		_, _, err := custodian.ActiveKey(ctx, vault)
		assertSecretError(t, err, ErrKeyMissing)
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("expected key path absent, got err=%v", err)
		}

		// Provisioning publishes the vault's first and only key.
		if err := ProvisionFileVaultKey(dataDir, vault); err != nil {
			t.Fatalf("ProvisionFileVaultKey: %v (cause: %v)", err, lastVaultCauseForTest())
		}
		dirInfo, err := os.Lstat(filepath.Dir(path))
		if err != nil {
			t.Fatalf("lstat key dir: %v", err)
		}
		if runtime.GOOS != "windows" {
			if mode := dirInfo.Mode().Perm(); mode != 0o700 {
				t.Fatalf("key dir mode = %o, want 0700", mode)
			}
		}
		fileInfo, err := os.Lstat(path)
		if err != nil {
			t.Fatalf("lstat key file: %v", err)
		}
		if runtime.GOOS != "windows" {
			if mode := fileInfo.Mode().Perm(); mode != 0o600 {
				t.Fatalf("key file mode = %o, want 0600", mode)
			}
		}
		if fileInfo.Size() != int64(5+SecretKeyBytes) {
			t.Fatalf("key file size = %d, want %d", fileInfo.Size(), 5+SecretKeyBytes)
		}

		ref1, key1, err := custodian.ActiveKey(ctx, vault)
		if err != nil {
			t.Fatalf("ActiveKey 1: %v", err)
		}
		expected := append([]byte(nil), key1...)
		defer ZeroBytes(expected)

		if len(key1) != SecretKeyBytes {
			t.Fatalf("key length = %d, want %d", len(key1), SecretKeyBytes)
		}
		if !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(ref1) {
			t.Fatalf("unexpected keyReference format: %q", ref1)
		}
		// Zeroing caller buffer must not alter subsequent reads.
		ZeroBytes(key1)

		ref2, key2, err := custodian.ActiveKey(ctx, vault)
		if err != nil {
			t.Fatalf("ActiveKey 2: %v", err)
		}
		defer ZeroBytes(key2)
		if ref2 != ref1 {
			t.Fatalf("active key reference changed: %q vs %q", ref2, ref1)
		}
		if !bytes.Equal(key2, expected) {
			t.Fatalf("active key changed")
		}
		if &key2[0] == &key1[0] {
			t.Fatalf("custodian reused a key buffer")
		}

		retained, err := custodian.KeyByReference(ctx, vault, ref1)
		if err != nil {
			t.Fatalf("KeyByReference: %v", err)
		}
		defer ZeroBytes(retained)
		if !bytes.Equal(retained, expected) {
			t.Fatalf("retained key changed")
		}
		_, err = custodian.KeyByReference(ctx, vault, "another-key")
		assertSecretError(t, err, ErrKeyMissing)

		// Retrying provisioning preserves the established key.
		if err := ProvisionFileVaultKey(dataDir, vault); err != nil {
			t.Fatalf("ProvisionFileVaultKey (repeat): %v (cause: %v)", err, lastVaultCauseForTest())
		}
		ref3, key3, err := custodian.ActiveKey(ctx, vault)
		if err != nil {
			t.Fatalf("ActiveKey 3: %v (cause: %v)", err, lastVaultCauseForTest())
		}
		defer ZeroBytes(key3)
		if ref3 != ref1 || !bytes.Equal(key3, expected) {
			t.Fatalf("re-provisioning replaced key")
		}
	})

	t.Run("refuses missing, exposed, malformed and substituted key paths", func(t *testing.T) {
		_, dataDir, path, custodian := setup(t)
		if err := ProvisionFileVaultKey(dataDir, vault); err != nil {
			t.Fatalf("ProvisionFileVaultKey: %v (cause: %v)", err, lastVaultCauseForTest())
		}
		dir := filepath.Dir(path)
		savedKey := path + ".saved"

		if runtime.GOOS != "windows" {
			// Exposed key file mode.
			if err := os.Chmod(path, 0o644); err != nil {
				t.Fatalf("chmod 0644: %v", err)
			}
			_, _, err := custodian.ActiveKey(ctx, vault)
			assertSecretError(t, err, ErrAccessDenied)
			if err := os.Chmod(path, 0o600); err != nil {
				t.Fatalf("chmod 0600: %v", err)
			}
		}

		// Missing key file.
		if err := os.Rename(path, savedKey); err != nil {
			t.Fatalf("rename key: %v", err)
		}
		_, _, err := custodian.ActiveKey(ctx, vault)
		assertSecretError(t, err, ErrKeyMissing)

		// Symlinked key file (skip on Windows if unprivileged symlink creation fails).
		if symErr := os.Symlink(savedKey, path); symErr == nil {
			_, _, err = custodian.ActiveKey(ctx, vault)
			assertSecretError(t, err, ErrAccessDenied)
			if err := os.Remove(path); err != nil {
				t.Fatalf("remove symlink: %v", err)
			}
		} else if runtime.GOOS != "windows" {
			t.Fatalf("symlink key: %v", symErr)
		}

		// Truncated key file.
		raw, err := os.ReadFile(savedKey)
		if err != nil {
			t.Fatalf("read saved key: %v", err)
		}
		defer ZeroBytes(raw)
		if err := os.WriteFile(path, raw[:len(raw)-1], 0o600); err != nil {
			t.Fatalf("write truncated key: %v", err)
		}
		_, _, err = custodian.ActiveKey(ctx, vault)
		assertSecretError(t, err, ErrAccessDenied)

		// Bad header byte.
		corrupt := append([]byte(nil), raw...)
		defer ZeroBytes(corrupt)
		corrupt[0] ^= 1
		if err := os.WriteFile(path, corrupt, 0o600); err != nil {
			t.Fatalf("write corrupt key: %v", err)
		}
		_, _, err = custodian.ActiveKey(ctx, vault)
		assertSecretError(t, err, ErrAccessDenied)

		// Restore key file.
		if err := os.Remove(path); err != nil {
			t.Fatalf("remove corrupt: %v", err)
		}
		if err := os.Rename(savedKey, path); err != nil {
			t.Fatalf("restore key: %v", err)
		}

		if runtime.GOOS != "windows" {
			// Exposed directory mode.
			if err := os.Chmod(dir, 0o755); err != nil {
				t.Fatalf("chmod dir 0755: %v", err)
			}
			_, _, err = custodian.ActiveKey(ctx, vault)
			assertSecretError(t, err, ErrAccessDenied)
			if err := os.Chmod(dir, 0o700); err != nil {
				t.Fatalf("chmod dir 0700: %v", err)
			}
		}

		// Symlinked directory (skip on Windows if unprivileged symlink creation fails).
		savedDir := dir + ".saved"
		if err := os.Rename(dir, savedDir); err != nil {
			t.Fatalf("rename dir: %v", err)
		}
		if symErr := os.Symlink(savedDir, dir); symErr == nil {
			_, _, err = custodian.ActiveKey(ctx, vault)
			assertSecretError(t, err, ErrAccessDenied)
			if err := os.Remove(dir); err != nil {
				t.Fatalf("remove dir symlink: %v", err)
			}
		} else if runtime.GOOS != "windows" {
			_ = os.Rename(savedDir, dir)
			t.Fatalf("symlink dir: %v", symErr)
		}
		if err := os.Rename(savedDir, dir); err != nil {
			t.Fatalf("restore dir: %v", err)
		}

		// Recovered cleanly.
		_, k, err := custodian.ActiveKey(ctx, vault)
		if err != nil {
			t.Fatalf("recovered ActiveKey: %v (cause: %v)", err, lastVaultCauseForTest())
		}
		ZeroBytes(k)
	})

	t.Run("sanitizes provisioning failures without exposing filesystem diagnostics", func(t *testing.T) {
		root, _, _, _ := setup(t)
		unavailable := filepath.Join(root, "missing-parent", "data")
		err := ProvisionFileVaultKey(unavailable, vault)
		assertSecretError(t, err, ErrVaultFailed)
		pe := err.(*data.PluginError)
		encoded, _ := json.Marshal(map[string]any{"message": pe.Message, "details": pe.Details})
		if strings.Contains(string(encoded), unavailable) {
			t.Fatalf("provisioning error leaked private path: %s", encoded)
		}
	})
}

var _ = surfaces.MessageData{}
