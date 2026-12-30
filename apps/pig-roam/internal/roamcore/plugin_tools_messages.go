// This file ports upstream apps/p4/plugins/tools/messages.ts: the tools
// plugin's English message catalog ("pi.tools"), covering its title, ticks,
// settings switches, card verbs, run summaries, line ranges, exit codes, and
// file error messages.
package roamcore

import (
	"fmt"
	"math"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// ToolsMessageKeys lists every message key of pi.tools in upstream order.
var ToolsMessageKeys = []string{
	"plugin",
	"kindTitle",
	"hiddenLine",
	"tickRead",
	"tickUse",
	"tickEdit",
	"toolsNote",
	"toolRead",
	"toolWrite",
	"toolEdit",
	"toolBash",
	"toolBashLine",
	"toolsSection",
	"toolsLine",
	"cardRunning",
	"cardRan",
	"cardSearching",
	"cardSearched",
	"cardReading",
	"cardRead",
	"cardWriting",
	"cardWrote",
	"cardEditing",
	"cardEdited",
	"ranCommands",
	"readFiles",
	"wroteFiles",
	"editedFiles",
	"readLines",
	"readFrom",
	"exitCode",
	"timedOut",
	"cardAborted",
	"terminal",
	"changes",
	"content",
	"error",
	"copy",
	"showAllLines",
	"showFirstLines",
	"showLastLines",
	"fullOutput",
	"noSuchFile",
	"noPermission",
	"isFolder",
}

func countMsg(key, singular, pluralFmt string) surfaces.MessageFunc {
	return func(_ *surfaces.Language, args ...any) (string, error) {
		if len(args) != 1 {
			return "", fmt.Errorf("pi.tools.%s: expected 1 argument, got %d", key, len(args))
		}
		n, ok := intArg(args[0])
		if !ok {
			return "", fmt.Errorf("pi.tools.%s: argument must be numeric", key)
		}
		if n == 1 && singular != "" {
			return singular, nil
		}
		return fmt.Sprintf(pluralFmt, n), nil
	}
}

func pathMsg(key, format string) surfaces.MessageFunc {
	return func(_ *surfaces.Language, args ...any) (string, error) {
		if len(args) != 1 {
			return "", fmt.Errorf("pi.tools.%s: expected 1 argument, got %d", key, len(args))
		}
		s, ok := args[0].(string)
		if !ok {
			return "", fmt.Errorf("pi.tools.%s: argument must be string", key)
		}
		return fmt.Sprintf(format, s), nil
	}
}

func intArg(v any) (int, bool) {
	f, ok := numericArg(v)
	if !ok {
		return 0, false
	}
	return int(math.Trunc(f)), true
}

var toolsMessages = mustDefineMessages(ToolsPluginName, surfaces.LocaleCatalog{
	Locale: "en",
	Catalog: surfaces.Catalog{
		"plugin":        "Coding tools",
		"kindTitle":     "Coding tools",
		"hiddenLine":    "Disabled here: agents here and below get no coding tools.",
		"tickRead":      "See which tools are on",
		"tickUse":       "Use the tools switched on",
		"tickEdit":      "Switch tools on and off",
		"toolsNote":     "Which tools the agents here may use.",
		"toolRead":      "Read files",
		"toolWrite":     "Write files",
		"toolEdit":      "Edit files",
		"toolBash":      "Run commands",
		"toolBashLine":  "Can also change files.",
		"toolsSection":  "Tools",
		"toolsLine":     "The tools the agents of the sessions here work with.",
		"cardRunning":   "Running",
		"cardRan":       "Ran",
		"cardSearching": "Searching",
		"cardSearched":  "Searched",
		"cardReading":   "Reading",
		"cardRead":      "Read",
		"cardWriting":   "Writing",
		"cardWrote":     "Wrote",
		"cardEditing":   "Editing",
		"cardEdited":    "Edited",
		"ranCommands":   countMsg("ranCommands", "Ran a command", "Ran %d commands"),
		"readFiles":     countMsg("readFiles", "Read a file", "Read %d files"),
		"wroteFiles":    countMsg("wroteFiles", "Wrote a file", "Wrote %d files"),
		"editedFiles":   countMsg("editedFiles", "Edited a file", "Edited %d files"),
		"readLines": surfaces.MessageFunc(func(_ *surfaces.Language, args ...any) (string, error) {
			if len(args) != 2 {
				return "", fmt.Errorf("pi.tools.readLines: expected 2 arguments, got %d", len(args))
			}
			from, ok1 := intArg(args[0])
			to, ok2 := intArg(args[1])
			if !ok1 || !ok2 {
				return "", fmt.Errorf("pi.tools.readLines: arguments must be numeric")
			}
			return fmt.Sprintf("Lines %d–%d", from, to), nil
		}),
		"readFrom":       countMsg("readFrom", "", "From line %d"),
		"exitCode":       countMsg("exitCode", "", "exit %d"),
		"timedOut":       "timed out",
		"cardAborted":    "aborted",
		"terminal":       "Terminal",
		"changes":        "Changes",
		"content":        "Content",
		"error":          "Error",
		"copy":           "Copy",
		"showAllLines":   countMsg("showAllLines", "Show all", "Show all %d lines"),
		"showFirstLines": countMsg("showFirstLines", "", "Show the first %d lines"),
		"showLastLines":  countMsg("showLastLines", "", "Show the last %d lines"),
		"fullOutput":     pathMsg("fullOutput", "The whole output is in %s"),
		"noSuchFile":     pathMsg("noSuchFile", "No such file: %s"),
		"noPermission":   pathMsg("noPermission", "No permission: %s"),
		"isFolder":       pathMsg("isFolder", "A folder, not a file: %s"),
	},
})

// ToolsMessages returns the tools plugin's message catalog ("pi.tools").
func ToolsMessages() *surfaces.Messages {
	return toolsMessages
}
