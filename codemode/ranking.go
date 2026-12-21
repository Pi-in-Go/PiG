// Ports packages/codemode/src/ranking.ts.

package codemode

import (
	"encoding/json"
	"strings"

	"github.com/Pi-in-Go/PiG/internal/jsstring"
	"github.com/Pi-in-Go/PiG/internal/toolcatalog"
)

// SearchDocument is a tool as the ranker sees it: its name, its text, and the text of its namespace.
//
// Ports packages/codemode/src/ranking.ts (SearchDocument).
type SearchDocument = toolcatalog.SearchDocument

// RankDocuments is Okapi BM25 (k1 1.2, b 0.75) over the text, with the name and the namespace as separate fields: the
// names of the best matches, best first; ties keep document order.
//
// Ports packages/codemode/src/ranking.ts (rankDocuments).
func RankDocuments(query string, documents []SearchDocument, limit int) []string {
	return toolcatalog.RankDocuments(query, documents, limit)
}

// ToolSearchText is the search text of a tool: its description and its parameters' names and descriptions, following
// local `$ref`s. The ranker reads the name from the document's Name.
//
// Ports packages/codemode/src/ranking.ts (toolSearchText).
func ToolSearchText(description string, inputSchema json.RawMessage) string {
	parts := []string{description}
	if decoded, ok := schemaOf(inputSchema); ok {
		seen := map[*object]bool{}
		if root, isObj := decoded.(*object); isObj {
			seen[root] = true
		}
		collectSchemaText(decoded, decoded, &parts, seen)
	}
	kept := parts[:0]
	for _, part := range parts {
		if jsstring.Trim(part) != "" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, " ")
}

// collectSchemaText collects schema descriptions and property names, recursively, following local `$ref`s into root.
// seen holds the subschemas already reached through a reference, so recursive and shared definitions are read once,
// and definitions no property references are not read.
func collectSchemaText(schema, root any, parts *[]string, seen map[*object]bool) {
	obj, ok := schema.(*object)
	if !ok || obj == nil {
		return
	}
	if ref, ok := obj.vals["$ref"].(string); ok {
		if target, ok := ResolveSchemaRef(ref, root); ok {
			if targetObj, isObj := target.(*object); isObj && !seen[targetObj] {
				seen[targetObj] = true
				collectSchemaText(targetObj, root, parts, seen)
			}
		}
	}
	if desc, ok := obj.vals["description"].(string); ok {
		*parts = append(*parts, desc)
	}
	if props, ok := obj.vals["properties"].(*object); ok && props != nil {
		for _, name := range props.keys {
			*parts = append(*parts, name)
			collectSchemaText(props.vals[name], root, parts, seen)
		}
	}
	if items, hasItems := obj.get("items"); hasItems {
		collectSchemaText(items, root, parts, seen)
	}
	for _, key := range []string{"anyOf", "oneOf", "allOf"} {
		if variants, ok := obj.vals[key].([]any); ok {
			for _, variant := range variants {
				collectSchemaText(variant, root, parts, seen)
			}
		}
	}
}
