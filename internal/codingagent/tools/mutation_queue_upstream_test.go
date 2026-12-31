package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pi-in-Go/PiG/agent"
	"github.com/Pi-in-Go/PiG/internal/resolvepath"
	"github.com/Pi-in-Go/PiG/internal/testenv"
)

func TestFileMutationQueueUpstream(t *testing.T) {
	// .upstream/v1.1.0/packages/coding-agent/test/file-mutation-queue.test.ts:38
	t.Run("serializes operations for the same file", func(t *testing.T) {
		testMutationOrder(t, false)
	})
	// .upstream/v1.1.0/packages/coding-agent/test/file-mutation-queue.test.ts:56
	t.Run("allows different files to proceed in parallel", func(t *testing.T) {
		dir := t.TempDir()
		synctest.Test(t, func(t *testing.T) {
			var order []string
			var mu sync.Mutex
			var wg sync.WaitGroup
			for _, name := range []string{"a", "b"} {
				wg.Go(func() {
					if _, err := WithFileMutationQueue(filepath.Join(dir, name), func() (struct{}, error) {
						mu.Lock()
						order = append(order, name+":start")
						mu.Unlock()
						time.Sleep(30 * time.Millisecond)
						mu.Lock()
						order = append(order, name+":end")
						mu.Unlock()
						return struct{}{}, nil
					}); err != nil {
						t.Error(err)
					}
				})
				synctest.Wait()
			}
			wg.Wait()
			for _, name := range []string{"a", "b"} {
				if slices.Index(order, name+":start") >= slices.Index(order, name+":end") {
					t.Fatal(order)
				}
			}
			if slices.Index(order, "b:start") >= slices.Index(order, "a:end") {
				t.Fatal(order)
			}
		})
	})
	// .upstream/v1.1.0/packages/coding-agent/test/file-mutation-queue.test.ts:77
	t.Run("uses the same queue for symlink aliases", func(t *testing.T) {
		testMutationOrder(t, true)
	})
	// .upstream/main ef78485a9 packages/coding-agent/test/file-mutation-queue.test.ts (#13027)
	t.Run("on Windows uses the same queue for a missing file named in different casing", func(t *testing.T) {
		t.Cleanup(resolvepath.OverridePlatform("windows"))
		dir := t.TempDir()
		synctest.Test(t, func(t *testing.T) {
			var order []string
			q := NewFileMutationQueue()
			firstStarted := make(chan struct{})
			var wg sync.WaitGroup
			wg.Go(func() {
				if err := q.With(filepath.Join(dir, "new.txt"), func() error {
					order = append(order, "lower:start")
					close(firstStarted)
					time.Sleep(30 * time.Millisecond)
					order = append(order, "lower:end")
					return nil
				}); err != nil {
					t.Error(err)
				}
			})
			<-firstStarted
			wg.Go(func() {
				if err := q.With(filepath.Join(dir, "NEW.txt"), func() error {
					order = append(order, "upper:start")
					order = append(order, "upper:end")
					return nil
				}); err != nil {
					t.Error(err)
				}
			})
			wg.Wait()
			if want := []string{"lower:start", "lower:end", "upper:start", "upper:end"}; !slices.Equal(order, want) {
				t.Fatalf("order = %v, want %v", order, want)
			}
		})
	})
}

