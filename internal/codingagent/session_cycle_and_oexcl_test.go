package codingagent

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/internal/fspublish"
)

func loadSessionEntriesFromJSONL(t *testing.T, path, content string) []SessionEntry {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	entries, err := LoadEntriesFromFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []SessionEntry
	for _, e := range entries {
		if se, ok := e.(SessionEntry); ok {
			out = append(out, se)
		}
	}
	return out
}

func TestSessionCyclicAncestryTerminatesWithoutCorruptContext(t *testing.T) {
	const header = `{"type":"session","version":3,"id":"sess-cycle","timestamp":"2026-01-01T00:00:00Z","cwd":"/tmp"}` + "\n"
	msgLine := func(id string, parentID *string, role, text string) string {
		parent := "null"
		if parentID != nil {
			parent = `"` + *parentID + `"`
		}
		return `{"type":"message","id":"` + id + `","parentId":` + parent + `,"timestamp":"2026-01-01T00:00:01Z","message":{"role":"` + role + `","content":"` + text + `","timestamp":1}}` + "\n"
	}
	strPtr := func(s string) *string { return &s }

	cases := []struct {
		name      string
		jsonl     string
		leafID    string
		wantIDs   []string
		wantEmpty bool
	}{
		{
			name: "pure_2_cycle",
			jsonl: header +
				msgLine("a", strPtr("b"), "user", "a") +
				msgLine("b", strPtr("a"), "user", "b"),
			leafID:    "b",
			wantEmpty: true,
		},
		{
			name: "self_cycle",
			jsonl: header +
				msgLine("a", strPtr("a"), "user", "self"),
			leafID:    "a",
			wantEmpty: true,
		},
		{
			name: "child_of_self_cycle",
			jsonl: header +
				msgLine("a", strPtr("a"), "user", "self") +
				msgLine("b", strPtr("a"), "user", "child"),
			leafID:    "b",
			wantEmpty: true,
		},
		{
			name: "malformed_cyclic_prefix_rho",
			jsonl: header +
				msgLine("a", strPtr("b"), "user", "a") +
				msgLine("b", strPtr("a"), "user", "b") +
				msgLine("c", strPtr("b"), "user", "c"),
			leafID:    "c",
			wantEmpty: true,
		},
		{
			name: "missing_parent_stops_at_orphan",
			jsonl: header +
				msgLine("a", strPtr("missing"), "user", "orphan") +
				msgLine("b", strPtr("a"), "user", "child"),
			leafID:  "b",
			wantIDs: []string{"a", "b"},
		},
		{
			name: "legitimate_fork_a_with_unrelated_cycle",
			jsonl: header +
				msgLine("r", nil, "user", "root") +
				msgLine("a1", strPtr("r"), "user", "a1") +
				msgLine("a2", strPtr("a1"), "user", "a2") +
				msgLine("b1", strPtr("r"), "user", "b1") +
				msgLine("b2", strPtr("b1"), "user", "b2") +
				msgLine("x", strPtr("y"), "user", "x") +
				msgLine("y", strPtr("x"), "user", "y"),
			leafID:  "a2",
			wantIDs: []string{"r", "a1", "a2"},
		},
		{
			name: "legitimate_fork_b_with_unrelated_cycle",
			jsonl: header +
				msgLine("r", nil, "user", "root") +
				msgLine("a1", strPtr("r"), "user", "a1") +
				msgLine("a2", strPtr("a1"), "user", "a2") +
				msgLine("b1", strPtr("r"), "user", "b1") +
				msgLine("b2", strPtr("b1"), "user", "b2") +
				msgLine("x", strPtr("y"), "user", "x") +
				msgLine("y", strPtr("x"), "user", "y"),
			leafID:  "b2",
			wantIDs: []string{"r", "b1", "b2"},
		},
		{
			name: "unrelated_cycle_leaf_in_forked_session",
			jsonl: header +
				msgLine("r", nil, "user", "root") +
				msgLine("a1", strPtr("r"), "user", "a1") +
				msgLine("x", strPtr("y"), "user", "x") +
				msgLine("y", strPtr("x"), "user", "y"),
			leafID:    "y",
			wantEmpty: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, tc.name+".jsonl")
			entries := loadSessionEntriesFromJSONL(t, path, tc.jsonl)
			leaf := tc.leafID

			// 1. Standalone BuildSessionContext / BuildContextEntries / BuildSessionProjection.
			ctx := BuildSessionContext(entries, &leaf, nil)
			ctxEntries := BuildContextEntries(entries, &leaf, nil)
			proj := BuildSessionProjection(entries, &leaf, nil)

			if tc.wantEmpty {
				if len(ctx.Messages) != 0 || len(ctxEntries) != 0 || len(proj.Messages) != 0 {
					t.Fatalf("standalone cyclic path not empty: ctx=%d entries=%d proj=%d", len(ctx.Messages), len(ctxEntries), len(proj.Messages))
				}
			} else {
				got := entryIDs(ctxEntries)
				if len(got) != len(tc.wantIDs) {
					t.Fatalf("standalone BuildContextEntries = %v, want %v", got, tc.wantIDs)
				}
				for i := range got {
					if got[i] != tc.wantIDs[i] {
						t.Fatalf("standalone BuildContextEntries[%d] = %q, want %q", i, got[i], tc.wantIDs[i])
					}
				}
				if len(ctx.Messages) != len(tc.wantIDs) || len(proj.Messages) != len(tc.wantIDs) {
					t.Fatalf("standalone message counts: ctx=%d proj=%d want=%d", len(ctx.Messages), len(proj.Messages), len(tc.wantIDs))
				}
			}

			// 2. Live Session loaded from file: GetBranch, BranchRefs, BuildContext, BuildSessionProjection.
			sm := NewSessionManagerWithDir(dir, dir)
			sess, err := sm.Load(path)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			branch := sess.GetBranch(leaf)
			refs := sess.BranchRefs(leaf)
			msgs := sess.BuildContext(&leaf)
			if err := sess.SetLeafID(&leaf); err != nil {
				t.Fatalf("SetLeafID(%q): %v", leaf, err)
			}
			liveProj := sess.BuildSessionProjection()
			liveView := sess.BuildSessionProjectionView()

			if tc.wantEmpty {
				if len(branch) != 0 || len(refs) != 0 || len(msgs) != 0 || len(liveProj.Messages) != 0 || len(liveView.Messages) != 0 {
					t.Fatalf("live cyclic session not empty: branch=%d refs=%d msgs=%d proj=%d view=%d",
						len(branch), len(refs), len(msgs), len(liveProj.Messages), len(liveView.Messages))
				}
			} else {
				got := entryIDs(branch)
				if len(got) != len(tc.wantIDs) || len(refs) != len(tc.wantIDs) || len(msgs) != len(tc.wantIDs) || len(liveProj.Messages) != len(tc.wantIDs) {
					t.Fatalf("live session path=%v refs=%d msgs=%d proj=%d, want %v", got, len(refs), len(msgs), len(liveProj.Messages), tc.wantIDs)
				}
				for i := range got {
					if got[i] != tc.wantIDs[i] || refs[i].ID != tc.wantIDs[i] {
						t.Fatalf("live session[%d] branch=%q ref=%q, want %q", i, got[i], refs[i].ID, tc.wantIDs[i])
					}
				}
			}
		})
	}
}

