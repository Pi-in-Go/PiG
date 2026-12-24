// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

func said(id, role, text string) runtime.DurableEntryView {
	return runtime.DurableEntryView{ID: id, Kind: "message", Role: role, Text: text, Timestamp: 1000 + int64(len(id))}
}

// sessionTexts returns "role:text" for each message and checks that the entries form one chain.
func sessionTexts(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	parent := ""
	for i, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var row struct {
			Type, ID string
			ParentID *string
			CWD      string
			Message  struct {
				Role    string
				Content []struct{ Type, Text, Name string }
			}
		}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatalf("line %d: %v", i, err)
		}
		if row.Type == "session" {
			if i != 0 || row.CWD == "" {
				t.Fatalf("bad header at line %d: %s", i, line)
			}
			continue
		}
		if got := row.ParentID; (got == nil) != (parent == "") || (got != nil && *got != parent) {
			t.Fatalf("line %d hangs from %v, want %q", i, got, parent)
		}
		parent = row.ID
		for _, c := range row.Message.Content {
			out = append(out, row.Message.Role+":"+c.Text+c.Name)
		}
	}
	return out
}

func wantTexts(t *testing.T, path string, want ...string) {
	t.Helper()
	if got := sessionTexts(t, path); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("session holds %q, want %q", got, want)
	}
}

func TestConversationSessionFollowsTheTranscript(t *testing.T) {
	c := newConversationSessions(t.TempDir())
	q, a := said("1", "user", "q1"), said("2", "assistant", "a1")
	a.Tools = []runtime.DurableToolCallView{{ID: "c1", Name: "bash", Args: `{"command":"ls"}`, Result: "file", Status: "ok"}}

	path, err := c.open("7", "/work", []runtime.DurableEntryView{q, a})
	if err != nil {
		t.Fatal(err)
	}
	first := []string{"user:q1", "assistant:bash", "toolResult:file", "assistant:a1"}
	wantTexts(t, path, first...)

	same, err := c.open("7", "/work", []runtime.DurableEntryView{q, a})
	if err != nil || same != path {
		t.Fatalf("an unchanged conversation moved to %q (%v)", same, err)
	}
	wantTexts(t, path, first...)

	more := said("30", "user", "added elsewhere")
	if same, err = c.open("7", "/work", []runtime.DurableEntryView{q, a, more}); err != nil || same != path {
		t.Fatalf("an added entry moved the session to %q (%v)", same, err)
	}
	wantTexts(t, path, append(first, "user:added elsewhere")...)
	if err := c.settle("7", more); err != nil {
		t.Fatal(err)
	}

	summary := runtime.DurableEntryView{ID: "40", Kind: "compaction", Text: "short", Timestamp: 9}
	compacted, err := c.open("7", "/work", []runtime.DurableEntryView{q, a, more, summary, said("50", "user", "after")})
	if err != nil || compacted == path {
		t.Fatalf("a compacted conversation kept its session (%v)", err)
	}
	wantTexts(t, compacted, "user:Summary of the conversation so far:\n\nshort", "user:after")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the replaced session is still there: %v", err)
	}

	recreated := said("50", "user", "another database")
	recreated.Timestamp = 5
	fresh, err := c.open("7", "/work", []runtime.DurableEntryView{recreated})
	if err != nil {
		t.Fatal(err)
	}
	wantTexts(t, fresh, "user:another database")

	moved, err := c.open("7", "/other", []runtime.DurableEntryView{recreated})
	if err != nil || moved == fresh {
		t.Fatalf("a conversation in another folder kept its session (%v)", err)
	}
	c.remove("7")
	if left, _ := os.ReadDir(c.dir); len(left) != 0 {
		t.Fatalf("a deleted conversation left %v", left)
	}
}

func TestConversationSessionLeavesOutShellAndEmptyEntries(t *testing.T) {
	shell := runtime.DurableEntryView{ID: "1", Kind: "pig-roam.shell", Role: "user", Text: "$ env"}
	path, err := newConversationSessions(t.TempDir()).open("1", "/w", []runtime.DurableEntryView{shell, said("2", "assistant", ""), said("3", "user", "hi")})
	if err != nil {
		t.Fatal(err)
	}
	wantTexts(t, path, "user:hi")
}

func TestConversationSessionRejectsOddIDs(t *testing.T) {
	for _, id := range []string{"", "../x", "a", "1/2"} {
		if _, err := newConversationSessions(t.TempDir()).open(id, "/w", nil); err == nil {
			t.Errorf("id %q was accepted", id)
		}
	}
}

func TestEntriesBeforeLeavesOutThisPromptAndWaitingOnes(t *testing.T) {
	got := entriesBefore([]runtime.DurableEntryView{said("1", "user", "a"), said("2", "user", "mine"), said("3", "user", "waiting"), said("4", "assistant", "b")}, "2")
	if len(got) != 2 || got[0].ID != "1" || got[1].ID != "4" {
		t.Fatalf("got %v", got)
	}
}

func TestConversationTurnsTakeOneAtATime(t *testing.T) {
	c := newConversationSessions(t.TempDir())
	release, err := c.acquire(context.Background(), "1", func() { t.Error("the first turn waited") })
	if err != nil {
		t.Fatal(err)
	}
	if other, err := c.acquire(context.Background(), "2", func() { t.Error("another conversation waited") }); err != nil {
		t.Fatal(err)
	} else {
		other()
	}
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := c.acquire(ctx, "1", cancel); err == nil {
		t.Fatal("a cancelled turn got its slot")
	}
	waited := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		if next, err := c.acquire(context.Background(), "1", func() { close(waited) }); err == nil {
			next()
		}
	}()
	<-waited
	release()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting turn never got its slot")
	}
}
