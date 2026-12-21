package terminals

// What the agents' terminal tools wait for: their wait arguments (wait, match,
// ignoreCase, timeout) as the model writes them, made a TerminalWait for the
// server. A leading (?i) reads as ignoreCase.
// Ports apps/p4/plugins/terminals/tool-wait.ts.

import (
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// MaxTimeoutS is the longest wait, in seconds.
const MaxTimeoutS = 120

// WaitArgs are a tool's wait arguments as the model passes them.
type WaitArgs struct {
	Wait       *string  // "quiet", "exit", "none"
	Match      *string  // regex pattern
	IgnoreCase *bool    // whether match ignores case
	Timeout    *float64 // seconds
}

// WaitDefault is what a tool waits for when its call says nothing.
type WaitDefault struct {
	Until    string // "quiet" or "none"
	TimeoutS float64
}

const inlineIgnoreCase = "(?i)"

// jsInlineFlagPattern rejects standalone inline flag groups (like (?s) or (?m))
// which JavaScript RegExp does not allow (except a leading (?i) stripped first).
var jsInlineFlagPattern = regexp.MustCompile(`\(\?[imsuxUy-]+\)`)

// BuildToolWait converts WaitArgs and fallback into a *TerminalWait (nil for "none"),
// validating any match regular expression up front.
func BuildToolWait(args WaitArgs, fallback WaitDefault) (*TerminalWait, error) {
	timeoutS := fallback.TimeoutS
	if args.Timeout != nil {
		timeoutS = *args.Timeout
	}
	timeoutMs := int(math.Round(timeoutS * 1000))
	if args.Match != nil {
		return matchWait(*args.Match, args.IgnoreCase != nil && *args.IgnoreCase, timeoutMs)
	}
	until := fallback.Until
	if args.Wait != nil {
		until = *args.Wait
	}
	switch until {
	case "none":
		return nil, nil
	case "quiet":
		return &TerminalWait{Until: "quiet", TimeoutMs: timeoutMs}, nil
	case "exit":
		return &TerminalWait{Until: "exit", TimeoutMs: timeoutMs}, nil
	default:
		return nil, data.Invalid("args", fmt.Sprintf("terminals: unknown wait %q", until))
	}
}

func matchWait(match string, ignoreCase bool, timeoutMs int) (*TerminalWait, error) {
	inline := strings.HasPrefix(match, inlineIgnoreCase)
	pattern := match
	if inline {
		pattern = match[len(inlineIgnoreCase):]
	}
	if pattern == "" {
		return nil, data.Invalid("args", "terminals: `match` has no pattern after `(?i)`")
	}
	if _, err := CompileMatchPattern(pattern, inline || ignoreCase); err != nil {
		return nil, data.Invalid("args", fmt.Sprintf("terminals: `match` is no JavaScript regular expression (%v); the call did nothing", err))
	}
	return &TerminalWait{
		Until:      "match",
		Pattern:    pattern,
		IgnoreCase: inline || ignoreCase,
		TimeoutMs:  timeoutMs,
	}, nil
}

// CompileMatchPattern compiles a match regular expression in multiline mode (and
// case-insensitive when ignoreCase is true), rejecting inline flag groups not
// valid in JavaScript RegExp.
func CompileMatchPattern(pattern string, ignoreCase bool) (*regexp.Regexp, error) {
	if jsInlineFlagPattern.MatchString(pattern) {
		return nil, fmt.Errorf("Invalid group")
	}
	flags := "(?m)"
	if ignoreCase {
		flags = "(?mi)"
	}
	return regexp.Compile(flags + pattern)
}
