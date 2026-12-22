package coding

import (
	"context"
	"fmt"
)

// Upstream apps/p4/plugins/coding/worker.ts: the coding plugin on a session's
// worker: exposes the project kind's `make` tool (`pi__coding__project__make`)
// to agents, creating a project right below a place where the agents hold a
// role, Private in its make commit when asked.

const (
	// ProjectWorkerDescription describes the project workspace tools group.
	ProjectWorkerDescription = "Projects: a folder on a machine that its sessions start in."
	// ProjectMakeToolShortName is the short tool name within the project kind.
	ProjectMakeToolShortName = "make"
	// ProjectMakeToolName is the code-mode qualified tool name.
	ProjectMakeToolName = "pi__coding__project__make"
)

// ProjectMakeParams are the arguments accepted by `pi__coding__project__make`.
type ProjectMakeParams struct {
	Workspace string              `json:"workspace"`
	Name      string              `json:"name"`
	Folder    string              `json:"folder"`
	Machine   *string             `json:"machine,omitempty"`
	Model     OptionalModelChoice `json:"model,omitempty"`
	Private   *bool               `json:"private,omitempty"`
}

// Validate checks ProjectMakeParams against upstream's tool parameter schema.
func (p ProjectMakeParams) Validate() error {
	if p.Workspace == "" {
		return fmt.Errorf("coding: workspace is required")
	}
	if len(p.Name) < 1 || len(p.Name) > MaxProjectNameLen {
		return fmt.Errorf("coding: name length must be between 1 and %d", MaxProjectNameLen)
	}
	return p.ProjectInput().Validate()
}

// ProjectInput extracts the ProjectInput fields from ProjectMakeParams.
func (p ProjectMakeParams) ProjectInput() ProjectInput {
	return ProjectInput{
		Folder:  p.Folder,
		Machine: p.Machine,
		Model:   p.Model,
		Private: p.Private,
	}
}

// ProjectMakeResult is the structured output of `pi__coding__project__make`.
type ProjectMakeResult struct {
	Workspace string `json:"workspace"`
}

// AgentWorkspaceMaker abstracts `makeWorkspaceAsAgents(here, workspace, Project, { name, input }, ctx)`.
type AgentWorkspaceMaker interface {
	MakeWorkspaceAsAgents(ctx context.Context, parent, kind, name string, input ProjectInput) (string, error)
}

// ProjectToolSpec describes the static metadata of the worker's `make` tool.
type ProjectToolSpec struct {
	WorkspaceKind        string
	WorkspaceDescription string
	ToolName             string
	QualifiedName        string
	Description          string
}

// MakeProjectToolSpec builds the worker tool descriptor matching upstream `worker.ts`.
func MakeProjectToolSpec(workspaceFrom, makerNote string) ProjectToolSpec {
	return ProjectToolSpec{
		WorkspaceKind:        ProjectKind,
		WorkspaceDescription: ProjectWorkerDescription,
		ToolName:             ProjectMakeToolShortName,
		QualifiedName:        ProjectMakeToolName,
		Description: fmt.Sprintf(
			"Makes a project right below a place (%s): "+
				"`folder` its start folder (a full path), `machine` the machine it is on (a row's `thing` from "+
				"pi__things__workspace__things({ kind: \"pi__environments__machine\" }); this device when left out), "+
				"`model` what its sessions start with (the nearest session defaults' when left out); `private: true` makes it "+
				"Private: people from above don't see it. Answers `{ workspace }`. %s",
			workspaceFrom,
			makerNote,
		),
	}
}

// ExecuteProjectMake validates params and calls maker.MakeWorkspaceAsAgents
// for ProjectKind.
func ExecuteProjectMake(ctx context.Context, maker AgentWorkspaceMaker, params ProjectMakeParams) (ProjectMakeResult, error) {
	if err := params.Validate(); err != nil {
		return ProjectMakeResult{}, err
	}
	ws, err := maker.MakeWorkspaceAsAgents(ctx, params.Workspace, ProjectKind, params.Name, params.ProjectInput())
	if err != nil {
		return ProjectMakeResult{}, err
	}
	return ProjectMakeResult{Workspace: ws}, nil
}
