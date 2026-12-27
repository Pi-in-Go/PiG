package codingagent

// Ports packages/coding-agent/src/utils/paths.ts::resolveLinkUrl.

import (
	"os"
	"runtime"

	"github.com/Pi-in-Go/PiG/internal/lazyregexp"
	"github.com/Pi-in-Go/PiG/internal/nodeurl"
	"github.com/Pi-in-Go/PiG/internal/resolvepath"
)

var (
	linkDirectSchemeRE = lazyregexp.New(`(?i)^(https?|mailto|file):`)
	linkLineSuffixRE   = lazyregexp.New(`(:\d+(:\d+)?|#L\d+(-L?\d+)?)$`)
)

// ResolveLinkURL returns the URL a terminal can open for a Markdown link href,
// resolving file paths against cwd, or ("", false) when it points nowhere.
//
// upstream: utils/paths.ts resolveLinkUrl
func ResolveLinkURL(href, cwd string) (string, bool) {
	if linkDirectSchemeRE.MatchString(href) {
		return href, true
	}
	// Agents link files with a line suffix (`a.ts:12`, `a.ts#L12`) that terminals cannot open.
	filePath := linkLineSuffixRE.ReplaceAllString(href, "")
	if filePath == "" {
		return "", false
	}
	absolutePath, err := resolvepath.Resolve(filePath, cwd)
	if err != nil {
		return "", false
	}
	if _, err := os.Stat(absolutePath); err != nil {
		return "", false
	}
	return nodeurl.PathToFileURL(absolutePath, runtime.GOOS == "windows"), true
}
