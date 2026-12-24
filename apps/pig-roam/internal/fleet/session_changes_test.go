// SPDX-License-Identifier: MIT

package fleet

import (
	"encoding/json"
	"strings"
	"testing"
)

// A session read again shows what an edit changed, and the arguments of a long one whole.
func TestSessionKeepsWhatAnEditChanged(t *testing.T) {
	args, _ := json.Marshal(map[string]any{"path": "a.go", "oldText": strings.Repeat("old\n", 2000), "newText": "new"})
	log := func(isError string) string {
		return `{"type":"message","id":"a","message":{"role":"assistant","content":[{"type":"toolCall","id":"t","name":"edit","arguments":` + string(args) + `}]}}
{"type":"message","id":"r","message":{"role":"toolResult","toolCallId":"t","toolName":"edit","isError":` + isError + `,"content":[{"type":"text","text":"ok"}],"details":{"diff":"-1 a\n+1 b","patch":"p"}}}
`
	}
	read := func(isError string) SessionTool {
		t.Helper()
		got, err := parseSessionReader(strings.NewReader(log(isError)), 10)
		if err != nil || len(got) != 1 || len(got[0].Tools) != 1 {
			t.Fatalf("read %+v (%v)", got, err)
		}
		return got[0].Tools[0]
	}
	tool := read("false")
	if tool.Details == nil || tool.Details.Diff != "-1 a\n+1 b" {
		t.Errorf("details = %+v", tool.Details)
	}
	if !json.Valid([]byte(tool.Args)) {
		t.Errorf("the arguments were cut to %d bytes", len(tool.Args))
	}
	if failed := read("true"); failed.Details != nil {
		t.Errorf("a failed edit says it changed %q", failed.Details.Diff)
	}
}

func TestSessionKeepsTheCostOfEachKindOfToken(t *testing.T) {
	const cost = `{"input":0.1,"output":0.2,"cacheRead":0.3,"cacheWrite":0.4,"total":1}`
	got, err := parseSessionReader(strings.NewReader(`{"type":"message","id":"a","message":{"role":"assistant","content":[{"type":"text","text":"x"}],"usage":{"input":1,"output":2,"cost":`+cost+`}}}`), 10)
	if err != nil || len(got) != 1 {
		t.Fatalf("read %+v (%v)", got, err)
	}
	if raw, _ := json.Marshal(got[0].Tokens); string(raw) != `{"input":1,"output":2,"cost":`+cost+`}` {
		t.Errorf("tokens = %s", raw)
	}
}
