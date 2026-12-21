package runtime

import (
	"context"
	"errors"
	"fmt"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
)

const (
	WorkspaceKindCoding  = "p4.coding.coding"
	WorkspaceKindProject = "p4.coding.project"

	// Limits for Coding Project inputs and total live projects under Coding.
	// Upstream: apps/p4/plugins/coding/contract.ts:18-22 (folder <=4096, machine <=200),
	// things name <=200; PiG Roam caps model <=200 and live projects <=200.
	MaxCodingProjects       = 200
	MaxCodingProjectName    = 200
	MaxCodingProjectFolder  = 4096
	MaxCodingProjectModel   = 200
	MaxCodingProjectMachine = 200
)

// FullPathRequiredMessage returns the validation error text when a folder path is not absolute.
// Upstream apps/p4/plugins/coding/messages.ts:27 uses "A full path, starting with /." (POSIX);
// on Windows we avoid mentioning "/" so users know drive paths like C:\project are expected.
func FullPathRequiredMessage() string {
	if goruntime.GOOS == "windows" {
		return "A full path is required."
	}
	return "A full path, starting with /."
}

// ValidateAbsFolderPath checks that raw is a clean, unambiguous absolute directory path
// on the current OS, refusing drive-relative paths (e.g. C:foo), UNC paths (\\server\share),
// extended-length / device prefixes (\\?\..., \\.\...), and NUL bytes.
func ValidateAbsFolderPath(raw string) (string, error) {
	folder := strings.TrimSpace(raw)
	if folder == "" || len(folder) > MaxCodingProjectFolder || strings.ContainsRune(folder, '\x00') {
		return "", errors.New(FullPathRequiredMessage())
	}
	if goruntime.GOOS == "windows" {
		// Refuse UNC paths (\\server\share or //server/share) and extended/device prefixes (\\?\, \\.\).
		if strings.HasPrefix(folder, `\\`) || strings.HasPrefix(folder, "//") {
			return "", errors.New(FullPathRequiredMessage())
		}
	}
	// filepath.IsAbs returns false for Windows drive-relative paths like "C:foo" and root-relative "\foo".
	if !filepath.IsAbs(folder) {
		return "", errors.New(FullPathRequiredMessage())
	}
	cleanFolder := filepath.Clean(folder)
	if !filepath.IsAbs(cleanFolder) || len(cleanFolder) > MaxCodingProjectFolder {
		return "", errors.New(FullPathRequiredMessage())
	}
	return cleanFolder, nil
}

// CodingProject is one Project workspace below the Coding workspace,
// backed by *things.World (<dataDir>/things.db).
// Upstream: apps/p4/plugins/coding/contract.ts:32-41, project.ts:32-66.
type CodingProject struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Folder  string `json:"folder"`
	Model   string `json:"model,omitempty"`
	Machine string `json:"machine,omitempty"`
	Parent  string `json:"parent"`
}

// CodingTree is the live workspace tree rooted at the Coding workspace.
// Upstream: apps/p4/plugins/coding/starter.ts:70, coding-kind.ts:11, project.ts:32.
type CodingTree struct {
	CodingID   string          `json:"codingId"`
	CodingName string          `json:"codingName"`
	Projects   []CodingProject `json:"projects"`
}

// registerCodingWorkspaceKinds registers p4.coding.coding and p4.coding.project
// in w and ensures one starter 'Coding' workspace exists under Pi
// (upstream apps/p4/plugins/coding/contract.ts:32-49, starter.ts:70).
func (r *Runtime) registerCodingWorkspaceKinds(w *things.World) error {
	if w == nil {
		return nil
	}
	codingKind, err := things.DefineWorkspace(WorkspaceKindCoding, things.WorkspaceKindInfo{
		Leaf:   false,
		Makers: things.MakersPeople,
		Input:  contracts.Obj(),
		DefaultTicks: things.DefaultTicks{
			Everyone: []string{things.MakeTick(WorkspaceKindProject), things.MakeTick("p4.sessions.session")},
		},
	})
	if err != nil {
		return fmt.Errorf("define coding workspace kind: %w", err)
	}
	w.RegisterWorkspaceKind(codingKind)

	projectKind, err := things.DefineWorkspace(WorkspaceKindProject, things.WorkspaceKindInfo{
		Leaf:   false,
		Makers: things.MakersPeople,
		MadeIn: []string{WorkspaceKindCoding},
		Input:  contracts.Obj(),
		DefaultTicks: things.DefaultTicks{
			Everyone: []string{
				things.MakeTick("p4.sessions.session"),
				things.MakeTick("p4.notes.notes"),
				things.TickLink,
				things.TickHide,
				things.TickRename,
			},
			Agents: []string{things.MakeTick("p4.notes.notes")},
		},
	})
	if err != nil {
		return fmt.Errorf("define project workspace kind: %w", err)
	}
	w.RegisterWorkspaceKind(projectKind)

	// Starter pass (upstream apps/p4/plugins/coding/starter.ts:70-108):
	// idempotently create one starter 'Coding' workspace under Pi if none exists.
	if _, err := r.ensureCodingWorkspace(w); err != nil {
		return err
	}
	return nil
}

