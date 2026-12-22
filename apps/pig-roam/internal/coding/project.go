package coding

import (
	"context"
	"errors"
	"fmt"
)

// Upstream apps/p4/plugins/coding/project.ts: the project workspace kind on
// the server (`pi.coding.project`): its `making` resolves the project's start
// (machine asked else this device's; model asked else nearest defaults' above;
// shared and opensWith copied from those defaults) and answers it as one fixed
// `pi.sessions.defaults` thing, "Session defaults", made in the project's own
// commit.

const (
	// SessionDefaultsKind is the upstream fixed thing kind created with each project.
	SessionDefaultsKind = "pi.sessions.defaults"
	// SessionDefaultsName is the fixed thing's name in a newly made project.
	SessionDefaultsName = "Session defaults"
	// ThisDeviceKind is upstream `pi.environments.this-device`.
	ThisDeviceKind = "pi.environments.this-device"
)

// ForbiddenError represents a forbidden refusal carrying a user-facing MessageData.
type ForbiddenError struct {
	Reason  string
	Message MessageData
}

func (e *ForbiddenError) Error() string {
	return e.Reason
}

// ErrNoMachine is returned when no machine was specified and this device has none.
var ErrNoMachine = &ForbiddenError{
	Reason:  "coding: no machine for the project",
	Message: Message("noMachine"),
}

// OpensWithKind distinguishes an app OpensWith from a view OpensWith.
type OpensWithKind string

const (
	OpensWithApp  OpensWithKind = "app"
	OpensWithView OpensWithKind = "view"
)

// OpensWith is what a workspace opens with: an app, a view, or nil (its kind's own).
type OpensWith struct {
	Kind OpensWithKind `json:"kind"`
	App  string        `json:"app,omitempty"`
	View string        `json:"view,omitempty"`
}

// Location is where a session works: a machine thing id and full folder path.
type Location struct {
	Machine string `json:"machine"`
	Folder  string `json:"folder"`
}

// SessionDefaults holds the defaults inherited or written for a project.
type SessionDefaults struct {
	Model     *ModelChoice `json:"model"`
	Location  *Location    `json:"location"`
	Shared    bool         `json:"shared"`
	OpensWith *string      `json:"opensWith"`
}

// CallerKind identifies who is making the project ("server", "person", "agent").
type CallerKind string

const (
	CallerServer CallerKind = "server"
	CallerPerson CallerKind = "person"
	CallerAgent  CallerKind = "agent"
)

// Caller describes the principal making a project.
type Caller struct {
	Kind    CallerKind
	Person  string
	Session string
}

// RequirementKind identifies a commit-time requirement produced by making.
type RequirementKind string

const (
	RequirementAnswer       RequirementKind = "answer"
	RequirementModelOffered RequirementKind = "model-offered"
)

// Requirement is a commit-time precondition checked when making a project.
type Requirement struct {
	Kind      RequirementKind
	Workspace string
	Thing     string       // RequirementAnswer (machine thing id)
	Caller    Caller       // RequirementAnswer
	Tick      string       // RequirementAnswer
	Model     *ModelChoice // RequirementModelOffered
}

// FixedThingSpec describes a thing created atomically inside a workspace's make commit.
type FixedThingSpec struct {
	Kind  string
	Name  string
	Input SessionDefaults
	Fixed bool
}

// ProjectMakingRequest is the input to MakeProject.
type ProjectMakingRequest struct {
	Parent string
	Input  ProjectInput
	Caller Caller
}

// ProjectMakingResult is the output of MakeProject.
type ProjectMakingResult struct {
	Private  bool
	Requires []Requirement
	Things   []FixedThingSpec
}

// ProjectMakingDeps provides the server dependencies read by MakeProject.
type ProjectMakingDeps interface {
	NearestDefaults(ctx context.Context, parent string) (SessionDefaults, error)
	ThisDevice(ctx context.Context) (string, error)
	CheckMachine(ctx context.Context, parent, machine string, caller Caller) error
	MachineTick(caller Caller) string
}

