package roamthings

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// Each kind as this store last registered it (`pi.things.kind-forms`): its summary form
// and recorded ticks.
// Upstream: apps/p4/src/things/kind-forms.ts.

// KindFormRow is a persisted row of pi.things.kind-forms.
type KindFormRow struct {
	Kind        string         `json:"kind"`
	Version     int            `json:"version"`
	Fingerprint string         `json:"fingerprint"`
	Ticks       *RecordedTicks `json:"ticks"`
}

// KindFormOf maps a persisted KindFormRow to a cached KindForm (version 0 means no summary).
func KindFormOf(row KindFormRow) KindForm {
	var summary *things.SummaryForm
	if row.Version != 0 {
		summary = &things.SummaryForm{Version: row.Version, Fingerprint: row.Fingerprint}
	}
	return KindForm{
		Kind:    row.Kind,
		Summary: summary,
		Ticks:   row.Ticks,
	}
}

// KindTickDeclaration describes a kind's contract ticks and override flag for recording.
type KindTickDeclaration struct {
	Version  int
	Override bool
	Ticks    []TableTick
}

// RecordedTicksOf extracts RecordedTicks from a kind's tick declaration.
func RecordedTicksOf(decl KindTickDeclaration) *RecordedTicks {
	return &RecordedTicks{
		Version:  decl.Version,
		Ticks:    DeclaredTicksOf(decl),
		Override: decl.Override,
	}
}

// DeclaredTicksOf returns the known ticks (those with a valid For), filtering gives
// to only ticks with a known For.
func DeclaredTicksOf(decl KindTickDeclaration) []TableTick {
	known := make(map[string]things.TickFor, len(decl.Ticks))
	for _, t := range decl.Ticks {
		if t.For.Valid() {
			known[t.Name] = t.For
		}
	}
	out := make([]TableTick, 0, len(known))
	for _, t := range decl.Ticks {
		if !t.For.Valid() {
			continue
		}
		gives := make([]string, 0, len(t.Gives))
		for _, g := range t.Gives {
			if _, ok := known[g]; ok {
				gives = append(gives, g)
			}
		}
		out = append(out, TableTick{
			Name:    t.Name,
			For:     t.For,
			AtLeast: t.AtLeast,
			Gives:   gives,
		})
	}
	return out
}

// WriteForms commits updated KindFormRows.
type WriteForms func(ctx context.Context, rows []KindFormRow) error

// FormRecorder records registered kind forms and ticks whenever they differ from stored forms.
type FormRecorder struct {
	forms    func(kind string) (*KindForm, bool)
	followed func(kind string) *things.SummaryForm
	write    WriteForms
	onError  func(msg string, err error)
}

// NewFormRecorder creates a FormRecorder over cached forms, followed summary forms, and writer.
func NewFormRecorder(
	forms func(kind string) (*KindForm, bool),
	followed func(kind string) *things.SummaryForm,
	write WriteForms,
	onError func(msg string, err error),
) *FormRecorder {
	return &FormRecorder{
		forms:    forms,
		followed: followed,
		write:    write,
		onError:  onError,
	}
}

// Record writes every kind in kinds whose current summary form or ticks differ from its recorded row.
// Errors with CodeReleased are ignored (next attempt records at start); other errors are reported.
func (r *FormRecorder) Record(ctx context.Context, registered map[string]KindTickDeclaration, kinds []string) error {
	var rows []KindFormRow
	for _, kind := range kinds {
		recorded, _ := r.forms(kind)
		var recSummary *things.SummaryForm
		var recTicks *RecordedTicks
		if recorded != nil {
			recSummary = recorded.Summary
			recTicks = recorded.Ticks
		}
		summary := r.followed(kind)
		if summary == nil {
			summary = recSummary
		}
		var ticks *RecordedTicks
		if info, ok := registered[kind]; ok {
			ticks = RecordedTicksOf(info)
		} else {
			ticks = recTicks
		}
		if sameSummaryForm(recSummary, summary) && sameRecordedTicks(recTicks, ticks) {
			continue
		}
		row := KindFormRow{
			Kind:  kind,
			Ticks: ticks,
		}
		if summary != nil {
			row.Version = summary.Version
			row.Fingerprint = summary.Fingerprint
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil
	}
	if err := r.write(ctx, rows); err != nil {
		if !IsCode(err, CodeReleased) && r.onError != nil {
			r.onError("things: recording the kinds' forms failed", err)
		}
		return err
	}
	return nil
}

func sameSummaryForm(a, b *things.SummaryForm) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Version == b.Version && a.Fingerprint == b.Fingerprint
}

func sameRecordedTicks(a, b *RecordedTicks) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.Version != b.Version || a.Override != b.Override || len(a.Ticks) != len(b.Ticks) {
		return false
	}
	for i := range a.Ticks {
		ta, tb := a.Ticks[i], b.Ticks[i]
		if ta.Name != tb.Name || ta.For != tb.For || !SameReach(ta.AtLeast, tb.AtLeast) || !sameStringSlice(ta.Gives, tb.Gives) {
			return false
		}
	}
	return true
}

func sameStringSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
