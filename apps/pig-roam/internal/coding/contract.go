package coding

import (
	"fmt"
	"slices"
	"strings"
)

// Upstream apps/p4/plugins/coding/contract.ts: the coding plugin's contract
// (`@earendil-works/p4/v1/coding`): its workspace kind, a project, with a start
// folder. Data only: no app is named here (the coding app is a global app),
// hooks live in project.go / server.go.

const (
	// MaxFolderPathLen is the upstream FolderPath max length (4096).
	MaxFolderPathLen = 4096
	// MaxMachineIDLen is the upstream ProjectInput.machine max length (200).
	MaxMachineIDLen = 200
	// MaxModelFieldLen is the upstream ModelChoice provider/model max length (200).
	MaxModelFieldLen = 200
	// MaxProjectNameLen is the upstream project make name max length (200).
	MaxProjectNameLen = 200
)

// ThinkingLevels lists the Durable thinking levels in upstream order.
var ThinkingLevels = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

// ModelChoice is a model choice: provider thing id, model id, and thinking level.
type ModelChoice struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Thinking string `json:"thinking"`
}

// Validate checks ModelChoice against upstream's schema bounds.
func (m ModelChoice) Validate() error {
	if len(m.Provider) > MaxModelFieldLen {
		return fmt.Errorf("coding: provider exceeds %d characters", MaxModelFieldLen)
	}
	if len(m.Model) > MaxModelFieldLen {
		return fmt.Errorf("coding: model exceeds %d characters", MaxModelFieldLen)
	}
	if !slices.Contains(ThinkingLevels, m.Thinking) {
		return fmt.Errorf("coding: invalid thinking level %q", m.Thinking)
	}
	return nil
}

// OptionalModelChoice distinguishes an omitted model field (inherit nearest
// defaults' model) from an explicit null (no model chosen) or a ModelChoice.
type OptionalModelChoice struct {
	Set   bool
	Value *ModelChoice
}

// ProjectInput is a project's make input (upstream `ProjectInput`).
type ProjectInput struct {
	Folder  string              `json:"folder"`
	Machine *string             `json:"machine,omitempty"`
	Model   OptionalModelChoice `json:"model,omitempty"`
	Private *bool               `json:"private,omitempty"`
}

// ValidateFolderPath checks upstream FolderPath (`min: 1, max: 4096, pattern: "^/"`).
func ValidateFolderPath(folder string) error {
	if len(folder) < 1 || len(folder) > MaxFolderPathLen {
		return fmt.Errorf("coding: folder path length must be between 1 and %d", MaxFolderPathLen)
	}
	if !strings.HasPrefix(folder, "/") {
		return fmt.Errorf("coding: folder path must start with /")
	}
	return nil
}

// Validate checks ProjectInput against upstream's contract schema.
func (in ProjectInput) Validate() error {
	if err := ValidateFolderPath(in.Folder); err != nil {
		return err
	}
	if in.Machine != nil {
		if len(*in.Machine) < 1 || len(*in.Machine) > MaxMachineIDLen {
			return fmt.Errorf("coding: machine id length must be between 1 and %d", MaxMachineIDLen)
		}
	}
	if in.Model.Set && in.Model.Value != nil {
		if err := in.Model.Value.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// WorkspaceKindSpec describes a workspace kind's static contract metadata
// (upstream `codingPlugin.workspace("project", { leaf: false, make: { atLeast: editor }, ... })`).
type WorkspaceKindSpec struct {
	Name        string
	Leaf        bool
	MakeAtLeast string
	Views       []string
}

// ProjectSpec is the static declaration of the `pi.coding.project` workspace kind.
var ProjectSpec = WorkspaceKindSpec{
	Name:        ProjectKind,
	Leaf:        false,
	MakeAtLeast: "editor",
	Views:       []string{ProjectView},
}
