package roamthings

import (
	"fmt"
	"slices"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// An interface owner's registration on the server (`thingInterface`) and compatibility
// reporting (`interfaceReports`, `serveInterfaceReports`).
// Upstream: apps/p4/src/things/thing-interface.ts.

// InterfaceEntry is an interface owner's registered version history in ThingInterfaces.
type InterfaceEntry struct {
	Name     string                     `json:"name"`
	Versions []things.InterfaceIdentity `json:"versions"`
}

// RegisteredKindEntry is a kind's registered interface implementation metadata on the server.
type RegisteredKindEntry struct {
	Name      string
	Interface *things.InterfaceIdentity
	Served    []Bindable
}

// InterfaceReportDetails holds the structured details of an InterfaceReport.
type InterfaceReportDetails struct {
	Code    string `json:"code"` // CodeInterfaceMismatch or CodeInterfaceVersion
	Kind    string `json:"kind"`
	Version int    `json:"version"`
}

// InterfaceReport describes a kind registration that contradicts or lags behind its interface owner.
type InterfaceReport struct {
	Kind    *RegisteredKindEntry
	Owner   *InterfaceEntry
	Message string
	Details InterfaceReportDetails
}

// RegisterThingInterface builds the InterfaceEntry contributed by thingInterface(host, face).
func RegisterThingInterface(face *things.ThingInterface) InterfaceEntry {
	history := things.HistoryOf(face)
	versions := make([]things.InterfaceIdentity, len(history))
	for i, f := range history {
		versions[i] = f.Identity
	}
	return InterfaceEntry{Name: face.Name, Versions: versions}
}

// InterfaceReports compares registered kinds against registered interface owners and returns
// every mismatch (owner contradicts kind's interface identity) and outdated version report.
func InterfaceReports(
	kinds map[string]things.TableItem[*RegisteredKindEntry],
	owners map[string]things.TableItem[*InterfaceEntry],
) []InterfaceReport {
	// Sort kind names for deterministic output.
	names := make([]string, 0, len(kinds))
	for name := range kinds {
		names = append(names, name)
	}
	slices.Sort(names)

	var reports []InterfaceReport
	for _, name := range names {
		item := kinds[name]
		kind := item.Value
		if kind == nil || kind.Interface == nil {
			continue
		}
		face := *kind.Interface
		ownerItem, ok := owners[face.Name]
		if !ok || ownerItem.Value == nil || len(ownerItem.Value.Versions) == 0 {
			continue
		}
		owner := ownerItem.Value
		newest := owner.Versions[len(owner.Versions)-1]
		if things.Contradicts(face, owner.Versions) {
			msg := fmt.Sprintf(
				"things: %s (%s) implements a %s v%d its owner (%s) declares otherwise: not listed as implementing it",
				name, item.Plugin, face.Name, face.Version, ownerItem.Plugin,
			)
			reports = append(reports, InterfaceReport{
				Kind:    kind,
				Owner:   owner,
				Message: msg,
				Details: InterfaceReportDetails{
					Code:    CodeInterfaceMismatch,
					Kind:    name,
					Version: face.Version,
				},
			})
		} else if face.Version < newest.Version {
			msg := fmt.Sprintf(
				"things: %s (%s) implements %s v%d; v%d consumers can't use it: update the %s plugin",
				name, item.Plugin, face.Name, face.Version, newest.Version, things.PluginOfName(name),
			)
			reports = append(reports, InterfaceReport{
				Kind:    kind,
				Owner:   owner,
				Message: msg,
				Details: InterfaceReportDetails{
					Code:    CodeInterfaceVersion,
					Kind:    name,
					Version: face.Version,
				},
			})
		}
	}
	return reports
}

// InterfaceReportTracker deduplicates interface reports per (kind registration, owner registration) pair,
// matching serveInterfaceReports' WeakMap<RegisteredKind, WeakSet<InterfaceEntry>>.
type InterfaceReportTracker struct {
	mu     sync.Mutex
	told   map[*RegisteredKindEntry]map[*InterfaceEntry]struct{}
	report func(msg string, details InterfaceReportDetails)
}

// NewInterfaceReportTracker creates a tracker calling report once per (kind, owner) pair.
func NewInterfaceReportTracker(report func(msg string, details InterfaceReportDetails)) *InterfaceReportTracker {
	return &InterfaceReportTracker{
		told:   make(map[*RegisteredKindEntry]map[*InterfaceEntry]struct{}),
		report: report,
	}
}

// Check evaluates InterfaceReports and reports any unseen (kind, owner) pairs.
func (t *InterfaceReportTracker) Check(
	kinds map[string]things.TableItem[*RegisteredKindEntry],
	owners map[string]things.TableItem[*InterfaceEntry],
) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, rep := range InterfaceReports(kinds, owners) {
		seen, ok := t.told[rep.Kind]
		if !ok {
			seen = make(map[*InterfaceEntry]struct{})
			t.told[rep.Kind] = seen
		}
		if _, dup := seen[rep.Owner]; dup {
			continue
		}
		seen[rep.Owner] = struct{}{}
		if t.report != nil {
			t.report(rep.Message, rep.Details)
		}
	}
}
