package toolcatalog

import (
	"encoding/json"
	"strings"
)

// DiscoveryTool is a tool in a DiscoveryCatalog: its declaration and the name of its namespace.
//
// Ports packages/codemode/src/discovery.ts (DiscoveryTool).
type DiscoveryTool struct {
	Name         string
	Description  string
	InputSchema  json.RawMessage
	OutputSchema json.RawMessage
	Namespace    string
}

// DiscoveryNamespace is a namespace in a DiscoveryCatalog. Aliases are other names scripts may look it up by.
//
// Ports packages/codemode/src/discovery.ts (DiscoveryNamespace).
type DiscoveryNamespace struct {
	Name         string
	Description  string
	Instructions string
	Aliases      []string
	Pending      bool
}

// DiscoveryCatalog is what the discovery globals answer from: the tools a script can call and the namespaces they
// belong to.
//
// Ports packages/codemode/src/discovery.ts (DiscoveryCatalog).
type DiscoveryCatalog struct {
	Tools      []DiscoveryTool
	Namespaces []DiscoveryNamespace
}

// SearchCatalog returns the `limit` best matches for `query` among the catalog's tools, best first (BM25 over names,
// descriptions, parameters and namespace text), among the tools of `within` when non-nil.
//
// Ports packages/codemode/src/discovery.ts (searchCatalog).
func SearchCatalog(catalog DiscoveryCatalog, query string, limit int, within []DiscoveryNamespace) []DiscoveryTool {
	return SearchCatalogWith(catalog, query, limit, within, ToolSearchText)
}

// SearchCatalogWith ranks catalog tools using a caller-supplied schema text extractor.
func SearchCatalogWith(catalog DiscoveryCatalog, query string, limit int, within []DiscoveryNamespace, textFn func(string, json.RawMessage) string) []DiscoveryTool {
	namespaces := make(map[string]DiscoveryNamespace, len(catalog.Namespaces))
	for _, ns := range catalog.Namespaces {
		namespaces[ns.Name] = ns
	}
	var pool []DiscoveryTool
	if within == nil {
		pool = catalog.Tools
	} else {
		for _, tool := range catalog.Tools {
			for _, ns := range within {
				if ns.Name == tool.Namespace {
					pool = append(pool, tool)
					break
				}
			}
		}
	}
	if textFn == nil {
		textFn = ToolSearchText
	}
	documents := make([]SearchDocument, len(pool))
	for i, tool := range pool {
		doc := SearchDocument{
			Name: tool.Name,
			Text: textFn(tool.Description, tool.InputSchema),
		}
		if within == nil && tool.Namespace != "" {
			if ns, ok := namespaces[tool.Namespace]; ok {
				doc.NamespaceText = strings.Join([]string{ns.Name, ns.Description, ns.Instructions}, " ")
			}
		}
		documents[i] = doc
	}
	ranked := RankDocuments(query, documents, limit)
	out := make([]DiscoveryTool, 0, len(ranked))
	for _, name := range ranked {
		for _, tool := range pool {
			if tool.Name == name {
				out = append(out, tool)
				break
			}
		}
	}
	return out
}
