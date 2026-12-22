package ssh

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"strings"
)

// ManagedKey is an ed25519 key pair generated in memory: privateKey in unencrypted
// OpenSSH format (`openssh-key-v1`) and publicKey as an `authorized_keys` line.
// Upstream: apps/p4/plugins/ssh/managed-key.ts (`ManagedKey`).
type ManagedKey struct {
	PrivateKey []byte
	PublicKey  string
}

// MakeManagedKey generates a new ed25519 key pair in memory with comment.
// Nothing touches disk; callers should zero PrivateKey after storing it in the vault.
// Upstream: apps/p4/plugins/ssh/managed-key.ts:10-44 (`makeManagedKey`).
func MakeManagedKey(comment string) (ManagedKey, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return ManagedKey{}, fmt.Errorf("ssh: generate managed ed25519 key: %w", err)
	}
	seed := priv.Seed()
	defer zeroBytes(seed)
	defer zeroBytes(priv)

	keyType := []byte("ssh-ed25519")
	publicBlob := concatBytes(sshWireString(keyType), sshWireString(pub))

	// OpenSSH ed25519 secret is 64 bytes: 32-byte seed || 32-byte public key.
	secret := make([]byte, 0, len(seed)+len(pub))
	secret = append(secret, seed...)
	secret = append(secret, pub...)
	defer zeroBytes(secret)

	var check [4]byte
	if _, err := rand.Read(check[:]); err != nil {
		return ManagedKey{}, fmt.Errorf("ssh: generate key check bytes: %w", err)
	}

	unpadded := concatBytes(
		check[:],
		check[:],
		sshWireString(keyType),
		sshWireString(pub),
		sshWireString(secret),
		sshWireString([]byte(comment)),
	)
	defer zeroBytes(unpadded)

	// Pad private section with 1, 2, 3, ... to block size 8 (for cipher "none").
	padLen := (8 - (len(unpadded) % 8)) % 8
	padded := make([]byte, len(unpadded)+padLen)
	copy(padded, unpadded)
	for i := 0; i < padLen; i++ {
		padded[len(unpadded)+i] = byte(i + 1)
	}
	defer zeroBytes(padded)

	body := concatBytes(
		[]byte("openssh-key-v1\x00"),
		sshWireString([]byte("none")),
		sshWireString([]byte("none")),
		sshWireString(nil),
		sshUint32(1),
		sshWireString(publicBlob),
		sshWireString(padded),
	)
	defer zeroBytes(body)

	encoded := base64.StdEncoding.EncodeToString(body)
	var pem strings.Builder
	pem.WriteString("-----BEGIN " + "OPENSSH PRIVATE KEY-----\n")
	for i := 0; i < len(encoded); i += 70 {
		end := i + 70
		if end > len(encoded) {
			end = len(encoded)
		}
		pem.WriteString(encoded[i:end])
		pem.WriteByte('\n')
	}
	pem.WriteString("-----END " + "OPENSSH PRIVATE KEY-----\n")

	pubLine := "ssh-ed25519 " + base64.StdEncoding.EncodeToString(publicBlob)
	if comment != "" {
		pubLine += " " + comment
	}
	return ManagedKey{
		PrivateKey: []byte(pem.String()),
		PublicKey:  pubLine,
	}, nil
}

func sshUint32(v uint32) []byte {
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, v)
	return b
}

func sshWireString(b []byte) []byte {
	out := make([]byte, 4+len(b))
	binary.BigEndian.PutUint32(out[:4], uint32(len(b)))
	copy(out[4:], b)
	return out
}

func concatBytes(parts ...[]byte) []byte {
	total := 0
	for _, p := range parts {
		total += len(p)
	}
	out := make([]byte, 0, total)
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
