package prompt

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Prompt plugin contracts ported from apps/p4/plugins/prompt/contract.ts.

// Tick names shared by all four prompt kinds (contract.ts:37-191).
const (
	TickRead = "read"
	TickEdit = "edit"
)

// Kind names for the four prompt kinds.
const (
	InstructionsKindName = "pi.prompt.instructions"
	AgentsFilesKindName  = "pi.prompt.agents-files"
	SkillsKindName       = "pi.prompt.skills"
	TemplatesKindName    = "pi.prompt.templates"
)

// Typed thing IDs matching upstream contract.ts.
type (
	InstructionsID string
	AgentsFilesID  string
	SkillsID       string
	TemplatesID    string
)

// AgentsFilesSwitches controls which AGENTS.md files reach the agent's prompt (contract.ts:51-64).
type AgentsFilesSwitches struct {
	ServerGlobal  bool `json:"serverGlobal"`
	MachineGlobal bool `json:"machineGlobal"`
	WorkingFolder bool `json:"workingFolder"`
}

// DefaultAgentsFilesSwitches returns all three AGENTS.md switches enabled (contract.ts:98).
func DefaultAgentsFilesSwitches() AgentsFilesSwitches {
	return AgentsFilesSwitches{
		ServerGlobal:  true,
		MachineGlobal: true,
		WorkingFolder: true,
	}
}

// SomeAgentsFilesSwitches is a partial update for AgentsFilesSwitches (contract.ts:67-71).
type SomeAgentsFilesSwitches struct {
	ServerGlobal  *bool `json:"serverGlobal,omitempty"`
	MachineGlobal *bool `json:"machineGlobal,omitempty"`
	WorkingFolder *bool `json:"workingFolder,omitempty"`
}

// Empty reports whether all optional fields are unset.
func (s SomeAgentsFilesSwitches) Empty() bool {
	return s.ServerGlobal == nil && s.MachineGlobal == nil && s.WorkingFolder == nil
}

// Apply overlays non-nil fields onto base and returns the updated switches.
func (s SomeAgentsFilesSwitches) Apply(base AgentsFilesSwitches) AgentsFilesSwitches {
	out := base
	if s.ServerGlobal != nil {
		out.ServerGlobal = *s.ServerGlobal
	}
	if s.MachineGlobal != nil {
		out.MachineGlobal = *s.MachineGlobal
	}
	if s.WorkingFolder != nil {
		out.WorkingFolder = *s.WorkingFolder
	}
	return out
}

// SkillsSwitches controls which skills reach the agent's prompt (contract.ts:108-119).
type SkillsSwitches struct {
	User    bool `json:"user"`
	Project bool `json:"project"`
}

// DefaultSkillsSwitches returns both skills switches enabled.
func DefaultSkillsSwitches() SkillsSwitches {
	return SkillsSwitches{User: true, Project: true}
}

// TemplatesSwitches controls which prompt templates are offered (contract.ts:153-164).
type TemplatesSwitches struct {
	User    bool `json:"user"`
	Project bool `json:"project"`
}

// DefaultTemplatesSwitches returns both templates switches enabled.
func DefaultTemplatesSwitches() TemplatesSwitches {
	return TemplatesSwitches{User: true, Project: true}
}

// SomeSwitches is a partial update for SkillsSwitches or TemplatesSwitches (contract.ts:122, 167).
type SomeSwitches struct {
	User    *bool `json:"user,omitempty"`
	Project *bool `json:"project,omitempty"`
}

// Empty reports whether neither User nor Project is set.
func (s SomeSwitches) Empty() bool {
	return s.User == nil && s.Project == nil
}

// Apply overlays non-nil fields onto base and returns the updated Switches.
func (s SomeSwitches) Apply(base Switches) Switches {
	out := base
	if s.User != nil {
		out.User = *s.User
	}
	if s.Project != nil {
		out.Project = *s.Project
	}
	return out
}

