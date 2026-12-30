// SPDX-FileCopyrightText: Copyright (c) 2025 Mario Zechner
// SPDX-License-Identifier: MIT

package codingagent

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/agent"
	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/internal/jsstring"
	"github.com/Pi-in-Go/PiG/tui"
)

// Ports packages/coding-agent/src/modes/interactive/interactive-mode.ts (addCompactionCostNotice and compaction_end rendering).
func (m *InteractiveMode) addCompactionCostNotice(kind string, usage *ai.Usage) {
	if usage == nil || !m.notices().CompactionCosts {
		return
	}
	label := "Compaction"
	if kind == "branch_summary" {
		label = "Branch summary"
	}
	cost := ""
	if usage.Cost.Total >= .01 {
		cost = " (~$" + jsstring.ToFixed(usage.Cost.Total, 2) + ")"
	}
	tokens := usage.Input + usage.Output + usage.CacheRead + usage.CacheWrite
	m.chatContainer.Add(tui.NewSpacer(1))
	m.chatContainer.Add(themedNotice("warning", fmt.Sprintf("%s: %s tokens billed%s", label, formatTokens(tokens), cost), 1))
}

func (m *InteractiveMode) addCompactionSummary(summary string, tokensBefore int, usage *ai.Usage, meta messageMeta) {
	component := tui.NewCompactionSummaryMessageComponentWithSurface(tui.CompactionSummaryMessage{Summary: summary, TokensBefore: tokensBefore}, m.markdownThemeWithSettings(), m.outputPad, m.surfaceMarkdownTransform(extension.MarkdownMessageSummary, meta))
	m.markdownBlocks = append(m.markdownBlocks, component)
	if m.toolsExpanded {
		component.SetExpanded(true)
	}
	m.compactionOrder = append(m.compactionOrder, component)
	m.chatContainer.Add(tui.NewSpacer(1))
	m.chatContainer.Add(component)
	m.addCompactionCostNotice("compaction", usage)
}

// renderKeptEntriesBelowNotice renders the entries a live compaction kept, under a notice
// that earlier messages are gone. The caller draws the summary below them, so without the
// notice the top of the chat would not say history is missing.
func (m *InteractiveMode) renderKeptEntriesBelowNotice(entries []SessionEntry, tokensBefore int) {
	spacer := tui.NewSpacer(1)
	notice := NewCompactedHistoryNoticeComponent(tokensBefore, m.outputPad)
	m.chatContainer.Add(spacer)
	m.chatContainer.Add(notice)
	m.renderSessionEntryList(entries, false)
	// Kept entries can render nothing (none kept, or only context edits): the summary then
	// comes right after, and the notice would only repeat it.
	children := m.chatContainer.Children()
	if len(children) > 0 && children[len(children)-1] == notice {
		m.chatContainer.Remove(spacer)
		m.chatContainer.Remove(notice)
	}
}

func (m *InteractiveMode) renderCompactionResult(event agent.CompactionEndEvent, entries []SessionEntry) {
	m.disposeArminComponents()
	m.chatContainer.Clear()
	m.transcriptEmptied()
	if len(entries) > 0 {
		entries = entries[1:]
	}
	m.renderKeptEntriesBelowNotice(entries, event.TokensBefore)
	m.addCompactionSummary(event.Summary, event.TokensBefore, event.Usage, messageMeta{})
}