// MakeProject implements the `making` hook of upstream `serveProject`.
func MakeProject(ctx context.Context, deps ProjectMakingDeps, req ProjectMakingRequest) (ProjectMakingResult, error) {
	if err := req.Input.Validate(); err != nil {
		return ProjectMakingResult{}, err
	}
	above, err := deps.NearestDefaults(ctx, req.Parent)
	if err != nil {
		return ProjectMakingResult{}, err
	}

	var machine string
	if req.Input.Machine != nil {
		machine = *req.Input.Machine
	} else {
		machine, err = deps.ThisDevice(ctx)
		if err != nil {
			return ProjectMakingResult{}, err
		}
		if machine == "" {
			return ProjectMakingResult{}, ErrNoMachine
		}
	}

	// Server code may name any machine; anyone else must pass the machine rule now and at commit.
	if req.Caller.Kind != CallerServer {
		if err := deps.CheckMachine(ctx, req.Parent, machine, req.Caller); err != nil {
			return ProjectMakingResult{}, err
		}
	}

	var model *ModelChoice
	if req.Input.Model.Set {
		if req.Input.Model.Value != nil {
			m := *req.Input.Model.Value
			model = &m
		}
	} else if above.Model != nil {
		m := *above.Model
		model = &m
	}

	requires := make([]Requirement, 0, 2)
	if tick := deps.MachineTick(req.Caller); tick != "" {
		requires = append(requires, Requirement{
			Kind:      RequirementAnswer,
			Workspace: req.Parent,
			Thing:     machine,
			Caller:    req.Caller,
			Tick:      tick,
		})
	}
	if model != nil {
		m := *model
		requires = append(requires, Requirement{
			Kind:      RequirementModelOffered,
			Workspace: req.Parent,
			Model:     &m,
		})
	}

	var opensWithCopy *string
	if above.OpensWith != nil {
		s := *above.OpensWith
		opensWithCopy = &s
	}

	defaults := SessionDefaults{
		Model:     model,
		Location:  &Location{Machine: machine, Folder: req.Input.Folder},
		Shared:    above.Shared,
		OpensWith: opensWithCopy,
	}

	priv := false
	if req.Input.Private != nil {
		priv = *req.Input.Private
	}

	return ProjectMakingResult{
		Private:  priv,
		Requires: requires,
		Things: []FixedThingSpec{
			{
				Kind:  SessionDefaultsKind,
				Name:  SessionDefaultsName,
				Input: defaults,
				Fixed: true,
			},
		},
	}, nil
}

// WorkspaceKindHandler handles a workspace kind's server making hook.
type WorkspaceKindHandler func(ctx context.Context, req ProjectMakingRequest) (ProjectMakingResult, error)

// ProjectHost is the subset of a server host used by ServeProject.
type ProjectHost interface {
	ServeWorkspaceKind(spec WorkspaceKindSpec, making WorkspaceKindHandler)
	ProjectMakingDeps() ProjectMakingDeps
}

// ServeProject registers the `pi.coding.project` workspace kind on host.
func ServeProject(host ProjectHost) {
	deps := host.ProjectMakingDeps()
	host.ServeWorkspaceKind(ProjectSpec, func(ctx context.Context, req ProjectMakingRequest) (ProjectMakingResult, error) {
		return MakeProject(ctx, deps, req)
	})
}

// IsForbiddenNoMachine reports whether err is ErrNoMachine.
func IsForbiddenNoMachine(err error) bool {
	var fe *ForbiddenError
	if !errors.As(err, &fe) {
		return false
	}
	return fe.Message.Key == "noMachine" && fe.Message.Plugin == PluginName
}

// FormatRequirement summarizes a requirement for diagnostics.
func FormatRequirement(r Requirement) string {
	switch r.Kind {
	case RequirementAnswer:
		return fmt.Sprintf("answer(%s,%s,%s)", r.Workspace, r.Thing, r.Tick)
	case RequirementModelOffered:
		if r.Model == nil {
			return fmt.Sprintf("model-offered(%s,<nil>)", r.Workspace)
		}
		return fmt.Sprintf("model-offered(%s,%s/%s)", r.Workspace, r.Model.Provider, r.Model.Model)
	default:
		return string(r.Kind)
	}
}