func testMutationOrder(t *testing.T, alias bool) {
	t.Helper()
	dir := t.TempDir()
	target := filepath.Join(dir, "target.txt")
	if err := os.WriteFile(target, []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	second := target
	labels := []string{"first", "second"}
	if alias {
		second = filepath.Join(dir, "alias.txt")
		testenv.Symlink(t, target, second)
		labels = []string{"target", "alias"}
	}
	synctest.Test(t, func(t *testing.T) {
		var order []string
		var mu sync.Mutex
		var wg sync.WaitGroup
		for i, path := range []string{target, second} {
			wg.Go(func() {
				if _, err := WithFileMutationQueue(path, func() (struct{}, error) {
					mu.Lock()
					order = append(order, labels[i]+":start")
					mu.Unlock()
					if i == 0 {
						time.Sleep(30 * time.Millisecond)
					}
					mu.Lock()
					order = append(order, labels[i]+":end")
					mu.Unlock()
					return struct{}{}, nil
				}); err != nil {
					t.Error(err)
				}
			})
			synctest.Wait()
		}
		wg.Wait()
		want := []string{labels[0] + ":start", labels[0] + ":end", labels[1] + ":start", labels[1] + ":end"}
		if !slices.Equal(order, want) {
			t.Fatalf("order = %q, want %q", order, want)
		}
		processFileMutationQueue.mu.Lock()
		retained := len(processFileMutationQueue.chains)
		processFileMutationQueue.mu.Unlock()
		if retained != 0 {
			t.Fatal("queue retained drained entries")
		}
	})
}

// Pi: packages/coding-agent/src/core/tools/edit.ts:85 (EditOperations.readFile); packages/coding-agent/src/core/tools/edit.ts:87 (EditOperations.writeFile); packages/coding-agent/src/core/tools/edit.ts:89 (EditOperations.access); packages/coding-agent/src/core/tools/write.ts:29 (WriteOperations.writeFile); packages/coding-agent/src/core/tools/write.ts:31 (WriteOperations.mkdir).
func TestFileMutationToolsUpstream(t *testing.T) {
	// .upstream/v1.1.0/packages/coding-agent/test/file-mutation-queue.test.ts:102
	t.Run("preserves both parallel edits on the same file", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "parallel-edit.txt")
		if err := os.WriteFile(path, []byte("alpha\nbeta\ngamma\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		synctest.Test(t, func(t *testing.T) {
			tool := &EditTool{CWD: dir, Queue: NewFileMutationQueue(), Operations: &EditOperations{
				Access: accessReadWrite,
				ReadFile: func(path string) ([]byte, error) {
					b, err := os.ReadFile(path)
					time.Sleep(30 * time.Millisecond)
					return b, err
				},
				WriteFile: func(path, content string) error {
					time.Sleep(30 * time.Millisecond)
					return os.WriteFile(path, []byte(content), 0o600)
				},
			}}
			var wg sync.WaitGroup
			for _, edit := range []editEntry{{"alpha", "ALPHA"}, {"beta", "BETA"}} {
				args, err := json.Marshal(editParams{Path: path, Edits: []editEntry{edit}})
				if err != nil {
					t.Fatal(err)
				}
				wg.Go(func() { assertMutationResult(t, tool, t.Context(), args, false) })
				// Await the first suspended operation rather than relying on scheduler timing.
				synctest.Wait()
			}
			wg.Wait()
		})
		assertMutationFile(t, path, "ALPHA\nBETA\ngamma\n")
	})
	// .upstream/v1.1.0/packages/coding-agent/test/file-mutation-queue.test.ts:131
	t.Run("shares the queue between edit and write", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "mixed.txt")
		if err := os.WriteFile(path, []byte("original\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		synctest.Test(t, func(t *testing.T) {
			q := NewFileMutationQueue()
			edit := &EditTool{CWD: dir, Queue: q, Operations: &EditOperations{
				Access: accessReadWrite,
				ReadFile: func(path string) ([]byte, error) {
					b, err := os.ReadFile(path)
					time.Sleep(30 * time.Millisecond)
					return b, err
				},
				WriteFile: func(path, content string) error {
					time.Sleep(30 * time.Millisecond)
					return os.WriteFile(path, []byte(content), 0o600)
				},
			}}
			write := &WriteTool{CWD: dir, Queue: q, Operations: &WriteOperations{
				Mkdir: func(string) error { return nil },
				WriteFile: func(path, content string) error {
					time.Sleep(10 * time.Millisecond)
					return os.WriteFile(path, []byte(content), 0o600)
				},
			}}
			var wg sync.WaitGroup
			wg.Go(func() {
				assertMutationResult(t, edit, t.Context(), json.RawMessage(`{"path":"mixed.txt","edits":[{"oldText":"original","newText":"edited"}]}`), false)
			})
			synctest.Wait()
			time.Sleep(5 * time.Millisecond)
			wg.Go(func() {
				assertMutationResult(t, write, t.Context(), json.RawMessage(`{"path":"mixed.txt","content":"replacement\n"}`), false)
			})
			wg.Wait()
		})
		assertMutationFile(t, path, "replacement\n")
	})
	// .upstream/v1.1.0/packages/coding-agent/test/file-mutation-queue.test.ts:176
	t.Run("keeps write queue locked while an aborted write is still in flight", func(t *testing.T) { testAbortedMutation(t, false) })
	// .upstream/v1.1.0/packages/coding-agent/test/file-mutation-queue.test.ts:221
	t.Run("keeps edit queue locked while an aborted edit write is still in flight", func(t *testing.T) { testAbortedMutation(t, true) })
}

