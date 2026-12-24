// SPDX-License-Identifier: MIT

// Package setup fetches what PiG Roam runs on and does not hold: Node.js, which runs its plugins and with them its sign-in,
// and the pig agent, which answers in its sessions.
package setup

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/fleet"
)

const (
	// NodeVersion is the release PiG itself is built and tested with.
	NodeVersion = "24.22.2"
	// nodeEnv names the Node plugins run on; when it is set, no other is looked for.
	nodeEnv = "PIG_NODE"
	// maxNodeBytes bounds the archive and the program in it.
	maxNodeBytes = 512 << 20
)

// nodeArchives are the archives of NodeVersion and their SHA-256, from nodejs.org's SHASUMS256.txt of that release.
var nodeArchives = map[string][2]string{
	"darwin/arm64":  {"darwin-arm64.tar.gz", "aa9549349e47dffaa42dcf95d6e06ade8c4bdafc980979883b88767670df385a"},
	"darwin/amd64":  {"darwin-x64.tar.gz", "d5e336d588c45be0c37dbd52cc29895593009ca4997a77a1fd02815131ed0e52"},
	"linux/arm64":   {"linux-arm64.tar.gz", "95c264150aceb7f3437a29fd6984924f5f8d1511ea3cbd6c508b83f6c555dae2"},
	"linux/amd64":   {"linux-x64.tar.gz", "361718c444e49af2ca5a110c83ba6a8901143f23ab285ebbef0341f391f482a9"},
	"windows/arm64": {"win-arm64.zip", "f47968c213105077f64c6510f007632c0ca2574802a0b5067c327c49abe1c468"},
	"windows/amd64": {"win-x64.zip", "ca1bff5d8ead13c9f2ea404a176db46bd430704d5b5113734049fa365e7799e2"},
}

// source is where a Node archive comes from; the tests name their own.
type source struct{ url, sum string }

func nodeSource() (source, error) {
	at, ok := nodeArchives[runtime.GOOS+"/"+runtime.GOARCH]
	if !ok {
		return source{}, fmt.Errorf("nodejs.org has no Node.js for %s/%s: install Node.js 22.19 or newer with this system's package manager", runtime.GOOS, runtime.GOARCH)
	}
	return source{fmt.Sprintf("https://nodejs.org/dist/v%s/node-v%s-%s", NodeVersion, NodeVersion, at[0]), at[1]}, nil
}

// ownNode is where PiG Roam keeps the Node it fetched. The dot keeps the folder apart from the instances beside it, whose
// names begin with a letter or a digit.
func ownNode() (string, error) {
	root, err := base.PisRoot()
	if err != nil {
		return "", err
	}
	name := "node"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(root, ".runtime", "node-v"+NodeVersion, name), nil
}

// UseOwnNode has plugins run on the Node PiG Roam fetched, when it fetched one and nobody chose another.
func UseOwnNode() {
	if os.Getenv(nodeEnv) != "" {
		return
	}
	if at, err := ownNode(); err == nil {
		if info, err := os.Stat(at); err == nil && info.Mode().IsRegular() {
			_ = os.Setenv(nodeEnv, at)
		}
	}
}

// nodeRuns reports whether the Node at name is one plugins can run on: 22.19.0 or newer.
func nodeRuns(ctx context.Context, name string) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, "--version").Output()
	if err != nil {
		return false
	}
	major, rest, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(string(out)), "v"), ".")
	minor, _, _ := strings.Cut(rest, ".")
	a, errA := strconv.Atoi(major)
	b, errB := strconv.Atoi(minor)
	return errA == nil && errB == nil && (a > 22 || a == 22 && b >= 19)
}

// Node returns the Node plugins can run on: the one PIG_NODE names, the one on PATH, or PiG Roam's own, which it fetches
// when there is none.
func Node(ctx context.Context, say func(string)) (string, error) {
	if named := os.Getenv(nodeEnv); named != "" {
		if nodeRuns(ctx, named) {
			return named, nil
		}
		if own, err := ownNode(); err != nil || named != own {
			return "", fmt.Errorf("%s names %s, which is not Node.js 22.19 or newer: correct it or unset it", nodeEnv, named)
		}
	} else if found, err := exec.LookPath("node"); err == nil && nodeRuns(ctx, found) {
		return found, nil
	}
	at, err := ownNode()
	if err != nil {
		return "", err
	}
	if !nodeRuns(ctx, at) {
		from, err := nodeSource()
		if err != nil {
			return "", err
		}
		say("Downloading Node.js " + NodeVersion + " from nodejs.org")
		if err := fetchNode(ctx, from, at); err != nil {
			return "", fmt.Errorf("Node.js: %w", err)
		}
		if !nodeRuns(ctx, at) {
			_ = os.Remove(at)
			return "", errors.New("the Node.js from nodejs.org does not run on this system: install Node.js 22.19 or newer with its package manager")
		}
	}
	return at, os.Setenv(nodeEnv, at)
}

