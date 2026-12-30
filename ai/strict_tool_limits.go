package ai

// Ports packages/ai/src/api/strict-tool-rejections.ts

import (
	"container/list"
	"slices"
	"strings"
	"sync"
)

// StrictToolRejectionReason is why Claude refused a request's strict tools, as recorded in a fallback diagnostic.
type StrictToolRejectionReason string

const (
	// StrictToolRejectionLimitsExceeded means the strict tools exceed Claude's limits.
	StrictToolRejectionLimitsExceeded StrictToolRejectionReason = "strict_tool_limits_exceeded"
	// StrictToolRejectionSchemaUnsupported means a strict tool schema has a keyword that is not part of JSON Schema, which Claude 5.6 and later reject.
	StrictToolRejectionSchemaUnsupported StrictToolRejectionReason = "strict_tool_schema_unsupported"
	// StrictToolRejectionSchemaEnforcementFailed means the reply stopped because Claude could not produce output matching a strict schema.
	StrictToolRejectionSchemaEnforcementFailed StrictToolRejectionReason = "schema_enforcement_failed"
)

// strictToolLimitErrorMessages are the messages Claude rejects a request with, on the Anthropic API and on Bedrock, when its strict
// tools exceed its limits. Observed limits: 20 strict tools, and 16 optional or union-typed parameters across all strict tools.
// Mirrors upstream STRICT_TOOL_LIMIT_ERROR_MESSAGES.
var strictToolLimitErrorMessages = []string{
	"The compiled grammar is too large",
	"Too many strict tools (",
	"Schemas contains too many parameters with union types (",
}

// strictToolSchemaErrorMessage matches Claude 5.6+ rejections of keywords outside JSON Schema in strict schemas.
const strictToolSchemaErrorMessage = "is not supported, because it is not a JSON Schema keyword"

// strictToolRejectionReason returns why a provider error message rejects the request's strict tools, or ("", false) for any other error.
// Mirrors upstream strictToolRejectionReason.
func strictToolRejectionReason(message string) (StrictToolRejectionReason, bool) {
	if slices.ContainsFunc(strictToolLimitErrorMessages, func(limitMessage string) bool { return strings.Contains(message, limitMessage) }) {
		return StrictToolRejectionLimitsExceeded, true
	}
	if strings.Contains(message, strictToolSchemaErrorMessage) {
		return StrictToolRejectionSchemaUnsupported, true
	}
	return "", false
}

// maxSessionsWithRejectedStrictTools is upstream MAX_SESSIONS_WITH_REJECTED_STRICT_TOOLS.
// upstream: packages/ai/src/api/strict-tool-rejections.ts:MAX_SESSIONS_WITH_REJECTED_STRICT_TOOLS
const maxSessionsWithRejectedStrictTools = 10_000

// strictToolRejectedSessions is upstream sessionsWithRejectedStrictTools: the sessions whose strict tools Claude rejected or could not
// follow, oldest first like a JavaScript Set. Their later requests send "prefer" tools non-strict right away: the tool set rarely changes
// between turns, so trying strict again would only repeat the failure, and switching back to strict later would rewrite the tool
// definitions and miss the prompt cache. Shared by the Anthropic and Bedrock providers, which run the same Claude checks.
var strictToolRejectedSessions = struct {
	mu    sync.Mutex
	set   map[string]*list.Element
	order *list.List
}{set: map[string]*list.Element{}, order: list.New()}

// markStrictToolsRejected records that Claude rejected a session's strict tools; it does nothing without a session. It keeps
// at most maxSessionsWithRejectedStrictTools sessions. Entries are normally freed by CleanupSessionResources when a session ends; the cap bounds
// memory for library users that never call it, and a dropped session just pays one more rejection.
func markStrictToolsRejected(sessionID string) {
	if sessionID == "" {
		return
	}
	sessions := &strictToolRejectedSessions
	sessions.mu.Lock()
	defer sessions.mu.Unlock()
	if _, ok := sessions.set[sessionID]; !ok {
		sessions.set[sessionID] = sessions.order.PushBack(sessionID)
	}
	if len(sessions.set) > maxSessionsWithRejectedStrictTools {
		oldest := sessions.order.Front()
		sessions.order.Remove(oldest)
		delete(sessions.set, oldest.Value.(string))
	}
}

// haveStrictToolsBeenRejected reports whether Claude rejected the strict tools of an earlier request of this session.
func haveStrictToolsBeenRejected(sessionID string) bool {
	if sessionID == "" {
		return false
	}
	sessions := &strictToolRejectedSessions
	sessions.mu.Lock()
	defer sessions.mu.Unlock()
	_, ok := sessions.set[sessionID]
	return ok
}

func init() {
	RegisterSessionResourceCleanup(func(sessionID string) {
		sessions := &strictToolRejectedSessions
		sessions.mu.Lock()
		defer sessions.mu.Unlock()
		if sessionID == "" {
			clear(sessions.set)
			sessions.order.Init()
			return
		}
		if element, ok := sessions.set[sessionID]; ok {
			sessions.order.Remove(element)
			delete(sessions.set, sessionID)
		}
	})
}
