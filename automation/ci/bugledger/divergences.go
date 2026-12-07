// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// divergence is one record of docs/parity/DIVERGENCES.md.
type divergence struct {
	ID       string
	Title    string
	Body     string
	PiBug    string
	PiIssue  string
	Remove   string
	What     string
	Why      string
	Evidence []string
	// Observable is the record's "Observable effect" paragraph.
	Observable string
}

// piRepo is the Pi repository whose issue numbers a divergence record cites as "Pi #N".
const piRepo = "https://github.com/earendil-works/pi"

var piIssueRef = regexp.MustCompile(`\b(?:Pi|pi-mono) #(\d+)`)

var divHeading = regexp.MustCompile(`(?m)^## (D\d+) (.+)$`)

var divergencePaths = []string{"docs/parity/DIVERGENCES.md", "DIVERGENCES.md"}

func divergenceFile(root string) (string, string, bool) {
	for _, p := range divergencePaths {
		if data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p))); err == nil {
			return p, string(data), true
		}
	}
	return "", "", false
}

func parseDivergences(text string) map[string]divergence {
	out := map[string]divergence{}
	ms := divHeading.FindAllStringSubmatchIndex(text, -1)
	for i, m := range ms {
		end := len(text)
		if i+1 < len(ms) {
			end = ms[i+1][0]
		}
		d := divergence{ID: text[m[2]:m[3]], Title: strings.TrimSpace(text[m[4]:m[5]]), Body: text[m[1]:end]}
		d.PiBug = field(d.Body, "Pi bug")
		d.PiIssue = field(d.Body, "Pi issue")
		d.Remove = field(d.Body, "Remove when")
		d.What = field(d.Body, "What")
		d.Why = field(d.Body, "Why")
		d.Observable = field(d.Body, "Observable effect")
		if d.PiIssue == "" {
			// A record cites the Pi issue as "Pi #N" or "pi-mono #N" in its title or its reason.
			for _, text := range []string{d.Title, d.Why} {
				if m := piIssueRef.FindStringSubmatch(text); m != nil {
					d.PiIssue = piRepo + "/issues/" + m[1]
					break
				}
			}
		}
		d.Evidence = divergenceTests(d.Body)
		out[d.ID] = d
	}
	return out
}

// fixesPiDefect reports whether the record says Pi has a defect that PiG fixes: it has a "Pi bug:" paragraph or cites a Pi issue.
func (d divergence) fixesPiDefect() bool { return d.PiBug != "" || d.PiIssue != "" }

// symptom is what a user sees in Pi because of the defect: the first of the Pi bug, observable effect and What paragraphs that still says something once the private wording is dropped (a Pi bug paragraph that only cites Pi's source and release says nothing public), otherwise the title.
func (d divergence) symptom() string {
	for _, s := range []string{d.PiBug, d.Observable, d.What} {
		if publicText(s) != "" {
			return s
		}
	}
	return d.Title
}

// field returns the text of the "Name:" paragraph of a divergence record, up to its blank line.
func field(body, name string) string {
	re := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(name) + `:\s*(.*(?:\n[^\n]+)*)`)
	m := re.FindStringSubmatch(body)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(spaceRun.ReplaceAllString(m[1], " "))
}

var backtickTest = regexp.MustCompile("`((?:Test|Fuzz)[A-Z][A-Za-z0-9_]*)`")