func TestSessionAppendOnCyclicLeafDoesNotAppearValid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rho-append.jsonl")
	content := `{"type":"session","version":3,"id":"sess-rho","timestamp":"2026-01-01T00:00:00Z","cwd":"/tmp"}` + "\n" +
		`{"type":"message","id":"a","parentId":"b","timestamp":"2026-01-01T00:00:01Z","message":{"role":"user","content":"a","timestamp":1}}` + "\n" +
		`{"type":"message","id":"b","parentId":"a","timestamp":"2026-01-01T00:00:02Z","message":{"role":"user","content":"b","timestamp":2}}` + "\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	sess, err := NewSessionManagerWithDir(dir, dir).Load(path)
	if err != nil {
		t.Fatal(err)
	}
	newID, err := sess.AppendMessage(mkUserMsg("after cycle"))
	if err != nil {
		t.Fatalf("AppendMessage: %v", err)
	}
	if branch := sess.GetBranch(newID); len(branch) != 0 {
		t.Fatalf("child of cyclic leaf returned non-empty branch: %v", entryIDs(branch))
	}
	if msgs := sess.BuildContext(&newID); len(msgs) != 0 {
		t.Fatalf("child of cyclic leaf returned non-empty context: %d messages", len(msgs))
	}
}

func TestLazyTreeTerminatesOnDuplicateIDCycle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dup-cycle.jsonl")
	content := `{"type":"session","version":3,"id":"sess-dup","timestamp":"2026-01-01T00:00:00Z","cwd":"/tmp"}` + "\n" +
		`{"type":"message","id":"r","parentId":null,"timestamp":"2026-01-01T00:00:01Z","message":{"role":"user","content":"root","timestamp":1}}` + "\n" +
		`{"type":"message","id":"a","parentId":"r","timestamp":"2026-01-01T00:00:02Z","message":{"role":"user","content":"a1","timestamp":2}}` + "\n" +
		`{"type":"message","id":"b","parentId":"a","timestamp":"2026-01-01T00:00:03Z","message":{"role":"user","content":"b","timestamp":3}}` + "\n" +
		`{"type":"message","id":"a","parentId":"b","timestamp":"2026-01-01T00:00:04Z","message":{"role":"user","content":"a2","timestamp":4}}` + "\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	sess, err := NewSessionManagerWithDir(dir, dir).Load(path)
	if err != nil {
		t.Fatal(err)
	}
	roots, _ := sess.lazyTree()
	if len(roots) == 0 {
		t.Fatalf("expected at least root node, got 0")
	}
}

