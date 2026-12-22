// Package terminals ports upstream apps/p4/plugins/terminals (server, worker,
// and shared non-UI modules): contracts, kept-terminal tags, attach socket
// protocol, server-side libghostty-vt and pure-Go fallback, output ring,
// plain-text renderer, output waiter, viewer flow
// control, Chord SQLite store, TerminalHost, Terminals, TerminalTools,
// MachineTerminals, attach handler, agent tools, unseen tracking, output pump,
// location formatting, and terminal colour maths.
//
// Browser DOM and React code are not part of this package. The guest runs
// only on the server; no browser module or CSP relaxation is required.
package terminals

import (
	"fmt"
	"regexp"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// PluginName is the terminals plugin's name prefix ("pi.terminals").
// Upstream: apps/p4/plugins/terminals/plugin.ts:7.
const PluginName = "pi.terminals"

// PluginNamespace is the validated PluginNamespace for pi.terminals.
var PluginNamespace = mustPluginNamespace(PluginName)

func mustPluginNamespace(name string) base.PluginNamespace {
	ns, err := base.NewPluginNamespace(name)
	if err != nil {
		panic(err)
	}
	return ns
}

// PluginID builds a "pi.terminals.<short>" identifier.
func PluginID(short string) string {
	id, err := PluginNamespace.ID(short)
	if err != nil {
		panic(err)
	}
	return id
}

// TerminalId is a terminal's id, the plugin's own (one per opened terminal, never reused).
// Upstream: apps/p4/plugins/terminals/contract.ts:11-15.
type TerminalId string

// TerminalIDMin and TerminalIDMax bound a TerminalId string.
const (
	TerminalIDMin = 1
	TerminalIDMax = 64
)

var terminalIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// TerminalIdSchema validates a TerminalId at the wire.
var TerminalIdSchema = contracts.Str(
	contracts.Min(TerminalIDMin),
	contracts.Max(TerminalIDMax),
	contracts.Pattern(`^[A-Za-z0-9_-]+$`),
)

// IsValidTerminalId reports whether s matches TerminalId (1..64 chars, ^[A-Za-z0-9_-]+$).
func IsValidTerminalId(s string) bool {
	return len(s) >= TerminalIDMin && len(s) <= TerminalIDMax && terminalIDPattern.MatchString(s)
}

// Message builds a contracts.MessageData in the pi.terminals namespace.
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

// EnglishMessages holds every static English text from apps/p4/plugins/terminals/messages.ts.
var EnglishMessages = map[string]string{
	"title":             "Terminals",
	"loading":           "Loading…",
	"byAgent":           "Opened by the agent",
	"terminals":         "Terminals",
	"unseenOthers":      "Another terminal has new output or ended",
	"unseen":            "new output",
	"endedShort":        "ended",
	"newTerminal":       "New terminal",
	"resizeList":        "Resize the list of terminals",
	"newTerminalOn":     "New terminal on…",
	"newElsewhere":      "On another machine…",
	"machineGone":       "a machine no longer here",
	"empty":             "No terminal is open in this session.",
	"nowhere":           "This session works nowhere, so no terminal can open here.",
	"killUnknown":       "A program is running in this terminal. Killing the terminal ends it.",
	"killAct":           "Kill",
	"exitedUnknown":     "Exited",
	"startAgain":        "Start again here",
	"running":           "Running",
	"noKept":            "No terminal of this PiG Roam runs on this machine.",
	"keptInSessions":    "Terminals in sessions",
	"keptLost":          "Terminals not in a session",
	"keptUnnamed":       "A terminal",
	"keptHiddenSession": "a session you can't see",
	"killKeptTitle":     "Kill the terminal?",
	"killKeptText":      "Its program ends.",
	"connecting":        "Connecting…",
	"unreachable":       "The machine can't be reached now.",
	"input":             "Terminal input",
	"keys":              "Extra keys",
	"ctrl":              "Ctrl",
	"alt":               "Alt",
	"esc":               "Esc",
	"tabKey":            "Tab",
	"up":                "Up",
	"down":              "Down",
	"left":              "Left",
	"right":             "Right",
	"paste":             "Paste",
	"pasteTouch":        "The clipboard can't be read. Long-press the terminal to paste.",
	"cardTerminal":      "Terminal",
	"restarting":        "Terminals are restarting. Try again in a moment.",
	"noKeptTerminals":   "This machine can't keep terminals: it needs a newer pi-env daemon.",
	"noTerminal":        "This terminal no longer exists.",
	"noSignIn":          "Terminals open only in a signed-in browser.",
	"notPresent":        "You aren't in this session.",
	"notWorkedOn":       "No conversation of this session works on that machine.",
	"windowEnded":       "The program in this terminal has ended.",
	"badPattern":        "The pattern is no regular expression.",
	"interrupted":       "A restart cut this call off: what it did is unknown.",
}

// MessageFormatters holds all parameterized English formatters from apps/p4/plugins/terminals/messages.ts.
var MessageFormatters = map[string]func(args ...any) string{
	"numbered":      func(a ...any) string { return fmt.Sprintf("%v · %v", argAt(a, 0), argAt(a, 1)) },
	"untitled":      func(a ...any) string { return fmt.Sprintf("Terminal %v", argAt(a, 0)) },
	"exitedShort":   func(a ...any) string { return fmt.Sprintf("exited %v", argAt(a, 0)) },
	"newTerminalAt": func(a ...any) string { return fmt.Sprintf("New terminal: %v", argAt(a, 0)) },
	"opensAt":       func(a ...any) string { return fmt.Sprintf("Opens on %v", argAt(a, 0)) },
	"machineFolder": func(a ...any) string { return fmt.Sprintf("%v · %v", argAt(a, 0), argAt(a, 1)) },
	"kill":          func(a ...any) string { return fmt.Sprintf("Kill terminal %v", argAt(a, 0)) },
	"remove":        func(a ...any) string { return fmt.Sprintf("Remove terminal %v", argAt(a, 0)) },
	"killTitle":     func(a ...any) string { return fmt.Sprintf("Kill terminal %v?", argAt(a, 0)) },
	"killText": func(a ...any) string {
		return fmt.Sprintf("%v is running in this terminal. Killing the terminal ends it.", argAt(a, 0))
	},
	"exited":          func(a ...any) string { return fmt.Sprintf("Exited with code %v", argAt(a, 0)) },
	"keptArchived":    func(a ...any) string { return fmt.Sprintf("%v (archived)", argAt(a, 0)) },
	"keptWhere":       func(a ...any) string { return fmt.Sprintf("%v · %v", argAt(a, 0), argAt(a, 1)) },
	"keptSince":       func(a ...any) string { return fmt.Sprintf("since %v", argAt(a, 0)) },
	"killKeptSession": func(a ...any) string { return fmt.Sprintf("Its program ends, and it leaves %v.", argAt(a, 0)) },
	"pasteKey": func(a ...any) string {
		return fmt.Sprintf("The clipboard can't be read. Press %v in the terminal to paste.", argAt(a, 0))
	},
	"cardTerminals":    formatCardTerminals,
	"cardOpenTerminal": func(a ...any) string { return fmt.Sprintf("Open terminal %v", argAt(a, 0)) },
	"tooManyTerminals": func(a ...any) string {
		return fmt.Sprintf("The agents have %v terminals running here already: close one first.", argAt(a, 0))
	},
	"unknownKey": func(a ...any) string { return fmt.Sprintf("%v is no key name.", argAt(a, 0)) },
	"noWindow":   func(a ...any) string { return fmt.Sprintf("There is no terminal %v in this session.", argAt(a, 0)) },
}

func formatCardTerminals(a ...any) string {
	count, ok := argAt(a, 0).(int)
	if ok && count == 1 {
		return "Used a terminal"
	}
	return fmt.Sprintf("Used terminals %v times", argAt(a, 0))
}

func argAt(a []any, i int) any {
	if i < len(a) {
		return a[i]
	}
	return ""
}

// FormatMessage formats key in English using EnglishMessages or MessageFormatters.
func FormatMessage(key string, params ...any) (string, bool) {
	if s, ok := EnglishMessages[key]; ok {
		return s, true
	}
	if fn, ok := MessageFormatters[key]; ok {
		return fn(params...), true
	}
	return "", false
}
