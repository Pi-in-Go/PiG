package codingagent

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func contextHasMessagesMatchesBuildContext(t *testing.T, s *Session, label string) {
	t.Helper()
	got := ContextHasMessages(s)
	want := len(s.BuildContext(s.GetLeafID())) > 0
	if got != want {
		t.Fatalf("%s: ContextHasMessages=%v, BuildContext nonempty=%v", label, got, want)
	}
	gotThinking, gotHas, _ := ContextSettingsState(s, nil)
	branch := ContextSettingsBranch(s)
	wantThinking, _ := GetSessionContextSettings(branch)
	wantHas := slices.ContainsFunc(branch, func(e SessionEntry) bool { return e.Base().Type == "thinking_level_change" })
	if gotThinking != wantThinking || gotHas != wantHas {
		t.Fatalf("%s: ContextThinkingLevel=(%q,%v), want (%q,%v)", label, gotThinking, gotHas, wantThinking, wantHas)
	}
}

func TestContextHasMessagesMatchesBuildContextOverOracleTrees(t *testing.T) {
	trees := append(contextTrees(), randomContextTrees()...)
	for i, tree := range trees {
		s := NewSession(fmt.Sprintf("ctx-%d", i), t.TempDir())
		var ids []string
		for _, raw := range tree {
			var base struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal([]byte(raw), &base)
			if base.ID != "" {
				ids = append(ids, base.ID)
			}
			if err := s.AppendEntry(json.RawMessage(raw)); err != nil {
				t.Fatalf("tree %d append %s: %v", i, raw, err)
			}
		}
		for _, id := range append([]string{""}, ids...) {
			var leaf *string
			if id != "" {
				leaf = &id
			}
			if err := s.SetLeafID(leaf); err != nil {
				continue
			}
			contextHasMessagesMatchesBuildContext(t, s, fmt.Sprintf("tree %d leaf %q", i, id))
		}
	}
}

