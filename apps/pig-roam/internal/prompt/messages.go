package prompt

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Message catalog keys ported from apps/p4/plugins/prompt/messages.ts.
const (
	MsgPlugin              = "plugin"
	MsgKindTitle           = "kindTitle"
	MsgAgentsFilesHidden   = "agentsFilesHidden"
	MsgTickRead            = "tickRead"
	MsgTickEdit            = "tickEdit"
	MsgText                = "text"
	MsgEmpty               = "empty"
	MsgSaving              = "saving"
	MsgSaved               = "saved"
	MsgAgentsFilesTitle    = "agentsFilesTitle"
	MsgAgentsFilesNote     = "agentsFilesNote"
	MsgAgentsFilesReading  = "agentsFilesReading"
	MsgAgentsFilesNone     = "agentsFilesNone"
	MsgAgentsFilesFailed   = "agentsFilesFailed"
	MsgAgentsFilesOther    = "agentsFilesOther"
	MsgAgentsFilesDenied   = "agentsFilesDenied"
	MsgAgentsFilesNowhere  = "agentsFilesNowhere"
	MsgAgentsFilesSession  = "agentsFilesSession"
	MsgAgentsFilesNew      = "agentsFilesNew"
	MsgServerGlobal        = "serverGlobal"
	MsgMachineGlobal       = "machineGlobal"
	MsgWorkingFolder       = "workingFolder"
	MsgInstructionsSection = "instructionsSection"
	MsgInstructionsLine    = "instructionsLine"
	MsgAgentsFilesSection  = "agentsFilesSection"
	MsgAgentsFilesLine     = "agentsFilesLine"
	MsgSkillsTitle         = "skillsTitle"
	MsgSkillsHidden        = "skillsHidden"
	MsgSkillsNote          = "skillsNote"
	MsgUser                = "user"
	MsgProject             = "project"
	MsgSkillsReading       = "skillsReading"
	MsgSkillsNone          = "skillsNone"
	MsgSkillsFailed        = "skillsFailed"
	MsgSkillsOther         = "skillsOther"
	MsgSkillsDenied        = "skillsDenied"
	MsgSkillsNowhere       = "skillsNowhere"
	MsgSkillsSession       = "skillsSession"
	MsgSkillsNew           = "skillsNew"
	MsgSkillsSkipped       = "skillsSkipped"
	MsgNoDescription       = "noDescription"
	MsgNameTaken           = "nameTaken"
	MsgSkillMention        = "skillMention"
	MsgTemplatesTitle      = "templatesTitle"
	MsgTemplatesHidden     = "templatesHidden"
	MsgTemplatesNote       = "templatesNote"
	MsgTemplatesUser       = "templatesUser"
	MsgTemplatesProject    = "templatesProject"
	MsgTemplatesReading    = "templatesReading"
	MsgTemplatesNone       = "templatesNone"
	MsgTemplatesFailed     = "templatesFailed"
	MsgTemplatesOther      = "templatesOther"
	MsgTemplatesDenied     = "templatesDenied"
	MsgTemplatesNowhere    = "templatesNowhere"
	MsgTemplatesSession    = "templatesSession"
	MsgTemplatesNew        = "templatesNew"
	MsgTemplatesSkipped    = "templatesSkipped"
	MsgArgumentHint        = "argumentHint"
)

// Message builds a contracts.MessageData in the pi.prompt namespace.
func Message(key string, params ...any) contracts.MessageData {
	if params == nil {
		params = []any{}
	}
	return contracts.MessageData{
		Namespace: PluginName,
		Key:       key,
		Params:    params,
	}
}

// MessageCatalog renders messages by key with optional format parameters.
// Upstream: apps/p4/plugins/prompt/messages.ts.
type MessageCatalog struct {
	Static       map[string]string
	NameTaken    func(by string) string
	ArgumentHint func(hint string) string
}

// Render resolves a message key (and optional single string argument for parameterized keys).
func (c MessageCatalog) Render(key string, params ...string) (string, bool) {
	switch key {
	case MsgNameTaken:
		if c.NameTaken != nil {
			by := ""
			if len(params) > 0 {
				by = params[0]
			}
			return c.NameTaken(by), true
		}
	case MsgArgumentHint:
		if c.ArgumentHint != nil {
			hint := ""
			if len(params) > 0 {
				hint = params[0]
			}
			return c.ArgumentHint(hint), true
		}
	}
	text, ok := c.Static[key]
	return text, ok
}

// FormatNameTaken formats the English "nameTaken" message (messages.ts:52).
func FormatNameTaken(by string) string {
	return fmt.Sprintf("Its name is taken by %s.", by)
}

// FormatArgumentHint formats the English "argumentHint" message (messages.ts:69).
func FormatArgumentHint(hint string) string {
	return fmt.Sprintf("Arguments: %s", hint)
}

