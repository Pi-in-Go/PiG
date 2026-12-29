package roamsessions

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/sessions"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// The sessions plugin's own contracts and schemas shared across its facets,
// plus the session remote contracts referenced by presence, session-worker, and start.
// Upstream: apps/p4/plugins/sessions/own.ts and contract.ts.

// FirstHere is how many people a presence names by name (`SessionPresence.first`).
// Upstream: apps/p4/plugins/sessions/contract.ts (`FIRST_HERE = 4`).
const FirstHere = 4

// PresentPerson is a person who has a session open now: their id and name.
// Upstream: apps/p4/plugins/sessions/contract.ts (`PresentPerson`).
type PresentPerson struct {
	Person PersonID `json:"person"`
	Name   string   `json:"name"`
}

func (p PresentPerson) toJSON() *delta.JsonObject {
	return delta.JsonObjectOf("person", string(p.Person), "name", p.Name)
}

// ParsePresentPerson decodes a PresentPerson from its Chord JSON object.
func ParsePresentPerson(v delta.JsonValue) PresentPerson {
	obj, _ := v.(*delta.JsonObject)
	if obj == nil {
		return PresentPerson{}
	}
	return PresentPerson{
		Person: PersonID(jsonStr(obj, "person")),
		Name:   jsonStr(obj, "name"),
	}
}

// GivenThing is one thing the session's agent party is given: its id, kind,
// the interface its kind implements, and how far above it lives.
// Upstream: apps/p4/plugins/sessions/own.ts (`GivenThing`).
type GivenThing struct {
	Thing      ThingID `json:"thing"`
	Kind       string  `json:"kind"`
	Implements string  `json:"implements"`
	Depth      int     `json:"depth"`
}

func (g GivenThing) toJSON() *delta.JsonObject {
	return delta.JsonObjectOf(
		"thing", string(g.Thing),
		"kind", g.Kind,
		"implements", g.Implements,
		"depth", g.Depth,
	)
}

// ParseGivenThing decodes a GivenThing from its Chord JSON object.
func ParseGivenThing(v delta.JsonValue) GivenThing {
	obj, _ := v.(*delta.JsonObject)
	if obj == nil {
		return GivenThing{}
	}
	return GivenThing{
		Thing:      ThingID(jsonStr(obj, "thing")),
		Kind:       jsonStr(obj, "kind"),
		Implements: jsonStr(obj, "implements"),
		Depth:      int(jsonInt64(obj, "depth")),
	}
}

// FollowedSettings is the session's settings the worker follows: its main
// conversation, and the model and location new top-level conversations get.
// Upstream: apps/p4/plugins/sessions/own.ts (`FollowedSettings`).
type FollowedSettings struct {
	Main     ConversationKey `json:"main"`
	Model    *ModelChoice    `json:"model"`
	Location *Location       `json:"location"`
}

// OwnAgentReportAnswerKind discriminates OwnAgent's ReportAnswer union.
type OwnAgentReportAnswer struct {
	Kind string `json:"kind"` // "applied" | "sendWhole" | "behind" | "stale" | "gone"
	Seq  int    `json:"seq,omitempty"`
}

func emptyAdmissionSchema() *contracts.Schema {
	s := contracts.Obj()
	return &s
}

// Schemas matching upstream apps/p4/plugins/sessions/own.ts and contract.ts.
var (
	// ToolsAllowlistSchema matches upstream ToolsAllowlist (array of tool/namespace strings).
	ToolsAllowlistSchema = contracts.Arr(contracts.Str())

	// ReplySchema matches upstream ReplySchema (JSON Schema of an object).
	ReplySchema = contracts.Map(contracts.Unknown())

	// ConversationSettingSchema matches upstream contract.ts v4 ConversationSetting.
	ConversationSettingSchema = contracts.Obj(
		contracts.Prop("conversation", sessions.ConversationKeySchema),
		contracts.Prop("model", contracts.Opt(sessions.ModelChoiceOrNullSchema)),
		contracts.Prop("location", contracts.Opt(sessions.LocationOrNullSchema)),
		contracts.Prop("compaction", contracts.Opt(sessions.CompactionOrNullSchema)),
		contracts.Prop("tools", contracts.Opt(contracts.Union([]contracts.Schema{ToolsAllowlistSchema, contracts.Nul()}))),
		contracts.Prop("name", contracts.Opt(contracts.Str(contracts.Min(1), contracts.Max(200)))),
		contracts.Prop("forkedAt", contracts.Opt(contracts.Int(contracts.Min(1)))),
		contracts.Prop("reply", contracts.Opt(ReplySchema)),
	)

	// WholeReportSchema matches upstream own.ts WholeReport.
	WholeReportSchema = sessions.WholeReportSchema

	// ChangesReportSchema matches upstream own.ts ChangesReport.
	ChangesReportSchema = sessions.ChangesReportSchema

	// ReportSchema matches upstream own.ts Report.
	ReportSchema = sessions.ReportSchema

	// ReportAnswerSchema matches upstream own.ts ReportAnswer.
	ReportAnswerSchema = sessions.ReportAnswerSchema

	// FollowedSettingsSchema matches upstream own.ts FollowedSettings (includes `main`).
	FollowedSettingsSchema = contracts.Obj(
		contracts.Prop("main", sessions.ConversationKeySchema),
		contracts.Prop("model", sessions.ModelChoiceOrNullSchema),
		contracts.Prop("location", sessions.LocationOrNullSchema),
	)

	// GivenThingSchema matches upstream own.ts GivenThing.
	GivenThingSchema = contracts.Obj(
		contracts.Prop("thing", sessions.ThingIDSchema),
		contracts.Prop("kind", contracts.Str()),
		contracts.Prop("implements", contracts.Str()),
		contracts.Prop("depth", contracts.Int(contracts.Min(0))),
	)

	// PresentPersonSchema matches upstream contract.ts PresentPerson.
	PresentPersonSchema = contracts.Obj(
		contracts.Prop("person", contracts.Str(contracts.Min(1), contracts.Max(200))),
		contracts.Prop("name", contracts.Str()),
	)
)

