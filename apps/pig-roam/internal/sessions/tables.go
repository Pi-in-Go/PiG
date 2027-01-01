package sessions

import (
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/store"
)

// NoMachine is the empty machine sentinel stored in `machine` columns (upstream NO_MACHINE = "").
const NoMachine MachineID = ""

// NoProvider is the empty provider sentinel stored in `provider` columns (upstream NO_PROVIDER = "").
const NoProvider ProviderID = ""

// MachineOf returns location's machine ID or NoMachine when location is nil.
// Upstream: apps/p4/plugins/sessions/tables.ts:138.
func MachineOf(location *Location) MachineID {
	if location == nil {
		return NoMachine
	}
	return location.Machine
}

// ProviderOf returns model's provider ID or NoProvider when model is nil.
// Upstream: apps/p4/plugins/sessions/tables.ts:143.
func ProviderOf(model *ModelChoice) ProviderID {
	if model == nil {
		return NoProvider
	}
	return model.Provider
}

func choiceSchema(value contracts.Schema) contracts.Schema {
	return contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("unset"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("set")), contracts.Prop("value", value)),
	})
}

func unsetChoiceJSON() *delta.JsonObject {
	return delta.JsonObjectOf("kind", "unset")
}

func setChoiceJSON(v delta.JsonValue) *delta.JsonObject {
	return delta.JsonObjectOf("kind", "set", "value", v)
}

// AgentsTable is the Chord table `p4.sessions.agents` v1
// (upstream apps/p4/plugins/sessions/tables.ts:51).
var AgentsTable = mustDefineTable(
	PluginID("agents"),
	store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{
			store.Col("agentThing", store.Str()),
			store.Col("session", store.Str()),
			store.Col("createdAt", store.Int()),
			store.Col("model", store.Json(ModelChoiceOrNullSchema, store.JsonColumnOptions{Version: 1})),
			store.Col("location", store.Json(LocationOrNullSchema, store.JsonColumnOptions{Version: 1})),
			store.Col("machine", store.Str()),
			store.Col("provider", store.Str()),
			store.Col("incarnation", store.Str()),
			store.Col("seq", store.Int()),
			store.Col("run", store.Json(RunStateSchema, store.JsonColumnOptions{Version: 1})),
			store.Col("busy", store.Int()),
			store.Col("pending", store.Int()),
			store.Col("lastMessageAt", store.Int()),
			store.Col("answeredAt", store.Int()),
			store.Col("wakeAt", store.Int()),
			store.Col("active", store.Int(contracts.Default(0))),
		},
		Key: []string{"agentThing"},
		Indexes: store.IndexRecords{
			{Name: "by_session", Columns: []string{"session", "agentThing"}},
			{Name: "pending", Columns: []string{"pending", "agentThing"}},
			{Name: "by_machine", Columns: []string{"machine", "session", "agentThing"}},
			{Name: "by_provider", Columns: []string{"provider", "session", "agentThing"}},
		},
	},
)

// SettingsTable is the Chord table `p4.sessions.settings` v1
// (upstream apps/p4/plugins/sessions/tables.ts:96).
var SettingsTable = mustDefineTable(
	PluginID("settings"),
	store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{
			store.Col("agentThing", store.Str()),
			store.Col("conversation", store.Str()),
			store.Col("session", store.Str()),
			store.Col("model", store.Json(choiceSchema(ModelChoiceOrNullSchema), store.JsonColumnOptions{Version: 1})),
			store.Col("location", store.Json(choiceSchema(LocationOrNullSchema), store.JsonColumnOptions{Version: 1})),
			store.Col("compaction", store.Json(choiceSchema(CompactionOrNullSchema), store.JsonColumnOptions{Version: 1})),
			store.Col("machine", store.Str()),
			store.Col("provider", store.Str()),
		},
		Key: []string{"agentThing", "conversation"},
		Indexes: store.IndexRecords{
			{Name: "by_machine", Columns: []string{"machine", "session", "agentThing", "conversation"}},
			{Name: "by_provider", Columns: []string{"provider", "session", "agentThing", "conversation"}},
		},
	},
)

// ConversationsTable is the Chord table `p4.sessions.conversations` v1
// (upstream apps/p4/plugins/sessions/tables.ts:122).
var ConversationsTable = mustDefineTable(
	PluginID("conversations"),
	store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{
			store.Col("agentThing", store.Str()),
			store.Col("conversation", store.Str()),
			store.Col("name", store.Str()),
			store.Col("model", store.Json(ModelChoiceOrNullSchema, store.JsonColumnOptions{Version: 1})),
			store.Col("location", store.Json(LocationOrNullSchema, store.JsonColumnOptions{Version: 1})),
			store.Col("run", store.Json(RunStateSchema, store.JsonColumnOptions{Version: 1})),
			store.Col("lastActivityAt", store.Int()),
		},
		Key: []string{"agentThing", "conversation"},
		Indexes: store.IndexRecords{
			{Name: "by_activity", Columns: []string{"agentThing", "lastActivityAt", "conversation"}},
		},
	},
)

// DefaultsTable is the Chord table `p4.sessions.defaults` v1
// (upstream apps/p4/plugins/sessions/defaults.ts:39).
var DefaultsTable = mustDefineTable(
	PluginID("defaults"),
	store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{
			store.Col("sessionDefaults", store.Str()),
			store.Col("defaults", store.Json(SessionDefaultsSchema, store.JsonColumnOptions{Version: 1})),
			store.Col("machine", store.Str()),
			store.Col("provider", store.Str()),
		},
		Key: []string{"sessionDefaults"},
		Indexes: store.IndexRecords{
			{Name: "by_machine", Columns: []string{"machine", "sessionDefaults"}},
			{Name: "by_provider", Columns: []string{"provider", "sessionDefaults"}},
		},
	},
)
