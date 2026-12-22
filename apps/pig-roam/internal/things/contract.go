// Package things ports upstream apps/p4/plugins/things server-side core:
// kinds & interfaces declaration/evolution, SQLite store, World access/ticks/tree engine,
// and remote contract handlers.
package things

import (
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Core constants ported from apps/p4/plugins/things/contract.ts:43-55,204-230.
const (
	// ThingsPlugin is the things plugin's declared name (apps/p4/plugins/things/contract.ts:43).
	ThingsPlugin = "p4.things"

	// WorkspaceKindName is the Workspace contract's name: the kind a workspace's own tick rows are of
	// (apps/p4/plugins/things/contract.ts:46).
	WorkspaceKindName = "p4.things.workspace"

	// NoKind names none where a kind name is asked (apps/p4/plugins/things/contract.ts:49).
	NoKind = ""

	// Reserved is the prefix of the things layer's reserved names (apps/p4/plugins/things/contract.ts:52).
	Reserved = "@"

	// NoGroup is an invite's group when it joins none (apps/p4/plugins/things/contract.ts:208).
	NoGroup = ""

	// NoPerson is an invite's redeemedBy while no new person waits on it (apps/p4/plugins/things/contract.ts:211).
	NoPerson = ""

	// NoParent is Pi's line's parent: above the root (apps/p4/plugins/things/tables.ts:163).
	NoParent = ""

	// NoView is a thing's or workspace's own default view when it has none (apps/p4/plugins/things/tables.ts:59).
	NoView = ""

	// NotArchived is a live row's archivedAt value (apps/p4/plugins/things/tables.ts:62).
	NotArchived int64 = 0

	// EveryoneKey is the party key for everyone present (apps/p4/plugins/things/contract.ts:214).
	EveryoneKey = "everyone"

	// AgentsKey is the party key for all session agents (apps/p4/plugins/things/contract.ts:215).
	AgentsKey = "agents"

	// AgentsCallerKey is the Agents party's caller key (apps/p4/plugins/things/contract.ts:221).
	AgentsCallerKey = "agents"
)

// TickFor describes whom a tick can be given: agents, people, or all (apps/p4/plugins/things/contract.ts:55).
type TickFor string

const (
	TickForAgents TickFor = "agents"
	TickForPeople TickFor = "people"
	TickForAll    TickFor = "all"
)

// Valid reports whether f is one of "agents", "people", or "all".
func (f TickFor) Valid() bool {
	return f == TickForAgents || f == TickForPeople || f == TickForAll
}

// Attention describes what a row asks of its viewers (apps/p4/plugins/things/contract.ts:227).
type Attention string

const (
	AttentionNone     Attention = "none"
	AttentionWorking  Attention = "working"
	AttentionNeedsYou Attention = "needs-you"
	AttentionFailed   Attention = "failed"
)

// AttentionValues lists all valid attention values in upstream order.
var AttentionValues = []Attention{
	AttentionNone,
	AttentionWorking,
	AttentionNeedsYou,
	AttentionFailed,
}

// Valid reports whether a is a valid Attention value.
func (a Attention) Valid() bool {
	switch a {
	case AttentionNone, AttentionWorking, AttentionNeedsYou, AttentionFailed:
		return true
	default:
		return false
	}
}

// PluginOfName returns the plugin that declared name: everything before its last dot
// (apps/p4/plugins/things/contract.ts:73).
func PluginOfName(name string) string {
	idx := strings.LastIndex(name, ".")
	if idx < 0 {
		return ""
	}
	return name[:idx]
}

// Source represents who wrote or made something (apps/p4/plugins/things/contract.ts:95).
type Source struct {
	Kind    string `json:"kind"`              // "person", "agent", "manual", "thing", "provider", "plugin"
	Person  string `json:"person,omitempty"`  // kind == "person"
	Session string `json:"session,omitempty"` // kind == "agent"
	Thing   string `json:"thing,omitempty"`   // kind == "thing"
	Name    string `json:"name,omitempty"`    // kind == "provider"
	Plugin  string `json:"plugin,omitempty"`  // kind == "plugin"
}

// Common Source constructors.
func PersonSource(person string) Source { return Source{Kind: "person", Person: person} }
func AgentSource(session string) Source { return Source{Kind: "agent", Session: session} }
func ManualSource() Source              { return Source{Kind: "manual"} }
func ThingSource(thing string) Source   { return Source{Kind: "thing", Thing: thing} }
func ProviderSource(name string) Source { return Source{Kind: "provider", Name: name} }
func PluginSource(plugin string) Source { return Source{Kind: "plugin", Plugin: plugin} }
func ThingsPluginSource() Source        { return PluginSource(ThingsPlugin) }

// IsCleanupSource reports whether s is an automated source whose rows cleanup takes back
// (apps/p4/plugins/things/contract.ts:85).
func (s Source) IsCleanupSource() bool {
	return s.Kind == "thing" || s.Kind == "provider" || s.Kind == "plugin"
}

// TakenByRemoveMember reports whether a membership row of source is removed by Group.removeMember:
// every source except provider and thing (apps/p4/plugins/things/contract.ts:111).
func TakenByRemoveMember(source Source) bool {
	return source.Kind != "provider" && source.Kind != "thing"
}

// SourceKey returns the canonical text key for source (apps/p4/plugins/things/contract.ts:285).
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
	case "manual":
		return "manual"
	default:
		return s.Kind
	}
}