func testAbortedMutation(t *testing.T, edit bool) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "abort.txt")
	if err := os.WriteFile(path, []byte("alpha\nbeta\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		q := NewFileMutationQueue()
		firstStarted, finishFirst, secondStarted := make(chan struct{}), make(chan struct{}), make(chan struct{})
		var mu sync.Mutex
		firstSettled := false
		writeFile := func(path, content string) error {
			if content == "first\n" || content == "ALPHA\nbeta\n" {
				close(firstStarted)
				<-finishFirst
				err := os.WriteFile(path, []byte(content), 0o600)
				mu.Lock()
				firstSettled = true
				mu.Unlock()
				return err
			}
			mu.Lock()
			settled := firstSettled
			mu.Unlock()
			if !settled {
				t.Error("second write began before first settled")
			}
			close(secondStarted)
			return os.WriteFile(path, []byte(content), 0o600)
		}
		var tool agent.AgentTool = &WriteTool{CWD: dir, Queue: q, Operations: &WriteOperations{Mkdir: func(string) error { return nil }, WriteFile: writeFile}}
		firstArgs := json.RawMessage(`{"path":"abort.txt","content":"first\n"}`)
		secondArgs := json.RawMessage(`{"path":"abort.txt","content":"second\n"}`)
		if edit {
			tool = &EditTool{CWD: dir, Queue: q, Operations: &EditOperations{Access: accessReadWrite, ReadFile: os.ReadFile, WriteFile: writeFile}}
			firstArgs = json.RawMessage(`{"path":"abort.txt","edits":[{"oldText":"alpha","newText":"ALPHA"}]}`)
			secondArgs = json.RawMessage(`{"path":"abort.txt","edits":[{"oldText":"beta","newText":"BETA"}]}`)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var wg sync.WaitGroup
		wg.Go(func() { assertMutationResult(t, tool, ctx, firstArgs, true) })
		<-firstStarted
		cancel()
		wg.Go(func() { assertMutationResult(t, tool, t.Context(), secondArgs, false) })
		synctest.Wait()
		time.Sleep(20 * time.Millisecond)
		select {
		case <-secondStarted:
			t.Error("queue released before in-flight write completed")
		default:
		}
		close(finishFirst)
		wg.Wait()
	})
	want := "second\n"
	if edit {
		want = "ALPHA\nBETA\n"
	}
	assertMutationFile(t, path, want)
}

func assertMutationResult(t *testing.T, tool agent.AgentTool, ctx context.Context, args json.RawMessage, aborted bool) {
	t.Helper()
	result, err := tool.Execute(ctx, "call", args, nil)
	if err != nil || result.IsError != aborted || (aborted && result.Text() != "Operation aborted") {
		t.Errorf("execute = %+v, %v", result, err)
	}
}
func assertMutationFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("file = %q, %v; want %q", got, err, want)
	}
}