func TestContextHasMessagesPoisonedCompactedToolAndEdited(t *testing.T) {
	ts := `"timestamp":"2026-01-01T00:00:00.000Z"`
	user := func(id, parent string) string {
		return fmt.Sprintf(`{"type":"message","id":%q,"parentId":%s,%s,"message":{"role":"user","content":"u","timestamp":1}}`, id, parent, ts)
	}
	edit := func(id, parent, target, replacement string) string {
		return fmt.Sprintf(`{"type":"context_edit","id":%q,"parentId":%s,%s,"targetId":%q,"replacement":%s}`, id, parent, ts, target, replacement)
	}
	cases := []struct {
		name    string
		entries []string
	}{
		{"empty", nil},
		{"control only", []string{fmt.Sprintf(`{"type":"thinking_level_change","id":"t1","parentId":null,%s,"thinkingLevel":"high"}`, ts)}},
		{"poisoned message only", []string{`{"type":"message","id":"m1","parentId":null,"timestamp":"","message":null}`}},
		{"poisoned then user", []string{`{"type":"message","id":"m1","parentId":null,"timestamp":"","message":null}`, user("u1", `"m1"`)}},
		{"all messages omitted", []string{user("u1", "null"), edit("e1", `"u1"`, "u1", "null")}},
		{"edit targets later entry", []string{edit("e1", "null", "u2", "null"), user("u2", `"e1"`)}},
		{"edit replacement keeps message", []string{user("u1", "null"), edit("e1", `"u1"`, "u1", `{"content":"x"}`)}},
		{"two edits last wins", []string{user("u1", "null"), edit("e1", `"u1"`, "u1", "null"), edit("e2", `"e1"`, "u1", `{"content":"x"}`)}},
		{"two edits last omits", []string{user("u1", "null"), edit("e1", `"u1"`, "u1", `{"content":"x"}`), edit("e2", `"e1"`, "u1", "null")}},
		{"tool history", []string{
			`{"type":"message","id":"a1","parentId":null,` + ts + `,"message":{"role":"assistant","content":[{"type":"text","text":"call"},{"type":"toolCall","id":"c1","name":"bash","arguments":{"command":"true"}}],"api":"openai-completions","provider":"p","model":"m","usage":{"input":1,"output":1,"cacheRead":0,"cacheWrite":0,"totalTokens":2,"cost":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0,"total":0}},"stopReason":"toolUse","timestamp":1}}`,
			`{"type":"message","id":"r1","parentId":"a1",` + ts + `,"message":{"role":"toolResult","toolCallId":"c1","toolName":"bash","content":[{"type":"text","text":"ok"}],"isError":false,"timestamp":1}}`,
		}},
		{"compaction summary kept", []string{user("u1", "null"), fmt.Sprintf(`{"type":"compaction","id":"c1","parentId":"u1",%s,"summary":"sum","firstKeptEntryId":"u1","tokensBefore":10}`, ts)}},
		{"kept range system excluded", []string{user("u1", "null"), fmt.Sprintf(`{"type":"message","id":"s1","parentId":"u1",%s,"message":{"role":"system","content":"sys","timestamp":1}}`, ts), fmt.Sprintf(`{"type":"compaction","id":"c1","parentId":"s1",%s,"summary":"sum","firstKeptEntryId":"s1","tokensBefore":10}`, ts), edit("e1", `"c1"`, "s1", "null"), edit("e2", `"e1"`, "c1", "null")}},
		{"empty branch summary", []string{fmt.Sprintf(`{"type":"branch_summary","id":"b1","parentId":null,%s,"fromId":"x","summary":""}`, ts)}},
		{"branch summary", []string{fmt.Sprintf(`{"type":"branch_summary","id":"b1","parentId":null,%s,"fromId":"x","summary":"sum"}`, ts)}},
		{"malformed compaction", []string{`{"type":"compaction","id":"c1","parentId":null,"timestamp":"","summary":5,"tokensBefore":10}`}},
		{"bash execution", []string{fmt.Sprintf(`{"type":"bash_execution","id":"x1","parentId":null,%s,"message":{"role":"bashExecution","command":"ls","output":"o","exitCode":0,"cancelled":false,"truncated":false,"timestamp":9}}`, ts)}},
		{"custom only", []string{fmt.Sprintf(`{"type":"custom","id":"c1","parentId":null,%s,"customType":"x","data":1}`, ts)}},
		{"custom message", []string{fmt.Sprintf(`{"type":"custom_message","id":"c1","parentId":null,%s,"customType":"x","content":"hi","display":true}`, ts)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := NewSession("in-memory", t.TempDir())
			for _, raw := range tc.entries {
				if err := s.AppendEntry(json.RawMessage(raw)); err != nil {
					t.Fatalf("append %s: %v", raw, err)
				}
			}
			contextHasMessagesMatchesBuildContext(t, s, "in-memory")
		})
	}
	// A file-backed branch long enough that its oldest messages are not resident:
	// omitting the resident tail forces the check to read an entry back from the file.
	dir := t.TempDir()
	manager := NewSessionManagerWithDir(dir, filepath.Join(dir, "sessions"))
	created, err := manager.Create("", "")
	if err != nil {
		t.Fatal(err)
	}
	parent := "null"
	for i := range 300 {
		id := fmt.Sprintf("m%03d", i)
		if err := created.AppendEntry(json.RawMessage(fmt.Sprintf(`{"type":"message","id":%q,"parentId":%s,%s,"message":{"role":"user","content":"u","timestamp":1}}`, id, parent, ts))); err != nil {
			t.Fatal(err)
		}
		parent = fmt.Sprintf("%q", id)
	}
	for i := 256; i < 300; i++ {
		id := fmt.Sprintf("e%03d", i)
		if err := created.AppendEntry(json.RawMessage(fmt.Sprintf(`{"type":"context_edit","id":%q,"parentId":%s,%s,"targetId":%q,"replacement":null}`, id, parent, ts, fmt.Sprintf("m%03d", i)))); err != nil {
			t.Fatal(err)
		}
		parent = fmt.Sprintf("%q", id)
	}
	reopened, err := manager.Open(created.Path())
	if err != nil {
		t.Fatal(err)
	}
	contextHasMessagesMatchesBuildContext(t, reopened, "file-backed non-resident tail")
	// Every message omitted leaves no model-visible message, even for a long branch.
	for i := range 256 {
		id := fmt.Sprintf("f%03d", i)
		if err := created.AppendEntry(json.RawMessage(fmt.Sprintf(`{"type":"context_edit","id":%q,"parentId":%s,%s,"targetId":%q,"replacement":null}`, id, parent, ts, fmt.Sprintf("m%03d", i)))); err != nil {
			t.Fatal(err)
		}
		parent = fmt.Sprintf("%q", id)
	}
	allOmitted, err := manager.Open(created.Path())
	if err != nil {
		t.Fatal(err)
	}
	contextHasMessagesMatchesBuildContext(t, allOmitted, "file-backed all omitted")
	if ContextHasMessages(allOmitted) {
		t.Fatal("all messages omitted: ContextHasMessages = true, want false")
	}
}

