// SPDX-License-Identifier: MIT

package harness

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"testing"
	"time"
)

// A message for an agent that takes none while it works is refused from the moment its run can be found. Taken earlier,
// it would go into a pipe that nobody reads.
func TestAMessageAsTheRunStartsIsNotLost(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("the fake agent is a shell script")
	}
	bin := filepath.Join(t.TempDir(), "pig")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ncat >/dev/null\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := NewRunner()
	for i := range 30 {
		id := "r" + strconv.Itoa(i)
		done := make(chan error, 1)
		go func() {
			done <- r.Run(context.Background(), RunRequest{RunID: id, HarnessID: "pig", BinaryPath: bin, Prompt: "p", Interactive: true}, func(StreamEvent) {})
		}()
		deadline := time.Now().Add(10 * time.Second)
		for len(done) == 0 { // a run can end before this goroutine sees it
			r.mu.Lock()
			_, found := r.active[id]
			r.mu.Unlock()
			if found {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the run never started")
			}
		}
		if err := r.Steer(id, "text", "steer"); !errors.Is(err, ErrNoMidTurnInput) && r.isActive(id) {
			t.Fatalf("run %d: %v", i, err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

func (r *Runner) isActive(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.active[id] != nil
}

func TestPendingRunBackgroundedBeforeStart(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("the fake agent is a shell script")
	}
	bin := filepath.Join(t.TempDir(), "pig")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '{\"type\":\"text_delta\",\"delta\":\"ok\"}\\n'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := NewRunner()
	id := r.NextRunID()
	r.RegisterPending(RunInfo{ID: id, Harness: "pig"})

	info, err := r.Background(id)
	if err != nil || !info.Backgrounded || !r.IsBackgrounded(id) {
		t.Fatalf("Background pending run = %+v, err=%v, IsBackgrounded=%v", info, err, r.IsBackgrounded(id))
	}
	if got := r.ActiveCount(); got != 1 {
		t.Fatalf("ActiveCount = %d, want 1", got)
	}

	if err := r.Run(context.Background(), RunRequest{RunID: id, HarnessID: "pig", BinaryPath: bin, Prompt: "hi"}, func(StreamEvent) {}); err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if got := r.ActiveCount(); got != 0 {
		t.Fatalf("ActiveCount after finish = %d, want 0", got)
	}
	runs := r.ListRuns()
	if len(runs) == 0 || runs[0].ID != id || !runs[0].Backgrounded || runs[0].Status != "done" {
		t.Fatalf("ListRuns after finish = %+v", runs)
	}
}
