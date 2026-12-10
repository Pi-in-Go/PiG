package codemode

import sandbox "github.com/Pi-in-Go/PiG/codemode"

// describeScripts is the fixed description of the `codemode` tool; the details live in DocsPath.
//
// Ports packages/coding-agent/src/extensions/codemode/tool.ts (describeScripts).
func describeScripts(models bool) string {
	reference := docsCitation("When a script does not work as described: %s.")
	if models {
		if reference == "" {
			return sandbox.CodemodeDescription + "\n`models`: classifiers and image generation."
		}
		return sandbox.CodemodeDescription + "\n`models`: classifiers and image generation, described in the same file. " + reference
	}
	if reference == "" {
		return sandbox.CodemodeDescription
	}
	return sandbox.CodemodeDescription + "\n" + reference
}
