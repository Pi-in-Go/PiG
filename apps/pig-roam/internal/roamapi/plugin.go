package roamapi

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
	"github.com/Pi-in-Go/PiG/durable"
)

// Plugin name and declaration builders (apps/p4/src/api/v1/shared/plugin.ts).

var kebabRegex = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

// IsKebab reports whether part follows the kebab-case grammar: lowercase letters
// and digits in words joined by single '-', starting with a lowercase letter.
func IsKebab(part string) bool {
	return kebabRegex.MatchString(part)
}

// CheckPluginName validates a plugin name: dot-separated kebab-case segments,
// refusing "pi" (the base's) and any name whose first segment is "mcp".
func CheckPluginName(name string) error {
	if name == "" {
		return fmt.Errorf(`plugin %q: expected dot-separated kebab-case names starting with a letter (acme.polls, my-app)`, name)
	}
	parts := strings.Split(name, ".")
	for _, part := range parts {
		if !IsKebab(part) {
			return fmt.Errorf(`plugin %q: expected dot-separated kebab-case names starting with a letter (acme.polls, my-app)`, name)
		}
	}
	if name == "pi" {
		return fmt.Errorf(`plugin %q: pi's names are the base's`, name)
	}
	if parts[0] == "mcp" {
		return fmt.Errorf(`plugin %q: mcp__ names are MCP servers' tools`, name)
	}
	return nil
}

// CheckShortName validates a short name for plugin name: kebab-case starting with a letter.
func CheckShortName(pluginName, short string) error {
	if !IsKebab(short) {
		return fmt.Errorf(`plugin %q: %q is no short name (kebab case: words of [a-z0-9] joined by -, starting with a letter)`, pluginName, short)
	}
	return nil
}

// Preference declares a personal preference's schema, default, and optional migration.
type Preference struct {
	Name    string             `json:"name"`
	Version int                `json:"version"`
	Schema  contracts.Schema   `json:"-"`
	Default any                `json:"default"`
	Migrate func(any, int) any `json:"-"`
}

// ThingValue declares a versioned per-thing value document and owner contract.
type ThingValue struct {
	Name     string
	Kind     *things.ThingKind
	Version  int
	Schema   contracts.Schema
	Initial  func() *delta.JsonObject
	Owner    *contracts.Contract
	Document *documents.DocumentDefinition
}

// ThingValueOptions configures Plugin.ThingValue.
type ThingValueOptions struct {
	Version int
	Schema  contracts.Schema
	Initial func() *delta.JsonObject
}

// PluginRole describes a plugin-declared role on a role row (apps/p4/src/api/v1/shared/plugin.ts:189).
type PluginRole struct {
	Name  string                `json:"name"`
	Label contracts.MessageData `json:"label"`
}

// Plugin is the maker of every name declared by a plugin (<plugin>.<short>).
type Plugin struct {
	Name PluginName
}

// NewPlugin creates a Plugin for name, rejecting invalid plugin names, "pi", and "mcp.*".
func NewPlugin(name string) (*Plugin, error) {
	if err := CheckPluginName(name); err != nil {
		return nil, err
	}
	return &Plugin{Name: PluginName(name)}, nil
}

// MustPlugin is like NewPlugin but panics on an invalid name.
func MustPlugin(name string) *Plugin {
	p, err := NewPlugin(name)
	if err != nil {
		panic(err)
	}
	return p
}

// ID returns "<plugin>.<short>" after validating short.
func (p *Plugin) ID(short string) (string, error) {
	if err := CheckShortName(string(p.Name), short); err != nil {
		return "", err
	}
	return string(p.Name) + "." + short, nil
}

// MustID returns "<plugin>.<short>" and panics if short is invalid.
func (p *Plugin) MustID(short string) string {
	id, err := p.ID(short)
	if err != nil {
		panic(err)
	}
	return id
}

// Thing declares a ThingKind named <plugin>.<short>.
func (p *Plugin) Thing(short string, decl things.ThingDeclaration) (*things.ThingKind, error) {
	id, err := p.ID(short)
	if err != nil {
		return nil, err
	}
	return things.DefineThing(id, decl)
}

