package codingagent

// Ports packages/coding-agent/src/utils/paths.ts::resolveLinkUrl.

import (
	"os"
	"runtime"
	"strings"

	"github.com/Pi-in-Go/PiG/internal/lazyregexp"
	"github.com/Pi-in-Go/PiG/internal/nodeurl"
	"github.com/Pi-in-Go/PiG/internal/resolvepath"
)

var linkLineSuffixRE = lazyregexp.New(`(:\d+(:\d+)?|#L\d+(-L?\d+)?)$`)

func hasDirectLinkScheme(href string) bool {
	colon := strings.IndexByte(href, ':')
	if colon < 4 || colon > 6 {
		return false
	}
	var buf [6]byte
	for i := range colon {
		c := href[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		buf[i] = c
	}
	switch string(buf[:colon]) {
	case "http", "https", "mailto", "file":
		return true
	}
	return false
}

// ResolveLinkURL returns the URL a terminal can open for a Markdown link href,
// resolving file paths against cwd, or ("", false) when it points nowhere.
//
// upstream: utils/paths.ts resolveLinkUrl
func ResolveLinkURL(href, cwd string) (string, bool) {
	if hasDirectLinkScheme(href) {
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
	//perf:ok ResolveLinkURL intentionally checks whether the linked file exists on disk
	if _, err := os.Stat(absolutePath); err != nil {
		return "", false
	}
	return nodeurl.PathToFileURL(absolutePath, runtime.GOOS == "windows"), true
}
