package mcp

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// FollowedFileStatus is the worker-local contract `pi.mcp.followed-file-status` v1
// shared across all holders of McpFileStatus.
// Upstream: apps/p4/plugins/mcp/file-status-object.ts:21-25.
var FollowedFileStatus = mustDefineLocalContract(PluginID("followed-file-status"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("status", FileStatusSchema),
	},
})

// ServeFileStatus serves FollowedFileStatus and McpFileStatus on a session worker host.
// Upstream: apps/p4/plugins/mcp/file-status-object.ts:28-88.
func ServeFileStatus(h host.FacetHost, files *FileServers) error {
	if err := h.Serve(
		FollowedFileStatus,
		host.LocalFactory(func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			shownW := self.Writable(FileStatus{Kind: "reading"})
			heldReg := self.Registry(base.EraseRegistry(harness.HeldThingsRegistry))

			self.OnLive(func(ctx host.Ctx) *host.Handled {
				return host.AwaitingCtx(ctx, func() error {
					show := func() {
						if !files.Known() {
							return
						}
						var holding *harness.Holding
						if hs, ok := heldReg.Value().(harness.HeldThingsState); ok {
							holding = hs.Value
						}
						_ = shownW.Set(StatusOfFiles(files, holding))
					}

					stopStatus := files.OnStatus(show)
					defer stopStatus()

					watchHandle, err := heldReg.Watch(ctx)
					if err == nil && watchHandle != nil {
						chord.StartUnlessEnded(func() {
							watchHandle.Start(func(_ context.Context, _ chord.NativeWatchCall[any]) error {
								show()
								return nil
							})
						})
						defer func() { _, _ = watchHandle.Stop() }()
					}

					show()
					<-ctx.Done()
					return nil
				})
			})

			statusDerived := self.Derive([]any{shownW}, func(vals []any) (delta.JsonValue, error) {
				st, _ := vals[0].(FileStatus)
				if st.Kind == "" {
					st = FileStatus{Kind: "reading"}
				}
				return fileStatusToJSON(st), nil
			})

			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"status": statusDerived,
				},
			}, nil
		}),
		host.ServeOptions{},
	); err != nil {
		return err
	}

	admit, err := base.AdmitBySessionAccess(McpFileStatus)
	if err != nil {
		return err
	}

	return h.Serve(
		McpFileStatus,
		host.AdmittedFactory(func(_ *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			followed := self.Get(FollowedFileStatus, delta.NewJsonObject(0))
			statusWatch := forwardMember(self, followed, "status")
			return contracts.MembersImplementation{
				StateBuild: map[string]contracts.StateBuilder{
					"status": func() chord.Watchable[delta.JsonValue] { return statusWatch },
				},
			}, nil
		}),
		host.ServeOptions{Admit: admit},
	)
}

// StatusOfFiles snapshots files together with the nearest held McpFilesKind thing in holding.
// Upstream: apps/p4/plugins/mcp/file-status-object.ts:62-88.
func StatusOfFiles(files *FileServers, holding *harness.Holding) FileStatus {
	var nearestPtr *McpFilesID
	if holding != nil && holding.Things != nil {
		list := holding.Things[McpFilesKind.Name]
		if len(list) > 0 {
			id := McpFilesID(list[len(list)-1].Thing)
			nearestPtr = &id
		}
	}
	views := files.Places()
	places := make([]PlaceStatus, 0, len(views))
	for _, view := range views {
		servers := make([]ServerStatusDTO, 0, len(view.Runs))
		for _, run := range view.Runs {
			var tools []McpTool
			if l := run.Listing(); l != nil {
				tools = make([]McpTool, len(l.Tools))
				for i, t := range l.Tools {
					tools[i] = t.McpTool
				}
			} else {
				tools = []McpTool{}
			}
			servers = append(servers, ServerStatusDTO{
				Name:   run.Server.Name,
				Status: run.Status(),
				Tools:  tools,
			})
		}
		places = append(places, PlaceStatus{
			Machine: string(view.Location.Machine),
			Folder:  view.Location.Folder,
			State:   view.State,
			Servers: servers,
		})
	}
	return FileStatus{
		Kind:   "known",
		Thing:  nearestPtr,
		Places: places,
	}
}