// Chord schemas mirroring contract.ts.
var (
	InstructionsTextSchema = contracts.Str()
	InstructionsIDSchema   = contracts.Str()
	AgentsFilesIDSchema    = contracts.Str()
	SkillsIDSchema         = contracts.Str()
	TemplatesIDSchema      = contracts.Str()

	AgentsFilesSwitchesSchema = contracts.Obj(
		contracts.Prop("serverGlobal", contracts.Bool()),
		contracts.Prop("machineGlobal", contracts.Bool()),
		contracts.Prop("workingFolder", contracts.Bool()),
	)
	SomeAgentsFilesSwitchesSchema = contracts.Obj(
		contracts.Prop("serverGlobal", contracts.Opt(contracts.Bool())),
		contracts.Prop("machineGlobal", contracts.Opt(contracts.Bool())),
		contracts.Prop("workingFolder", contracts.Opt(contracts.Bool())),
	)

	SkillsSwitchesSchema = contracts.Obj(
		contracts.Prop("user", contracts.Bool()),
		contracts.Prop("project", contracts.Bool()),
	)
	SomeSkillsSwitchesSchema = contracts.Obj(
		contracts.Prop("user", contracts.Opt(contracts.Bool())),
		contracts.Prop("project", contracts.Opt(contracts.Bool())),
	)

	TemplatesSwitchesSchema = contracts.Obj(
		contracts.Prop("user", contracts.Bool()),
		contracts.Prop("project", contracts.Bool()),
	)
	SomeTemplatesSwitchesSchema = contracts.Obj(
		contracts.Prop("user", contracts.Opt(contracts.Bool())),
		contracts.Prop("project", contracts.Opt(contracts.Bool())),
	)
)

// KindPolicy captures upstream v1 policy metadata (`onePerPlace`, `override`, `make.atLeast`, `ticks.*.atLeast`)
// alongside the ThingKind declaration.
type KindPolicy struct {
	OnePerPlace bool
	Override    bool
	MakePeople  string // "editor"
	MakeAgents  string // "admin"
	ReadAtLeast string // "viewer"
	EditPeople  string // "editor"
	EditAgents  string // "admin"
	SeedName    string // empty when not seeded
}

// KindPolicies maps each prompt kind name to its upstream policy.
var KindPolicies = map[string]KindPolicy{
	InstructionsKindName: {
		OnePerPlace: true,
		Override:    false,
		MakePeople:  "editor",
		MakeAgents:  "admin",
		ReadAtLeast: "viewer",
		EditPeople:  "editor",
		EditAgents:  "admin",
	},
	AgentsFilesKindName: {
		OnePerPlace: false,
		Override:    true,
		MakePeople:  "editor",
		MakeAgents:  "admin",
		ReadAtLeast: "viewer",
		EditPeople:  "editor",
		EditAgents:  "admin",
		SeedName:    "AGENTS.md files",
	},
	SkillsKindName: {
		OnePerPlace: false,
		Override:    true,
		MakePeople:  "editor",
		MakeAgents:  "admin",
		ReadAtLeast: "viewer",
		EditPeople:  "editor",
		EditAgents:  "admin",
		SeedName:    "Skills",
	},
	TemplatesKindName: {
		OnePerPlace: false,
		Override:    true,
		MakePeople:  "editor",
		MakeAgents:  "admin",
		ReadAtLeast: "viewer",
		EditPeople:  "editor",
		EditAgents:  "admin",
		SeedName:    "Prompt templates",
	},
}

// The four ThingKinds declared by pi.prompt (contract.ts:28-191).
var (
	InstructionsKind = mustDefineInstructionsKind()
	AgentsFilesKind  = mustDefineAgentsFilesKind()
	SkillsKind       = mustDefineSkillsKind()
	TemplatesKind    = mustDefineTemplatesKind()
)

func mustDefineInstructionsKind() *things.ThingKind {
	inputSchema := contracts.Obj(contracts.Prop("text", contracts.Opt(InstructionsTextSchema)))
	k, err := things.DefineThing(PluginID("instructions"), things.ThingDeclaration{
		Version:    1,
		Makers:     things.MakersAnyone,
		Workspaces: things.WorkspacesOne,
		Stacking:   things.StackingAll,
		State: map[string]contracts.Schema{
			"text": InstructionsTextSchema,
		},
		Methods: map[string]*contracts.Method{
			"set": contracts.NewMethod(contracts.Obj(contracts.Prop("text", InstructionsTextSchema))),
		},
		Ticks: map[string]things.TickDeclaration{
			TickRead: {
				Label: ptrMsg(Message(MsgTickRead)),
				Gives: []string{"text"},
			},
			TickEdit: {
				Label: ptrMsg(Message(MsgTickEdit)),
				Gives: []string{TickRead, "set"},
			},
		},
		DefaultTicks: things.DefaultTicks{
			Everyone: []string{TickRead, TickEdit},
			Agents:   []string{TickRead},
			Guests:   []string{TickRead},
		},
		Input: &inputSchema,
	})
	if err != nil {
		panic(fmt.Sprintf("prompt: define InstructionsKind: %v", err))
	}
	return k
}

