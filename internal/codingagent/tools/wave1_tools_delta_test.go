package tools

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestReadCandidatesPreservesWrittenAndGeneratesVariants(t *testing.T) {
	dir := t.TempDir()
	// Plain path with no special chars -> single candidate.
	plain, err := ReadCandidates("plain.txt", dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(plain) != 1 || plain[0].Spelling != "plain.txt" || plain[0].AbsolutePath != filepath.Join(dir, "plain.txt") {
		t.Fatalf("plain candidates = %+v", plain)
	}

	// Screenshot name with AM. -> written first, then NNBSP variant.
	shot, err := ReadCandidates("Screenshot 10.00 AM.png", dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(shot) < 2 || shot[0].Spelling != "Screenshot 10.00 AM.png" || shot[1].Spelling != "Screenshot 10.00\u202FAM.png" {
		t.Fatalf("shot candidates = %+v", shot)
	}

	// Unicode space -> written first (exact), then ASCII-space fallback.
	nbsp, err := ReadCandidates("hello\u00A0world.txt", dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(nbsp) < 2 || nbsp[0].Spelling != "hello\u00A0world.txt" || nbsp[1].Spelling != "hello world.txt" {
		t.Fatalf("nbsp candidates = %+v", nbsp)
	}
}

func TestEditToolFindsVariantSpellingAndReportsShownName(t *testing.T) {
	dir := t.TempDir()
	realName := "Screenshot 10.00\u202FAM.txt"
	if err := os.WriteFile(filepath.Join(dir, realName), []byte("old line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tool := &EditTool{CWD: dir, Queue: NewFileMutationQueue()}
	raw, _ := json.Marshal(map[string]any{
		"path": "Screenshot 10.00 AM.txt",
		"edits": []map[string]string{
			{"oldText": "old line", "newText": "new line"},
		},
	})
	res, err := tool.Execute(context.Background(), "tc-1", raw, nil)
	if err != nil || res.IsError {
		t.Fatalf("edit failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(res.Text(), realName) {
		t.Fatalf("expected result to name found spelling %q, got %q", realName, res.Text())
	}
	got, err := os.ReadFile(filepath.Join(dir, realName))
	if err != nil || string(got) != "new line\n" {
		t.Fatalf("file content = %q, err = %v", got, err)
	}
}

func TestCacheShellConfigWindows(t *testing.T) {
	calls := 0
	present := true
	resolve := func() (ShellConfig, error) {
		calls++
		return ShellConfig{Path: `C:\Program Files\Git\bin\bash.exe`, Args: []string{"-c"}}, nil
	}
	cached := cacheShellConfigFor("windows", resolve, func(string) bool { return present })

	cfg1, err := cached()
	if err != nil || calls != 1 || cfg1.Path == "" {
		t.Fatalf("first call: cfg=%+v err=%v calls=%d", cfg1, err, calls)
	}
	cfg2, err := cached()
	if err != nil || calls != 1 || cfg2.Path != cfg1.Path {
		t.Fatalf("second call should use cache: cfg=%+v err=%v calls=%d", cfg2, err, calls)
	}
	present = false
	_, err = cached()
	if err != nil || calls != 2 {
		t.Fatalf("missing path should re-resolve: err=%v calls=%d", err, calls)
	}

	// Errors are never cached.
	failCalls := 0
	failCached := cacheShellConfigFor("windows", func() (ShellConfig, error) {
		failCalls++
		return ShellConfig{}, errors.New("not found")
	}, func(string) bool { return true })
	_, _ = failCached()
	_, _ = failCached()
	if failCalls != 2 {
		t.Fatalf("failed lookup was cached: calls=%d", failCalls)
	}

	// Non-Windows returns resolve unchanged.
	unixCalls := 0
	unixCached := cacheShellConfigFor("darwin", func() (ShellConfig, error) {
		unixCalls++
		return ShellConfig{Path: "/bin/bash"}, nil
	}, func(string) bool { return true })
	_, _ = unixCached()
	_, _ = unixCached()
	if unixCalls != 2 {
		t.Fatalf("non-windows should not cache: calls=%d", unixCalls)
	}
}

func TestPowerShellTelemetryOptOut(t *testing.T) {
	base := []string{"PATH=/usr/bin", "HOME=/tmp"}
	withOptOut := withPowerShellTelemetryOptOut(base)
	if !slices.Contains(withOptOut, "POWERSHELL_TELEMETRY_OPTOUT=1") {
		t.Fatalf("expected POWERSHELL_TELEMETRY_OPTOUT=1, got %v", withOptOut)
	}
	explicit := []string{"PATH=/usr/bin", "POWERSHELL_TELEMETRY_OPTOUT=0"}
	kept := withPowerShellTelemetryOptOut(explicit)
	if !slices.Equal(kept, explicit) {
		t.Fatalf("expected explicit value preserved, got %v", kept)
	}
}
