package roamharness

import (
	"fmt"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// KindPart is a kind's harness part callback (apps/p4/plugins/harness/thing-harness.ts:36).
type KindPart func(things []HeldThing, objects SessionObjects) HarnessPart

// ThingHarness is one entry in ThingHarnessParts (apps/p4/plugins/harness/thing-harness.ts:26).
type ThingHarness struct {
	Kind base.KindName
	Info things.KindInfo
	Part KindPart
}

// ThingHarnessParts is the registry of kind parts on this worker, by kind name
// (apps/p4/plugins/harness/thing-harness.ts:39).
var ThingHarnessParts = mustHarnessRegistry[[]ThingHarness, map[string]registries.TableItem[ThingHarness]](PluginID("parts"), 1)

// InterfacePart is an interface-wide harness part callback.
type InterfacePart func(things []HeldThing, objects SessionObjects) HarnessPart

// InterfaceHarness is one entry in InterfaceHarnessParts (apps/p4/plugins/harness/thing-harness.ts:48).
type InterfaceHarness struct {
	Interface things.InterfaceIdentity
	Part      InterfacePart
}

// InterfaceHarnessParts is the registry of interface-wide parts by interface name
// (apps/p4/plugins/harness/thing-harness.ts:54).
var InterfaceHarnessParts = mustHarnessRegistry[[]InterfaceHarness, map[string][]registries.TableItem[InterfaceHarness]](PluginID("interface-parts"), 1)

func mustHarnessRegistry[C, V any](name string, version int) registries.Registry[C, V] {
	r, err := registries.DefineRegistry[C, V](name, registries.DefineRegistryOptions{Version: version})
	if err != nil {
		panic(fmt.Sprintf("roamharness: define registry %q: %v", name, err))
	}
	return r
}

// InterfaceSlot returns "<interface>@<plugin>" (apps/p4/plugins/harness/thing-harness.ts:65).
func InterfaceSlot(name, plugin string) string {
	return name + "@" + plugin
}

// CollectedSelf wraps a host.FacetSelf so multiple ThingHarness, InterfaceHarness, ThingTools,
// and WorkspaceTools calls during a single facet setup accumulate into one contribution per registry
// (matching upstream collect()).
type CollectedSelf struct {
	inner host.FacetSelf

	mu          sync.Mutex
	order       []string
	things      []ThingHarness
	interfaces  []InterfaceHarness
	kindTools   []KindToolsEntry
	otherCalled bool
}

// NewCollectedSelf wraps inner to support multi-call collection during facet setup.
func NewCollectedSelf(inner host.FacetSelf) *CollectedSelf {
	return &CollectedSelf{inner: inner}
}

// Contribute forwards non-collected registry contributions directly to the underlying FacetSelf.
func (c *CollectedSelf) Contribute(r registries.Registry[any, any], value any) error {
	c.mu.Lock()
	c.otherCalled = true
	c.mu.Unlock()
	return c.inner.Contribute(r, value)
}

func (c *CollectedSelf) addThingHarness(entry ThingHarness) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.things) == 0 {
		c.order = append(c.order, "things")
	}
	c.things = append(c.things, entry)
}

func (c *CollectedSelf) addInterfaceHarness(entry InterfaceHarness) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.interfaces) == 0 {
		c.order = append(c.order, "interfaces")
	}
	c.interfaces = append(c.interfaces, entry)
}

func (c *CollectedSelf) addKindTools(entry KindToolsEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.kindTools) == 0 {
		c.order = append(c.order, "kind-tools")
	}
	c.kindTools = append(c.kindTools, entry)
}

// Flush submits all collected contributions (one per registry) to the underlying FacetSelf.
func (c *CollectedSelf) Flush() error {
	c.mu.Lock()
	order := append([]string(nil), c.order...)
	thingsCopy := append([]ThingHarness(nil), c.things...)
	ifacesCopy := append([]InterfaceHarness(nil), c.interfaces...)
	toolsCopy := append([]KindToolsEntry(nil), c.kindTools...)
	c.mu.Unlock()

	for _, slot := range order {
		switch slot {
		case "things":
			if err := c.inner.Contribute(base.EraseRegistry(ThingHarnessParts), thingsCopy); err != nil {
				return err
			}
		case "interfaces":
			if err := c.inner.Contribute(base.EraseRegistry(InterfaceHarnessParts), ifacesCopy); err != nil {
				return err
			}
		case "kind-tools":
			if err := c.inner.Contribute(base.EraseRegistry(KindTools), toolsCopy); err != nil {
				return err
			}
		}
	}
	return nil
}

// DefineCollectedFacet defines a Chord facet whose self supports multiple ThingHarness,
// InterfaceHarness, ThingTools, and WorkspaceTools calls per setup.
func DefineCollectedFacet(setup func(h host.FacetHost, self host.FacetSelf) error) host.Facet {
	return host.DefineFacet(func(h host.FacetHost, self host.FacetSelf) error {
		cs := NewCollectedSelf(self)
		if err := setup(h, cs); err != nil {
			return err
		}
		return cs.Flush()
	})
}

// RegisterThingHarness registers kind on this worker and optionally provides part over held things
// of that kind (apps/p4/plugins/harness/thing-harness.ts:85).
func RegisterThingHarness(self host.FacetSelf, kind *things.ThingKind, part KindPart) error {
	if kind == nil {
		return fmt.Errorf("roamharness: RegisterThingHarness requires a non-nil ThingKind")
	}
	entry := ThingHarness{
		Kind: base.KindName(kind.Name),
		Info: kind.Info,
		Part: part,
	}
	if cs, ok := self.(*CollectedSelf); ok {
		cs.addThingHarness(entry)
		return nil
	}
	return self.Contribute(base.EraseRegistry(ThingHarnessParts), []ThingHarness{entry})
}

// RegisterInterfaceHarness registers an interface-wide part over held things implementing iface
// (apps/p4/plugins/harness/thing-harness.ts:94).
func RegisterInterfaceHarness(self host.FacetSelf, iface *things.ThingInterface, part InterfacePart) error {
	if iface == nil {
		return fmt.Errorf("roamharness: RegisterInterfaceHarness requires a non-nil ThingInterface")
	}
	if part == nil {
		return fmt.Errorf("roamharness: RegisterInterfaceHarness requires a non-nil part")
	}
	entry := InterfaceHarness{
		Interface: iface.Identity,
		Part:      part,
	}
	if cs, ok := self.(*CollectedSelf); ok {
		cs.addInterfaceHarness(entry)
		return nil
	}
	return self.Contribute(base.EraseRegistry(InterfaceHarnessParts), []InterfaceHarness{entry})
}
