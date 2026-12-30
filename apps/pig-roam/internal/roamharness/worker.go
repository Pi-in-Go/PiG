package roamharness

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/durable"
)

// HarnessPluginsRegistry is the worker registry for always-installed extensions
// (apps/p4/plugins/harness/contract.worker.ts:86).
var HarnessPluginsRegistry = mustHarnessRegistry[[]*durable.Extension, map[string]registries.TableItem[*durable.Extension]](PluginID("plugins"), 1)

// HarnessSettingsRegistry is the worker registry for Durable RunSettings
// (apps/p4/plugins/harness/contract.worker.ts:110).
var HarnessSettingsRegistry = harness.HarnessSettingsRegistry

// HeldThingsRegistry is the worker registry for HeldThings
// (apps/p4/plugins/harness/contract.worker.ts:133).
var HeldThingsRegistry = mustHarnessRegistry[*Holding, *Holding](PluginID("held"), 1)

// SessionSettingsRegistry is the worker registry for SessionSettings
// (apps/p4/plugins/harness/contract.worker.ts:199).
var SessionSettingsRegistry = harness.SessionSettingsRegistry

// SessionHarnessRegistry is the worker registry for the open harness
// (apps/p4/plugins/harness/contract.worker.ts:266).
var SessionHarnessRegistry = harness.SessionHarnessRegistry

// WorkerOptions configures WorkerFacet.
type WorkerOptions struct {
	Session          base.WorkspaceId
	Scope            ChordScope
	Where            func() (LocateRef, WorkspaceRef, bool)
	ToolThings       map[string]base.ThingId
	UseBasePlugins   bool // when true, contributes to harness.HarnessPluginsRegistry instead of HarnessPluginsRegistry
	ContributeExtras func(h host.FacetHost, self host.FacetSelf) error
}

// WorkerFacet builds the harness plugin's worker Chord facet: serves the harness registries
// (HarnessPlugins, HarnessSettings, HeldThings, SessionSettings, SessionHarness), serves the
// thing-parts registries (ThingHarnessParts, InterfaceHarnessParts, KindTools), and contributes
// the agent tools extension (apps/p4/plugins/harness/worker.ts:15).
func WorkerFacet(opts WorkerOptions) host.Facet {
	return host.DefineFacet(func(h host.FacetHost, self host.FacetSelf) error {
		if err := h.Serve(
			base.EraseRegistry(HarnessPluginsRegistry),
			registries.RegistryProvider[[]*durable.Extension, map[string]registries.TableItem[*durable.Extension]]{
				Compose: PluginsByName,
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		if err := h.Serve(
			base.EraseRegistry(HarnessSettingsRegistry),
			registries.RegistryProvider[RunSettings, RunSettings]{
				Compose: ComposeRunSettings,
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		if err := h.Serve(
			base.EraseRegistry(HeldThingsRegistry),
			registries.RegistryProvider[*Holding, *Holding]{
				Compose: func(table registries.RegistryTable[*Holding], ctx registries.ComposeContext) (*Holding, error) {
					v, _, err := OnlyContribution(table, ctx)
					return v, err
				},
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		if err := h.Serve(
			base.EraseRegistry(SessionSettingsRegistry),
			registries.RegistryProvider[*harness.SessionSettings, harness.SessionSettingsState]{
				Compose: harness.ComposeSessionSettings,
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		if err := h.Serve(
			base.EraseRegistry(SessionHarnessRegistry),
			registries.RegistryProvider[harness.OpenHarness, harness.OpenHarness]{
				Compose: func(table registries.RegistryTable[harness.OpenHarness], _ registries.ComposeContext) (harness.OpenHarness, error) {
					if len(table) == 0 {
						return nil, nil
					}
					return table[0].Value, nil
				},
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		if err := ServeThingParts(h); err != nil {
			return err
		}

		ext := BuildAgentToolsExtension(AgentToolsOptions{
			Session:    opts.Session,
			Scope:      opts.Scope,
			Where:      opts.Where,
			ToolThings: opts.ToolThings,
		})
		if opts.UseBasePlugins {
			if err := self.Contribute(base.EraseRegistry(harness.HarnessPluginsRegistry), []harness.HarnessPluginExtension{{Extension: ext}}); err != nil {
				return err
			}
		} else {
			if err := self.Contribute(base.EraseRegistry(HarnessPluginsRegistry), []*durable.Extension{ext}); err != nil {
				return err
			}
		}

		if opts.ContributeExtras != nil {
			if err := opts.ContributeExtras(h, self); err != nil {
				return err
			}
		}
		return nil
	})
}
