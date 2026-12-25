// SPDX-License-Identifier: MIT

//go:build !windows

// Package install tests install.sh against releases of its own, with stand-ins for curl and uname.
package install

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type machine struct {
	t                *testing.T
	home, web, tools string
	uname            [2]string
}

func newMachine(t *testing.T, os_, arch string) *machine {
	t.Helper()
	dir := t.TempDir()
	m := &machine{t: t, home: filepath.Join(dir, "it's home"), web: filepath.Join(dir, "web"), tools: filepath.Join(dir, "tools"), uname: [2]string{os_, arch}}
	for _, d := range []string{m.home, m.web, m.tools} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m.tool("uname", `case "$1" in -s) [ "$OS" = Android ] && echo Linux || echo "$OS";; -m) echo "$ARCH";; -o) echo "$OS";; esac`)
	// The last argument but one is the file to write, the last the address.
	m.tool("curl", `while [ $# -gt 2 ]; do shift; done; from="$WEB/$(printf %s "$2" | tr '/:?' '___')"; [ -f "$from" ] || exit 22; cp "$from" "$1"`)
	return m
}

func (m *machine) tool(name, body string) {
	m.t.Helper()
	if err := os.WriteFile(filepath.Join(m.tools, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) serve(url string, content []byte) {
	m.t.Helper()
	if err := os.WriteFile(filepath.Join(m.web, strings.NewReplacer("/", "_", ":", "_", "?", "_").Replace(url)), content, 0o644); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) releases(tags ...string) {
	var list strings.Builder
	for _, tag := range tags {
		fmt.Fprintf(&list, "  {\n    \"tag_name\": %q,\n    \"draft\": false\n  },\n", tag)
	}
	m.serve("https://api.github.com/repos/Pi-in-Go/PiG/releases?per_page=100", []byte("[\n"+list.String()+"]"))
}

// release publishes version for target, with sum in place of the archive's own when it is not empty.
func (m *machine) release(version, target, sum string, files map[string]string) {
	m.t.Helper()
	name := "pig-roam-" + version + "-" + target
	file := filepath.Join(m.t.TempDir(), "a")
	f, err := os.Create(file)
	if err != nil {
		m.t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for path, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name + "/" + path, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			m.t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			m.t.Fatal(err)
		}
	}
	for _, c := range []interface{ Close() error }{tw, gz, f} {
		if err := c.Close(); err != nil {
			m.t.Fatal(err)
		}
	}
	content, err := os.ReadFile(file)
	if err != nil {
		m.t.Fatal(err)
	}
	if sum == "" {
		sum = fmt.Sprintf("%x", sha256.Sum256(content))
	}
	at := "https://github.com/Pi-in-Go/PiG/releases/download/apps/pig-roam/v" + version + "/"
	m.serve(at+name+".tar.gz", content)
	m.serve(at+"SHA256SUMS", []byte(sum+"  "+name+".tar.gz\n"+strings.Repeat("0", 64)+"  "+name+".dmg\n"))
}

func (m *machine) install() (string, error) {
	cmd := exec.Command("sh", "../../install.sh")
	cmd.Env = []string{"PATH=" + m.tools + ":/usr/bin:/bin", "HOME=" + m.home, "WEB=" + m.web, "OS=" + m.uname[0], "ARCH=" + m.uname[1],
		"TMPDIR=" + m.t.TempDir(), "PIG_ROAM_APP_DIR=" + filepath.Join(m.home, "Applications")}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (m *machine) run(args ...string) string {
	m.t.Helper()
	cmd := exec.Command(filepath.Join(m.home, ".local", "bin", "pig-roam"), args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + m.home}
	out, err := cmd.CombinedOutput()
	if err != nil {
		m.t.Fatalf("pig-roam %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// leftovers are the installer's own files that it should have removed.
func (m *machine) leftovers() []string {
	var out []string
	_ = filepath.WalkDir(m.home, func(path string, _ os.DirEntry, _ error) error {
		if strings.Contains(filepath.Base(path), ".install.") || strings.Contains(filepath.Base(path), ".old.") {
			out = append(out, path)
		}
		return nil
	})
	return out
}

// program answers as pig-roam does, and notes that setup ran.
func program(version string) string {
	return "#!/bin/sh\ncase \"$1\" in --version) echo \"pig-roam " + version + "\";; setup) echo ran >> \"$HOME/setup-ran\";; *) echo \"$*\";; esac\n"
}

func TestInstallsAndUpdates(t *testing.T) {
	for _, c := range []struct{ os, arch, target, program string }{
		{"Darwin", "arm64", "darwin-arm64", "PiG Roam.app/Contents/MacOS/PiG Roam"},
		{"Linux", "x86_64", "linux-amd64", "pig-roam"},
		{"Android", "aarch64", "android-arm64", "pig-roam-cli"},
	} {
		t.Run(c.target, func(t *testing.T) {
			m := newMachine(t, c.os, c.arch)
			files := func(v string) map[string]string {
				return map[string]string{c.program: program(v), "pig-roam.desktop": "[Desktop Entry]\nExec=pig-roam %u\nIcon=pig-roam\n", "pig-roam.png": "png"}
			}
			m.release("0.2.0", c.target, "", files("0.2.0"))
			// PiG's own releases share the repository, and a pre-release is newer.
			m.releases("v0.9.5", "apps/pig-roam/v0.3.0-rc.1", "apps/pig-roam/v0.2.0", "apps/pig-roam/v0.1.0")
			if out, err := m.install(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if got := m.run("--version"); got != "pig-roam 0.2.0" {
				t.Errorf("installed %q", got)
			}
			if got := m.run("start", "a b"); got != "start a b" {
				t.Errorf("arguments arrive as %q", got)
			}
			if _, err := os.Stat(filepath.Join(m.home, "setup-ran")); err != nil {
				t.Error("setup did not run")
			}
			if c.os == "Linux" {
				entry, _ := os.ReadFile(filepath.Join(m.home, ".local/share/applications/pig-roam.desktop"))
				if want := "Exec=\"" + m.home + "/.local/bin/pig-roam\" %u\n"; !strings.Contains(string(entry), want) {
					t.Errorf("menu entry %q lacks %q", entry, want)
				}
			}

			m.release("0.4.0", c.target, "", files("0.4.0"))
			m.releases("apps/pig-roam/v0.4.0", "apps/pig-roam/v0.2.0")
			if out, err := m.install(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if got := m.run("--version"); got != "pig-roam 0.4.0" {
				t.Errorf("after an update: %q", got)
			}

			m.release("0.5.0", c.target, strings.Repeat("a", 64), files("0.5.0"))
			m.releases("apps/pig-roam/v0.5.0")
			if out, err := m.install(); err == nil || !strings.Contains(out, "checksum mismatch") {
				t.Errorf("a changed archive: %v\n%s", err, out)
			}
			m.release("0.6.0", c.target, "", map[string]string{c.program: "#!/bin/sh\nexit 1\n"})
			m.releases("apps/pig-roam/v0.6.0")
			if out, err := m.install(); err == nil || !strings.Contains(out, "does not run") {
				t.Errorf("a program that does not run: %v\n%s", err, out)
			}
			if got := m.run("--version"); got != "pig-roam 0.4.0" {
				t.Errorf("a refused update replaced the app: %q", got)
			}
			if left := m.leftovers(); len(left) > 0 {
				t.Errorf("left behind: %v", left)
			}
		})
	}
}

func TestAnAppMovedAwayComesBackWhenTheNewOneCannotTakeItsPlace(t *testing.T) {
	for name, end := range map[string]string{"refused": "exit 1", "stopped": "kill -TERM $PPID; exit 1"} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t, "Darwin", "arm64")
			for _, v := range []string{"0.2.0", "0.4.0"} {
				m.release(v, "darwin-arm64", "", map[string]string{"PiG Roam.app/Contents/MacOS/PiG Roam": program(v)})
			}
			m.releases("apps/pig-roam/v0.2.0")
			if out, err := m.install(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			m.tool("mv", `case "$1" in *".app.install."*) `+end+`;; esac; exec /bin/mv "$@"`)
			m.releases("apps/pig-roam/v0.4.0")
			if out, err := m.install(); err == nil {
				t.Errorf("the update says that it is done\n%s", out)
			}
			if got := m.run("--version"); got != "pig-roam 0.2.0" {
				t.Errorf("the app is now %q", got)
			}
			if left := m.leftovers(); len(left) > 0 {
				t.Errorf("left behind: %v", left)
			}
		})
	}
}

func TestSaysWhenThereIsNoRelease(t *testing.T) {
	m := newMachine(t, "Linux", "x86_64")
	m.releases("v0.9.5", "v0.9.4")
	if out, err := m.install(); err == nil || !strings.Contains(out, "no PiG Roam release is published yet") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestTakesAPreReleaseWhenThereIsNoOther(t *testing.T) {
	m := newMachine(t, "Linux", "aarch64")
	m.release("0.2.0-rc.2", "linux-arm64", "", map[string]string{"pig-roam": program("0.2.0-rc.2")})
	m.releases("v0.9.5", "apps/pig-roam/v0.2.0-rc.2", "apps/pig-roam/v0.2.0-rc.1")
	if out, err := m.install(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := m.run("--version"); got != "pig-roam 0.2.0-rc.2" {
		t.Errorf("installed %q", got)
	}
}

func TestIgnoresDraftsAndBodyTagsAndPicksHighestSemver(t *testing.T) {
	m := newMachine(t, "Linux", "x86_64")
	m.release("0.10.0", "linux-amd64", "", map[string]string{
		"pig-roam":         program("0.10.0"),
		"pig-roam.desktop": "[Desktop Entry]\nExec=pig-roam %u\nIcon=pig-roam\n",
		"pig-roam.png":     "png",
	})
	payload := `[
  {"tag_name":"apps/pig-roam/v0.99.0","draft":true,"body":"draft release"},
  {"tag_name":"v1.0.0","draft":false,"body":"mentions \"tag_name\":\"apps/pig-roam/v99.9.9\" in notes"},
  {"tag_name":"apps/pig-roam/v0.2.9","draft":false},
  {"tag_name":"apps/pig-roam/v0.10.0","draft":false,"assets":[{"tag_name":"apps/pig-roam/v88.0.0"}]},
  {"tag_name":"apps/pig-roam/v0.3.0","draft":false}
]`
	m.serve("https://api.github.com/repos/Pi-in-Go/PiG/releases?per_page=100", []byte(payload))
	if out, err := m.install(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := m.run("--version"); got != "pig-roam 0.10.0" {
		t.Fatalf("installed %q, want pig-roam 0.10.0", got)
	}
}

func TestDesktopEntryEscapesSpecialCharactersWithoutAwkV(t *testing.T) {
	m := newMachine(t, "Linux", "x86_64")
	// Include backslash, dollar sign, and percent sign in HOME to verify awk -v backslash/env pitfalls are gone.
	specialHome := filepath.Join(t.TempDir(), `home\with$and%dir`)
	if err := os.MkdirAll(specialHome, 0o755); err != nil {
		t.Fatal(err)
	}
	m.home = specialHome
	m.release("0.3.0", "linux-amd64", "", map[string]string{
		"pig-roam":         program("0.3.0"),
		"pig-roam.desktop": "[Desktop Entry]\nExec=pig-roam %u\nTryExec=pig-roam\nIcon=pig-roam\n",
		"pig-roam.png":     "png",
	})
	m.releases("apps/pig-roam/v0.3.0")
	if out, err := m.install(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	entry, err := os.ReadFile(filepath.Join(specialHome, ".local/share/applications/pig-roam.desktop"))
	if err != nil {
		t.Fatal(err)
	}
	wantExec := `Exec="` + filepath.Join(specialHome, ".local/bin/pig-roam") + `" %u`
	wantExec = strings.NewReplacer(`\`, `\\`, `$`, `\$`, `%`, `%%`).Replace(specialHome)
	wantLine := `Exec="` + wantExec + `/.local/bin/pig-roam" %u`
	if !strings.Contains(string(entry), wantLine) {
		t.Fatalf("desktop entry %q does not contain %q", entry, wantLine)
	}
	if strings.Contains(string(entry), "TryExec=") {
		t.Fatalf("desktop entry kept TryExec: %q", entry)
	}
}