// EnglishMessages holds all static English texts from apps/p4/plugins/prompt/messages.ts.
var EnglishMessages = map[string]string{
	MsgPlugin:              "Prompt",
	MsgKindTitle:           "Instructions",
	MsgAgentsFilesHidden:   "Disabled here: no AGENTS.md files are read here and below.",
	MsgTickRead:            "Read",
	MsgTickEdit:            "Edit",
	MsgText:                "Instructions for the agents here",
	MsgEmpty:               "No instructions yet.",
	MsgSaving:              "Saving…",
	MsgSaved:               "Saved",
	MsgAgentsFilesTitle:    "AGENTS.md files",
	MsgAgentsFilesNote:     "Adds AGENTS.md files to the agent's prompt.",
	MsgAgentsFilesReading:  "Reading…",
	MsgAgentsFilesNone:     "No AGENTS.md files apply here.",
	MsgAgentsFilesFailed:   "The AGENTS.md files could not be read.",
	MsgAgentsFilesOther:    "A nearer AGENTS.md files setting applies here.",
	MsgAgentsFilesDenied:   "The AGENTS.md files on this machine can't be shown.",
	MsgAgentsFilesNowhere:  "This session works on no machine.",
	MsgAgentsFilesSession:  "This session's agent gets:",
	MsgAgentsFilesNew:      "New sessions here get:",
	MsgServerGlobal:        "This PiG Roam's machine (global)",
	MsgMachineGlobal:       "The session's machine (global)",
	MsgWorkingFolder:       "From the working folder up",
	MsgInstructionsSection: "Instructions",
	MsgInstructionsLine:    "What the agents here are told, inherited ones first.",
	MsgAgentsFilesSection:  "AGENTS.md files",
	MsgAgentsFilesLine:     "Which AGENTS.md files the agents here read.",
	MsgSkillsTitle:         "Skills",
	MsgSkillsHidden:        "Disabled here: no skills are offered here and below.",
	MsgSkillsNote:          "Offers the skills on the session's machine to the agent.",
	MsgUser:                "User skills",
	MsgProject:             "Project skills",
	MsgSkillsReading:       "Reading…",
	MsgSkillsNone:          "No skills apply here.",
	MsgSkillsFailed:        "The skills could not be read.",
	MsgSkillsOther:         "A nearer skills setting applies here.",
	MsgSkillsDenied:        "The skills on this machine can't be shown.",
	MsgSkillsNowhere:       "This session works on no machine.",
	MsgSkillsSession:       "This session's agent gets:",
	MsgSkillsNew:           "New sessions here get:",
	MsgSkillsSkipped:       "Left out:",
	MsgNoDescription:       "No description.",
	MsgSkillMention:        "skill",
	MsgTemplatesTitle:      "Prompt templates",
	MsgTemplatesHidden:     "Disabled here: no prompt templates are offered here and below.",
	MsgTemplatesNote:       "Offers the prompt templates on the session's machine to pick with / at the start of a message.",
	MsgTemplatesUser:       "User templates",
	MsgTemplatesProject:    "Project templates",
	MsgTemplatesReading:    "Reading…",
	MsgTemplatesNone:       "No prompt templates apply here.",
	MsgTemplatesFailed:     "The prompt templates could not be read.",
	MsgTemplatesOther:      "A nearer prompt templates setting applies here.",
	MsgTemplatesDenied:     "The prompt templates on this machine can't be shown.",
	MsgTemplatesNowhere:    "This session works on no machine.",
	MsgTemplatesSession:    "This session offers:",
	MsgTemplatesNew:        "New sessions here offer:",
	MsgTemplatesSkipped:    "Left out:",
}

// DefaultCatalog is the built-in English message catalog for pi.prompt.
var DefaultCatalog = MessageCatalog{
	Static:       EnglishMessages,
	NameTaken:    FormatNameTaken,
	ArgumentHint: FormatArgumentHint,
}

// AllMessageKeys lists every message key in the pi.prompt catalog (58 total: 56 static + 2 parameterized).
var AllMessageKeys = []string{
	MsgPlugin,
	MsgKindTitle,
	MsgAgentsFilesHidden,
	MsgTickRead,
	MsgTickEdit,
	MsgText,
	MsgEmpty,
	MsgSaving,
	MsgSaved,
	MsgAgentsFilesTitle,
	MsgAgentsFilesNote,
	MsgAgentsFilesReading,
	MsgAgentsFilesNone,
	MsgAgentsFilesFailed,
	MsgAgentsFilesOther,
	MsgAgentsFilesDenied,
	MsgAgentsFilesNowhere,
	MsgAgentsFilesSession,
	MsgAgentsFilesNew,
	MsgServerGlobal,
	MsgMachineGlobal,
	MsgWorkingFolder,
	MsgInstructionsSection,
	MsgInstructionsLine,
	MsgAgentsFilesSection,
	MsgAgentsFilesLine,
	MsgSkillsTitle,
	MsgSkillsHidden,
	MsgSkillsNote,
	MsgUser,
	MsgProject,
	MsgSkillsReading,
	MsgSkillsNone,
	MsgSkillsFailed,
	MsgSkillsOther,
	MsgSkillsDenied,
	MsgSkillsNowhere,
	MsgSkillsSession,
	MsgSkillsNew,
	MsgSkillsSkipped,
	MsgNoDescription,
	MsgNameTaken,
	MsgSkillMention,
	MsgTemplatesTitle,
	MsgTemplatesHidden,
	MsgTemplatesNote,
	MsgTemplatesUser,
	MsgTemplatesProject,
	MsgTemplatesReading,
	MsgTemplatesNone,
	MsgTemplatesFailed,
	MsgTemplatesOther,
	MsgTemplatesDenied,
	MsgTemplatesNowhere,
	MsgTemplatesSession,
	MsgTemplatesNew,
	MsgTemplatesSkipped,
	MsgArgumentHint,
}
