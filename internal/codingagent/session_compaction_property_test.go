package codingagent

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/agent"
	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/internal/pioracle"
)

// ─── Synthetic Message Builders & Direct-Law Helpers ─────────────────────────

func sessPropSystemMsg(text string, ts int64) agent.AgentMessage {
	return agent.AgentMessage{System: &ai.SystemMessage{Content: ai.SystemText(text), Timestamp: ts}}
}

func sessPropUserMsg(text string, ts int64) agent.AgentMessage {
	return agent.AgentMessage{User: &agent.UserMessage{Role: agent.RoleUser, Content: ai.UserText(text), Timestamp: ts}}
}

func sessPropAssistantTextMsg(text, provider, modelID string, ts int64) agent.AgentMessage {
	return agent.AgentMessage{
		Assistant: &agent.AssistantMessage{
			Role:       agent.RoleAssistant,
			Content:    []ai.AssistantContentBlock{ai.TextContent{Text: text}},
			API:        "anthropic-messages",
			Provider:   provider,
			ModelID:    modelID,
			StopReason: ai.StopReasonStop,
			Timestamp:  ts,
		},
	}
}

func sessPropAssistantToolCallMsg(callID, toolName, path, provider, modelID string, ts int64) agent.AgentMessage {
	return agent.AgentMessage{
		Assistant: &agent.AssistantMessage{
			Role: agent.RoleAssistant,
			Content: []ai.AssistantContentBlock{
				ai.ToolCall{ID: callID, Name: toolName, Arguments: map[string]any{"path": path}},
			},
			API:        "anthropic-messages",
			Provider:   provider,
			ModelID:    modelID,
			StopReason: ai.StopReasonToolUse,
			Timestamp:  ts,
		},
	}
}

func sessPropToolResultMsg(callID, toolName, text string, ts int64) agent.AgentMessage {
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

func sessPropRawEntries(entries []SessionEntry) []json.RawMessage {
	out := make([]json.RawMessage, len(entries))
	for i, e := range entries {
		out[i] = e.Raw()
	}
	return out
}

func sessPropMsgKey(m agent.AgentMessage) string {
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
		default:
			raw, _ := json.Marshal(m.Custom)
			return role + ":" + string(raw)
		}
	default:
		return "unknown"
	}
}

func sessPropMsgKeys(msgs []agent.AgentMessage) []string {
	out := make([]string, len(msgs))
	for i, m := range msgs {
		out[i] = sessPropMsgKey(m)
	}
	return out
}

func sessPropEntryIDs(entries []SessionEntry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Base().ID
	}
	return out
}

func sessPropEqualModel(a, b *SessionContextModel) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func sessPropCheckNoDuplicates(t *testing.T, label string, items []string) {
	t.Helper()
	seen := make(map[string]int, len(items))
	for i, item := range items {
		if prev, dup := seen[item]; dup {
			t.Fatalf("%s: duplicate item %q at indices %d and %d", label, item, prev, i)
		}
		seen[item] = i
	}
}

func sessPropCheckToolBoundaries(t *testing.T, label string, msgs []agent.AgentMessage) {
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
				t.Fatalf("%s: orphaned toolResult at index %d (toolCallId=%q)", label, i, m.ToolResult.ToolCallID)
			}
		}
	}
}

// ─── Batched Pinned Pi Oracle Types ──────────────────────────────────────────

type sessPropOracleTreeReq struct {
	Entries []json.RawMessage `json:"entries"`
	Leaves  []*string         `json:"leaves"`
}

type sessPropOracleLeafResp struct {
	EntryIDs      []string             `json:"entryIds"`
	Messages      []agent.AgentMessage `json:"messages"`
	ThinkingLevel string               `json:"thinkingLevel"`
	Model         *SessionContextModel `json:"model"`
	HasCompaction bool                 `json:"hasCompaction"`
}

