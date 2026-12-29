package roamthings

import (
	"context"
	"slices"
)

// The plugins' cleanup steps for removed persons (`pi.things.sign-out` job).
// Upstream: apps/p4/src/things/persons-removed.ts.

// PersonsRemovedJobName is the persisted job name `pi.things.sign-out`.
var PersonsRemovedJobName = PluginID("sign-out")

// PersonsRemovedArgs are the persisted arguments for `pi.things.sign-out`.
type PersonsRemovedArgs struct {
	Persons   []string `json:"persons"`
	CrashedIn string   `json:"crashedIn,omitempty"`
}

// PersonsRemovedStep is one plugin's cleanup handler for removed persons.
type PersonsRemovedStep func(ctx context.Context, persons []string) error

// ContributorStep is one entry in PersonsRemoved' composed table.
type ContributorStep struct {
	Plugin string
	Type   string // optional facet/type qualifier
	Step   PersonsRemovedStep
}

// ContributorKey returns the canonical map key for entry (`plugin` or `plugin type`).
func (c ContributorStep) ContributorKey() string {
	if c.Type == "" {
		return c.Plugin
	}
	return c.Plugin + " " + c.Type
}

// StepsByContributor composes a table of ContributorSteps in table order, preserving
// insertion keys and keyed lookup.
type StepsByContributor struct {
	Order []string
	ByKey map[string]ContributorStep
}

// ComposeStepsByContributor builds StepsByContributor from table in table order.
func ComposeStepsByContributor(table []ContributorStep) StepsByContributor {
	out := StepsByContributor{
		Order: make([]string, 0, len(table)),
		ByKey: make(map[string]ContributorStep, len(table)),
	}
	for _, entry := range table {
		key := entry.ContributorKey()
		if _, exists := out.ByKey[key]; !exists {
			out.Order = append(out.Order, key)
		}
		out.ByKey[key] = entry
	}
	return out
}

// PersonsRemovedStore provides dynamic lookup of contributed steps and change notification.
type PersonsRemovedStore interface {
	Steps() StepsByContributor
	WaitStepsChange(ctx context.Context) error
	WaitHasSteps(ctx context.Context) error
	Incarnation() string
}

// PersonsRemovedRunner runs `pi.things.sign-out` jobs over PersonsRemovedStore.
type PersonsRemovedRunner struct {
	store PersonsRemovedStore
}

// NewPersonsRemovedRunner creates a PersonsRemovedRunner backed by store.
func NewPersonsRemovedRunner(store PersonsRemovedStore) *PersonsRemovedRunner {
	return &PersonsRemovedRunner{store: store}
}

// Run executes all contributed steps for args.Persons:
// - if CrashedIn matches current incarnation, waits for a step registration change first
// - waits until at least one contributor is registered
// - snapshots contributor keys and looks up each step live right before calling (skipping removed ones).
func (r *PersonsRemovedRunner) Run(ctx context.Context, args PersonsRemovedArgs) error {
	if args.CrashedIn != "" && args.CrashedIn == r.store.Incarnation() {
		if err := r.store.WaitStepsChange(ctx); err != nil {
			return err
		}
	}
	if len(r.store.Steps().Order) == 0 {
		if err := r.store.WaitHasSteps(ctx); err != nil {
			return err
		}
	}
	contributors := slices.Clone(r.store.Steps().Order)
	for _, key := range contributors {
		entry, ok := r.store.Steps().ByKey[key]
		if !ok || entry.Step == nil {
			continue
		}
		if err := entry.Step(ctx, args.Persons); err != nil {
			return err
		}
	}
	return nil
}
