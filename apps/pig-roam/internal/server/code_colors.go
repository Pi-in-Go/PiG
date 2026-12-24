// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/files"
	"github.com/Pi-in-Go/PiG/tui"
)

// Ports apps/p4/src/api/v1/web/code-colors.ts and code-language.ts: the colors of code, worked out here with PiG's
// highlight.js where upstream's page loads Shiki.

// codeColorsLimit is the longest code colored, as long as a file Files shows; longer code stays plain.
const codeColorsLimit = files.FilesTextMax

// codeColorsTime is how long a page waits for colors.
const codeColorsTime = 5 * time.Second

// codeKinds are the kinds of code the page has a color for, after 0 for plain. The page's code_colors.ts has the same list.
var codeKinds = []string{"comment", "keyword", "function", "type", "variable", "string", "number", "punctuation"}

// codeScopes are the highlight.js scopes of each kind, as upstream's theme colors them.
var codeScopes = map[string]string{
	"":            "subst",
	"comment":     "comment quote",
	"keyword":     "keyword name selector-tag meta section",
	"function":    "title built_in",
	"type":        "type class",
	"variable":    "variable attr attribute property template-variable selector-attr selector-class selector-id",
	"string":      "string regexp link code deletion",
	"number":      "number literal symbol addition",
	"punctuation": "tag bullet",
}

const (
	codeRunStart = '\x01'
	codeRunEnd   = '\x02'
)

var codeTheme = func() tui.HighlightTheme {
	theme := tui.HighlightTheme{}
	for at, kind := range append([]string{""}, codeKinds...) {
		open := string(codeRunStart) + string(rune('0'+at))
		for scope := range strings.FieldsSeq(codeScopes[kind]) {
			theme[scope] = func(text string) string { return open + text + string(codeRunEnd) }
		}
	}
	return theme
}()

// codeFileNames are the files known by their whole name.
var codeFileNames = map[string]string{
	"dockerfile": "dockerfile", "containerfile": "dockerfile", "makefile": "makefile", "gnumakefile": "makefile",
	"cmakelists.txt": "cmake", "gemfile": "ruby", "rakefile": "ruby",
	".bashrc": "bash", ".bash_profile": "bash", ".zshrc": "bash", ".profile": "bash",
}

// codeLanguage is the language of the file at p, "" when its name tells none.
func codeLanguage(p string) string {
	base := strings.ToLower(path.Base(strings.ReplaceAll(p, `\`, "/")))
	if name := codeFileNames[base]; name != "" {
		return name
	}
	ext := path.Ext(base)
	if ext == base || len(ext) < 2 {
		return ""
	}
	if name := tui.LanguageFromPath(base); name != "" {
		return name
	}
	return ext[1:]
}

// codeRuns is code as runs of one color: the UTF-16 length of each, then its kind. Nil leaves the code plain.
func codeRuns(code, language string) []int {
	if code == "" || language == "" || int64(len(code)) > codeColorsLimit || strings.ContainsAny(code, string(codeRunStart)+string(codeRunEnd)) {
		return nil
	}
	if !tui.SupportsLanguage(language) {
		if tui.LoadAllHighlightLanguages(); !tui.SupportsLanguage(language) {
			return nil
		}
	}
	marked, err := tui.Highlight(code, tui.HighlightOptions{Language: language, IgnoreIllegals: true, Theme: codeTheme})
	if err != nil {
		return nil
	}
	var runs []int
	rest := code
	add := func(text string, kind int) bool {
		var same bool
		if rest, same = strings.CutPrefix(rest, text); !same {
			return false
		}
		length := 0
		for _, r := range text {
			length += utf16.RuneLen(r)
		}
		// White space has no color of its own.
		if n := len(runs); n > 0 && (runs[n-1] == kind || strings.TrimSpace(text) == "") {
			runs[n-2] += length
		} else if text != "" {
			runs = append(runs, length, kind)
		}
		return true
	}
	for marked != "" {
		plain, colored, found := strings.Cut(marked, string(codeRunStart))
		if !add(plain, 0) {
			return nil
		}
		if !found {
			break
		}
		var text string
		if text, marked, found = strings.Cut(colored[1:], string(codeRunEnd)); !found || !add(text, int(colored[0]-'0')) {
			return nil
		}
	}
	if rest != "" || len(runs) == 2 && runs[1] == 0 {
		return nil
	}
	return runs
}

// handleCodeColors serves POST /api/code/colors: the colors of code in a language, or in the one of a file's name.
func (s *Server) handleCodeColors(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Code     string `json:"code"`
		Language string `json:"language"`
		File     string `json:"file"`
	}
	// JSON writes a character of code in up to six bytes.
	if !decodeOptional(w, r, 6*codeColorsLimit+4096, &req) {
		return
	}
	language := strings.ToLower(strings.TrimSpace(req.Language))
	if language == "" {
		language = codeLanguage(req.File)
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": s.codeRunsWithin(r.Context(), codeColorsTime, func() []int { return codeRuns(req.Code, language) })})
}

// codeRunsWithin gives nil, which leaves the code plain, when the colors take too long: some code takes a grammar minutes,
// and it cannot be stopped. Such code keeps its place until it is done, so there is never more of it than there are places.
func (s *Server) codeRunsWithin(ctx context.Context, limit time.Duration, color func() []int) []int {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	select {
	case s.codeColors <- struct{}{}:
	case <-ctx.Done():
		return nil
	}
	done := make(chan []int, 1)
	go func() {
		defer func() { <-s.codeColors }()
		done <- color()
	}()
	select {
	case runs := <-done:
		return runs
	case <-ctx.Done():
		return nil
	}
}
