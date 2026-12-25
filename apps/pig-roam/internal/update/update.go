// SPDX-License-Identifier: MIT

// Package update finds PiG Roam's newest release and has the installer that put this copy here put that one in its place:
// one mechanism checks and replaces, whether a person runs it or the app does.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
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
	// maxReleasePages caps GitHub Link pagination so a broken or adversarial server cannot loop forever.
	maxReleasePages = 10
	// maxInstallerStderr caps how much installer stderr we buffer (keeping trailing output).
	maxInstallerStderr = 64 << 10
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
	rawURL := strings.TrimSpace(os.Getenv(releasesEnv))
	if rawURL == "" {
		rawURL = releasesURL
	}
	initialURL, err := validateReleasesURL(rawURL)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	newest := ""
	visited := make(map[string]struct{}, maxReleasePages)
	nextURL := initialURL.String()
	for page := 0; page < maxReleasePages && nextURL != ""; page++ {
		if _, seen := visited[nextURL]; seen {
			break
		}
		visited[nextURL] = struct{}{}
		list, linkNext, err := fetchReleasesPage(ctx, nextURL)
		if err != nil {
			return "", err
		}
		for _, release := range list {
			version, ours := strings.CutPrefix(release.Tag, tagPrefix)
			if !ours || release.Draft || !semver.IsValid("v"+version) || semver.Prerelease("v"+version) != "" && semver.Prerelease("v"+current) == "" {
				continue
			}
			if newest == "" || Newer(version, newest) {
				newest = version
			}
		}
		if linkNext == "" {
			break
		}
		parsedNext, err := initialURL.Parse(linkNext)
		if err != nil {
			break
		}
		validatedNext, err := validateReleasesURL(parsedNext.String())
		if err != nil || !strings.EqualFold(validatedNext.Scheme, initialURL.Scheme) || !strings.EqualFold(validatedNext.Hostname(), initialURL.Hostname()) {
			break
		}
		nextURL = validatedNext.String()
	}
	if newest == "" {
		return "", errors.New("no PiG Roam release is published yet")
	}
	return newest, nil
}

type releaseItem struct {
	Tag   string `json:"tag_name"`
	Draft bool   `json:"draft"`
}

func validateReleasesURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid releases URL %q", raw)
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return u, nil
	case "http":
		host := u.Hostname()
		if strings.EqualFold(host, "localhost") {
			return u, nil
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return u, nil
		}
		return nil, fmt.Errorf("releases URL %q must use https", raw)
	default:
		return nil, fmt.Errorf("releases URL %q must use https", raw)
	}
}

func fetchReleasesPage(ctx context.Context, pageURL string) ([]releaseItem, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "pig-roam")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("the list of releases answered %s", res.Status)
	}
	var list []releaseItem
	if err := json.NewDecoder(io.LimitReader(res.Body, maxList)).Decode(&list); err != nil {
		return nil, "", fmt.Errorf("the list of releases cannot be read: %w", err)
	}
	return list, nextReleasesLink(res.Header.Values("Link")), nil
}

func nextReleasesLink(headers []string) string {
	for _, header := range headers {
		for _, part := range strings.Split(header, ",") {
			segs := strings.Split(strings.TrimSpace(part), ";")
			if len(segs) < 2 {
				continue
			}
			target := strings.TrimSpace(segs[0])
			if !strings.HasPrefix(target, "<") || !strings.HasSuffix(target, ">") {
				continue
			}
			target = strings.TrimSpace(target[1 : len(target)-1])
			if target == "" {
				continue
			}
			for _, param := range segs[1:] {
				k, v, ok := strings.Cut(strings.TrimSpace(param), "=")
				if !ok || !strings.EqualFold(strings.TrimSpace(k), "rel") {
					continue
				}
				v = strings.Trim(strings.TrimSpace(v), `"`)
				for _, rel := range strings.Fields(v) {
					if strings.EqualFold(rel, "next") {
						return target
					}
				}
			}
		}
	}
	return ""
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
	said := &tailBuffer{limit: maxInstallerStderr}
	cmd, done, err := installer(ctx)
	if err != nil {
		return err
	}
	defer done()
	cmd.Stdout = out
	cmd.Stderr = io.MultiWriter(out, said)
	cmd.Env = append(cmd.Env, c.setting+"="+c.folder, "PIG_ROAM_VERSION="+version, "PIG_ROAM_UPDATE=1")
	cmd.WaitDelay = 10 * time.Second
	if err := cmd.Run(); err != nil {
		text := said.String()
		if _, why, found := strings.Cut(text, "pig-roam-install: error: "); found {
			return errors.New(strings.TrimSpace(why))
		}
		if tail := trailingLines(text, 5); tail != "" {
			return fmt.Errorf("the installer did not finish: %w (%s)", err, tail)
		}
		return fmt.Errorf("the installer did not finish: %w", err)
	}
	return nil
}

// tailBuffer keeps at most the last limit bytes written to it.
type tailBuffer struct {
	limit int
	buf   []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	if t.limit <= 0 {
		return len(p), nil
	}
	if len(p) >= t.limit {
		t.buf = append(t.buf[:0], p[len(p)-t.limit:]...)
		return len(p), nil
	}
	if over := len(t.buf) + len(p) - t.limit; over > 0 {
		copy(t.buf, t.buf[over:])
		t.buf = t.buf[:len(t.buf)-over]
	}
	t.buf = append(t.buf, p...)
	return len(p), nil
}

func (t *tailBuffer) String() string { return string(t.buf) }

func trailingLines(text string, maxLines int) string {
	var lines []string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.Join(lines, " | ")
}
