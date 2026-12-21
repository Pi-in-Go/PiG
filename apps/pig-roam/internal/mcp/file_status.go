package mcp

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// ServerStatusDTO is one file server's status and tools in PlaceStatus.
// Upstream: apps/p4/plugins/mcp/file-status.ts:43.
type ServerStatusDTO struct {
	Name   string    `json:"name"`
	Status McpStatus `json:"status"`
	Tools  []McpTool `json:"tools"`
}

// PlaceStatus is one location's `mcp.json` files state and running servers.
// Upstream: apps/p4/plugins/mcp/file-status.ts:46.
type PlaceStatus struct {
	Machine string            `json:"machine"`
	Folder  base.FolderPath   `json:"folder"`
	State   PlaceState        `json:"state"`
	Servers []ServerStatusDTO `json:"servers"`
}

// FileStatus is the session's `mcp.json` file servers status ("reading" or "known").
// Upstream: apps/p4/plugins/mcp/file-status.ts:52-58.
type FileStatus struct {
	Kind   string        `json:"kind"` // "reading" | "known"
	Thing  *McpFilesID   `json:"thing,omitempty"`
	Places []PlaceStatus `json:"places,omitempty"`
}

// Schemas for McpFileStatus and FollowedFileStatus.
var (
	FileProblemSchema = contracts.Obj(
		contracts.Prop("server", contracts.Union([]contracts.Schema{contracts.Str(), contracts.Nul()})),
		contracts.Prop("reason", contracts.Str()),
	)

	FileReadSchema = contracts.Obj(
		contracts.Prop("source", contracts.OneOf("machine", "project")),
		contracts.Prop("path", contracts.Str()),
		contracts.Prop("found", contracts.Bool()),
		contracts.Prop("off", contracts.Bool()),
		contracts.Prop("problems", contracts.Arr(FileProblemSchema)),
	)

	PlaceStateSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("reading"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("off"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("noMachine"))),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("read")),
			contracts.Prop("files", contracts.Arr(FileReadSchema)),
		),
	})

	ServerStatusSchema = contracts.Obj(
		contracts.Prop("name", contracts.Str()),
		contracts.Prop("status", McpStatusSchema),
		contracts.Prop("tools", contracts.Arr(McpToolSchema)),
	)

	PlaceStatusSchema = contracts.Obj(
		contracts.Prop("machine", contracts.Str()),
		contracts.Prop("folder", FolderPathSchema),
		contracts.Prop("state", PlaceStateSchema),
		contracts.Prop("servers", contracts.Arr(ServerStatusSchema)),
	)

	FileStatusSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("reading"))),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("known")),
			contracts.Prop("thing", contracts.Union([]contracts.Schema{McpFilesIDSchema, contracts.Nul()})),
			contracts.Prop("places", contracts.Arr(PlaceStatusSchema)),
		),
	})
)

// McpFileStatus is the remote contract `pi.mcp.file-status` v1 served on session workers.
// Upstream: apps/p4/plugins/mcp/file-status.ts:61-71.
var McpFileStatus = mustDefineRemoteContract(PluginID("file-status"), contracts.RemoteDeclaration{
	Version: 1,
	Params:  contracts.Params{contracts.Prop("session", contracts.Str())},
	HostAddress: func(params *delta.JsonObject) (contracts.Address, error) {
		return base.SessionAddress(base.SessionId(jsonStr(params, "session"))), nil
	},
	Admission: new(contracts.Obj()),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("status", FileStatusSchema),
	},
	Ticks: []contracts.TickEntry{
		contracts.Tick("read", contracts.TickDeclaration{Gives: []string{"status"}}),
	},
})

func fileStatusToJSON(st FileStatus) *delta.JsonObject {
	if st.Kind != "known" {
		return delta.JsonObjectOf("kind", "reading")
	}
	var thingVal delta.JsonValue
	if st.Thing != nil {
		thingVal = *st.Thing
	}
	places := make([]any, len(st.Places))
	for i, pl := range st.Places {
		places[i] = placeStatusToJSON(pl)
	}
	return delta.JsonObjectOf(
		"kind", "known",
		"thing", thingVal,
		"places", places,
	)
}

func placeStatusToJSON(pl PlaceStatus) *delta.JsonObject {
	servers := make([]any, len(pl.Servers))
	for i, srv := range pl.Servers {
		tools := make([]any, len(srv.Tools))
		for j, t := range srv.Tools {
			tools[j] = toolToJSON(t)
		}
		servers[i] = delta.JsonObjectOf(
			"name", srv.Name,
			"status", statusToJSON(srv.Status),
			"tools", tools,
		)
	}
	return delta.JsonObjectOf(
		"machine", pl.Machine,
		"folder", string(pl.Folder),
		"state", placeStateToJSON(pl.State),
		"servers", servers,
	)
}

func placeStateToJSON(ps PlaceState) *delta.JsonObject {
	if ps.Kind != "read" {
		return delta.JsonObjectOf("kind", ps.Kind)
	}
	files := make([]any, len(ps.Files))
	for i, f := range ps.Files {
		probs := make([]any, len(f.Problems))
		for j, p := range f.Problems {
			var srv any
			if p.HasServer {
				srv = p.Server
			}
			probs[j] = delta.JsonObjectOf("server", srv, "reason", p.Reason)
		}
		files[i] = delta.JsonObjectOf(
			"source", string(f.Source),
			"path", f.Path,
			"found", f.Found,
			"off", f.Off,
			"problems", probs,
		)
	}
	return delta.JsonObjectOf("kind", "read", "files", files)
}
