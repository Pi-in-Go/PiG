// SPDX-License-Identifier: MIT

package runtime

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/backup"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

const kvPluginServer = `
import { defineFacet, defineDocument, defineTable, int, local, method, obj, str } from "@pig-roam/app/v1";

const KVTable = defineTable("kv.items", {
	version: 1,
	columns: { k: str(), v: str() },
	key: ["k"],
});

const CounterDoc = defineDocument("kv.counter", {
	schema: obj({ n: int() }),
	version: 1,
	initial: () => ({ n: 0 }),
	persist: true,
	checkpointWhen: () => true,
});

const KVContract = local("kv.store", {
	version: 1,
	params: {},
	members: {
		put: method(obj({ k: str(), v: str() }), int()),
		get: method(str(), str()),
		count: method(obj({}), int()),
	},
});

export default defineFacet((host) => {
	host.serve(KVContract, (_params, self) => {
		const tbl = self.table(KVTable);
		const doc = self.document(CounterDoc);
		return {
			put: async ({ k, v }, ctx) => {
				await self.tx(async (tx) => { tx.put(tbl, { k, v }); }, ctx);
				await doc.change((draft) => { draft.n += 1; }, ctx);
				return doc.value.n;
			},
			get: async (k, ctx) => {
				const row = await tbl.get({ k }, ctx);
				return row ? row.v : "";
			},
			count: async () => doc.value.n,
		};
	});
});
`

func kvContractGo() *contracts.Contract {
	c, err := contracts.Local("kv.store", contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("put", contracts.NewMethod(contracts.Obj(contracts.Prop("k", contracts.Str()), contracts.Prop("v", contracts.Str())), contracts.Int())),
			contracts.Mem("get", contracts.NewMethod(contracts.Str(), contracts.Str())),
			contracts.Mem("count", contracts.NewMethod(contracts.Obj(), contracts.Int())),
		},
	})
	if err != nil {
		panic(err)
	}
	return c
}

func callKV(t *testing.T, ctx context.Context, rt *Runtime, method string, args delta.JsonValue) delta.JsonValue {
	t.Helper()
	app := rt.ChordApp()
	if app == nil || app.Node == nil {
		t.Fatalf("ChordApp or Node is nil (chordError=%q)", rt.chordError)
	}
	ref, err := app.Node.Get(ctx, kvContractGo(), delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("Node.Get kv.store: %v", err)
	}
	defer ref.Release()
	res, err := ref.Call(method, args, ctx)
	if err != nil {
		t.Fatalf("kv.store.%s: %v", method, err)
	}
	return res
}

func TestRealJSPluginDataSurvivesJSONBackupAndRestore(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	src := startPluginLab(t, nil)
	src.write("kv", kvPluginServer)
	src.works()

	callKV(t, ctx, src.rt, "put", delta.JsonObjectOf("k", "alpha", "v", "bravo"))
	if got := callKV(t, ctx, src.rt, "get", "alpha"); got != "bravo" {
		t.Fatalf("src get(alpha) = %v, want bravo", got)
	}

	raw, err := src.rt.ExportBackup(ctx)
	if err != nil {
		t.Fatalf("ExportBackup: %v", err)
	}
	var bundle BackupBundle
	if err := json.Unmarshal(raw, &bundle); err != nil {
		t.Fatalf("unmarshal bundle: %v", err)
	}
	if len(bundle.NotIncluded) == 0 {
		t.Fatalf("expected exported bundle to list what it does not contain")
	}
	excl := strings.ToLower(strings.Join(bundle.NotIncluded, " | "))
	for _, want := range []string{"secret", "key", "plugin", "sign-in"} {
		if !strings.Contains(excl, want) {
			t.Fatalf("bundle.NotIncluded %q missing %q", excl, want)
		}
	}

	// Restore into an empty isolated root with the same plugin installed.
	dst := startPluginLab(t, func(pluginsDir string) {
		writePlugin(t, pluginsDir, "kv", kvPluginServer)
	})
	if got := callKV(t, ctx, dst.rt, "get", "alpha"); got != "" {
		t.Fatalf("fresh dst already had alpha=%v", got)
	}

	if _, err := dst.rt.ImportBackup(ctx, raw); err != nil {
		t.Fatalf("ImportBackup: %v", err)
	}

	if got := callKV(t, ctx, dst.rt, "get", "alpha"); got != "bravo" {
		t.Fatalf("dst get(alpha) after ImportBackup = %v, want bravo (plugin data lost!)", got)
	}
	if got := callKV(t, ctx, dst.rt, "count", delta.NewJsonObject(0)); got != int64(1) && got != float64(1) {
		t.Fatalf("dst count() after ImportBackup = %v (%T), want 1", got, got)
	}
}