// fetchNode writes the program in the archive at from to at, and its license beside it. Nothing of an archive whose sum
// differs is read or kept.
func fetchNode(ctx context.Context, from source, at string) error {
	dir := filepath.Dir(at)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	work, err := os.MkdirTemp(dir, ".fetch-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	archive := filepath.Join(work, "archive")
	if err := download(ctx, from, archive); err != nil {
		return err
	}
	name := filepath.Base(at)
	fresh := filepath.Join(work, name)
	keep := map[string]string{"LICENSE": filepath.Join(work, "LICENSE"), "bin/" + name: fresh, name: fresh}
	if strings.HasSuffix(from.url, ".zip") {
		err = unzip(archive, keep)
	} else {
		err = untar(archive, keep)
	}
	if err != nil {
		return err
	}
	if _, err := os.Stat(fresh); err != nil {
		return errors.New("the archive holds no node program")
	}
	if err := os.Rename(filepath.Join(work, "LICENSE"), filepath.Join(dir, "LICENSE")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(fresh, at)
}

func download(ctx context.Context, from source, to string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, from.url, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", from.url, res.Status)
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, sum), io.LimitReader(res.Body, maxNodeBytes+1))
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	if n > maxNodeBytes {
		return errors.New("the download is larger than any Node.js")
	}
	if got := hex.EncodeToString(sum.Sum(nil)); got != from.sum {
		return fmt.Errorf("the download is not the one expected: its SHA-256 is %s, not %s", got, from.sum)
	}
	return nil
}

// inArchive is an entry's path below the archive's one top folder.
func inArchive(name string) string {
	_, rest, _ := strings.Cut(path.Clean(name), "/")
	return rest
}

func untar(archive string, keep map[string]string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if to := keep[inArchive(h.Name)]; to != "" && h.Typeflag == tar.TypeReg {
			if err := writeProgram(to, tr); err != nil {
				return err
			}
		}
	}
}

func unzip(archive string, keep map[string]string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, f := range z.File {
		to := keep[inArchive(f.Name)]
		if to == "" || !f.Mode().IsRegular() {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		if err := errors.Join(writeProgram(to, r), r.Close()); err != nil {
			return err
		}
	}
	return nil
}

func writeProgram(to string, r io.Reader) error {
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(r, maxNodeBytes+1))
	if err == nil && n > maxNodeBytes {
		err = errors.New("the archive holds a file larger than any Node.js")
	}
	return errors.Join(err, out.Close())
}

// HasAgent reports whether an agent PiG Roam can run is installed.
func HasAgent(binDirs ...string) bool { return len(fleet.DiscoverHarnesses(binDirs...)) > 0 }

// Agent installs the pig agent with PiG's own installer, which checks what it downloads and records it for `pig update`.
func Agent(ctx context.Context, say func(string), out io.Writer) error {
	say("Installing the pig agent with PiG's installer from pi-in-go.dev")
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	cmd := agentInstaller(ctx)
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("PiG's installer did not finish: %w", err)
	}
	if !HasAgent() {
		return errors.New("PiG's installer finished, but PiG Roam does not find pig where it looks")
	}
	return nil
}

func agentInstaller(ctx context.Context) *exec.Cmd {
	if runtime.GOOS == "windows" {
		return exec.CommandContext(ctx, "powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", "irm https://pi-in-go.dev/install.ps1 | iex")
	}
	// The script is one function called on its last line, so what a cut-off download leaves runs nothing.
	return exec.CommandContext(ctx, "sh", "-c", `if command -v curl >/dev/null 2>&1; then curl --proto '=https' --tlsv1.2 -fsSL https://pi-in-go.dev/install.sh; else wget --https-only -q -O - https://pi-in-go.dev/install.sh; fi | sh`)
}
