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
		return ShellConfig{Shell: `C:\Program Files\Git\bin\bash.exe`, Args: []string{"-c"}}, nil
	}
	cached := cacheShellConfigFor("windows", resolve, func(string) bool { return present })

	cfg1, err := cached()
	if err != nil || calls != 1 || cfg1.Shell == "" {
		t.Fatalf("first call: cfg=%+v err=%v calls=%d", cfg1, err, calls)
	}
	cfg2, err := cached()
	if err != nil || calls != 1 || cfg2.Shell != cfg1.Shell {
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
		return ShellConfig{Shell: "/bin/bash"}, nil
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

// Ports packages/coding-agent/test/tools.test.ts (v1.12.0+8af3093b):
// "tool paths with Unicode spaces"
func TestToolPathsWithUnicodeSpacesUpstream(t *testing.T) {
	const cjk = "会議\u3000メモ.md"
	const screenshot = "Screenshot 2024-01-01 at 10.00.00\u202FAM.txt"

	t.Run("reads and edits a U+3000 name, not its plain-space sibling", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, cjk), []byte("ideographic\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "会議 メモ.md"), []byte("plain\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		readTool := &ReadTool{CWD: dir}
		readArgs, _ := json.Marshal(map[string]any{"path": cjk})
		res, err := readTool.Execute(t.Context(), "r1", readArgs, nil)
		if err != nil || res.IsError || !strings.Contains(res.Text(), "ideographic") {
			t.Fatalf("read U+3000 = (%v, %+v)", err, res)
		}
		editTool := &EditTool{CWD: dir, Queue: NewFileMutationQueue()}
		editArgs, _ := json.Marshal(map[string]any{
			"path":  cjk,
			"edits": []map[string]string{{"oldText": "ideographic", "newText": "updated"}},
		})
		res, err = editTool.Execute(t.Context(), "e1", editArgs, nil)
		if err != nil || res.IsError {
			t.Fatalf("edit U+3000 = (%v, %+v)", err, res)
		}
		if got, _ := os.ReadFile(filepath.Join(dir, cjk)); string(got) != "updated\n" {
			t.Fatalf("cjk content = %q, want updated\\n", got)
		}
		if got, _ := os.ReadFile(filepath.Join(dir, "会議 メモ.md")); string(got) != "plain\n" {
			t.Fatalf("plain sibling modified: %q", got)
		}
	})

	t.Run("writes a U+3000 or U+00A0 name exactly", func(t *testing.T) {
		dir := t.TempDir()
		writeTool := &WriteTool{CWD: dir, Queue: NewFileMutationQueue()}
		for _, name := range []string{cjk, "non\u00A0breaking.txt"} {
			args, _ := json.Marshal(map[string]any{"path": name, "content": "exact"})
			res, err := writeTool.Execute(t.Context(), "w1", args, nil)
			if err != nil || res.IsError {
				t.Fatalf("write %q = (%v, %+v)", name, err, res)
			}
			got, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil || string(got) != "exact" {
				t.Fatalf("read back %q = (%q, %v)", name, got, err)
			}
		}
	})

	t.Run("edits a macOS screenshot name typed with a plain space, and writes that spelling as a new file", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, screenshot), []byte("before\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		typed := strings.ReplaceAll(screenshot, "\u202F", " ")
		editTool := &EditTool{CWD: dir, Queue: NewFileMutationQueue()}
		editArgs, _ := json.Marshal(map[string]any{
			"path":  typed,
			"edits": []map[string]string{{"oldText": "before", "newText": "after"}},
		})
		res, err := editTool.Execute(t.Context(), "e2", editArgs, nil)
		if err != nil || res.IsError {
			t.Fatalf("edit screenshot = (%v, %+v)", err, res)
		}
		if got, _ := os.ReadFile(filepath.Join(dir, screenshot)); string(got) != "after\n" {
			t.Fatalf("screenshot content = %q", got)
		}
		writeTool := &WriteTool{CWD: dir, Queue: NewFileMutationQueue()}
		writeArgs, _ := json.Marshal(map[string]any{"path": typed, "content": "new file"})
		res, err = writeTool.Execute(t.Context(), "w2", writeArgs, nil)
		if err != nil || res.IsError {
			t.Fatalf("write typed = (%v, %+v)", err, res)
		}
		if got, _ := os.ReadFile(filepath.Join(dir, typed)); string(got) != "new file" {
			t.Fatalf("typed file content = %q", got)
		}
		if got, _ := os.ReadFile(filepath.Join(dir, screenshot)); string(got) != "after\n" {
			t.Fatalf("screenshot overwritten: %q", got)
		}
	})

	t.Run("lists a folder whose name holds U+3000", func(t *testing.T) {
		dir := t.TempDir()
		sub := "資料\u3000フォルダ"
		if err := os.Mkdir(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, sub, "note.txt"), []byte("hi"), 0o600); err != nil {
			t.Fatal(err)
		}
		lsTool := &LsTool{CWD: dir}
		args, _ := json.Marshal(map[string]any{"path": sub})
		res, err := lsTool.Execute(t.Context(), "ls1", args, nil)
		if err != nil || res.IsError || !strings.Contains(res.Text(), "note.txt") {
			t.Fatalf("ls U+3000 = (%v, %+v)", err, res)
		}
	})
}