type failingRecordWriteCloser struct {
	f         *os.File
	failAfter int
	written   int
	writeErr  error
	closeErr  error
	onFail    func()
	failed    bool
}

func (w *failingRecordWriteCloser) Write(p []byte) (int, error) {
	if w.writeErr != nil {
		if w.failed {
			return 0, w.writeErr
		}
		if w.written+len(p) > w.failAfter {
			n := max(0, w.failAfter-w.written)
			if n > 0 {
				written, _ := w.f.Write(p[:n])
				w.written += written
			}
			w.failed = true
			if w.onFail != nil {
				w.onFail()
			}
			return n, w.writeErr
		}
	}
	n, err := w.f.Write(p)
	w.written += n
	return n, err
}

func (w *failingRecordWriteCloser) Close() error {
	err := w.f.Close()
	if w.closeErr != nil {
		if w.onFail != nil {
			w.onFail()
		}
		return w.closeErr
	}
	return err
}

func assertNoLeftoverStageFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", dir, err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".session-stage-") {
			t.Fatalf("leftover stage file in %s: %s", dir, entry.Name())
		}
	}
}

func assertModeMatchesOpen0644(t *testing.T, path string) {
	t.Helper()
	gotInfo, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat(%s): %v", path, err)
	}
	refPath := filepath.Join(t.TempDir(), "ref-0644.jsonl")
	ref, err := os.OpenFile(refPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.Fatalf("create reference file: %v", err)
	}
	if err := ref.Close(); err != nil {
		t.Fatalf("close reference file: %v", err)
	}
	refInfo, err := os.Stat(refPath)
	if err != nil {
		t.Fatalf("Stat(%s): %v", refPath, err)
	}
	if gotInfo.Mode().Perm() != refInfo.Mode().Perm() {
		t.Fatalf("%s mode = %04o, want %04o (0644 masked by umask)", path, gotInfo.Mode().Perm(), refInfo.Mode().Perm())
	}
}