func divergenceTests(body string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range backtickTest.FindAllStringSubmatch(body, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	return out
}

var divRef = regexp.MustCompile(`\bD(\d+)\b`)

// citesOnly reports whether a release note cites divergence id and no other divergence.
func citesOnly(note, id string) bool {
	ms := divRef.FindAllStringSubmatch(note, -1)
	if len(ms) == 0 {
		return false
	}
	for _, m := range ms {
		if "D"+m[1] != id {
			return false
		}
	}
	return true
}

// divergenceCommitIndex pre-indexes, in two single git-log passes over base..HEAD,
// both the first commit that adds each "## D<N> " heading in path and every non-merge
// commit that names D<N> in its commit message while modifying shipped code.
// This replaces O(N) per-divergence git log -S / --grep invocations with O(1) passes.
type divergenceCommitIndex struct {
	firstAdded map[string]string
	named      map[string][]string
}

var (
	divAddedLineRE = regexp.MustCompile(`^\+## (D\d+) `)
	divMsgTokenRE  = regexp.MustCompile(`D\d+`)
)

func buildDivergenceCommitIndex(r repo, base, path string, want map[string]bool) (*divergenceCommitIndex, error) {
	idx := &divergenceCommitIndex{
		firstAdded: make(map[string]string, len(want)),
		named:      make(map[string][]string, len(want)),
	}
	if len(want) == 0 {
		return idx, nil
	}

	// Pass 1: first commit that changes the occurrence count of "## D<N> " in path
	// (mirrors git log -m --reverse --format=%H -S"## D<N> " base..HEAD -- path).
	if path != "" {
		var (
			curHash string
			added   map[string]int
			removed map[string]int
		)
		flushP1 := func() {
			if curHash == "" {
				return
			}
			for id, n := range added {
				if n != removed[id] && want[id] && idx.firstAdded[id] == "" {
					idx.firstAdded[id] = curHash
				}
			}
			for id, n := range removed {
				if n != added[id] && want[id] && idx.firstAdded[id] == "" {
					idx.firstAdded[id] = curHash
				}
			}
			added, removed = nil, nil
		}
		err := r.gitLines([]string{"log", "-m", "--reverse", "--format=@@DIVCOMMIT@@%H", "-p", "-U0", base + "..HEAD", "--", path}, func(line string) {
			if h, ok := strings.CutPrefix(line, "@@DIVCOMMIT@@"); ok {
				flushP1()
				curHash = strings.TrimSpace(h)
				return
			}
			if curHash == "" {
				return
			}
			if strings.HasPrefix(line, "+## D") {
				if m := divAddedLineRE.FindStringSubmatch(line); m != nil {
					if added == nil {
						added = map[string]int{}
					}
					added[m[1]]++
				}
			} else if strings.HasPrefix(line, "-## D") {
				if m := divAddedLineRE.FindStringSubmatch("+" + line[1:]); m != nil {
					if removed == nil {
						removed = map[string]int{}
					}
					removed[m[1]]++
				}
			}
		})
		if err != nil {
			return nil, err
		}
		flushP1()
	}

	// Pass 2: every non-merge commit whose message matches (^|[^0-9A-Za-z])D<N>([^0-9]|$) and touches shipped code.
	var (
		hash       string
		msgBuf     strings.Builder
		inMsg      bool
		hasShipped bool
		matchedIDs []string
	)
	flush := func() {
		if hash != "" && hasShipped {
			for _, id := range matchedIDs {
				idx.named[id] = append(idx.named[id], hash)
			}
		}
		hash = ""
		msgBuf.Reset()
		inMsg = false
		hasShipped = false
		matchedIDs = nil
	}
	isAlnum := func(b byte) bool {
		return (b >= '0' && b <= '9') || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
	}
	matchMsg := func(msg string) []string {
		var found []string
		seen := map[string]bool{}
		for _, loc := range divMsgTokenRE.FindAllStringIndex(msg, -1) {
			start, end := loc[0], loc[1]
			if start > 0 && isAlnum(msg[start-1]) {
				continue
			}
			if end < len(msg) && msg[end] >= '0' && msg[end] <= '9' {
				continue
			}
			id := msg[start:end]
			if want[id] && !seen[id] {
				seen[id] = true
				found = append(found, id)
			}
		}
		return found
	}
	err := r.gitLines([]string{"log", "--no-merges", "--reverse", "--name-only", "--format=@@DIVCOMMIT@@%H%x1f%B%x1e", base + "..HEAD"}, func(line string) {
		if rest, ok := strings.CutPrefix(line, "@@DIVCOMMIT@@"); ok {
			flush()
			h, after, _ := strings.Cut(rest, "\x1f")
			hash = strings.TrimSpace(h)
			inMsg = true
			if before, _, ended := strings.Cut(after, "\x1e"); ended {
				msgBuf.WriteString(before)
				matchedIDs = matchMsg(msgBuf.String())
				inMsg = false
			} else {
				msgBuf.WriteString(after)
				msgBuf.WriteByte('\n')
			}
			return
		}
		if inMsg {
			if before, _, ended := strings.Cut(line, "\x1e"); ended {
				msgBuf.WriteString(before)
				matchedIDs = matchMsg(msgBuf.String())
				inMsg = false
			} else {
				msgBuf.WriteString(line)
				msgBuf.WriteByte('\n')
			}
			return
		}
		if !hasShipped && len(matchedIDs) > 0 {
			if f := strings.TrimSpace(line); f != "" && shipped(f) {
				hasShipped = true
			}
		}
		return
	})
	if err != nil {
		return nil, err
	}
	flush()
	return idx, nil
}

func (idx *divergenceCommitIndex) commits(id string) []string {
	var out []string
	seen := map[string]bool{}
	if first := idx.firstAdded[id]; first != "" {
		seen[first] = true
		out = append(out, first)
	}
	for _, h := range idx.named[id] {
		if !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	return out
}
