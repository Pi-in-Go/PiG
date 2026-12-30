// Package roamsessions ports the 21 open non-UI TypeScript modules of upstream
// apps/p4/plugins/sessions:
//   - plugin.ts            -> plugin.go
//   - messages.ts          -> messages.go
//   - own.ts               -> own.go
//   - agent-things.ts      -> agent_things.go
//   - contract.web.ts      -> contract_web.go
//   - first-message-name.ts -> first_message_name.go
//   - image-size.ts        -> image_size.go
//   - move-work.ts         -> move_work.go
//   - naming.ts            -> naming.go
//   - pages.ts             -> pages.go
//   - place.ts             -> place.go
//   - presence.ts          -> presence.go
//   - recent.ts            -> recent.go
//   - session-agent.ts     -> session_agent.go
//   - session-tools.ts     -> session_tools.go
//   - session-worker.ts    -> session_worker.go
//   - start.ts             -> start.go
//   - status.ts            -> status.go
//   - stop.ts              -> stop.go
//   - time-ago.ts          -> time_ago.go
//   - tools.ts             -> tools.go
//
// It aligns its shared ID, model, location, and defaults types with
// internal/sessions, internal/base, and internal/harness while keeping
// upstream's `pi.sessions` plugin namespace and contract shapes. Browser UI
// components (`.tsx`) and stylesheets (`.module.css`) remain out of scope.
package roamsessions

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/sessions"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/durable"
)

// PluginName is the maker of the sessions plugin's names (`pi.sessions`).
// Upstream: apps/p4/plugins/sessions/plugin.ts.
const PluginName = "pi.sessions"

// PluginID builds a `pi.sessions.<short>` identifier (upstream `sessionsPlugin.id(short)`).
func PluginID(short string) string {
	return PluginName + "." + short
}

// Type aliases aligned with internal/base and internal/sessions.
type (
	SessionID         = base.SessionId
	WorkspaceID       = base.WorkspaceId
	ThingID           = base.ThingId
	PersonID          = base.PersonId
	MachineID         = base.ThingId
	ProviderID        = base.ThingId
	ViewID            = base.ViewId
	EpochMs           = base.EpochMs
	FolderPath        = base.FolderPath
	ConversationKey   = sessions.ConversationKey
	ModelID           = sessions.ModelID
	ThinkingLevel     = sessions.ThinkingLevel
	ModelChoice       = sessions.ModelChoice
	Location          = sessions.Location
	SessionDefaults   = sessions.SessionDefaults
	AgentThingID      = sessions.AgentThingID
	SessionDefaultsID = sessions.SessionDefaultsID
	RunState          = sessions.RunState
	ConversationInfo  = sessions.ConversationInfo
)

// Shared constants aligned with upstream apps/p4/plugins/sessions/contract.ts.
const (
	// NoTime is the zero epoch ms sentinel (upstream NO_TIME = 0).
	NoTime EpochMs = base.NoTime
	// MainConversation is the default root conversation key ("1").
	MainConversation ConversationKey = sessions.MainConversation
	// ReadAtMarkName is the per-person read mark name (`pi.sessions.read-at`).
	ReadAtMarkName = PluginName + ".read-at"
	// AgentKindName is the session agent thing kind name (`pi.sessions.agent`).
	AgentKindName = PluginName + ".agent"
	// SessionDefaultsKindName is the session defaults thing kind name (`pi.sessions.defaults`).
	SessionDefaultsKindName = PluginName + ".defaults"
	// SessionWorkspaceName is the session workspace kind name (`pi.sessions.session`).
	SessionWorkspaceName = PluginName + ".session"
	// RecentFoldersLimit is the maximum number of recent folders kept per person and machine.
	RecentFoldersLimit = 5
)

// FirstDefaults is the initial defaults value for a Pi's singleton Session defaults thing
// and the fallback when none is in effect.
var FirstDefaults = sessions.FirstDefaults

// ConversationIDOf parses a decimal ConversationKey into Durable's ConversationId.
func ConversationIDOf(key ConversationKey) (durable.ConversationId, error) {
	return sessions.ConversationIDOf(key)
}

func mustLocalContract(name string, decl contracts.LocalDeclaration) *contracts.Contract {
	c, err := contracts.Local(name, decl)
	if err != nil {
		panic(fmt.Sprintf("roamsessions: declare local contract %s: %v", name, err))
	}
	return c
}

func mustRemoteContract(name string, decl contracts.RemoteDeclaration) *contracts.Contract {
	c, err := contracts.Remote(name, decl)
	if err != nil {
		panic(fmt.Sprintf("roamsessions: declare remote contract %s: %v", name, err))
	}
	return c
}

func messageDataToJSON(m contracts.MessageData) *delta.JsonObject {
	params := m.Params
	if params == nil {
		params = []any{}
	}
	return delta.JsonObjectOf(
		"namespace", m.Namespace,
		"key", m.Key,
		"params", params,
	)
}

func invalidArgs(detail string, msg ...contracts.MessageData) error {
	if len(msg) > 0 {
		return data.Invalid(data.ReasonArgs, detail, messageDataToJSON(msg[0]))
	}
	return data.Invalid(data.ReasonArgs, detail)
}

func forbiddenErr(detail string, msg ...contracts.MessageData) error {
	if len(msg) > 0 {
		return data.Forbidden(detail, messageDataToJSON(msg[0]))
	}
	return data.Forbidden(detail)
}

func jsonStr(obj *delta.JsonObject, key string) string {
	if obj == nil {
		return ""
	}
	s, _ := obj.Value(key).(string)
	return s
}

func jsonInt64(obj *delta.JsonObject, key string) int64 {
	if obj == nil {
		return 0
	}
	switch n := obj.Value(key).(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case int32:
		return int64(n)
	case float64:
		return int64(n)
	case float32:
		return int64(n)
	default:
		return 0
	}
}
