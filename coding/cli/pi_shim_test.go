package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/internal/fspublish"
	"github.com/Pi-in-Go/PiG/internal/testenv"
)

func TestPiShimArguments(t *testing.T) {
	flags := parseArgs([]string{"--zeta=1", "--pi-shim", "pig", "--alpha", "--pi-shim=pi", "--model", "--pi-shim=off", "--", "--pi-shim=pig"})
	if flags.piShim != "pi" || flags.Model != "--pi-shim=off" || !slices.Equal(flags.Messages, []string{"--pi-shim=pig"}) || len(flags.Diagnostics) != 0 {
		t.Fatalf("flag, other option's value or prompt misparsed: %+v", flags)
	}
	if got := flags.extensionFlagValues(); len(got) != 2 || got[0].Name != "zeta" || got[1].Name != "alpha" {
		t.Fatalf("extension flags = %+v", got)
	}
	for _, arg := range []string{"--pi-shim", "--pi-shim=", "--pi-shim=bad"} {
		got := parseArgs([]string{arg, "--print"})
		if !got.Print || len(got.Diagnostics) != 1 || got.Diagnostics[0].Type != "error" || !strings.Contains(got.Diagnostics[0].Message, "--pi-shim") {
			t.Errorf("%s: print=%t diagnostics=%+v", arg, got.Print, got.Diagnostics)
		}
	}
}

func piTestExecutable(t *testing.T) string {
	t.Helper()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return binary
}

func piTestBin(t *testing.T, target string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "command directory")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	name := testExecutable(filepath.Join(dir, "pi"))
	if runtime.GOOS == "windows" {
		if err := fspublish.LinkOrCopy(target, name); err != nil {
			t.Fatal(err)
		}
	} else {
		testenv.Symlink(t, target, name)
	}
	return dir
}

func TestPiShimNestedLifetime(t *testing.T) {
	self := piTestExecutable(t)
	t.Setenv(piShimModeEnv, "")
	t.Setenv(piShimDirEnv, "")
	t.Setenv(execEchoHelperEnv, "1")
	t.Setenv("PATH", "")
	stop, err := startPiShim("", self)
	if err != nil || stop != nil || os.Getenv("PATH") != "" {
		t.Fatalf("default changed command lookup: %v", err)
	}
	stop, err = startPiShim("pig", self)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	parent := os.Getenv("PATH")
	if !filepath.IsAbs(parent) || strings.ContainsRune(parent, os.PathListSeparator) {
		t.Fatalf("empty PATH gained a working-directory entry: %q", parent)
	}
	for _, mode := range []string{"", "off"} {
		t.Run("child-"+mode, func(t *testing.T) {
			end, err := startPiShim(mode, self)
			if err != nil {
				t.Fatal(err)
			}
			defer end()
			child := os.Getenv("PATH")
			if mode == "off" {
				if child != "" || os.Getenv(piShimModeEnv) != "off" {
					t.Fatalf("off inherited %q", child)
				}
				return
			}
			if child == parent || strings.ContainsRune(child, os.PathListSeparator) {
				t.Fatalf("child must own one private bin: %q", child)
			}
			out, err := exec.CommandContext(t.Context(), "pi", "two words", "&$%!").CombinedOutput()
			if err != nil || strings.TrimSpace(string(out)) != "two words &$%!" {
				t.Fatalf("child invocation: %v: %s", err, out)
			}
			end()
			if _, err := os.Stat(child); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("child shim not removed: %v", err)
			}
		})
		if got, err := exec.LookPath("pi"); err != nil || filepath.Dir(got) != parent {
			t.Fatalf("parent shim lost: %q: %v", got, err)
		}
	}
	stop()
	if _, err := os.Stat(parent); !errors.Is(err, os.ErrNotExist) || os.Getenv("PATH") != "" || os.Getenv(piShimModeEnv) != "" {
		t.Fatalf("parent cleanup: %v PATH=%q mode=%q", err, os.Getenv("PATH"), os.Getenv(piShimModeEnv))
	}
}

func TestPiShimRefusesProjectAndSelf(t *testing.T) {
	self := piTestExecutable(t)
	alias := piTestBin(t, self)
	cwd := t.TempDir()
	if err := os.WriteFile(testExecutable(filepath.Join(cwd, "pi")), []byte("not trusted"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
	path := strings.Join([]string{"", ".", cwd, alias}, string(os.PathListSeparator))
	t.Setenv("PATH", path)
	t.Setenv(piShimModeEnv, "invalid")
	t.Setenv(piShimDirEnv, "")
	for _, mode := range []string{"", "pi"} {
		if stop, err := startPiShim(mode, self); err == nil {
			stop()
			t.Fatalf("mode %q accepted an invalid environment or project/self lookup", mode)
		}
		if os.Getenv("PATH") != path || os.Getenv(piShimModeEnv) != "invalid" {
			t.Fatal("failed startup changed the environment")
		}
	}
}
