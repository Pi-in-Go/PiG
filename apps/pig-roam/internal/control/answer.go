package control

import (
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

// ApplyAnswerWithRestartBy returns record with its lines, a restart needed
// naming restartBy as what applies it (`pig-roam restart`, or a tool's name)
// (upstream answer.ts).
func ApplyAnswerWithRestartBy(record base.ApplyRecord, restartBy string) base.ApplyAnswer {
	lines := make([]string, 0)
	for _, step := range record.Steps {
		for _, h := range step.Hosts {
			lines = append(lines, hostLines(step.Name, h)...)
		}
	}
	if record.Stopped != nil {
		lines = append(lines, fmt.Sprintf("stopped at its %s step", record.Stopped.Step))
		lines = append(lines, indented(record.Stopped.Lines)...)
	}
	if len(record.RestartNeeded) > 0 {
		lines = append(lines, fmt.Sprintf("restart needed: %s (%s applies it)", strings.Join(record.RestartNeeded, ", "), restartBy))
	}
	if record.Comparison.Kind == "not_compared" {
		for _, f := range record.Comparison.Failed {
			lines = append(lines, fmt.Sprintf("base not compared: %s: %s", f.Base, f.Error))
		}
	}
	return base.ApplyAnswer{
		ApplyRecord: record,
		Lines:       lines,
	}
}

// ApplyAnswer formats an ApplyRecord into an ApplyAnswer using "pig-roam restart"
// as restartBy.
func ApplyAnswer(record base.ApplyRecord) base.ApplyAnswer {
	return ApplyAnswerWithRestartBy(record, "pig-roam restart")
}

func hostLines(step string, host base.AppliedHost) []string {
	first := fmt.Sprintf("%s  %s", step, host.Host)
	switch host.Kind {
	case "reloaded":
		if len(host.Failed) == 0 {
			return []string{first + "  reloaded"}
		}
		names := make([]string, len(host.Failed))
		for i, f := range host.Failed {
			names[i] = string(f.Plugin)
		}
		out := make([]string, 0, 1+len(host.Failed)*2)
		out = append(out, fmt.Sprintf("%s  failed: %s", first, strings.Join(names, ", ")))
		for _, f := range host.Failed {
			out = append(out, indented(f.Lines)...)
		}
		return out
	case "stopped":
		return []string{first + "  stopped"}
	case "failed":
		out := make([]string, 0, 1+len(host.Lines))
		out = append(out, first+"  failed")
		out = append(out, indented(host.Lines)...)
		return out
	default:
		return []string{first + "  " + host.Kind}
	}
}

func indented(lines []string) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = "    " + line
	}
	return out
}
