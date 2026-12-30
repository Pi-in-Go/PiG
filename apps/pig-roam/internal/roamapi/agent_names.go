package roamapi

import (
	"regexp"
	"strings"
)

// Agent name conversions (apps/p4/src/api/v1/shared/agent-names.ts).
// "." is written "__" and "-" is written "_".

const agentPartPattern = `[a-z][a-z0-9]*(?:_[a-z0-9]+)*`

var (
	agentPartRegex = regexp.MustCompile(`^` + agentPartPattern + `$`)
	agentFormRegex = regexp.MustCompile(`^` + agentPartPattern + `(?:__` + agentPartPattern + `)+$`)
)

// AgentKind returns a declared name as agents read it: "." written "__", "-" written "_".
func AgentKind(name string) string {
	return strings.ReplaceAll(strings.ReplaceAll(name, ".", "__"), "-", "_")
}

// KindOfAgent converts an agent form back to a declared KindName, or returns ("", false)
// when form does not match the agent-form grammar.
func KindOfAgent(form string) (KindName, bool) {
	if !agentFormRegex.MatchString(form) {
		return "", false
	}
	decoded := strings.ReplaceAll(strings.ReplaceAll(form, "__", "."), "_", "-")
	return KindName(decoded), true
}

// AgentTool returns the tool name installed for verb (kebab-case) on name:
// <AgentKind(name)>__<verb with "-" written "_">.
func AgentTool(name, verb string) string {
	return AgentKind(name) + "__" + strings.ReplaceAll(verb, "-", "_")
}

// ToolOfAgent splits a tool name back into its declared name and kebab-case verb
// at its last "__". Returns ("", "", false) when tool is not a valid agent tool name.
func ToolOfAgent(tool string) (name string, verb string, ok bool) {
	at := strings.LastIndex(tool, "__")
	if at < 0 {
		return "", "", false
	}
	kind, validKind := KindOfAgent(tool[:at])
	rawVerb := tool[at+2:]
	if !validKind || !agentPartRegex.MatchString(rawVerb) {
		return "", "", false
	}
	return string(kind), strings.ReplaceAll(rawVerb, "_", "-"), true
}
