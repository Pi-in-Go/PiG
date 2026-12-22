package ssh

import (
	"errors"
	"regexp"
	"strings"
)

var (
	rePermissionDenied = regexp.MustCompile(`Permission denied \(([^)]*)\)`)
	reHostKeyChanged   = regexp.MustCompile(`(?i)IDENTIFICATION HAS CHANGED|host key of .* changed`)
	reHostKeyUnknown   = regexp.MustCompile(`(?i)Host key verification failed|not trusted yet|No .* host key is known`)
	reNoSuchHost       = regexp.MustCompile(`(?i)Could not resolve hostname|nodename nor servname|Name or service not known|no such host`)
	reConnRefused      = regexp.MustCompile(`(?i)Connection refused`)
	reTimedOut         = regexp.MustCompile(`(?i)timed out|i/o timeout`)
	reNoDaemon         = regexp.MustCompile(`no pi-env daemon for (\S+)`)
	reNoAgent          = regexp.MustCompile(`ssh-agent is not available`)
)

// ProblemOf translates a connection or preparation error into a user-facing Problem.
// Upstream: apps/p4/plugins/ssh/problems.ts:11-38 (`problemOf`).
func ProblemOf(err error) Problem {
	text := ""
	if err != nil {
		text = err.Error()
	}
	return Problem{
		Message: problemMessageOf(err, text),
		Details: strings.TrimSpace(text),
	}
}

func problemMessageOf(err error, text string) MessageData {
	var domainErr *Error
	if errors.As(err, &domainErr) && domainErr.Message != nil {
		return *domainErr.Message
	}
	var bgErr *MasterBackgroundedError
	if errors.As(err, &bgErr) {
		return Message("backgrounded")
	}
	if m := rePermissionDenied.FindStringSubmatch(text); m != nil {
		methods := strings.Join(strings.Split(m[1], ","), ", ")
		return Message("signInRefused", methods)
	}
	if reHostKeyChanged.MatchString(text) {
		return Message("hostKeyChanged")
	}
	if reHostKeyUnknown.MatchString(text) {
		return Message("hostKeyUnknown")
	}
	if reNoSuchHost.MatchString(text) {
		return Message("noSuchHost")
	}
	if reConnRefused.MatchString(text) {
		return Message("refused")
	}
	if reTimedOut.MatchString(text) {
		return Message("timedOut")
	}
	if m := reNoDaemon.FindStringSubmatch(text); m != nil {
		return Message("noDaemon", m[1])
	}
	if reNoAgent.MatchString(text) {
		return Message("noAgent")
	}
	return Message("connectFailed")
}
