package build

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Ports packages/chord/src/node/plugins/published-exports.ts: where an import of a file an app's API publishes resolves
// (`ApiFiles`): the API package's `package.json` `exports` entry of the subpath as Node picks it (an exact key, else the
// most specific matching pattern, Node's PATTERN_KEY_COMPARE order: the longest part up to its `*`, then the longest key),
// every `*` of its target replaced by what the pattern's `*` matched, and the target picked under the files' conditions,
// then `import` and `default`: the first key of a conditions object that is active. Only these imports take the files'
// conditions; every other resolution of the build is esbuild's own.

// PublishedExports resolves a published subpath (`./v1/notes` of the API package) to its file, or "" when its `exports`
// has none.
type PublishedExports func(subpath string) string

// publishedExports returns the `exports` of the API package in dir, resolved under conditions.
func publishedExports(dir string, conditions []string) (PublishedExports, error) {
	// A trust boundary: the API package's own package.json, read once per build.
	text, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return nil, err
	}
	manifest, err := decodeOrderedJSON(text)
	if err != nil {
		return nil, err
	}
	var entries orderedObject
	if root, ok := manifest.(orderedObject); ok {
		if raw, found := root.get("exports"); found {
			if obj, ok := raw.(orderedObject); ok {
				entries = obj
			}
		}
	}
	active := make(map[string]bool, len(conditions)+2)
	for _, condition := range conditions {
		active[condition] = true
	}
	active["import"] = true
	active["default"] = true
	return func(subpath string) string {
		matched, ok := matchExport(entries, subpath)
		if !ok {
			return ""
		}
		target, ok := pickExport(matched.target, active)
		if !ok {
			return ""
		}
		return filepath.Join(dir, strings.ReplaceAll(target, "*", matched.star))
	}, nil
}

type exportMatch struct {
	key    string
	target any
	star   string
}

// matchExport is the `exports` entry of subpath and what its `*` stands for: the exact key, else the most specific
// pattern with one `*` that matches it with at least one character there (patternKeyCompare).
func matchExport(entries orderedObject, subpath string) (exportMatch, bool) {
	if target, ok := entries.get(subpath); ok {
		return exportMatch{key: subpath, target: target}, true
	}
	var best exportMatch
	hasBest := false
	for _, entry := range entries {
		star := strings.IndexByte(entry.key, '*')
		if star == -1 || star != strings.LastIndexByte(entry.key, '*') {
			continue
		}
		prefix := entry.key[:star]
		suffix := entry.key[star+1:]
		if !strings.HasPrefix(subpath, prefix) || !strings.HasSuffix(subpath, suffix) || len(subpath) < len(entry.key) {
			continue
		}
		if hasBest && patternKeyCompare(best.key, entry.key) != 1 {
			continue
		}
		best = exportMatch{key: entry.key, target: entry.value, star: subpath[len(prefix) : len(subpath)-len(suffix)]}
		hasBest = true
	}
	return best, hasBest
}

// patternKeyCompare is Node's order of two `exports` keys (PATTERN_KEY_COMPARE): the longer part up to and with the `*`
// first, a key with a `*` before one without, then the longer key; positive when b is the more specific.
func patternKeyCompare(a, b string) int {
	aStar := strings.IndexByte(a, '*')
	bStar := strings.IndexByte(b, '*')
	aBase := len(a)
	if aStar != -1 {
		aBase = aStar + 1
	}
	bBase := len(b)
	if bStar != -1 {
		bBase = bStar + 1
	}
	if aBase != bBase {
		if aBase > bBase {
			return -1
		}
		return 1
	}
	if aStar == -1 {
		return 1
	}
	if bStar == -1 {
		return -1
	}
	if len(a) != len(b) {
		if len(a) > len(b) {
			return -1
		}
		return 1
	}
	return 0
}

// pickExport is a target's file under the active conditions: a path, or a conditions object's first active key, followed.
func pickExport(target any, active map[string]bool) (string, bool) {
	if path, ok := target.(string); ok {
		return path, true
	}
	obj, ok := target.(orderedObject)
	if !ok {
		return "", false
	}
	for _, entry := range obj {
		if !active[entry.key] {
			continue
		}
		if found, ok := pickExport(entry.value, active); ok {
			return found, true
		}
	}
	return "", false
}

// orderedEntry is one key-value pair of a JSON object, kept in the order the file wrote it (Node's condition objects are
// ordered, whereas Go's map iteration is randomized).
type orderedEntry struct {
	key   string
	value any
}

type orderedObject []orderedEntry

func (o orderedObject) get(key string) (any, bool) {
	for _, entry := range o {
		if entry.key == key {
			return entry.value, true
		}
	}
	return nil, false
}

func (o *orderedObject) set(key string, value any) {
	for i := range *o {
		if (*o)[i].key == key {
			(*o)[i].value = value
			return
		}
	}
	*o = append(*o, orderedEntry{key: key, value: value})
}

// decodeOrderedJSON parses a JSON value preserving object key order.
func decodeOrderedJSON(text []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(text))
	value, err := decodeOrderedValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return nil, &json.SyntaxError{Offset: dec.InputOffset()}
		}
		return nil, err
	}
	return value, nil
}

func decodeOrderedValue(dec *json.Decoder) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return token, nil
	}
	switch delim {
	case '{':
		var obj orderedObject
		for dec.More() {
			keyToken, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, &json.SyntaxError{Offset: dec.InputOffset()}
			}
			val, err := decodeOrderedValue(dec)
			if err != nil {
				return nil, err
			}
			obj.set(key, val)
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return obj, nil
	case '[':
		var list []any
		for dec.More() {
			val, err := decodeOrderedValue(dec)
			if err != nil {
				return nil, err
			}
			list = append(list, val)
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return list, nil
	default:
		return nil, &json.SyntaxError{Offset: dec.InputOffset()}
	}
}
