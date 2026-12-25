// SPDX-License-Identifier: MIT

//go:build unix

package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func releases(t *testing.T, body string) {
	t.Helper()
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }))
	t.Cleanup(web.Close)
	t.Setenv(releasesEnv, web.URL)
}

func TestNewestIsTheHighestVersionFitForWhoAsks(t *testing.T) {
	list := `[{"tag_name":"v0.9.9"},{"tag_name":"apps/pig-roam/v0.4.0-rc.1"},{"tag_name":"apps/pig-roam/v0.2.9"},
		{"tag_name":"apps/pig-roam/v0.10.0"},{"tag_name":"apps/pig-roam/v0.3.0"},{"tag_name":"apps/pig-roam/v0.99.0","draft":true},
		{"tag_name":"apps/pig-roam/vnext"},{"tag_name":"apps/pig-roam/v0.11.0-rc.1"}]`
	for _, c := range []struct{ list, current, want, wrong string }{
		{list, "0.2.0", "0.10.0", ""},
		{list, "0.2.0-rc.1", "0.11.0-rc.1", ""},
		{`[{"tag_name":"v0.9.9"}]`, "0.2.0", "", "no PiG Roam release"},
		{`[{"tag_name":"apps/pig-roam/v0.3.0-rc.1"}]`, "0.2.0", "", "no PiG Roam release"},
		{`{"message":"rate limit"}`, "0.2.0", "", "cannot be read"},
	} {
		releases(t, c.list)
		got, err := Newest(t.Context(), c.current)
		if got != c.want || (err == nil) != (c.wrong == "") || err != nil && !strings.Contains(err.Error(), c.wrong) {
			t.Errorf("from %s: %q, %v; want %q, %q", c.current, got, err, c.want, c.wrong)
		}
	}
	if Newer("0.2.0", "0.2.0") || Newer("0.9.0", "0.10.0") || !Newer("0.2.0", "0.2.0-rc.3") {
		t.Error("versions are out of order")
	}
}

