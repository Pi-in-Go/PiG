package terminals

// The Terminals pane's piece of the address (~side/pi.terminals.pane/<terminal>):
// the terminal shown, so a reload lands on it and Back returns to the one shown
// before. No piece: the session's newest running terminal.
// Ports apps/p4/plugins/terminals/terminal-route.ts.

// ParsedTerminalRoute is the parsed result of TerminalRouteParse:
// Valid=false indicates a malformed route; Terminal=nil with Valid=true means no segment (newest running).
type ParsedTerminalRoute struct {
	Terminal *TerminalId
	Valid    bool
}

// TerminalRouteParse parses address segments for the Terminals pane.
func TerminalRouteParse(segments []string) ParsedTerminalRoute {
	if len(segments) == 0 {
		return ParsedTerminalRoute{Terminal: nil, Valid: true}
	}
	if len(segments) > 1 || !IsValidTerminalId(segments[0]) {
		return ParsedTerminalRoute{Valid: false}
	}
	id := TerminalId(segments[0])
	return ParsedTerminalRoute{Terminal: &id, Valid: true}
}

// TerminalRouteFormat formats an optional TerminalId into address segments.
func TerminalRouteFormat(terminal *TerminalId) []string {
	if terminal == nil {
		return []string{}
	}
	return []string{string(*terminal)}
}
