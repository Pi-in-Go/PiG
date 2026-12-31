package compaction

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/agent"
	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/internal/codingagent"
	"github.com/Pi-in-Go/PiG/internal/pioracle"
)

// ─── Synthetic Message Builders & Direct-Law Helpers ─────────────────────────

func propSystemMsg(text string, ts int64) agent.AgentMessage {
	return agent.AgentMessage{System: &ai.SystemMessage{Content: ai.SystemText(text), Timestamp: ts}}
}

func propUserMsg(text string, ts int64) agent.AgentMessage {
	return agent.AgentMessage{User: &agent.UserMessage{Role: agent.RoleUser, Content: ai.UserText(text), Timestamp: ts}}
}

func propAssistantTextMsg(text string, ts int64, inputTokens, outputTokens int) agent.AgentMessage {
	return agent.AgentMessage{
		Assistant: &agent.AssistantMessage{
			Role:       agent.RoleAssistant,
			Content:    []ai.AssistantContentBlock{ai.TextContent{Text: text}},
			API:        "anthropic-messages",
			Provider:   "anthropic",
			ModelID:    "claude-sonnet-4-20250514",
			StopReason: ai.StopReasonStop,
			Usage:      &ai.Usage{Input: inputTokens, Output: outputTokens, TotalTokens: inputTokens + outputTokens},
			Timestamp:  ts,
		},
	}
}

func propAssistantToolCallsMsg(calls []ai.ToolCall, ts int64) agent.AgentMessage {
	blocks := make([]ai.AssistantContentBlock, len(calls))
	for i, c := range calls {
		blocks[i] = c
	}
	return agent.AgentMessage{
		Assistant: &agent.AssistantMessage{
			Role:       agent.RoleAssistant,
			Content:    blocks,
			API:        "anthropic-messages",
			Provider:   "anthropic",
			ModelID:    "claude-sonnet-4-20250514",
			StopReason: ai.StopReasonToolUse,
			Timestamp:  ts,
		},
	}
}

func propToolResultMsg(callID, toolName, text string, ts int64) agent.AgentMessage {
	return agent.AgentMessage{
		ToolResult: &agent.ToolResultMessage{
			Role:       agent.RoleToolResult,
			ToolCallID: callID,
			ToolName:   toolName,
			Content:    []ai.ToolResultMessageContent{ai.TextContent{Text: text}},
			Timestamp:  ts,
		},
	}
}

func propRawEntries(entries []codingagent.SessionEntry) []json.RawMessage {
	out := make([]json.RawMessage, len(entries))
	for i, e := range entries {
		out[i] = e.Raw()
	}
	return out
}

func propMsgKey(m agent.AgentMessage) string {
	switch {
	case m.System != nil:
		if txt, ok := m.System.Content.(ai.SystemText); ok {
			return "system:" + string(txt)
		}
		raw, _ := json.Marshal(m.System.Content)
		return "system:" + string(raw)
	case m.User != nil:
		switch c := m.User.Content.(type) {
		case ai.UserText:
			return "user:" + string(c)
		case ai.UserContentBlocks:
			parts := make([]string, 0, len(c))
			for _, b := range c {
				if tc, ok := b.(ai.TextContent); ok {
					parts = append(parts, tc.Text)
				}
			}
			return "user:" + strings.Join(parts, "|")
		default:
			raw, _ := json.Marshal(m.User.Content)
			return "user:" + string(raw)
		}
	case m.Assistant != nil:
		parts := make([]string, 0, len(m.Assistant.Content))
		for _, b := range m.Assistant.Content {
			switch v := b.(type) {
			case ai.TextContent:
				parts = append(parts, "t:"+v.Text)
			case ai.ToolCall:
				parts = append(parts, "tc:"+v.ID+":"+v.Name)
			case ai.ThinkingContent:
				parts = append(parts, "th:"+v.Thinking)
			}
		}
		return "assistant:" + strings.Join(parts, ",")
	case m.ToolResult != nil:
		return "toolResult:" + m.ToolResult.ToolCallID + ":" + m.ToolResult.ToolName + ":" + m.ToolResult.Text()
	case m.Custom != nil:
		role, _ := m.Custom["role"].(string)
		switch role {
		case agent.RoleCompactionSummary:
			s, _ := m.Custom["summary"].(string)
			return "compactionSummary:" + s
		case agent.RoleBranchSummary:
			s, _ := m.Custom["summary"].(string)
			return "branchSummary:" + s
		case agent.RoleCustom:
			ct, _ := m.Custom["customType"].(string)
			raw, _ := json.Marshal(m.Custom["content"])
			return "custom:" + ct + ":" + string(raw)
		case agent.RoleBashExecution:
			cmd, _ := m.Custom["command"].(string)
			out, _ := m.Custom["output"].(string)
			return "bashExecution:" + cmd + ":" + out
		default:
			raw, _ := json.Marshal(m.Custom)
			return role + ":" + string(raw)
		}
	default:
		return "unknown"
	}
}

