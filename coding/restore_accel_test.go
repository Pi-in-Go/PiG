// SPDX-License-Identifier: MIT

package coding

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	icodingagent "github.com/Pi-in-Go/PiG/internal/codingagent"
)

// TestRestoreSessionStateRandomizedEquivalence verifies that the fast
// ContextHasMessages + ContextThinkingLevel + ContextModelSelectionBranch path
// matches the full ContextSettingsBranch + BuildContext projection across
// randomly generated branched, compacted, edited, poisoned, and virtual-model
// sessions, both in memory and reopened from disk.
func TestRestoreSessionStateRandomizedEquivalence(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "test")
	t.Setenv("ANTHROPIC_API_KEY", "test")
	services := newTestServices(t)
	fallback := fakeModel()
	isVirtual := func(api string) bool { return IsVirtualAPI(ai.API(api)) }

	rng := rand.New(rand.NewPCG(20261231, 42))
	ts := `"timestamp":"2026-11-14T03:00:00.000Z"`
	providers := []string{"openai", "anthropic", "unknown-prov"}
	models := []string{"gpt-4o", "gpt-5.4", "claude-sonnet-4-5", "missing-model"}
	thinkings := []string{"off", "minimal", "low", "medium", "high"}

	for seed := range 40 {
		dir := t.TempDir()
		mgr := icodingagent.NewSessionManagerWithDir(dir, filepath.Join(dir, "sessions"))
		live, err := mgr.Create("", "")
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		nEntries := 5 + rng.IntN(35)
		for i := range nEntries {
			id := fmt.Sprintf("e%d", i)
			parent := "null"
			if len(ids) > 0 && rng.IntN(10) != 0 {
				parent = fmt.Sprintf("%q", ids[rng.IntN(len(ids))])
			}
			var raw string
			switch rng.IntN(11) {
			case 0, 1:
				raw = fmt.Sprintf(`{"type":"message","id":%q,"parentId":%s,%s,"message":{"role":"user","content":"u%d","timestamp":%d}}`, id, parent, ts, i, i)
			case 2, 3:
				prov := providers[rng.IntN(len(providers))]
				mod := models[rng.IntN(len(models))]
				api := "openai-completions"
				if rng.IntN(4) == 0 {
					api = string(VirtualModelAPI)
				}
				raw = fmt.Sprintf(`{"type":"message","id":%q,"parentId":%s,%s,"message":{"role":"assistant","content":[{"type":"text","text":"a%d"}],"api":%q,"provider":%q,"model":%q,"usage":{"input":1,"output":1,"cacheRead":0,"cacheWrite":0,"totalTokens":2,"cost":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0,"total":0}},"stopReason":"stop","timestamp":%d}}`, id, parent, ts, i, api, prov, mod, i)
			case 4:
				prov := providers[rng.IntN(len(providers))]
				mod := models[rng.IntN(len(models))]
				if rng.IntN(5) == 0 {
					raw = fmt.Sprintf(`{"type":"model_change","id":%q,"parentId":%s,%s,"provider":5,"modelId":%q}`, id, parent, ts, mod)
				} else {
					raw = fmt.Sprintf(`{"type":"model_change","id":%q,"parentId":%s,%s,"provider":%q,"modelId":%q}`, id, parent, ts, prov, mod)
				}
			case 5:
				tl := thinkings[rng.IntN(len(thinkings))]
				raw = fmt.Sprintf(`{"type":"thinking_level_change","id":%q,"parentId":%s,%s,"thinkingLevel":%q}`, id, parent, ts, tl)
			case 6:
				raw = fmt.Sprintf(`{"type":"message","id":%q,"parentId":%s,%s,"message":{"role":"system","content":"sys","timestamp":%d}}`, id, parent, ts, i)
			case 7:
				raw = fmt.Sprintf(`{"type":"message","id":%q,"parentId":%s,%s,"message":null}`, id, parent, ts)
			case 8:
				if len(ids) > 0 {
					target := ids[rng.IntN(len(ids))]
					repl := "null"
					if rng.IntN(2) == 0 {
						repl = `{"content":"edited"}`
					}
					raw = fmt.Sprintf(`{"type":"context_edit","id":%q,"parentId":%s,%s,"targetId":%q,"replacement":%s}`, id, parent, ts, target, repl)
				} else {
					raw = fmt.Sprintf(`{"type":"custom","id":%q,"parentId":%s,%s,"customType":"x","data":1}`, id, parent, ts)
				}
			case 9:
				if len(ids) > 0 {
					kept := ids[rng.IntN(len(ids))]
					raw = fmt.Sprintf(`{"type":"compaction","id":%q,"parentId":%s,%s,"summary":"sum","firstKeptEntryId":%q,"tokensBefore":10}`, id, parent, ts, kept)
				} else {
					raw = fmt.Sprintf(`{"type":"custom","id":%q,"parentId":%s,%s,"customType":"x","data":1}`, id, parent, ts)
				}
			default:
				raw = fmt.Sprintf(`{"type":"branch_summary","id":%q,"parentId":%s,%s,"fromId":"x","summary":%q}`, id, parent, ts, []string{"", "sum"}[rng.IntN(2)])
			}
			if err := live.AppendEntry(json.RawMessage(raw)); err != nil {
				t.Fatalf("seed %d append %s: %v", seed, raw, err)
			}
			ids = append(ids, id)
		}

		reopened, err := mgr.Open(live.Path())
		if err != nil {
			t.Fatalf("seed %d reopen: %v", seed, err)
		}
		for _, sess := range []*icodingagent.Session{live, reopened} {
			for _, id := range append([]string{""}, ids...) {
				var leaf *string
				if id != "" {
					leaf = &id
				}
				if err := sess.SetLeafID(leaf); err != nil {
					continue
				}
				fullBranch := icodingagent.ContextSettingsBranch(sess)
				gotThinking, gotHasThinking, fastBranch := icodingagent.ContextSettingsState(sess, isVirtual)
				wantSel := GetBranchSelection(fullBranch, services.ModelRuntime().GetModel)
				gotSel := GetBranchSelection(fastBranch, services.ModelRuntime().GetModel)
				if (wantSel == nil) != (gotSel == nil) || (wantSel != nil && *wantSel != *gotSel) {
					t.Fatalf("seed %d leaf %q: selection got %+v, want %+v", seed, id, gotSel, wantSel)
				}
				wantThinking, _ := icodingagent.GetSessionContextSettings(fullBranch)
				wantHasThinking := false
				for _, e := range fullBranch {
					if e.Base().Type == "thinking_level_change" {
						wantHasThinking = true
						break
					}
				}
				if gotThinking != wantThinking || gotHasThinking != wantHasThinking {
					t.Fatalf("seed %d leaf %q: thinking got (%q,%v), want (%q,%v)", seed, id, gotThinking, gotHasThinking, wantThinking, wantHasThinking)
				}
				gotHasMsg := icodingagent.ContextHasMessages(sess)
				wantHasMsg := len(sess.BuildContext(sess.GetLeafID())) > 0
				if gotHasMsg != wantHasMsg {
					t.Fatalf("seed %d leaf %q: hasMessages got %v, want %v", seed, id, gotHasMsg, wantHasMsg)
				}
				gotModel, gotLvl := restoreCreatedSessionState(sess, services, fallback, ai.ThinkingLow, true)
				if !wantHasMsg && (gotModel != fallback || gotLvl != ai.ThinkingLow) {
					t.Fatalf("seed %d leaf %q: empty context restored (%v,%v)", seed, id, gotModel, gotLvl)
				}
			}
		}
	}
}

