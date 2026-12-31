// SPDX-License-Identifier: MIT

package runtime

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	chordhost "github.com/Pi-in-Go/PiG/chord/next/host"
)

func jsonObjStr(v delta.JsonValue, key string) string {
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return ""
	}
	s, _ := obj.Value(key).(string)
	return s
}

func TestRuntimeSecretRecordsBindingAcrossApply(t *testing.T) {
	homeDir := t.TempDir()
	workDir := t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	rt, err := Start(ctx, Options{
		Name:    "record-binding-test",
		HomeDir: homeDir,
		CWD:     workDir,
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer closeCancel()
		if err := rt.Close(closeCtx); err != nil {
			t.Errorf("runtime.Close: %v", err)
		}
	}()

	st := rt.Status()
	if !st.ChordActive {
		t.Fatalf("expected ChordActive=true, err=%q", st.ChordError)
	}
	chordApp := rt.ChordApp()
	if chordApp == nil || chordApp.Host == nil {
		t.Fatalf("expected live ChordApp and Host")
	}

	ownerThing, err := rt.CreateThing(WorkspaceThing{
		Name: "Synthetic Record Owner",
		Kind: "notes.note",
	})
	if err != nil || ownerThing.ID == "" {
		t.Fatalf("CreateThing: id=%q err=%v", ownerThing.ID, err)
	}

	readyTimeout := 5 * time.Second
	records, err := chordApp.Host.Get(ctx, secrets.SecretRecords, delta.NewJsonObject(0), chordhost.GetOptions{
		ReadyTimeout: &readyTimeout,
	})
	if err != nil {
		t.Fatalf("Host.Get(SecretRecords): %v", err)
	}
	defer records.Release()

	writer := "test-writer-1"
	if _, err := records.Call("beginWrites", delta.JsonObjectOf("writer", writer), ctx); err != nil {
		t.Fatalf("beginWrites: %v", err)
	}

	// Live owner is accepted; nonexistent owner is rejected by both checkOwner and reserve.
	if _, err := records.Call("checkOwner", delta.JsonObjectOf("thing", ownerThing.ID), ctx); err != nil {
		t.Fatalf("checkOwner(%q): %v", ownerThing.ID, err)
	}
	missingOwner := "nonexistent-owner-thing"
	if _, err := records.Call("checkOwner", delta.JsonObjectOf("thing", missingOwner), ctx); err == nil {
		t.Fatalf("checkOwner(%q) = nil, want error for nonexistent owner", missingOwner)
	}
	missingReserve, err := records.Call("reserve", delta.JsonObjectOf(
		"writer", writer,
		"thing", missingOwner,
		"tokenHash", "synthetic-missing-owner-hash",
		"reference", "synthetic-missing-owner-ref",
		"vault", "synthetic-vault",
		"revision", "rev-missing",
	), ctx)
	if err != nil {
		t.Fatalf("reserve(missing owner): %v", err)
	}
	if got := jsonObjStr(missingReserve, "kind"); got != "changed" {
		t.Fatalf("reserve(missing owner) kind = %q, want %q", got, "changed")
	}

	// Reserve, commit, verify binding, and query synthetic local record metadata.
	writeArgs := delta.JsonObjectOf(
		"writer", writer,
		"thing", ownerThing.ID,
		"tokenHash", "synthetic-token-hash-1",
		"reference", "synthetic-ref-1",
		"vault", "synthetic-vault-1",
		"revision", "rev-1",
	)
	identityArgs := delta.JsonObjectOf(
		"thing", ownerThing.ID,
		"tokenHash", "synthetic-token-hash-1",
		"reference", "synthetic-ref-1",
		"vault", "synthetic-vault-1",
	)

	res, err := records.Call("reserve", writeArgs, ctx)
	if err != nil || jsonObjStr(res, "kind") != "reserved" {
		t.Fatalf("reserve = (%v, %v), want kind=reserved", res, err)
	}
	res, err = records.Call("commit", writeArgs, ctx)
	if err != nil || jsonObjStr(res, "kind") != "committed" {
		t.Fatalf("commit = (%v, %v), want kind=committed", res, err)
	}
	bound, err := records.Call("isBound", identityArgs, ctx)
	if err != nil || bound != true {
		t.Fatalf("isBound before Apply = (%v, %v), want true", bound, err)
	}

	secretQueries := records.Queries("secrets")
	if secretQueries == nil || secretQueries["one"] == nil || secretQueries["ofThing"] == nil {
		t.Fatalf("expected secrets queries one and ofThing, got %v", secretQueries)
	}
	onePage, err := secretQueries["one"].Page(
		delta.JsonObjectOf("tokenHash", "synthetic-token-hash-1", "thing", ownerThing.ID),
		10,
		ctx,
		contracts.QueryPageOptions{},
	)
	if err != nil || len(onePage.Items) != 1 {
		t.Fatalf("secrets.one before Apply = (%d items, %v), want 1 item", len(onePage.Items), err)
	}
	if gotRef := jsonObjStr(onePage.Items[0], "reference"); gotRef != "synthetic-ref-1" {
		t.Fatalf("secrets.one reference = %q, want %q", gotRef, "synthetic-ref-1")
	}

	// Trigger a live Chord hot Apply by editing the seeded built-in plugin.
	serverTS := filepath.Join(st.BuiltinPluginsDir, DefaultPluginDir, "server.ts")
	raw, err := os.ReadFile(serverTS)
	if err != nil {
		t.Fatalf("read seeded server.ts: %v", err)
	}
	updated := strings.Replace(string(raw), `greeting: constant("`, `greeting: constant("After reload: `, 1)
	if err := os.WriteFile(serverTS, []byte(updated), 0o644); err != nil {
		t.Fatalf("write updated server.ts: %v", err)
	}

	applyRes, err := rt.Apply(ctx)
	if err != nil || !applyRes.OK || applyRes.RolledBack || !slices.Contains(applyRes.ReloadedPlugins, DefaultPluginName) {
		t.Fatalf("runtime.Apply: err=%v res=%+v", err, applyRes)
	}

	// Verify the held typed reference remains usable for reads, owner rejection, and mutations after Apply.
	bound, err = records.Call("isBound", identityArgs, ctx)
	if err != nil || bound != true {
		t.Fatalf("isBound after Apply = (%v, %v), want true", bound, err)
	}
	ofThingPage, err := secretQueries["ofThing"].Page(
		delta.JsonObjectOf("thing", ownerThing.ID),
		10,
		ctx,
		contracts.QueryPageOptions{},
	)
	if err != nil || len(ofThingPage.Items) != 1 {
		t.Fatalf("secrets.ofThing after Apply = (%d items, %v), want 1 item", len(ofThingPage.Items), err)
	}
	if _, err := records.Call("checkOwner", delta.JsonObjectOf("thing", missingOwner), ctx); err == nil {
		t.Fatalf("checkOwner(%q) after Apply = nil, want error for nonexistent owner", missingOwner)
	}
	if _, err := records.Call("remove", delta.JsonObjectOf("tokenHash", "synthetic-token-hash-1", "thing", ownerThing.ID), ctx); err != nil {
		t.Fatalf("remove after Apply: %v", err)
	}
	bound, err = records.Call("isBound", identityArgs, ctx)
	if err != nil || bound != false {
		t.Fatalf("isBound after remove = (%v, %v), want false", bound, err)
	}
	ofThingPage, err = secretQueries["ofThing"].Page(
		delta.JsonObjectOf("thing", ownerThing.ID),
		10,
		ctx,
		contracts.QueryPageOptions{},
	)
	if err != nil || len(ofThingPage.Items) != 0 {
		t.Fatalf("secrets.ofThing after remove = (%d items, %v), want 0 items", len(ofThingPage.Items), err)
	}
}