// Party represents whom a grant or membership names (apps/p4/plugins/things/contract.ts:119).
type Party struct {
	Kind    string `json:"kind"`              // "everyone", "agents", "person", "group", "agent"
	Person  string `json:"person,omitempty"`  // kind == "person"
	Group   string `json:"group,omitempty"`   // kind == "group"
	Session string `json:"session,omitempty"` // kind == "agent"
}

// Common Party constructors.
func EveryoneParty() Party            { return Party{Kind: "everyone"} }
func AgentsParty() Party              { return Party{Kind: "agents"} }
func PersonParty(person string) Party { return Party{Kind: "person", Person: person} }
func GroupParty(group string) Party   { return Party{Kind: "group", Group: group} }
func AgentParty(session string) Party { return Party{Kind: "agent", Session: session} }

// PartyKey returns the canonical text key for party (apps/p4/plugins/things/contract.ts:248).
func PartyKey(p Party) string {
	switch p.Kind {
	case "everyone":
		return EveryoneKey
	case "agents":
		return AgentsKey
	case "person":
		return "person/" + p.Person
	case "group":
		return "group/" + p.Group
	case "agent":
		return "agent/" + p.Session
	default:
		return p.Kind
	}
}

// PartyOf is the inverse of PartyKey (apps/p4/plugins/things/contract.ts:265).
func PartyOf(key string) Party {
	if key == EveryoneKey {
		return EveryoneParty()
	}
	if key == AgentsKey {
		return AgentsParty()
	}
	kind, id, ok := strings.Cut(key, "/")
	if !ok {
		return Party{Kind: key}
	}
	switch kind {
	case "person":
		return PersonParty(id)
	case "group":
		return GroupParty(id)
	default:
		return AgentParty(id)
	}
}

// Item represents what a switch is about: a thing or a party (apps/p4/plugins/things/contract.ts:131).
type Item struct {
	Kind  string `json:"kind"`            // "thing", "party"
	Thing string `json:"thing,omitempty"` // kind == "thing"
	Party *Party `json:"party,omitempty"` // kind == "party"
}

// ThingItem constructs a thing switch item.
func ThingItem(thing string) Item { return Item{Kind: "thing", Thing: thing} }

// PartyItem constructs a party switch item.
func PartyItem(party Party) Item { return Item{Kind: "party", Party: &party} }

const thingItemPrefix = "thing/"

// ItemKey returns the canonical key for item (apps/p4/plugins/things/contract.ts:311).
func ItemKey(item Item) string {
	if item.Kind == "thing" {
		return ThingItemKey(item.Thing)
	}
	if item.Party == nil {
		return ""
	}
	return PartyItemKey(PartyKey(*item.Party))
}

// ThingItemKey returns the item key of a thing (apps/p4/plugins/things/contract.ts:316).
func ThingItemKey(thing string) string { return thingItemPrefix + thing }

// PartyItemKey returns the item key of a party key (apps/p4/plugins/things/contract.ts:321).
func PartyItemKey(key string) string { return key }

// ItemPartyKey returns the party key of an item key naming a party (apps/p4/plugins/things/contract.ts:326).
func ItemPartyKey(key string) string { return key }

// NamesParty reports whether item key names a party, not a thing (apps/p4/plugins/things/contract.ts:331).
func NamesParty(key string) bool { return !strings.HasPrefix(key, thingItemPrefix) }

