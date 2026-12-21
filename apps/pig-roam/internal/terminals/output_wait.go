package terminals

// What the agents' calls wait for before they answer (TerminalWait): the output
// quiet for a while, the program's end, or the new output, as plain text,
// matching a pattern; at most a timeout each (a timeout is no error). Also
// ShellReady: waiting for a new shell's first prompt output.
// Ports apps/p4/plugins/terminals/output-wait.ts.

import (
	"context"
	"regexp"
	"time"
)

// Waited constants naming why a wait ended.
const (
	WaitedQuiet   = "quiet"
	WaitedExit    = "exit"
	WaitedMatch   = "match"
	WaitedTimeout = "timeout"
	WaitedClosed  = "closed"
)

const (
	defaultQuietMs = 500
	matchWindow    = 64 * 1024
	matchSettleMs  = 50
	shellReadyMs   = 5000
	shellSettleMs  = 150
)

// WaitFor waits on terminal as wait asks, for the output from from on; returns
// ctx.Err() if cancelled, or invalid regex error if wait.Pattern is malformed.
func WaitFor(ctx context.Context, terminal *RunningTerminal, from int, wait TerminalWait) (string, error) {
	var pattern *regexp.Regexp
	if wait.Until == "match" {
		compiled, err := CompileMatchPattern(wait.Pattern, wait.IgnoreCase)
		if err != nil {
			return "", err
		}
		pattern = compiled
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	matches := func() bool {
		if pattern == nil {
			return false
		}
		start := from
		if endMinus := terminal.Ring().End() - matchWindow; endMinus > start {
			start = endMinus
		}
		raw, _ := terminal.Ring().Since(start)
		return pattern.MatchString(PlainText(string(raw)))
	}

	if pattern != nil && matches() {
		return WaitedMatch, nil
	}

	timeoutDur := time.Duration(wait.TimeoutMs) * time.Millisecond
	timeoutTimer := time.NewTimer(timeoutDur)
	defer timeoutTimer.Stop()

	quietDur := defaultQuietMs * time.Millisecond
	if wait.QuietMs != nil {
		quietDur = time.Duration(*wait.QuietMs) * time.Millisecond
	}

	var quietTimer *time.Timer
	var quietCh <-chan time.Time
	var checkTimer *time.Timer
	var checkCh <-chan time.Time
	defer func() {
		if quietTimer != nil {
			quietTimer.Stop()
		}
		if checkTimer != nil {
			checkTimer.Stop()
		}
	}()

	poke := make(chan struct{}, 1)
	unwatch := terminal.Watch(func() {
		select {
		case poke <- struct{}{}:
		default:
		}
	})
	defer unwatch()

	onChanged := func() (string, bool) {
		if terminal.Closed() {
			if pattern != nil && matches() {
				return WaitedMatch, true
			}
			return WaitedClosed, true
		}
		if terminal.Ended() {
			if pattern != nil && matches() {
				return WaitedMatch, true
			}
			return WaitedExit, true
		}
		if wait.Until == "quiet" {
			if quietTimer != nil {
				quietTimer.Stop()
			}
			quietTimer = time.NewTimer(quietDur)
			quietCh = quietTimer.C
		} else if pattern != nil && checkTimer == nil {
			checkTimer = time.NewTimer(matchSettleMs * time.Millisecond)
			checkCh = checkTimer.C
		}
		return "", false
	}

	if res, done := onChanged(); done {
		return res, nil
	}

	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-timeoutTimer.C:
			return WaitedTimeout, nil
		case <-quietCh:
			return WaitedQuiet, nil
		case <-checkCh:
			checkTimer = nil
			checkCh = nil
			if matches() {
				return WaitedMatch, nil
			}
		case <-poke:
			if res, done := onChanged(); done {
				return res, nil
			}
		}
	}
}

// ShellReady waits until terminal's shell prints its first output and pauses,
// ends, closes, or shellReadyMs elapses (or ctx is cancelled).
func ShellReady(ctx context.Context, terminal *RunningTerminal) {
	if terminal.Closed() || terminal.Ended() {
		return
	}
	timeoutTimer := time.NewTimer(shellReadyMs * time.Millisecond)
	defer timeoutTimer.Stop()

	var settleTimer *time.Timer
	var settleCh <-chan time.Time
	defer func() {
		if settleTimer != nil {
			settleTimer.Stop()
		}
	}()

	poke := make(chan struct{}, 1)
	unwatch := terminal.Watch(func() {
		select {
		case poke <- struct{}{}:
		default:
		}
	})
	defer unwatch()

	check := func() bool {
		if terminal.Closed() || terminal.Ended() {
			return true
		}
		if terminal.Ring().End() > 0 {
			if settleTimer != nil {
				settleTimer.Stop()
			}
			settleTimer = time.NewTimer(shellSettleMs * time.Millisecond)
			settleCh = settleTimer.C
		}
		return false
	}

	if check() {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-timeoutTimer.C:
			return
		case <-settleCh:
			return
		case <-poke:
			if check() {
				return
			}
		}
	}
}
