package terminals

// The terminals plugin's own names, types, and Chord contracts, which its
// facets share: not its public API (contract.go).
// Ports apps/p4/plugins/terminals/own.ts.

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Terminal size bounds and tool output cap.
const (
	TerminalSizeMin = 1
	TerminalSizeMax = 1000
	ToolOutputChars = 16 * 1024
)

// AttachPath is the attach socket's route path: below it, the terminal's session and id.
var AttachPath = "/x/" + PluginName + "/attach"

// FormatAttachPath returns the attach socket's address for terminal in session.
func FormatAttachPath(session base.SessionId, terminal TerminalId) string {
	return AttachPath + "/" + url.PathEscape(string(session)) + "/" + url.PathEscape(string(terminal))
}

// ColorScheme is whether a page is light or dark: what its theme tells programs.
type ColorScheme string

const (
	ColorSchemeLight = "light"
	ColorSchemeDark  = "dark"
)

// ValidColorScheme reports whether s is "light" or "dark".
func ValidColorScheme(s string) bool {
	return s == ColorSchemeLight || s == ColorSchemeDark
}

// TerminalSize is a terminal's size in cells.
type TerminalSize struct {
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

// TerminalRun is a terminal's program state: "running", or "ended" with optional exitCode.
type TerminalRun struct {
	Kind     string       `json:"kind"`               // "running" or "ended"
	At       base.EpochMs `json:"at,omitempty"`       // set when Kind == "ended"
	ExitCode *int         `json:"exitCode,omitempty"` // set when Kind == "ended"; nil means unknown
}

// MarshalJSON ensures "ended" always encodes exitCode (null when nil).
func (r TerminalRun) MarshalJSON() ([]byte, error) {
	if r.Kind == "ended" {
		type endedJSON struct {
			Kind     string       `json:"kind"`
			At       base.EpochMs `json:"at"`
			ExitCode *int         `json:"exitCode"`
		}
		return json.Marshal(endedJSON{Kind: "ended", At: r.At, ExitCode: r.ExitCode})
	}
	return json.Marshal(struct {
		Kind string `json:"kind"`
	}{Kind: "running"})
}

// TerminalRow is one terminal of a session as its list shows it.
type TerminalRow struct {
	Terminal TerminalId       `json:"terminal"`
	Number   int              `json:"number"`
	Name     string           `json:"name"`
	Location harness.Location `json:"location"`
	Opener   things.Caller    `json:"opener"`
	OpenedAt base.EpochMs     `json:"openedAt"`
	Run      TerminalRun      `json:"run"`
}

// TerminalScreen is a running terminal's transient screen metadata.
type TerminalScreen struct {
	Terminal  TerminalId   `json:"terminal"`
	Title     string       `json:"title"`
	Cols      int          `json:"cols"`
	Rows      int          `json:"rows"`
	Reachable bool         `json:"reachable"`
	OutputAt  base.EpochMs `json:"outputAt"`
}

// TerminalPlace is where a person opens a terminal elsewhere than a conversation works.
type TerminalPlace struct {
	Machine harness.MachineId `json:"machine"`
	Folder  *base.FolderPath  `json:"folder,omitempty"`
}

// Closed is what closing a terminal did: "closed" or "busy" with foreground program name.
type Closed struct {
	Kind    string `json:"kind"`              // "closed" or "busy"
	Program string `json:"program,omitempty"` // set when Kind == "busy"
}

// TerminalWait is what the agents' tools wait for before a call answers.
type TerminalWait struct {
	Until      string `json:"until"`                // "quiet", "exit", "match"
	QuietMs    *int   `json:"quietMs,omitempty"`    // optional for "quiet" (50..60_000)
	Pattern    string `json:"pattern,omitempty"`    // for "match"
	IgnoreCase bool   `json:"ignoreCase,omitempty"` // for "match"
	TimeoutMs  int    `json:"timeoutMs"`            // 0..120_000
}

// ToolWindow is a terminal as the agents' tools answer it.
type ToolWindow struct {
	Window     int        `json:"window"`
	Terminal   TerminalId `json:"terminal"`
	Running    bool       `json:"running"`
	Foreground *string    `json:"foreground,omitempty"`
	ExitCode   *int       `json:"exitCode,omitempty"`
}

// ToolRead is what open, send, and read answer.
type ToolRead struct {
	Window     int        `json:"window"`
	Terminal   TerminalId `json:"terminal"`
	Running    bool       `json:"running"`
	Foreground *string    `json:"foreground,omitempty"`
	ExitCode   *int       `json:"exitCode,omitempty"`
	Output     string     `json:"output"`
	Screen     bool       `json:"screen"`
	Skipped    int        `json:"skipped"`
	Waited     string     `json:"waited,omitempty"` // "quiet", "exit", "match", "timeout", "closed"
}

// ToolWindowView returns the ToolWindow projection of a ToolRead.
func (r ToolRead) ToolWindowView() ToolWindow {
	return ToolWindow{
		Window:     r.Window,
		Terminal:   r.Terminal,
		Running:    r.Running,
		Foreground: r.Foreground,
		ExitCode:   r.ExitCode,
	}
}

// WindowTarget names which terminal an agent tool acts on: by window number/name or terminal id.
type WindowTarget struct {
	Kind       string     `json:"kind"`               // "window" or "terminal"
	WindowNum  *int       `json:"-"`                  // set when Kind == "window" and numeric
	WindowName *string    `json:"-"`                  // set when Kind == "window" and string
	Terminal   TerminalId `json:"terminal,omitempty"` // set when Kind == "terminal"
}

// KeptOwnerRow identifies whose a kept terminal is on a machine.
type KeptOwnerRow struct {
	Kind    string         `json:"kind"`              // "session" or "lost"
	Session base.SessionId `json:"session,omitempty"` // when Kind == "session"
	Name    string         `json:"name,omitempty"`    // when Kind == "session"
	Live    bool           `json:"live,omitempty"`    // when Kind == "session"
}

// MachineTerminalRow is one of this Pi's kept terminals on a machine as Settings lists it.
type MachineTerminalRow struct {
	Kept      string           `json:"kept"`
	Owner     KeptOwnerRow     `json:"owner"`
	Number    *int             `json:"number,omitempty"`
	Name      string           `json:"name"`
	Folder    *base.FolderPath `json:"folder,omitempty"`
	StartedAt base.EpochMs     `json:"startedAt"`
	ExitCode  *int             `json:"exitCode"`
}

var terminalNamePattern = regexp.MustCompile(`^[^\n\r]+$`)

// IsValidTerminalName reports whether s is a valid TerminalName (1..60 chars, single line).
func IsValidTerminalName(s string) bool {
	return len(s) >= 1 && len(s) <= 60 && terminalNamePattern.MatchString(s)
}

// Shared Chord schemas from own.ts.
var (
	TerminalSizeSchema = contracts.Obj(
		contracts.Prop("cols", contracts.Int(contracts.Min(TerminalSizeMin), contracts.Max(TerminalSizeMax))),
		contracts.Prop("rows", contracts.Int(contracts.Min(TerminalSizeMin), contracts.Max(TerminalSizeMax))),
	)
	TerminalRunSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("running"))),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("ended")),
			contracts.Prop("at", contracts.Int(contracts.Min(0))),
			contracts.Prop("exitCode", contracts.Union([]contracts.Schema{contracts.Int(), contracts.Nul()})),
		),
	})
	CallerSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("person")), contracts.Prop("person", contracts.Str())),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("agent")), contracts.Prop("session", contracts.Str())),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("server"))),
	})
	TerminalRowSchema = contracts.Obj(
		contracts.Prop("terminal", TerminalIdSchema),
		contracts.Prop("number", contracts.Int(contracts.Min(1))),
		contracts.Prop("name", contracts.Str()),
		contracts.Prop("location", harness.LocationSchema),
		contracts.Prop("opener", CallerSchema),
		contracts.Prop("openedAt", contracts.Int(contracts.Min(0))),
		contracts.Prop("run", TerminalRunSchema),
	)
	TerminalScreenSchema = contracts.Obj(
		contracts.Prop("terminal", TerminalIdSchema),
		contracts.Prop("title", contracts.Str()),
		contracts.Prop("cols", contracts.Int(contracts.Min(1))),
		contracts.Prop("rows", contracts.Int(contracts.Min(1))),
		contracts.Prop("reachable", contracts.Bool()),
		contracts.Prop("outputAt", contracts.Int(contracts.Min(0))),
	)
	MachineIdSchema     = contracts.Str(contracts.Min(1), contracts.Max(200))
	FolderPathSchema    = contracts.Str(contracts.Min(1), contracts.Max(4096), contracts.Pattern(`^/`))
	TerminalPlaceSchema = contracts.Obj(
		contracts.Prop("machine", MachineIdSchema),
		optProp("folder", FolderPathSchema),
	)
	ColorSchemeSchema  = contracts.OneOf(ColorSchemeLight, ColorSchemeDark)
	TerminalNameSchema = contracts.Str(contracts.Min(1), contracts.Max(60), contracts.Pattern(`^[^\n\r]+$`))
	ClosedSchema       = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("closed"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("busy")), contracts.Prop("program", contracts.Str())),
	})
	TerminalWaitSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(
			contracts.Prop("until", contracts.Lit("quiet")),
			optProp("quietMs", contracts.Int(contracts.Min(50), contracts.Max(60_000))),
			contracts.Prop("timeoutMs", contracts.Int(contracts.Min(0), contracts.Max(120_000))),
		),
		contracts.Obj(
			contracts.Prop("until", contracts.Lit("exit")),
			contracts.Prop("timeoutMs", contracts.Int(contracts.Min(0), contracts.Max(120_000))),
		),
		contracts.Obj(
			contracts.Prop("until", contracts.Lit("match")),
			contracts.Prop("pattern", contracts.Str(contracts.Min(1), contracts.Max(1000))),
			contracts.Prop("ignoreCase", contracts.Bool()),
			contracts.Prop("timeoutMs", contracts.Int(contracts.Min(0), contracts.Max(120_000))),
		),
	})
	WaitedSchema       = contracts.OneOf("quiet", "exit", "match", "timeout", "closed")
	OutputOffsetSchema = contracts.Int(contracts.Min(0))
	CallKeySchema      = contracts.Str(contracts.Min(1), contracts.Max(200))
	WindowNameSchema   = contracts.Union([]contracts.Schema{contracts.Int(contracts.Min(1)), TerminalNameSchema})
	WindowTargetSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("window")), contracts.Prop("window", WindowNameSchema)),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("terminal")), contracts.Prop("terminal", TerminalIdSchema)),
	})
	KeptIdSchema       = contracts.Str(contracts.Min(1), contracts.Max(200))
	KeptOwnerRowSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("session")),
			contracts.Prop("session", contracts.Str(contracts.Min(1))),
			contracts.Prop("name", contracts.Str()),
			contracts.Prop("live", contracts.Bool()),
		),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("lost"))),
	})
	MachineTerminalRowSchema = contracts.Obj(
		contracts.Prop("kept", KeptIdSchema),
		contracts.Prop("owner", KeptOwnerRowSchema),
		optProp("number", contracts.Int(contracts.Min(1))),
		contracts.Prop("name", contracts.Str()),
		optProp("folder", FolderPathSchema),
		contracts.Prop("startedAt", contracts.Int(contracts.Min(0))),
		contracts.Prop("exitCode", contracts.Union([]contracts.Schema{contracts.Int(), contracts.Nul()})),
	)
)

