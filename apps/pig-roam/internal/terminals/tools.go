package terminals

// The agents' terminal tools, behind code mode in the namespace "terminal":
// open, send, read, capture, list, close. Ports apps/p4/plugins/terminals/tools.ts.

import (
	"context"
	"path"
	"strconv"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/durable"
)

// LocationOfFn resolves where a conversation works now, or nil when nowhere.
type LocationOfFn func(ctx context.Context, conversation durable.ConversationId) (*harness.Location, error)

// MemoStore abstracts worker task memoization for read/send cursor stability across restarts.
type MemoStore interface {
	Memo(ctx context.Context, key string) (durable.JsonValue, bool, error)
	MemoCandidate(ctx context.Context, key string, candidate durable.JsonValue) (durable.JsonValue, error)
}

// ToolsClient abstracts the server-side TerminalTools { session } calls from the worker.
type ToolsClient interface {
	List(ctx context.Context) ([]ListedWindow, error)
	Open(ctx context.Context, args ToolsOpenArgs) (ToolRead, error)
	Send(ctx context.Context, args ToolsSendArgs) (ToolRead, error)
	Read(ctx context.Context, target WindowTarget, from *int, wait *TerminalWait) (ToolRead, error)
	Cursor(ctx context.Context, target WindowTarget) (TerminalId, int, error)
	Capture(ctx context.Context, target WindowTarget, scrollback int) (ToolWindow, string, error)
	Close(ctx context.Context, key string, target WindowTarget) (int, TerminalId, error)
}

// WorkerToolResult is the structured + text output returned by a terminal agent tool.
type WorkerToolResult struct {
	Text             string
	StructuredOutput any
	Details          *UsedTerminal
}

// WorkerTool describes one agent tool in the terminal namespace.
type WorkerTool struct {
	Name        string
	Description string
	Replay      string // "safe"
	Execute     func(ctx context.Context, args map[string]any, api WorkerToolAPI) (WorkerToolResult, error)
}

// WorkerToolAPI provides conversation/task identity and memo storage to tool execution.
type WorkerToolAPI struct {
	ConversationID durable.ConversationId
	TaskID         string
	Memo           MemoStore
}

// WorkerHarnessPart bundles the namespace info and 6 terminal tools.
type WorkerHarnessPart struct {
	NamespaceName        string
	NamespaceDescription string
	Tools                []WorkerTool
}

const readAnswerDesc = "Answers { window, terminal, output, running, foreground?, exitCode?, screen, skipped, waited? }: output is the plain text since your last read of the window, or a full-screen program's screen (screen: true)."

const readStartMemoKey = "pi.terminals.read-start"

type readStartMemo struct {
	Terminal TerminalId `json:"terminal"`
	Offset   int        `json:"offset"`
}

// BuildWorkerTools constructs the 6 agent tools in namespace "terminal".
func BuildWorkerTools(locationOf LocationOfFn, client ToolsClient) WorkerHarnessPart {
	return WorkerHarnessPart{
		NamespaceName: TerminalToolsNamespace,
		NamespaceDescription: "The session's terminals, the ones people watch in the Terminals pane: drive interactive programs, " +
			"dev servers, REPLs and editors in them. Never instead of bash for plain commands.",
		Tools: []WorkerTool{
			buildOpenTool(locationOf, client),
			buildSendTool(client),
			buildReadTool(client),
			buildCaptureTool(client),
			buildListTool(client),
			buildCloseTool(client),
		},
	}
}

func buildOpenTool(locationOf LocationOfFn, client ToolsClient) WorkerTool {
	return WorkerTool{
		Name: OpenTool,
		Description: "Open a new terminal window: a shell in your working directory (or `cwd`, relative to it), with `command` " +
			"typed into it and Enter. " + readAnswerDesc + " Waits for quiet by default (timeout 10 s).",
		Replay: "safe",
		Execute: func(ctx context.Context, args map[string]any, api WorkerToolAPI) (WorkerToolResult, error) {
			wait, err := BuildToolWait(parseWaitArgs(args), WaitDefault{Until: "quiet", TimeoutS: 10})
			if err != nil {
				return WorkerToolResult{}, err
			}
			var convLoc *harness.Location
			if locationOf != nil {
				convLoc, err = locationOf(ctx, api.ConversationID)
				if err != nil {
					return WorkerToolResult{}, err
				}
			}
			loc, err := StartAt(convLoc, optStringArg(args, "cwd"))
			if err != nil {
				return WorkerToolResult{}, err
			}
			read, err := client.Open(ctx, ToolsOpenArgs{
				Key:      api.TaskID,
				Location: loc,
				Name:     optStringArg(args, "name"),
				Command:  optStringArg(args, "command"),
				Wait:     wait,
			})
			if err != nil {
				return WorkerToolResult{}, err
			}
			return readAnswer(read), nil
		},
	}
}