func (r *Runtime) ensureCodingWorkspace(w *things.World) (string, error) {
	owner := things.PersonCaller(w.MachineOwner())
	children, err := w.WorkspaceChildren(owner, w.Pi())
	if err != nil {
		return "", err
	}
	for _, ch := range children {
		if ch.Kind == WorkspaceKindCoding {
			return ch.Workspace, nil
		}
	}
	wsID, err := w.MakeWorkspace(things.ServerCaller(), w.Pi(), WorkspaceKindCoding, "Coding", nil, things.Without{})
	if err != nil {
		return "", fmt.Errorf("starter coding workspace: %w", err)
	}
	if r.thingsRunner != nil {
		_ = r.thingsRunner.RunPending(context.Background())
	}
	return wsID, nil
}

// ListCodingTree returns the Coding root workspace and its Project children.
// Upstream: apps/p4/plugins/coding/rail-tree.tsx:49, project-screen.tsx:20.
func (r *Runtime) ListCodingTree() (CodingTree, error) {
	if r == nil {
		return CodingTree{}, errors.New("runtime not initialized")
	}
	w := r.ThingsWorld()
	if w == nil {
		return CodingTree{}, errors.New("things world not initialized")
	}
	codingID, err := r.ensureCodingWorkspace(w)
	if err != nil {
		return CodingTree{}, err
	}
	owner := things.PersonCaller(w.MachineOwner())
	codingInfo, err := w.WorkspaceInfo(owner, codingID)
	if err != nil {
		return CodingTree{}, err
	}
	children, err := w.WorkspaceChildren(owner, codingID)
	if err != nil {
		return CodingTree{}, err
	}
	projects := make([]CodingProject, 0, len(children))
	for _, ch := range children {
		if ch.Kind != WorkspaceKindProject {
			continue
		}
		info, err := w.WorkspaceInfo(owner, ch.Workspace)
		if err != nil || info == nil {
			continue
		}
		proj := CodingProject{
			ID:     info.Workspace,
			Name:   info.Name,
			Parent: codingID,
		}
		if m, ok := info.Summary.(map[string]any); ok {
			if s, ok := m["folder"].(string); ok {
				proj.Folder = s
			}
			if s, ok := m["model"].(string); ok {
				proj.Model = s
			}
			if s, ok := m["machine"].(string); ok {
				proj.Machine = s
			}
		}
		projects = append(projects, proj)
	}
	return CodingTree{
		CodingID:   codingID,
		CodingName: codingInfo.Name,
		Projects:   projects,
	}, nil
}

