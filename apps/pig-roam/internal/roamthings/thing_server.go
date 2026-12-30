package roamthings

import (
	"context"
	"fmt"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// Server-side registration of thing kinds (`thingServer`) and workspace kinds (`workspaceServer`).
// Upstream: apps/p4/src/things/thing-server.ts.

// ThingImplementArgs are passed to a thing kind's Implement factory for one thing and caller.
type ThingImplementArgs struct {
	Thing     string
	Workspace string
	Caller    things.Caller
	Granted   map[string]bool
}

// ThingHooks holds the server lifecycle hooks of a thing kind.
type ThingHooks struct {
	Making        func(ctx context.Context, thing, workspace string, input any) error
	Made          func(ctx context.Context, thing, workspace string, input any, by Source) error
	Deleted       DeletedHook
	WorkspaceGone func(ctx context.Context, workspace string) error
}

// WorkspaceHooks holds the server lifecycle hooks of a workspace kind.
type WorkspaceHooks struct {
	Making        func(ctx context.Context, workspace, parent string, input any) (*WorkspaceMakingResult, error)
	Made          func(ctx context.Context, workspace, parent string, by Source) error
	Deleted       DeletedHook
	WorkspaceGone func(ctx context.Context, workspace string) error
}

// WorkspaceMakingResult is what a workspace kind's making hook may return.
type WorkspaceMakingResult struct {
	Private  bool
	Requires []Requirement
}

// RegisteredKindHooks is the combined hook record contributed to KindHooks.
type RegisteredKindHooks struct {
	Kind            string
	MakingThing     func(ctx context.Context, thing, workspace string, input any) error
	MakingWorkspace func(ctx context.Context, workspace, parent string, input any) (*WorkspaceMakingResult, error)
	MadeThing       func(ctx context.Context, thing, workspace string, input any, by Source) error
	MadeWorkspace   func(ctx context.Context, workspace, parent string, by Source) error
	Deleted         DeletedHook
	WorkspaceGone   func(ctx context.Context, workspace string) error
}

// ThingImplementation configures serving one thing kind via ThingServerRegistry.ServeThing.
type ThingImplementation struct {
	Plugin    string
	Kind      *things.ThingKind
	Accepts   things.OwnAccepts
	Values    []*ThingValueOwner
	Hooks     ThingHooks
	Implement func(args ThingImplementArgs) (map[string]any, error)
}

// WorkspaceServerConfig configures serving one workspace kind via ThingServerRegistry.ServeWorkspace.
type WorkspaceServerConfig struct {
	Plugin string
	Kind   *things.WorkspaceKindInfo
	Hooks  WorkspaceHooks
}

// ThingServerRegistry hosts registered thing kinds, workspace kinds, hooks, value owners,
// and factory handlers, enforcing unique `<name>.kind` ownership and value-to-kind matching.
type ThingServerRegistry struct {
	mu             sync.RWMutex
	claimedNames   map[string]string // "<name>.kind" -> plugin
	thingKinds     map[string]things.TableItem[*RegisteredKindEntry]
	workspaceKinds map[string]things.TableItem[*things.WorkspaceKindInfo]
	hooks          map[string]RegisteredKindHooks
	implementers   map[string]func(args ThingImplementArgs) (map[string]any, error)
	valueWriters   *ThingValueWriterRegistry
}

// NewThingServerRegistry creates an empty ThingServerRegistry.
func NewThingServerRegistry(writers *ThingValueWriterRegistry) *ThingServerRegistry {
	if writers == nil {
		writers = NewThingValueWriterRegistry()
	}
	return &ThingServerRegistry{
		claimedNames:   make(map[string]string),
		thingKinds:     make(map[string]things.TableItem[*RegisteredKindEntry]),
		workspaceKinds: make(map[string]things.TableItem[*things.WorkspaceKindInfo]),
		hooks:          make(map[string]RegisteredKindHooks),
		implementers:   make(map[string]func(args ThingImplementArgs) (map[string]any, error)),
		valueWriters:   writers,
	}
}

// ServeThing validates accepts mappings and value ownership, serves value owners, registers
// the kind's data and hooks, and installs its object factory (which injects `name`).
func (r *ThingServerRegistry) ServeThing(cfg ThingImplementation) error {
	if cfg.Kind == nil {
		return fmt.Errorf("thingServer: nil kind")
	}
	kindName := cfg.Kind.Name
	kindObjectName := kindName + ".kind"

	// Validate accepts mappings (same check as upstream kindAccepts at load time).
	served, err := things.ComposeKindAccepts(&cfg.Kind.Info, cfg.Accepts)
	if err != nil {
		return err
	}
	// Validate all values belong to this kind.
	for _, owner := range cfg.Values {
		if owner.Kind != kindName {
			return fmt.Errorf("%s: thing value %s is of kind %s", kindName, owner.Name, owner.Kind)
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if prev, dup := r.claimedNames[kindObjectName]; dup {
		return fmt.Errorf("%s: already served by %s", kindObjectName, prev)
	}
	r.claimedNames[kindObjectName] = cfg.Plugin

	for _, owner := range cfg.Values {
		r.valueWriters.Serve(owner)
	}

	bindable := things.ServedOf(served.Bindable)
	servedBindables := make([]Bindable, len(bindable))
	for i, b := range bindable {
		var impl *things.InterfaceIdentity
		if b.Implements != nil {
			cp := *b.Implements
			impl = &cp
		}
		servedBindables[i] = Bindable{
			Version:     b.Version,
			Fingerprint: b.Fingerprint,
			Implements:  impl,
			Contract:    b.Contract,
		}
	}
	var face *things.InterfaceIdentity
	if cfg.Kind.Info.Interface != nil {
		cp := cfg.Kind.Info.Interface.Identity
		face = &cp
	}
	r.thingKinds[kindName] = things.TableItem[*RegisteredKindEntry]{
		Plugin: cfg.Plugin,
		Value: &RegisteredKindEntry{
			Name:      kindName,
			Interface: face,
			Served:    servedBindables,
		},
	}

	deleted := cfg.Hooks.Deleted
	if len(cfg.Values) > 0 {
		deleted = DeletedWithValues(deleted, cfg.Values)
	}
	r.hooks[kindName] = RegisteredKindHooks{
		Kind:          kindName,
		MakingThing:   cfg.Hooks.Making,
		MadeThing:     cfg.Hooks.Made,
		Deleted:       deleted,
		WorkspaceGone: cfg.Hooks.WorkspaceGone,
	}
	if cfg.Implement != nil {
		r.implementers[kindName] = cfg.Implement
	}
	return nil
}

// ServeWorkspace registers a workspace kind and its hooks under `<kind>.kind`.
func (r *ThingServerRegistry) ServeWorkspace(cfg WorkspaceServerConfig) error {
	if cfg.Kind == nil {
		return fmt.Errorf("workspaceServer: nil kind")
	}
	kindName := cfg.Kind.Name
	kindObjectName := kindName + ".kind"
	r.mu.Lock()
	defer r.mu.Unlock()
	if prev, dup := r.claimedNames[kindObjectName]; dup {
		return fmt.Errorf("%s: already served by %s", kindObjectName, prev)
	}
	r.claimedNames[kindObjectName] = cfg.Plugin
	r.workspaceKinds[kindName] = things.TableItem[*things.WorkspaceKindInfo]{
		Plugin: cfg.Plugin,
		Value:  cfg.Kind,
	}
	r.hooks[kindName] = RegisteredKindHooks{
		Kind:            kindName,
		MakingWorkspace: cfg.Hooks.Making,
		MadeWorkspace:   cfg.Hooks.Made,
		Deleted:         cfg.Hooks.Deleted,
		WorkspaceGone:   cfg.Hooks.WorkspaceGone,
	}
	return nil
}

// Instantiate invokes a served thing kind's factory and injects the admitted `name` field.
func (r *ThingServerRegistry) Instantiate(kindName, name string, args ThingImplementArgs) (map[string]any, error) {
	r.mu.RLock()
	fn := r.implementers[kindName]
	r.mu.RUnlock()
	if fn == nil {
		return nil, fmt.Errorf("things: kind %s not served", kindName)
	}
	members, err := fn(args)
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(members)+1)
	for k, v := range members {
		out[k] = v
	}
	out["name"] = name
	return out, nil
}

// ThingKinds returns a snapshot of registered thing kinds.
func (r *ThingServerRegistry) ThingKinds() map[string]things.TableItem[*RegisteredKindEntry] {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]things.TableItem[*RegisteredKindEntry], len(r.thingKinds))
	for k, v := range r.thingKinds {
		out[k] = v
	}
	return out
}

// HooksOf returns the registered hooks for kindName.
func (r *ThingServerRegistry) HooksOf(kindName string) (RegisteredKindHooks, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	h, ok := r.hooks[kindName]
	return h, ok
}
