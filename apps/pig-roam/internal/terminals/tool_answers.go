package terminals

// The agents' terminal tools' structured answer schemas (ReadAnswer, CaptureAnswer,
// ListAnswer, CloseAnswer). Ports apps/p4/plugins/terminals/tool-answers.ts.

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

var (
	// WindowNumberSchema validates a window's 1-based number in the session.
	WindowNumberSchema = contracts.Int(contracts.Min(1))

	// ToolWindowProps are the shared fields of ToolWindow.
	ToolWindowProps = []contracts.Property{
		contracts.Prop("window", WindowNumberSchema),
		contracts.Prop("terminal", TerminalIdSchema),
		contracts.Prop("running", contracts.Bool()),
		optProp("foreground", contracts.Str()),
		optProp("exitCode", contracts.Int()),
	}

	// ReadAnswerSchema validates open, send, and read results.
	ReadAnswerSchema = contracts.Obj(append(append([]contracts.Property(nil), ToolWindowProps...),
		contracts.Prop("output", contracts.Str()),
		contracts.Prop("screen", contracts.Bool()),
		contracts.Prop("skipped", contracts.Int(contracts.Min(0))),
		optProp("waited", WaitedSchema),
	)...)

	// CaptureAnswerSchema validates capture results.
	CaptureAnswerSchema = contracts.Obj(append(append([]contracts.Property(nil), ToolWindowProps...),
		contracts.Prop("output", contracts.Str()),
	)...)

	// ListAnswerSchema validates list results.
	ListAnswerSchema = contracts.Obj(
		contracts.Prop("windows", contracts.Arr(contracts.Obj(append(append([]contracts.Property(nil), ToolWindowProps...),
			contracts.Prop("name", contracts.Str()),
			contracts.Prop("location", harness.LocationSchema),
			contracts.Prop("opener", contracts.OneOf("person", "agent")),
		)...))),
	)

	// CloseAnswerSchema validates close results.
	CloseAnswerSchema = contracts.Obj(
		contracts.Prop("window", WindowNumberSchema),
		contracts.Prop("terminal", TerminalIdSchema),
	)
)
