package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/internal/fspublish"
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
	// Hard links cannot cross volumes (e.g. D:\ binary to C:\ temp dir), so stage a same-volume binary to test os.Link and also test the copy fallback.
	localSelf := filepath.Join(t.TempDir(), "pig.exe")
	if err := fspublish.LinkOrCopy(self, localSelf); err != nil {
		t.Fatal(err)
	}
	linkDir, err := os.MkdirTemp(t.TempDir(), piShimPrefix)
	if err != nil {
		t.Fatal(err)
	}
	linkName := filepath.Join(linkDir, "pi.exe")
	if err := os.Link(localSelf, linkName); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(linkName)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(piShimDirEnv, linkDir)
	t.Setenv(piShimExeEnv, localSelf)
	if got := piShimExecutable(resolved); got != localSelf {
		t.Fatalf("hard link did not resolve to this process: %q", got)
	}
	t.Setenv(piShimDirEnv, t.TempDir())
	if got := piShimExecutable(resolved); got != resolved {
		t.Fatalf("an unowned alias bypassed the binary identity check: %q", got)
	}

	copyDir, err := os.MkdirTemp(t.TempDir(), piShimPrefix)
	if err != nil {
		t.Fatal(err)
	}
	copyName := filepath.Join(copyDir, "pi.exe")
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copyName, data, 0o700); err != nil {
		t.Fatal(err)
	}
	resolvedCopy, err := filepath.EvalSymlinks(copyName)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(piShimDirEnv, copyDir)
	t.Setenv(piShimExeEnv, self)
	if got := piShimExecutable(resolvedCopy); got != self {
		t.Fatalf("copy alias did not resolve to this process: %q", got)
	}
	t.Setenv(piShimDirEnv, t.TempDir())
	if got := piShimExecutable(resolvedCopy); got != resolvedCopy {
		t.Fatalf("an unowned copy alias bypassed the binary identity check: %q", got)
	}
}

func TestPiShimWindowsCopyAliasExcludedFromUpstreamPath(t *testing.T) {
	self := piTestExecutable(t)
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	aliasDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(aliasDir, "pi.exe"), data, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := upstreamPiPath(aliasDir, self); err == nil {
		t.Fatal("upstreamPiPath accepted a copy of PiG as upstream pi")
	}
	upstreamDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(upstreamDir, "pi.cmd"), []byte("@echo ok\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := upstreamPiPath(aliasDir+";"+upstreamDir, self)
	if err != nil {
		t.Fatalf("upstreamPiPath: %v", err)
	}
	if got != upstreamDir {
		t.Fatalf("upstreamPiPath kept self-copy directory in PATH: %q, want %q", got, upstreamDir)
	}
}
