package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTempGo(t *testing.T, dir, name, src string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
	return p
}

func TestBackpressureLinterCatchesSyntheticViolations(t *testing.T) {
	dir := t.TempDir()

	// 1. Raw exec.Command("cmd.exe", ...) without SysProcAttr.CmdLine -> FAIL
	rawCmdExe := writeTempGo(t, dir, "raw_cmd_exe.go", `package sample

import "os/exec"

func bad() *exec.Cmd {
	return exec.Command("cmd.exe", "/C", "echo hello")
}
`)
	findings, err := CheckFile(rawCmdExe)
	if err != nil {
		t.Fatalf("CheckFile(raw_cmd_exe.go): %v", err)
	}
	if len(findings) != 1 || findings[0].Rule != "no-raw-cmd-exec" {
		t.Fatalf("raw_cmd_exe.go findings = %v, want 1 no-raw-cmd-exec", findings)
	}

	// 2. Raw exec.Command("cmd", ...) without SysProcAttr.CmdLine -> FAIL
	rawCmd := writeTempGo(t, dir, "raw_cmd.go", `package sample

import (
	"context"
	"os/exec"
)

func bad(ctx context.Context) *exec.Cmd {
	return exec.CommandContext(ctx, "cmd", "/c", "dir")
}
`)
	findings, err = CheckFile(rawCmd)
	if err != nil {
		t.Fatalf("CheckFile(raw_cmd.go): %v", err)
	}
	if len(findings) != 1 || findings[0].Rule != "no-raw-cmd-exec" {
		t.Fatalf("raw_cmd.go findings = %v, want 1 no-raw-cmd-exec", findings)
	}

	// 3. Bare //backpressure:allow without justification -> FAIL
	bareAllow := writeTempGo(t, dir, "bare_allow.go", `package sample

import "os/exec"

func bad() *exec.Cmd {
	//backpressure:allow
	return exec.Command("cmd.exe", "/c", "ver")
}
`)
	findings, err = CheckFile(bareAllow)
	if err != nil {
		t.Fatalf("CheckFile(bare_allow.go): %v", err)
	}
	if len(findings) != 1 || findings[0].Rule != "no-raw-cmd-exec" {
		t.Fatalf("bare_allow.go findings = %v, want 1 no-raw-cmd-exec (justification required)", findings)
	}

	// 4. exec.Command("cmd.exe") WITH SysProcAttr.CmdLine -> PASS
	safeCmdLine := writeTempGo(t, dir, "safe_cmdline.go", `package sample

import (
	"os/exec"
	"syscall"
)

func good(raw string) *exec.Cmd {
	cmd := exec.Command("cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: "cmd.exe /C " + raw,
	}
	return cmd
}
`)
	findings, err = CheckFile(safeCmdLine)
	if err != nil {
		t.Fatalf("CheckFile(safe_cmdline.go): %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("safe_cmdline.go findings = %v, want 0", findings)
	}

	// 5. exec.Command("cmd.exe", ...) WITH //backpressure:allow <justification> -> PASS
	justifiedAllow := writeTempGo(t, dir, "justified_allow.go", `package sample

import "os/exec"

func good() *exec.Cmd {
	//backpressure:allow fixed literal mklink invocation with no user-controlled metacharacters
	return exec.Command("cmd.exe", "/c", "mklink")
}
`)
	findings, err = CheckFile(justifiedAllow)
	if err != nil {
		t.Fatalf("CheckFile(justified_allow.go): %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("justified_allow.go findings = %v, want 0", findings)
	}

	// 6. Direct os.WriteFile(..., "auth.json", ...) -> FAIL (literal, filepath.Join, and local var)
	badAuth := writeTempGo(t, dir, "bad_auth.go", `package sample

import (
	"os"
	"path/filepath"
)

func badWrites(dir string, raw []byte) {
	_ = os.WriteFile("auth.json", raw, 0o600)
	_ = os.WriteFile(filepath.Join(dir, "auth.json"), raw, 0o600)
	authPath := filepath.Join(dir, "auth.json")
	_ = os.WriteFile(authPath, raw, 0o600)
}
`)
	findings, err = CheckFile(badAuth)
	if err != nil {
		t.Fatalf("CheckFile(bad_auth.go): %v", err)
	}
	if len(findings) != 3 {
		t.Fatalf("bad_auth.go findings = %v, want 3 no-direct-auth-json-write", findings)
	}
	for _, f := range findings {
		if f.Rule != "no-direct-auth-json-write" {
			t.Fatalf("unexpected rule %q in %v", f.Rule, f)
		}
	}

	// 7. Approved migration file writing auth.json -> PASS
	migrationAuth := writeTempGo(t, dir, "migrate_auth.go", `package sample

import (
	"os"
	"path/filepath"
)

func migrate(dir string, raw []byte) error {
	return os.WriteFile(filepath.Join(dir, "auth.json"), raw, 0o600)
}
`)
	findings, err = CheckFile(migrationAuth)
	if err != nil {
		t.Fatalf("CheckFile(migrate_auth.go): %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("migrate_auth.go findings = %v, want 0", findings)
	}
}

func TestInternalTreeClean(t *testing.T) {
	internalDir := filepath.Join("..", "..", "..", "internal")
	findings, err := CheckPatterns([]string{internalDir + "/..."})
	if err != nil {
		t.Fatalf("CheckPatterns(%s/...): %v", internalDir, err)
	}
	if len(findings) != 0 {
		var b strings.Builder
		for _, f := range findings {
			b.WriteString(f.String())
			b.WriteByte('\n')
		}
		t.Fatalf("expected 0 backpressure violations in apps/pig-roam/internal/..., got %d:\n%s", len(findings), b.String())
	}
}
