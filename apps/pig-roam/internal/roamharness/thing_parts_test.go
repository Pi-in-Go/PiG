package roamharness

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// Ports apps/p4/plugins/harness/test/thing-harness.test.ts and thing-tools.test.ts.
func TestThingHarnessPartsAndThingTools(t *testing.T) {
	ctx := context.Background()
	boardKind, err := things.DefineThing("test.board", things.ThingDeclaration{
		Version: 1,
		Makers:  things.MakersAnyone,
		Ticks: map[string]things.TickDeclaration{
			"read": {Label: &contracts.MessageData{Namespace: "test", Key: "read", Params: []any{}}, For: things.TickForAll},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defaultsKind, err := things.DefineThing("test.defaults", things.ThingDeclaration{
		Version:  1,
		Makers:   things.MakersAnyone,
		Stacking: things.StackingNearest,
	})
	if err != nil {
		t.Fatal(err)
	}
	deviceIface, err := things.DefineInterface("test.device", things.InterfaceDeclaration{
		Version: 1,
		Ticks: map[string]things.TickDeclaration{
			"use": {Label: &contracts.MessageData{Namespace: "test", Key: "use", Params: []any{}}, For: things.TickForAgents},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	areaWS := &things.WorkspaceKindInfo{
		Name:   "test.area",
		Makers: things.MakersAnyone,
	}

	if got := InterfaceSlot("test.device", "test-files"); got != "test.device@test-files" {
		t.Fatalf("InterfaceSlot = %q", got)
	}

	var errMu sync.Mutex
	var hostErrors []host.HostError
	h, err := host.CreateHost(host.HostOptions{
		Principal:    base.WorkerPrincipal("s1"),
		PrincipalKey: base.PrincipalKeyFunc,
		OnError: func(he host.HostError) {
			errMu.Lock()
			hostErrors = append(hostErrors, he)
			errMu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Close(ctx) }()

	rep, err := h.Load([]host.HostFacet{
		{Name: "test.harness-parts", Facet: ThingPartsFacet()},
		{
			Name: "test-b",
			Facet: DefineCollectedFacet(func(_ host.FacetHost, self host.FacetSelf) error {
				if err := RegisterThingHarness(self, boardKind, func(_ []HeldThing, _ SessionObjects) HarnessPart {
					return HarnessPart{Description: "b"}
				}); err != nil {
					return err
				}
				if err := RegisterThingTools(self, boardKind, KindToolsDeclaration{
					Description: "Boards b.",
					Tools:       func(SessionObjects) []KindTool { return nil },
				}); err != nil {
					return err
				}
				return RegisterInterfaceHarness(self, deviceIface, func(_ []HeldThing, _ SessionObjects) HarnessPart {
					return HarnessPart{Description: "terminals"}
				})
			}),
		},
		{
			Name: "test-a",
			Facet: DefineCollectedFacet(func(_ host.FacetHost, self host.FacetSelf) error {
				if err := RegisterThingHarness(self, boardKind, func(held []HeldThing, _ SessionObjects) HarnessPart {
					if len(held) == 0 {
						return HarnessPart{Description: "a: 0"}
					}
					return HarnessPart{Description: "a: many"}
				}); err != nil {
					return err
				}
				if err := RegisterThingHarness(self, defaultsKind, nil); err != nil {
					return err
				}
				if err := RegisterThingTools(self, boardKind, KindToolsDeclaration{
					Description: "Boards a.",
					Tools:       func(SessionObjects) []KindTool { return nil },
				}); err != nil {
					return err
				}
				if err := RegisterThingTools(self, boardKind, KindToolsDeclaration{
					Description: "Boards a again.",
					Tools:       func(SessionObjects) []KindTool { return nil },
				}); err != nil {
					return err
				}
				if err := RegisterWorkspaceTools(self, areaWS, KindToolsDeclaration{
					Description: "Areas.",
					Tools:       func(SessionObjects) []KindTool { return nil },
				}); err != nil {
					return err
				}
				if err := RegisterInterfaceHarness(self, deviceIface, func(_ []HeldThing, _ SessionObjects) HarnessPart {
					return HarnessPart{Description: "files"}
				}); err != nil {
					return err
				}
				return RegisterInterfaceHarness(self, deviceIface, func(_ []HeldThing, _ SessionObjects) HarnessPart {
					return HarnessPart{Description: "files-again"}
				})
			}),
		},
	}, ctx)
	if err != nil || len(rep.Failed) != 0 {
		t.Fatalf("host.Load = (%+v, %v)", rep, err)
	}

	partsVal, err := h.Registry(ctx, base.EraseRegistry(ThingHarnessParts), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	parts := partsVal.Value().(map[string]registries.TableItem[ThingHarness])
	if parts[boardKind.Name].Plugin != "test-a" || parts[boardKind.Name].Value.Part(nil, nil).Description != "a: 0" {
		t.Fatalf("ThingHarnessParts[board] = %+v, want test-a", parts[boardKind.Name])
	}
	if defEntry := parts[defaultsKind.Name].Value; defEntry.Part != nil || defEntry.Info.Name != defaultsKind.Name {
		t.Fatalf("ThingHarnessParts[defaults] = %+v, want Info without Part", defEntry)
	}

	ifaceVal, err := h.Registry(ctx, base.EraseRegistry(InterfaceHarnessParts), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ifaces := ifaceVal.Value().(map[string][]registries.TableItem[InterfaceHarness])[deviceIface.Name]
	if len(ifaces) != 2 ||
		ifaces[0].Plugin != "test-a" || ifaces[0].Value.Part(nil, nil).Description != "files" ||
		ifaces[1].Plugin != "test-b" || ifaces[1].Value.Part(nil, nil).Description != "terminals" {
		t.Fatalf("InterfaceHarnessParts[device] = %+v", ifaces)
	}

	toolsVal, err := h.Registry(ctx, base.EraseRegistry(KindTools), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	kindTools := toolsVal.Value().(map[string]registries.TableItem[KindToolsEntry])
	if kindTools[boardKind.Name].Plugin != "test-a" || kindTools[boardKind.Name].Value.Description != "Boards a." {
		t.Fatalf("KindTools[board] = %+v", kindTools[boardKind.Name])
	}
	if kindTools[areaWS.Name].Plugin != "test-a" || kindTools[areaWS.Name].Value.Description != "Areas." {
		t.Fatalf("KindTools[area] = %+v", kindTools[areaWS.Name])
	}

	errMu.Lock()
	var conflictCount int
	for _, he := range hostErrors {
		if he.Registry != nil && strings.Contains(he.Registry.Message, "contributed twice") {
			conflictCount++
		} else if he.Error != nil && strings.Contains(he.Error.Error(), "contributed twice") {
			conflictCount++
		}
	}
	errMu.Unlock()
	if conflictCount < 4 {
		t.Fatalf("expected >=4 duplicate contribution errors, got %d (%+v)", conflictCount, hostErrors)
	}
}
