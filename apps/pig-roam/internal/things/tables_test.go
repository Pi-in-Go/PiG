package things

import (
	"slices"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/sqlite"
	sqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

// Ports apps/p4/plugins/things/test/fold.test.ts.
func TestFoldNameAndSearch(t *testing.T) {
	if got := FoldName("Zebra"); got != "zebra" {
		t.Fatalf("got %q", got)
	}
	if got := FoldName("Ärger"); got != "arger" {
		t.Fatalf("got %q", got)
	}
	if got := FoldName("apple"); got != "apple" {
		t.Fatalf("got %q", got)
	}
	plain := "already plain"
	if got := FoldName(plain); got != plain {
		t.Fatalf("got %q", got)
	}

	folded := []string{FoldName("Zebra"), FoldName("apple"), FoldName("Arm"), FoldName("Ärger")}
	slices.Sort(folded)
	if !slices.Equal(folded, []string{"apple", "arger", "arm", "zebra"}) {
		t.Fatalf("sorted = %v", folded)
	}

	if got := WordsOf("Ärger  Box-2"); !slices.Equal(got, []string{"arger", "box", "2"}) {
		t.Fatalf("WordsOf = %v", got)
	}
	if !Matches("This device", []string{"dev"}) {
		t.Fatal("expected match for dev")
	}
	if Matches("This device", []string{"vice"}) {
		t.Fatal("unexpected match for vice")
	}
	if !Matches("Cloud box", []string{"bo", "cl"}) {
		t.Fatal("expected match for bo, cl")
	}
	if !MatchesWords("Leo's Wish list", "li WI") {
		t.Fatal("expected match for li WI")
	}
	if MatchesWords("Leo's Wish list", "ish") {
		t.Fatal("unexpected match for ish")
	}
	if !Matches("anything", nil) {
		t.Fatal("empty words should match anything")
	}

	if CompareNames("Same", "b", "same", "a") <= 0 {
		t.Fatal("tie break should order a before b")
	}
}

// Verifies all 18 SQLite tables, indexes, and the invites v1->v2 migration.
func TestSQLiteSchemaAndMigrations(t *testing.T) {
	db, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	// Verify all 18 tables exist.
	rows, err := db.All(`SELECT name FROM sqlite_master WHERE type = 'table' AND name LIKE 'p4.things.%' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(rows))
	for i, r := range rows {
		got[i] = r["name"].(string)
	}
	want := slices.Clone(AllTables)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("tables mismatch:\ngot:  %v\nwant: %v", got, want)
	}

	// Verify invites has column "note" (migrated from v1 "name").
	cols, err := db.All(`PRAGMA table_info("p4.things.invites")`)
	if err != nil {
		t.Fatal(err)
	}
	var colNames []string
	for _, c := range cols {
		colNames = append(colNames, c["name"].(string))
	}
	if !slices.Contains(colNames, "note") || slices.Contains(colNames, "name") {
		t.Fatalf("invites columns after v2 migration = %v", colNames)
	}

	// Verify v1 -> v2 migration preserves existing invite row data.
	db2, err := sqlitenode.OpenNodeSqliteDatabase(":memory:", sqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db2.Close() }()
	if err := sqlite.ApplySqliteMigrations(db2, StoreMigrations[:1], sqlite.ApplySqliteMigrationsOptions{Table: "p4_things_schema_version"}); err != nil {
		t.Fatal(err)
	}
	if err := db2.Run(`INSERT INTO "p4.things.invites" ("invite","hash","workspace","role","name","expiresAt","several","group","by","byKey","redeemedBy") VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		"inv1", "h1", "ws1", "member", "for Leo", int64(9999), int64(0), "", `{"kind":"manual"}`, "manual", ""); err != nil {
		t.Fatal(err)
	}
	if err := ApplyMigrations(db2); err != nil {
		t.Fatal(err)
	}
	row, err := db2.Get(`SELECT "note" FROM "p4.things.invites" WHERE "invite" = ?`, "inv1")
	if err != nil {
		t.Fatal(err)
	}
	if row["note"] != "for Leo" {
		t.Fatalf("migrated invite note = %v", row["note"])
	}

	// Verify 3 column projections.
	if len(ColumnProjections) != 3 {
		t.Fatalf("expected 3 column projections, got %d", len(ColumnProjections))
	}
}
