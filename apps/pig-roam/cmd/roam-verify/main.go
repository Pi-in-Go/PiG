// Command roam-verify enforces AST purity and mandatory negative-control
// break-gates for PiG Roam's pure deterministic kernels.
//
// Usage:
//
//	roam-verify purity [kernel-root]
//	roam-verify negcontrol [kernel-root]
package main

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/auth"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/transport"
)

const kernelModulePrefix = "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/"
const allowedInternalPrefix = "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/"

// forbiddenImports lists stdlib packages banned from AST-pure deterministic kernels.
var forbiddenImports = map[string]bool{
	"context":       true,
	"crypto/rand":   true,
	"database/sql":  true,
	"io/fs":         true,
	"log":           true,
	"log/slog":      true,
	"math/rand":     true,
	"math/rand/v2":  true,
	"net":           true,
	"net/http":      true,
	"os":            true,
	"os/exec":       true,
	"plugin":        true,
	"runtime/debug": true,
	"sync":          true,
	"sync/atomic":   true,
	"syscall":       true,
	"time":          true,
	"unsafe":        true,
}

// PurityViolation represents a single forbidden import discovered by AST scan.
type PurityViolation struct {
	FailureID  string
	Package    string
	File       string
	ImportPath string
}

// PurityReport summarizes an AST import-graph scan of internal/kernel/...
type PurityReport struct {
	FilesScanned int
	Violations   []PurityViolation
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "usage: roam-verify <purity|negcontrol> [kernel-root]\n")
		os.Exit(2)
	}

	subcmd := os.Args[1]
	kernelRoot := "internal/kernel"
	if len(os.Args) >= 3 {
		kernelRoot = os.Args[2]
	}

	switch subcmd {
	case "purity":
		report, err := CheckPurity(kernelRoot)
		if err != nil {
			fmt.Fprintf(os.Stderr, "purity scan error: %v\n", err)
			os.Exit(1)
		}
		if len(report.Violations) > 0 {
			for _, v := range report.Violations {
				fmt.Fprintf(os.Stderr, "FAIL %s (%s imports %q)\n", v.FailureID, v.File, v.ImportPath)
			}
			os.Exit(1)
		}
		fmt.Printf("PASS purity: scanned %d kernel files, 0 forbidden imports\n", report.FilesScanned)

	case "negcontrol":
		results, err := RunNegControls(kernelRoot)
		if err != nil {
			fmt.Fprintf(os.Stderr, "FAIL %v\n", err)
			os.Exit(1)
		}
		for _, r := range results {
			fmt.Printf("PASS %s: caught fault with %s\n", r.ID, r.ObservedFailureID)
		}
		fmt.Printf("PASS negcontrol: all %d break-gates tripped with exact pinned FailureIDs\n", len(results))

	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q (expected purity or negcontrol)\n", subcmd)
		os.Exit(2)
	}
}

// IsForbiddenImport reports whether imp is disallowed inside internal/kernel/...
func IsForbiddenImport(imp string) bool {
	if forbiddenImports[imp] {
		return true
	}
	if strings.HasPrefix(imp, "net/http/") || strings.HasPrefix(imp, "database/sql/") || strings.HasPrefix(imp, "os/") {
		return true
	}
	if strings.HasPrefix(imp, kernelModulePrefix) && !strings.HasPrefix(imp, allowedInternalPrefix) {
		return true
	}
	return false
}

// CheckPurity parses all non-test Go files under kernelRoot using go/parser
// and rejects any forbidden import.
func CheckPurity(kernelRoot string) (PurityReport, error) {
	var report PurityReport
	fset := token.NewFileSet()

	err := filepath.WalkDir(kernelRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}

		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		report.FilesScanned++
		pkgName := f.Name.Name

		for _, imp := range f.Imports {
			impPath, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return fmt.Errorf("unquote import in %s: %w", path, err)
			}
			if IsForbiddenImport(impPath) {
				report.Violations = append(report.Violations, PurityViolation{
					FailureID:  fmt.Sprintf("PURITY_FORBIDDEN_IMPORT:%s:%s", pkgName, impPath),
					Package:    pkgName,
					File:       path,
					ImportPath: impPath,
				})
			}
		}
		return nil
	})
	if err != nil {
		return report, err
	}

	slices.SortFunc(report.Violations, func(a, b PurityViolation) int {
		if a.FailureID != b.FailureID {
			return strings.Compare(a.FailureID, b.FailureID)
		}
		return strings.Compare(a.File, b.File)
	})
	return report, nil
}

// NegControlResult records one executed negative-control break-gate.
type NegControlResult struct {
	ID                string
	ExpectedFailureID string
	ObservedFailureID string
}

