// SPDX-License-Identifier: MIT

package codingagent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/agent"
	"github.com/Pi-in-Go/PiG/internal/sessionentry"
)

func FuzzResumedMessageOwnsItsBytes(f *testing.F) {
	for _, msg := range []string{
		`null`,
		`{"role":"system","content":"check","timestamp":123,"metadata":{"z":1,"aa":2}}`,
		`{"role":"system","content":[{"type":"text","text":"rule"}],"sections":{"z":"value","a":null},"toolsAdded":[{"name":"bash","description":"shell","parameters":{"type":"object","properties":{"command":{"type":"string"}}}}],"toolsRemoved":[{"name":"read"}],"timestamp":1}`,
		`{"role":"assistant","content":[{"type":"toolCall","id":"id","name":"run","arguments":["unexpected",3],"namespace":"local","argumentsError":"bad"}]}`,
		`{"role":"user","content":"str\ud800<é>","timestamp":4}`,
		`{"role":"user","content":[{"type":"text","text":"word","textSignature":"xyz"},{"type":"image","data":"AQID","mimeType":"image/png"}],"timestamp":123}`,
		`{"role":"assistant","content":[{"type":"text","text":"hey","textSignature":"sig"},{"type":"thinking","thinking":"thought","thinkingSignature":"sig","redacted":true},{"type":"toolCall","id":"q","name":"read","arguments":{"zz":1,"a":[{"y":"str","a":null}]},"thoughtSignature":"sig"}],"api":"api","provider":"p","model":"m","responseModel":"m2","responseId":"resp","diagnostics":[{"type":"warning","timestamp":1,"error":{"message":"bad","code":"err"},"details":{"z":1,"a":{"q":"xyz"}}}],"usage":{"input":1,"cost":{"total":2}},"deferred":{"id":"d","data":{"k":["x",1]}},"errorMessage":"msg","stopReason":"toolUse","timestamp":1}`,
		`{"role":"assistant","content":[{"type":"tool_use","id":"call","name":"foo","input":{"path":"xyz"},"thoughtSignature":"sign"}],"timestamp":2}`,
		`{"role":"toolResult","toolCallId":"q","toolName":"read","content":[{"type":"text","text":"res"},{"type":"image","mimeType":"image/webp","data":"YWJj"}],"details":{"z":{"k":1},"a":[true,2]},"nestedCalls":{"calls":[{"id":"id","name":"read","arguments":{"z":"v","a":[1]}}],"complete":true},"isError":false,"timestamp":3}`,
		`{"role":"toolResult","content":[{"type":"tool_result","content":"done"}],"details":null}`,
		`{"role":"custom","customType":"extension","content":[{"type":"ext","payload":"txt"}],"details":{"z":2,"a":{"q":4}},"more":["keep"]}`,
		`{"role":"bashExecution","command":"cmd","output":"result","exitCode":0,"cancelled":false,"truncated":false,"timestamp":9}`,
		`{"role":"branchSummary","summary":"s","fromId":"x"}`,
		`{"role":"compactionSummary","summary":"s","tokensBefore":1}`,
		`{"role":"future","content":{"z":2,"a":"stuff"},"unknown":{"foo":["x"]}}`,
		`{"role":"user","content":[{"type":"unknown","payload":"x"}],"future":{"field":"f"}}`,
		`{"role":"assistant","content":null,"unknown":123}`,
		`{"role":"user","content":false,"future":"x"}`,
	} {
		f.Add([]byte(msg))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		if !json.Valid(raw) {
			return
		}
		var got, want agent.AgentMessage
		if err := want.UnmarshalJSON(raw); err == nil {
			buf := bytes.Clone(raw)
			if err := got.UnmarshalJSON(buf); err != nil {
				t.Fatal(err)
			}
			for i := range buf {
				buf[i] = '!'
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("message aliases its input: %q", raw)
			}
		}
		// Undecodable messages still have a record that a clone or export needs.
		record := []byte(`{"type":"message","id":"m","parentId":null,"timestamp":"","message":` + string(raw) + `}`)
		if !json.Valid(record) {
			return
		}
		var scratch []byte
		buf := bytes.Clone(record)
		entry := residentEntryOf(sessionentry.DecodeSessionEntry(buf), &scratch)
		reference := residentEntryOf(sessionentry.DecodeSessionEntry(record), &scratch)
		for i := range buf {
			buf[i] = '!'
		}
		if !reflect.DeepEqual(entry, reference) || !bytes.Equal(entry.Raw(), record) {
			t.Fatalf("%T: retained %q, want %q", entry, entry.Raw(), record)
		}
	})
}