func TestContextFastChecksRandomizedEquivalence(t *testing.T) {
	rng := rand.New(rand.NewPCG(987654321, 12345))
	ts := `"timestamp":"2026-01-01T00:00:00.000Z"`
	thinkings := []string{"off", "low", "medium", "high"}
	for trial := range 30 {
		dir := t.TempDir()
		mgr := NewSessionManagerWithDir(dir, filepath.Join(dir, "sessions"))
		live, err := mgr.Create("", "")
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		n := 4 + rng.IntN(30)
		for i := range n {
			id := fmt.Sprintf("n%d", i)
			parent := "null"
			if len(ids) > 0 && rng.IntN(8) != 0 {
				parent = fmt.Sprintf("%q", ids[rng.IntN(len(ids))])
			}
			var raw string
			switch rng.IntN(10) {
			case 0, 1:
				raw = fmt.Sprintf(`{"type":"message","id":%q,"parentId":%s,%s,"message":{"role":"user","content":"u","timestamp":%d}}`, id, parent, ts, i)
			case 2:
				raw = fmt.Sprintf(`{"type":"message","id":%q,"parentId":%s,%s,"message":{"role":"system","content":"s","timestamp":%d}}`, id, parent, ts, i)
			case 3:
				raw = fmt.Sprintf(`{"type":"message","id":%q,"parentId":%s,%s,"message":null}`, id, parent, ts)
			case 4:
				raw = fmt.Sprintf(`{"type":"thinking_level_change","id":%q,"parentId":%s,%s,"thinkingLevel":%q}`, id, parent, ts, thinkings[rng.IntN(len(thinkings))])
			case 5:
				raw = fmt.Sprintf(`{"type":"model_change","id":%q,"parentId":%s,%s,"provider":"p","modelId":"m"}`, id, parent, ts)
			case 6:
				if len(ids) > 0 {
					target := ids[rng.IntN(len(ids))]
					repl := "null"
					if rng.IntN(2) == 0 {
						repl = `{"content":"r"}`
					}
					raw = fmt.Sprintf(`{"type":"context_edit","id":%q,"parentId":%s,%s,"targetId":%q,"replacement":%s}`, id, parent, ts, target, repl)
				} else {
					raw = fmt.Sprintf(`{"type":"custom","id":%q,"parentId":%s,%s,"customType":"c","data":1}`, id, parent, ts)
				}
			case 7:
				if len(ids) > 0 {
					raw = fmt.Sprintf(`{"type":"compaction","id":%q,"parentId":%s,%s,"summary":"s","firstKeptEntryId":%q,"tokensBefore":5}`, id, parent, ts, ids[rng.IntN(len(ids))])
				} else {
					raw = fmt.Sprintf(`{"type":"custom","id":%q,"parentId":%s,%s,"customType":"c","data":1}`, id, parent, ts)
				}
			case 8:
				raw = fmt.Sprintf(`{"type":"branch_summary","id":%q,"parentId":%s,%s,"fromId":"x","summary":%q}`, id, parent, ts, []string{"", "sum"}[rng.IntN(2)])
			default:
				raw = fmt.Sprintf(`{"type":"custom_message","id":%q,"parentId":%s,%s,"customType":"cm","content":"hi","display":true}`, id, parent, ts)
			}
			if err := live.AppendEntry(json.RawMessage(raw)); err != nil {
				t.Fatalf("trial %d append: %v", trial, err)
			}
			ids = append(ids, id)
		}
		reopened, err := mgr.Open(live.Path())
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []*Session{live, reopened} {
			for _, id := range append([]string{""}, ids...) {
				var leaf *string
				if id != "" {
					leaf = &id
				}
				if err := s.SetLeafID(leaf); err != nil {
					continue
				}
				contextHasMessagesMatchesBuildContext(t, s, fmt.Sprintf("trial %d leaf %q", trial, id))
			}
		}
	}
}

// A resumed session builds its kept context projection before its first turn. That projection has already decoded the active context's
// entries, so the turn's ContextSettingsBranch (the compaction decision) takes them from the projection instead of reading and decoding the
// whole branch from the session file again.
func TestContextSettingsBranchReusesKeptProjection(t *testing.T) {
	dir := t.TempDir()
	live, err := NewSessionManagerWithDir(dir, dir).Create("", "")
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, 800)
	for i := range 400 {
		id, err := live.AppendMessage(mkUserMsg(fmt.Sprintf("question %d", i)))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		id, err = live.AppendMessage(mkAssistantMsg(fmt.Sprintf("answer %d", i)))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	check := func(label string) {
		t.Helper()
		path := live.Path()
		reopened, err := NewSessionManagerWithDir(dir, dir).Open(path)
		if err != nil {
			t.Fatal(err)
		}
		_ = BuildSessionContextProjectionView(reopened)
		before := reopened.EntryReads()
		branch := ContextSettingsBranch(reopened)
		if delta := reopened.EntryReads() - before; delta != 0 {
			t.Fatalf("%s: ContextSettingsBranch after the projection read %d records; want 0", label, delta)
		}
		fresh, err := NewSessionManagerWithDir(dir, dir).Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if want := ContextSettingsBranch(fresh); !reflect.DeepEqual(branch, want) {
			t.Fatalf("%s: ContextSettingsBranch after a projection differs from a branch read without one", label)
		}
	}
	check("history")
	if _, err := live.AppendCompactionEntry(CompactionEntry{Summary: "summary", FirstKeptEntryID: ids[0], TokensBefore: 1}); err != nil {
		t.Fatal(err)
	}
	check("compaction")
}