// Ports packages/coding-agent/test/file-mutation-queue.test.ts (v1.12.0+8af3093b):
// "withFileMutationQueues" and "an edit and a later write of one file"
func TestFileMutationQueueWithMultipleAndVariantSpellingUpstream(t *testing.T) {
	t.Run("orders mutations sharing any path, also after one fails, and runs disjoint ones at once", func(t *testing.T) {
		dir := t.TempDir()
		a := filepath.Join(dir, "a")
		b := filepath.Join(dir, "b")
		c := filepath.Join(dir, "c")
		d := filepath.Join(dir, "d")

		synctest.Test(t, func(t *testing.T) {
			q := NewFileMutationQueue()
			firstEntered := make(chan struct{})
			releaseFirst := make(chan struct{})
			var mu sync.Mutex
			var order []int
			record := func(n int) {
				mu.Lock()
				order = append(order, n)
				mu.Unlock()
			}

			firstDone := make(chan error, 1)
			go func() {
				firstDone <- q.WithMultiple([]string{a, b, a}, func() error {
					record(1)
					close(firstEntered)
					<-releaseFirst
					return fmt.Errorf("first failed")
				})
			}()
			<-firstEntered

			secondDone := make(chan error, 1)
			go func() {
				secondDone <- q.WithMultiple([]string{c, b}, func() error {
					record(2)
					return nil
				})
			}()
			// The second call must already be waiting on b when the third registers for c.
			synctest.Wait()

			thirdDone := make(chan error, 1)
			go func() {
				thirdDone <- q.WithMultiple([]string{a, c}, func() error {
					record(3)
					return nil
				})
			}()

			synctest.Wait()
			if err := q.WithMultiple([]string{d}, func() error {
				record(4)
				return nil
			}); err != nil {
				t.Fatalf("disjoint mutation error = %v", err)
			}

			mu.Lock()
			mid := slices.Clone(order)
			mu.Unlock()
			if !slices.Equal(mid, []int{1, 4}) {
				t.Fatalf("order before release = %v, want [1 4]", mid)
			}

			close(releaseFirst)
			if err := <-firstDone; err == nil || err.Error() != "first failed" {
				t.Fatalf("first error = %v, want first failed", err)
			}
			if err := <-secondDone; err != nil {
				t.Fatalf("second error = %v", err)
			}
			if err := <-thirdDone; err != nil {
				t.Fatalf("third error = %v", err)
			}

			mu.Lock()
			got := slices.Clone(order)
			mu.Unlock()
			if !slices.Equal(got, []int{1, 4, 2, 3}) {
				t.Fatalf("final order = %v, want [1 4 2 3]", got)
			}
		})
	})

	for _, tc := range []struct {
		name      string
		editPath  string
		writePath string
	}{
		{"one spelling", "a.txt", "a.txt"},
		{"an edit found by another spelling", "meeting\u3000notes.md", "meeting notes.md"},
	} {
		t.Run("edit and later write stay in request order with "+tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, tc.writePath), []byte("before"), 0o600); err != nil {
				t.Fatal(err)
			}
			q := NewFileMutationQueue()
			edit := &EditTool{CWD: dir, Queue: q}
			write := &WriteTool{CWD: dir, Queue: q}
			editArgs, _ := json.Marshal(map[string]any{
				"path":  tc.editPath,
				"edits": []map[string]string{{"oldText": "before", "newText": "after"}},
			})
			writeArgs, _ := json.Marshal(map[string]any{
				"path":    tc.writePath,
				"content": "before replacement",
			})
			synctest.Test(t, func(t *testing.T) {
				// Hold only the written spelling. The edit must reserve the fallback too, before it can probe either spelling.
				held, err := q.Reserve(filepath.Join(dir, tc.editPath))
				if err != nil {
					t.Fatal(err)
				}
				var wg sync.WaitGroup
				wg.Go(func() { assertMutationResult(t, edit, t.Context(), editArgs, false) })
				synctest.Wait()
				wg.Go(func() { assertMutationResult(t, write, t.Context(), writeArgs, false) })
				synctest.Wait()
				data, err := os.ReadFile(filepath.Join(dir, tc.writePath))
				held.Release()
				wg.Wait()
				if err != nil || string(data) != "before" {
					t.Errorf("file changed before admission: %q, %v", data, err)
				}
			})
			assertMutationFile(t, filepath.Join(dir, tc.writePath), "before replacement")
		})
	}

	t.Run("another file can change during spelling lookup", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "meeting notes.md")
		if err := os.WriteFile(path, []byte("before"), 0o600); err != nil {
			t.Fatal(err)
		}
		synctest.Test(t, func(t *testing.T) {
			q := NewFileMutationQueue()
			edit := &EditTool{CWD: dir, Queue: q}
			ops := edit.operations()
			lookup, release := make(chan struct{}), make(chan struct{})
			ops.Access = func(path string) error {
				if strings.HasSuffix(path, "meeting\u3000notes.md") {
					close(lookup)
					<-release
				}
				return accessReadWrite(path)
			}
			edit.Operations = &ops
			var wg sync.WaitGroup
			wg.Go(func() {
				assertMutationResult(t, edit, t.Context(), json.RawMessage(`{"path":"meeting\u3000notes.md","edits":[{"oldText":"before","newText":"after"}]}`), false)
			})
			<-lookup
			write := &WriteTool{CWD: dir, Queue: q}
			assertMutationResult(t, write, t.Context(), json.RawMessage(`{"path":"other.md","content":"other"}`), false)
			close(release)
			wg.Wait()
		})
		assertMutationFile(t, filepath.Join(dir, "other.md"), "other")
		assertMutationFile(t, path, "after")
	})

	t.Run("never fails on an overlong spelling unused by lookup", func(t *testing.T) {
		dir := t.TempDir()
		name := strings.Repeat("a", 250) + " AM.x"
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("before"), 0o600); err != nil {
			t.Fatal(err)
		}
		args, err := json.Marshal(editParams{Path: name, Edits: []editEntry{{OldText: "before", NewText: "after"}}})
		if err != nil {
			t.Fatal(err)
		}
		assertMutationResult(t, &EditTool{CWD: dir, Queue: NewFileMutationQueue()}, t.Context(), args, false)
		assertMutationFile(t, path, "after")
	})

	t.Run("never fails on a link loop spelling unused by lookup", func(t *testing.T) {
		dir := t.TempDir()
		name := "meeting\u3000notes.md"
		if err := os.WriteFile(filepath.Join(dir, name), []byte("before"), 0o600); err != nil {
			t.Fatal(err)
		}
		testenv.Symlink(t, "meeting notes.md", filepath.Join(dir, "meeting notes.md"))
		edit := &EditTool{CWD: dir, Queue: NewFileMutationQueue()}
		editArgs, _ := json.Marshal(map[string]any{
			"path":  name,
			"edits": []map[string]string{{"oldText": "before", "newText": "after"}},
		})
		assertMutationResult(t, edit, t.Context(), editArgs, false)
		assertMutationFile(t, filepath.Join(dir, name), "after")
	})
}

