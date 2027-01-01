//go:build windows

package base

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stderr-*")
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stderr
	os.Stderr = f
	func() {
		defer func() { os.Stderr = orig }()
		fn()
	}()
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func setupSyntheticProfile(t *testing.T) (root, profile string) {
	t.Helper()
	root = shortTempDir(t, "p4-win-")
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	profile = filepath.Join(root, "Users", "ann")
	if err := os.MkdirAll(profile, 0o700); err != nil {
		t.Fatal(err)
	}
	if r, err := filepath.EvalSymlinks(profile); err == nil {
		profile = r
	}
	t.Setenv("HOME", profile)
	t.Setenv("USERPROFILE", profile)
	t.Setenv("PIG_ROAM_HOME", "")
	return root, profile
}

// apps/roam/test/files.test.ts:453-458
func TestWindowsInsideFolder(t *testing.T) {
	const profile = `C:\Users\ann`
	for path, want := range map[string]bool{
		`C:\Users\ann\AppData\Local\Pi\pis\default`: true,
		`c:\users\ANN\pi`:        true,
		profile:                  false,
		`C:\Users\anna\pi`:       false,
		`D:\pi`:                  false,
		`C:\Users\ann\..\bob\pi`: false,
	} {
		if got := insideFolder(path, profile); got != want {
			t.Errorf("insideFolder(%q, %q) = %v, want %v", path, profile, got, want)
		}
	}
}

func TestWindowsDataDirProfileBoundaries(t *testing.T) {
	root, profile := setupSyntheticProfile(t)
	// Node's Windows homedir uses USERPROFILE even when a Unix shell sets a different HOME.
	t.Setenv("HOME", root)
	sep := string(filepath.Separator)

	t.Run("missing", func(t *testing.T) {
		var got string
		var err error
		stderr := captureStderr(t, func() { got, err = ExistingDataDir(filepath.Join(profile, "missing")) })
		if err != nil || got != "" || stderr != "" {
			t.Fatalf("ExistingDataDir(missing) = (%q, %v, stderr=%q), want empty", got, err, stderr)
		}
	})

	ops := []struct {
		name string
		fn   func(string) (string, error)
	}{
		{"OpenDataDir", OpenDataDir},
		{"ExistingDataDir", ExistingDataDir},
	}

	cases := []struct {
		name     string
		path     string
		wantDir  string
		wantErr  string
		wantWarn bool
	}{
		{name: "profile", path: profile, wantErr: "must be a directory of PiG Roam's own"},
		{name: "profile-upper", path: strings.ToUpper(profile), wantErr: "must be a directory of PiG Roam's own"},
		{name: "nested", path: filepath.Join(profile, "AppData", "Local", "Pi", "default"), wantDir: filepath.Join(profile, "AppData", "Local", "Pi", "default")},
		{name: "mixed-case", path: filepath.Join(strings.ToUpper(profile), "Pi", "Work"), wantDir: filepath.Join(profile, "Pi", "Work")},
		{name: "sibling-prefix", path: filepath.Join(root, "Users", "anna", "pi"), wantDir: filepath.Join(root, "Users", "anna", "pi"), wantWarn: true},
		{name: "dot-dot", path: profile + sep + ".." + sep + "bob" + sep + "pi", wantDir: filepath.Join(root, "Users", "bob", "pi"), wantWarn: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, op := range ops {
				var got string
				var err error
				stderr := captureStderr(t, func() { got, err = op.fn(tc.path) })
				if tc.wantErr != "" {
					if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
						t.Errorf("%s(%q) err = %v, want %q", op.name, tc.path, err, tc.wantErr)
					}
					continue
				}
				if err != nil {
					t.Fatalf("%s(%q): %v", op.name, tc.path, err)
				}
				if !strings.EqualFold(got, tc.wantDir) {
					t.Errorf("%s(%q) = %q, want %q", op.name, tc.path, got, tc.wantDir)
				}
				if !tc.wantWarn {
					if stderr != "" {
						t.Errorf("%s(%q) unexpected stderr: %q", op.name, tc.path, stderr)
					}
					continue
				}
				lower := strings.ToLower(stderr)
				if !strings.Contains(lower, "outside your profile") ||
					!strings.Contains(lower, strings.ToLower(got)) ||
					!strings.Contains(lower, strings.ToLower(profile)) {
					t.Errorf("%s(%q) stderr = %q, want outside-profile warning naming %q and %q", op.name, tc.path, stderr, got, profile)
				}
			}
		})
	}
}

func TestWindowsPrivateFixtureSocketLifecycle(t *testing.T) {
	_, profile := setupSyntheticProfile(t)
	dataDir, err := OpenDataDir(filepath.Join(profile, "pi"))
	if err != nil {
		t.Fatalf("OpenDataDir: %v", err)
	}
	if checked, err := ExistingDataDir(dataDir); err != nil || !strings.EqualFold(checked, dataDir) {
		t.Fatalf("ExistingDataDir(%q) = (%q, %v)", dataDir, checked, err)
	}

	ctx := context.Background()
	sock := ServerSocketPath(dataDir)
	taken, err := TakeSocket(sock, ctx, func(any) (any, error) {
		return map[string]any{
			"kind": "running", "pid": os.Getpid(), "workers": []int{},
			"port": DefaultPort, "version": "fixture", "startedAt": 1,
		}, nil
	})
	if err != nil || taken.Kind != TakeTaken {
		t.Fatalf("TakeSocket = (%v, %v), want taken", taken, err)
	}
	defer func() { _ = taken.Socket.Release() }()

	if held, err := TakeSocket(sock, ctx, nil); err != nil || held.Kind != TakeHeld {
		t.Fatalf("second TakeSocket = (%v, %v), want held", held, err)
	}
	if rep, err := AskServer(dataDir, ServerRequest{Kind: "status"}, AskTimeout); err != nil || rep.Kind != ReplyAnswered || rep.Answer.Kind != "running" || rep.Answer.Port != DefaultPort {
		t.Fatalf("AskServer = (%+v, %v), want running on %d", rep, err, DefaultPort)
	}
	if err := taken.Socket.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if after, err := AskServer(dataDir, ServerRequest{Kind: "status"}, AskTimeout); err != nil || after.Kind != ReplyNone {
		t.Fatalf("AskServer after Release = (%+v, %v), want ReplyNone", after, err)
	}
}