func TestFirstFlushWriteFlushCloseFailuresCleanUpAndRetryOnSameSession(t *testing.T) {
	for _, tc := range []struct {
		name string
		// largePayload forces w.Write to flush during fill; small payload hits w.Flush after fill.
		payload  string
		writeErr error
		closeErr error
		wantErr  error
		wantOp   string
	}{
		{
			name:     "flush_failure_after_fill",
			payload:  "short message",
			writeErr: syscall.ENOSPC,
			wantErr:  syscall.ENOSPC,
			wantOp:   ", write",
		},
		{
			name:     "write_failure_during_fill",
			payload:  strings.Repeat("x", sessionWriteBuffer+1024),
			writeErr: syscall.ENOSPC,
			wantErr:  syscall.ENOSPC,
			wantOp:   ", write",
		},
		{
			name:     "close_failure",
			payload:  "short message",
			closeErr: syscall.EIO,
			wantErr:  syscall.EIO,
			wantOp:   ", close",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			cwd := filepath.Join(root, "work")
			if err := os.MkdirAll(cwd, 0o700); err != nil {
				t.Fatal(err)
			}
			sessDir := filepath.Join(root, "sessions")
			sm := NewSessionManagerWithDir(cwd, sessDir)
			sess, err := sm.Create("", "")
			if err != nil {
				t.Fatal(err)
			}
			// Buffer a setup entry before the first conversation message.
			if _, err := sess.AppendThinkingLevelChange("high"); err != nil {
				t.Fatal(err)
			}

			var sawCreate bool
			sess.fileHooks = &sessionFileHooks{
				wrapWriter: func(path string, f *os.File) io.WriteCloser {
					sawCreate = true
					// While writing to the stage file, the target path must not be visible yet.
					if _, statErr := os.Lstat(path); !errors.Is(statErr, os.ErrNotExist) {
						t.Errorf("target path visible before publish: statErr=%v", statErr)
					}
					return &failingRecordWriteCloser{
						f:         f,
						failAfter: 16,
						writeErr:  tc.writeErr,
						closeErr:  tc.closeErr,
					}
				},
			}

			_, err = sess.AppendMessage(mkUserMsg(tc.payload))
			if !sawCreate {
				t.Fatalf("expected O_EXCL creation path to run")
			}
			if !errors.Is(err, tc.wantErr) || !strings.HasSuffix(err.Error(), tc.wantOp) {
				t.Fatalf("AppendMessage error = %v, want wrapped %v ending with %q", err, tc.wantErr, tc.wantOp)
			}
			// Target file must never exist after a failed first flush, and no stage file may remain.
			if _, statErr := os.Lstat(sess.Path()); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("partial file visible after failed O_EXCL write: statErr=%v", statErr)
			}
			assertNoLeftoverStageFiles(t, sessDir)
			// Failed message must not have been recorded in memory.
			if entries := sess.GetEntries(); len(entries) != 1 || entries[0].Base().Type != "thinking_level_change" {
				t.Fatalf("unexpected entries after failed first flush: %d", len(entries))
			}

			// Fault clears: retry on the SAME Session object must succeed and reload cleanly.
			sess.fileHooks = nil
			retryID, err := sess.AppendMessage(mkUserMsg("retry succeeded"))
			if err != nil {
				t.Fatalf("retry AppendMessage on same Session failed: %v", err)
			}
			assertNoLeftoverStageFiles(t, sessDir)
			assertModeMatchesOpen0644(t, sess.Path())
			reloaded, err := NewSessionManagerWithDir(cwd, sessDir).Load(sess.Path())
			if err != nil {
				t.Fatalf("reload after retry: %v", err)
			}
			gotEntries := reloaded.GetEntries()
			if len(gotEntries) != 2 || gotEntries[0].Base().Type != "thinking_level_change" || gotEntries[1].Base().ID != retryID {
				t.Fatalf("reloaded entries = %v, want [thinking_level_change, %s]", entryIDs(gotEntries), retryID)
			}
		})
	}
}

