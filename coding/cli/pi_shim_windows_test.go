package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPiShimWindowsCmd(t *testing.T) {
	self := piTestExecutable(t)
	alias := piTestBin(t, self)
	root := filepath.Join(t.TempDir(), "npm bin with spaces")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	if err := os.WriteFile(filepath.Join(cwd, "pi.cmd"), []byte("@echo unsafe\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "resource"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pi.cmd"), []byte("@if not exist \"%~dp0resource\" exit /b 1\r\n@echo upstream:%~1\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
	t.Setenv("Path", alias+";"+root)
	t.Setenv("PATHEXT", ".EXE;.CMD")
	t.Setenv(piShimDirEnv, "")
	stop, err := startPiShim("pi", self)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if _, err := exec.LookPath("pi.exe"); err == nil {
		t.Fatal("a native spawn would fall through the npm launcher to PiG")
	}
	out, err := exec.CommandContext(t.Context(), filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "/d", "/c", "pi", "probe").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "upstream:probe" {
		t.Fatalf("upstream pi.cmd did not run from its own directory: %v %s", err, out)
	}
}

func TestPiShimWindowsExplicitBatchChild(t *testing.T) {
	t.Setenv(execEchoHelperEnv, "1")
	t.Setenv("TEMP", filepath.Join(t.TempDir(), "temp with spaces"))
	t.Setenv("TMP", os.Getenv("TEMP"))
	if err := os.Mkdir(os.Getenv("TEMP"), 0o700); err != nil {
		t.Fatal(err)
	}
	stop, err := startPiShim("pig", piTestExecutable(t))
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	out, err := exec.CommandContext(t.Context(), filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "/d", "/c", "pi.cmd", "two words").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "two words" {
		t.Fatalf("explicit pi.cmd: %v %s", err, out)
	}
}

func TestPiShimWindowsAliasGuard(t *testing.T) {
	self := piTestExecutable(t)
	dir, err := os.MkdirTemp(t.TempDir(), piShimPrefix)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "pi.exe")
	if err := os.Link(self, name); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(name)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(piShimDirEnv, dir)
	t.Setenv(piShimExeEnv, self)
	if got := piShimExecutable(resolved); got != self {
		t.Fatalf("hard link did not resolve to this process: %q", got)
	}
	t.Setenv(piShimDirEnv, t.TempDir())
	if got := piShimExecutable(resolved); got != resolved {
		t.Fatalf("an unowned alias bypassed the binary identity check: %q", got)
	}
}
