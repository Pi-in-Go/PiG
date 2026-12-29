// Package roamthings ports the remaining non-React TypeScript modules of upstream
// apps/p4/src/things/ and apps/p4/plugins/things/ under the pi.things namespace:
// rungs, rung tables, role walks, thing-side access, caches, filed-below indexes,
// binding/interface negotiation, kind forms, row facts, line infos, pending makes,
// workspace removal and person sign-out jobs, thing records, thing values, thing
// references, server entity objects (OwnerAccess, DefaultApp, Me, Person, Group,
// Workspace, Things, People, list objects), computed list rows, list watches,
// archived lists, role places, move options/read, one-per-place & override states,
// page registries, page/view host logic, web contract tokens, and plugin helpers
// (add-offers, invite-preview, page-messages, share-order, share, debounced).
//
// React-only hooks (use-move.ts, use-opens-with.ts, use-view-order.ts) and UI
// components (.tsx/.css) stay out of scope.
package roamthings

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// PluginName is the things layer's declared plugin name (`pi.things`).
// Upstream: apps/p4/src/things/plugin.ts, apps/p4/plugins/things/plugin.ts.
const PluginName = "pi.things"

// PluginID builds a `pi.things.<short>` name.
// Upstream: apps/p4/src/things/plugin.ts (`thingsPlugin.id`).
func PluginID(short string) string {
	return PluginName + "." + short
}

// Core constants aligned with apps/p4/src/things/contract.ts and tables.ts.
const (
	NoKind          = things.NoKind
	NoParent        = things.NoParent
	NoView          = things.NoView
	NotArchived     = things.NotArchived
	PiWorkspace     = ""
	AgentKeyPrefix  = "agent/"
	PersonKeyPrefix = "person/"
	GroupKeyPrefix  = "group/"
	InvitePath      = "/invite"
	SecretsOwner    = "pi.secrets"
)

// ErrorCode identifies structured errors returned by the things layer.
type ErrorCode string

const (
	CodeForbidden        ErrorCode = "forbidden"
	CodeInvalid          ErrorCode = "invalid"
	CodeUnavailable      ErrorCode = "unavailable"
	CodeReleased         ErrorCode = "released"
	CodeContractMismatch ErrorCode = "contract_mismatch"
)

