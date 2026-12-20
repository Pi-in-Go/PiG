// Package toolcatalog ranks deferred tools and discovery catalogs without importing package codemode or wazero.
//
// Ports packages/codemode/src/ranking.ts.
package toolcatalog

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/Pi-in-Go/PiG/internal/jsmath"
	"github.com/Pi-in-Go/PiG/internal/jsstring"
	"github.com/Pi-in-Go/PiG/internal/schemaref"
	"github.com/Pi-in-Go/PiG/internal/searchtext"
)

// SearchDocument is a tool as the ranker sees it: its name, its text, and the text of its namespace.
//
// Ports packages/codemode/src/ranking.ts (SearchDocument).
type SearchDocument struct {
	Name string
	// Text is the description and the parameters' names and descriptions, not the name.
	Text string
	// NamespaceText is the name, description, and instructions of the tool's namespace.
	NamespaceText string
}

// normalizeSearchName is ranking.ts normalizeName: lowercase with every UTF-16 code unit that is not a script
// identifier character as `_`, so `dev-radius` matches `dev_radius`.
func normalizeSearchName(name string) string {
	var normalized strings.Builder
	for _, char := range jsstring.ToLower(jsstring.Trim(name)) {
		switch {
		case char >= 'a' && char <= 'z', char >= '0' && char <= '9', char == '_', char == '$':
			normalized.WriteRune(char)
		case char > 0xFFFF:
			normalized.WriteString("__")
		default:
			normalized.WriteByte('_')
		}
	}
	return normalized.String()
}

// isExactSearchNameQuery is ranking.ts isExactNameQuery: whether the whole query (already normalized) is the tool's
// name, by its full name or by a suffix after a `__` separator.
func isExactSearchNameQuery(query, name string) bool {
	normalized := normalizeSearchName(name)
	return normalized == query || strings.HasSuffix(normalized, "__"+query)
}

type indexedSearchDocument struct {
	name           string
	nameTerms      map[string]struct{}
	localNameTerms []string
	textCounts     map[string]int
	textLength     float64
	namespaceTerms map[string]struct{}
}

func indexSearchDocument(document SearchDocument) indexedSearchDocument {
	indexed := indexedSearchDocument{
		name:           document.Name,
		nameTerms:      map[string]struct{}{},
		textCounts:     map[string]int{},
		namespaceTerms: map[string]struct{}{},
	}
	for _, term := range searchtext.Tokenize(document.Text) {
		indexed.textCounts[term]++
		indexed.textLength++
	}
	for _, term := range searchtext.Tokenize(document.Name) {
		indexed.nameTerms[term] = struct{}{}
	}
	segments := strings.Split(document.Name, "__")
	for _, term := range searchtext.Tokenize(segments[len(segments)-1]) {
		if !slices.Contains(indexed.localNameTerms, term) {
			indexed.localNameTerms = append(indexed.localNameTerms, term)
		}
	}
	for _, term := range searchtext.Tokenize(document.NamespaceText) {
		indexed.namespaceTerms[term] = struct{}{}
	}
	return indexed
}

const (
	rankK1              = 1.2
	rankB               = 0.75
	rankNameWeight      = 3
	rankNamespaceWeight = 0.5
)

