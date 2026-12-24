// SPDX-License-Identifier: MIT

package git

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

// What git prints, read: `log` records, `diff --name-status -z` and `diff --numstat -z` merged into changed files.
// Ports apps/p4/plugins/git/git-parse.ts.

// logFormat is the `log --format` that logRevisions reads: hash, short hash, author, author time, subject, a record end.
const logFormat = "--format=%H%x00%h%x00%an%x00%at%x00%s%x1e"

// logRevisions reads the commits `git log` printed with logFormat, in its order (newest first).
func logRevisions(stdout string) []Revision {
	revisions := []Revision{}
	for record := range strings.SplitSeq(stdout, "\x1e") {
		fields := strings.Split(strings.TrimPrefix(record, "\n"), "\x00")
		if len(fields) < 5 {
			continue
		}
		at, _ := strconv.ParseInt(fields[3], 10, 64)
		revisions = append(revisions, Revision{
			Revision: fields[0],
			Kind:     KindCommit,
			Short:    clip(fields[1], 40),
			Title:    clip(fields[4], 500),
			Author:   clip(fields[2], 200),
			At:       at * 1000,
		})
	}
	return revisions
}

// clip keeps the first max UTF-16 units of text, without half of a pair.
func clip(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	units := 0
	for at, r := range text {
		units += utf16.RuneLen(r)
		if units > limit {
			return text[:at]
		}
	}
	return text
}

// nameChange is a path's change as `--name-status` says it: its status, its path, its path before (a rename or copy).
type nameChange struct {
	status, path, previous string
}

// statusOf has the statuses by `--name-status` letter (R and C carry two paths: read on their own).
var statusOf = map[byte]string{'A': "added", 'M': "modified", 'D': "deleted", 'T': "typechange", 'U': "modified"}

// nameStatus reads the changes `git diff --name-status -z` printed.
func nameStatus(stdout string) []nameChange {
	parts := strings.Split(stdout, "\x00")
	at := 0
	next := func() string {
		if at >= len(parts) {
			return ""
		}
		at++
		return parts[at-1]
	}
	var found []nameChange
	for at < len(parts) {
		code := next()
		if code == "" {
			continue
		}
		switch code[0] {
		case 'R', 'C':
			status := "renamed"
			if code[0] == 'C' {
				status = "copied"
			}
			previous := next()
			found = append(found, nameChange{status: status, path: next(), previous: previous})
		default:
			status, ok := statusOf[code[0]]
			if !ok {
				status = "modified"
			}
			found = append(found, nameChange{status: status, path: next()})
		}
	}
	return found
}

// numStat is a path's line counts as `--numstat` says them.
type numStat struct {
	additions, deletions int
	binary               bool
}

// numStats reads the counts `git diff --numstat -z` printed, by path (after a rename).
func numStats(stdout string) map[string]numStat {
	parts := strings.Split(stdout, "\x00")
	found := map[string]numStat{}
	for at := 0; at < len(parts); at++ {
		if parts[at] == "" {
			continue
		}
		fields := strings.SplitN(parts[at], "\t", 3)
		for len(fields) < 3 {
			fields = append(fields, "")
		}
		path := fields[2]
		// A rename's record ends its head at the tab and names both paths after it.
		if path == "" {
			at += 2
			if at < len(parts) {
				path = parts[at]
			}
		}
		additions, _ := strconv.Atoi(fields[0])
		deletions, _ := strconv.Atoi(fields[1])
		found[path] = numStat{additions: additions, deletions: deletions, binary: fields[0] == "-"}
	}
	return found
}

// changedFiles merges statuses with their counts, in path order.
func changedFiles(statuses []nameChange, counts map[string]numStat) []ChangedFile {
	files := make([]ChangedFile, 0, len(statuses))
	for _, change := range statuses {
		count := counts[change.path]
		files = append(files, ChangedFile{
			Path: change.path, Previous: change.previous, Status: change.status,
			Additions: count.additions, Deletions: count.deletions, Binary: count.binary,
		})
	}
	sortFiles(files)
	return files
}

func sortFiles(files []ChangedFile) {
	slices.SortFunc(files, func(a, b ChangedFile) int { return strings.Compare(a.Path, b.Path) })
}