// ManagedBy represents who changes a group's members (apps/p4/plugins/things/contract.ts:140).
type ManagedBy struct {
	Kind      string `json:"kind"`                // "people", "workspace", "thing", "provider", "plugin"
	Workspace string `json:"workspace,omitempty"` // kind == "workspace"
	Thing     string `json:"thing,omitempty"`     // kind == "thing"
	Name      string `json:"name,omitempty"`      // kind == "provider"
	Plugin    string `json:"plugin,omitempty"`    // kind == "plugin"
}

// Common ManagedBy constructors.
func ManagedByPeople() ManagedBy              { return ManagedBy{Kind: "people"} }
func ManagedByWorkspace(ws string) ManagedBy  { return ManagedBy{Kind: "workspace", Workspace: ws} }
func ManagedByThing(thing string) ManagedBy   { return ManagedBy{Kind: "thing", Thing: thing} }
func ManagedByProvider(name string) ManagedBy { return ManagedBy{Kind: "provider", Name: name} }
func ManagedByPlugin(plugin string) ManagedBy { return ManagedBy{Kind: "plugin", Plugin: plugin} }

// ManagedByKey returns the canonical key for ManagedBy (apps/p4/plugins/things/contract.ts:336).
func ManagedByKey(by ManagedBy) string {
	switch by.Kind {
	case "people":
		return "people"
	case "workspace":
		return "workspace/" + by.Workspace
	case "thing":
		return "thing/" + by.Thing
	case "provider":
		return "provider/" + by.Name
	case "plugin":
		return "plugin/" + by.Plugin
	default:
		return by.Kind
	}
}

// ManagedByOf is the inverse of ManagedByKey (apps/p4/plugins/things/contract.ts:348).
func ManagedByOf(key string) ManagedBy {
	if key == "people" {
		return ManagedByPeople()
	}
	kind, id, ok := strings.Cut(key, "/")
	if !ok {
		return ManagedBy{Kind: key}
	}
	switch kind {
	case "workspace":
		return ManagedByWorkspace(id)
	case "thing":
		return ManagedByThing(id)
	case "provider":
		return ManagedByProvider(id)
	default:
		return ManagedByPlugin(id)
	}
}

// Caller represents who calls a thing's object (apps/p4/plugins/things/contract.ts:155).
type Caller struct {
	Kind    string `json:"kind"`              // "person", "agent", "server"
	Person  string `json:"person,omitempty"`  // kind == "person"
	Session string `json:"session,omitempty"` // kind == "agent"
}

// Common Caller constructors.
func PersonCaller(person string) Caller { return Caller{Kind: "person", Person: person} }
func AgentCaller(session string) Caller { return Caller{Kind: "agent", Session: session} }
func ServerCaller() Caller              { return Caller{Kind: "server"} }
func AgentsCaller() Caller              { return Caller{Kind: "agents"} }

// CallerKeyOf returns the canonical caller key: "person:<id>", "worker:<session>", or "server"
// (apps/p4/plugins/things/contract.ts:168).
func CallerKeyOf(c Caller) string {
	switch c.Kind {
	case "person":
		return "person:" + c.Person
	case "agent":
		return "worker:" + c.Session
	case "server":
		return "server"
	default:
		return c.Kind
	}
}

// CallerOfKey parses a caller key back into a Caller.
func CallerOfKey(key string) (Caller, error) {
	if key == "server" {
		return ServerCaller(), nil
	}
	if id, ok := strings.CutPrefix(key, "person:"); ok {
		return PersonCaller(id), nil
	}
	if id, ok := strings.CutPrefix(key, "worker:"); ok {
		return AgentCaller(id), nil
	}
	return Caller{}, fmt.Errorf("things: invalid caller key %q", key)
}

// PathOf returns the workspace IDs in pathText from the root down (apps/p4/plugins/things/tables.ts:166).
// Each ID in pathText is followed by "/".
func PathOf(pathText string) []string {
	if pathText == "" {
		return nil
	}
	parts := strings.Split(pathText, "/")
	if len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// ThingParams are the params of every thing's remote contract (apps/p4/plugins/things/contract.ts:205).
var ThingParams = contracts.Params{
	contracts.Prop("workspace", contracts.Str()),
	contracts.Prop("thing", contracts.Str()),
}

// ThingAdmissionSchema is the admission schema of every thing's remote contract
// (apps/p4/plugins/things/contract.ts:202).
var ThingAdmissionSchema = contracts.Obj(
	contracts.Prop("caller", contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("person")), contracts.Prop("person", contracts.Str())),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("agent")), contracts.Prop("session", contracts.Str())),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("server"))),
	})),
	contracts.Prop("name", contracts.Str()),
)
