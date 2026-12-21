package prompt

import (
	"context"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// Ported from apps/p4/plugins/prompt/agents-files-store.ts.

// AgentsFilesDoc is the persisted keyed Chord document `pi.prompt.agents-files` v1 (agents-files-store.ts:11-20).
var AgentsFilesDoc = mustDefineDocument(PluginID("agents-files"), documents.DocumentOptions{
	Schema:  AgentsFilesSwitchesSchema,
	Version: 1,
	Keyed:   true,
	Persist: true,
	Initial: func() *delta.JsonObject {
		return delta.JsonObjectOf(
			"serverGlobal", true,
			"machineGlobal", true,
			"workingFolder", true,
		)
	},
	CheckpointWhen: func(*delta.JsonObject, []delta.Op, documents.CheckpointInfo) bool {
		return true
	},
})

// AgentsFilesStore is the local Chord contract `pi.prompt.agents-files-store` v1 (agents-files-store.ts:23-37).
var AgentsFilesStore = mustLocalContract(PluginID("agents-files-store"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("switches", contracts.Keyed(AgentsFilesSwitchesSchema)),
		contracts.Mem("set", contracts.NewMethod(contracts.Obj(
			contracts.Prop("thing", AgentsFilesIDSchema),
			contracts.Prop("switches", SomeAgentsFilesSwitchesSchema),
		))),
		contracts.Mem("clear", contracts.NewMethod(contracts.Obj(
			contracts.Prop("thing", AgentsFilesIDSchema),
		))),
	},
})

// ServeAgentsFilesStore serves AgentsFilesStore (`pi.prompt.agents-files-store`) on h
// (agents-files-store.ts:40-63).
func ServeAgentsFilesStore(h host.FacetHost) error {
	return h.Serve(
		AgentsFilesStore,
		host.LocalFactory(func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			switches := self.Document(AgentsFilesDoc).(*documents.Keyed)
			return contracts.MembersImplementation{
				Keyed: map[string]contracts.KeyedWatchable[delta.JsonValue]{
					"switches": host.ExposeKeyed(switches),
				},
				Methods: map[string]contracts.MethodFunction{
					"set": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "prompt: agents-files set requires object arguments")
						}
						thing, ok := obj.Value("thing").(string)
						if !ok || thing == "" {
							return nil, data.Invalid("args", "prompt: agents-files set requires thing id")
						}
						given, ok := obj.Value("switches").(*delta.JsonObject)
						if !ok || given == nil {
							return nil, data.Invalid("args", "prompt: agents-files set requires switches object")
						}
						_, err := switches.Change(ctx, thing, func(draft *delta.Object) (any, error) {
							if v, exists := given.Get("serverGlobal"); exists {
								b, ok := v.(bool)
								if !ok {
									return nil, data.Invalid("args", "prompt: serverGlobal must be boolean")
								}
								if err := draft.Set("serverGlobal", b); err != nil {
									return nil, err
								}
							}
							if v, exists := given.Get("machineGlobal"); exists {
								b, ok := v.(bool)
								if !ok {
									return nil, data.Invalid("args", "prompt: machineGlobal must be boolean")
								}
								if err := draft.Set("machineGlobal", b); err != nil {
									return nil, err
								}
							}
							if v, exists := given.Get("workingFolder"); exists {
								b, ok := v.(bool)
								if !ok {
									return nil, data.Invalid("args", "prompt: workingFolder must be boolean")
								}
								if err := draft.Set("workingFolder", b); err != nil {
									return nil, err
								}
							}
							return nil, nil
						})
						return nil, err
					},
					"clear": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "prompt: agents-files clear requires object arguments")
						}
						thing, ok := obj.Value("thing").(string)
						if !ok || thing == "" {
							return nil, data.Invalid("args", "prompt: agents-files clear requires thing id")
						}
						return nil, switches.Retire(ctx, thing)
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

// AgentsFilesStoreClient wraps a Chord *host.Reference to AgentsFilesStore.
type AgentsFilesStoreClient struct {
	ref *host.Reference
}

// NewAgentsFilesStoreClient wraps a *host.Reference obtained from host.Get(ctx, AgentsFilesStore, ...).
func NewAgentsFilesStoreClient(ref *host.Reference) *AgentsFilesStoreClient {
	return &AgentsFilesStoreClient{ref: ref}
}

// Ref returns the underlying Chord reference.
func (c *AgentsFilesStoreClient) Ref() *host.Reference { return c.ref }

// Release releases the underlying Chord reference.
func (c *AgentsFilesStoreClient) Release() {
	if c != nil && c.ref != nil {
		c.ref.Release()
	}
}

// Get reads the stored switches for thing; returns (zero, false, nil) until first written.
func (c *AgentsFilesStoreClient) Get(ctx context.Context, thing AgentsFilesID) (AgentsFilesSwitches, bool, error) {
	val, found, err := c.ref.Keyed("switches").Get(ctx, string(thing))
	if err != nil || !found {
		return AgentsFilesSwitches{}, false, err
	}
	return decodeAgentsFilesSwitches(val), true, nil
}

// Switches reads the effective switches for thing, defaulting to all-on when absent (matching `at`).
func (c *AgentsFilesStoreClient) Switches(ctx context.Context, thing AgentsFilesID) (AgentsFilesSwitches, error) {
	sw, found, err := c.Get(ctx, thing)
	if err != nil {
		return AgentsFilesSwitches{}, err
	}
	if !found {
		return DefaultAgentsFilesSwitches(), nil
	}
	return sw, nil
}

// Set updates the non-nil switches of thing; unspecified switches stay unchanged.
func (c *AgentsFilesStoreClient) Set(ctx context.Context, thing AgentsFilesID, given SomeAgentsFilesSwitches) error {
	swObj := delta.NewJsonObject(3)
	if given.ServerGlobal != nil {
		swObj.Set("serverGlobal", *given.ServerGlobal)
	}
	if given.MachineGlobal != nil {
		swObj.Set("machineGlobal", *given.MachineGlobal)
	}
	if given.WorkingFolder != nil {
		swObj.Set("workingFolder", *given.WorkingFolder)
	}
	_, err := c.ref.Call("set", delta.JsonObjectOf(
		"thing", string(thing),
		"switches", swObj,
	), ctx)
	return err
}

// Clear removes thing's stored switches. Safe to repeat.
func (c *AgentsFilesStoreClient) Clear(ctx context.Context, thing AgentsFilesID) error {
	_, err := c.ref.Call("clear", delta.JsonObjectOf("thing", string(thing)), ctx)
	return err
}

func decodeAgentsFilesSwitches(v delta.JsonValue) AgentsFilesSwitches {
	sw := DefaultAgentsFilesSwitches()
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return sw
	}
	if b, ok := obj.Value("serverGlobal").(bool); ok {
		sw.ServerGlobal = b
	}
	if b, ok := obj.Value("machineGlobal").(bool); ok {
		sw.MachineGlobal = b
	}
	if b, ok := obj.Value("workingFolder").(bool); ok {
		sw.WorkingFolder = b
	}
	return sw
}
