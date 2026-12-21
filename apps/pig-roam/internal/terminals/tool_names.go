package terminals

// Installed agent tool names from apps/p4/plugins/terminals/tool-names.ts.
const (
	// TerminalToolsNamespace is the tools' namespace: what they work on.
	TerminalToolsNamespace = "terminal"

	// OpenTool opens a new terminal with a command typed into its shell.
	OpenTool = "terminal__open"

	// SendTool sends keys and text into a terminal.
	SendTool = "terminal__send"

	// ReadTool reads a terminal's output since the agents' last read.
	ReadTool = "terminal__read"

	// CaptureTool captures a terminal's screen.
	CaptureTool = "terminal__capture"

	// ListTool lists the session's terminals.
	ListTool = "terminal__list"

	// CloseTool closes a terminal, killing its program.
	CloseTool = "terminal__close"
)
