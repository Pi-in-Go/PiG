package roamharness

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	cm "github.com/Pi-in-Go/PiG/codemode"
)

// MCPForm is the prefix of a namespace of a tool's own: an MCP server's, as pi names them
// (apps/p4/plugins/harness/tool-names.ts:36).
const MCPForm = "mcp__"

// AgentKind converts a declared dotted kebab-case name to agent form ("." -> "__", "-" -> "_")
// (apps/p4/src/api/v1/shared/agent-names.ts:12).
func AgentKind(name string) string {
	return strings.ReplaceAll(strings.ReplaceAll(name, ".", "__"), "-", "_")
}

// AgentTool converts a declared name and kebab-case verb to agent tool form:
// "<AgentKind(name)>__<verb with '-' as '_'>" (agent-names.ts:33).
func AgentTool(name, verb string) string {
	return AgentKind(name) + "__" + strings.ReplaceAll(verb, "-", "_")
}

var (
	agentPartRe = regexp.MustCompile(`^[a-z][a-z0-9]*(?:_[a-z0-9]+)*$`)
	agentFormRe = regexp.MustCompile(`^[a-z][a-z0-9]*(?:_[a-z0-9]+)*(?:__[a-z][a-z0-9]*(?:_[a-z0-9]+)*)+$`)
)

// KindOfAgent converts an agent form back to its declared dotted kebab-case name.
func KindOfAgent(form string) (base.KindName, bool) {
	if !agentFormRe.MatchString(form) {
		return "", false
	}
	return base.KindName(strings.ReplaceAll(strings.ReplaceAll(form, "__", "."), "_", "-")), true
}

// ToolOfAgent splits an agent tool name back into declared name and kebab-case verb.
func ToolOfAgent(tool string) (name, verb string, ok bool) {
	at := strings.LastIndex(tool, "__")
	if at < 0 {
		return "", "", false
	}
	k, kok := KindOfAgent(tool[:at])
	v := tool[at+2:]
	if !kok || !agentPartRe.MatchString(v) {
		return "", "", false
	}
	return string(k), strings.ReplaceAll(v, "_", "-"), true
}

// ToolNamingKind discriminates ToolNaming.
type ToolNamingKind string

const (
	ToolNamingFree  ToolNamingKind = "free"
	ToolNamingUnder ToolNamingKind = "under"
)

// ToolNaming specifies whom a tool's name is checked for: a direct/always-installed tool ("free"),
// or a part's tool behind code mode under Name ("under") (apps/p4/plugins/harness/tool-names.ts:14).
type ToolNaming struct {
	Kind ToolNamingKind
	Name string
}

// NamedNamespace describes a tool's own namespace.
type NamedNamespace struct {
	Name string
}

// NamedTool is a tool as its name is checked (apps/p4/plugins/harness/tool-names.ts:17).
type NamedTool struct {
	Name      string
	Namespace *NamedNamespace
}

// ToolNameRefusal returns why tool cannot be installed as naming asks, or "" if allowed
// (apps/p4/plugins/harness/tool-names.ts:20).
func ToolNameRefusal(tool NamedTool, naming ToolNaming) string {
	name := tool.Name
	if cm.ToCodemodeIdentifier(name) != name {
		return fmt.Sprintf("the tool name %s is no identifier a script can call as it is", name)
	}
	if naming.Kind == ToolNamingFree {
		return ""
	}
	if tool.Namespace != nil {
		own := tool.Namespace.Name
		if !strings.HasPrefix(own, MCPForm) {
			return fmt.Sprintf("the namespace %s of a tool's own is no MCP server's (%s<server>)", own, MCPForm)
		}
		if strings.HasPrefix(name, own+"__") {
			return ""
		}
		return fmt.Sprintf("the tool %s is not named under its own namespace %s (<namespace>__<tool>)", name, own)
	}
	if gotName, _, ok := ToolOfAgent(name); ok && gotName == naming.Name {
		return ""
	}
	return fmt.Sprintf("the tool %s is not named under %s's agent form (agentTool(name, verb))", name, naming.Name)
}

// VerbRefusal returns why verb (a kind's tool's name) is not a kebab-case verb of kind,
// or "" if valid (apps/p4/plugins/harness/tool-names.ts:42).
func VerbRefusal(kind, verb string) string {
	if _, gotVerb, ok := ToolOfAgent(AgentTool(kind, verb)); ok && gotVerb == verb {
		return ""
	}
	return fmt.Sprintf("%s is no kebab-case verb", verb)
}
