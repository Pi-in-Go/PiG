package roamsecrets

import (
	"regexp"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

var fingerprintRe = regexp.MustCompile(`^[a-f0-9]{64}$`)

// RegisteredVault identifies a vault Thing and its key's lowercase hex SHA-256 fingerprint.
// Upstream: apps/p4/plugins/secrets/vault-selection.ts:7-8.
type RegisteredVault struct {
	Vault       string `json:"vault"`
	Fingerprint string `json:"fingerprint"`
}

// MigrationTarget is a destination vault during prepare/verify before switching.
type MigrationTarget struct {
	Vault       string  `json:"vault"`
	Fingerprint *string `json:"fingerprint"`
}

// ActiveMigration holds either Target (pre-switch) or Source (post-switch, moving ciphertext).
type ActiveMigration struct {
	Target *MigrationTarget `json:"target,omitempty"`
	Source *RegisteredVault `json:"source,omitempty"`
}

// VaultSelection is the persisted vault custody document (`pi.secrets.vault-custody` v2).
// Upstream: apps/p4/plugins/secrets/vault-selection.ts:19-20.
type VaultSelection struct {
	PrimaryVault    *RegisteredVault `json:"primaryVault"`
	ActiveMigration *ActiveMigration `json:"activeMigration"`
}

// VaultSelectionChange represents one valid migration command.
// Upstream: apps/p4/plugins/secrets/vault-selection.ts:50-57.
type VaultSelectionChange struct {
	Kind   string           `json:"kind"` // "prepare" | "verify" | "switch" | "cancel" | "complete"
	Vault  string           `json:"vault,omitempty"`
	Target *RegisteredVault `json:"target,omitempty"`
}

// Schemas matching apps/p4/plugins/secrets/vault-selection.ts.
var (
	FingerprintSchema = contracts.Str(contracts.Pattern(`^[a-f0-9]{64}$`))

	RegisteredVaultSchema = contracts.Obj(
		contracts.Prop("vault", contracts.Str()),
		contracts.Prop("fingerprint", FingerprintSchema),
	)

	ActiveMigrationSchema = contracts.Union([]contracts.Schema{
		contracts.Nul(),
		contracts.Obj(contracts.Prop("target", contracts.Obj(
			contracts.Prop("vault", contracts.Str()),
			contracts.Prop("fingerprint", contracts.Union([]contracts.Schema{FingerprintSchema, contracts.Nul()})),
		))),
		contracts.Obj(contracts.Prop("source", RegisteredVaultSchema)),
	})

	VaultSelectionSchema = contracts.Obj(
		contracts.Prop("primaryVault", contracts.Union([]contracts.Schema{RegisteredVaultSchema, contracts.Nul()})),
		contracts.Prop("activeMigration", ActiveMigrationSchema),
	)

	VaultSelectionChangeSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("prepare")), contracts.Prop("vault", contracts.Str())),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("verify")), contracts.Prop("target", RegisteredVaultSchema)),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("switch"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("cancel"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("complete"))),
	})
)

func isValidRegisteredVault(v *RegisteredVault) bool {
	return v != nil && v.Vault != "" && fingerprintRe.MatchString(v.Fingerprint)
}