// TerminalsContract is the remote contract `pi.terminals.terminals` v1.
// Upstream: apps/p4/plugins/terminals/own.ts:103-148.
var TerminalsContract = mustRemoteContract(PluginID("terminals"), contracts.RemoteDeclaration{
	Version: 1,
	Params:  contracts.Params{contracts.Prop("session", contracts.Str())},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
		return base.ServerAddress(), nil
	},
	Admission: ptrSchema(contracts.Obj()),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("terminals", contracts.ListOf(TerminalRowSchema)),
		contracts.StateEntry("screens", contracts.WhileFollowed(contracts.Arr(TerminalScreenSchema))),
	},
	Methods: []contracts.RemoteMethodEntry{
		contracts.Meth("open", contracts.NewMethod(
			contracts.Obj(
				optProp("at", TerminalPlaceSchema),
				optProp("conversation", harness.ConversationKeySchema),
				optProp("name", TerminalNameSchema),
				contracts.Prop("size", TerminalSizeSchema),
				optProp("scheme", ColorSchemeSchema),
			),
			contracts.Obj(contracts.Prop("terminal", TerminalIdSchema)),
		)),
		contracts.Meth("attach", contracts.NewMethod(
			contracts.Obj(contracts.Prop("terminal", TerminalIdSchema)),
			contracts.Obj(contracts.Prop("url", contracts.Str())),
		)),
		contracts.Meth("close", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("terminal", TerminalIdSchema),
				optProp("force", contracts.Bool()),
			),
			ClosedSchema,
		)),
		contracts.Meth("rename", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("terminal", TerminalIdSchema),
				contracts.Prop("name", contracts.Union([]contracts.Schema{TerminalNameSchema, contracts.Lit("")})),
			),
		)),
	},
})