func TestFirstFlushFailurePreservesReplacementFileAndOExclCollision(t *testing.T) {
	t.Run("unrelated_replacement_during_failed_write", func(t *testing.T) {
		root := t.TempDir()
		cwd := filepath.Join(root, "work")
		if err := os.MkdirAll(cwd, 0o700); err != nil {
			t.Fatal(err)
		}
		sessDir := filepath.Join(root, "sessions")
		sm := NewSessionManagerWithDir(cwd, sessDir)
		sess, err := sm.Create("", "")
		if err != nil {
			t.Fatal(err)
		}

		const replacementContent = "replacement file content\n"
		sess.fileHooks = &sessionFileHooks{
			wrapWriter: func(path string, f *os.File) io.WriteCloser {
				return &failingRecordWriteCloser{
					f:         f,
					failAfter: 8,
					writeErr:  syscall.ENOSPC,
					onFail: func() {
						// Unrelated writer places a file at path before our failed stage cleans up.
						if err := os.WriteFile(path, []byte(replacementContent), 0o600); err != nil {
							t.Errorf("write replacement: %v", err)
						}
					},
				}
			},
		}

		// 1. First flush fails with ENOSPC; replacement file at path is NOT deleted or modified.
		_, err = sess.AppendMessage(mkUserMsg("first attempt"))
		if !errors.Is(err, syscall.ENOSPC) {
			t.Fatalf("AppendMessage error = %v, want wrapped ENOSPC", err)
		}
		assertNoLeftoverStageFiles(t, sessDir)
		data, readErr := os.ReadFile(sess.Path())
		if readErr != nil || string(data) != replacementContent {
			t.Fatalf("replacement file was removed or modified: data=%q err=%v", data, readErr)
		}

		// 2. Subsequent retry sees the replacement file as an O_EXCL collision (EEXIST) and preserves it.
		sess.fileHooks = nil
		_, err = sess.AppendMessage(mkUserMsg("second attempt"))
		if !errors.Is(err, os.ErrExist) {
			t.Fatalf("retry error = %v, want wrapped os.ErrExist", err)
		}
		if want := "EEXIST: file already exists, open '" + sess.Path() + "'"; err.Error() != want {
			t.Fatalf("retry error = %q, want %q", err.Error(), want)
		}
		var pathErr *os.PathError
		if !errors.As(err, &pathErr) || pathErr.Path != sess.Path() {
			t.Fatalf("retry error lost target PathError: %v", err)
		}
		data, readErr = os.ReadFile(sess.Path())
		if readErr != nil || string(data) != replacementContent {
			t.Fatalf("replacement file changed on O_EXCL retry: data=%q err=%v", data, readErr)
		}
	})

	t.Run("preexisting_empty_file_collision", func(t *testing.T) {
		root := t.TempDir()
		cwd := filepath.Join(root, "work")
		if err := os.MkdirAll(cwd, 0o700); err != nil {
			t.Fatal(err)
		}
		sessDir := filepath.Join(root, "sessions")
		sm := NewSessionManagerWithDir(cwd, sessDir)
		sess, err := sm.Create("", "")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(sessDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(sess.Path(), nil, 0o600); err != nil {
			t.Fatal(err)
		}

		_, err = sess.AppendMessage(mkUserMsg("must not overwrite empty file"))
		if !errors.Is(err, os.ErrExist) {
			t.Fatalf("AppendMessage error = %v, want wrapped os.ErrExist", err)
		}
		if want := "EEXIST: file already exists, open '" + sess.Path() + "'"; err.Error() != want {
			t.Fatalf("AppendMessage error = %q, want %q", err.Error(), want)
		}
		info, statErr := os.Stat(sess.Path())
		if statErr != nil || info.Size() != 0 {
			t.Fatalf("preexisting empty file modified: info=%v err=%v", info, statErr)
		}
		assertNoLeftoverStageFiles(t, sessDir)
	})

	t.Run("concurrent_creation_before_publish_collision", func(t *testing.T) {
		root := t.TempDir()
		cwd := filepath.Join(root, "work")
		if err := os.MkdirAll(cwd, 0o700); err != nil {
			t.Fatal(err)
		}
		sessDir := filepath.Join(root, "sessions")
		sm := NewSessionManagerWithDir(cwd, sessDir)
		sess, err := sm.Create("", "")
		if err != nil {
			t.Fatal(err)
		}

		const racerContent = "created concurrently\n"
		sess.fileHooks = &sessionFileHooks{
			publish: func(stagePath, targetPath string) error {
				if err := os.WriteFile(targetPath, []byte(racerContent), 0o600); err != nil {
					t.Errorf("write racer: %v", err)
				}
				return fspublish.Publish(stagePath, targetPath)
			},
		}

		_, err = sess.AppendMessage(mkUserMsg("raced"))
		if !errors.Is(err, os.ErrExist) {
			t.Fatalf("AppendMessage error = %v, want wrapped os.ErrExist", err)
		}
		if want := "EEXIST: file already exists, open '" + sess.Path() + "'"; err.Error() != want {
			t.Fatalf("AppendMessage error = %q, want %q", err.Error(), want)
		}
		var pathErr *os.PathError
		if !errors.As(err, &pathErr) || pathErr.Path != sess.Path() {
			t.Fatalf("publish collision lost target PathError: %v", err)
		}
		data, readErr := os.ReadFile(sess.Path())
		if readErr != nil || string(data) != racerContent {
			t.Fatalf("racer file changed: data=%q err=%v", data, readErr)
		}
		assertNoLeftoverStageFiles(t, sessDir)
	})

	t.Run("portable_fallback_when_publish_unsupported", func(t *testing.T) {
		root := t.TempDir()
		cwd := filepath.Join(root, "work")
		if err := os.MkdirAll(cwd, 0o700); err != nil {
			t.Fatal(err)
		}
		sessDir := filepath.Join(root, "sessions")
		sm := NewSessionManagerWithDir(cwd, sessDir)
		sess, err := sm.Create("", "")
		if err != nil {
			t.Fatal(err)
		}

		var publishCalled bool
		sess.fileHooks = &sessionFileHooks{
			publish: func(stagePath, targetPath string) error {
				publishCalled = true
				return &os.LinkError{Op: "link", Old: stagePath, New: targetPath, Err: errors.ErrUnsupported}
			},
		}

		msgID, err := sess.AppendMessage(mkUserMsg("portable fallback"))
		if err != nil {
			t.Fatalf("AppendMessage with unsupported publish fallback failed: %v", err)
		}
		if !publishCalled {
			t.Fatalf("expected publish hook to run")
		}
		assertNoLeftoverStageFiles(t, sessDir)
		assertModeMatchesOpen0644(t, sess.Path())
		reloaded, err := NewSessionManagerWithDir(cwd, sessDir).Load(sess.Path())
		if err != nil {
			t.Fatalf("Load after portable fallback: %v", err)
		}
		if got := reloaded.GetEntries(); len(got) != 1 || got[0].Base().ID != msgID {
			t.Fatalf("reloaded entries = %v, want [%s]", entryIDs(got), msgID)
		}

		// Fallback must still preserve O_EXCL collision if target already exists at copy time.
		sess2, err := sm.Create("", "")
		if err != nil {
			t.Fatal(err)
		}
		const sentinel = "keep me\n"
		sess2.fileHooks = &sessionFileHooks{
			publish: func(stagePath, targetPath string) error {
				if err := os.WriteFile(targetPath, []byte(sentinel), 0o600); err != nil {
					t.Errorf("write sentinel: %v", err)
				}
				return &os.LinkError{Op: "link", Old: stagePath, New: targetPath, Err: errors.ErrUnsupported}
			},
		}
		_, err = sess2.AppendMessage(mkUserMsg("collides in fallback"))
		if !errors.Is(err, os.ErrExist) {
			t.Fatalf("fallback collision error = %v, want wrapped os.ErrExist", err)
		}
		data, readErr := os.ReadFile(sess2.Path())
		if readErr != nil || string(data) != sentinel {
			t.Fatalf("sentinel changed in fallback collision: data=%q err=%v", data, readErr)
		}
		assertNoLeftoverStageFiles(t, sessDir)
	})

	t.Run("permission_error_preserves_target_path", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("POSIX directory permission enforcement requires non-root Unix")
		}
		root := t.TempDir()
		cwd := filepath.Join(root, "work")
		if err := os.MkdirAll(cwd, 0o700); err != nil {
			t.Fatal(err)
		}
		sessDir := filepath.Join(root, "readonly-sessions")
		if err := os.MkdirAll(sessDir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(sessDir, 0o700) })

		sm := NewSessionManagerWithDir(cwd, sessDir)
		sess, err := sm.Create("", "")
		if err != nil {
			t.Fatal(err)
		}
		_, err = sess.AppendMessage(mkUserMsg("denied"))
		if !errors.Is(err, os.ErrPermission) {
			t.Fatalf("AppendMessage error = %v, want wrapped os.ErrPermission", err)
		}
		var pathErr *os.PathError
		if !errors.As(err, &pathErr) || pathErr.Path != sess.Path() {
			t.Fatalf("permission error lost target PathError: %v", err)
		}
		if want := "EACCES: permission denied, open '" + sess.Path() + "'"; err.Error() != want {
			t.Fatalf("permission error = %q, want %q", err.Error(), want)
		}
	})
}

