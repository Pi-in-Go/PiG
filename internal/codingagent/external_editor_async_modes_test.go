//go:build linux || darwin

package codingagent

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/internal/testbudget"
	"github.com/Pi-in-Go/PiG/internal/testenv"
)

const (
	editorHandoffChildEnv  = "PIG_TEST_EDITOR_HANDOFF_CHILD"
	editorHandoffMarkerEnv = "PIG_TEST_EDITOR_HANDOFF_MARKER"
)

// TestExternalEditorHandoffOrdering proves the stop -> child -> start contract of
// handleOpenExternalEditor (interactive/components/extension-editor.ts:128): the
// renderer is stopped before the editor child runs, and after the child exits,
// on success and on failure alike, the renderer restarts and repaints from the
// owner loop; only a successful edit applies, a failed one reports Pi's
// message. The child half runs on a pty because raw mode needs a terminal.
func TestExternalEditorHandoffOrdering(t *testing.T) {
	for _, tc := range []struct{ name, script string }{
		{"success", "printf 'edited' > \"$1\"\n: > \"$" + editorHandoffMarkerEnv + "\"\n"},
		{"failure", ": > \"$" + editorHandoffMarkerEnv + "\"\nexit 3\n"},
		// The external editor an extension's component asks for (RunExternalEditor).
		{"component", "printf 'edited' > \"$1\"\n: > \"$" + editorHandoffMarkerEnv + "\"\n"},
		{"component-quit", ": > \"$" + editorHandoffMarkerEnv + "\"\nwhile [ ! -e \"$" + editorHandoffMarkerEnv + ".release\" ]; do sleep 0.01; done\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			master, slave := openTestPTY(t)
			dir := t.TempDir()
			marker := filepath.Join(dir, "ran")
			editor := filepath.Join(dir, "editor.sh")
			if err := os.WriteFile(editor, []byte("#!/bin/sh\n"+tc.script), 0o755); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), testbudget.Wait(t))
			defer cancel()
			executable, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(ctx, executable, "-test.run=^TestExternalEditorHandoffChild$", "-test.count=1", "-test.v")
			cmd.Env = append(os.Environ(), editorHandoffChildEnv+"="+tc.name, editorHandoffMarkerEnv+"="+marker, "TERM=xterm-256color", "VISUAL="+editor, "EDITOR="+editor)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			finishPTY := testenv.ReadPTYUntilSentinel(t, master, slave, 30*time.Second)
			waitErr := cmd.Wait()
			var captured bytes.Buffer
			captured.Write(finishPTY())
			if waitErr != nil || !bytes.Contains(captured.Bytes(), []byte("--- PASS: TestExternalEditorHandoffChild")) {
				t.Fatalf("child: %v\n%s", waitErr, captured.Bytes())
			}
		})
	}
}

// editorOutputLog records each renderer write with whether the editor child had
// already run when it happened.
type editorOutputLog struct {
	marker string
	mu     sync.Mutex
	before int
	after  int
}

func (l *editorOutputLog) Write(p []byte) (int, error) {
	_, err := os.Stat(l.marker)
	l.mu.Lock()
	defer l.mu.Unlock()
	if err == nil {
		l.after++
	} else {
		l.before++
	}
	return len(p), nil
}

func (l *editorOutputLog) counts() (before, after int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.before, l.after
}

