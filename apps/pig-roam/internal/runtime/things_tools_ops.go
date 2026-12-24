package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/backup"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness/environments"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/notes"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

const (
	thingsDBFileName    = "things.db"
	legacyThingsFile    = "things.json"
	toolsPolicyFileName = "tools_policy.json"
	markPinned          = "pinned"
)

// WorkspaceThing represents a workspace surface or bookmark exposed by /api/things,
// backed by *things.World (<dataDir>/things.db).
type WorkspaceThing struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Route       string `json:"route"`
	Description string `json:"description"`
	Pinned      bool   `json:"pinned"`
}

// ToolsPolicy configures which agent tool groups are enabled in tools_policy.json.
type ToolsPolicy struct {
	Read  bool `json:"read"`
	Write bool `json:"write"`
	Edit  bool `json:"edit"`
	Bash  bool `json:"bash"`
	MCP   bool `json:"mcp"`
}

type legacyThingsFilePayload struct {
	Things []WorkspaceThing `json:"things"`
}

type toolsPolicyFilePayload struct {
	Ticks ToolsPolicy `json:"ticks"`
}

func defaultWorkspaceThings() []WorkspaceThing {
	return []WorkspaceThing{
		{
			ID:          "home",
			Name:        "Home",
			Kind:        "home.app",
			Route:       "home",
			Description: "Default workspace landing surface and quick-start prompts",
			Pinned:      true,
		},
		{
			ID:          "coding",
			Name:        "Coding",
			Kind:        "coding.workspace",
			Route:       "coding",
			Description: "Workspace files, git diff, and interactive coding session",
			Pinned:      true,
		},
		{
			ID:          "sessions",
			Name:        "Sessions",
			Kind:        "sessions.index",
			Route:       "coding",
			Description: "Unified multi-harness conversation history and active runs",
			Pinned:      false,
		},
		{
			ID:          "notes",
			Name:        "Notes",
			Kind:        "notes.notes",
			Route:       "notes",
			Description: "Persistent workspace scratchpad and shared notebooks",
			Pinned:      false,
		},
		{
			ID:          "plugins",
			Name:        "Plugins",
			Kind:        "plugins.catalog",
			Route:       "plugins",
			Description: "Live-reloaded Chord server and browser facets",
			Pinned:      false,
		},
	}
}

// isAppSurfaceKind says whether kind is that of a default workspace surface: an app's page, not one of Global's things.
func isAppSurfaceKind(kind string) bool {
	return slices.ContainsFunc(defaultWorkspaceThings(), func(t WorkspaceThing) bool { return t.Kind == kind })
}

func defaultToolsPolicy() ToolsPolicy {
	return ToolsPolicy{
		Read:  true,
		Write: true,
		Edit:  true,
		Bash:  true,
		MCP:   true,
	}
}

func registerGenericThingKind(w *things.World, kindName string) {
	if w == nil || kindName == "" {
		return
	}
	if _, exists := w.KindsView().Kinds[kindName]; exists {
		return
	}
	lbl := things.Message(things.MsgTickPresent)
	editLbl := things.Message(things.MsgTickRename)
	k, err := things.DefineThing(kindName, things.ThingDeclaration{
		Version: 1,
		Ticks: map[string]things.TickDeclaration{
			"use":  {Label: &lbl, For: things.TickForAll},
			"edit": {Label: &editLbl, For: things.TickForAll, Gives: []string{"use"}},
		},
		DefaultTicks: things.DefaultTicks{
			Everyone: []string{"use"},
			Agents:   []string{"use"},
		},
		Makers:     things.MakersAnyone,
		Workspaces: things.WorkspacesMany,
		Stacking:   things.StackingAll,
	})
	if err == nil {
		w.RegisterKind(k)
	}
}

// initThingsWorld opens <dataDir>/things.db, registers default marks & kinds,
// imports an existing <dataDir>/things.json once (leaving it untouched), or seeds
// the default surface things on first start.
func (r *Runtime) initThingsWorld() error {
	dbPath := filepath.Join(r.dataDir, thingsDBFileName)
	w, err := things.OpenWorld(dbPath, things.StoreConfig{MachineUser: machineUser()})
	if err != nil {
		return fmt.Errorf("open things world: %w", err)
	}
	w.RegisterMark(&things.MarkSpec{
		Name:     markPinned,
		Fallback: false,
	})
	w.RegisterMark(&things.MarkSpec{
		Name:     "readAt",
		Fallback: int64(0),
	})
	for _, d := range defaultWorkspaceThings() {
		registerGenericThingKind(w, d.Kind)
	}
	if err := registerGlobalThings(w); err != nil {
		return err
	}
	_ = environments.RegisterServer(w)
	(&backup.Service{}).RegisterWithWorld(w)
	notes.NewService(nil, nil, w).RegisterWithWorld(w)

	r.thingsWorld = w
	r.thingsRunner = things.NewJobRunner(w, nil)

	// Import existing things.json once if the World currently has no things in Pi,
	// leaving things.json untouched on disk.
	owner := things.PersonCaller(w.MachineOwner())
	existing, err := w.ThingsList(owner, w.Pi(), things.NoKind, "")
	if err == nil && len(existing) == 0 {
		var seed []WorkspaceThing
		legacyPath := filepath.Join(r.dataDir, legacyThingsFile)
		if raw, readErr := os.ReadFile(legacyPath); readErr == nil {
			var payload legacyThingsFilePayload
			if json.Unmarshal(raw, &payload) == nil && len(payload.Things) > 0 {
				seed = payload.Things
			}
		}
		if len(seed) == 0 {
			seed = defaultWorkspaceThings()
		}
		for _, item := range seed {
			_, _ = r.importWorkspaceThingIntoWorld(w, item)
		}
	}

	// Ensure any kinds declaring `One` are seeded fixed in Pi.
	seeder := things.NewOneSeeding(w, nil)
	seeder.All()
	_ = r.thingsRunner.RunPending(context.Background())
	if err := r.registerCodingWorkspaceKinds(w); err != nil {
		return fmt.Errorf("register coding workspace kinds: %w", err)
	}
	return nil
}

