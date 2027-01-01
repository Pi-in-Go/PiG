// SPDX-License-Identifier: MIT

package runtime

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
)

func TestFailedWorkerImportKeepsPluginData(t *testing.T) {
	ctx := context.Background()
	r := startPluginLab(t, func(p string) { writePlugin(t, p, "kv", kvPluginServer) }).rt
	callKV(t, ctx, r, "put", delta.JsonObjectOf("k", "key", "v", "past"))
	raw, err := r.ExportBackup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var b BackupBundle
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	omissions := strings.Join(b.NotIncluded, " ")
	for _, want := range []string{"server/store.sqlite", "workspace", "worker", "plugin files"} {
		if !strings.Contains(omissions, want) {
			t.Errorf("missing exclusion %s", want)
		}
	}
	callKV(t, ctx, r, "put", delta.JsonObjectOf("k", "key", "v", "present"))
	b.ChordArchives = []BackupChordArchive{{Kind: SessionHostKind.Kind, Key: "one", Archive64: base64.StdEncoding.EncodeToString([]byte("not a tar"))}}
	raw, err = json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.ImportBackup(ctx, raw); err == nil {
		t.Fatal("invalid worker archive accepted")
	}
	if got := callKV(t, ctx, r, "get", "key"); got != "present" {
		t.Fatalf("failed import replaced live value: %v", got)
	}
}

func TestPluginBackupDistinguishesMissingFromCorrupt(t *testing.T) {
	rt := startForBackup(t)
	ctx := context.Background()
	raw, err := rt.ExportBackup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var bundle BackupBundle
	if err = json.Unmarshal(raw, &bundle); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(bundle.NotIncluded, " "), "JavaScript plugin store") {
		t.Error("missing store not disclosed")
	}
	for _, bad := range []string{`""`, `null`, `"\n"`} {
		raw := []byte(`{"format":"pig-roam-backup/v1","pluginsArchiveBase64":` + bad + `,"providers":{"defaultModel":"changed"}}`)
		if _, err = rt.ImportBackup(ctx, raw); err == nil {
			t.Errorf("present but corrupt archive %s accepted", bad)
		}
		if rt.GetProvidersConfig().DefaultModel == "changed" {
			t.Error("invalid import changed providers")
		}
	}
}

func TestNoPhantomScheduledBackup(t *testing.T) {
	r := startPluginLab(t, nil).rt
	owner := things.PersonCaller(r.ThingsWorld().MachineOwner())
	snap, err := r.SetBackupEnabled(context.Background(), owner, "", true)
	if err == nil || !strings.Contains(err.Error(), "not available") || snap.Enabled {
		t.Fatalf("enable reported %+v, %v without an uploader", snap, err)
	}
	settings, err := r.BackupSettings(owner, "")
	if err != nil || settings.Enabled {
		t.Fatalf("saved phantom backup: %+v %v", settings, err)
	}
}
