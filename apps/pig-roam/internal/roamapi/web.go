package roamapi

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// Web API v1 tokens, registries, and component override composition
// (apps/p4/src/api/v1/web.ts & apps/p4/src/web/components.ts).

// Web registries declared by upstream apps/p4/src/api/v1/web.ts.
var (
	PageRootRegistry       = mustRegistry[any, any]("pi.page-root", 1)
	PageConnectionRegistry = mustRegistry[string, string]("pi.page-connection", 1)
	ComponentsRegistry     = mustRegistry[[]ComponentEntry, map[string]registries.TableItem[ComponentEntry]]("pi.components", 1)
)

// ComponentToken identifies a component slot offered across web plugins.
type ComponentToken struct {
	Name string `json:"name"`
}

// SidePartToken identifies a transcript side-part entry declared in a plugin's web contract.
type SidePartToken struct {
	Part string `json:"part"`
}

// WebPlugin extends Plugin with web component and side-part token builders.
type WebPlugin struct {
	*Plugin
}

// NewWebPlugin creates a WebPlugin for name, validating the plugin name.
func NewWebPlugin(name string) (*WebPlugin, error) {
	p, err := NewPlugin(name)
	if err != nil {
		return nil, err
	}
	return &WebPlugin{Plugin: p}, nil
}

// MustWebPlugin is like NewWebPlugin but panics on an invalid name.
func MustWebPlugin(name string) *WebPlugin {
	p, err := NewWebPlugin(name)
	if err != nil {
		panic(err)
	}
	return p
}

// Component declares a ComponentToken named <plugin>.<short>.
func (w *WebPlugin) Component(short string) (ComponentToken, error) {
	id, err := w.ID(short)
	if err != nil {
		return ComponentToken{}, err
	}
	return ComponentToken{Name: id}, nil
}

// SidePart declares a SidePartToken named <plugin>.<short>.
func (w *WebPlugin) SidePart(short string) (SidePartToken, error) {
	id, err := w.ID(short)
	if err != nil {
		return SidePartToken{}, err
	}
	return SidePartToken{Part: id}, nil
}

// ComponentEntry is one component registration offered to ComponentsRegistry.
type ComponentEntry struct {
	Token     ComponentToken
	Component any
	Replaces  bool
}

// ComponentOf constructs a ComponentEntry for token and component.
func ComponentOf(token ComponentToken, component any, replaces ...bool) ComponentEntry {
	rep := len(replaces) > 0 && replaces[0]
	return ComponentEntry{
		Token:     token,
		Component: component,
		Replaces:  rep,
	}
}

// ComposedComponents implements the Components registry composition rule
// (apps/p4/src/api/v1/web.ts:436-442 & apps/p4/src/web/components.ts):
// per token, the first implementation contributed with Replaces=true in plugin
// order wins (else the first plain one); a second of either kind is reported
// via onConflict.
func ComposedComponents(
	table registries.RegistryTable[[]ComponentEntry],
	onConflict func(registries.RegistryConflict),
) map[string]registries.TableItem[ComponentEntry] {
	plain := make(map[string]registries.TableItem[ComponentEntry])
	overrides := make(map[string]registries.TableItem[ComponentEntry])
	for _, row := range table {
		for _, entry := range row.Value {
			name := entry.Token.Name
			item := registries.TableItem[ComponentEntry]{
				Value:  entry,
				Plugin: row.Plugin,
			}
			if entry.Replaces {
				if first, exists := overrides[name]; exists {
					if onConflict != nil {
						onConflict(registries.RegistryConflict{
							Message: fmt.Sprintf("%q is contributed twice", name),
							Plugins: []string{first.Plugin, row.Plugin},
						})
					}
					continue
				}
				overrides[name] = item
				continue
			}
			if first, exists := plain[name]; exists {
				if onConflict != nil {
					onConflict(registries.RegistryConflict{
						Message: fmt.Sprintf("%q is contributed twice", name),
						Plugins: []string{first.Plugin, row.Plugin},
					})
				}
				continue
			}
			plain[name] = item
		}
	}
	out := make(map[string]registries.TableItem[ComponentEntry], len(plain)+len(overrides))
	for k, v := range plain {
		out[k] = v
	}
	for k, v := range overrides {
		out[k] = v
	}
	return out
}

// LookupComponent resolves token from composed components, returning (nil, false)
// when no plugin offers it.
func LookupComponent(
	composed map[string]registries.TableItem[ComponentEntry],
	token ComponentToken,
) (any, bool) {
	if composed == nil || token.Name == "" {
		return nil, false
	}
	item, ok := composed[token.Name]
	if !ok {
		return nil, false
	}
	return item.Value.Component, true
}
