package codemode

import "strings"

// ComparableName is a name as code mode compares the names scripts write: lowercase, without punctuation.
// `Delete-File`, `delete_file` and `deleteFile` compare equal. The sandbox's prelude compares members the same way.
//
// Ports packages/codemode/src/names.ts (comparableName).
func ComparableName(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	for i := range len(name) {
		c := name[i]
		switch {
		case c >= 'A' && c <= 'Z':
			b.WriteByte(c + ('a' - 'A'))
		case (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9'):
			b.WriteByte(c)
		}
	}
	return b.String()
}

// FindToolNamed returns the tool `name` names among `tools`: the one of that exact name, else the only one equal to
// it as a [ComparableName].
//
// Ports packages/codemode/src/names.ts (findToolNamed).
func FindToolNamed[T any](tools []T, nameOf func(T) string, name string) (T, bool) {
	for _, tool := range tools {
		if nameOf(tool) == name {
			return tool, true
		}
	}
	wanted := ComparableName(name)
	var match T
	matches := 0
	for _, tool := range tools {
		if ComparableName(nameOf(tool)) == wanted {
			match = tool
			matches++
		}
	}
	if matches == 1 {
		return match, true
	}
	var zero T
	return zero, false
}

// PendingNamespaceOf returns the pending namespace a call's name is under: the longest of `namespaces` that `name`
// starts with, followed by `__`. The sandbox calls a pending namespace's tool by that namespace's name and the rest
// as the script wrote it.
//
// Ports packages/codemode/src/names.ts (pendingNamespaceOf).
func PendingNamespaceOf(name string, namespaces []string) (string, bool) {
	var found string
	ok := false
	for _, namespace := range namespaces {
		if strings.HasPrefix(name, namespace+"__") && (!ok || len(namespace) > len(found)) {
			found = namespace
			ok = true
		}
	}
	return found, ok
}
