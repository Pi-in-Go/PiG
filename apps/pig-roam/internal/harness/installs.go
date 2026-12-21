package harness

import (
	"fmt"
	"slices"

	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// OwnExtensions are the harness's own extensions: Before (codemode, senders) and After (fit-images, kept last)
// (apps/p4/plugins/harness/installs.ts:18).
type OwnExtensions struct {
	Before []*durable.Extension
	After  []*durable.Extension
}

// InstallSource identifies who wants an extension installed (apps/p4/plugins/harness/installs.ts:21).
type InstallSource string

const (
	SourceOwn    InstallSource = "own"
	SourcePlugin InstallSource = "plugin"
	SourceKind   InstallSource = "kind"
)

// InstallReport reports why an extension of source named name is waiting out of the registry
// (apps/p4/plugins/harness/installs.ts:34).
type InstallReport func(source InstallSource, name string, why string, err error)

type installEntry struct {
	source    InstallSource
	name      string
	extension *durable.Extension
	installed bool
	refused   error
}

// InstallChange is one ordered name->extension update for Installs.Change (nil Extension removes).
type InstallChange struct {
	Name      string
	Extension *durable.Extension
}

// Installs owns extension ordering, name ownership, departures-before-arrivals, trailing own extensions,
// and retrying waiting extensions on Durable's registry (apps/p4/plugins/harness/installs.ts:37).
type Installs struct {
	registry durableharness.Registry
	report   InstallReport
	own      map[string]bool
	last     []*durable.Extension
	entries  map[InstallSource]map[string]*installEntry
	owners   map[string]*installEntry
	waiting  []*installEntry
}

// NewInstalls constructs an Installs manager over registry.
func NewInstalls(registry durableharness.Registry, own OwnExtensions, report InstallReport) *Installs {
	ownNames := make(map[string]bool, len(own.Before)+len(own.After))
	for _, ext := range own.Before {
		if ext != nil {
			ownNames[ext.Name] = true
		}
	}
	for _, ext := range own.After {
		if ext != nil {
			ownNames[ext.Name] = true
		}
	}
	return &Installs{
		registry: registry,
		report:   report,
		own:      ownNames,
		last:     slices.Clone(own.After),
		entries: map[InstallSource]map[string]*installEntry{
			SourceOwn:    {},
			SourcePlugin: {},
			SourceKind:   {},
		},
		owners: make(map[string]*installEntry),
	}
}

// Installed returns what source currently has installed under name, or nil if waiting or absent
// (apps/p4/plugins/harness/installs.ts:62).
func (ins *Installs) Installed(source InstallSource, name string) *durable.Extension {
	entry := ins.entries[source][name]
	if entry != nil && entry.installed {
		return entry.extension
	}
	return nil
}

// Change applies ordered changes for source: departures first, then arrivals, then retries waiting entries,
// then moves trailing own extensions back to the end, then reports any still waiting
// (apps/p4/plugins/harness/installs.ts:73).
func (ins *Installs) Change(source InstallSource, changes []InstallChange) {
	entries := ins.entries[source]
	var arrivals []*installEntry
	changed := false

	for _, ch := range changes {
		entry := entries[ch.Name]
		if ch.Extension == nil {
			if entry == nil {
				continue
			}
			delete(entries, ch.Name)
			ins.leave(entry)
			changed = true
		} else if entry == nil {
			arrival := &installEntry{
				source:    source,
				name:      ch.Name,
				extension: ch.Extension,
			}
			entries[ch.Name] = arrival
			arrivals = append(arrivals, arrival)
		} else if entry.extension != ch.Extension {
			entry.extension = ch.Extension
			arrivals = append(arrivals, entry)
		}
	}

	for _, entry := range arrivals {
		if ins.arrive(entry) {
			changed = true
		}
	}

	for changed && len(ins.waiting) > 0 {
		changed = false
		snapshot := slices.Clone(ins.waiting)
		for _, entry := range snapshot {
			if ins.arrive(entry) {
				changed = true
			}
		}
	}

	ins.trail()

	if ins.report != nil {
		for _, entry := range ins.waiting {
			why := "name"
			if ins.owners[entry.name] == entry {
				why = "install"
			}
			ins.report(entry.source, entry.name, why, entry.refused)
		}
	}
}

func (ins *Installs) trail() {
	var last []*durable.Extension
	for _, ext := range ins.last {
		if ext != nil && ins.Installed(SourceOwn, ext.Name) == ext {
			last = append(last, ext)
		}
	}
	if len(last) == 0 {
		return
	}
	installed := ins.registry.Snapshot().Installed()
	alreadyLast := len(installed) >= len(last)
	if alreadyLast {
		baseIdx := len(installed) - len(last)
		for i, ext := range last {
			if installed[baseIdx+i] != ext {
				alreadyLast = false
				break
			}
		}
	}
	if alreadyLast {
		return
	}
	for _, ext := range last {
		ins.registry.Uninstall(ext)
		_ = ins.registry.Install(ext)
	}
}

func (ins *Installs) leave(entry *installEntry) {
	ins.removeWaiting(entry)
	if ins.owners[entry.name] != entry {
		return
	}
	delete(ins.owners, entry.name)
	if entry.installed {
		ins.registry.Uninstall(entry.extension)
		entry.installed = false
	}
}

func (ins *Installs) arrive(entry *installEntry) bool {
	owner := ins.owners[entry.name]
	if owner == nil {
		if ins.own[entry.name] && entry.source != SourceOwn {
			entry.refused = fmt.Errorf("the name %s is the harness's own", entry.name)
			ins.addWaiting(entry)
			return false
		}
		owner = entry
	}
	if owner != entry {
		entry.refused = fmt.Errorf("the name %s is a %s extension's", entry.name, owner.source)
		ins.addWaiting(entry)
		return false
	}
	ins.owners[entry.name] = entry
	if err := ins.registry.Install(entry.extension); err != nil {
		had := entry.installed
		if had {
			ins.registry.Uninstall(entry.extension)
		}
		entry.installed = false
		entry.refused = err
		ins.addWaiting(entry)
		return had
	}
	entry.installed = true
	entry.refused = nil
	ins.removeWaiting(entry)
	return true
}

func (ins *Installs) addWaiting(entry *installEntry) {
	if !slices.Contains(ins.waiting, entry) {
		ins.waiting = append(ins.waiting, entry)
	}
}

func (ins *Installs) removeWaiting(entry *installEntry) {
	if idx := slices.Index(ins.waiting, entry); idx >= 0 {
		ins.waiting = slices.Delete(ins.waiting, idx, idx+1)
	}
}