// TestExternalEditorHandoffChild is the child half of TestExternalEditorHandoffOrdering.
func TestExternalEditorHandoffChild(t *testing.T) {
	mode := os.Getenv(editorHandoffChildEnv)
	if mode == "" {
		t.Skip("runs only as the pty child of TestExternalEditorHandoffOrdering")
	}
	log := &editorOutputLog{marker: os.Getenv(editorHandoffMarkerEnv)}
	m := newUnmountedSwitchTuiProbe(t, InteractiveModeOptions{TuiMode: "regular"}, log)
	m.mountInteractiveTui(true)
	t.Cleanup(func() { m.teardownCurrentTui(); m.stopInteractiveTui(); m.backgroundTasks.Wait() })
	m.editor.SetText("draft")
	m.tuiInst.Render()

	if strings.HasPrefix(mode, "component") {
		runComponentEditorChild(t, m, mode)
		return
	}

	var applied, reported []string
	apply := func(s string) { applied = append(applied, s) }
	report := func(s string) { reported = append(reported, s) }

	log.mu.Lock()
	log.before, log.after = 0, 0
	log.mu.Unlock()
	m.openExternalEditorBuffer(t.Context(), m.externalEditorCommand(), "draft", apply, report)
	if !m.externalEditorActive {
		t.Fatal("the handoff is not active while the editor owns the terminal")
	}
	stopWrites, _ := log.counts()
	if stopWrites == 0 {
		t.Fatal("the renderer was not stopped before the editor child ran")
	}
	// A second key press while the first handoff is active starts no second child.
	m.openExternalEditorBuffer(t.Context(), m.externalEditorCommand(), "again", apply, report)

	select {
	case task := <-m.uiTaskCh:
		if before, after := log.counts(); after != 0 || before != stopWrites {
			t.Fatalf("renderer writes around the child: before=%d (stop wrote %d), after=%d; nothing may restart it before the owner-loop task runs", before, stopWrites, after)
		}
		task()
	case <-time.After(testbudget.Wait(t)):
		t.Fatal("the editor child never posted its completion to the owner loop")
	}
	m.backgroundTasks.Wait()
	if m.externalEditorActive {
		t.Error("the handoff is still active after the owner-loop task")
	}
	if _, after := log.counts(); after == 0 {
		t.Error("the renderer was not restarted and repainted after the editor exited")
	}
	switch mode {
	case "success":
		if len(applied) != 1 || applied[0] != "edited" || len(reported) != 0 {
			t.Errorf("success: applied=%q reported=%q, want one apply of the edit and no report", applied, reported)
		}
	case "failure":
		if len(applied) != 0 || len(reported) != 1 || reported[0] != "External editor exited with code 3; prompt unchanged" {
			t.Errorf("failure: applied=%q reported=%q, want no apply and Pi's exit message", applied, reported)
		}
	}
}

// runComponentEditorChild drives RunExternalEditor as the host call of an extension does: off the owner loop, with a context no request cancels. The test is the owner loop.
func runComponentEditorChild(t *testing.T, m *InteractiveMode, mode string) {
	t.Helper()
	ui := &ExtUIContext{m: m}
	type answer struct {
		content *string
		failure string
		err     error
	}
	answered := make(chan answer, 1)
	ask := func() {
		go func() {
			content, failure, err := ui.RunExternalEditor(context.Background(), m.externalEditorCommand(), "draft")
			answered <- answer{content, failure, err}
		}()
	}
	ownerTurn := func() {
		t.Helper()
		select {
		case task := <-m.uiTaskCh:
			task()
		case <-time.After(testbudget.Wait(t)):
			t.Fatal("nothing was posted to the owner loop")
		}
	}
	wait := func() answer {
		t.Helper()
		select {
		case got := <-answered:
			return got
		case <-time.After(testbudget.Wait(t)):
			t.Fatal("RunExternalEditor did not return")
			return answer{}
		}
	}
	marker := os.Getenv(editorHandoffMarkerEnv)

	// Refused while something else has the terminal, as while an extension holds it.
	m.externalEditorActive = true
	ask()
	ownerTurn()
	if got := wait(); got.err != nil || got.content != nil || got.failure != "External editor unavailable while the terminal is in use; prompt unchanged" {
		t.Fatalf("with the terminal in use: %+v", got)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the editor ran while the terminal was in use")
	}
	m.externalEditorActive = false

	ask()
	ownerTurn()
	if mode == "component" {
		ownerTurn()
		got := wait()
		if got.err != nil || got.content == nil || *got.content != "edited" || got.failure != "" {
			t.Fatalf("edit: %+v", got)
		}
		if m.externalEditorActive {
			t.Error("the handoff is still active")
		}
		return
	}
	// The owner loop leaves for the quit while the editor is open: the completion never runs.
	for deadline := time.Now().Add(testbudget.Wait(t)); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the editor did not start")
		}
	}
	m.markQuitEntered()
	if got := wait(); got.err == nil || got.content != nil {
		t.Fatalf("quit with the editor open: %+v", got)
	}
	if err := os.WriteFile(marker+".release", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ownerTurn()
	m.backgroundTasks.Wait()
}