func TestForkFromFileFailuresCleanUpAndPreserveCollision(t *testing.T) {
	const sourceContent = `{"type":"session","version":3,"id":"src-fork-err","timestamp":"2026-01-01T00:00:00.000Z","cwd":"/work/src"}` + "\n" +
		`{"type":"message","id":"m1","parentId":null,"timestamp":"2026-01-01T00:00:01.000Z","message":{"role":"user","content":"hello","timestamp":1}}` + "\n"

	for _, tc := range []struct {
		name     string
		writeErr error
		closeErr error
		wantErr  error
		wantOp   string
	}{
		{name: "write_failure", writeErr: syscall.ENOSPC, wantErr: syscall.ENOSPC, wantOp: ", write"},
		{name: "close_failure", closeErr: syscall.EIO, wantErr: syscall.EIO, wantOp: ", close"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixed := time.Date(2026, 2, 3, 4, 5, 6, 789_000_000, time.UTC)
			restore := sessionClock
			sessionClock = func() time.Time { return fixed }
			t.Cleanup(func() { sessionClock = restore })

			root := t.TempDir()
			source := filepath.Join(root, "source.jsonl")
			if err := os.WriteFile(source, []byte(sourceContent), 0o600); err != nil {
				t.Fatal(err)
			}
			sessDir := filepath.Join(root, "sessions")
			target := filepath.Join(sessDir, "2026-02-03T04-05-06-789Z_fork-retry.jsonl")

			sm := NewSessionManagerWithDir(root, sessDir)
			sm.fileHooks = &sessionFileHooks{
				wrapWriter: func(path string, f *os.File) io.WriteCloser {
					return &failingRecordWriteCloser{
						f:         f,
						failAfter: 16,
						writeErr:  tc.writeErr,
						closeErr:  tc.closeErr,
					}
				},
			}

			forked, err := sm.ForkFromFile(source, "fork-retry")
			if forked != nil || !errors.Is(err, tc.wantErr) || !strings.HasSuffix(err.Error(), tc.wantOp) {
				t.Fatalf("ForkFromFile = %v, %v; want nil and wrapped %v ending with %q", forked, err, tc.wantErr, tc.wantOp)
			}
			if _, statErr := os.Lstat(target); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("partial fork file visible after failure: statErr=%v", statErr)
			}
			assertNoLeftoverStageFiles(t, sessDir)

			// Fault clears: retry with the same timestamp + ID must succeed and reload cleanly.
			sm.fileHooks = nil
			forked, err = sm.ForkFromFile(source, "fork-retry")
			if err != nil {
				t.Fatalf("retry ForkFromFile failed: %v", err)
			}
			if forked.Path() != target {
				t.Fatalf("forked.Path() = %q, want %q", forked.Path(), target)
			}
			if got := forked.GetEntries(); len(got) != 1 || got[0].Base().ID != "m1" {
				t.Fatalf("forked entries = %v, want [m1]", entryIDs(got))
			}
			assertNoLeftoverStageFiles(t, sessDir)
			assertModeMatchesOpen0644(t, forked.Path())
		})
	}

	t.Run("preexisting_empty_file_and_concurrent_replacement", func(t *testing.T) {
		fixed := time.Date(2026, 2, 3, 4, 5, 6, 789_000_000, time.UTC)
		restore := sessionClock
		sessionClock = func() time.Time { return fixed }
		t.Cleanup(func() { sessionClock = restore })

		root := t.TempDir()
		source := filepath.Join(root, "source.jsonl")
		if err := os.WriteFile(source, []byte(sourceContent), 0o600); err != nil {
			t.Fatal(err)
		}
		sessDir := filepath.Join(root, "sessions")
		if err := os.MkdirAll(sessDir, 0o700); err != nil {
			t.Fatal(err)
		}

		// 1. Pre-existing empty file at fork target -> EEXIST, untouched.
		emptyTarget := filepath.Join(sessDir, "2026-02-03T04-05-06-789Z_empty.jsonl")
		if err := os.WriteFile(emptyTarget, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		sm := NewSessionManagerWithDir(root, sessDir)
		if _, err := sm.ForkFromFile(source, "empty"); !errors.Is(err, os.ErrExist) {
			t.Fatalf("ForkFromFile on empty target error = %v, want wrapped os.ErrExist", err)
		}
		if info, statErr := os.Stat(emptyTarget); statErr != nil || info.Size() != 0 {
			t.Fatalf("empty fork target modified: info=%v err=%v", info, statErr)
		}

		// 2. Unrelated replacement placed during failed fork write -> error returned, replacement preserved, retry returns EEXIST.
		const replacement = "fork replacement\n"
		replTarget := filepath.Join(sessDir, "2026-02-03T04-05-06-789Z_repl.jsonl")
		sm.fileHooks = &sessionFileHooks{
			wrapWriter: func(path string, f *os.File) io.WriteCloser {
				return &failingRecordWriteCloser{
					f:         f,
					failAfter: 8,
					writeErr:  syscall.ENOSPC,
					onFail: func() {
						if err := os.WriteFile(path, []byte(replacement), 0o600); err != nil {
							t.Errorf("write fork replacement: %v", err)
						}
					},
				}
			},
		}
		if _, err := sm.ForkFromFile(source, "repl"); !errors.Is(err, syscall.ENOSPC) {
			t.Fatalf("ForkFromFile error = %v, want wrapped ENOSPC", err)
		}
		if data, readErr := os.ReadFile(replTarget); readErr != nil || string(data) != replacement {
			t.Fatalf("fork replacement removed or modified: data=%q err=%v", data, readErr)
		}
		assertNoLeftoverStageFiles(t, sessDir)

		sm.fileHooks = nil
		if _, err := sm.ForkFromFile(source, "repl"); !errors.Is(err, os.ErrExist) {
			t.Fatalf("ForkFromFile retry error = %v, want wrapped os.ErrExist", err)
		}
		if data, readErr := os.ReadFile(replTarget); readErr != nil || string(data) != replacement {
			t.Fatalf("fork replacement modified on retry: data=%q err=%v", data, readErr)
		}
	})
}
