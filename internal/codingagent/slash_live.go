package codingagent

import (
	"fmt"
	"math"

	"github.com/MichaelKinsy/PiG/ai"
	"github.com/MichaelKinsy/PiG/coding/extension"
)

// Default icons for non-builtin slash commands in modern autocomplete style.
const (
	modernExtensionIcon = "🧩"
	modernPromptIcon    = "✎"
	modernSkillIcon     = "✦"
)

// SlashLiveState supplies read-only live session state for built-in slash
// command descriptions in modern autocomplete style.
type SlashLiveState struct {
	Model          *ai.Model
	ThinkingLevel  string
	ContextUsage   *extension.ContextUsage
	AutoCompact    bool
	SessionName    string
	ScopedModelCnt int
}

func (m *InteractiveMode) slashLiveState() SlashLiveState {
	model := m.sessionModel()
	thinking := m.thinkingLevel
	if thinking == "" {
		thinking = m.sessionThinkingLevel()
	}
	autoCompact := m.opts.Settings.Compaction == nil ||
		m.opts.Settings.Compaction.Enabled == nil ||
		*m.opts.Settings.Compaction.Enabled
	if m.opts.SettingsManager != nil {
		autoCompact = m.opts.SettingsManager.GetCompactionEnabled()
	}
	return SlashLiveState{
		Model:          model,
		ThinkingLevel:  thinking,
		ContextUsage:   m.extensionContextUsage(),
		AutoCompact:    autoCompact,
		SessionName:    m.extensionSessionName(),
		ScopedModelCnt: len(m.scopedModelIDs),
	}
}

func effectiveSlashContextUsage(u *extension.ContextUsage) *extension.ContextUsage {
	if u == nil {
		return nil
	}
	if (u.Tokens == nil || *u.Tokens <= 0) && u.BaselineTokens != nil && *u.BaselineTokens > 0 {
		bt := *u.BaselineTokens
		cp := *u
		cp.Tokens = &bt
		if cp.ContextWindow > 0 {
			pct := float64(bt) * 100.0 / float64(cp.ContextWindow)
			cp.Percent = &pct
		} else {
			cp.Percent = nil
		}
		return &cp
	}
	return u
}

func liveModelDescription(st SlashLiveState) string {
	if st.Model != nil && st.Model.ProviderMeta.ProviderID != "" && st.Model.ID != "" {
		return fmt.Sprintf("Model: %s/%s", st.Model.ProviderMeta.ProviderID, st.Model.ID)
	}
	if st.Model != nil && st.Model.ID != "" {
		return "Model: " + st.Model.ID
	}
	return "Model: none selected"
}

func liveThinkingDescription(st SlashLiveState) string {
	if st.ThinkingLevel == "" {
		return "Thinking: off"
	}
	return "Thinking: " + st.ThinkingLevel
}

func liveScopedModelsDescription(st SlashLiveState) string {
	if st.ScopedModelCnt <= 0 {
		return ""
	}
	if st.ScopedModelCnt == 1 {
		return "Scoped models: 1 enabled"
	}
	return fmt.Sprintf("Scoped models: %d enabled", st.ScopedModelCnt)
}

func liveNameDescription(st SlashLiveState) string {
	if st.SessionName == "" {
		return ""
	}
	return "Name: " + st.SessionName
}

func liveSessionDescription(st SlashLiveState) string {
	u := effectiveSlashContextUsage(st.ContextUsage)
	if u != nil && u.ContextWindow > 0 && u.Tokens != nil {
		pct := 0
		if u.Percent != nil {
			pct = int(math.Round(*u.Percent))
		} else {
			pct = int(math.Round(float64(*u.Tokens) * 100.0 / float64(u.ContextWindow)))
		}
		return fmt.Sprintf("Context: %d%% (%s/%s)", pct, formatNumber(*u.Tokens), formatNumber(u.ContextWindow))
	}
	if st.SessionName != "" {
		return "Session: " + st.SessionName
	}
	return ""
}

func liveCompactDescription(st SlashLiveState) string {
	auto := "auto off"
	if st.AutoCompact {
		auto = "auto on"
	}
	u := effectiveSlashContextUsage(st.ContextUsage)
	if u != nil && u.Percent != nil {
		return fmt.Sprintf("Compact: context %d%% used (%s)", int(math.Round(*u.Percent)), auto)
	}
	if u != nil && u.ContextWindow > 0 && u.Tokens != nil {
		pct := float64(*u.Tokens) * 100.0 / float64(u.ContextWindow)
		return fmt.Sprintf("Compact: context %d%% used (%s)", int(math.Round(pct)), auto)
	}
	return fmt.Sprintf("Compact: %s", auto)
}