// TerminalToolsContract is the remote contract `pi.terminals.terminal-tools` v1.
// Upstream: apps/p4/plugins/terminals/own.ts:231-289.
var TerminalToolsContract = mustRemoteContract(PluginID("terminal-tools"), contracts.RemoteDeclaration{
	Version: 1,
	Params:  contracts.Params{contracts.Prop("session", contracts.Str())},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
		return base.ServerAddress(), nil
	},
	Admission: ptrSchema(contracts.Obj()),
	State:     []contracts.RemoteStateEntry{},
	Methods: []contracts.RemoteMethodEntry{
		contracts.Meth("list", contracts.NewMethod(contracts.Obj(), ListAnswerSchema)),
		contracts.Meth("open", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("key", CallKeySchema),
				contracts.Prop("location", harness.LocationSchema),
				optProp("name", TerminalNameSchema),
				optProp("command", contracts.Str(contracts.Max(64*1024))),
				optProp("wait", TerminalWaitSchema),
			),
			ReadAnswerSchema,
		)),
		contracts.Meth("send", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("key", CallKeySchema),
				contracts.Prop("target", WindowTargetSchema),
				contracts.Prop("keys", contracts.Arr(contracts.Str(contracts.Max(64*1024)))),
				optProp("from", OutputOffsetSchema),
				optProp("wait", TerminalWaitSchema),
			),
			ReadAnswerSchema,
		)),
		contracts.Meth("read", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("target", WindowTargetSchema),
				optProp("from", OutputOffsetSchema),
				optProp("wait", TerminalWaitSchema),
			),
			ReadAnswerSchema,
		)),
		contracts.Meth("cursor", contracts.NewMethod(
			contracts.Obj(contracts.Prop("target", WindowTargetSchema)),
			contracts.Obj(
				contracts.Prop("terminal", TerminalIdSchema),
				contracts.Prop("offset", OutputOffsetSchema),
			),
		)),
		contracts.Meth("capture", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("target", WindowTargetSchema),
				contracts.Prop("scrollback", contracts.Int(contracts.Min(0), contracts.Max(100_000))),
			),
			CaptureAnswerSchema,
		)),
		contracts.Meth("close", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("key", CallKeySchema),
				contracts.Prop("target", WindowTargetSchema),
			),
			CloseAnswerSchema,
		)),
	},
})