// Pi: packages/coding-agent/src/core/tools/edit.ts:85 (EditOperations.readFile); packages/coding-agent/src/core/tools/edit.ts:87 (EditOperations.writeFile); packages/coding-agent/src/core/tools/edit.ts:89 (EditOperations.access).
func TestEditAbortAfterAccessDoesNotRead(t *testing.T) {
	// .upstream/v0.87.1/packages/coding-agent/src/core/tools/edit.ts:188 checks abort after access resolves.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	read := false
	tool := &EditTool{CWD: t.TempDir(), Queue: NewFileMutationQueue(), Operations: &EditOperations{
		Access: func(string) error { cancel(); return nil },
		ReadFile: func(string) ([]byte, error) {
			read = true
			t.Error("read after access was cancelled")
			return []byte("hello"), nil
		},
		WriteFile: func(string, string) error { t.Error("write after access was cancelled"); return nil },
	}}
	result, err := tool.Execute(ctx, "call", json.RawMessage(`{"path":"f","edits":[{"oldText":"hello","newText":"world"}]}`), nil)
	if err != nil || !result.IsError || result.Text() != "Operation aborted" {
		t.Fatalf("execute = %+v, %v", result, err)
	}
	data, err := json.Marshal([]any{result.Text(), read})
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("EDIT_ACCESS %s\n", data)
}