// TestPropertySessionCompaction verifies branch selection, compaction replay,
// retained item order, unsummarized tail retention, repeated/superseded
// compactions, branch forks, persisted reload, Clone, and CreateBranchedSession
// against the pinned Pi oracle in a single batched Node invocation for the
// package, combined with direct duplicate, summary, and tool-boundary laws.
func TestPropertySessionCompaction(t *testing.T) {
	t.Parallel()

	type leafSnapshot struct {
		label             string
		sessEntries       []string
		freeEntries       []string
		tailIDs           []string
		ctxNil            []agent.AgentMessage
		ctxExplicit       []agent.AgentMessage
		sessCtx           SessionContext
		freeCtx           SessionContext
		projMsgs          []agent.AgentMessage
		projViewMsgs      []agent.AgentMessage
		pathProjMsgs      []agent.AgentMessage
		ctxBranchProjMsgs []agent.AgentMessage
		unknownMsgs       []agent.AgentMessage
		isUnknownFallback bool
		isNilLeaf         bool
	}
	type branchCase struct {
		treeIdx int
		leaves  []leafSnapshot
	}
	type cloneSnapshot struct {
		forkLeaf      string
		entries       []string
		msgs          []agent.AgentMessage
		afterAppend   []agent.AgentMessage
		postForkKey   string
		oracleLeafIdx int
	}
	type reloadCase struct {
		seed          uint64
		treeIdx       int
		reloadedEntry []string
		reloadedMsgs  []agent.AgentMessage
		reloadedCtx   []agent.AgentMessage
		clones        []cloneSnapshot
		branchedMsgs  []agent.AgentMessage
		branchedIdx   int
	}

	var (
		oracleReqs  []sessPropOracleTreeReq
		branchCases []branchCase
		reloadCases []reloadCase

		ordinaryCuts      int
		emptyCuts         int
		missingCuts       int
		laterCompactions  int
		supersededInRange int
		forkBranches      int
	)

	// ── 1. Collect BranchSelectionAndReplay cases ─────────────────────────────
	const cases = 60
	for caseIdx := range cases {
		seed := uint64(0x5E55C049 + caseIdx)
		rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
		sess := NewSession(fmt.Sprintf("sess-prop-%d", caseIdx), "/work")
		ts := int64(50000 + caseIdx*10000)
		seq := 0
		nextTS := func() int64 { ts += 10; return ts }
		nextSeq := func() int { seq++; return seq }

		var allIDs, siblingOnlyIDs []string
		recordLeaf := func(id string) { allIDs = append(allIDs, id) }

		if caseIdx%3 == 0 {
			id, err := sess.AppendMessage(sessPropSystemMsg(fmt.Sprintf("sys-%d", caseIdx), nextTS()))
			if err != nil {
				t.Fatalf("seed=%d append system: %v", seed, err)
			}
			recordLeaf(id)
		}

		appendCompleteTurn := func(tag string) {
			n := nextSeq()
			uid, err := sess.AppendMessage(sessPropUserMsg(fmt.Sprintf("%s-u%d", tag, n), nextTS()))
			if err != nil {
				t.Fatalf("seed=%d append user: %v", seed, err)
			}
			recordLeaf(uid)

			if rng.IntN(3) == 0 {
				levels := []string{"off", "low", "medium", "high"}
				tid, err := sess.AppendThinkingLevelChange(levels[rng.IntN(len(levels))])
				if err != nil {
					t.Fatalf("seed=%d append thinking: %v", seed, err)
				}
				recordLeaf(tid)
			}

			if rng.IntN(2) == 0 {
				callID := fmt.Sprintf("%s-call-%d", tag, n)
				tcID, err := sess.AppendMessage(sessPropAssistantToolCallMsg(callID, "read", fmt.Sprintf("f%d.go", n), "anthropic", "claude-sonnet-4-20250514", nextTS()))
				if err != nil {
					t.Fatalf("seed=%d append tool call: %v", seed, err)
				}
				recordLeaf(tcID)
				trID, err := sess.AppendMessage(sessPropToolResultMsg(callID, "read", fmt.Sprintf("%s-res-%d", tag, n), nextTS()))
				if err != nil {
					t.Fatalf("seed=%d append tool result: %v", seed, err)
				}
				recordLeaf(trID)
			}

			models := []string{"claude-sonnet-4-20250514", "claude-opus-4-20250514"}
			aid, err := sess.AppendMessage(sessPropAssistantTextMsg(fmt.Sprintf("%s-a%d", tag, n), "anthropic", models[rng.IntN(len(models))], nextTS()))
			if err != nil {
				t.Fatalf("seed=%d append assistant: %v", seed, err)
			}
			recordLeaf(aid)
		}

		for range 3 + rng.IntN(3) {
			appendCompleteTurn("s")
		}

		validCutIDsOnBranch := func() []string {
			var ids []string
			for _, e := range sess.GetBranch() {
				if e.Base().Type == "compaction" {
					continue
				}
				if m, ok := AsMessage(e); ok && m.Message.Role() == agent.RoleToolResult {
					continue
				}
				ids = append(ids, e.Base().ID)
			}
			return ids
		}

		if len(allIDs) >= 2 {
			forkBase := allIDs[rng.IntN(len(allIDs)-1)]
			origLeaf := sess.GetLeafID()
			if err := sess.Branch(forkBase); err != nil {
				t.Fatalf("seed=%d initial Branch: %v", seed, err)
			}
			n := nextSeq()
			sibID, err := sess.AppendMessage(sessPropUserMsg(fmt.Sprintf("sib-u%d", n), nextTS()))
			if err != nil {
				t.Fatalf("seed=%d append sibling: %v", seed, err)
			}
			siblingOnlyIDs = append(siblingOnlyIDs, sibID)
			recordLeaf(sibID)
			appendCompleteTurn("sib")
			forkBranches++
			if origLeaf != nil {
				if err := sess.Branch(*origLeaf); err != nil {
					t.Fatalf("seed=%d restore leaf: %v", seed, err)
				}
			}
		}

		var firstCutID string
		switch caseIdx % 4 {
		case 0, 1:
			cuts := validCutIDsOnBranch()
			firstCutID = cuts[rng.IntN(len(cuts))]
			ordinaryCuts++
		case 2:
			firstCutID = ""
			emptyCuts++
		case 3:
			if len(siblingOnlyIDs) > 0 && caseIdx%8 == 3 {
				firstCutID = siblingOnlyIDs[0]
			} else {
				firstCutID = fmt.Sprintf("missing-cut-%d", caseIdx)
			}
			missingCuts++
		}
		comp1ID, err := sess.AppendCompaction(fmt.Sprintf("comp1-seed-%d", seed), firstCutID, 1200, nil, false, nil)
		if err != nil {
			t.Fatalf("seed=%d AppendCompaction1: %v", seed, err)
		}
		recordLeaf(comp1ID)

		for range 1 + rng.IntN(3) {
			appendCompleteTurn("tail1")
		}

		if caseIdx%5 == 0 {
			for _, e := range sess.GetBranch() {
				if m, ok := AsMessage(e); ok && m.Message.Role() == agent.RoleUser && strings.HasPrefix(sessPropMsgKey(m.Message), "user:tail1-") {
					var repl *ContextEditReplacement
					if caseIdx%10 == 0 {
						repl = &ContextEditReplacement{Content: []byte(fmt.Sprintf(`"tail1-edited-%d"`, caseIdx))}
					}
					eid, err := sess.AppendContextEdit(e.Base().ID, repl)
					if err != nil {
						t.Fatalf("seed=%d AppendContextEdit: %v", seed, err)
					}
					recordLeaf(eid)
					break
				}
			}
		}

		// 2nd compaction: half place firstKeptEntryId before comp1ID (superseded
		// compaction retained in raw BuildContextEntries yet suppressed in projection).
		branchNow := sess.GetBranch()
		comp1Pos := slices.IndexFunc(branchNow, func(e SessionEntry) bool { return e.Base().ID == comp1ID })
		var secondCutID string
		if caseIdx%2 == 0 && comp1Pos > 0 {
			for i := range comp1Pos {
				if m, ok := AsMessage(branchNow[i]); !ok || m.Message.Role() != agent.RoleToolResult {
					secondCutID = branchNow[i].Base().ID
					break
				}
			}
			if secondCutID != "" {
				supersededInRange++
			}
		} else if comp1Pos >= 0 && comp1Pos+1 < len(branchNow) {
			for i := comp1Pos + 1; i < len(branchNow); i++ {
				if m, ok := AsMessage(branchNow[i]); !ok || m.Message.Role() != agent.RoleToolResult {
					secondCutID = branchNow[i].Base().ID
					break
				}
			}
		}
		comp2ID, err := sess.AppendCompaction(fmt.Sprintf("comp2-seed-%d", seed), secondCutID, 2400, nil, false, nil)
		if err != nil {
			t.Fatalf("seed=%d AppendCompaction2: %v", seed, err)
		}
		recordLeaf(comp2ID)
		laterCompactions++

		appendCompleteTurn("tail2")

		if caseIdx%3 == 0 {
			bsID, err := sess.BranchWithSummary(&comp1ID, fmt.Sprintf("bsum-%d", caseIdx), nil, false, nil)
			if err != nil {
				t.Fatalf("seed=%d BranchWithSummary: %v", seed, err)
			}
			recordLeaf(bsID)
			appendCompleteTurn("bsfork")
			forkBranches++
		}

		allEntries := sess.GetEntries()
		treeReq := sessPropOracleTreeReq{Entries: sessPropRawEntries(allEntries)}
		var snaps []leafSnapshot

		for _, leafID := range allIDs {
			leaf := leafID
			if err := sess.SetLeafID(&leaf); err != nil {
				t.Fatalf("seed=%d SetLeafID(%q): %v", seed, leaf, err)
			}
			path := sess.GetBranch()
			var tailIDs []string
			lastComp := -1
			for i, e := range path {
				if e.Base().Type == "compaction" {
					lastComp = i
				}
			}
			if lastComp >= 0 {
				tailIDs = sessPropEntryIDs(path[lastComp+1:])
			}
			treeReq.Leaves = append(treeReq.Leaves, &leaf)
			snaps = append(snaps, leafSnapshot{
				label:             fmt.Sprintf("seed=%d leaf=%q", seed, leaf),
				sessEntries:       sessPropEntryIDs(sess.BuildContextEntries()),
				freeEntries:       sessPropEntryIDs(BuildContextEntries(allEntries, &leaf, nil)),
				tailIDs:           tailIDs,
				ctxNil:            sess.BuildContext(nil),
				ctxExplicit:       sess.BuildContext(&leaf),
				sessCtx:           sess.BuildSessionContext(),
				freeCtx:           BuildSessionContext(allEntries, &leaf, nil),
				projMsgs:          sess.BuildSessionProjection().Messages,
				projViewMsgs:      sess.BuildSessionProjectionView().Messages,
				pathProjMsgs:      ProjectSessionPath(path).Messages,
				ctxBranchProjMsgs: ProjectSessionPath(sess.GetContextBranch()).Messages,
			})
		}

		// Explicit nil leaf and unknown leaf fallback.
		if err := sess.SetLeafID(nil); err != nil {
			t.Fatalf("seed=%d SetLeafID(nil): %v", seed, err)
		}
		treeReq.Leaves = append(treeReq.Leaves, nil)
		snaps = append(snaps, leafSnapshot{
			label:       fmt.Sprintf("seed=%d nil-leaf", seed),
			isNilLeaf:   true,
			sessEntries: sessPropEntryIDs(sess.BuildContextEntries()),
			ctxNil:      sess.BuildContext(nil),
			freeCtx:     BuildSessionContext(allEntries, nil, nil),
		})

		unknown := "does-not-exist"
		treeReq.Leaves = append(treeReq.Leaves, &unknown)
		snaps = append(snaps, leafSnapshot{
			label:             fmt.Sprintf("seed=%d unknown-leaf", seed),
			isUnknownFallback: true,
			unknownMsgs:       BuildSessionContext(allEntries, &unknown, nil).Messages,
		})

		branchCases = append(branchCases, branchCase{treeIdx: len(oracleReqs), leaves: snaps})
		oracleReqs = append(oracleReqs, treeReq)
	}

	// ── 2. Collect ForkAndReloadParity cases ──────────────────────────────────
	sm := tempSessionMgr(t)
	for caseIdx := range 16 {
		seed := uint64(0xF04C70AD + caseIdx)
		rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
		sess, err := sm.Create("", "")
		if err != nil {
			t.Fatalf("seed=%d Create: %v", seed, err)
		}
		ts := int64(90000 + caseIdx*1000)
		nextTS := func() int64 { ts += 10; return ts }

		var turnUserIDs []string
		for turn := range 3 {
			uid, err := sess.AppendMessage(sessPropUserMsg(fmt.Sprintf("p%d-u%d", caseIdx, turn), nextTS()))
			if err != nil {
				t.Fatalf("seed=%d append user: %v", seed, err)
			}
			turnUserIDs = append(turnUserIDs, uid)
			callID := fmt.Sprintf("p%d-c%d", caseIdx, turn)
			if _, err := sess.AppendMessage(sessPropAssistantToolCallMsg(callID, "read", fmt.Sprintf("f%d.go", turn), "anthropic", "claude-sonnet-4-20250514", nextTS())); err != nil {
				t.Fatalf("seed=%d append tool call: %v", seed, err)
			}
			if _, err := sess.AppendMessage(sessPropToolResultMsg(callID, "read", fmt.Sprintf("p%d-r%d", caseIdx, turn), nextTS())); err != nil {
				t.Fatalf("seed=%d append tool result: %v", seed, err)
			}
			if _, err := sess.AppendMessage(sessPropAssistantTextMsg(fmt.Sprintf("p%d-a%d", caseIdx, turn), "anthropic", "claude-sonnet-4-20250514", nextTS())); err != nil {
				t.Fatalf("seed=%d append assistant: %v", seed, err)
			}
		}

		var cutID string
		switch caseIdx % 3 {
		case 0:
			cutID = turnUserIDs[1]
		case 1:
			cutID = ""
		case 2:
			cutID = fmt.Sprintf("missing-%d", caseIdx)
		}
		compID, err := sess.AppendCompaction(fmt.Sprintf("persisted-comp1-%d", caseIdx), cutID, 900, nil, false, nil)
		if err != nil {
			t.Fatalf("seed=%d AppendCompaction1: %v", seed, err)
		}

		tailUID, err := sess.AppendMessage(sessPropUserMsg(fmt.Sprintf("p%d-tail-u", caseIdx), nextTS()))
		if err != nil {
			t.Fatalf("seed=%d append tail user: %v", seed, err)
		}
		tailAID, err := sess.AppendMessage(sessPropAssistantTextMsg(fmt.Sprintf("p%d-tail-a", caseIdx), "anthropic", "claude-sonnet-4-20250514", nextTS()))
		if err != nil {
			t.Fatalf("seed=%d append tail assistant: %v", seed, err)
		}

		if caseIdx%2 == 0 {
			cut2 := tailUID
			if rng.IntN(2) == 0 {
				cut2 = turnUserIDs[0]
			}
			if _, err := sess.AppendCompaction(fmt.Sprintf("persisted-comp2-%d", caseIdx), cut2, 1800, nil, false, nil); err != nil {
				t.Fatalf("seed=%d AppendCompaction2: %v", seed, err)
			}
			if _, err := sess.AppendMessage(sessPropUserMsg(fmt.Sprintf("p%d-tail2-u", caseIdx), nextTS())); err != nil {
				t.Fatalf("seed=%d append tail2 user: %v", seed, err)
			}
		}

		reloaded, err := sm.Open(sess.Path())
		if err != nil {
			t.Fatalf("seed=%d Open: %v", seed, err)
		}
		reloadedEntry := sessPropEntryIDs(reloaded.BuildContextEntries())
		reloadedMsgs := reloaded.BuildSessionContext().Messages
		reloadedCtx := reloaded.BuildContext(nil)

		leaf := sess.GetLeafID()
		treeReq := sessPropOracleTreeReq{
			Entries: sessPropRawEntries(sess.GetEntries()),
			Leaves:  []*string{leaf},
		}

		var clones []cloneSnapshot
		for _, forkLeaf := range []string{turnUserIDs[0], compID, tailAID} {
			fl := forkLeaf
			cloned, err := sm.Clone(sess, forkLeaf)
			if err != nil {
				t.Fatalf("seed=%d Clone(%q): %v", seed, forkLeaf, err)
			}
			entries := sessPropEntryIDs(cloned.BuildContextEntries())
			msgs := cloned.BuildSessionContext().Messages
			postForkText := fmt.Sprintf("p%d-postfork-%s", caseIdx, forkLeaf)
			if _, err := cloned.AppendMessage(sessPropUserMsg(postForkText, nextTS())); err != nil {
				t.Fatalf("seed=%d cloned AppendMessage: %v", seed, err)
			}
			clones = append(clones, cloneSnapshot{
				forkLeaf:      forkLeaf,
				entries:       entries,
				msgs:          msgs,
				afterAppend:   cloned.BuildContext(nil),
				postForkKey:   "user:" + postForkText,
				oracleLeafIdx: len(treeReq.Leaves),
			})
			treeReq.Leaves = append(treeReq.Leaves, &fl)
		}

		branchLeaf := tailAID
		branchedIdx := len(treeReq.Leaves)
		treeReq.Leaves = append(treeReq.Leaves, &branchLeaf)
		if _, err := reloaded.CreateBranchedSession(branchLeaf); err != nil {
			t.Fatalf("seed=%d CreateBranchedSession(%q): %v", seed, branchLeaf, err)
		}

		reloadCases = append(reloadCases, reloadCase{
			seed:          seed,
			treeIdx:       len(oracleReqs),
			reloadedEntry: reloadedEntry,
			reloadedMsgs:  reloadedMsgs,
			reloadedCtx:   reloadedCtx,
			clones:        clones,
			branchedMsgs:  reloaded.BuildSessionContext().Messages,
			branchedIdx:   branchedIdx,
		})

		oracleReqs = append(oracleReqs, treeReq)
	}

	// ── 3. Single batched pinned Pi oracle invocation for the package ─────────
	var want [][]sessPropOracleLeafResp
	pioracle.Run(t, `
const s = await load("pi-coding-agent/core/session-manager.js");
emit(input.map(({ entries, leaves }) => leaves.map((leafId) => {
	const ctxEntries = s.buildContextEntries(entries, leafId);
	const ctx = s.buildSessionContext(entries, leafId);
	return {
		entryIds: ctxEntries.map((e) => e.id),
		messages: ctx.messages,
		thinkingLevel: ctx.thinkingLevel,
		model: ctx.model,
		hasCompaction: ctxEntries.length > 0 && ctxEntries[0].type === "compaction",
	};
})));`, oracleReqs, &want)

	// ── 4. Assert against pinned Pi oracle & direct laws ──────────────────────
	t.Run("BranchSelectionAndReplay", func(t *testing.T) {
		for _, bc := range branchCases {
			treeWant := want[bc.treeIdx]
			for i, snap := range bc.leaves {
				w := treeWant[i]
				wantKeys := sessPropMsgKeys(w.Messages)

				if snap.isNilLeaf {
					if len(w.EntryIDs) != 0 || len(w.Messages) != 0 {
						t.Fatalf("%s: Pi expected empty for nil leaf, got %d entries / %d msgs", snap.label, len(w.EntryIDs), len(w.Messages))
					}
					if len(snap.ctxNil) != 0 || len(snap.sessEntries) != 0 || len(snap.freeCtx.Messages) != 0 {
						t.Fatalf("%s: expected empty context for nil leaf", snap.label)
					}
					continue
				}
				if snap.isUnknownFallback {
					if !slices.Equal(sessPropMsgKeys(snap.unknownMsgs), wantKeys) {
						t.Fatalf("%s: unknown leaf fallback mismatch", snap.label)
					}
					continue
				}

				if !slices.Equal(snap.sessEntries, w.EntryIDs) {
					t.Fatalf("%s: Session.BuildContextEntries mismatch:\ngot: %v\npi:  %v", snap.label, snap.sessEntries, w.EntryIDs)
				}
				if !slices.Equal(snap.freeEntries, w.EntryIDs) {
					t.Fatalf("%s: BuildContextEntries mismatch:\ngot: %v\npi:  %v", snap.label, snap.freeEntries, w.EntryIDs)
				}
				sessPropCheckNoDuplicates(t, snap.label+" entries", snap.sessEntries)

				if len(snap.tailIDs) > 0 {
					gotTail := snap.sessEntries[len(snap.sessEntries)-len(snap.tailIDs):]
					if !slices.Equal(gotTail, snap.tailIDs) {
						t.Fatalf("%s: unsummarized tail lost or reordered:\ngot:  %v\nwant: %v", snap.label, gotTail, snap.tailIDs)
					}
				}

				for _, check := range []struct {
					name string
					msgs []agent.AgentMessage
				}{
					{"Session.BuildContext(nil)", snap.ctxNil},
					{"Session.BuildContext(&leaf)", snap.ctxExplicit},
					{"Session.BuildSessionContext", snap.sessCtx.Messages},
					{"BuildSessionContext", snap.freeCtx.Messages},
					{"Session.BuildSessionProjection", snap.projMsgs},
					{"Session.BuildSessionProjectionView", snap.projViewMsgs},
					{"ProjectSessionPath(GetBranch)", snap.pathProjMsgs},
					{"ProjectSessionPath(GetContextBranch)", snap.ctxBranchProjMsgs},
				} {
					if gotKeys := sessPropMsgKeys(check.msgs); !slices.Equal(gotKeys, wantKeys) {
						t.Fatalf("%s %s mismatch:\ngot: %v\npi:  %v", snap.label, check.name, gotKeys, wantKeys)
					}
				}

				sessPropCheckNoDuplicates(t, snap.label+" messages", sessPropMsgKeys(snap.ctxNil))
				sessPropCheckToolBoundaries(t, snap.label+" messages", snap.ctxNil)
				compSummaries := 0
				for idx, m := range snap.ctxNil {
					if m.Role() == agent.RoleCompactionSummary {
						compSummaries++
						if idx > 1 {
							t.Fatalf("%s: compactionSummary at index %d (must be 0 or 1 after system)", snap.label, idx)
						}
					}
				}
				if w.HasCompaction && compSummaries != 1 {
					t.Fatalf("%s: expected 1 compactionSummary, got %d", snap.label, compSummaries)
				}
				if !w.HasCompaction && compSummaries != 0 {
					t.Fatalf("%s: expected 0 compactionSummary, got %d", snap.label, compSummaries)
				}

				if snap.sessCtx.ThinkingLevel != w.ThinkingLevel || snap.freeCtx.ThinkingLevel != w.ThinkingLevel {
					t.Fatalf("%s: ThinkingLevel got=(%q,%q) Pi=%q", snap.label, snap.sessCtx.ThinkingLevel, snap.freeCtx.ThinkingLevel, w.ThinkingLevel)
				}
				if !sessPropEqualModel(snap.sessCtx.Model, w.Model) || !sessPropEqualModel(snap.freeCtx.Model, w.Model) {
					t.Fatalf("%s: Model got=(%+v,%+v) Pi=%+v", snap.label, snap.sessCtx.Model, snap.freeCtx.Model, w.Model)
				}
			}
		}

		if ordinaryCuts == 0 || emptyCuts == 0 || missingCuts == 0 || laterCompactions == 0 || supersededInRange == 0 || forkBranches == 0 {
			t.Fatalf("incomplete property coverage: ordinary=%d empty=%d missing=%d later=%d superseded=%d forks=%d",
				ordinaryCuts, emptyCuts, missingCuts, laterCompactions, supersededInRange, forkBranches)
		}
	})

	t.Run("ForkAndReloadParity", func(t *testing.T) {
		for _, rc := range reloadCases {
			treeWant := want[rc.treeIdx]
			wReload := treeWant[0]
			if !slices.Equal(rc.reloadedEntry, wReload.EntryIDs) {
				t.Fatalf("seed=%d reloaded BuildContextEntries mismatch", rc.seed)
			}
			if !slices.Equal(sessPropMsgKeys(rc.reloadedMsgs), sessPropMsgKeys(wReload.Messages)) {
				t.Fatalf("seed=%d reloaded BuildSessionContext mismatch", rc.seed)
			}
			sessPropCheckToolBoundaries(t, fmt.Sprintf("seed=%d reloaded", rc.seed), rc.reloadedCtx)

			for _, cl := range rc.clones {
				wFork := treeWant[cl.oracleLeafIdx]
				wantForkKeys := sessPropMsgKeys(wFork.Messages)
				if !slices.Equal(cl.entries, wFork.EntryIDs) {
					t.Fatalf("seed=%d Clone(%q) BuildContextEntries mismatch", rc.seed, cl.forkLeaf)
				}
				if !slices.Equal(sessPropMsgKeys(cl.msgs), wantForkKeys) {
					t.Fatalf("seed=%d Clone(%q) BuildSessionContext mismatch", rc.seed, cl.forkLeaf)
				}
				wantAfterAppend := append(slices.Clone(wantForkKeys), cl.postForkKey)
				if !slices.Equal(sessPropMsgKeys(cl.afterAppend), wantAfterAppend) {
					t.Fatalf("seed=%d Clone(%q) post-append tail lost", rc.seed, cl.forkLeaf)
				}
			}

			wBranched := treeWant[rc.branchedIdx]
			if !slices.Equal(sessPropMsgKeys(rc.branchedMsgs), sessPropMsgKeys(wBranched.Messages)) {
				t.Fatalf("seed=%d CreateBranchedSession BuildSessionContext mismatch", rc.seed)
			}
		}
	})
}