// Error is a structured error matching Chord's ChordError / forbidden / invalid helpers.
type Error struct {
	Code    ErrorCode
	Message string
	Text    *contracts.MessageData
	Cause   error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// IsCode reports whether err is (or wraps) a *Error with the given code.
func IsCode(err error, code ErrorCode) bool {
	var te *Error
	return errors.As(err, &te) && te.Code == code
}

func newForbidden(detail string, msg ...contracts.MessageData) *Error {
	e := &Error{Code: CodeForbidden, Message: detail}
	if len(msg) > 0 {
		m := msg[0]
		e.Text = &m
	}
	return e
}

func newInvalid(detail string, msg ...contracts.MessageData) *Error {
	e := &Error{Code: CodeInvalid, Message: detail}
	if len(msg) > 0 {
		m := msg[0]
		e.Text = &m
	}
	return e
}

func newChordError(code ErrorCode, detail string) *Error {
	return &Error{Code: code, Message: detail}
}

// PluginError is a structured refusal naming a code, message, and JSON details
// (upstream @earendil-works/p4/v1 PluginError, used by binding.ts and thing-as.ts).
type PluginError struct {
	Code    string
	Message string
	Details map[string]any
}

func (e *PluginError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// IsPluginError extracts *PluginError from err if present.
func IsPluginError(err error) (*PluginError, bool) {
	var pe *PluginError
	if errors.As(err, &pe) {
		return pe, true
	}
	return nil, false
}

// SystemRowKind identifies which kind of system role row was written.
// Upstream: apps/p4/src/things/contract.ts (`SystemRow`).
type SystemRowKind string

const (
	SystemRowOwner     SystemRowKind = "owner"
	SystemRowMaker     SystemRowKind = "maker"
	SystemRowOwnAgents SystemRowKind = "own-agents"
)

// Source represents who wrote or made something in the pi.things layer, extending
// internal/things.Source with `system` and `invite` kinds used by role-rows and list-rows.
type Source struct {
	Kind    string        `json:"kind"` // "person", "agent", "manual", "thing", "provider", "plugin", "system", "invite"
	Person  string        `json:"person,omitempty"`
	Session string        `json:"session,omitempty"`
	Thing   string        `json:"thing,omitempty"`
	Name    string        `json:"name,omitempty"`
	Plugin  string        `json:"plugin,omitempty"`
	As      SystemRowKind `json:"as,omitempty"`     // kind == "system"
	Invite  string        `json:"invite,omitempty"` // kind == "invite"
}

// SourceKey returns the canonical text key for s.
func SourceKey(s Source) string {
	switch s.Kind {
	case "person":
		return "person/" + s.Person
	case "agent":
		return "agent/" + s.Session
	case "thing":
		return "thing/" + s.Thing
	case "provider":
		return "provider/" + s.Name
	case "plugin":
		return "plugin/" + s.Plugin
	case "system":
		return "system/" + string(s.As)
	case "invite":
		return "invite/" + s.Invite
	case "manual":
		return "manual"
	default:
		return s.Kind
	}
}

// Principal represents a caller principal in the server objects (`person`, `worker`, `server`).
type Principal struct {
	Kind    string // "person", "worker", "server"
	Person  string
	Name    string
	Session string
}

// CallerKeyOfPrincipal returns the canonical caller key ("person:<id>", "worker:<session>", or "server")
// aligned with internal/things.CallerKeyOf.
func CallerKeyOfPrincipal(p Principal) string {
	return things.CallerKeyOf(CallerOfPrincipal(p))
}

// CallerOfPrincipal maps a Principal to a things.Caller.
func CallerOfPrincipal(p Principal) things.Caller {
	switch p.Kind {
	case "person":
		return things.PersonCaller(p.Person)
	case "worker":
		return things.AgentCaller(p.Session)
	default:
		return things.ServerCaller()
	}
}

// ActorOfPrincipal returns the Source representing who performed an action.
func ActorOfPrincipal(p Principal) Source {
	switch p.Kind {
	case "person":
		return Source{Kind: "person", Person: p.Person}
	case "worker":
		return Source{Kind: "agent", Session: p.Session}
	default:
		return Source{Kind: "plugin", Plugin: PluginName}
	}
}

// SourceOfPrincipal returns the role-row source for a manual/server action.
func SourceOfPrincipal(p Principal) Source {
	if p.Kind == "server" {
		return Source{Kind: "plugin", Plugin: PluginName}
	}
	return Source{Kind: "manual"}
}

// SessionOfAgent extracts the session workspace ID from an `agent/<session>` party key.
func SessionOfAgent(partyKey string) string {
	return strings.TrimPrefix(partyKey, AgentKeyPrefix)
}

// AgentKeysOf converts workspace/session IDs into `agent/<session>` party keys.
func AgentKeysOf(sessions []string) []string {
	out := make([]string, len(sessions))
	for i, s := range sessions {
		out[i] = AgentKeyPrefix + s
	}
	return out
}

// OpensWith describes what a workspace opens with: a view or an app (nil means none).
// Upstream: apps/p4/src/things/contract.ts (`OpensWith`).
type OpensWith struct {
	Kind string `json:"kind"` // "view" | "app"
	View string `json:"view,omitempty"`
	App  string `json:"app,omitempty"`
}

// OpensWithOf derives OpensWith from a workspace's stored view and opensApp fields.
func OpensWithOf(view, opensApp string) *OpensWith {
	if opensApp != "" {
		return &OpensWith{Kind: "app", App: opensApp}
	}
	if view != "" {
		return &OpensWith{Kind: "view", View: view}
	}
	return nil
}

// PageMessageCatalog is the exported alias of the things plugin's page messages catalog.
// Upstream: apps/p4/plugins/things/contract.ts (`export { page as messages }`).
var PageMessageCatalog = PageMessages
