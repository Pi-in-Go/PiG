package roamsessions

import (
	"fmt"
	"math"
	"strconv"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

func msgText1(key string, render func(string) string) surfaces.MessageFunc {
	return func(_ *surfaces.Language, args ...any) (string, error) {
		if len(args) < 1 {
			return "", fmt.Errorf("%s.%s: expected 1 args, got %d", PluginName, key, len(args))
		}
		text, ok := args[0].(string)
		if !ok {
			return "", fmt.Errorf("%s.%s: argument 0 is %T, not a string", PluginName, key, args[0])
		}
		return render(text), nil
	}
}

func msgText2(key string, render func(string, string) string) surfaces.MessageFunc {
	return func(_ *surfaces.Language, args ...any) (string, error) {
		if len(args) < 2 {
			return "", fmt.Errorf("%s.%s: expected 2 args, got %d", PluginName, key, len(args))
		}
		a, ok := args[0].(string)
		if !ok {
			return "", fmt.Errorf("%s.%s: argument 0 is %T, not a string", PluginName, key, args[0])
		}
		b, ok := args[1].(string)
		if !ok {
			return "", fmt.Errorf("%s.%s: argument 1 is %T, not a string", PluginName, key, args[1])
		}
		return render(a, b), nil
	}
}

func msgNum1(key string, render func(string) string) surfaces.MessageFunc {
	return func(_ *surfaces.Language, args ...any) (string, error) {
		if len(args) < 1 {
			return "", fmt.Errorf("%s.%s: expected 1 args, got %d", PluginName, key, len(args))
		}
		num, ok := formatMessageNumber(args[0])
		if !ok {
			return "", fmt.Errorf("%s.%s: argument 0 is %T, not a number", PluginName, key, args[0])
		}
		return render(num), nil
	}
}

func formatMessageNumber(v any) (string, bool) {
	switch n := v.(type) {
	case int:
		return strconv.Itoa(n), true
	case int64:
		return strconv.FormatInt(n, 10), true
	case int32:
		return strconv.FormatInt(int64(n), 10), true
	case uint:
		return strconv.FormatUint(uint64(n), 10), true
	case uint64:
		return strconv.FormatUint(n, 10), true
	case float64:
		if math.Trunc(n) == n && !math.IsInf(n, 0) && !math.IsNaN(n) {
			return strconv.FormatInt(int64(n), 10), true
		}
		return strconv.FormatFloat(n, 'f', -1, 64), true
	case float32:
		f := float64(n)
		if math.Trunc(f) == f && !math.IsInf(f, 0) && !math.IsNaN(f) {
			return strconv.FormatInt(int64(f), 10), true
		}
		return strconv.FormatFloat(f, 'f', -1, 32), true
	default:
		return "", false
	}
}

// Messages is the sessions plugin's English message catalog, by key.
// Upstream: apps/p4/plugins/sessions/messages.ts.
var Messages = mustDefineMessages()

func mustDefineMessages() *surfaces.Messages {
	m, err := surfaces.DefineMessages(PluginName, surfaces.LocaleCatalog{
		Locale: "en",
		Catalog: surfaces.Catalog{
			"plugin":          "Sessions",
			"agentTitle":      "Agent",
			"defaultsTitle":   "Session defaults",
			"defaultsHidden":  "Disabled here: new sessions here start from the built-in defaults (no model chosen, your home folder, shared).",
			"sessionTitle":    "Session",
			"fixedLine":       "Part of this session: it can't be removed or moved.",
			"tickRead":        "Read",
			"tickSend":        "Send",
			"tickStop":        "Stop",
			"tickConfigure":   "Configure",
			"tickArchive":     "Archive subagents",
			"tickEdit":        "Edit",
			"mainNotArchived": "The main conversation can't be archived.",
			"subagentNotMain": "A subagent can't be the main conversation.",
			"toolsAgentsOnly": "Only the main agent chooses a subagent's tools.",
			"spawnAgentsOnly": "Only the main agent starts subagents.",
			"agentNameTaken":  msgText1("agentNameTaken", func(name string) string { return fmt.Sprintf("A subagent named %s exists already.", name) }),
			"noConversation":  "This conversation is not one of this session's.",
			"tooManyMentions": msgNum1("tooManyMentions", func(max string) string {
				return fmt.Sprintf("A message can mention at most %s people and things.", max)
			}),
			"modelNotOffered":     "This model is not offered to this session.",
			"modelNotOfferedHere": "This could not be made: its model is not offered here any more. Choose another.",
			"notFullPath":         "The folder must be a full path.",
			"workEnded":           "This session's work ended: it was archived or removed.",
			"noRecent":            "Only a person has recent folders.",
			// The first-login ask (`first-login.tsx`).
			"noModelYet":    "No model yet: sign in to a model provider to start a session.",
			"noModelMember": "No model provider yet: the owner of this PiG Roam signs in to one.",
			"signIn":        "Sign in",
			"loginTitle":    "Log in to a provider",
			"waySignIn":     "Sign in",
			"waySignInWhy":  "With a subscription account (ChatGPT, Claude, GitHub Copilot…) or an API key: pick the provider, then how.",
			"save":          "Save",
			"noModel":       "No model",
			"defaultsNote":  "What new sessions here start with.",
			"folderRow":     "Folder",
			// The folder picker (`location-picker.tsx`, `location-sheet.tsx`, `location-words.tsx`).
			"whereItWorks":    "Where it works",
			"thisDevice":      "This device",
			"machineFolder":   msgText2("machineFolder", func(first, second string) string { return fmt.Sprintf("%s · %s", first, second) }),
			"machineHeading":  "Machine",
			"folderOnMachine": msgText1("folderOnMachine", func(machine string) string { return fmt.Sprintf("Folder on %s", machine) }),
			"machineOffline":  "offline",
			"machineGone":     "a machine no longer here",
			"home":            "Home",
			"connecting":      "Connecting…",
			"browse":          "Browse…",
			"back":            "Back",
			// Where a session runs (`session-location.tsx`).
			"whereItRuns": "Where it runs",
			"fromNextRun": "from the next run",
			// The agents' edit of their session's card (`web.tsx`): a move, or the settings it changes.
			"cardMoving":      "Moving to",
			"cardMoved":       "From the next run in",
			"cardEditing":     "Changing",
			"cardEdited":      "Changed",
			"cardEditedTimes": msgNum1("cardEditedTimes", func(count string) string { return fmt.Sprintf("Changed the session %s times", count) }),
			"modelAndWhere":   msgText2("modelAndWhere", func(model, where string) string { return fmt.Sprintf("%s · %s", model, where) }),
			"shared":          "Shared with people here",
			"markFailed":      "Failed",
			"markFailedWhy":   msgText1("markFailedWhy", func(reason string) string { return fmt.Sprintf("Failed: %s", reason) }),
			"markUnread":      "Unread",
			"markWorking":     "Working",
			"choiceLocation":  "Location",
			"choiceModel":     "Model",
			"choiceDefaults":  "Session defaults",
			"followFolder": msgText2("followFolder", func(machine, folder string) string {
				return fmt.Sprintf("Work in the new place's folder (%s:%s)", machine, folder)
			}),
			"mayNotConfigure":    "You may not configure this session's agents.",
			"modelAndFolder":     "Model and folder",
			"modelAndFolderLine": "What new sessions here start with. Sessions already running keep theirs.",
		},
	})
	if err != nil {
		panic(fmt.Sprintf("roamsessions: define messages: %v", err))
	}
	return m
}

// Message builds a sessions message as data (`{namespace: "pi.sessions", key, params}`).
// A key the catalog lacks, or a parameter that is no plain data, panics.
func Message(key string, params ...any) contracts.MessageData {
	return Messages.Message(key, params...)
}
