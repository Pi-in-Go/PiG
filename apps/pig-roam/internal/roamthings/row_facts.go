package roamthings

import (
	"fmt"
	"math"
	"reflect"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// Row facts (touchedAt, attention, summary) validation, writes, and summary migration.
// Upstream: apps/p4/src/things/row-facts.ts.

// RowSummaryDeclaration describes a kind's active summary schema and migration function.
type RowSummaryDeclaration struct {
	Version  int
	Validate func(v any) string // returns "" when valid, else refusal reason
	Migrate  func(old any, from int) (any, error)
}

// SummaryInUse pairs a kind's active summary declaration with its recorded SummaryForm.
type SummaryInUse struct {
	Declaration *RowSummaryDeclaration
	Form        things.SummaryForm
}

// FactsKinds answers what level a kind lives at and what summary declaration its registration declares.
type FactsKinds interface {
	LevelOf(kind string) string // "thing", "workspace", or ""
	Declared(kind string) *RowSummaryDeclaration
}

// SummariesLookup provides the currently active SummaryInUse for a kind.
type SummariesLookup interface {
	InUse(kind string) *SummaryInUse
}

// RowFactsArgs are the arguments to RowFacts.Set (nil pointer fields stay unchanged).
type RowFactsArgs struct {
	Row        string
	Kind       string
	TouchedAt  *int64
	Attention  *things.Attention
	Summary    any
	HasSummary bool
}

// RowFacts writes row facts against Caches after validating kind, row ownership,
// summary schema/strict JSON, and recorded summary form.
type RowFacts struct {
	c         *Caches
	kinds     FactsKinds
	summaries SummariesLookup
}

// NewRowFacts constructs a RowFacts writer over c, kinds, and summaries.
func NewRowFacts(c *Caches, kinds FactsKinds, summaries SummariesLookup) *RowFacts {
	return &RowFacts{c: c, kinds: kinds, summaries: summaries}
}

// Set validates and applies RowFactsArgs to c.
// observed is the summary declaration observed when the call started.
func (rf *RowFacts) Set(args RowFactsArgs, observed *RowSummaryDeclaration) error {
	level := rf.kinds.LevelOf(args.Kind)
	if level == "" {
		return newInvalid(fmt.Sprintf("things: no kind %s", args.Kind))
	}
	var thingRow *ThingLine
	var wsRow *WorkspaceLine
	if level == "thing" {
		thingRow = rf.c.Things[args.Row]
		if thingRow == nil || thingRow.Kind != args.Kind {
			return newInvalid(fmt.Sprintf("things: %s is no %s", args.Row, args.Kind))
		}
	} else {
		wsRow = rf.c.Workspaces[args.Row]
		if wsRow == nil || wsRow.Kind != args.Kind {
			return newInvalid(fmt.Sprintf("things: %s is no %s", args.Row, args.Kind))
		}
	}

	var summaryVersion int
	if args.HasSummary {
		used := rf.summaries.InUse(args.Kind)
		if used == nil {
			return newInvalid(fmt.Sprintf("things: %s has no summary in use", args.Kind))
		}
		if refused := Refusal(used.Declaration, args.Summary); refused != "" {
			return newInvalid(fmt.Sprintf("things: a %s summary: %s", args.Kind, refused))
		}
		// Commit-turn consistency check: inUse and declared still match observed, and form is recorded.
		if rf.summaries.InUse(args.Kind) != used || rf.kinds.Declared(args.Kind) != observed {
			return newInvalid(fmt.Sprintf("things: %s's summary in use changed before this summary was written", args.Kind))
		}
		form := rf.c.Forms[args.Kind]
		if form == nil || form.Summary == nil ||
			form.Summary.Version != used.Form.Version || form.Summary.Fingerprint != used.Form.Fingerprint {
			return newChordError(CodeUnavailable, fmt.Sprintf("things: %s's summary form isn't recorded", args.Kind))
		}
		summaryVersion = used.Declaration.Version
	}

	if level == "thing" {
		if args.TouchedAt != nil {
			thingRow.TouchedAt = *args.TouchedAt
		}
		if args.Attention != nil {
			thingRow.Attention = *args.Attention
		}
		if args.HasSummary {
			thingRow.Summary = args.Summary
			thingRow.SummaryVersion = summaryVersion
		}
	} else {
		if args.TouchedAt != nil {
			wsRow.TouchedAt = *args.TouchedAt
		}
		if args.Attention != nil {
			wsRow.Attention = *args.Attention
		}
		if args.HasSummary {
			wsRow.Summary = args.Summary
			wsRow.SummaryVersion = summaryVersion
		}
	}
	return nil
}

// Migration is the result of migrating one stored summary.
type Migration struct {
	Migrated bool
	Summary  any
	Reason   any
}

// MigrationOf runs declared.Migrate(old, from) and validates the result against Refusal.
// Panics or errors from migrate or validation are isolated to this row as Migrated=false.
func MigrationOf(declared *RowSummaryDeclaration, old any, from int) (res Migration) {
	if declared == nil || declared.Migrate == nil {
		return Migration{Migrated: false, Reason: "no migrate function"}
	}
	defer func() {
		if r := recover(); r != nil {
			res = Migration{Migrated: false, Reason: r}
		}
	}()
	next, err := declared.Migrate(old, from)
	if err != nil {
		return Migration{Migrated: false, Reason: err}
	}
	if refused := Refusal(declared, next); refused != "" {
		return Migration{Migrated: false, Reason: refused}
	}
	return Migration{Migrated: true, Summary: next}
}

// Refusal checks that summary is strict JSON (finite numbers, plain objects/arrays, no cycles)
// and passes declared.Validate (if set). Returns "" when valid.
func Refusal(declared *RowSummaryDeclaration, summary any) string {
	if !IsStrictJSONValue(summary) {
		return "not strict JSON (finite numbers, plain objects and arrays, no cycles)"
	}
	if declared != nil && declared.Validate != nil {
		return declared.Validate(summary)
	}
	return ""
}

// IsStrictJSONValue checks whether v is representable as strict JSON without NaN/Inf,
// channels/funcs/structs, or reference cycles.
func IsStrictJSONValue(v any) bool {
	seen := make(map[uintptr]bool)
	return checkStrictJSON(v, seen)
}

func checkStrictJSON(v any, seen map[uintptr]bool) bool {
	if v == nil {
		return true
	}
	switch x := v.(type) {
	case bool, string, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return true
	case float32:
		return !math.IsNaN(float64(x)) && !math.IsInf(float64(x), 0)
	case float64:
		return !math.IsNaN(x) && !math.IsInf(x, 0)
	case []any:
		ptr := reflect.ValueOf(x).Pointer()
		if ptr != 0 && len(x) > 0 {
			if seen[ptr] {
				return false
			}
			seen[ptr] = true
			defer delete(seen, ptr)
		}
		for _, elem := range x {
			if !checkStrictJSON(elem, seen) {
				return false
			}
		}
		return true
	case map[string]any:
		ptr := reflect.ValueOf(x).Pointer()
		if ptr != 0 {
			if seen[ptr] {
				return false
			}
			seen[ptr] = true
			defer delete(seen, ptr)
		}
		for _, val := range x {
			if !checkStrictJSON(val, seen) {
				return false
			}
		}
		return true
	default:
		return false
	}
}