// MachineTerminalsContract is the remote contract `pi.terminals.machine-terminals` v1.
// Upstream: apps/p4/plugins/terminals/own.ts:331-345.
var MachineTerminalsContract = mustRemoteContract(PluginID("machine-terminals"), contracts.RemoteDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("workspace", contracts.Str()),
		contracts.Prop("machine", contracts.Str()),
	},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
		return base.ServerAddress(), nil
	},
	Admission: ptrSchema(contracts.Obj()),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("terminals", contracts.WhileFollowed(contracts.Arr(MachineTerminalRowSchema))),
	},
	Methods: []contracts.RemoteMethodEntry{
		contracts.Meth("kill", contracts.NewMethod(
			contracts.Obj(contracts.Prop("kept", KeptIdSchema)),
		)),
	},
})

func mustRemoteContract(name string, decl contracts.RemoteDeclaration) *contracts.Contract {
	c, err := contracts.Remote(name, decl)
	if err != nil {
		panic(fmt.Sprintf("terminals: define remote contract %s: %v", name, err))
	}
	return c
}

func mustLocalContract(name string, decl contracts.LocalDeclaration) *contracts.Contract {
	c, err := contracts.Local(name, decl)
	if err != nil {
		panic(fmt.Sprintf("terminals: define local contract %s: %v", name, err))
	}
	return c
}

func ptrSchema(s contracts.Schema) *contracts.Schema { return &s }

func optProp(name string, schema contracts.Schema) contracts.Property {
	return contracts.Prop(name, contracts.Opt(schema))
}