// A second, shorter run reuses the buffer containing the undecodable first record.
func TestResumedUndecodableMessageSurvivesReadBufferReuse(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session.jsonl")
	const first = `{"type":"message","id":"m","parentId":null,"timestamp":"","message":null}`
	lines := []string{`{"type":"session","version":3,"id":"s","cwd":"/tmp"}`, first}
	parent := "m"
	for i := range 9 {
		id := fmt.Sprintf("a%d", i)
		lines = append(lines, fmt.Sprintf(`{"type":"message","id":%q,"parentId":%q,"timestamp":"","message":{"role":"user","content":"%s"}}`, id, parent, strings.Repeat("x", 150000)))
		parent = id
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mgr := NewSessionManagerWithDir(dir, dir)
	s, err := mgr.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.GetEntries()[0].Raw(); string(got) != first {
		t.Fatalf("resumed first record = %q, want %q", got, first)
	}
	clone, err := mgr.Clone(s, parent)
	if err != nil {
		t.Fatal(err)
	}
	if got := clone.GetEntries()[0].Raw(); string(got) != first {
		t.Fatalf("cloned first record = %q, want %q", got, first)
	}
}

func TestContextChecksUseDecodedRoleAndAPI(t *testing.T) {
	for _, tc := range []struct {
		name, members string
		assistant     bool
	}{
		{"last role is null", `"message":{"role":"system","role":null,"content":"note"}`, false},
		{"last message has no role", `"message":{"role":"system"},"message":{"content":"note"}`, false},
		{"last message has no virtual API", `"message":{"role":"assistant","api":"pi-virtual"},"message":{"role":"assistant","provider":"p","model":"m","content":[]}`, true},
		{"first message is a string", `"message":"legacy","message":{"role":"assistant","provider":"p","model":"m","content":[]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "session.jsonl")
			lines := []string{
				`{"type":"session","version":3,"id":"s","cwd":"/tmp"}`,
				`{"type":"message","id":"m","parentId":null,"timestamp":"",` + tc.members + `}`,
				`{"type":"compaction","id":"c","parentId":"m","summary":"summary","firstKeptEntryId":"m"}`,
				`{"type":"context_edit","id":"e","parentId":"c","targetId":"c","replacement":null}`,
			}
			if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			s, err := NewSessionManagerWithDir(dir, dir).Open(path)
			if err != nil {
				t.Fatal(err)
			}
			if !ContextHasMessages(s) || len(s.BuildContext(nil)) != 1 {
				t.Fatal("the kept message was treated as a system message")
			}
			_, _, branch := ContextSettingsState(s, func(api string) bool { return api == "pi-virtual" })
			if (len(branch) != 0) != tc.assistant {
				t.Fatalf("model branch = %v, want physical assistant: %v", branch, tc.assistant)
			}
		})
	}
}

func TestFullProjectionCountsUndecodableEditedMessages(t *testing.T) {
	s := NewSession("s", t.TempDir())
	for _, e := range []string{
		`{"type":"message","id":"m","parentId":null,"timestamp":"","message":null}`,
		`{"type":"context_edit","id":"e","parentId":"m","targetId":"m","replacement":null}`,
	} {
		if err := s.AppendEntry(json.RawMessage(e)); err != nil {
			t.Fatal(err)
		}
	}
	s.BuildContext(s.GetLeafID())
	if n := s.UndecodableCount(); n != 1 {
		t.Fatalf("full walk reported %d undecodable messages, want 1", n)
	}
}