// CreateCodingProject validates ProjectInput (upstream apps/p4/plugins/coding/contract.ts:18-22,
// project.ts:32-66) and creates a Project workspace under Coding in *things.World.
func (r *Runtime) CreateCodingProject(name, folder, model, machine string) (CodingProject, error) {
	if r == nil {
		return CodingProject{}, errors.New("runtime not initialized")
	}
	w := r.ThingsWorld()
	if w == nil {
		return CodingProject{}, errors.New("things world not initialized")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return CodingProject{}, errors.New("A name is needed.")
	}
	if len(name) > MaxCodingProjectName {
		return CodingProject{}, fmt.Errorf("project name must be at most %d characters", MaxCodingProjectName)
	}
	model = strings.TrimSpace(model)
	if len(model) > MaxCodingProjectModel {
		return CodingProject{}, fmt.Errorf("project model must be at most %d characters", MaxCodingProjectModel)
	}
	machine = strings.TrimSpace(machine)
	if len(machine) > MaxCodingProjectMachine {
		return CodingProject{}, fmt.Errorf("project machine must be at most %d characters", MaxCodingProjectMachine)
	}
	cleanFolder, err := ValidateAbsFolderPath(folder)
	if err != nil {
		return CodingProject{}, err
	}
	resolvedFolder, err := filepath.EvalSymlinks(cleanFolder)
	if err != nil {
		return CodingProject{}, fmt.Errorf("folder not accessible: %w", err)
	}
	resolvedFolder, err = ValidateAbsFolderPath(resolvedFolder)
	if err != nil {
		return CodingProject{}, err
	}
	// Confine directory verification with os.Root on the resolved path so a retargeted symlink cannot escape.
	root, err := os.OpenRoot(resolvedFolder)
	if err != nil {
		return CodingProject{}, fmt.Errorf("folder not accessible: %w", err)
	}
	_ = root.Close()

	r.projectMu.Lock()
	defer r.projectMu.Unlock()

	codingID, err := r.ensureCodingWorkspace(w)
	if err != nil {
		return CodingProject{}, err
	}
	owner := things.PersonCaller(w.MachineOwner())
	children, err := w.WorkspaceChildren(owner, codingID)
	if err != nil {
		return CodingProject{}, err
	}
	liveProjects := 0
	for _, ch := range children {
		if ch.Kind == WorkspaceKindProject {
			liveProjects++
		}
	}
	if liveProjects >= MaxCodingProjects {
		return CodingProject{}, fmt.Errorf("project limit reached (max %d)", MaxCodingProjects)
	}

	wsID, err := w.MakeWorkspace(owner, codingID, WorkspaceKindProject, name, nil, things.Without{})
	if err != nil {
		return CodingProject{}, err
	}
	summary := map[string]any{
		"folder": resolvedFolder,
	}
	if model != "" {
		summary["model"] = model
	}
	if machine != "" {
		summary["machine"] = machine
	}
	_ = w.SetFacts(wsID, 0, things.AttentionNone, summary, 1)
	if r.thingsRunner != nil {
		_ = r.thingsRunner.RunPending(context.Background())
	}
	return CodingProject{
		ID:      wsID,
		Name:    name,
		Folder:  resolvedFolder,
		Model:   model,
		Machine: machine,
		Parent:  codingID,
	}, nil
}

// GetCodingProject returns one Project workspace by ID, or ErrCodingProjectNotFound if gone/archived.
// Upstream: apps/p4/plugins/coding/project-screen.tsx:28.
var ErrCodingProjectNotFound = errors.New("project not found")

func (r *Runtime) GetCodingProject(id string) (CodingProject, error) {
	if r == nil {
		return CodingProject{}, errors.New("runtime not initialized")
	}
	w := r.ThingsWorld()
	if w == nil {
		return CodingProject{}, errors.New("things world not initialized")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return CodingProject{}, ErrCodingProjectNotFound
	}
	owner := things.PersonCaller(w.MachineOwner())
	info, err := w.WorkspaceInfo(owner, id)
	if err != nil || info == nil || info.Kind != WorkspaceKindProject {
		return CodingProject{}, ErrCodingProjectNotFound
	}
	proj := CodingProject{
		ID:     info.Workspace,
		Name:   info.Name,
		Parent: info.Parent,
	}
	if m, ok := info.Summary.(map[string]any); ok {
		if s, ok := m["folder"].(string); ok {
			proj.Folder = s
		}
		if s, ok := m["model"].(string); ok {
			proj.Model = s
		}
		if s, ok := m["machine"].(string); ok {
			proj.Machine = s
		}
	}
	return proj, nil
}

// RenameCodingProject renames a Project workspace in *things.World.
func (r *Runtime) RenameCodingProject(id, name string) (CodingProject, error) {
	if r == nil {
		return CodingProject{}, errors.New("runtime not initialized")
	}
	w := r.ThingsWorld()
	if w == nil {
		return CodingProject{}, errors.New("things world not initialized")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return CodingProject{}, errors.New("A name is needed.")
	}
	proj, err := r.GetCodingProject(id)
	if err != nil {
		return CodingProject{}, err
	}
	owner := things.PersonCaller(w.MachineOwner())
	if err := w.RenameWorkspace(owner, proj.Parent, proj.ID, name); err != nil {
		return CodingProject{}, err
	}
	proj.Name = name
	return proj, nil
}

// ArchiveCodingProject archives a Project workspace in *things.World.
func (r *Runtime) ArchiveCodingProject(id string) error {
	if r == nil {
		return errors.New("runtime not initialized")
	}
	w := r.ThingsWorld()
	if w == nil {
		return errors.New("things world not initialized")
	}
	proj, err := r.GetCodingProject(id)
	if err != nil {
		return err
	}
	owner := things.PersonCaller(w.MachineOwner())
	_, err = w.ArchiveWorkspace(owner, proj.Parent, proj.ID, true)
	return err
}
