package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckPurityOnRealKernels(t *testing.T) {
	kernelRoot := filepath.Join("..", "..", "internal", "kernel")
	report, err := CheckPurity(kernelRoot)
	if err != nil {
		t.Fatalf("CheckPurity failed: %v", err)
	}
	if report.FilesScanned < 3 {
		t.Fatalf("expected at least 3 kernel files scanned, got %d", report.FilesScanned)
	}
	if len(report.Violations) != 0 {
		t.Fatalf("expected 0 purity violations, got %+v", report.Violations)
	}
}

func TestCheckPurityRejectsForbiddenImports(t *testing.T) {
	tmp := t.TempDir()
	pkgDir := filepath.Join(tmp, "badkernel")
	if err := os.MkdirAll(pkgDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	src := `package badkernel

import (
	_ "database/sql"
	_ "os"
	_ "time"
)
`
	if err := os.WriteFile(filepath.Join(pkgDir, "kernel.go"), []byte(src), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	report, err := CheckPurity(tmp)
	if err != nil {
		t.Fatalf("CheckPurity failed: %v", err)
	}
	if len(report.Violations) != 3 {
		t.Fatalf("expected 3 violations, got %+v", report.Violations)
	}
	want := []string{
		"PURITY_FORBIDDEN_IMPORT:badkernel:database/sql",
		"PURITY_FORBIDDEN_IMPORT:badkernel:os",
		"PURITY_FORBIDDEN_IMPORT:badkernel:time",
	}
	for i, w := range want {
		if report.Violations[i].FailureID != w {
			t.Fatalf("violation[%d] = %q, want %q", i, report.Violations[i].FailureID, w)
		}
	}
}

func TestRunNegControlsPassAllBreakGates(t *testing.T) {
	kernelRoot := filepath.Join("..", "..", "internal", "kernel")
	results, err := RunNegControls(kernelRoot)
	if err != nil {
		t.Fatalf("RunNegControls failed: %v", err)
	}
	if len(results) < 5 {
		t.Fatalf("expected at least 5 negative controls, got %d", len(results))
	}
	for _, r := range results {
		if r.ObservedFailureID != r.ExpectedFailureID {
			t.Fatalf("%s: observed %q != expected %q", r.ID, r.ObservedFailureID, r.ExpectedFailureID)
		}
	}
}

func TestEvaluateNegControlDetectsGreenwash(t *testing.T) {
	// Case 1: Fault fails to trip -> must return GATE_GREENWASH_DETECTED.
	_, err := EvaluateNegControl("NC-GREENWASH-1", "INV_FOO:bar", func() (string, error) {
		return "", nil
	})
	if err == nil || !strings.Contains(err.Error(), "GATE_GREENWASH_DETECTED:NC-GREENWASH-1") {
		t.Fatalf("expected GATE_GREENWASH_DETECTED for silent pass, got %v", err)
	}

	// Case 2: Fault trips with wrong FailureID -> must return GATE_GREENWASH_DETECTED.
	_, err = EvaluateNegControl("NC-GREENWASH-2", "INV_FOO:bar", func() (string, error) {
		return "INV_OTHER:wrong", nil
	})
	if err == nil || !strings.Contains(err.Error(), "GATE_GREENWASH_DETECTED:NC-GREENWASH-2") {
		t.Fatalf("expected GATE_GREENWASH_DETECTED for wrong FailureID, got %v", err)
	}
}