func (r *Runtime) importWorkspaceThingIntoWorld(w *things.World, item WorkspaceThing) (WorkspaceThing, error) {
	kind := strings.TrimSpace(item.Kind)
	if kind == "" {
		kind = "custom.thing"
	}
	registerGenericThingKind(w, kind)
	name := strings.TrimSpace(item.Name)
	if name == "" {
		return WorkspaceThing{}, errors.New("thing name is required")
	}
	route := strings.TrimSpace(item.Route)
	if route == "" {
		route = "home"
	}
	desc := strings.TrimSpace(item.Description)

	owner := things.PersonCaller(w.MachineOwner())
	pi := w.Pi()
	id, err := w.MakeThing(owner, pi, kind, name, nil, things.Without{}, false)
	if err != nil {
		return WorkspaceThing{}, err
	}
	_ = w.SetView(owner, pi, id, route)
	if desc != "" {
		_ = w.SetFacts(id, 0, things.AttentionNone, map[string]any{"description": desc}, 1)
	}
	if item.Pinned {
		_ = w.SetMark(owner, pi, id, markPinned, true)
	}
	if r.thingsRunner != nil {
		_ = r.thingsRunner.RunPending(context.Background())
	}
	return WorkspaceThing{
		ID:          id,
		Name:        name,
		Kind:        kind,
		Route:       route,
		Description: desc,
		Pinned:      item.Pinned,
	}, nil
}

// ThingsWorld returns the live *things.World backing this runtime.
func (r *Runtime) ThingsWorld() *things.World {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.thingsWorld
}

// ThingsJobRunner returns the *things.JobRunner for this runtime's World.
func (r *Runtime) ThingsJobRunner() *things.JobRunner {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.thingsRunner
}

func (r *Runtime) toolsPolicyFilePath() (string, error) {
	if r == nil || strings.TrimSpace(r.dataDir) == "" {
		return "", errors.New("runtime data directory is unavailable")
	}
	return filepath.Join(r.dataDir, toolsPolicyFileName), nil
}

func (r *Runtime) workspaceThingFromRow(w *things.World, owner things.Caller, row things.ThingListRow) WorkspaceThing {
	desc := ""
	if m, ok := row.Summary.(map[string]any); ok {
		if s, ok := m["description"].(string); ok {
			desc = s
		}
	}
	pinned := false
	// Check owner's pinned mark via a quick DB read or World summary.
	if mRow, err := w.DB().Get(
		`SELECT "value" FROM "p4.things.marks" WHERE "person" = ? AND "row" = ? AND "mark" = ? AND "archivedAt" = 0`,
		owner.Person, row.Thing, markPinned,
	); err == nil && mRow != nil {
		if raw, ok := mRow["value"].(string); ok {
			var b bool
			if json.Unmarshal([]byte(raw), &b) == nil {
				pinned = b
			}
		}
	}
	route := row.View
	if route == "" {
		route = "home"
	}
	return WorkspaceThing{
		ID:          row.Thing,
		Name:        row.Name,
		Kind:        row.Kind,
		Route:       route,
		Description: desc,
		Pinned:      pinned,
	}
}

// ListThings returns all persisted workspace things in Pi from *things.World.
func (r *Runtime) ListThings() ([]WorkspaceThing, error) {
	if r == nil {
		return defaultWorkspaceThings(), nil
	}
	w := r.ThingsWorld()
	if w == nil {
		return nil, errors.New("things world not initialized")
	}
	owner := things.PersonCaller(w.MachineOwner())
	rows, err := w.ThingsList(owner, w.Pi(), things.NoKind, "")
	if err != nil {
		return nil, err
	}
	out := make([]WorkspaceThing, 0, len(rows))
	for _, row := range rows {
		out = append(out, r.workspaceThingFromRow(w, owner, row))
	}
	return out, nil
}

// CreateThing validates and creates a new thing in Pi inside *things.World.
func (r *Runtime) CreateThing(in WorkspaceThing) (WorkspaceThing, error) {
	if r == nil {
		return WorkspaceThing{}, errors.New("runtime not initialized")
	}
	w := r.ThingsWorld()
	if w == nil {
		return WorkspaceThing{}, errors.New("things world not initialized")
	}
	return r.importWorkspaceThingIntoWorld(w, in)
}