func TestOnlyWhatTheInstallerPutThereReplacesItself(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "PiG Roam.app/Contents/MacOS/PiG Roam")
	locked, set := filepath.Join(dir, "locked"), filepath.Join(dir, "set up")
	if err := errors.Join(os.Mkdir(locked, 0o500), os.Mkdir(set, 0o700), os.WriteFile(filepath.Join(set, uninstaller), nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ exe, system, build, wrong string }{
		{app, "darwin", "abc", ""},
		{filepath.Join(dir, "pig-roam"), "linux", "abc", ""},
		{filepath.Join(dir, "pig-roam"), "android", "abc", ""},
		{app, "darwin", "dev", "built from source"},
		{filepath.Join(dir, "pig-roam"), "darwin", "abc", "not the PiG Roam app"},
		{"/private/var/folders/x/AppTranslocation/1/d" + macProgram, "darwin", "abc", "Applications folder"},
		{"/Volumes/PiG Roam" + macProgram, "darwin", "abc", "Applications folder"},
		{filepath.Join(dir, "pig-roam-cli"), "linux", "abc", "not put there by the installer"},
		{filepath.Join(dir, "pig-roam.exe"), "windows", "abc", "unpacked by hand"},
		{filepath.Join(set, "pig-roam.exe"), "windows", "abc", ""},
		{filepath.Join(set, "pig-roam-cli.exe"), "windows", "abc", ""},
		{filepath.Join(locked, "pig-roam"), "linux", "abc", "cannot be written to"},
	} {
		if c.wrong == "cannot be written to" && os.Getuid() == 0 {
			continue // root writes anywhere
		}
		_, err := at(c.exe, c.system, c.build)
		if (err == nil) != (c.wrong == "") || err != nil && !strings.Contains(err.Error(), c.wrong) {
			t.Errorf("%s on %s: %v, want %q", c.exe, c.system, err, c.wrong)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".pig-roam*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

// installed is a copy of version 0.2.0 on this system, and a release of 0.3.0 the installer finds instead of GitHub's.
func installed(t *testing.T, sum string, program string) (Copy, string) {
	t.Helper()
	dir := t.TempDir()
	web, tools, home := filepath.Join(dir, "web"), filepath.Join(dir, "tools"), filepath.Join(dir, "my home")
	inside, exe := "pig-roam", filepath.Join(home, "bin", "pig-roam")
	if runtime.GOOS == "darwin" {
		inside, exe = strings.TrimPrefix(macProgram, "/"), filepath.Join(home, "Applications"+macProgram)
	}
	for _, d := range []string{web, tools, filepath.Dir(exe)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, body string) {
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(exe, "#!/bin/sh\necho 0.2.0\n")
	name := "pig-roam-0.3.0-" + runtime.GOOS + "-" + runtime.GOARCH
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: name + "/" + inside, Mode: 0o755, Size: int64(len(program)), Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte(program))
	_ = tw.Close()
	_ = gz.Close()
	write(filepath.Join(web, name+".tar.gz"), archive.String())
	if sum == "" {
		sum = fmt.Sprintf("%x", sha256.Sum256(archive.Bytes()))
	}
	write(filepath.Join(web, "SHA256SUMS"), sum+"  "+name+".tar.gz\n")
	// The last argument but one is the file to write, the last the address.
	write(filepath.Join(tools, "curl"), "#!/bin/sh\nwhile [ $# -gt 2 ]; do shift; done\n[ -z \"$SLOW\" ] || { : >\"$SLOW\"; sleep 60; }\ncp \"$WEB/${2##*/}\" \"$1\"\n")
	t.Setenv("PATH", tools+":/usr/bin:/bin:/usr/sbin:/sbin")
	t.Setenv("WEB", web)
	t.Setenv("HOME", home)
	t.Setenv("TMPDIR", dir)
	c, err := at(exe, runtime.GOOS, "abc")
	if err != nil {
		t.Fatal(err)
	}
	return c, exe
}

// has fails unless exe is of version and nothing but it was left where it is.
func has(t *testing.T, c Copy, exe, version string) {
	t.Helper()
	if body, err := os.ReadFile(exe); err != nil || !strings.Contains(string(body), version) {
		t.Errorf("the program is %q (%v), want %s", body, err, version)
	}
	if list, _ := os.ReadDir(c.folder); len(list) != 1 {
		t.Errorf("beside the program: %v", list)
	}
}

func TestInstallReplacesTheCopyAndNothingElse(t *testing.T) {
	c, exe := installed(t, "", "#!/bin/sh\necho 0.3.0\n")
	if err := c.Install(t.Context(), "0.3.0", io.Discard); err != nil {
		t.Fatal(err)
	}
	has(t, c, exe, "0.3.0")
	home, _ := os.ReadDir(os.Getenv("HOME"))
	if len(home) != 1 {
		t.Errorf("the update put more in the home folder: %v", home)
	}
}

func TestAFailedInstallLeavesTheCopy(t *testing.T) {
	for _, c := range []struct{ sum, program, wrong string }{
		{strings.Repeat("a", 64), "#!/bin/sh\necho 0.3.0\n", "checksum mismatch"},
		{"", "#!/bin/sh\nexit 1\n", "does not run"},
	} {
		t.Run(c.wrong, func(t *testing.T) {
			here, exe := installed(t, c.sum, c.program)
			if err := here.Install(t.Context(), "0.3.0", io.Discard); err == nil || !strings.Contains(err.Error(), c.wrong) || strings.Contains(err.Error(), "pig-roam-install") {
				t.Errorf("%v", err)
			}
			has(t, here, exe, "0.2.0")
		})
	}
}

func TestAnInstallEndsAtOnceWhenCancelledAndRunsAlone(t *testing.T) {
	c, exe := installed(t, "", "#!/bin/sh\necho 0.3.0\n")
	began := filepath.Join(t.TempDir(), "began")
	t.Setenv("SLOW", began)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ended := make(chan error, 1)
	go func() { ended <- c.Install(ctx, "0.3.0", io.Discard) }()
	for {
		if _, err := os.Stat(began); err == nil {
			break
		}
		select {
		case err := <-ended:
			t.Fatalf("the download did not begin: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := c.Install(t.Context(), "0.3.0", io.Discard); err == nil || !strings.Contains(err.Error(), "another update") {
		t.Errorf("a second update at once: %v", err)
	}
	cancel()
	if err := <-ended; err == nil {
		t.Error("a cancelled update says that it is done")
	}
	has(t, c, exe, "0.2.0")
	if left, _ := filepath.Glob(filepath.Join(os.Getenv("TMPDIR"), "tmp.*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestQuietWhereThePersonAskedForIt(t *testing.T) {
	for _, name := range []string{"PI_OFFLINE", "PIG_OFFLINE", "PI_SKIP_VERSION_CHECK"} {
		t.Setenv(name, "")
	}
	if Quiet() {
		t.Error("quiet unasked")
	}
	for _, name := range []string{"PI_OFFLINE", "PIG_OFFLINE", "PI_SKIP_VERSION_CHECK"} {
		t.Setenv(name, "1")
		if !Quiet() {
			t.Errorf("%s has no effect", name)
		}
		t.Setenv(name, "")
	}
}

func TestNewestEnforcesHTTPSAndFollowsPagination(t *testing.T) {
	// Reject non-loopback http:// and unsupported schemes.
	for _, bad := range []string{"http://example.com/releases", "file:///etc/passwd", "ftp://127.0.0.1/x"} {
		t.Setenv(releasesEnv, bad)
		if _, err := Newest(t.Context(), "0.2.0"); err == nil {
			t.Errorf("expected error for releases URL %q", bad)
		}
	}
	for _, goodLoopback := range []string{"http://127.0.0.1:8080/r", "http://localhost:8080/r", "http://[::1]:8080/r", "https://example.com/r"} {
		if _, err := validateReleasesURL(goodLoopback); err != nil {
			t.Errorf("validateReleasesURL(%q) = %v", goodLoopback, err)
		}
	}

	// Follow Link rel="next" across pages, bounded at maxReleasePages.
	var pageCalls int
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pageCalls++
		switch r.URL.Query().Get("page") {
		case "":
			w.Header().Set("Link", `<`+srv.URL+`?page=2>; rel="next", <`+srv.URL+`?page=99>; rel="last"`)
			_, _ = io.WriteString(w, `[{"tag_name":"apps/pig-roam/v0.3.0"}]`)
		case "2":
			_, _ = io.WriteString(w, `[{"tag_name":"apps/pig-roam/v0.4.0"}]`)
		}
	}))
	defer srv.Close()
	t.Setenv(releasesEnv, srv.URL)
	got, err := Newest(t.Context(), "0.2.0")
	if err != nil || got != "0.4.0" || pageCalls != 2 {
		t.Fatalf("paginated Newest = %q (%v) calls=%d", got, err, pageCalls)
	}

	// Infinite pagination stops at maxReleasePages.
	var loopCalls int
	var loopSrv *httptest.Server
	loopSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		loopCalls++
		w.Header().Set("Link", fmt.Sprintf(`<%s?page=%d>; rel="next"`, loopSrv.URL, loopCalls+1))
		_, _ = io.WriteString(w, `[{"tag_name":"apps/pig-roam/v0.3.0"}]`)
	}))
	defer loopSrv.Close()
	t.Setenv(releasesEnv, loopSrv.URL)
	got, err = Newest(t.Context(), "0.2.0")
	if err != nil || got != "0.3.0" || loopCalls != maxReleasePages {
		t.Fatalf("bounded pagination = %q (%v) calls=%d want %d", got, err, loopCalls, maxReleasePages)
	}
}

func TestInstallCapsStderrAndSurfacesTrailingLines(t *testing.T) {
	// Direct tailBuffer cap test.
	tb := &tailBuffer{limit: 16}
	_, _ = tb.Write([]byte("0123456789"))
	_, _ = tb.Write([]byte("abcdefghijklmnop"))
	if got := tb.String(); got != "abcdefghijklmnop" {
		t.Fatalf("tailBuffer = %q", got)
	}
	_, _ = tb.Write([]byte("XYZ"))
	if got := tb.String(); got != "defghijklmnopXYZ" {
		t.Fatalf("tailBuffer after small append = %q", got)
	}

	// When installer fails without "pig-roam-install: error: ", trailing stderr lines are surfaced.
	dir := t.TempDir()
	exe := filepath.Join(dir, "pig-roam")
	if runtime.GOOS == "darwin" {
		exe = filepath.Join(dir, "PiG Roam.app/Contents/MacOS/PiG Roam")
		if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(exe, []byte("#!/bin/sh\necho 0.2.0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	c, err := at(exe, runtime.GOOS, "abc")
	if err != nil {
		t.Fatal(err)
	}
	tools := filepath.Join(dir, "tools")
	if err := os.MkdirAll(tools, 0o755); err != nil {
		t.Fatal(err)
	}
	// Make mktemp fail after writing stderr; install.sh runs mktemp directly under `set -e`
	// without `fail()`, exercising non-zero exit without "pig-roam-install: error: ".
	if err := os.WriteFile(filepath.Join(tools, "mktemp"), []byte("#!/bin/sh\necho noisy-line-1 >&2\necho fatal-tail-reason >&2\nexit 2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tools+":/usr/bin:/bin")
	if err := c.Install(t.Context(), "0.3.0", io.Discard); err == nil || !strings.Contains(err.Error(), "fatal-tail-reason") {
		t.Fatalf("expected trailing stderr in error, got %v", err)
	}
}
