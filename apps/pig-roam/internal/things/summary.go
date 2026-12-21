package things

import (
	"fmt"
	"math"
	"slices"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Summary declarations and evolution checks ported from apps/p4/plugins/things/summary.ts.

// SummaryDeclaration is a kind's summary declaration (apps/p4/plugins/things/summary.ts:18).
type SummaryDeclaration struct {
	Version int
	Schema  contracts.Schema
	Fields  []string
	Migrate func(old delta.JsonValue, fromVersion int) (delta.JsonValue, error)
}

// SummaryFieldRef names one declared field of a summary for Selection predicates
// (apps/p4/plugins/things/summary.ts:33).
type SummaryFieldRef struct {
	Kind  string // always "summary"
	Field string
}

// DefinedSummary is a validated summary declaration with Field() lookup (apps/p4/plugins/things/summary.ts:36).
type DefinedSummary struct {
	SummaryDeclaration
}

// Field returns a SummaryFieldRef for a declared field or an error if undeclared
// (apps/p4/plugins/things/summary.ts:59).
func (s *DefinedSummary) Field(name string) (SummaryFieldRef, error) {
	if !slices.Contains(s.Fields, name) {
		return SummaryFieldRef{}, fmt.Errorf("the summary declares no field %s", name)
	}
	return SummaryFieldRef{Kind: "summary", Field: name}, nil
}

const maxSafeInteger = 9007199254740991 // 2^53 - 1

// DefineSummary validates and constructs a DefinedSummary (apps/p4/plugins/things/summary.ts:46).
func DefineSummary(decl SummaryDeclaration) (*DefinedSummary, error) {
	if decl.Version < 1 || int64(decl.Version) > maxSafeInteger {
		return nil, fmt.Errorf("a summary's version is a safe integer of 1 or more, not %d", decl.Version)
	}
	if decl.Version > 1 && decl.Migrate == nil {
		return nil, fmt.Errorf("a summary of version %d migrates the one before", decl.Version)
	}
	obj, ok := decl.Schema.Node.(*delta.JsonObject)
	if !ok || obj == nil || obj.Value("type") != "object" {
		return nil, fmt.Errorf("a summary's schema is an object")
	}
	// Verify schema is valid against Chord's snapshot rules.
	if _, err := contracts.SnapshotSchema(decl.Schema, "summary"); err != nil {
		return nil, err
	}
	decl.Fields = slices.Clone(decl.Fields)
	return &DefinedSummary{SummaryDeclaration: decl}, nil
}

// DefineSummaryFloat validates a float64 version (matching JS safe-integer checks for tests).
func DefineSummaryFloat(version float64, schema contracts.Schema, fields []string, migrate func(old delta.JsonValue, fromVersion int) (delta.JsonValue, error)) (*DefinedSummary, error) {
	if math.IsNaN(version) || math.IsInf(version, 0) || math.Trunc(version) != version || version < 1 || version > float64(maxSafeInteger) {
		return nil, fmt.Errorf("a summary's version is a safe integer of 1 or more, not %v", version)
	}
	return DefineSummary(SummaryDeclaration{
		Version: int(version),
		Schema:  schema,
		Fields:  fields,
		Migrate: migrate,
	})
}

// SummaryForm is a summary's recorded form per kind: its version and schema fingerprint
// (apps/p4/plugins/things/summary.ts:68).
type SummaryForm struct {
	Version     int
	Fingerprint string
}

// SummaryFormOf computes the SummaryForm of declared for kind (apps/p4/plugins/things/summary.ts:74).
func SummaryFormOf(kind string, declared *DefinedSummary) (SummaryForm, error) {
	snap, err := contracts.SnapshotSchema(declared.Schema, kind+"'s summary")
	if err != nil {
		return SummaryForm{}, err
	}
	fp, err := contracts.FingerprintOf(snap.Normal)
	if err != nil {
		return SummaryForm{}, err
	}
	return SummaryForm{Version: declared.Version, Fingerprint: fp}, nil
}

// NextSummaryRefusal returns why kind's summary of form next cannot follow before, or "" if allowed
// (apps/p4/plugins/things/summary.ts:83).
func NextSummaryRefusal(kind string, before *SummaryForm, next SummaryForm) string {
	if before == nil {
		return ""
	}
	if next.Version < before.Version {
		return fmt.Sprintf("%s: its summary's version goes down (%d to %d)", kind, before.Version, next.Version)
	}
	if next.Version == before.Version && next.Fingerprint != before.Fingerprint {
		return fmt.Sprintf("%s: a new summary shape needs a higher version than %d", kind, before.Version)
	}
	return ""
}

// CheckNextSummary returns an error unless next can follow before (apps/p4/plugins/things/summary.ts:98).
func CheckNextSummary(kind string, before, next *DefinedSummary) error {
	if before == nil || next == before {
		return nil
	}
	bf, err := SummaryFormOf(kind, before)
	if err != nil {
		return err
	}
	nf, err := SummaryFormOf(kind, next)
	if err != nil {
		return err
	}
	if msg := NextSummaryRefusal(kind, &bf, nf); msg != "" {
		return fmt.Errorf("%s", msg)
	}
	return nil
}