func buildSendTool(client ToolsClient) WorkerTool {
	return WorkerTool{
		Name: SendTool,
		Description: "Type into a window. `keys` are tmux key names (Enter, C-c, C-d, Escape, Tab, BSpace, Up, Down, M-x, F1) " +
			"sent as keys, any other element as text. Example: [\"ls -la\", \"Enter\"]. " + readAnswerDesc + " Waits for quiet by default (timeout 5 s).",
		Replay: "safe",
		Execute: func(ctx context.Context, args map[string]any, api WorkerToolAPI) (WorkerToolResult, error) {
			wait, err := BuildToolWait(parseWaitArgs(args), WaitDefault{Until: "quiet", TimeoutS: 5})
			if err != nil {
				return WorkerToolResult{}, err
			}
			winTarget, err := parseWindowArg(args["window"])
			if err != nil {
				return WorkerToolResult{}, err
			}
			keys, err := parseKeysArg(args["keys"])
			if err != nil {
				return WorkerToolResult{}, err
			}
			start, err := readStart(ctx, client, winTarget, api)
			if err != nil {
				return WorkerToolResult{}, err
			}
			read, err := client.Send(ctx, ToolsSendArgs{
				Key:    api.TaskID,
				Target: WindowTarget{Kind: "terminal", Terminal: start.Terminal},
				Keys:   keys,
				From:   &start.Offset,
				Wait:   wait,
			})
			if err != nil {
				return WorkerToolResult{}, err
			}
			return readAnswer(read), nil
		},
	}
}

func buildReadTool(client ToolsClient) WorkerTool {
	return WorkerTool{
		Name:        ReadTool,
		Description: "A window's output since your last read of it, after an optional wait (none by default; timeout 10 s). " + readAnswerDesc,
		Replay:      "safe",
		Execute: func(ctx context.Context, args map[string]any, api WorkerToolAPI) (WorkerToolResult, error) {
			wait, err := BuildToolWait(parseWaitArgs(args), WaitDefault{Until: "none", TimeoutS: 10})
			if err != nil {
				return WorkerToolResult{}, err
			}
			winTarget, err := parseWindowArg(args["window"])
			if err != nil {
				return WorkerToolResult{}, err
			}
			start, err := readStart(ctx, client, winTarget, api)
			if err != nil {
				return WorkerToolResult{}, err
			}
			read, err := client.Read(ctx, WindowTarget{Kind: "terminal", Terminal: start.Terminal}, &start.Offset, wait)
			if err != nil {
				return WorkerToolResult{}, err
			}
			return readAnswer(read), nil
		},
	}
}

func buildCaptureTool(client ToolsClient) WorkerTool {
	return WorkerTool{
		Name: CaptureTool,
		Description: "The window's screen as plain text, with up to `scrollback` lines before it. Answers { window, terminal, " +
			"output, running, foreground?, exitCode? }.",
		Replay: "safe",
		Execute: func(ctx context.Context, args map[string]any, _ WorkerToolAPI) (WorkerToolResult, error) {
			winTarget, err := parseWindowArg(args["window"])
			if err != nil {
				return WorkerToolResult{}, err
			}
			scrollback := 0
			if n, ok := optIntArg(args, "scrollback"); ok {
				scrollback = n
			}
			win, output, err := client.Capture(ctx, winTarget, scrollback)
			if err != nil {
				return WorkerToolResult{}, err
			}
			structured := map[string]any{
				"window":     win.Window,
				"terminal":   win.Terminal,
				"running":    win.Running,
				"foreground": win.Foreground,
				"exitCode":   win.ExitCode,
				"output":     output,
			}
			return WorkerToolResult{
				Text:             CaptureText(win, output),
				StructuredOutput: structured,
				Details:          &UsedTerminal{Terminal: win.Terminal, Window: win.Window},
			}, nil
		},
	}
}

func buildListTool(client ToolsClient) WorkerTool {
	return WorkerTool{
		Name: ListTool,
		Description: "The session's windows, yours and the people's: { windows: [{ window, terminal, name, location, opener, " +
			"running, foreground?, exitCode? }] }.",
		Replay: "safe",
		Execute: func(ctx context.Context, _ map[string]any, _ WorkerToolAPI) (WorkerToolResult, error) {
			windows, err := client.List(ctx)
			if err != nil {
				return WorkerToolResult{}, err
			}
			if windows == nil {
				windows = []ListedWindow{}
			}
			return WorkerToolResult{
				Text:             ListText(windows),
				StructuredOutput: map[string]any{"windows": windows},
			}, nil
		},
	}
}

func buildCloseTool(client ToolsClient) WorkerTool {
	return WorkerTool{
		Name:        CloseTool,
		Description: "Close a window, killing what runs in it. Answers { window, terminal }.",
		Replay:      "safe",
		Execute: func(ctx context.Context, args map[string]any, api WorkerToolAPI) (WorkerToolResult, error) {
			winTarget, err := parseWindowArg(args["window"])
			if err != nil {
				return WorkerToolResult{}, err
			}
			win, term, err := client.Close(ctx, api.TaskID, winTarget)
			if err != nil {
				return WorkerToolResult{}, err
			}
			used := UsedTerminal{Terminal: term, Window: win}
			return WorkerToolResult{
				Text:             CloseText(win),
				StructuredOutput: map[string]any{"window": win, "terminal": term},
				Details:          &used,
			}, nil
		},
	}
}

