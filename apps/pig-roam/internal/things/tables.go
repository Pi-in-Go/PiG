package things

import (
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/chord/sqlite"
	sqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

// All 18 SQLite tables and 3 column projections of apps/p4/plugins/things, with exact upstream
// names, columns, primary keys, secondary indexes, and migrations (incl. invites v1->v2 name->note).
// Ported from apps/p4/plugins/things/people.ts and apps/p4/plugins/things/tables.ts.

// Table names (18 tables, exact upstream names).
const (
	TablePersons          = "p4.things.persons"
	TableGroups           = "p4.things.groups"
	TableGroupMembers     = "p4.things.group-members"
	TableOwner            = "p4.things.owner"
	TableInvites          = "p4.things.invites"
	TableThings           = "p4.things.things"
	TableWorkspaces       = "p4.things.workspaces"
	TableLinks            = "p4.things.links"
	TableSecrets          = "p4.things." + "secrets"
	TablePendingSecrets   = "p4.things." + "pending-secrets"
	TableSecretWriter     = "p4.things." + "secret-writer"
	TableWorkspaceMembers = "p4.things.workspace-members"
	TableMarks            = "p4.things.marks"
	TableKindForms        = "p4.things.kind-forms"
	TableArchiveClock     = "p4.things.archive-clock"
	TableSwitches         = "p4.things.switches"
	TableTicks            = "p4.things.ticks"
	TableHome             = "p4.things.home"
)

// Column projection names (3 projections, exact upstream names).
const (
	ProjectionPersonColumns = "p4.things.person-columns"
	ProjectionGroupColumns  = "p4.things.group-columns"
	ProjectionThingColumns  = "p4.things.thing-columns"
)

// AllTables lists all 18 upstream Things store tables.
var AllTables = []string{
	TablePersons,
	TableGroups,
	TableGroupMembers,
	TableOwner,
	TableInvites,
	TableThings,
	TableWorkspaces,
	TableLinks,
	TableSecrets,
	TablePendingSecrets,
	TableSecretWriter,
	TableWorkspaceMembers,
	TableMarks,
	TableKindForms,
	TableArchiveClock,
	TableSwitches,
	TableTicks,
	TableHome,
}

// ColumnProjection describes a Chord exposed column set for cross-plugin joins.
type ColumnProjection struct {
	Name    string
	Table   string
	Columns []string
	Key     []string
}

// ColumnProjections holds the 3 upstream column projections.
var ColumnProjections = map[string]ColumnProjection{
	ProjectionPersonColumns: {
		Name:    ProjectionPersonColumns,
		Table:   TablePersons,
		Columns: []string{"person", "name"},
		Key:     []string{"person"},
	},
	ProjectionGroupColumns: {
		Name:    ProjectionGroupColumns,
		Table:   TableGroups,
		Columns: []string{"group", "name", "managedByKey", "outside"},
		Key:     []string{"group"},
	},
	ProjectionThingColumns: {
		Name:    ProjectionThingColumns,
		Table:   TableThings,
		Columns: []string{"thing", "kind", "name", "linkCount"},
		Key:     []string{"thing"},
	},
}

// StoreMigrations defines the SQLite schema migrations for all 18 Things tables.
// Version 1 creates all 18 tables (with invites at v1 having column `name`).
// Version 2 migrates `p4.things.invites` from v1 to v2 (`name` -> `note`), matching people.ts:136.
var StoreMigrations = []sqlite.SqliteMigration{
	{
		Version: 1,
		Statements: []string{
			// 1. p4.things.persons (people.ts:52)
			`CREATE TABLE "p4.things.persons" (
				"person" TEXT NOT NULL,
				"name" TEXT NOT NULL,
				"owner" INTEGER NOT NULL,
				"madeBy" TEXT NOT NULL,
				"madeByKey" TEXT NOT NULL,
				PRIMARY KEY ("person")
			) STRICT, WITHOUT ROWID`,
			`CREATE INDEX "p4.things.persons__by_owner" ON "p4.things.persons" ("owner", "person")`,
			`CREATE INDEX "p4.things.persons__by_maker" ON "p4.things.persons" ("madeByKey", "person")`,

			// 2. p4.things.groups (people.ts:73)
			`CREATE TABLE "p4.things.groups" (
				"group" TEXT NOT NULL,
				"name" TEXT NOT NULL,
				"managedBy" TEXT NOT NULL,
				"managedByKey" TEXT NOT NULL,
				"outside" INTEGER NOT NULL CHECK ("outside" IN (0, 1)),
				PRIMARY KEY ("group")
			) STRICT, WITHOUT ROWID`,
			`CREATE INDEX "p4.things.groups__by_manager" ON "p4.things.groups" ("managedByKey", "group")`,
			`CREATE INDEX "p4.things.groups__outside_of" ON "p4.things.groups" ("managedByKey", "outside", "group")`,

			// 3. p4.things.group-members (people.ts:89)
			`CREATE TABLE "p4.things.group-members" (
				"group" TEXT NOT NULL,
				"person" TEXT NOT NULL,
				"source" TEXT NOT NULL,
				"sourceKey" TEXT NOT NULL,
				PRIMARY KEY ("group", "person", "sourceKey")
			) STRICT, WITHOUT ROWID`,
			`CREATE INDEX "p4.things.group-members__by_person" ON "p4.things.group-members" ("person", "group", "sourceKey")`,
			`CREATE INDEX "p4.things.group-members__by_source" ON "p4.things.group-members" ("sourceKey", "group", "person")`,

			// 4. p4.things.owner (people.ts:97)
			`CREATE TABLE "p4.things.owner" (
				"mark" TEXT NOT NULL,
				"person" TEXT NOT NULL,
				PRIMARY KEY ("mark")
			) STRICT, WITHOUT ROWID`,

			// 5. p4.things.invites v1 (people.ts:107) — column "name" renamed to "note" in migration v2
			`CREATE TABLE "p4.things.invites" (
				"invite" TEXT NOT NULL,
				"hash" TEXT NOT NULL,
				"workspace" TEXT NOT NULL,
				"role" TEXT NOT NULL,
				"name" TEXT NOT NULL,
				"expiresAt" INTEGER NOT NULL,
				"several" INTEGER NOT NULL CHECK ("several" IN (0, 1)),
				"group" TEXT NOT NULL,
				"by" TEXT NOT NULL,
				"byKey" TEXT NOT NULL,
				"redeemedBy" TEXT NOT NULL,
				PRIMARY KEY ("invite")
			) STRICT, WITHOUT ROWID`,
			`CREATE INDEX "p4.things.invites__by_expiry" ON "p4.things.invites" ("expiresAt", "invite")`,
			`CREATE INDEX "p4.things.invites__by_maker" ON "p4.things.invites" ("byKey", "invite")`,
			`CREATE INDEX "p4.things.invites__by_workspace" ON "p4.things.invites" ("workspace", "invite")`,
			`CREATE INDEX "p4.things.invites__by_group" ON "p4.things.invites" ("group", "invite")`,

			// 6. p4.things.things (tables.ts:88)
			`CREATE TABLE "p4.things.things" (
				"thing" TEXT NOT NULL,
				"kind" TEXT NOT NULL,
				"name" TEXT NOT NULL,
				"view" TEXT NOT NULL,
				"madeBy" TEXT NOT NULL,
				"madeByKey" TEXT NOT NULL,
				"madeAt" INTEGER NOT NULL,
				"linkCount" INTEGER NOT NULL,
				"fixed" INTEGER NOT NULL CHECK ("fixed" IN (0, 1)),
				"touchedAt" INTEGER NOT NULL,
				"attention" TEXT NOT NULL,
				"summary" TEXT NOT NULL,
				"summaryVersion" INTEGER NOT NULL,
				"archivedAt" INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY ("thing")
			) STRICT, WITHOUT ROWID`,
			`CREATE INDEX "p4.things.things__by_maker" ON "p4.things.things" ("madeByKey", "kind", "thing")`,
			`CREATE INDEX "p4.things.things__live" ON "p4.things.things" ("archivedAt", "thing")`,

			// 7. p4.things.workspaces (tables.ts:116)
			`CREATE TABLE "p4.things.workspaces" (
				"workspace" TEXT NOT NULL,
				"kind" TEXT NOT NULL,
				"name" TEXT NOT NULL,
				"sort" TEXT NOT NULL,
				"view" TEXT NOT NULL,
				"madeBy" TEXT NOT NULL,
				"madeByKey" TEXT NOT NULL,
				"madeAt" INTEGER NOT NULL,
				"parent" TEXT NOT NULL,
				"showsThings" INTEGER NOT NULL CHECK ("showsThings" IN (0, 1)),
				"showsPeople" INTEGER NOT NULL CHECK ("showsPeople" IN (0, 1)),
				"pathText" TEXT NOT NULL,
				"touchedAt" INTEGER NOT NULL,
				"attention" TEXT NOT NULL,
				"summary" TEXT NOT NULL,
				"summaryVersion" INTEGER NOT NULL,
				"archivedAt" INTEGER NOT NULL DEFAULT 0,
				"archived" INTEGER NOT NULL DEFAULT 0 CHECK ("archived" IN (0, 1)),
				PRIMARY KEY ("workspace")
			) STRICT, WITHOUT ROWID`,
			`CREATE INDEX "p4.things.workspaces__live" ON "p4.things.workspaces" ("archivedAt", "workspace")`,
			`CREATE INDEX "p4.things.workspaces__archived_under" ON "p4.things.workspaces" ("archivedAt", "pathText", "workspace")`,
			`CREATE INDEX "p4.things.workspaces__archived_paths" ON "p4.things.workspaces" ("archived", "pathText", "workspace")`,
			`CREATE INDEX "p4.things.workspaces__archived_children" ON "p4.things.workspaces" ("parent", "archivedAt", "workspace")`,
			`CREATE INDEX "p4.things.workspaces__by_name" ON "p4.things.workspaces" ("kind", "sort", "workspace")`,
			`CREATE INDEX "p4.things.workspaces__by_activity" ON "p4.things.workspaces" ("kind", "touchedAt", "workspace")`,
			`CREATE INDEX "p4.things.workspaces__children" ON "p4.things.workspaces" ("parent", "workspace")`,
			`CREATE INDEX "p4.things.workspaces__children_of" ON "p4.things.workspaces" ("parent", "kind", "workspace")`,
			`CREATE INDEX "p4.things.workspaces__under" ON "p4.things.workspaces" ("pathText", "workspace")`,
			`CREATE INDEX "p4.things.workspaces__under_of" ON "p4.things.workspaces" ("kind", "pathText", "workspace")`,
			`CREATE INDEX "p4.things.workspaces__recent" ON "p4.things.workspaces" ("parent", "touchedAt", "workspace")`,
			`CREATE INDEX "p4.things.workspaces__attentive" ON "p4.things.workspaces" ("parent", "attention", "workspace")`,

			// 8. p4.things.links (tables.ts:176)
			`CREATE TABLE "p4.things.links" (
				"workspace" TEXT NOT NULL,
				"thing" TEXT NOT NULL,
				"kind" TEXT NOT NULL,
				"archivedAt" INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY ("workspace", "thing")
			) STRICT, WITHOUT ROWID`,
			`CREATE INDEX "p4.things.links__by_thing" ON "p4.things.links" ("thing", "workspace")`,
			`CREATE INDEX "p4.things.links__by_kind" ON "p4.things.links" ("workspace", "kind", "thing")`,
			`CREATE INDEX "p4.things.links__live" ON "p4.things.links" ("archivedAt", "workspace", "thing")`,

			// 9. p4.things.secrets (tables.ts:187)
			`CREATE TABLE "p4.things.secrets" (
				"tokenHash" TEXT NOT NULL,
				"thing" TEXT NOT NULL,
				"vault" TEXT NOT NULL,
				"reference" TEXT NOT NULL,
				PRIMARY KEY ("tokenHash")
			) STRICT, WITHOUT ROWID`,
			`CREATE INDEX "p4.things.secrets__by_thing" ON "p4.things.secrets" ("thing", "tokenHash")`,
			`CREATE INDEX "p4.things.secrets__by_vault" ON "p4.things.secrets" ("vault", "tokenHash")`,

			// 10. p4.things.pending-secrets (tables.ts:195)
			`CREATE TABLE "p4.things.pending-secrets" (
				"writer" TEXT NOT NULL,
				"tokenHash" TEXT NOT NULL,
				"thing" TEXT NOT NULL,
				"vault" TEXT NOT NULL,
				"reference" TEXT NOT NULL,
				"revision" TEXT NOT NULL,
				PRIMARY KEY ("tokenHash")
			) STRICT, WITHOUT ROWID`,
			`CREATE INDEX "p4.things.pending-secrets__by_writer" ON "p4.things.pending-secrets" ("writer", "tokenHash")`,

			// 11. p4.things.secret-writer (tables.ts:210)
			`CREATE TABLE "p4.things.secret-writer" (
				"row" TEXT NOT NULL,
				"writer" TEXT NOT NULL,
				PRIMARY KEY ("row")
			) STRICT, WITHOUT ROWID`,

			// 12. p4.things.workspace-members (tables.ts:217)
			`CREATE TABLE "p4.things.workspace-members" (
				"workspace" TEXT NOT NULL,
				"partyKey" TEXT NOT NULL,
				"party" TEXT NOT NULL,
				"source" TEXT NOT NULL,
				"sourceKey" TEXT NOT NULL,
				"archivedAt" INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY ("workspace", "partyKey")
			) STRICT, WITHOUT ROWID`,
			`CREATE INDEX "p4.things.workspace-members__by_party" ON "p4.things.workspace-members" ("partyKey", "workspace")`,
			`CREATE INDEX "p4.things.workspace-members__by_source" ON "p4.things.workspace-members" ("sourceKey", "workspace", "partyKey")`,
			`CREATE INDEX "p4.things.workspace-members__live" ON "p4.things.workspace-members" ("archivedAt", "workspace", "partyKey")`,
			`CREATE INDEX "p4.things.workspace-members__archived_party" ON "p4.things.workspace-members" ("partyKey", "archivedAt", "workspace")`,

			// 13. p4.things.marks (tables.ts:242)
			`CREATE TABLE "p4.things.marks" (
				"person" TEXT NOT NULL,
				"row" TEXT NOT NULL,
				"mark" TEXT NOT NULL,
				"value" TEXT NOT NULL,
				"archivedAt" INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY ("person", "row", "mark")
			) STRICT, WITHOUT ROWID`,
			`CREATE INDEX "p4.things.marks__by_row" ON "p4.things.marks" ("row", "person", "mark")`,
			`CREATE INDEX "p4.things.marks__by_person_mark" ON "p4.things.marks" ("person", "mark", "row")`,
			`CREATE INDEX "p4.things.marks__live" ON "p4.things.marks" ("archivedAt", "person", "row", "mark")`,
			`CREATE INDEX "p4.things.marks__archived_row" ON "p4.things.marks" ("row", "archivedAt", "person", "mark")`,

			// 14. p4.things.kind-forms (tables.ts:285)
			`CREATE TABLE "p4.things.kind-forms" (
				"kind" TEXT NOT NULL,
				"version" INTEGER NOT NULL,
				"fingerprint" TEXT NOT NULL,
				"ticks" TEXT NOT NULL,
				PRIMARY KEY ("kind")
			) STRICT, WITHOUT ROWID`,

			// 15. p4.things.archive-clock (tables.ts:300)
			`CREATE TABLE "p4.things.archive-clock" (
				"clock" TEXT NOT NULL,
				"archivedAt" INTEGER NOT NULL,
				PRIMARY KEY ("clock")
			) STRICT, WITHOUT ROWID`,

			// 16. p4.things.switches (tables.ts:307)
			`CREATE TABLE "p4.things.switches" (
				"workspace" TEXT NOT NULL,
				"itemKey" TEXT NOT NULL,
				"item" TEXT NOT NULL,
				"shown" INTEGER NOT NULL CHECK ("shown" IN (0, 1)),
				"archivedAt" INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY ("workspace", "itemKey")
			) STRICT, WITHOUT ROWID`,
			`CREATE INDEX "p4.things.switches__by_item" ON "p4.things.switches" ("itemKey", "workspace")`,
			`CREATE INDEX "p4.things.switches__live" ON "p4.things.switches" ("archivedAt", "workspace", "itemKey")`,
			`CREATE INDEX "p4.things.switches__archived_item" ON "p4.things.switches" ("itemKey", "archivedAt", "workspace")`,

			// 17. p4.things.ticks (tables.ts:332)
			`CREATE TABLE "p4.things.ticks" (
				"workspace" TEXT NOT NULL,
				"thing" TEXT NOT NULL,
				"kind" TEXT NOT NULL,
				"partyKey" TEXT NOT NULL,
				"party" TEXT NOT NULL,
				"tick" TEXT NOT NULL,
				"gives" INTEGER NOT NULL CHECK ("gives" IN (0, 1)),
				"version" INTEGER NOT NULL,
				"source" TEXT NOT NULL,
				"sourceKey" TEXT NOT NULL,
				"archivedAt" INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY ("workspace", "thing", "partyKey", "tick", "sourceKey")
			) STRICT, WITHOUT ROWID`,
			`CREATE INDEX "p4.things.ticks__by_source" ON "p4.things.ticks" ("sourceKey", "workspace", "thing", "partyKey", "tick")`,
			`CREATE INDEX "p4.things.ticks__by_party" ON "p4.things.ticks" ("partyKey", "workspace", "thing", "tick", "sourceKey")`,
			`CREATE INDEX "p4.things.ticks__by_thing" ON "p4.things.ticks" ("thing", "workspace", "partyKey", "tick", "sourceKey")`,
			`CREATE INDEX "p4.things.ticks__archived_party" ON "p4.things.ticks" ("partyKey", "archivedAt", "workspace", "thing", "tick", "sourceKey")`,
			`CREATE INDEX "p4.things.ticks__live" ON "p4.things.ticks" ("archivedAt", "workspace", "thing", "partyKey", "tick", "sourceKey")`,

			// 18. p4.things.home (tables.ts:359)
			`CREATE TABLE "p4.things.home" (
				"mark" TEXT NOT NULL,
				"app" TEXT NOT NULL,
				PRIMARY KEY ("mark")
			) STRICT, WITHOUT ROWID`,
		},
	},
	{
		// Migration v2: invites v1 -> v2 renames column "name" to "note" (people.ts:136).
		Version: 2,
		Statements: []string{
			`ALTER TABLE "p4.things.invites" RENAME COLUMN "name" TO "note"`,
		},
	},
}

// OpenSQLite opens a SQLite database via PiG's chord/sqlite/node driver and applies all Things migrations.
func OpenSQLite(path string) (sqlite.SqliteDatabase, error) {
	db, err := sqlitenode.OpenNodeSqliteDatabase(path, sqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		return nil, fmt.Errorf("things: open sqlite %q: %w", path, err)
	}
	if err := ApplyMigrations(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// ApplyMigrations applies StoreMigrations to db under the "p4_things_schema_version" metadata table.
func ApplyMigrations(db sqlite.SqliteDatabase) error {
	if err := sqlite.ApplySqliteMigrations(db, StoreMigrations, sqlite.ApplySqliteMigrationsOptions{
		Table: "p4_things_schema_version",
	}); err != nil {
		return fmt.Errorf("things: apply migrations: %w", err)
	}
	return nil
}

// RecordedTicks is the persisted tick snapshot stored in p4.things.kind-forms (tables.ts:268).
type RecordedTicks struct {
	Version  int                   `json:"version"`
	Ticks    []RecordedTick        `json:"ticks"`
	Guests   []string              `json:"guests"`
	Stacking Stacking              `json:"stacking"`
	History  []RecordedTickHistory `json:"history"`
}

// RecordedTick is one tick entry in RecordedTicks.
type RecordedTick struct {
	Name  string   `json:"name"`
	For   TickFor  `json:"for"`
	Gives []string `json:"gives"`
}

// RecordedTickHistory records one older version's tick mapping in RecordedTicks.
type RecordedTickHistory struct {
	Version int                  `json:"version"`
	Ticks   []RecordedTickImages `json:"ticks"`
}

// RecordedTickImages maps one old tick name to its current tick names.
type RecordedTickImages struct {
	Name string   `json:"name"`
	Now  []string `json:"now"`
}

// Table row structs corresponding to the 18 SQLite tables.

type PersonRow struct {
	Person    string
	Name      string
	Owner     bool
	MadeBy    Source
	MadeByKey string
}

type GroupRow struct {
	Group        string
	Name         string
	ManagedBy    ManagedBy
	ManagedByKey string
	Outside      bool
}

type GroupMemberRow struct {
	Group     string
	Person    string
	Source    Source
	SourceKey string
}

type InviteRow struct {
	Invite     string
	Hash       string
	Workspace  string
	Role       string // "member" or "guest"
	Note       string
	ExpiresAt  int64
	Several    bool
	Group      string
	By         Source
	ByKey      string
	RedeemedBy string
}

type ThingRow struct {
	Thing          string
	Kind           string
	Name           string
	View           string
	MadeBy         Source
	MadeByKey      string
	MadeAt         int64
	LinkCount      int64
	Fixed          bool
	TouchedAt      int64
	Attention      Attention
	Summary        any // decoded JSON value or nil
	SummaryVersion int64
	ArchivedAt     int64
}

type WorkspaceRow struct {
	Workspace      string
	Kind           string
	Name           string
	Sort           string
	View           string
	MadeBy         Source
	MadeByKey      string
	MadeAt         int64
	Parent         string
	ShowsThings    bool
	ShowsPeople    bool
	PathText       string
	TouchedAt      int64
	Attention      Attention
	Summary        any // decoded JSON value or nil
	SummaryVersion int64
	ArchivedAt     int64
	Archived       bool
}

type LinkRow struct {
	Workspace  string
	Thing      string
	Kind       string
	ArchivedAt int64
}

type SecretRow struct {
	TokenHash string
	Thing     string
	Vault     string
	Reference string
}

type PendingSecretRow struct {
	Writer    string
	TokenHash string
	Thing     string
	Vault     string
	Reference string
	Revision  string
}

type WorkspaceMemberRow struct {
	Workspace  string
	PartyKey   string
	Party      Party
	Source     Source
	SourceKey  string
	ArchivedAt int64
}

type MarkRow struct {
	Person     string
	Row        string
	Mark       string
	Value      any
	ArchivedAt int64
}

type KindFormRow struct {
	Kind        string
	Version     int64
	Fingerprint string
	Ticks       *RecordedTicks
}

type SwitchRow struct {
	Workspace  string
	ItemKey    string
	Item       Item
	Shown      bool
	ArchivedAt int64
}

type TickRow struct {
	Workspace  string
	Thing      string
	Kind       string
	PartyKey   string
	Party      Party
	Tick       string
	Gives      bool
	Version    int64
	Source     Source
	SourceKey  string
	ArchivedAt int64
}

// Helper for quoting table names in SQL.
func quoteTable(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
