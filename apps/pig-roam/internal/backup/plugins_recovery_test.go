// SPDX-License-Identifier: MIT

package backup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	node "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

func TestPluginSnapshotExistingDestination(t *testing.T) {
	ctx := context.Background()
	p := PluginsStorePath(t.TempDir())
	seedPluginsStore(t, ctx, p, map[string]string{"a": "first"})
	dst := filepath.Join(t.TempDir(), "only-copy")
	if err := os.WriteFile(dst, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := SnapshotPluginsStore(ctx, p, dst, 0); err == nil {
		t.Fatal("overwrote destination")
	}
	if got, err := os.ReadFile(dst); err != nil || string(got) != "old" {
		t.Fatalf("lost old copy: %q %v", got, err)
	}
}

func TestPluginSwapRefusesOpenWAL(t *testing.T) {
	ctx := context.Background()
	p := PluginsStorePath(t.TempDir())
	seedPluginsStore(t, ctx, p, map[string]string{"a": "first"})
	raw, _, err := ExportPluginsArchive(ctx, p, 0)
	if err != nil {
		t.Fatal(err)
	}
	db, err := node.OpenNodeSqliteDatabase(p, node.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Run(`UPDATE "test.seeder:ext.notes" SET body='latest'`); err != nil {
		t.Fatal(err)
	}
	if err := ImportPluginsArchive(ctx, raw, p, 0); err == nil {
		t.Error("overwrote a live WAL database")
	}
	reader, err := node.OpenNodeSqliteDatabase(p, node.NodeSqliteDatabaseOptions{Mode: node.NodeSqliteReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if row, err := reader.Get(`SELECT body FROM "test.seeder:ext.notes"`); err != nil || row["body"] != "latest" {
		t.Fatalf("lost committed update: %v %v", row, err)
	}
}

func TestPluginArchiveRoundTripLimits(t *testing.T) {
	ctx := context.Background()
	p := PluginsStorePath(t.TempDir())
	seedPluginsStore(t, ctx, p, map[string]string{"a": strings.Repeat("\x01", 32768)})
	const limit = 128 << 10
	raw, ok, err := ExportPluginsArchive(ctx, p, limit)
	if err == nil && (!ok || ImportPluginsArchive(ctx, raw, PluginsStorePath(t.TempDir()), limit) != nil) {
		t.Fatal("export succeeded with an unrestorable archive")
	}
	f, err := os.OpenFile(p, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(65 << 20); err != nil {
		t.Fatal(err)
	}
	if raw, ok, err := ExportPluginsArchive(ctx, p, 0); err != nil || !ok {
		t.Fatalf("oversized source: %v", err)
	} else if err := ImportPluginsArchive(ctx, raw, PluginsStorePath(t.TempDir()), 0); err != nil {
		t.Fatal(err)
	}
}
