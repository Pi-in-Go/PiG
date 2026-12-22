package mcp

import (
	"context"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// FilesSwitchesDocument is the keyed persistent document `pi.mcp.files` v1.
// Upstream: apps/p4/plugins/mcp/files-store.ts:10-19.
var FilesSwitchesDocument = mustDefineDocument(PluginID("files"), documents.DocumentOptions{
	Schema:  McpFilesSwitchesSchema,
	Version: 1,
	Keyed:   true,
	Persist: true,
	Initial: func() *delta.JsonObject {
		return filesSwitchesToJSON(FirstSwitches)
	},
	CheckpointWhen: func(*delta.JsonObject, []delta.Op, documents.CheckpointInfo) bool {
		return true
	},
})

// McpFilesStore is the server local contract `pi.mcp.files-store` v1.
// Upstream: apps/p4/plugins/mcp/files-store.ts:22-36.
var McpFilesStore = mustDefineLocalContract(PluginID("files-store"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("switches", contracts.Keyed(McpFilesSwitchesSchema)),
		contracts.Mem("set", contracts.NewMethod(contracts.Obj(
			contracts.Prop("thing", McpFilesIDSchema),
			contracts.Prop("switches", SomeFilesSwitchesSchema),
		))),
		contracts.Mem("clear", contracts.NewMethod(contracts.Obj(
			contracts.Prop("thing", McpFilesIDSchema),
		))),
	},
})

// ServeFilesStore serves McpFilesStore on h.
// Upstream: apps/p4/plugins/mcp/files-store.ts:39-61.
func ServeFilesStore(h host.FacetHost) error {
	return h.Serve(
		McpFilesStore,
		host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			switches := self.Document(FilesSwitchesDocument).(documents.KeyedHandle)

			return contracts.MembersImplementation{
				Keyed: map[string]contracts.KeyedWatchable[delta.JsonValue]{
					"switches": host.ExposeKeyed(switches),
				},
				Methods: map[string]contracts.MethodFunction{
					"set": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						thing := jsonStr(obj, "thing")
						givenObj, _ := obj.Value("switches").(*delta.JsonObject)
						_, err := switches.Change(ctx, thing, func(draft *delta.Object) (any, error) {
							if givenObj != nil {
								if v, ok := givenObj.Get("machineFile"); ok {
									if b, isBool := v.(bool); isBool {
										if err := draft.Set("machineFile", b); err != nil {
											return nil, err
										}
									}
								}
								if v, ok := givenObj.Get("projectFile"); ok {
									if b, isBool := v.(bool); isBool {
										if err := draft.Set("projectFile", b); err != nil {
											return nil, err
										}
									}
								}
							}
							return nil, nil
						})
						return nil, err
					},
					"clear": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						thing := jsonStr(args.(*delta.JsonObject), "thing")
						return nil, switches.Retire(ctx, thing)
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func filesSwitchesToJSON(s McpFilesSwitches) *delta.JsonObject {
	return delta.JsonObjectOf(
		"machineFile", s.MachineFile,
		"projectFile", s.ProjectFile,
	)
}

func filesSwitchesFromJSON(v delta.JsonValue) McpFilesSwitches {
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return FirstSwitches
	}
	out := FirstSwitches
	if b, ok := obj.Value("machineFile").(bool); ok {
		out.MachineFile = b
	}
	if b, ok := obj.Value("projectFile").(bool); ok {
		out.ProjectFile = b
	}
	return out
}
