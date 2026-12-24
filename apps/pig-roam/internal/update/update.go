// SPDX-License-Identifier: MIT

// Package update finds PiG Roam's newest release and has the installer that put this copy here put that one in its place:
// one mechanism checks and replaces, whether a person runs it or the app does.
package update

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

const (
	releasesURL = "https://api.github.com/repos/Pi-in-Go/PiG/releases?per_page=100"
	// releasesEnv names another list of releases, as it does for the installer.
	releasesEnv = "PIG_ROAM_RELEASES_URL"
	tagPrefix   = "apps/pig-roam/v"
	pagePrefix  = "https://github.com/Pi-in-Go/PiG/releases/tag/"
	// maxList bounds the answer: a hundred releases with their notes and files.
	maxList = 32 << 20
	// installLimit is how long a download on a slow line may take.
	installLimit = 30 * time.Minute

	macProgram = "/PiG Roam.app/Contents/MacOS/PiG Roam"
	// uninstaller is the program the setup program for Windows puts beside PiG Roam.
	uninstaller = "Uninstall.exe"
)

// Page is where a version's downloads and notes are.
func Page(version string) string { return pagePrefix + tagPrefix + version }

// Quiet reports whether the person asked programs of this family not to look for versions by themselves.
func Quiet() bool {
	if os.Getenv("PI_OFFLINE") != "" || os.Getenv("PI_SKIP_VERSION_CHECK") != "" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("PIG_OFFLINE"))) {
	case "1", "true", "yes":
		return true
	}
	return false
}

// Newest returns the newest release to go to from current: a pre-release only for who has one.
func Newest(ctx context.Context, current string) (string, error) {
	url := os.Getenv(releasesEnv)
	if url == "" {
		url = releasesURL
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "pig-roam")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the list of releases answered %s", res.Status)
	}
	var list []struct {
		Tag   string `json:"tag_name"`
		Draft bool   `json:"draft"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxList)).Decode(&list); err != nil {
		return "", fmt.Errorf("the list of releases cannot be read: %w", err)
	}
	newest := ""
	for _, release := range list {
		version, ours := strings.CutPrefix(release.Tag, tagPrefix)
		if !ours || release.Draft || !semver.IsValid("v"+version) || semver.Prerelease("v"+version) != "" && semver.Prerelease("v"+current) == "" {
			continue
		}
		if newest == "" || Newer(version, newest) {
			newest = version
		}
	}
	if newest == "" {
		return "", errors.New("no PiG Roam release is published yet")
	}
	return newest, nil
}

// Newer reports whether version comes after current.
func Newer(version, current string) bool { return semver.Compare("v"+version, "v"+current) > 0 }

// Copy is an installed PiG Roam: what the installer is told to replace it.
type Copy struct{ setting, folder string }

// This is the copy that runs. The error says why it cannot replace itself, and what to do instead.
func This(build string) (Copy, error) {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return Copy{}, err
	}
	return at(exe, runtime.GOOS, build)
}

func at(exe, system, build string) (Copy, error) {
	if build == "dev" {
		return Copy{}, errors.New("this PiG Roam was built from source: build the newer one the same way")
	}
	var here Copy
	switch system {
	case "windows":
		if _, err := os.Stat(filepath.Join(filepath.Dir(exe), uninstaller)); err != nil {
			return Copy{}, errors.New("this PiG Roam was unpacked by hand: install PiG Roam with its setup program")
		}
		here = Copy{"PIG_ROAM_INSTALL_DIR", filepath.Dir(exe)}
	case "darwin":
		apps, isApp := strings.CutSuffix(exe, macProgram)
		if !isApp {
			return Copy{}, errors.New("this pig-roam is not the PiG Roam app: install PiG Roam with its installer")
		}
		// macOS runs a downloaded app that was not moved from a place of its own, which nothing can be written to.
		if strings.Contains(exe, "/AppTranslocation/") || strings.HasPrefix(exe, "/Volumes/") {
			return Copy{}, errors.New("move PiG Roam to the Applications folder and open it there first")
		}
		here = Copy{"PIG_ROAM_APP_DIR", apps}
	default:
		if filepath.Base(exe) != "pig-roam" {
			return Copy{}, fmt.Errorf("%s was not put there by the installer: install PiG Roam with it", exe)
		}
		here = Copy{"PIG_ROAM_INSTALL_DIR", filepath.Dir(exe)}
	}
	probe, err := os.CreateTemp(here.folder, ".pig-roam.update.")
	if err != nil {
		return Copy{}, fmt.Errorf("%s cannot be written to: update PiG Roam the way it was installed", here.folder)
	}
	_ = probe.Close()
	_ = os.Remove(probe.Name())
	return here, nil
}

// Install puts version in the place of the copy. The installer checks what it downloads and that it runs, and leaves the
// copy as it is otherwise. What it says goes to out.
func (c Copy) Install(ctx context.Context, version string, out io.Writer) error {
	release, err := alone(c.folder)
	if err != nil {
		return err
	}
	defer release()
	ctx, cancel := context.WithTimeout(ctx, installLimit)
	defer cancel()
	var said bytes.Buffer
	cmd, done, err := installer(ctx)
	if err != nil {
		return err
	}
	defer done()
	cmd.Stdout = out
	cmd.Stderr = io.MultiWriter(out, &said)
	cmd.Env = append(cmd.Env, c.setting+"="+c.folder, "PIG_ROAM_VERSION="+version, "PIG_ROAM_UPDATE=1")
	cmd.WaitDelay = 10 * time.Second
	if err := cmd.Run(); err != nil {
		if _, why, found := strings.Cut(said.String(), "pig-roam-install: error: "); found {
			return errors.New(strings.TrimSpace(why))
		}
		return fmt.Errorf("the installer did not finish: %w", err)
	}
	return nil
}
