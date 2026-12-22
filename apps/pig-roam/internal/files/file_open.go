package files

import (
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
)

// File mention navigation, scoping, key formatting, and path-completion label logic
// ported from apps/p4/plugins/files/file-open.ts.

// FileOpenAt returns where a click on a file mention navigates:
// a folder mention (label ending in "/") opens FilesPaneID, otherwise FilePaneID (file-open.ts:20).
func FileOpenAt(subject FileSubject, label string) mentions.OpenAt {
	pane := FilePaneID
	if strings.HasSuffix(label, "/") {
		pane = FilesPaneID
	}
	return mentions.OpenAt{
		Kind: "side",
		Pane: pane,
		Target: &mentions.Target{
			Kind:    "files",
			Machine: subject.Machine,
			Path:    subject.Path,
		},
	}
}

// FolderScope returns the MentionScope added by a folder chip (label ending in "/"),
// or nil for a file chip (file-open.ts:29).
func FolderScope(subject FileSubject, label string, where mentions.MentionWhere) *mentions.MentionScope {
	if !strings.HasSuffix(label, "/") {
		return nil
	}
	return &mentions.MentionScope{
		Workspace: where.Workspace,
		Location: &harness.Location{
			Machine: subject.Machine,
			Folder:  base.FolderPath(subject.Path),
		},
	}
}

// FileKey returns the cross-scope deduplication key for subject ("<machine> <path>") (file-open.ts:39).
func FileKey(subject FileSubject) string {
	return string(subject.Machine) + " " + subject.Path
}

// FilePath joins folder and relative with "." and ".." resolved into a canonical POSIX path (file-open.ts:44).
func FilePath(folder, relative string) string {
	var names []string
	for _, seg := range strings.Split(folder+"/"+relative, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			if len(names) > 0 {
				names = names[:len(names)-1]
			}
			continue
		}
		names = append(names, seg)
	}
	return "/" + strings.Join(names, "/")
}

// IsPathQuery reports whether query should trigger step-by-step path completion rather than search
// (file-open.ts:58).
func IsPathQuery(query string) bool {
	return strings.HasPrefix(query, "/") ||
		strings.HasPrefix(query, "~/") ||
		strings.HasPrefix(query, "../") ||
		strings.Contains(query, "/")
}

// PathStepResult holds a path-shaped query split at its last slash (file-open.ts:67).
type PathStepResult struct {
	Folder string `json:"folder"`
	Prefix string `json:"prefix"`
	Typed  string `json:"typed"`
}

// PathStep splits a path-shaped query at its last '/' into resolved folder, entry prefix, and typed prefix
// (file-open.ts:67).
func PathStep(query, home, start string) PathStepResult {
	cut := strings.LastIndexByte(query, '/') + 1
	typed := query[:cut]
	var folder string
	switch {
	case strings.HasPrefix(typed, "/"):
		folder = FilePath("/", typed)
	case strings.HasPrefix(typed, "~/"):
		folder = FilePath(home, typed[2:])
	default:
		folder = FilePath(start, typed)
	}
	return PathStepResult{
		Folder: folder,
		Prefix: query[cut:],
		Typed:  typed,
	}
}

// PathLabel formats full path relative to start if strictly inside it, else ~/... inside home
// (unless home is "/"), else full path (file-open.ts:87).
func PathLabel(path string, start, home *string) string {
	below := func(folder string) string {
		if folder == "/" {
			return path[1:]
		}
		return path[len(folder)+1:]
	}
	inside := func(folder string) bool {
		return folder == "/" || strings.HasPrefix(path, folder+"/")
	}
	if start != nil {
		working := FilePath(*start, "")
		if path != working && inside(working) {
			return below(working)
		}
	}
	if home == nil {
		return path
	}
	homeFolder := FilePath(*home, "")
	if homeFolder == "/" {
		return path
	}
	if path == homeFolder {
		return "~"
	}
	if inside(homeFolder) {
		return "~/" + below(homeFolder)
	}
	return path
}

// StepLabel formats path for a completion step whose typed prefix is typed:
// relative below start, ~/... only when typed starts with "~/" (file-open.ts:104).
func StepLabel(path, typed, start, home string) string {
	var homeOpt *string
	if strings.HasPrefix(typed, "~/") {
		homeOpt = &home
	}
	return PathLabel(path, &start, homeOpt)
}