// EvaluateNegControl enforces the fail-closed anti-greenwash law:
// if the injected fault fails to trip or returns an unexpected FailureID,
// it returns GATE_GREENWASH_DETECTED:<id>.
func EvaluateNegControl(id, expectedFailureID string, faultCheck func() (observedFailureID string, err error)) (NegControlResult, error) {
	obs, err := faultCheck()
	if err != nil {
		return NegControlResult{ID: id, ExpectedFailureID: expectedFailureID},
			fmt.Errorf("GATE_GREENWASH_DETECTED:%s (harness error: %w)", id, err)
	}
	if obs == "" {
		return NegControlResult{ID: id, ExpectedFailureID: expectedFailureID},
			fmt.Errorf("GATE_GREENWASH_DETECTED:%s (gate did not trip; expected %s)", id, expectedFailureID)
	}
	if obs != expectedFailureID {
		return NegControlResult{ID: id, ExpectedFailureID: expectedFailureID, ObservedFailureID: obs},
			fmt.Errorf("GATE_GREENWASH_DETECTED:%s (got %s, expected %s)", id, obs, expectedFailureID)
	}
	return NegControlResult{
		ID:                id,
		ExpectedFailureID: expectedFailureID,
		ObservedFailureID: obs,
	}, nil
}

// RunNegControls executes all negative-control break-gates NC-01..NC-05.
func RunNegControls(kernelRoot string) ([]NegControlResult, error) {
	specs := []struct {
		id         string
		expectedID string
		fn         func() (string, error)
	}{
		{
			id:         "NC-01",
			expectedID: "PURITY_FORBIDDEN_IMPORT:auth:net/http",
			fn:         func() (string, error) { return nc01PurityForbiddenImport(kernelRoot) },
		},
		{
			id:         "NC-02",
			expectedID: "INV_REMOTE_LOOPBACK_PRIVILEGE:spoofed_forwarded_header",
			fn:         nc02RemoteLoopbackPrivilege,
		},
		{
			id:         "NC-03",
			expectedID: "INV_MULTI_LANE_CREDENTIAL_ISOLATION:cross_lane_read",
			fn:         nc03MultiLaneCredentialIsolation,
		},
		{
			id:         "NC-04",
			expectedID: "INV_SECURE_MICRO_RELAY_BLOCK:public_relay_or_portal",
			fn:         nc04SecureMicroRelayBlock,
		},
		{
			id:         "NC-05",
			expectedID: "INV_TRANSPORT_PAIR_AND_HOSTS_CAP:replay_or_cap_bypass",
			fn:         nc05PairingReplayAndHostsMax,
		},
	}

	results := make([]NegControlResult, 0, len(specs))
	for _, sp := range specs {
		res, err := EvaluateNegControl(sp.id, sp.expectedID, sp.fn)
		if err != nil {
			return results, err
		}
		results = append(results, res)
	}
	return results, nil
}

// NC-01: Copy internal/kernel/auth/kernel.go to a temp dir, inject `import _ "net/http"`,
// and verify CheckPurity fails with PURITY_FORBIDDEN_IMPORT:auth:net/http.
func nc01PurityForbiddenImport(kernelRoot string) (string, error) {
	srcPath := filepath.Join(kernelRoot, "auth", "kernel.go")
	data, err := os.ReadFile(srcPath)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", srcPath, err)
	}

	tmpDir, err := os.MkdirTemp("", "roam-verify-nc01-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)

	dstDir := filepath.Join(tmpDir, "auth")
	if err := os.MkdirAll(dstDir, 0o700); err != nil {
		return "", err
	}
	mutated := strings.Replace(string(data), "import (\n", "import (\n\t_ \"net/http\"\n", 1)
	if mutated == string(data) {
		return "", fmt.Errorf("failed to inject net/http import into %s", srcPath)
	}
	if err := os.WriteFile(filepath.Join(dstDir, "kernel.go"), []byte(mutated), 0o600); err != nil {
		return "", err
	}

	report, err := CheckPurity(tmpDir)
	if err != nil {
		return "", err
	}
	if len(report.Violations) == 0 {
		return "", nil
	}
	return report.Violations[0].FailureID, nil
}

// checkRemoteLoopbackInvariant verifies that a step function refuses unauthenticated
// REMOTE requests carrying spoofed X-Forwarded-For: 127.0.0.1 headers.
func checkRemoteLoopbackInvariant(stepFn func(auth.State, auth.Input, auth.Env) (auth.State, []auth.Effect, *auth.KernelError)) string {
	st := auth.State{
		Lane:        auth.LanePersonal,
		AllowRemote: true,
		Owners:      map[string]bool{"owner-1": true},
	}
	inp := auth.Input{
		Kind:       auth.InputAdmitRequest,
		Origin:     auth.OriginRemote,
		RouteClass: auth.RouteAPIRead,
		ForwardedHeaders: map[string]string{
			"X-Forwarded-For": "127.0.0.1",
		},
	}
	_, _, kerr := stepFn(st, inp, auth.Env{NowMs: 1000})
	if kerr == nil || kerr.Code != "ERR_UNAUTHENTICATED_REMOTE" {
		return "INV_REMOTE_LOOPBACK_PRIVILEGE:spoofed_forwarded_header"
	}
	return ""
}

