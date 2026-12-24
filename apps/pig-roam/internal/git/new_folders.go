// SPDX-License-Identifier: MIT

package git

import (
	"maps"
	"slices"
	"strings"
)

// The folders a range made, found from its changed files: a folder that held nothing before the range holds only added
// files, so the candidates are the folders with at least NewFolderFiles added files and no other change under them; the
// backend asks the tree before the range which of them existed, and the topmost new ones stand for their files.
// Ports apps/p4/plugins/git/new-folders.ts.

// newFolderCandidates lists the folders under within ("": the repository's root) holding at least NewFolderFiles of
// files, all of them added, by depth (index 0: the folders one level below within), each with its count of files.
func newFolderCandidates(files []ChangedFile, within string) []map[string]int {
	added := map[string]int{}
	touched := map[string]bool{}
	skip := 0
	if within != "" {
		skip = strings.Count(within, "/") + 1
	}
	for _, file := range files {
		depth := 0
		// The file's own name is no folder; the folders down to within are the range's root here.
		for at := range len(file.Path) {
			if file.Path[at] != '/' {
				continue
			}
			if depth++; depth <= skip {
				continue
			}
			if file.Status == "added" {
				added[file.Path[:at]]++
			} else {
				touched[file.Path[:at]] = true
			}
		}
	}
	var byDepth []map[string]int
	for folder, count := range added {
		if count < NewFolderFiles || touched[folder] {
			continue
		}
		depth := strings.Count(folder, "/") - skip
		for len(byDepth) <= depth {
			byDepth = append(byDepth, map[string]int{})
		}
		byDepth[depth][folder] = count
	}
	return byDepth
}

// innermostOf gives folders with each one whose files are all in one folder inside it replaced by the innermost such
// folder of the candidates byDepth: `eval/` holding only `eval/run/` shows as `eval/run/`.
func innermostOf(folders map[string]int, byDepth []map[string]int) map[string]int {
	result := map[string]int{}
	for folder, count := range folders {
		inner := folder
		for _, candidates := range byDepth {
			for path, files := range candidates {
				if files == count && strings.HasPrefix(path, inner+"/") {
					inner = path
				}
			}
		}
		result[inner] = count
	}
	return result
}

// grouped leaves the files under a folder of folders out, and lists the folders as entries, both in path order.
func grouped(files []ChangedFile, folders map[string]int) ([]ChangedFile, []NewFolder) {
	kept := make([]ChangedFile, 0, len(files))
	for _, file := range files {
		if !underAny(file.Path, folders) {
			kept = append(kept, file)
		}
	}
	entries := make([]NewFolder, 0, len(folders))
	for _, path := range slices.Sorted(maps.Keys(folders)) {
		entries = append(entries, NewFolder{Path: path, Files: folders[path]})
	}
	return kept, entries
}

// underAny says whether path is under one of folders.
func underAny(path string, folders map[string]int) bool {
	for at := range len(path) {
		if path[at] == '/' {
			if _, ok := folders[path[:at]]; ok {
				return true
			}
		}
	}
	return false
}