// restoreAccelFixture writes a valid long active session file: initial model and
// thinking entries followed by turns of user, assistant tool call, and tool
// result messages. Each message carries around a kilobyte of text, so decoding
// and cloning the branch is measurable work.
func restoreAccelFixture(b *testing.B, dir string, turns int) string {
	b.Helper()
	ts := "2026-11-14T03:00:00.000Z"
	var sb strings.Builder
	fmt.Fprintf(&sb, `{"type":"session","version":3,"id":"0190a000-0000-7000-8000-000000000001","timestamp":%q,"cwd":%q}`+"\n", ts, dir)
	fmt.Fprintf(&sb, `{"type":"model_change","id":"mc","parentId":null,"timestamp":%q,"provider":"openai","modelId":"gpt-4o"}`+"\n", ts)
	fmt.Fprintf(&sb, `{"type":"thinking_level_change","id":"tc","parentId":"mc","timestamp":%q,"thinkingLevel":"high"}`+"\n", ts)
	parent := "tc"
	n := 0
	for turn := range turns {
		n++
		u := fmt.Sprintf("u%d", n)
		fmt.Fprintf(&sb, `{"type":"message","id":%q,"parentId":%q,"timestamp":%q,"message":{"role":"user","content":[{"type":"text","text":"%s"}],"timestamp":%d}}`+"\n", u, parent, ts, strings.Repeat("user ", 120)+fmt.Sprint(turn), turn*10)
		parent = u
		n++
		a := fmt.Sprintf("a%d", n)
		call := fmt.Sprintf("c%d", turn)
		fmt.Fprintf(&sb, `{"type":"message","id":%q,"parentId":%q,"timestamp":%q,"message":{"role":"assistant","content":[{"type":"text","text":"calling"},{"type":"toolCall","id":%q,"name":"read","arguments":{"path":"file%d.go"}}],"api":"openai-completions","provider":"openai","model":"gpt-4o","usage":{"input":1,"output":1,"cacheRead":0,"cacheWrite":0,"totalTokens":2,"cost":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0,"total":0}},"stopReason":"toolUse","timestamp":%d}}`+"\n", a, parent, ts, call, turn, turn*10+1)
		parent = a
		n++
		r := fmt.Sprintf("r%d", n)
		fmt.Fprintf(&sb, `{"type":"message","id":%q,"parentId":%q,"timestamp":%q,"message":{"role":"toolResult","toolCallId":%q,"toolName":"read","content":[{"type":"text","text":"%s"}],"isError":false,"timestamp":%d}}`+"\n", r, parent, ts, call, strings.Repeat("out ", 160)+fmt.Sprint(turn), turn*10+2)
		parent = r
	}
	fmt.Fprintf(&sb, `{"type":"thinking_level_change","id":"tc2","parentId":%q,"timestamp":%q,"thinkingLevel":"high"}`+"\n", parent, ts)
	path := filepath.Join(dir, fmt.Sprintf("session-%d.jsonl", turns))
	if err := os.WriteFile(path, []byte(sb.String()), 0o600); err != nil {
		b.Fatal(err)
	}
	return path
}

