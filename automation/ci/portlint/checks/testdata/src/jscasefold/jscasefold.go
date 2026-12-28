// Ports packages/agent/src/casefold.ts
package jscasefold

import "strings"

func badUpper(s string) string {
	return strings.ToUpper(s) // want `strings.ToUpper uses Go Unicode case folding in a ported file`
}

func badLower(s string) string {
	return strings.ToLower(s) // want `strings.ToLower uses Go Unicode case folding in a ported file`
}

type jsstringHelper struct{}

func (jsstringHelper) ToUpper(s string) string { return s }

func goodOtherStringsAndHelper(s string, js jsstringHelper) string {
	t := strings.TrimSpace(s)
	return js.ToUpper(t)
}

func goodAllowed(s string) string {
	//portlint:allow jscasefold ASCII-only protocol header
	return strings.ToUpper(s)
}
