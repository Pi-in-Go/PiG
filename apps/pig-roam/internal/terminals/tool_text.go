package terminals

// What the agents' terminal tools tell the model: each answer as short text,
// the window and its state first, then the output.
// Ports apps/p4/plugins/terminals/tool-text.ts.

import (
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
)

// ListedWindow is one window as terminal__list answers it.
type ListedWindow struct {
	Window     int              `json:"window"`
	Terminal   TerminalId       `json:"terminal"`
	Running    bool             `json:"running"`
	Foreground *string          `json:"foreground,omitempty"`
	ExitCode   *int             `json:"exitCode,omitempty"`
	Name       string           `json:"name"`
	Location   harness.Location `json:"location"`
	Opener     string           `json:"opener"` // "person" or "agent"
}

// ReadText formats a read's text: the window's state, what was left out, the
// output, and what still runs when the wait timed out.
func ReadText(read ToolRead) string {
	state := stateText(read.ToolWindowView())
	head := fmt.Sprintf("window %d · %s", read.Window, state)
	if read.Screen {
		head += " · full-screen program, its screen:"
	}
	lines := []string{head}
	if read.Skipped > 0 {
		lines = append(lines, fmt.Sprintf("… %d characters left out before this", read.Skipped))
	}
	if read.Output != "" {
		lines = append(lines, read.Output)
	}
	if read.Waited == "timeout" && read.Running {
		lines = append(lines, fmt.Sprintf("(the wait timed out; still %s)", state))
	}
	return strings.Join(lines, "\n")
}

// CaptureText formats a capture's text: the window's state, then its screen.
func CaptureText(window ToolWindow, output string) string {
	return fmt.Sprintf("window %d · %s\n%s", window.Window, stateText(window), output)
}

// ListText formats a list's text: a line per window, its number, name, folder, opener and state.
func ListText(windows []ListedWindow) string {
	if len(windows) == 0 {
		return "No terminals."
	}
	lines := make([]string, 0, len(windows))
	for _, w := range windows {
		var parts []string
		if w.Name != "" {
			parts = append(parts, w.Name)
		}
		opener := "a person"
		if w.Opener == "agent" {
			opener = "an agent"
		}
		parts = append(parts,
			string(w.Location.Folder),
			"opened by "+opener,
			stateText(ToolWindow{
				Window:     w.Window,
				Terminal:   w.Terminal,
				Running:    w.Running,
				Foreground: w.Foreground,
				ExitCode:   w.ExitCode,
			}),
		)
		lines = append(lines, fmt.Sprintf("%d: %s", w.Window, strings.Join(parts, " · ")))
	}
	return strings.Join(lines, "\n")
}

// CloseText formats a close's text.
func CloseText(window int) string {
	return fmt.Sprintf("Closed window %d.", window)
}

func stateText(window ToolWindow) string {
	if window.Running {
		if window.Foreground == nil {
			return "at the prompt"
		}
		return "running " + *window.Foreground
	}
	if window.ExitCode == nil {
		return "ended"
	}
	return fmt.Sprintf("ended with exit code %d", *window.ExitCode)
}
