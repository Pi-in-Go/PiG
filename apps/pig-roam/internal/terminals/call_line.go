package terminals

// What a terminal tool's card reads from a call: its short line ("send 1: C-c",
// "open dev: npm run dev", "read 1 until /tick 6/") from its arguments, and the
// terminal it used from its details ({ terminal, window }).
// Ports apps/p4/plugins/terminals/call-line.ts.

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// CardArgs represents a tool call's arguments as parsed object or cut text.
type CardArgs struct {
	Kind  string         // "object" or "cut"
	Value map[string]any // set when Kind == "object"
	Text  string         // set when Kind == "cut"
}

// LineOf formats a tool call's argument object into a short summary line.
type LineOf func(args map[string]any) string

// CallLines maps each terminal tool name to its line formatter.
var CallLines = map[string]LineOf{
	OpenTool: func(args map[string]any) string {
		return "open" + prefixedArg(" ", args["name"]) + prefixedArg(": ", args["command"]) + untilArg(args)
	},
	SendTool: func(args map[string]any) string {
		return fmt.Sprintf("send %s: %s%s", windowArg(args), keysArg(args), untilArg(args))
	},
	ReadTool: func(args map[string]any) string {
		return fmt.Sprintf("read %s%s", windowArg(args), untilArg(args))
	},
	CaptureTool: func(args map[string]any) string {
		return fmt.Sprintf("capture %s", windowArg(args))
	},
	ListTool: func(_ map[string]any) string {
		return "list"
	},
	CloseTool: func(args map[string]any) string {
		return fmt.Sprintf("close %s", windowArg(args))
	},
}

// CallLine formats a tool call's line from whole object args, or from cut text
// when the cut left it whole JSON; else as with empty args.
func CallLine(line LineOf, args CardArgs) string {
	if args.Kind == "object" {
		if args.Value == nil {
			return line(map[string]any{})
		}
		return line(args.Value)
	}
	if parsed := parsedCutArgs(args.Text); parsed != nil {
		return line(parsed)
	}
	return line(map[string]any{})
}

// UsedTerminal identifies the terminal a call used, by its id and window number.
type UsedTerminal struct {
	Terminal TerminalId
	Window   int
}

// ParseUsedTerminal extracts the terminal and window from a tool call's details,
// returning nil when details have another shape.
func ParseUsedTerminal(details any) *UsedTerminal {
	if details == nil {
		return nil
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	var term string
	if rawTerm, ok := m["terminal"]; !ok || json.Unmarshal(rawTerm, &term) != nil {
		return nil
	}
	if !IsValidTerminalId(term) {
		return nil
	}
	var win float64
	if rawWin, ok := m["window"]; !ok || json.Unmarshal(rawWin, &win) != nil {
		return nil
	}
	return &UsedTerminal{
		Terminal: TerminalId(term),
		Window:   int(win),
	}
}

func parsedCutArgs(text string) map[string]any {
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		return nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	return m
}

func prefixedArg(prefix string, value any) string {
	s, ok := value.(string)
	if !ok {
		return ""
	}
	return prefix + s
}

func windowArg(args map[string]any) string {
	switch v := args["window"].(type) {
	case string:
		return v
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return "?"
	}
}

func keysArg(args map[string]any) string {
	raw, ok := args["keys"]
	if !ok || raw == nil {
		return ""
	}
	var items []string
	switch list := raw.(type) {
	case []string:
		items = list
	case []any:
		items = make([]string, 0, len(list))
		for _, item := range list {
			if s, ok := item.(string); ok {
				items = append(items, s)
			}
		}
	default:
		return ""
	}
	parts := make([]string, len(items))
	for i, k := range items {
		if k == "" || strings.ContainsFunc(k, func(r rune) bool { return unicode.IsSpace(r) || r == '"' }) {
			b, _ := json.Marshal(k)
			parts[i] = string(b)
		} else {
			parts[i] = k
		}
	}
	return strings.Join(parts, " ")
}

func untilArg(args map[string]any) string {
	s, ok := args["match"].(string)
	if !ok {
		return ""
	}
	return fmt.Sprintf(" until /%s/", s)
}