// OwnAgent is `pi.sessions.own-agent` v3 on the server.
// Upstream: apps/p4/plugins/sessions/own.ts (`OwnAgent`).
var OwnAgent = mustRemoteContract(PluginID("own-agent"), contracts.RemoteDeclaration{
	Version: 3,
	Params: contracts.Params{
		contracts.Prop("session", sessions.SessionIDSchema),
	},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
		return base.ServerAddress(), nil
	},
	Admission: emptyAdmissionSchema(),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("settings", contracts.Union([]contracts.Schema{FollowedSettingsSchema, contracts.Nul()})),
		contracts.StateEntry("choices", contracts.ListOf(ConversationSettingSchema)),
		contracts.StateEntry("archived", contracts.ListOf(sessions.ConversationInfoSchema)),
		contracts.StateEntry("naming", contracts.Bool()),
	},
	Methods: []contracts.RemoteMethodEntry{
		contracts.Meth("report", contracts.NewMethod(ReportSchema, ReportAnswerSchema)),
		contracts.Meth("name", contracts.NewMethod(contracts.Obj(
			contracts.Prop("name", contracts.Str(contracts.Max(200))),
		))),
	},
})

// AgentThings is `pi.sessions.agent-things` v1 on the server: what session's
// agent party is given there, nearest last (by depth, then id), for its worker only.
// Upstream: apps/p4/plugins/sessions/own.ts (`AgentThings`).
var AgentThings = mustRemoteContract(PluginID("agent-things"), contracts.RemoteDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("session", sessions.SessionIDSchema),
	},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
		return base.ServerAddress(), nil
	},
	Admission: emptyAdmissionSchema(),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("things", contracts.Arr(GivenThingSchema)),
	},
})

// RecentFolders is `pi.sessions.recent-folders` v1 on the server: a person's
// recent folders on `machine`, newest first, at most 5.
// Upstream: apps/p4/plugins/sessions/own.ts (`RecentFolders`).
var RecentFolders = mustRemoteContract(PluginID("recent-folders"), contracts.RemoteDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("machine", contracts.Str(contracts.Min(1), contracts.Max(200))),
	},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
		return base.ServerAddress(), nil
	},
	Admission: emptyAdmissionSchema(),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("folders", contracts.Arr(sessions.FolderPathSchema)),
	},
})

// SessionPresence is `pi.sessions.presence` v2 on the server: who has session open now.
// Upstream: apps/p4/plugins/sessions/contract.ts (`SessionPresence`).
var SessionPresence = mustRemoteContract(PluginID("presence"), contracts.RemoteDeclaration{
	Version: 2,
	Params: contracts.Params{
		contracts.Prop("session", sessions.SessionIDSchema),
	},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
		return base.ServerAddress(), nil
	},
	Admission: emptyAdmissionSchema(),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("count", contracts.Int(contracts.Min(0))),
		contracts.StateEntry("first", contracts.Arr(PresentPersonSchema, contracts.Max(FirstHere))),
	},
})

// SessionHere is `pi.sessions.here` v1 on the server: everyone who has session
// open now, by name, a page at a time (`more`), live.
// Upstream: apps/p4/plugins/sessions/contract.ts (`SessionHere`).
var SessionHere = mustRemoteContract(PluginID("here"), contracts.RemoteDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("session", sessions.SessionIDSchema),
	},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
		return base.ServerAddress(), nil
	},
	Admission: emptyAdmissionSchema(),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("list", contracts.ListOf(PresentPersonSchema)),
	},
	Methods: []contracts.RemoteMethodEntry{
		contracts.Meth("more", contracts.NewMethod()),
	},
})

// SessionWorker is `pi.sessions.worker` v1 on the server: whether session's
// worker runs now (`running`), without starting one.
// Upstream: apps/p4/plugins/sessions/contract.ts (`SessionWorker`).
var SessionWorker = mustRemoteContract(PluginID("worker"), contracts.RemoteDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("session", sessions.SessionIDSchema),
	},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
		return base.ServerAddress(), nil
	},
	Admission: emptyAdmissionSchema(),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("running", contracts.Bool()),
	},
})

// SessionStart is `pi.sessions.start` v1 on a session worker: what the server's
// start pass holds to start the worker.
// Upstream: apps/p4/plugins/sessions/contract.ts (`SessionStart`).
var SessionStart = mustRemoteContract(PluginID("start"), contracts.RemoteDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("session", sessions.SessionIDSchema),
	},
	HostAddress: func(params *delta.JsonObject) (contracts.Address, error) {
		return base.SessionAddress(base.SessionId(jsonStr(params, "session"))), nil
	},
	Admission: emptyAdmissionSchema(),
	State:     []contracts.RemoteStateEntry{},
})