func mustDefineAgentsFilesKind() *things.ThingKind {
	inputSchema := SomeAgentsFilesSwitchesSchema
	k, err := things.DefineThing(PluginID("agents-files"), things.ThingDeclaration{
		Version:    1,
		Makers:     things.MakersAnyone,
		Workspaces: things.WorkspacesOne,
		Stacking:   things.StackingNearest,
		State: map[string]contracts.Schema{
			"serverGlobal":  contracts.Bool(),
			"machineGlobal": contracts.Bool(),
			"workingFolder": contracts.Bool(),
		},
		Methods: map[string]*contracts.Method{
			"set": contracts.NewMethod(SomeAgentsFilesSwitchesSchema),
		},
		Ticks: map[string]things.TickDeclaration{
			TickRead: {
				Label: ptrMsg(Message(MsgTickRead)),
				Gives: []string{"serverGlobal", "machineGlobal", "workingFolder"},
			},
			TickEdit: {
				Label: ptrMsg(Message(MsgTickEdit)),
				Gives: []string{TickRead, "set"},
			},
		},
		DefaultTicks: things.DefaultTicks{
			Everyone: []string{TickRead, TickEdit},
			Agents:   []string{TickRead},
			Guests:   []string{TickRead},
		},
		Input: &inputSchema,
		One:   &things.OneThingDeclaration{Name: "AGENTS.md files", Input: map[string]any{}},
	})
	if err != nil {
		panic(fmt.Sprintf("prompt: define AgentsFilesKind: %v", err))
	}
	return k
}

func mustDefineSkillsKind() *things.ThingKind {
	inputSchema := SomeSkillsSwitchesSchema
	k, err := things.DefineThing(PluginID("skills"), things.ThingDeclaration{
		Version:    1,
		Makers:     things.MakersAnyone,
		Workspaces: things.WorkspacesOne,
		Stacking:   things.StackingNearest,
		State: map[string]contracts.Schema{
			"user":    contracts.Bool(),
			"project": contracts.Bool(),
		},
		Methods: map[string]*contracts.Method{
			"set": contracts.NewMethod(SomeSkillsSwitchesSchema),
		},
		Ticks: map[string]things.TickDeclaration{
			TickRead: {
				Label: ptrMsg(Message(MsgTickRead)),
				Gives: []string{"user", "project"},
			},
			TickEdit: {
				Label: ptrMsg(Message(MsgTickEdit)),
				Gives: []string{TickRead, "set"},
			},
		},
		DefaultTicks: things.DefaultTicks{
			Everyone: []string{TickRead, TickEdit},
			Agents:   []string{TickRead},
			Guests:   []string{TickRead},
		},
		Input: &inputSchema,
		One:   &things.OneThingDeclaration{Name: "Skills", Input: map[string]any{}},
	})
	if err != nil {
		panic(fmt.Sprintf("prompt: define SkillsKind: %v", err))
	}
	return k
}

func mustDefineTemplatesKind() *things.ThingKind {
	inputSchema := SomeTemplatesSwitchesSchema
	k, err := things.DefineThing(PluginID("templates"), things.ThingDeclaration{
		Version:    1,
		Makers:     things.MakersAnyone,
		Workspaces: things.WorkspacesOne,
		Stacking:   things.StackingNearest,
		State: map[string]contracts.Schema{
			"user":    contracts.Bool(),
			"project": contracts.Bool(),
		},
		Methods: map[string]*contracts.Method{
			"set": contracts.NewMethod(SomeTemplatesSwitchesSchema),
		},
		Ticks: map[string]things.TickDeclaration{
			TickRead: {
				Label: ptrMsg(Message(MsgTickRead)),
				Gives: []string{"user", "project"},
			},
			TickEdit: {
				Label: ptrMsg(Message(MsgTickEdit)),
				Gives: []string{TickRead, "set"},
			},
		},
		DefaultTicks: things.DefaultTicks{
			Everyone: []string{TickRead, TickEdit},
			Agents:   []string{TickRead},
			Guests:   []string{TickRead},
		},
		Input: &inputSchema,
		One:   &things.OneThingDeclaration{Name: "Prompt templates", Input: map[string]any{}},
	})
	if err != nil {
		panic(fmt.Sprintf("prompt: define TemplatesKind: %v", err))
	}
	return k
}

func ptrMsg(m contracts.MessageData) *contracts.MessageData { return &m }