// CheckedVaultSelection validates a VaultSelection loaded from Chord's persisted document.
// Upstream: apps/p4/plugins/secrets/vault-selection.ts:23-37.
func CheckedVaultSelection(state VaultSelection) (VaultSelection, error) {
	if state.PrimaryVault != nil && !isValidRegisteredVault(state.PrimaryVault) {
		return VaultSelection{}, SecretError(ErrAccessDenied)
	}
	if state.ActiveMigration == nil {
		return state, nil
	}
	if state.PrimaryVault == nil {
		return VaultSelection{}, SecretError(ErrAccessDenied)
	}
	am := state.ActiveMigration
	if (am.Target == nil) == (am.Source == nil) {
		return VaultSelection{}, SecretError(ErrAccessDenied)
	}
	var otherVault string
	var otherFP string
	var hasFP bool
	if am.Target != nil {
		if am.Target.Vault == "" {
			return VaultSelection{}, SecretError(ErrAccessDenied)
		}
		otherVault = am.Target.Vault
		if am.Target.Fingerprint != nil {
			if !fingerprintRe.MatchString(*am.Target.Fingerprint) {
				return VaultSelection{}, SecretError(ErrAccessDenied)
			}
			otherFP = *am.Target.Fingerprint
			hasFP = true
		}
	} else {
		if !isValidRegisteredVault(am.Source) {
			return VaultSelection{}, SecretError(ErrAccessDenied)
		}
		otherVault = am.Source.Vault
		otherFP = am.Source.Fingerprint
		hasFP = true
	}
	if otherVault == state.PrimaryVault.Vault || (hasFP && otherFP == state.PrimaryVault.Fingerprint) {
		return VaultSelection{}, SecretError(ErrAccessDenied)
	}
	return state, nil
}

// KeyFor resolves only a custodian recorded as readable in state.
// Upstream: apps/p4/plugins/secrets/vault-selection.ts:40-48.
func KeyFor(state VaultSelection, vault string) (RegisteredVault, error) {
	if state.PrimaryVault == nil {
		return RegisteredVault{}, SecretError(ErrKeyMissing)
	}
	if state.PrimaryVault.Vault == vault {
		return *state.PrimaryVault, nil
	}
	if state.ActiveMigration != nil && state.ActiveMigration.Source != nil && state.ActiveMigration.Source.Vault == vault {
		return *state.ActiveMigration.Source, nil
	}
	return RegisteredVault{}, SecretError(ErrAccessDenied)
}

// AdvanceVaultSelection returns the next VaultSelection for a valid migration command,
// rejecting commands invalid for the current stage with `pi.secrets.vault-failed`.
// Upstream: apps/p4/plugins/secrets/vault-selection.ts:60-95.
func AdvanceVaultSelection(state VaultSelection, change VaultSelectionChange) (VaultSelection, error) {
	if state.PrimaryVault == nil {
		return VaultSelection{}, SecretError(ErrVaultFailed)
	}
	pv := state.PrimaryVault
	am := state.ActiveMigration

	switch change.Kind {
	case "prepare":
		if am == nil && change.Vault != "" && pv.Vault != change.Vault {
			return VaultSelection{
				PrimaryVault: pv,
				ActiveMigration: &ActiveMigration{
					Target: &MigrationTarget{Vault: change.Vault, Fingerprint: nil},
				},
			}, nil
		}
	case "verify":
		if am != nil && am.Target != nil && am.Target.Fingerprint == nil &&
			change.Target != nil && am.Target.Vault == change.Target.Vault &&
			isValidRegisteredVault(change.Target) && pv.Fingerprint != change.Target.Fingerprint {
			fp := change.Target.Fingerprint
			return VaultSelection{
				PrimaryVault: pv,
				ActiveMigration: &ActiveMigration{
					Target: &MigrationTarget{Vault: change.Target.Vault, Fingerprint: &fp},
				},
			}, nil
		}
	case "switch":
		if am != nil && am.Target != nil && am.Target.Fingerprint != nil {
			fp := *am.Target.Fingerprint
			nextPrimary := &RegisteredVault{Vault: am.Target.Vault, Fingerprint: fp}
			srcCopy := *pv
			return VaultSelection{
				PrimaryVault:    nextPrimary,
				ActiveMigration: &ActiveMigration{Source: &srcCopy},
			}, nil
		}
	case "cancel":
		if am == nil || am.Target != nil {
			return VaultSelection{PrimaryVault: pv, ActiveMigration: nil}, nil
		}
	case "complete":
		if am != nil && am.Source != nil {
			return VaultSelection{PrimaryVault: pv, ActiveMigration: nil}, nil
		}
	}
	return VaultSelection{}, SecretError(ErrVaultFailed)
}

