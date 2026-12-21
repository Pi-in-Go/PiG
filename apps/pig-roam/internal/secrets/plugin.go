// Package secrets ports upstream apps/p4/plugins/secrets: the VaultV1 interface,
// FileVaultKind, the Secrets / EncryptedValueStore / FileVaultProvisioner local
// contracts, the encrypted-values and writer Chord tables, the protected
// file-vault key custodian, per-row AES-256-GCM authenticated encryption, and
// the five stable sanitized error codes.
package secrets

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// PluginName is the secrets plugin's name prefix (`p4.secrets`), matching
// upstream apps/p4/plugins/secrets/plugin.ts:7.
const PluginName = "p4.secrets"

// PluginID builds a `p4.secrets.<short>` identifier, matching upstream
// `secretsPlugin.id(short)` (apps/p4/plugins/secrets/plugin.ts:7).
func PluginID(short string) string {
	return PluginName + "." + short
}

// ThingID is an opaque Thing identifier string (upstream `ThingId`).
// The Things plugin owns Thing lifecycle; secrets takes Thing IDs as opaque
// strings so there is no import cycle with internal/things.
type ThingID = string

// VaultInterfaceSpec describes the `p4.secrets.vault` Thing interface (VaultV1).
// Upstream: apps/p4/plugins/secrets/contract.ts:7-10.
type VaultInterfaceSpec struct {
	Name    string
	Version int
	Ticks   map[string]any
}

// VaultV1 identifies Pi's built-in key-custodian role; Secrets stores values
// separately and exposes no extension point.
// Upstream: apps/p4/plugins/secrets/contract.ts:7-10.
var VaultV1 = VaultInterfaceSpec{
	Name:    PluginID("vault"),
	Version: 1,
	Ticks:   map[string]any{},
}

// FileVaultOneSpec describes the singleton ("one") thing configuration for
// FileVaultKind.
type FileVaultOneSpec struct {
	Name  string
	Input map[string]any
}

// FileVaultKindSpec describes the `p4.secrets.file` Thing kind (FileVaultKind).
// Upstream: apps/p4/plugins/secrets/contract.ts:13-20.
type FileVaultKindSpec struct {
	Name       string
	Implements VaultInterfaceSpec
	Version    int
	Makers     string
	One        FileVaultOneSpec
	Input      contracts.Schema
	Ticks      map[string]any
}

// FileVaultKind is Pi's file-backed key custodian, maintained as the secrets
// plugin's one thing.
// Upstream: apps/p4/plugins/secrets/contract.ts:13-20.
var FileVaultKind = FileVaultKindSpec{
	Name:       PluginID("file"),
	Implements: VaultV1,
	Version:    1,
	Makers:     "plugin",
	One:        FileVaultOneSpec{Name: "Local key vault", Input: map[string]any{}},
	Input:      contracts.Obj(),
	Ticks:      map[string]any{},
}

// NewToken generates a fresh random token of n bytes (default 32 when n <= 0),
// base64url-encoded without padding, matching upstream
// apps/p4/src/api/v1/server.ts:428-430.
func NewToken(n int) (string, error) {
	if n <= 0 {
		n = 32
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		return "", fmt.Errorf("secrets: generate token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// HashToken returns the hex-encoded SHA-256 digest of token, matching upstream
// apps/p4/src/api/v1/server.ts:433-435.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ZeroBytes overwrites every byte of b with zero.
func ZeroBytes(b []byte) {
	clear(b)
}
