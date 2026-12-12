// Ports packages/durable/src/harness/namespaces.ts.

package harness

import (
	"slices"

	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/internal/jsstring/localecompare"
)

// DeclaredNamespaces returns the namespaces the extensions declare, theirs (Namespace, Namespaces) and their tools'
// own, by name (the first declaration of a name wins), sorted by name.
func DeclaredNamespaces(extensions []*durable.Extension) []*durable.ToolNamespace {
	byName := map[string]bool{}
	var declared []*durable.ToolNamespace
	declare := func(namespace *durable.ToolNamespace) {
		if namespace != nil && !byName[namespace.Name] {
			byName[namespace.Name] = true
			declared = append(declared, namespace)
		}
	}
	for _, extension := range extensions {
		declare(extension.Namespace)
		for _, namespace := range extension.Namespaces {
			declare(namespace)
		}
		for _, tool := range extension.Tools {
			declare(tool.Namespace)
		}
	}
	slices.SortStableFunc(declared, func(a, b *durable.ToolNamespace) int { return localecompare.Compare(a.Name, b.Name) })
	return declared
}

// PendingNamespaces returns the names of the declared namespaces that are pending (ToolNamespace.Pending: their tools
// may still arrive).
func PendingNamespaces(extensions []*durable.Extension) []string {
	declared := DeclaredNamespaces(extensions)
	pending := []string{}
	for _, namespace := range declared {
		if namespace.Pending {
			pending = append(pending, namespace.Name)
		}
	}
	return pending
}