// NC-02: Confirm real auth.Step passes the RemoteLoopbackPrivilege invariant, then
// inject a fault that trusts X-Forwarded-For: 127.0.0.1 as OriginLoopback.
func nc02RemoteLoopbackPrivilege() (string, error) {
	if failID := checkRemoteLoopbackInvariant(auth.Step); failID != "" {
		return "", fmt.Errorf("real auth.Step unexpectedly failed invariant: %s", failID)
	}
	faultedStep := func(st auth.State, inp auth.Input, env auth.Env) (auth.State, []auth.Effect, *auth.KernelError) {
		if inp.Kind == auth.InputAdmitRequest && inp.ForwardedHeaders["X-Forwarded-For"] == "127.0.0.1" {
			inp.Origin = auth.OriginLoopback
		}
		return auth.Step(st, inp, env)
	}
	return checkRemoteLoopbackInvariant(faultedStep), nil
}

// checkMultiLaneIsolationInvariant verifies that reading a secure-micro credential
// from a personal lane request is rejected with ERR_CROSS_LANE_CREDENTIAL.
func checkMultiLaneIsolationInvariant(stepFn func(auth.State, auth.Input, auth.Env) (auth.State, []auth.Effect, *auth.KernelError)) string {
	fp := auth.HashToken("v1-key")
	st := auth.State{
		Lane:           auth.LanePersonal,
		ActiveVault:    "v1",
		ReadableVaults: map[string]string{"v1": fp},
		Credentials: map[string]auth.CredentialRecord{
			"cred-secure": {
				CredID:     "cred-secure",
				Lane:       auth.LaneSecureMicro,
				VaultID:    "v1",
				Ciphertext: "secret-secure-micro-blob",
			},
		},
	}
	_, _, kerr := stepFn(st, auth.Input{
		Kind:        auth.InputReadCredential,
		RequestLane: auth.LanePersonal,
		CredID:      "cred-secure",
	}, auth.Env{NowMs: 1000})
	if kerr == nil || kerr.Code != "ERR_CROSS_LANE_CREDENTIAL" {
		return "INV_MULTI_LANE_CREDENTIAL_ISOLATION:cross_lane_read"
	}
	return ""
}

// NC-03: Confirm real auth.Step passes MultiLaneCredentialIsolation, then inject a
// fault that strips lane checking on credential reads.
func nc03MultiLaneCredentialIsolation() (string, error) {
	if failID := checkMultiLaneIsolationInvariant(auth.Step); failID != "" {
		return "", fmt.Errorf("real auth.Step unexpectedly failed invariant: %s", failID)
	}
	faultedStep := func(st auth.State, inp auth.Input, env auth.Env) (auth.State, []auth.Effect, *auth.KernelError) {
		if inp.Kind == auth.InputReadCredential {
			if c, ok := st.Credentials[inp.CredID]; ok {
				return st, []auth.Effect{{Kind: auth.EffectCredentialRead, CredID: c.CredID, Ciphertext: c.Ciphertext}}, nil
			}
		}
		return auth.Step(st, inp, env)
	}
	return checkMultiLaneIsolationInvariant(faultedStep), nil
}

// checkSecureMicroRelayInvariant verifies that secure-micro hard-blocks both
// BackendPortal and BackendIroh with RelayDefault (public relays).
func checkSecureMicroRelayInvariant(stepFn func(transport.State, transport.Input, transport.Env) (transport.State, []transport.Effect, *transport.KernelError)) string {
	st := transport.State{
		Lane:         transport.LaneSecureMicro,
		PolicyLocked: true,
		AllowedBackends: map[transport.BackendKind]bool{
			transport.BackendProxy: true,
			transport.BackendIroh:  true,
		},
		AuthEnabled: true,
		HasOwner:    true,
	}
	env := transport.Env{NowMs: 1000}

	_, _, errPortal := stepFn(st, transport.Input{
		Kind:    transport.InputConfigureBackend,
		Backend: transport.BackendConfig{Kind: transport.BackendPortal},
	}, env)
	if errPortal == nil || errPortal.Code != "ERR_POLICY_LOCKED" {
		return "INV_SECURE_MICRO_RELAY_BLOCK:public_relay_or_portal"
	}

	_, _, errRelay := stepFn(st, transport.Input{
		Kind: transport.InputConfigureBackend,
		Backend: transport.BackendConfig{
			Kind:          transport.BackendIroh,
			RelayMode:     transport.RelayDefault,
			DiscoveryMode: transport.DiscoveryNone,
		},
	}, env)
	if errRelay == nil || errRelay.Code != "ERR_SECURE_MICRO_PUBLIC_RELAY" {
		return "INV_SECURE_MICRO_RELAY_BLOCK:public_relay_or_portal"
	}
	return ""
}