func propMsgKeys(msgs []agent.AgentMessage) []string {
	out := make([]string, len(msgs))
	for i, m := range msgs {
		out[i] = propMsgKey(m)
	}
	return out
}

// propCheckToolBoundaries verifies every toolResult has its matching assistant
// toolCall earlier in msgs (no orphaned tool results across a cut).
func propCheckToolBoundaries(t *testing.T, label string, msgs []agent.AgentMessage) {
	t.Helper()
	declared := make(map[string]struct{})
	for i, m := range msgs {
		if m.Assistant != nil {
			for _, b := range m.Assistant.Content {
				if tc, ok := b.(ai.ToolCall); ok {
					declared[tc.ID] = struct{}{}
				}
			}
		}
		if m.ToolResult != nil {
			if _, ok := declared[m.ToolResult.ToolCallID]; !ok {
				t.Fatalf("%s: orphaned toolResult at index %d (toolCallId=%q has no preceding assistant toolCall)",
					label, i, m.ToolResult.ToolCallID)
			}
		}
	}
}

func propCheckNoDuplicates(t *testing.T, label string, keys []string) {
	t.Helper()
	seen := make(map[string]int, len(keys))
	for i, k := range keys {
		if prev, dup := seen[k]; dup {
			t.Fatalf("%s: duplicate item %q at indices %d and %d", label, k, prev, i)
		}
		seen[k] = i
	}
}

// ─── Batched Pinned Pi Oracle Types ──────────────────────────────────────────

type propOraclePrepReq struct {
	Entries []json.RawMessage `json:"entries"`
	Keep    int               `json:"keep"`
}

type propOracleCutGroupReq struct {
	Entries []json.RawMessage `json:"entries"`
	Keeps   []int             `json:"keeps"`
}

type propOracleReq struct {
	Preps     []propOraclePrepReq     `json:"preps"`
	Replays   [][]json.RawMessage     `json:"replays"`
	CutGroups []propOracleCutGroupReq `json:"cutGroups"`
}

type propOraclePrepResp struct {
	Nil                 bool                 `json:"nil"`
	FirstKeptEntryID    string               `json:"firstKeptEntryId"`
	IsSplitTurn         bool                 `json:"isSplitTurn"`
	PreviousSummary     string               `json:"previousSummary"`
	MessagesToSummarize []agent.AgentMessage `json:"messagesToSummarize"`
	TurnPrefixMessages  []agent.AgentMessage `json:"turnPrefixMessages"`
	KeptNonSys          []agent.AgentMessage `json:"keptNonSys"`
	AllNonSys           []agent.AgentMessage `json:"allNonSys"`
}

type propOracleCutResp struct {
	FirstKeptEntryIndex int  `json:"firstKeptEntryIndex"`
	TurnStartIndex      int  `json:"turnStartIndex"`
	IsSplitTurn         bool `json:"isSplitTurn"`
}

type propOracleResp struct {
	Preps     []propOraclePrepResp   `json:"preps"`
	Replays   [][]agent.AgentMessage `json:"replays"`
	CutGroups [][]propOracleCutResp  `json:"cutGroups"`
}