// RankDocuments is Okapi BM25 (k1 1.2, b 0.75) over the text, with the name and the namespace as separate fields: the
// names of the best matches, best first; ties keep document order.
//
// Ports packages/codemode/src/ranking.ts (rankDocuments).
func RankDocuments(query string, documents []SearchDocument, limit int) []string {
	var queryTerms []string
	for _, term := range searchtext.Tokenize(query) {
		if !slices.Contains(queryTerms, term) {
			queryTerms = append(queryTerms, term)
		}
	}
	if len(queryTerms) == 0 || len(documents) == 0 || limit <= 0 {
		return []string{}
	}
	indexed := make([]indexedSearchDocument, len(documents))
	var total float64
	for i, document := range documents {
		indexed[i] = indexSearchDocument(document)
		total += indexed[i].textLength
	}
	averageLength := total / float64(len(documents))
	if averageLength == 0 {
		averageLength = 1
	}
	idf := make(map[string]float64, len(queryTerms))
	var fullNameBonus float64
	for _, term := range queryTerms {
		frequency := 0
		for _, document := range indexed {
			_, inName := document.nameTerms[term]
			_, inText := document.textCounts[term]
			_, inNamespace := document.namespaceTerms[term]
			if inName || inText || inNamespace {
				frequency++
			}
		}
		idf[term] = jsmath.Log(1 + (float64(len(documents)-frequency)+0.5)/(float64(frequency)+0.5))
		fullNameBonus += idf[term]
	}
	exactQuery := normalizeSearchName(query)
	type match struct {
		name    string
		score   float64
		covered int
		exact   bool
	}
	var matches []match
	for _, document := range indexed {
		// float64() rounds the product, so the compiler cannot fuse it into the addition below as a multiply-add (arm64 FMADD); JavaScript rounds every operation.
		norm := float64(rankK1 * (1 - rankB + (rankB*document.textLength)/averageLength))
		var score float64
		covered := 0
		for _, term := range queryTerms {
			count := document.textCounts[term]
			var weight float64
			if _, ok := document.nameTerms[term]; ok {
				weight = rankNameWeight
			}
			if _, ok := document.namespaceTerms[term]; ok {
				weight += rankNamespaceWeight
			}
			weight += (float64(count) * (rankK1 + 1)) / (float64(count) + norm)
			if weight > 0 {
				covered++
			}
			score += float64(idf[term] * weight)
		}
		if score == 0 {
			continue
		}
		if len(document.localNameTerms) > 0 && !slices.ContainsFunc(document.localNameTerms, func(term string) bool { return !slices.Contains(queryTerms, term) }) {
			score += fullNameBonus
		}
		matches = append(matches, match{
			name:    document.name,
			score:   score,
			covered: covered,
			exact:   isExactSearchNameQuery(exactQuery, document.name),
		})
	}
	sort.SliceStable(matches, func(a, c int) bool {
		if matches[a].exact != matches[c].exact {
			return matches[a].exact
		}
		if matches[a].covered != matches[c].covered {
			return matches[a].covered > matches[c].covered
		}
		return matches[a].score > matches[c].score
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	names := make([]string, len(matches))
	for i, m := range matches {
		names[i] = m.name
	}
	return names
}

// ToolSearchText is the search text of a tool: its description and its parameters' names and descriptions, following
// local `$ref`s. The ranker reads the name from the document's Name; BM25 counts terms, so property order does not
// affect rankings.
//
// Ports packages/codemode/src/ranking.ts (toolSearchText).
func ToolSearchText(description string, inputSchema json.RawMessage) string {
	parts := []string{description}
	var decoded any
	//portlint:allow jsonclone decodes tool JSON Schema once to extract search terms
	if len(inputSchema) > 0 && json.Unmarshal(inputSchema, &decoded) == nil { //perf:ok decodes tool JSON Schema once to extract search terms
		seen := map[uintptr]bool{}
		if root, isObj := decoded.(map[string]any); isObj {
			seen[reflect.ValueOf(root).Pointer()] = true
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

func collectSchemaText(schema, root any, parts *[]string, seen map[uintptr]bool) {
	obj, ok := schema.(map[string]any)
	if !ok || obj == nil {
		return
	}
	if ref, ok := obj["$ref"].(string); ok {
		if target, ok := schemaref.Resolve(ref, root); ok {
			if targetObj, isObj := target.(map[string]any); isObj {
				ptr := reflect.ValueOf(targetObj).Pointer()
				if !seen[ptr] {
					seen[ptr] = true
					collectSchemaText(targetObj, root, parts, seen)
				}
			}
		}
	}
	if desc, ok := obj["description"].(string); ok {
		*parts = append(*parts, desc)
	}
	if props, ok := obj["properties"].(map[string]any); ok && props != nil {
		//portlint:allow mapkeyorder sorted keys keep schema traversal deterministic without changing BM25 counts
		for _, name := range slices.Sorted(maps.Keys(props)) {
			*parts = append(*parts, name)
			collectSchemaText(props[name], root, parts, seen)
		}
	}
	collectSchemaText(obj["items"], root, parts, seen)
	for _, key := range []string{"anyOf", "oneOf", "allOf"} {
		if variants, ok := obj[key].([]any); ok {
			for _, variant := range variants {
				collectSchemaText(variant, root, parts, seen)
			}
		}
	}
}