func TestRealJSPluginConsistentCopyWhileWriting(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	src := startPluginLab(t, nil)
	src.write("kv", kvPluginServer)
	src.works()

	// Seed initial row so ExportBackup always has a non-empty plugins store.
	callKV(t, ctx, src.rt, "put", delta.JsonObjectOf("k", "k0", "v", "v0"))

	// Concurrently write 25 rows from the real JS plugin while taking repeated backups.
	var wg sync.WaitGroup
	writeErr := make(chan error, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		app := src.rt.ChordApp()
		ref, err := app.Node.Get(ctx, kvContractGo(), delta.NewJsonObject(0), host.GetOptions{})
		if err != nil {
			writeErr <- err
			return
		}
		defer ref.Release()
		for i := 1; i <= 25; i++ {
			if _, err := ref.Call("put", delta.JsonObjectOf("k", fmt.Sprintf("k%d", i), "v", fmt.Sprintf("v%d", i)), ctx); err != nil {
				writeErr <- err
				return
			}
		}
	}()

	var snapshots [][]byte
	for range 5 {
		raw, err := src.rt.ExportBackup(ctx)
		if err != nil {
			t.Fatalf("concurrent ExportBackup: %v", err)
		}
		snapshots = append(snapshots, raw)
	}
	wg.Wait()
	select {
	case err := <-writeErr:
		t.Fatalf("concurrent writer failed: %v", err)
	default:
	}

	// Verify every snapshot imports cleanly and passes SQLite PRAGMA integrity_check.
	for i, raw := range snapshots {
		var bundle BackupBundle
		if err := json.Unmarshal(raw, &bundle); err != nil {
			t.Fatalf("snapshot %d unmarshal: %v", i, err)
		}
		if bundle.PluginsArchive64 == "" {
			t.Fatalf("snapshot %d missing pluginsArchiveBase64", i)
		}
		arch, err := base64.StdEncoding.DecodeString(string(bundle.PluginsArchive64))
		if err != nil {
			t.Fatalf("snapshot %d decode: %v", i, err)
		}
		dstPath := filepath.Join(t.TempDir(), fmt.Sprintf("snap-%d.sqlite", i))
		if err := backup.ImportPluginsArchive(ctx, arch, dstPath, backup.DefaultMaxPluginsArchiveBytes); err != nil {
			t.Fatalf("snapshot %d ImportPluginsArchive: %v", i, err)
		}
		db, err := chordsqlitenode.OpenNodeSqliteDatabase(dstPath, chordsqlitenode.NodeSqliteDatabaseOptions{})
		if err != nil {
			t.Fatalf("snapshot %d open: %v", i, err)
		}
		row, err := db.Get(`PRAGMA integrity_check`)
		_ = db.Close()
		if err != nil || row == nil || row["integrity_check"] != "ok" {
			t.Fatalf("snapshot %d integrity_check = (%v, %v), want ok", i, row, err)
		}
	}
}

func TestRealJSPluginRestoreWithUnknownPluginAndLaterInstall(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	src := startPluginLab(t, nil)
	src.write("kv", kvPluginServer)
	src.works()
	callKV(t, ctx, src.rt, "put", delta.JsonObjectOf("k", "later", "v", "preserved"))

	raw, err := src.rt.ExportBackup(ctx)
	if err != nil {
		t.Fatalf("ExportBackup: %v", err)
	}

	// Restore into an isolated root where the "kv" plugin is NOT installed.
	dst := startPluginLab(t, nil)
	res, err := dst.rt.ImportBackup(ctx, raw)
	if err != nil {
		t.Fatalf("ImportBackup without plugin installed: %v", err)
	}
	if !res.PluginsRestored {
		t.Fatalf("expected PluginsRestored=true, got %+v", res)
	}
	if !dst.rt.Status().ChordActive {
		t.Fatalf("expected ChordActive=true after restoring unknown plugin's data")
	}

	// Install the plugin later and verify its restored data is intact.
	dst.write("kv", kvPluginServer)
	dst.works()
	if got := callKV(t, ctx, dst.rt, "get", "later"); got != "preserved" {
		t.Fatalf("later-installed plugin get(later) = %v, want preserved", got)
	}
	if got := callKV(t, ctx, dst.rt, "count", delta.NewJsonObject(0)); got != int64(1) && got != float64(1) {
		t.Fatalf("later-installed plugin count() = %v, want 1", got)
	}
}

func TestOlderJSONBackupWithoutPluginsArchiveSucceeds(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	dst := startPluginLab(t, nil)
	older := []byte(`{"format":"pig-roam-backup/v1","chordActive":true,"durable":{"active":true,"conversationCount":0},"conversations":[]}`)
	res, err := dst.rt.ImportBackup(ctx, older)
	if err != nil {
		t.Fatalf("ImportBackup older bundle: %v", err)
	}
	if !res.OK || res.PluginsRestored || !res.PluginsMissing {
		t.Fatalf("unexpected older bundle import result: %+v", res)
	}
}

func TestCorruptPluginsArchiveFailsImportBackupWithoutDisruptingRuntime(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	dst := startPluginLab(t, func(pluginsDir string) {
		writePlugin(t, pluginsDir, "kv", kvPluginServer)
	})
	callKV(t, ctx, dst.rt, "put", delta.JsonObjectOf("k", "stay", "v", "intact"))

	bad := fmt.Sprintf(`{"format":"pig-roam-backup/v1","pluginsArchiveBase64":%q}`, base64.StdEncoding.EncodeToString([]byte("not-gzip")))
	if _, err := dst.rt.ImportBackup(ctx, []byte(bad)); err == nil {
		t.Fatalf("expected corrupt pluginsArchiveBase64 to fail ImportBackup")
	}

	// Existing live plugin data must remain intact.
	if got := callKV(t, ctx, dst.rt, "get", "stay"); got != "intact" {
		t.Fatalf("live plugin data disturbed after failed import: got %v, want intact", got)
	}
}
