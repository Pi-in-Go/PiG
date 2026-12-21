package subagents

import (
	"regexp"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transcript"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Upstream apps/p4/plugins/subagents/card-words.ts: the `subagent` tool's
// card's words by a call's action.

// CardWords describes the label verb, optional target agent name, and whether
// the call is a spawn.
type CardWords struct {
	Verb  contracts.MessageData
	Name  string
	Spawn bool
}

// HasName reports whether the call named an agent.
func (w CardWords) HasName() bool {
	return w.Name != ""
}

type parsedCallArgs struct {
	action  string
	name    string
	archive bool
}

var (
	actionFieldPattern = regexp.MustCompile(`"action":"([^"\\]*)"`)
	nameFieldPattern   = regexp.MustCompile(`"name":"([^"\\]*)"`)
	toFieldPattern     = regexp.MustCompile(`"to":"([^"\\]*)"`)
)

// WordsOf returns the card's words for a call's action and the agent it names
// (empty for `list`, or a call whose arguments can't be read).
func WordsOf(call transcript.CardCall) CardWords {
	parsed := argsOf(call)
	switch parsed.action {
	case "spawn":
		return CardWords{Verb: Message("spawned"), Name: parsed.name, Spawn: true}
	case "send":
		return CardWords{Verb: Message("messaged"), Name: parsed.name}
	case "answer":
		return CardWords{Verb: Message("asked"), Name: parsed.name}
	case "configure":
		return CardWords{Verb: Message("configured"), Name: parsed.name}
	case "stop":
		key := "stoppedAgent"
		if parsed.archive {
			key = "archivedAgent"
		}
		return CardWords{Verb: Message(key), Name: parsed.name}
	case "list":
		return CardWords{Verb: Message("listed")}
	default:
		return CardWords{Verb: Message("called")}
	}
}

// argsOf reads action, name/to, and archive from whole object args or from the
// start of cut JSON (a script's long call, kept truncated by code mode).
func argsOf(call transcript.CardCall) parsedCallArgs {
	if call.Args.Kind == transcript.CardArgsObject {
		var action, name, to string
		var archive bool
		if call.Args.Value != nil {
			if s, ok := call.Args.Value["action"].(string); ok {
				action = s
			}
			if s, ok := call.Args.Value["name"].(string); ok {
				name = s
			}
			if s, ok := call.Args.Value["to"].(string); ok {
				to = s
			}
			if b, ok := call.Args.Value["archive"].(bool); ok {
				archive = b
			}
		}
		if name == "" {
			name = to
		}
		return parsedCallArgs{action: action, name: name, archive: archive}
	}
	text := call.Args.Text
	action := firstCapture(actionFieldPattern, text)
	name := firstCapture(nameFieldPattern, text)
	if name == "" {
		name = firstCapture(toFieldPattern, text)
	}
	archive := strings.Contains(text, `"archive":true`)
	return parsedCallArgs{action: action, name: name, archive: archive}
}

func firstCapture(re *regexp.Regexp, s string) string {
	m := re.FindStringSubmatch(s)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}
