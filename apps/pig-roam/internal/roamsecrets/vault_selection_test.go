package roamsecrets

import (
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

var (
	fpA = strings.Repeat("a", 64)
	fpB = strings.Repeat("b", 64)
)

// Ports apps/p4/plugins/secrets/test/messages.test.ts & vault-backends.test.ts.
func TestMessagesAndSanitizeVaultError(t *testing.T) {
	if Messages.Namespace != PluginName {
		t.Fatalf("Messages.Namespace = %q, want %q", Messages.Namespace, PluginName)
	}
	for _, key := range []string{"itemMissing", "itemUnreadable", "keyMissing", "accessDenied", "vaultFailed"} {
		txt, err := Messages.T(key)
		if err != nil || txt == "" || txt == key {
			t.Fatalf("Messages.T(%q) = (%q, %v)", key, txt, err)
		}
	}
	de, err := surfaces.DefineMessages(PluginName,
		surfaces.LocaleCatalog{Locale: "en", Catalog: surfaces.Catalog{"vaultFailed": "The saved value could not be accessed. Try again."}},
		surfaces.LocaleCatalog{Locale: "de", Catalog: surfaces.Catalog{"vaultFailed": "Der gespeicherte Wert konnte nicht gelesen werden."}},
	)
	if err != nil {
		t.Fatalf("DefineMessages de: %v", err)
	}
	if txt, err := de.T("vaultFailed"); err != nil || txt == "" {
		t.Fatalf("de fallback T: (%q, %v)", txt, err)
	}

	if got := SanitizeVaultError(SecretError(ErrItemUnreadable)); got.Code != PluginID("item-unreadable") {
		t.Fatalf("SanitizeVaultError(item-unreadable) = %q", got.Code)
	}
	if got := SanitizeVaultError(SecretError(ErrKeyMissing)); got.Code != PluginID("key-missing") {
		t.Fatalf("SanitizeVaultError(key-missing) = %q", got.Code)
	}
	if got := SanitizeVaultError(SecretError(ErrAccessDenied)); got.Code != PluginID("access-denied") {
		t.Fatalf("SanitizeVaultError(access-denied) = %q", got.Code)
	}
	if got := SanitizeVaultError(SecretError(ErrItemMissing)); got.Code != PluginID("vault-failed") {
		t.Fatalf("SanitizeVaultError(item-missing) = %q, want vault-failed", got.Code)
	}
	if got := SanitizeVaultError(data.NewPluginError("other.plugin.err", "secret internal /tmp/key leak", nil)); got.Code != PluginID("vault-failed") {
		t.Fatalf("SanitizeVaultError(unknown) = %q, want vault-failed", got.Code)
	}
}

func TestVaultSelectionValidationAndTransitions(t *testing.T) {
	v1 := &RegisteredVault{Vault: "v1", Fingerprint: fpA}
	v2 := RegisteredVault{Vault: "v2", Fingerprint: fpB}

	t.Run("CheckedVaultSelection enforces invariants", func(t *testing.T) {
		if _, err := CheckedVaultSelection(VaultSelection{}); err != nil {
			t.Fatalf("empty selection should be valid: %v", err)
		}
		if _, err := CheckedVaultSelection(VaultSelection{PrimaryVault: &RegisteredVault{Vault: "v1", Fingerprint: "bad"}}); err == nil {
			t.Fatalf("bad fingerprint should fail")
		}
		if _, err := CheckedVaultSelection(VaultSelection{
			PrimaryVault:    nil,
			ActiveMigration: &ActiveMigration{Target: &MigrationTarget{Vault: "v2"}},
		}); err == nil {
			t.Fatalf("migration without primaryVault should fail")
		}
		if _, err := CheckedVaultSelection(VaultSelection{
			PrimaryVault:    v1,
			ActiveMigration: &ActiveMigration{Target: &MigrationTarget{Vault: "v1"}},
		}); err == nil {
			t.Fatalf("same vault target should fail")
		}
		if _, err := CheckedVaultSelection(VaultSelection{
			PrimaryVault:    v1,
			ActiveMigration: &ActiveMigration{Source: &RegisteredVault{Vault: "v2", Fingerprint: fpA}},
		}); err == nil {
			t.Fatalf("same fingerprint source should fail")
		}
		if _, err := CheckedVaultSelection(VaultSelection{
			PrimaryVault:    v1,
			ActiveMigration: &ActiveMigration{Source: &v2},
		}); err != nil {
			t.Fatalf("valid source migration rejected: %v", err)
		}
	})

	t.Run("KeyFor resolves primary and migration source only", func(t *testing.T) {
		if _, err := KeyFor(VaultSelection{}, "v1"); err == nil || err.(*data.PluginError).Code != PluginID("key-missing") {
			t.Fatalf("empty KeyFor = %v", err)
		}
		sel := VaultSelection{
			PrimaryVault:    v1,
			ActiveMigration: &ActiveMigration{Source: &v2},
		}
		got1, err := KeyFor(sel, "v1")
		if err != nil || got1 != *v1 {
			t.Fatalf("KeyFor(v1) = (%+v, %v)", got1, err)
		}
		got2, err := KeyFor(sel, "v2")
		if err != nil || got2 != v2 {
			t.Fatalf("KeyFor(v2) = (%+v, %v)", got2, err)
		}
		if _, err := KeyFor(sel, "v3"); err == nil || err.(*data.PluginError).Code != PluginID("access-denied") {
			t.Fatalf("KeyFor(v3) = %v, want access-denied", err)
		}
		// Pre-switch target is not yet readable.
		pre := VaultSelection{
			PrimaryVault:    v1,
			ActiveMigration: &ActiveMigration{Target: &MigrationTarget{Vault: "v2", Fingerprint: &fpB}},
		}
		if _, err := KeyFor(pre, "v2"); err == nil || err.(*data.PluginError).Code != PluginID("access-denied") {
			t.Fatalf("KeyFor(target) = %v, want access-denied", err)
		}
	})

	t.Run("AdvanceVaultSelection enforces full state machine", func(t *testing.T) {
		if _, err := AdvanceVaultSelection(VaultSelection{}, VaultSelectionChange{Kind: "prepare", Vault: "v2"}); err == nil {
			t.Fatalf("prepare without primary should fail")
		}
		s0 := VaultSelection{PrimaryVault: v1}
		s1, err := AdvanceVaultSelection(s0, VaultSelectionChange{Kind: "prepare", Vault: "v2"})
		if err != nil || s1.ActiveMigration == nil || s1.ActiveMigration.Target == nil || s1.ActiveMigration.Target.Vault != "v2" {
			t.Fatalf("prepare = (%+v, %v)", s1, err)
		}
		// Switch before verify fails.
		if _, err := AdvanceVaultSelection(s1, VaultSelectionChange{Kind: "switch"}); err == nil {
			t.Fatalf("switch before verify should fail")
		}
		// Verify with primary fingerprint fails.
		if _, err := AdvanceVaultSelection(s1, VaultSelectionChange{Kind: "verify", Target: &RegisteredVault{Vault: "v2", Fingerprint: fpA}}); err == nil {
			t.Fatalf("verify reusing primary fingerprint should fail")
		}
		s2, err := AdvanceVaultSelection(s1, VaultSelectionChange{Kind: "verify", Target: &v2})
		if err != nil || s2.ActiveMigration.Target.Fingerprint == nil || *s2.ActiveMigration.Target.Fingerprint != fpB {
			t.Fatalf("verify = (%+v, %v)", s2, err)
		}
		// Cancel works while target stage.
		cancelled, err := AdvanceVaultSelection(s2, VaultSelectionChange{Kind: "cancel"})
		if err != nil || cancelled.ActiveMigration != nil || *cancelled.PrimaryVault != *v1 {
			t.Fatalf("cancel = (%+v, %v)", cancelled, err)
		}
		// Switch promotes target to primary and moves v1 to source.
		s3, err := AdvanceVaultSelection(s2, VaultSelectionChange{Kind: "switch"})
		if err != nil || s3.PrimaryVault.Vault != "v2" || s3.ActiveMigration.Source == nil || s3.ActiveMigration.Source.Vault != "v1" {
			t.Fatalf("switch = (%+v, %v)", s3, err)
		}
		// Cancel fails after switch.
		if _, err := AdvanceVaultSelection(s3, VaultSelectionChange{Kind: "cancel"}); err == nil {
			t.Fatalf("cancel after switch should fail")
		}
		// Complete finishes migration.
		s4, err := AdvanceVaultSelection(s3, VaultSelectionChange{Kind: "complete"})
		if err != nil || s4.ActiveMigration != nil || s4.PrimaryVault.Vault != "v2" {
			t.Fatalf("complete = (%+v, %v)", s4, err)
		}
	})
}