func readStart(ctx context.Context, client ToolsClient, target WindowTarget, api WorkerToolAPI) (readStartMemo, error) {
	if api.Memo != nil {
		value, ok, err := api.Memo.Memo(ctx, readStartMemoKey)
		if err != nil {
			return readStartMemo{}, err
		}
		if ok {
			return durable.FromJsonValue[readStartMemo](value)
		}
	}
	term, offset, err := client.Cursor(ctx, target)
	if err != nil {
		return readStartMemo{}, err
	}
	if api.Memo == nil {
		return readStartMemo{Terminal: term, Offset: offset}, nil
	}
	// Another run can win while Cursor resolves a reused window number.
	value, err := api.Memo.MemoCandidate(ctx, readStartMemoKey, delta.JsonObjectOf("terminal", string(term), "offset", offset))
	if err != nil {
		return readStartMemo{}, err
	}
	return durable.FromJsonValue[readStartMemo](value)
}

func readAnswer(read ToolRead) WorkerToolResult {
	return WorkerToolResult{
		Text:             ReadText(read),
		StructuredOutput: read,
		Details:          &UsedTerminal{Terminal: read.Terminal, Window: read.Window},
	}
}

// StartAt resolves a new terminal's starting location from location and optional cwd.
func StartAt(location *harness.Location, cwd *string) (harness.Location, error) {
	if location == nil {
		return harness.Location{}, data.Invalid("args", "terminals: this conversation works on no machine, so a terminal has nowhere to open")
	}
	if cwd == nil {
		return *location, nil
	}
	if strings.HasPrefix(*cwd, "~") {
		return harness.Location{}, data.Invalid("args", "terminals: `cwd` from a home folder (~) is not known here: give it relative or full")
	}
	resolved := *cwd
	if !strings.HasPrefix(resolved, "/") {
		resolved = path.Join(string(location.Folder), resolved)
	}
	resolved = path.Clean(resolved)
	if !strings.HasPrefix(resolved, "/") {
		resolved = "/" + resolved
	}
	return harness.Location{
		Machine: location.Machine,
		Folder:  base.FolderPath(resolved),
	}, nil
}

func parseWaitArgs(args map[string]any) WaitArgs {
	var wa WaitArgs
	if s, ok := args["wait"].(string); ok {
		wa.Wait = &s
	}
	if s, ok := args["match"].(string); ok {
		wa.Match = &s
	}
	if b, ok := args["ignoreCase"].(bool); ok {
		wa.IgnoreCase = &b
	}
	switch v := args["timeout"].(type) {
	case float64:
		wa.Timeout = &v
	case int:
		f := float64(v)
		wa.Timeout = &f
	case int64:
		f := float64(v)
		wa.Timeout = &f
	}
	return wa
}

func optStringArg(args map[string]any, key string) *string {
	s, ok := args[key].(string)
	if !ok {
		return nil
	}
	return &s
}

func optIntArg(args map[string]any, key string) (int, bool) {
	switch v := args[key].(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	case string:
		n, err := strconv.Atoi(v)
		return n, err == nil
	default:
		return 0, false
	}
}

func parseWindowArg(v any) (WindowTarget, error) {
	switch val := v.(type) {
	case int:
		if val < 1 {
			return WindowTarget{}, data.Invalid("args", "terminals: window must be >= 1")
		}
		return WindowTarget{Kind: "window", WindowNum: &val}, nil
	case int64:
		n := int(val)
		if n < 1 {
			return WindowTarget{}, data.Invalid("args", "terminals: window must be >= 1")
		}
		return WindowTarget{Kind: "window", WindowNum: &n}, nil
	case float64:
		n := int(val)
		if float64(n) != val || n < 1 {
			return WindowTarget{}, data.Invalid("args", "terminals: window must be an integer >= 1")
		}
		return WindowTarget{Kind: "window", WindowNum: &n}, nil
	case string:
		if !IsValidTerminalName(val) {
			return WindowTarget{}, data.Invalid("args", "terminals: invalid window name")
		}
		return WindowTarget{Kind: "window", WindowName: &val}, nil
	default:
		return WindowTarget{}, data.Invalid("args", "terminals: window is required")
	}
}

func parseKeysArg(v any) ([]string, error) {
	switch list := v.(type) {
	case []string:
		if len(list) == 0 {
			return nil, data.Invalid("args", "terminals: keys must be non-empty")
		}
		return list, nil
	case []any:
		if len(list) == 0 {
			return nil, data.Invalid("args", "terminals: keys must be non-empty")
		}
		out := make([]string, len(list))
		for i, item := range list {
			s, ok := item.(string)
			if !ok {
				return nil, data.Invalid("args", "terminals: keys must be strings")
			}
			out[i] = s
		}
		return out, nil
	default:
		return nil, data.Invalid("args", "terminals: keys is required")
	}
}
