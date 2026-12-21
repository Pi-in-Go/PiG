package prompt

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Ported from apps/p4/plugins/prompt/agents-files-list.ts.

// AgentsFileSource is the switch an AGENTS.md file comes from (agents-files-list.ts:12-15).
type AgentsFileSource string

const (
	AgentsSourceServerGlobal  AgentsFileSource = "serverGlobal"
	AgentsSourceMachineGlobal AgentsFileSource = "machineGlobal"
	AgentsSourceWorkingFolder AgentsFileSource = "workingFolder"
)

// Enabled reports whether switches enables this AgentsFileSource.
func (s AgentsFileSource) Enabled(sw AgentsFilesSwitches) bool {
	switch s {
	case AgentsSourceServerGlobal:
		return sw.ServerGlobal
	case AgentsSourceMachineGlobal:
		return sw.MachineGlobal
	case AgentsSourceWorkingFolder:
		return sw.WorkingFolder
	default:
		return false
	}
}

// FoundFile is one discovered AGENTS.md file: its full path and its switch (agents-files-found.ts:27).
type FoundFile struct {
	Path   string           `json:"path"`
	Source AgentsFileSource `json:"source"`
}

// FoundFilesResult is the "found" variant of AgentsFilesFound.
type FoundFilesResult struct {
	Kind  string      `json:"kind"` // always "found"
	Files []FoundFile `json:"files"`
}

// AgentsFilesFound is the live state of AgentsFilesList: reading, failed, or found (agents-files-list.ts:21-28).
type AgentsFilesFound struct {
	Kind  LookedKind  `json:"kind"`
	Files []FoundFile `json:"files,omitempty"`
}

// AgentsFileSourceSchema is the Chord schema for AgentsFileSource.
var AgentsFileSourceSchema = contracts.OneOf(
	string(AgentsSourceServerGlobal),
	string(AgentsSourceMachineGlobal),
	string(AgentsSourceWorkingFolder),
)

// AgentsFilesFoundSchema is the Chord schema for AgentsFilesFound (agents-files-list.ts:21-25).
var AgentsFilesFoundSchema = contracts.Union([]contracts.Schema{
	contracts.Obj(contracts.Prop("kind", contracts.Lit("reading"))),
	contracts.Obj(contracts.Prop("kind", contracts.Lit("failed"))),
	contracts.Obj(
		contracts.Prop("kind", contracts.Lit("found")),
		contracts.Prop("files", contracts.Arr(contracts.Obj(
			contracts.Prop("path", contracts.Str()),
			contracts.Prop("source", AgentsFileSourceSchema),
		))),
	),
})

// AgentsFilesList is the remote Chord contract `pi.prompt.agents-files-list` v1 (agents-files-list.ts:34-41).
var AgentsFilesList = mustRemoteContract(PluginID("agents-files-list"), contracts.RemoteDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("workspace", contracts.Str()),
		contracts.Prop("machine", ListedMachineSchema),
		contracts.Prop("folder", ListedFolderSchema),
	},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
		return base.ServerAddress(), nil
	},
	Admission: ptrSchema(contracts.Obj(contracts.Prop("kind", contracts.Str()))),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("files", AgentsFilesFoundSchema),
	},
})

func mustRemoteContract(name string, decl contracts.RemoteDeclaration) *contracts.Contract {
	c, err := contracts.Remote(name, decl)
	if err != nil {
		panic(fmt.Sprintf("prompt: define remote contract %s: %v", name, err))
	}
	return c
}

func mustLocalContract(name string, decl contracts.LocalDeclaration) *contracts.Contract {
	c, err := contracts.Local(name, decl)
	if err != nil {
		panic(fmt.Sprintf("prompt: define local contract %s: %v", name, err))
	}
	return c
}

func ptrSchema(s contracts.Schema) *contracts.Schema { return &s }