// ThingValue declares a per-thing stored value under <plugin>.<short> for one of p's own kinds.
func (p *Plugin) ThingValue(kind *things.ThingKind, short string, opts ThingValueOptions) (*ThingValue, error) {
	id, err := p.ID(short)
	if err != nil {
		return nil, err
	}
	if kind == nil {
		return nil, fmt.Errorf("plugin %q: thing value %q requires a kind", p.Name, short)
	}
	if things.PluginOfName(kind.Name) != string(p.Name) {
		return nil, fmt.Errorf("plugin %q: thing value %q is of kind %s, another plugin's", p.Name, short, kind.Name)
	}
	owner, err := contracts.Local(id, contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{contracts.Prop("thing", ThingIDSchema)},
		Members: []contracts.LocalEntry{},
	})
	if err != nil {
		return nil, err
	}
	doc, err := documents.DefineDocument(id, documents.DocumentOptions{
		Version: opts.Version,
		Schema:  opts.Schema,
		Initial: opts.Initial,
	})
	if err != nil {
		return nil, err
	}
	return &ThingValue{
		Name:     id,
		Kind:     kind,
		Version:  opts.Version,
		Schema:   opts.Schema,
		Initial:  opts.Initial,
		Owner:    owner,
		Document: doc,
	}, nil
}

// Workspace declares a WorkspaceKindInfo named <plugin>.<short>.
func (p *Plugin) Workspace(short string, info things.WorkspaceKindInfo) (*things.WorkspaceKindInfo, error) {
	id, err := p.ID(short)
	if err != nil {
		return nil, err
	}
	return things.DefineWorkspace(id, info)
}

// Interface declares a ThingInterface named <plugin>.<short>.
func (p *Plugin) Interface(short string, decl things.InterfaceDeclaration) (*things.ThingInterface, error) {
	id, err := p.ID(short)
	if err != nil {
		return nil, err
	}
	return things.DefineInterface(id, decl)
}

// Local declares a Chord local contract named <plugin>.<short>.
func (p *Plugin) Local(short string, decl contracts.LocalDeclaration) (*contracts.Contract, error) {
	id, err := p.ID(short)
	if err != nil {
		return nil, err
	}
	if decl.Params == nil {
		decl.Params = contracts.Params{}
	}
	if decl.Members == nil {
		decl.Members = []contracts.LocalEntry{}
	}
	return contracts.Local(id, decl)
}

// Remote declares a Chord remote contract named <plugin>.<short>.
func (p *Plugin) Remote(short string, decl contracts.RemoteDeclaration) (*contracts.Contract, error) {
	id, err := p.ID(short)
	if err != nil {
		return nil, err
	}
	if decl.Params == nil {
		decl.Params = contracts.Params{}
	}
	return contracts.Remote(id, decl)
}

// Table declares a Chord store table named <plugin>.<short>.
func (p *Plugin) Table(short string, opts store.TableOptions) (*store.TableDefinition, error) {
	id, err := p.ID(short)
	if err != nil {
		return nil, err
	}
	return store.DefineTable(id, opts)
}

// Job declares a Chord job named <plugin>.<short>.
func (p *Plugin) Job(short string, opts host.JobOptions) (*host.JobDefinition, error) {
	id, err := p.ID(short)
	if err != nil {
		return nil, err
	}
	return host.DefineJob(id, opts)
}

// Document declares a Chord document named <plugin>.<short>.
func (p *Plugin) Document(short string, opts documents.DocumentOptions) (*documents.DocumentDefinition, error) {
	id, err := p.ID(short)
	if err != nil {
		return nil, err
	}
	return documents.DefineDocument(id, opts)
}

// Registry declares a Chord registry named <plugin>.<short>.
func (p *Plugin) Registry(short string, opts registries.DefineRegistryOptions) (registries.Registry[any, any], error) {
	id, err := p.ID(short)
	if err != nil {
		return registries.Registry[any, any]{}, err
	}
	return registries.DefineRegistry[any, any](id, opts)
}

