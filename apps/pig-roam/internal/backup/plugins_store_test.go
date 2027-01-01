// SPDX-License-Identifier: MIT

package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

func seedPluginsStore(t *testing.T, ctx context.Context, path string, rows map[string]string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir plugins dir: %v", err)
	}
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(path, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("open plugins db: %v", err)
	}
	s, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		_ = db.Close()
		t.Fatalf("open plugins store: %v", err)
	}
	defer func() { _ = s.Close(ctx) }()

	tbl, err := store.DefineTable("ext.notes", store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{store.Col("id", store.Str()), store.Col("body", store.Str())},
		Key:     []string{"id"},
	})
	if err != nil {
		t.Fatalf("DefineTable: %v", err)
	}
	for k, v := range rows {
		if err := seedTableRow(t, ctx, s, tbl, map[string]any{"id": k, "body": v}); err != nil {
			t.Fatalf("seed row %s: %v", k, err)
		}
	}
}

func makeGzipArchive(t *testing.T, lines ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	for _, line := range lines {
		if _, err := gz.Write([]byte(line + "\n")); err != nil {
			t.Fatalf("gzip write: %v", err)
		}
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

func TestPluginsStoreSkipsUnrelatedSQL(t *testing.T) {
	ctx := context.Background()
	src := PluginsStorePath(t.TempDir())
	seedPluginsStore(t, ctx, src, map[string]string{"one": "note"})
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(src, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{`CREATE TABLE extra(v)`, `CREATE VIEW hidden AS SELECT * FROM extra`, `CREATE TRIGGER on_extra AFTER INSERT ON extra BEGIN DELETE FROM extra; END`} {
		if err := db.Run(sql); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	raw, _, err := ExportPluginsArchive(ctx, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	dst := PluginsStorePath(t.TempDir())
	if err := ImportPluginsArchive(ctx, raw, dst, 0); err != nil {
		t.Fatal(err)
	}
	db, err = chordsqlitenode.OpenNodeSqliteDatabase(dst, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if row, err := db.Get(`SELECT name FROM sqlite_schema WHERE name IN ('extra','hidden','on_extra')`); err != nil || row != nil {
		t.Fatalf("non-Chord objects imported: %v %v", row, err)
	}
	if row, err := db.Get(`SELECT body FROM "test.seeder:ext.notes"`); err != nil || row["body"] != "note" {
		t.Fatalf("lost plugin row: %v %v", row, err)
	}
}

func TestPluginsStoreSchemaVersionTooNewRejected(t *testing.T) {
	ctx := context.Background()
	newerManifest, _ := json.Marshal(map[string]any{
		"kind":    "manifest",
		"format":  store.ArchiveFormat,
		"schema":  store.StoreSchema + 1,
		"lastSeq": 1,
		"nextId":  2,
	})
	endLine, _ := json.Marshal(map[string]any{"kind": "end", "writes": 0})
	archive := makeGzipArchive(t, string(newerManifest), string(endLine))

	dst := filepath.Join(t.TempDir(), "server", "plugins.sqlite")
	err := ImportPluginsArchive(ctx, archive, dst, DefaultMaxPluginsArchiveBytes)
	if err == nil || !strings.Contains(err.Error(), "schema") {
		t.Fatalf("ImportPluginsArchive newer schema err = %v, want schema version error", err)
	}
	if _, statErr := os.Stat(dst); !os.IsNotExist(statErr) {
		t.Fatalf("failed import must not leave destination file behind")
	}
}

func TestBrokenOrForeignPluginStoreDoesNotReplaceData(t *testing.T) {
	ctx := context.Background()
	dst := PluginsStorePath(t.TempDir())
	seedPluginsStore(t, ctx, dst, map[string]string{"key": "present"})
	manifest, _ := json.Marshal(map[string]any{"kind": "manifest", "format": store.ArchiveFormat, "schema": store.StoreSchema, "lastSeq": 0, "nextId": 1})
	raw, _, err := ExportPluginsArchive(ctx, dst, 0)
	if err != nil {
		t.Fatal(err)
	}
	corrupt := bytes.Clone(raw)
	corrupt[len(corrupt)-5] ^= 1
	sqliteBytes, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"empty": makeGzipArchive(t, string(manifest), `{"kind":"end","writes":0}`), "badCRC": corrupt, "truncated": raw[:len(raw)-1], "sqlite": sqliteBytes, "sql": makeGzipArchive(t, `CREATE VIEW v AS SELECT 1; CREATE TRIGGER t AFTER DELETE ON v BEGIN SELECT 1; END;`)} {
		t.Run(name, func(t *testing.T) {
			if err := ImportPluginsArchive(ctx, data, dst, 0); err == nil {
				t.Fatal("accepted broken or foreign archive")
			}
			db, err := chordsqlitenode.OpenNodeSqliteDatabase(dst, chordsqlitenode.NodeSqliteDatabaseOptions{Mode: chordsqlitenode.NodeSqliteReadOnly})
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if row, err := db.Get(`SELECT body FROM "test.seeder:ext.notes"`); err != nil || row["body"] != "present" {
				t.Fatalf("lost destination: %v %v", row, err)
			}
		})
	}
}

func TestPluginsStoreSizeLimitsEnforced(t *testing.T) {
	ctx := context.Background()
	src := filepath.Join(t.TempDir(), "server", "plugins.sqlite")
	seedPluginsStore(t, ctx, src, map[string]string{"big": strings.Repeat("x", 4096)})

	// Snapshot/export size cap enforced.
	if _, _, err := ExportPluginsArchive(ctx, src, 256); err == nil || !strings.Contains(err.Error(), "exceeding limit") {
		t.Fatalf("ExportPluginsArchive small limit err = %v, want size limit error", err)
	}

	// Valid export, then import with tiny compressed limit.
	raw, ok, err := ExportPluginsArchive(ctx, src, DefaultMaxPluginsArchiveBytes)
	if err != nil || !ok {
		t.Fatalf("ExportPluginsArchive: ok=%v err=%v", ok, err)
	}
	dst := filepath.Join(t.TempDir(), "restored", "plugins.sqlite")
	if err := ImportPluginsArchive(ctx, raw, dst, 16); err == nil || !strings.Contains(err.Error(), "exceeding limit") {
		t.Fatalf("ImportPluginsArchive compressed limit err = %v, want size limit error", err)
	}

	// Gzip bomb / decompressed size cap enforced even when compressed bytes fit.
	hugeLine := strings.Repeat("a", 64*1024)
	bomb := makeGzipArchive(t, hugeLine)
	if int64(len(bomb)) >= 4096 {
		t.Fatalf("expected compressed bomb < 4096 bytes, got %d", len(bomb))
	}
	if err := ImportPluginsArchive(ctx, bomb, dst, 4096); err == nil || !strings.Contains(err.Error(), "exceeds size limit") {
		t.Fatalf("ImportPluginsArchive decompressed limit err = %v, want decompressed size limit error", err)
	}
}
