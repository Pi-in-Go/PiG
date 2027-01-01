// SPDX-License-Identifier: MIT

package sdk

import (
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/delta"
)

func TestBatchDRegistryTokensAndJSONEncoders(t *testing.T) {
	for _, tc := range []struct {
		name string
		got  struct {
			Kind    string
			Name    string
			Version int
		}
	}{
		{"config-files", struct {
			Kind    string
			Name    string
			Version int
		}{ConfigFiles.Kind, ConfigFiles.Name, ConfigFiles.Version}},
		{"kept-declarations", struct {
			Kind    string
			Name    string
			Version int
		}{KeptDeclarations.Kind, KeptDeclarations.Name, KeptDeclarations.Version}},
		{"locked-keeps", struct {
			Kind    string
			Name    string
			Version int
		}{LockedKeeps.Kind, LockedKeeps.Name, LockedKeeps.Version}},
		{"policy", struct {
			Kind    string
			Name    string
			Version int
		}{PolicySnapshots.Kind, PolicySnapshots.Name, PolicySnapshots.Version}},
	} {
		if tc.got.Kind != "registry" || tc.got.Version != 1 {
			t.Errorf("%s token = %+v", tc.name, tc.got)
		}
	}
	if ConfigFiles.Name != ConfigFilesRegistryName || KeptDeclarations.Name != KeptDeclarationsRegistryName ||
		LockedKeeps.Name != LockedKeepsRegistryName || PolicySnapshots.Name != PolicySnapshotsRegistryName {
		t.Fatal("registry token names drifted from upstream")
	}

	decl := ConfigFileDeclaration{Name: "mcp.json", Format: "json", Schema: delta.JsonObjectOf("type", "object"), Reporters: []string{"pi.mcp#keeper"}}
	obj := decl.JSON()
	if obj.Value("name") != "mcp.json" || obj.Value("format") != "json" {
		t.Fatalf("ConfigFileDeclaration.JSON = %+v", obj)
	}
	reporters, _ := obj.Value("reporters").([]any)
	if len(reporters) != 1 || reporters[0] != "pi.mcp#keeper" {
		t.Fatalf("reporters = %+v", reporters)
	}

	kept := KeptDeclaration{Keeper: "pi.mcp", Kind: "pi.mcp.server", Key: "linear", Layer: "pi", Prepared: delta.JsonObjectOf("transport", "http"), File: "mcp.json", Generation: 3}
	obj = kept.JSON()
	if obj.Value("keeper") != "pi.mcp" || obj.Value("key") != "linear" || obj.Value("generation") != float64(3) {
		t.Fatalf("KeptDeclaration.JSON = %+v", obj)
	}

	lockedKeep := LockedKeep{Kind: "acme.kind", Key: "one", Lock: LockedKeepLock{Kind: "acme.switch", Field: "on"}}
	obj = lockedKeep.JSON()
	lock, _ := obj.Value("lock").(*delta.JsonObject)
	if lock == nil || lock.Value("kind") != "acme.switch" || lock.Value("field") != "on" {
		t.Fatalf("LockedKeep.JSON = %+v", obj)
	}
}

func TestBatchDPolicySnapshotDecodeRefusalsAndProtection(t *testing.T) {
	raw := delta.JsonObjectOf(
		"generation", float64(4),
		"compiled", delta.JsonObjectOf("kinds", delta.JsonObjectOf("acme.k", nil, "acme.switch", nil)),
		"restricts", true,
		"gates", []any{delta.JsonObjectOf("kind", "acme.k", "entry", delta.JsonObjectOf(
			"kind", "applying", "since", float64(1000), "by", "admin", "seed", "seed-1",
			"fields", delta.JsonObjectOf("on", delta.JsonObjectOf("kind", "frozen")),
		))},
		"locked", []any{delta.JsonObjectOf("kind", "acme.switch", "entry", delta.JsonObjectOf(
			"kind", "locked", "by", "pi", "seed", "switch-1",
			"fields", delta.JsonObjectOf("on", delta.JsonObjectOf("kind", "value", "value", true)),
		))},
		"keeps", delta.JsonObjectOf("kept-1", delta.JsonObjectOf("kind", "acme.switch", "field", "on")),
	)
	now := DecodePolicySnapshot(raw)
	if now == nil || now.Generation != 4 || !now.Restricts {
		t.Fatalf("decoded snapshot = %+v", now)
	}
	if err := now.CheckLocks("acme.k", "seed-1", []LockChange{{Field: "on", From: true, To: false}}); err == nil || !strings.Contains(err.Error(), "locked by admin") {
		t.Fatalf("frozen refusal = %v", err)
	}
	if err := now.CheckLocks("acme.k", "seed-1", []LockChange{{Field: "on", From: true, To: true}}); err != nil {
		t.Fatalf("unchanged write refused: %v", err)
	}
	if err := now.CheckLocks("acme.switch", "switch-1", []LockChange{{Field: "on", From: true, To: false}}); err == nil || !strings.Contains(err.Error(), "locked by pi") {
		t.Fatalf("value lock refusal = %v", err)
	}
	if err := now.CheckLocks("acme.switch", "switch-1", []LockChange{{Field: "on", From: false, To: true}}); err != nil {
		t.Fatalf("bound value write refused: %v", err)
	}
	if lock, ok := now.Protects("kept-1"); !ok || lock.Kind != "acme.switch" || lock.Field != "on" {
		t.Fatalf("Protects = %+v %v", lock, ok)
	}
	// A locked-off switch does not protect.
	rawOff := delta.JsonObjectOf(
		"generation", float64(4), "gates", []any{},
		"compiled", delta.JsonObjectOf("kinds", delta.JsonObjectOf("acme.switch", nil)),
		"locked", []any{delta.JsonObjectOf("kind", "acme.switch", "entry", delta.JsonObjectOf(
			"kind", "locked", "by", "pi", "seed", "switch-1",
			"fields", delta.JsonObjectOf("on", delta.JsonObjectOf("kind", "value", "value", false)),
		))},
		"keeps", delta.JsonObjectOf("kept-1", delta.JsonObjectOf("kind", "acme.switch", "field", "on")),
	)
	if _, ok := DecodePolicySnapshot(rawOff).Protects("kept-1"); ok {
		t.Fatal("locked-off switch protected its kept thing")
	}
	// Pre-install snapshot is unavailable, never an allow.
	if now := DecodePolicySnapshot(nil); now != nil {
		t.Fatalf("nil snapshot decoded to %+v", now)
	}
	var unavailable *PolicyNow
	if err := unavailable.CheckLocks("acme.k", "seed-1", []LockChange{{Field: "on", From: false, To: true}}); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("nil snapshot CheckLocks = %v, want unavailable", err)
	}
}
