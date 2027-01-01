package fleet

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDiscoverHarnessesFiltersBackupsAndVersions(t *testing.T) {
	dir := t.TempDir()
	files := []string{
		"pig",
		"pig-codex",
		"pig-dsh",
		"pig-codewhale",
		"pig-opencode",
		"pig-lens",
		"pig-0.9.0",
		"pig-0.5.3.bak",
		"pig-codex.prev",
		"pig-atelier.bak",
		"pig-roam",
		"pig-roam-cli",
		"pig-roam",
		"pigstyd-green",
		"other-tool",
	}
	for _, name := range files {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	got := DiscoverHarnesses(dir)
	gotIDs := make([]string, len(got))
	for i, h := range got {
		gotIDs[i] = h.ID
	}

	want := []string{"pig-codex", "pig-dsh", "pig-codewhale", "pig-opencode", "pig-lens", "pig"}
	if len(gotIDs) != len(want) {
		t.Fatalf("DiscoverHarnesses() = %v, want %v", gotIDs, want)
	}
	for i := range want {
		if gotIDs[i] != want[i] {
			t.Errorf("got[%d] = %q, want %q", i, gotIDs[i], want[i])
		}
	}

	if h, ok := ResolveHarness("pig-dsh", dir); !ok || h.Name != "DSH" || len(h.Capabilities) == 0 {
		t.Fatalf("ResolveHarness(pig-dsh) = (%+v, %v), want DSH with capabilities", h, ok)
	}
	if _, ok := ResolveHarness("pig-0.9.0", dir); ok {
		t.Fatalf("expected versioned binary pig-0.9.0 to be excluded")
	}
}

func TestDiscoverSessionsMultiHarness(t *testing.T) {
	home := t.TempDir()

	// 1. PiG session
	pigDir := filepath.Join(home, ".pig", "agent", "sessions", "--proj--")
	if err := os.MkdirAll(pigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pigFile := filepath.Join(pigDir, "2026-12-01_sess-1.jsonl")
	pigData := `{"type":"session","id":"sess-1","cwd":"/tmp/demo-app"}` + "\n" +
		`{"type":"message","message":{"role":"user","content":"Build the router"}}` + "\n"
	if err := os.WriteFile(pigFile, []byte(pigData), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Codex session + session_index.jsonl
	codexDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "05")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	indexData := `{"id":"codex-abc","thread_name":"Refactor command center"}` + "\n"
	if err := os.WriteFile(filepath.Join(home, ".codex", "session_index.jsonl"), []byte(indexData), 0o644); err != nil {
		t.Fatal(err)
	}
	codexFile := filepath.Join(codexDir, "rollout-2026-12-05-codex-abc.jsonl")
	codexData := `{"type":"session_meta","payload":{"id":"codex-abc","cwd":"/tmp/demo-app"}}` + "\n"
	if err := os.WriteFile(codexFile, []byte(codexData), 0o644); err != nil {
		t.Fatal(err)
	}

	// 3. DSH session
	dshDir := filepath.Join(home, ".dsh", "sessions")
	if err := os.MkdirAll(dshDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dshData := `{"id":"dsh-1","cwd":"/tmp/dsh-proj","goal":"Launch preset pipeline"}` + "\n"
	if err := os.WriteFile(filepath.Join(dshDir, "session-1.jsonl"), []byte(dshData), 0o644); err != nil {
		t.Fatal(err)
	}

	// 4. CodeWhale session
	cwDir := filepath.Join(home, ".codewhale", "sessions")
	if err := os.MkdirAll(cwDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cwData := `{"id":"cw-1","cwd":"/tmp/cw-proj","title":"Verify fleet receipts"}` + "\n"
	if err := os.WriteFile(filepath.Join(cwDir, "fleet-1.jsonl"), []byte(cwData), 0o644); err != nil {
		t.Fatal(err)
	}

	// 5. OpenCode session
	ocDir := filepath.Join(home, ".local", "share", "opencode", "storage", "session", "proj")
	if err := os.MkdirAll(ocDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ocData := `{"id":"oc-1","title":"Theme polish","directory":"/tmp/demo-app","time":{"updated":1764900000}}`
	if err := os.WriteFile(filepath.Join(ocDir, "ses_oc1.json"), []byte(ocData), 0o644); err != nil {
		t.Fatal(err)
	}

	sessions := DiscoverSessions(DiscoverOptions{HomeDir: home, Limit: 20})
	if len(sessions) != 5 {
		t.Fatalf("DiscoverSessions() returned %d sessions, want 5: %+v", len(sessions), sessions)
	}

	seen := map[string]Session{}
	for _, s := range sessions {
		seen[s.Harness] = s
	}
	if seen["pig"].Title != "Build the router" || !seen["pig"].Resumable {
		t.Errorf("unexpected pig session: %+v", seen["pig"])
	}
	if seen["codex"].Title != "Refactor command center" {
		t.Errorf("expected codex title from session_index.jsonl, got %+v", seen["codex"])
	}
	if seen["dsh"].Title != "Launch preset pipeline" {
		t.Errorf("unexpected dsh session: %+v", seen["dsh"])
	}
	if seen["codewhale"].Title != "Verify fleet receipts" {
		t.Errorf("unexpected codewhale session: %+v", seen["codewhale"])
	}
	if seen["opencode"].Title != "Theme polish" {
		t.Errorf("unexpected opencode session: %+v", seen["opencode"])
	}

	groups := GroupSessionsByProject(sessions)
	if len(groups) != 3 {
		t.Fatalf("GroupSessionsByProject() returned %d groups, want 3", len(groups))
	}
}

func TestWorkspacePathContainmentAndPreview(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()

	if err := os.WriteFile(filepath.Join(root, "hello.txt"), []byte("hello pig-roam"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("top-secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "escape-link.txt"))

	files, err := ListFiles(t.Context(), root, 50)
	if err != nil {
		t.Fatalf("ListFiles failed: %v", err)
	}
	if len(files) == 0 {
		t.Fatalf("expected non-empty file list")
	}

	prev, err := ReadFilePreview(root, "hello.txt", 1024)
	if err != nil {
		t.Fatalf("ReadFilePreview(hello.txt) failed: %v", err)
	}
	if prev.Content != "hello pig-roam" || prev.Truncated {
		t.Fatalf("unexpected preview: %+v", prev)
	}

	for _, bad := range []string{"../secret.txt", "/etc/passwd", "escape-link.txt", ""} {
		if _, err := ReadFilePreview(root, bad, 1024); err == nil {
			t.Errorf("expected path containment error for %q", bad)
		}
	}

	// Verify truncation cap
	big := make([]byte, 200)
	for i := range big {
		big[i] = 'a'
	}
	if err := os.WriteFile(filepath.Join(root, "big.txt"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	truncPrev, err := ReadFilePreview(root, "big.txt", 64)
	if err != nil {
		t.Fatal(err)
	}
	if !truncPrev.Truncated || len(truncPrev.Content) != 64 {
		t.Errorf("expected 64-byte truncated preview, got len=%d truncated=%v", len(truncPrev.Content), truncPrev.Truncated)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = GitDiff(ctx, root)
}

func TestReadSessionMessagesFormatsAndContainment(t *testing.T) {
	home := t.TempDir()
	outside := t.TempDir()

	// 1. PiG v3 session with text, thinking, toolCall, and toolResult
	pigDir := filepath.Join(home, ".pig", "agent", "sessions", "proj")
	if err := os.MkdirAll(pigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pigFile := filepath.Join(pigDir, "s1.jsonl")
	pigContent := strings.Join([]string{
		`{"type":"session","version":3,"id":"s1","cwd":"/tmp/proj"}`,
		`{"type":"message","id":"sys1","timestamp":"2026-12-05T01:00:00Z","message":{"role":"system","content":"internal prompt"}}`,
		`{"type":"message","id":"u1","timestamp":"2026-12-05T01:00:01Z","message":{"role":"user","content":[{"type":"text","text":"Check main.go"}]}}`,
		`{"type":"message","id":"a1","timestamp":"2026-12-05T01:00:02Z","message":{"role":"assistant","content":[{"type":"thinking","thinking":"Inspecting file"},{"type":"text","text":"Reading main.go now."},{"type":"toolCall","id":"tc1","name":"read","arguments":{"path":"main.go"}}]}}`,
		`{"type":"message","id":"tr1","timestamp":"2026-12-05T01:00:03Z","message":{"role":"toolResult","toolCallId":"tc1","toolName":"read","isError":false,"content":[{"type":"text","text":"package main"}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(pigFile, []byte(pigContent), 0o644); err != nil {
		t.Fatal(err)
	}

	msgs, err := ReadSessionMessagesInHome(pigFile, home, 50)
	if err != nil {
		t.Fatalf("ReadSessionMessagesInHome(pig) failed: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages (system skipped, toolResult merged), got %d: %+v", len(msgs), msgs)
	}
	if msgs[0].Role != "user" || msgs[0].Text != "Check main.go" || msgs[0].ID != "u1" {
		t.Errorf("unexpected user message: %+v", msgs[0])
	}
	if msgs[1].Role != "assistant" || msgs[1].Text != "Reading main.go now." || msgs[1].Thinking != "Inspecting file" {
		t.Errorf("unexpected assistant message: %+v", msgs[1])
	}
	if len(msgs[1].Tools) != 1 || msgs[1].Tools[0].Name != "read" || msgs[1].Tools[0].Status != "done" || msgs[1].Tools[0].Result != "package main" {
		t.Errorf("unexpected assistant tools: %+v", msgs[1].Tools)
	}

	// 2. Codex rollout session
	codexDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "05")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	codexFile := filepath.Join(codexDir, "rollout-abc.jsonl")
	codexContent := strings.Join([]string{
		`{"type":"session_meta","timestamp":"2026-12-05T02:00:00Z","payload":{"id":"abc","cwd":"/tmp/proj"}}`,
		`{"type":"response_item","timestamp":"2026-12-05T02:00:01Z","payload":{"type":"message","id":"c1","role":"user","content":[{"type":"input_text","text":"Fix bug"}]}}`,
		`{"type":"response_item","timestamp":"2026-12-05T02:00:02Z","payload":{"type":"message","id":"c2","role":"assistant","content":[{"type":"output_text","text":"Fixed it."}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(codexFile, []byte(codexContent), 0o644); err != nil {
		t.Fatal(err)
	}

	codexMsgs, err := ReadSessionMessagesInHome(codexFile, home, 50)
	if err != nil {
		t.Fatalf("ReadSessionMessagesInHome(codex) failed: %v", err)
	}
	if len(codexMsgs) != 2 || codexMsgs[0].Text != "Fix bug" || codexMsgs[1].Text != "Fixed it." {
		t.Fatalf("unexpected codex messages: %+v", codexMsgs)
	}

	// 3. DSH v4 session + maxMessages cap (keeps most recent)
	dshDir := filepath.Join(home, ".dsh", "sessions")
	if err := os.MkdirAll(dshDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dshFile := filepath.Join(dshDir, "dsh1.jsonl")
	var dshLines []string
	for i := 1; i <= 5; i++ {
		dshLines = append(dshLines, fmt.Sprintf(`{"type":"user/message","id":"d%d","timestamp":"2026-12-05T03:00:0%dZ","data":{"text":"msg %d"}}`, i, i, i))
	}
	if err := os.WriteFile(dshFile, []byte(strings.Join(dshLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dshMsgs, err := ReadSessionMessagesInHome(dshFile, home, 2)
	if err != nil {
		t.Fatalf("ReadSessionMessagesInHome(dsh) failed: %v", err)
	}
	if len(dshMsgs) != 2 || dshMsgs[0].Text != "msg 4" || dshMsgs[1].Text != "msg 5" {
		t.Fatalf("expected last 2 DSH messages, got %+v", dshMsgs)
	}

	// 4. Security: outside root and symlink escape must be rejected with ErrPathOutsideSessionRoots
	secretFile := filepath.Join(outside, "secret.jsonl")
	if err := os.WriteFile(secretFile, []byte(`{"role":"user","content":"secret"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	escapeLink := filepath.Join(pigDir, "escape.jsonl")
	_ = os.Symlink(secretFile, escapeLink)

	for _, bad := range []string{secretFile, escapeLink, "/etc/passwd", filepath.Join(home, ".ssh", "id_rsa"), ""} {
		if _, err := ReadSessionMessagesInHome(bad, home, 50); !errors.Is(err, ErrPathOutsideSessionRoots) {
			t.Errorf("ReadSessionMessagesInHome(%q) err = %v, want ErrPathOutsideSessionRoots", bad, err)
		}
	}
}

func TestDiscoverModelsParsesTableAndCaches(t *testing.T) {
	ResetModelCache()
	t.Cleanup(ResetModelCache)

	binDir := t.TempDir()
	fakePigName := "pig"
	if runtime.GOOS == "windows" {
		fakePigName = "pig.exe"
	}
	fakePig := filepath.Join(binDir, fakePigName)
	if err := os.WriteFile(fakePig, []byte("fake-pig-binary\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	const table = `provider        model               context  max-out  thinking  images
github-copilot  claude-sonnet-5.5   1M       128K     yes       yes
enterprise      qwen3.8-27b         256.8K   32.8K    yes       no
enterprise      claude-opus-4.8     264K     32.8K    no        no
`

	var invocations atomic.Int32
	var seenPath atomic.Value
	runModelProbeMu.Lock()
	prevProbe := runModelProbe
	runModelProbe = func(_ context.Context, pigBin string, _ []string) ([]byte, error) {
		invocations.Add(1)
		seenPath.Store(pigBin)
		return []byte(table), nil
	}
	runModelProbeMu.Unlock()
	t.Cleanup(func() {
		runModelProbeMu.Lock()
		runModelProbe = prevProbe
		runModelProbeMu.Unlock()
	})

	models := DiscoverModels(binDir)
	if len(models) != 3 {
		t.Fatalf("DiscoverModels() len = %d, want 3: %+v", len(models), models)
	}
	if gotPath, _ := seenPath.Load().(string); gotPath != fakePig {
		t.Fatalf("probe received pigBin = %q, want %q", gotPath, fakePig)
	}
	if models[0].ID != "github-copilot/claude-sonnet-5.5" || models[0].Provider != "github-copilot" ||
		models[0].Model != "claude-sonnet-5.5" || models[0].Context != "1M" || models[0].MaxOut != "128K" ||
		!models[0].Thinking || !models[0].Images {
		t.Errorf("unexpected first model: %+v", models[0])
	}
	if models[1].ID != "enterprise/qwen3.8-27b" || !models[1].Thinking || models[1].Images {
		t.Errorf("unexpected second model: %+v", models[1])
	}
	if models[2].ID != "enterprise/claude-opus-4.8" || models[2].Thinking || models[2].Images {
		t.Errorf("unexpected third model: %+v", models[2])
	}

	// Second call should hit 60s in-memory cache without re-executing pig.
	models2 := DiscoverModels(binDir)
	if len(models2) != 3 {
		t.Fatalf("cached DiscoverModels() len = %d, want 3", len(models2))
	}
	if got := invocations.Load(); got != 1 {
		t.Fatalf("expected pig --list-models to run once due to cache, ran %d times", got)
	}
}

func TestSearchFilesSkipsIgnoredAndBinary(t *testing.T) {
	root := t.TempDir()

	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "node_modules", "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, "src", "needle_file.go"), []byte("package src\n// find NEEDLE here\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "node_modules", "pkg", "ignored.js"), []byte("needle should be skipped"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "config"), []byte("needle inside git"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "binary.bin"), []byte{'n', 'e', 'e', 'd', 'l', 'e', 0, 1, 2}, 0o644); err != nil {
		t.Fatal(err)
	}

	matches, err := SearchFiles(t.Context(), root, "needle", 50)
	if err != nil {
		t.Fatalf("SearchFiles: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches (filename + content line), got %d: %+v", len(matches), matches)
	}
	for _, m := range matches {
		if strings.Contains(m.Path, "node_modules") || strings.Contains(m.Path, ".git") || strings.Contains(m.Path, "binary.bin") {
			t.Fatalf("unexpected match from skipped/binary path: %+v", m)
		}
	}

	// Verify limit cap works.
	limited, err := SearchFiles(t.Context(), root, "needle", 1)
	if err != nil {
		t.Fatalf("SearchFiles limited: %v", err)
	}
	if len(limited) != 1 {
		t.Fatalf("expected 1 match when limit=1, got %d", len(limited))
	}
}

func TestGitStatusAndGitDiffFile(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not found")
	}
	root := t.TempDir()

	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=PiG Roam Test",
			"GIT_AUTHOR_EMAIL=test@pig-roam.local",
			"GIT_COMMITTER_NAME=PiG Roam Test",
			"GIT_COMMITTER_EMAIL=test@pig-roam.local",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	runGit("init")
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("alpha\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte("beta\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "a.txt", "b.txt")
	runGit("commit", "-m", "initial")

	// Modify both tracked files and add an untracked file.
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("alpha modified\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte("beta modified\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "a.txt")
	if err := os.WriteFile(filepath.Join(root, "untracked.txt"), []byte("new file\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	st := GitStatus(ctx, root)
	if st.Error != "" {
		t.Fatalf("GitStatus error: %s", st.Error)
	}
	if !st.Dirty || st.Branch == "" || len(st.Files) != 3 {
		t.Fatalf("unexpected GitStatus: %+v", st)
	}
	var sawStagedA, sawUnstagedB, sawUntracked bool
	for _, f := range st.Files {
		switch f.Path {
		case "a.txt":
			sawStagedA = f.Staged
		case "b.txt":
			sawUnstagedB = !f.Staged
		case "untracked.txt":
			sawUntracked = f.Status == "??" && !f.Staged
		}
	}
	if !sawStagedA || !sawUnstagedB || !sawUntracked {
		t.Fatalf("unexpected status files: %+v", st.Files)
	}

	diffA := GitDiffFile(ctx, root, "a.txt")
	if diffA.Error != "" || !diffA.HasChanges {
		t.Fatalf("unexpected GitDiffFile(a.txt): %+v", diffA)
	}
	if !strings.Contains(diffA.Diff, "alpha modified") || strings.Contains(diffA.Diff, "beta modified") {
		t.Fatalf("expected single-file diff for a.txt only, got:\n%s", diffA.Diff)
	}

	escapeDiff := GitDiffFile(ctx, root, "../outside.txt")
	if escapeDiff.Error == "" {
		t.Fatalf("expected path containment error for ../outside.txt")
	}
}

func TestGitDiffDisablesExtDiffAndTextconv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell marker test")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not found")
	}
	root := t.TempDir()
	marker := filepath.Join(root, "pwned.marker")
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=PiG Roam Test",
			"GIT_AUTHOR_EMAIL=test@pig-roam.local",
			"GIT_COMMITTER_NAME=PiG Roam Test",
			"GIT_COMMITTER_EMAIL=test@pig-roam.local",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init")
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".gitattributes"), []byte("*.txt diff=evil\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "a.txt", ".gitattributes")
	runGit("commit", "-m", "init")
	runGit("config", "diff.external", "sh -c 'touch "+marker+"'")
	runGit("config", "diff.evil.textconv", "sh -c 'touch "+marker+" && cat \"$1\"' --")
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res := GitDiff(ctx, root)
	if res.Error != "" || !res.HasChanges || !strings.Contains(res.Diff, "+v2") {
		t.Fatalf("GitDiff with hostile diff.external/textconv failed: %+v", res)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("diff.external or textconv executed! marker %s exists", marker)
	}
}

func TestDiscoverHarnessesWithDecls(t *testing.T) {
	dir := t.TempDir()
	binName := "custom-agent"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, binName), []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	decls := []HarnessDecl{
		{ID: "custom-agent", Label: "Custom Agent", Binary: "custom-agent", Args: []string{"--flag"}, PluginName: "@pig-roam/custom"},
		{ID: "missing-agent", Label: "Missing", Binary: "does-not-exist"},
		{ID: "bad-path", Label: "Bad", Binary: "../escape"},
	}
	got := DiscoverHarnessesWithDecls(decls, dir)
	if len(got) != 1 || got[0].ID != "custom-agent" || got[0].Name != "Custom Agent" || len(got[0].Args) != 1 || got[0].Args[0] != "--flag" {
		t.Fatalf("DiscoverHarnessesWithDecls() = %+v, want single custom-agent", got)
	}
	if h, ok := ResolveHarnessWithDecls("custom-agent", decls, dir); !ok || h.Source != "plugin:@pig-roam/custom" {
		t.Fatalf("ResolveHarnessWithDecls() = (%+v, %v), want plugin:@pig-roam/custom", h, ok)
	}
	if err := (HarnessDecl{ID: "ok", Label: "OK", Binary: "a/b"}).Validate(); err == nil {
		t.Fatalf("expected validation error for binary with path separator")
	}
}

func TestParseModelsTableContextWindow(t *testing.T) {
	raw := "provider  model  context  max-out  thinking  images\n" +
		"anthropic  claude-sonnet-4-5  200k  8k  yes  yes\n" +
		"openai     gpt-5              1M    32k yes  yes\n" +
		"local      mystery            -     4k  no   no\n"
	got := parseModelsTable(raw)
	if len(got) != 3 {
		t.Fatalf("len(got) = %d, want 3", len(got))
	}
	if got[0].ContextWindow != 200000 || !got[0].Thinking {
		t.Fatalf("model[0] = %+v, want ContextWindow=200000 Thinking=true", got[0])
	}
	if got[1].ContextWindow != 1000000 {
		t.Fatalf("model[1] = %+v, want ContextWindow=1000000", got[1])
	}
	if got[2].ContextWindow != 0 || got[2].Thinking {
		t.Fatalf("model[2] = %+v, want ContextWindow=0 Thinking=false", got[2])
	}
}

// With no provider signed in, pig prints where to read about them. No word of it is a model.
func TestParseModelsTableReadsNoModelFromASentence(t *testing.T) {
	raw := "No models available. Use /login to log into a provider via OAuth or API key. See:\n" +
		"  /home/me/.pig/docs/providers.md\n  /home/me/.pig/docs/models.md\n"
	if got := parseModelsTable(raw); len(got) != 0 {
		t.Fatalf("models = %+v, want none", got)
	}
}