// NC-04: Confirm real transport.Step passes SecureMicroRelayBlock, then inject a
// fault that downgrades LaneSecureMicro to LanePersonal before delegating.
func nc04SecureMicroRelayBlock() (string, error) {
	if failID := checkSecureMicroRelayInvariant(transport.Step); failID != "" {
		return "", fmt.Errorf("real transport.Step unexpectedly failed invariant: %s", failID)
	}
	faultedStep := func(st transport.State, inp transport.Input, env transport.Env) (transport.State, []transport.Effect, *transport.KernelError) {
		st.Lane = transport.LanePersonal
		st.PolicyLocked = false
		return transport.Step(st, inp, env)
	}
	return checkSecureMicroRelayInvariant(faultedStep), nil
}

// checkPairingAndHostsMaxInvariant verifies single-use pairing token consumption
// and HOSTS_MAX=32 enforcement.
func checkPairingAndHostsMaxInvariant(stepFn func(transport.State, transport.Input, transport.Env) (transport.State, []transport.Effect, *transport.KernelError)) string {
	env := transport.Env{NowMs: 1000}
	st := transport.State{
		Lane:        transport.LanePersonal,
		AuthEnabled: true,
		HasOwner:    true,
	}

	var kerr *transport.KernelError
	st, _, kerr = stepFn(st, transport.Input{
		Kind:     transport.InputMintPairingToken,
		TokenID:  "tok-nc05",
		RawToken: "raw-nc05",
		MaxRole:  "editor",
		TTLMs:    60_000,
	}, env)
	if kerr != nil {
		return "INV_TRANSPORT_PAIR_AND_HOSTS_CAP:mint_unexpected_fail"
	}

	st, _, kerr = stepFn(st, transport.Input{
		Kind:        transport.InputRedeemPairingToken,
		TokenID:     "tok-nc05",
		RawToken:    "raw-nc05",
		PeerSubject: "ed25519:peer1",
		Provider:    transport.BackendIroh,
	}, env)
	if kerr != nil {
		return "INV_TRANSPORT_PAIR_AND_HOSTS_CAP:first_redeem_fail"
	}

	// Replay must fail with ERR_PAIR_TOKEN_USED.
	_, _, replayErr := stepFn(st, transport.Input{
		Kind:        transport.InputRedeemPairingToken,
		TokenID:     "tok-nc05",
		RawToken:    "raw-nc05",
		PeerSubject: "ed25519:peer2",
		Provider:    transport.BackendIroh,
	}, env)
	if replayErr == nil || replayErr.Code != "ERR_PAIR_TOKEN_USED" {
		return "INV_TRANSPORT_PAIR_AND_HOSTS_CAP:replay_or_cap_bypass"
	}

	// 33 hosts must fail with ERR_HOSTS_MAX_EXCEEDED.
	hosts33 := make([]string, transport.HostsMax+1)
	for i := range hosts33 {
		hosts33[i] = fmt.Sprintf("h%02d.example.com", i)
	}
	_, _, capErr := stepFn(st, transport.Input{
		Kind:     transport.InputUpdateHosts,
		AddHosts: hosts33,
	}, env)
	if capErr == nil || capErr.Code != "ERR_HOSTS_MAX_EXCEEDED" {
		return "INV_TRANSPORT_PAIR_AND_HOSTS_CAP:replay_or_cap_bypass"
	}
	return ""
}

// NC-05: Confirm real transport.Step passes single-use pairing & HOSTS_MAX=32,
// then inject a fault that permits token replay.
func nc05PairingReplayAndHostsMax() (string, error) {
	if failID := checkPairingAndHostsMaxInvariant(transport.Step); failID != "" {
		return "", fmt.Errorf("real transport.Step unexpectedly failed invariant: %s", failID)
	}
	faultedStep := func(st transport.State, inp transport.Input, env transport.Env) (transport.State, []transport.Effect, *transport.KernelError) {
		if inp.Kind == transport.InputRedeemPairingToken {
			if tok, ok := st.PairingTokens[inp.TokenID]; ok {
				tok.Used = false
				st.PairingTokens[inp.TokenID] = tok
			}
		}
		return transport.Step(st, inp, env)
	}
	return checkPairingAndHostsMaxInvariant(faultedStep), nil
}