func vaultSelectionToJSON(s VaultSelection) *delta.JsonObject {
	var pv delta.JsonValue
	if s.PrimaryVault != nil {
		pv = delta.JsonObjectOf("vault", s.PrimaryVault.Vault, "fingerprint", s.PrimaryVault.Fingerprint)
	}
	var am delta.JsonValue
	if s.ActiveMigration != nil {
		if s.ActiveMigration.Target != nil {
			var fp delta.JsonValue
			if s.ActiveMigration.Target.Fingerprint != nil {
				fp = *s.ActiveMigration.Target.Fingerprint
			}
			am = delta.JsonObjectOf("target", delta.JsonObjectOf(
				"vault", s.ActiveMigration.Target.Vault,
				"fingerprint", fp,
			))
		} else if s.ActiveMigration.Source != nil {
			am = delta.JsonObjectOf("source", delta.JsonObjectOf(
				"vault", s.ActiveMigration.Source.Vault,
				"fingerprint", s.ActiveMigration.Source.Fingerprint,
			))
		}
	}
	return delta.JsonObjectOf("primaryVault", pv, "activeMigration", am)
}

func vaultSelectionFromJSON(obj *delta.JsonObject) (VaultSelection, bool) {
	if obj == nil {
		return VaultSelection{}, false
	}
	var out VaultSelection
	if rawPV := obj.Value("primaryVault"); rawPV != nil {
		pvObj, ok := rawPV.(*delta.JsonObject)
		if !ok {
			return VaultSelection{}, false
		}
		v, _ := pvObj.Value("vault").(string)
		fp, _ := pvObj.Value("fingerprint").(string)
		out.PrimaryVault = &RegisteredVault{Vault: v, Fingerprint: fp}
	}
	if rawAM := obj.Value("activeMigration"); rawAM != nil {
		amObj, ok := rawAM.(*delta.JsonObject)
		if !ok {
			return VaultSelection{}, false
		}
		if rawT := amObj.Value("target"); rawT != nil {
			tObj, ok := rawT.(*delta.JsonObject)
			if !ok {
				return VaultSelection{}, false
			}
			v, _ := tObj.Value("vault").(string)
			var fpPtr *string
			if s, ok := tObj.Value("fingerprint").(string); ok {
				fpPtr = &s
			}
			out.ActiveMigration = &ActiveMigration{Target: &MigrationTarget{Vault: v, Fingerprint: fpPtr}}
		} else if rawS := amObj.Value("source"); rawS != nil {
			sObj, ok := rawS.(*delta.JsonObject)
			if !ok {
				return VaultSelection{}, false
			}
			v, _ := sObj.Value("vault").(string)
			fp, _ := sObj.Value("fingerprint").(string)
			out.ActiveMigration = &ActiveMigration{Source: &RegisteredVault{Vault: v, Fingerprint: fp}}
		}
	}
	return out, true
}

func vaultSelectionChangeFromJSON(obj *delta.JsonObject) (VaultSelectionChange, bool) {
	if obj == nil {
		return VaultSelectionChange{}, false
	}
	kind, _ := obj.Value("kind").(string)
	out := VaultSelectionChange{Kind: kind}
	switch kind {
	case "prepare":
		out.Vault, _ = obj.Value("vault").(string)
	case "verify":
		if tObj, ok := obj.Value("target").(*delta.JsonObject); ok && tObj != nil {
			v, _ := tObj.Value("vault").(string)
			fp, _ := tObj.Value("fingerprint").(string)
			out.Target = &RegisteredVault{Vault: v, Fingerprint: fp}
		}
	}
	return out, kind != ""
}

func vaultSelectionChangeToJSON(c VaultSelectionChange) *delta.JsonObject {
	switch c.Kind {
	case "prepare":
		return delta.JsonObjectOf("kind", "prepare", "vault", c.Vault)
	case "verify":
		var target delta.JsonValue
		if c.Target != nil {
			target = delta.JsonObjectOf("vault", c.Target.Vault, "fingerprint", c.Target.Fingerprint)
		}
		return delta.JsonObjectOf("kind", "verify", "target", target)
	default:
		return delta.JsonObjectOf("kind", c.Kind)
	}
}
