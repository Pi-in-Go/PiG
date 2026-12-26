//go:build !pig_strip_node_extensions

package subprocess

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
)

// Pi hands every before_agent_start handler one options object, so nothing is copied back when a handler leaves it alone. A Node handler's reply names the options only when it left them different: also when the edit's prompt was rendered already and when the handler then fails.
func TestNodeBeforeAgentStartReplyCarriesOnlyEditedOptions(t *testing.T) {
	root := t.TempDir()
	h := NewHostWithConfigRoot(root, t.TempDir())
	var mu sync.Mutex
	var replies []string
	h.SetInboundObserver(func(_ string, env *Envelope) {
		if env.Response == nil {
			return
		}
		if raw := string(env.Response.Result); strings.Contains(raw, "_pigPromptResult") || strings.Contains(raw, "_pigPromptOptions") {
			mu.Lock()
			defer mu.Unlock()
			replies = append(replies, fmt.Sprint(strings.Contains(raw, "_pigPromptOptions")))
		}
	})
	loaded := loadSegmentMembers(t, h, root,
		`export default pi => pi.on('before_agent_start', (e, ctx) => { ctx.getSystemPrompt(); return {message:{customType:'m',content:'quiet',display:false}}; });`,
		`export default pi => pi.on('before_agent_start', (e, ctx) => { e.systemPromptOptions.appendSystemPrompt = 'RENDERED'; if (!ctx.getSystemPrompt().includes('RENDERED')) throw Error('stale prompt'); });`,
		`export default pi => pi.on('before_agent_start', e => { if (!e.systemPrompt.includes('RENDERED')) throw Error('edit lost'); e.systemPromptOptions.appendSystemPrompt += '+THROWN'; throw Error('after the edit'); });`)
	runner := inproc.NewRunner(loaded, root)
	var failures []string
	runner.AddErrorListener(func(err *extension.ExtensionError) { failures = append(failures, err.Error) })
	result, err := runner.EmitBeforeAgentStart(t.Context(), extension.UserPromptTrigger("hello", nil), extension.BuildSystemPromptOptions{Cwd: root, SelectedTools: []string{"read"}})
	if err != nil || result == nil || result.SystemPromptOptions == nil || result.SystemPromptOptions.AppendSystemPrompt != "RENDERED+THROWN" || len(result.Messages) != 1 {
		encoded, _ := json.Marshal(result)
		t.Fatalf("result %s, err %v", encoded, err)
	}
	if !slices.Equal(failures, []string{"after the edit"}) {
		t.Errorf("failures = %v", failures)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"false", "true", "true"}; !slices.Equal(replies, want) {
		t.Errorf("replies that carried the options = %v, want %v", replies, want)
	}
}
