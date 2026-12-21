package ssh

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFingerprintMatchesSSHKeygen(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen not available")
	}
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "key")

	cmd := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "a comment", "-f", keyPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen failed: %v: %s", err, out)
	}

	listedOut, err := exec.Command("ssh-keygen", "-lf", keyPath+".pub").Output()
	if err != nil {
		t.Fatalf("ssh-keygen -lf failed: %v", err)
	}
	fields := strings.Fields(string(listedOut))
	if len(fields) < 2 {
		t.Fatalf("unexpected ssh-keygen -lf output: %q", string(listedOut))
	}
	wantFP := fields[1]

	pubRaw, err := os.ReadFile(keyPath + ".pub")
	if err != nil {
		t.Fatalf("read pub key: %v", err)
	}
	got := FingerprintOf(strings.TrimSpace(string(pubRaw)))
	if got.Type != "ssh-ed25519" || got.Fingerprint != wantFP {
		t.Fatalf("FingerprintOf = %+v, want type=ssh-ed25519 fingerprint=%s", got, wantFP)
	}
}

func TestMakeManagedKey(t *testing.T) {
	k1, err := MakeManagedKey("p4-ssh-test")
	if err != nil {
		t.Fatalf("MakeManagedKey failed: %v", err)
	}
	if !strings.HasPrefix(k1.PublicKey, "ssh-ed25519 ") || !strings.HasSuffix(k1.PublicKey, " p4-ssh-test") {
		t.Fatalf("unexpected public key format: %q", k1.PublicKey)
	}
	if !strings.Contains(string(k1.PrivateKey), "-----BEGIN OPENSSH PRIVATE KEY-----") {
		t.Fatalf("private key missing PEM header")
	}

	k2, err := MakeManagedKey("p4-ssh-test")
	if err != nil {
		t.Fatalf("second MakeManagedKey failed: %v", err)
	}
	if k1.PublicKey == k2.PublicKey {
		t.Fatalf("expected unique key pair on each MakeManagedKey call")
	}

	if _, err := exec.LookPath("ssh-keygen"); err == nil {
		dir := t.TempDir()
		file := filepath.Join(dir, "key")
		if err := os.WriteFile(file, k1.PrivateKey, 0o600); err != nil {
			t.Fatalf("write private key: %v", err)
		}
		out, err := exec.Command("ssh-keygen", "-y", "-f", file).CombinedOutput()
		if err != nil {
			t.Fatalf("ssh-keygen -y failed on generated key: %v: %s", err, out)
		}
		derived := strings.TrimSpace(string(out))
		// OpenSSH -y prints `<type> <blob>` (sometimes with comment, depending on version).
		wantBlob := publicKeyBlob(k1.PublicKey)
		if publicKeyBlob(derived) != wantBlob {
			t.Fatalf("ssh-keygen -y blob = %q, want %q (full derived=%q, full pub=%q)", publicKeyBlob(derived), wantBlob, derived, k1.PublicKey)
		}
	}
}