// TestPropertyCompaction verifies deterministic compaction properties over the
// real production entrypoints (PrepareCompaction, Compact, FindCutPoint,
// Session.AppendCompaction, BuildContext, BuildSessionContext, Branch, Clone,
// and persisted Open) against the pinned Pi oracle in a single batched Node
// invocation for the package, combined with direct partition and boundary laws.
func TestPropertyCompaction(t *testing.T) {
	t.Parallel()

	type prepCheck struct {
		label            string
		wantNil          bool
		got              *CompactionPreparation
		branch           []codingagent.SessionEntry
		wantPrevSummary  string
		checkPrevSummary bool
	}
	type replayCheck struct {
		label      string
		gotCtx     []agent.AgentMessage
		gotSessCtx []agent.AgentMessage
		reloaded   []agent.AgentMessage
		cloned     []agent.AgentMessage
	}
	type cutCheck struct {
		caseIdx int
		entries []codingagent.SessionEntry
		keeps   []int
		got     []CutPointResult
	}

	var (
		req          propOracleReq
		prepChecks   []prepCheck
		replayChecks []replayCheck
		cutChecks    []cutCheck

		ordinaryCuts     int
		splitTurnCuts    int
		emptyCuts        int
		laterCompactions int
		forkChecks       int
		systemCases      int
		contextEditCases int
	)

	addPrep := func(label string, branch []codingagent.SessionEntry, keep int, got *CompactionPreparation, wantNil bool, checkPrev bool, wantPrev string) {
		req.Preps = append(req.Preps, propOraclePrepReq{Entries: propRawEntries(branch), Keep: keep})
		prepChecks = append(prepChecks, prepCheck{
			label:            label,
			wantNil:          wantNil,
			got:              got,
			branch:           branch,
			checkPrevSummary: checkPrev,
			wantPrevSummary:  wantPrev,
		})
	}
	addReplay := func(label string, s *codingagent.Session, reloaded, cloned []agent.AgentMessage) {
		req.Replays = append(req.Replays, propRawEntries(s.GetBranch()))
		replayChecks = append(replayChecks, replayCheck{
			label:      label,
			gotCtx:     s.BuildContext(nil),
			gotSessCtx: s.BuildSessionContext().Messages,
			reloaded:   reloaded,
			cloned:     cloned,
		})
	}

	stubStreamFn := func(summaryText string) StreamFn {
		return func(_ context.Context, _ *ai.Model, _ string, _ []agent.AgentMessage, _ ai.StreamOptions) (string, *ai.Usage, error) {
			return summaryText, &ai.Usage{Input: 80, Output: 40, TotalTokens: 120}, nil
		}
	}

	// ── 1. Collect CutPartitionAndReplay cases ────────────────────────────────
	const cases = 64
	const persistedSubset = 8
	persistRoot := t.TempDir()
	persistCwd := filepath.Join(persistRoot, "work")
	persistDir := filepath.Join(persistRoot, "sessions")

	model := &ai.Model{
		ID:           "claude-sonnet-4-20250514",
		Capabilities: ai.ModelCapabilities{ContextWindow: 200000, MaxOutputTokens: 8192},
	}

	for caseIdx := range cases {
		seed := uint64(0xC049AC01 + caseIdx)
		rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
		ts := int64(100000 + caseIdx*10000)
		seq := 0
		nextTS := func() int64 { ts += 10; return ts }
		nextSeq := func() int { seq++; return seq }

		var sess *codingagent.Session
		var sm *codingagent.SessionManager
		persisted := caseIdx < persistedSubset
		if persisted {
			sm = codingagent.NewSessionManagerWithDir(persistCwd, persistDir)
			var err error
			sess, err = sm.Create("", "")
			if err != nil {
				t.Fatalf("seed=%d Create: %v", seed, err)
			}
		} else {
			sess = codingagent.NewSession(fmt.Sprintf("prop-%d", caseIdx), "/work")
		}

		if caseIdx%3 == 0 {
			systemCases++
			if _, err := sess.AppendMessage(propSystemMsg(fmt.Sprintf("sys-%d", caseIdx), nextTS())); err != nil {
				t.Fatalf("seed=%d append system: %v", seed, err)
			}
		}

		var editableUserIDs, turnUserIDs []string
		appendTurn := func(tagPrefix string, maxToolPairs int) {
			n := nextSeq()
			uPad := strings.Repeat("u", 24+rng.IntN(220))
			uid, err := sess.AppendMessage(propUserMsg(fmt.Sprintf("%s-u%d-%s", tagPrefix, n, uPad), nextTS()))
			if err != nil {
				t.Fatalf("seed=%d append user: %v", seed, err)
			}
			turnUserIDs = append(turnUserIDs, uid)
			editableUserIDs = append(editableUserIDs, uid)

			if rng.IntN(3) == 0 {
				levels := []string{"low", "medium", "high"}
				if _, err := sess.AppendThinkingLevelChange(levels[rng.IntN(len(levels))]); err != nil {
					t.Fatalf("seed=%d append thinking: %v", seed, err)
				}
			}

			for p := range rng.IntN(maxToolPairs + 1) {
				callCount := 1
				if rng.IntN(3) == 0 {
					callCount = 2
				}
				calls := make([]ai.ToolCall, callCount)
				for c := range callCount {
					calls[c] = ai.ToolCall{
						ID:        fmt.Sprintf("%s-call-%d-%d-%d", tagPrefix, n, p, c),
						Name:      "read",
						Arguments: map[string]any{"path": fmt.Sprintf("f-%d-%d.go", n, c)},
					}
				}
				if _, err := sess.AppendMessage(propAssistantToolCallsMsg(calls, nextTS())); err != nil {
					t.Fatalf("seed=%d append tool calls: %v", seed, err)
				}
				for _, tc := range calls {
					rPad := strings.Repeat("r", 80+rng.IntN(500))
					if _, err := sess.AppendMessage(propToolResultMsg(tc.ID, tc.Name, fmt.Sprintf("%s-res-%s-%s", tagPrefix, tc.ID, rPad), nextTS())); err != nil {
						t.Fatalf("seed=%d append tool result: %v", seed, err)
					}
				}
				if rng.IntN(4) == 0 {
					if _, err := sess.AppendModelChange("anthropic", "claude-sonnet-4-20250514"); err != nil {
						t.Fatalf("seed=%d append model_change: %v", seed, err)
					}
				}
			}

			if rng.IntN(5) == 0 {
				cn := nextSeq()
				if _, err := sess.AppendCustomMessageEntry("note", fmt.Sprintf("%s-custom-%d", tagPrefix, cn), true, nil); err != nil {
					t.Fatalf("seed=%d append custom: %v", seed, err)
				}
			}

			aPad := strings.Repeat("a", 24+rng.IntN(220))
			if _, err := sess.AppendMessage(propAssistantTextMsg(fmt.Sprintf("%s-a%d-%s", tagPrefix, n, aPad), nextTS(), 300+n*10, 80)); err != nil {
				t.Fatalf("seed=%d append assistant: %v", seed, err)
			}
		}

		for range 3 + rng.IntN(5) {
			appendTurn("t1", 3)
		}

		if caseIdx%4 == 0 && len(editableUserIDs) > 1 {
			contextEditCases++
			target := editableUserIDs[rng.IntN(len(editableUserIDs)-1)]
			var repl *codingagent.ContextEditReplacement
			if caseIdx%8 == 0 {
				repl = &codingagent.ContextEditReplacement{Content: []byte(fmt.Sprintf(`"edited-%d"`, caseIdx))}
			}
			if _, err := sess.AppendContextEdit(target, repl); err != nil {
				t.Fatalf("seed=%d AppendContextEdit: %v", seed, err)
			}
		}

		branch := sess.GetBranch()
		ctxBranch := sess.GetContextBranch()

		// Empty cut: huge keepRecentTokens -> nil preparation in both Go and Pi.
		hugeSettings := CompactionSettings{Enabled: true, ReserveTokens: 256, KeepRecentTokens: 1 << 20}
		gotHuge := PrepareCompaction(branch, hugeSettings)
		addPrep(fmt.Sprintf("seed=%d empty-cut", seed), branch, hugeSettings.KeepRecentTokens, gotHuge, true, false, "")
		emptyCuts++

		// Feasible cut budget (falling back to 1 when the sampled budget retains everything).
		budgets := []int{20, 90, 220, 450, 900}
		keepTokens := budgets[rng.IntN(len(budgets))]
		settings := CompactionSettings{Enabled: true, ReserveTokens: 256, KeepRecentTokens: keepTokens}
		prep := PrepareCompaction(branch, settings)
		prepCtx := PrepareCompaction(ctxBranch, settings)
		if prep == nil {
			addPrep(fmt.Sprintf("seed=%d compact1-nil-keep=%d", seed, keepTokens), branch, keepTokens, nil, true, false, "")
			keepTokens = 1
			settings.KeepRecentTokens = keepTokens
			prep = PrepareCompaction(branch, settings)
			prepCtx = PrepareCompaction(ctxBranch, settings)
		}
		if prep == nil {
			t.Fatalf("seed=%d expected feasible cut at keep=1, got nil", seed)
		}
		if prepCtx == nil || prepCtx.FirstKeptEntryID != prep.FirstKeptEntryID || prepCtx.IsSplitTurn != prep.IsSplitTurn {
			t.Fatalf("seed=%d GetContextBranch preparation diverged from GetBranch", seed)
		}
		addPrep(fmt.Sprintf("seed=%d compact1", seed), branch, keepTokens, prep, false, false, "")
		if prep.IsSplitTurn {
			splitTurnCuts++
		} else {
			ordinaryCuts++
		}

		// Execute Compact + AppendCompaction and verify compaction-at-leaf guard.
		res1, err := Compact(context.Background(), *prep, model, "test-key", nil, "", "", stubStreamFn(fmt.Sprintf("summary-1-seed-%d", seed)), nil, nil, ai.RetryCallbacks{}, sess.ID())
		if err != nil {
			t.Fatalf("seed=%d Compact1: %v", seed, err)
		}
		comp1ID, err := sess.AppendCompaction(res1.Summary, res1.FirstKeptEntryID, res1.TokensBefore, res1.Details, false, res1.Usage)
		if err != nil {
			t.Fatalf("seed=%d AppendCompaction1: %v", seed, err)
		}
		if afterComp := PrepareCompaction(sess.GetBranch(), settings); afterComp != nil {
			t.Fatalf("seed=%d expected nil PrepareCompaction when leaf is compaction", seed)
		}
		addReplay(fmt.Sprintf("seed=%d after-compact1", seed), sess, nil, nil)

		// Append unsummarized tail.
		for range 1 + rng.IntN(3) {
			appendTurn("tail", 2)
		}
		addReplay(fmt.Sprintf("seed=%d after-tail", seed), sess, nil, nil)

		// Later (2nd) compaction on extended branch.
		branch2 := sess.GetBranch()
		settings2 := CompactionSettings{Enabled: true, ReserveTokens: 256, KeepRecentTokens: 1 + rng.IntN(160)}
		prep2 := PrepareCompaction(branch2, settings2)
		if prep2 == nil {
			addPrep(fmt.Sprintf("seed=%d compact2-nil-keep=%d", seed, settings2.KeepRecentTokens), branch2, settings2.KeepRecentTokens, nil, true, false, "")
			settings2.KeepRecentTokens = 1
			prep2 = PrepareCompaction(branch2, settings2)
		}
		if prep2 != nil {
			laterCompactions++
			addPrep(fmt.Sprintf("seed=%d compact2", seed), branch2, settings2.KeepRecentTokens, prep2, false, true, res1.Summary)
			res2, err := Compact(context.Background(), *prep2, model, "test-key", nil, "", "", stubStreamFn(fmt.Sprintf("summary-2-seed-%d", seed)), nil, nil, ai.RetryCallbacks{}, sess.ID())
			if err != nil {
				t.Fatalf("seed=%d Compact2: %v", seed, err)
			}
			if _, err := sess.AppendCompaction(res2.Summary, res2.FirstKeptEntryID, res2.TokensBefore, res2.Details, false, res2.Usage); err != nil {
				t.Fatalf("seed=%d AppendCompaction2: %v", seed, err)
			}
			addReplay(fmt.Sprintf("seed=%d after-compact2", seed), sess, nil, nil)
			appendTurn("tail2", 1)
			addReplay(fmt.Sprintf("seed=%d after-tail2", seed), sess, nil, nil)
		}

		// Fork to pre-compaction turn start or comp1ID, append forked turn.
		forkTarget := comp1ID
		if caseIdx%2 == 0 && len(turnUserIDs) > 0 {
			forkTarget = turnUserIDs[0]
		}
		if err := sess.Branch(forkTarget); err != nil {
			t.Fatalf("seed=%d Branch(%q): %v", seed, forkTarget, err)
		}
		appendTurn("fork", 1)
		forkChecks++

		var reloadedCtx, clonedCtx []agent.AgentMessage
		if persisted {
			reloaded, err := sm.Open(sess.Path())
			if err != nil {
				t.Fatalf("seed=%d Open: %v", seed, err)
			}
			reloadedCtx = reloaded.BuildContext(nil)
			if leaf := sess.GetLeafID(); leaf != nil {
				cloned, err := sm.Clone(sess, *leaf)
				if err != nil {
					t.Fatalf("seed=%d Clone(%q): %v", seed, *leaf, err)
				}
				clonedCtx = cloned.BuildContext(nil)
			}
		}
		addReplay(fmt.Sprintf("seed=%d after-fork", seed), sess, reloadedCtx, clonedCtx)
	}

	// ── 2. Collect FindCutPointRawEdgeCases cases ─────────────────────────────
	rawKeeps := []int{0, 1, 25, 120, 600, 100000}
	rawRng := rand.New(rand.NewPCG(0xF14DC07E, 0x9e3779b97f4a7c15))
	for caseIdx := range 60 {
		sess := codingagent.NewSession(fmt.Sprintf("raw-cut-%d", caseIdx), "/work")
		ts := int64(20000 + caseIdx*1000)
		for turn := range 1 + rawRng.IntN(5) {
			ts += 10
			uPad := strings.Repeat("u", 8+rawRng.IntN(200))
			if _, err := sess.AppendMessage(propUserMsg(fmt.Sprintf("u-%d-%s", turn, uPad), ts)); err != nil {
				t.Fatal(err)
			}
			if rawRng.IntN(3) == 0 {
				if _, err := sess.AppendThinkingLevelChange("medium"); err != nil {
					t.Fatal(err)
				}
			}
			for p := range rawRng.IntN(3) {
				ts += 10
				callID := fmt.Sprintf("c-%d-%d", turn, p)
				if _, err := sess.AppendMessage(propAssistantToolCallsMsg([]ai.ToolCall{{ID: callID, Name: "read", Arguments: map[string]any{"path": "a.go"}}}, ts)); err != nil {
					t.Fatal(err)
				}
				ts += 10
				rPad := strings.Repeat("r", 40+rawRng.IntN(400))
				if _, err := sess.AppendMessage(propToolResultMsg(callID, "read", fmt.Sprintf("res-%d-%d-%s", turn, p, rPad), ts)); err != nil {
					t.Fatal(err)
				}
			}
			if rawRng.IntN(3) != 0 {
				ts += 10
				aPad := strings.Repeat("a", 8+rawRng.IntN(200))
				if _, err := sess.AppendMessage(propAssistantTextMsg(fmt.Sprintf("a-%d-%s", turn, aPad), ts, 100, 50)); err != nil {
					t.Fatal(err)
				}
			}
		}
		entries := sess.GetBranch()
		got := make([]CutPointResult, len(rawKeeps))
		for i, k := range rawKeeps {
			got[i] = FindCutPoint(entries, 0, len(entries), k)
		}
		req.CutGroups = append(req.CutGroups, propOracleCutGroupReq{Entries: propRawEntries(entries), Keeps: rawKeeps})
		cutChecks = append(cutChecks, cutCheck{caseIdx: caseIdx, entries: entries, keeps: rawKeeps, got: got})
	}

	// ── 3. Single batched pinned Pi oracle invocation for the package ─────────
	var want propOracleResp
	pioracle.Run(t, `
const c = await load("pi-coding-agent/core/compaction/compaction.js");
const s = await load("pi-coding-agent/core/session-manager.js");
emit({
	preps: input.preps.map((q) => {
		const p = c.prepareCompaction(q.entries, { enabled: true, reserveTokens: 256, keepRecentTokens: q.keep });
		if (!p) return { nil: true };
		const proj = s.buildSessionProjection(q.entries);
		const prevIdx = proj.entries.findIndex((e) => e.sourceEntry.type === "compaction" && e.messages.length > 0);
		const start = prevIdx >= 0 ? prevIdx + 1 : 0;
		const nonSys = (slice) => slice.flatMap((e) => e.sourceEntry.type === "compaction" ? [] : e.messages.filter((m) => m.role !== "system"));
		const cutIdx = proj.entries.findIndex((e, i) => i >= start && e.sourceEntry.id === p.firstKeptEntryId);
		return {
			nil: false,
			firstKeptEntryId: p.firstKeptEntryId,
			isSplitTurn: p.isSplitTurn,
			previousSummary: p.previousSummary ?? "",
			messagesToSummarize: p.messagesToSummarize,
			turnPrefixMessages: p.turnPrefixMessages,
			keptNonSys: cutIdx >= 0 ? nonSys(proj.entries.slice(cutIdx)) : [],
			allNonSys: nonSys(proj.entries.slice(start)),
		};
	}),
	replays: input.replays.map((entries) => s.buildSessionContext(entries).messages),
	cutGroups: input.cutGroups.map((g) => g.keeps.map((k) => c.findCutPoint(g.entries, 0, g.entries.length, k))),
});`, req, &want)

	// ── 4. Assert against pinned Pi oracle & direct laws ──────────────────────
	t.Run("CutPartitionAndReplay", func(t *testing.T) {
		for i, chk := range prepChecks {
			w := want.Preps[i]
			if (chk.got == nil) != w.Nil {
				t.Fatalf("%s: PrepareCompaction nil=%v, Pi nil=%v", chk.label, chk.got == nil, w.Nil)
			}
			if chk.wantNil {
				if chk.got != nil || !w.Nil {
					t.Fatalf("%s: expected nil preparation, got nil=%v Pi nil=%v", chk.label, chk.got == nil, w.Nil)
				}
				continue
			}
			p := chk.got
			if p.FirstKeptEntryID != w.FirstKeptEntryID {
				t.Fatalf("%s: FirstKeptEntryID=%q, Pi=%q", chk.label, p.FirstKeptEntryID, w.FirstKeptEntryID)
			}
			if p.IsSplitTurn != w.IsSplitTurn {
				t.Fatalf("%s: IsSplitTurn=%v, Pi=%v", chk.label, p.IsSplitTurn, w.IsSplitTurn)
			}
			if p.PreviousSummary != w.PreviousSummary {
				t.Fatalf("%s: PreviousSummary=%q, Pi=%q", chk.label, p.PreviousSummary, w.PreviousSummary)
			}
			if chk.checkPrevSummary && p.PreviousSummary != chk.wantPrevSummary {
				t.Fatalf("%s: PreviousSummary=%q, want %q", chk.label, p.PreviousSummary, chk.wantPrevSummary)
			}
			// Direct law: never cut on a toolResult entry.
			for _, e := range chk.branch {
				if e.Base().ID == p.FirstKeptEntryID {
					if m, ok := codingagent.AsMessage(e); ok && m.Message.Role() == agent.RoleToolResult {
						t.Fatalf("%s: cut landed on toolResult %q", chk.label, p.FirstKeptEntryID)
					}
					break
				}
			}
			gotSumKeys := propMsgKeys(p.MessagesToSummarize)
			gotPrefKeys := propMsgKeys(p.TurnPrefixMessages)
			if !slices.Equal(gotSumKeys, propMsgKeys(w.MessagesToSummarize)) {
				t.Fatalf("%s: MessagesToSummarize mismatch:\ngot: %v\npi:  %v", chk.label, gotSumKeys, propMsgKeys(w.MessagesToSummarize))
			}
			if !slices.Equal(gotPrefKeys, propMsgKeys(w.TurnPrefixMessages)) {
				t.Fatalf("%s: TurnPrefixMessages mismatch:\ngot: %v\npi:  %v", chk.label, gotPrefKeys, propMsgKeys(w.TurnPrefixMessages))
			}
			// Direct law: exact partition without duplicates & intact tool boundaries.
			keptKeys := propMsgKeys(w.KeptNonSys)
			partitioned := make([]string, 0, len(gotSumKeys)+len(gotPrefKeys)+len(keptKeys))
			partitioned = append(partitioned, gotSumKeys...)
			partitioned = append(partitioned, gotPrefKeys...)
			partitioned = append(partitioned, keptKeys...)
			if !slices.Equal(partitioned, propMsgKeys(w.AllNonSys)) {
				t.Fatalf("%s: partition mismatch:\ngot: %v\npi:  %v", chk.label, partitioned, propMsgKeys(w.AllNonSys))
			}
			propCheckNoDuplicates(t, chk.label+" partition", partitioned)
			summarizedAll := make([]agent.AgentMessage, 0, len(p.MessagesToSummarize)+len(p.TurnPrefixMessages))
			summarizedAll = append(summarizedAll, p.MessagesToSummarize...)
			summarizedAll = append(summarizedAll, p.TurnPrefixMessages...)
			propCheckToolBoundaries(t, chk.label+" summarized", summarizedAll)
		}

		for i, chk := range replayChecks {
			wantKeys := propMsgKeys(want.Replays[i])
			gotKeys := propMsgKeys(chk.gotCtx)
			if !slices.Equal(gotKeys, wantKeys) {
				t.Fatalf("%s: BuildContext mismatch:\ngot: %v\npi:  %v", chk.label, gotKeys, wantKeys)
			}
			if !slices.Equal(propMsgKeys(chk.gotSessCtx), wantKeys) {
				t.Fatalf("%s: BuildSessionContext mismatch", chk.label)
			}
			if chk.reloaded != nil && !slices.Equal(propMsgKeys(chk.reloaded), wantKeys) {
				t.Fatalf("%s: reloaded BuildContext diverged from Pi", chk.label)
			}
			if chk.cloned != nil && !slices.Equal(propMsgKeys(chk.cloned), wantKeys) {
				t.Fatalf("%s: cloned BuildContext diverged from Pi", chk.label)
			}
			propCheckNoDuplicates(t, chk.label+" replay", gotKeys)
			propCheckToolBoundaries(t, chk.label+" replay", chk.gotCtx)
			compSummaries := 0
			for _, m := range chk.gotCtx {
				if m.Role() == agent.RoleCompactionSummary {
					compSummaries++
				}
			}
			if compSummaries > 1 {
				t.Fatalf("%s: expected <=1 compactionSummary, got %d", chk.label, compSummaries)
			}
		}

		if ordinaryCuts == 0 || splitTurnCuts == 0 || emptyCuts == 0 || laterCompactions == 0 || forkChecks == 0 || systemCases == 0 || contextEditCases == 0 {
			t.Fatalf("incomplete property coverage: ordinary=%d split=%d empty=%d later=%d fork=%d system=%d edit=%d",
				ordinaryCuts, splitTurnCuts, emptyCuts, laterCompactions, forkChecks, systemCases, contextEditCases)
		}
	})

	t.Run("FindCutPointRawEdgeCases", func(t *testing.T) {
		if got := FindCutPoint(nil, 0, 0, 100); got != (CutPointResult{FirstKeptEntryIndex: 0, TurnStartIndex: -1}) {
			t.Fatalf("empty entries: got %+v", got)
		}
		metaOnly := []codingagent.SessionEntry{
			mustSessionEntry(t, map[string]any{"type": "thinking_level_change", "id": "m1", "parentId": nil, "timestamp": "2026-01-01T00:00:00.000Z", "thinkingLevel": "high"}),
			mustSessionEntry(t, map[string]any{"type": "model_change", "id": "m2", "parentId": "m1", "timestamp": "2026-01-01T00:00:01.000Z", "provider": "anthropic", "modelId": "m"}),
		}
		if got := FindCutPoint(metaOnly, 0, len(metaOnly), 10); got != (CutPointResult{FirstKeptEntryIndex: 0, TurnStartIndex: -1}) {
			t.Fatalf("metadata-only: got %+v", got)
		}

		for i, chk := range cutChecks {
			for j, keep := range chk.keeps {
				w := want.CutGroups[i][j]
				wantCut := CutPointResult{
					FirstKeptEntryIndex: w.FirstKeptEntryIndex,
					TurnStartIndex:      w.TurnStartIndex,
					IsSplitTurn:         w.IsSplitTurn,
				}
				if chk.got[j] != wantCut {
					t.Fatalf("case=%d keep=%d: FindCutPoint=%+v, Pi=%+v", chk.caseIdx, keep, chk.got[j], wantCut)
				}
				if chk.got[j].FirstKeptEntryIndex < len(chk.entries) {
					if m, ok := codingagent.AsMessage(chk.entries[chk.got[j].FirstKeptEntryIndex]); ok && m.Message.Role() == agent.RoleToolResult {
						t.Fatalf("case=%d keep=%d: FindCutPoint landed on toolResult at %d", chk.caseIdx, keep, chk.got[j].FirstKeptEntryIndex)
					}
				}
			}
		}
	})
}