// ThingPatch describes partial updates for an existing workspace thing.
type ThingPatch struct {
	Name        *string `json:"name,omitempty"`
	Kind        *string `json:"kind,omitempty"`
	Route       *string `json:"route,omitempty"`
	Description *string `json:"description,omitempty"`
	Pinned      *bool   `json:"pinned,omitempty"`
}

// UpdateThing updates an existing thing in Pi inside *things.World.
func (r *Runtime) UpdateThing(id string, patch ThingPatch) (WorkspaceThing, error) {
	if r == nil {
		return WorkspaceThing{}, errors.New("runtime not initialized")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return WorkspaceThing{}, errors.New("thing id is required")
	}
	w := r.ThingsWorld()
	if w == nil {
		return WorkspaceThing{}, errors.New("things world not initialized")
	}
	owner := things.PersonCaller(w.MachineOwner())
	pi := w.Pi()

	// Verify existence in Pi.
	rows, err := w.ThingsList(owner, pi, things.NoKind, "")
	if err != nil {
		return WorkspaceThing{}, err
	}
	var current *things.ThingListRow
	for i := range rows {
		if rows[i].Thing == id {
			current = &rows[i]
			break
		}
	}
	if current == nil {
		return WorkspaceThing{}, fmt.Errorf("thing %q not found", id)
	}

	if patch.Name != nil {
		name := strings.TrimSpace(*patch.Name)
		if name == "" {
			return WorkspaceThing{}, errors.New("thing name cannot be empty")
		}
		if err := w.RenameThing(owner, pi, id, name); err != nil {
			return WorkspaceThing{}, err
		}
	}
	if patch.Route != nil {
		route := strings.TrimSpace(*patch.Route)
		if route != "" {
			if err := w.SetView(owner, pi, id, route); err != nil {
				return WorkspaceThing{}, err
			}
		}
	}
	if patch.Description != nil {
		desc := strings.TrimSpace(*patch.Description)
		if err := w.SetFacts(id, current.TouchedAt, current.Attention, map[string]any{"description": desc}, 1); err != nil {
			return WorkspaceThing{}, err
		}
	}
	if patch.Pinned != nil {
		if err := w.SetMark(owner, pi, id, markPinned, *patch.Pinned); err != nil {
			return WorkspaceThing{}, err
		}
	}

	// Re-read updated row.
	updatedRows, err := w.ThingsList(owner, pi, things.NoKind, "")
	if err != nil {
		return WorkspaceThing{}, err
	}
	for _, row := range updatedRows {
		if row.Thing == id {
			return r.workspaceThingFromRow(w, owner, row), nil
		}
	}
	return WorkspaceThing{}, fmt.Errorf("thing %q not found", id)
}

// DeleteThing unlinks/deletes a thing by ID from Pi inside *things.World.
func (r *Runtime) DeleteThing(id string) error {
	if r == nil {
		return errors.New("runtime not initialized")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("thing id is required")
	}
	w := r.ThingsWorld()
	if w == nil {
		return errors.New("things world not initialized")
	}
	owner := things.PersonCaller(w.MachineOwner())
	pi := w.Pi()
	if _, err := w.UnlinkThing(owner, pi, id, ""); err != nil {
		if strings.Contains(err.Error(), "not linked") {
			return fmt.Errorf("thing %q not found", id)
		}
		return err
	}
	if r.thingsRunner != nil {
		_ = r.thingsRunner.RunPending(context.Background())
	}
	return nil
}

// GetToolsPolicy returns the persisted agent tool-tick policy from <dataDir>/tools_policy.json,
// falling back to all-enabled defaults when the file does not exist yet.
func (r *Runtime) GetToolsPolicy() ToolsPolicy {
	if r == nil {
		return defaultToolsPolicy()
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	path, err := r.toolsPolicyFilePath()
	if err != nil {
		return defaultToolsPolicy()
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return defaultToolsPolicy()
	}
	var payload toolsPolicyFilePayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return defaultToolsPolicy()
	}
	return payload.Ticks
}

// UpdateToolsPolicy atomically persists the agent tool-tick policy to <dataDir>/tools_policy.json.
func (r *Runtime) UpdateToolsPolicy(policy ToolsPolicy) (ToolsPolicy, error) {
	path, err := r.toolsPolicyFilePath()
	if err != nil {
		return ToolsPolicy{}, err
	}
	raw, err := json.MarshalIndent(toolsPolicyFilePayload{Ticks: policy}, "", "  ")
	if err != nil {
		return ToolsPolicy{}, fmt.Errorf("encode tools policy: %w", err)
	}
	raw = append(raw, '\n')

	r.mu.Lock()
	defer r.mu.Unlock()
	if err := writeFileAtomic0600(path, raw); err != nil {
		return ToolsPolicy{}, fmt.Errorf("write tools policy: %w", err)
	}
	return policy, nil
}

var _ contracts.MessageData