func restoreAccelServices(b *testing.B) (*AgentSessionServices, *ai.Model) {
	b.Helper()
	root := b.TempDir()
	cwd := filepath.Join(root, "cwd")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		b.Fatal(err)
	}
	b.Setenv("PIG_HOME", filepath.Join(root, "pig"))
	services, err := CreateAgentSessionServices(CreateAgentSessionServicesOptions{CWD: cwd})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(services.Close)
	return services, fakeModel()
}

var restoreAccelSink any

func BenchmarkRestoreAccelCreatedSessionState(b *testing.B) {
	services, fallback := restoreAccelServices(b)
	for _, turns := range []int{50, 300} {
		b.Run(fmt.Sprintf("turns=%d", turns), func(b *testing.B) {
			path := restoreAccelFixture(b, b.TempDir(), turns)
			manager := newSessionManagerForDir(services, b.TempDir())
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				inner, err := manager.Open(path)
				if err != nil {
					b.Fatal(err)
				}
				model, thinking := restoreCreatedSessionState(inner, services, fallback, ai.ThinkingLow, true)
				restoreAccelSink = []any{model, thinking}
			}
		})
	}
}

func BenchmarkRestoreAccelRuntimeState(b *testing.B) {
	services, fallback := restoreAccelServices(b)
	for _, turns := range []int{50, 300} {
		b.Run(fmt.Sprintf("turns=%d", turns), func(b *testing.B) {
			path := restoreAccelFixture(b, b.TempDir(), turns)
			manager := newSessionManagerForDir(services, b.TempDir())
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				inner, err := manager.Open(path)
				if err != nil {
					b.Fatal(err)
				}
				model, thinking := restoreSessionRuntimeState(inner, services, fallback, ai.ThinkingLow, true)
				restoreAccelSink = []any{model, thinking}
			}
		})
	}
}

func BenchmarkRestoreAccelContextHasMessages(b *testing.B) {
	services, _ := restoreAccelServices(b)
	for _, turns := range []int{50, 300} {
		b.Run(fmt.Sprintf("turns=%d", turns), func(b *testing.B) {
			path := restoreAccelFixture(b, b.TempDir(), turns)
			manager := newSessionManagerForDir(services, b.TempDir())
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				inner, err := manager.Open(path)
				if err != nil {
					b.Fatal(err)
				}
				restoreAccelSink = !icodingagent.ContextHasMessages(inner)
			}
		})
	}
}

func BenchmarkRestoreAccelResumeNewSession(b *testing.B) {
	services, fallback := restoreAccelServices(b)
	for _, turns := range []int{50, 300} {
		b.Run(fmt.Sprintf("turns=%d", turns), func(b *testing.B) {
			path := restoreAccelFixture(b, b.TempDir(), turns)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				session, err := NewSession(services, SessionOptions{Model: fallback, ResumePath: path, SkipBuiltinTools: true})
				if err != nil {
					b.Fatal(err)
				}
				restoreAccelSink = session.Model()
				if err := session.Close(); err != nil {
					b.Fatal(err)
				}
				for range session.Events() {
				}
			}
		})
	}
}