// Columns declares a Chord column set named <plugin>.<short>.
func (p *Plugin) Columns(short string, opts store.ColumnSetOptions) (*store.ColumnSet, error) {
	id, err := p.ID(short)
	if err != nil {
		return nil, err
	}
	return store.DefineColumns(id, opts)
}

// HostKind declares a Chord host kind named <plugin>.<short>.
func (p *Plugin) HostKind(short string, params ...contracts.Property) (*contracts.HostKind, error) {
	id, err := p.ID(short)
	if err != nil {
		return nil, err
	}
	return contracts.NewHostKind(id, params...)
}

// Messages declares a message catalog for the plugin (or <plugin>.<short> when short is non-empty).
func (p *Plugin) Messages(short string, catalogs ...surfaces.LocaleCatalog) (*surfaces.Messages, error) {
	ns := string(p.Name)
	if short != "" {
		id, err := p.ID(short)
		if err != nil {
			return nil, err
		}
		ns = id
	}
	return surfaces.DefineMessages(ns, catalogs...)
}

// Mark declares a per-person mark named <plugin>.<short>, validating the 256-char bound.
func (p *Plugin) Mark(short string, fallback any, rises bool, validate func(any) error) (*things.MarkSpec, error) {
	id, err := p.ID(short)
	if err != nil {
		return nil, err
	}
	if !IsValidViewID(id) {
		return nil, fmt.Errorf(`plugin %q: %q is longer than a mark's name may be`, p.Name, id)
	}
	return &things.MarkSpec{
		Name:     id,
		Fallback: fallback,
		Rises:    rises,
		Validate: validate,
	}, nil
}

// Preference declares a personal preference named <plugin>.<short>, checking the 256-char bound.
func (p *Plugin) Preference(short string, decl Preference) (Preference, error) {
	id, err := p.ID(short)
	if err != nil {
		return Preference{}, err
	}
	if !IsValidViewID(id) {
		return Preference{}, fmt.Errorf(`plugin %q: %q is longer than a preference name may be`, p.Name, id)
	}
	decl.Name = id
	return decl, nil
}

// Selection declares a SelectionSpec named <plugin>.<short>.
func (p *Plugin) Selection(short string, spec things.SelectionSpec) (*things.SelectionSpec, error) {
	id, err := p.ID(short)
	if err != nil {
		return nil, err
	}
	spec.Name = id
	return &spec, nil
}

// View returns a ViewID named <plugin>.<short>, validating the 256-char ViewIDPattern bound.
func (p *Plugin) View(short string) (ViewID, error) {
	id, err := p.ID(short)
	if err != nil {
		return "", err
	}
	if !IsValidViewID(id) {
		return "", fmt.Errorf(`plugin %q: %q is longer than a view id may be`, p.Name, id)
	}
	return ViewID(id), nil
}

// App returns an app ViewID named <plugin>.<short>, validating the 256-char ViewIDPattern bound.
func (p *Plugin) App(short string) (ViewID, error) {
	return p.View(short)
}

// KindName returns a KindName named <plugin>.<short>.
func (p *Plugin) KindName(short string) (KindName, error) {
	id, err := p.ID(short)
	if err != nil {
		return "", err
	}
	return KindName(id), nil
}

// Role returns a PluginRole named <plugin>.<short> with label.
func (p *Plugin) Role(short string, label contracts.MessageData) (PluginRole, error) {
	id, err := p.ID(short)
	if err != nil {
		return PluginRole{}, err
	}
	return PluginRole{Name: id, Label: label}, nil
}

// Route returns the plugin's HTTP route path: /x/<plugin>/<path>.
func (p *Plugin) Route(path string) string {
	return "/x/" + string(p.Name) + "/" + path
}

// Entry returns a Durable entry definition named <plugin>.<short>.
func (p *Plugin) Entry(short string) (durable.Entry[any], error) {
	id, err := p.ID(short)
	if err != nil {
		return durable.Entry[any]{}, err
	}
	return durable.DefineEntry[any](id), nil
}
